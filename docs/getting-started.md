---
title: Getting Started
order: 2
---

# Getting Started

This quickstart installs the Premise CLI (`pm`), initializes a monorepo workspace, wires a Rust CLI (`apps/cli`) with mise tasks, installs tools with `pm install`, runs project and workspace tasks, and previews the CI plan.

## Prerequisites

- bash 3.2+
- [mise](https://mise.jdx.dev/getting-started.html) installed and activated in your shell
- Git and GitHub CLI (`gh`) if you publish releases or use GitHub Actions

## 1. Install the Premise CLI

Install the latest release binary (`premise` and its `pm` alias):

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Check the installation:

```sh
pm --version
```

Update an installed binary in place with `pm update`, or pin a version with `pm update vX.Y.Z`.

## 2. Initialize a monorepo workspace

Create a Git repository and initialize `premise.yaml`, `mise.toml`, and the standard GitHub Actions workflows:

```console
$ mkdir my-workspace && cd my-workspace
$ git init
$ pm init
Does this workspace need infrastructure? [y/N] n
Initialized /path/to/my-workspace/premise.yaml
```

`pm init` scaffolds the workspace layout and writes a minimal schema `0.3` `premise.yaml`. Schema `0.3` auto-discovers `apps/*`, `libs/*`, and `e2e/*` directories that contain a `mise.toml`:

```text
my-workspace/
├── .github/
│   └── workflows/
│       ├── on-commit.yml
│       └── on-merge.yml
├── apps/
├── libs/
├── mise.toml
└── premise.yaml
```

```yaml
workspace:
  name: my-workspace
  kind: monorepo
  schema-version: "0.3"
```

## 3. Scaffold a Rust CLI project

Generate an app from the language-agnostic starter template, or use a language registry such as `cloudvoyant/premise-go:premise-cobra-cli` or `cloudvoyant/premise-bun:premise-hono-api`:

```console
$ pm generate cloudvoyant/premise:premise-app
App name: cli
```

Premise creates `apps/cli`. Pin `rust` in the root `mise.toml` and declare `cargo` in `premise.yaml`:

```toml
# mise.toml (root)
[tools]
rust = "1.88"
```

```yaml
# premise.yaml (schema 0.3 auto-discovers apps/*, libs/*, and e2e/*)
workspace:
  name: my-workspace
  schema-version: "0.3"
  package_managers:
    - cargo
```

Add the Cargo workspace manifest and CLI entrypoint (`Cargo.toml`, `apps/cli/Cargo.toml`, `apps/cli/src/main.rs`). Then define standard lifecycle tasks in `apps/cli/mise.toml`:

```text
my-workspace/
├── Cargo.toml
├── mise.toml
├── premise.yaml
└── apps/
    └── cli/
        ├── Cargo.toml
        ├── mise.toml
        └── src/
            └── main.rs
```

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

Use `pm run` to run tasks for one project (`<project>:<task>`) or across the workspace:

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

Premise derives GitHub Actions checks, matrix fan-out, and Cargo or GoReleaser release targets from `premise.yaml` and local mise tasks:

```console
$ pm ci plan --flow on-commit --json
{
  "mode": "single",
  "runner": "ubuntu-22.04",
  "has_infra": false,
  "has_env_infra": false,
  "has_shared_infra": false,
  "has_github_release": true,
  "has_publishable_packages": false,
  "has_submodules": false,
  "submodules": "false",
  "has_native": false,
  "matrix": [],
  "excluded": [],
  "migrations": []
}
```

Push a branch to run `On Commit`. Include `[publish-rc]` in a commit message to cut a release candidate. Merge to `main` to compute the next Conventional Commits version, update the changelog, and publish GitHub Release binaries.

## Next steps

- [Key Concepts](./key-concepts.md): Learn how `premise.yaml`, templates, mise tasks, infrastructure, and releases work together.
- [User Guides](./guides/index.md): Walk through guides for projects, monorepos, Pulumi infrastructure, secrets, migrations, and CI.
- [Providers](./providers/index.md): Review provider capabilities and configure cloud authentication or language backends.
