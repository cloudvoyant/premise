---
title: CI
order: 1
---

# CI Providers

## Capabilities and shared setup basics

A CI backend in Premise provides **mise environment sync**, **workflow scaffolding**, **task checks & matrixing**, **releases & publishing**, and **preview/environment deploys**. Declare your CI provider in `premise.yaml` and scaffold the standard workflows with `pm init`:

```yaml
workspace:
  providers:
    ci: github
    versioning: svu
  release:
    floating_major_tags: false
    keep_v0: false
```

- **Environment sync:** CI installs the exact tool versions and env values pinned in `mise.toml` so local and remote runs match.
- **No dual maintenance:** CI plans and matrixes directly from the mise tasks defined in your workspace and projects.
- **Overriding CI:** Customize lifecycle stages by editing standard `mise.toml` tasks/hooks (`install`, `build`, `test`, `lint`, `format:check`, `publish`, `migrate`, `deploy`, `rollback`) instead of editing workflow YAML.
- **Release channels:** Include `[publish-rc]` in a PR commit message to cut a release candidate (`vX.Y.Z-rc.N`); merge to `main` for stable Conventional Commits releases (`vX.Y.Z`).

## Providers

- [GitHub](github.md) — Supported today (`on-commit.yml`, `on-merge.yml`, `on-deploy.yml`, `cloudvoyant/premise@v0`).
- [GitLab](gitlab.md) — Planned.
