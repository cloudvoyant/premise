package extensions

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// GCloud executes Google Cloud CLI commands with optional secret redaction.
type GCloud struct {
	Environment []string
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Redact      []string
}

// Public API -----------------------------------------------------------------

// Run executes a gcloud command and returns an error with sensitive values redacted.
func (runner GCloud) Run(ctx context.Context, dir string, args ...string) error {
	command := runner.command(ctx, dir, args...)
	var stderr bytes.Buffer
	command.Stdout = runner.Stdout
	if runner.Stderr != nil {
		command.Stderr = io.MultiWriter(runner.Stderr, &stderr)
	} else {
		command.Stderr = &stderr
	}
	if err := command.Run(); err != nil {
		return runner.formatError(err, stderr.String())
	}
	return nil
}

// Output executes a gcloud command and returns captured stdout and stderr.
func (runner GCloud) Output(ctx context.Context, dir string, args ...string) (string, string, error) {
	command := runner.command(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err != nil {
		return stdout.String(), runner.redactText(stderr.String()), runner.formatError(err, stderr.String())
	}
	return stdout.String(), runner.redactText(stderr.String()), nil
}

// Private helpers ------------------------------------------------------------

func (runner GCloud) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, "gcloud", args...)
	command.Dir = dir
	if len(runner.Environment) > 0 {
		command.Env = runner.Environment
	} else {
		command.Env = os.Environ()
	}
	command.Stdin = runner.Stdin
	return command
}

func (runner GCloud) formatError(err error, stderr string) error {
	detail := strings.TrimSpace(runner.redactText(stderr))
	if detail != "" {
		return fmt.Errorf("gcloud operation failed: %s", detail)
	}
	return fmt.Errorf("gcloud operation failed: %s", runner.redactText(err.Error()))
}

func (runner GCloud) redactText(text string) string {
	result := text
	for _, secret := range runner.Redact {
		if secret != "" {
			result = strings.ReplaceAll(result, secret, "[REDACTED]")
		}
	}
	return result
}
