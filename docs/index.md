---
title: Premise
order: 0
---

# Premise

Premise is a Git-native platform engineering and monorepo lifecycle toolkit built on [mise](https://mise.jdx.dev/). It standardizes repository scaffolding, task contracts, secrets, Pulumi infrastructure, semantic releases, and automated CI across Go, Bun/TypeScript, and Rust monorepos.

Start with the [Introduction](/introduction) to see how Premise connects workspaces, templates, and CI, then follow [Getting Started](/getting-started) and the [User Guides](/guides).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Or install from source with Go:

```sh
go install github.com/cloudvoyant/premise/apps/premise@latest
```

## Explore the docs

- [Introduction](/introduction) — What Premise is, design goals, and how the monorepo lifecycle fits together.
- [Getting Started](/getting-started) — Install `pm`, scaffold a workspace and projects, run tasks, and wire CI.
- [Key Concepts](/key-concepts) — Workspaces (`premise.yaml`), template registries, mise task contracts, environments, and releases.
- [User Guides](/guides) — Task-oriented guides for projects, monorepos, Go, infrastructure, secrets, migrations, and CI.
- [Architecture](/architecture) — System architecture, create-only generation, repository infrastructure, secrets, and test utilities.
- [Module Reference](/modules) — Design, API usage, and implementation details for every Premise core module.
- [Providers](/providers) — Cloud provider authentication and backend setup for GCP, Azure, and Pulumi.
- [Development Guide](/development-guide) — Contribute to Premise, run tests, and build the CLI locally.
- [Roadmap](/roadmap) — Planned capabilities including template migration, managed state encryption, and broader ecosystem support.
