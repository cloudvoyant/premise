---
title: Project
order: 3
---

# Project Module

## Overview

The project module defines project identity, convention directory mapping, schema `0.3` discovery rules, and CI platform selection. In schema `0.3`, Premise auto-discovers projects with a `mise.toml` under `apps/*`, `libs/*`, and `e2e/*`, while explicit `workspace.projects` entries act as overrides or optional template provenance. It does not resolve registries, materialize files, or duplicate task lists from `mise.toml`.

## Usage

Register or inspect projects in Go:

```go
project := core.Project{
    Name:     "billing",
    Template: "cloudvoyant/premise:premise-app",
    Version:  "0.1.0",
    Path:     "apps/billing",
}
if err := manifest.AddProject(project); err != nil {
    return err
}
```

Override CI target platforms on a project in `premise.yaml`:

```yaml
workspace:
  projects:
    - name: cli
      ci:
        check_platforms: [linux, macos, windows]
        release_platforms: [linux, macos, windows]
```

List discovered projects and platform eligibility from the CLI:

```console
$ pm projects ls --flow on-commit
web     apps/web     app  workspace  linux
smoke   e2e/smoke    e2e  workspace  linux
shared  libs/shared  lib  workspace  linux
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm projects ls · pm run · pm e2e"]
        Core["generate · ci · release · deploy"]
    end

    subgraph Module["Project (libs/core/config.go · ci.go)"]
        Identity["Project identity, discovery & KindDirectory"]
        Selector["CI platform & flow eligibility selector"]
    end

    subgraph Deps["Callees and core deps"]
        Config["Configuration (premise.yaml)"]
        FS["Workspace tree (apps/* · libs/* · e2e/*)"]
    end

    CLI --> Identity
    CLI --> Selector
    Core --> Identity
    Core --> Selector
    Identity --> Config
    Identity --> FS
    Selector --> Config
```

- CLI commands (`pm projects ls`, `pm run`, `pm e2e`) and core modules (`generate`, `ci`, `release`, `deploy`) resolve project paths and kinds through `Project`.
- `Identity` validates project names, maps `app`/`lib`/`e2e` to `apps`/`libs`/`e2e`, and resolves name collisions when `e2e/<name>` shares a folder name with `apps/<name>` or `libs/<name>` (renaming the suite `e2e-<name>`).
- `Selector` evaluates `ci.check_platforms`, `ci.release_platforms`, flow filters, and `--type` filters so `pm projects ls` and `pm ci plan` always agree.

### Interfaces and Contracts

```go
type Project struct {
    Name     string              `yaml:"name"`
    Template string              `yaml:"template,omitempty"`
    Version  string              `yaml:"version,omitempty"`
    Path     string              `yaml:"path,omitempty"`
    CI       PlatformDeclaration `yaml:"ci,omitempty"`
    Answers  map[string]string   `yaml:"answers,omitempty"`
    Package  *PackageDeclaration `yaml:"package,omitempty"`
}

type PlatformDeclaration struct {
    CheckPlatforms   []string `yaml:"check_platforms,omitempty"`
    ReleasePlatforms []string `yaml:"release_platforms,omitempty"`
}

func ValidateProjectName(name string) error
func KindDirectory(kind string) (string, error)
func SelectCIProjects(root string, manifest Config, flow CIFlow) ([]CIPlatformProject, error)
```

## Implementation

`Config.AddProject` checks name and path collisions, appends the record, sorts projects by path for deterministic YAML output, and revalidates the manifest. In schema `0.3`, `template` is optional and `path` can be omitted on an explicit override when `name` matches an auto-discovered project.

`pm generate` no longer persists questionnaire `answers` in `premise.yaml`, though legacy `0.2` manifests containing `answers` remain readable.

Checks default to `[linux]`, and release platforms default to none. Projects under `e2e/*` participate in CI checks (`test` plus any defined `build`, `format:check`, or `lint` tasks) and are excluded from package publication. Client infrastructure lives under `infra/` and has no project registration.

## References

- [CLI Reference: `pm projects ls`](../api/cli.md#pm-projects-ls)
- [Core Workspace API: Projects](../api/workspace.md#development-environment-and-projects)
- [Architecture overview](index.md)
- [Configuration module](configuration.md)
- [Generate module](generate.md)
- [Managing Premise Monorepos](../guides/monorepos.md)
