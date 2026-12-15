---
title: Secrets
order: 3
---

# Secrets Providers

## Capabilities and shared setup basics

A secrets backend in Premise provides three core capabilities:

- **Pull (`pm secrets pull`)** — Fetch environment-scoped secrets from your KMS or secret store and render private, gitignored local env files (supported today).
- **File-based secrets** — Read structured secret files (such as JSON secret documents or Age-encrypted files) and combine them with queried infrastructure outputs when generating local env files (supported today).
- **Push** — Sync updated secret values back to a remote KMS or store (planned).

Premise uses [`fnox`](https://fnox.jdx.dev/) as the tool that enables these capabilities across KMS systems—including GCP Secret Manager, AWS Secrets Manager, Azure Key Vault, HashiCorp Vault, 1Password, and Age-encrypted files—so repositories stay decoupled from any single secret vendor.

- **Local development:** Projects define `fnox.toml` profiles and a `secrets:pull` mise task so `pm secrets pull --env dev` generates private `.env` files.
- **Deployed environments:** Secrets are never committed to Git or bundled into release archives; client infrastructure code binds secrets directly to deployed services.

## Tooling and KMS integration

- [fnox](fnox.md) — Configuring KMS providers, file-based secrets, and `pm secrets pull` (see the official [fnox documentation](https://fnox.jdx.dev/) for all supported KMS backends).

See [Secrets and Configuration](../../guides/secrets-and-config.md) for the full workflow and [Secrets Architecture](../../architecture/secrets.md) for invariants.
