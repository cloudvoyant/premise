---
title: Key Concepts
order: 3
---

# Key Concepts

Premise builds around a small set of Git-native contracts so local development, infrastructure, and CI behave consistently across every repository.

## Workspace (`premise.yaml`)

Every Premise repository declares its workspace configuration in a root `premise.yaml`:

- **Providers** — Selects the CI backend (`github`), tool and task manager (`mise`), infrastructure runner (`pulumi`), and versioner (`svu`).
- **Projects** — Registers each generated application (`apps/<name>`) and library (`libs/<name>`), its source template provenance, and optional package/binary publishing settings.
- **Release policy** — Controls workspace release behavior such as `floating_major_tags` and `keep_v0`.
- **Template registry** — Optionally exposes templates directly from the repository under `template_registry`.

## Templates and registries

A **template registry** is any local directory or GitHub repository with a `template_registry` section in its `premise.yaml`.

- **Create-only generation** — `pm generate <registry>:<template>` resolves one template, asks its questionnaire, expands literal substitutions, and copies `templates/<name>` into `apps/<name>` or `libs/<name>`.
- **Safe workspace-root merging** — Shared root files declared in `template_registry.workspace_files` merge into the client workspace using typed `mise.toml` rules, ordered registry-first Git policy (`.gitignore`, `.gitattributes`), or explicit file conflict choices.

## Mise task contracts

Projects expose stable task names in `mise.toml` (`install`, `build`, `test`, `lint`, `format:check`, and optional `migrate`, `deploy`, `rollback`, `health`, `publish`).

- **Local and CI parity** — `pm run` delegates to Mise so engineers run the exact same task graph locally that GitHub Actions runs in CI.
- **Zero provider glue** — CI workflows call Premise (`cloudvoyant/premise@v0`), which discovers and fans out project tasks automatically instead of duplicating per-project YAML.

## CI and release lifecycle

Premise standardizes on exactly three GitHub Actions workflows:

| Workflow | Trigger | Responsibilities |
| --- | --- | --- |
| `on-commit.yml` | PRs and non-`main` pushes | Plan workspace, run checks/tests, publish optional `[publish-rc]` release candidates, deploy feature previews on push |
| `on-merge.yml` | Push to `main`, PR close, branch delete | Run checks, publish stable `vX.Y.Z` releases and packages, advance optional floating `vMAJOR` tags, tear down merged previews, deploy `dev` |
| `on-deploy.yml` | Manual `workflow_dispatch` | Promote a verified release to `stage` or `prod` with migrations, infra updates, deploy, and rollback on app failure |

## Infrastructure, migrations, and secrets

- **Pulumi stacks** — Client-owned Pulumi programs map to `shared`, `dev`, `stage`, `prod`, and ephemeral `preview-<slug>` stacks.
- **Authentication** — `pm infra auth --ci` exchanges runner identity through provider adapters instead of cloud-provider GitHub Actions.
- **Migration order** — Existing environments run `pm migrate` before `pm infra apply`; new environments migrate after the first apply. Infrastructure or migration failures stop the flow; application deploy or health failures run client rollback tasks using native platform history.
- **Local secrets** — `fnox` pulls secret values into private local env files for development, while deployed secrets are bound through client infrastructure code.

## Next steps

- [User Guides](./guides/index.md) — Apply these concepts with concrete walkthroughs.
- [Architecture](./architecture/index.md) — Inspect system boundaries and invariants.
- [Module Reference](./modules/index.md) — Read the Go API and implementation details for each core module.
