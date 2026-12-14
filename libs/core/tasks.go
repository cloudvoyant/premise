package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
)

var ErrProjectNotFound = errors.New("project not found")

// Public API -----------------------------------------------------------------

// RunRootTask runs a named Mise task from the workspace root.
func RunRootTask(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	return runMiseTask(ctx, root, root, task, stdin, stdout, stderr, arguments...)
}

// RunProjectContracts runs a named task for every generated project from the workspace root.
func RunProjectContracts(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	return runMiseTask(ctx, root, root, "//...:"+task, stdin, stdout, stderr, arguments...)
}

// RunProjectTask runs a named Mise task from a generated project.
func RunProjectTask(ctx context.Context, root, projectName, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	for _, project := range manifest.Workspace.Projects {
		if project.Name == projectName {
			return runMiseTask(ctx, root, filepath.Join(root, project.Path), task, stdin, stdout, stderr, arguments...)
		}
	}
	return fmt.Errorf("%w: %s", ErrProjectNotFound, projectName)
}

// ContractTasks returns the required tasks for each generated project kind.
func ContractTasks(kind string) ([]string, error) {
	if _, err := KindDirectory(kind); err != nil {
		return nil, err
	}
	if kind == "e2e" {
		return append([]string{}, e2eTasks...), nil
	}

	tasks := append([]string{}, commonTasks...)
	if kind == "app" {
		tasks = append(tasks, appTasks...)
	}
	return tasks, nil
}

// Private helpers ------------------------------------------------------------

func runMiseTask(ctx context.Context, root, directory, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	if task == "" {
		return errors.New("task name is required")
	}
	runner := miseRunner{Stdin: stdin, Stdout: stdout, Stderr: stderr, Ceiling: filepath.Dir(root)}
	miseArguments := append([]string{"run", task}, arguments...)
	if err := runner.run(ctx, directory, nil, miseArguments...); err != nil {
		return fmt.Errorf("mise run %s: %w", task, err)
	}
	return nil
}

var commonTasks = []string{
	"install",
	"build",
	"clean",
	"test",
	"lint",
	"lint:fix",
	"format",
	"format:check",
	"env-pull",
	"publish:rc",
	"publish",
}

var appTasks = []string{
	"run",
	"dev",
	"deploy",
	"e2e",
}

var e2eTasks = []string{
	"install",
	"build",
	"test",
	"clean",
	"lint",
	"lint:fix",
	"format",
	"format:check",
}
