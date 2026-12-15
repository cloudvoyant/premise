---
title: GitHub
order: 1
---

# GitHub

GitHub Actions is Premise's currently supported CI provider.

## Workflows

`pm init` scaffolds three repository workflows powered by `cloudvoyant/premise@v0`:

- **`.github/workflows/on-commit.yml`** — Runs workspace checks, task fan-out, optional `[publish-rc]` release candidates, and feature-branch preview deploys.
- **`.github/workflows/on-merge.yml`** — Runs checks, publishes stable `vX.Y.Z` GitHub Releases and packages, advances optional floating `vMAJOR` tags, cleans up merged branch previews, and deploys `dev`.
- **`.github/workflows/on-deploy.yml`** — Manual `workflow_dispatch` promotion to `stage` or `prod`.

## Authentication and secrets

- `GH_TOKEN` (`github.token`) handles release tagging, GitHub Releases, and floating major tags.
- `id-token: write` enables OIDC federation for `pm infra auth --ci` without static cloud keys.
- `NODE_AUTH_TOKEN` (`NPM_TOKEN`) and `CRATES_TOKEN` authorize optional npm and crates.io package publication.

See the [Automated CI guide](../../guides/ci.md) for the full lifecycle.
