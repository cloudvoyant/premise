---
title: Introduction
order: 1
---

# What is Premise?

Premise is a Git-native platform engineering toolkit built on [mise](https://mise.jdx.dev/). It gives teams a single CLI (`pm`) and a small set of conventions for scaffolding monorepos, running tasks, managing local secrets, provisioning Pulumi infrastructure, and shipping automated CI/CD.

Instead of duplicating brittle CI scripts and ad-hoc tool setup across every repository, Premise lets each project declare standard mise tasks while Premise derives the CI plan, release tags, preview environments, and deployment lifecycle automatically.

## Core design goals

Premise focuses on five guarantees across every workspace:

1. **Package-manager-forward monorepos** — Premise organizes apps (`apps/<name>`) and libraries (`libs/<name>`) without replacing your ecosystem's package manager or dependency resolver.
2. **Mise-first tooling and task contracts** — Pinned tools and standard lifecycle tasks (`install`, `build`, `test`, `lint`, `format:check`) live in `mise.toml` so local runs and CI execute the exact same commands.
3. **Create-only scaffolding with safe root merging** — Generate apps and libraries from local or remote template registries, merging shared root files (`mise.toml`, `.gitignore`, `.gitattributes`) safely without overwriting existing projects.
4. **Standardized GitHub Actions lifecycle** — Three repository workflows (`on-commit.yml`, `on-merge.yml`, `on-deploy.yml`) handle checks, task fan-out, release candidates, stable tags, floating major tags, preview deployments, and manual promotions.
5. **Client-owned infrastructure and rollbacks** — Provision shared and per-environment stacks (`dev`, `stage`, `prod`, `preview-<slug>`) through client-owned Pulumi programs, authenticate via `pm infra auth --ci`, and rely on native platform rollbacks instead of custom state stores.

## How the lifecycle fits together

```mermaid
flowchart LR
    Scaffold["1. Scaffold<br/>pm init / pm generate"] --> Develop["2. Develop<br/>mise install · pm run · fnox"]
    Develop --> OnCommit["3. On Commit<br/>checks · RC · preview deploy"]
    OnCommit --> OnMerge["4. On Merge<br/>stable release · cleanup preview · dev deploy"]
    OnMerge --> OnDeploy["5. On Deploy<br/>manual promote to stage / prod"]
```

- **Local development** uses `mise` for pinned tools, `pm run` for monorepo task execution, and `fnox` for private local environment files.
- **On Commit** runs workspace checks, optionally publishes `[publish-rc]` release candidates, and deploys ephemeral preview stacks on feature pushes.
- **On Merge** publishes stable semantic releases (and optional floating `vMAJOR` tags), tears down merged branch previews, and deploys `dev`.
- **On Deploy** promotes verified releases to `stage` or `prod` manually with backward-compatible migrations and client rollback hooks.

## Next steps

- [Getting Started](./getting-started.md) — Install `pm` and scaffold your first Premise workspace.
- [Key Concepts](./key-concepts.md) — Understand `premise.yaml`, template registries, task contracts, infrastructure, and releases.
- [User Guides](./guides/index.md) — Step-by-step guides for projects, monorepos, Go, infrastructure, secrets, migrations, and CI.
- [Architecture](./architecture/index.md) — Explore system boundaries, generation merging, and repository infrastructure.
- [Roadmap](./roadmap.md) — See upcoming capabilities such as template migration and managed Pulumi state encryption.
