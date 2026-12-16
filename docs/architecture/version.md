---
title: Version
order: 11
---

# Version Module

## Overview

The version module calculates Conventional Commits versions from Git tags, computes explicit SemVer bumps and release-candidate identifiers, enforces `keep_v0` rules, and validates package-publication versions. It returns version strings only and never creates tags or runs releases.

## Usage

Compute the next stable or release-candidate version from Go:

```go
next, err := core.NextVersion(root)
if err != nil {
    return err
}

rc, err := core.ReleaseCandidateVersion(root, os.Getenv("GITHUB_RUN_NUMBER"))
```

Validate a package version against a publication task:

```go
version, err := core.ValidatePackagePublicationVersion("v1.2.3", "publish")
// version == "1.2.3"
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm version current · next · bump · rc"]
        Core["ci · release · backends (cargo · bun)"]
    end

    subgraph Module["Version (libs/core/version.go)"]
        Calc["CurrentVersion · NextVersion · BumpedVersion · ReleaseCandidateVersion"]
        Policy["keep_v0 policy & ValidatePackagePublicationVersion"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration (KeepV0)"]
        SVU["caarlos0/svu Go SDK (mutex-guarded)"]
    end

    CLI --> Calc
    Core --> Calc
    Core --> Policy
    Calc --> Config
    Calc --> SVU
```

- `pm version`, `ci`, and `release` call `Calc` to determine current, next stable, explicit bump, or RC tags.
- `backends` (`cargo`, `bun`) call `ValidatePackagePublicationVersion` so every registry enforces identical stable vs. RC tag rules.

### Interfaces and Contracts

```go
type VersionBump string

const (
    VersionBumpPatch VersionBump = "patch"
    VersionBumpMinor VersionBump = "minor"
    VersionBumpMajor VersionBump = "major"
)

func CurrentVersion(root string) (string, error)
func NextVersion(root string) (string, error)
func ParseVersionBump(value string) (VersionBump, error)
func BumpedVersion(root string, bump VersionBump) (string, error)
func ValidateRCIdentifier(identifier string) error
func ReleaseCandidateVersion(root, identifier string) (string, error)
func ValidatePackagePublicationVersion(version, task string) (string, error)
```

## Implementation

Version calculation embeds the `svu` Go SDK directly rather than shelling out to an external binary. A package mutex guards `svu`'s working-directory evaluation so concurrent callers on different repositories do not race.

Only stable tags matching `vMAJOR.MINOR.PATCH` form the baseline. When none exists, the module starts from a virtual `v0.0.0` baseline so the first feature commit plans `v0.1.0` without creating a bootstrap tag.

When `workspace.release.keep_v0` is `true`, `NextVersion` and `ReleaseCandidateVersion` pass `svu.KeepV0()` (capping breaking changes on tagless repositories to minor), and `BumpedVersion(root, VersionBumpMajor)` returns an error until `keep_v0` is disabled or the repository reaches `v1.0.0`.

`ValidatePackagePublicationVersion` accepts `publish` only for stable SemVer and `publish:rc` only for prereleases, rejecting build metadata.

## References

- [CLI Reference: `pm version`](../api/cli.md#pm-version)
- [Core Lifecycle API: Versioning](../api/lifecycle.md#versioning)
- [Architecture overview](index.md)
- [Release module](release.md)
- [Automated CI](../guides/ci.md)
