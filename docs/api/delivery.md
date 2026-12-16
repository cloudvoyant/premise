---
title: "Core: Delivery, Secrets & Providers"
order: 5
---

# Core: Delivery, Secrets & Providers

Go library reference for Pulumi infrastructure orchestration, migrations, application deployments, `pm e2e`, `fnox` secret workflows, and `libs/core/providers` interfaces.

```go
import (
    "github.com/cloudvoyant/premise/libs/core"
    "github.com/cloudvoyant/premise/libs/core/providers"
)
```

---

## Infrastructure

Initialize, authenticate, preview, apply, destroy, and query client-owned Pulumi stacks.

### Functions

```go
func InitializeWorkspaceWithInfrastructure(ctx context.Context, root string, scaffold WorkspaceScaffold, setup InfrastructureSetup, stdin io.Reader, stdout, stderr io.Writer) (string, error)
func SetupInfrastructure(ctx context.Context, root string, scaffold WorkspaceScaffold, setup InfrastructureSetup, stdin io.Reader, stdout, stderr io.Writer) error
func PrepareInfrastructure(ctx context.Context, root string, options InfraOptions, stdin io.Reader, stdout, stderr io.Writer) error
func ResolveInfraOptions(ctx context.Context, root string, options InfraOptions) (InfraOptions, error)
func ResolveInfrastructure(root string, options InfraOptions) (InfraResolution, error)
func ResolveStackName(options InfraOptions) (string, error)

func EnsureInfrastructureEnvironment(root string, ci bool) error
func EnsureWorkspaceStateBackend(ctx context.Context, root string, opts StateBackendEnsureOptions, stdin io.Reader, stdout, stderr io.Writer) (string, error)
func AuthenticateInfrastructure(ctx context.Context, root string, ci bool, stdin io.Reader, stdout, stderr io.Writer) (map[string]string, error)
func AuthenticateInfrastructureWithSecrets(ctx context.Context, root string, ci bool, env string, stdin io.Reader, stdout, stderr io.Writer) (AuthResult, error)

func InfrastructureExists(ctx context.Context, root string, options InfraOptions, stderr io.Writer) (bool, error)
func RunInfra(ctx context.Context, root, operation string, options InfraOptions, stdin io.Reader, stdout, stderr io.Writer) error
func QueryInfrastructure(ctx context.Context, root string, options InfraOptions, query InfraQuery, stdout, stderr io.Writer) error
```

### `InfraOptions`

| Field | Type | Required / Default | Description |
| --- | --- | --- | --- |
| `Environment` | `string` | Required | `shared`, `dev`, `stage`, `prod`, or `preview`. |
| `Backend` | `string` | Manifest / global | Named backend or direct backend URL override. |
| `Branch` | `string` | Current branch | Feature branch identity for `preview` stacks. |
| `Yes` | `bool` | `false` | Non-interactive approval for `apply` or `destroy`. |

### `InfraQuery`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `Output` | `string` | None | Exported Pulumi stack output name (mutually exclusive with `Resource`). |
| `Resource` | `string` | None | Saved resource logical name or full Pulumi URN. |
| `Type` | `string` | None | Optional resource type to disambiguate a logical name. |
| `Property` | `string` | None | Property path (`id`, `urn`, `type`, or dotted path). |
| `JSON` | `bool` | `false` | Encode output as JSON. |
| `ShowSecrets` | `bool` | `false` | Explicitly decrypt secret values. |

Errors:

- `SetupInfrastructure` fails without modifying files if any files already exist under `infra/`.
- `QueryInfrastructure` fails if neither `Output` nor `Resource` + `Property` is selected, or if a resource logical name is ambiguous.

---

## Migrations, deployment, and E2E

Run migration groups, deploy and verify applications with client rollback, and invoke project E2E stages.

### Functions

```go
func PlanMigrations(root string, manifest Config) ([]MigrationGroup, error)
func RunMigrations(ctx context.Context, root string, options InfraOptions, group string, stdin io.Reader, stdout, stderr io.Writer) error
func RunApplicationDeployment(ctx context.Context, root string, options DeployOptions, stdin io.Reader, stdout, stderr io.Writer) error
func RunE2E(ctx context.Context, root string, options E2EOptions, stdin io.Reader, stdout, stderr io.Writer) error
```

### `DeployOptions`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `InfraOptions` | `InfraOptions` | Yes | Embedded environment, backend, and branch selection. |
| `Release` | `string` | Yes | Immutable release revision passed to application deploy tasks. |

### `E2EOptions`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `InfraOptions` | `InfraOptions` | No | Embedded environment (`local` default), backend, and branch selection. |
| `Project` | `string` | Yes | Project name (runs its `e2e` task if defined, or falls back to `e2e/<project>`). |
| `Args` | `[]string` | No | Forwarded flags (`--record`, `--playback`, `--filter`, and others). |

Errors:

- `RunMigrations` waits for every running concurrent worker before returning collected errors.
- `RunApplicationDeployment` invokes client `rollback` tasks on `deploy` or `health` failure (and still returns an error). Post-health `e2e` failures return an error without triggering rollback.

---

## Secrets

Pull local env files, export secrets to stdout, resolve root `fnox.toml` in memory, and push redacted CI secrets and variables.

### Functions

```go
func PullProjectSecrets(ctx context.Context, root, project, environment, branch string) error
func ExportSecrets(ctx context.Context, root, project, environment, branch, format string, stdout io.Writer) error
func ResolveRootInfraSecrets(ctx context.Context, root, env string, extraEnv []string) (map[string]string, error)
func PushCISecrets(ctx context.Context, root string, opts PushSecretsOptions, stdin io.Reader, stdout, stderr io.Writer) (PushSecretsResult, error)
```

### `PushSecretsOptions`

| Field | Type | Required / Default | Description |
| --- | --- | --- | --- |
| `Provider` | `string` | `"github"` | CI secret store provider. |
| `Scope` | `providers.CISecretScope` | Required | Target `Org`, `Repo`, `Env`, `Visibility`, and `Repos`. |
| `FromFnox` | `string` | Optional | Path to `fnox.toml` to export secrets from. |
| `Profile` | `string` | `"ci"` (when declared) | Profile name in `fnox.toml`. |
| `SecretFiles` | `[]string` | Optional | Dotenv files containing secrets. |
| `VarFiles` | `[]string` | Optional | Dotenv files containing CI variables. |
| `Secrets` | `[]string` | Optional | Inline `KEY=VALUE` or `KEY` entries read from process env. |
| `Vars` | `[]string` | Optional | Inline `KEY=VALUE` or `KEY` CI variables. |
| `FromStdin` | `bool` | `false` | Read JSON or dotenv secrets from stdin. |
| `Bundle` | `bool` | `false` | Pack secrets into one JSON secret. |
| `BundleName` | `string` | `"PREMISE_CI_SECRETS"` | Target secret name when `Bundle` is `true`. |
| `DryRun` | `bool` | `false` | Return `PushSecretsResult` without writing remotely. |

---

## Provider interfaces (`libs/core/providers`)

Provider adapters isolate CI runners, cloud authentication, secret stores, and remote state backends behind four interfaces.

### Interfaces and lookup functions

```go
type CIProvider interface {
    WritePlan(io.Writer, CIPlan) error
    IdentityToken(context.Context, string, string) error
    OIDCCredentialSource(audience string) (OIDCCredentialSource, bool, error)
    MaskValue(io.Writer, string) error
    WriteEnv(io.Writer, map[string]string) error
}

type CISecretStore interface {
    SetSecret(ctx context.Context, root string, scope CISecretScope, name, value string) error
    SetVariable(ctx context.Context, root string, scope CISecretScope, name, value string) error
}

type InfraProvider interface {
    EnsureEnvironment(ci bool) error
    Authenticate(context.Context, string, bool, io.Reader, io.Writer, io.Writer) (map[string]string, error)
}

type StateBackendProvider interface {
    StateBackendExists(ctx context.Context, root string, spec StateBackendSpec) (bool, error)
    EnsureStateBackend(ctx context.Context, root string, spec StateBackendSpec, stdin io.Reader, stdout, stderr io.Writer) error
}

func CIOutputProvider(name string) (CIProvider, error)
func CISecretProvider(name string) (CISecretStore, error)
func InfrastructureProvider(name string) (InfraProvider, bool)
func BackendProvider(scheme string) (StateBackendProvider, bool)
func CIIdentityToken(ctx context.Context, audience, path string) error
func CIOIDCCredentialSource(audience string) (OIDCCredentialSource, bool, error)
```

### `CISecretScope`

| Field        | Type       | Description                                                  |
| ------------ | ---------- | ------------------------------------------------------------ |
| `Org`        | `string`   | Target GitHub organization (mutually exclusive with `Repo`). |
| `Repo`       | `string`   | Target GitHub repository (`owner/name`).                     |
| `Env`        | `string`   | Target GitHub Actions environment inside `Repo`.             |
| `Visibility` | `string`   | Organization visibility (`all`, `private`, or `selected`).   |
| `Repos`      | `[]string` | Repositories granted access when `Visibility` is `selected`. |

### `StateBackendSpec`

| Field              | Type     | Description                                           |
| ------------------ | -------- | ----------------------------------------------------- |
| `URL`              | `string` | Remote state backend URL (such as `gs://<bucket>`).   |
| `Account`          | `string` | Cloud account identity used for local provisioning.   |
| `Project`          | `string` | Hosting cloud project ID.                             |
| `Location`         | `string` | Bucket region or multi-region location.               |
| `CIServiceAccount` | `string` | Service account granted state-bucket IAM permissions. |
| `CreateOnly`       | `bool`   | Skip IAM updates when bucket already exists.          |
