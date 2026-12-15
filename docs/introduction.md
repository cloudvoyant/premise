---
title: Introduction
order: 1
---

# What is Premise?

Premise is CI/CD tooling that unifies local development and CI. Instead of maintaining one set of scripts for local machines and a second set of brittle YAML pipelines for CI, you define standard [mise](https://mise.jdx.dev/) tasks once and let Premise derive and run your CI/CD lifecycle automatically.

Premise currently supports **GitHub** (GitHub Actions), with **GitLab** planned.

## Current feature set

- **Auto-scaffold CI from local tasks** — Generate standard CI workflows directly from your workspace and project tasks with zero dual maintenance.
- **Override CI with mise tasks and hooks** — Customize any lifecycle stage (`install`, `build`, `test`, `format:check`, `lint`, `cyclo`, `migrate`, `deploy`, `rollback`, `publish`) using standard mise tasks instead of editing CI YAML, with built-in static-analysis defaults for Go, Bun, and Cargo when omitted.
- **Managed CI and local environments with mise** — Pin language runtimes, CLIs, and environment variables once in `mise.toml` so local runs and CI execute in matching environments.
- **Polyglot, package-manager-first monorepos** — Convention-first schema `0.3` auto-discovers `apps/*`, `libs/*`, and `e2e/*` projects with a `mise.toml` while letting each ecosystem keep its native package manager.
- **Templating across languages and custom registries** — Scaffold projects from official multi-language templates or your own custom template repositories with safe workspace-root merging.
- **Conventional Commits versioning, changelogs, and tagging** — Compute semantic versions, release candidates (`[publish-rc]`), changelogs, and tags (including optional floating `vMAJOR` tags) automatically for polyglot monorepos.
- **Built-in publishing and releases** — Publish GitHub Releases, cross-compiled binaries, and language packages (Go, Bun/npm, Cargo/crates.io) with preflight checks.
- **Built-in E2E conventions (`pm e2e`)** — Scaffold suites from `premise-e2e`, run `pm e2e <project> [env]` (falling back from a project's `e2e` task to `e2e/<project>`), and wire post-health E2E checks on deploy flows.
- **Built-in Pulumi infrastructure orchestration** — Manage shared, persistent (`dev`, `stage`, `prod`), and ephemeral `preview-<slug>` Pulumi stacks with dynamic `pm infra auth --ci` OIDC auth, global convention backends (`pm config`), backward-compatible migrations, and native platform rollbacks (Terraform support is planned for the future).
- **Conventions for `fnox`-based secret management** — Pull private local env files or stdout exports (`pm secrets pull`), push CI secrets and variables (`pm secrets push`) with masking and redaction, and bind deployed secrets through client infrastructure code.

## How the lifecycle fits together

```mermaid
flowchart LR
    Scaffold["1. Scaffold<br/>pm init / pm generate"] --> Develop["2. Local Dev<br/>mise · pm run · fnox"]
    Develop --> OnCommit["3. On Commit<br/>auto-planned checks · RC · preview deploy"]
    OnCommit --> OnMerge["4. On Merge<br/>cc version · changelog · publish · dev deploy"]
    OnMerge --> OnDeploy["5. On Deploy<br/>manual promote to stage / prod"]
```

## Provider and capability coverage

See [Providers](./providers/index.md#capability-coverage-matrix) for the full capability coverage matrix across CI, package managers, secrets, and infrastructure providers, including current gaps and mise-hook workarounds.

## Long-term vision

Beyond unifying local dev and hosted CI providers, Premise is moving toward a complete open platform for running software delivery:

- **OSS self-hostable CI system** — Run the same Premise lifecycle on your own open-source, self-hosted CI control plane.
- **Hosted Pulumi and Terraform support** — First-class hosted execution and state workflows for both Pulumi and Terraform.
- **Managed runners with mise-based environments** — Ephemeral, managed runners that provision the exact `mise.toml` environment used in local development and CI.

## Next steps

- [Getting Started](./getting-started.md) — Install `pm` and scaffold your first Premise workspace.
- [Key Concepts](./key-concepts.md) — Understand `premise.yaml`, template registries, task contracts, secrets, infrastructure, and releases.
- [User Guides](./guides/index.md) — Step-by-step guides for projects, monorepos, Go, infrastructure, secrets, migrations, and CI.
- [Roadmap](./roadmap.md) — See near-term milestones and the long-term platform vision.
