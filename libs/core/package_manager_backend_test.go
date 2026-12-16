package core

import (
	"context"
	"errors"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"io"
	"path/filepath"
	"testing"
)

// Fixtures -------------------------------------------------------------------

type testPackageManager struct {
	repositoryPackages bool
	id                 string
	ecosystem          string
	builds             string
	buildErr           error
	metadata           func(string, Template) (PackageMetadata, bool, error)
	staticDefaults     func(string, string) (StaticAnalysisDefaults, bool, error)
	publish            func(context.Context, string, string, string, io.Writer, io.Writer) error
	workspace          func(context.Context, string, io.Writer, io.Writer) (string, bool, error)
	preflight          func(context.Context, string, string, string) error
}

// Tests ----------------------------------------------------------------------

func TestPackageManagerRegistration(t *testing.T) {
	useTestPackageManagers(t, testPackageManager{id: "test"})
	if err := RegisterPackageManagerBackend(testPackageManager{id: "test"}); err == nil {
		t.Fatal("duplicate plugin ID accepted")
	}
	if err := RegisterPackageManagerBackend(nil); err == nil {
		t.Fatal("nil plugin accepted")
	}
	manifest := NewManifest("test")
	manifest.Workspace.PackageManagers = []string{"test"}
	plugins, err := packageManagersForConfig(manifest)
	if err != nil || len(plugins) != 1 || plugins[0].ID() != "test" {
		t.Fatalf("selected package managers = %v, %v", plugins, err)
	}
}

func TestPackageManagerSelectionRejectsConflictingEcosystems(t *testing.T) {
	useTestPackageManagers(t,
		testPackageManager{id: "bun", ecosystem: "npm"},
		testPackageManager{id: "pnpm", ecosystem: "npm"},
	)
	manifest := NewManifest("test")
	manifest.Workspace.PackageManagers = []string{"bun", "pnpm"}
	if _, err := packageManagersForConfig(manifest); err == nil {
		t.Fatal("conflicting npm package managers accepted")
	}
}

func TestPackageManagerSelectionWithoutBackends(t *testing.T) {
	useTestPackageManagers(t, testPackageManager{id: "unused", buildErr: io.ErrUnexpectedEOF})
	for _, managers := range [][]string{nil, {}} {
		manifest := NewManifest("lua-plugin")
		manifest.Workspace.PackageManagers = managers
		plugins, err := packageManagersForConfig(manifest)
		if err != nil || len(plugins) != 0 {
			t.Fatalf("empty selection = %v, %v", plugins, err)
		}
		root := t.TempDir()
		workspace, serial, err := prepareReleaseWorkspace(t.Context(), root, manifest, plugins, io.Discard, io.Discard)
		if err != nil || workspace != root || serial {
			t.Fatalf("empty release workspace = %q, %t, %v", workspace, serial, err)
		}
	}
}

func TestPackageManagerSelectionRejectsUnknownID(t *testing.T) {
	useTestPackageManagers(t)
	manifest := NewManifest("lua-plugin")
	manifest.Workspace.PackageManagers = []string{"generic"}
	if _, err := packageManagersForConfig(manifest); err == nil {
		t.Fatal("unknown manager accepted")
	}
}

func TestPackageManagerPublication(t *testing.T) {
	t.Run("when repository package validation fails", func(t *testing.T) {
		root := writeTaggedCargoReleaseFixture(t)
		manifest := NewManifest("future-packages")
		manifest.Workspace.PackageManagers = []string{"future"}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		expected := errors.New("package preflight failed")
		preflightCalled, pushed := false, false
		provider := testPackageManager{
			repositoryPackages: true,
			id:                 "future",
			preflight: func(_ context.Context, _ string, version, task string) error {
				preflightCalled = true
				if version != "v1.3.0-rc.42" || task != "publish:rc" {
					t.Fatalf("wrong provider inputs %s %s", version, task)
				}
				return expected
			},
		}
		useTestPackageManagers(t, provider)
		oldPush := pushReleaseTag
		pushReleaseTag = func(context.Context, string, string, transport.AuthMethod) error { pushed = true; return nil }
		t.Cleanup(func() { pushReleaseTag = oldPush })
		t.Setenv("GITHUB_TOKEN", "test-token")

		_, err := PublishRelease(t.Context(), root, ReleasePublishOptions{Channel: "rc", ExpectedVersion: "v1.3.0-rc.42"}, io.Discard, io.Discard)

		t.Run("it stops publication before creating a tag", func(t *testing.T) {
			if !errors.Is(err, expected) || !preflightCalled || pushed {
				t.Fatalf("publication bypassed generic preflight: called=%v pushed=%v err=%v", preflightCalled, pushed, err)
			}
		})
	})

	t.Run("when schema 0.3 omits package_managers for a workspace with publishable packages", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("auto-discovered")
		manifest.Workspace.SchemaVersion = SchemaVersion
		manifest.Workspace.PackageManagers = nil
		manifest.Workspace.Projects = []Project{{Name: "cli", Path: "apps/cli"}}
		provider := testPackageManager{
			id:        "bun",
			ecosystem: "npm",
			publish:   func(context.Context, string, string, string, io.Writer, io.Writer) error { return nil },
			metadata: func(_ string, target Template) (PackageMetadata, bool, error) {
				if target.Name == "cli" {
					return PackageMetadata{Name: "@acme/cli", Publishable: true, Public: true, Registry: "https://registry.npmjs.org"}, true, nil
				}
				return PackageMetadata{}, false, nil
			},
		}
		useTestPackageManagers(t, provider)

		plugins, err := resolvePackageManagers(root, manifest)
		hasRelease, hasPackages := findPublicationDestinations(root, manifest, false)

		t.Run("it auto-discovers the matching backend and marks packages publishable", func(t *testing.T) {
			if err != nil {
				t.Fatalf("resolvePackageManagers() error = %v", err)
			}
			if len(plugins) != 1 || plugins[0].ID() != "bun" {
				t.Fatalf("resolvePackageManagers() = %v, want [bun]", plugins)
			}
			if !hasRelease || !hasPackages {
				t.Fatalf("findPublicationDestinations() = (%v, %v), want (true, true)", hasRelease, hasPackages)
			}
		})
	})

	t.Run("when schema 0.2 omits package_managers", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("legacy-empty")
		manifest.Workspace.SchemaVersion = LegacySchemaVersion
		manifest.Workspace.PackageManagers = nil
		manifest.Workspace.Projects = []Project{{Name: "cli", Path: "apps/cli"}}
		provider := testPackageManager{
			id:        "bun",
			ecosystem: "npm",
			publish:   func(context.Context, string, string, string, io.Writer, io.Writer) error { return nil },
			metadata: func(_ string, _ Template) (PackageMetadata, bool, error) {
				return PackageMetadata{Name: "@acme/cli", Publishable: true}, true, nil
			},
		}
		useTestPackageManagers(t, provider)

		plugins, err := resolvePackageManagers(root, manifest)

		t.Run("it preserves explicit legacy selection and returns no backends", func(t *testing.T) {
			if err != nil || len(plugins) != 0 {
				t.Fatalf("resolvePackageManagers() = (%v, %v), want empty", plugins, err)
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func useTestPackageManagers(t *testing.T, plugins ...PackageManagerBackend) {
	t.Helper()
	packageManagerRegistry.Lock()
	original := packageManagerRegistry.plugins
	packageManagerRegistry.plugins = nil
	packageManagerRegistry.Unlock()
	t.Cleanup(func() {
		packageManagerRegistry.Lock()
		packageManagerRegistry.plugins = original
		packageManagerRegistry.Unlock()
	})
	for _, plugin := range plugins {
		if err := RegisterPackageManagerBackend(plugin); err != nil {
			t.Fatal(err)
		}
	}
}

func (p testPackageManager) ManagedWorkspaceFiles() []string { return nil }
func (p testPackageManager) PrepareGeneration(PackageGenerationContext) ([]MergeEntry, error) {
	return nil, nil
}
func (p testPackageManager) ReleaseTools(string, Config) ([]string, error) { return nil, nil }

func (p testPackageManager) ParseDependencies([]byte) ([]Dependency, error) { return nil, nil }
func (p testPackageManager) WriteDependencies(manifest []byte, _ []Dependency) ([]byte, error) {
	return append([]byte(nil), manifest...), nil
}

func (p testPackageManager) ID() string { return p.id }
func (p testPackageManager) Ecosystem() string {
	if p.ecosystem != "" {
		return p.ecosystem
	}
	return p.id
}
func (p testPackageManager) GetPackageMetadata(root string, target Template) (PackageMetadata, bool, error) {
	if p.metadata != nil {
		return p.metadata(root, target)
	}
	return PackageMetadata{}, false, nil
}
func (p testPackageManager) ValidatePackage(_ string, _ Template) error { return nil }
func (p testPackageManager) WillPublishOk(_ context.Context, _ string, _ Template, _, _ string) (bool, error) {
	return false, nil
}
func (p testPackageManager) PreflightPublication(ctx context.Context, root, version, task string) error {
	if p.preflight != nil {
		return p.preflight(ctx, root, version, task)
	}
	return nil
}
func (p testPackageManager) SupportsPackages() bool { return p.publish != nil }
func (p testPackageManager) PublishPackages(ctx context.Context, root, version, task string, stdout, stderr io.Writer) error {
	if p.publish == nil {
		return nil
	}
	return p.publish(ctx, root, version, task, stdout, stderr)
}
func (p testPackageManager) ReleaseWorkspace(ctx context.Context, root string, stdout, stderr io.Writer) (string, bool, error) {
	if p.workspace != nil {
		return p.workspace(ctx, root, stdout, stderr)
	}
	return root, false, nil
}
func (p testPackageManager) CreateGoReleaserConfig(_ string, _ Config) (string, error) {
	return p.builds, p.buildErr
}

func (p testPackageManager) PublishesFromGitTag() bool { return p.repositoryPackages }
func (p testPackageManager) StaticAnalysisDefaults(root, projectPath string) (StaticAnalysisDefaults, bool, error) {
	if p.staticDefaults != nil {
		return p.staticDefaults(root, projectPath)
	}
	return StaticAnalysisDefaults{}, false, nil
}
