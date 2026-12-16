---
title: Test Utilities
audience: private
---

# E2E Testing and Testutils Architecture

## Overview

Premise CLI end-to-end specs live in `e2e/cli/*.spec.ts` and run through Vitest against the compiled `pm` binary. Reusable test orchestration, fixture builders, executable command shims, and HTTP/Git cassette replay live in `libs/testutils/`, while general-purpose TypeScript utilities and CLI/SDK extensions live in `libs/tsutils/`.

Every test run copies real fixture workspaces from `e2e/testdata/` into `e2e/outputs/cli/<spec>/<test-slug>/workspace/`, logs every subprocess call to `cli.log`, and writes an inspectable `artifacts.json` manifest. Outputs remain on disk after passing and failing runs for direct inspection.

## Usage

Run offline replay tests (default in CI) or live provider tests:

```sh
mise run test:e2e                       # replay mode (offline, shims + cassettes)
PREMISE_E2E_MODE=live mise run test:e2e # live GCP + GitHub fixture runs
```

Inside a spec, nest `Given ...`, `When ...`, and `It ...` blocks with `useSuiteHarness` so expensive CLI actions run once per scenario:

```ts
describe("Given a minimal 0.3 workspace", () => {
  describe("When planning on-commit CI", () => {
    const suite = useSuiteHarness("ci-plan-minimal");
    beforeAll(async () => {
      await suite.pm(["ci", "plan", "--flow", "on-commit", "--json"]);
    });
    it("It should emit single mode", () => { /* ... */ });
  });
});
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        Specs["e2e/cli/*.spec.ts (Vitest BDD specs)"]
        CleanupCLI["mise run e2e:cleanup"]
    end

    subgraph Module["Test Utilities (libs/testutils/)"]
        Harness["premise-harness.ts (isolated HOME/MISE/PULUMI)"]
        Fixtures["fixtures.ts & shims.ts"]
        Cassette["cassette.ts & cassette-proxy.ts"]
        Mode["mode.ts & config.ts"]
    end

    subgraph Deps["Callees and core deps"]
        TSUtils["libs/tsutils/ (process.ts · fs.ts · gcsx.ts · ghx.ts)"]
        Bin["bin/premise (pm binary)"]
        Data["e2e/testdata/ · e2e/recordings/ · e2e/outputs/cli/"]
    end

    Specs --> Harness
    Specs --> Fixtures
    Specs --> Cassette
    CleanupCLI --> TSUtils
    Harness --> TSUtils
    Harness --> Bin
    Harness --> Data
    Fixtures --> TSUtils
    Cassette --> Data
```

- `mode.ts` resolves `PREMISE_E2E_MODE` to `replay` (offline shims and cassettes), `live` (real cloud fixtures without modifying recordings), or `record` (live run refreshing redacted cassettes).
- `premise-harness.ts` copies fixtures into `e2e/outputs/cli/`, isolates environment variables, logs commands to `cli.log`, writes `artifacts.json`, and runs cleanup callbacks on `dispose()`.
- `shims.ts` writes executable `0755` shims for replay-mode external boundaries (`gcloud`, `mise`, `goreleaser`, `pm`), while `cassette.ts` replays HTTP/Git traffic fail-closed.

### Data and Control Flow

```mermaid
sequenceDiagram
    participant Spec as Vitest Spec (When ...)
    participant Hook as useSuiteHarness / usePremiseHarness
    participant Harness as PremiseHarness
    participant Binary as bin/premise (pm)

    Spec->>Hook: Create harness in beforeAll or beforeEach
    Hook->>Harness: Copy fixture into e2e/outputs/cli/<spec>/<slug>/workspace
    Spec->>Harness: h.pm([...]) / h.git([...]) / h.run(...)
    Harness->>Binary: Spawn process with isolated HOME/MISE/PULUMI env
    Binary-->>Harness: Exit code, stdout, stderr
    Harness->>Harness: Append transcript to cli.log
    Spec->>Harness: h.writeManifest() -> artifacts.json
    Hook->>Harness: dispose() runs remote cleanups unless PREMISE_E2E_KEEP_REMOTE
```

### Interfaces and Contracts

```ts
// libs/testutils/premise-harness.ts
export class PremiseHarness {
  pm(args: string[], options?: RunOptions): Promise<CommandResult>;
  git(args: string[], options?: RunOptions): Promise<CommandResult>;
  run(command: string, args?: string[], options?: RunOptions): Promise<CommandResult>;
  writeManifest(): Promise<void>;
  dispose(): Promise<void>;
}

// libs/testutils/fixtures.ts & mode.ts
export function useSuiteHarness(slug: string): PremiseHarness;
export function usePremiseHarness(slug: string): PremiseHarness;
export function e2eMode(): "replay" | "live" | "record";
export function isReplayMode(): boolean;
export function isLiveOrRecordMode(): boolean;
```

## Implementation

General-purpose TypeScript helpers and external CLI/SDK wrappers live in `libs/tsutils/` rather than `libs/testutils/`:

- `process.ts`: `execProcess` subprocess runner and `CommandResult` type.
- `fs.ts`: `sha256`, `slugify`, `hostCIPlatform`, `pathExists`.
- `gcsx.ts`: GCS and Pulumi backend helpers (`readGcsObject`, `assertSavedPulumiState`, `destroyPulumiStack`, `resolveLiveGcpConfig`).
- `ghx.ts`: GitHub CLI helpers (`fixtureGithubRepo`, `assertPrivateFixtureRepo`, `deleteGithubBranch`, `deleteGithubReleaseAndTag`).

CLI and SDK wrappers use the `x` suffix (`ghx.ts`, `gcsx.ts`, matching Go's `pulumix.go` and `fnoxx.go`) to mark external tool boundaries.

## References

- [E2E guide](../../e2e/README.md)
- [Secrets module](./secrets.md)
- [Architecture overview](index.md)
