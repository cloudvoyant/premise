---
title: Roadmap
order: 9
---

# Roadmap

Premise today delivers create-only monorepo scaffolding, mise task contracts, fnox local secrets, Pulumi infrastructure orchestration, and automated GitHub Actions CI/CD. From this foundation, upcoming work focuses on template evolution, stronger state security, and broader ecosystem coverage.

```mermaid
flowchart LR
    Now["Today<br/>Create-only scaffolding<br/>Mise · Pulumi · GitHub Actions"] --> Near["Near Term<br/>Template migrations<br/>Managed state encryption"]
    Near --> Mid["Next<br/>More language registries<br/>Expanded provider adapters"]
    Mid --> Vision["Platform Vision<br/>End-to-end fleet upgrades<br/>AI-assisted repo operations"]
```

## Near term

- **Template migration** — Update existing generated projects from newer template versions as a dedicated workflow separate from create-only `pm generate`.
- **Managed Pulumi state encryption** — Replace default empty Pulumi passphrases with managed state encryption and explicit passphrase customization.

## Next

- **Expanded language registries** — Deepen official template registries across Go, Bun/TypeScript, Rust, and full-stack application patterns.
- **Additional cloud and CI provider adapters** — Broaden native provider authentication and backend adapters while keeping CI runner logic cleanly separated from provider behavior.

## Long-term vision

- **Fleet-wide monorepo lifecycle management** — Upgrade shared tooling, templates, and CI conventions reliably across many repositories using Git-native pull requests and coding-agent skills.
