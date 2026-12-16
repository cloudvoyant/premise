---
title: Secrets
order: 15
---

# Secrets Module

## Overview

The secrets module coordinates `fnox`-backed local secret pulls (`pm secrets pull`), stdout exports (`--format shell|dotenv|json`), in-memory runtime injection for local `pm infra` and CI workflows, and redacted CI secret and variable pushes (`pm secrets push`). Fnox owns provider references and environment profiles in `fnox.toml`. Client Pulumi code owns deployed application secret bindings.

## Usage

Pull gitignored local env files or export secrets directly to a shell:

```sh
pm secrets pull --env dev
pm secrets pull --project web --env preview --branch feature/login
eval "$(pm secrets pull --env dev --format shell)"
```

Push CI secrets and variables through `gh` stdin without exposing values in command arguments:

```console
$ pm secrets push --repo cloudvoyant/my-repo --from-fnox fnox.toml --profile ci --bundle --dry-run
Dry run for repo cloudvoyant/my-repo:
  secret PREMISE_CI_SECRETS=[REDACTED] (bundle keys: API_KEY, DATABASE_URL)
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm secrets pull · pm secrets push"]
        Infra["Infra module (pm infra auth --ci · local pm infra)"]
    end

    subgraph Module["Secrets (libs/core/secrets.go)"]
        Pull["PullProjectSecrets & ExportSecrets"]
        Push["PushCISecrets (fnox · dotenv · stdin · --bundle)"]
        Runtime["ResolveRootInfraSecrets (in-memory & redactor)"]
    end

    subgraph Deps["Callees and core deps"]
        Fnox["fnox extension (fnoxx.go -> GCP SM / AWS SM / Vault / Age)"]
        GH["CI secret store (providers.CISecretStore -> ghx.go)"]
        Task["Task module (project secrets:pull Bash task)"]
    end

    CLI --> Pull
    CLI --> Push
    Infra --> Runtime
    Pull --> Fnox
    Pull --> Task
    Push --> Fnox
    Push --> GH
    Runtime --> Fnox
```

- `Pull` runs project `secrets:pull` tasks with `PM_ENV`, `PM_BRANCH`, and the matching `fnox` profile, or exports resolved values straight to stdout (`shell`, `dotenv`, `json`).
- `Push` reads secrets and variables from `fnox.toml`, dotenv files, flags, or stdin, optionally bundles them into `PREMISE_CI_SECRETS`, and writes them through `providers.CISecretStore` (`gh` stdin).
- `Runtime` resolves root `fnox.toml` into memory for local `pm infra` (with terminal output redaction) and CI `pm infra auth --ci` (with `::add-mask::` and `$GITHUB_ENV` export).

### Data and Control Flow

```mermaid
sequenceDiagram
    actor User
    participant PM as pm secrets pull
    participant Fnox
    participant Task as Project secrets:pull task
    participant Infra as pm infra query

    User->>PM: Project and environment
    PM->>Fnox: Project fnox.toml and environment profile
    Fnox->>Task: Decrypted secret values / temp file path
    Task->>Infra: Query selected stack output
    Infra-->>Task: Stack value (for example bucketName)
    Task->>Task: Write 0600 temp file and atomically replace ignored .env
    Task-->>Fnox: Exit
    Fnox->>Fnox: Clean up temp secret file
```

### Interfaces and Contracts

```go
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

func PullProjectSecrets(ctx context.Context, root, project, environment, branch string) error
func ExportSecrets(ctx context.Context, root, project, environment, branch, format string, stdout io.Writer) error
func ResolveRootInfraSecrets(ctx context.Context, root, env string, extraEnv []string) (map[string]string, error)
func PushCISecrets(ctx context.Context, root string, opts PushSecretsOptions, stdin io.Reader, stdout, stderr io.Writer) (PushSecretsResult, error)
```

No `ProjectSecrets` schema exists in `premise.yaml`. `fnox.toml` owns provider references and `dev`, `stage`, `prod`, and `preview` profiles, while each project's `secrets:pull` task owns output filenames, private permissions, and atomic replacement.

## Implementation

### Owned files

```text
apps/premise/cmd/secrets.go         # Public pull and push commands
libs/core/secrets.go                # Pull, stdout export, and CI push orchestration
libs/core/infra.go                  # In-memory root fnox injection and output redaction
libs/core/extensions/fnoxx.go       # Fnox process boundary
libs/core/extensions/ghx.go         # GitHub CLI stdin secret/variable boundary
libs/core/providers/provider.go     # CISecretStore and masking interfaces
```

### Security invariants

Secret values never appear on CLI argument vectors (`argv`), are suppressed during `secrets:pull`, are redacted in local `pm infra` output, and are masked with `::add-mask::` before being written to `$GITHUB_ENV` in CI.

## References

- [CLI Reference: `pm secrets`](../api/cli.md#secrets-global-config-and-updates)
- [Core Delivery API: Secrets](../api/delivery.md#secrets)
- [Architecture overview](index.md)
- [Secrets and Configuration](../guides/secrets-and-config.md)
- [fnox Provider](../providers/secrets/fnox.md)
- [Infrastructure module](infrastructure.md)
- [ADR 0004: Secrets Management](../../adr/0004-secrets-management/ADR.md)
