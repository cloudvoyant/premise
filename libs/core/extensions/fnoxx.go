package extensions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Fnox runs commands with fnox-managed JSON secret files.
type Fnox struct {
	Environment    []string
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Public API -----------------------------------------------------------------

// Exec leaves secret resolution and temporary-file lifetime to fnox.
// Mise selects the fnox version declared by the client workspace.
func (runner Fnox) Exec(ctx context.Context, directory, config, profile string, arguments ...string) error {
	args := []string{"exec", "--", "fnox", "--config", config, "--profile", profile, "--no-defaults", "--no-daemon", "--non-interactive", "--if-missing", "error", "exec", "--"}
	command := exec.CommandContext(ctx, "mise", append(args, arguments...)...)
	command.Dir = directory
	command.Env = runner.cleanEnvironment()
	command.Stdin, command.Stdout, command.Stderr = runner.Stdin, runner.Stdout, runner.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("fnox command failed: %w", err)
	}
	return nil
}

// ExportJSON resolves secrets from a fnox config and profile into an in-memory map.
func (runner Fnox) ExportJSON(ctx context.Context, directory, config, profile string) (map[string]string, error) {
	args := []string{"exec", "--", "fnox", "--config", config}
	if strings.TrimSpace(profile) != "" {
		args = append(args, "--profile", profile)
	}
	args = append(args, "--no-daemon", "--non-interactive", "--if-missing", "error", "export", "--format", "json")
	command := exec.CommandContext(ctx, "mise", args...)
	command.Dir = directory
	command.Env = runner.cleanEnvironment()
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("fnox export failed: %s", detail)
		}
		return nil, fmt.Errorf("fnox export failed: %w", err)
	}
	trimmed := bytes.TrimSpace(stdout.Bytes())
	if len(trimmed) == 0 {
		return map[string]string{}, nil
	}
	var envelope struct {
		Secrets map[string]string `json:"secrets"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err == nil && envelope.Secrets != nil {
		return envelope.Secrets, nil
	}
	values := map[string]string{}
	if err := json.Unmarshal(trimmed, &values); err != nil {
		return nil, fmt.Errorf("parse fnox export JSON: %w", err)
	}
	return values, nil
}

// Private helpers ------------------------------------------------------------

func (runner Fnox) cleanEnvironment() []string {
	source := runner.Environment
	if len(source) == 0 {
		source = os.Environ()
	}
	env := make([]string, 0, len(source))
	for _, entry := range source {
		if !strings.HasPrefix(entry, "FNOX_") && !strings.HasPrefix(entry, "RUST_LOG=") {
			env = append(env, entry)
		}
	}
	return env
}
