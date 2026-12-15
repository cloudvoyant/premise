# Architecture Decision Records

Records follow the [MADR](https://adr.github.io/madr/) format — see [template.md](template.md). Directories are `NNNN-kebab-title/ADR.md`, numbered sequentially.

| ADR                                          | Status   | Summary                                                                                           |
| -------------------------------------------- | -------- | ------------------------------------------------------------------------------------------------- |
| [0001](0001-core-concepts/ADR.md)            | proposed | What premise is; terminology and relationships                                                    |
| [0002](0002-cli-design/ADR.md)               | proposed | CLI surface, command shape, and the `pm` alias                                                    |
| [0003](0003-template-root-merging/ADR.md)    | accepted | Focused template-root merging and validation                                                      |
| [0004](0004-secrets-management/ADR.md)       | proposed | Runtime secret injection via fnox and GCP Secret Manager, `.env` pull escape hatch, and CI push   |
| [0005](0005-private-test-obfuscation/ADR.md) | proposed | Private holdout and E2E test obfuscation across public repositories via Mise hooks and trusted CI |

Background research lives under `.codevoyant/explore/premise-composition-and-evolution/`.

## Articles

- [tooling.md](tooling.md) — architecture documentation and diagramming tools

## References

- [architecture-decision-record](https://github.com/architecture-decision-record/architecture-decision-record)
- [MADR decision-record template](https://github.com/architecture-decision-record/architecture-decision-record/tree/main/locales/en/templates/decision-record-template-of-the-madr-project)
- [arc42 method](https://arc42.org/method/)
