---
title: Generate
order: 7
---

# Generate Module

## Overview

The generate module turns a registry template into a validated workspace project. It owns answer resolution, merge planning, disposable candidate staging, contract validation, atomic project publication, and root-file rollback. Package-manager backends own native manifest rules, and generation is create-only.

## Usage

Invoke the full interactive or answer-driven workflow:

```go
err := core.Generate(ctx, cwd, selector, core.GenerateOptions{
    Questionnaire: core.InteractiveQuestionnaire{},
}, output)
```

Or prepare a deterministic plan and apply it explicitly after registering backends:

```go
plan, err := core.BuildGeneratePlan(core.GenerateParameters{
    WorkspaceName:          "project",
    PackageManagers:        []string{"go"},
    RegistryRoot:           registry,
    RegistryWorkspaceFiles: []string{".gitignore"},
    TemplateRoot:           filepath.Join(registry, "templates", "premise-go-lib"),
    ClientRepoRoot:         workspace,
    ProjectPath:            "libs/billing",
    TemplateKind:           "lib",
    Substitutions: map[string]string{
        "example.com/premise-module": "github.com/acme/project",
        "premise-go-lib":             "billing",
    },
})
if err != nil {
    return err
}
return core.ApplyGeneratePlan(ctx, plan, output)
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm generate / pm g"]
    end

    subgraph Module["Generate (libs/core/generate.go)"]
        Plan["BuildGeneratePlan (staging & ownership)"]
        Apply["ApplyGeneratePlan (preflight, checks & rollback)"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration & Project"]
        Reg["Registry, Template & Questionnaire"]
        Merge["Merge module"]
        PM["PackageManagerBackend (go · bun · cargo)"]
        Task["Task module (Mise validation)"]
    end

    CLI --> Plan
    CLI --> Apply
    Plan --> Config
    Plan --> Reg
    Plan --> Merge
    Plan --> PM
    Apply --> Task
    Apply --> Config
```

- `pm generate` delegates the end-to-end workflow to `Generate` (which calls `BuildGeneratePlan` and `ApplyGeneratePlan`).
- `BuildGeneratePlan` resolves combined client and registry managers, assigns exclusive native root files to backends, merges generic root files via `Merge`, and stages a disposable workspace candidate.
- `ApplyGeneratePlan` preflights changed tool pins, runs workspace and project contracts with `PREMISE_TEMPLATE_TEST=1`, captures regenerated lockfiles, publishes root edits and the project directory, and rolls back on failure.

### Data and Control Flow

```mermaid
flowchart TD
    Candidate["Disposable workspace candidate"] --> Preflight["Preflight changed tool selectors"]
    Preflight --> Contracts["Run root and selected project contracts"]
    Contracts --> Result{"Checks pass?"}
    Result -->|No| Cleanup["Remove temporary stages"]
    Result -->|Yes| Outputs["Capture declared native root outputs"]
    Outputs --> Roots["Publish root files with backups"]
    Roots --> Project["Rename the new project"]
    Project --> Record["Record project provenance"]
    Roots -->|Failure| Rollback["Restore roots and remove project"]
    Project -->|Failure| Rollback
    Record -->|Failure| Rollback
    Record -->|Success| Cleanup
```

Registries can declare both `workspace_files` (merged on every generation) and `workspace_init_files` (copied only when missing so client quality rules stay untouched on later projects):

```mermaid
flowchart LR
    Defaults["workspace_init_files"] --> Missing{"Client file missing?"}
    Missing -->|Yes| Copy["Copy initial rule file"]
    Missing -->|No| Keep["Preserve client file"]
    Manifests["workspace_files"] --> Merge["Normal 3-tier merge"]
```

### Interfaces and Contracts

```go
type GenerateOptions struct {
    Questionnaire    Questionnaire
    ConflictResolver MergeConflictResolver
}

func Generate(ctx context.Context, cwd, selector string, options GenerateOptions, output io.Writer) error
func BuildGeneratePlan(request GenerateParameters) (*GeneratePlan, error)
func ApplyGeneratePlan(ctx context.Context, plan *GeneratePlan, output io.Writer) error
func ResolveSubstitutions(template Template, answers map[string]string) (map[string]string, error)
```

## Implementation

### Ownership and staging

`Generate` combines configured client managers with incoming registry managers. Registration makes a backend available, and configuration selects it. Core routes declared native files to their single owner before generic merging. Overlapping claims, duplicate outputs, path traversal, and unclaimed outputs fail before publication.

Core copies existing workspace source and configuration into every disposable candidate, excluding Git/Difflab metadata, generation stages, dependency caches, and build outputs. Unsupported symlinks and out-of-root local dependency paths fail cleanly.

### Validation and rollback

Tool preflight and final validation run in separate disposable copies. After checks pass, core captures provider-owned root manifests, lockfiles, and checksums from the final candidate while discarding incidental edits to sibling projects. Candidate dependency caches are never copied into the live workspace (run `pm install` afterward).

Root publication retains original bytes and file modes for rollback. If root publication, project rename, or manifest recording fails, core restores original root files and deletes the new project. Only the same-filesystem project rename is atomic; the overall sequence is best-effort rollback rather than a crash-safe transaction.

## References

- [CLI Reference: `pm generate`](../api/cli.md#pm-generate-alias-pm-g)
- [Core Workspace API: Generation](../api/workspace.md#generation)
- [Architecture overview](index.md)
- [Merge module](merge.md)
- [Registry module](registry.md)
- [ADR 0003: Template Root Merging](../../adr/0003-template-root-merging/ADR.md)
