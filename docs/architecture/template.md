---
title: Template
order: 6
---

# Template Module

## Overview

The template module owns template directory path safety, template skeleton initialization, default Mise contract rendering, and execution of template task contracts (`pm template test`). It operates on templates already resolved by [Registry](registry.md) or [Generate](generate.md) and does not persist generated client projects.

## Usage

Initialize a new live template inside a template registry workspace:

```go
path, err := core.InitializeTemplate(registryRoot, "app")
if err != nil {
    return err
}
fmt.Fprintf(output, "initialized %s\n", path)
```

Run required Mise task contracts for every declared template in a registry:

```go
err := core.TestTemplateContracts(ctx, root, manifest, stdout, stderr)
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm template init · pm template test"]
        Gen["Generate module (candidate contract checks)"]
    end

    subgraph Module["Template (libs/core/template.go)"]
        Init["TemplateDirectory, RenderTemplateMise & InitializeTemplate"]
        Verify["TestTemplateContracts"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration (SaveManifest)"]
        Task["Task module (ContractTasks · miseRunner)"]
    end

    CLI --> Init
    CLI --> Verify
    Gen --> Init
    Gen --> Verify
    Init --> Config
    Verify --> Task
```

- `pm template init` and `pm template test` call `Template` directly to author and verify registry templates.
- `Generate` reuses `TemplateDirectory` and the internal contract runner against disposable workspace candidates before publication.
- `Task` supplies required contract task lists (`ContractTasks`) and sanitized Mise execution.

### Interfaces and Contracts

```go
func TemplateDirectory(sourceRoot, templatePath string) (string, error)
func RenderTemplateMise(kind string) (string, error)
func InitializeTemplate(root, kind string) (string, error)
func TestTemplateContracts(ctx context.Context, root string, manifest Config, stdout, stderr io.Writer) error
func ValidateTemplateName(name string) error
```

## Implementation

`TemplateDirectory` cleans, resolves, and checks every declared template path against its source root to block path traversal outside the registry.

`InitializeTemplate` stages files in a temporary directory, writes the default `mise.toml` contract and manifest declaration, and renames the directory into place so callers never observe a half-initialized template.

`TestTemplateContracts` maps each template kind (`app`, `lib`, `e2e`) to its required task ceiling and runs those tasks through the shared Mise subprocess boundary.

## References

- [CLI Reference: `pm template`](../api/cli.md#pm-template)
- [Core Workspace API: Templates](../api/workspace.md#registries-templates-and-questionnaires)
- [Architecture overview](index.md)
- [Registry module](registry.md)
- [Generate module](generate.md)
- [Creating and Working with Projects](../guides/projects.md)
