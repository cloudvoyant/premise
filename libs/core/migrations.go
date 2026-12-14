package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"sync"
)

// MigrationGroup is one CI job. Its application tasks run in the declared order.
type MigrationGroup struct {
	Name     string   `json:"group"`
	Projects []string `json:"projects"`
}

// Public API -----------------------------------------------------------------

// PlanMigrations discovers application-owned and root migrate tasks without running them.
// Explicit groups serialize applications that share migration history.
func PlanMigrations(root string, manifest Config) ([]MigrationGroup, error) {
	targets, err := resolveDeploymentTargets(root, manifest)
	if err != nil {
		return nil, err
	}
	migrating := map[string]bool{}
	for _, target := range targets {
		if target.Migrate != "" {
			migrating[target.Name] = true
		}
	}
	groups := []MigrationGroup{}
	assigned := map[string]bool{}
	names := map[string]bool{}
	if manifest.Workspace.Deployment != nil {
		var declared []string
		for name := range manifest.Workspace.Deployment.MigrationGroups {
			declared = append(declared, name)
		}
		sort.Strings(declared)
		for _, name := range declared {
			projects := manifest.Workspace.Deployment.MigrationGroups[name]
			for _, project := range projects {
				if !migrating[project] {
					return nil, fmt.Errorf("migration group %s includes %s, which has no application migrate task", name, project)
				}
				if assigned[project] {
					return nil, fmt.Errorf("application %s appears in multiple migration groups", project)
				}
				assigned[project] = true
			}
			names[name] = true
			groups = append(groups, MigrationGroup{
				Name:     name,
				Projects: projects,
			})
		}
	}
	for _, target := range targets {
		if !migrating[target.Name] || assigned[target.Name] {
			continue
		}
		if names[target.Name] {
			return nil, fmt.Errorf("migration group %s conflicts with an independent application job; rename the group", target.Name)
		}
		groups = append(groups, MigrationGroup{
			Name:     target.Name,
			Projects: []string{target.Name},
		})
	}
	return groups, nil
}

// RunMigrations runs optional application tasks concurrently across independent groups.
// Tasks within an explicitly shared group run in order. All workers stop before return.
func RunMigrations(ctx context.Context, root string, options InfraOptions, group string, stdout, stderr io.Writer) error {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	targets, err := resolveDeploymentTargets(root, manifest)
	if err != nil {
		return err
	}
	targetByName := make(map[string]deploymentTarget, len(targets))
	for _, target := range targets {
		targetByName[target.Name] = target
	}
	groups, err := PlanMigrations(root, manifest)
	if err != nil {
		return err
	}
	stdout, stderr = synchronizedMigrationWriters(stdout, stderr)
	runner := infraCommandRunner{stdout: stdout, stderr: stderr}
	environment := map[string]string{"PM_ENV": options.Environment, "PM_BRANCH": options.Branch}
	hasEnv, hasShared := infrastructurePresence(root, manifest.Workspace.Infra)
	if manifest.Workspace.Infra != nil || hasEnv || hasShared {
		destination, err := ResolveInfrastructure(root, options)
		if err != nil {
			return err
		}
		environment["PM_STACK"], environment["PULUMI_BACKEND_URL"] = destination.Stack, destination.BackendURL
		environment["PM_INFRA_BACKEND"] = options.Backend
	}
	var workers sync.WaitGroup
	var failures []error
	var mutex sync.Mutex
	found := group == ""
	for _, selected := range groups {
		if group != "" && selected.Name != group {
			continue
		}
		found = true
		workers.Add(1)
		go func(selected MigrationGroup) {
			defer workers.Done()
			for _, project := range selected.Projects {
				target := targetByName[project]
				err := runDeploymentTargetTask(ctx, root, target, target.Migrate, environment, runner, DeployOptions{InfraOptions: options})
				if err != nil {
					mutex.Lock()
					failures = append(failures, err)
					mutex.Unlock()
					return
				}
			}
		}(selected)
	}
	workers.Wait()
	if !found {
		return fmt.Errorf("migration group %q is not configured", group)
	}
	return errors.Join(failures...)
}

// Private helpers ------------------------------------------------------------

type migrationWriter struct {
	destination io.Writer
	mutex       *sync.Mutex
}

func (w migrationWriter) Write(data []byte) (int, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	return w.destination.Write(data)
}

func synchronizedMigrationWriters(stdout, stderr io.Writer) (io.Writer, io.Writer) {
	mutex := &sync.Mutex{}
	if stdout != nil {
		stdout = migrationWriter{destination: stdout, mutex: mutex}
	}
	if stderr != nil {
		stderr = migrationWriter{destination: stderr, mutex: mutex}
	}
	return stdout, stderr
}
