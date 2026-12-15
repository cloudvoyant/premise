---
title: Roadmap
order: 8
---

# Roadmap

Premise today unifies local development and GitHub Actions CI through mise tasks, convention-first polyglot monorepos (`schema-version: "0.3"`), built-in E2E conventions (`pm e2e`), templating, Pulumi infrastructure orchestration, `fnox` secret conventions, Conventional Commits versioning, and built-in publishing for Go, Bun/npm, and Cargo. From this foundation, upcoming work expands CI, IaC, and registry coverage toward a self-hostable CI and managed runner platform.

```mermaid
flowchart LR
    Now["Today<br/>GitHub Actions · Mise · pm e2e · fnox<br/>Go · Bun · Cargo releases"] --> Near["Near Term<br/>GitLab CI · Docker releases<br/>Test obfuscation · Template migrations"]
    Near --> Mid["Next<br/>Expanded publish & registries<br/>Managed Pulumi state encryption"]
    Mid --> Future["Future Vision<br/>OSS self-hostable CI<br/>Hosted Pulumi & Terraform · Managed mise runners"]
```

## Near and mid term

- **GitLab CI support** — Bring full workflow scaffolding, matrix planning, releases, and deployment parity to GitLab alongside GitHub Actions.
- **Built-in Docker image publishing** — Add native container image builds and OCI registry publishing directly into the Premise release pipeline.
- **Expanded built-in release and publish support** — Close platform and language gaps (such as Windows Rust release targets, additional language backends, and broader packaging formats).
- **More artifact registry backends** — Support additional package and artifact registries beyond GitHub Releases, Go tags, npm-compatible registries, and Cargo registries.
- **Test obfuscation for OSS projects** — Support obfuscated or protected test suites for open-source repositories where public code needs private or tamper-resistant verification (see [ADR 0005](../adr/0005-private-test-obfuscation/ADR.md)).
- **Template migrations** — Upgrade existing generated projects from newer template versions as a dedicated workflow separate from create-only `pm generate`.
- **Managed Pulumi state encryption** — Replace default empty Pulumi passphrases with managed state encryption and explicit passphrase customization.

## Future vision

- **OSS self-hostable CI system** — An open-source, self-hostable CI control plane native to Premise's task and monorepo contracts.
- **Terraform support and hosted Pulumi / Terraform** — Expand infrastructure support beyond Pulumi to include Terraform, alongside managed hosted execution, previews, and state workflows for both.
- **Managed runners with mise-based environments** — Hosted runners that execute jobs inside the exact `mise.toml`-managed environments developers use locally and in CI.
