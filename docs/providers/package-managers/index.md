---
title: Package Managers
order: 2
---

# Package Manager Providers

## Shared setup basics

Premise is package-manager-first. Each ecosystem keeps its native manifests and lockfiles (`go.mod`, `package.json`, `Cargo.toml`) and registers active backends in `premise.yaml`:

```yaml
workspace:
  package_managers: [go, bun, cargo]
```

- Standard layout: Applications live under `apps/<name>`, libraries under `libs/<name>`, and end-to-end suites under `e2e/<name>`.
- Unified commands: Run `pm install` to install pinned tools and dependencies, `pm run <task>` across the workspace, or `pm run <project>:<task>` for one app or library.
- Preflight and publishing: Before tagging a stable release, Premise validates workspace dependencies, registry credentials, and version uniqueness across every enabled backend.

## Providers

- [Go](go.md): Shared root `go.mod`, Git-tag publication, `/v2` major-version rules, and cross-compiled CLI binaries.
- [Bun](bun.md): npm-compatible workspace packages, `NODE_AUTH_TOKEN`, custom `publishConfig.registry`, and RC dist-tags.
- [Cargo](cargo.md): Cargo workspaces, `crates.io` and custom registries (`CRATES_TOKEN`), and Rust binary releases via GoReleaser.
