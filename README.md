<p align="left">
  <img src="docs/assets/logo.svg" alt="Premise logo" width="72" height="72" />
</p>

# Premise

[![Go Reference](https://pkg.go.dev/badge/github.com/cloudvoyant/premise/libs/core.svg)](https://pkg.go.dev/github.com/cloudvoyant/premise/libs/core)
[![GitHub tag](https://img.shields.io/github/v/tag/cloudvoyant/premise)](https://github.com/cloudvoyant/premise/tags)
[![CI](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml/badge.svg)](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml)
[![Docs](https://img.shields.io/badge/docs-cloudvoyant.github.io-blue)](https://cloudvoyant.github.io/premise/)

Premise is CI/CD tooling that unifies local development and CI. Built on [mise](https://mise.jdx.dev/), it auto-scaffolds CI workflows from your local tasks so you never maintain duplicate local and pipeline definitions. Currently Premise supports **GitHub Actions**, with **GitLab CI** planned.

Learn more at our docs: [cloudvoyant.github.io/premise](https://cloudvoyant.github.io/premise/).

## Features

- **Auto-scaffold CI from local tasks** — Derive CI checks, matrix fan-out, releases, and deployments from your local tasks with no dual maintenance.
- **Override CI with mise tasks and hooks** — Customize any CI stage using standard `mise.toml` tasks instead of maintaining provider-specific YAML glue, with built-in `format`, `lint`, and `cyclo` defaults for Go, Bun, and Cargo when omitted.
- **Managed CI and local environments with mise** — Pin tools and env vars once in `mise.toml` for local/CI parity.
- **Polyglot, package-manager-first monorepos** — Manage Go, Bun/TypeScript, Rust, and generic apps and libraries without replacing native package managers.
- **Multi-language templating and custom registries** — Scaffold projects from official or custom template repositories with safe workspace-root merging.
- **Conventional Commits versioning, changelogs, and tagging** — Automated semantic versions, `[publish-rc]` release candidates, changelogs, and floating `vMAJOR` tags for polyglot monorepos.
- **Built-in publishing and releases** — Publish GitHub Releases, cross-compiled binaries, and packages across Go, Bun/npm, and Cargo (see the [capability matrix](docs/providers/index.md#capability-coverage-matrix)).
- **Built-in E2E conventions (`pm e2e`)** — Auto-discover `e2e/*` suites, scaffold from `premise-e2e`, and run `pm e2e <project> [env]` with automatic fallback from custom `e2e` hooks to `e2e/<project>` (`install → build → test → clean`).
- **Built-in Pulumi infrastructure support** — Orchestrate client-owned Pulumi stacks (`shared`, `dev`, `stage`, `prod`, `preview-<slug>`), global convention backends (`pm config`), migrations, and rollbacks with dynamic `pm infra auth --ci` (Terraform planned for the future).
- **Conventions for `fnox`-based secret management** — Pull private local env files or stdout exports (`pm secrets pull`), push CI secrets and variables (`pm secrets push`) with masking and redaction, and bind deployed secrets through client infrastructure code.

## Getting started

### Install the CLI

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Or install from source with Go:

```sh
go install github.com/cloudvoyant/premise/apps/premise@latest
```

Update an installed release in place:

```sh
pm update
pm update v0.2.1
```

### Initialize and scaffold a workspace

```sh
mkdir my-workspace && cd my-workspace
git init
pm init
pm generate cloudvoyant/premise:premise-app
pm install
pm run test          # Workspace-wide task
pm run web:dev       # App- or lib-specific task (<project>:<task>)
```

Read the [Introduction](docs/introduction.md), [Getting Started](docs/getting-started.md), and [User Guides](docs/guides/index.md) for full setup, capability matrix, and CI walkthroughs.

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

Near-term work includes GitLab CI support, template migrations, Docker image publishing in releases, expanded language/registry backends, and test obfuscation for OSS projects — leading toward an OSS self-hostable CI system, Terraform support alongside hosted Pulumi and Terraform, and managed mise-based runners. See the full [Roadmap](docs/roadmap.md).

## Documentation

- [Live documentation site](https://cloudvoyant.github.io/premise/)
- [Introduction](docs/introduction.md)
- [Getting started](docs/getting-started.md)
- [Key concepts](docs/key-concepts.md)
- [User guides](docs/guides/index.md)
- [Architecture](docs/architecture/index.md)
- [Providers](docs/providers/index.md)
- [Development guide](docs/development-guide.md)
- [Roadmap](docs/roadmap.md)
- [End-to-end test suite](e2e/README.md)
