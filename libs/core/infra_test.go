package core

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests ----------------------------------------------------------------------

func TestStackNamesSeparateEnvironmentsAndAvoidPreviewCollisions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options InfraOptions
		want    string
		valid   bool
	}{
		{"development", InfraOptions{Environment: "dev"}, "dev", true},
		{"staging", InfraOptions{Environment: "stage"}, "stage", true},
		{"production", InfraOptions{Environment: "prod"}, "prod", true},
		{"shared", InfraOptions{Environment: "shared"}, "shared", true},
		{"missing preview branch", InfraOptions{Environment: "preview"}, "", false},
		{"branch on production", InfraOptions{Environment: "prod", Branch: "feature/a"}, "", false},
		{"branch on shared", InfraOptions{Environment: "shared", Branch: "feature/a"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveStackName(tc.options)
			if (err == nil) != tc.valid || got != tc.want {
				t.Fatalf("got %q, %v; want %q, valid=%t", got, err, tc.want, tc.valid)
			}
		})
	}
	a, _ := ResolveStackName(InfraOptions{Environment: "preview", Branch: "feature/a"})
	repeated, _ := ResolveStackName(InfraOptions{Environment: "preview", Branch: "feature/a"})
	b, _ := ResolveStackName(InfraOptions{Environment: "preview", Branch: "feature-a"})
	otherType, _ := ResolveStackName(InfraOptions{Environment: "preview", Branch: "fix/a"})
	if !strings.HasPrefix(a, "preview-a-") || a == otherType {
		t.Fatal("preview names must omit the type prefix and retain distinct branch identities")
	}
	if a != repeated || a == b {
		t.Fatal("preview identity is unstable or collides")
	}
}

func TestInfraEnvironmentStackOverride(t *testing.T) {
	t.Run("when workspace.infra.environments.shared.stack is configured", func(t *testing.T) {
		root := t.TempDir()
		sharedDir := filepath.Join(root, "infra", "platform")
		if err := os.MkdirAll(sharedDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sharedDir, "Pulumi.yaml"), []byte("name: platform\nruntime: go\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest := NewManifest("platform")
		manifest.Workspace.Infra = &Infrastructure{
			SharedDirectory: "infra/platform",
			Backend:         "gs://premise-pulumi-backend",
			Environments: map[string]InfraEnvironment{
				"shared": {
					Stack: "platform",
				},
			},
		}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}

		resolution, err := ResolveInfrastructure(root, InfraOptions{Environment: "shared"})

		t.Run("it resolves the overridden stack name instead of shared", func(t *testing.T) {
			if err != nil {
				t.Fatalf("ResolveInfrastructure() error = %v", err)
			}
			if resolution.Stack != "platform" {
				t.Fatalf("Stack = %q, want %q", resolution.Stack, "platform")
			}
		})
	})

	t.Run("when workspace.infra.environments.preview sets stack", func(t *testing.T) {
		manifest := NewManifest("platform")
		manifest.Workspace.Infra = &Infrastructure{
			Environments: map[string]InfraEnvironment{
				"preview": {
					Stack: "custom",
				},
			},
		}

		err := manifest.Validate()

		t.Run("it rejects preview stack overrides", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "preview cannot override stack name") {
				t.Fatalf("Validate() error = %v, want preview stack override error", err)
			}
		})
	})
}

func TestBackendValidationAllowsRemoteStoresAndRequiresExplicitLocalAccess(t *testing.T) {
	for _, tc := range []struct {
		url               string
		allowLocal, valid bool
	}{
		{"gs://state", false, true}, {"s3://state", false, true}, {"azblob://state", false, true},
		{"https://app.pulumi.com", false, false}, {"gs://", false, false},
		{"gs://user:password@bucket", false, false}, {"gs://state?token=credential", false, false},
		{"file:///tmp/state", false, false}, {"file:///tmp/state", true, true},
	} {
		t.Run(tc.url, func(t *testing.T) {
			err := validateBackend(InfraBackend{URL: tc.url, AllowLocal: tc.allowLocal})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t: %v", tc.valid, err)
			}
		})
	}
}

func TestPreviewCleanupHandlesMissingStacksWithoutHidingBackendFailures(t *testing.T) {
	for _, tc := range []struct {
		name, listing, status string
		wantDestroy, wantErr  bool
	}{
		{"already removed", `[]`, "0", false, false},
		{"another environment", `[{"name":"prod"}]`, "0", false, false},
		{"matching preview", "matching", "0", true, false},
		{"qualified preview", "qualified", "0", true, false},
		{"backend denied", `[]`, "1", false, true},
		{"invalid response", `not json`, "0", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			prepareInfraTestProject(t, root)
			if err := os.MkdirAll(filepath.Join(root, "infra/environment"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := SaveManifest(filepath.Join(root, ManifestFilename), infraTestManifest()); err != nil {
				t.Fatal(err)
			}
			options := InfraOptions{Environment: "preview", Branch: "feature/cleanup"}
			stack, err := ResolveStackName(options)
			if err != nil {
				t.Fatal(err)
			}
			listing := tc.listing
			if listing == "matching" {
				listing = `[{"name":"` + stack + `"}]`
			}
			if listing == "qualified" {
				listing = `[{"name":"organization/environment/` + stack + `"}]`
			}
			bin := t.TempDir()
			log := filepath.Join(t.TempDir(), "destroyed")
			script := "#!/bin/sh\ncase \"$1 $2\" in\n  'stack ls') printf '%s' \"$STACK_LIST\"; exit \"$LIST_STATUS\";;\nesac\nif [ \"$1\" = destroy ]; then touch \"$DESTROY_LOG\"; fi\n"
			if err := os.WriteFile(filepath.Join(bin, "pulumi"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "mise"), []byte("#!/bin/sh\n[ \"$1 $2 $3\" = 'exec -- pulumi' ] || exit 9\nshift 3\nexec pulumi \"$@\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("CI", "")
			t.Setenv("GITHUB_ACTIONS", "")
			t.Setenv("GITLAB_CI", "")
			t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
			t.Setenv("STACK_LIST", listing)
			t.Setenv("LIST_STATUS", tc.status)
			t.Setenv("DESTROY_LOG", log)
			err = RunInfra(t.Context(), root, "destroy", options, nil, nil, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("cleanup error = %v", err)
			}
			_, err = os.Stat(log)
			if (err == nil) != tc.wantDestroy {
				t.Fatalf("destroyed=%t, want %t", err == nil, tc.wantDestroy)
			}
		})
	}
}

func TestInfrastructureRuntimeSecretsDoNotLeakThroughLogs(t *testing.T) {
	directory := t.TempDir()
	script := filepath.Join(directory, "pulumi")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$APP_MARKER\" \"$GH_TOKEN\"\nprintf '%s\\n' \"$APP_MARKER\" >&2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "administration-token-test")
	var output, diagnostics bytes.Buffer
	r := infraCommandRunner{stdout: &output, stderr: &diagnostics, secrets: map[string]string{"APP_MARKER": "runtime-secret-test"}}
	if err := r.run(context.Background(), directory, map[string]string{"APP_MARKER": "runtime-secret-test"}, "pulumi", "preview"); err != nil {
		t.Fatal(err)
	}
	text := output.String() + diagnostics.String()
	if strings.Contains(text, "runtime-secret-test") || strings.Contains(text, "administration-token-test") {
		t.Fatal("runtime/provider credential leaked")
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatal("no redaction evidence")
	}
}

func TestInfrastructureScaffoldingAndPathResolution(t *testing.T) {
	t.Run("when scaffolding infra", func(t *testing.T) {
		scaffold := WorkspaceScaffold{
			MiseTemplate: "monorepo_root = true\n",
			WorkflowAssets: []WorkflowAsset{
				{Path: ".github/workflows/on-commit.yml", Content: "name: On Commit\n"},
				{Path: ".github/workflows/on-deploy.yml", Content: "name: On Deploy\n", InfrastructureOnly: true},
			},
		}

		t.Run("it creates env and shared programs", func(t *testing.T) {
			// Arrange.
			root := filepath.Join(t.TempDir(), "sample-app")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			installFakePulumiMise(t)

			// Act.
			manifestPath, err := InitializeWorkspaceWithInfrastructure(t.Context(), root, scaffold, InfrastructureSetup{Language: "go"}, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			// Assert.
			manifest, err := LoadManifest(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			if manifest.Workspace.Infra == nil {
				t.Fatal("workspace.infra was not written")
			}
			if manifest.Workspace.Infra.Directory != "infra/env" || manifest.Workspace.Infra.SharedDirectory != "infra/shared" {
				t.Fatalf("infra directories = (%q, %q), want (infra/env, infra/shared)", manifest.Workspace.Infra.Directory, manifest.Workspace.Infra.SharedDirectory)
			}
			if _, ok := manifest.Workspace.Infra.Environments["shared"]; !ok {
				t.Fatalf("environments missing shared: %#v", manifest.Workspace.Infra.Environments)
			}
			envPulumi, err := os.ReadFile(filepath.Join(root, "infra/env/Pulumi.yaml"))
			if err != nil || !strings.Contains(string(envPulumi), "name: sample-app\n") {
				t.Fatalf("unexpected infra/env/Pulumi.yaml: %v\n%s", err, envPulumi)
			}
			sharedPulumi, err := os.ReadFile(filepath.Join(root, "infra/shared/Pulumi.yaml"))
			if err != nil || !strings.Contains(string(sharedPulumi), "name: sample-app-shared\n") {
				t.Fatalf("unexpected infra/shared/Pulumi.yaml: %v\n%s", err, sharedPulumi)
			}
			miseData, err := os.ReadFile(filepath.Join(root, "mise.toml"))
			if err != nil || !strings.Contains(string(miseData), "infra/shared") || !strings.Contains(string(miseData), "infra/env") {
				t.Fatalf("unexpected mise.toml: %v\n%s", err, miseData)
			}
		})

		t.Run("it rejects existing infra without modifying files", func(t *testing.T) {
			// Arrange.
			root := filepath.Join(t.TempDir(), "existing-app")
			if err := os.MkdirAll(filepath.Join(root, "infra"), 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := InitializeWorkspace(root, scaffold.MiseTemplate, scaffold.WorkflowAssets...); err != nil {
				t.Fatal(err)
			}
			sentinel := filepath.Join(root, "infra", "notes.txt")
			if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
			beforeManifest, err := os.ReadFile(filepath.Join(root, ManifestFilename))
			if err != nil {
				t.Fatal(err)
			}
			beforeMise, err := os.ReadFile(filepath.Join(root, "mise.toml"))
			if err != nil {
				t.Fatal(err)
			}
			installFakePulumiMise(t)

			// Act.
			err = SetupInfrastructure(t.Context(), root, scaffold, InfrastructureSetup{Language: "go"}, nil, nil, nil)

			// Assert.
			if err == nil || !strings.Contains(err.Error(), "already exists") {
				t.Fatalf("expected existing infra error, got: %v", err)
			}
			afterManifest, _ := os.ReadFile(filepath.Join(root, ManifestFilename))
			afterMise, _ := os.ReadFile(filepath.Join(root, "mise.toml"))
			afterSentinel, _ := os.ReadFile(sentinel)
			if string(afterManifest) != string(beforeManifest) || string(afterMise) != string(beforeMise) || string(afterSentinel) != "keep" {
				t.Fatal("failed setup modified workspace files")
			}
		})
	})

	t.Run("when resolving infra paths", func(t *testing.T) {
		t.Run("it defaults to infra/env and infra/shared", func(t *testing.T) {
			// Arrange.
			root := t.TempDir()
			writePulumiYAML(t, filepath.Join(root, "infra/env"), "app")
			writePulumiYAML(t, filepath.Join(root, "infra/shared"), "app-shared")
			manifest := NewManifest("app")
			manifest.Workspace.Infra = &Infrastructure{
				Backend:  "remote",
				Backends: map[string]InfraBackend{"remote": {URL: "gs://state"}},
			}
			if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
				t.Fatal(err)
			}

			// Act.
			envRes, err := ResolveInfrastructure(root, InfraOptions{Environment: "dev"})
			if err != nil {
				t.Fatal(err)
			}
			sharedRes, err := ResolveInfrastructure(root, InfraOptions{Environment: "shared"})
			if err != nil {
				t.Fatal(err)
			}

			// Assert.
			if envRes.Directory != filepath.Join(root, "infra/env") || envRes.ProjectName != "app" {
				t.Fatalf("env resolution = %#v", envRes)
			}
			if sharedRes.Directory != filepath.Join(root, "infra/shared") || sharedRes.ProjectName != "app-shared" || sharedRes.Stack != "shared" {
				t.Fatalf("shared resolution = %#v", sharedRes)
			}
		})
	})
}

func TestInfrastructureAutoDetectionAndFlatBackends(t *testing.T) {
	t.Run("when infra.backend and environment backends use direct URLs alongside legacy named backends", func(t *testing.T) {
		root := t.TempDir()
		writePulumiYAML(t, filepath.Join(root, "infra/env"), "flat-app")
		localState := filepath.Join(t.TempDir(), "state")
		content := `workspace:
  name: flat-app
  schema-version: "0.3"
  infra:
    backend: gs://default-state/flat-app
    backends:
      legacy:
        url: s3://legacy-bucket/flat-app
    environments:
      stage:
        backend: file://` + localState + `
      prod:
        backend: legacy
`
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		devRes, devErr := ResolveInfrastructure(root, InfraOptions{Environment: "dev"})
		stageRes, stageErr := ResolveInfrastructure(root, InfraOptions{Environment: "stage"})
		prodRes, prodErr := ResolveInfrastructure(root, InfraOptions{Environment: "prod"})

		t.Run("it resolves direct workspace, direct environment, and legacy named backends", func(t *testing.T) {
			if devErr != nil || stageErr != nil || prodErr != nil {
				t.Fatalf("errors = (%v, %v, %v)", devErr, stageErr, prodErr)
			}
			if devRes.BackendURL != "gs://default-state/flat-app" || devRes.BackendName != "direct" {
				t.Fatalf("devRes = %#v", devRes)
			}
			if stageRes.BackendURL != "file://"+localState || stageRes.BackendName != "direct" {
				t.Fatalf("stageRes = %#v", stageRes)
			}
			if prodRes.BackendURL != "s3://legacy-bucket/flat-app" || prodRes.BackendName != "legacy" {
				t.Fatalf("prodRes = %#v", prodRes)
			}
		})
	})

	t.Run("when gs:// backend is unioned with explicit infra.providers", func(t *testing.T) {
		root := t.TempDir()
		writePulumiYAML(t, filepath.Join(root, "infra/env"), "union-app")
		content := `workspace:
  name: union-app
  schema-version: "0.3"
  infra:
    providers:
      - azure
      - gcp
    backend: gs://union-state/app
`
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		providers, err := infrastructureProviderNames(root)

		t.Run("it deduplicates gcp while preserving explicit providers", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if len(providers) != 2 || providers[0] != "azure" || providers[1] != "gcp" {
				t.Fatalf("providers = %#v, want [azure gcp]", providers)
			}
		})
	})

	t.Run("when CI environment lacks GCP credentials for an inferred gs:// backend", func(t *testing.T) {
		root := t.TempDir()
		writePulumiYAML(t, filepath.Join(root, "infra/env"), "ci-gcp")
		content := "workspace:\n  name: ci-gcp\n  schema-version: \"0.3\"\n  infra:\n    backend: gs://ci-state/app\n"
		if err := os.WriteFile(filepath.Join(root, ManifestFilename), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

		err := EnsureInfrastructureEnvironment(root, true)

		t.Run("it enforces GCP credentials", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "GOOGLE_APPLICATION_CREDENTIALS") {
				t.Fatalf("error = %v, want missing GOOGLE_APPLICATION_CREDENTIALS", err)
			}
		})
	})

	t.Run("when preview branch is supplied through PM_BRANCH", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("PM_BRANCH", "feature/from-env")

		resolved, err := ResolveInfraOptions(t.Context(), root, InfraOptions{Environment: "preview"})

		t.Run("it uses PM_BRANCH without requiring git branch lookup", func(t *testing.T) {
			if err != nil {
				t.Fatalf("ResolveInfraOptions() error = %v", err)
			}
			if resolved.Branch != "feature/from-env" {
				t.Fatalf("Branch = %q, want feature/from-env", resolved.Branch)
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func writePulumiYAML(t *testing.T, directory, name string) {
	t.Helper()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "Pulumi.yaml"), []byte("name: "+name+"\nruntime: go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func installFakePulumiMise(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
set -eu
if [ "$1 $2 $3 $4" = "exec -- pulumi new" ]; then
  shift 5
  name=""
  dir=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --name) name="$2"; shift 2 ;;
      --dir) dir="$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  mkdir -p "$dir"
  printf 'name: %s\nruntime: go\n' "$name" > "$dir/Pulumi.yaml"
  exit 0
fi
exit 1
`
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func infraTestManifest() Config {
	manifest := NewManifest("example")
	manifest.Workspace.Infra = &Infrastructure{Backend: "remote", Backends: map[string]InfraBackend{"remote": {URL: "gs://test"}}, Environments: map[string]InfraEnvironment{"dev": {}}}
	manifest.Workspace.Infra.Directory = "infra/environment"
	return manifest
}

type recordingInfraRunner struct{ commands [][]string }

func (r *recordingInfraRunner) run(_ context.Context, _ string, _ map[string]string, name string, args ...string) error {
	r.commands = append(r.commands, append([]string{name}, args...))
	return nil
}

func prepareInfraTestProject(t *testing.T, root string) {
	t.Helper()
	directory := filepath.Join(root, "infra/environment")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "Pulumi.yaml"), []byte("name: environment\nruntime: yaml\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "mise.toml"), []byte(`[tools]
pulumi = "3.268.0"
`), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticateInfrastructureWithSecrets(t *testing.T) {
	t.Run("when PM_CI_VARS, root fnox.toml, and PREMISE_CI_SECRETS are present", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("difflab-io")
		manifest.Workspace.Infra = &Infrastructure{
			Backend: "gs://premise-pulumi-backend/difflab-io",
		}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "fnox.toml"), []byte("[profiles.ci]\n[profiles.preview]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		writeFakeMiseFnox(t, root, `{"OPENBASE":"VERCEL_TOKEN=from-fnox\nNEON_API_KEY=neon-from-fnox"}`)
		gcloudScript := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --output-file=*) printf '{"type":"external_account"}\n' > "${arg#--output-file=}" ;;
  esac
done
`
		if err := os.WriteFile(filepath.Join(root, "gcloud"), []byte(gcloudScript), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("CI_OIDC_TOKEN_FILE", "")
		t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "")
		t.Setenv("GCP_SERVICE_ACCOUNT", "")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://token.actions.githubusercontent.com/id")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "oidc-bearer")
		t.Setenv("PM_CI_VARS", `{"GCP_WORKLOAD_IDENTITY_PROVIDER":"projects/1/locations/global/workloadIdentityPools/gh/providers/gh","GCP_SERVICE_ACCOUNT":"deploy@devops.iam.gserviceaccount.com","VERCEL_TEAM_ID":"team_abc"}`)
		t.Setenv("PREMISE_CI_SECRETS", `{"SESSION_SECRET":"sess-123"}`)

		res, err := AuthenticateInfrastructureWithSecrets(t.Context(), root, true, "preview", nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(res.Env["GOOGLE_APPLICATION_CREDENTIALS"]))

		t.Run("it exports CI vars, auth paths, expanded fnox secrets, and bundled secrets", func(t *testing.T) {
			if res.Env["VERCEL_TEAM_ID"] != "team_abc" {
				t.Fatalf("missing CI var: %#v", res.Env)
			}
			if res.Env["VERCEL_TOKEN"] != "from-fnox" || res.Env["NEON_API_KEY"] != "neon-from-fnox" || res.Env["SESSION_SECRET"] != "sess-123" {
				t.Fatalf("missing resolved secrets: %#v", res.Env)
			}
			if res.Env["GOOGLE_APPLICATION_CREDENTIALS"] == "" {
				t.Fatal("missing GOOGLE_APPLICATION_CREDENTIALS")
			}
		})

		t.Run("it marks secret values for CI masking without masking non-secret CI vars", func(t *testing.T) {
			joined := strings.Join(res.Masked, "|")
			for _, want := range []string{"from-fnox", "neon-from-fnox", "sess-123"} {
				if !strings.Contains(joined, want) {
					t.Fatalf("missing masked secret %q in %v", want, res.Masked)
				}
			}
			if strings.Contains(joined, "team_abc") {
				t.Fatalf("non-secret CI var should not be masked: %v", res.Masked)
			}
		})
	})

	t.Run("when PREMISE_CI_SECRETS has invalid JSON", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("bad")
		manifest.Workspace.Infra = &Infrastructure{Providers: []string{"gcp"}}
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		adc := filepath.Join(root, "adc.json")
		if err := os.WriteFile(adc, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adc)
		t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "")
		t.Setenv("GCP_SERVICE_ACCOUNT", "")
		t.Setenv("PM_CI_VARS", "")
		t.Setenv("PREMISE_CI_SECRETS", "{not-json")

		_, err := AuthenticateInfrastructureWithSecrets(t.Context(), root, true, "dev", nil, nil, nil)

		t.Run("it returns a JSON parse error", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "PREMISE_CI_SECRETS") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	})
}

func TestLocalInfraFnoxInjectionAndRedaction(t *testing.T) {
	t.Run("when running local pm infra plan with root fnox.toml", func(t *testing.T) {
		root := t.TempDir()
		manifest := infraTestManifest()
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		prepareInfraTestProject(t, root)
		if err := os.WriteFile(filepath.Join(root, "fnox.toml"), []byte("[profiles.dev]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		seenEnvPath := filepath.Join(root, "pulumi-env.log")
		miseScript := `#!/bin/sh
case "$*" in
  *fnox*)
    printf '%s\n' '{"OPENBASE":"VERCEL_TOKEN=secret-from-fnox\nOVERRIDE_ME=from-fnox"}'
    ;;
  *pulumi*preview*)
    printf 'VERCEL_TOKEN=%s\nOVERRIDE_ME=%s\n' "${VERCEL_TOKEN:-}" "${OVERRIDE_ME:-}" > "` + seenEnvPath + `"
    printf 'preview saw secret-from-fnox\n'
    ;;
esac
exit 0
`
		if err := os.WriteFile(filepath.Join(root, "mise"), []byte(miseScript), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("CI", "")
		t.Setenv("GITHUB_ACTIONS", "")
		t.Setenv("GITLAB_CI", "")
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("OVERRIDE_ME", "from-shell")

		var stdout, stderr bytes.Buffer
		err := RunInfra(t.Context(), root, "plan", InfraOptions{Environment: "dev"}, nil, &stdout, &stderr)
		rawSeen, _ := os.ReadFile(seenEnvPath)

		t.Run("it injects fnox secrets without overwriting shell variables", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(rawSeen), "VERCEL_TOKEN=secret-from-fnox\n") {
				t.Fatalf("missing injected fnox secret in:\n%s", rawSeen)
			}
			if !strings.Contains(string(rawSeen), "OVERRIDE_ME=from-shell\n") {
				t.Fatalf("shell variable overwritten:\n%s", rawSeen)
			}
		})

		t.Run("it redacts injected secret values from terminal output", func(t *testing.T) {
			if strings.Contains(stdout.String(), "secret-from-fnox") {
				t.Fatalf("leaked secret in stdout: %q", stdout.String())
			}
			if !strings.Contains(stdout.String(), "preview saw [REDACTED]") {
				t.Fatalf("expected redacted output, got: %q", stdout.String())
			}
		})
	})
}

func TestAutomaticWorkspaceStateBackendProvisioning(t *testing.T) {
	t.Run("when global GCP configuration is active across init, exists, setup --env, and apply", func(t *testing.T) {
		tmp := t.TempDir()
		root := filepath.Join(tmp, "difflab-io")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		cfgPath := filepath.Join(tmp, "premise-config.yaml")
		if err := SaveGlobalConfig(cfgPath, GlobalConfig{
			Backend: GlobalBackendConfig{
				Provider: "gcp",
				GCP: &GlobalGCPConfig{
					Account:          "ops@cloudvoyant.com",
					Project:          "devops-466002",
					Location:         "US",
					CIServiceAccount: "deploy@devops-466002.iam.gserviceaccount.com",
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PREMISE_CONFIG", cfgPath)
		t.Setenv("PULUMI_BACKEND_URL", "")
		t.Setenv("CI", "")
		t.Setenv("GITHUB_ACTIONS", "")
		t.Setenv("GITLAB_CI", "")
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

		binDir := filepath.Join(tmp, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		gcloudLog := filepath.Join(tmp, "gcloud.log")
		bucketMarker := filepath.Join(tmp, "bucket-exists")
		setupEnvLog := filepath.Join(tmp, "setup-env.log")

		gcloudScript := `#!/bin/sh
printf '%s\n' "$*" >> "` + gcloudLog + `"
if [ "$1" = "storage" ] && [ "$2" = "buckets" ] && [ "$3" = "describe" ]; then
  if [ -f "` + bucketMarker + `" ]; then
    printf 'devops-466002-premise-difflab-io\n'
    exit 0
  fi
  printf 'ERROR: bucket not found (404)\n' >&2
  exit 1
fi
if [ "$1" = "storage" ] && [ "$2" = "buckets" ] && [ "$3" = "create" ]; then
  touch "` + bucketMarker + `"
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(binDir, "gcloud"), []byte(gcloudScript), 0o700); err != nil {
			t.Fatal(err)
		}
		miseScript := `#!/bin/sh
set -eu
if [ "${1:-} ${2:-} ${3:-} ${4:-}" = "exec -- pulumi new" ]; then
  shift 5
  name=""
  dir=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --name) name="$2"; shift 2 ;;
      --dir) dir="$2"; shift 2 ;;
      *) shift ;;
    esac
  done
  mkdir -p "$dir"
  printf 'name: %s\nruntime: go\n' "$name" > "$dir/Pulumi.yaml"
  exit 0
fi
if [ "${1:-}" = "run" ] && [ "${2:-}" = "setup" ]; then
  printf 'PM_ENV=%s|PM_BRANCH=%s|PM_STACK=%s|PULUMI_BACKEND_URL=%s\n' "${PM_ENV:-}" "${PM_BRANCH:-}" "${PM_STACK:-}" "${PULUMI_BACKEND_URL:-}" > "` + setupEnvLog + `"
  exit 0
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(binDir, "mise"), []byte(miseScript), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		scaffold := WorkspaceScaffold{
			MiseTemplate: "monorepo_root = true\n",
		}
		_, initErr := InitializeWorkspaceWithInfrastructure(t.Context(), root, scaffold, InfrastructureSetup{Language: "go"}, nil, nil, nil)
		initLog, _ := os.ReadFile(gcloudLog)

		t.Run("it creates and hardens the convention bucket during pm init --infra", func(t *testing.T) {
			if initErr != nil {
				t.Fatal(initErr)
			}
			if !strings.Contains(string(initLog), "storage buckets create gs://devops-466002-premise-difflab-io") {
				t.Fatalf("missing bucket create in:\n%s", initLog)
			}
			if !strings.Contains(string(initLog), "--account=ops@cloudvoyant.com") {
				t.Fatalf("missing --account in:\n%s", initLog)
			}
		})

		// Simulate a missing bucket before exists / setup --env / apply.
		_ = os.Remove(bucketMarker)
		_ = os.WriteFile(gcloudLog, nil, 0o600)
		if err := os.WriteFile(filepath.Join(root, "infra", "env", "mise.toml"), []byte("[tasks.setup]\nrun = 'true'\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		existsMissing, existsErr := InfrastructureExists(t.Context(), root, InfraOptions{Environment: "preview", Branch: "feature/demo"}, nil)

		t.Run("it returns false from pm infra exists when the bucket does not exist yet", func(t *testing.T) {
			if existsErr != nil || existsMissing {
				t.Fatalf("got (%v, %v), want (false, nil)", existsMissing, existsErr)
			}
		})

		prepErr := PrepareInfrastructure(t.Context(), root, InfraOptions{Environment: "preview", Branch: "feature/demo"}, nil, nil, nil)
		prepLog, _ := os.ReadFile(gcloudLog)
		setupEnvText, _ := os.ReadFile(setupEnvLog)

		t.Run("it provisions the missing bucket and forwards PM_ENV/PM_BRANCH/PM_STACK/PULUMI_BACKEND_URL during pm infra setup --env", func(t *testing.T) {
			if prepErr != nil {
				t.Fatal(prepErr)
			}
			if !strings.Contains(string(prepLog), "storage buckets create gs://devops-466002-premise-difflab-io") {
				t.Fatalf("setup --env did not provision missing bucket:\n%s", prepLog)
			}
			if !strings.Contains(string(setupEnvText), "PM_ENV=preview|PM_BRANCH=feature/demo|PM_STACK=preview-demo-") || !strings.Contains(string(setupEnvText), "|PULUMI_BACKEND_URL=gs://devops-466002-premise-difflab-io") {
				t.Fatalf("setup task env mismatch:\n%s", setupEnvText)
			}
		})

		// Reset marker to verify first-apply fallback + idempotent second apply.
		_ = os.Remove(bucketMarker)
		_ = os.WriteFile(gcloudLog, nil, 0o600)
		apply1Err := RunInfra(t.Context(), root, "apply", InfraOptions{Environment: "dev", Yes: true}, nil, nil, nil)
		apply1Log, _ := os.ReadFile(gcloudLog)
		_ = os.WriteFile(gcloudLog, nil, 0o600)
		apply2Err := RunInfra(t.Context(), root, "apply", InfraOptions{Environment: "dev", Yes: true}, nil, nil, nil)
		apply2Log, _ := os.ReadFile(gcloudLog)

		t.Run("it provisions on first apply and reuses the bucket on repeat apply", func(t *testing.T) {
			if apply1Err != nil || apply2Err != nil {
				t.Fatalf("apply1Err=%v apply2Err=%v", apply1Err, apply2Err)
			}
			if !strings.Contains(string(apply1Log), "storage buckets create gs://devops-466002-premise-difflab-io") {
				t.Fatalf("first apply did not create bucket:\n%s", apply1Log)
			}
			if strings.Contains(string(apply2Log), "storage buckets create") {
				t.Fatalf("repeat apply recreated bucket:\n%s", apply2Log)
			}
		})
	})
}
