---
title: fnox
order: 1
---

# fnox

Premise uses [`fnox`](https://fnox.jdx.dev/) as the underlying tool to enable secret pulling, CI secret pushing, and file-based secrets across different KMS systems.

## Pulling from KMS systems

Configure your KMS provider in `fnox.toml` (for example, GCP Secret Manager, AWS Secrets Manager, Azure Key Vault, HashiCorp Vault, 1Password, or Age-encrypted files—see the [fnox provider docs](https://fnox.jdx.dev/)) and wire a project `secrets:pull` mise task:

```sh
pm secrets pull --env dev
pm secrets pull --project web --env preview
eval "$(pm secrets pull --env dev --format shell)"
```

## Pushing CI secrets and variables

Sync `fnox` profiles or dotenv/flag secrets to GitHub Actions at org, repo, or environment scope through `gh` stdin without exposing values in command arguments:

```sh
pm secrets push --repo cloudvoyant/my-repo --from-fnox fnox.toml --profile ci --bundle --dry-run
pm secrets push --org cloudvoyant --visibility selected --repos app-a,app-b --var GCP_SERVICE_ACCOUNT=deploy@...
```

## File-based secrets

`fnox` supports both individual key lookups and file-based secret documents (such as JSON secret payloads, dotenv bundles, or encrypted files). Project `secrets:pull` tasks can combine fetched secret files with `pm infra query` outputs to write private, gitignored local `.env` files, and `pm infra auth --ci` expands bundled secrets in memory with `::add-mask::` protection.

- Generated env files stay ignored by Git and are never committed or copied into release archives.
- In deployed environments (`dev`, `stage`, `prod`, `preview-<slug>`), bind application secrets directly through client infrastructure code rather than shipping `.env` files.

See [Secrets and Configuration](../../guides/secrets-and-config.md) for complete examples and the [fnox documentation](https://fnox.jdx.dev/) for KMS configuration reference.
