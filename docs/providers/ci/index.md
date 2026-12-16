---
title: CI
order: 1
---

# CI Providers

## Capabilities and shared setup basics

A CI backend in Premise provides mise environment sync, workflow scaffolding, task checks and matrixing, releases and publishing, and preview or environment deploys. In schema `0.3`, Premise infers `ci` from `.github/workflows` (defaulting to `github`) and defaults `versioning` to `svu`. `premise.yaml` only needs optional release or provider overrides:

```yaml
workspace:
  release:
    floating_major_tags: true
    keep_v0: false
```

- Environment sync: CI installs the exact tool versions and env values pinned in `mise.toml` so local and remote runs match.
- Single source of truth: CI plans and matrixes directly from the mise tasks defined in your workspace and projects.
- CI overrides: Customize lifecycle stages in `mise.toml` (`install`, `build`, `test`, `lint`, `format:check`, `cyclo`, `publish`, `migrate`, `deploy`, `rollback`) instead of editing workflow YAML.
- Release channels: Include `[publish-rc]` in a PR commit message to cut a release candidate (`vX.Y.Z-rc.N`). Merge to `main` for stable Conventional Commits releases (`vX.Y.Z`).

## Providers

- [GitHub](github.md): Supported today (`on-commit.yml`, `on-merge.yml`, `on-deploy.yml`, `cloudvoyant/premise@v0`).
- [GitLab](gitlab.md): Planned.
