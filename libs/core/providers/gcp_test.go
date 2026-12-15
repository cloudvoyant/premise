package providers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudvoyant/premise/libs/core"
	"github.com/cloudvoyant/premise/libs/core/providers"
)

// Tests ----------------------------------------------------------------------

func TestGCPEnvironmentRequiresCredentialsAndAcceptsExistingADC(t *testing.T) {
	t.Run("when GOOGLE_APPLICATION_CREDENTIALS is missing in CI", func(t *testing.T) {
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		provider, ok := providers.InfrastructureProvider("gcp")
		if !ok {
			t.Fatal("missing GCP provider")
		}

		err := provider.EnsureEnvironment(true)

		t.Run("it returns an error pointing to GCP provider docs", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "docs/providers/infrastructure/gcp.md") {
				t.Fatalf("missing helpful failure: %v", err)
			}
		})
	})

	t.Run("when GOOGLE_APPLICATION_CREDENTIALS points to a regular file in CI", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "adc.json")
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
		provider, _ := providers.InfrastructureProvider("gcp")

		err := provider.EnsureEnvironment(true)

		t.Run("it succeeds", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
		})
	})
}

func TestNativeGCPAuthPrecedesRootFallback(t *testing.T) {
	root := t.TempDir()
	manifest := core.NewManifest("auth")
	manifest.Workspace.Infra = &core.Infrastructure{Providers: []string{"gcp", "custom"}}
	if err := core.SaveManifest(filepath.Join(root, core.ManifestFilename), manifest); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "mise.toml"), []byte("[tasks.\"ci:auth\"]\nrun = 'fallback'\n"), 0600)
	token := filepath.Join(root, "oidc")
	os.WriteFile(token, []byte("test-identity"), 0600)
	log := filepath.Join(root, "log")
	t.Setenv("AUTH_TEST_LOG", log)
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("CI_OIDC_TOKEN_FILE", token)
	t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "projects/1/locations/global/workloadIdentityPools/test/providers/test")
	t.Setenv("GCP_SERVICE_ACCOUNT", "test@example.invalid")
	os.WriteFile(filepath.Join(root, "gcloud"), []byte(`#!/bin/sh
printf 'native\n' >> "$AUTH_TEST_LOG"
for arg in "$@"; do case "$arg" in --output-file=*) printf '{}' > "${arg#--output-file=}";; esac; done
`), 0700)
	os.WriteFile(filepath.Join(root, "mise"), []byte(`#!/bin/sh
[ "$*" = 'run ci:auth' ] || exit 9
[ -f "$GOOGLE_APPLICATION_CREDENTIALS" ] || exit 10
printf 'fallback\n' >> "$AUTH_TEST_LOG"
`), 0700)
	values, err := core.AuthenticateInfrastructure(t.Context(), root, true, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(values["GOOGLE_APPLICATION_CREDENTIALS"]))
	data, _ := os.ReadFile(log)
	if string(data) != "native\nfallback\n" {
		t.Fatalf("auth order = %s", data)
	}
	if values["CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE"] != values["GOOGLE_APPLICATION_CREDENTIALS"] {
		t.Fatal("gcloud and Pulumi use different identities")
	}
	info, _ := os.Stat(values["GOOGLE_APPLICATION_CREDENTIALS"])
	if info.Mode().Perm() != 0600 {
		t.Fatal("credential file is not private")
	}
	// Native authentication failures must stop before the fallback.
	os.WriteFile(filepath.Join(root, "log"), nil, 0600)
	os.WriteFile(filepath.Join(root, "gcloud"), []byte("#!/bin/sh\nexit 1\n"), 0700)
	if _, err := core.AuthenticateInfrastructure(t.Context(), root, true, nil, nil, nil); err == nil {
		t.Fatal("native auth failure ignored")
	}
	data, _ = os.ReadFile(log)
	if len(data) != 0 {
		t.Fatal("fallback ran after failed native auth")
	}
	// Existing ADC bypasses interactive login and federation setup when WIF variables are absent.
	adc := filepath.Join(root, "existing-adc.json")
	os.WriteFile(adc, []byte("{}"), 0600)
	t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "")
	t.Setenv("GCP_SERVICE_ACCOUNT", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adc)

	// Child/project/global tasks cannot accidentally become a root fallback.
	os.WriteFile(filepath.Join(root, "mise.toml"), []byte("[tasks.other]\nrun = 'echo other'\n"), 0600)
	if _, err := core.AuthenticateInfrastructure(t.Context(), root, true, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "root mise.toml") {
		t.Fatalf("missing root fallback accepted: %v", err)
	}
}

func TestGCPDynamicOIDCRefresh(t *testing.T) {
	t.Run("when GitHub OIDC endpoint and WIF vars are set alongside stale ADC", func(t *testing.T) {
		root := t.TempDir()
		argsLog := filepath.Join(root, "gcloud-args.log")
		staleADC := filepath.Join(root, "stale-adc.json")
		if err := os.WriteFile(staleADC, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		writeFakeGCloud(t, root, argsLog, false)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", staleADC)
		t.Setenv("CI_OIDC_TOKEN_FILE", "")
		t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "projects/123/locations/global/workloadIdentityPools/gh/providers/gh")
		t.Setenv("GCP_SERVICE_ACCOUNT", "deploy@devops.iam.gserviceaccount.com")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://token.actions.githubusercontent.com/id?existing=1")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "super-secret-gh-oidc-bearer")

		values, err := (providers.GCP{}).Authenticate(t.Context(), root, true, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(values["GOOGLE_APPLICATION_CREDENTIALS"]))

		rawArgs, err := os.ReadFile(argsLog)
		if err != nil {
			t.Fatal(err)
		}
		argsText := string(rawArgs)

		t.Run("it generates a fresh credential file instead of reusing stale ADC", func(t *testing.T) {
			if values["GOOGLE_APPLICATION_CREDENTIALS"] == staleADC {
				t.Fatalf("reused stale ADC path %s", staleADC)
			}
		})

		t.Run("it passes URL-sourced OIDC flags to gcloud", func(t *testing.T) {
			for _, want := range []string{
				"--credential-source-url=https://token.actions.githubusercontent.com/id?audience=%2F%2Fiam.googleapis.com%2Fprojects%2F123%2Flocations%2Fglobal%2FworkloadIdentityPools%2Fgh%2Fproviders%2Fgh&existing=1",
				"--credential-source-headers=Authorization=Bearer super-secret-gh-oidc-bearer",
				"--credential-source-type=json",
				"--credential-source-field-name=value",
			} {
				if !strings.Contains(argsText, want) {
					t.Fatalf("missing flag %q in %q", want, argsText)
				}
			}
		})
	})

	t.Run("when gcloud fails with URL-sourced OIDC", func(t *testing.T) {
		root := t.TempDir()
		argsLog := filepath.Join(root, "gcloud-args.log")
		writeFakeGCloud(t, root, argsLog, true)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("CI_OIDC_TOKEN_FILE", "")
		t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "projects/123/locations/global/workloadIdentityPools/gh/providers/gh")
		t.Setenv("GCP_SERVICE_ACCOUNT", "deploy@devops.iam.gserviceaccount.com")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://token.actions.githubusercontent.com/id")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "do-not-leak-bearer-token")

		_, err := (providers.GCP{}).Authenticate(t.Context(), root, true, nil, nil, nil)

		t.Run("it redacts ACTIONS_ID_TOKEN_REQUEST_TOKEN from the error", func(t *testing.T) {
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "do-not-leak-bearer-token") {
				t.Fatalf("leaked bearer token in error: %v", err)
			}
		})
	})

	t.Run("when CI_OIDC_TOKEN_FILE is explicitly set", func(t *testing.T) {
		root := t.TempDir()
		argsLog := filepath.Join(root, "gcloud-args.log")
		tokenFile := filepath.Join(root, "custom-oidc.jwt")
		if err := os.WriteFile(tokenFile, []byte("jwt"), 0600); err != nil {
			t.Fatal(err)
		}
		writeFakeGCloud(t, root, argsLog, false)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("CI_OIDC_TOKEN_FILE", tokenFile)
		t.Setenv("GCP_WORKLOAD_IDENTITY_PROVIDER", "projects/123/locations/global/workloadIdentityPools/gh/providers/gh")
		t.Setenv("GCP_SERVICE_ACCOUNT", "deploy@devops.iam.gserviceaccount.com")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "https://token.actions.githubusercontent.com/id")
		t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "ignored-bearer")

		values, err := (providers.GCP{}).Authenticate(t.Context(), root, true, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(values["GOOGLE_APPLICATION_CREDENTIALS"]))

		rawArgs, _ := os.ReadFile(argsLog)

		t.Run("it preserves --credential-source-file", func(t *testing.T) {
			if !strings.Contains(string(rawArgs), "--credential-source-file="+tokenFile) {
				t.Fatalf("expected file flag, got: %s", rawArgs)
			}
		})
	})
}

func TestGCPStateBackendProvisioning(t *testing.T) {
	t.Run("when a GCS bucket does not exist yet", func(t *testing.T) {
		root := t.TempDir()
		logPath := filepath.Join(root, "gcs.log")
		writeFakeGCloudStorage(t, root, logPath, false)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		spec := providers.StateBackendSpec{
			URL:              "gs://devops-466002-premise-difflab-io",
			Account:          "ops@cloudvoyant.com",
			Project:          "devops-466002",
			Location:         "US",
			CIServiceAccount: "deploy@devops-466002.iam.gserviceaccount.com",
		}
		provider, ok := providers.BackendProvider("gs")
		if !ok {
			t.Fatal("expected gs backend provider")
		}
		existsBefore, existsErr := provider.StateBackendExists(t.Context(), root, spec)
		ensureErr := provider.EnsureStateBackend(t.Context(), root, spec, nil, nil, nil)
		rawLog, _ := os.ReadFile(logPath)
		logText := string(rawLog)

		t.Run("it reports absent before creation", func(t *testing.T) {
			if existsErr != nil || existsBefore {
				t.Fatalf("existsBefore=%v err=%v", existsBefore, existsErr)
			}
		})

		t.Run("it creates, hardens, and grants additive IAM with account and project", func(t *testing.T) {
			if ensureErr != nil {
				t.Fatal(ensureErr)
			}
			for _, want := range []string{
				"storage buckets create gs://devops-466002-premise-difflab-io --location=US --uniform-bucket-level-access --public-access-prevention --project=devops-466002 --account=ops@cloudvoyant.com",
				"storage buckets update gs://devops-466002-premise-difflab-io --versioning --uniform-bucket-level-access --public-access-prevention --project=devops-466002 --account=ops@cloudvoyant.com",
				"storage buckets add-iam-policy-binding gs://devops-466002-premise-difflab-io --member=serviceAccount:deploy@devops-466002.iam.gserviceaccount.com --role=roles/storage.objectUser",
				"storage buckets add-iam-policy-binding gs://devops-466002-premise-difflab-io --member=serviceAccount:deploy@devops-466002.iam.gserviceaccount.com --role=roles/storage.legacyBucketReader",
			} {
				if !strings.Contains(logText, want) {
					t.Fatalf("missing command %q in log:\n%s", want, logText)
				}
			}
		})
	})

	t.Run("when a GCS bucket already exists and CreateOnly is set", func(t *testing.T) {
		root := t.TempDir()
		logPath := filepath.Join(root, "gcs.log")
		writeFakeGCloudStorage(t, root, logPath, true)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		spec := providers.StateBackendSpec{
			URL:        "gs://devops-466002-premise-difflab-io",
			Project:    "devops-466002",
			CreateOnly: true,
		}
		err := (providers.GCP{}).EnsureStateBackend(t.Context(), root, spec, nil, nil, nil)
		rawLog, _ := os.ReadFile(logPath)

		t.Run("it skips create and update commands", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawLog), "buckets create") || strings.Contains(string(rawLog), "buckets update") {
				t.Fatalf("unexpected mutation on existing bucket:\n%s", rawLog)
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func writeFakeGCloud(t *testing.T, dir, argsLog string, failWithLeak bool) {
	t.Helper()
	script := `#!/bin/sh
printf '%s\n' "$*" > "` + argsLog + `"
`
	if failWithLeak {
		script += `printf 'failed headers: %s\n' "$*" >&2
exit 1
`
	} else {
		script += `for arg in "$@"; do
  case "$arg" in
    --output-file=*) printf '{"type":"external_account"}\n' > "${arg#--output-file=}" ;;
  esac
done
`
	}
	if err := os.WriteFile(filepath.Join(dir, "gcloud"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}

func writeFakeGCloudStorage(t *testing.T, dir, logPath string, bucketExists bool) {
	t.Helper()
	describeBody := `printf 'ERROR: (gcloud.storage.buckets.describe) The requested bucket was not found (404)\n' >&2
exit 1`
	if bucketExists {
		describeBody = `printf 'existing-bucket\n'
exit 0`
	}
	script := `#!/bin/sh
printf '%s\n' "$*" >> "` + logPath + `"
if [ "$1" = "storage" ] && [ "$2" = "buckets" ] && [ "$3" = "describe" ]; then
` + describeBody + `
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "gcloud"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}
