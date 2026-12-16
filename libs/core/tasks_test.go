package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRootTaskPassesArguments(t *testing.T) {
	root := t.TempDir()
	capture := installMiseTaskShim(t)

	if err := RunRootTask(t.Context(), root, "lint:fix", nil, nil, nil, "--check"); err != nil {
		t.Fatal(err)
	}
	want := resolvedTaskPath(t, root) + "|run lint:fix --check\n"
	if got := readTaskCapture(t, capture); got != want {
		t.Fatalf("RunRootTask() = %q, want %q", got, want)
	}
}

func TestRunProjectContractsRunsFromWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	capture := installMiseTaskShim(t)

	if err := RunProjectContracts(t.Context(), root, "install", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	want := resolvedTaskPath(t, root) + "|run //...:install\n"
	if got := readTaskCapture(t, capture); got != want {
		t.Fatalf("RunProjectContracts() = %q, want %q", got, want)
	}
}

func TestRunProjectTaskRunsFromDeclaredProject(t *testing.T) {
	root := t.TempDir()
	manifest := NewManifest("fixture")
	manifest.Workspace.Kind = ProjectKindMonorepo
	manifest.Workspace.Projects = []Project{{Name: "api", Template: "example:app", Path: "apps/api"}}
	if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
		t.Fatal(err)
	}
	projectRoot := filepath.Join(root, "apps", "api")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	capture := installMiseTaskShim(t)

	if err := RunProjectTask(t.Context(), root, "api", "test", nil, nil, nil, "--all"); err != nil {
		t.Fatal(err)
	}
	want := resolvedTaskPath(t, projectRoot) + "|run test --all\n"
	if got := readTaskCapture(t, capture); got != want {
		t.Fatalf("RunProjectTask() = %q, want %q", got, want)
	}
}

func TestRunProjectTaskRejectsUnknownProject(t *testing.T) {
	root := t.TempDir()
	if err := SaveManifest(filepath.Join(root, ManifestFilename), NewManifest("fixture")); err != nil {
		t.Fatal(err)
	}

	err := RunProjectTask(t.Context(), root, "missing", "test", nil, nil, nil)
	if !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("RunProjectTask() error = %v, want ErrProjectNotFound", err)
	}
}

func TestInstallDevToolsInstallsWorkspaceAndProjects(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "apps", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "apps", "api", "mise.toml"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	capture := installMiseTaskShim(t)
	var output bytes.Buffer

	if err := InstallDevTools(t.Context(), root, &output, &output); err != nil {
		t.Fatal(err)
	}
	resolvedRoot := resolvedTaskPath(t, root)
	want := resolvedRoot + "|install\n" + resolvedRoot + "|install --monorepo\n"
	if got := readTaskCapture(t, capture); got != want {
		t.Fatalf("InstallDevTools() = %q, want %q", got, want)
	}
}

func TestStaticAnalysisFallbackExecution(t *testing.T) {
	t.Run("when a project pins rust in mise.toml and runs default cyclo", func(t *testing.T) {
		root := t.TempDir()
		projectDir := filepath.Join(root, "apps", "cli")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte("[tools]\nrust = \"1.94.0\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		useTestPackageManagers(t, testPackageManager{
			id: "cargo",
			staticDefaults: func(_, _ string) (StaticAnalysisDefaults, bool, error) {
				return StaticAnalysisDefaults{
					Tools: map[string]string{"rust": "stable"},
					Commands: map[string]string{
						"cyclo": "cargo clippy -p cli --all-targets -- -D clippy::cognitive_complexity",
					},
				}, true, nil
			},
		})
		manifest := NewManifest("fixture")
		var calls [][]string

		ran, err := executeStaticAnalysisDefaults(root, projectDir, "apps/cli", manifest, "cyclo", func(args []string) error {
			calls = append(calls, append([]string(nil), args...))
			return nil
		})

		t.Run("it omits rust@stable and executes cargo directly without sh", func(t *testing.T) {
			if err != nil || !ran {
				t.Fatalf("executeStaticAnalysisDefaults() = (%v, %v)", ran, err)
			}
			if len(calls) != 1 {
				t.Fatalf("expected 1 mise exec call, got %d: %#v", len(calls), calls)
			}
			got := strings.Join(calls[0], " ")
			want := "exec -- cargo clippy -p cli --all-targets -- -D clippy::cognitive_complexity"
			if got != want {
				t.Fatalf("mise exec args = %q, want %q", got, want)
			}
		})
	})

	t.Run("when a default command chains two stages with &&", func(t *testing.T) {
		root := t.TempDir()
		projectDir := filepath.Join(root, "apps", "web")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		useTestPackageManagers(t, testPackageManager{
			id: "bun",
			staticDefaults: func(_, _ string) (StaticAnalysisDefaults, bool, error) {
				return StaticAnalysisDefaults{
					Tools: map[string]string{"npm:oxlint": "latest"},
					Commands: map[string]string{
						"lint": "oxlint . && bun x tsc --noEmit",
					},
				}, true, nil
			},
		})
		manifest := NewManifest("fixture")
		var calls [][]string

		ran, err := executeStaticAnalysisDefaults(root, projectDir, "apps/web", manifest, "lint", func(args []string) error {
			calls = append(calls, append([]string(nil), args...))
			return nil
		})

		t.Run("it runs each stage sequentially without sh", func(t *testing.T) {
			if err != nil || !ran {
				t.Fatalf("executeStaticAnalysisDefaults() = (%v, %v)", ran, err)
			}
			if len(calls) != 2 {
				t.Fatalf("expected 2 mise exec calls, got %d: %#v", len(calls), calls)
			}
			if got := strings.Join(calls[0], " "); got != "exec npm:oxlint@latest -- oxlint ." {
				t.Fatalf("first call = %q", got)
			}
			if got := strings.Join(calls[1], " "); got != "exec npm:oxlint@latest -- bun x tsc --noEmit" {
				t.Fatalf("second call = %q", got)
			}
		})
	})

	t.Run("when a pinned rust toolchain is missing the clippy component", func(t *testing.T) {
		root := t.TempDir()
		projectDir := filepath.Join(root, "apps", "cli")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte("[tools]\nrust = \"1.88.0\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		useTestPackageManagers(t, testPackageManager{
			id: "cargo",
			staticDefaults: func(_, _ string) (StaticAnalysisDefaults, bool, error) {
				return StaticAnalysisDefaults{
					Tools: map[string]string{"rust": "stable"},
					Commands: map[string]string{
						"cyclo": "cargo clippy -p cli --all-targets -- -D clippy::cognitive_complexity",
					},
				}, true, nil
			},
		})
		manifest := NewManifest("fixture")
		installed := false
		var calls []string

		ran, err := executeStaticAnalysisDefaults(root, projectDir, "apps/cli", manifest, "cyclo", func(args []string) error {
			joined := strings.Join(args, " ")
			calls = append(calls, joined)
			switch {
			case strings.Contains(joined, "rustup component add clippy"):
				installed = true
				return nil
			case strings.Contains(joined, "cargo clippy") && !installed:
				return errors.New("cargo-clippy is not installed")
			default:
				return nil
			}
		})

		t.Run("it installs clippy on the pinned toolchain and retries once", func(t *testing.T) {
			if err != nil || !ran {
				t.Fatalf("executeStaticAnalysisDefaults() = (%v, %v)", ran, err)
			}
			want := []string{
				"exec -- cargo clippy -p cli --all-targets -- -D clippy::cognitive_complexity",
				"exec -- cargo clippy --version",
				"exec -- rustup component add clippy",
				"exec -- cargo clippy -p cli --all-targets -- -D clippy::cognitive_complexity",
			}
			if strings.Join(calls, "\n") != strings.Join(want, "\n") {
				t.Fatalf("calls =\n%s\nwant\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
			}
		})
	})
}

func installMiseTaskShim(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	capture := filepath.Join(t.TempDir(), "mise-calls")
	shim := "#!/bin/sh\nprintf '%s|%s\\n' \"$PWD\" \"$*\" >> \"$CAPTURE\"\n"
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CAPTURE", capture)
	return capture
}

func readTaskCapture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\\", "/")
}

func resolvedTaskPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestRunProjectTaskCycloOverrideAndSkip(t *testing.T) {
	t.Run("when a project declares a custom cyclo task", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("fixture")
		manifest.Workspace.Kind = ProjectKindMonorepo
		manifest.Workspace.Projects = []Project{{Name: "api", Path: "apps/api"}}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		projectRoot := filepath.Join(root, "apps", "api")
		if err := os.MkdirAll(projectRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		capture := installMiseTaskShim(t)

		err := RunProjectTask(t.Context(), root, "api", "cyclo", nil, nil, nil)

		t.Run("it runs the project override via mise run cyclo", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(readTaskCapture(t, capture), "|run cyclo\n") {
				t.Fatalf("expected mise run cyclo, got:\n%s", readTaskCapture(t, capture))
			}
		})
	})

	t.Run("when a project has no cyclo task and no matching backend", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("fixture")
		manifest.Workspace.Kind = ProjectKindMonorepo
		manifest.Workspace.Projects = []Project{{Name: "docs", Path: "apps/docs"}}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		projectRoot := filepath.Join(root, "apps", "docs")
		if err := os.MkdirAll(projectRoot, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := t.TempDir()
		shim := `#!/bin/sh
if [ "$1" = "task" ] && [ "$2" = "info" ]; then
  printf 'Task not found\n' >&2
  exit 1
fi
exit 9
`
		if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(shim), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

		err := RunProjectTask(t.Context(), root, "docs", "cyclo", nil, nil, nil)

		t.Run("it skips cyclo cleanly", func(t *testing.T) {
			if err != nil {
				t.Fatalf("expected nil, got %v", err)
			}
		})
	})
}
