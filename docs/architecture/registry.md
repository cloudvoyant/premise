---
title: Registry
order: 4
---

# Registry Module

## Overview

The registry module discovers template registries, parses `<source>:<template>` selectors, caches remote Git registries, and resolves declared templates with source identity. It identifies and fetches template sources only. Materialization belongs to [Generate](generate.md) and contract execution belongs to [Template](template.md).

## Usage

Parse and resolve a remote or local selector in Go:

```go
selector := "cloudvoyant/premise-bun:premise-hono-api"
sourceRoot, selection, err := core.ResolveTemplateSource(ctx, workspaceRoot, selector)
if err != nil {
    return err
}
```

Declare templates in a registry repository `premise.yaml`:

```yaml
template_registry:
  workspace_files: [".gitignore", "mise.toml"]
  templates:
    - name: premise-app
      kind: app
      path: templates/premise-app
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm generate · pm template ls · detect"]
        Core["questionnaire · generate"]
    end

    subgraph Module["Registry (libs/core/registry.go)"]
        Selector["Selector parser & official catalog merger"]
        Cache["Remote registry clone & refresh cache"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration (LoadManifest)"]
        GoGit["go-git (HTTPS / SSH clone & fetch)"]
    end

    CLI --> Selector
    Core --> Selector
    Selector --> Cache
    Selector --> Config
    Cache --> GoGit
```

- `pm generate`, `pm template`, `questionnaire`, and `generate` call `Registry` to classify selectors, list available templates, and locate source directories.
- `Selector` normalizes GitHub shorthand (`owner/repo`), HTTPS, SSH, and local paths, merges `OfficialSources`, and disambiguates duplicate names across registries.
- `Cache` clones remote repositories with `go-git` into the user cache directory and refreshes cached checkouts on subsequent runs.

### Interfaces and Contracts

```go
var OfficialSources = []string{...}

func ParseTemplateSelector(selector string) (TemplateSelector, error)
func ClassifyGenerateSelector(argument string) (ClassifiedGenerateSelector, error)
func LoadRegistry(sourceRoot string) (Registry, error)
func DefaultRegistry(ctx context.Context, progress io.Writer) ([]RegistryEntry, error)
func ResolveOfficialTemplateName(ctx context.Context, name string, progress io.Writer) (string, error)
func ResolveTemplateSource(ctx context.Context, workspaceRoot, selector string) (string, TemplateSelector, error)
func DetectProjectKind(root string) (ProjectKind, error)
```

## Implementation

Registry loading reads only declarations in `template_registry.templates`. Physical directories under `templates/` are never discovered unless explicitly declared.

Duplicate template names across official registries receive disambiguated labels, and a bare `:<name>` selector fails when more than one official registry declares it.

`DetectProjectKind` reads `workspace.kind` from `premise.yaml` without inspecting directory layouts or package files, allowing a repository to serve both generated projects and a `template_registry` cleanly.

## References

- [CLI Reference: `pm template`](../api/cli.md#pm-template)
- [Core Workspace API: Registries](../api/workspace.md#registries-templates-and-questionnaires)
- [Architecture overview](index.md)
- [Template module](template.md)
- [Generate module](generate.md)
- [Creating and Working with Projects](../guides/projects.md)
