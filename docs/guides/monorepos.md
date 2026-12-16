---
title: Managing Premise Monorepos
order: 2
---

# Managing Premise monorepos

A schema `0.3` workspace auto-discovers applications under `apps/*`, libraries under `libs/*`, and end-to-end suites under `e2e/*` whenever they contain a `mise.toml`. Optional `workspace.projects` entries in `premise.yaml` override discovered defaults or record template provenance, while `0.2` manifests with explicit `workspace.projects` remain supported. Each project owns its `mise.toml`, and root Mise configuration supplies shared tools and workspace tasks.

## Add and inspect projects

```sh
pm g :premise-tanstack-start-app
pm g :premise-e2e
pm install
```

Inspect discovered projects and CI eligibility:

```console
$ pm projects ls --flow on-commit
web     apps/web     app  workspace  linux
smoke   e2e/smoke    e2e  workspace  linux
shared  libs/shared  lib  workspace  linux

$ pm projects ls --type e2e --json
[
  {
    "name": "smoke",
    "path": "e2e/smoke",
    "kind": "e2e",
    "source": "workspace",
    "check_platforms": ["linux"],
    "release_platforms": [],
    "eligible": true,
    "exclusion_reasons": []
  }
]
```

Templates define the app, library, or E2E suite contract and runnable tasks. Generation creates new projects and does not update existing projects. End-to-end projects under `e2e/*` run in CI checks and are excluded from package publication. See [project creation](projects.md) for registry selectors and template authoring.

## Run workspace tasks

```sh
pm run web:test
pm e2e web local --playback
pm run web:e2e preview --branch feature/login --record
mise run --jobs 1 '//...:build'
mise run --jobs 1 '//...:test'
```

Any project can define an `e2e` task as a custom hook for its E2E stage. If not specified, `pm e2e <project> [env] [flags...]` and `pm run <project>:e2e [env] [flags...]` fall back to `e2e/<project>` and run `install -> build -> test <env> [flags...] -> clean`. Use a project selector for one project and Mise selectors for workspace fan-out. Root files shared by template registries follow the [generation merge rules](../architecture/generate.md).

## Check and release changes

[Automated CI](ci.md) describes checks, runner selection, releases, previews, and environment promotion. Only workspaces with infrastructure create deployment environments. Libraries use release publication without environment deployment.
