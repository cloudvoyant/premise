package core

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Public API -----------------------------------------------------------------

// InstallDevTools installs Mise tools declared by the workspace, generated projects,
// and built-in backend static-analysis defaults for projects that match a backend.
func InstallDevTools(ctx context.Context, root string, stdout, stderr io.Writer) error {
	runner := miseRunner{Stdout: stdout, Stderr: stderr, Ceiling: filepath.Dir(root)}
	if err := runner.run(ctx, root, nil, "install"); err != nil {
		return fmt.Errorf("mise install: %w", err)
	}
	hasProjectConfigs, err := HasProjectMiseConfigs(root)
	if err != nil {
		return err
	}
	if !hasProjectConfigs {
		fmt.Fprintln(stdout, "No project mise.toml files found; installed the active workspace and global mise tools.")
	} else if err := runner.run(ctx, root, nil, "install", "--monorepo"); err != nil {
		return fmt.Errorf("mise install: %w", err)
	}
	return installMissingBackendStaticTools(ctx, root, runner)
}

// Private helpers ------------------------------------------------------------

func installMissingBackendStaticTools(ctx context.Context, root string, runner miseRunner) error {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil || len(manifest.Workspace.Projects) == 0 {
		return nil
	}
	declaredTools := collectDeclaredMiseTools(root, manifest.Workspace.Projects)
	needed := map[string]string{}
	for _, project := range manifest.Workspace.Projects {
		defaults, ok, defErr := StaticAnalysisDefaultsForProject(root, project.Path, manifest)
		if defErr != nil || !ok {
			continue
		}
		for tool, version := range defaults.Tools {
			if declaredTools[tool] {
				continue
			}
			needed[tool] = version
		}
	}
	if len(needed) == 0 {
		return nil
	}
	specs := staticAnalysisToolSpecs(needed)
	sort.Strings(specs)
	args := append([]string{"install"}, specs...)
	if err := runner.run(ctx, root, nil, args...); err != nil {
		return fmt.Errorf("mise install static analysis tools: %w", err)
	}
	return nil
}

func collectDeclaredMiseTools(root string, projects []Project) map[string]bool {
	declared := map[string]bool{}
	inspect := func(path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		cfg, err := ExtractMiseConfig(path, data)
		if err != nil {
			return
		}
		for name := range cfg.Tools {
			declared[name] = true
		}
	}
	inspect(filepath.Join(root, "mise.toml"))
	for _, project := range projects {
		inspect(filepath.Join(root, filepath.FromSlash(project.Path), "mise.toml"))
	}
	return declared
}
