package backends

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cloudvoyant/premise/libs/core"
)

// Public API -----------------------------------------------------------------

// Bun implements npm-compatible package publication through the Bun CLI.
type Bun struct{}

// ID returns the package manager identifier used by premise.yaml.
func (Bun) ID() string { return "bun" }

// Ecosystem returns npm so incompatible npm package managers cannot coexist.
func (Bun) Ecosystem() string { return "npm" }

// GetPackageMetadata reads one direct package.json without applying release
// sequencing. Templates without a direct package are not handled by Bun.
func (Bun) GetPackageMetadata(root string, template core.Template) (core.PackageMetadata, bool, error) {
	directory, err := core.TemplateDirectory(root, template.Path)
	if err != nil {
		return core.PackageMetadata{}, false, err
	}
	pkg, found, err := core.ReadBunPackage(filepath.Join(directory, "package.json"))
	if err != nil || !found {
		return core.PackageMetadata{}, found, err
	}
	registry, err := bunPackageRegistry(pkg)
	if err != nil {
		return core.PackageMetadata{}, false, err
	}
	metadata := core.PackageMetadata{
		Name:           pkg.Name,
		Version:        pkg.Version,
		Path:           directory,
		PackageManager: "bun",
		Ecosystem:      "npm",
		Public:         !pkg.Private && pkg.PublishConfig.Access == "public",
		Publishable:    !pkg.Private && registry != nil,
	}
	if registry != nil {
		metadata.Registry = registry.String()
	}
	return metadata, true, nil
}

// IsPackagePublic reports whether a template has a public Bun package.
func (p Bun) IsPackagePublic(root string, template core.Template) (bool, error) {
	metadata, found, err := p.GetPackageMetadata(root, template)
	return found && metadata.Public, err
}

// ShouldPublishPackage reports whether a template has an eligible Bun package.
func (p Bun) ShouldPublishPackage(root string, template core.Template) (bool, error) {
	metadata, found, err := p.GetPackageMetadata(root, template)
	return found && metadata.Publishable, err
}

// ValidatePackage checks a template's Bun manifest and publication metadata.
// A missing direct package or a private template is allowed and will be skipped.
func (p Bun) ValidatePackage(root string, template core.Template) error {
	_, _, err := p.GetPackageMetadata(root, template)
	return err
}

// WillPublishOk checks package eligibility and its Mise task without publishing.
// Shared registry credentials are checked once by PublishPackages, not here.
func (Bun) WillPublishOk(ctx context.Context, root string, template core.Template, version, task string) (bool, error) {
	if _, err := core.ValidatePackagePublicationVersion(version, task); err != nil {
		return false, err
	}
	publication, found, err := preflightBunPackage(ctx, root, template, task, core.MiseTaskRunner{})
	if err != nil || !found {
		return false, err
	}
	exists, err := bunVersionExists(ctx, &http.Client{Timeout: 30 * time.Second}, publication.registry, publication.name, strings.TrimPrefix(version, "v"))
	return !exists, err
}

// PreflightPublication validates every Bun target before stable tagging.
func (Bun) PreflightPublication(ctx context.Context, root, version, task string) error {
	manifest, err := core.LoadManifest(filepath.Join(root, core.ManifestFilename))
	if err != nil {
		return fmt.Errorf("load Bun registry manifest: %w", err)
	}
	var failures []error
	if err := validateBunWorkspaceDependencies(root, manifest); err != nil {
		failures = append(failures, err)
	}
	pending := false
	for _, target := range manifest.PublicationTargets() {
		metadata, found, metadataErr := (Bun{}).GetPackageMetadata(root, target)
		if metadataErr != nil {
			failures = append(failures, fmt.Errorf("package target %s: %w", target.Name, metadataErr))
			continue
		}
		if !found || !metadata.Publishable {
			continue
		}
		ready, checkErr := (Bun{}).WillPublishOk(ctx, root, target, version, task)
		if checkErr != nil {
			failures = append(failures, fmt.Errorf("package target %s: %w", target.Name, checkErr))
			continue
		}
		if ready {
			pending = true
		}
	}
	if pending && os.Getenv("NODE_AUTH_TOKEN") == "" {
		failures = append(failures, errors.New("NODE_AUTH_TOKEN is required for Bun registry publication"))
	}
	return errors.Join(failures...)
}

// SupportsPackages reports that Bun publishes registry packages.
func (Bun) SupportsPackages() bool { return true }

// StaticAnalysisDefaults supplies Bun oxlint/oxfmt tools, fallback configs, and default hooks.
func (Bun) StaticAnalysisDefaults(root, projectPath string) (core.StaticAnalysisDefaults, bool, error) {
	dir := filepath.Join(root, filepath.FromSlash(projectPath))
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		if os.IsNotExist(err) {
			return core.StaticAnalysisDefaults{}, false, nil
		}
		return core.StaticAnalysisDefaults{}, false, err
	}
	if !directoryHasJSOrTSFiles(dir) {
		return core.StaticAnalysisDefaults{}, false, nil
	}
	fallback := map[string]string{}
	if !anyFileExists(dir, root, ".oxlintrc.json", "oxlint.json") {
		fallback[".oxlintrc.json"] = "{\n  \"rules\": {\n    \"complexity\": [\"warn\", { \"max\": 15 }]\n  }\n}\n"
	}
	if !anyFileExists(dir, root, ".oxfmtrc.json", "oxfmt.json") {
		fallback[".oxfmtrc.json"] = "{}\n"
	}
	lintCmd := "oxlint ."
	if _, err := os.Stat(filepath.Join(dir, "tsconfig.json")); err == nil {
		lintCmd = "oxlint . && bun x tsc --noEmit"
	}
	return core.StaticAnalysisDefaults{
		Tools: map[string]string{
			"npm:oxlint": "latest",
			"npm:oxfmt":  "latest",
		},
		FallbackFiles: fallback,
		Commands: map[string]string{
			"format":       "oxfmt --write .",
			"format:check": "oxfmt --check .",
			"lint":         lintCmd,
			"lint:fix":     "oxlint --fix .",
			"cyclo":        "oxlint --deny complexity .",
		},
	}, true, nil
}

// PublishPackages publishes every eligible Bun package after a complete preflight.
func (Bun) PublishPackages(ctx context.Context, root, version, task string, stdout, stderr io.Writer) error {
	return publishBunPackages(ctx, root, version, task, stdout, stderr)
}

// ReleaseWorkspace returns the repository root without additional preparation.
func (Bun) ReleaseWorkspace(_ context.Context, root string, _, _ io.Writer) (string, bool, error) {
	return root, false, nil
}

// CreateGoReleaserConfig returns no artifacts because Bun publishes registry packages.
func (Bun) CreateGoReleaserConfig(_ string, _ core.Config) (string, error) { return "", nil }

// ParseDependencies reads npm dependency sections into the common merge model.
func (Bun) ParseDependencies(manifest []byte) ([]core.Dependency, error) {
	pkg, err := parseBunPackageJSON(manifest)
	if err != nil {
		return nil, err
	}
	var dependencies []core.Dependency
	for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		raw, present := pkg[section]
		if !present {
			continue
		}
		values, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("package.json.%s must be an object", section)
		}
		for name, value := range values {
			version, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("package.json.%s.%s must be a string", section, name)
			}
			dependencies = append(dependencies, core.Dependency{Name: name, Scope: []string{section}, Version: version})
		}
	}
	return dependencies, nil
}

// WriteDependencies replaces dependency sections while retaining client identity,
// scripts, workspaces, and other package.json fields.
func (Bun) WriteDependencies(manifest []byte, dependencies []core.Dependency) ([]byte, error) {
	pkg, err := parseBunPackageJSON(manifest)
	if err != nil {
		return nil, err
	}
	for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		if _, exists := pkg[section]; exists {
			pkg[section] = map[string]any{}
		}
	}
	for _, dependency := range dependencies {
		if len(dependency.Scope) != 1 || !slices.Contains([]string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"}, dependency.Scope[0]) || dependency.Options != nil {
			return nil, fmt.Errorf("invalid npm dependency %s", dependency.Name)
		}
		section, ok := pkg[dependency.Scope[0]].(map[string]any)
		if !ok {
			section = map[string]any{}
			pkg[dependency.Scope[0]] = section
		}
		section[dependency.Name] = dependency.Version
	}
	output, err := json.MarshalIndent(pkg, "", "  ")
	return append(output, '\n'), err
}

func (Bun) ReleaseTools(string, core.Config) ([]string, error) { return nil, nil }
func (Bun) PublishesFromGitTag() bool                          { return false }

func (Bun) ManagedWorkspaceFiles() []string {
	return []string{"package.json", "bun.lock", "bun.lockb"}
}

func (Bun) PrepareGeneration(request core.PackageGenerationContext) ([]core.MergeEntry, error) {
	client, err := mergeBunWorkspaceConfig(request)
	if err != nil || client == nil {
		return nil, err
	}
	if err := ensureProjectIsInBunWorkspace(request, client); err != nil {
		return nil, err
	}
	if err := validateBunLocalDependencyPaths(request, "", client); err != nil {
		return nil, err
	}
	output, err := json.MarshalIndent(client, "", "  ")
	if err != nil {
		return nil, err
	}
	entries := []core.MergeEntry{request.RootEntry("package.json", append(output, '\n'))}
	return request.ResetLocks(entries, "bun.lock", "bun.lockb")
}

// Private helpers ------------------------------------------------------------

func mergeBunWorkspaceConfig(request core.PackageGenerationContext) (map[string]any, error) {
	selectedData, err := os.ReadFile(filepath.Join(request.Stage, "package.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	project, err := parseBunPackageJSON(selectedData)
	if err != nil {
		return nil, fmt.Errorf("selected package.json: %w", err)
	}
	if err := validateBunLocalDependencyPaths(request, request.ProjectPath, project); err != nil {
		return nil, err
	}
	shared := request.SharedFiles["package.json"]
	original := request.ClientFiles["package.json"]
	client, err := parseBunPackageJSON(original.Data)
	if err != nil {
		return nil, fmt.Errorf("client package.json: %w", err)
	}
	incoming, err := parseBunPackageJSON(shared.Data)
	if err != nil {
		return nil, fmt.Errorf("shared package.json: %w", err)
	}
	// Registry identity and registry-development membership are not client contributions.
	for _, key := range []string{"name", "version", "private", "workspaces"} {
		delete(incoming, key)
	}
	if !original.Present {
		name := request.WorkspaceName
		if name == "" {
			name = filepath.Base(request.WorkspaceRoot)
		}
		client = map[string]any{"name": name, "private": true, "workspaces": []any{"apps/*", "libs/*"}}
	}
	clientData, err := json.Marshal(client)
	if err != nil {
		return nil, err
	}
	merged, err := core.MergeManifestDependencies(Bun{}, "package.json", shared.Data, clientData, request.ResolveConflict)
	if err != nil {
		return nil, err
	}
	for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		delete(incoming, section)
	}
	incomingData, err := json.Marshal(incoming)
	if err != nil {
		return nil, err
	}
	output, err := core.MergeJSON("package.json", incomingData, merged, request.ResolveConflict)
	if err != nil {
		return nil, err
	}
	return parseBunPackageJSON(output)
}

func ensureProjectIsInBunWorkspace(request core.PackageGenerationContext, client map[string]any) error {
	patterns, err := readBunWorkspacePatterns(client)
	if err != nil {
		return err
	}
	explicit := slices.Contains(patterns, request.ProjectPath) || slices.Contains(patterns, "./"+request.ProjectPath)
	covered := false
	for _, pattern := range patterns {
		negative := strings.HasPrefix(pattern, "!")
		raw := strings.TrimPrefix(pattern, "!")
		if err := request.ValidateLocalPath("", raw); err != nil {
			return err
		}
		matches, err := request.MatchesProject(raw)
		if err != nil {
			return err
		}
		// Bun's dir/** exclusion also removes dir itself.
		if negative && strings.HasSuffix(raw, "/**") && strings.TrimSuffix(raw, "/**") == request.ProjectPath {
			matches = true
		}
		if matches {
			if negative && !explicit {
				return fmt.Errorf("package.json.workspaces excludes generated project %s with %q", request.ProjectPath, pattern)
			}
			covered = true
		}
	}
	if !covered {
		patterns = append(patterns, request.ProjectPath)
		values := make([]any, len(patterns))
		for i, pattern := range patterns {
			values[i] = pattern
		}
		if object, ok := client["workspaces"].(map[string]any); ok {
			object["packages"] = values
		} else {
			client["workspaces"] = values
		}
	}
	return nil
}

func bunPackageRegistry(pkg core.BunPackage) (*url.URL, error) {
	if pkg.Private {
		return nil, nil
	}
	if pkg.PublishConfig.Registry == "" {
		if pkg.PublishConfig.Access != "" {
			return nil, fmt.Errorf("Bun package %s has publication access but no registry", pkg.Name)
		}
		return nil, nil
	}
	registry, err := url.Parse(pkg.PublishConfig.Registry)
	if err != nil || registry.Host == "" || registry.Scheme != "https" || registry.RawQuery != "" || registry.Fragment != "" || registry.User != nil || strings.ContainsAny(registry.Host+registry.Path, "\r\n") {
		return nil, fmt.Errorf("Bun package %s has invalid HTTPS registry %q", pkg.Name, pkg.PublishConfig.Registry)
	}
	return registry, nil
}

func preflightBunPackage(ctx context.Context, root string, template core.Template, task string, runner core.MiseTaskRunner) (bunPublishTarget, bool, error) {
	metadata, found, err := (Bun{}).GetPackageMetadata(root, template)
	if err != nil || !found || !metadata.Publishable {
		return bunPublishTarget{}, false, err
	}
	registry, err := url.Parse(metadata.Registry)
	if err != nil {
		return bunPublishTarget{}, false, fmt.Errorf("parse Bun package %s registry: %w", metadata.Name, err)
	}
	exists, err := runner.TaskExists(ctx, metadata.Path, task)
	if err != nil {
		return bunPublishTarget{}, false, fmt.Errorf("inspect Bun package %s task %s: %w", metadata.Name, task, err)
	}
	if !exists {
		return bunPublishTarget{}, false, fmt.Errorf("Bun package %s does not define task %s", metadata.Name, task)
	}
	return bunPublishTarget{directory: metadata.Path, name: metadata.Name, registry: registry}, true, nil
}

type bunPublishTarget struct {
	directory string
	name      string
	registry  *url.URL
	exists    bool
}

func bunVersionExists(ctx context.Context, client *http.Client, registry *url.URL, name, version string) (bool, error) {
	token := strings.TrimSpace(os.Getenv("NODE_AUTH_TOKEN"))
	endpoint := *registry
	basePath := strings.TrimSuffix(endpoint.Path, "/")
	escapedBasePath := strings.TrimSuffix(endpoint.EscapedPath(), "/")
	endpoint.Path = basePath + "/" + name + "/" + version
	endpoint.RawPath = escapedBasePath + "/" + url.PathEscape(name) + "/" + url.PathEscape(version)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return false, fmt.Errorf("build Bun registry request for %s %s: %w", name, version, err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return false, fmt.Errorf("check Bun package %s version %s: %w", name, version, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return true, nil
	}
	// Some registries (including GCP Artifact Registry for scoped packages)
	// reject /<pkg>/<version> and serve version metadata on the packument /<pkg>.
	if response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusMethodNotAllowed {
		return bunVersionExistsInPackument(ctx, client, registry, name, version, token)
	}
	return false, fmt.Errorf("check Bun package %s version %s: registry returned HTTP %d", name, version, response.StatusCode)
}

func bunVersionExistsInPackument(ctx context.Context, client *http.Client, registry *url.URL, name, version, token string) (bool, error) {
	endpoint := *registry
	basePath := strings.TrimSuffix(endpoint.Path, "/")
	escapedBasePath := strings.TrimSuffix(endpoint.EscapedPath(), "/")
	endpoint.Path = basePath + "/" + name
	endpoint.RawPath = escapedBasePath + "/" + url.PathEscape(name)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return false, fmt.Errorf("build Bun packument request for %s: %w", name, err)
	}
	request.Header.Set("Accept", "application/vnd.npm.install-v1+json, application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return false, fmt.Errorf("check Bun packument %s: %w", name, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false, fmt.Errorf("check Bun package %s version %s: registry returned HTTP %d", name, version, response.StatusCode)
	}
	var packument struct {
		Versions map[string]json.RawMessage `json:"versions"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&packument); err != nil {
		return false, fmt.Errorf("decode Bun packument for %s: %w", name, err)
	}
	_, exists := packument.Versions[version]
	return exists, nil
}

func validateBunWorkspaceDependencies(root string, manifest core.Config) error {
	var packages []core.WorkspacePackage
	for _, target := range manifest.PublicationTargets() {
		directory, err := core.TemplateDirectory(root, target.Path)
		if err != nil {
			continue
		}
		pkg, found, err := core.ReadBunPackage(filepath.Join(directory, "package.json"))
		if err != nil || !found {
			continue
		}
		registry, regErr := bunPackageRegistry(pkg)
		deps := make([]string, 0, len(pkg.Dependencies))
		for dep := range pkg.Dependencies {
			deps = append(deps, dep)
		}
		packages = append(packages, core.WorkspacePackage{
			Name:         pkg.Name,
			Publishable:  !pkg.Private && regErr == nil && registry != nil,
			Dependencies: deps,
		})
	}
	return core.ValidateWorkspaceDependencies("Bun", "package", packages)
}

func sortBunPublishTargets(targets []bunPublishTarget) ([]bunPublishTarget, error) {
	byName := make(map[string]bunPublishTarget, len(targets))
	order := make([]string, 0, len(targets))
	deps := make(map[string][]string, len(targets))
	for _, target := range targets {
		byName[target.name] = target
		order = append(order, target.name)
	}
	for _, target := range targets {
		pkg, found, err := core.ReadBunPackage(filepath.Join(target.directory, "package.json"))
		if err != nil || !found {
			continue
		}
		for dep := range pkg.Dependencies {
			if _, ok := byName[dep]; ok && dep != target.name {
				deps[target.name] = append(deps[target.name], dep)
			}
		}
		slices.Sort(deps[target.name])
	}
	sortedNames, err := core.TopologicalOrder(order, deps)
	if err != nil {
		return nil, fmt.Errorf("order Bun workspace packages: %w", err)
	}
	out := make([]bunPublishTarget, 0, len(sortedNames))
	for _, name := range sortedNames {
		out = append(out, byName[name])
	}
	return out, nil
}

func publishBunPackages(ctx context.Context, root, version, task string, stdout, stderr io.Writer) (resultErr error) {
	version, err := core.ValidatePackagePublicationVersion(version, task)
	if err != nil {
		return err
	}
	manifest, err := core.LoadManifest(filepath.Join(root, core.ManifestFilename))
	if err != nil {
		return fmt.Errorf("load Bun registry manifest: %w", err)
	}
	var publications []bunPublishTarget
	var failures []error
	if err := validateBunWorkspaceDependencies(root, manifest); err != nil {
		failures = append(failures, err)
	}
	preflight := core.MiseTaskRunner{Stderr: stderr}
	client := &http.Client{Timeout: 30 * time.Second}
	for _, target := range manifest.PublicationTargets() {
		publication, ready, err := preflightBunPackage(ctx, root, target, task, preflight)
		if err != nil {
			failures = append(failures, fmt.Errorf("package target %s: %w", target.Name, err))
			continue
		}
		if !ready {
			fmt.Fprintf(stdout, "skip: %s Bun registry publication disabled\n", target.Name)
			continue
		}
		exists, err := bunVersionExists(ctx, client, publication.registry, publication.name, strings.TrimPrefix(version, "v"))
		if err != nil {
			failures = append(failures, fmt.Errorf("package target %s: %w", target.Name, err))
			continue
		}
		publication.exists = exists
		publications = append(publications, publication)
	}
	pending := false
	for _, publication := range publications {
		if publication.exists {
			fmt.Fprintf(stdout, "skip: %s %s already published\n", publication.name, strings.TrimPrefix(version, "v"))
		} else {
			pending = true
		}
	}
	if pending && os.Getenv("NODE_AUTH_TOKEN") == "" {
		failures = append(failures, errors.New("NODE_AUTH_TOKEN is required for Bun registry publication"))
	}
	if err := errors.Join(failures...); err != nil {
		return fmt.Errorf("Bun publication preflight: %w", err)
	}
	if !pending {
		return nil
	}
	publications, err = sortBunPublishTargets(publications)
	if err != nil {
		return fmt.Errorf("Bun publication preflight: %w", err)
	}

	// Reuse credentials within a registry, but do not expose a different
	// registry's auth line to a package's publish task.
	configs := make(map[string]string)
	defer func() {
		for _, path := range configs {
			if err := os.Remove(path); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove npm credentials: %w", err))
			}
		}
	}()
	token := os.Getenv("NODE_AUTH_TOKEN")
	for _, publication := range publications {
		key := bunRegistryAuthScope(publication.registry)
		if _, exists := configs[key]; exists {
			continue
		}
		configPath, err := writeBunCredentials(key, token)
		if err != nil {
			return err
		}
		configs[key] = configPath
	}
	publisher := core.MiseTaskRunner{Stdout: stdout, Stderr: stderr}
	for _, publication := range publications {
		if publication.exists {
			continue
		}
		configPath := configs[bunRegistryAuthScope(publication.registry)]
		fmt.Fprintf(stdout, "%s: %s %s\n", task, publication.name, version)
		if err := publisher.Run(ctx, publication.directory, []string{
			"PREMISE_PUBLISH_VERSION=" + version,
			"NPM_CONFIG_USERCONFIG=" + configPath,
		}, "run", task); err != nil {
			return fmt.Errorf("publish Bun package %s: %w", publication.name, err)
		}
	}
	return nil
}

func bunRegistryAuthScope(registry *url.URL) string {
	path := registry.Path
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return "//" + strings.ToLower(registry.Host) + path
}

func writeBunCredentials(scope, token string) (string, error) {
	config, err := os.CreateTemp("", "premise-npmrc-*")
	if err != nil {
		return "", fmt.Errorf("create npm credentials: %w", err)
	}
	path := config.Name()
	if err := config.Chmod(0o600); err != nil {
		config.Close()
		os.Remove(path)
		return "", fmt.Errorf("secure npm credentials: %w", err)
	}
	_, writeErr := fmt.Fprintf(config, "%s:_authToken=%s\n", scope, token)
	closeErr := config.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("write npm credentials: %w", err)
	}
	return path, nil
}

func directoryHasJSOrTSFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "node_modules" || name == "dist" || name == "build" || name == ".svelte-kit" {
				return filepath.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func parseBunPackageJSON(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return map[string]any{}, nil
	}
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if value == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err == io.EOF {
		return value, nil
	} else if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("unexpected content after JSON object")
}

func readBunWorkspacePatterns(value map[string]any) ([]string, error) {
	raw, exists := value["workspaces"]
	if !exists {
		return nil, nil
	}
	if object, ok := raw.(map[string]any); ok {
		raw = object["packages"]
	}
	entries, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("package.json.workspaces must be an array or an object with a packages array")
	}
	patterns := make([]string, 0, len(entries))
	for _, entry := range entries {
		pattern, ok := entry.(string)
		if !ok || pattern == "" {
			return nil, fmt.Errorf("package.json.workspaces entries must be nonempty strings")
		}
		patterns = append(patterns, pattern)
	}
	return patterns, nil
}

func validateBunLocalDependencyPaths(request core.PackageGenerationContext, base string, pkg map[string]any) error {
	for _, field := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
		dependencies, _ := pkg[field].(map[string]any)
		for _, raw := range dependencies {
			value, ok := raw.(string)
			if !ok {
				continue
			}
			for _, prefix := range []string{"file:", "link:", "workspace:"} {
				if !strings.HasPrefix(value, prefix) {
					continue
				}
				path := strings.TrimPrefix(value, prefix)
				if prefix == "workspace:" && !strings.HasPrefix(path, ".") && !filepath.IsAbs(path) {
					continue
				}
				if err := request.ValidateLocalPath(base, path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
