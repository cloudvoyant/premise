package providers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/cloudvoyant/premise/libs/core/extensions"
)

// GitHub adapts CI outputs, masking, env exports, OIDC, and secret writes to GitHub Actions.
type GitHub struct{}

// Public API -----------------------------------------------------------------

// WritePlan formats task and migration matrices as GitHub Actions step outputs.
func (provider GitHub) WritePlan(output io.Writer, plan CIPlan) error {
	submodules := plan.Submodules
	if submodules == "" {
		if plan.HasSubmodules {
			submodules = "recursive"
		} else {
			submodules = "false"
		}
	}
	return provider.writeOutputs(output, map[string]any{
		"mode":                     plan.Mode,
		"runner":                   plan.Runner,
		"native":                   plan.HasNative,
		"has_infra":                plan.HasInfrastructure,
		"has_env_infra":            plan.HasEnvInfrastructure,
		"has_shared_infra":         plan.HasSharedInfrastructure,
		"has_github_release":       plan.HasGitHubRelease,
		"has_publishable_packages": plan.HasPublishablePackages,
		"has_submodules":           plan.HasSubmodules,
		"submodules":               submodules,
		"matrix":                   map[string]any{"include": plan.Matrix},
		"has_migrations":           plan.HasMigrations,
		"migration_matrix":         map[string]any{"include": plan.Migrations},
	})
}

// IdentityToken exchanges the GitHub Actions identity for the requested audience.
func (GitHub) IdentityToken(ctx context.Context, audience, path string) error {
	endpoint := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL")
	bearer := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	if endpoint == "" || bearer == "" {
		return errors.New("github: identity token endpoint unavailable; enable id-token permission or supply CI_OIDC_TOKEN_FILE")
	}
	requestURL, err := githubOIDCURL(endpoint, audience)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return errors.New("github: invalid CI identity request")
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	client := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("github: CI identity exchange failed")
	}
	defer response.Body.Close()
	var identity struct {
		Value string `json:"value"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&identity) != nil || identity.Value == "" {
		return errors.New("github: CI issuer did not return an identity token")
	}
	return os.WriteFile(path, []byte(identity.Value), 0600)
}

// OIDCCredentialSource returns GitHub Actions URL-sourced OIDC metadata for auto-refreshing credentials.
func (GitHub) OIDCCredentialSource(audience string) (OIDCCredentialSource, bool, error) {
	endpoint := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL")
	bearer := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	if endpoint == "" || bearer == "" {
		return OIDCCredentialSource{}, false, nil
	}
	requestURL, err := githubOIDCURL(endpoint, audience)
	if err != nil {
		return OIDCCredentialSource{}, false, err
	}
	return OIDCCredentialSource{
		URL: requestURL,
		Headers: map[string]string{
			"Authorization": "Bearer " + bearer,
		},
		Format:    "json",
		FieldName: "value",
	}, true, nil
}

// MaskValue emits GitHub Actions ::add-mask:: directives for each non-empty line in value.
func (GitHub) MaskValue(output io.Writer, value string) error {
	if output == nil || value == "" {
		return nil
	}
	normalized := strings.ReplaceAll(value, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		if line == "" {
			continue
		}
		if _, err := fmt.Fprintf(output, "::add-mask::%s\n", line); err != nil {
			return err
		}
	}
	return nil
}

// WriteEnv writes single-line and multiline environment variables in GitHub Actions GITHUB_ENV format.
func (GitHub) WriteEnv(output io.Writer, values map[string]string) error {
	if output == nil || len(values) == 0 {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var buffer strings.Builder
	for _, key := range keys {
		if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "=\r\n") {
			return fmt.Errorf("invalid CI environment variable name %q", key)
		}
		value := values[key]
		if !strings.ContainsAny(value, "\r\n") {
			fmt.Fprintf(&buffer, "%s=%s\n", key, value)
			continue
		}
		delimiter, err := githubEnvDelimiter(value)
		if err != nil {
			return err
		}
		fmt.Fprintf(&buffer, "%s<<%s\n%s\n%s\n", key, delimiter, value, delimiter)
	}
	_, err := io.WriteString(output, buffer.String())
	return err
}

// SetSecret writes one GitHub Actions secret through gh stdin.
func (GitHub) SetSecret(ctx context.Context, root string, scope CISecretScope, name, value string) error {
	return extensions.GH{}.SetSecret(ctx, root, toGHScope(scope), name, value)
}

// SetVariable writes one GitHub Actions variable through gh stdin.
func (GitHub) SetVariable(ctx context.Context, root string, scope CISecretScope, name, value string) error {
	return extensions.GH{}.SetVariable(ctx, root, toGHScope(scope), name, value)
}

// Private helpers ------------------------------------------------------------

func toGHScope(scope CISecretScope) extensions.GHScope {
	return extensions.GHScope{
		Org:        scope.Org,
		Repo:       scope.Repo,
		Env:        scope.Env,
		Visibility: scope.Visibility,
		Repos:      scope.Repos,
	}
}

func githubOIDCURL(endpoint, audience string) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" {
		return "", errors.New("github: invalid CI identity endpoint")
	}
	query := parsed.Query()
	query.Set("audience", audience)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func githubEnvDelimiter(value string) (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return "", fmt.Errorf("generate GITHUB_ENV delimiter: %w", err)
		}
		delimiter := "__PREMISE_EOF_" + hex.EncodeToString(raw) + "__"
		if !strings.Contains(value, delimiter) {
			return delimiter, nil
		}
	}
	return "", errors.New("failed to generate unique GITHUB_ENV delimiter")
}

func (GitHub) writeOutputs(output io.Writer, values map[string]any) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var buffer strings.Builder
	for _, key := range keys {
		if strings.ContainsAny(key, "=\r\n") {
			return fmt.Errorf("invalid CI output name %q", key)
		}
		value, ok := values[key].(string)
		if !ok {
			encoded, err := json.Marshal(values[key])
			if err != nil {
				return err
			}
			value = string(encoded)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("CI output %q must fit on one line", key)
		}
		fmt.Fprintf(&buffer, "%s=%s\n", key, value)
	}
	_, err := io.WriteString(output, buffer.String())
	return err
}

var githubSecretKeys = []string{"GH_TOKEN", "GITHUB_TOKEN"}
