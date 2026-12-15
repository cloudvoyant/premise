// Package providers contains provider-specific authentication and credential policy.
package providers

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// InfraProvider authenticates deployment tools and checks their standard variables.
// It never resolves application secrets.
type InfraProvider interface {
	EnsureEnvironment(ci bool) error
	Authenticate(context.Context, string, bool, io.Reader, io.Writer, io.Writer) (map[string]string, error)
}

// OIDCCredentialSource describes a runner-provided URL endpoint for on-demand OIDC tokens.
type OIDCCredentialSource struct {
	URL       string
	Headers   map[string]string
	Format    string
	FieldName string
}

// CIProvider owns runner output formatting, masking, env export, and identity exchange.
type CIProvider interface {
	WritePlan(io.Writer, CIPlan) error
	IdentityToken(context.Context, string, string) error
	OIDCCredentialSource(audience string) (OIDCCredentialSource, bool, error)
	MaskValue(io.Writer, string) error
	WriteEnv(io.Writer, map[string]string) error
}

// CISecretScope identifies the target organization, repository, or environment for CI secret sync.
type CISecretScope struct {
	Org        string
	Repo       string
	Env        string
	Visibility string
	Repos      []string
}

// CISecretStore pushes CI secrets and variables to a supported CI platform.
type CISecretStore interface {
	SetSecret(ctx context.Context, root string, scope CISecretScope, name, value string) error
	SetVariable(ctx context.Context, root string, scope CISecretScope, name, value string) error
}

// StateBackendSpec describes a remote state bucket and its cloud provisioning parameters.
type StateBackendSpec struct {
	URL              string
	Account          string
	Project          string
	Location         string
	CIServiceAccount string
	CreateOnly       bool
}

// StateBackendProvider checks and provisions remote state backends for a cloud scheme.
type StateBackendProvider interface {
	StateBackendExists(ctx context.Context, root string, spec StateBackendSpec) (bool, error)
	EnsureStateBackend(ctx context.Context, root string, spec StateBackendSpec, stdin io.Reader, stdout, stderr io.Writer) error
}

// Public API -----------------------------------------------------------------

// InfrastructureProvider returns a supported provider, independently of Pulumi resources.
func InfrastructureProvider(name string) (InfraProvider, bool) {
	switch name {
	case "gcp":
		return GCP{}, true
	default:
		return nil, false
	}
}

// CISecretProvider returns a CI secret store for the requested CI platform.
func CISecretProvider(name string) (CISecretStore, error) {
	switch name {
	case "", "github":
		return GitHub{}, nil
	default:
		return nil, fmt.Errorf("CI secret provider %q is not supported", name)
	}
}

// BackendProvider returns a remote state backend provider for a URL scheme.
func BackendProvider(scheme string) (StateBackendProvider, bool) {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "gs":
		return GCP{}, true
	default:
		return nil, false
	}
}

// AdministrationSecretKeys returns credential names that must not reach application tasks.
func AdministrationSecretKeys() map[string]bool {
	keys := map[string]bool{}
	for _, key := range slices.Concat(githubSecretKeys, gitlabSecretKeys, pulumiSecretKeys) {
		keys[key] = true
	}
	return keys
}

// Private helpers ------------------------------------------------------------

func requireVariables(provider string, keys ...string) error {
	var missing []string
	for _, key := range keys {
		if os.Getenv(key) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s: missing %s; configure CI variables as described in docs/providers/infrastructure/%s.md", provider, strings.Join(missing, ", "), provider)
	}
	return nil
}

func runCommand(ctx context.Context, root string, stdin io.Reader, stdout, stderr io.Writer, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = root
	command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("%s operation failed: %w", name, err)
	}
	return nil
}
