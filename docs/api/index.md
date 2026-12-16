---
title: API Reference
order: 7
---

# API Reference

Complete reference for the Premise CLI (`pm`), workspace and global manifests (`premise.yaml`, `~/.config/premise/config.yaml`), and Go library packages (`github.com/cloudvoyant/premise/libs/core`).

## Reference pages

- [CLI Reference](cli.md): Every `pm` command, subcommand, alias, flag, and environment variable.
- [Manifest & Config](manifest.md): Full `premise.yaml` (`schema-version: "0.3"` and `"0.2"`) and `~/.config/premise/config.yaml` schemas.
- [Core: Workspace & Scaffolding](workspace.md): Typed Go API for configuration, projects, development environment, registries, questionnaires, templates, generation, and merging.
- [Core: Tasks, CI & Release](lifecycle.md): Typed Go API for Mise tasks, CI planning and flows, versioning, releases, and `PackageManagerBackend`.
- [Core: Delivery, Secrets & Providers](delivery.md): Typed Go API for Pulumi infrastructure, migrations, deployment, `pm e2e`, `fnox` secrets, and `libs/core/providers`.

## Go import paths

```go
import (
    "github.com/cloudvoyant/premise/libs/core"
    "github.com/cloudvoyant/premise/libs/core/backends"
    "github.com/cloudvoyant/premise/libs/core/providers"
)
```

Register built-in package managers (`go`, `bun`, `cargo`) before invoking generation or release functions from a Go caller:

```go
if err := backends.RegisterPackageManagers(); err != nil {
    return err
}
```
