---
title: Bun
order: 2
---

# Bun

The `bun` backend implements npm-compatible workspace management and package publication through the Bun CLI.

## Configuration

Declare `bun` under `workspace.package_managers` in `premise.yaml`:

```yaml
workspace:
  package_managers: [bun]
```

Each publishable project under `libs/<name>` or `apps/<name>` uses its direct `package.json`:

- Set `"private": false` and `"publishConfig": { "access": "public" }` (or a custom `"registry"`) to make a package eligible for publication.
- Private packages (`"private": true`) are skipped automatically.

## Publishing and releases

- **Preflight:** Premise validates workspace dependencies, checks that the target version does not already exist in the registry, and requires `NODE_AUTH_TOKEN` before tagging.
- **Channels:** Stable releases publish to the `latest` dist-tag; `[publish-rc]` releases publish to the `rc` dist-tag.
- **Binaries / Docker:** Not built-in for Bun; override via custom mise release tasks when needed.
