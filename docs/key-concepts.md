---
title: Key Concepts
order: 3
---

# Key Concepts

Premise connects four building blocks so local development and CI stay in sync:

```mermaid
flowchart LR
    Mono["1. Polyglot Monorepo<br/>apps/ · libs/ · premise.yaml"] --> Tasks["2. Local Tasks<br/>mise.toml · pm run"]
    Tasks --> CI["3. Auto-Scaffolded CI<br/>matrixing · releases · deploys"]
    CI --> Infra["4. Infrastructure<br/>Pulumi stacks"]
```

## Polyglot monorepo (`apps/`, `libs/`, and `e2e/`)

Premise uses a convention-first, package-manager-first layout (`schema-version: "0.3"`) with three directories: `apps/<name>` (services, web apps, CLIs), `libs/<name>` (shared or publishable packages), and `e2e/<name>` (end-to-end test suites). Go (`go.mod`), Bun (`package.json`), and Rust (`Cargo.toml`) keep their native package managers. Premise auto-discovers any directory that contains a `mise.toml`, and `premise.yaml` declares active `package_managers` and optional overrides:

```yaml
workspace:
  name: my-workspace
  schema-version: "0.3"
  package_managers: [go, bun, cargo]
```

## Local tasks (`mise.toml`)

Each project defines standard lifecycle tasks (`install`, `build`, `test`, `lint`, `format:check`, plus optional `dev`, `migrate`, `deploy`, `rollback`, `publish`) in its `mise.toml`. Run `pm install` to install pinned tools and dependencies. Run `pm run <task>` across the workspace or `pm run <project>:<task>` for one app or library.

## Auto-scaffolded CI

Premise runs local tasks in CI and handles matrixing, Conventional Commits versioning, changelogs, tagging, releases, and deploys. In schema `0.3`, `ci` is inferred from `.github/workflows` (defaulting to `github`, with GitLab CI planned), and `tools`, `tasks`, and `versioning` default to `mise` and `svu`. `premise.yaml` only needs optional release overrides:

```yaml
workspace:
  release:
    floating_major_tags: true
    keep_v0: false
```

| Workflow | Trigger | What Premise handles |
| --- | --- | --- |
| `on-commit.yml` | PRs and feature pushes | Workspace planning, task matrix, `[publish-rc]` tags, preview deploys |
| `on-merge.yml` | Push to `main`, PR close, branch delete | Checks, stable `vX.Y.Z` and floating `vMAJOR` releases, package publish, preview cleanup, `dev` deploy |
| `on-deploy.yml` | Manual `workflow_dispatch` | Promote verified releases to `stage` or `prod` |

Override CI behavior by defining standard mise tasks or hooks instead of editing workflow YAML.

## Templates and registries

Any local folder or GitHub repository with a `template_registry` in `premise.yaml` is a template registry. `pm generate <registry>:<template>` copies the template into `apps/<name>`, `libs/<name>`, or `e2e/<name>` and merges declared root files without overwriting existing projects:

```yaml
template_registry:
  workspace_files: [".gitignore", "mise.toml"]
  templates:
    - name: premise-app
      kind: app
      path: templates/premise-app
```

## Infrastructure

Client-owned Pulumi programs (`infra/shared` and `infra/env`) map to `shared`, `dev`, `stage`, `prod`, and ephemeral `preview-<slug>` stacks, authenticated via `pm infra auth --ci`. Terraform support is planned. Premise auto-detects `infra/{env,shared}/Pulumi.yaml` and infers `gcp` from `gs://` backend URLs. Existing environments migrate before apply, new environments migrate after apply, and application failures run client rollback tasks:

```yaml
workspace:
  infra:
    providers: [gcp]
```

## Next steps

- [Getting Started](./getting-started.md): Scaffold a workspace and run your first tasks.
- [User Guides](./guides/index.md): Follow walkthroughs for projects, monorepos, infrastructure, secrets, migrations, and CI.
- [Architecture](./architecture/index.md): Review system boundaries and contracts.
