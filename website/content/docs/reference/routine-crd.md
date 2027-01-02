---
title: "The Routine CRD"
weight: 54
description: "routines.maku.ogenki.io/v1alpha1: a reusable upkeep routine a Repository binds by name, with its cron or event triggers, probe, caps and yield breaker."
diataxis: reference
---

`routines.maku.ogenki.io/v1alpha1`, namespaced in the factory's namespace. A `Routine` says what
a piece of recurring upkeep does; a `Repository` turns it on by binding it under
`spec.routines[]`, where it picks the mode, the schedule and the triggers. An unbound `Routine`
never runs. Source: `api/factory/v1alpha1/routine_types.go`, `internal/factory/config/routines.go`.
How to use routines day to day: [Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}).

![Routine Crd. Routine, (what to do, caps); Repository.spec.routines&#91;&#93;, (mode, cron, on:); Task, source.kind: routine; maku routine run, /routines › Run now; pull request, proposal or draft; yield breaker; Routine, (what to do, caps) to Repository.spec.routines&#91;&#93;, (mode, cron, on:): bound by name; Repository.spec.routines&#91;&#93;, (mode, cron, on:) to Task, source.kind: routine: cron tick; and 5 more](/images/diagrams/docs-reference-routine-crd-routine-crd.svg)

## A Routine and its binding

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Routine
metadata: {name: flaky-tests, namespace: agent-system}
spec:
  description: Stabilize flaky tests reported repeatedly by CI findings.
  workflow: standard
  dataClass: public
  defaultPrompt: Stabilize the flaky tests listed below …
  probe: {kind: actions-findings, requireConsecutive: 2, maxFindings: 4}
  requires: [probeWorkflow]
  maxOpenPRs: 1
  maxCostUSD: 2
  cooldown: 24h
---
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: acme-api, namespace: agent-system}
spec:
  name: acme/api
  routines:
    - name: flaky-tests
      mode: propose
      cron: "0 5 * * 1-5"
      probeWorkflow: ci.yaml
      on:
        - defaultBranchRed: {checks: [test], consecutive: 2}
```

## `spec`

| Field | Meaning | Default |
|---|---|---|
| `description` | One line shown on `/routines` and `maku routine status`, at most 280 characters | Empty |
| `workflow` | The workflow each task runs (`quick`, `standard`, `careful` or one you defined) | The repository's default |
| `dataClass` | `public` or `internal`; a binding may only narrow it to `internal` | `public` |
| `defaultPrompt` | The task text, required, at most `caps.maxTextBytes` (14 KiB). A repository may replace it with its own file under `.github/maku/upkeep/` while the binding keeps `repoPrompt: true` | Required |
| `probe` | `{kind, requireConsecutive, maxFindings}`: what runs before a task is filed. `kind` is `none`, `actions-findings` (a workflow's findings artifact), `dead-links` (the link-check oracle), `renovate-red` (open Renovate PRs with failing checks) or `issues` (the oldest open issue a given author filed under a title prefix). `requireConsecutive` (1–5) is how many newest runs must report a finding; `maxFindings` (1–16) batches findings into one task, and must be `1` for `issues` | `none`, 1, 1 |
| `requires[]` | Parameters the binding must fill and the `Routine` leaves unset: `probeWorkflow`, `probeArtifact`, `probeFile`, `probeAuthor`, `oracleClass` | None |
| `probeWorkflow`, `probeArtifact`, `probeFile` | The `actions-findings` probe's workflow file, artifact name and JSON file in it | Artifact `findings`, file `findings.json` |
| `probeAuthor`, `probeTitlePrefix` | The `issues` probe works the oldest open issue this login opened whose title starts with the prefix (at most 128 characters); the rest of the title names the resource | None |
| `oracleClass` | The merge-policy class whose oracle the `dead-links` probe reads | None |
| `maxOpenPRs` | Open pull requests the routine may hold at once, 1–5 | 1 |
| `maxCostUSD` | Each task's dollar ceiling | `2.00` |
| `cooldown` | Minimum time between two tasks of the routine | None |
| `breaker` | The yield breaker: `window` (1–100), `minSamples` (1–100), `minMergeRate` (0–1), `maxConsecutiveClosed` (1–50), `maxConsecutiveFailures` (1–50) | 10, 5, 0.25, 3, 3 |
| `protectedPaths[]` | Up to 64 RE2 patterns a routine's pull request may not touch | None |
| `egress[]` | Extra egress for the run: up to 4 of `pypi`, `npm`, `golang`, `crates` | None |

## A binding: `Repository.spec.routines[]`

A binding fills parameters and tightens bounds. It never widens what the `Routine` says: a looser
value is refused with `OverRoutine`, a binding to a missing `Routine` with `MissingRef`, and a name
bound twice (in the `Repository` and in the UI's ConfigMap) with `DefinedTwice`.

| Field | Meaning |
|---|---|
| `name` | The `Routine` to bind, 1–40 characters |
| `mode` | `pr` (opens a pull request), `propose` (posts a proposal issue for a maintainer to accept), `draft` (opens a draft pull request) or `disabled` |
| `cron` | A 5-field UTC schedule. Optional when `on` is set |
| `on[]` | Up to 4 event triggers, each with exactly one kind (below) |
| `paused` | Declarative pause; `maku routine pause` adds an operational one |
| `repoPrompt` | Read the repository's own prompt file when it exists (default `true`) |
| `skill` | A run skill (`.agents/skills/<skill>/SKILL.md`) the routine's runs load |
| `workflow`, `dataClass`, `maxOpenPRs`, `maxCostUSD`, `cooldown`, `maxFindings`, `breaker`, `egress[]`, `protectedPaths[]` | Narrower values than the `Routine`'s |
| `probeWorkflow`, `probeArtifact`, `probeFile`, `probeAuthor`, `oracleClass` | The parameters the `Routine` `requires` |

### Event triggers {#event-triggers}

| Trigger | Fires when | Fields |
|---|---|---|
| `defaultBranchRed` | The named checks fail on that many distinct default-branch heads in a row | `checks[]` (up to 32; default the repository's `merge.verifyChecks`), `consecutive` (1–3, default 1) |
| `runlore` | A [RunLore]({{< relref "/docs/concepts/runlore.md" >}}) finding for the repository, through either intake, has an alert name matching one of the patterns | `alerts[]` (1–8 RE2 patterns, required), `minConfidence` (0–1; default the intake's own bar: the internal principal's `minConfidence` on `POST /v1/tasks`, `runlore.minConfidence` on `/intake/runlore`) |

The task records what fired it in `spec.routine.trigger`: `cron`, `manual`, `default_branch_red` or
`runlore`. Event-fired tasks keep the routine's caps, cooldown and breaker, and charge the same
`system:upkeep` day (`budgets.upkeepDailyUSD`) as cron ticks.

## `status`

| Field | Meaning |
|---|---|
| `conditions[]` | `Accepted`: the definition is valid |
| `consumerCount`, `activeCount`, `pausedCount` | Repositories binding it, running it, and paused (by hand or by the breaker). `kubectl get routines` prints them |
| `consumers[]` | Per repository: `repository`, `mode`, `servedGeneration`, `accepted`, `reason`, `paused` |

Each binding's own state, on `Repository.status.routines[]`: `accepted`, `reason`, `message`,
`promptSHA`, `breakerState` (`ok`, `half_open`, `paused`), `breakerReason`, `lastRunAt`,
`lastOutcome`, `openCount` and the rolling `rollingMerged`, `rollingClosed`, `rollingNoOp`.

## The starter catalog

The umbrella chart ships eleven `Routine`s labelled `maku.ogenki.io/catalog: "true"`
(`routines.catalog.enabled`; leave one out with `routines.catalog.exclude`). They do nothing until
a repository binds them.

| Routine | Does |
|---|---|
| `dead-links` | Fixes dead links reported by the link-check oracle |
| `renovate-red` | Fixes failing CI on open Renovate pull requests |
| `doc-drift` | Keeps documentation aligned with recent code and configuration changes |
| `dead-code` | Removes statically unreachable code that CI findings confirm |
| `flaky-tests` | Stabilizes tests CI reports as flaky more than once |
| `dup-unifier` | Consolidates small, high-confidence duplicated helpers |
| `kb-gaps` | Drafts one knowledge-base entry for the oldest open knowledge-gap issue RunLore filed |
| `ci-optimize` | Proposes safe CI speedups for slow workflows or jobs flagged by CI findings (bind in `mode: propose`: runs a read-only triager, as agents never hold `workflows: write`) |
| `tests-coverage-gaps` | Adds focused unit or regression tests for uncovered functions reported by CI findings |
| `codegen-drift` | Regenerates drifted generated files reported by CI findings |
| `vuln-triage` | Remediates a single call-graph-reachable vulnerability reported by CI findings |

Turnkey `actions-findings` reference probe workflows live in [`examples/probes/`](https://github.com/Smana/maku/tree/main/examples/probes) (`deadcode-go.yaml`, `flaky-tests-junit.yaml`, `coverage-gaps.yaml`, `ci-audit.yaml`, `codegen-drift.yaml`, `vuln-triage.yaml`).

## Editing from the web UI

With the factory's `routines.uiWrite: true`, a maintainer with write access saves bindings from
`/routines` into the ConfigMap `agent-factory-routine-bindings`; `maku config export --routines`
turns them back into `Repository` YAML. Operational pauses, skip diagnostics and breaker state
live in `agent-factory-routine-state`. See [the config file]({{< relref "/docs/reference/config.md#the-routine-crd" >}}).

A JSON Schema for editors: [`/schemas/v1alpha1/routine.schema.json`](/schemas/v1alpha1/routine.schema.json).
