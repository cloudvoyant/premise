package core

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Fixtures -------------------------------------------------------------------

type generationTestProvider struct {
	testPackageManager
}

type workspaceGenerationProvider struct {
	testPackageManager
	prepare func(PackageGenerationContext) ([]MergeEntry, error)
	paths   []string
}

type fixedQuestionnaire map[string]string

// Tests ----------------------------------------------------------------------

func TestGenerateProviderIntegration(t *testing.T) {
	t.Run("when a selected provider prepares workspace files", func(t *testing.T) {
		provider := generationTestProvider{testPackageManager: testPackageManager{id: "future"}}
		useTestPackageManagers(t, provider)
		root, source := t.TempDir(), t.TempDir()
		if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("project\n"), 0644); err != nil {
			t.Fatal(err)
		}

		plan, err := BuildGeneratePlan(GenerateParameters{PackageManagers: []string{"future"}, ClientRepoRoot: root, TemplateRoot: source, ProjectPath: "libs/example", TemplateKind: "lib"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = plan.close() })
		if err := prepareWorkspaceCandidate(plan, t.TempDir(), true); err != nil {
			t.Fatal(err)
		}

		t.Run("it stages the files without changing the workspace", func(t *testing.T) {
			if len(plan.Entries) != 1 || plan.Entries[0].Path != "future.lock" {
				t.Fatalf("selected provider was bypassed: %v", plan.Entries)
			}
			if _, err := os.Stat(filepath.Join(root, "future.lock")); !os.IsNotExist(err) {
				t.Fatal("planning modified the workspace")
			}

			stages := []string{plan.stage, plan.selectedStage}
			if err := plan.close(); err != nil {
				t.Fatal(err)
			}
			for _, stage := range stages {
				if _, err := os.Stat(stage); !os.IsNotExist(err) {
					t.Fatalf("generation stage remains: %s (%v)", stage, err)
				}
			}
		})
	})

}

func TestGeneratePackageSettings(t *testing.T) {
	t.Run("when a template declares package settings", func(t *testing.T) {
		for _, public := range []string{"true", "false"} {
			t.Run("when public is "+public, func(t *testing.T) {
				installMiseTestShim(t, false)
				template := templateFixture("premise-configurable-lib", "lib")
				template.Questions = append(template.Questions, Question{Prompt: "API:", Type: "select", Populate: "package.public", Choices: []string{"true", "false"}})
				template.Substitutions = map[string]string{"premise-configurable-lib": "name"}
				template.Package = &PackageDeclaration{Main: "cmd/tool", Binary: "tool-premise-configurable-lib"}
				registry := writeRegistryFixture(t, template)
				restore := overrideResolveRepository(map[string]string{"cloudvoyant/package-fixture": registry})
				t.Cleanup(restore)
				root := filepath.Join(t.TempDir(), "workspace")
				if _, err := InitializeWorkspace(root, "[tasks.build]\nrun = 'echo ok'\n"); err != nil {
					t.Fatal(err)
				}

				err := Generate(t.Context(), root, "cloudvoyant/package-fixture:premise-configurable-lib", fixedGenerateOptions(fixedQuestionnaire{"name": "math", "package.public": public}), io.Discard)

				t.Run("it records substituted settings in premise.yaml", func(t *testing.T) {
					if err != nil {
						t.Fatal(err)
					}
					manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
					if err != nil {
						t.Fatal(err)
					}
					declaration := manifest.Workspace.Projects[0].Package
					if declaration == nil || declaration.Public == nil {
						t.Fatal("the public answer was not recorded")
					}
					if declaration.IsPublic() != (public == "true") {
						t.Fatalf("public = %v, want %s", *declaration.Public, public)
					}
					if declaration.Binary != "tool-math" || declaration.Main != "cmd/tool" {
						t.Fatalf("executable settings were not resolved: %+v", declaration)
					}
					if manifest.PublicationTargets()[0].Package != declaration {
						t.Fatal("publication targets lost the project settings")
					}
					if template.Package.Public != nil {
						t.Fatal("generation changed the source template declaration")
					}
				})
			})
		}
	})
}

func TestGenerateRecordsQualifiedSelector(t *testing.T) {
	installMiseTestShim(t, false)
	cargoRegistry := writeRegistryFixture(t, templateFixture("premise-rust-lib", "lib"))
	defer overrideResolveRepository(map[string]string{
		"cloudvoyant/premise-cargo": cargoRegistry,
	})()

	workspace := filepath.Join(t.TempDir(), "workspace")
	if _, err := InitializeWorkspace(workspace, "[tasks.build]\nrun = 'echo ok'\n"); err != nil {
		t.Fatal(err)
	}

	const selector = "cloudvoyant/premise-cargo:premise-rust-lib"
	if err := Generate(context.Background(), workspace, selector, fixedGenerateOptions(fixedQuestionnaire{"name": "orders"}), io.Discard); err != nil {
		t.Fatal(err)
	}

	manifest, err := LoadManifest(filepath.Join(workspace, ManifestFilename))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Workspace.Projects) != 1 {
		t.Fatalf("got %d projects, want 1", len(manifest.Workspace.Projects))
	}
	project := manifest.Workspace.Projects[0]
	if project.Template != selector {
		t.Fatalf("recorded template = %q, want %q", project.Template, selector)
	}
	if project.Path != "libs/orders" {
		t.Fatalf("recorded path = %q, want libs/orders", project.Path)
	}
	if _, err := os.Stat(filepath.Join(workspace, "libs", "orders")); err != nil {
		t.Fatalf("generated destination missing: %v", err)
	}
}

func TestGenerateOmitsPersistedAnswers(t *testing.T) {
	t.Run("when generating a project from a template with questions", func(t *testing.T) {
		installMiseTestShim(t, false)
		template := templateFixture("premise-app", "app")
		template.Questions = append(template.Questions, Question{Prompt: "Owner:", Type: "string", Populate: "owner"})
		template.Substitutions = map[string]string{"premise-app": "name", "OWNER": "owner"}
		registry := writeRegistryFixture(t, template)
		writeTestFile(t, filepath.Join(registry, "templates/premise-app/README.md"), "owner=OWNER\n", 0o644)
		workspace := filepath.Join(t.TempDir(), "workspace")
		if _, err := InitializeWorkspace(workspace, "monorepo_root = true\n"); err != nil {
			t.Fatal(err)
		}

		err := Generate(t.Context(), workspace, registry+":premise-app", fixedGenerateOptions(fixedQuestionnaire{"name": "orders", "owner": "platform"}), io.Discard)

		t.Run("it substitutes answers into files without writing answers to premise.yaml", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			readme, err := os.ReadFile(filepath.Join(workspace, "apps/orders/README.md"))
			if err != nil {
				t.Fatal(err)
			}
			if string(readme) != "owner=platform\n" {
				t.Fatalf("readme = %q, want owner=platform", string(readme))
			}
			rawManifest, err := os.ReadFile(filepath.Join(workspace, ManifestFilename))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawManifest), "answers:") {
				t.Fatalf("premise.yaml persisted answers:\n%s", string(rawManifest))
			}
		})
	})
}

func TestGenerateMergesSharedFilesWithSelectedTemplate(t *testing.T) {
	installMiseTestShim(t, false)
	template := templateFixture("premise-rust-lib", "lib")
	template.Substitutions = map[string]string{"shared-placeholder": "name"}
	cargoRegistry := writeRegistryFixture(t, template)
	if err := os.WriteFile(filepath.Join(cargoRegistry, ".shared-config"), []byte("name=shared-placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cargoRegistry, "mise.toml"), []byte("[tasks.build]\nrun = 'echo shared'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setRegistryWorkspaceFiles(t, cargoRegistry, ".shared-config", "mise.toml")
	defer overrideResolveRepository(map[string]string{
		"cloudvoyant/premise-cargo": cargoRegistry,
	})()

	workspace := filepath.Join(t.TempDir(), "workspace")
	if _, err := InitializeWorkspace(workspace, "[tasks.build]\nrun = 'echo ok'\n"); err != nil {
		t.Fatal(err)
	}

	const selector = "cloudvoyant/premise-cargo:premise-rust-lib"
	if err := Generate(context.Background(), workspace, selector, fixedGenerateOptions(fixedQuestionnaire{"name": "orders"}), io.Discard); err != nil {
		t.Fatal(err)
	}

	destination := filepath.Join(workspace, "libs", "orders")
	shared, err := os.ReadFile(filepath.Join(workspace, ".shared-config"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(shared), "name=orders\n"; got != want {
		t.Fatalf("workspace shared file = %q, want %q", got, want)
	}
	workspaceMise, err := os.ReadFile(filepath.Join(workspace, "mise.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(workspaceMise), "[tasks]\n[tasks.build]\nrun = ['echo shared', 'echo ok']\n"; got != want {
		t.Fatalf("workspace mise.toml = %q, want %q", got, want)
	}
	projectMise, err := os.ReadFile(filepath.Join(destination, "mise.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(projectMise), "[tasks.build]\nrun = 'echo ok'\n"; got != want {
		t.Fatalf("selected project mise.toml = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(destination, ".shared-config")); !os.IsNotExist(err) {
		t.Fatalf("shared root file was copied into selected project: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "premise-rust-lib")); err == nil {
		t.Fatal("template directory was copied as shared content")
	} else if !os.IsNotExist(err) {
		t.Fatalf("inspect unexpected shared directory: %v", err)
	}
}

func TestGenerateToolPreflightFailureLeavesDestinationAndManifestUntouched(t *testing.T) {
	installScopedMiseTestShim(t, "premise-tool-preflight-")
	registry := writeRegistryFixture(t, templateFixture("app", "app"))
	selected := filepath.Join(registry, "templates", "app")
	writeTestFile(t, filepath.Join(registry, "mise.toml"), "[tools]\nbun = '1.2'\n", 0o644)
	setRegistryWorkspaceFiles(t, registry, "mise.toml")
	writeTestFile(t, filepath.Join(selected, "mise.toml"), "[tasks.install]\nrun = 'true'\n", 0o644)

	workspace := filepath.Join(t.TempDir(), "workspace")
	manifestPath, err := InitializeWorkspace(workspace, "monorepo_root = true\n[tools]\nbun = '1.1'\n")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(t.TempDir(), "temp")
	if err := os.MkdirAll(temp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temp)

	err = Generate(context.Background(), workspace, registry+":app", fixedGenerateOptions(fixedQuestionnaire{"name": "orders"}), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "tool update bun 1.1 -> 1.2 failed") {
		t.Fatalf("error = %v", err)
	}
	assertGenerationFailureCleanup(t, workspace, filepath.Join("apps", "orders"), manifestPath, before, temp)
}

func TestGenerateCandidateFailureLeavesDestinationAndManifestUntouched(t *testing.T) {
	installScopedMiseTestShim(t, "premise-candidate-validation-")
	registry := writeRegistryFixture(t, templateFixture("app", "app"))
	workspace := filepath.Join(t.TempDir(), "workspace")
	manifestPath, err := InitializeWorkspace(workspace, "monorepo_root = true\n")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(t.TempDir(), "temp")
	if err := os.MkdirAll(temp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temp)

	err = Generate(context.Background(), workspace, registry+":app", fixedGenerateOptions(fixedQuestionnaire{"name": "orders"}), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "generated candidate validation failed") {
		t.Fatalf("error = %v", err)
	}
	assertGenerationFailureCleanup(t, workspace, filepath.Join("apps", "orders"), manifestPath, before, temp)
}

func TestGenerateProjectRegistrationFailureRemovesCommittedDestination(t *testing.T) {
	installMiseTestShim(t, false)
	useTestPackageManagers(t, generationTestProvider{testPackageManager: testPackageManager{id: "future"}})
	registry := writeRegistryFixture(t, templateFixture("app", "app"))
	writeTestFile(t, filepath.Join(registry, ".shared-config"), "shared\n", 0o640)
	setRegistryWorkspaceFiles(t, registry, ".shared-config")
	workspace := filepath.Join(t.TempDir(), "workspace")
	manifestPath, err := InitializeWorkspace(workspace, "monorepo_root = true\n")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Workspace.PackageManagers = []string{"future"}
	writeTestFile(t, filepath.Join(workspace, "future.lock"), "original native\n", 0640)
	manifest.Workspace.Projects = append(manifest.Workspace.Projects, Project{Name: "orders", Template: "old:app", Path: "apps/orders"})
	if err := SaveManifest(manifestPath, manifest); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}

	err = Generate(context.Background(), workspace, registry+":app", fixedGenerateOptions(fixedQuestionnaire{"name": "orders"}), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "project \"orders\" is already registered") {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "apps", "orders")); !os.IsNotExist(err) {
		t.Fatalf("destination exists after registration failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".shared-config")); !os.IsNotExist(err) {
		t.Fatalf("shared workspace file exists after registration failure: %v", err)
	}
	native, nativeErr := os.ReadFile(filepath.Join(workspace, "future.lock"))
	if nativeErr != nil || string(native) != "original native\n" {
		t.Fatalf("native output was not restored: %q %v", native, nativeErr)
	}
	info, statErr := os.Stat(filepath.Join(workspace, "future.lock"))
	if statErr != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("native output mode was not restored: %v %v", info, statErr)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("manifest changed after registration failure:\n%s", after)
	}
}

func TestBuildGeneratePlanSortsAndResolvesFocusedConflicts(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(filepath.Join(selected, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(registry, ".gitignore"), "shared-placeholder\n", 0o644)
	writeTestFile(t, filepath.Join(registry, "NOTICE"), "shared\n", 0o640)
	writeTestFile(t, filepath.Join(workspace, ".gitignore"), "!shared-placeholder\n", 0o644)
	writeTestFile(t, filepath.Join(workspace, "NOTICE"), "client\n", 0o600)
	writeTestFile(t, filepath.Join(selected, "main.txt"), "hello shared-placeholder\n", 0o644)
	writeTestFile(t, filepath.Join(registry, "templates", "sibling", "ignored.txt"), "ignored\n", 0o644)
	resolver := MergeDecisions{"NOTICE": {Choice: MergeChoiceKeepShared}}
	destination := filepath.Join(workspace, "apps", "orders")

	plan, err := BuildGeneratePlan(GenerateParameters{RegistryRoot: registry, RegistryWorkspaceFiles: []string{".gitignore", "NOTICE"}, TemplateRoot: selected, ClientRepoRoot: workspace, ProjectPath: "apps/orders", Substitutions: map[string]string{"shared-placeholder": "orders"}, TemplateKind: "app", TemplateIdentity: "app", ResolveConflict: resolver.Resolve})
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, len(plan.Entries))
	for index, entry := range plan.Entries {
		paths[index] = entry.Path
	}
	wantPaths := []string{".gitignore", "NOTICE"}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("root paths = %#v, want %#v", paths, wantPaths)
	}
	if got := string(plan.Entries[0].Output.Data); got != "orders\n!shared-placeholder\n" {
		t.Fatalf("merged root .gitignore = %q", got)
	}
	if plan.Entries[0].Strategy != MergeStrategyOrderedLines || plan.Entries[1].Strategy != MergeStrategyWholeFile {
		t.Fatalf("unexpected strategies: %#v", plan.Entries)
	}
	if got := string(plan.Entries[1].Output.Data); got != "shared\n" || plan.Entries[1].Output.Mode.Perm() != 0o640 {
		t.Fatalf("NOTICE output = %q mode %o", got, plan.Entries[1].Output.Mode.Perm())
	}

	if err := materializeGeneratePlan(plan, destination); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(destination, "main.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(content); got != "hello orders\n" {
		t.Fatalf("selected main.txt = %q", got)
	}
	if info, err := os.Stat(filepath.Join(destination, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("selected empty directory missing: %v", err)
	}
	if err := materializeRootEntries(plan.Entries, workspace, false); err != nil {
		t.Fatal(err)
	}
	rootNotice, err := os.ReadFile(filepath.Join(workspace, "NOTICE"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(rootNotice); got != "shared\n" {
		t.Fatalf("workspace NOTICE = %q", got)
	}
}

func TestBuildGeneratePlanExpandsOnlyDeclaredRegistryRootFiles(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(registry, "mise.toml"), "[tools]\nbun = '1.2'\n", 0o644)
	writeTestFile(t, filepath.Join(registry, "package.json"), "{}\n", 0o644)
	writeTestFile(t, filepath.Join(registry, ManifestFilename), "registry metadata\n", 0o644)
	writeTestFile(t, filepath.Join(registry, "nested", "ignored.toml"), "ignored\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "main.txt"), "selected\n", 0o644)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}

	plan, err := BuildGeneratePlan(GenerateParameters{
		RegistryRoot:           registry,
		RegistryWorkspaceFiles: []string{"*.toml", "package.json"},
		TemplateRoot:           selected,
		ClientRepoRoot:         workspace,
		ProjectPath:            "apps/orders",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	paths := make([]string, len(plan.Entries))
	for index, entry := range plan.Entries {
		paths[index] = entry.Path
	}
	if want := []string{"mise.toml", "package.json"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("workspace files = %#v, want %#v", paths, want)
	}

	_, err = BuildGeneratePlan(GenerateParameters{
		RegistryRoot:           registry,
		RegistryWorkspaceFiles: []string{"*.yaml"},
		TemplateRoot:           selected,
		ClientRepoRoot:         workspace,
		ProjectPath:            "apps/other",
	})
	if err == nil || !strings.Contains(err.Error(), "matched no direct regular root files") {
		t.Fatalf("premise.yaml exclusion error = %v", err)
	}
}

func TestBuildGeneratePlanRejectsDeclaredWorkspaceSymlink(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(registry, "actual.toml"), "[tools]\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "main.txt"), "selected\n", 0o644)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual.toml", filepath.Join(registry, "linked.toml")); err != nil {
		t.Skipf("create symlink: %v", err)
	}

	_, err := BuildGeneratePlan(GenerateParameters{
		RegistryRoot:           registry,
		RegistryWorkspaceFiles: []string{"linked.toml"},
		TemplateRoot:           selected,
		ClientRepoRoot:         workspace,
		ProjectPath:            "apps/orders",
	})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("workspace symlink error = %v", err)
	}
}

func TestBuildGeneratePlanKeepsSharedRootSeparateFromSelectedTree(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(registry, "config"), "shared\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "config", "nested.txt"), "selected\n", 0o644)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(workspace, "apps", "orders")

	plan, err := BuildGeneratePlan(GenerateParameters{RegistryRoot: registry, RegistryWorkspaceFiles: []string{"config"}, TemplateRoot: selected, ClientRepoRoot: workspace, ProjectPath: "apps/orders", TemplateIdentity: "selected"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(plan.Entries), 1; got != want {
		t.Fatalf("entries = %#v, want %d entry", plan.Entries, want)
	}
	if entry := plan.Entries[0]; entry.Path != "config" || entry.Output.Kind != "file" {
		t.Fatalf("root config entry = %#v", entry)
	}

	if err := materializeGeneratePlan(plan, destination); err != nil {
		t.Fatal(err)
	}
	selectedContent, err := os.ReadFile(filepath.Join(destination, "config", "nested.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(selectedContent); got != "selected\n" {
		t.Fatalf("selected config = %q", got)
	}
	if err := materializeRootEntries(plan.Entries, workspace, false); err != nil {
		t.Fatal(err)
	}
	sharedContent, err := os.ReadFile(filepath.Join(workspace, "config"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(sharedContent); got != "shared\n" {
		t.Fatalf("workspace config = %q", got)
	}
}

func TestBuildGeneratePlanDoesNotCoalesceEqualBytesWithDifferentModes(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(root, "selected")
	if err := os.MkdirAll(registry, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(registry, "same"), "same\n", 0o600)
	writeTestFile(t, filepath.Join(root, "same"), "same\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "project.txt"), "selected\n", 0o644)
	decisions := MergeDecisions{"same": {Choice: MergeChoiceUseSelected}}
	calls := []MergeConflict{}
	var resolver MergeConflictResolver = func(conflict MergeConflict) (MergeDecision, error) {
		calls = append(calls, conflict)
		return decisions.Resolve(conflict)
	}
	plan, err := BuildGeneratePlan(GenerateParameters{RegistryRoot: registry, RegistryWorkspaceFiles: []string{"same"}, TemplateRoot: selected, ClientRepoRoot: root, ProjectPath: "output", TemplateIdentity: "selected", ResolveConflict: resolver})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Entries[0].Strategy != MergeStrategyWholeFile || plan.Entries[0].Output.Mode.Perm() != 0o644 {
		t.Fatalf("equal bytes with differing modes were silently coalesced: %#v", plan.Entries[0])
	}
	if len(calls) != 1 {
		t.Fatalf("resolver calls = %d, want 1", len(calls))
	}
}

func TestBuildGeneratePlanRejectsEmptyProjectPathWithoutStaging(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o600)
	temp := filepath.Join(root, "temp")
	if err := os.MkdirAll(temp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("TMPDIR", temp)

	_, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: root})
	if err == nil || !strings.Contains(err.Error(), "project path is required") {
		t.Fatalf("error = %v, want required project path error", err)
	}
	if matches, globErr := filepath.Glob(filepath.Join(root, ".premise-stage-*")); globErr != nil || len(matches) != 0 {
		t.Fatalf("generation stages = %v, err = %v", matches, globErr)
	}
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("selected stages = %v", entries)
	}
}

func TestBuildGeneratePlanRejectsInvalidProjectPaths(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o600)
	for _, projectPath := range []string{filepath.Join(root, "absolute"), filepath.Join("..", "outside")} {
		_, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: root, ProjectPath: projectPath})
		if err == nil || !strings.Contains(err.Error(), "project path") {
			t.Fatalf("project path %q error = %v, want project path validation error", projectPath, err)
		}
	}
}

func TestBuildGeneratePlanRejectsInvalidClientRepoRoot(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o600)
	_, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ProjectPath: "apps/orders"})
	if err == nil || !strings.Contains(err.Error(), "client repository root is required") {
		t.Fatalf("error = %v, want required client root error", err)
	}

	fileRoot := filepath.Join(root, "client-file")
	writeTestFile(t, fileRoot, "not a directory\n", 0o644)
	_, err = BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: fileRoot, ProjectPath: "apps/orders"})
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("error = %v, want non-directory client root error", err)
	}
}

func TestBuildGeneratePlanLeavesDestinationAbsent(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	destination := filepath.Join(root, "workspace", "apps", "orders")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o600)
	plan, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: root, ProjectPath: filepath.Join("workspace", "apps", "orders")})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("destination exists after build: %v", err)
	}
	if _, err := os.Stat(plan.stage); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plan.selectedStage, "main.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plan.stage, "main.txt")); !os.IsNotExist(err) {
		t.Fatalf("stage was materialized during build: %v", err)
	}
}

func TestBuildGeneratePlanPreservesSelectedRootMode(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "selected\n", 0o644)
	if err := os.Chmod(selected, 0o750); err != nil {
		t.Fatal(err)
	}

	plan, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: root, ProjectPath: filepath.Join("workspace", "apps", "orders")})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	if got, want := plan.Root.Mode.Perm(), os.FileMode(0o750); got != want {
		t.Fatalf("planned root mode = %o, want %o", got, want)
	}
	if err := materializeGeneratePlan(plan, plan.stage); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(plan.stage)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o750 {
		t.Fatalf("staged root mode = %o, want 750", got)
	}
}

func TestBuildGeneratePlanRejectsDestinationInsideSource(t *testing.T) {
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	if err := os.MkdirAll(selected, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := BuildGeneratePlan(GenerateParameters{
		TemplateRoot:   selected,
		ClientRepoRoot: selected,
		ProjectPath:    "output",
	})
	if err == nil || !strings.Contains(err.Error(), "inside source") {
		t.Fatalf("error = %v, want destination containment error", err)
	}
	matches, globErr := filepath.Glob(filepath.Join(selected, ".premise-stage-*"))
	if globErr != nil || len(matches) != 0 {
		t.Fatalf("source stages = %v, err = %v", matches, globErr)
	}
}

func TestApplyGeneratePlanCreatesDestinationAndCleansStages(t *testing.T) {
	installMiseTestShim(t, false)
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	destination := filepath.Join(root, "workspace", "apps", "orders")
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o600)
	plan, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: root, ProjectPath: filepath.Join("workspace", "apps", "orders"), TemplateKind: "app"})
	if err != nil {
		t.Fatal(err)
	}
	stage, selectedStage := plan.stage, plan.selectedStage
	if err := ApplyGeneratePlan(context.Background(), plan, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, "main.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("stage leaked: %v", err)
	}
	if _, err := os.Stat(selectedStage); !os.IsNotExist(err) {
		t.Fatalf("selected stage leaked: %v", err)
	}
}

func TestApplyGeneratePlanRestoresEarlierRootFilesWhenPublicationFails(t *testing.T) {
	installMiseTestShim(t, false)
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(registry, "A"), "published first\n", 0o644)
	writeTestFile(t, filepath.Join(registry, "B"), "cannot replace directory\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "main.txt"), "orders\n", 0o644)
	if err := os.MkdirAll(filepath.Join(workspace, "B"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildGeneratePlan(GenerateParameters{
		RegistryRoot:           registry,
		RegistryWorkspaceFiles: []string{"A", "B"},
		TemplateRoot:           selected,
		ClientRepoRoot:         workspace,
		ProjectPath:            filepath.Join("apps", "orders"),
		TemplateKind:           "app",
		ResolveConflict:        MergeDecisions{"B": {Choice: MergeChoiceKeepShared}}.Resolve,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = ApplyGeneratePlan(context.Background(), plan, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cannot replace workspace directory B") {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "A")); !os.IsNotExist(err) {
		t.Fatalf("earlier root publication was not rolled back: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "apps", "orders")); !os.IsNotExist(err) {
		t.Fatalf("destination exists after root publication failure: %v", err)
	}
}

func TestBuildGeneratePlanCleansStagesWhenConflictResolutionFails(t *testing.T) {
	root := t.TempDir()
	registry := filepath.Join(root, "registry")
	selected := filepath.Join(registry, "templates", "app")
	workspace := filepath.Join(root, "workspace")
	destination := filepath.Join(workspace, "apps", "orders")
	writeTestFile(t, filepath.Join(registry, "NOTICE"), "shared\n", 0o644)
	writeTestFile(t, filepath.Join(selected, "project.txt"), "selected\n", 0o644)
	writeTestFile(t, filepath.Join(workspace, "NOTICE"), "client\n", 0o644)
	if _, err := BuildGeneratePlan(GenerateParameters{
		RegistryRoot: registry, RegistryWorkspaceFiles: []string{"NOTICE"}, TemplateRoot: selected, ClientRepoRoot: workspace, ProjectPath: filepath.Join("apps", "orders"),
		ResolveConflict: func(MergeConflict) (MergeDecision, error) { return MergeDecision{Choice: MergeChoiceAbort}, nil },
	}); err == nil {
		t.Fatal("build succeeded, want conflict abort")
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(destination), ".premise-stage-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("sibling stages = %v, err = %v", matches, err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("destination exists after failed build: %v", err)
	}
}

func TestGeneratePlanCandidateDiscardsSuccessOutputAndStopsAfterFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fixture")
	}
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	workspace := filepath.Join(root, "workspace")
	writeTestFile(t, filepath.Join(selected, "mise.toml"), "[tasks.build]\nrun = 'echo build'\n", 0o644)
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildGeneratePlan(GenerateParameters{TemplateRoot: selected, ClientRepoRoot: workspace, ProjectPath: "libs/orders", TemplateKind: "lib"})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.close()
	if err := materializeGeneratePlan(plan, plan.stage); err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "candidates")
	if err := os.MkdirAll(temporary, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temporary)
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "mise.log")
	script := "#!/bin/sh\n" +
		"printf '%s|%s\\n' \"$PREMISE_TEMPLATE_TEST\" \"$*\" >> \"$MISE_LOG\"\n" +
		"if [ \"$*\" = \"run clean\" ]; then printf 'failed stdout: %s\\n' \"$*\"; printf 'failed stderr: %s\\n' \"$*\" >&2; exit 7; fi\n" +
		"printf 'successful stdout: %s\\n' \"$*\"; printf 'successful stderr: %s\\n' \"$*\" >&2\n"
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MISE_LOG", log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	var output bytes.Buffer
	err = validateGeneratePlanCandidate(context.Background(), plan, &output)
	if err == nil || !strings.Contains(err.Error(), "template generated candidate project task clean failed") {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(output.String(), "Validating generated candidate...\n") ||
		!strings.Contains(output.String(), "failed stdout: run clean") ||
		!strings.Contains(output.String(), "failed stderr: run clean") {
		t.Fatalf("failure output = %q", output.String())
	}
	if strings.Contains(output.String(), "successful stdout") || strings.Contains(output.String(), "successful stderr") {
		t.Fatalf("successful command output was not discarded: %q", output.String())
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for index, want := range []string{"1|install", "1|run install", "1|run build", "1|run clean"} {
		if index >= len(lines) || lines[index] != want {
			t.Fatalf("mise calls = %q, want first failure sequence through %q", data, want)
		}
	}
	if len(lines) != 4 {
		t.Fatalf("mise calls continued after failure: %q", data)
	}
	assertDirectoryEmpty(t, temporary)
}

func TestWorkspaceCandidateProjectValidationIncludesRootMiseConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fixture")
	}
	candidate := filepath.Join(t.TempDir(), "candidate")
	project := filepath.Join(candidate, "apps", "orders")
	writeTestFile(t, filepath.Join(candidate, "mise.toml"), "[tools]\nbun = '1.2'\n", 0o644)
	writeTestFile(t, filepath.Join(project, "mise.toml"), "[tasks.build]\nrun = 'true'\n", 0o644)
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "mise.log")
	script := "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$PWD\" \"$MISE_CEILING_PATHS\" \"$*\" >> \"$MISE_LOG\"\n"
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MISE_LOG", log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := validateWorkspaceCandidateContracts(context.Background(), candidate, "apps/orders", "app", "candidate", io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) < 2 {
		t.Fatalf("mise calls = %q", data)
	}
	resolvedCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		t.Fatal(err)
	}
	resolvedProject, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	rootFields := strings.SplitN(lines[0], "|", 3)
	if rootFields[0] != resolvedCandidate || rootFields[1] != filepath.Dir(candidate) {
		t.Fatalf("root validation = %q", lines[0])
	}
	for _, line := range lines[1:] {
		fields := strings.SplitN(line, "|", 3)
		if fields[0] != resolvedProject || fields[1] != candidate {
			t.Fatalf("project validation does not include workspace root: %q", line)
		}
	}
}

func TestGenerateWorkspace(t *testing.T) {
	t.Run("when providers claim the same native root", func(t *testing.T) {
		useTestPackageManagers(t,
			workspaceGenerationProvider{testPackageManager: testPackageManager{id: "first"}},
			workspaceGenerationProvider{testPackageManager: testPackageManager{id: "second"}},
		)
		root, source := t.TempDir(), t.TempDir()
		writeTestFile(t, filepath.Join(source, "README.md"), "selected\n", 0644)

		plan, err := BuildGeneratePlan(GenerateParameters{PackageManagers: []string{"first", "second"}, ClientRepoRoot: root, TemplateRoot: source, ProjectPath: "libs/new", TemplateKind: "lib"})
		if plan != nil {
			t.Cleanup(func() { _ = plan.close() })
		}

		t.Run("it rejects ownership before changing live files", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "owned") {
				t.Fatalf("expected ownership error, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "libs/new")); !os.IsNotExist(err) {
				t.Fatalf("destination exists: %v", err)
			}
		})
	})

	t.Run("when native preparation makes no root edits", func(t *testing.T) {
		for _, failure := range []bool{false, true} {
			scenario := "when contract validation succeeds"
			outcome := "it validates existing source and publishes native outputs"
			if failure {
				scenario = "when contract validation fails"
				outcome = "it discards native outputs after contract failure"
			}
			t.Run(scenario, func(t *testing.T) {
				useTestPackageManagers(t, workspaceGenerationProvider{testPackageManager: testPackageManager{id: "future"}})
				root, source := t.TempDir(), t.TempDir()
				writeTestFile(t, filepath.Join(root, "mise.toml"), "monorepo_root = true\n[tasks.install]\nrun = 'true'\n", 0644)
				writeTestFile(t, filepath.Join(root, "shared/helper.txt"), "existing source\n", 0644)
				writeTestFile(t, filepath.Join(root, "libs/bin/mise.toml"), "[tasks.install]\nrun = 'true'\n", 0644)
				writeTestFile(t, filepath.Join(root, ".cargo/config.toml"), "[net]\noffline = true\n", 0644)
				writeTestFile(t, filepath.Join(root, "future.lock"), "original\n", 0640)
				writeTestFile(t, filepath.Join(source, "mise.toml"), "[tasks.install]\nrun = 'true'\n", 0644)
				script, err := os.ReadFile("testdata/package-generation/mise.sh")
				if err != nil {
					t.Fatal(err)
				}
				bin := t.TempDir()
				writeTestFile(t, filepath.Join(bin, "mise"), string(script), 0755)
				t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
				liveRoot, err := filepath.EvalSymlinks(root)
				if err != nil {
					t.Fatal(err)
				}
				t.Setenv("LIVE_WORKSPACE", liveRoot)
				t.Setenv("FAIL_BUILD", "")
				if failure {
					t.Setenv("FAIL_BUILD", "1")
				}
				plan, err := BuildGeneratePlan(GenerateParameters{PackageManagers: []string{"future"}, ClientRepoRoot: root, TemplateRoot: source, ProjectPath: "libs/new", TemplateKind: "lib"})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = plan.close() })

				stages := []string{plan.stage, plan.selectedStage}

				err = ApplyGeneratePlan(t.Context(), plan, io.Discard)

				t.Run(outcome, func(t *testing.T) {
					if failure {
						if err == nil || !strings.Contains(err.Error(), "controlled candidate build failure") && !strings.Contains(err.Error(), "task build failed") {
							t.Fatalf("expected build failure, got %v", err)
						}
						if _, err := os.Stat(filepath.Join(root, "libs/new")); !os.IsNotExist(err) {
							t.Fatalf("destination exists: %v", err)
						}
					} else if err != nil {
						t.Fatal(err)
					}
					data, err := os.ReadFile(filepath.Join(root, "future.lock"))
					if err != nil {
						t.Fatal(err)
					}
					want := "validated dependency output\n"
					if failure {
						want = "original\n"
					}
					if string(data) != want {
						t.Fatalf("native output = %q, want %q", data, want)
					}
					info, err := os.Stat(filepath.Join(root, "future.lock"))
					if err != nil || info.Mode().Perm() != 0640 {
						t.Fatalf("native output mode was not preserved: %v, %v", info, err)
					}
					for _, stage := range stages {
						if _, err := os.Stat(stage); !os.IsNotExist(err) {
							t.Fatalf("generation stage remains after execution: %s (%v)", stage, err)
						}
					}
				})
			})
		}
	})
	t.Run("when the incoming registry has no package manager", func(t *testing.T) {
		installMiseTestShim(t, false)
		provider := workspaceGenerationProvider{testPackageManager: testPackageManager{id: "future"}, prepare: func(request PackageGenerationContext) ([]MergeEntry, error) {
			return []MergeEntry{{Path: "future.lock", Output: PathValue{Present: true, Kind: "file", Data: []byte(request.WorkspaceName)}}}, nil
		}}
		useTestPackageManagers(t, provider)
		root := filepath.Join(t.TempDir(), "client")
		manifestPath, err := InitializeWorkspace(root, "monorepo_root = true\n")
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := LoadManifest(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Workspace.PackageManagers = []string{"future"}
		if err := SaveManifest(manifestPath, manifest); err != nil {
			t.Fatal(err)
		}
		registry := writeRegistryFixture(t, templateFixture("generic", "lib"))

		err = Generate(t.Context(), root, registry+":generic", fixedGenerateOptions(fixedQuestionnaire{"name": "notes"}), io.Discard)

		t.Run("it prepares already configured native roots using client identity", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			output, err := os.ReadFile(filepath.Join(root, "future.lock"))
			if err != nil || string(output) != "client" {
				t.Fatalf("existing provider was omitted or used registry identity: %q %v", output, err)
			}
		})
	})

	t.Run("when a provider claims an unsafe root path", func(t *testing.T) {
		for _, path := range []string{"", "../outside", "nested/lock", ".git", "mise.toml"} {
			t.Run("when the path is "+strconv.Quote(path), func(t *testing.T) {
				useTestPackageManagers(t, workspaceGenerationProvider{testPackageManager: testPackageManager{id: "future"}, paths: []string{path}})
				root, source := t.TempDir(), t.TempDir()
				writeTestFile(t, filepath.Join(source, "README.md"), "selected", 0644)

				plan, err := BuildGeneratePlan(GenerateParameters{PackageManagers: []string{"future"}, ClientRepoRoot: root, TemplateRoot: source, ProjectPath: "libs/new", TemplateKind: "lib"})
				if plan != nil {
					t.Cleanup(func() { _ = plan.close() })
				}

				t.Run("it rejects the claim and removes staging files", func(t *testing.T) {
					if err == nil || !strings.Contains(err.Error(), "invalid native root path") {
						t.Fatalf("unsafe claim accepted: %v", err)
					}
					stages, err := filepath.Glob(filepath.Join(root, "libs/.premise-stage-*"))
					if err != nil || len(stages) != 0 {
						t.Fatalf("stages remain after failed planning: %v %v", stages, err)
					}
				})
			})
		}
	})

	t.Run("when a provider returns duplicate or unclaimed outputs", func(t *testing.T) {
		for _, path := range []string{"future.lock", "../outside", "unknown.lock"} {
			t.Run("when the path is "+strconv.Quote(path), func(t *testing.T) {
				provider := workspaceGenerationProvider{testPackageManager: testPackageManager{id: "future"}, prepare: func(PackageGenerationContext) ([]MergeEntry, error) {
					entry := MergeEntry{Path: path, Output: PathValue{Present: true, Kind: "file", Data: []byte("native")}}
					return []MergeEntry{entry, entry}, nil
				}}
				useTestPackageManagers(t, provider)
				root, source := t.TempDir(), t.TempDir()
				writeTestFile(t, filepath.Join(source, "README.md"), "selected", 0644)

				plan, err := BuildGeneratePlan(GenerateParameters{PackageManagers: []string{"future"}, ClientRepoRoot: root, TemplateRoot: source, ProjectPath: "libs/new", TemplateKind: "lib"})
				if plan != nil {
					t.Cleanup(func() { _ = plan.close() })
				}

				t.Run("it rejects the outputs without creating a project", func(t *testing.T) {
					if err == nil {
						t.Fatal("invalid provider outputs accepted")
					}
					if _, err := os.Stat(filepath.Join(root, "libs/new")); !os.IsNotExist(err) {
						t.Fatalf("destination exists: %v", err)
					}
				})
			})
		}
	})

}

func TestGenerateWorkspaceInitialization(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "when the first project needs workspace quality rules"
		if existing {
			name = "when the workspace already has custom quality rules"
		}
		t.Run(name, func(t *testing.T) {
			// Arrange
			installMiseTestShim(t, false)
			temporary := t.TempDir()
			t.Setenv("TMPDIR", temporary)
			root := filepath.Join(t.TempDir(), "client")
			if _, err := InitializeWorkspace(root, "monorepo_root = true\n"); err != nil {
				t.Fatal(err)
			}
			registry := writeRegistryFixture(t, templateFixture("example", "lib"))
			writeTestFile(t, filepath.Join(registry, ".quality.yml"), "complexity: 30\n", 0644)
			writeTestFile(t, filepath.Join(registry, "mise.toml"), "[tools]\ngo = '1.25.0'\n", 0644)
			manifestPath := filepath.Join(registry, ManifestFilename)
			manifest, err := LoadManifest(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			manifest.TemplateRegistry.WorkspaceFiles = []string{"mise.toml"}
			manifest.TemplateRegistry.WorkspaceInitFiles = []string{".quality.yml"}
			if err := SaveManifest(manifestPath, manifest); err != nil {
				t.Fatal(err)
			}
			original := "# Client rules\ncomplexity: 20\n"
			if existing {
				writeTestFile(t, filepath.Join(root, ".quality.yml"), original, 0600)
			}

			// Act
			err = Generate(t.Context(), root, registry+":example", fixedGenerateOptions(fixedQuestionnaire{"name": "first"}), io.Discard)

			// Assert
			t.Run("it copies missing defaults and preserves existing contents and permissions", func(t *testing.T) {
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(root, ".quality.yml"))
				if err != nil {
					t.Fatal(err)
				}
				want, mode := "complexity: 30\n", os.FileMode(0644)
				if existing {
					want, mode = original, 0600
				}
				if string(data) != want {
					t.Fatalf("quality rules = %q, want %q", data, want)
				}
				info, err := os.Stat(filepath.Join(root, ".quality.yml"))
				if err != nil || info.Mode().Perm() != mode {
					t.Fatalf("quality mode = %v, %v", info, err)
				}
			})

			// Arrange
			writeTestFile(t, filepath.Join(root, ".quality.yml"), original, 0600)
			writeTestFile(t, filepath.Join(registry, ".quality.yml"), "complexity: 50\n", 0644)
			writeTestFile(t, filepath.Join(registry, "mise.toml"), "[tools]\ngo = '1.25.1'\n", 0644)

			// Act
			err = Generate(t.Context(), root, registry+":example", fixedGenerateOptions(fixedQuestionnaire{"name": "second"}), io.Discard)

			// Assert
			t.Run("it merges later tool dependencies without replacing workspace rules", func(t *testing.T) {
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(root, ".quality.yml"))
				if err != nil || string(data) != original {
					t.Fatalf("client quality rules changed: %q, %v", data, err)
				}
				configuration, err := os.ReadFile(filepath.Join(root, "mise.toml"))
				if err != nil || !strings.Contains(string(configuration), "1.25.1") {
					t.Fatalf("dependency was not merged: %s, %v", configuration, err)
				}
				stages, err := filepath.Glob(filepath.Join(root, "libs", ".premise-stage-*"))
				if err != nil || len(stages) != 0 {
					t.Fatalf("project stages remain: %v, %v", stages, err)
				}
				entries, err := os.ReadDir(temporary)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), "premise-") {
						t.Fatalf("temporary stage remains: %s", entry.Name())
					}
				}
			})
		})
	}
	t.Run("when a file is declared for initialization and merging", func(t *testing.T) {
		// Arrange
		root, source, registry := t.TempDir(), t.TempDir(), t.TempDir()
		writeTestFile(t, filepath.Join(source, "README.md"), "project", 0644)
		writeTestFile(t, filepath.Join(registry, ".quality.yml"), "complexity: 30\n", 0644)

		// Act
		plan, err := BuildGeneratePlan(GenerateParameters{

			ClientRepoRoot: root,

			TemplateRoot: source,

			RegistryRoot: registry,

			RegistryWorkspaceFiles: []string{".quality.yml"},

			RegistryWorkspaceInitFiles: []string{".quality.yml"},

			ProjectPath: "libs/new",

			TemplateKind: "lib",
		})
		if plan != nil {
			t.Cleanup(func() { _ = plan.close() })
		}

		// Assert
		t.Run("it rejects ambiguous ownership before writing files", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "both initialization and merging") {
				t.Fatalf("expected declaration conflict, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, ".quality.yml")); !os.IsNotExist(err) {
				t.Fatalf("quality rules published: %v", err)
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func (answers fixedQuestionnaire) Ask(_ []Question) (map[string]string, error) {
	response := make(map[string]string, len(answers))
	for name, value := range answers {
		response[name] = value
	}
	return response, nil
}

func fixedGenerateOptions(answers fixedQuestionnaire) GenerateOptions {
	return GenerateOptions{
		Questionnaire:    answers,
		ConflictResolver: MergeDecisions{}.Resolve,
	}
}

func installScopedMiseTestShim(t *testing.T, failDirectoryFragment string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "mise.log")
	script := "#!/bin/sh\n" +
		"printf '%s|%s|%s\\n' \"$PWD\" \"$PREMISE_TEMPLATE_TEST\" \"$*\" >> \"$MISE_LOG\"\n" +
		"case \"$PWD\" in *\"$MISE_FAIL_DIRECTORY\"*) exit 7;; esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MISE_LOG", log)
	t.Setenv("MISE_FAIL_DIRECTORY", failDirectoryFragment)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func assertGenerationFailureCleanup(t *testing.T, workspace, relativeDestination, manifestPath string, before []byte, temp string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(workspace, relativeDestination)); !os.IsNotExist(err) {
		t.Fatalf("destination exists after failure: %v", err)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("manifest changed after failed generation:\n%s", after)
	}
	for _, root := range []string{filepath.Join(workspace, filepath.Dir(relativeDestination)), temp} {
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Name(), "premise-stage-") || strings.Contains(entry.Name(), "premise-selected-") || strings.Contains(entry.Name(), "premise-tool-preflight-") || strings.Contains(entry.Name(), "premise-candidate-validation-") {
				t.Fatalf("temporary directory leaked at %s", filepath.Join(root, entry.Name()))
			}
		}
	}
}

func setRegistryWorkspaceFiles(t *testing.T, root string, patterns ...string) {
	t.Helper()
	path := filepath.Join(root, ManifestFilename)
	manifest, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.TemplateRegistry == nil {
		t.Fatal("fixture does not configure template_registry")
	}
	manifest.TemplateRegistry.WorkspaceFiles = append([]string(nil), patterns...)
	if err := SaveManifest(path, manifest); err != nil {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func assertDirectoryEmpty(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary directories leaked in %s: %v", path, entries)
	}
}

func installMiseTestShim(t *testing.T, fail bool) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "mise.log")
	script := "#!/bin/sh\nprintf '%s|%s|%s\\n' \"$PWD\" \"$PREMISE_TEMPLATE_TEST\" \"$*\" >> \"$MISE_LOG\"\nif [ -n \"$MISE_CONFIG_LOG\" ] && [ ! -e \"$MISE_CONFIG_LOG\" ]; then cp \"$PWD/mise.toml\" \"$MISE_CONFIG_LOG\"; fi\n"
	if fail {
		script += "exit 7\n"
	} else {
		script += "exit 0\n"
	}
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MISE_LOG", log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func (provider generationTestProvider) PrepareGeneration(request PackageGenerationContext) ([]MergeEntry, error) {
	return []MergeEntry{{Path: "future.lock", Selected: PathValue{Kind: "file", Mode: 0644}, Output: PathValue{Present: true, Kind: "file", Mode: 0644, Data: []byte("dependencies\n")}}}, nil
}

func (generationTestProvider) ManagedWorkspaceFiles() []string { return []string{"future.lock"} }

func (provider workspaceGenerationProvider) ManagedWorkspaceFiles() []string {
	if provider.paths != nil {
		return provider.paths
	}
	return []string{"future.lock"}
}

func (provider workspaceGenerationProvider) PrepareGeneration(request PackageGenerationContext) ([]MergeEntry, error) {
	if provider.prepare != nil {
		return provider.prepare(request)
	}
	return nil, nil
}
