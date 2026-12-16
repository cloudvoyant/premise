---
title: Roadmap
order: 9
---

# Roadmap

Premise unifies local development and GitHub Actions CI through mise tasks, schema `0.3` polyglot monorepos, `pm e2e`, templating, Pulumi orchestration, `fnox` secrets, Conventional Commits versioning, and Go, Bun/npm, and Cargo publishing. Upcoming work expands CI, infrastructure, and registry coverage toward a self-hostable CI and managed runner platform.

```mermaid
flowchart LR
    Now["Today<br/>GitHub Actions · Mise · pm e2e · fnox<br/>Go · Bun · Cargo releases"] --> Near["Near Term<br/>GitLab CI · Docker releases<br/>Test obfuscation · Template migrations"]
    Near --> Mid["Next<br/>Expanded publish & registries<br/>Managed Pulumi state encryption"]
    Mid --> Future["Future Vision<br/>OSS self-hostable CI<br/>Hosted Pulumi & Terraform · Managed mise runners"]
```

## Near and mid term

- GitLab CI support: Bring workflow scaffolding, matrix planning, releases, and deployment parity to GitLab alongside GitHub Actions.
- Built-in Docker image publishing: Add native container image builds and OCI registry publishing to the Premise release pipeline.
- Expanded release and publish support: Close platform and language gaps, including Windows Rust release targets, additional language backends, and more packaging formats.
- More artifact registry backends: Support more package and artifact registries beyond GitHub Releases, Go tags, npm-compatible registries, and Cargo registries.
- Test obfuscation for OSS projects: Support obfuscated or protected test suites for open-source repositories where public code needs private verification (see [ADR 0005](../adr/0005-private-test-obfuscation/ADR.md)).
- Template migrations: Upgrade existing generated projects from newer template versions through a workflow separate from create-only `pm generate`.
- Managed Pulumi state encryption: Replace default empty Pulumi passphrases with managed state encryption and explicit passphrase configuration.

## Future vision

- OSS self-hostable CI system: Build an open-source, self-hosted CI control plane native to Premise task and monorepo contracts.
- Terraform support and hosted Pulumi / Terraform: Add Terraform alongside Pulumi, with managed execution, previews, and state workflows for both.
- Managed runners with mise environments: Run jobs on hosted runners that use the same `mise.toml` environments used locally and in CI.
