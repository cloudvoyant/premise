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

## Polyglot monorepo (`apps/` and `libs/`)

Premise uses a package-manager-first layout with two standard directories: **`apps/<name>`** (services, web apps, CLIs) and **`libs/<name>`** (shared or publishable packages). Go (`go.mod`), Bun (`package.json`), and Rust (`Cargo.toml`) keep their native package managers, while `premise.yaml` declares the active `package_managers` and `projects`:

```yaml
workspace:
  name: my-workspace
  kind: monorepo
  package_managers: [go, bun, cargo]
  projects:
    - name: cli
      path: apps/cli
    - name: core
      path: libs/core
      package:
        public: true
```

## Local tasks (`mise.toml`)

Each project defines standard lifecycle tasks (`install`, `build`, `test`, `lint`, `format:check`, plus optional `dev`, `migrate`, `deploy`, `rollback`, `publish`) in its `mise.toml`. Run `pm install` to set up pinned tools and dependencies, `pm run <task>` across the workspace, or `pm run <project>:<task>` for one app or library.

## Auto-scaffolded CI

Premise runs your local tasks in CI and handles matrixing, Conventional Commits versioning, changelogs, tagging, package/binary releases, and deploys automatically. Currently supports **GitHub Actions** (**GitLab CI** planned).

```yaml
workspace:
  providers:
    ci: github
    tools: mise
    tasks: mise
    versioning: svu
  release:
    floating_major_tags: true
    keep_v0: false
```

| Workflow | Trigger | What Premise handles |
| --- | --- | --- |
| `on-commit.yml` | PRs and feature pushes | Workspace planning, task matrix, `[publish-rc]` tags, preview deploys |
| `on-merge.yml` | Push to `main`, PR close, branch delete | Checks, stable `vX.Y.Z` & floating `vMAJOR` releases, package publish, preview cleanup, `dev` deploy |
| `on-deploy.yml` | Manual `workflow_dispatch` | Promote verified releases to `stage` or `prod` |

Override any CI behavior by defining or customizing standard mise tasks/hooks instead of editing workflow YAML.

## Templates and registries

Any local folder or GitHub repo with a `template_registry` in `premise.yaml` is a template registry. `pm generate <registry>:<template>` copies the template into `apps/<name>` or `libs/<name>` and merges declared root files safely without overwriting existing projects:

```yaml
template_registry:
  workspace_files: [".gitignore", "mise.toml"]
  templates:
    - name: premise-app
      kind: app
      path: templates/premise-app
```

## Infrastructure

Client-owned Pulumi programs map to `shared`, `dev`, `stage`, `prod`, and ephemeral `preview-<slug>` stacks, authenticated via `pm infra auth --ci` (Terraform support is planned for the future). Existing environments migrate before apply; new ones migrate after; app failures trigger client rollback tasks:

```yaml
workspace:
  providers:
    infra: pulumi
  infra:
    providers: [gcp]
```

## Next steps

- [Getting Started](./getting-started.md) — Scaffold a workspace and run your first tasks.
- [User Guides](./guides/index.md) — Task-oriented walkthroughs for monorepos, Go, infrastructure, secrets, migrations, and CI.
- [Architecture](./architecture/index.md) — System boundaries and invariants.
