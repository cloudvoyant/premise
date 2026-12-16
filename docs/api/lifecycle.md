---
title: "Core: Tasks, CI & Release"
order: 4
---

# Core: Tasks, CI & Release

Go library reference for Mise task execution, CI scheduling and flows, Conventional Commits versioning, releases, and `PackageManagerBackend` plugins.

```go
import (
    "github.com/cloudvoyant/premise/libs/core"
    "github.com/cloudvoyant/premise/libs/core/backends"
)
```

---

## Tasks and Mise configuration

Run workspace or project Mise tasks and compose `mise.toml` files.

### Functions and runner methods

```go
func RunRootTask(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error
func RunProjectTask(ctx context.Context, root, projectName, task string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error
func RunProjectContracts(ctx context.Context, root, task string, stdin io.Reader, stdout, stderr io.Writer) error
func ContractTasks(kind string) ([]string, error)

func ExtractMiseConfig(label string, data []byte) (MiseConfig, error)
func MergeMiseConfigs(shared, selected MiseConfig, templateKind, registryIdentity string, resolver MergeConflictResolver) (MiseMergeResult, error)

type MiseTaskRunner struct {
    Stdout io.Writer
    Stderr io.Writer
}

func (r MiseTaskRunner) Run(ctx context.Context, directory string, additions map[string]string, arguments ...string) error
func (r MiseTaskRunner) TaskExists(ctx context.Context, directory, task string) (bool, error)
```

Example:

```go
runner := core.MiseTaskRunner{Stdout: stdout, Stderr: stderr}
if ok, err := runner.TaskExists(ctx, pkgDir, "publish"); err != nil {
    return err
} else if ok {
    return runner.Run(ctx, pkgDir, map[string]string{"NODE_AUTH_TOKEN": token}, "run", "publish")
}
```

Errors:

- `RunProjectTask` returns `ErrProjectNotFound` when `projectName` does not match a discovered or declared project.
- `TaskExists` converts Mise "Task not found" exits to `(false, nil)` and returns all other errors.

---

## CI planning and execution

Plan single-runner or multi-platform matrices, format CI step outputs, and execute lifecycle flows.

### Functions and constants

```go
type CIFlow string

const (
    CIFlowOnCommit CIFlow = "on-commit"
    CIFlowOnMerge  CIFlow = "on-merge"
    CIFlowOnDeploy CIFlow = "on-deploy"
)

func ParseCIFlow(value string) (CIFlow, error)
func ParseCIReleaseMode(value string) (CIReleaseMode, error)
func HostCIPlatform() (string, error)
func CIRunner(platform string) (string, error)

func SelectCIProjects(root string, manifest Config, flow CIFlow) ([]CIPlatformProject, error)
func PlanCISchedule(ctx context.Context, root string, manifest Config, flow CIFlow, environment, branch string) (CISchedule, error)
func WriteCIPlanOutputs(output io.Writer, provider string, plan CISchedule) error

func RunCIFlow(ctx context.Context, root string, flow CIFlow, environment string, releaseMode CIReleaseMode, stdin io.Reader, stdout, stderr io.Writer) error
func RunCIFlowWithOptions(ctx context.Context, root string, flow CIFlow, environment string, releaseMode CIReleaseMode, options CIFlowOptions, stdin io.Reader, stdout, stderr io.Writer) error
```

### `CISchedule`

| Field | Type | Description |
| --- | --- | --- |
| `Mode` | `string` | `"single"`, `"matrix"`, or `"none"` (shared-only infrastructure repositories). |
| `Runner` | `string` | Runner image in single mode (for example `"ubuntu-22.04"`). |
| `HasInfrastructure` | `bool` | `true` when `infra/env` or `infra/shared` exists. |
| `HasEnvInfrastructure` | `bool` | `true` when `infra/env/Pulumi.yaml` exists. |
| `HasSharedInfrastructure` | `bool` | `true` when `infra/shared/Pulumi.yaml` exists. |
| `HasGitHubRelease` | `bool` | Whether a GitHub Release is planned. |
| `HasPublishablePackages` | `bool` | Whether any active backend has publishable packages. |
| `HasSubmodules` | `bool` | Auto-detected from root `.gitmodules`. |
| `Submodules` | `string` | Checkout setting (`"recursive"` or `"false"`). |
| `HasNative` | `bool` | Whether any matrix row stages native artifacts. |
| `Matrix` | `[]CIMatrixRow` | Project x platform execution rows. |
| `Excluded` | `[]CIPlatformProject` | Projects excluded from the flow with reasons. |
| `Migrations` | `[]MigrationGroup` | Discovered or declared migration groups. |

### `CIFlowOptions`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `Project` | `string` | All | Filter execution to one project. |
| `Platform` | `string` | Host OS | Filter execution to one platform (`linux`, `macos`, `windows`). |
| `Backend` | `string` | Manifest / global | Infrastructure backend override. |
| `Branch` | `string` | Current branch | Preview branch identity. |
| `Channel` | `string` | None | Native artifact staging channel (`stable` or `rc`). |
| `Version` | `string` | None | Artifact version for staged native builds. |
| `OutputDir` | `string` | None | Output directory for staged native files. |
| `RootOnly` | `bool` | `false` | Run only the root flow hook (matrix `plan` job). |
| `SkipRoot` | `bool` | `false` | Skip the root flow hook (matrix worker jobs). |

---

## Versioning

Calculate Conventional Commits versions and validate package publication tags.

```go
type VersionBump string

const (
    VersionBumpPatch VersionBump = "patch"
    VersionBumpMinor VersionBump = "minor"
    VersionBumpMajor VersionBump = "major"
)

func CurrentVersion(root string) (string, error)
func NextVersion(root string) (string, error)
func ParseVersionBump(value string) (VersionBump, error)
func BumpedVersion(root string, bump VersionBump) (string, error)
func ValidateRCIdentifier(identifier string) error
func ReleaseCandidateVersion(root, identifier string) (string, error)
func ValidatePackagePublicationVersion(version, task string) (string, error)
```

Errors:

- `BumpedVersion(root, VersionBumpMajor)` returns an error when `workspace.release.keep_v0` is `true` on a `v0.x.y` repository.
- `ValidatePackagePublicationVersion` rejects prereleases on `publish`, stable tags on `publish:rc`, and build metadata (`+...`).

---

## Releases

Plan, build, preflight, tag, and publish GitHub Releases and language packages.

### Functions

```go
func PlanStableRelease(ctx context.Context, root string) (ReleasePlan, error)
func PrepareStableRelease(ctx context.Context, root string, stdout io.Writer) (ReleasePlan, error)
func BuildReleaseArtifacts(ctx context.Context, root string, stdout, stderr io.Writer) error
func GoReleaserConfig(root string) ([]byte, error)
func ExpectedReleaseGroups(root string) ([]string, error)

func PreflightReleasePackages(ctx context.Context, root, channel, expectedVersion string, stdout, stderr io.Writer) error
func PublishRelease(ctx context.Context, root string, options ReleasePublishOptions, stdout, stderr io.Writer) (ReleasePlan, error)
func PublishReleasePackages(ctx context.Context, root, channel, expectedVersion string, stdout, stderr io.Writer) (ReleasePlan, error)
func PublishGitHubRelease(ctx context.Context, root string, stdout, stderr io.Writer) (ReleasePlan, error)
func PublishLanguagePackages(ctx context.Context, root string, stdout, stderr io.Writer) (ReleasePlan, error)
func PublishStableRelease(ctx context.Context, root string, stdout, stderr io.Writer) (ReleasePlan, error)
```

### `ReleasePlan`

| Field      | Type     | Description                                          |
| ---------- | -------- | ---------------------------------------------------- |
| `Version`  | `string` | Selected SemVer tag (`vX.Y.Z` or `vX.Y.Z-rc.N`).     |
| `ReuseTag` | `bool`   | `true` when the target tag already points at `HEAD`. |
| `Skip`     | `bool`   | `true` when no releasable commits exist.             |

### `ReleasePublishOptions`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `Channel` | `string` | Yes | `"stable"` or `"rc"`. |
| `ExpectedVersion` | `string` | Yes (CI) | Exact SemVer tag expected for convergence publish. |
| `TriggeringCommit` | `string` | Yes (CI) | Triggering commit SHA verified before tagging. |
| `FilesDir` | `string` | No | Directory containing staged native artifacts. |
| `ExpectedGroups` | `[]string` | No | Required native artifact groups validated before tagging. |

---

## Package manager backends

Built-in backends (`backends.Go{}`, `backends.Bun{}`, `backends.Cargo{}`) register via `backends.RegisterPackageManagers()`.

### Interface and registration

```go
func RegisterPackageManagerBackend(backend PackageManagerBackend) error
func StaticAnalysisDefaultsForProject(root, projectPath string, manifest Config) (StaticAnalysisDefaults, bool, error)

type PackageManagerBackend interface {
    ID() string
    Ecosystem() string
    SupportsPackages() bool

    GetPackageMetadata(root string, template Template) (PackageMetadata, bool, error)
    ValidatePackage(root string, template Template) error
    ParseDependencies(manifest []byte) ([]Dependency, error)
    WriteDependencies(manifest []byte, dependencies []Dependency) ([]byte, error)

    ManagedWorkspaceFiles() []string
    PrepareGeneration(PackageGenerationContext) ([]MergeEntry, error)

    WillPublishOk(context.Context, string, Template, string, string) (bool, error)
    PreflightPublication(context.Context, string, string, string) error
    PublishesFromGitTag() bool
    ReleaseTools(string, Config) ([]string, error)
    CreateGoReleaserConfig(root string, manifest Config) (string, error)
    ReleaseWorkspace(context.Context, string, io.Writer, io.Writer) (string, bool, error)
    PublishPackages(context.Context, string, string, string, io.Writer, io.Writer) error

    StaticAnalysisDefaults(root, projectPath string) (StaticAnalysisDefaults, bool, error)
}
```

### `StaticAnalysisDefaults`

| Field | Type | Description |
| --- | --- | --- |
| `Tools` | `map[string]string` | Pinned Mise tools installed when a project omits static-analysis tasks. |
| `FallbackFiles` | `map[string]string` | Temporary configuration files written only when no committed config exists. |
| `Commands` | `map[string]string` | Default commands keyed by task (`format`, `format:check`, `lint`, `lint:fix`, `cyclo`). |

Errors:

- Enabling two backends with the same `Ecosystem()` (for example `bun` and `pnpm`) fails backend resolution before generation or release.
