---
title: CI Lifecycle Hooks & Linting
order: 8
---

# CI Lifecycle Hooks & Linting

Premise delegates quality checks to each project `mise.toml` task contract so local development and CI run identical commands. Project tasks always win. When a project omits `format`, `format:check`, `lint`, `lint:fix`, or `cyclo`, supported `go`, `bun`, and `cargo` backends supply zero-config defaults and pinned tools.

## Built-in static analysis defaults and project overrides

Each project under `apps/<name>` or `libs/<name>` can define its own `mise.toml` tasks with any tools it prefers. If a static-analysis task is absent from `mise.toml`, Premise falls back to the language backend default tools, temporary fallback configuration (when no committed configuration exists), and commands:

| Backend | Default `format:check` | Default `lint` | Default `cyclo` |
| --- | --- | --- | --- |
| Go (`go`) | `golangci-lint fmt --diff` | `golangci-lint run ./...` | `gocyclo -over <PM_CYCLO_OVER | 15> -ignore '_test\.go$' .` |
| Bun / TS (`bun`) | `oxfmt --check .` | `oxlint .` (+ `bun x tsc --noEmit` when `tsconfig.json` exists) | `oxlint --deny complexity .` |
| Cargo / Rust (`cargo`) | `cargo fmt -p <pkg> -- --check` | `cargo clippy -p <pkg> --all-targets -- -D warnings` | `cargo clippy -p <pkg> --all-targets -- -D clippy::cognitive_complexity` |

Backend fallbacks skip tools already declared in root or project `mise.toml` (so pinned Rust, Go, or JS toolchains are never overridden by defaults) and execute commands directly as argv stages without POSIX `sh -c` for cross-platform Windows compatibility. If a pinned Rust toolchain is missing `clippy` or `rustfmt`, Premise installs that component onto the active toolchain via `rustup component add` and retries once.

To override a default or support another language, define the task in the project `mise.toml`:

```toml
# apps/api/mise.toml
[tasks.build]
run = "go build ./..."

[tasks.test]
run = "go test ./..."

[tasks."format:check"]
run = "gofmt -l ."

[tasks.lint]
run = "go vet ./..."

[tasks.cyclo]
run = "gocyclo -over 20 -ignore '_test\\.go$' ."
```

For `e2e/*` suites (`kind: e2e`), only `test` is required. `build`, `format:check`, `lint`, and `cyclo` run only if defined in the suite `mise.toml`.

## Full CI task lifecycle

When a CI flow runs (`on-commit`, `on-merge`, or `on-deploy`), Premise runs the optional root flow hook first. It then runs the ordered task contract for every selected project:

```mermaid
flowchart TD
    Start["CI flow starts<br/>(on-commit / on-merge / on-deploy)"] --> RootCheck{"Root mise.toml defines<br/>[tasks.&lt;flow&gt;]?"}
    RootCheck -->|"yes"| RootHook["Run root hook once<br/>mise run &lt;flow&gt;"]
    RootCheck -->|"no"| FanOut
    RootHook --> FanOut["Per-project execution<br/>(single runner or project × platform matrix)"]

    FanOut --> Install["1. mise install"]
    Install --> Build["2. mise run build"]
    Build --> Test["3. mise run test"]
    Test --> Fmt["4. format:check<br/>(project task or backend default)"]
    Fmt --> Lint["5. lint<br/>(project task or backend default)"]
    Lint --> Cyclo["6. cyclo (optional)<br/>(project task or backend default)"]

    Cyclo --> DeployCheck{"App project AND<br/>on-deploy flow?"}
    DeployCheck -->|"yes"| OptDeploy["7. Optional: mise run deploy -- &lt;target&gt;<br/>(if task exists)"]
    OptDeploy --> OptE2E["8. Optional: mise run e2e -- &lt;target&gt;<br/>(if task exists)"]
    DeployCheck -->|"no"| NativeCheck{"Platform in<br/>ci.release_platforms<br/>&amp; channel active?"}
    OptE2E --> NativeCheck

    NativeCheck -->|"yes"| ReleaseBuild["mise run release:build<br/>(stages native artifacts)"]
    NativeCheck -->|"no"| Done["Project flow complete"]
    ReleaseBuild --> Done
```

Any non-zero exit stops the project flow and fails the job before release or deployment steps run. When `.gitmodules` exists at the repository root, `pm ci plan` emits `has_submodules=true` and `submodules=recursive` so workflows check out submodules recursively with no `premise.yaml` configuration.

## Root flow hooks and monorepo fan-out

To run workspace-wide checks (such as root Markdown formatting, `actionlint`, or codegen drift checks) before per-project checks, define a task matching the flow name in the root `mise.toml`:

```toml
# mise.toml (workspace root)
[tasks."on-commit"]
description = "Workspace-wide checks run once before per-project flows"
run = [
  "mise run format:check",
  "actionlint .github/workflows/*.yml",
]
```

A root flow hook runs in addition to per-project tasks, not instead of them. Its coordination with monorepo fan-out depends on the execution mode from `pm ci plan`:

```mermaid
flowchart TD
    Plan["pm ci plan"] --> Mode{"Single platform or<br/>multi-platform matrix?"}

    Mode -->|"mode = single"| SingleJob["Single runner job<br/>(pm ci flow &lt;flow&gt;)"]
    SingleJob --> SRoot["1. Run root hook once<br/>(if defined)"]
    SRoot --> SLoop["2. Loop each project in order:<br/>install → build → test → format:check → lint → cyclo"]

    Mode -->|"mode = matrix"| PlanRoot["Plan job runs root hook ONCE<br/>(--root-only)"]
    PlanRoot --> M1["Matrix row: app-a × linux<br/>(--skip-root)"]
    PlanRoot --> M2["Matrix row: app-a × macos<br/>(--skip-root)"]
    PlanRoot --> M3["Matrix row: lib-b × linux<br/>(--skip-root)"]
```

- Single-platform workspaces (`mode: single`): One job runs the root hook once, then runs each eligible project contract in manifest order.
- Multi-platform workspaces (`mode: matrix`): The `plan` job runs the root hook once with `--root-only` before fan-out begins. Each `project × platform` matrix job runs with `--skip-root` so the root hook does not repeat across runners.
- Local monorepo fan-out (`//...:<task>`): During local development, use the Mise monorepo selector to fan out one task across all projects, or run one project task with `pm run`:

```sh
# Fan out one task across all projects via Mise
mise run '//...:format:check'
mise run '//...:lint'
mise run '//...:test'

# Run one task for one project
pm run api:lint

# Run the exact CI flow locally (root hook + per-project contract)
pm ci flow on-commit --release none
```

## Related guides

- [Using automated CI](ci.md): Branch, merge, release, preview, and manual deployment workflows.
- [Managing Premise monorepos](monorepos.md): Workspace layout, schema `0.3` auto-discovery, and `pm e2e`.
- [CI module architecture](../architecture/ci.md): Implementation details for `libs/core/ci.go`.
