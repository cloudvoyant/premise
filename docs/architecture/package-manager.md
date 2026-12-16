---
title: Package Manager
order: 10
---

# Package Manager Module

## Overview

The package-manager module defines the `PackageManagerBackend` plugin contract that translates native Go, Bun, and Cargo manifests, dependency merges, static-analysis defaults, and release publication into one core interface. Core owns generation and release sequencing and never imports `libs/core/backends`.

## Usage

Enable active backends in `premise.yaml`:

```yaml
workspace:
  package_managers: [go, cargo, bun]
```

Register built-in backends at startup from Go callers (done automatically by `apps/premise`):

```go
if err := backends.RegisterPackageManagers(); err != nil {
    return err
}
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["apps/premise startup (registers backends)"]
        Core["generate · ci · release"]
    end

    subgraph Module["Package Manager (libs/core/package_manager_backend.go)"]
        Registry["Backend registry & ecosystem conflict check"]
        Contract["PackageManagerBackend & StaticAnalysisDefaults"]
    end

    subgraph Deps["Callees and core deps"]
        Go["backends.Go (go.mod · golangci-lint · gocyclo)"]
        Bun["backends.Bun (package.json · oxlint · oxfmt)"]
        Cargo["backends.Cargo (Cargo.toml · clippy · rustfmt)"]
        Merge["Merge module (MergeDependencies)"]
        Task["Task module (MiseTaskRunner)"]
    end

    CLI -.->|"registers"| Registry
    Core --> Registry
    Registry --> Contract
    Contract --> Go
    Contract --> Bun
    Contract --> Cargo
    Go --> Merge
    Bun --> Merge
    Cargo --> Merge
    Bun --> Task
    Cargo --> Task
```

- `apps/premise` registers `backends.Go`, `backends.Bun`, and `backends.Cargo` at startup so `libs/core` stays free of concrete backend imports.
- `generate` queries `ManagedWorkspaceFiles` and `PrepareGeneration` to merge native roots (`go.mod`, `Cargo.toml`, `package.json`) and regenerate locks inside disposable candidates.
- `ci` queries `StaticAnalysisDefaults` when a project omits `format`, `format:check`, `lint`, `lint:fix`, or `cyclo` in `mise.toml`.
- `release` queries `PreflightPublication`, `CreateGoReleaserConfig`, and `PublishPackages` in a fixed order.

### Data and Control Flow

```mermaid
flowchart LR
    Checks["Root and project checks"] --> Preflight["Git-distributed package preflight"]
    Preflight --> Tag["Shared tag and GitHub release"]
    Tag --> Packages["Registry publication (Cargo · Bun)"]
    Packages --> Deploy["Environment deployment"]
```

### Interfaces and Contracts

```go
func RegisterPackageManagerBackend(backend PackageManagerBackend) error
func StaticAnalysisDefaultsForProject(root, projectPath string, manifest Config) (StaticAnalysisDefaults, bool, error)

type PackageManagerBackend interface {
    ID() string
    Ecosystem() string
    SupportsPackages() bool

    GetPackageMetadata(root string, template Template) (PackageMetadata, bool, error)
    ValidatePackage(root string, template Template) error
    ParseDependencies(manifest []byte) ([]Dependency, error)
    WriteDependencies(manifest []byte, dependencies []Dependency) ([]byte, error)

    ManagedWorkspaceFiles() []string
    PrepareGeneration(PackageGenerationContext) ([]MergeEntry, error)

    WillPublishOk(context.Context, string, Template, string, string) (bool, error)
    PreflightPublication(context.Context, string, string, string) error
    PublishesFromGitTag() bool
    ReleaseTools(string, Config) ([]string, error)
    CreateGoReleaserConfig(root string, manifest Config) (string, error)
    ReleaseWorkspace(context.Context, string, io.Writer, io.Writer) (string, bool, error)
    PublishPackages(context.Context, string, string, string, io.Writer, io.Writer) error

    StaticAnalysisDefaults(root, projectPath string) (StaticAnalysisDefaults, bool, error)
}
```

## Implementation

### Native root ownership

- Go (`libs/core/backends/go.go`): owns root `go.mod` and `go.sum` as one shared module across `apps/` and `libs/`. Removes nested module files on generated projects and rejects existing independent modules instead of converting them. Setting `package.public: false` skips publication tasks while keeping code in the root module.
- Cargo (`libs/core/backends/cargo.go`): owns root workspace `Cargo.toml` and `Cargo.lock` while project crates keep their own manifests. Requests serial GoReleaser execution for Rust binaries.
- Bun (`libs/core/backends/bun.go`): owns root workspace `package.json` and `bun.lock` / `bun.lockb` while packages keep their own `package.json`.

### Ecosystem conflict protection

Two backends claiming the same `Ecosystem()` (for example `bun` and `pnpm` both claiming `npm`) fail validation during release and generation resolution so conflicting lockfiles never overwrite each other.

## References

- [Core Lifecycle API: Package manager backends](../api/lifecycle.md#package-manager-backends)
- [Architecture overview](index.md)
- [Merge module](merge.md)
- [Generate module](generate.md)
- [Release module](release.md)
- [Package Manager Providers](../providers/package-managers/index.md)
