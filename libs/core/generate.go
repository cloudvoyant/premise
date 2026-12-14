package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// -----------------------------------------------------------------------------
// Types
// -----------------------------------------------------------------------------

type Questionnaire interface {
	Ask([]Question) (map[string]string, error)
}

type GenerateOptions struct {
	Questionnaire    Questionnaire
	ConflictResolver MergeConflictResolver
}

// GenerateParameters contains roots and choices resolved for one generated project.
type GenerateParameters struct {
	ProjectPaths               []string
	WorkspaceName              string
	PackageManagers            []string
	RegistryRoot               string
	RegistryWorkspaceFiles     []string
	RegistryWorkspaceInitFiles []string
	TemplateRoot               string
	ClientRepoRoot             string
	ProjectPath                string
	Substitutions              map[string]string
	TemplateKind               string
	RegistryIdentity           string
	TemplateIdentity           string
	ResolveConflict            MergeConflictResolver
}

// GeneratePlan is the complete, prepared generation. Its staging paths are
// private so callers can only publish a plan through ApplyGeneratePlan.
type GeneratePlan struct {
	// Entries contains registry-root files resolved against the client workspace
	// root. The selected template is staged separately for its apps/ or libs/
	// destination and never participates in these root-file conflicts.
	Entries []MergeEntry
	Root    PathValue
	Mise    MiseMergeResult

	workspaceRoot string
	projectPath   string
	destination   string
	stage         string
	selectedStage string
	templateKind  string
	rootBackups   []MergeEntry
	nativeRoots   map[string]PathValue
}

// Public API -----------------------------------------------------------------

func Generate(ctx context.Context, cwd, selector string, options GenerateOptions, output io.Writer) error {
	if output == nil {
		output = io.Discard
	}
	if options.Questionnaire == nil {
		return errors.New("generate questionnaire is required")
	}
	workspaceRoot, workspaceManifestPath, err := FindManifest(cwd)
	if err != nil {
		return err
	}
	workspaceManifest, err := LoadManifest(workspaceManifestPath)
	if err != nil {
		return err
	}
	rawWorkspaceManifest, err := loadRawManifest(workspaceManifestPath)
	if err != nil {
		return err
	}

	fmt.Fprintf(output, "Resolving template source %s...\n", selector)
	started := time.Now()
	sourceRoot, selection, err := ResolveTemplateSource(ctx, workspaceRoot, selector)
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "Resolved template source (%s)\n", time.Since(started).Round(time.Millisecond))
	templateManifestPath := filepath.Join(sourceRoot, ManifestFilename)
	templateManifest, err := LoadManifest(templateManifestPath)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("template source %q does not contain %s; choose a Premise template repository or run `pm init` in that directory", sourceRoot, ManifestFilename)
	}
	if err != nil {
		return fmt.Errorf("load template manifest: %w", err)
	}
	template, err := templateManifest.FindTemplate(selection.Name)
	if err != nil {
		return err
	}
	answers, err := options.Questionnaire.Ask(template.Questions)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(answers["name"])
	if err := ValidateProjectName(name); err != nil {
		return fmt.Errorf("project name: %w", err)
	}
	answers["name"] = name

	projectDirectory, err := KindDirectory(template.Kind)
	if err != nil {
		return err
	}
	source, err := TemplateDirectory(sourceRoot, template.Path)
	if err != nil {
		return err
	}
	relativeDestination := filepath.Join(projectDirectory, name)
	destination := filepath.Join(workspaceRoot, relativeDestination)
	replacements, err := ResolveSubstitutions(template, answers)
	if err != nil {
		return err
	}
	if templateManifest.TemplateRegistry == nil {
		return fmt.Errorf("template source %q does not configure template_registry", sourceRoot)
	}
	packageDeclaration, err := resolveGeneratedPackage(template.Package, replacements, answers)
	if err != nil {
		return err
	}
	fmt.Fprintln(output, "Staging generated candidate...")
	started = time.Now()
	managers := append([]string(nil), workspaceManifest.Workspace.PackageManagers...)
	for _, manager := range templateManifest.Workspace.PackageManagers {
		if !slices.Contains(managers, manager) {
			managers = append(managers, manager)
		}
	}
	projectPaths := make([]string, 0, len(workspaceManifest.Workspace.Projects))
	for _, project := range workspaceManifest.Workspace.Projects {
		projectPaths = append(projectPaths, project.Path)
	}
	plan, err := BuildGeneratePlan(GenerateParameters{
		ProjectPaths:               projectPaths,
		WorkspaceName:              workspaceManifest.Workspace.Name,
		PackageManagers:            managers,
		RegistryRoot:               sourceRoot,
		RegistryWorkspaceFiles:     templateManifest.TemplateRegistry.WorkspaceFiles,
		RegistryWorkspaceInitFiles: templateManifest.TemplateRegistry.WorkspaceInitFiles,
		TemplateRoot:               source,
		ClientRepoRoot:             workspaceRoot,
		ProjectPath:                relativeDestination,
		Substitutions:              replacements,
		TemplateIdentity:           selector,
		TemplateKind:               template.Kind,
		RegistryIdentity:           selection.Source,
		ResolveConflict:            options.ConflictResolver,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "Staged generated candidate (%s)\n", time.Since(started).Round(time.Millisecond))
	for _, notice := range plan.Mise.Notices {
		fmt.Fprintf(output, "- %s\n", notice)
	}
	if err := ApplyGeneratePlan(ctx, plan, output); err != nil {
		return err
	}

	projectName := name
	if template.Kind == "e2e" {
		for _, existing := range workspaceManifest.Workspace.Projects {
			if existing.Name == projectName {
				projectName = "e2e-" + projectName
				break
			}
		}
	}
	project := Project{
		Name:     projectName,
		Template: selector,
		Version:  template.Version,
		CI:       template.CI,
		Path:     filepath.ToSlash(relativeDestination),
		Package:  packageDeclaration,
	}
	if err := recordGeneratedProject(&rawWorkspaceManifest, workspaceManifest, templateManifest.Workspace.PackageManagers, project); err != nil {
		return errors.Join(err, removeGeneratedDestination(destination), plan.rollbackRoot())
	}
	if err := SaveManifest(workspaceManifestPath, rawWorkspaceManifest); err != nil {
		return errors.Join(err, removeGeneratedDestination(destination), plan.rollbackRoot())
	}
	plan.rootBackups = nil
	fmt.Fprintf(output, "Generated %s %s from %s at %s\n", template.Kind, name, selector, relativeDestination)
	return nil
}

// BuildGeneratePlan validates and prepares a generation without creating the
// project destination. The returned plan owns private staging paths until
// ApplyGeneratePlan.
func BuildGeneratePlan(request GenerateParameters) (*GeneratePlan, error) {
	workspaceRoot, destination, err := validateGenerationTarget(request)
	if err != nil {
		return nil, err
	}
	sources, err := validateGenerationSources(request, destination)
	if err != nil {
		return nil, err
	}
	stages, err := createGenerationStages(destination)
	if err != nil {
		return nil, err
	}
	plan := &GeneratePlan{
		workspaceRoot: workspaceRoot,
		projectPath:   filepath.Clean(request.ProjectPath),
		destination:   destination,
		stage:         stages.stage,
		selectedStage: stages.selectedStage,
		templateKind:  request.TemplateKind,
	}
	keepStages := false
	defer func() {
		if !keepStages {
			_ = plan.close()
		}
	}()

	if err := copyTree(sources.templateRoot, plan.selectedStage, literalReplacer(request.Substitutions)); err != nil {
		return nil, fmt.Errorf("stage selected template: %w", err)
	}
	if err := buildGenerationEntries(plan, sources, request); err != nil {
		return nil, err
	}
	keepStages = true
	return plan, nil
}

// ApplyGeneratePlan validates a prepared generation and publishes it with a
// final same-filesystem rename; only that rename is atomic.
func ApplyGeneratePlan(ctx context.Context, plan *GeneratePlan, output io.Writer) (err error) {
	if plan == nil || plan.stage == "" {
		return errors.New("generation plan is nil or already executed")
	}
	if output == nil {
		output = io.Discard
	}
	published := false
	defer func() {
		cleanupErr := plan.close()
		if cleanupErr == nil {
			return
		}
		if published {
			if rollbackErr := os.RemoveAll(plan.destination); rollbackErr != nil {
				cleanupErr = errors.Join(cleanupErr, fmt.Errorf("rollback generation destination: %w", rollbackErr))
			}
			cleanupErr = errors.Join(cleanupErr, plan.rollbackRoot())
		}
		err = errors.Join(err, cleanupErr)
	}()

	if err = materializeGeneratePlan(plan, plan.stage); err != nil {
		return err
	}
	if err = validateGeneratePlanToolChanges(ctx, plan, output); err != nil {
		return err
	}
	if err = validateGeneratePlanCandidate(ctx, plan, output); err != nil {
		return err
	}
	if _, statErr := os.Lstat(plan.destination); statErr == nil {
		return fmt.Errorf("destination %s already exists", plan.destination)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect generation destination: %w", statErr)
	}
	if err = plan.publishRoot(); err != nil {
		return err
	}
	if err = os.Rename(plan.stage, plan.destination); err != nil {
		return errors.Join(fmt.Errorf("commit generation: %w", err), plan.rollbackRoot())
	}
	plan.stage = ""
	published = true
	return nil
}

// Private helpers ------------------------------------------------------------

type generationSources struct {
	registryRoot string
	templateRoot string
}

type generationStages struct {
	stage         string
	selectedStage string
}

func resolveGeneratedPackage(declaration *PackageDeclaration, replacements, answers map[string]string) (*PackageDeclaration, error) {
	publicAnswer, hasPublicAnswer := answers["package.public"]
	if declaration == nil && !hasPublicAnswer {
		return nil, nil
	}
	resolved := PackageDeclaration{}
	if declaration != nil {
		resolved = *declaration
	}
	if hasPublicAnswer {
		public, err := strconv.ParseBool(publicAnswer)
		if err != nil {
			return nil, fmt.Errorf("package.public must be true or false")
		}
		resolved.Public = &public
	}
	if replacer := literalReplacer(replacements); replacer != nil {
		resolved.Main = replacer.Replace(resolved.Main)
		resolved.Binary = replacer.Replace(resolved.Binary)
	}
	if err := validatePackageDeclaration(&resolved); err != nil {
		return nil, fmt.Errorf("generated package: %w", err)
	}
	return &resolved, nil
}

func validateGenerationTarget(request GenerateParameters) (string, string, error) {
	if request.ClientRepoRoot == "" {
		return "", "", errors.New("client repository root is required")
	}
	clientRoot, err := filepath.Abs(request.ClientRepoRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve client repository root: %w", err)
	}
	if info, err := os.Stat(clientRoot); err != nil {
		return "", "", fmt.Errorf("inspect client repository root: %w", err)
	} else if !info.IsDir() {
		return "", "", fmt.Errorf("client repository root %s is not a directory", clientRoot)
	}
	clientRoot, err = filepath.EvalSymlinks(clientRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve client repository root: %w", err)
	}
	if request.ProjectPath == "" {
		return "", "", errors.New("project path is required")
	}
	if filepath.IsAbs(request.ProjectPath) {
		return "", "", errors.New("project path must be relative")
	}
	destination := filepath.Join(clientRoot, request.ProjectPath)
	if !inside(clientRoot, destination) {
		return "", "", fmt.Errorf("project path %q escapes client repository root", request.ProjectPath)
	}
	if _, err := os.Lstat(destination); err == nil {
		return "", "", fmt.Errorf("destination %s already exists", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("inspect generation destination: %w", err)
	}
	resolvedDestination, err := resolveFuturePath(destination)
	if err != nil {
		return "", "", fmt.Errorf("resolve generation destination: %w", err)
	}
	if !inside(clientRoot, resolvedDestination) {
		return "", "", fmt.Errorf("project path %q escapes client repository root", request.ProjectPath)
	}
	return clientRoot, resolvedDestination, nil
}

func validateGenerationSources(request GenerateParameters, destination string) (generationSources, error) {
	if request.TemplateRoot == "" {
		return generationSources{}, errors.New("template root is required")
	}
	templateRoot, err := filepath.Abs(request.TemplateRoot)
	if err != nil {
		return generationSources{}, fmt.Errorf("resolve template root: %w", err)
	}
	if info, err := os.Stat(templateRoot); err != nil {
		return generationSources{}, fmt.Errorf("inspect template root: %w", err)
	} else if !info.IsDir() {
		return generationSources{}, fmt.Errorf("template root %s is not a directory", templateRoot)
	}
	templateRoot, err = filepath.EvalSymlinks(templateRoot)
	if err != nil {
		return generationSources{}, fmt.Errorf("resolve template root: %w", err)
	}

	sources := generationSources{templateRoot: templateRoot}
	if request.RegistryRoot != "" {
		sources.registryRoot, err = filepath.Abs(request.RegistryRoot)
		if err != nil {
			return generationSources{}, fmt.Errorf("resolve registry root: %w", err)
		}
		if info, err := os.Stat(sources.registryRoot); err != nil {
			return generationSources{}, fmt.Errorf("inspect registry root: %w", err)
		} else if !info.IsDir() {
			return generationSources{}, fmt.Errorf("registry root %s is not a directory", sources.registryRoot)
		}
		sources.registryRoot, err = filepath.EvalSymlinks(sources.registryRoot)
		if err != nil {
			return generationSources{}, fmt.Errorf("resolve registry root: %w", err)
		}
	}
	if inside(sources.templateRoot, destination) {
		return generationSources{}, fmt.Errorf("generation destination %s is inside source %s", destination, sources.templateRoot)
	}
	return sources, nil
}

func createGenerationStages(destination string) (generationStages, error) {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return generationStages{}, fmt.Errorf("create generation destination parent: %w", err)
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".premise-stage-*")
	if err != nil {
		return generationStages{}, fmt.Errorf("create generation staging directory: %w", err)
	}
	selectedStage, err := os.MkdirTemp("", "premise-selected-*")
	if err != nil {
		_ = os.RemoveAll(stage)
		return generationStages{}, fmt.Errorf("create selected template staging directory: %w", err)
	}
	return generationStages{stage: stage, selectedStage: selectedStage}, nil
}

// resolveFuturePath resolves symlinks in the existing portion of a path while
// preserving the not-yet-created suffix. This keeps a project path inside the
// client repository even when one of its parent directories is a symlink.
func resolveFuturePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var suffix []string
	probe := absolute
	for {
		if _, err := os.Lstat(probe); err == nil {
			resolved, err := filepath.EvalSymlinks(probe)
			if err != nil {
				return "", err
			}
			for index := len(suffix) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, suffix[index])
			}
			return resolved, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", errors.New("no existing parent directory")
		}
		suffix = append(suffix, filepath.Base(probe))
		probe = parent
	}
}

func buildGenerationEntries(plan *GeneratePlan, sources generationSources, request GenerateParameters) error {
	shared, err := readSharedValues(sources.registryRoot, request.RegistryWorkspaceFiles, literalReplacer(request.Substitutions))
	if err != nil {
		return err
	}
	initial, err := readSharedValues(sources.registryRoot, request.RegistryWorkspaceInitFiles, literalReplacer(request.Substitutions))
	if err != nil {
		return err
	}
	for path, value := range initial {
		if _, duplicate := shared[path]; duplicate {
			return fmt.Errorf("workspace file %s is declared for both initialization and merging", path)
		}
		shared[path] = value
	}
	selectedInfo, err := os.Stat(plan.selectedStage)
	if err != nil {
		return fmt.Errorf("inspect selected template stage: %w", err)
	}
	plan.Root = PathValue{Present: true, Kind: "dir", Mode: selectedInfo.Mode().Perm()}
	if err := buildPackageManagerManifestUpdatePlan(plan, request, shared); err != nil {
		return err
	}
	paths := unionPathKeys(shared, nil)
	client, err := readClientRootValues(plan.workspaceRoot, paths)
	if err != nil {
		return err
	}
	registryIdentity := request.RegistryIdentity
	if registryIdentity == "" {
		registryIdentity = request.TemplateIdentity
	}
	if registryIdentity == "" {
		registryIdentity = filepath.Base(sources.templateRoot)
	}
	for _, path := range paths {
		_, initialize := initial[path]
		if _, owned := plan.nativeRoots[path]; owned {
			if initialize {
				return fmt.Errorf("managed workspace file %s must use workspace_files so dependencies can merge", path)
			}
			continue
		}
		sharedValue := shared[path]
		clientValue, clientOK := client[path]
		if initialize && clientOK {
			continue
		}
		sharedValue.Present = true
		clientValue.Present = clientOK
		entry := MergeEntry{Path: path, Shared: sharedValue, Selected: clientValue}
		switch {
		case !clientOK:
			entry.Output = clonePathValue(sharedValue)
			entry.Strategy = MergeStrategyCopy
		case samePathValue(sharedValue, clientValue):
			entry.Output = clonePathValue(clientValue)
			entry.Strategy = MergeStrategyEqual
		default:
			conflict := MergeConflict{Path: path, Key: path, Kind: pathKind(sharedValue, clientValue), Shared: describePathValue(sharedValue), Selected: describePathValue(clientValue)}
			switch {
			case path == "mise.toml" && sharedValue.Kind == "file" && clientValue.Kind == "file":
				result, err := mergeTierOneMise(&entry, sharedValue, clientValue, request.TemplateKind, registryIdentity, request.ResolveConflict)
				if err != nil {
					return err
				}
				plan.Mise = result
			case isOrderedMergePath(path) && sharedValue.Kind == "file" && clientValue.Kind == "file":
				if err := mergeTierTwoLines(&entry, sharedValue, clientValue, request.ResolveConflict); err != nil {
					return err
				}
			default:
				if err := mergeTierThreeWholeFile(&entry, conflict, request.ResolveConflict); err != nil {
					return err
				}
			}
		}
		plan.Entries = append(plan.Entries, entry)
	}
	return nil
}

func (plan *GeneratePlan) close() error {
	var failures []error
	if plan.stage != "" {
		failures = append(failures, os.RemoveAll(plan.stage))
		plan.stage = ""
	}
	if plan.selectedStage != "" {
		failures = append(failures, os.RemoveAll(plan.selectedStage))
		plan.selectedStage = ""
	}
	return errors.Join(failures...)
}

func validateGeneratePlanToolChanges(ctx context.Context, plan *GeneratePlan, output io.Writer) error {
	if output == nil {
		output = io.Discard
	}
	for _, change := range plan.Mise.ToolChanges {
		fmt.Fprintf(output, "Validating tool %s %v -> %v...\n", change.Name, change.From, change.To)
		candidate, err := os.MkdirTemp("", "premise-tool-preflight-*")
		if err != nil {
			return fmt.Errorf("create %s tool preflight: %w", change.Name, err)
		}
		failure := func() error {
			defer func() { _ = os.RemoveAll(candidate) }()
			if err := prepareWorkspaceCandidate(plan, candidate, false); err != nil {
				return err
			}
			if err := updateMiseTool(filepath.Join(candidate, "mise.toml"), change.Name, change.To); err != nil {
				return err
			}
			label := fmt.Sprintf("tool %s %v -> %v", change.Name, change.From, change.To)
			if err := validateWorkspaceCandidateContracts(ctx, candidate, plan.projectPath, plan.templateKind, label, output); err != nil {
				return fmt.Errorf("tool update %s %v -> %v failed: %w", change.Name, change.From, change.To, err)
			}
			return nil
		}()
		if failure != nil {
			return failure
		}
	}
	return nil
}

func validateGeneratePlanCandidate(ctx context.Context, plan *GeneratePlan, output io.Writer) error {
	if output == nil {
		output = io.Discard
	}
	fmt.Fprintln(output, "Validating generated candidate...")
	candidate, err := os.MkdirTemp("", "premise-candidate-validation-*")
	if err != nil {
		return fmt.Errorf("create generated candidate validation copy: %w", err)
	}
	defer os.RemoveAll(candidate)
	if err := prepareWorkspaceCandidate(plan, candidate, true); err != nil {
		return fmt.Errorf("prepare generated workspace candidate: %w", err)
	}
	if err := validateWorkspaceCandidateContracts(ctx, candidate, plan.projectPath, plan.templateKind, "generated candidate", output); err != nil {
		return fmt.Errorf("generated candidate validation failed: %w", err)
	}
	return plan.capturePackageManagerManifestUpdates(candidate)
}

func prepareWorkspaceCandidate(plan *GeneratePlan, candidate string, mergedRoot bool) error {
	if err := copyGenerationWorkspace(plan.workspaceRoot, candidate); err != nil {
		return err
	}
	if err := materializeRootEntries(plan.Entries, candidate, !mergedRoot); err != nil {
		return err
	}
	project := filepath.Join(candidate, plan.projectPath)
	if !inside(candidate, project) {
		return fmt.Errorf("candidate project path escapes workspace: %s", plan.projectPath)
	}
	return copyTree(plan.stage, project, nil)
}

func validateWorkspaceCandidateContracts(ctx context.Context, candidate, projectPath, kind, label string, output io.Writer) error {
	rootMise := filepath.Join(candidate, "mise.toml")
	if data, err := os.ReadFile(rootMise); err == nil {
		config, err := ExtractMiseConfig("generated workspace", data)
		if err != nil {
			return err
		}
		tasks, err := ContractTasks(kind)
		if err != nil {
			return err
		}
		complete := true
		for _, task := range tasks {
			if _, ok := config.Tasks[task]; !ok {
				complete = false
				break
			}
		}
		if complete {
			if err := runGenerationTemplateContracts(ctx, candidate, kind, label+" workspace", output); err != nil {
				return err
			}
		} else {
			if err := runGenerationMiseCommand(ctx, candidate, label+" workspace", output, "install"); err != nil {
				return err
			}
			if _, declared := config.Tasks["install"]; declared {
				if err := runGenerationMiseCommand(ctx, candidate, label+" workspace", output, "run", "install"); err != nil {
					return err
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	project := filepath.Join(candidate, projectPath)
	return runGenerationTemplateContractsWithCeiling(ctx, project, kind, label+" project", candidate, output)
}

func materializeGeneratePlan(plan *GeneratePlan, destination string) error {
	if err := copyTree(plan.selectedStage, destination, nil); err != nil {
		return fmt.Errorf("materialize selected template: %w", err)
	}
	if plan.Root.Present {
		if err := os.Chmod(destination, plan.Root.Mode.Perm()); err != nil {
			return fmt.Errorf("preserve generation root permissions: %w", err)
		}
	}
	return nil
}

func materializeRootEntries(entries []MergeEntry, root string, skipMise bool) error {
	for _, entry := range entries {
		if skipMise && entry.Path == "mise.toml" {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(entry.Path))
		if !inside(root, target) {
			return fmt.Errorf("root merge entry escapes workspace: %s", target)
		}
		if !entry.Output.Present {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		switch entry.Output.Kind {
		case "dir":
			if err := os.MkdirAll(target, entry.Output.Mode.Perm()); err != nil {
				return fmt.Errorf("create root directory %s: %w", entry.Path, err)
			}
		case "file":
			if info, err := os.Lstat(target); err == nil && info.IsDir() {
				return fmt.Errorf("cannot replace workspace directory %s with a shared file", entry.Path)
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.WriteFile(target, entry.Output.Data, entry.Output.Mode.Perm()); err != nil {
				return fmt.Errorf("write workspace root file %s: %w", entry.Path, err)
			}
			if err := os.Chmod(target, entry.Output.Mode.Perm()); err != nil {
				return fmt.Errorf("preserve workspace root file permissions %s: %w", entry.Path, err)
			}
		default:
			return fmt.Errorf("unsupported root output kind %q for %s", entry.Output.Kind, entry.Path)
		}
	}
	return nil
}

func readClientRootValues(root string, names []string) (map[string]PathValue, error) {
	values := make(map[string]PathValue, len(names))
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if !inside(root, path) {
			return nil, fmt.Errorf("client root entry escapes workspace: %s", name)
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect client root entry %s: %w", name, err)
		}
		value := PathValue{Present: true, Mode: info.Mode().Perm()}
		switch {
		case info.IsDir():
			value.Kind = "dir"
		case info.Mode().IsRegular():
			value.Kind = "file"
			value.Data, err = os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read client root file %s: %w", name, err)
			}
		default:
			return nil, fmt.Errorf("unsupported client root entry %s", name)
		}
		values[name] = value
	}
	return values, nil
}

func (plan *GeneratePlan) publishRoot() error {
	plan.rootBackups = nil
	for _, entry := range plan.Entries {
		if entry.Selected.Present && samePathValue(entry.Output, entry.Selected) {
			continue
		}
		if entry.Output.Present && entry.Output.Kind != "file" {
			return errors.Join(fmt.Errorf("cannot publish shared root %s as %s", entry.Path, entry.Output.Kind), plan.rollbackRoot())
		}
		target := filepath.Join(plan.workspaceRoot, filepath.FromSlash(entry.Path))
		if info, err := os.Lstat(target); err == nil && info.IsDir() {
			return errors.Join(fmt.Errorf("cannot replace workspace directory %s with a shared file", entry.Path), plan.rollbackRoot())
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, plan.rollbackRoot())
		}
		backup := entry.Selected
		backup.Data = append([]byte(nil), backup.Data...)
		plan.rootBackups = append(plan.rootBackups, MergeEntry{Path: entry.Path, Selected: backup})
		if !entry.Output.Present {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return errors.Join(err, plan.rollbackRoot())
			}
			continue
		}
		if err := os.WriteFile(target, entry.Output.Data, entry.Output.Mode.Perm()); err != nil {
			return errors.Join(fmt.Errorf("write workspace root file %s: %w", entry.Path, err), plan.rollbackRoot())
		}
		if err := os.Chmod(target, entry.Output.Mode.Perm()); err != nil {
			return errors.Join(fmt.Errorf("preserve workspace root file permissions %s: %w", entry.Path, err), plan.rollbackRoot())
		}
	}
	return nil
}

func removeGeneratedDestination(destination string) error {
	if err := os.RemoveAll(destination); err != nil {
		return fmt.Errorf("rollback generation destination: %w", err)
	}
	return nil
}

func (plan *GeneratePlan) rollbackRoot() error {
	var failures []error
	for index := len(plan.rootBackups) - 1; index >= 0; index-- {
		backup := plan.rootBackups[index]
		target := filepath.Join(plan.workspaceRoot, filepath.FromSlash(backup.Path))
		if !backup.Selected.Present {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, fmt.Errorf("remove published workspace root file %s: %w", backup.Path, err))
			}
			continue
		}
		if backup.Selected.Kind != "file" {
			failures = append(failures, fmt.Errorf("cannot restore workspace root %s as %s", backup.Path, backup.Selected.Kind))
			continue
		}
		if err := os.WriteFile(target, backup.Selected.Data, backup.Selected.Mode.Perm()); err != nil {
			failures = append(failures, fmt.Errorf("restore workspace root file %s: %w", backup.Path, err))
			continue
		}
		if err := os.Chmod(target, backup.Selected.Mode.Perm()); err != nil {
			failures = append(failures, fmt.Errorf("restore workspace root file permissions %s: %w", backup.Path, err))
		}
	}
	plan.rootBackups = nil
	return errors.Join(failures...)
}

func readSharedValues(root string, patterns []string, replacer *strings.Replacer) (map[string]PathValue, error) {
	values := make(map[string]PathValue)
	if root == "" || len(patterns) == 0 {
		return values, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read template registry root: %w", err)
	}
	for _, pattern := range patterns {
		if err := validateWorkspaceFilePattern(pattern); err != nil {
			return nil, fmt.Errorf("workspace file pattern %q: %w", pattern, err)
		}
		matched := false
		for _, entry := range entries {
			match, err := filepath.Match(pattern, entry.Name())
			if err != nil {
				return nil, fmt.Errorf("match workspace file pattern %q: %w", pattern, err)
			}
			if !match || entry.Name() == ManifestFilename || entry.IsDir() {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return nil, fmt.Errorf("inspect registry workspace file %s: %w", entry.Name(), err)
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("registry workspace file %s is not a regular file", entry.Name())
			}
			matched = true
			if _, exists := values[entry.Name()]; exists {
				continue
			}
			data, err := os.ReadFile(filepath.Join(root, entry.Name()))
			if err != nil {
				return nil, fmt.Errorf("read registry workspace file %s: %w", entry.Name(), err)
			}
			if replacer != nil && isText(data) {
				data = []byte(replacer.Replace(string(data)))
			}
			values[entry.Name()] = PathValue{Kind: "file", Mode: info.Mode().Perm(), Data: data}
		}
		if !matched {
			return nil, fmt.Errorf("template registry workspace file pattern %q matched no direct regular root files", pattern)
		}
	}
	return values, nil
}

func unionPathKeys(left, right map[string]PathValue) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	for path := range left {
		seen[path] = struct{}{}
	}
	for path := range right {
		seen[path] = struct{}{}
	}
	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

type generationProvider struct {
	id      string
	backend PackageManagerBackend
	paths   []string
}

func buildPackageManagerManifestUpdatePlan(plan *GeneratePlan, request GenerateParameters, shared map[string]PathValue) error {
	backends, err := packageManagersForConfig(Config{Workspace: Workspace{PackageManagers: request.PackageManagers}})
	if err != nil {
		return err
	}
	owners := map[string]string{}
	var providers []generationProvider
	for _, backend := range backends {
		paths := backend.ManagedWorkspaceFiles()
		for _, path := range paths {
			if path == "" || path == "." || filepath.Base(path) != path || strings.ContainsAny(path, "/\\") || path == ManifestFilename || path == "mise.toml" || path == ".git" || path == ".difflab" {
				return fmt.Errorf("package manager %s claims invalid native root path %q", backend.ID(), path)
			}
			if owner, exists := owners[path]; exists {
				return fmt.Errorf("native root %s is owned by both %s and %s", path, owner, backend.ID())
			}
			owners[path] = backend.ID()
		}
		providers = append(providers, generationProvider{id: backend.ID(), backend: backend, paths: paths})
	}
	paths := make([]string, 0, len(owners))
	for path := range owners {
		paths = append(paths, path)
	}
	originals, err := readClientRootValues(plan.workspaceRoot, paths)
	if err != nil {
		return err
	}
	plan.nativeRoots = make(map[string]PathValue, len(paths))
	for _, path := range paths {
		original, exists := originals[path]
		if exists && original.Kind != "file" {
			return fmt.Errorf("native root %s must be a regular file", path)
		}
		if !exists {
			original = PathValue{Kind: "file", Mode: 0644}
		}
		plan.nativeRoots[path] = original
	}
	for _, provider := range providers {
		clientFiles, sharedFiles := map[string]PathValue{}, map[string]PathValue{}
		for _, path := range provider.paths {
			original := plan.nativeRoots[path]
			original.Data = append([]byte(nil), original.Data...)
			clientFiles[path] = original
			if value, exists := shared[path]; exists {
				if value.Kind != "file" {
					return fmt.Errorf("shared native root %s must be a regular file", path)
				}
				value.Data = append([]byte(nil), value.Data...)
				sharedFiles[path] = value
			}
		}
		entries, err := provider.backend.PrepareGeneration(PackageGenerationContext{
			WorkspaceRoot: plan.workspaceRoot, WorkspaceName: request.WorkspaceName,
			ProjectPath: plan.projectPath, ProjectPaths: append([]string(nil), request.ProjectPaths...), Stage: plan.selectedStage,
			ClientFiles: clientFiles, SharedFiles: sharedFiles, ResolveConflict: func(conflict MergeConflict) (MergeDecision, error) {
				return resolveConflict(request.ResolveConflict, conflict)
			},
		})
		if err != nil {
			return fmt.Errorf("prepare %s workspace: %w", provider.id, err)
		}
		seen := map[string]bool{}
		for _, entry := range entries {
			if owners[entry.Path] != provider.id {
				return fmt.Errorf("package manager %s returned unclaimed root %q", provider.id, entry.Path)
			}
			if seen[entry.Path] {
				return fmt.Errorf("package manager %s returned duplicate root %s", provider.id, entry.Path)
			}
			seen[entry.Path] = true
			if entry.Output.Present && entry.Output.Kind != "file" {
				return fmt.Errorf("native root %s output must be a regular file", entry.Path)
			}
			entry.Selected = plan.nativeRoots[entry.Path]
			entry.Shared = sharedFiles[entry.Path]
			entry.Output.Mode = entry.Selected.Mode
			plan.Entries = append(plan.Entries, entry)
		}
	}
	return nil
}

func (plan *GeneratePlan) capturePackageManagerManifestUpdates(candidate string) error {
	paths := unionPathKeys(plan.nativeRoots, nil)
	outputs, err := readClientRootValues(candidate, paths)
	if err != nil {
		return err
	}
	indexes := map[string]int{}
	for index, entry := range plan.Entries {
		indexes[entry.Path] = index
	}
	for _, path := range paths {
		original := plan.nativeRoots[path]
		output := outputs[path]
		if output.Present && output.Kind != "file" {
			return fmt.Errorf("native root %s output must be a regular file", path)
		}
		output.Mode = original.Mode
		if index, exists := indexes[path]; exists {
			plan.Entries[index].Output = output
		} else if output.Present != original.Present || output.Present && !samePathValue(output, original) {
			plan.Entries = append(plan.Entries, MergeEntry{Path: path, Selected: original, Output: output, Strategy: MergeStrategyCopy})
		}
	}
	sort.Slice(plan.Entries, func(i, j int) bool { return plan.Entries[i].Path < plan.Entries[j].Path })
	return nil
}

func copyGenerationWorkspace(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative != "." && (excludedGenerationEntry(source, relative) || inside(destination, path)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if info.IsDir() {
			if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chmod(target, info.Mode().Perm())
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported workspace source entry %s: local sources must be regular files or directories", relative)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read workspace source %s: %w", relative, err)
		}
		if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chmod(target, info.Mode().Perm())
	})
}

func excludedGenerationEntry(source, relative string) bool {
	name := filepath.Base(relative)
	switch name {
	case ".git", ".difflab", "node_modules", ".cache", ".pulumi", ".pulumi-state", ".vercel", ".output", ".venv", "__pycache__":
		return true
	case "target", "bin", "dist", "coverage":
		// An authored project can itself have an output-like name.
		if _, err := os.Stat(filepath.Join(source, relative, "mise.toml")); err == nil {
			return false
		}
		if relative == name {
			return true
		}
		_, err := os.Stat(filepath.Join(source, filepath.Dir(relative), "mise.toml"))
		return err == nil
	}
	return strings.HasPrefix(name, ".premise-stage-") || strings.HasPrefix(name, "premise-selected-") || strings.HasPrefix(name, "premise-candidate-validation-") || strings.HasPrefix(name, "premise-tool-preflight-")
}
