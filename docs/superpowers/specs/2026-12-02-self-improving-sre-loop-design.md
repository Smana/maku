# Self-improving SRE loop: RunLore, Maku and a tidy knowledge base

Status: draft for review, revision 2, 2026-12-02. Owner: Smana. Revision 2 applies a fresh review
of revision 1: it drops the `misplaced:` and `dup:` checks, keeps `kb-tidy` out of `index.md` and
`log.md`, makes the gate line-scoped, and wires routine findings into `Task.spec.findings`.

## Goal

Prove, on the reference cluster, a loop in which every incident leaves the platform better
prepared for the next one, and in which no step is trusted more than its evidence:

1. RunLore investigates an alert, finds the root cause and proposes a remediation.
2. A Maku agent run turns the proposal into a fix pull request.
3. The verified fix becomes a RunLore knowledge-base (KB) entry in `Smana/runlore-kb`, through the
   existing `kb-entries` policy.
4. A Maku upkeep routine, `kb-tidy`, repairs broken links and invalid frontmatter in KB entries.
   It works under a merge policy that starts in `shadow` and earns auto-merge.
5. RunLore's next investigation of the same fault recalls the entry.

Then publish the loop as the first page of a new **Use cases** section on maku.build, written only
from what the live run recorded.

## Non-goals

- **Moving entries.** runlore-kb's README allows entries anywhere ("the repo root is fine"), and
  RunLore keys an entry's outcome prior, Retirement and Revalidation by its path
  (`runlore/internal/catalog/recall.go:736`, `retirement.go:110`, `revalidation.go:157`). A move
  would reset that history.
- **Deduplicating, retiring or revalidating entries.** RunLore's `lore curate` passes own outcome
  judgement. RunLore parses no `superseded_by` field, and main has zero duplicate fingerprints today.
- **Editing `index.md` or `log.md`.** All 26 open RunLore PRs touch both files. A daily tidy edit
  would make each one conflict, and `curate refresh` then strips `ready-to-merge`
  (`runlore/internal/curate/refresh.go:203`), which would starve `kb-entries`.
- Widening the `runlore` principal's repositories. RunLore writes KB entries itself as
  `runlore[bot]`.
- Changing `kb-entries`, or merging it with `kb-tidy`. `kb-entries` decides *adopted* PRs that
  *add* an entry (`diffShape: added-entry`, `requiredLabel: ready-to-merge`). `kb-tidy` decides
  *agent* PRs that *edit* entries in place. Those are two different safety arguments, and the
  use-case page shows them side by side.
- `classAuthority: repository` cutover, Socket Mode, or changes to existing caps except
  `upkeepDailyUSD` (§3).

## What exists today (evidence)

| Piece | State | Evidence |
|---|---|---|
| RunLore v0.20 investigates alerts and searches the KB (`kb_search`, BM25 + outcome prior, git sync every 5 min) | live | cloud-native-ref `observability/base/runlore/helmrelease.yaml`; `runlore/internal/investigate/kbsearch_tool.go` |
| RunLore files Maku `investigate` tasks as `runlore`: `Smana/cloud-native-ref` only, `maxCostUSD 2`, `dailyUSD 10`, `minConfidence 0.75`, `verification: true` | live, 2026-12-01 | `runlore/internal/factory/client.go:247`; ai-native-ref `tooling/aws-0/agent-factory/helm-values-sponsored.yaml`; ai-native-ref `results-aws-0-2026-12-01.md` (task `oh7qaleq`) |
| `factory/publish`, then a Maku implementer opens the fix PR | **not proven end to end**: `cloud-native-ref#2969` was written by hand | `gh pr view 2969 -R Smana/cloud-native-ref` |
| Verification after merge and a 30 min soak feeds RunLore's outcome ledger | live, 2026-10-29 | `runlore/internal/factory/client.go:309`; ai-native-ref `results-status-record-2026-10-31.md` |
| RunLore writes KB entries on `runlore/kb-*`; `kb-entries` bound `shadow` | writes live, policy has not decided anything yet | ai-native-ref `repository-runlore-kb.yaml`, `mergepolicy-kb-entries.yaml` |
| Routine `actions-findings` probe: agreed findings rendered into the task **text** only (`spec.routine.findingIDs`); no `spec.findings`, no `predictedClass` (triage falls back to `oracleClass`) | live, `ai-native-ref` routines | `internal/factory/intake/routines.go:687-751`; `internal/factory/triage/classify.go:258` |
| Oracle merge classes (gate check, post-merge detector monitor) | live, **`dead-links` only** | `internal/factory/config/classes.go:489,513-531`; `routines.go:596-609`; `gate.go:196`; `monitor.go:366-380`; `api/factory/v1alpha1/task_types.go:280` |
| Post-merge `regression` verdict | labels and narrates; **reverts only PRs the merger App merged, never in shadow** | `internal/factory/reconciler/monitor.go:202-221`; `merge.go:1451-1466` |
| `upkeepDailyUSD` | `2.00`, shared by `dead-links` ($1/day) and `doc-drift` ($1 Mondays) | ai-native-ref `factory.yaml:141` |

KB state on main:
- 12 entries outside `incidents/`. This is allowed.
- `log.md` was last written 2026-11-08.
- 26 open RunLore PRs and 8 `knowledge-gap` issues (title prefix).
- 0 duplicate fingerprints.

## Design

### 1. The probe: `lore kb lint` (RunLore)

This is a new deterministic subcommand; it makes no model call. It reads a KB checkout and writes
Maku's `actions-findings` v1 contract (`{v:1, items:[{id,file,line?,summary,evidence?,fixHint?}]}`),
at most 16 items in a stable order. It **exits 0 when it finds problems**, because Maku counts only
detector runs with `conclusion: success` (`upkeep/findings.go:113`, `monitor.go:366`). It exits
non-zero only when it cannot run.

| `id` | Finds | `line` | `fixHint` |
|---|---|---|---|
| `link:<path>:<sha8(target)>` | a broken relative link in an entry (target missing on main) | the link's line | point it at the target's current path, or remove the link and keep its text |
| `schema:<path>:<field>` | an entry frontmatter field that `lore validate-kb` rejects (frontmatter only, never body sections) | the field's line | the accepted values or format for that field |

Ids are keyed by the link target, not the line number, so they stay stable when lines shift. An
unrelated broken link cannot take over a fixed id. `index.md` and `log.md` are not linted.

runlore-kb gains `.github/workflows/kb-lint.yaml`. It runs daily at 06:00 UTC and on dispatch,
with `lore` pinned to the version `validate-kb.yml` pins (v0.20.0 today), so `schema:` agrees
with the `validate` check. It uploads `findings.json` as an artifact.

### 2. Maku: oracle classes for `actions-findings` probes

Generalise the oracle from `dead-links` to also accept `actions-findings`, keeping `dead-links`
behaviour unchanged byte for byte. Every place that assumes `dead-links` changes:

- **Intake** (`intake/routines.go`): for a routine whose `oracleClass` names an `actions-findings`
  oracle class, also write each agreed finding into `spec.findings` as `{id, file, line}`, and set
  `predictedClass` to the oracle class. The text rendering stays as it is.
- **Task CRD** (`api/factory/v1alpha1/task_types.go`): `Finding` gains optional `id` and `line`,
  and `url` becomes optional. CEL: a finding has `url` (dead-links) or `id` (actions-findings).
  Run `crd:gen` and update the chart copy.
- **Config validation:**
  - `classes.go:489,513-531`: an `actions-findings` oracle requires `modifyOnly: true` and
    `allowedFiles`. It must not declare `diffShape`. `companionFiles` stays `added-entry`-only.
  - `routines.go:596-609` and `resources/routines.go:257`: `oracleClass` is accepted for
    `actions-findings` routines. The bound class must declare `oracle.probe: actions-findings`.
  - The binding's `oracleWorkflow` must equal the routine's `probeWorkflow`.
- **Gate** (`gate.go` `oracle`): dispatch on `cl.Oracle.Probe`. For `actions-findings`:
  - the task has at least one finding (`oracle_finding_open` otherwise);
  - every changed file is some finding's `file` (`oracle_unrequested` otherwise); no add, delete
    or rename (`modifyOnly`);
  - **line scope.** In each file, every changed hunk sits within ±2 lines of a finding's `line`.
    For a `schema:` finding, the frontmatter changes only the named key; every other key is
    byte-equal. Body lines outside a `link:` finding's ±2 are byte-equal. Anything else is
    `oracle_unrequested`.
- **Monitor** (`monitor.go`): read the artifact and file names from the class's binding (today
  they are hard-coded `"findings"`/`"findings.json"` at `monitor.go:369`). Parse the v1 contract
  for `actions-findings`. A fresh successful detector run that reports a fixed id is a
  `regression`. Per `monitor.go:202-221`, that labels the PR, narrates, and files a follow-up; it
  does **not** revert a human merge.
- **Web UI:** `routine-editor.ts:587` shows `oracleClass` for `actions-findings` too, and
  `policy-guide.ts:20` gains an `actions-findings` oracle preset.
- **Evidence:** `evidence: low` (5 clean shadow decisions), justified by the gate alone, as with
  `dead-links`. Each decision proves the diff touched only the named lines or key. The monitor
  adds a post-merge signal; it is not a safety net.

### 3. The routine and its merge policy (GitOps, ai-native-ref for aws-0)

`Routine` `kb-tidy`:
- `probe: {kind: actions-findings, requireConsecutive: 2, maxFindings: 16}`.
- `probeWorkflow: kb-lint.yaml`, with `probeArtifact` and `probeFile` matching the workflow.
- `oracleClass: kb-tidy`.
- `workflow: quick`, `maxCostUSD: 1`, `maxOpenPRs: 1`, `cooldown: 1d`, the default breaker.
- `protectedPaths`: `.github/`, `AGENTS.md`, `README.md`, `index.md`, `log.md`.
- `defaultPrompt`: fix only the listed findings, change nothing else in the file, and never move,
  rename or delete a file.

Binding on runlore-kb's `Repository`:
- `mode: pr`;
- `cron: "30 6 * * *"`;
- `oracleWorkflow: kb-lint.yaml`.

It is charged to `system:upkeep`. `upkeepDailyUSD` goes from `2.00` to `3.00`, so `kb-tidy`,
`dead-links` and Monday's `doc-drift` fit.

`MergePolicy` `kb-tidy`:
- `oracle: {probe: actions-findings, maxFindings: 16}`;
- `allowedFiles: ['^.+\.md$']`, `modifyOnly: true`;
- `protectedFiles`: `^index\.md$`, `^log\.md$`, `^README\.md$`, `^AGENTS\.md$`, `^\.github/`;
- `maxPatchFiles: 16`, `maxModifiedLines: 60`, `maxPerDay: 1`;
- `holdoutChecks: [validate, leak-scan]`;
- `evidence: low`;
- `monitor: {oracleRuns: 2}`.

It is bound `mode: shadow`. Promotion to `live` is the usual PR after 5 clean shadow decisions.

### 4. The loop

```mermaid
flowchart LR
  A[Alert] --> R[RunLore investigates<br/>kb_search + instant recall]
  R -->|POST /v1/tasks investigate| T[Maku triager<br/>proposal on factory/proposed]
  T -->|maintainer factory/publish| I[Maku implementer<br/>fix PR, cloud-native-ref]
  I -->|maintainer merges, 30 min soak| V[RunLore verification]
  V --> K[RunLore KB entry PR<br/>kb-entries, shadow]
  K -->|maintainer merges| KB[(runlore-kb)]
  L[kb-lint daily] --> G[kb-tidy PR<br/>kb-tidy, shadow]
  G -->|maintainer merges| KB
  KB -->|git sync, BM25 + outcome prior| R
```

## Slices

**Slice 1: build.** Four PRs, in order:
1. **RunLore:** `lore kb lint`. Table-driven tests per finding kind on fixture KBs, covering id
   stability when lines shift, exit 0 with findings, frontmatter-only `schema:`, and the 16-item
   cap. Cut a release.
2. **Maku:** the generic oracle (§2), test first. Existing `dead-links` oracle, routine and
   monitor tests stay green. New cases cover:
   - intake writes `spec.findings` and `predictedClass`;
   - config refusals (`diffShape` with `actions-findings`, a missing `modifyOnly`, a mismatched
     `oracleWorkflow`);
   - gate refusals (an unnamed file, a hunk outside ±2 lines, another frontmatter key changed, an
     add, delete or rename, no findings);
   - the monitor's regression and healthy verdicts from a configured artifact name;
   - the UI `oracleClass` visibility.

   `task check`. Ship it in a Maku release.
3. **runlore-kb:** `kb-lint.yaml`. Its first two runs record the baseline findings.
4. **ai-native-ref** GitOps for aws-0: the `Routine`, the binding, the `MergePolicy`,
   `upkeepDailyUSD: 3.00`, and the Maku release from PR 2.

**Slice 2: prove live, then publish.**
- **Tidy leg.** Two consecutive `kb-lint` runs report the same ids. `kb-tidy` opens one PR. Its
  shadow decision's `oracle` row reads `ok` (a pass) or names a refusal code. Either way the
  record is evidence, and the leg **fails** if the row is empty or `n/a`. The maintainer merges the
  PR by hand (shadow). The next 2 detector runs no longer report the fixed ids, and the monitor
  records `healthy`.

  If the baseline has fewer than 5 findings, the leg records what it has. Promotion is a later
  step: the 5 clean decisions accrue over the following weeks.
- **Remediation leg.** A seeded fault in a scratch namespace on aws-0, whose fix lives in
  `Smana/cloud-native-ref`. Reuse a fault from the `runlore-live2-seed` drills that already
  passed at confidence ≥ 0.75.
  1. The alert fires, RunLore investigates, and RunLore files the task.
  2. The proposal appears, and a maintainer applies `factory/publish`.
  3. **A Maku implementer run opens the fix PR**, authored by the agents App.
  4. The maintainer merges the PR. RunLore posts its verification.
  5. The KB entry PR gets `ready-to-merge`, `kb-entries` records a shadow decision, and the
     maintainer merges the entry PR.
  6. The same fault is seeded again. RunLore's investigation output carries the entry in
     `Prior.EntryPath` (instant recall). That is what "cites" means here.
- **Evidence:** `results-aws-0-<date>-sre-loop.md` in ai-native-ref, recording issue, PR, task and
  room ids, decision rows, costs and timings.
- **Page:** a top-level **Use cases** section on maku.build (`website/content/docs/use-cases/`).
  Its first page, "A self-improving SRE loop", is built only from the recorded run: the flow, the
  real PRs, the costs, the config to reproduce it, `kb-entries` and `kb-tidy` side by side, and
  links to the RunLore, routines and merge-policy pages. `status.md` gains a `live` row citing the
  results runbook.

## Success criteria

- The tidy leg: a `kb-tidy` shadow decision with a non-empty `oracle` row, a maintainer merge,
  and a monitor verdict from two real detector runs.
- The remediation leg: a fix PR authored by the agents App, merged, then verified. A `kb-entries`
  decision. The repeat investigation's `Prior.EntryPath` names the new entry.
- The Use cases page and the status row are live on maku.build.

## Risks and open questions

- **±2-line scope** may refuse a legitimate link fix that wraps a paragraph. Shadow data shows
  whether the window needs to widen.
- **Few findings.** After the first PR the KB may stay clean for weeks. That's the goal, but
  promotion to `live` will then take as long.
- **Detector cadence.** Daily lint with `requireConsecutive: 2` means at least two days per fix.
  That's acceptable for KB hygiene.
- **Remediation-leg merges are all human.** This leg proves the loop, not autonomy; autonomy is
  what `kb-tidy` earns over time.
- **Cost:** `kb-tidy` is at most $1 a run and one run a day. The remediation leg is at most $2 to
  investigate plus the implementer's workflow ceiling.
