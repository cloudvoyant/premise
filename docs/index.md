---
title: Premise
order: 0
---

# Premise

Premise is CI/CD tooling that unifies local development and CI. Built on [mise](https://mise.jdx.dev/), it auto-scaffolds CI workflows from your local tasks so teams never maintain duplicate local and pipeline scripts. Currently Premise supports **GitHub Actions**, with **GitLab CI** planned.

Start with the [Introduction](/introduction) for the full feature set, capability matrix, and vision, then follow [Getting Started](/getting-started) and the [User Guides](/guides).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | sh
```

Or install from source with Go:

```sh
go install github.com/cloudvoyant/premise/apps/premise@latest
```

## Explore the docs

- [Introduction](/introduction) — What Premise is, built-in features, lifecycle overview, and future vision.
- [Getting Started](/getting-started) — Install `pm`, scaffold a workspace and projects, run tasks, and wire CI.
- [Key Concepts](/key-concepts) — Workspaces (`premise.yaml`), template registries, mise task contracts, secrets, infrastructure, and releases.
- [User Guides](/guides) — Task-oriented guides for projects, monorepos, Go, infrastructure, secrets, migrations, and CI.
- [Architecture](/architecture) — System architecture and core module specifications (configuration, generation, merge, tasks, release, CI, infrastructure, and secrets).
- [Providers](/providers) — CI (GitHub, GitLab), package managers (Go, Bun, Cargo), secrets (fnox), and infrastructure (Pulumi, Terraform).
- [Development Guide](/development-guide) — Contribute to Premise, run tests, and build the CLI locally.
- [Roadmap](/roadmap) — GitLab CI, E2E conventions, Docker releases, test obfuscation, and the future self-hostable CI and managed runner platform.
