---
title: Secrets
order: 3
---

# Secrets Providers

## Capabilities and shared setup basics

A secrets backend in Premise provides three core capabilities:

- **Pull (`pm secrets pull`)** — Fetch environment-scoped secrets from your KMS or secret store to render private, gitignored local env files, or export directly to stdout with `--format shell`, `dotenv`, or `json` (supported today).
- **Push (`pm secrets push`)** — Sync CI secrets and variables to GitHub Actions at organization, repository, or environment scope via `gh` stdin from `fnox.toml`, dotenv files, flags, or stdin, with optional JSON bundling (`--bundle`) and `--dry-run` (supported today).
- **File-based secrets** — Read structured secret files (such as JSON secret documents, dotenv bundles, or Age-encrypted files) and combine them with queried infrastructure outputs when generating local env files or unpacking CI secrets in memory (supported today).

Premise uses [`fnox`](https://fnox.jdx.dev/) as the tool that enables these capabilities across KMS systems—including GCP Secret Manager, AWS Secrets Manager, Azure Key Vault, HashiCorp Vault, 1Password, and Age-encrypted files—so repositories stay decoupled from any single secret vendor.

- **Local development:** Projects define `fnox.toml` profiles and a `secrets:pull` mise task so `pm secrets pull --env dev` generates private `.env` files. `pm infra` also injects root `fnox.toml` secrets into memory locally and redacts values from terminal output.
- **CI workflows:** `pm infra auth --ci --env "$PM_ENV" --env-file "$GITHUB_ENV"` unpacks `PM_CI_VARS`, runs native authentication, resolves root `fnox.toml`, unpacks `PREMISE_CI_SECRETS`, masks every value with `::add-mask::`, and exports to `$GITHUB_ENV`.
- **Deployed applications:** Application secrets are never committed to Git or bundled into release archives; client infrastructure code binds secrets directly to deployed services.

## Tooling and KMS integration

- [fnox](fnox.md) — Configuring KMS providers, file-based secrets, `pm secrets pull`, and `pm secrets push` (see the official [fnox documentation](https://fnox.jdx.dev/) for all supported KMS backends).

See [Secrets and Configuration](../../guides/secrets-and-config.md) for the full workflow and [Secrets Architecture](../../architecture/secrets.md) for invariants.
