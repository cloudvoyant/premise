---
title: Infrastructure
order: 4
---

# Infrastructure Providers

## Capabilities and shared setup basics

An infrastructure backend in Premise provides the core IaC lifecycle capabilities: **setup/init**, **plan** (`pm infra plan`), **apply** (`pm infra apply`), **destroy** (`pm infra destroy`), **query** (`pm infra query`), **state/hosting backends**, and **migrations/rollbacks**. Schema `0.3` auto-detects `infra/{env,shared}/Pulumi.yaml` and infers `gcp` automatically from any `gs://` backend URL (unioned with explicit `providers`). Client programs own all cloud resources and provider configuration:

```yaml
workspace:
  infra:
    providers: [gcp]
```

- **Tooling & auth:** Install cloud and IaC CLIs through Mise (`pm install`). Authenticate locally with `pm infra auth` and in CI with `pm infra auth --ci` (do not use cloud-provider GitHub Actions for auth or tool setup). Unsupported cloud providers hook into a root `ci:auth` mise task.
- **Stack lifecycle:** Programs map to `shared`, `dev`, `stage`, `prod`, and ephemeral `preview-<slug>` stacks.
- **Migrations & rollbacks:** Existing environments migrate before `pm infra apply`; new environments migrate after the first apply. Infrastructure or migration failures stop the flow; app deploy or health failures run client rollback tasks using native platform history.

```sh
pm install
pm infra auth
pm infra init --env dev
```

## IaC providers

- [Pulumi](pulumi.md) — Supported today (plan, apply, destroy, query, DIY & Pulumi Cloud backends; hosted Pulumi planned).
- **Terraform** — Planned (see [Roadmap](../../roadmap.md)).

## Cloud authentication

Premise stays cloud-agnostic for resources and only assists with CI/local authentication:

- [Google Cloud Platform](gcp.md) — Built-in auth adapter (local ADC and CI Workload Identity Federation).
- [Azure](azure.md) — Example of configuring any other cloud (AWS, Azure, etc.) via a root `ci:auth` mise task.
