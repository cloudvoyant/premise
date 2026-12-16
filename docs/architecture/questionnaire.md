---
title: Questionnaire
order: 5
---

# Questionnaire Module

## Overview

The questionnaire module collects interactive or programmatic answers for template selection, template generation, and infrastructure setup. It owns terminal interaction only and does not resolve paths, substitute tokens, or write files.

## Usage

Pass `InteractiveQuestionnaire` for terminal prompts or `AnswerQuestionnaire` for non-interactive callers (such as `pm generate --answer key=value` and tests):

```go
options := core.GenerateOptions{
    Questionnaire: core.InteractiveQuestionnaire{},
}
err := core.Generate(ctx, cwd, selector, options, output)
```

Non-interactive example:

```go
options := core.GenerateOptions{
    Questionnaire: core.AnswerQuestionnaire{
        Answers: map[string]string{"name": "cli"},
    },
}
```

## Design

### Components and Responsibilities

```mermaid
flowchart LR
    subgraph Clients["Module clients"]
        CLI["pm init · pm generate · pm template init"]
        Gen["Generate module (libs/core/generate.go)"]
    end

    subgraph Module["Questionnaire (libs/core/questionnaire.go)"]
        Contract["Questionnaire interface & AnswerQuestionnaire"]
        TUI["InteractiveQuestionnaire & selector pickers"]
    end

    subgraph Deps["Callees and core deps"]
        Reg["Registry module (DefaultRegistry · LoadRegistry)"]
        Huh["charmbracelet/huh (terminal forms)"]
    end

    CLI --> TUI
    Gen --> Contract
    TUI --> Reg
    TUI --> Huh
```

- `pm init`, `pm generate`, and `pm template init` invoke terminal pickers when optional arguments are omitted.
- `Generate` accepts any `Questionnaire` implementation so core generation logic stays completely decoupled from interactive terminals.
- `TUI` loads registry entries through `Registry` and renders `huh` input and select fields.

### Interfaces and Contracts

```go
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
func AskInfrastructureSetup(workspaceName string) (bool, InfrastructureSetup, error)
```

## Implementation

`InteractiveQuestionnaire.Ask` builds terminal fields from registry `Question` declarations (`input` and `select`), validates non-empty required answers, and returns a map keyed by `Question.Populate`.

Template-selection prompts randomize official registry entry order in the picker and return fully qualified `<source>:<template>` selectors rather than anonymous display labels.

## References

- [Core Workspace API: Questionnaires](../api/workspace.md#registries-templates-and-questionnaires)
- [Architecture overview](index.md)
- [Registry module](registry.md)
- [Generate module](generate.md)
