<p align="left">
  <img src="docs/assets/logo.svg" alt="Premise logo" width="72" height="72" />
</p>

# Premise

[![Go Reference](https://pkg.go.dev/badge/github.com/cloudvoyant/premise/libs/core.svg)](https://pkg.go.dev/github.com/cloudvoyant/premise/libs/core)
[![GitHub tag](https://img.shields.io/github/v/tag/cloudvoyant/premise)](https://github.com/cloudvoyant/premise/tags)
[![CI](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml/badge.svg)](https://github.com/cloudvoyant/premise/actions/workflows/on-merge.yml)
[![Docs](https://img.shields.io/badge/docs-cloudvoyant.github.io-blue)](https://cloudvoyant.github.io/premise/)

Premise is a Git-native platform engineering and monorepo lifecycle toolkit built on [mise](https://mise.jdx.dev/). It standardizes repository scaffolding, task contracts, local secrets, Pulumi infrastructure, semantic releases, and automated CI across Go, Bun/TypeScript, and Rust workspaces.

Learn more at our docs: [cloudvoyant.github.io/premise](https://cloudvoyant.github.io/premise/).

## Why Premise

- **Package-manager-forward monorepos** — Organize apps (`apps/<name>`) and libraries (`libs/<name>`) without replacing your ecosystem's package manager.
- **Create-only scaffolding with safe root merging** — Generate projects from local or remote template registries with typed `mise.toml` merges and ordered Git policy rules.
- **Mise task contracts** — Share one set of lifecycle tasks (`install`, `build`, `test`, `lint`, `format:check`) between local development and CI.
- **Automated GitHub Actions lifecycle** — Drive checks, matrix fan-out, release candidates, stable and floating major tags, preview environments, and manual promotions from three standard workflows.
- **Client-owned infrastructure and secrets** — Orchestrate Pulumi stacks and `fnox` local env files with provider-agnostic `pm infra auth --ci` authentication.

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
mise install
pm generate cloudvoyant/premise:premise-app
pm run test
```

Read the [Introduction](docs/introduction.md), [Getting Started](docs/getting-started.md), and [User Guides](docs/guides/index.md) for full setup and CI walkthroughs.

## Packages

| Package          | Purpose                                                                                             |
| :--------------- | :-------------------------------------------------------------------------------------------------- |
| `apps/premise`   | `premise` (`pm`) CLI entrypoint and embedded GitHub workflow assets                                 |
| `libs/core`      | Core workspace, registry, template generation, merge, task, release, CI, and infrastructure modules |
| `libs/tsutils`   | Shared TypeScript helpers and CLI/SDK extensions                                                    |
| `libs/testutils` | E2E harness, fixture materialization, shims, and cassette utilities                                 |
| `templates/*`    | Official language-agnostic `premise-app` and `premise-lib` templates                                |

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

## Documentation

- [Live documentation site](https://cloudvoyant.github.io/premise/)
- [Introduction](docs/introduction.md)
- [Getting started](docs/getting-started.md)
- [Key concepts](docs/key-concepts.md)
- [User guides](docs/guides/index.md)
- [Architecture](docs/architecture/index.md)
- [Module reference](docs/modules/index.md)
- [Providers](docs/providers/index.md)
- [Development guide](docs/development-guide.md)
- [Roadmap](docs/roadmap.md)
- [End-to-end test suite](e2e/README.md)
