---
title: Project
order: 3
---

# Project Module

## Purpose

The project module defines project identity, discovery, and optional provenance. In schema `0.3`, Premise auto-discovers projects with a `mise.toml` under `apps/*`, `libs/*`, and `e2e/*`. Explicit `workspace.projects` entries act as overrides or record template provenance (name, optional template selector and version, optional path when matching a discovered project, and CI platform settings).

## Design

### Usage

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

A project task is addressed by the resolved project name rather than by an arbitrary directory:

```go
err := core.RunProjectTask(ctx, root, "billing", "test", stdin, stdout, stderr)
```

### API

| API | Use |
| --- | --- |
| `Project` | Represent one entry in `workspace.projects` or an auto-discovered project. |
| `ValidateProjectName(name)` | Validate a project identifier. |
| `Config.AddProject(project)` | Register a project while enforcing unique names and paths. |
| `KindDirectory(kind)` | Map `app`, `lib`, or `e2e` to its conventional workspace directory (`apps`, `libs`, or `e2e`). |
| `RunProjectTask(ctx, root, project, task, ...)` | Resolve a discovered or declared project and execute one of its Mise tasks. |
| `HasProjectMiseConfigs(root)` | Report whether `apps/*`, `libs/*`, or `e2e/*` contain project-level Mise configuration. |

## Implementation Details

`Project` is part of the validated configuration model. `Config.Validate` requires a valid name and a normalized relative path inside the workspace, with unique names and paths across all resolved projects. When `e2e/<name>` shares a folder name with `apps/<name>` or `libs/<name>`, Premise names the discovered suite `e2e-<name>` so both coexist without name collisions. In schema `0.3`, `template` is optional and `path` may be omitted on an explicit override when `name` matches an auto-discovered project. `pm generate` no longer persists questionnaire `answers` in `premise.yaml`, though legacy `0.2` manifests containing `answers` remain readable.

`Config.AddProject` checks collisions, appends the record, sorts projects by path for deterministic YAML, and revalidates the complete manifest.

The project module records optional template provenance but does not resolve registries, materialize files, merge root configuration, or validate generated candidates. Those operations belong to the [Generate Module](generate.md). It also does not store a duplicate task list: tasks remain defined by the project’s Mise configuration and are resolved by the [Task Module](task.md).

### CI project selection

A project or registry template can declare `ci.check_platforms` and `ci.release_platforms`. Checks default to Linux; release platforms default to none. These are operating-system targets, not build tools. `pm projects ls --flow on-merge --platform-mode multi --json` explains the eligible project/platform pairs and exclusions. `--type` (`app`, `lib`, `e2e`), `--project`, `--platform`, and flow filters select from the same project declarations used by the CI planner. Projects under `e2e/*` participate in CI checks (`test` plus any defined `build`, `format:check`, or `lint` tasks) and are excluded from package publication.

```yaml
ci:
  check_platforms: [linux, macos, windows]
  release_platforms: [linux, macos, windows]
```

Project tasks remain in the project's `mise.toml`. Client infrastructure belongs to the workspace's configured `infra/` directory and has no project or template registration.
