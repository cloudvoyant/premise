---
title: Cargo
order: 3
---

# Cargo

The `cargo` backend implements Rust workspace validation, `crates.io` and custom Cargo registry publication, and GoReleaser Rust binary builds.

## Configuration

Declare `cargo` under `workspace.package_managers` in `premise.yaml`:

```yaml
workspace:
  package_managers: [cargo]
```

Each Rust project under `apps/<name>` or `libs/<name>` owns a direct `Cargo.toml` whose package name matches the declared project name in `premise.yaml`.

## Publishing and releases

- Registries: Crates with `publish = true` publish to `crates.io` using `CRATES_TOKEN`. Crates listing `publish = ["my-registry"]` publish to that custom registry using its registry token.
- Binary releases: CLI apps under `apps/` without `tauri.conf.json` or native `ci.release_platforms` generate GoReleaser `builder: rust` builds and archives for `x86_64-unknown-linux-gnu`, `aarch64-unknown-linux-gnu`, `x86_64-apple-darwin`, and `aarch64-apple-darwin`, resolving the binary name from `[[bin]] name` in `Cargo.toml` (falling back to `[package] name`). Apps declaring `ci.release_platforms` or `tauri.conf.json` stage native release artifacts per platform matrix job instead.
- Channels: Supports stable (`vX.Y.Z`) and `[publish-rc]` (`vX.Y.Z-rc.N`) releases.
