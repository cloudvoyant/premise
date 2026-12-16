---
title: Automated CI
order: 7
---

# Using automated CI

## Check a change

```sh
pm ci flow on-commit --release none
pm projects ls --flow on-commit --json
```

Example plan output for a multi-platform Cargo workspace (`mode: "matrix"`):

```console
$ pm ci plan --flow on-commit --json
{
  "mode": "matrix",
  "has_infra": false,
  "has_env_infra": false,
  "has_shared_infra": false,
  "has_github_release": true,
  "has_publishable_packages": true,
  "has_submodules": false,
  "submodules": "false",
  "has_native": true,
  "matrix": [
    { "project": "public-lib", "platform": "linux", "runner": "ubuntu-22.04", "checks": true, "native": false, "artifact": "public-lib-linux" },
    { "project": "cli", "platform": "linux", "runner": "ubuntu-22.04", "checks": true, "native": true, "artifact": "cli-linux" },
    { "project": "cli", "platform": "macos", "runner": "macos-latest", "checks": false, "native": true, "artifact": "cli-macos" },
    { "project": "cli", "platform": "windows", "runner": "windows-2022", "checks": false, "native": true, "artifact": "cli-windows" }
  ],
  "migrations": []
}
```

The flow runs project checks (`build`, `test`, `format:check`, `lint`, and `cyclo`). When a project omits `format`, `lint`, or `cyclo` from `mise.toml`, supported `go`, `bun`, and `cargo` backends supply defaults and tools. Project tasks always win. When `.gitmodules` exists at the repository root, `pm ci plan` emits `has_submodules=true` and `submodules=recursive` so generated workflows check out submodules recursively with no `premise.yaml` fields. See [CI lifecycle hooks and linting](ci-hooks-and-linting.md) for task order and root hook behavior, and [CI](../architecture/ci.md) for module internals.

## Branches, merges, and manual deployment

```mermaid
flowchart TD
    Branch[Feature branch push] --> Checks[Checks and RC publication]
    Checks --> Preview[Preview infra, migrations, app deployment]
    Merge[Merge to main] --> Stable[Checks and stable publication]
    Stable --> Dev[Shared infra, then dev infra, migrations, app deployment]
    Merge --> Cleanup[Destroy merged branch preview]
    Delete[Branch deletion] --> Cleanup
    Manual[Manual on-deploy] --> Promote[Promote retained artifacts to dev, stage, prod, or apply shared]
```

`on-commit.yml` creates or updates previews on feature pushes when `has_env_infra` is `true`, and runs read-only shared infrastructure preview (`pm infra setup --env shared` and `pm infra plan --env shared`, without apply) when `has_shared_infra` is `true` and `has_env_infra` is `false`. Pull requests run checks without publishing. `on-merge.yml` applies `infra/shared` first and then `dev` inside `deploy-dev` on `main` after checks and publication, and destroys previews after merge or branch deletion when `has_env_infra` is `true`. Shared-only platform repositories with no `apps/` or `libs/` emit `mode=none`, run their root `on-commit` and `on-merge` hooks, preview `infra/shared` on commit, and apply `infra/shared` on merge while skipping preview and `dev` steps. `on-deploy.yml` is manual-only and supports `shared`, `dev`, `stage`, `prod`, and `preview`. Libraries publish artifacts without creating GitHub deployment environments. Workspaces without infrastructure omit the manual deployment workflow. Running `pm infra setup` adds it later.

Hosted `macos` targets run on `macos-latest`. On `windows-2022`, `cloudvoyant/premise@v0` ensures `unzip` is available before `jdx/mise-action` and falls back to building `pm.exe` with Go `1.25` when `install-premise: pre-built` is requested. On Linux and macOS, `action.yml` passes a scoped `PREMISE_GITHUB_TOKEN` to `install.sh` so `/releases/latest` lookups stay authenticated on floating tags such as `@v0`.

For a local environment flow, select an existing release:

```sh
export PM_RELEASE=COMMIT_SHA
pm ci flow on-commit --environment preview --branch feature/login --release none
pm ci flow on-deploy --environment stage
pm ci flow on-merge --environment preview --branch feature/login --release none
```

Each environment uses the [migration and deployment order](migrations.md). Hosted workflows run separate infrastructure, migration, and application steps. GitHub concurrency serializes an environment, and Pulumi locks its state during updates.

Deployment credentials use OAuth, workload identity, or protected CI secrets. Run `pm infra auth --ci` before infrastructure work. Mise installs the tools. See [secrets and configuration](secrets-and-config.md) and [provider authentication](../providers/index.md).

## Publish a release

Check the next version or build files without publication:

```console
$ pm version current
v0.1.0

$ pm version next
v0.2.0

$ pm release --dry-run
$ pm release --build
```

Publish from a clean checkout after checks pass:

```sh
pm release
```

Generated workflows use `cloudvoyant/premise@v0` and install the latest stable CLI by default. Premise enables `workspace.release.floating_major_tags: true` in `premise.yaml`, so `pm release` moves the major tag after each successful stable GitHub release. Other GitHub Action repositories can enable the same setting so consumers can pin `@v0` or `@v1` without editing workflow references for each release.

The generated main-branch workflow publishes stable releases. It creates or reuses the release tag, publishes downloadable files, then publishes eligible language packages.

For an RC that another repository must test, include the exact marker in a feature-branch commit:

```sh
git commit -m 'feat: add deployment support [publish-rc]'
git push
```

Wait for publication before selecting that RC in the dependent repository. Keep the action and CLI on the same version. Pull requests run checks without publishing. See [Release](../architecture/release.md) for staged publication and credential setup.
