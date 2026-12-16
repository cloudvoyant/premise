package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/gobwas/glob"
)

// Public API -----------------------------------------------------------------

// PackageManagerBackend parses native package specifications and supplies the
// manager-specific release operations selected by premise.yaml. Core owns
// release sequencing; implementations own package-format behavior.
type PackageManagerBackend interface {
	// Identity and capabilities.

	// ID returns the package manager name used in workspace.package_managers.
	ID() string

	// Ecosystem identifies managers that cannot be enabled together. Bun and
	// pnpm both use "npm"; Go and Cargo use distinct ecosystem keys.
	Ecosystem() string

	// SupportsPackages reports whether the manager handles language packages.
	SupportsPackages() bool

	// Package metadata.

	// GetPackageMetadata reads one template's direct native package, when present.
	GetPackageMetadata(root string, template Template) (PackageMetadata, bool, error)

	// ValidatePackage validates one template's native package metadata.
	ValidatePackage(root string, template Template) error

	// Manifest composition and workspace generation.

	// ParseDependencies and WriteDependencies translate native manifests to and
	// from the common dependency model. Writers retain unrelated client settings.
	ParseDependencies(manifest []byte) ([]Dependency, error)
	WriteDependencies(manifest []byte, dependencies []Dependency) ([]byte, error)

	// ManagedWorkspaceFiles declares exclusive native roots, including lock outputs.
	// A backend with no native workspace files returns an empty list.
	ManagedWorkspaceFiles() []string

	// PrepareGeneration returns native contents, or no entries for a non-native project.
	PrepareGeneration(PackageGenerationContext) ([]MergeEntry, error)

	// Publication checks.

	// WillPublishOk preflights one package without mutation or publication.
	WillPublishOk(context.Context, string, Template, string, string) (bool, error)

	// PreflightPublication validates workspace-level publication structure and
	// credentials without mutating files or publishing packages.
	PreflightPublication(context.Context, string, string, string) error

	// PublishesFromGitTag reports whether the tag itself distributes packages.
	// Core must complete native publication checks before creating that tag.
	PublishesFromGitTag() bool

	// Release artifacts and package publication.

	// ReleaseTools lists extra build tools; no extra tools means an empty list.
	ReleaseTools(string, Config) ([]string, error)

	// CreateGoReleaserConfig returns YAML with builds and/or archives lists,
	// or an empty string when this manager has no downloadable artifacts.
	CreateGoReleaserConfig(root string, manifest Config) (string, error)

	// ReleaseWorkspace prepares and returns the directory used by GoReleaser.
	// The boolean result requests serial artifact builds.
	ReleaseWorkspace(context.Context, string, io.Writer, io.Writer) (string, bool, error)

	// PublishPackages publishes all eligible packages in the workspace.
	PublishPackages(context.Context, string, string, string, io.Writer, io.Writer) error

	// StaticAnalysisDefaults supplies built-in linter tools, fallback configuration files,
	// and default static-analysis commands for a project directory when applicable.
	StaticAnalysisDefaults(root, projectPath string) (StaticAnalysisDefaults, bool, error)
}

// StaticAnalysisDefaults describes backend-provided linter tools, fallback config files,
// and default format, lint, and cyclomatic complexity commands.
type StaticAnalysisDefaults struct {
	Tools         map[string]string
	FallbackFiles map[string]string
	Commands      map[string]string
}

// Dependency is the manifest-independent form consumed by the merge module.
// Scope identifies the native dependency section, such as dependencies or
// workspace.dependencies. Options retains native fields such as path, features,
// or tool settings; nil represents a plain version string.
type Dependency struct {
	Name     string
	Scope    []string
	Version  string
	Options  any
	Indirect bool
}

// PackageGenerationContext identifies the selected template and its destination.
// ClientFiles contains original client values; SharedFiles contains declared registry
// contributions. Providers return native contents; core owns file snapshots and modes.
type PackageGenerationContext struct {
	WorkspaceRoot   string
	WorkspaceName   string
	ProjectPaths    []string
	ProjectPath     string
	Stage           string
	ClientFiles     map[string]PathValue
	SharedFiles     map[string]PathValue
	ResolveConflict MergeConflictResolver
}

// RegisterPackageManagerBackend registers an implementation by ID. Workspaces
// select registered backends explicitly through workspace.package_managers.
func RegisterPackageManagerBackend(backend PackageManagerBackend) error {
	if backend == nil {
		return errors.New("package manager backend cannot be nil")
	}
	id := backend.ID()
	if id == "" {
		return errors.New("package manager backend ID cannot be empty")
	}
	packageManagerRegistry.Lock()
	defer packageManagerRegistry.Unlock()
	for _, registered := range packageManagerRegistry.plugins {
		if registered.ID() == id {
			return fmt.Errorf("package manager backend %q is already registered", id)
		}
	}
	packageManagerRegistry.plugins = append(packageManagerRegistry.plugins, backend)
	return nil
}

// RootEntry supplies native contents with the original client mode when present.
func (request PackageGenerationContext) RootEntry(path string, data []byte) MergeEntry {
	mode := request.ClientFiles[path].Mode
	if mode == 0 {
		mode = 0644
	}
	return MergeEntry{Path: path, Output: PathValue{Present: true, Kind: "file", Mode: mode, Data: data}, Strategy: MergeStrategyCopy}
}

// ResetLocks discards template and root lockfiles so candidate installation
// resolves them from the merged manifests. Live files change only on apply.
func (request PackageGenerationContext) ResetLocks(entries []MergeEntry, paths ...string) ([]MergeEntry, error) {
	for _, path := range paths {
		if err := os.Remove(filepath.Join(request.Stage, path)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		entries = append(entries, MergeEntry{Path: path, Strategy: MergeStrategyCopy})
	}
	return entries, nil
}

// MatchesProject checks a native member pattern against the selected project.
func (request PackageGenerationContext) MatchesProject(pattern string) (bool, error) {
	matcher, err := glob.Compile(strings.TrimPrefix(pattern, "./"), '/')
	if err != nil {
		return false, fmt.Errorf("invalid workspace pattern %q: %w", pattern, err)
	}
	return matcher.Match(filepath.ToSlash(request.ProjectPath)), nil
}

// ValidateLocalPath rejects references that could resolve outside the disposable workspace.
func (request PackageGenerationContext) ValidateLocalPath(base, path string) error {
	if filepath.IsAbs(path) {
		return fmt.Errorf("absolute local dependency path %q is unsupported; use a workspace-relative path so candidate validation cannot read the live workspace", path)
	}
	absolute := filepath.Join(request.WorkspaceRoot, base, filepath.FromSlash(path))
	relative, err := filepath.Rel(request.WorkspaceRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("local dependency path %q escapes workspace; generation supports local sources within the workspace root", path)
	}
	return nil
}

// WorkspacePackage describes one workspace member's publication eligibility
// and internal workspace dependencies for shared preflight and ordering.
type WorkspacePackage struct {
	Name         string
	Publishable  bool
	Dependencies []string
}

// ValidateWorkspaceDependencies rejects publishable workspace packages that
// depend on a local-only sibling in the same workspace.
func ValidateWorkspaceDependencies(ecosystem, unit string, packages []WorkspacePackage) error {
	publishable := make(map[string]bool, len(packages))
	for _, pkg := range packages {
		publishable[pkg.Name] = pkg.Publishable
	}
	var failures []error
	for _, pkg := range packages {
		if !pkg.Publishable {
			continue
		}
		deps := append([]string(nil), pkg.Dependencies...)
		slices.Sort(deps)
		for _, dep := range deps {
			if isPublishable, isWorkspace := publishable[dep]; isWorkspace && !isPublishable {
				failures = append(failures, fmt.Errorf("publishable %s %s %s depends on local-only workspace %s %s", ecosystem, unit, pkg.Name, unit, dep))
			}
		}
	}
	return errors.Join(failures...)
}

// TopologicalOrder orders workspace package names so dependencies precede dependents.
func TopologicalOrder(nodes []string, deps map[string][]string) ([]string, error) {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(nodes))
	out := make([]string, 0, len(nodes))
	var visit func(string) error
	visit = func(node string) error {
		switch state[node] {
		case visiting:
			return fmt.Errorf("cyclic workspace dependency involving %s", node)
		case visited:
			return nil
		}
		state[node] = visiting
		for _, dep := range deps[node] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[node] = visited
		out = append(out, node)
		return nil
	}
	for _, node := range nodes {
		if err := visit(node); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// StaticAnalysisDefaultsForProject returns the first matching backend's static-analysis defaults
// for a project directory, considering declared package managers first and registered backends second.
func StaticAnalysisDefaultsForProject(root, projectPath string, manifest Config) (StaticAnalysisDefaults, bool, error) {
	var candidates []PackageManagerBackend
	if len(manifest.Workspace.PackageManagers) > 0 {
		declared, err := packageManagersForConfig(manifest)
		if err != nil {
			return StaticAnalysisDefaults{}, false, err
		}
		candidates = append(candidates, declared...)
	}
	packageManagerRegistry.RLock()
	registered := append([]PackageManagerBackend(nil), packageManagerRegistry.plugins...)
	packageManagerRegistry.RUnlock()
	seen := map[string]bool{}
	for _, plugin := range candidates {
		seen[plugin.ID()] = true
	}
	for _, plugin := range registered {
		if !seen[plugin.ID()] {
			candidates = append(candidates, plugin)
		}
	}
	for _, plugin := range candidates {
		defaults, ok, err := plugin.StaticAnalysisDefaults(root, projectPath)
		if err != nil {
			return StaticAnalysisDefaults{}, false, err
		}
		if ok {
			return defaults, true, nil
		}
	}
	return StaticAnalysisDefaults{}, false, nil
}

// Private helpers ------------------------------------------------------------

var packageManagerRegistry struct {
	sync.RWMutex
	plugins []PackageManagerBackend
}

func packageManagersForConfig(manifest Config) ([]PackageManagerBackend, error) {
	packageManagerRegistry.RLock()
	registered := make(map[string]PackageManagerBackend, len(packageManagerRegistry.plugins))
	for _, plugin := range packageManagerRegistry.plugins {
		registered[plugin.ID()] = plugin
	}
	packageManagerRegistry.RUnlock()

	plugins := make([]PackageManagerBackend, 0, len(manifest.Workspace.PackageManagers))
	ecosystems := make(map[string]string, len(manifest.Workspace.PackageManagers))
	var failures []error
	for _, id := range manifest.Workspace.PackageManagers {
		plugin, found := registered[id]
		if !found {
			failures = append(failures, fmt.Errorf("package manager plugin %q is not registered", id))
			continue
		}
		ecosystem := plugin.Ecosystem()
		if ecosystem == "" {
			failures = append(failures, fmt.Errorf("package manager plugin %q has no ecosystem", id))
			continue
		}
		if previous, conflict := ecosystems[ecosystem]; conflict {
			failures = append(failures, fmt.Errorf("package managers %q and %q conflict in ecosystem %q", previous, id, ecosystem))
			continue
		}
		ecosystems[ecosystem] = id
		plugins = append(plugins, plugin)
	}
	if err := errors.Join(failures...); err != nil {
		return nil, fmt.Errorf("resolve workspace package managers: %w", err)
	}
	return plugins, nil
}

func resolvePackageManagers(root string, manifest Config) ([]PackageManagerBackend, error) {
	if len(manifest.Workspace.PackageManagers) > 0 || manifest.Workspace.SchemaVersion == LegacySchemaVersion {
		return packageManagersForConfig(manifest)
	}
	packageManagerRegistry.RLock()
	registered := append([]PackageManagerBackend(nil), packageManagerRegistry.plugins...)
	packageManagerRegistry.RUnlock()

	targets := manifest.PublicationTargets()
	if len(targets) == 0 {
		return nil, nil
	}
	plugins := make([]PackageManagerBackend, 0, len(registered))
	ecosystems := make(map[string]string, len(registered))
	for _, plugin := range registered {
		if !backendMatchesTargets(root, plugin, targets) {
			continue
		}
		ecosystem := plugin.Ecosystem()
		if ecosystem == "" {
			continue
		}
		if _, exists := ecosystems[ecosystem]; exists {
			continue
		}
		ecosystems[ecosystem] = plugin.ID()
		plugins = append(plugins, plugin)
	}
	return plugins, nil
}

func backendMatchesTargets(root string, plugin PackageManagerBackend, targets []Template) bool {
	for _, target := range targets {
		if _, found, err := plugin.GetPackageMetadata(root, target); err == nil && found {
			return true
		}
		if _, ok, err := plugin.StaticAnalysisDefaults(root, target.Path); err == nil && ok {
			return true
		}
	}
	return false
}
