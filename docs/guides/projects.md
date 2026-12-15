---
title: Creating and Working with Projects
order: 1
---

# Creating and working with projects

Premise creates applications and libraries from templates and runs their Mise tasks.

## Install

Install Premise and its `pm` alias:

```sh
curl -fsSL https://raw.githubusercontent.com/cloudvoyant/premise/main/install.sh | bash
```

Install [Mise](https://mise.jdx.dev/) for project tools. Update Premise with `pm update` or select a release with `pm update VERSION`.

## Create a workspace

```sh
mkdir my-product
cd my-product
pm init
pm g :premise-tanstack-start-app
pm install
```

Answer the template questions to name your app. Premise places application files under `apps/` and library files under `libs/`, and records template provenance in `premise.yaml` without storing questionnaire answers. In schema `0.3`, projects containing `mise.toml` under `apps/*`, `libs/*`, and `e2e/*` are also auto-discovered even without manual `premise.yaml` entries.

Choose a registry or a specific template:

```sh
pm g cloudvoyant/premise-bun
pm g cloudvoyant/premise-bun:premise-hono-api
pm g ../my-registry:app
```

`pm g` opens the official template picker. A local registry path lets you test unmerged template changes. Remote selectors use the repository’s default branch.

## Run project tasks

For an app named `web`, run:

```sh
pm run web:dev
pm run web:test
pm e2e web local --playback
pm run web:e2e preview --record
pm run build
```

The last command runs the root `build` task. Tasks live in each project's `mise.toml`. Arguments and flags after the task name pass through to Mise. `pm e2e <project> [local|preview|dev|stage|prod] [flags...]` (and `pm run <project>:e2e ...`) run the project's `e2e` hook if defined, or fall back to `e2e/<project>` (`install -> build -> test <env> [flags...] -> clean`). Scaffold an agnostic E2E suite with `pm g :premise-e2e`.

Run a task across the workspace:

```sh
mise run --jobs 1 '//...:build'
mise run --jobs 1 '//...:test'
```

## Create templates

Create a registry and test its templates:

```sh
pm init --kind template-registry
pm template init app
pm template init e2e
pm template ls
pm template test
```

Register template questions and literal substitutions in `premise.yaml`. Templates remain valid projects before generation. Root files listed in `template_registry.workspace_files` merge with the client. Use `template_registry.workspace_init_files` for quality rules that are copied only when missing. Later templates preserve those client rules. Premise asks about other conflicting root files before it writes the generated project.

Template registries provide application and library templates. Clients own infrastructure code under `infra/` and import published providers directly. See [Generation](../architecture/generate.md) and [Infrastructure](../architecture/infrastructure.md).

## Limits

Generation creates new projects. It does not update existing ones. Remote selectors use the default branch and need network access. Private-template authentication and offline operation remain separate work.

Pulumi state uses an empty passphrase for now. Backend access controls and storage encryption protect it. Custom passphrases are outside the current interface. See [state protection](../providers/infrastructure/pulumi.md) before adopting an encrypted stack.
