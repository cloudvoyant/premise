package providers_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudvoyant/premise/libs/core/providers"
)

// Tests ----------------------------------------------------------------------

func TestGitHubProviderAdapter(t *testing.T) {
	t.Run("when formatting CI plan outputs with submodules", func(t *testing.T) {
		var out bytes.Buffer
		err := (providers.GitHub{}).WritePlan(&out, providers.CIPlan{
			Mode:          "single",
			Runner:        "ubuntu-22.04",
			HasSubmodules: true,
			Submodules:    "recursive",
			Matrix:        []any{},
			Migrations:    []any{},
		})

		t.Run("it writes has_submodules and submodules outputs", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if !strings.Contains(text, "has_submodules=true\n") {
				t.Fatalf("missing has_submodules output in:\n%s", text)
			}
			if !strings.Contains(text, "submodules=recursive\n") {
				t.Fatalf("missing submodules output in:\n%s", text)
			}
		})
	})

	t.Run("when masking multiline secret values", func(t *testing.T) {
		var out bytes.Buffer
		err := (providers.GitHub{}).MaskValue(&out, "line-one\nline-two\n")

		t.Run("it emits ::add-mask:: for each non-empty line", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			want := "::add-mask::line-one\n::add-mask::line-two\n"
			if out.String() != want {
				t.Fatalf("got %q, want %q", out.String(), want)
			}
		})
	})

	t.Run("when writing single-line and multiline GITHUB_ENV values", func(t *testing.T) {
		var out bytes.Buffer
		err := (providers.GitHub{}).WriteEnv(&out, map[string]string{
			"SIMPLE":    "value-1",
			"MULTILINE": "-----BEGIN KEY-----\nabc\n-----END KEY-----",
		})

		t.Run("it formats single-line assignments and heredoc blocks safely", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if !strings.Contains(text, "SIMPLE=value-1\n") {
				t.Fatalf("missing simple env line in:\n%s", text)
			}
			if !strings.Contains(text, "MULTILINE<<__PREMISE_EOF_") || !strings.Contains(text, "-----BEGIN KEY-----\nabc\n-----END KEY-----") {
				t.Fatalf("missing multiline heredoc in:\n%s", text)
			}
		})
	})

	t.Run("when syncing secrets and variables via CISecretProvider", func(t *testing.T) {
		root := t.TempDir()
		logPath := filepath.Join(root, "gh.log")
		script := `#!/bin/sh
body="$(cat)"
printf 'ARGS:%s|STDIN:%s\n' "$*" "$body" >> "` + logPath + `"
`
		if err := os.WriteFile(filepath.Join(root, "gh"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		store, err := providers.CISecretProvider("github")
		if err != nil {
			t.Fatal(err)
		}
		scope := providers.CISecretScope{
			Org:        "cloudvoyant",
			Visibility: "selected",
			Repos:      []string{"difflab-io", "platform"},
		}
		secretErr := store.SetSecret(t.Context(), root, scope, "API_KEY", "s3cr3t")
		varErr := store.SetVariable(t.Context(), root, providers.CISecretScope{Repo: "cloudvoyant/difflab-io", Env: "preview"}, "GCP_PROJECT", "devops-466002")
		rawLog, _ := os.ReadFile(logPath)
		logText := string(rawLog)

		t.Run("it passes scope flags and delivers values over stdin", func(t *testing.T) {
			if secretErr != nil || varErr != nil {
				t.Fatalf("secretErr=%v varErr=%v", secretErr, varErr)
			}
			if !strings.Contains(logText, "ARGS:secret set API_KEY --org cloudvoyant --visibility selected --repos difflab-io,platform|STDIN:s3cr3t\n") {
				t.Fatalf("unexpected secret invocation:\n%s", logText)
			}
			if !strings.Contains(logText, "ARGS:variable set GCP_PROJECT --repo cloudvoyant/difflab-io --env preview|STDIN:devops-466002\n") {
				t.Fatalf("unexpected variable invocation:\n%s", logText)
			}
		})
	})
}
