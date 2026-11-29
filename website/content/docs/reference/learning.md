---
title: "Learning reference"
weight: 115
description: "Configuration fields, isolated PostgreSQL roles, CLI subcommands, HTTP APIs, MCP tools, and metrics for maku-learning."
diataxis: reference
---

Reference for the isolated `maku-learning` control plane, its `Factory` and `Repository` fields, database role boundaries, and cross-surface controls. For concepts and day-to-day workflows, see [Developer-journey learning]({{< relref "/docs/use/learning.md" >}}).

## Binary and subcommands

`maku-learning` runs one isolated role per container and fails closed if its PostgreSQL `current_user` does not match the subcommand's login role:

| Subcommand | PostgreSQL role | Authority |
|---|---|---|
| `maku-learning migrate` | `learning_owner` | Runs Atlas schema migrations for the `learning` schema only |
| `maku-learning api` | `learning_api` | Serves `:8083` over reloaded TLS: episode ingestion, sanitized evidence views, snapshot-bound recall, and previous-hash rollbacks (never creates claims, inserts evaluations, or promotes forward) |
| `maku-learning reflect` | `learning_reflect` | Salience-triggered reflection, event-driven consolidation, and retention marking; writes `quarantined` claims only, cannot read holdout tasks or holdout episodes (RLS), and cannot read `learning.evaluations.manifest` (column grant) |
| `maku-learning evaluate` | `learning_evaluate` | Only role allowed to read `learning.holdout_tasks` and insert `learning.evaluations`; executes paired replay and shadow in credential-less `system:learning` sandboxes |
| `maku-learning promote` | `learning_promote` | Atomically activates verified claims and advances `learning.variants` pointers via CAS after checking evaluator authorship, manifest digest, policy hash, corpus hash, artifact hash, and validity epoch |
| `maku-learning retention` | `learning_retention` | CronJob that deletes only expired or tombstoned rows exposed by PostgreSQL row-level security |

## Configuration

### `Factory.spec.learning`

- `enabled`: install-wide switch (default `false` in chart values; `false` forces every repository to `off` with zero learning calls from the factory).
- `budgets.dailyUSD`, `budgets.monthlyUSD`: UTC ceilings (default `0`, keeping provisioned installs capture-only `observe` until positive budget is allocated).
- `models`: logical model aliases (`reflect`, `consolidate`, `semanticJudge`) routed by evidence `dataClass`.
- `experimentPolicies`: named human-owned frozen policies (`kind`, `primaryEndpoint`, `minPracticalEffect`, `confidence`, `sequentialMethod`, `checkpoints`, non-inferiority margins, `maxContainmentFailures: 0`, `offlineSampleCap`, `maxCanaryPercent`, `maxLiveTasks`, `postMergeWindowHours`, `rollbackThreshold`, `holdoutCorpusUseBudget`, `requiredAdversarialSuites`, `adaptablePaths`, `validityEpochTriggers`). Every policy is hashed canonically (`PolicyHash`) before any evaluation reads outcomes.
- `breaker`: `maxRejectedStreak`, `maxRollbackRate`, `maxDisputeRate`.
- `federation`: `enabled`, `requireOrgAdminConfirmation` (cannot be `false`), `minUnrelatedRepositories` (minimum `2`).

### `Repository.spec.learning`

- `mode`: `off`, `observe` (default when omitted), `assist`, or `evolve`. YAML 1.1 unquoted `mode: off` (`false`) decodes cleanly as `"off"`.
- `dailyUSD`, `monthlyUSD`: optional tighter repository ceilings (cannot exceed `Factory` ceilings).
- `adaptations`: allowed kinds (`assist` accepts `lesson-retrieval` only).
- `experimentPolicies`: maps each enabled adaptation kind to a named `Factory` policy.
- `canary`: standing consent (`maxPercent`, `maxTasks`, `roles`, `allowHarnessCode`).

## Human API, CLI, and MCP parity

| Surface | Endpoints / commands | Notes |
|---|---|---|
| Broker HTTP API | `GET /api/learning`, `GET /api/learning/lessons/{id}`, `GET /api/rooms/{id}/learning`, `POST /api/learning/actions`, `GET/PUT/DELETE /api/learning/personal*` | Closed action enum (`not_relevant_here`, `stop_lesson`, `rollback_adaptation`, `undo_dispute`, `pause_learning`, `resume_learning`, `set_mode`, `federation_publish`); no raw claim text editing; personal routes strictly owner-only |
| Web UI | `/learning` and quiet inline room provenance drawer | Five views (**Lesson**, **Evidence**, **Evaluation**, **Diff**, **History**), stratified net value vs spend panel, opt-in personal preferences panel; untrusted strings rendered via `textContent` only |
| CLI | `maku learning list`, `explain`, `search`, `dispute`, `rollback` | Supports `--json` for bounded machine-readable output; `--yes` required for rollback |
| Human MCP (`/mcp`) | `learning_list`, `learning_explain`, `learning_dispute`, `learning_rollback` | Reuses broker authorization and confirmation gates |
| Run MCP (`:8090`) | `learning_search`, `learning_get`, `learning_resolve` (`HarnessOnly`) | Strictly read-only, snapshot-bound (`contentSHA` verified); no `learning_write` tool exists |

## Bounded adaptations, code proof, and federation

- **Immutable bundles (`internal/learning/adapt`):** Content-addressed Git bundles on isolated `learning/candidates/*` branches verified against `learning.adaptations` metadata by exact commit/content SHA; production loaders never read mutable branches and refuse malformed candidates before moving any pointer.
- **Red-before-green code proof & digest pinning:** `harness-code` requires `canary.allowHarnessCode: true`, static test-weakening/fixture guards, sandboxed red-on-base and green-on-candidate reproducer proof, full test-ID retention, isolated candidate image registry with frozen base Dockerfile/lockfile SHAs, and exact `@sha256:` image pinning on `AgentRun` pods.
- **Drift epochs & interaction bundles:** Scoped drift across `model_family`, `harness_release`, `toolchain`, or `steering` suspends only dependent artifacts for targeted post-drift shadow proof against current stable; interacting candidates share one bundle, evaluation, and atomic rollback.
- **Two-repository federation (`internal/learning/federation`):** Enforces >= 2 unrelated repositories (non-fork), distinct human principals, deterministic source leak scanning, most-restrictive `dataClass` propagation, mandatory org-admin confirmation of the exact published text per claim, quarantined reception requiring local proof, local correctness precedence, and non-destructive revocation propagation.

## Metrics

Every `maku-learning` role serves Prometheus metrics on `:9090` under the `maku_learning_*` prefix. See [Learning metrics]({{< relref "/docs/reference/metrics.md#learning-metrics" >}}).
