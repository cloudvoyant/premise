---
title: Providers
order: 5
---

# Providers

Premise defines each provider category by the **capabilities** it supplies to the workspace lifecycle. Gaps in built-in coverage can be filled today with custom mise task hooks (`publish`, `publish:rc`, `ci:auth`, or custom release artifacts) while built-in support expands on the [Roadmap](../roadmap.md).

## Capability coverage matrix

### [CI](ci/index.md)

**Capabilities:** mise environment sync, workflow scaffolding, checks & task matrixing, release tagging & publishing, preview & environment deploys.

| Provider | Env sync (mise) | Workflow scaffolding & matrixing | Releases & publishing | Preview & env deploys |
| --- | --- | --- | --- | --- |
| **[GitHub](ci/github.md)** | Supported | Supported | Supported | Supported |
| **[GitLab](ci/gitlab.md)** | Planned | Planned | Planned | Planned |

### [Package Managers](package-managers/index.md)

**Capabilities:** workspace validation, package registry publish, binary/archive builds (OS/arch targets), Docker/OCI publish, release channels.

| Backend | Package registry publish | Binary / archive releases (GoReleaser) | Built-in release targets (OS / Arch) | Docker / OCI publish | Release channels |
| --- | --- | --- | --- | --- | --- |
| **[Go](package-managers/go.md)** (`go`) | Git tag (`go get` / `pkg.go.dev`, custom registry hook) | Supported (CLI binaries) | `linux` (`amd64`, `arm64`), `macos` (`amd64`, `arm64`), opt-in `windows` (`amd64`, `arm64`) | Planned (mise hook today) | Stable (`vX.Y.Z`), RC (`vX.Y.Z-rc.N`), floating `vMAJOR` |
| **[Bun](package-managers/bun.md)** (`bun`) | npm-compatible registries (`NODE_AUTH_TOKEN`) | Not built-in (mise hook today) | N/A (registry package) | Planned (mise hook today) | Stable (`latest`), RC (`rc` tag) |
| **[Cargo](package-managers/cargo.md)** (`cargo`) | `crates.io` (`CRATES_TOKEN`) & custom Cargo registries | Supported (`builder: rust`) | `linux` (`x86_64`, `aarch64`), `macos` (`x86_64`, `aarch64`); Windows not built-in | Planned (mise hook today) | Stable (`vX.Y.Z`), RC (`vX.Y.Z-rc.N`) |
| **Generic / Custom templates** | Custom `publish` / `publish:rc` mise hooks | Custom files via `output-dir` / `files-dir` | Runner-defined (`linux`, `macos`, `windows`) | Planned (mise hook today) | Stable & RC via GitHub Releases |

### [Secrets](secrets/index.md)

**Capabilities:** pull secrets (`pm secrets pull`, including `--format shell|dotenv|json`), push CI secrets and variables (`pm secrets push`), file-based secret support (JSON/dotenv secret files & private local `.env` files), and KMS/vault integration (enabled via [`fnox`](https://fnox.jdx.dev/)).

| Backend / KMS | Pull (`pm secrets pull`) | Push (`pm secrets push`) | File-based secrets | Notes |
| --- | --- | --- | --- | --- |
| **[fnox](secrets/fnox.md)** (GCP SM, AWS SM, Azure KV, Vault, 1Password, Age) | Supported | Supported (GitHub Actions org/repo/env) | Supported | `fnox` powers KMS lookups, local env/stdout export, and bundled CI secret pushes (`PREMISE_CI_SECRETS`) with masking and redaction |

### [Infrastructure](infrastructure/index.md)

**Capabilities:** setup/init, plan (`pm infra plan`), apply (`pm infra apply`), destroy (`pm infra destroy`), state queries (`pm infra query`), state/hosting backends, and migrations/rollbacks. Premise is cloud-agnostic for resources.

| Provider | Plan & apply | Destroy & query | State / hosting backends | Migrations & rollbacks |
| --- | --- | --- | --- | --- |
| **[Pulumi](infrastructure/pulumi.md)** | Supported | Supported | DIY (`gs://`, `azblob://`, `s3://`, etc.) & Pulumi Cloud (hosted Pulumi planned) | Supported |
| **Terraform** | Planned | Planned | Planned (DIY & hosted Terraform) | Planned |

**Cloud authentication & convention backends (`pm infra auth --ci`, `pm config`):** [GCP](infrastructure/gcp.md) has a built-in auto-refreshing OIDC/WIF auth adapter and convention GCS bucket provisioning via global config (`pm config set backend.provider gcp`); AWS, [Azure](infrastructure/azure.md), and other clouds plug in through a root `ci:auth` mise task.
