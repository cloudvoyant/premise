# Secrets Management: Runtime Injection via fnox and GCP Secret Manager

- **Status:** proposed
- **Deciders:** Siddharth Kapoor
- **Date:** 2026-12-06

## Context and Problem Statement

Premise currently provides only `pm secrets pull`, which runs a project `secrets:pull` Mise task under `fnox exec` to write a local `.env` file. That design leaves three gaps:

1. **CI workflows are not static across third-party providers.** Deploying or tearing down Pulumi/OpenBase stacks (Vercel, Neon, Kinde) requires third-party provider tokens and CI variables (`GCP_WORKLOAD_IDENTITY_PROVIDER`, `GCP_SERVICE_ACCOUNT`, `PULUMI_BACKEND_URL`). GitHub Actions does not expose `${{ secrets.* }}` automatically, forcing repositories to hand-edit `on-commit.yml`, `on-merge.yml` (`cleanup-preview` and `deploy-dev`), and `on-deploy.yml`.
2. **Local infrastructure operations require manual credential exports.** `pm infra auth` authenticates only GCP. Running `pm infra plan`, `pm infra apply`, or `pm infra destroy` locally fails on Vercel, Neon, or Kinde resources unless operators manually fetch and export provider tokens.
3. **File-first `.env` workflows increase secret exposure and drift.** Writing plaintext `.env.local` files for routine local runs and E2E tests risks stale environment drift across branches and accidental exposure, even though Vitest, Playwright, Go, and Bun all read `process.env` directly.
4. **Static OIDC token files expire mid-job during long deployments.** `libs/core/providers/gcp.go` currently fetches a single GitHub Actions OIDC JWT into a static file (`--credential-source-file`). During multi-minute `pulumi up` runs, that JWT expires before downstream `pulumi stack output` or E2E steps, forcing repositories (such as `difflab-io` PR #4) to add duplicate `pm infra auth --ci` steps and ad-hoc E2E env mappings (`VERCEL_TOKEN`, `VERCEL_TEAM_ID`, `DIFFLAB_API_TOKEN`, `DATABASE_URL`).

We need one coherent secrets architecture for CI deployments, local infrastructure commands, E2E/local runs, and CI bootstrapping.

## Decision Drivers

- **Zero plaintext secrets on disk by default:** Prefer in-memory process environment injection over `.env` files for CI, local `pm infra`, and E2E runs.
- **One source of truth:** CI and local operators should read shared provider secrets from the same backing store (`devops-466002` GCP Secret Manager, e.g. `openbase-provider-secrets`).
- **Static scaffolded workflows:** Adding a new infrastructure or secret provider must not require editing `on-commit.yml`, `on-merge.yml`, or `on-deploy.yml`, and jobs must authenticate once with auto-refreshing GCP WIF credentials that remain fresh across long `pulumi up`, `pulumi stack output`, and E2E steps.
- **Native tool alignment:** Reuse `fnox` (`1.39.0`) and `gh` CLI through Premise extensions instead of re-implementing secret storage or GitHub encryption.
- **Optional `fnox` adoption:** Teams that do not want to set up `fnox` or GCP Secret Manager must still be able to push secrets from local dotenv/JSON files (`pm secrets push --secret-file` / `--var-file`), consume `PREMISE_CI_SECRETS` in CI, and use file-based `.env` workflows.
- **No silent regressions:** Keep `pm secrets pull` working for external tools (IDE runners, Docker Compose) that strictly require a `.env` file on disk.
- **Strict secret hygiene:** Never pass secret values on CLI argv, never commit secrets to Git, mask all CI secrets (`::add-mask::`), and redact secrets from CLI output.

## Considered Options

### Option 1: Per-provider GitHub Actions secrets + `.env` files via `pm secrets pull`

Keep per-provider `${{ secrets.* }}` mappings in workflow YAML and use `pm secrets pull` to materialize `.env` files for local dev, E2E, and local Pulumi runs.

#### Pros

- Familiar GitHub Actions pattern with no extra CLI subcommands.
- Works for tools that only read `.env` files.

#### Cons

- Breaks static scaffolded workflows every time a repository adds a provider (Vercel, Neon, Kinde, etc.).
- Duplicates secrets across every repository in GitHub Actions Secrets instead of reading one shared GCP Secret Manager source.
- Leaves plaintext `.env` files on developer disks and causes branch/environment drift.

### Option 2: Direct GCS bucket secret store (without `fnox`)

Store secret files in a DevOps Google Cloud Storage (`gs://`) bucket and fetch/decrypt them directly in Premise.

#### Pros

- Reuses GCS alongside Pulumi state buckets.
- Simple object layout for arbitrary dotenv or JSON blobs.

#### Cons

- `fnox` (`1.39.0`) has no native GCS provider (it supports `gcp-sm` and `gcp-kms`, not `gcs`).
- Requires Premise to build and maintain custom GCS download, caching, versioning, and audit logic instead of delegating to `fnox`.
- Loses GCP Secret Manager's built-in secret versioning, per-secret IAM bindings, and secret-specific audit logging.

### Option 3: Runtime injection via `fnox` + GCP Secret Manager everywhere, `.env` pull as escape hatch, and `pm secrets push` for CI bootstrap

Use GCP Secret Manager (`gcp-sm`) via `fnox` as the single backing store, inject secrets in memory at runtime by default across CI, local `pm infra`, and E2E/local runs, retain `pm secrets pull` as an explicit escape hatch for file-only tools, and add `pm secrets push` for bootstrapping CI variables and optional CI secret bundles.

```mermaid
flowchart LR
  GSM["GCP Secret Manager<br/>(e.g. openbase-provider-secrets)"] --> Fnox["root fnox.toml<br/>(direct keys or dotenv bundle)"]
  Fnox --> CIAuth["CI: pm infra auth --ci<br/>GCP WIF -> fnox -> ::add-mask:: -> GITHUB_ENV"]
  Fnox --> LocalInfra["Local: pm infra plan/apply/destroy<br/>GCP ADC -> fnox -> in-memory env + redactor"]
  Fnox --> LocalRun["Local / E2E: pm secrets pull --format shell|dotenv|json<br/>or fnox exec (in-memory process.env)"]
  Fnox --> Escape["File mode: pm secrets pull<br/>git-ignored 0600 .env file"]
  Bootstrap["pm secrets push<br/>(from Secret Manager/fnox or local file via gh stdin)"] --> GH["GitHub Actions<br/>vars.* + optional PREMISE_CI_SECRETS"]
  GH --> CIAuth
```

#### Pros

- Keeps `on-commit.yml`, `on-merge.yml` (including `cleanup-preview`), and `on-deploy.yml` completely static across providers by passing only `PM_CI_VARS: ${{ toJSON(vars) }}` and `PREMISE_CI_SECRETS: ${{ secrets.PREMISE_CI_SECRETS }}` on a single auth step.
- Uses URL-sourced Google `external_account` credentials (`ACTIONS_ID_TOKEN_REQUEST_URL` + bearer header inside the `0600` credential config, keeping `--credential-source-file` when `CI_OIDC_TOKEN_FILE` is supplied) so `gcloud`, Pulumi, and `fnox` automatically fetch fresh GitHub OIDC JWTs across long `pulumi up` and post-deploy `pulumi stack output` / E2E runs without duplicate auth steps.
- Propagates all resolved provider secrets and CI vars (such as `VERCEL_TOKEN`, `VERCEL_TEAM_ID`, and `DIFFLAB_API_TOKEN`) through job-level `$GITHUB_ENV` into downstream deploy and preview E2E steps, while keeping stack-output secrets like `DATABASE_URL` readable on demand via `pm infra query --show-secrets`.
- Gives CI and local operators the exact same source of truth (`gcp-sm` + `fnox.toml`, supporting both individual keys and dotenv bundles like `openbase-provider-secrets`).
- Eliminates plaintext `.env` files on disk for routine local `pm infra`, shell (`eval "$(pm secrets pull --format shell)"`), and E2E workflows while keeping `pm secrets pull` file mode available when an external tool requires a `.env` file.
- Automates repository and organization CI setup via `pm secrets push` from either Secret Manager (`--from-fnox`) or local dotenv/JSON files (`--secret-file` / `--var-file`) without passing secrets on CLI argv.
- Supports repositories that do not want to set up `fnox` or GCP Secret Manager at all through local file push (`--secret-file` / `--var-file`), the `PREMISE_CI_SECRETS` JSON bundle fallback, and `.env` file workflows.

#### Cons

- Requires `fnox` (`1.39.0`) in `mise.toml` and GCP Secret Manager IAM permissions for both the CI WIF service account and local operator ADC.
- Adds one `fnox export --format json` call per local `pm infra` invocation when a root `fnox.toml` is present (zero cost when absent or in CI).
- `pm secrets push` relies on an authenticated `gh` CLI for GitHub Actions until additional CI providers (such as GitLab) are implemented.

## Decision Outcome

Chosen option: **Option 3: Runtime injection via `fnox` + GCP Secret Manager everywhere, `.env` pull as escape hatch, and `pm secrets push` for CI bootstrap**, because it satisfies every decision driver: one GCP Secret Manager source of truth via native `fnox` (`gcp-sm`), zero per-provider edits to scaffolded workflows, no plaintext `.env` files on disk for routine CI/local/E2E runs, and backwards compatibility with `pm secrets pull` for file-only tools.

### Positive Consequences

- Scaffolded GitHub Actions workflows stay static as teams add Vercel, Neon, Kinde, or future providers.
- Local `pm infra plan`, `apply`, and `destroy` work out of the box after `gcloud auth application-default login` with automatic output redaction.
- Preview teardown in `on-merge.yml` (`cleanup-preview`) receives the same provider credentials as `deploy` and `deploy-dev`.
- Bootstrapping new repositories (org-level, repo-level, or environment-level vars and secrets) becomes a single reproducible `pm secrets push` command.

### Negative Consequences

- `docs/architecture/secrets.md`, `docs/guides/secrets-and-config.md`, `docs/providers/README.md`, and `docs/providers/gcp.md` must be updated to reflect runtime injection as the primary model and `pm secrets pull` as the escape hatch.
- Consumer repositories (`cloudvoyant/openbase`, `cloudvoyant/platform`, `cloudvoyant/difflab-io`) need a follow-up rollout (tracked in CLO-246) to adopt root `fnox.toml` and remove interim per-repo GitHub secrets.

## References

- [CLO-240](https://linear.app/cloudvoyant/issue/CLO-240/add-pm-cli-command-to-push-ci-secretsvars-org-or-repo-and-wire): Add `pm secrets push` and wire provider secrets in scaffolded workflows (includes merged Premise scope of CLO-246)
- [CLO-246](https://linear.app/cloudvoyant/issue/CLO-246/support-local-fnox-access-to-shared-openbase-provider-secrets-in): OpenBase and consumer repository rollout for `openbase-provider-secrets`
- [docs/architecture/secrets.md](../../docs/architecture/secrets.md): Prior local env files architecture
- [docs/guides/secrets-and-config.md](../../docs/guides/secrets-and-config.md): Secrets and configuration guide
- [docs/providers/README.md](../../docs/providers/README.md): Provider authentication contract
