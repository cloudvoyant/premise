---
title: Introduction
order: 1
---

What if CI just took care of itself? This is the question that premise is meant to answer.

Premise is CI/CD tooling that unifies local development and CI. You define your [mise](https://mise.jdx.dev/) tasks once, and Premise derives and runs the CI/CD life-cycle from them.

## Features

Premise is a little tool that does a lot:

- Auto-scaffold CI from local `mise` tasks
- Sensible defaults for most languages, easily override-able with task hooks
- Manage development and CI environment with `mise` tools
- Lightweight polyglot mono-repo management
- Scaffold new projects with premise templates or bring your own template registries
- Built-in semantic versioning, packaging and release support
- Native Pulumi IaC support with enforced conventions for standard environments
- Uniform and secure secret sharing locally and in CI with `fnox`

## But how does it work?

Premise expects a convention for its mono-repos. All premise projects look like this:

```text
my-premise-project/
|-- apps/               # One dir per executable/deployable app
|-- libs/               # One dir per library/package
|-- e2e/                # One dir per suite
|-- infra/              # Pulumi infra
|-- premise.yaml        # A wee config
|-- mise.toml           # Your tools and additional repo tasks
```

Premise provides default tasks for its supported languages/package managers for building, linting, formatting, testing, publishing, etc. But you can overrides these inside ever app/lib's `mise.toml` file. As much as possible, premise tries to infer the right settings from your language's package manager's config.

Premise auto-scaffolds CI files when you create a new project, which will automatically run tasks in the right order and matrix jobs as needed as well. If you have Pulumi base infra, premise will scaffold and manage it too. All you need to do is follow a few simple conventions:

1. Use standard task names for your `mise` tasks should you choose to override them
2. Follow the expected directory organization for your Pulumi programs and modules
3. Configure CI variables as needed

Premise will handle the rest.

## Provider and capability coverage

Presently premise supports:

- Languages: `golang`, `rust`, `typescript`, `python`
- Package managers: `cargo`, `bun`, `uv`

See [Providers](./providers/index.md#capability-coverage-matrix) for the capability coverage matrix across CI, package managers, secrets, and infrastructure providers.

## Next steps

- [Getting Started](./getting-started.md): Install `pm` and scaffold a workspace.
- [Key Concepts](./key-concepts.md): Learn about `premise.yaml`, template registries, task contracts, infrastructure, and releases.
- [User Guides](./guides/index.md): Follow guides for projects, mono-repo management, IaC, secret management, migration support, and CI.
- [Roadmap](./roadmap.md): Read near-term milestones and the long-term platform vision.
