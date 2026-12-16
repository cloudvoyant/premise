package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var ErrProjectNotFound = errors.New("project not found")

// Public API -----------------------------------------------------------------

// RunRootTask runs a named Mise task from the workspace root.
// When task is cyclo and the root mise.toml does not declare it, Premise runs cyclo per project.
func RunRootTask(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	if task == "cyclo" {
		runner := miseRunner{Stdin: stdin, Stdout: stdout, Stderr: stderr, Ceiling: filepath.Dir(root)}
		exists, err := runner.taskExists(ctx, root, "cyclo")
		if err != nil {
			return err
		}
		if !exists {
			manifest, loadErr := LoadManifest(filepath.Join(root, ManifestFilename))
			if loadErr != nil {
				return loadErr
			}
			for _, project := range manifest.Workspace.Projects {
				if err := RunProjectTask(ctx, root, project.Name, "cyclo", stdin, stdout, stderr, arguments...); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return runMiseTask(ctx, root, root, task, stdin, stdout, stderr, arguments...)
}

// RunProjectContracts runs a named task for every generated project from the workspace root.
func RunProjectContracts(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	return runMiseTask(ctx, root, root, "//...:"+task, stdin, stdout, stderr, arguments...)
}

// RunProjectTask runs a named Mise task from a generated project, falling back to backend
// static-analysis defaults when a project does not declare format, lint, or cyclo.
func RunProjectTask(ctx context.Context, root, projectName, task string, stdin io.Reader, stdout, stderr io.Writer, arguments ...string) error {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	for _, project := range manifest.Workspace.Projects {
		if project.Name != projectName {
			continue
		}
		directory := filepath.Join(root, project.Path)
		if isStaticAnalysisHook(task) {
			runner := miseRunner{Stdin: stdin, Stdout: stdout, Stderr: stderr, Ceiling: filepath.Dir(root)}
			exists, existErr := runner.taskExists(ctx, directory, task)
			if existErr != nil {
				return existErr
			}
			if !exists {
				handled, fallbackErr := runStaticAnalysisFallback(ctx, root, directory, project.Path, manifest, task, runner)
				if fallbackErr != nil {
					return fallbackErr
				}
				if handled {
					return nil
				}
				if task == "cyclo" {
					return nil
				}
			}
		}
		return runMiseTask(ctx, root, directory, task, stdin, stdout, stderr, arguments...)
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

func isStaticAnalysisHook(task string) bool {
	switch task {
	case "format", "format:check", "lint", "lint:fix", "cyclo":
		return true
	default:
		return false
	}
}

func staticAnalysisToolSpecs(tools map[string]string) []string {
	keys := make([]string, 0, len(tools))
	for name := range tools {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	specs := make([]string, 0, len(keys))
	for _, name := range keys {
		version := tools[name]
		if version != "" {
			specs = append(specs, name+"@"+version)
		} else {
			specs = append(specs, name)
		}
	}
	return specs
}

func writeTemporaryFallbackFiles(directory string, files map[string]string) (func(), error) {
	if len(files) == 0 {
		return func() {}, nil
	}
	var created []string
	cleanup := func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		target := filepath.Join(directory, name)
		if _, err := os.Stat(target); err == nil {
			continue
		}
		if err := os.WriteFile(target, []byte(files[name]), 0o600); err != nil {
			cleanup()
			return nil, fmt.Errorf("write fallback config %s: %w", name, err)
		}
		created = append(created, target)
	}
	return cleanup, nil
}

func runStaticAnalysisFallback(ctx context.Context, root, directory, projectPath string, manifest Config, task string, runner miseRunner) (bool, error) {
	ran, err := executeStaticAnalysisDefaults(root, directory, projectPath, manifest, task, func(args []string) error {
		return runner.run(ctx, directory, nil, args...)
	})
	if err != nil {
		return ran, fmt.Errorf("backend default %s: %w", task, err)
	}
	return ran, nil
}

func executeStaticAnalysisDefaults(root, directory, projectPath string, manifest Config, task string, execMise func([]string) error) (bool, error) {
	defaults, ok, err := StaticAnalysisDefaultsForProject(root, projectPath, manifest)
	if err != nil || !ok {
		return false, err
	}
	cmdText, exists := defaults.Commands[task]
	if !exists || cmdText == "" {
		return false, nil
	}
	stages, err := splitStaticAnalysisStages(cmdText)
	if err != nil {
		return true, err
	}
	cleanup, err := writeTemporaryFallbackFiles(directory, defaults.FallbackFiles)
	if err != nil {
		return true, err
	}
	defer cleanup()
	tools := filterUndeclaredStaticTools(root, projectPath, defaults.Tools)
	toolSpecs := staticAnalysisToolSpecs(tools)
	for _, stage := range stages {
		args := append([]string{"exec"}, toolSpecs...)
		args = append(args, "--")
		args = append(args, stage...)
		if err := execMise(args); err != nil {
			if retryErr, retried := retryMissingCargoComponent(stage, toolSpecs, args, execMise); retried {
				if retryErr == nil {
					continue
				}
				return true, retryErr
			}
			return true, err
		}
	}
	return true, nil
}

func retryMissingCargoComponent(stage, toolSpecs, args []string, execMise func([]string) error) (error, bool) {
	if len(stage) < 2 || stage[0] != "cargo" {
		return nil, false
	}
	var component string
	switch stage[1] {
	case "clippy":
		component = "clippy"
	case "fmt":
		component = "rustfmt"
	default:
		return nil, false
	}
	probeArgs := append([]string{"exec"}, toolSpecs...)
	probeArgs = append(probeArgs, "--", "cargo", stage[1], "--version")
	if execMise(probeArgs) == nil {
		return nil, false
	}
	addArgs := append([]string{"exec"}, toolSpecs...)
	addArgs = append(addArgs, "--", "rustup", "component", "add", component)
	if addErr := execMise(addArgs); addErr != nil {
		return nil, false
	}
	return execMise(args), true
}

func filterUndeclaredStaticTools(root, projectPath string, tools map[string]string) map[string]string {
	if len(tools) == 0 {
		return nil
	}
	declared := collectDeclaredMiseTools(root, []Project{{Path: projectPath}})
	filtered := make(map[string]string, len(tools))
	for name, version := range tools {
		if declared[name] {
			continue
		}
		filtered[name] = version
	}
	return filtered
}

func splitStaticAnalysisStages(cmdText string) ([][]string, error) {
	parts := strings.Split(cmdText, "&&")
	stages := make([][]string, 0, len(parts))
	for _, part := range parts {
		argv, err := parseStaticAnalysisArgv(part)
		if err != nil {
			return nil, err
		}
		if len(argv) == 0 {
			continue
		}
		stages = append(stages, argv)
	}
	if len(stages) == 0 {
		return nil, fmt.Errorf("empty static analysis command %q", cmdText)
	}
	return stages, nil
}

func parseStaticAnalysisArgv(input string) ([]string, error) {
	var args []string
	var current strings.Builder
	inSingle := false
	inDouble := false
	hasToken := false
	for i := 0; i < len(input); i++ {
		ch := input[i]
		switch {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			} else {
				current.WriteByte(ch)
			}
		case inDouble:
			if ch == '"' {
				inDouble = false
			} else {
				current.WriteByte(ch)
			}
		case ch == '\'':
			inSingle = true
			hasToken = true
		case ch == '"':
			inDouble = true
			hasToken = true
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			if hasToken {
				args = append(args, current.String())
				current.Reset()
				hasToken = false
			}
		default:
			current.WriteByte(ch)
			hasToken = true
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in static analysis command %q", input)
	}
	if hasToken {
		args = append(args, current.String())
	}
	return args, nil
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
