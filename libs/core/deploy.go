package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DeployOptions identifies the environment and immutable application inputs.
type DeployOptions struct {
	InfraOptions
	Release string
}

// E2EOptions identifies the project, environment, and forwarded arguments for an E2E run.
type E2EOptions struct {
	InfraOptions
	Project string
	Args    []string
}

// Public API -----------------------------------------------------------------

// RunE2E runs a project's E2E stage for local or remote environments.
// When the target project defines an e2e Mise task, Premise executes that hook directly.
// Otherwise Premise falls back to e2e/<project> and runs install -> build -> test -> clean.
func RunE2E(ctx context.Context, root string, options E2EOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	projectName := strings.TrimSpace(options.Project)
	if projectName == "" {
		return errors.New("e2e project name is required")
	}
	envName := strings.TrimSpace(options.Environment)
	if envName == "" {
		envName = "local"
	}
	if !isValidE2EEnvironment(envName) {
		return fmt.Errorf("invalid e2e environment %q: expected local, preview, dev, stage, or prod", envName)
	}
	options.Environment = envName

	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	plan, err := resolveE2EPlan(root, manifest, projectName)
	if err != nil {
		return err
	}
	environment, err := resolveE2EEnvironment(ctx, root, manifest, options)
	if err != nil {
		return err
	}
	runner := infraCommandRunner{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}
	return executeE2EPlan(ctx, root, plan, envName, options.Args, environment, runner)
}

// RunApplicationDeployment runs application deploy, health, and optional post-health e2e tasks.
// On deploy or health failure, client rollback tasks use the deployment platform's revision history.
// Post-health e2e failures stop without triggering rollback.
func RunApplicationDeployment(ctx context.Context, root string, options DeployOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	targets, err := resolveDeploymentTargets(root, manifest)
	if err != nil {
		return err
	}
	hasHook := false
	for _, target := range targets {
		if target.Deploy != "" || target.Health != "" || target.E2E != "" || target.E2ESuiteDir != "" {
			hasHook = true
			break
		}
	}
	if !hasHook {
		return nil
	}
	destination, err := ResolveInfrastructure(root, options.InfraOptions)
	if err != nil {
		return err
	}
	environment := map[string]string{
		"PM_ENV": options.Environment, "PM_BRANCH": options.Branch,
		"PM_STACK": destination.Stack, "PULUMI_BACKEND_URL": destination.BackendURL,
		"PM_INFRA_BACKEND": options.Backend, "PM_RELEASE": options.Release,
	}
	runner := infraCommandRunner{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}
	var attempted []deploymentTarget
	rollback := func(phase string, failure error) error {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer cancel()
		environment["PM_FAILED_PHASE"] = phase
		failures := []error{failure}
		for index := len(attempted) - 1; index >= 0; index-- {
			target := attempted[index]
			if target.Rollback == "" {
				continue
			}
			if err := runDeploymentTargetTask(recovery, root, target, target.Rollback, environment, runner, options); err != nil {
				failures = append(failures, fmt.Errorf("rollback %s: %w", target.Name, err))
			}
		}
		return errors.Join(failures...)
	}
	for _, target := range targets {
		if target.Deploy == "" && target.Health == "" {
			continue
		}
		attempted = append(attempted, target)
		if target.Deploy != "" {
			if err := runDeploymentTargetTask(ctx, root, target, target.Deploy, environment, runner, options); err != nil {
				return rollback("deploy", err)
			}
		}
	}
	for _, target := range targets {
		if target.Health == "" {
			continue
		}
		if err := runDeploymentTargetTask(ctx, root, target, target.Health, environment, runner, options); err != nil {
			return rollback("health", err)
		}
	}
	for _, target := range targets {
		if target.E2E != "" {
			if err := runDeploymentTargetTask(ctx, root, target, target.E2E, environment, runner, options); err != nil {
				return err
			}
			continue
		}
		if target.E2ESuiteDir != "" {
			plan := e2ePlan{
				name:      target.Name,
				directory: target.E2ESuiteDir,
				suite:     target.E2ESuite,
			}
			if err := executeE2EPlan(ctx, root, plan, options.Environment, nil, environment, runner); err != nil {
				return err
			}
		}
	}
	return nil
}

// Private helpers ------------------------------------------------------------

type deploymentTarget struct {
	Name        string
	Directory   string
	Migrate     string
	Deploy      string
	Health      string
	Rollback    string
	E2E         string
	E2ESuiteDir string
	E2ESuite    e2eSuiteHooks
}

type conventionHooks struct {
	migrate  string
	deploy   string
	health   string
	rollback string
	e2e      string
}

type e2eSuiteHooks struct {
	hasInstall bool
	hasBuild   bool
	hasTest    bool
	hasClean   bool
}

type e2ePlan struct {
	name      string
	directory string
	hookTask  string
	suite     e2eSuiteHooks
}

func (hooks conventionHooks) any() bool {
	return hooks.migrate != "" || hooks.deploy != "" || hooks.health != "" || hooks.rollback != "" || hooks.e2e != ""
}

func resolveDeploymentTargets(root string, manifest Config) ([]deploymentTarget, error) {
	if manifest.Workspace.Deployment != nil && len(manifest.Workspace.Deployment.Applications) > 0 {
		return resolveExplicitDeploymentTargets(root, manifest)
	}
	if effectiveWorkspaceKind(manifest) == ProjectKindTemplateRegistry {
		return nil, nil
	}
	return discoverConventionDeploymentTargets(root, manifest)
}

func resolveExplicitDeploymentTargets(root string, manifest Config) ([]deploymentTarget, error) {
	projects := make(map[string]Project, len(manifest.Workspace.Projects))
	for _, project := range manifest.Workspace.Projects {
		projects[project.Name] = project
	}
	targets := make([]deploymentTarget, 0, len(manifest.Workspace.Deployment.Applications))
	for _, app := range manifest.Workspace.Deployment.Applications {
		relPath := app.Path
		if relPath == "" {
			project, ok := projects[app.Project]
			if !ok {
				return nil, fmt.Errorf("cannot resolve deployment application %q: not declared in premise.yaml", app.Project)
			}
			relPath = project.Path
		}
		var directory string
		if relPath == "." {
			directory = filepath.Clean(root)
		} else {
			var err error
			directory, err = TemplateDirectory(root, relPath)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) || !hasGitSubmodules(root) {
					return nil, err
				}
				if valErr := validateTemplatePath(relPath); valErr != nil {
					return nil, valErr
				}
				candidate := filepath.Join(filepath.Clean(root), filepath.FromSlash(relPath))
				if symErr := rejectSymlinkComponents(root, candidate); symErr != nil {
					return nil, symErr
				}
				directory = candidate
			}
		}
		migrateTask := app.Migrate
		if migrateTask == "" {
			hooks, _, err := inspectConventionDeploymentHooks(app.Project, filepath.Join(directory, "mise.toml"))
			if err != nil {
				return nil, fmt.Errorf("inspect %s migration task: %w", app.Project, err)
			}
			migrateTask = hooks.migrate
		}
		targets = append(targets, deploymentTarget{
			Name:      app.Project,
			Directory: directory,
			Migrate:   migrateTask,
			Deploy:    app.Deploy,
			Health:    app.Health,
			Rollback:  app.Rollback,
			E2E:       app.E2E,
		})
	}
	return targets, nil
}

func discoverConventionDeploymentTargets(root string, manifest Config) ([]deploymentTarget, error) {
	var apps []Project
	for _, project := range manifest.Workspace.Projects {
		if strings.HasPrefix(filepath.ToSlash(project.Path), "apps/") {
			apps = append(apps, project)
		}
	}
	sort.Slice(apps, func(i, j int) bool {
		return apps[i].Path < apps[j].Path
	})

	var targets []deploymentTarget
	usedNames := map[string]bool{}
	for _, project := range apps {
		directory, err := TemplateDirectory(root, project.Path)
		if err != nil {
			return nil, err
		}
		hooks, found, err := inspectConventionDeploymentHooks(project.Name, filepath.Join(directory, "mise.toml"))
		if err != nil {
			return nil, err
		}
		suiteDir := ""
		var suiteHooks e2eSuiteHooks
		if hooks.e2e == "" {
			suiteDir, suiteHooks, err = inspectConventionalE2ESuite(root, project.Name)
			if err != nil {
				return nil, err
			}
		}
		if !found && suiteDir == "" {
			continue
		}
		usedNames[project.Name] = true
		targets = append(targets, deploymentTarget{
			Name:        project.Name,
			Directory:   directory,
			Migrate:     hooks.migrate,
			Deploy:      hooks.deploy,
			Health:      hooks.health,
			Rollback:    hooks.rollback,
			E2E:         hooks.e2e,
			E2ESuiteDir: suiteDir,
			E2ESuite:    suiteHooks,
		})
	}

	rootHooks, found, err := inspectConventionDeploymentHooks("workspace", filepath.Join(root, "mise.toml"))
	if err != nil {
		return nil, err
	}
	if found {
		rootName := "workspace"
		if usedNames[rootName] {
			rootName = "root"
		}
		targets = append(targets, deploymentTarget{
			Name:      rootName,
			Directory: filepath.Clean(root),
			Migrate:   rootHooks.migrate,
			Deploy:    rootHooks.deploy,
			Health:    rootHooks.health,
			Rollback:  rootHooks.rollback,
			E2E:       rootHooks.e2e,
		})
	}
	return targets, nil
}

func inspectConventionDeploymentHooks(label, misePath string) (conventionHooks, bool, error) {
	data, err := os.ReadFile(misePath)
	if errors.Is(err, os.ErrNotExist) {
		return conventionHooks{}, false, nil
	}
	if err != nil {
		return conventionHooks{}, false, err
	}
	configuration, err := ExtractMiseConfig(label, data)
	if err != nil {
		return conventionHooks{}, false, err
	}
	var hooks conventionHooks
	if _, ok := configuration.Tasks["migrate"]; ok {
		hooks.migrate = "migrate"
	}
	if _, ok := configuration.Tasks["deploy"]; ok {
		hooks.deploy = "deploy"
	}
	if _, ok := configuration.Tasks["health"]; ok {
		hooks.health = "health"
	}
	if _, ok := configuration.Tasks["rollback"]; ok {
		hooks.rollback = "rollback"
	}
	if _, ok := configuration.Tasks["e2e"]; ok {
		hooks.e2e = "e2e"
	}
	return hooks, hooks.any(), nil
}

func runDeploymentTargetTask(ctx context.Context, root string, target deploymentTarget, task string, base map[string]string, runner infraCommandRunner, options DeployOptions) error {
	return runScopedMiseTask(ctx, root, target.Directory, target.Name, options.Environment, task, []string{options.Environment}, base, runner)
}

func runScopedMiseTask(ctx context.Context, root, directory, label, envLabel, task string, taskArgs []string, base map[string]string, runner infraCommandRunner) error {
	environment := withoutEnvironment(os.Environ(), "PM_FAILED_PHASE", "MISE_CEILING_PATHS")
	for key, value := range base {
		environment = withoutEnvironment(environment, key)
		environment = append(environment, key+"="+value)
	}
	environment = append(environment, "MISE_CEILING_PATHS="+filepath.Dir(root))
	sensitive := map[string]string{}
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok && value != "" && deploymentSecretKeys[key] {
			sensitive[key] = value
		}
	}
	output := &secretRedactor{destination: runner.stdout, values: sensitive}
	diagnostics := &secretRedactor{destination: runner.stderr, values: sensitive}
	arguments := []string{"run", task}
	if len(taskArgs) > 0 {
		arguments = append(arguments, "--")
		arguments = append(arguments, taskArgs...)
	}
	command := exec.CommandContext(ctx, "mise", arguments...)
	command.Dir = directory
	command.Env = environment
	command.Stdin, command.Stdout, command.Stderr = runner.stdin, output, diagnostics
	runErr := command.Run()
	if runErr != nil {
		runErr = fmt.Errorf("run %s for %s in %s: %w", task, label, envLabel, runErr)
	}
	return errors.Join(runErr, output.Flush(), diagnostics.Flush())
}

func isValidE2EEnvironment(env string) bool {
	switch env {
	case "local", "preview", "dev", "stage", "prod":
		return true
	default:
		return false
	}
}

func resolveE2EPlan(root string, manifest Config, projectName string) (e2ePlan, error) {
	var primaryProject *Project
	var e2eProject *Project
	for index := range manifest.Workspace.Projects {
		candidate := &manifest.Workspace.Projects[index]
		if candidate.Name != projectName {
			continue
		}
		if strings.HasPrefix(filepath.ToSlash(candidate.Path), "e2e/") {
			e2eProject = candidate
		} else {
			primaryProject = candidate
		}
	}

	if primaryProject != nil {
		directory, err := TemplateDirectory(root, primaryProject.Path)
		if err != nil {
			return e2ePlan{}, err
		}
		hooks, _, err := inspectConventionDeploymentHooks(primaryProject.Name, filepath.Join(directory, "mise.toml"))
		if err != nil {
			return e2ePlan{}, err
		}
		if hooks.e2e != "" {
			return e2ePlan{
				name:      primaryProject.Name,
				directory: directory,
				hookTask:  hooks.e2e,
			}, nil
		}
		suiteDir, suiteHooks, err := inspectConventionalE2ESuite(root, primaryProject.Name)
		if err != nil {
			return e2ePlan{}, err
		}
		if suiteDir != "" {
			return e2ePlan{
				name:      primaryProject.Name,
				directory: suiteDir,
				suite:     suiteHooks,
			}, nil
		}
		return e2ePlan{}, fmt.Errorf("project %q has no e2e task and e2e/%s/mise.toml does not exist", primaryProject.Name, primaryProject.Name)
	}

	suitePath := "e2e/" + projectName
	if e2eProject != nil {
		suitePath = e2eProject.Path
	}
	suiteDir, suiteHooks, found, err := inspectE2ESuiteDirectory(root, projectName, suitePath)
	if err != nil {
		return e2ePlan{}, err
	}
	if !found {
		return e2ePlan{}, fmt.Errorf("%w: %s", ErrProjectNotFound, projectName)
	}
	if !suiteHooks.hasTest {
		return e2ePlan{}, fmt.Errorf("e2e suite %s has no test task", suitePath)
	}
	return e2ePlan{
		name:      projectName,
		directory: suiteDir,
		suite:     suiteHooks,
	}, nil
}

func inspectConventionalE2ESuite(root, projectName string) (string, e2eSuiteHooks, error) {
	suitePath := "e2e/" + projectName
	suiteDir, suiteHooks, found, err := inspectE2ESuiteDirectory(root, projectName, suitePath)
	if err != nil || !found {
		return "", e2eSuiteHooks{}, err
	}
	if !suiteHooks.hasTest {
		return "", e2eSuiteHooks{}, fmt.Errorf("e2e suite %s has no test task", suitePath)
	}
	return suiteDir, suiteHooks, nil
}

func inspectE2ESuiteDirectory(root, label, relativePath string) (string, e2eSuiteHooks, bool, error) {
	misePath := filepath.Join(root, filepath.FromSlash(relativePath), "mise.toml")
	data, err := os.ReadFile(misePath)
	if errors.Is(err, os.ErrNotExist) {
		return "", e2eSuiteHooks{}, false, nil
	}
	if err != nil {
		return "", e2eSuiteHooks{}, false, err
	}
	directory, err := TemplateDirectory(root, relativePath)
	if err != nil {
		return "", e2eSuiteHooks{}, false, err
	}
	configuration, err := ExtractMiseConfig(label, data)
	if err != nil {
		return "", e2eSuiteHooks{}, false, err
	}
	_, hasInstall := configuration.Tasks["install"]
	_, hasBuild := configuration.Tasks["build"]
	_, hasTest := configuration.Tasks["test"]
	_, hasClean := configuration.Tasks["clean"]
	return directory, e2eSuiteHooks{
		hasInstall: hasInstall,
		hasBuild:   hasBuild,
		hasTest:    hasTest,
		hasClean:   hasClean,
	}, true, nil
}

func resolveE2EEnvironment(ctx context.Context, root string, manifest Config, options E2EOptions) (map[string]string, error) {
	environment := map[string]string{
		"PM_ENV": options.Environment,
	}
	if options.Environment == "local" {
		return environment, nil
	}
	infraOpts := options.InfraOptions
	if infraOpts.Backend == "" {
		infraOpts.Backend = os.Getenv("PM_INFRA_BACKEND")
	}
	hasEnvInfra, hasSharedInfra := infrastructurePresence(root, manifest.Workspace.Infra)
	if infraOpts.Backend != "" || ((hasEnvInfra || hasSharedInfra) && hasResolvableInfraBackend(manifest, options.Environment)) {
		resolvedOpts, err := ResolveInfraOptions(ctx, root, infraOpts)
		if err != nil {
			return nil, err
		}
		destination, err := ResolveInfrastructure(root, resolvedOpts)
		if err != nil {
			return nil, err
		}
		environment["PM_BRANCH"] = resolvedOpts.Branch
		environment["PM_STACK"] = destination.Stack
		environment["PULUMI_BACKEND_URL"] = destination.BackendURL
		environment["PM_INFRA_BACKEND"] = resolvedOpts.Backend
		return environment, nil
	}
	if options.Environment == "preview" {
		if resolvedOpts, err := ResolveInfraOptions(ctx, root, infraOpts); err == nil {
			environment["PM_BRANCH"] = resolvedOpts.Branch
		}
	}
	return environment, nil
}

func hasResolvableInfraBackend(manifest Config, environment string) bool {
	if strings.TrimSpace(os.Getenv("PULUMI_BACKEND_URL")) != "" {
		return true
	}
	if manifest.Workspace.Infra == nil {
		return false
	}
	if strings.TrimSpace(manifest.Workspace.Infra.Backend) != "" {
		return true
	}
	if envConfig, ok := manifest.Workspace.Infra.Environments[environment]; ok && strings.TrimSpace(envConfig.Backend) != "" {
		return true
	}
	return false
}

func executeE2EPlan(ctx context.Context, root string, plan e2ePlan, envName string, extraArgs []string, environment map[string]string, runner infraCommandRunner) error {
	testArgs := append([]string{envName}, extraArgs...)
	if plan.hookTask != "" {
		return runScopedMiseTask(ctx, root, plan.directory, plan.name, envName, plan.hookTask, testArgs, environment, runner)
	}
	if plan.suite.hasInstall {
		if err := runScopedMiseTask(ctx, root, plan.directory, plan.name, envName, "install", nil, environment, runner); err != nil {
			return err
		}
	}
	if plan.suite.hasBuild {
		if err := runScopedMiseTask(ctx, root, plan.directory, plan.name, envName, "build", nil, environment, runner); err != nil {
			return err
		}
	}
	if err := runScopedMiseTask(ctx, root, plan.directory, plan.name, envName, "test", testArgs, environment, runner); err != nil {
		return err
	}
	if plan.suite.hasClean {
		if err := runScopedMiseTask(ctx, root, plan.directory, plan.name, envName, "clean", nil, environment, runner); err != nil {
			return err
		}
	}
	return nil
}
