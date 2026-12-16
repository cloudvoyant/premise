---
title: Configuration
order: 1
---

# Configuration Module

## Overview

The configuration module owns the typed, validated representation of `premise.yaml` and user-level `~/.config/premise/config.yaml`. It defines workspace identity, selected package managers, providers, discovered and declared projects, template registries, infrastructure settings, and release options. It does not inspect native package files, execute tasks, compute versions, or create Git tags.

## Usage

A minimal schema `0.3` manifest needs only `workspace.name` and `workspace.schema-version`:

```yaml
workspace:
  name: my-product
  schema-version: "0.3"
```

When omitted in schema `0.3`, `workspace.kind` defaults to `monorepo`, `workspace.providers` defaults to `tools: mise`, `tasks: mise`, `versioning: svu`, and `ci` inferred from `.gitlab-ci.yml` or `.github/workflows` (defaulting to `github`). On load, `0.3` workspaces auto-discover projects containing `mise.toml` under `apps/*`, `libs/*`, and `e2e/*`, merging explicit `workspace.projects` entries by name or path as overrides. Existing `0.2` manifests remain supported.

Load, update, and atomically save a manifest from Go:

```go
manifest, err := core.LoadManifest(filepath.Join(root, core.ManifestFilename))
if err != nil {
    return err
}

manifest.Workspace.PackageManagers = []string{"go", "cargo"}
return core.SaveManifest(filepath.Join(root, core.ManifestFilename), manifest)
```

Optional repository release flags belong under `workspace.release`:

```yaml
workspace:
  package_managers: [go, cargo]
  release:
    floating_major_tags: true
    keep_v0: true
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm init · config · ci · generate · release"]
        Siblings["project · registry · generate · ci · release · infra"]
    end

    subgraph Module["Configuration (libs/core/config.go)"]
        Manifest["Manifest loader, schema 0.3 discovery & validator"]
        Global["Global config store (~/.config/premise/config.yaml)"]
    end

    subgraph Deps["Callees and core deps"]
        YAML["gopkg.in/yaml.v3 (KnownFields)"]
        FS["OS filesystem (atomic temp-file rename)"]
    end

    CLI --> Manifest
    CLI --> Global
    Siblings --> Manifest
    Siblings --> Global
    Manifest --> YAML
    Manifest --> FS
    Global --> YAML
    Global --> FS
```

- CLI commands and nearly every core module call `Configuration` to load, validate, and persist `premise.yaml` and `~/.config/premise/config.yaml`.
- `Manifest` decodes strict YAML (`KnownFields`), applies schema `0.3` defaults and project auto-discovery, and validates structural invariants.
- `Global` manages user-level backend provider defaults (`pm config set` / `show`) and resolves convention state bucket URLs (`gs://<project>-premise-<slug>`).

### Interfaces and Contracts

```go
const ManifestFilename = "premise.yaml"

type Config struct {
    Workspace        Workspace         `yaml:"workspace"`
    TemplateRegistry *TemplateRegistry `yaml:"template_registry,omitempty"`
}

func NewManifest(name string) Config
func LoadManifest(path string) (Config, error)
func SaveManifest(path string, manifest Config) error
func FindManifest(start string) (manifestPath string, repoRoot string, err error)
func DefaultProviders() Providers

func (c Config) Validate() error
func (c *Config) AddProject(project Project) error
func (c Config) DeclaredTemplates() []Template
func (c Config) FindTemplate(name string) (Template, error)

func LoadGlobalConfig() (GlobalConfig, error)
func SaveGlobalConfig(path string, cfg GlobalConfig) error
func SetGlobalConfigValue(path, key, value string) error
func ResolveWorkspaceBackendURL(manifest Config, global GlobalConfig) (string, bool, error)
```

## Implementation

`LoadManifest` enables YAML `KnownFields`, rejects multiple YAML documents, normalizes nil slices, applies schema `0.3` defaults and `apps/*`, `libs/*`, and `e2e/*` discovery, and runs `Config.Validate`. Unknown keys fail instead of being ignored.

`Config.Validate` accepts schema versions `"0.2"` and `"0.3"` and enforces structural rules only (workspace kind, duplicate package managers, template paths, questionnaire fields, backend URLs, and project uniqueness). Backend registration and ecosystem conflicts stay in the release and generation layers so `Configuration` never imports backend implementations.

`SaveManifest` writes to a temporary file in the destination directory, syncs and closes it, and performs a same-directory rename so failed writes never corrupt an existing manifest.

## References

- [Manifest & Config API](../api/manifest.md)
- [Core Workspace API: Configuration](../api/workspace.md#configuration-and-manifests)
- [Architecture overview](index.md)
- [Project module](project.md)
- [Key Concepts](../key-concepts.md)
