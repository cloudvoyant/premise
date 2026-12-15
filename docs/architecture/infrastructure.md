---
title: Infrastructure
order: 14
---

# Infrastructure module

Premise runs client-owned Pulumi code and application tasks in a defined order. A program is the code that declares resources. A stack is one instance of that program. A backend stores stack state. Clients supply an existing remote backend.

## Usage

### Create or adopt a program

```sh
pm init --infra --pulumi-lang go
pm init --infra --pulumi-lang typescript --pulumi-version 3.268.0
mise run infra:install
```

Interactive initialization asks whether you need infrastructure and which language you use. New workspaces scaffold two official empty Pulumi starters: `infra/env` (`<workspace>`) for environment stacks and `infra/shared` (`<workspace>-shared`) for shared resources. Initialization creates no cloud resources or stacks. If anything already exists under `infra/`, initialization and `pm infra setup` stop without modifying files.

Root `mise.toml` owns the Pulumi version. Initialization preserves existing tool pins unless you pass an explicit version. Change `[tools].pulumi` to select another version later. Premise runs every Pulumi command through `mise exec`. The action uses the same workspace configuration.

```text
client/
├── premise.yaml
├── mise.toml                  Pulumi pin, runtime tools, infra:install
├── infra/
│   ├── shared/
│   │   ├── Pulumi.yaml        Project <workspace>-shared, stack: shared
│   │   ├── go.mod
│   │   └── main.go            Shared clusters, IAM, registries, SaaS projects
│   ├── env/
│   │   ├── Pulumi.yaml        Project <workspace>, stacks: dev, stage, prod, preview-*
│   │   ├── go.mod
│   │   ├── go.sum
│   │   ├── main.go            Connect resources and export task-facing values
│   │   ├── database.go        Client resource declarations
│   │   └── storage.go         Shared by every environment stack
│   └── components/            Optional repo-local Pulumi components (no Pulumi.yaml)
└── apps/
    ├── api/mise.toml          migrate, health, rollback
    ├── worker/mise.toml       migrate, health, rollback
    └── website/mise.toml      health, rollback
```

The source files belong to one Go package. File boundaries do not create stacks. A TypeScript program uses `runtime: nodejs`, `package.json`, a lockfile, and normal imports:

```text
infra/
├── Pulumi.yaml
├── package.json
├── package-lock.json
├── tsconfig.json
├── index.ts
├── database.ts
└── storage.ts
```

Premise does not register infrastructure projects or copy components from a template registry. Import shared code through your language's module system. Published providers own their resource APIs. Application and library templates remain supported.

For example, one Go declaration serves every stack:

```go
package main

import (
    "github.com/pulumi/pulumi-gcp/sdk/v9/go/gcp/storage"
    "github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() {
    pulumi.Run(func(ctx *pulumi.Context) error {
        bucket, err := storage.NewBucket(ctx, "uploads", &storage.BucketArgs{Location: pulumi.String("US")})
        if err != nil {
            return err
        }
        ctx.Export("bucketName", bucket.Name)
        return nil
    })
}
```

The TypeScript equivalent uses the same logical resource name:

```ts
import * as gcp from "@pulumi/gcp";

const bucket = new gcp.storage.Bucket("uploads", { location: "US" });
export const bucketName = bucket.name;
```

Declare the SDK and provider versions in the language's dependency files. Each selected stack creates its own bucket from this code.

### Select environments and backends

When `infra/env/Pulumi.yaml` or `infra/shared/Pulumi.yaml` exist on disk, Premise auto-detects them even if `workspace.infra` is omitted from `premise.yaml`. Supply a backend URL directly on `workspace.infra.backend`, per environment on `workspace.infra.environments.<env>.backend`, or via `PULUMI_BACKEND_URL`:

```yaml
workspace:
  name: my-product
  schema-version: "0.3"
  infra:
    backend: gs://existing-state-bucket/product
    environments:
      shared:
        config: {gcp:project: my-project}
      dev:
        config: {gcp:project: my-project}
      stage:
        config: {gcp:project: my-project}
      prod:
        config: {gcp:project: my-project}
      preview:
        config: {gcp:project: my-project}
```

Direct backend URLs accept `gs://`, `s3://`, `azblob://`, and `file:///` (for local testing). Whenever any configured backend URL (or `PULUMI_BACKEND_URL` when infrastructure is present) uses `gs://`, Premise automatically infers `gcp` authentication and unions it with any explicit `workspace.infra.providers`. Legacy `0.2` named backends under `workspace.infra.backends.<name>` (selected by name or `--backend NAME`, where `file://` requires `allow_local: true`) and explicit `directory` / `shared_directory` overrides remain fully supported. Environment backends override the workspace default, and selection never migrates existing state.

```mermaid
flowchart LR
  Source["One infra/ program"] --> Dev[dev stack]
  Source --> Stage[stage stack]
  Source --> Prod[prod stack]
  Source --> Preview["preview-branch-hash stack"]
  Backend["Existing remote backend"] --- Dev
  Backend --- Stage
  Backend --- Prod
  Backend --- Preview
```

Premise writes declared environment values to `infra/Pulumi.<stack>.yaml` through Pulumi. It preserves other keys and Pulumi secret metadata. State stays in the backend. Premise also sets `premise:environment`, `premise:environmentName`, `premise:branch`, and `premise:stack` configuration values.

```sh
pm infra auth
pm infra init --env dev
pm infra plan --env dev
pm infra apply --env dev --yes
pm infra output --env dev
```

These commands select the whole stack. They accept no application project argument. Use normal Pulumi dependencies inside the program.

### Create previews and shared resources

```sh
pm infra init --env preview --branch feature/login
pm infra apply --env preview --branch feature/login --yes
pm infra destroy --env preview --branch feature/login
```

If you omit `--branch`, Premise reads the current feature branch. The branch produces a stable stack name with a hash. For `feature/login`, the stack is `preview-login-<hash>` and `premise:environmentName` is `login`. Premise removes the first branch type prefix and normalizes the remainder to a slug. Use the environment name for resource suffixes such as `storage-dev`, `storage-prod`, or `storage-login`. Keep provider auto-naming when names must be globally unique; the resulting bucket name also includes a random suffix. Stack hashes still use the full branch name, so `feature/login` and `fix/login` keep separate state. No new source code or environment declaration is required. Preview destruction removes that stack and can run again safely. Persistent stack destruction requires interactive confirmation.

Use `--env shared` for the shared stack in `infra/shared` (or the configured `shared_directory`). Environment programs in `infra/env` read shared outputs with Pulumi's normal `StackReference`. `pm ci plan` emits `has_env_infra` and `has_shared_infra` independently based on `Pulumi.yaml` presence, and emits `mode=none` for shared-only platform repositories with no declared projects. On push to `main`, `on-merge.yml` applies `infra/shared` first and then `dev` in `deploy-dev`. Feature-branch previews and preview cleanup never modify or destroy the `shared` stack. New shared outputs must be deployed before `preview` consumes them; teams can package shared logic as Pulumi components (for example in `infra/components/`) and test them in `preview` before merging to `main`.

### Query saved state

```sh
pm infra query --env stage --output databaseUrl --show-secrets
pm infra query --env stage --resource uploads --property arn
pm infra query --env preview --branch feature/login --resource uploads --property id
pm infra query --env stage --resource uploads --property urn --json
```

Queries read the selected stack's saved state without applying or refreshing resources. Select exactly one output or resource. Resource selectors accept a logical name or full URN. If a logical name matches several resources, use the full URN or add `--type`. Properties include `id`, `urn`, `type`, and dotted output paths. A missing or ambiguous selection returns a nonzero exit code.

Strings print as plain text. Other values print as JSON. `--json` also quotes string values. Secret values require `--show-secrets`. Treat its output as a credential and keep it out of logs.

### Declare optional migrations

Each application declares its own `migrate` task in its `mise.toml`. Premise discovers this task without running it. Applications without the task produce no migration job.

See the [migration guide](../guides/migrations.md) for a native Mise task with a required environment argument and infrastructure queries. Premise runs `mise run migrate -- ENVIRONMENT` from the application directory. Mise exposes the declared argument as `usage_environment`, and `PM_BRANCH` identifies a preview branch. The application owns its migration tool, credentials, and migration history.

Migration tasks select their inputs through saved infra queries. Pulumi configures deployed secret bindings. Local and E2E env files come from the project secrets:pull task. Use [secret management](../guides/secrets-and-config.md) explicitly for local application credentials. CI supplies the variables that the application task needs.

### Order migrations, infrastructure updates, and deployment

Clients apply database infrastructure changes separately before schema migrations. Premise does not select database resource targets or provision prerequisites.

`pm migrate --env ENV` runs optional application migration tasks. Independent groups run concurrently; explicit shared groups run their tasks in order. Premise waits for every worker before returning a failure. `pm infra plan` previews the stack, and `pm infra apply --yes` updates it. `pm deploy` runs application deployment, health, and optional post-health `e2e` tasks. It does not migrate or update infrastructure.

The environment CI flow coordinates those operations:

```mermaid
flowchart TD
    Check{Selected stack has resources?}
    Check -->|Yes| Before[Optional migrations]
    Check -->|No| Plan[Infrastructure plan]
    Before --> Plan
    Plan --> Apply[Infrastructure apply]
    Apply --> Need{Migrations already ran?}
    Need -->|No| After[Optional migrations]
    Need -->|Yes| Deploy[Application deploy and health]
    After --> Deploy
    Deploy --> E2E[Optional post-health e2e]
    E2E --> Healthy[Deployment succeeds]
```

Existing environments migrate before the update. New environments apply first, then migrate. This first-apply path lets feature branches create previews from the same program without new code. If Pulumi creates the app itself, clients must account for it starting before that first migration. Applications without a `migrate` task do not run migrations.

When `workspace.deployment` is omitted from `premise.yaml`, Premise automatically discovers standard `migrate`, `deploy`, `health`, `rollback`, and `e2e` Mise tasks defined on `apps/*` projects and root `mise.toml`. If an application does not define its own `e2e` task, Premise checks `e2e/<project>` and runs its standard `install -> build -> test <env> -> clean` chain (skipping optional `install`, `build`, or `clean` tasks when omitted). Explicit `workspace.deployment.applications[]` entries remain supported for custom task names, explicit migration groups, or `0.2` manifests:

```yaml
workspace:
  deployment:
    applications:
      - project: web
        deploy: deploy
        health: health
        rollback: rollback
        e2e: e2e
```

The `deploy` task is optional when Pulumi deploys the application. Health, rollback, and optional post-health `e2e` tasks belong to the client. A static app can use Pulumi to create a bucket and a Mise deploy task to upload its files. A migration task receives the environment argument and can query saved infrastructure through `pm infra query`.

```sh
pm migrate --env stage
pm infra plan --env stage
pm infra apply --env stage --yes
pm deploy --env stage --release COMMIT_SHA
pm e2e web stage --playback --filter auth
pm run web:e2e preview --branch feature/login --record
```

Run a project's E2E stage directly with `pm e2e <project> [local|preview|dev|stage|prod] [flags...]` or `pm run <project>:e2e [env] [flags...]`. When `<env>` is omitted, it defaults to `local`. If the project defines `[tasks.e2e]`, Premise runs that hook with `<env>` and all forwarded flags (`--record`, `--playback`, `--live`, `--smoke`, `--extended`, `--filter`, etc.); otherwise Premise falls back to `e2e/<project>` and runs `install -> build -> test -- <env> [flags...] -> clean`. For non-`local` environments, Premise exports `PM_ENV`, `PM_BRANCH`, `PM_STACK`, `PULUMI_BACKEND_URL`, and `PM_INFRA_BACKEND` when infrastructure is configured, and `pm infra query --env preview` automatically reads `PM_BRANCH`.

To run the equivalent sequence locally:

```sh
export PM_RELEASE=COMMIT_SHA
pm ci flow on-deploy --environment stage
```

For a feature-push preview, run `pm ci flow on-commit --environment preview --branch FEATURE_BRANCH --release none`. Cleanup uses `pm ci flow on-merge --environment preview --branch FEATURE_BRANCH --release none`. The on-deploy workflow remains manual-only. Use `--backend NAME` (or a direct backend URL) to override the configured backend. Child tasks inherit `PM_INFRA_BACKEND`, so their infra queries use the same selection. The flow uses the same public module operations as the individual commands. It waits for every migration worker. Hosted CI serializes the environment, and Pulumi locks infrastructure state during updates. A failed migration or infrastructure update stops the sequence. A failed application deploy or health check calls the client rollback task. A failed post-health `e2e` task stops the flow without triggering rollback because the deployment is already live and healthy. The original flow still fails after successful application rollback. Premise does not run down migrations.

### Application rollback and infrastructure failures

Terraform and Pulumi do not automatically undo a failed infrastructure update. Fix the failure and apply again, or revert the code, review the new preview, and apply against the current state. Restoring an older state file does not restore real cloud resources.

`pm deploy` invokes each application's client-owned rollback task if deploy or health fails. The task uses the platform's previous revision or immutable artifact history. Premise does not keep an artifact ledger or recovery state machine. A successful rollback does not turn the failed deployment green. Post-health `e2e` failures fail the deployment without invoking rollback. If rollback changes a Pulumi-managed setting, update the desired configuration before the next apply.

Infrastructure and migration failures stop the pipeline. They do not trigger application rollback or database down migrations. Pulumi owns state locking. The hosted workflows serialize each environment with GitHub concurrency groups.

## API

| API | Responsibility |
| --- | --- |
| `InitializeWorkspaceWithInfrastructure` | Initialize client-owned infrastructure with the workspace. |
| `SetupInfrastructure` | Add a client program and missing workflow while preserving client files. |
| `PrepareInfrastructure` | Install program dependencies and select the environment stack. |
| `InfrastructureExists` | Check whether the selected stack has saved application resources. |
| `RunInfra` | Preview, apply, query, or destroy infrastructure through pinned Pulumi. |
| `QueryInfrastructure` | Read a selected saved output or resource property. |
| `PlanMigrations` / `RunMigrations` | Discover optional tasks and run independent groups. |
| `RunApplicationDeployment` | Deploy and check applications, run post-health E2E hooks or `e2e/<app>` chains, and trigger client rollback on deploy/health failure. |
| `RunE2E` | Run a project's `e2e` hook or `e2e/<project>` fallback chain against `local`, `preview`, `dev`, `stage`, or `prod`. |

The Pulumi process boundary lives in `libs/core/extensions/pulumix.go`. Infrastructure operations, setup, and queries live in `libs/core/infra.go`. Application deployment and rollback task execution live in `libs/core/deploy.go`. Provider authentication, CI output adapters, and storage operations live under `libs/core/providers`.

## Validation

The single live fixture is a static app and a small Go GCS program. The test uses `pm ci` flows across dev, stage, prod, and a branch preview. Infra apply creates a bucket; deploy uploads the static app; a fake migration writes a marker. A failed B health check must restore the retained A page while preserving B's migration marker. The test also checks environment isolation, named backend selection, fresh-checkout state reuse, and final cleanup. CLI tests use real fnox JSON files locally and in CI mode. They test temporary-file cleanup and ignored env files. The live flow combines JSON secrets with the selected bucket query in each environment. See the [static GCS fixture](../../e2e/testdata/pulumi/README.md).
