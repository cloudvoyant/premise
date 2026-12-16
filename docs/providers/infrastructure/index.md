---
title: Infrastructure
order: 4
---

# Infrastructure Providers

## Capabilities and shared setup basics

An infrastructure backend in Premise provides setup and init, plan (`pm infra plan`), apply (`pm infra apply`), destroy (`pm infra destroy`), query (`pm infra query`), state and hosting backends, and migrations and rollbacks. Schema `0.3` auto-detects `infra/{env,shared}/Pulumi.yaml` and infers `gcp` from any `gs://` backend URL (unioned with explicit `providers`). Client programs own all cloud resources and provider configuration:

```yaml
workspace:
  infra:
    providers: [gcp]
```

- Global convention backends (`pm config`): Set your default state backend cloud once in `~/.config/premise/config.yaml` (`pm config set backend.provider gcp`, `pm config set backend.gcp.project <id>`, `pm config show`). Premise derives each workspace bucket by convention (`gs://<project>-premise-<workspace-slug>`) and creates and hardens it during `pm init --infra`, `pm infra setup`, or the first `pm infra apply`.
- Tooling and authentication: Install cloud and IaC CLIs through Mise (`pm install`). Authenticate locally with `pm infra auth` and in CI with `pm infra auth --ci`. Do not use cloud-provider GitHub Actions for auth or tool setup. Unsupported cloud providers hook into a root `ci:auth` mise task.
- Stack lifecycle: Programs map to `shared`, `dev`, `stage`, `prod`, and ephemeral `preview-<slug>` stacks.
- Migrations and rollbacks: Existing environments migrate before `pm infra apply`. New environments migrate after the first apply. Infrastructure or migration failures stop the flow. Application deploy or health failures run client rollback tasks using native platform history.

```console
$ pm config show
backend:
  provider: gcp
  gcp:
    account: ops@cloudvoyant.com
    project: my-gcp-project
    ci_service_account: deploy@my-gcp-project.iam.gserviceaccount.com
```

```sh
pm install
pm infra auth
pm infra init --env dev
```

## IaC providers

- [Pulumi](pulumi.md): Supported today (plan, apply, destroy, query, DIY and Pulumi Cloud backends, with hosted Pulumi planned).
- Terraform: Planned (see [Roadmap](../../roadmap.md)).

## Cloud authentication

Premise stays cloud-agnostic for resources and only assists with CI and local authentication:

- [Google Cloud Platform](gcp.md): Built-in auth adapter (local ADC and CI Workload Identity Federation).
- [Azure](azure.md): Example of configuring another cloud (AWS, Azure, and others) via a root `ci:auth` mise task.
