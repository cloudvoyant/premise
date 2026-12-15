package core

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/cloudvoyant/premise/libs/core/extensions"
	"github.com/cloudvoyant/premise/libs/core/providers"
)

// PushSecretsOptions configures CI secret and variable synchronization.
type PushSecretsOptions struct {
	Provider    string
	Scope       providers.CISecretScope
	FromFnox    string
	Profile     string
	SecretFiles []string
	VarFiles    []string
	Secrets     []string
	Vars        []string
	FromStdin   bool
	Bundle      bool
	BundleName  string
	DryRun      bool
}

// PushSecretsResult summarizes synced or dry-run secret and variable keys.
type PushSecretsResult struct {
	SecretKeys []string
	VarKeys    []string
	Bundled    bool
	BundleName string
	DryRun     bool
}

// Public API -----------------------------------------------------------------

// PullProjectSecrets runs optional project secrets:pull tasks with the selected fnox profile.
// The task writes its env files; fnox.toml owns all provider and secret configuration.
func PullProjectSecrets(ctx context.Context, root, project, environment, branch string) error {
	if _, err := ResolveStackName(InfraOptions{Environment: environment, Branch: branch}); err != nil {
		return err
	}
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return err
	}
	found := false
	for _, candidate := range manifest.Workspace.Projects {
		if project != "" && candidate.Name != project {
			continue
		}
		directory, err := TemplateDirectory(root, candidate.Path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(directory, "mise.toml"))
		if err != nil {
			return err
		}
		config, err := ExtractMiseConfig(candidate.Name, data)
		if err != nil {
			return err
		}
		if _, exists := config.Tasks["secrets:pull"]; !exists {
			continue
		}
		found = true
		fnox := filepath.Join(directory, "fnox.toml")
		if err := rejectSymlinkComponents(directory, fnox); err != nil {
			return err
		}
		if _, err := os.Stat(fnox); err != nil {
			return fmt.Errorf("project %s secrets:pull requires fnox.toml: %w", candidate.Name, err)
		}
		values := withoutEnvironment(os.Environ(), "PM_ENV", "PM_BRANCH", "MISE_CEILING_PATHS")
		values = append(values, "PM_ENV="+environment, "PM_BRANCH="+branch, "MISE_CEILING_PATHS="+filepath.Dir(root))
		runner := extensions.Fnox{Environment: values, Stdout: io.Discard, Stderr: io.Discard}
		if err := runner.Exec(ctx, directory, fnox, environment, "mise", "run", "secrets:pull"); err != nil {
			return fmt.Errorf("project %s secrets:pull failed: %w", candidate.Name, err)
		}
	}
	if !found {
		return fmt.Errorf("no selected project declares a secrets:pull task")
	}
	return nil
}

// ExportSecrets resolves secrets from fnox.toml and prints them in shell, dotenv, or json format.
func ExportSecrets(ctx context.Context, root, project, environment, branch, format string, stdout io.Writer) error {
	if _, err := ResolveStackName(InfraOptions{Environment: environment, Branch: branch}); err != nil {
		return err
	}
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "shell", "dotenv", "json":
	default:
		return fmt.Errorf("invalid --format %q: expected shell, dotenv, or json", format)
	}
	directory, fnoxPath, err := locateExportFnoxConfig(root, project)
	if err != nil {
		return err
	}
	profile, err := resolveFnoxProfileChain(fnoxPath, environment, false)
	if err != nil {
		return err
	}
	envValues := withoutEnvironment(os.Environ(), "PM_ENV", "PM_BRANCH", "MISE_CEILING_PATHS")
	envValues = append(envValues, "PM_ENV="+environment, "PM_BRANCH="+branch, "MISE_CEILING_PATHS="+filepath.Dir(root))
	raw, err := (extensions.Fnox{Environment: envValues}).ExportJSON(ctx, directory, fnoxPath, profile)
	if err != nil {
		return err
	}
	values := expandDotenvMap(raw)
	return writeFormattedSecrets(stdout, format, values)
}

// PushCISecrets validates scopes and inputs, then syncs secrets and CI variables via a CI store.
func PushCISecrets(ctx context.Context, root string, opts PushSecretsOptions, stdin io.Reader, stdout, stderr io.Writer) (PushSecretsResult, error) {
	if err := validateCISecretScope(opts.Scope); err != nil {
		return PushSecretsResult{}, err
	}
	secretsMap, varsMap, err := collectPushSecretInputs(ctx, root, opts, stdin)
	if err != nil {
		return PushSecretsResult{}, err
	}
	if err := validatePushEntries(secretsMap, varsMap); err != nil {
		return PushSecretsResult{}, err
	}

	bundleName := strings.TrimSpace(opts.BundleName)
	if bundleName == "" {
		bundleName = "PREMISE_CI_SECRETS"
	}
	payloadSecrets := secretsMap
	bundled := false
	if opts.Bundle && len(secretsMap) > 0 {
		encoded, err := json.Marshal(secretsMap)
		if err != nil {
			return PushSecretsResult{}, fmt.Errorf("encode %s bundle: %w", bundleName, err)
		}
		payloadSecrets = map[string]string{bundleName: string(encoded)}
		bundled = true
	}

	secretKeys := sortedKeys(payloadSecrets)
	varKeys := sortedKeys(varsMap)
	result := PushSecretsResult{
		SecretKeys: secretKeys,
		VarKeys:    varKeys,
		Bundled:    bundled,
		BundleName: bundleName,
		DryRun:     opts.DryRun,
	}

	if opts.DryRun {
		writePushDryRun(stdout, opts.Scope, secretKeys, varKeys, varsMap, bundled, sortedKeys(secretsMap))
		return result, nil
	}

	store, err := providers.CISecretProvider(opts.Provider)
	if err != nil {
		return PushSecretsResult{}, err
	}
	for _, key := range secretKeys {
		if err := store.SetSecret(ctx, root, opts.Scope, key, payloadSecrets[key]); err != nil {
			return PushSecretsResult{}, err
		}
	}
	for _, key := range varKeys {
		if err := store.SetVariable(ctx, root, opts.Scope, key, varsMap[key]); err != nil {
			return PushSecretsResult{}, err
		}
	}
	if stdout != nil {
		fmt.Fprintf(stdout, "Synced %d secret(s) and %d variable(s) to %s\n", len(secretKeys), len(varKeys), describeCISecretScope(opts.Scope))
	}
	return result, nil
}

// ResolveRootInfraSecrets resolves root fnox.toml secrets (env -> ci -> default) and expands dotenv bundles.
// Returns nil, nil when the workspace has no root fnox.toml.
func ResolveRootInfraSecrets(ctx context.Context, root, env string, extraEnv []string) (map[string]string, error) {
	fnoxPath := filepath.Join(root, "fnox.toml")
	if err := rejectSymlinkComponents(root, fnoxPath); err != nil {
		return nil, err
	}
	if _, err := os.Stat(fnoxPath); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("inspect root fnox.toml: %w", err)
	}
	profile, err := resolveFnoxProfileChain(fnoxPath, env, runningInCI())
	if err != nil {
		return nil, err
	}
	mergedEnv := os.Environ()
	for _, entry := range extraEnv {
		if key, _, ok := strings.Cut(entry, "="); ok {
			mergedEnv = withoutEnvironment(mergedEnv, key)
			mergedEnv = append(mergedEnv, entry)
		}
	}
	exported, err := (extensions.Fnox{Environment: mergedEnv}).ExportJSON(ctx, root, fnoxPath, profile)
	if err != nil {
		return nil, err
	}
	return expandDotenvMap(exported), nil
}

// Private helpers ------------------------------------------------------------

var (
	deploymentSecretKeys = providers.AdministrationSecretKeys()
	envKeyPattern        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	fnoxProfileHeader    = regexp.MustCompile(`^\s*\[profiles\.([A-Za-z0-9_-]+)(?:\..+)?\]\s*$`)
)

type secretRedactor struct {
	destination io.Writer
	values      map[string]string
	buffer      bytes.Buffer
}

func (writer *secretRedactor) Write(data []byte) (int, error) {
	return writer.buffer.Write(data)
}

func (writer *secretRedactor) Flush() error {
	text := writer.buffer.String()
	secrets := make([]string, 0, len(writer.values))
	for _, value := range writer.values {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	sort.Slice(secrets, func(i, j int) bool {
		return len(secrets[i]) > len(secrets[j])
	})
	for _, value := range secrets {
		text = strings.ReplaceAll(text, value, "[REDACTED]")
	}
	_, err := io.WriteString(writer.destination, text)
	return err
}

func collectPushSecretInputs(ctx context.Context, root string, opts PushSecretsOptions, stdin io.Reader) (map[string]string, map[string]string, error) {
	secretsMap := map[string]string{}
	varsMap := map[string]string{}

	if err := collectFnoxPushSecrets(ctx, root, opts, secretsMap); err != nil {
		return nil, nil, err
	}
	if err := mergeDotenvFiles(root, opts.SecretFiles, secretsMap); err != nil {
		return nil, nil, err
	}
	if err := mergeDotenvFiles(root, opts.VarFiles, varsMap); err != nil {
		return nil, nil, err
	}
	if opts.FromStdin {
		if err := mergeStdinSecrets(stdin, secretsMap); err != nil {
			return nil, nil, err
		}
	}
	if err := mergeInlineEntries("--secret", opts.Secrets, secretsMap); err != nil {
		return nil, nil, err
	}
	if err := mergeInlineEntries("--var", opts.Vars, varsMap); err != nil {
		return nil, nil, err
	}
	return secretsMap, varsMap, nil
}

func collectFnoxPushSecrets(ctx context.Context, root string, opts PushSecretsOptions, target map[string]string) error {
	if strings.TrimSpace(opts.FromFnox) == "" {
		return nil
	}
	fnoxPath := opts.FromFnox
	if !filepath.IsAbs(fnoxPath) {
		fnoxPath = filepath.Join(root, fnoxPath)
	}
	if err := rejectSymlinkComponents(root, fnoxPath); err != nil && !filepath.IsAbs(opts.FromFnox) {
		return err
	}
	if _, err := os.Stat(fnoxPath); err != nil {
		return fmt.Errorf("read fnox config %s: %w", opts.FromFnox, err)
	}
	profile := strings.TrimSpace(opts.Profile)
	if profile == "" {
		var err error
		profile, err = resolveFnoxProfileChain(fnoxPath, "ci", true)
		if err != nil {
			return err
		}
	}
	exported, err := (extensions.Fnox{Environment: os.Environ()}).ExportJSON(ctx, filepath.Dir(fnoxPath), fnoxPath, profile)
	if err != nil {
		return err
	}
	for key, value := range expandDotenvMap(exported) {
		target[key] = value
	}
	return nil
}

func mergeDotenvFiles(root string, paths []string, target map[string]string) error {
	for _, filePath := range paths {
		parsed, err := readDotenvFile(root, filePath)
		if err != nil {
			return err
		}
		for key, value := range parsed {
			target[key] = value
		}
	}
	return nil
}

func mergeStdinSecrets(stdin io.Reader, target map[string]string) error {
	if stdin == nil {
		return errors.New("--stdin specified with no input stream")
	}
	data, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		return fmt.Errorf("read --stdin: %w", err)
	}
	parsed, err := parseSecretStream(data)
	if err != nil {
		return err
	}
	for key, value := range parsed {
		target[key] = value
	}
	return nil
}

func mergeInlineEntries(flagName string, entries []string, target map[string]string) error {
	for _, entry := range entries {
		key, value, err := parseKeyValueOrEnv(entry)
		if err != nil {
			return fmt.Errorf("%s %s: %w", flagName, entry, err)
		}
		target[key] = value
	}
	return nil
}

func validatePushEntries(secretsMap, varsMap map[string]string) error {
	if len(secretsMap) == 0 && len(varsMap) == 0 {
		return errors.New("no secrets or variables supplied; use --from-fnox, --secret-file, --var-file, --secret, --var, or --stdin")
	}
	for key, value := range secretsMap {
		if err := validateEnvKey(key); err != nil {
			return fmt.Errorf("secret %w", err)
		}
		if value == "" {
			return fmt.Errorf("secret %q has an empty value", key)
		}
	}
	for key := range varsMap {
		if err := validateEnvKey(key); err != nil {
			return fmt.Errorf("variable %w", err)
		}
	}
	return nil
}

func validateCISecretScope(scope providers.CISecretScope) error {
	org := strings.TrimSpace(scope.Org)
	repo := strings.TrimSpace(scope.Repo)
	env := strings.TrimSpace(scope.Env)
	visibility := strings.TrimSpace(scope.Visibility)
	if org != "" && (repo != "" || env != "") {
		return errors.New("cannot combine --org with --repo or --env")
	}
	if org == "" && (visibility != "" || len(scope.Repos) > 0) {
		return errors.New("--visibility and --repos require --org")
	}
	if visibility != "" {
		switch visibility {
		case "all", "private", "selected":
		default:
			return fmt.Errorf("invalid --visibility %q: expected all, private, or selected", visibility)
		}
	}
	if visibility == "selected" && len(scope.Repos) == 0 {
		return errors.New("--visibility selected requires --repos")
	}
	if len(scope.Repos) > 0 && visibility != "" && visibility != "selected" {
		return errors.New("--repos requires --visibility selected")
	}
	return nil
}

func describeCISecretScope(scope providers.CISecretScope) string {
	switch {
	case scope.Org != "":
		if len(scope.Repos) > 0 {
			return fmt.Sprintf("org %s (selected: %s)", scope.Org, strings.Join(scope.Repos, ","))
		}
		if scope.Visibility != "" {
			return fmt.Sprintf("org %s (visibility: %s)", scope.Org, scope.Visibility)
		}
		return "org " + scope.Org
	case scope.Repo != "" && scope.Env != "":
		return fmt.Sprintf("repo %s env %s", scope.Repo, scope.Env)
	case scope.Repo != "":
		return "repo " + scope.Repo
	case scope.Env != "":
		return "env " + scope.Env
	default:
		return "current repository"
	}
}

func writePushDryRun(stdout io.Writer, scope providers.CISecretScope, secretKeys, varKeys []string, varsMap map[string]string, bundled bool, innerSecretKeys []string) {
	if stdout == nil {
		return
	}
	fmt.Fprintf(stdout, "Dry run for %s:\n", describeCISecretScope(scope))
	for _, key := range secretKeys {
		if bundled {
			fmt.Fprintf(stdout, "  secret %s=[REDACTED] (bundle keys: %s)\n", key, strings.Join(innerSecretKeys, ", "))
		} else {
			fmt.Fprintf(stdout, "  secret %s=[REDACTED]\n", key)
		}
	}
	for _, key := range varKeys {
		fmt.Fprintf(stdout, "  var %s=%s\n", key, varsMap[key])
	}
}

func locateExportFnoxConfig(root, project string) (string, string, error) {
	manifest, err := LoadManifest(filepath.Join(root, ManifestFilename))
	if err != nil {
		return "", "", err
	}
	if project != "" {
		for _, candidate := range manifest.Workspace.Projects {
			if candidate.Name != project {
				continue
			}
			directory, err := TemplateDirectory(root, candidate.Path)
			if err != nil {
				return "", "", err
			}
			fnoxPath := filepath.Join(directory, "fnox.toml")
			if err := rejectSymlinkComponents(directory, fnoxPath); err != nil {
				return "", "", err
			}
			if _, err := os.Stat(fnoxPath); err != nil {
				return "", "", fmt.Errorf("project %s fnox.toml: %w", project, err)
			}
			return directory, fnoxPath, nil
		}
		return "", "", fmt.Errorf("project %q not found", project)
	}
	rootFnox := filepath.Join(root, "fnox.toml")
	if err := rejectSymlinkComponents(root, rootFnox); err == nil {
		if _, statErr := os.Stat(rootFnox); statErr == nil {
			return root, rootFnox, nil
		}
	}
	var matches [][2]string
	for _, candidate := range manifest.Workspace.Projects {
		directory, err := TemplateDirectory(root, candidate.Path)
		if err != nil {
			continue
		}
		fnoxPath := filepath.Join(directory, "fnox.toml")
		if _, statErr := os.Stat(fnoxPath); statErr == nil {
			matches = append(matches, [2]string{directory, fnoxPath})
		}
	}
	if len(matches) == 1 {
		return matches[0][0], matches[0][1], nil
	}
	if len(matches) > 1 {
		return "", "", errors.New("multiple projects define fnox.toml; pass --project to select one")
	}
	return "", "", errors.New("no fnox.toml found at workspace root or in any project")
}

func resolveFnoxProfileChain(fnoxPath, env string, includeCI bool) (string, error) {
	data, err := os.ReadFile(fnoxPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", fnoxPath, err)
	}
	declared := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if matches := fnoxProfileHeader.FindStringSubmatch(scanner.Text()); len(matches) == 2 {
			declared[matches[1]] = true
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	var profiles []string
	if includeCI && declared["ci"] {
		profiles = append(profiles, "ci")
	}
	env = strings.TrimSpace(env)
	if env != "" && env != "default" && declared[env] && !slices.Contains(profiles, env) {
		profiles = append(profiles, env)
	}
	return strings.Join(profiles, ","), nil
}

func expandDotenvMap(values map[string]string) map[string]string {
	expanded := make(map[string]string, len(values))
	keys := sortedKeys(values)
	for _, key := range keys {
		raw := values[key]
		if parsed, ok := tryParseDotenvBundle(raw); ok {
			for innerKey, innerValue := range parsed {
				if _, explicit := values[innerKey]; !explicit {
					expanded[innerKey] = innerValue
				}
			}
			continue
		}
		expanded[key] = raw
	}
	return expanded
}

func tryParseDotenvBundle(raw string) (map[string]string, bool) {
	if !strings.Contains(raw, "=") {
		return nil, false
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	// Single-line values that happen to contain '=' (e.g., URLs or base64) are not dotenv bundles
	// unless there are multiple lines or an explicit dotenv key=value assignment on multiple lines.
	if len(lines) < 2 {
		return nil, false
	}
	parsed, err := parseDotenvBytes([]byte(normalized))
	if err != nil || len(parsed) == 0 {
		return nil, false
	}
	return parsed, true
}

func readDotenvFile(root, path string) (map[string]string, error) {
	resolved := path
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(root, resolved)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	parsed, err := parseDotenvBytes(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return parsed, nil
}

func parseSecretStream(data []byte) (map[string]string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("--stdin received empty input")
	}
	if trimmed[0] == '{' {
		values := map[string]string{}
		if err := json.Unmarshal(trimmed, &values); err != nil {
			return nil, fmt.Errorf("parse --stdin JSON: %w", err)
		}
		return expandDotenvMap(values), nil
	}
	return parseDotenvBytes(trimmed)
}

func parseDotenvBytes(data []byte) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", lineNum)
		}
		key = strings.TrimSpace(key)
		if err := validateEnvKey(key); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		val, err := unquoteDotenvValue(strings.TrimSpace(rawVal))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}
		values[key] = val
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func unquoteDotenvValue(raw string) (string, error) {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		var unquoted string
		if err := json.Unmarshal([]byte(raw), &unquoted); err != nil {
			return "", fmt.Errorf("invalid double-quoted value: %w", err)
		}
		return unquoted, nil
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1], nil
	}
	return raw, nil
}

func parseKeyValueOrEnv(entry string) (string, string, error) {
	if key, value, ok := strings.Cut(entry, "="); ok {
		key = strings.TrimSpace(key)
		if err := validateEnvKey(key); err != nil {
			return "", "", err
		}
		return key, value, nil
	}
	key := strings.TrimSpace(entry)
	if err := validateEnvKey(key); err != nil {
		return "", "", err
	}
	value, exists := os.LookupEnv(key)
	if !exists {
		return "", "", fmt.Errorf("environment variable %q is not set", key)
	}
	return key, value, nil
}

func validateEnvKey(key string) error {
	if !envKeyPattern.MatchString(key) {
		return fmt.Errorf("invalid key %q", key)
	}
	return nil
}

func writeFormattedSecrets(stdout io.Writer, format string, values map[string]string) error {
	if stdout == nil {
		return nil
	}
	keys := sortedKeys(values)
	switch format {
	case "json":
		encoded, err := json.MarshalIndent(values, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, string(encoded))
		return err
	case "shell":
		for _, key := range keys {
			escaped := "'" + strings.ReplaceAll(values[key], "'", "'\\''") + "'"
			if _, err := fmt.Fprintf(stdout, "export %s=%s\n", key, escaped); err != nil {
				return err
			}
		}
		return nil
	case "dotenv":
		for _, key := range keys {
			encoded, err := json.Marshal(values[key])
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(stdout, "%s=%s\n", key, string(encoded)); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
