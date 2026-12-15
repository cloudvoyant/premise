package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cloudvoyant/premise/libs/core/extensions"
)

// GCP authenticates Google Cloud tools and provisions GCS Pulumi state buckets.
type GCP struct{}

// Public API -----------------------------------------------------------------

// EnsureEnvironment checks the credential file used by CI and explicit local credentials.
func (GCP) EnsureEnvironment(ci bool) error {
	if !ci && os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") == "" {
		return nil // Local ADC has a standard SDK search path.
	}
	if err := requireVariables("gcp", "GOOGLE_APPLICATION_CREDENTIALS"); err != nil {
		return err
	}
	if info, err := os.Stat(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("gcp: GOOGLE_APPLICATION_CREDENTIALS must name a readable credential file; run pm infra auth --ci (see docs/providers/infrastructure/gcp.md)")
	}
	return nil
}

// Authenticate prepares local OAuth credentials or a CI workload identity credential file.
// When WIF variables are configured in CI, stale GOOGLE_APPLICATION_CREDENTIALS values are ignored.
func (p GCP) Authenticate(ctx context.Context, root string, ci bool, stdin io.Reader, stdout, stderr io.Writer) (map[string]string, error) {
	if !ci {
		if err := runCommand(ctx, root, stdin, stdout, stderr, "gcloud", "auth", "application-default", "login"); err != nil {
			return nil, err
		}
		return nil, runCommand(ctx, root, stdin, stdout, stderr, "gcloud", "auth", "login")
	}
	wifProvider := strings.TrimSpace(os.Getenv("GCP_WORKLOAD_IDENTITY_PROVIDER"))
	wifAccount := strings.TrimSpace(os.Getenv("GCP_SERVICE_ACCOUNT"))
	wifActive := wifProvider != "" && wifAccount != ""
	if !wifActive {
		if path := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); path != "" {
			if err := p.EnsureEnvironment(true); err != nil {
				return nil, err
			}
			return map[string]string{
				"GOOGLE_APPLICATION_CREDENTIALS":         path,
				"CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE": path,
			}, nil
		}
		if err := requireVariables("gcp", "GCP_WORKLOAD_IDENTITY_PROVIDER", "GCP_SERVICE_ACCOUNT"); err != nil {
			return nil, err
		}
	}
	directory, err := os.MkdirTemp("", "premise-gcp-auth-*")
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(directory)
		}
	}()
	path := filepath.Join(directory, "credentials.json")
	args, redact, err := gcpCredentialConfigArgs(ctx, directory, wifProvider, wifAccount, path)
	if err != nil {
		return nil, err
	}
	runner := extensions.GCloud{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		Redact: redact,
	}
	if err := runner.Run(ctx, root, args...); err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	success = true
	return map[string]string{
		"GOOGLE_APPLICATION_CREDENTIALS":         path,
		"CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE": path,
	}, nil
}

// StateBackendExists checks whether the GCS bucket for a gs:// backend URL already exists.
func (GCP) StateBackendExists(ctx context.Context, root string, spec StateBackendSpec) (bool, error) {
	bucket, err := parseGCSBucket(spec.URL)
	if err != nil {
		return false, err
	}
	args := gcpAccountProjectArgs(spec.Account, spec.Project, "storage", "buckets", "describe", "gs://"+bucket, "--format=value(name)")
	_, stderr, err := (extensions.GCloud{}).Output(ctx, root, args...)
	if err == nil {
		return true, nil
	}
	if isGCSBucketNotFound(stderr, err) {
		return false, nil
	}
	return false, err
}

// EnsureStateBackend creates and hardens a GCS state bucket and grants additive CI IAM roles.
func (p GCP) EnsureStateBackend(ctx context.Context, root string, spec StateBackendSpec, stdin io.Reader, stdout, stderr io.Writer) error {
	bucket, err := parseGCSBucket(spec.URL)
	if err != nil {
		return err
	}
	exists, err := p.StateBackendExists(ctx, root, spec)
	if err != nil {
		return err
	}
	if exists && spec.CreateOnly {
		return nil
	}
	runner := extensions.GCloud{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
	}
	bucketURI := "gs://" + bucket
	if !exists {
		project := strings.TrimSpace(spec.Project)
		if project == "" {
			return fmt.Errorf("gcp: project is required to create state bucket %s", bucketURI)
		}
		location := strings.TrimSpace(spec.Location)
		if location == "" {
			location = "US"
		}
		createArgs := gcpAccountProjectArgs(
			spec.Account,
			project,
			"storage", "buckets", "create", bucketURI,
			"--location="+location,
			"--uniform-bucket-level-access",
			"--public-access-prevention",
		)
		if err := runner.Run(ctx, root, createArgs...); err != nil {
			return err
		}
	}
	updateArgs := gcpAccountProjectArgs(
		spec.Account,
		spec.Project,
		"storage", "buckets", "update", bucketURI,
		"--versioning",
		"--uniform-bucket-level-access",
		"--public-access-prevention",
	)
	if err := runner.Run(ctx, root, updateArgs...); err != nil {
		return err
	}
	ciSA := strings.TrimSpace(spec.CIServiceAccount)
	if ciSA == "" {
		return nil
	}
	member := "serviceAccount:" + ciSA
	for _, role := range []string{"roles/storage.objectUser", "roles/storage.legacyBucketReader"} {
		iamArgs := gcpAccountProjectArgs(
			spec.Account,
			spec.Project,
			"storage", "buckets", "add-iam-policy-binding", bucketURI,
			"--member="+member,
			"--role="+role,
		)
		if err := runner.Run(ctx, root, iamArgs...); err != nil {
			return err
		}
	}
	return nil
}

// Private helpers ------------------------------------------------------------

func gcpCredentialConfigArgs(ctx context.Context, directory, wifProvider, wifAccount, outputPath string) ([]string, []string, error) {
	base := []string{
		"iam", "workload-identity-pools", "create-cred-config",
		wifProvider,
		"--service-account=" + wifAccount,
		"--output-file=" + outputPath,
	}
	if tokenFile := os.Getenv("CI_OIDC_TOKEN_FILE"); tokenFile != "" {
		return append(base, "--credential-source-file="+tokenFile), nil, nil
	}
	audience := "//iam.googleapis.com/" + wifProvider
	source, ok, err := CIOIDCCredentialSource(audience)
	if err != nil {
		return nil, nil, err
	}
	if ok {
		args := append(base, "--credential-source-url="+source.URL)
		var redact []string
		if len(source.Headers) > 0 {
			headerPairs := make([]string, 0, len(source.Headers))
			keys := make([]string, 0, len(source.Headers))
			for key := range source.Headers {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			for _, key := range keys {
				val := source.Headers[key]
				headerPairs = append(headerPairs, key+"="+val)
				redact = append(redact, val)
			}
			if rawToken := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN"); rawToken != "" {
				redact = append(redact, rawToken)
			}
			args = append(args, "--credential-source-headers="+strings.Join(headerPairs, ","))
		}
		if source.Format != "" {
			args = append(args, "--credential-source-type="+source.Format)
		}
		if source.FieldName != "" {
			args = append(args, "--credential-source-field-name="+source.FieldName)
		}
		return args, redact, nil
	}
	tokenFile := filepath.Join(directory, "identity-token")
	if err := CIIdentityToken(ctx, audience, tokenFile); err != nil {
		return nil, nil, err
	}
	return append(base, "--credential-source-file="+tokenFile), nil, nil
}

func parseGCSBucket(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("parse GCS backend URL: %w", err)
	}
	if parsed.Scheme != "gs" || strings.TrimSpace(parsed.Host) == "" {
		return "", fmt.Errorf("gcp state backend requires a gs://<bucket> URL, got %q", rawURL)
	}
	return parsed.Host, nil
}

func gcpAccountProjectArgs(account, project string, base ...string) []string {
	args := make([]string, 0, len(base)+2)
	args = append(args, base...)
	if value := strings.TrimSpace(project); value != "" {
		args = append(args, "--project="+value)
	}
	if value := strings.TrimSpace(account); value != "" {
		args = append(args, "--account="+value)
	}
	return args
}

func isGCSBucketNotFound(stderr string, err error) bool {
	combined := strings.ToLower(stderr)
	if err != nil {
		combined += "\n" + strings.ToLower(err.Error())
	}
	return strings.Contains(combined, "not found") ||
		strings.Contains(combined, "404") ||
		strings.Contains(combined, "does not exist") ||
		errors.Is(err, os.ErrNotExist)
}
