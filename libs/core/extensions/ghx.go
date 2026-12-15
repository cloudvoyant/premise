package extensions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// GHScope identifies the GitHub Actions target for a secret or variable write.
type GHScope struct {
	Org        string
	Repo       string
	Env        string
	Visibility string
	Repos      []string
}

// GH runs GitHub CLI secret and variable commands using stdin for values.
type GH struct {
	Environment []string
	Stdout      io.Writer
	Stderr      io.Writer
}

// Public API -----------------------------------------------------------------

// SetSecret writes one GitHub Actions secret through stdin so values never appear in argv.
func (runner GH) SetSecret(ctx context.Context, dir string, scope GHScope, name, value string) error {
	return runner.setValue(ctx, dir, "secret", scope, name, value)
}

// SetVariable writes one GitHub Actions variable through stdin so values never appear in argv.
func (runner GH) SetVariable(ctx context.Context, dir string, scope GHScope, name, value string) error {
	return runner.setValue(ctx, dir, "variable", scope, name, value)
}

// Private helpers ------------------------------------------------------------

func (runner GH) setValue(ctx context.Context, dir, kind string, scope GHScope, name, value string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("gh %s name is required", kind)
	}
	if strings.ContainsAny(name, "=\r\n \t") {
		return fmt.Errorf("invalid gh %s name %q", kind, name)
	}
	args, err := ghScopeArgs(scope)
	if err != nil {
		return err
	}
	commandArgs := append([]string{kind, "set", name}, args...)
	command := exec.CommandContext(ctx, "gh", commandArgs...)
	command.Dir = dir
	if len(runner.Environment) > 0 {
		command.Env = runner.Environment
	} else {
		command.Env = os.Environ()
	}
	command.Stdin = strings.NewReader(value)
	var stderr bytes.Buffer
	if runner.Stdout != nil {
		command.Stdout = runner.Stdout
	}
	if runner.Stderr != nil {
		command.Stderr = io.MultiWriter(runner.Stderr, &stderr)
	} else {
		command.Stderr = &stderr
	}
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if value != "" {
			detail = strings.ReplaceAll(detail, value, "[REDACTED]")
		}
		if detail != "" {
			return fmt.Errorf("gh %s set %s failed: %s", kind, name, detail)
		}
		return fmt.Errorf("gh %s set %s failed: %w", kind, name, err)
	}
	return nil
}

func ghScopeArgs(scope GHScope) ([]string, error) {
	org := strings.TrimSpace(scope.Org)
	repo := strings.TrimSpace(scope.Repo)
	env := strings.TrimSpace(scope.Env)
	visibility := strings.TrimSpace(scope.Visibility)
	if org != "" && (repo != "" || env != "") {
		return nil, errors.New("gh scope cannot combine --org with --repo or --env")
	}
	if org == "" && (visibility != "" || len(scope.Repos) > 0) {
		return nil, errors.New("--visibility and --repos require --org")
	}
	var args []string
	if org != "" {
		args = append(args, "--org", org)
		if visibility != "" {
			switch visibility {
			case "all", "private", "selected":
				args = append(args, "--visibility", visibility)
			default:
				return nil, fmt.Errorf("invalid --visibility %q: expected all, private, or selected", visibility)
			}
		}
		if len(scope.Repos) > 0 {
			if visibility != "" && visibility != "selected" {
				return nil, errors.New("--repos requires --visibility selected")
			}
			args = append(args, "--repos", strings.Join(scope.Repos, ","))
		} else if visibility == "selected" {
			return nil, errors.New("--visibility selected requires --repos")
		}
	}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if env != "" {
		args = append(args, "--env", env)
	}
	return args, nil
}
