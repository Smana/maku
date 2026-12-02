# Self-improving SRE loop: RunLore, Maku and a tidy knowledge base

Status: draft for review, 2026-12-02. Owner: Smana.

## Goal

Prove, on the reference cluster, a loop in which every incident leaves the platform better
prepared for the next one, with no step trusted more than its evidence:

1. RunLore investigates an alert, finds the root cause and proposes a remediation.
2. A Maku agent run turns the proposal into a fix pull request.
3. The verified fix becomes a RunLore knowledge-base (KB) entry in `Smana/runlore-kb`.
4. A Maku upkeep routine, `kb-tidy`, keeps that KB clean on a schedule, under a merge policy that
   starts in `shadow` and earns auto-merge.
5. RunLore's next investigation recalls the entry.

Then publish the loop as the first page of a new **Use cases** section on maku.build, written only
from what the live run recorded.

## Non-goals

- Retirement or revalidation of KB entries. RunLore's own `lore curate` Retirement and
  Revalidation passes own outcome judgement.
- Widening the `runlore` sponsored principal's repositories. RunLore writes KB entries itself as
  `runlore[bot]`, and it files Maku tasks only on `Smana/cloud-native-ref`.
- Changing `kb-entries`. It never decided anything because no verified fix has existed since
  November. The live run exercises that path, and only a failure there reopens it.
- `classAuthority: repository` cutover, Socket Mode, or any change to the existing caps.

## What exists today (evidence)

| Piece | State | Evidence |
|---|---|---|
| RunLore v0.20 investigates alerts and searches the KB (`kb_search`, BM25 + outcome prior, git sync every 5 min) | live | `cloud-native-ref` `observability/base/runlore/helmrelease.yaml`; `runlore/internal/investigate/kbsearch_tool.go` |
| RunLore files Maku `investigate` tasks as the `runlore` principal: `Smana/cloud-native-ref` only, `maxCostUSD 2`, `dailyUSD 10`, `minConfidence 0.75`, `verification: true` | live, 2026-12-01 | `runlore/internal/factory/client.go:247`; `ai-native-ref` `tooling/aws-0/agent-factory/helm-values-sponsored.yaml`; ai-native-ref `results-aws-0-2026-12-01.md` (task `oh7qaleq`) |
| `factory/publish` then a Maku implementer opens the fix PR | **not proven end to end**: `cloud-native-ref#2969` was written by hand | `gh pr view 2969 -R Smana/cloud-native-ref` |
| Verification after merge and a 30 min soak feeds RunLore's outcome ledger | live, 2026-10-29 | `runlore/internal/factory/client.go:309`; ai-native-ref `results-status-record-2026-10-31.md` |
| RunLore writes KB entries on `runlore/kb-*` branches; `kb-entries` policy (`diffShape: added-entry`, `requiredLabel: ready-to-merge`) bound in `shadow` | writes live, policy never decided | ai-native-ref `repository-runlore-kb.yaml`, `mergepolicy-kb-entries.yaml` |
| Upkeep routines (`Routine` CRD, `actions-findings` probe, modes `propose`/`draft`/`pr`, breaker, `system:upkeep` budget) | live on `Smana/ai-native-ref` only | `internal/factory/config/routines.go`; `website/content/docs/use/upkeep-routines.md` |
| Oracle merge classes: probe-named findings, a gate check, and a post-merge detector monitor | live, **`dead-links` only** | `internal/factory/config/classes.go:516`; `internal/factory/reconciler/gate.go:196` (`oracle`); `internal/factory/reconciler/monitor.go` (`oracleSignal`); `api/factory/v1alpha1/task_types.go:280` (`Finding` is link-shaped, `url` must be `https://`) |

KB debt today:
- 11 entries outside `incidents/`;
- `log.md` last written 2026-08-02;
- 26 open RunLore PRs;
- 8 `knowledge-gap` issues;
- 47 refused `conflict` rows in queue issue #165.

## Design

### 1. The probe: `lore kb lint` (RunLore)

A new deterministic subcommand. It makes no model call. It reads a KB checkout and writes Maku's
`actions-findings` v1 contract: `{v:1, items:[{id,file,line?,summary,evidence?,fixHint?}]}`.
`maxFindings` is at most 16, and when there are more findings it emits the first 16 in a stable
order.

| `id` | Finds | `fixHint` |
|---|---|---|
| `misplaced:<path>` | an entry outside `incidents/` | move it under `incidents/`, keeping its fingerprint |
| `link:<path>:<line>` | a broken relative link in an entry, `index.md` or `log.md` | point it at the current path, or remove the link |
| `index:missing:<path>` / `index:stale:<path>` | `index.md` missing an entry, or listing a gone one | add or remove that row |
| `dup:<fingerprint>` | two merged entries sharing a fingerprint (open PRs stay `lore curate`'s job) | merge into the older entry and mark the newer `superseded_by` |
| `schema:<path>:<field>` | frontmatter that `lore validate-kb` rejects | fix the named field |

Ids are stable across runs for the same defect, so `requireConsecutive` and the post-merge monitor
can match them.

`runlore-kb` gains `.github/workflows/kb-lint.yaml`. It runs daily at 06:00 UTC and on manual
dispatch, runs a pinned `lore` release, and uploads `findings.json` as the artifact `findings`. That
is the same artifact and file name `oracleSignal` already reads.

### 2. Maku: oracle classes for `actions-findings` probes

Today an oracle class is `dead-links` only. This slice generalises it, keeping `dead-links`
behaviour byte-for-byte:

- **Config** (`internal/factory/config/classes.go`, `routines.go`, `config.go`): `oracle.probe`
  accepts `actions-findings` as well. It is valid only with `diffShape` unset, `maxFindings ≤ 16`,
  and `oracle.workflow` naming the detector workflow.
- **Task findings** (`api/factory/v1alpha1/task_types.go`): `Finding` gains an optional `id`, and
  `url` becomes optional. CEL keeps `dead-links` findings link-shaped: `url` is required when `id`
  is absent. Run `crd:gen` and update the chart copy.
- **Gate check** (`gate.go` `oracle`): dispatch on `cl.Oracle.Probe`. For `actions-findings`:
  - every changed path, and every rename's source, is a finding's `file` or matches
    `companionFiles` (`oracle_unrequested` otherwise);
  - renames are allowed only for findings whose id starts `misplaced:`;
  - no file is deleted;
  - the task has at least one finding (`oracle_finding_open` otherwise).

  The head check "the findings no longer hold" is not done in the gate: the detector does not run
  on the PR head. It is done after merge by the monitor.
- **Monitor** (`monitor.go` `oracleSignal`): for `actions-findings`, it parses the v1 contract. A
  fresh detector run that still reports a fixed id is a `regression`, which opens the revert as
  today. `OracleRuns` clean runs are `healthy`.
- **Evidence:** with an oracle declared, `MinClean` is already 5 at `evidence: low`. Keep that, so
  promotion needs 5 clean shadow decisions.

### 3. The routine and its merge policy (GitOps, ai-native-ref for aws-0)

`Routine` `kb-tidy`:
- `probe: {kind: actions-findings, requireConsecutive: 2, maxFindings: 16}`;
- `probeWorkflow: kb-lint.yaml`, `probeArtifact: findings`, `probeFile: findings.json`;
- `workflow: quick`;
- `maxCostUSD: 1`, `maxOpenPRs: 1`, `cooldown: 1d`, and the default breaker;
- `protectedPaths: ['^\.github/', '^AGENTS\.md$', '^README\.md$']`;
- `oracleClass: kb-tidy`;
- `defaultPrompt`: fix only the listed findings, one commit per id, never delete an entry (a
  duplicate is marked `superseded_by`), and append one `log.md` line per run.

Binding on the runlore-kb `Repository`: `mode: pr`, `cron: "30 6 * * *"`. It is charged to
`system:upkeep` under the existing `upkeepDailyUSD`.

`MergePolicy` `kb-tidy`:
- `oracle: {probe: actions-findings, maxFindings: 16}`;
- `companionFiles: ['^index\.md$', '^log\.md$']`;
- `maxPatchFiles: 18`, `maxModifiedLines: 120`, `maxPerDay: 1`;
- `holdoutChecks: [validate, leak-scan]`;
- `evidence: low`;
- `monitor: {oracleRuns: 2}` with `factory/revert` within 7 days.

Bound `mode: shadow`. Promotion to `live` is the usual pull request, after 5 clean shadow decisions.

### 4. The loop

```mermaid
flowchart LR
  A[Alert] --> R[RunLore investigates<br/>kb_search + recall]
  R -->|POST /v1/tasks investigate| T[Maku triager<br/>proposal on factory/proposed]
  T -->|maintainer factory/publish| I[Maku implementer<br/>fix PR, cloud-native-ref]
  I -->|merge + 30 min soak| V[RunLore verification]
  V --> K[RunLore KB entry<br/>kb-entries, shadow]
  K --> KB[(runlore-kb)]
  L[kb-lint daily] --> G[kb-tidy routine<br/>kb-tidy policy, shadow]
  G --> KB
  KB -->|git sync, BM25 + outcome prior| R
```

## Slices

**Slice 1: build.** Four pull requests, landing in this order:
1. RunLore `lore kb lint`, with table-driven tests per finding kind on fixture KBs. Release it.
2. Maku generic oracle (§2), TDD. The existing `dead-links` oracle tests stay green, and new cases
   cover each `actions-findings` refusal (`oracle_unrequested` for an unnamed file, a rename from a
   non-`misplaced:` finding, a deletion; `oracle_finding_open` with no finding) plus the monitor's
   regression and healthy cases. `task check`.
3. runlore-kb `kb-lint.yaml`. Its first run records the baseline findings.
4. ai-native-ref GitOps for aws-0: the `Routine`, the binding and the `MergePolicy`, adopting the
   Maku release from PR 2.

**Slice 2: prove live, then publish.**
- **Tidy leg:**
  - two consecutive `kb-lint` runs report the same ids;
  - `kb-tidy` opens one PR;
  - the shadow decision row reads `oracle: ok` (or names its refusal);
  - after merge, the next 2 detector runs no longer report the fixed ids.
- **Remediation leg:** a seeded fault in a scratch namespace on aws-0, whose fix lives in
  `Smana/cloud-native-ref`, following the earlier `runlore-live2-seed` drills.
  1. The alert fires, RunLore investigates, and RunLore files the task.
  2. The proposal appears and a maintainer applies `factory/publish`.
  3. **A Maku implementer run opens the fix PR.** The PR is merged.
  4. RunLore posts its verification, and the KB entry gets `ready-to-merge`.
  5. `kb-entries` records a decision.

  The same fault is then seeded again: RunLore's investigation cites the entry.
- **Evidence:** `results-aws-0-<date>-sre-loop.md` in ai-native-ref, recording issue, PR, task and
  room ids, costs and timings.
- **Page:** maku.build gains a top-level **Use cases** section (`website/content/docs/use-cases/`),
  whose first page is "A self-improving SRE loop", built only from the recorded run. It covers the
  flow, the real PRs, costs, the config to reproduce it, and links to the RunLore, routines and
  merge-policy pages. `status.md` gains a `live` row citing the results runbook.

## Success criteria

- Both legs complete live with every id recorded. The remediation leg's fix PR is authored by the
  agents App, not by hand.
- `kb-tidy` shadow decisions name `oracle` as checked, and the post-merge monitor reports
  `healthy` or `regression` from real detector runs.
- The repeat incident's investigation cites the new KB entry.
- The Use cases page and the status row are live on maku.build.

## Risks and open questions

- **Gate vs monitor split.** The gate proves only scope (files, renames, no deletions). The
  findings' disappearance is proven after merge. Is that enough for `evidence: low` (5 clean
  decisions), or should `kb-tidy` require `evidence: standard` (20)? Proposed: `low`, because the
  monitor can revert.
- **`dup:` merges** edit two entries' frontmatter and bodies. 120 lines may be too tight or too
  loose; tune it from shadow data.
- **Detector cadence.** Daily lint plus `requireConsecutive: 2` means a defect waits at least two
  days. That's acceptable for KB hygiene.
- **Seeded-fault choice** for the remediation leg must produce an alert RunLore reaches confidence
  ≥ 0.75 on. Pick one from the drills that already passed.
- **Cost.** `kb-tidy` is at most $1 per run and 1 run a day. The remediation leg is at most $2 for
  the investigation plus the implementer's workflow ceiling.
