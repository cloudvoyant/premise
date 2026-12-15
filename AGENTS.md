# Hard rules

- Keep only `on-commit.yml`, `on-deploy.yml`, and `on-merge.yml`. Do not add reusable or test workflows.
- Keep checks, task fan-out, and publication before environment deployment.
- Existing environments migrate before infra updates. New environments migrate after the first apply. Clients apply database prerequisites separately and keep migrations backward compatible.
- Infra or migration failure stops the flow. App deploy or health failure runs client rollback tasks using platform history. Do not add recovery stores, artifact ledgers, or custom locks.
- Keep `on-deploy` manual-only. Feature-push previews run on commit. Preview cleanup runs on merge, with a branch-deletion fallback.
- Get explicit user approval before changing this lifecycle. See [CI](docs/guides/ci.md) and [migrations](docs/guides/migrations.md).
- Run live infra validation separately on demand. Do not add it to CI.
- Authenticate through `pm infra auth --ci` and provider adapters. Do not use cloud-provider Actions for auth or tool setup. Install tools through Mise.
- Unsupported providers use the root `ci:auth` task after native auth. Pulumi reuses provider credentials or protected CI secrets. See [providers](docs/providers/index.md).
- Use released action tags. A compatible RC is allowed for a tandem PR. Keep generated workflows consistent with repository workflows.

# Organization

- Prefer keeping related behavior in the existing module or backend, with one matching `_test.go` file. Avoid adding files for a few functions unless it improves organization and semantic clarity. Put file-scoped helpers at the bottom; use a dedicated utility file when the utilities form a coherent shared responsibility.
- Keep infra setup and querying in `libs/core/infra.go`, app deploy and rollback in `libs/core/deploy.go`, and CI sequencing in `libs/core/ci.go`.
- Put provider interfaces and implementations in `libs/core/providers`. Keep provider behavior independent of the CI runner; put runner identity exchange and output formatting in CI adapters.
- Put new external-tool wrappers in `libs/core/extensions`. Move existing wrappers in a separate follow-up.
- Put shared TypeScript utilities in `libs/tsutils/` and shared E2E test harness, fixture, shim, and cassette utilities in `libs/testutils/`. Name CLI and simple SDK wrapper modules with an `x` suffix (such as `ghx.ts`, `gcsx.ts`, `pulumix.go`, `fnoxx.go`) to indicate they are extensions.
- Define application tasks in `mise.toml`. Do not add standalone task dispatcher scripts.
- [Proposed] Keep `templates/premise-app` and `templates/premise-lib` registered under `template_registry` in `premise.yaml` so `cloudvoyant/premise` continues to serve its language-agnostic official templates alongside the monorepo workspace.
- Keep reusable test files in fixtures. Process doubles may replace tools for module failure tests.
- See [module docs](docs/architecture/index.md) and the [E2E guide](e2e/README.md).

# Style

## Go

- Follow `libs/core/template.go`. Exported functions and methods go under `// Public API -----------------------------------------------------------------`.
- Put unexported functions, helper types, and methods on unexported types at the bottom under `// Private helpers ------------------------------------------------------------`.
- Keep documentation with each declaration. Avoid comments that repeat its name and description.
- Put each field of a multi-field struct declaration or literal on its own line.

## Cobra

- Define each command in a named function such as `InfraCommand() *cobra.Command`. Do not use a `New` prefix or build commands in loops.
- Create the command, flags, and children in that function. Keep flag values local to each command instance.
- Keep one `init` in `apps/premise/cmd/root.go`; it only registers top-level commands explicitly.
- Parse flags inside `RunE`. Execution helpers accept plain inputs, not Cobra commands.
- Read release environment variables inside the release module and expose typed results.

## Documentation

- Use short sentences, working examples, and diagrams for flows. Put Usage before API.
- Keep each paragraph on one source line. Prettier enforces soft wraps in `docs/**/*.md`.
- Keep module docs focused on their own commands and responsibilities.

## Tests

- Use `// Fixtures -------------------------------------------------------------------`, `// Tests ----------------------------------------------------------------------`, then `// Private helpers ------------------------------------------------------------` in Go test files and TypeScript `e2e/cli/*.spec.ts` specs. Omit empty sections and keep related test groups together.
- Name Go test files after the source file whose functions they test (such as `foo_test.go` for `foo.go`); avoid catch-all package test files.
- Prefer command E2E tests, then module integration tests. Avoid tests that mirror implementation.
- Separate Arrange, Act, and Assert with blank lines. Name the behavior and expected outcome.
- [Proposed] Keep test names short and behavioral (such as "it applies shared first then dev"); keep exact flag or output invariants in assertions rather than test names.
- Do not tag test names with ticket or issue IDs; use `beforeAll` setup with separate focused assertions for each verified side effect or invariant.
- Write new Go tests in nested BDD style (`t.Run("when ...", ...)` and `t.Run("it ...", ...)`), placing assertions inside focused `t.Run("it ...", ...)` subtests rather than flat `TestXxx` functions.
- Organize CLI E2E specs under `e2e/cli/` by command and major flow: `scaffolding.spec.ts`, `secrets.spec.ts`, `infra.spec.ts`, `release.spec.ts`, `on-commit.spec.ts`, `on-merge.spec.ts`, and `on-deploy.spec.ts`. Nest `Given ...`, `When ...`, and `It ...` scopes; use `beforeAll` inside `When ...` blocks to run expensive CLI actions once and split outcomes into focused `it('It should ...')` assertions.
- Store real, inspectable scaffolded workspaces and registries under `e2e/testdata/` and copy them into `e2e/outputs/cli/<spec>/<test-slug>/workspace/` alongside `cli.log` and `artifacts.json` on every run; avoid assembling workspaces inline in spec files.
- Matrix provider-backed E2E specs (such as secret backends and per-ecosystem `bun`, `rust`, and `go` variants) over supported providers instead of duplicating separate blocks.
- Keep actions and assertions visible. Put reusable setup and process execution in helpers.
- Each test case must run standalone without depending on sibling scenarios.
- Assert cleanup explicitly; keep `t.Cleanup` or harness disposal as the resource safety net.
