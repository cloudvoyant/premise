---
title: Architecture
order: 6
---

# Premise - software architecture

## Overview

Premise (`github.com/cloudvoyant/premise`) is a Git-native CI/CD and monorepo lifecycle toolkit built on [Mise](https://mise.jdx.dev/). It turns per-project `mise.toml` task contracts and minimal schema `0.3` conventions (`premise.yaml`, `apps/*`, `libs/*`, `e2e/*`, `infra/*`) into CI plans, matrix fan-out, Conventional Commits releases, package publication, Pulumi environment delivery, and `fnox` secret workflows. Premise does not replace native package managers (`go`, `bun`, `cargo`), define cloud resources inside client Pulumi programs, or maintain a deployment recovery store.

## Requirement

### Functional

- Manage local and CI tools and environment variables through `pm install`.
- Auto-discover `apps/*`, `libs/*`, `e2e/*`, and `infra/{env,shared}` in schema `0.3`, and preserve `0.2` manifest compatibility.
- Scaffold create-only projects from local or remote template registries with three-tier workspace-root merging (`mise.toml`, `.gitignore`/`.gitattributes`, and whole-file conflict decisions).
- Derive CI plans, multi-platform matrix rows, recursive submodule checkouts, and built-in static analysis defaults (`format`, `lint`, `cyclo`) from local tasks. Project `mise.toml` tasks always win.
- Compute Conventional Commits versions, changelogs, `[publish-rc]` tags, stable tags, optional floating `vMAJOR` tags, GoReleaser binaries, and package publications (`go`, `bun`, `cargo`).
- Orchestrate client-owned Pulumi stacks (`shared`, `dev`, `stage`, `prod`, `preview-<slug>`), migrations, application deploys, post-health `pm e2e` suites, and native platform rollbacks.
- Pull local env files or stdout exports (`pm secrets pull`), and push redacted or bundled CI secrets and variables (`pm secrets push`) via `fnox` and `gh` stdin.

### Non-Functional

- Keep core orchestration decoupled from concrete language backends and CI runners so new backends (`gitlab`, `terraform`, additional registries) plug in cleanly.
- Keep CI and local execution identical: local `pm ci flow` calls the same core APIs that GitHub Actions runs through `cloudvoyant/premise@v0`.
- Protect credentials by using OIDC/WIF in CI instead of static cloud keys, masking pushed or unpacked CI secrets with `::add-mask::`, and redacting secrets from terminal output.
- Stop on infrastructure or migration failure without custom state locks or down-migration ledgers. Rely on Pulumi state locks, CI concurrency, and native platform rollback history.

## Design

### Components and Responsibilities

```mermaid
flowchart TD
    subgraph CLI["CLI Entrypoint (apps/premise)"]
        Cmd["Cobra commands (pm init · generate · install · run · e2e · ci · version · release · infra · secrets · config · update)"]
        Assets["Embedded GitHub Actions workflows & workspace Mise template"]
    end

    subgraph Core["Core Domain (libs/core)"]
        WS["Workspace & Scaffolding<br/>config · project · registry · questionnaire · template · generate · merge"]
        Exec["Tasks & CI Orchestration<br/>devenv · tasks · ci · version · release"]
        Deliv["Delivery & Secrets<br/>infra · migrations · deploy · secrets"]
    end

    subgraph Plugins["Backends, Providers & Tool Extensions"]
        PM["Package Manager Backends (libs/core/backends)<br/>go · bun · cargo"]
        Prov["Providers (libs/core/providers)<br/>github · gitlab (stub) · gcp · pulumi"]
        Ext["Tool Extensions (libs/core/extensions)<br/>misex · gitx · gox · pulumix · fnoxx · gcloudx · ghx"]
    end

    CLI --> Core
    CLI -.->|"registers"| PM
    Exec --> PM
    Deliv --> Prov
    Core --> Ext
```

- `apps/premise` parses flags, registers built-in package-manager backends, embeds workflow assets, and calls plain-input core functions. `pm update` stays CLI-local with no core dependency.
- `libs/core` (Workspace & Scaffolding) loads `premise.yaml` (`0.3` auto-discovery and `0.2` compatibility), resolves template registries, plans create-only generation, and merges shared workspace-root files.
- `libs/core` (Tasks & CI) routes `pm run` and `pm e2e`, plans single-runner or multi-platform CI matrices, applies static-analysis fallbacks (`format`, `lint`, `cyclo`), and runs version and release workflows.
- `libs/core` (Delivery & Secrets) manages global backend conventions (`pm config`), Pulumi stack setup/plan/apply/query/destroy, migration groups, deploy/health/rollback, and `fnox` secret pull/push.
- `libs/core/backends` and `libs/core/providers` isolate language metadata, publication, and static analysis (`go`, `bun`, `cargo`) and cloud or CI adapters (`github`, `gcp`, `pulumi`) behind core interfaces.
- `libs/core/extensions` wraps external CLIs (`mise`, `git`, `go`, `pulumi`, `fnox`, `gcloud`, `gh`) at the process boundary.

### Data and Control Flow

```mermaid
sequenceDiagram
    participant Dev as "Developer / GitHub Actions"
    participant CLI as "pm CLI (apps/premise)"
    participant Core as "Core Engine (libs/core)"
    participant Tools as "Mise · Backends · Pulumi · fnox"

    Dev->>CLI: 1. pm ci plan --flow on-commit|on-merge
    CLI->>Core: Load premise.yaml, auto-discover apps/libs/e2e/infra, detect .gitmodules
    Core-->>Dev: Mode (single|matrix|none), matrix rows, has_infra, release version

    Dev->>CLI: 2. pm ci flow <flow> --release none
    CLI->>Core: Run optional root flow hook once (--root-only / single)
    Core->>Tools: Per project: mise install → build → test → format:check → lint → cyclo
    Core-->>Dev: Staged native artifacts (if release_platforms match)

    Dev->>CLI: 3. pm release (on-merge or [publish-rc])
    CLI->>Core: Preflight package backends, tag SemVer (+ optional vMAJOR), publish GitHub Release & packages

    Dev->>CLI: 4. pm infra auth --ci → migrate → infra apply → deploy
    Core->>Tools: OIDC auth + fnox/CI secrets (::add-mask::), Pulumi apply, app deploy/health/e2e
    Tools-->>Core: On app deploy/health failure → invoke client rollback task
```

Checks, task fan-out, and release publication always finish before environment deployment. For an existing stack, `pm migrate` runs before `pm infra apply`. For a new stack, `pm migrate` runs after the first apply. Application deploy or health failures run client rollback tasks using platform revision history. Post-health `e2e` failures stop the flow without rollback.

### Interfaces and Contracts

| Contract | Location | Purpose |
| :-- | :-- | :-- |
| Workspace manifest | `premise.yaml` (`schema-version: "0.3"` / `"0.2"`) | Workspace identity, `package_managers`, optional `projects` overrides, `infra`, `release`, and `template_registry`. |
| Global configuration | `~/.config/premise/config.yaml` (`pm config`) | Default state backend cloud settings used to derive and harden workspace state buckets (`gs://<project>-premise-<slug>`). |
| Project task contract | `mise.toml` (root and `apps/*`, `libs/*`, `e2e/*`) | Lifecycle tasks (`install`, `build`, `test`, `format:check`, `lint`, `cyclo`, `e2e`, `migrate`, `deploy`, `health`, `rollback`, `publish`). |
| Backend contract | `core.PackageManagerBackend` | Package metadata, preflight, publication, GoReleaser fragments, and `StaticAnalysisDefaults` (`go`, `bun`, `cargo`). |
| Provider contracts | `libs/core/providers` | CI runner identity, output, and secret adapters (`github`, `gitlab`) and cloud auth adapters (`gcp`, `ci:auth` fallback). |
| Secrets contract | `fnox.toml` + `pm secrets pull` / `push` | Profile-scoped local env/stdout export and redacted GitHub Actions secret and variable sync (`PREMISE_CI_SECRETS`). |

## Implementation

### Dependency direction and extension boundaries

Dependencies point inward toward `libs/core`. Core never imports `libs/core/backends`. Instead, `apps/premise` registers built-in backends at startup. `workspace.package_managers` selects active backends explicitly so two managers in the same ecosystem (for example, Bun and pnpm for npm) fail validation cleanly. Provider adapters stay independent of the CI runner. Runner identity token exchange and workflow output formatting live inside CI adapters.

### Infrastructure, secrets, and state limits

Client programs under `infra/shared` and `infra/env` own cloud resources, provider configuration, and deployed application secret bindings. Pulumi state uses an empty passphrase today and relies on backend storage encryption and access controls until managed state encryption ships (see [Pulumi provider](../providers/infrastructure/pulumi.md)). Generation is create-only. Template migration is planned as a separate workflow.

## References

- [API Reference](../api/index.md)
- [User Guides](../guides/index.md)
- [Providers](../providers/index.md)
- [Configuration](configuration.md) · [Development Environment](development-environment.md) · [Project](project.md) · [Registry](registry.md) · [Questionnaire](questionnaire.md) · [Template](template.md) · [Generate](generate.md) · [Merge](merge.md) · [Task](task.md) · [Package Manager](package-manager.md) · [Version](version.md) · [Release](release.md) · [CI](ci.md) · [Infrastructure](infrastructure.md) · [Secrets](secrets.md)
- [ADR 0001: Core Concepts](../../adr/0001-core-concepts/ADR.md) · [ADR 0002: CLI Design](../../adr/0002-cli-design/ADR.md) · [ADR 0003: Template Root Merging](../../adr/0003-template-root-merging/ADR.md) · [ADR 0004: Secrets Management](../../adr/0004-secrets-management/ADR.md) · [ADR 0005: Private Test Obfuscation](../../adr/0005-private-test-obfuscation/ADR.md)
- [Repository Infrastructure (private)](../infrastructure.md)
