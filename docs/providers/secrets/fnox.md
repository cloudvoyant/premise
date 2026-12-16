---
title: fnox
order: 1
---

# fnox

Premise uses [`fnox`](https://fnox.jdx.dev/) to pull secrets, push CI secrets, and read file-based secrets across KMS systems.

## Pulling from KMS systems

Configure a KMS provider in `fnox.toml` (such as GCP Secret Manager, AWS Secrets Manager, Azure Key Vault, HashiCorp Vault, 1Password, or Age-encrypted files, documented in the [fnox provider docs](https://fnox.jdx.dev/)). Then wire a project `secrets:pull` mise task:

```sh
pm secrets pull --env dev
pm secrets pull --project web --env preview
eval "$(pm secrets pull --env dev --format shell)"
```

## Pushing CI secrets and variables

Sync `fnox` profiles, dotenv files, or flag secrets to GitHub Actions at org, repo, or environment scope through `gh` stdin without exposing values in command arguments:

```console
$ pm secrets push --repo cloudvoyant/my-repo --from-fnox fnox.toml --profile ci --bundle --dry-run
Dry run for repo cloudvoyant/my-repo:
  secret PREMISE_CI_SECRETS=[REDACTED] (bundle keys: API_KEY, DATABASE_URL)
  var GCP_SERVICE_ACCOUNT=deploy@...

$ pm secrets push --org cloudvoyant --visibility selected --repos app-a,app-b --var GCP_SERVICE_ACCOUNT=deploy@...
```

## File-based secrets

`fnox` supports individual key lookups and file-based secret documents (JSON payloads, dotenv bundles, or encrypted files). Project `secrets:pull` tasks combine fetched secrets with `pm infra query` outputs to write private, gitignored local `.env` files. In CI, `pm infra auth --ci` unpacks bundled secrets in memory with `::add-mask::` protection.

- Generated env files stay ignored by Git and are never committed or copied into release archives.
- In deployed environments (`dev`, `stage`, `prod`, `preview-<slug>`), bind application secrets through client infrastructure code rather than shipping `.env` files.

See [Secrets and Configuration](../../guides/secrets-and-config.md) for complete examples and the [fnox documentation](https://fnox.jdx.dev/) for KMS configuration.
