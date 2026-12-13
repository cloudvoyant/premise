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

// Public API -----------------------------------------------------------------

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
		if target.Deploy != "" || target.Health != "" || target.E2E != "" {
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
	runner := infraCommandRunner{stdin: stdin, stdout: stdout, stderr: stderr}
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
		if target.E2E == "" {
			continue
		}
		if err := runDeploymentTargetTask(ctx, root, target, target.E2E, environment, runner, options); err != nil {
			return err
		}
	}
	return nil
}

// Private helpers ------------------------------------------------------------

type deploymentTarget struct {
	Name      string
	Directory string
	Migrate   string
	Deploy    string
	Health    string
	Rollback  string
	E2E       string
}

type conventionHooks struct {
	migrate  string
	deploy   string
	health   string
	rollback string
	e2e      string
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
		directory, err := TemplateDirectory(root, relPath)
		if err != nil {
			return nil, err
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
		if !found {
			continue
		}
		usedNames[project.Name] = true
		targets = append(targets, deploymentTarget{
			Name:      project.Name,
			Directory: directory,
			Migrate:   hooks.migrate,
			Deploy:    hooks.deploy,
			Health:    hooks.health,
			Rollback:  hooks.rollback,
			E2E:       hooks.e2e,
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
	command := exec.CommandContext(ctx, "mise", "run", task, "--", options.Environment)
	command.Dir = target.Directory
	command.Env = environment
	command.Stdin, command.Stdout, command.Stderr = runner.stdin, output, diagnostics
	runErr := command.Run()
	if runErr != nil {
		runErr = fmt.Errorf("run %s for %s in %s: %w", task, target.Name, options.Environment, runErr)
	}
	return errors.Join(runErr, output.Flush(), diagnostics.Flush())
}
