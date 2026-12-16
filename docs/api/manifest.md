---
title: Manifest & Config
order: 2
---

# Workspace Manifest & Global Config

Premise reads workspace configuration from `premise.yaml` at the repository root and user-level backend defaults from `~/.config/premise/config.yaml`.

## Minimal `premise.yaml` (schema `0.3`)

```yaml
workspace:
  name: my-product
  schema-version: "0.3"
```

Convention defaults applied automatically in schema `0.3`:

- `workspace.kind` defaults to `monorepo`.
- `workspace.providers` defaults to `tools: mise`, `tasks: mise`, `versioning: svu`, and `ci` inferred from `.gitlab-ci.yml` or `.github/workflows` (defaulting to `github`).
- Directories with a `mise.toml` under `apps/*`, `libs/*`, and `e2e/*` are auto-discovered.
- `infra/env/Pulumi.yaml` and `infra/shared/Pulumi.yaml` are auto-detected, and `gcp` auth is inferred from any `gs://` backend URL.
- Standard `migrate`, `deploy`, `health`, `rollback`, and `e2e` Mise tasks on `apps/*` and root `mise.toml` are auto-discovered.

---

## `workspace`

Top-level workspace settings in `premise.yaml`.

```yaml
workspace:
  name: my-product
  schema-version: "0.3"
  kind: monorepo
  package_managers: [go, bun, cargo]
  release:
    floating_major_tags: true
    keep_v0: false
```

| Field | Type | Required / Default | Description |
| --- | --- | --- | --- |
| `name` | `string` | Required | Workspace identifier used in Pulumi stack names and convention state buckets. |
| `schema-version` | `string` | Required | `"0.3"` (recommended) or `"0.2"` (legacy explicit mode). |
| `kind` | `string` | `"monorepo"` | `monorepo` or `template-registry`. |
| `package_managers` | `[]string` | Auto-discovered (`0.3`) / `[]` (`0.2`) | Ordered active backends (`go`, `bun`, `cargo`). In schema `0.3`, omitted values auto-discover active backends from workspace targets; omit for source-only Git libraries. |
| `providers` | `Providers` | Inferred | Override `ci`, `tools`, `tasks`, `versioning`, or legacy `infra`. |
| `projects` | `[]Project` | Auto-discovered | Project overrides or template provenance (required in explicit `0.2` manifests). |
| `infra` | `Infrastructure` | Auto-detected | Pulumi directories, cloud auth providers, state backends, and per-environment config. |
| `deployment` | `Deployment` | Auto-discovered | Explicit migration groups and custom deploy, health, rollback, or E2E task names. |
| `release` | `Release` | `false` flags | Repository release toggles (`floating_major_tags`, `keep_v0`). |

Validation errors:

- Unknown YAML keys fail strict decoding (`KnownFields`).
- Duplicate entries in `package_managers` fail validation.

### `workspace.release`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `floating_major_tags` | `bool` | `false` | Advance matching `vMAJOR` tag (such as `v0` or `v1`) after each stable GitHub Release succeeds. |
| `keep_v0` | `bool` | `false` | Keep breaking Conventional Commits within `v0.x.y` and block `pm version bump major` until disabled. |

### `workspace.projects[]`

Optional override or provenance entry for a workspace project:

```yaml
workspace:
  projects:
    - name: internal-helpers
      path: libs/internal-helpers
      ci:
        check_platforms: [linux, macos]
        release_platforms: [linux, macos]
      package:
        public: false
```

| Field | Type | Required / Default | Description |
| --- | --- | --- | --- |
| `name` | `string` | Required | Unique project identifier. |
| `path` | `string` | Optional (`0.3`) | Normalized relative path inside the workspace (optional when `name` matches a discovered project). |
| `template` | `string` | Optional | Source template selector provenance. |
| `version` | `string` | Optional | Source template version provenance. |
| `ci.check_platforms` | `[]string` | `["linux"]` | Check OS targets (`linux`, `macos`, `windows`). |
| `ci.release_platforms` | `[]string` | `[]` | Native release build OS targets. |
| `package.public` | `*bool` | `true` (Go libs) | Override package publication eligibility. |
| `package.main` | `string` | Optional | Go CLI main package path override. |
| `package.binary` | `string` | Optional | Go CLI output binary name override. |
| `package.registry` | `string` | Optional | Custom package registry URL or name override. |

### `workspace.infra`

```yaml
workspace:
  infra:
    backend: gs://my-org-premise-my-product
    providers: [gcp]
    environments:
      shared:
        stack: platform
      dev:
        config:
          gcp:project: my-gcp-project
```

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `directory` | `string` | `"infra/env"` | Per-environment Pulumi program directory. |
| `shared_directory` | `string` | `"infra/shared"` | Shared Pulumi program directory (`--env shared`). |
| `providers` | `[]string` | Inferred | Explicit cloud auth adapters (`gcp`), unioned with inferred `gs://` providers. |
| `backend` | `string` | Global / env | Direct backend URL (`gs://`, `s3://`, `azblob://`, `file:///`) or legacy named backend. |
| `backends.<name>` | `InfraBackend` | None | Legacy `0.2` named backend with `url` (`string`) and `allow_local` (`bool`, required for `file://`). |
| `environments.<env>` | `InfraEnvironment` | None | Per-environment `backend` override, optional non-preview `stack` name override (rejected on `preview`), and non-secret Pulumi `config` (`map[string]string`). |

### `workspace.deployment`

```yaml
workspace:
  deployment:
    migration_groups:
      core: [api, worker]
    applications:
      - project: web
        deploy: deploy
        health: health
        rollback: rollback
        e2e: e2e
```

| Field | Type | Required / Default | Description |
| --- | --- | --- | --- |
| `migration_groups` | `map[string][]string` | Optional | Named ordered groups of projects whose `migrate` tasks run sequentially while separate groups run concurrently. |
| `applications[].project` | `string` | Required | Application project name. |
| `applications[].path` | `string` | Optional | Project directory override. |
| `applications[].migrate` | `string` | Optional | Custom migration task name. |
| `applications[].deploy` | `string` | Optional | Custom deployment task name (omit when Pulumi deploys the app). |
| `applications[].health` | `string` | Required | Health-check task name. |
| `applications[].rollback` | `string` | Required | Client rollback task name invoked on deploy or health failure. |
| `applications[].e2e` | `string` | Optional | Custom post-health E2E task name. |

---

## `template_registry`

Declared by template registry repositories (and hybrid workspaces that publish templates):

```yaml
template_registry:
  workspace_files: [".gitignore", "mise.toml"]
  workspace_init_files: [".golangci.yml"]
  templates:
    - name: premise-app
      kind: app
      path: templates/premise-app
      questions:
        - prompt: "App name"
          type: input
          populate: name
      substitutions:
        premise-app: "{{name}}"
```

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `workspace_files` | `[]string` | Yes | Root files merged into client workspaces on every `pm generate`. |
| `workspace_init_files` | `[]string` | No | Quality-rule files copied only when missing in the client workspace. |
| `templates` | `[]Template` | Yes | Template entries (`name`, `kind` in `app\|lib\|e2e`, `path`, optional `version`, `ci`, `questions`, `substitutions`, `package`). |

---

## Global configuration (`~/.config/premise/config.yaml`)

User-level backend defaults managed with `pm config set` and `pm config show`. Override the file path with `PREMISE_CONFIG` or `XDG_CONFIG_HOME`.

```yaml
backend:
  provider: gcp
  gcp:
    account: ops@cloudvoyant.com
    project: my-gcp-project
    location: us-central1
    ci_service_account: deploy@my-gcp-project.iam.gserviceaccount.com
```

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `backend.provider` | `string` | None | Default cloud provider for convention state buckets (`gcp`). |
| `backend.gcp.account` | `string` | None | Google Cloud account used for local `gcloud` commands. |
| `backend.gcp.project` | `string` | None | GCP project hosting convention state buckets (`gs://<project>-premise-<slug>`). |
| `backend.gcp.location` | `string` | `"US"` | GCS bucket location. |
| `backend.gcp.ci_service_account` | `string` | None | Service account granted bucket IAM when provisioning convention buckets. |
