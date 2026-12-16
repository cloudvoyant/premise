---
title: Development Environment
order: 2
---

# Development Environment Module

## Overview

The development-environment module installs pinned tools declared by the workspace root and its projects. It provides the environment setup entry point for `pm install` while delegating tool resolution and installation to Mise. It does not install application package dependencies directly.

## Usage

Run `pm install` from a Premise workspace root, or invoke the core helper from Go:

```go
if err := core.InstallDevTools(ctx, workspaceRoot, stdout, stderr); err != nil {
    return err
}
```

After `InstallDevTools` installs pinned runtimes and CLIs, `pm install` invokes the root `install` task through the [Task module](task.md) so native package managers install workspace dependencies.

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm install (apps/premise/cmd/install.go)"]
    end

    subgraph Module["Development Environment (libs/core/devenv.go)"]
        DevEnv["InstallDevTools & project Mise discovery"]
    end

    subgraph Deps["Callees and core deps"]
        Task["Task module (libs/core/tasks.go)"]
        Mise["Mise CLI (mise install)"]
    end

    CLI --> DevEnv
    CLI --> Task
    DevEnv --> Mise
```

- `pm install` verifies the workspace root (`premise.yaml` and root `mise.toml`), calls `InstallDevTools`, and then runs workspace dependency installation via `Task`.
- `Development Environment` runs `mise install` at the workspace root first, then discovers project-level `mise.toml` files beneath `apps/`, `libs/`, and `e2e/` and installs their tools.

### Interfaces and Contracts

```go
func InstallDevTools(ctx context.Context, root string, stdout, stderr io.Writer) error
func HasProjectMiseConfigs(root string) (bool, error)
```

## Implementation

`InstallDevTools` runs every command through the shared private `miseRunner` subprocess boundary in `libs/core`, respecting `context.Context` cancellation and forwarding stdout and stderr streams directly to the caller.

Tool installation remains separate from package dependency installation so CI and local development can install pinned binaries cleanly before invoking `go`, `bun`, or `cargo` install tasks.

## References

- [CLI Reference: `pm install`](../api/cli.md#pm-install-alias-pm-i)
- [Core Workspace API: Development environment](../api/workspace.md#development-environment-and-projects)
- [Architecture overview](index.md)
- [Task module](task.md)
- [Getting Started](../getting-started.md)
