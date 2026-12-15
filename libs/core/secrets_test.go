package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudvoyant/premise/libs/core/providers"
)

// Tests ----------------------------------------------------------------------

func TestSecretRedactionAcrossOutputWrites(t *testing.T) {
	t.Run("when a secret spans multiple Write calls", func(t *testing.T) {
		var output bytes.Buffer
		writer := secretRedactor{
			destination: &output,
			values:      map[string]string{"DATABASE_URL": "sensitive-value"},
		}
		_, _ = writer.Write([]byte("result: sensitive-"))
		_, _ = writer.Write([]byte("value\n"))
		err := writer.Flush()

		t.Run("it redacts the reassembled secret value", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if output.String() != "result: [REDACTED]\n" {
				t.Fatalf("split output exposed a secret: %q", output.String())
			}
		})
	})
}

func TestPushCISecrets(t *testing.T) {
	t.Run("when scope flags conflict", func(t *testing.T) {
		_, err := PushCISecrets(t.Context(), t.TempDir(), PushSecretsOptions{
			Scope: providers.CISecretScope{
				Org:  "cloudvoyant",
				Repo: "cloudvoyant/difflab-io",
			},
			Secrets: []string{"API_KEY=val"},
		}, nil, nil, nil)

		t.Run("it rejects before calling gh", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "cannot combine --org") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	})

	t.Run("when dry-run pushes bundled fnox secrets and vars", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "fnox.toml"), []byte("[profiles.ci]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		ghLog := filepath.Join(root, "gh.log")
		writeFakeMiseFnox(t, root, `{"OPENBASE":"VERCEL_TOKEN=tok-vercel\nNEON_API_KEY=tok-neon","DIRECT":"tok-direct"}`)
		writeFakeGH(t, root, ghLog)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		var out bytes.Buffer
		res, err := PushCISecrets(t.Context(), root, PushSecretsOptions{
			Scope: providers.CISecretScope{
				Repo: "cloudvoyant/difflab-io",
			},
			FromFnox: "fnox.toml",
			Vars:     []string{"GCP_PROJECT=devops-466002"},
			Bundle:   true,
			DryRun:   true,
		}, nil, &out, nil)

		t.Run("it executes zero gh commands", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if _, statErr := os.Stat(ghLog); !os.IsNotExist(statErr) {
				t.Fatalf("dry-run invoked gh")
			}
		})

		t.Run("it prints a redacted plan without leaking values", func(t *testing.T) {
			text := out.String()
			for _, leaked := range []string{"tok-vercel", "tok-neon", "tok-direct"} {
				if strings.Contains(text, leaked) {
					t.Fatalf("dry-run leaked secret %q:\n%s", leaked, text)
				}
			}
			if !strings.Contains(text, "secret PREMISE_CI_SECRETS=[REDACTED]") || !strings.Contains(text, "var GCP_PROJECT=devops-466002") {
				t.Fatalf("unexpected dry-run output:\n%s", text)
			}
			if !res.Bundled || len(res.SecretKeys) != 1 || res.SecretKeys[0] != "PREMISE_CI_SECRETS" {
				t.Fatalf("unexpected result: %#v", res)
			}
		})
	})

	t.Run("when pushing bundled secrets and variables via stdin and files", func(t *testing.T) {
		root := t.TempDir()
		ghLog := filepath.Join(root, "gh.log")
		writeFakeGH(t, root, ghLog)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		var out bytes.Buffer
		_, err := PushCISecrets(t.Context(), root, PushSecretsOptions{
			Scope: providers.CISecretScope{
				Repo: "cloudvoyant/difflab-io",
				Env:  "preview",
			},
			FromStdin: true,
			Vars:      []string{"VERCEL_TEAM_ID=team_123"},
			Bundle:    true,
		}, strings.NewReader("NEON_API_KEY=neon-secret\nVERCEL_TOKEN=vercel-secret\n"), &out, nil)
		rawLog, _ := os.ReadFile(ghLog)
		logText := string(rawLog)

		t.Run("it writes bundled JSON secret and variable through gh stdin", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(logText, "ARGS:secret set PREMISE_CI_SECRETS --repo cloudvoyant/difflab-io --env preview|STDIN:") {
				t.Fatalf("missing secret push in:\n%s", logText)
			}
			if !strings.Contains(logText, "ARGS:variable set VERCEL_TEAM_ID --repo cloudvoyant/difflab-io --env preview|STDIN:team_123") {
				t.Fatalf("missing variable push in:\n%s", logText)
			}
		})
	})
}

func TestExportSecretsFormats(t *testing.T) {
	t.Run("when exporting root fnox secrets as shell, dotenv, and json", func(t *testing.T) {
		root := t.TempDir()
		manifest := NewManifest("demo")
		if err := SaveManifest(filepath.Join(root, ManifestFilename), manifest); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "fnox.toml"), []byte("[profiles.dev]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		writeFakeMiseFnox(t, root, `{"API_KEY":"val'1","BUNDLE":"NEON_API_KEY=neon-1\nVERCEL_TOKEN=ver-1"}`)
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		var shellOut, dotenvOut, jsonOut bytes.Buffer
		shellErr := ExportSecrets(t.Context(), root, "", "dev", "", "shell", &shellOut)
		dotenvErr := ExportSecrets(t.Context(), root, "", "dev", "", "dotenv", &dotenvOut)
		jsonErr := ExportSecrets(t.Context(), root, "", "dev", "", "json", &jsonOut)

		t.Run("it escapes single quotes in shell format and expands dotenv bundles", func(t *testing.T) {
			if shellErr != nil {
				t.Fatal(shellErr)
			}
			want := "export API_KEY='val'\\''1'\nexport NEON_API_KEY='neon-1'\nexport VERCEL_TOKEN='ver-1'\n"
			if shellOut.String() != want {
				t.Fatalf("shell output = %q, want %q", shellOut.String(), want)
			}
		})

		t.Run("it emits valid dotenv and JSON without writing .env files", func(t *testing.T) {
			if dotenvErr != nil || jsonErr != nil {
				t.Fatalf("dotenvErr=%v jsonErr=%v", dotenvErr, jsonErr)
			}
			if !strings.Contains(dotenvOut.String(), `NEON_API_KEY="neon-1"`) {
				t.Fatalf("unexpected dotenv output:\n%s", dotenvOut.String())
			}
			decoded := map[string]string{}
			if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded["API_KEY"] != "val'1" || decoded["VERCEL_TOKEN"] != "ver-1" {
				t.Fatalf("unexpected JSON: %#v", decoded)
			}
			if _, statErr := os.Stat(filepath.Join(root, ".env.local")); !os.IsNotExist(statErr) {
				t.Fatal("export unexpectedly wrote .env.local")
			}
		})
	})
}

// Private helpers ------------------------------------------------------------

func writeFakeMiseFnox(t *testing.T, dir, jsonPayload string) {
	t.Helper()
	script := "#!/bin/sh\nprintf '%s\\n' '" + strings.ReplaceAll(jsonPayload, "'", "'\\''") + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "mise"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}

func writeFakeGH(t *testing.T, dir, logPath string) {
	t.Helper()
	script := `#!/bin/sh
body="$(cat)"
printf 'ARGS:%s|STDIN:%s\n' "$*" "$body" >> "` + logPath + `"
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}
