---
title: fnox
order: 1
---

# fnox

Premise uses [`fnox`](https://fnox.jdx.dev/) as the underlying tool to enable secret pulling and file-based secrets across different KMS systems.

## Pulling from KMS systems

Configure your KMS provider in `fnox.toml` (for example, GCP Secret Manager, AWS Secrets Manager, Azure Key Vault, HashiCorp Vault, 1Password, or Age-encrypted files—see the [fnox provider docs](https://fnox.jdx.dev/)) and wire a project `secrets:pull` mise task:

```sh
pm secrets pull --env dev
pm secrets pull --project web --env preview
```

## File-based secrets

`fnox` supports both individual key lookups and file-based secret documents (such as JSON secret payloads or encrypted files). Project `secrets:pull` tasks can combine fetched secret files with `pm infra query` outputs to write private, gitignored local `.env` files.

- Generated env files stay ignored by Git and are never committed or copied into release archives.
- In deployed environments (`dev`, `stage`, `prod`, `preview-<slug>`), bind secrets directly through client infrastructure code rather than shipping `.env` files.

See [Secrets and Configuration](../../guides/secrets-and-config.md) for complete examples and the [fnox documentation](https://fnox.jdx.dev/) for KMS configuration reference.
