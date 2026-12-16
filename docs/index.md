---
title: Premise
order: 0
---

# Premise

Premise is CI/CD tooling that unifies local development and CI. Built on [mise](https://mise.jdx.dev/), it scaffolds CI workflows from local tasks so teams do not maintain duplicate local and pipeline scripts. Premise supports GitHub Actions today, and GitLab CI is planned.

Start with the [Introduction](/introduction) for features and the lifecycle overview. Then follow [Getting Started](/getting-started) and the [User Guides](/guides).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Or install from source with Go:

```sh
go install github.com/cloudvoyant/premise/apps/premise@latest
```

## Explore the docs

- [Introduction](/introduction): What Premise does, current features, lifecycle overview, and future vision.
- [Getting Started](/getting-started): Install `pm`, scaffold a workspace and projects, run tasks, and wire CI.
- [Key Concepts](/key-concepts): Workspaces (`premise.yaml`), template registries, mise task contracts, infrastructure, and releases.
- [User Guides](/guides): Task-oriented guides for projects, monorepos, infrastructure, secrets, migrations, CI, and CI hooks.
- [Providers](/providers): Capability coverage for CI, package managers, secrets, and infrastructure.
- [Architecture](/architecture): System architecture and core module designs.
- [API Reference](/api): Complete CLI reference, manifest schemas, and typed Go library API.
- [Development Guide](/development-guide): Contribute to Premise, run tests, and build the CLI locally.
- [Roadmap](/roadmap): GitLab CI, Docker releases, test obfuscation, template migrations, and self-hosted CI.
