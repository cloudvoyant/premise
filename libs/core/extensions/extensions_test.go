package extensions_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudvoyant/premise/libs/core/extensions"
)

// Tests ----------------------------------------------------------------------

func TestExtensionsWrappers(t *testing.T) {
	t.Run("when GH SetSecret receives conflicting scope flags", func(t *testing.T) {
		err := (extensions.GH{}).SetSecret(t.Context(), t.TempDir(), extensions.GHScope{
			Org:  "cloudvoyant",
			Repo: "cloudvoyant/difflab-io",
		}, "TOKEN", "value")

		t.Run("it rejects before invoking gh", func(t *testing.T) {
			if err == nil || !strings.Contains(err.Error(), "cannot combine --org") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	})

	t.Run("when Fnox ExportJSON runs through mise", func(t *testing.T) {
		root := t.TempDir()
		argsLog := filepath.Join(root, "mise.log")
		script := `#!/bin/sh
printf '%s\n' "$*" > "` + argsLog + `"
printf '{"TOKEN":"abc","BUNDLE":"FOO=bar\\nBAZ=qux"}\n'
`
		if err := os.WriteFile(filepath.Join(root, "mise"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))

		values, err := (extensions.Fnox{}).ExportJSON(t.Context(), root, "fnox.toml", "ci")
		rawArgs, _ := os.ReadFile(argsLog)

		t.Run("it decodes the exported JSON map", func(t *testing.T) {
			if err != nil {
				t.Fatal(err)
			}
			if values["TOKEN"] != "abc" || values["BUNDLE"] != "FOO=bar\nBAZ=qux" {
				t.Fatalf("unexpected values: %#v", values)
			}
		})

		t.Run("it invokes fnox export --format json non-interactively", func(t *testing.T) {
			want := "exec -- fnox --config fnox.toml --profile ci --no-daemon --non-interactive --if-missing error export --format json"
			if strings.TrimSpace(string(rawArgs)) != want {
				t.Fatalf("args = %q, want %q", strings.TrimSpace(string(rawArgs)), want)
			}
		})
	})
}
