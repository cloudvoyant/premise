---
title: Task
order: 9
---

# Task Module

## Overview

The task module owns the Mise-backed execution boundary for workspace tasks, project tasks, template contracts, and backend publication tasks, plus typed `mise.toml` parsing and merging. Mise stays the source of task definitions and tool pins. The task module never decides which lifecycle stage to run.

## Usage

Run one project task by discovered or declared project name:

```go
if err := core.RunProjectTask(ctx, root, "billing", "test", stdin, stdout, stderr); err != nil {
    return err
}
```

Inspect and invoke a backend publication hook through `MiseTaskRunner` without spawning raw subprocesses:

```go
runner := core.MiseTaskRunner{Stdout: stdout, Stderr: stderr}
exists, err := runner.TaskExists(ctx, packageRoot, "publish")
if err == nil && exists {
    err = runner.Run(ctx, packageRoot, env, "run", "publish")
}
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm run · pm install"]
        Core["ci · template · generate · deploy · backends"]
    end

    subgraph Module["Task (libs/core/tasks.go · misex.go)"]
        Router["RunRootTask · RunProjectTask · ContractTasks"]
        Runner["MiseTaskRunner (credential-sanitized boundary)"]
        MiseMerge["ExtractMiseConfig · MergeMiseConfigs"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration (LoadManifest)"]
        Mise["Mise CLI (mise run · mise task info)"]
    end

    CLI --> Router
    Core --> Router
    Core --> Runner
    Core --> MiseMerge
    Router --> Config
    Router --> Mise
    Runner --> Mise
```

- `pm run`, `pm install`, `ci`, `template`, `generate`, and `deploy` route root and project Mise tasks through `Router`.
- Language backends (`go`, `bun`, `cargo`) use `MiseTaskRunner` to check and run publication hooks in a credential-sanitized environment.
- `Generate` calls `MiseMerge` to merge root and incoming template `mise.toml` tools, tasks, and env vars.

### Interfaces and Contracts

```go
func RunRootTask(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error
func RunProjectTask(ctx context.Context, root, projectName, task string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error
func ContractTasks(kind string) ([]string, error)

type MiseTaskRunner struct {
    Stdout io.Writer
    Stderr io.Writer
}

func (r MiseTaskRunner) Run(ctx context.Context, directory string, additions map[string]string, arguments ...string) error
func (r MiseTaskRunner) TaskExists(ctx context.Context, directory, task string) (bool, error)

func ExtractMiseConfig(label string, data []byte) (MiseConfig, error)
func MergeMiseConfigs(shared, selected MiseConfig, templateKind, registryIdentity string, resolver MergeConflictResolver) (MiseMergeResult, error)
```

## Implementation

All subprocess calls pass through the private `miseRunner`, which sets the working directory, propagates `context.Context` cancellation via `exec.CommandContext`, strips publication credentials by default, and adds only explicit caller-provided env pairs.

`TaskExists` runs `mise task info <task> --json` and converts a "Task not found" exit into `(false, nil)` while surfacing all other failures as errors.

`MergeMiseConfigs` preserves stable names for contract tasks (`install`, `build`, `test`, `lint`, `format:check`, `cyclo`), namespaces non-contract collisions by registry identity, and routes env conflicts through `MergeConflictResolver`.

## References

- [CLI Reference: `pm run`](../api/cli.md#pm-run)
- [Core Lifecycle API: Tasks](../api/lifecycle.md#tasks-and-mise-configuration)
- [Architecture overview](index.md)
- [Development Environment module](development-environment.md)
- [CI module](ci.md)
- [CI Lifecycle Hooks & Linting](../guides/ci-hooks-and-linting.md)
