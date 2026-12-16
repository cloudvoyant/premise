---
title: Release
order: 12
---

# Release Module

## Overview

The release module plans repository releases, preflights package backends, creates or reuses SemVer tags (plus optional floating `vMAJOR` tags), merges GoReleaser artifact definitions, publishes GitHub Releases, and invokes language-package publication in a fixed order.

## Usage

Run local dry-runs, snapshot builds, or full releases:

```sh
pm release             # prepare and publish the stable release
pm release --dry-run   # report the plan without changing the repository
pm release --build     # build snapshot artifacts without publishing
```

Run staged CI convergence commands:

```sh
pm release preflight --channel rc --expected-version v1.2.3-rc.1
pm release publish --channel rc --expected-version v1.2.3-rc.1 --files-dir /tmp/native-files
pm release packages --channel rc --expected-version v1.2.3-rc.1
```

For tandem PR validation, include `[publish-rc]` in a feature-branch commit message, wait for publication, and test that exact RC in the dependent repository. Package publication uses repository or organization CI secrets and never creates a GitHub deployment environment.

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm release · preflight · publish · packages"]
        Action["GitHub Actions (on-commit · on-merge)"]
    end

    subgraph Module["Release (libs/core/release.go · release_backends.go)"]
        Planner["PlanStableRelease & preflight checks"]
        Publisher["Tagging, floating vMAJOR & GoReleaser"]
        PkgPub["PublishReleasePackages"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration & Version"]
        PM["PackageManagerBackend (go · bun · cargo)"]
        Git["Git extension (gitx)"]
        Mise["Mise + GoReleaser (temporary config)"]
    end

    CLI --> Planner
    CLI --> Publisher
    CLI --> PkgPub
    Action --> CLI
    Planner --> Config
    Planner --> PM
    Publisher --> Git
    Publisher --> PM
    Publisher --> Mise
    PkgPub --> PM
```

- `pm release` and hosted workflows invoke `Planner`, `Publisher`, and `PkgPub` in distinct jobs so registry tokens stay isolated to the package publication step.
- `Publisher` validates staged native files, creates or reuses the Git tag, runs GoReleaser through a pinned Mise tool environment, and updates optional floating `vMAJOR` tags.
- `PkgPub` delegates registry uploads (`crates.io`, npm) to each enabled `PackageManagerBackend`.

### Data and Control Flow

```mermaid
sequenceDiagram
    participant CI
    participant CLI as Premise CLI
    participant GH as GitHub Release
    participant Registry as Package Registry

    CI->>CLI: pm release preflight --channel stable|rc --expected-version vX.Y.Z
    CLI-->>CI: Validated workspace deps & credentials
    CI->>CLI: pm release publish --expected-version vX.Y.Z --files-dir /tmp/native-files
    CLI->>CLI: Verify complete native artifact set
    CLI->>GH: Create or reuse tag, run GoReleaser, advance optional vMAJOR
    CI->>CLI: pm release packages --expected-version vX.Y.Z
    CLI->>Registry: Publish eligible Go/Bun/Cargo packages
```

### Interfaces and Contracts

```go
type ReleasePlan struct {
    Version  string
    ReuseTag bool
    Skip     bool
}

type ReleasePublishOptions struct {
    Channel          string
    ExpectedVersion  string
    TriggeringCommit string
    FilesDir         string
    ExpectedGroups   []string
}

func PlanStableRelease(ctx context.Context, root string) (ReleasePlan, error)
func BuildReleaseArtifacts(ctx context.Context, root string, stdout, stderr io.Writer) error
func PreflightReleasePackages(ctx context.Context, root, channel, expectedVersion string, stdout, stderr io.Writer) error
func PublishRelease(ctx context.Context, root string, options ReleasePublishOptions, stdout, stderr io.Writer) (ReleasePlan, error)
func PublishReleasePackages(ctx context.Context, root, channel, expectedVersion string, stdout, stderr io.Writer) (ReleasePlan, error)
```

## Implementation

### GoReleaser isolation and floating tags

`Release` asks each selected backend for GoReleaser fragments, merges `builds` and `archives`, rejects unknown sections or duplicate IDs, writes a temporary config file, executes pinned GoReleaser via Mise with package-registry credentials stripped, and deletes the temporary config afterward.

When `workspace.release.floating_major_tags` is `true`, stable publication force-pushes the matching `vMAJOR` tag on `origin` after GoReleaser succeeds (skipping RCs, failed runs, and older patch releases when a higher stable tag in the same major already exists). On push failure, Premise restores the local ref.

### CI staging and Cargo workspace siblings

Project `release:build` tasks copy native outputs into the flow output directory without tagging. The convergence publish job downloads every required native artifact and checks completeness before creating the tag.

Cargo requires every dependency of a published crate to include a `version` requirement (`cargo publish` rejects path-only sibling entries). `pm release preflight` checks this upfront and fails with an actionable error instead of rewriting `Cargo.toml` files.

## References

- [CLI Reference: `pm release`](../api/cli.md#pm-release)
- [Core Lifecycle API: Releases](../api/lifecycle.md#releases)
- [Architecture overview](index.md)
- [Version module](version.md)
- [Package Manager module](package-manager.md)
- [Automated CI](../guides/ci.md)
