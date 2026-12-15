---
title: Getting Started
order: 2
---

# Getting Started

This quickstart installs the Premise CLI (`pm`), initializes a monorepo workspace, wires a **Rust CLI** (`apps/cli`) with mise tasks, installs tools and dependencies with `pm install`, runs both project-specific and workspace-wide tasks, and previews the auto-scaffolded CI plan.

## Prerequisites

- **bash 3.2+**
- **[mise](https://mise.jdx.dev/getting-started.html)** installed and activated in your shell
- **Git** and **GitHub CLI (`gh`)** if you plan to publish releases or use GitHub Actions

## 1. Install the Premise CLI

Install the latest release binary (`premise` and its `pm` alias):

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Verify the installation:

```sh
pm --version
```

You can update an installed binary in place at any time with `pm update` or pin a version with `pm update vX.Y.Z`.

## 2. Initialize a monorepo workspace

Create a Git repository and initialize `premise.yaml`, `mise.toml`, and the standard GitHub Actions workflows:

```sh
mkdir my-workspace && cd my-workspace
git init
pm init
```

## 3. Scaffold a Rust CLI project

Generate a new app from the language-agnostic starter template (or use a language registry such as `cloudvoyant/premise-go:premise-cobra-cli` or `cloudvoyant/premise-bun:premise-hono-api`):

```sh
pm generate cloudvoyant/premise:premise-app
# App name: cli
```

Premise creates `apps/cli` and registers it in `premise.yaml`. Pin `rust` in the root `mise.toml` and declare `cargo` in `premise.yaml`:

```toml
# mise.toml (root)
[tools]
rust = "1.88"
```

```yaml
# premise.yaml (excerpt)
workspace:
  name: my-workspace
  kind: monorepo
  schema-version: "0.2"
  package_managers:
    - cargo
  projects:
    - name: cli
      template: cloudvoyant/premise:premise-app
      path: apps/cli
```

Add the Cargo workspace manifest and CLI entrypoint (`Cargo.toml`, `apps/cli/Cargo.toml`, `apps/cli/src/main.rs`), then define standard lifecycle tasks in `apps/cli/mise.toml`:

```toml
# apps/cli/mise.toml
[tasks.dev]
run = "cargo run -- --help"

[tasks.build]
run = "cargo build --release"

[tasks.test]
run = "cargo test"

[tasks.lint]
run = "cargo clippy --all-targets -- -D warnings"

[tasks."format:check"]
run = "cargo fmt -- --check"
```

## 4. Install tools and dependencies

Run `pm install` to install the pinned mise tools and workspace dependencies in one step:

```sh
pm install
```

## 5. Run project and workspace tasks

Use `pm run` to run tasks for a single app or library (`<project>:<task>`) or across the entire workspace:

```sh
# Target a specific app or library (<project>:<task>)
pm run cli:dev
pm run cli:test
pm run cli:lint

# Run workspace-level lifecycle tasks
pm run build
pm run test
pm run lint
pm run format:check
```

## 6. Preview your auto-scaffolded CI plan

Premise derives GitHub Actions checks, matrix fan-out, and Cargo/GoReleaser release targets directly from `premise.yaml` and your local mise tasks—no duplicate CI scripts required:

```sh
pm ci plan --flow on-commit
```

Push a branch to run `On Commit`, include `[publish-rc]` in a commit message to cut a release candidate, or merge to `main` to compute the next Conventional Commits version, update the changelog, and publish GitHub Release binaries.

## Next steps

- [Key Concepts](./key-concepts.md) — Learn how `premise.yaml`, templates, mise tasks, `fnox` secrets, infrastructure, and releases work together.
- [User Guides](./guides/index.md) — Walk through full guides for projects, monorepos, Go, Pulumi infrastructure, secrets, migrations, and CI.
- [Providers](./providers/index.md) — Configure cloud authentication and Pulumi backends for GCP or Azure.
