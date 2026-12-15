---
title: Configuration
order: 1
---

# Configuration Module

## Purpose

The configuration module owns the typed, validated representation of `premise.yaml`. It defines workspace identity, selected package managers, providers, generated projects, template registries, templates, and questionnaire fields.

## Design

### Usage

A minimal schema `0.3` manifest needs only the workspace name and schema version:

```yaml
workspace:
  name: my-product
  schema-version: "0.3"
```

When omitted, `workspace.kind` defaults to `monorepo`, and `workspace.providers` defaults to `tools: mise`, `tasks: mise`, `versioning: svu`, and `ci` inferred from `.gitlab-ci.yml` or `.github/workflows` (defaulting to `github`). Legacy `0.2` `workspace.providers.infra` entries remain accepted on read, while infrastructure presence is determined from `workspace.infra` or `infra/{env,shared}/Pulumi.yaml`. On load, `0.3` workspaces also auto-discover projects containing `mise.toml` under `apps/*`, `libs/*`, and `e2e/*`, merging any explicit `workspace.projects` entries by name or path as overrides. Existing `schema-version: "0.2"` manifests remain fully supported, keeping explicit `workspace.projects` authoritative when declared.

```go
manifest, err := core.LoadManifest(filepath.Join(root, core.ManifestFilename))
if err != nil {
    return err
}

manifest.Workspace.PackageManagers = []string{"go", "cargo"}
return core.SaveManifest(filepath.Join(root, core.ManifestFilename), manifest)
```

Package managers are selected explicitly. The ordered list is also the provenance recorded for release resolution; publication targets are derived from eligible app and library projects (excluding `e2e/*`), not inferred from template declarations or native files:

```yaml
workspace:
  package_managers:
    - go
    - cargo
```

The list is ordered. Conflicts between managers in the same ecosystem are checked when registered backends are resolved for a release.

Optional repository release behavior belongs under `workspace.release`:

```yaml
workspace:
  release:
    floating_major_tags: true
    keep_v0: true
```

`floating_major_tags` advances the matching `vMAJOR` tag (such as `v0` or `v1`) after each stable GitHub release succeeds. `keep_v0` keeps breaking conventional commits on `v0.x.y` repositories within `v0` and blocks `pm version bump major` until disabled. Both default to `false`.

### API

| API | Use |
| --- | --- |
| `DefaultProviders()` | Return the convention-first workspace provider defaults (`github`, `mise`, `mise`, `svu`). |
| `NewManifest(name)` | Create a minimal in-memory `0.3` manifest without redundant default boilerplate. |
| `LoadManifest(path)` | Decode, apply defaults and `0.3` project auto-discovery, and validate one `premise.yaml`. |
| `SaveManifest(path, manifest)` | Validate and atomically replace a manifest. |
| `Config.Validate()` | Validate a manifest without filesystem writes. |
| `Config.DeclaredTemplates()` | Return template-registry declarations. |
| `Config.FindTemplate(name)` | Resolve one declared template by name. |
| `Config.AddProject(project)` | Add a generated-project record while enforcing unique names and paths. |
| `FindManifest(start)` | Walk upward from a path to locate the owning manifest. |
| `InitializeWorkspace(root, template)` | Create a new monorepo manifest and root Mise configuration. |
| `InitializeTemplateRegistry(root)` | Create a new template-registry manifest and templates directory. |

## Implementation Details

`LoadManifest` uses YAML known-field checking, rejects multiple YAML documents, normalizes nil project and template slices, applies default `kind` and `providers` values, merges auto-discovered `apps/*`, `libs/*`, and `e2e/*` projects for `0.3` workspaces (or when `workspace.projects` is empty), and then calls `Config.Validate`. Unknown keys therefore fail instead of being silently ignored.

`Config.Validate` accepts schema versions `"0.2"` and `"0.3"`, and checks workspace kind, package-manager IDs, duplicate package-manager declarations, template names and paths, workspace-file patterns, questionnaire contracts, substitutions, backend URLs or named backends, and project uniqueness. Validation is structural; backend registration and ecosystem conflicts are release-time concerns because configuration does not import implementations.

`SaveManifest` writes to a temporary file in the destination directory, syncs and closes it, then uses a same-directory rename. A failed write does not partially replace the existing manifest.

The configuration module does not inspect native package files, execute tasks, calculate versions, or publish releases. Those responsibilities belong to package-manager, task, version, and release modules. It also does not create tags or credentials; release preflight and publication own those boundaries.
