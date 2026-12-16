---
title: Merge
order: 8
---

# Merge Module

## Overview

The merge module combines incoming registry root files, Mise configurations, structured config files (JSON, TOML, YAML), and native dependency lists without touching the live workspace. [Generate](generate.md) owns candidate staging, validation, file application, and rollback.

## Usage

Pass `MergeDecisions.Resolve` for deterministic non-interactive conflict resolution (a `nil` resolver prompts in the terminal):

```go
decisions := core.MergeDecisions{
    "scripts.build": {Choice: core.MergeChoiceUseSelected},
}
merged, err := core.MergeJSON("package.json", shared, client, decisions.Resolve)
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        Gen["Generate module (libs/core/generate.go)"]
        Backends["Package backends (go · bun · cargo)"]
    end

    subgraph Module["Merge (libs/core/merge.go · misex.go)"]
        FileTier["3-tier file merge policy"]
        StructMerge["MergeJSON · MergeTOML · MergeYAML"]
        DepMerge["MergeDependencies & MergeManifestDependencies"]
    end

    subgraph Deps["Callees and core deps"]
        PM["PackageManagerBackend (ParseDependencies · WriteDependencies)"]
        Resolver["MergeConflictResolver (terminal or scripted)"]
    end

    Gen --> FileTier
    Backends --> StructMerge
    Backends --> DepMerge
    FileTier --> Resolver
    StructMerge --> Resolver
    DepMerge --> PM
    DepMerge --> Resolver
```

- `Generate` calls `FileTier` for all non-native workspace files (`mise.toml`, ordered ignore files, and whole-file conflicts).
- Package-manager backends (`go`, `bun`, `cargo`) call `MergeDependencies` and `MergeJSON`/`MergeTOML`/`MergeYAML` so every ecosystem shares one conflict and semver upgrade policy.

### Data and Control Flow

File collisions follow three tiers:

```mermaid
flowchart TD
    Inputs["Shared and client file values"] --> Equal{"Absent or identical?"}
    Equal -->|Yes| Copy["Copy or keep value"]
    Equal -->|No| Mise{"Root mise.toml?"}
    Mise -->|Yes| Typed["Typed Mise composition"]
    Mise -->|No| Lines{"Ordered-line file?"}
    Lines -->|Yes| Ordered["Preserve line order and collapse adjacent duplicates"]
    Lines -->|No| Decision["Whole-file resolver: keep, replace, rename, or abort"]
```

Native dependency merging translates through each backend's parse/write hooks:

```mermaid
flowchart LR
    Shared["Shared manifest"] --> Parse["Backend: ParseDependencies"]
    Client["Client manifest"] --> Parse
    Parse --> Lists["Normalized Dependency lists"]
    Lists --> Merge["MergeDependencies (same major -> newer; cross major -> fail)"]
    Merge --> Write["Backend: WriteDependencies"]
    Client --> Write
    Write --> Result["Merged native manifest"]
```

### Interfaces and Contracts

```go
type MergeConflictResolver func(MergeConflict) (MergeDecision, error)

type Dependency struct {
    Name     string
    Scope    []string
    Version  string
    Options  any
    Indirect bool
}

func MergeJSON(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeTOML(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeYAML(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeDependencies(path string, shared, selected []Dependency, resolver MergeConflictResolver) ([]Dependency, error)
func MergeManifestDependencies(backend PackageManagerBackend, path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
```

Dependency collision rules (shared by native manifests and Mise tools):

- New scope and name: add dependency.
- Equal specification: keep once.
- Concrete versions in the same major: keep the newer version.
- Different major versions: fail.
- Different ranges, paths, or native options: invoke `MergeConflictResolver`.

## Implementation

Shared merge policy lives in `libs/core/merge.go`, and typed Mise merging lives in `libs/core/misex.go`. Native syntax parsing and validation remain in each backend under `libs/core/backends/`.

Structured document mergers (`MergeJSON`, `MergeTOML`, `MergeYAML`) combine nested objects, union distinct array elements in input order, and ask the resolver on unequal scalars. Writers preserve unrelated client settings; unchanged Cargo dependency lists preserve their original bytes, and Go keeps requirements direct if either input declares them directly.

## References

- [Core Workspace API: Merging](../api/workspace.md#merging)
- [Architecture overview](index.md)
- [Generate module](generate.md)
- [Package Manager module](package-manager.md)
- [ADR 0003: Template Root Merging](../../adr/0003-template-root-merging/ADR.md)
