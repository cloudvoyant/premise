---
title: CI
order: 13
---

# CI Module

## Overview

The CI module selects eligible projects, plans single-runner vs. multi-platform matrices, formats runner-specific step outputs, and executes ordered project Mise tasks (with built-in static-analysis fallbacks). The `cloudvoyant/premise@v0` GitHub Action invokes the exact same `pm ci` commands developers run locally.

## Usage

Run the same flow locally or inside a hosted runner:

```sh
pm ci flow on-commit --release none
pm ci flow on-merge --project desktop --platform macos --release none
pm ci plan --flow on-commit --json
```

In hosted GitHub Actions workflows, `cloudvoyant/premise@v0` plans once and fans out matrix rows with `--skip-root`:

```yaml
- uses: cloudvoyant/premise@v0
  id: plan
  with:
    command: plan
    flow: on-commit
    release: auto

- uses: cloudvoyant/premise@v0
  with:
    command: flow-matrix
    flow: on-commit
    project: ${{ matrix.project }}
    platform: ${{ matrix.platform }}
    skip-root: true
    release: none
```

### Libraries installed from Git

A source-only library (for example a Lua plugin under `libs/lua-plugin`) installs directly from Git and needs no package manager backend or compiled release files. Omit `package_managers` in schema `0.3` and let Premise auto-discover the library:

```yaml
workspace:
  name: lua-plugin
  schema-version: "0.3"
```

After checks pass, `pm release` creates the SemVer tag and GitHub Release with a changelog, while the package publication step reports a clean skip.

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        Dev["Local terminal (pm ci plan · flow)"]
        Action["cloudvoyant/premise@v0 (on-commit · on-merge · on-deploy)"]
    end

    subgraph Module["CI (libs/core/ci.go)"]
        Planner["PlanCISchedule (mode · matrix · infra · submodules)"]
        Executor["RunCIFlowWithOptions (root hook & project contract)"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration & Project"]
        Task["Task module (Mise execution)"]
        PM["PackageManagerBackend (StaticAnalysisDefaults)"]
        Prov["CIProvider (github · gitlab outputs)"]
        Deliv["Infra · Migrations · Deploy"]
    end

    Dev --> Planner
    Dev --> Executor
    Action --> Dev
    Planner --> Config
    Planner --> Prov
    Executor --> Task
    Executor --> PM
    Executor --> Deliv
```

- `PlanCISchedule` evaluates discovered and declared projects, `.gitmodules` presence, `infra/{env,shared}/Pulumi.yaml` presence, and migration groups to emit `mode` (`single`, `matrix`, or `none`) and runner outputs via `CIProvider`.
- `RunCIFlowWithOptions` executes the optional root flow hook once, then runs each selected project's task contract (`mise install -> build -> test -> format:check -> lint -> cyclo`, falling back to `StaticAnalysisDefaults` when a project omits static-analysis tasks).
- When `--environment` is passed locally, `Executor` calls the same `Migrate`, `Infra`, and `Deploy` APIs that hosted workflows invoke in separate steps.

### Data and Control Flow

```mermaid
flowchart TD
    Plan["pm ci plan"] --> Mode{"Single OS or multi-platform?"}
    Mode -->|Single| Single["One runner: root hook -> per-project contract"]
    Mode -->|Multi| Root["Plan job runs root hook once (--root-only)"]
    Root --> Matrix["Matrix rows: project x platform (--skip-root)"]
    Single --> Staged["Optional staged native files"]
    Matrix --> Staged
    Staged --> Release["pm release (on-merge or [publish-rc])"]
    Release --> Delivery["Optional infra / migrate / deploy"]
```

### Interfaces and Contracts

```go
type CIFlow string

const (
    CIFlowOnCommit CIFlow = "on-commit"
    CIFlowOnMerge  CIFlow = "on-merge"
    CIFlowOnDeploy CIFlow = "on-deploy"
)

func PlanCISchedule(ctx context.Context, root string, manifest Config, flow CIFlow, environment, branch string) (CISchedule, error)
func WriteCIPlanOutputs(output io.Writer, provider string, plan CISchedule) error
func RunCIFlowWithOptions(ctx context.Context, root string, flow CIFlow, environment string, releaseMode CIReleaseMode, options CIFlowOptions, stdin io.Reader, stdout, stderr io.Writer) error
```

## Implementation

`--project` and `--platform` filter work without changing task order. Unfiltered local flows skip projects targeting another OS, while matrix rows require a matching host. `--root-only` runs only the root flow hook, and `--skip-root` avoids duplicating root work across matrix workers.

`pm ci plan --ci-output` delegates output formatting (`mode`, `runner`, `matrix`, `has_infra`, `has_env_infra`, `has_shared_infra`, `has_submodules`, `submodules`, `migrations`, `release_version`) to `libs/core/providers` (`--github-output` remains a compatibility alias).

Pull requests never publish. `[publish-rc]` feature pushes trigger RC publication after all matrix checks pass, keeping release credentials strictly inside publication jobs.

## References

- [CLI Reference: `pm ci`](../api/cli.md#ci-and-releases)
- [Core Lifecycle API: CI](../api/lifecycle.md#ci-planning-and-execution)
- [Architecture overview](index.md)
- [Project module](project.md)
- [Release module](release.md)
- [Automated CI](../guides/ci.md)
- [CI Lifecycle Hooks & Linting](../guides/ci-hooks-and-linting.md)
