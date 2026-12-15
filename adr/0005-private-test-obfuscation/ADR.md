# Private Test Obfuscation via Decoupled Mise Hooks and Private Repositories

- **Status:** proposed
- **Deciders:** Siddharth Kapoor
- **Date:** 2026-12-13

## Context and Problem Statement

Public repositories built with Premise publish source code and fast unit tests, but teams also want to hide sensitive end-to-end (E2E) tests, integration tests, or holdout evaluation suites in private repositories. Putting private test suites inside a public repository exposes test scenarios, fixtures, and proprietary assertions. Premise needs an architecture that supports private test repositories without leaking private repository metadata, breaking contributor checkouts, or exposing secrets to untrusted fork pull requests.

## Decision Drivers

- Zero metadata leakage: Public repositories must not expose private test repository URLs, commit SHAs, or test case names in Git history or `premise.yaml`.
- Fork pull request safety: Untrusted fork pull requests must run public checks cleanly without needing private credentials or risking secret exfiltration (unauthorized credential theft during CI).
- Contributor ergonomics: Public contributors must be able to clone a public repository and run `pm install`, `pm run test`, and local builds without access to private test repositories.
- Minimal manifest surface: `premise.yaml` must stay small and avoid coupling public projects to private test paths.
- Reuse existing Premise contracts: Private test execution must build on plain Mise task hooks, static workflows, and runtime secret injection from [ADR 0004](../0004-secrets-management/ADR.md).

## Considered Options

### Option 1: Private Git submodule inside the public repository

Add a private test repository as a Git submodule under `e2e/` in the public repository and check it out in CI with a personal access token (PAT) or GitHub App token.

#### Pros

- Pins exact test commits next to application commits in one Git tree.
- Reuses standard `git submodule` workflows for internal developers who have private repository access.

#### Cons

- Leaks the private repository URL and every test commit SHA in `.gitmodules` and public Git history.
- Breaks `submodules: recursive`, `pm ci check-submodules`, and local checkouts for external contributors and untrusted fork pull requests.
- Creates a high risk of secret leakage if checkout tokens reach pull-request jobs that execute untrusted code.

### Option 2: Private wrapper repository and trusted-CI external test execution

Keep public repositories free of private test references. Run private E2E and holdout tests through two complementary patterns backed by plain Mise hooks and [ADR 0004](../0004-secrets-management/ADR.md) runtime secret injection:

1. Private wrapper repository (deployment-owned tests): A private repository pins the public repository (as a public submodule or versioned release artifact) and owns private `e2e/` and holdout suites, running them through its own `e2e` Mise hook after `pm deploy` (matching the `cloudvoyant/difflab-io` pattern).
2. Trusted-CI external suite execution (public-repo-triggered tests): On trusted events only (`push`, `on-merge`, or `on-deploy`, never untrusted fork `pull_request`), a root or app Mise hook uses a scoped read-only token injected by `pm infra auth --ci` (via `fnox` and GCP Secret Manager) to fetch or trigger a private test repository against the built artifact or preview URL.

```mermaid
flowchart LR
  subgraph Public["Public Repository"]
    PubCode["apps/ and libs/<br/>public code + unit tests"]
    ForkPR["Untrusted fork PR<br/>public checks only, zero private secrets"]
    TrustedCI["Trusted CI (push / merge / deploy)<br/>pm infra auth --ci -> fnox / GCP SM"]
    PubCode --> ForkPR
    PubCode --> TrustedCI
  end

  subgraph Private["Private Test or Wrapper Repository"]
    Holdout["Private e2e/ and holdout suites<br/>(invisible to public repo)"]
    Wrapper["Private wrapper repo<br/>pins public repo via submodule or tag"]
    Wrapper --> Holdout
  end

  PubCode -->|"public submodule or release tag"| Wrapper
  TrustedCI -->|"scoped read token or dispatch<br/>via Mise e2e hook"| Holdout
```

#### Pros

- Leaves zero private URLs, commit SHAs, or paths in public `.gitmodules` or public `premise.yaml`.
- Keeps fork pull requests and external contributor checkouts fully working with zero private credentials.
- Reuses Premise's existing plain `e2e` Mise hook and static workflow auth contract without adding new workflow files or private-test syntax to `premise.yaml`.
- Lets teams start with in-repo `e2e/*` projects (thin `CLO-187` support) and move sensitive suites to a private repository later by changing only the Mise hook.

#### Cons

- Requires out-of-band version coordination (release tags, branch names, or commit SHA inputs) between the public repository and the private test repository.
- External contributors cannot see private holdout failure logs directly without maintainer triage or sanitized summary reporting.
- Trusted-CI external suite fetch still requires a follow-up Premise contract if teams want first-class result redaction or cross-repo dispatch helpers.

### Option 3: Encrypted test archive committed inside the public repository

Store obfuscated or age-encrypted test bundles in the public repository and decrypt them in trusted CI using `fnox` or KMS keys.

#### Pros

- Keeps test versions locked to the exact Git commit in one repository.
- Requires no cross-repository authentication tokens in CI.

#### Cons

- Bloats public Git history with binary diffs on every test change and makes code review of test changes painful.
- Exposes file sizes, change frequency, and ciphertext permanently in public Git history.
- Prevents independent access control, issue tracking, and review workflows for private test suites.

## Decision Outcome

Chosen option: Option 2 (Private wrapper repository and trusted-CI external test execution), because it prevents metadata leakage, keeps fork pull requests safe, preserves clean public checkouts, and fits Premise's decoupled Mise hook model without adding manifest cruft.

### Positive Consequences

- `CLO-259` stays minimal: `e2e/*` projects remain optional and decoupled from `premise.yaml` (`app.e2e` stays a plain Mise task hook), and `.gitmodules` automation stays focused on public or same-owner upstream dependencies.
- `pm infra auth --ci` secret injection remains strictly gated to trusted CI jobs (`push`, `on-merge`, `on-deploy`), giving future private test hooks a safe credential boundary.
- Teams can adopt private wrapper repositories immediately (as in `cloudvoyant/difflab-io`) and add trusted-CI private test fetch later without breaking existing manifests.

### Negative Consequences

- Maintainers must coordinate breaking interface changes across public and private repositories (unknown: whether a dedicated `pm` cross-repo dispatch helper will be needed once more than one repository adopts pattern 2).
- Sanitized failure reporting for private holdout tests on public pull requests remains a follow-up design task when trusted-CI external execution is implemented.

## References

- [ADR 0004: Secrets Management](../0004-secrets-management/ADR.md)
- Linear issue [CLO-259](https://linear.app/cloudvoyant/issue/CLO-259) (consolidated Premise migration blockers, thin `e2e/*` + plain `e2e` hook)
- Linear issue [CLO-260](https://linear.app/cloudvoyant/issue/CLO-260) (streamlining `premise.yaml` around Mise hooks)
- [docs/guides/ci.md](../../docs/guides/ci.md)
