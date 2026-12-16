<p align="left">
  <img src="docs/assets/logo.svg" alt="Premise logo" width="72" height="72" />
</p>

# Premise

[![Go Reference](https://pkg.go.dev/badge/github.com/cloudvoyant/premise/libs/core.svg)](https://pkg.go.dev/github.com/cloudvoyant/premise/libs/core)
[![GitHub tag](https://img.shields.io/github/v/tag/cloudvoyant/premise)](https://github.com/cloudvoyant/premise/tags)
[![CI](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml/badge.svg)](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml)
[![Docs](https://img.shields.io/badge/docs-cloudvoyant.github.io-blue)](https://cloudvoyant.github.io/premise/)

Premise is CI/CD tooling that unifies local development and CI. You define standard [mise](https://mise.jdx.dev/) tasks once, and Premise derives and runs the CI/CD lifecycle from them so teams do not maintain separate local scripts and CI YAML pipelines. Premise supports GitHub Actions today, and GitLab CI is planned.

Read the full documentation at [cloudvoyant.github.io/premise](https://cloudvoyant.github.io/premise/).

```mermaid
flowchart LR
    Scaffold["1. Scaffold<br/>pm init / pm generate"] --> Develop["2. Local Dev<br/>mise · pm run · fnox"]
    Develop --> OnCommit["3. On Commit<br/>auto-planned checks · RC · preview deploy"]
    OnCommit --> OnMerge["4. On Merge<br/>cc version · changelog · publish · dev deploy"]
    OnMerge --> OnDeploy["5. On Deploy<br/>manual promote to stage / prod"]
```

## Features

- Auto-scaffold CI from local tasks: Generate standard CI workflows from workspace and project tasks with no dual maintenance.
- Override CI with mise tasks and hooks: Customize any lifecycle stage (`install`, `build`, `test`, `format:check`, `lint`, `cyclo`, `migrate`, `deploy`, `rollback`, `publish`) in `mise.toml`. Built-in static analysis defaults cover Go, Bun, and Cargo when a project omits those tasks.
- Manage CI and local environments with mise: Pin runtimes, CLIs, and environment variables once in `mise.toml` so local runs match CI.
- Polyglot, package-manager-first monorepos: Schema `0.3` auto-discovers `apps/*`, `libs/*`, and `e2e/*` projects that have a `mise.toml`. Each ecosystem keeps its native package manager.
- Templating across languages and custom registries: Scaffold projects from official multi-language templates or custom template repositories with safe workspace-root merging.
- Conventional Commits versioning, changelogs, and tagging: Compute semantic versions, `[publish-rc]` release candidates, changelogs, and tags (including optional floating `vMAJOR` tags) for polyglot monorepos.
- Built-in publishing and releases: Publish GitHub Releases, cross-compiled binaries, and packages for Go, Bun/npm, and Cargo with preflight checks (see the [capability matrix](docs/providers/index.md#capability-coverage-matrix)).
- Built-in E2E conventions (`pm e2e`): Scaffold suites from `premise-e2e`, run `pm e2e <project> [env]`, and execute post-health E2E checks on deploy flows.
- Built-in Pulumi infrastructure orchestration: Manage `shared`, `dev`, `stage`, `prod`, and `preview-<slug>` Pulumi stacks with `pm infra auth --ci` OIDC authentication, global convention backends (`pm config`), backward-compatible migrations, and native rollbacks. Terraform support is planned.
- Conventions for `fnox` secret management: Pull local env files or stdout exports (`pm secrets pull`), push redacted or bundled CI secrets and variables (`pm secrets push`), and bind deployed secrets in client infrastructure code.

## Getting started

### 1. Install the Premise CLI

Install the latest release binary (`premise` and its `pm` alias):

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Or install from source with Go:

```sh
go install github.com/cloudvoyant/premise/apps/premise@latest
```

Update an installed binary in place with `pm update`, or pin a version with `pm update vX.Y.Z`.

### 2. Initialize a workspace and scaffold a project

Create a Git repository, initialize a schema `0.3` workspace, and generate an app:

```console
$ mkdir my-workspace && cd my-workspace
$ git init
$ pm init
Does this workspace need infrastructure? [y/N] n
Initialized /path/to/my-workspace/premise.yaml

$ pm generate cloudvoyant/premise:premise-app
App name: cli
```

`pm init` scaffolds the workspace layout, GitHub Actions workflows, and minimal schema `0.3` `premise.yaml`:

```text
my-workspace/
├── .github/
│   └── workflows/
│       ├── on-commit.yml
│       └── on-merge.yml
├── apps/
│   └── cli/
│       └── mise.toml
├── libs/
├── mise.toml
└── premise.yaml
```

### 3. Install tools, run tasks, and preview the CI plan

Install pinned mise tools and workspace dependencies with `pm install`, run project-specific (`<project>:<task>`) or workspace-wide tasks, and inspect the derived CI plan:

```sh
pm install
pm run cli:dev       # Target one app or library (<project>:<task>)
pm run cli:test
pm run build         # Run workspace-level lifecycle tasks
```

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

Follow the full [Getting Started](docs/getting-started.md) walkthrough (including a complete Rust CLI setup) and [User Guides](docs/guides/index.md) for monorepos, infrastructure, secrets, migrations, and CI.

## Packages

| Package          | Purpose                                                                                             |
| :--------------- | :-------------------------------------------------------------------------------------------------- |
| `apps/premise`   | `premise` (`pm`) CLI entrypoint and embedded GitHub workflow assets                                 |
| `libs/core`      | Core workspace, registry, template generation, merge, task, release, CI, and infrastructure modules |
| `libs/tsutils`   | Shared TypeScript helpers and CLI/SDK extensions                                                    |
| `libs/testutils` | E2E harness, fixture materialization, shims, and cassette utilities                                 |
| `templates/*`    | Official language-agnostic `premise-app`, `premise-lib`, and `premise-e2e` templates                |

All Go import paths are rooted under `github.com/cloudvoyant/premise/`.

## Development

```sh
mise install          # Install pinned Go, Bun, Node, Prettier, golangci-lint, fnox, actionlint, and shell tools
mise run build        # Build bin/premise and bin/pm
mise run format:check # Check Go, shell, and Markdown formatting
mise run lint         # Run go vet, gocyclo, and shellcheck
mise run test         # Run Go unit and integration tests
mise run e2e          # Run CLI E2E BDD suite in offline replay mode
mise run docs         # Start the local Diffbook docs dev server
```

For live cloud infrastructure E2E validation (`mise run e2e:infra`), see [e2e/README.md](e2e/README.md) and [Development Guide](docs/development-guide.md).

## Publishing and releases

Premise releases itself using [Premise](premise.yaml) and GitHub Actions:

- Include `[publish-rc]` in a PR commit message to tag a release candidate (`vX.Y.Z-rc.N`).
- Merge to `main` to tag and publish the next semantic version, advance floating `vMAJOR` tags, and deploy updated docs to GitHub Pages.

## Roadmap

Near-term work includes GitLab CI support, template migrations, built-in Docker image publishing, expanded language and registry backends, and test obfuscation for OSS projects. Long-term work targets an OSS self-hostable CI system, Terraform alongside hosted Pulumi and Terraform, and managed mise-based runners. See the full [Roadmap](docs/roadmap.md).

## Documentation

- [Live documentation site](https://cloudvoyant.github.io/premise/)
- [Introduction](docs/introduction.md)
- [Getting started](docs/getting-started.md)
- [Key concepts](docs/key-concepts.md)
- [User guides](docs/guides/index.md)
- [Providers](docs/providers/index.md)
- [Architecture](docs/architecture/index.md)
- [API reference](docs/api/index.md)
- [Development guide](docs/development-guide.md)
- [Roadmap](docs/roadmap.md)
- [End-to-end test suite](e2e/README.md)
