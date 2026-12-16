---
title: CLI Reference
order: 1
---

# CLI Reference

Premise installs as `premise` with the short alias `pm`. Every command exits `0` on success and non-zero on error.

## Quick index

- Workspace and scaffolding: [`pm init`](#pm-init), [`pm generate`](#pm-generate-alias-pm-g), [`pm template`](#pm-template)
- Tasks, projects, and E2E: [`pm install`](#pm-install-alias-pm-i), [`pm run`](#pm-run), [`pm e2e`](#pm-e2e), [`pm projects ls`](#pm-projects-ls)
- CI and releases: [`pm ci plan`](#pm-ci-plan), [`pm ci flow`](#pm-ci-flow), [`pm version`](#pm-version), [`pm release`](#pm-release)
- Infrastructure and deployments: [`pm infra`](#pm-infra), [`pm migrate`](#pm-migrate), [`pm deploy`](#pm-deploy)
- Secrets, config, and updates: [`pm secrets pull`](#pm-secrets-pull), [`pm secrets push`](#pm-secrets-push), [`pm config`](#pm-config), [`pm update`](#pm-update)

---

## Workspace and scaffolding

### `pm init`

Initialize a monorepo workspace or template registry while preserving existing files.

```sh
pm init [--kind monorepo|template-registry] [--infra] [--pulumi-lang <lang>] [--pulumi-version <ver>]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--kind` | `string` | `"monorepo"` | Workspace kind: `monorepo` or `template-registry`. |
| `--infra` | `bool` | `false` | Scaffold client-owned `infra/env` and `infra/shared` Pulumi starters and `on-deploy.yml`. |
| `--pulumi-lang` | `string` | Prompt | Official Pulumi language starter (`go`, `typescript`, `python`, and others). |
| `--pulumi-version` | `string` | Existing/tested | Pulumi version pinned in root `mise.toml`. |

Example:

```console
$ pm init
Does this workspace need infrastructure? [y/N] n
Initialized /path/to/my-workspace/premise.yaml
```

Errors:

- Fails if `--infra` is passed and any files already exist under `infra/`.

### `pm generate` (alias: `pm g`)

Generate a new project under `apps/`, `libs/`, or `e2e/` from an official or custom template registry.

```sh
pm generate [selector] [--answer key=value ...]
```

| Argument / Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `selector` | `string` | Interactive picker | `<owner>/<repo>`, `<owner>/<repo>:<template>`, `:<template>` (unique official match), or `.:<template>`. |
| `--answer` | `key=value` | `[]` | Repeatable questionnaire answer for non-interactive generation. |

Example:

```console
$ pm generate :premise-app --answer name=cli
```

Errors:

- Fails if the destination project directory already exists (generation is create-only).
- Fails if a bare `:<template>` selector matches multiple official registries.
- Fails and rolls back root edits if candidate contract validation fails.

### `pm template`

Author and test local template registries.

```sh
pm template init [app|lib|e2e]
pm template ls            # alias: list
pm template test
pm template detect
```

| Subcommand             | Description                                                   |
| ---------------------- | ------------------------------------------------------------- |
| `init [app\|lib\|e2e]` | Create a template skeleton and register it in `premise.yaml`. |
| `ls`                   | Print declared template names.                                |
| `test`                 | Run required Mise task contracts for every declared template. |
| `detect`               | Print `workspace.kind`.                                       |

Example:

```console
$ pm template ls
premise-app
premise-e2e
premise-lib
```

---

## Tasks, projects, and E2E

### `pm install` (alias: `pm i`)

Install pinned Mise tools from root and project `mise.toml` files, then run the workspace `install` task.

```sh
pm install
```

Errors:

- Fails if run outside a workspace containing `premise.yaml` and root `mise.toml`.

### `pm run`

Execute a root Mise task or a single project task.

```sh
pm run <task|project:task> [args...]
```

| Argument | Type | Required | Description |
| --- | --- | --- | --- |
| `<task\|project:task>` | `string` | Yes | Root task name (`build`) or project-qualified selector (`api:test`). |
| `[args...]` | `[]string` | No | Arguments forwarded directly to Mise. |

Example:

```sh
pm run api:test -- -run TestHealth
pm run build
```

Errors:

- Fails if the project name does not match a discovered or declared project in `premise.yaml`.

### `pm e2e`

Run a project's E2E stage against `local`, `preview`, `dev`, `stage`, or `prod`.

```sh
pm e2e <project> [local|preview|dev|stage|prod] [--branch <name>] [--backend <value>] [task-flags...]
```

| Argument / Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `<project>` | `string` | Required | Target project name. Runs its `e2e` task if defined, or falls back to `e2e/<project>`. |
| `[env]` | `string` | `"local"` | Target environment (`local`, `preview`, `dev`, `stage`, `prod`). |
| `--branch` | `string` | Current branch | Branch identity for `preview` stacks. |
| `--backend` | `string` | Manifest / global | Named backend or direct URL override for remote environments. |
| `[task-flags...]` | `[]string` | `[]` | Forwarded flags (`--record`, `--playback`, `--live`, `--smoke`, `--extended`, `--filter`). |

Example:

```sh
pm e2e web local --playback
pm e2e web preview --branch feature/login --record
```

### `pm projects ls`

List discovered and declared projects with their CI flow and platform eligibility.

```sh
pm projects ls [--flow <flow>] [--type app|lib|e2e] [--eligibility eligible|excluded|all] [--platform-mode single|multi] [--json]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--flow` | `string` | `"on-commit"` | Target flow (`on-commit`, `on-merge`, `on-deploy`). |
| `--type` | `string` | All | Filter by `app`, `lib`, or `e2e`. |
| `--eligibility` | `string` | All | Filter by `eligible`, `excluded`, or `all`. |
| `--platform-mode` | `string` | Auto | Evaluate for `single` or `multi` platform execution. |
| `--json` | `bool` | `false` | Emit a JSON array instead of tabular text. |

Example:

```console
$ pm projects ls --flow on-commit
web     apps/web     app  workspace  linux
smoke   e2e/smoke    e2e  workspace  linux
shared  libs/shared  lib  workspace  linux
```

---

## CI and releases

### `pm ci plan`

Compute runner mode (`single`, `matrix`, or `none`), matrix rows, submodule checkout settings, infrastructure flags, and migration groups.

```sh
pm ci plan [--flow <flow>] [--env <env>] [--branch <name>] [--json | --ci-output | --github-output]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--flow` | `string` | `"on-commit"` | Target CI flow (`on-commit`, `on-merge`, `on-deploy`). |
| `--env` | `string` | None | Deployment environment for optional migration planning. |
| `--branch` | `string` | Current branch | Preview branch identity. |
| `--json` | `bool` | `false` | Emit the `CISchedule` JSON document. |
| `--ci-output` | `bool` | `false` | Emit step outputs via the configured CI provider adapter. |
| `--github-output` | `bool` | `false` | Compatibility alias for GitHub Actions outputs. |

Example:

```console
$ pm ci plan --flow on-commit --json
{
  "mode": "single",
  "runner": "ubuntu-22.04",
  "has_infra": false,
  "has_submodules": false,
  "matrix": []
}
```

### `pm ci flow`

Run one CI lifecycle locally or inside a hosted runner.

```sh
pm ci flow <on-commit|on-merge|on-deploy> [flags]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--project` | `string` | All | Restrict execution to one project. |
| `--platform` | `string` | Host OS | Target platform (`linux`, `macos`, `windows`). |
| `--environment` | `string` | None | Deployment environment (`shared`, `dev`, `stage`, `prod`, `preview`). |
| `--branch` | `string` | Current branch | Preview branch identity. |
| `--backend` | `string` | Manifest / global | Infrastructure backend override. |
| `--channel` | `string` | None | Artifact channel (`stable` or `rc`). |
| `--version` | `string` | None | Artifact version for native staging. |
| `--output-dir` | `string` | None | Absolute directory for staged native release files. |
| `--release` | `string` | `"none"` | Release mode (`none`). Publish with `pm release` after checks pass. |
| `--root-only` | `bool` | `false` | Run only the root flow hook (used by matrix `plan` jobs). |
| `--skip-root` | `bool` | `false` | Skip the root flow hook (used by matrix workers). |

### `pm version`

Calculate Conventional Commits versions from Git history.

```sh
pm version current
pm version next
pm version bump <patch|minor|major>
pm version rc [--identifier <id>]
```

| Subcommand | Flags | Description |
| --- | --- | --- |
| `current` | None | Print the latest reachable stable SemVer tag. |
| `next` | None | Print the next stable version derived from commits since the last stable tag. |
| `bump <patch\|minor\|major>` | None | Print the next explicit component bump. |
| `rc` | `--identifier <id>` | Print the next prerelease version (`vX.Y.Z-rc.<id>`). |

Example:

```console
$ pm version current
v0.1.0

$ pm version next
v0.2.0
```

Errors:

- `pm version bump major` fails when `workspace.release.keep_v0` is `true` on a `v0.x.y` repository.

### `pm release`

Build, preflight, tag, and publish GitHub Releases and language packages.

```sh
pm release [--dry-run] [--build]
pm release preflight --channel <stable|rc> --expected-version <vX.Y.Z>
pm release publish --channel <stable|rc> --expected-version <vX.Y.Z> [--files-dir <dir>]
pm release packages --channel <stable|rc> --expected-version <vX.Y.Z>
```

| Flag | Applies to | Default | Description |
| --- | --- | --- | --- |
| `--dry-run` | `release` | `false` | Print the release plan without modifying Git or registries. |
| `--build` | `release` | `false` | Build GoReleaser snapshot artifacts without publishing. |
| `--channel` | `preflight`, `publish`, `packages` | `"stable"` | Release channel (`stable` or `rc`). |
| `--expected-version` | `preflight`, `publish`, `packages` | Required in CI | Exact SemVer tag expected for the release. |
| `--files-dir` | `publish` | None | Directory containing staged native artifacts from matrix rows. |

Errors:

- `preflight` fails if workspace sibling Cargo crates omit a `version` requirement, if target versions already exist in registries, or if required registry tokens (`NODE_AUTH_TOKEN`, `CRATES_TOKEN`) are missing.

---

## Infrastructure and deployments

### `pm infra`

Manage Pulumi stacks, cloud authentication, and saved state queries.

```sh
pm infra setup [--env <env>] [--branch <name>] [--backend <val>] [--pulumi-lang <lang>] [--pulumi-version <ver>]
pm infra auth [--ci] [--env <env>] [--env-file <path>]
pm infra init --env <env> [--branch <name>] [--backend <val>]
pm infra plan --env <env> [--branch <name>] [--backend <val>]      # alias: preview
pm infra apply --env <env> [--branch <name>] [--backend <val>] [--yes]
pm infra destroy --env <env> [--branch <name>] [--backend <val>] [--yes]
pm infra exists --env <env> [--branch <name>] [--backend <val>]
pm infra output --env <env> [--branch <name>] [--backend <val>]
pm infra query --env <env> (--output <name> | --resource <ref> --property <path>) [--type <urn-type>] [--json] [--show-secrets]
```

Common stack flags:

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--env` | `string` | Required | Target environment: `shared`, `dev`, `stage`, `prod`, or `preview`. |
| `--branch` | `string` | Current branch | Feature branch identity for `preview` stacks. |
| `--backend` | `string` | Manifest / global | Named backend or direct URL (`gs://`, `s3://`, `azblob://`, `file:///`). |
| `--yes` | `bool` | `false` | Approve `apply` or `destroy` non-interactively. |

Additional `auth` and `query` flags:

| Subcommand | Flag | Type | Description |
| --- | --- | --- | --- |
| `auth` | `--ci` | `bool` | Authenticate via CI OIDC identity and unpack `PM_CI_VARS` / `PREMISE_CI_SECRETS`. |
| `auth` | `--env-file` | `string` | Append credential paths and resolved secrets to a CI env file (such as `$GITHUB_ENV`). |
| `query` | `--output` | `string` | Exported stack output name. |
| `query` | `--resource`, `--property`, `--type` | `string` | Saved resource logical name or URN, property path (`id`, `urn`, `type`, dotted path), and optional type filter. |
| `query` | `--json`, `--show-secrets` | `bool` | Encode value as JSON, or decrypt secret values explicitly. |

Errors:

- `pm infra setup` fails without modifying files if anything already exists under `infra/`.
- `pm infra destroy` requires interactive confirmation for persistent stacks (`shared`, `dev`, `stage`, `prod`).
- `pm infra query` exits non-zero when a selector is missing or matches multiple resources.

### `pm migrate`

Run discovered or declared application `migrate` Mise tasks.

```sh
pm migrate --env <dev|stage|prod|preview> [--branch <name>] [--backend <val>] [--group <name>]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--env` | `string` | Required | Target environment (`dev`, `stage`, `prod`, or `preview`). |
| `--branch` | `string` | Current branch | Preview branch identity. |
| `--backend` | `string` | Manifest / global | Backend override propagated via `PM_INFRA_BACKEND`. |
| `--group` | `string` | All groups | Run one declared migration group. |

### `pm deploy`

Run application `deploy`, `health`, and optional post-health `e2e` tasks, invoking client `rollback` tasks on deploy or health failure.

```sh
pm deploy --env <dev|stage|prod|preview> --release <rev> [--branch <name>] [--backend <val>]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--env` | `string` | Required | Target environment (`dev`, `stage`, `prod`, or `preview`). |
| `--release` | `string` | Required | Immutable release revision passed to deploy tasks. |
| `--branch` | `string` | Current branch | Preview branch identity. |
| `--backend` | `string` | Manifest / global | Backend override. |

Errors:

- Deploy or health failures invoke the client `rollback` task and still exit non-zero.
- Post-health `e2e` failures exit non-zero without triggering rollback.

---

## Secrets, global config, and updates

### `pm secrets pull`

Generate private local env files through project `secrets:pull` tasks, or export resolved `fnox` secrets directly to stdout.

```sh
pm secrets pull [--project <name>] [--env <dev|stage|prod|preview>] [--branch <name>] [--format shell|dotenv|json]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--project` | `string` | All with `secrets:pull` | Target application project. |
| `--env` | `string` | `"dev"` | Environment and `fnox` profile name. |
| `--branch` | `string` | Current branch | Preview branch identity. |
| `--format` | `string` | File mode | Export directly to stdout (`shell`, `dotenv`, or `json`) without writing `.env` files. |

### `pm secrets push`

Sync CI secrets and variables to GitHub Actions via `gh` stdin without exposing values in command arguments.

```sh
pm secrets push (--org <org> | --repo <owner/name>) [--env <name>] [--from-fnox <path>] [--profile <name>] [--bundle] [--dry-run] [flags]
```

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--provider` | `string` | `"github"` | CI secret store provider. |
| `--org` | `string` | None | Target GitHub organization (mutually exclusive with `--repo`). |
| `--repo` | `string` | None | Target GitHub repository (`owner/name`). |
| `--env` | `string` | None | Target GitHub Actions environment inside `--repo`. |
| `--visibility` | `string` | None | Organization visibility (`all`, `private`, or `selected`). |
| `--repos` | `[]string` | `[]` | Repositories granted access when `--visibility selected`. |
| `--from-fnox` | `string` | None | Path to `fnox.toml` to export secrets from. |
| `--profile` | `string` | `"ci"` (when declared) | Profile in `fnox.toml`. |
| `--secret`, `--secret-file`, `--stdin` | `[]string` / `bool` | None | Repeatable `KEY=VALUE`/`KEY`, dotenv files, or stdin JSON/dotenv secrets. |
| `--var`, `--var-file` | `[]string` | `[]` | Repeatable `KEY=VALUE`/`KEY` or dotenv files for CI variables. |
| `--bundle` | `bool` | `false` | Pack all secrets into one `PREMISE_CI_SECRETS` JSON secret. |
| `--dry-run` | `bool` | `false` | Print a redacted sync plan without writing remotely. |

Example:

```console
$ pm secrets push --repo cloudvoyant/my-repo --from-fnox fnox.toml --profile ci --bundle --dry-run
Dry run for repo cloudvoyant/my-repo:
  secret PREMISE_CI_SECRETS=[REDACTED] (bundle keys: API_KEY, DATABASE_URL)
```

### `pm config`

Inspect and update user-level backend defaults in `~/.config/premise/config.yaml` (overridable via `PREMISE_CONFIG` or `XDG_CONFIG_HOME`).

```sh
pm config set <key> <value>
pm config show
```

Supported keys: `backend.provider`, `backend.gcp.account`, `backend.gcp.project`, `backend.gcp.location`, `backend.gcp.ci_service_account`.

Example:

```console
$ pm config show
backend:
  provider: gcp
  gcp:
    account: ops@cloudvoyant.com
    project: my-gcp-project
    ci_service_account: deploy@my-gcp-project.iam.gserviceaccount.com
```

### `pm update`

Download the Premise installer and replace the current binary with the latest or pinned release.

```sh
pm update [vX.Y.Z]
```
