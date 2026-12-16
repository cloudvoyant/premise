---
title: Infrastructure
order: 14
---

# Infrastructure Module

## Overview

The infrastructure module orchestrates client-owned Pulumi programs (`infra/shared` and `infra/env`), cloud authentication (`pm infra auth`), global convention state buckets (`pm config`), saved-state queries (`pm infra query`), application migrations (`pm migrate`), deployments with client rollback (`pm deploy`), and project E2E suites (`pm e2e`). Client programs own all cloud resource definitions and deployed secret bindings. Premise never maintains a recovery store or executes down migrations.

## Usage

Scaffold client-owned `infra/shared` and `infra/env` starters and pin Pulumi in root `mise.toml`:

```sh
pm init --infra --pulumi-lang go
mise run infra:install
```

Authenticate, preview, apply, query state, migrate, deploy, and run E2E suites:

```sh
pm infra auth
pm infra init --env dev
pm infra plan --env dev
pm infra apply --env dev --yes
pm infra query --env dev --output bucketName
pm migrate --env dev
pm deploy --env dev --release COMMIT_SHA
pm e2e web dev --playback --filter auth
```

Preview stacks derive stable names from the Git branch (`feature/login` -> stack `preview-login-<hash>`, `premise:environmentName = login`):

```sh
pm infra init --env preview --branch feature/login
pm infra apply --env preview --branch feature/login --yes
pm infra destroy --env preview --branch feature/login
```

Client workspace layout with Go Pulumi programs (`infra/shared`, `infra/env`, and optional `infra/components/`):

```text
client/
├── premise.yaml
├── mise.toml                  Pulumi pin, runtime tools, infra:install
├── infra/
│   ├── shared/
│   │   ├── Pulumi.yaml        Project <workspace>-shared, stack: shared
│   │   └── main.go            Shared clusters, IAM, registries, SaaS projects
│   ├── env/
│   │   ├── Pulumi.yaml        Project <workspace>, stacks: dev, stage, prod, preview-*
│   │   └── main.go            Per-environment resources and exported outputs
│   └── components/            Optional repo-local Pulumi components (no Pulumi.yaml)
└── apps/
    └── api/mise.toml          migrate, deploy, health, rollback, e2e
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm infra · migrate · deploy · e2e"]
        CI["CI module & GitHub Actions workflows"]
    end

    subgraph Module["Infrastructure & Delivery (libs/core/infra.go · migrations.go · deploy.go)"]
        Infra["Setup, stack resolution, plan/apply/destroy & query"]
        Mig["PlanMigrations & RunMigrations (concurrent groups)"]
        Deploy["RunApplicationDeployment, rollback & RunE2E"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration & GlobalConfig (pm config)"]
        Prov["Providers (GCP OIDC · StateBackendProvider · CIProvider)"]
        Ext["Extensions (pulumix · fnoxx · gcloudx · gitx)"]
        Task["Task module (Mise tasks)"]
    end

    CLI --> Infra
    CLI --> Mig
    CLI --> Deploy
    CI --> Infra
    CI --> Mig
    CI --> Deploy
    Infra --> Config
    Infra --> Prov
    Infra --> Ext
    Mig --> Task
    Deploy --> Task
```

- `Infra` auto-detects `infra/{env,shared}/Pulumi.yaml`, resolves global convention or explicit backend URLs, provisions/hardens GCS state buckets via `StateBackendProvider`, authenticates providers, injects root `fnox.toml` secrets locally with redaction, and runs Pulumi via `pulumix`.
- `Mig` discovers `migrate` Mise tasks on `apps/*` and root `mise.toml`, runs independent groups concurrently and shared groups sequentially, and waits for all workers before returning errors.
- `Deploy` runs application `deploy`, `health`, and post-health `e2e` tasks (falling back to `e2e/<project>` when no `e2e` task is defined), invoking client `rollback` tasks only on `deploy` or `health` failures.

### Data and Control Flow

```mermaid
flowchart TD
    Check{"Stack has saved resources?"}
    Check -->|Yes| Before["1. Optional pm migrate"]
    Check -->|No| Plan["1. pm infra plan & apply"]
    Before --> Apply["2. pm infra plan & apply"]
    Plan --> After["2. Optional pm migrate (first apply)"]
    Apply --> Deploy["3. pm deploy (deploy -> health)"]
    After --> Deploy
    Deploy -->|Deploy or health fails| Rollback["Client rollback task (platform revision history)"]
    Deploy -->|Healthy| E2E["4. Optional post-health pm e2e"]
    E2E -->|Fails| Stop["Stop flow without rollback"]
    E2E -->|Passes| Done["Deployment succeeds"]
```

### Interfaces and Contracts

```go
type InfraOptions struct {
    Environment string
    Backend     string
    Branch      string
    Yes         bool
}

type InfraQuery struct {
    Output      string
    Resource    string
    Type        string
    Property    string
    JSON        bool
    ShowSecrets bool
}

func SetupInfrastructure(ctx context.Context, root string, scaffold WorkspaceScaffold, setup InfrastructureSetup, stdin io.Reader, stdout, stderr io.Writer) error
func AuthenticateInfrastructureWithSecrets(ctx context.Context, root string, ci bool, env string, stdin io.Reader, stdout, stderr io.Writer) (AuthResult, error)
func InfrastructureExists(ctx context.Context, root string, options InfraOptions, stderr io.Writer) (bool, error)
func RunInfra(ctx context.Context, root, operation string, options InfraOptions, stdin io.Reader, stdout, stderr io.Writer) error
func QueryInfrastructure(ctx context.Context, root string, options InfraOptions, query InfraQuery, stdout, stderr io.Writer) error
func RunMigrations(ctx context.Context, root string, options InfraOptions, group string, stdin io.Reader, stdout, stderr io.Writer) error
func RunApplicationDeployment(ctx context.Context, root string, options DeployOptions, stdin io.Reader, stdout, stderr io.Writer) error
func RunE2E(ctx context.Context, root string, options E2EOptions, stdin io.Reader, stdout, stderr io.Writer) error
```

## Implementation

### Boundaries and file layout

- `libs/core/infra.go`: backend resolution, stack naming, setup, plan/apply/destroy, queries, and root `fnox` redaction.
- `libs/core/migrations.go`: convention and explicit migration group planning and execution.
- `libs/core/deploy.go`: application deploy, health, client rollback, and `pm e2e` fallback orchestration.
- `libs/core/extensions/pulumix.go`: pinned Pulumi process boundary through `mise exec`.
- `libs/core/providers/`: cloud authentication (`gcp.go`), CI output adapters (`github.go`, `gitlab.go`), and state bucket provisioning.

### Failure and locking guarantees

Infrastructure and migration failures stop the flow immediately without running rollback or down migrations. Clients keep schema migrations backward compatible and apply database prerequisites before schema changes.

Pulumi state locks protect concurrent updates, and GitHub Actions concurrency groups serialize each environment. Persistent stack destruction (including `shared`) requires interactive confirmation.

### Validation

The live E2E fixture (`e2e/testdata/pulumi/`) exercises a static app and Go GCS Pulumi program across `dev`, `stage`, `prod`, and a branch preview, verifying bucket creation, migration markers, failed health rollback preserving the migration marker, state reuse from a fresh checkout, `fnox` secret resolution, and teardown.

## References

- [CLI Reference: `pm infra`, `pm migrate`, `pm deploy`, `pm e2e`](../api/cli.md#infrastructure-and-deployments)
- [Core Delivery API: Infrastructure & Deployment](../api/delivery.md#infrastructure)
- [Architecture overview](index.md)
- [Infrastructure and Previews](../guides/infrastructure.md)
- [Database Migrations](../guides/migrations.md)
- [Infrastructure Providers](../providers/infrastructure/index.md)
