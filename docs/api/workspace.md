---
title: "Core: Workspace & Scaffolding"
order: 3
---

# Core: Workspace & Scaffolding

Go library reference for manifests, global config, projects, development tools, template registries, questionnaires, generation, and root-file merging.

```go
import "github.com/cloudvoyant/premise/libs/core"
```

---

## Configuration and manifests

Load, validate, initialize, and atomically persist `premise.yaml` and `~/.config/premise/config.yaml`.

### Functions

```go
const ManifestFilename = "premise.yaml"

func NewManifest(name string) Config
func LoadManifest(path string) (Config, error)
func SaveManifest(path string, manifest Config) error
func FindManifest(start string) (manifestPath string, repoRoot string, err error)
func DefaultProviders() Providers

func InitializeWorkspace(root, workspaceMiseTemplate string, workflowAssets ...WorkflowAsset) (string, error)
func InitializeTemplateRegistry(root string) (string, error)

func GlobalConfigPath() (string, error)
func LoadGlobalConfig() (GlobalConfig, error)
func SaveGlobalConfig(path string, cfg GlobalConfig) error
func SetGlobalConfigValue(path, key, value string) error
func ResolveWorkspaceBackendURL(manifest Config, global GlobalConfig) (url string, inferred bool, err error)
```

### `Config` methods

```go
func (c Config) Validate() error
func (c *Config) AddProject(project Project) error
func (c *Config) MergePackageManagers(packageManagers ...string) error
func (c Config) DeclaredTemplates() []Template
func (c Config) FindTemplate(name string) (Template, error)
func (c Config) PublicationTargets() []Template
func (c Config) FloatingMajorTags() bool
func (c Config) KeepV0() bool
```

Example:

```go
manifestPath, root, err := core.FindManifest(cwd)
if err != nil {
    return err
}
manifest, err := core.LoadManifest(manifestPath)
if err != nil {
    return err
}
if err := manifest.MergePackageManagers("go"); err != nil {
    return err
}
return core.SaveManifest(filepath.Join(root, core.ManifestFilename), manifest)
```

Errors:

- `FindManifest` returns `ErrNotPremiseProject` when no `premise.yaml` exists in any ancestor directory.
- `LoadManifest` fails on unknown YAML keys, multiple YAML documents, unsupported schema versions, or structural validation failures.

---

## Development environment and projects

Install workspace Mise tools and resolve conventional project directories (`apps/`, `libs/`, `e2e/`).

```go
func InstallDevTools(ctx context.Context, root string, stdout, stderr io.Writer) error
func HasProjectMiseConfigs(root string) (bool, error)
func ValidateProjectName(name string) error
func KindDirectory(kind string) (string, error)
func DetectProjectKind(root string) (ProjectKind, error)
```

`KindDirectory` maps `"app"` -> `"apps"`, `"lib"` -> `"libs"`, and `"e2e"` -> `"e2e"`.

---

## Registries, templates, and questionnaires

Resolve local or remote Git registries, validate template contracts, and collect answers interactively or programmatically.

### Functions and interfaces

```go
func ParseTemplateSelector(selector string) (TemplateSelector, error)
func ClassifyGenerateSelector(argument string) (ClassifiedGenerateSelector, error)
func LoadRegistry(sourceRoot string) (Registry, error)
func DefaultRegistry(ctx context.Context, progress io.Writer) ([]RegistryEntry, error)
func ResolveOfficialTemplateName(ctx context.Context, name string, progress io.Writer) (string, error)
func ResolveTemplateSource(ctx context.Context, workspaceRoot, selector string) (string, TemplateSelector, error)

func TemplateDirectory(sourceRoot, templatePath string) (string, error)
func RenderTemplateMise(kind string) (string, error)
func InitializeTemplate(root, kind string) (string, error)
func TestTemplateContracts(ctx context.Context, root string, manifest Config, stdout, stderr io.Writer) error
func ValidateTemplateName(name string) error

type Questionnaire interface {
    Ask(questions []Question) (map[string]string, error)
}

type InteractiveQuestionnaire struct{}
type AnswerQuestionnaire struct {
    Answers map[string]string
}

func AskTemplateKind() (string, error)
func AskDefaultTemplate(ctx context.Context, progress io.Writer) (string, error)
func AskRegistryTemplate(ctx context.Context, source string, progress io.Writer) (string, error)
```

Errors:

- `ResolveOfficialTemplateName` fails when a bare name matches zero or multiple official registries.
- `TemplateDirectory` fails if the resolved template path escapes `sourceRoot`.

---

## Generation

Plan, validate in a disposable candidate, and apply create-only project generation with rollback on failure.

### Functions

```go
func Generate(ctx context.Context, cwd, selector string, options GenerateOptions, output io.Writer) error
func BuildGeneratePlan(request GenerateParameters) (*GeneratePlan, error)
func ApplyGeneratePlan(ctx context.Context, plan *GeneratePlan, output io.Writer) error
func ResolveSubstitutions(template Template, answers map[string]string) (map[string]string, error)
```

### `GenerateOptions`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `Questionnaire` | `Questionnaire` | No | Answer provider (`InteractiveQuestionnaire` or `AnswerQuestionnaire`). |
| `ConflictResolver` | `MergeConflictResolver` | No | Conflict handler for root-file and scalar merge collisions. |

### `GenerateParameters`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `WorkspaceName` | `string` | Yes | Client workspace name from `premise.yaml`. |
| `PackageManagers` | `[]string` | No | Active package-manager backend IDs. |
| `RegistryRoot` | `string` | Yes | Absolute path to the resolved template registry root. |
| `TemplateRoot` | `string` | Yes | Absolute path to the selected template directory. |
| `ClientRepoRoot` | `string` | Yes | Absolute path to the destination client repository root. |
| `ProjectPath` | `string` | Yes | Destination relative project path (`apps/<name>`, `libs/<name>`, or `e2e/<name>`). |
| `ProjectPaths` | `[]string` | No | Existing sibling project paths in the client workspace. |
| `RegistryWorkspaceFiles` | `[]string` | No | Shared root files merged on every generation. |
| `RegistryWorkspaceInitFiles` | `[]string` | No | Root quality-rule files copied only when missing. |
| `TemplateKind` | `string` | Yes | Template kind (`app`, `lib`, or `e2e`). |
| `Substitutions` | `map[string]string` | No | Literal token replacements applied across staged files. |
| `RegistryIdentity` | `string` | No | Identifier used when namespacing colliding non-contract Mise tasks. |
| `TemplateIdentity` | `string` | No | Template identifier recorded for provenance. |
| `ResolveConflict` | `MergeConflictResolver` | No | Conflict decision callback (defaults to terminal prompt). |

Errors:

- `BuildGeneratePlan` fails on overlapping native file claims, path traversal, or existing destination project directories.
- `ApplyGeneratePlan` removes temporary stages on failure and restores original root files if publication fails mid-flight.

---

## Merging

Combine structured settings and native dependency lists without writing to disk.

### Functions

```go
type MergeConflictResolver func(MergeConflict) (MergeDecision, error)

func MergeJSON(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeTOML(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeYAML(path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
func MergeDependencies(path string, shared, selected []Dependency, resolver MergeConflictResolver) ([]Dependency, error)
func MergeManifestDependencies(backend PackageManagerBackend, path string, shared, selected []byte, resolver MergeConflictResolver) ([]byte, error)
```

### `Dependency`

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `Name` | `string` | Yes | Dependency or tool identifier. |
| `Scope` | `[]string` | No | Native section path (such as `dependencies` or `workspace.dependencies`). |
| `Version` | `string` | No | Version or constraint string. |
| `Options` | `any` | No | Native fields (`path`, `features`, tool settings), or `nil` for plain version strings. |
| `Indirect` | `bool` | No | Preserves direct vs. indirect marker for Go `go.mod`. |

### `MergeConflict`

| Field         | Type     | Description                                              |
| ------------- | -------- | -------------------------------------------------------- |
| `Path`        | `string` | Colliding relative file path.                            |
| `Key`         | `string` | Colliding setting or task key.                           |
| `Kind`        | `string` | Conflict category (`file`, `scalar`, `env`, and others). |
| `Shared`      | `string` | Incoming registry value.                                 |
| `Selected`    | `string` | Existing client value.                                   |
| `AllowRename` | `bool`   | Whether `MergeChoiceRename` is valid for this collision. |

### `MergeDecision`

| Field    | Type          | Description                                                 |
| -------- | ------------- | ----------------------------------------------------------- |
| `Choice` | `MergeChoice` | One of `keep-shared`, `use-selected`, `rename`, or `abort`. |
| `Rename` | `string`      | Target name when `Choice` is `rename`.                      |

Errors:

- `MergeDependencies` fails automatically when shared and selected concrete versions cross a major version boundary.
