---
title: Getting Started
order: 2
---

# Getting Started

This quickstart installs the Premise CLI (`pm`), initializes a monorepo workspace, scaffolds a project from a template registry, and runs your workspace tasks.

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

Install the pinned development tools declared in `mise.toml`:

```sh
mise install
```

## 3. Generate a project from a template

Scaffold a new application or library from an official registry (for example, `cloudvoyant/premise-go` or `cloudvoyant/premise`):

```sh
pm generate cloudvoyant/premise:premise-app
```

Premise prompts for template variables, merges any declared registry root files into your workspace root, creates the project under `apps/<name>` or `libs/<name>`, and records it in `premise.yaml`.

## 4. Run workspace tasks

Use `pm run` (or `mise run`) to execute standard lifecycle tasks across the monorepo or for a single project:

```sh
pm run build
pm run test
pm run lint
pm run format:check
```

## 5. Inspect your CI plan

Preview how Premise plans CI jobs, release versions, and matrix fan-out for the current repository:

```sh
pm ci plan --flow on-commit
```

## Next steps

- [Key Concepts](./key-concepts.md) — Learn how `premise.yaml`, templates, mise tasks, infrastructure, and releases work together.
- [User Guides](./guides/index.md) — Walk through full guides for projects, monorepos, Go, Pulumi infrastructure, secrets, migrations, and CI.
- [Providers](./providers/index.md) — Configure cloud authentication and Pulumi backends for GCP or Azure.
