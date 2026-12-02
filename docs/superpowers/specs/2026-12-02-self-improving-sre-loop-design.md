# Self-improving SRE loop: RunLore knowledge gaps, written down by Maku

Status: draft for review, revision 3, 2026-12-02. Owner: Smana.

Revision 3 replaces the `kb-tidy` design. Revision 2's second review found that runlore-kb has
nothing for a tidy routine to fix: 0 broken relative links, and `validate` already rejects bad
frontmatter on every PR and push. It also found that a line-scoped gate cannot justify
auto-merging drafted prose. The KB's real debt is RunLore's own `knowledge-gap` issues. This
revision designs around those.

## Goal

Prove, on the reference cluster, a loop in which RunLore's blind spots become knowledge:

1. RunLore fails to resolve a recurring incident pattern and files a `knowledge-gap` issue. It
   does this today, on its own.
2. Maku turns the gap into an agent run that researches the resource and drafts one KB entry as a
   pull request on `Smana/runlore-kb`.
3. A maintainer reviews and merges it. That human review is mandatory, and the design says so.
4. The next investigation on that resource finds the entry and resolves the incident, and no new
   gap is filed.

The second leg proves the remediation path: alert, RunLore, a Maku fix PR, verification, and a
`kb-entries` entry.

Then publish both legs as the first page of a new **Use cases** section on maku.build, written only
from what the live runs recorded.

## Constraint: RunLore stays standalone

RunLore must remain fully usable without Maku or any automated remediation:

- No RunLore change is required or assumed. Maku only **consumes** what RunLore already publishes
  on GitHub: its `knowledge-gap` issues and its KB format.
- A team without Maku works its gap issues by hand, exactly as today.
- Nothing in RunLore's config, release or behaviour depends on the factory being present.

## Non-goals

- Changing RunLore's code, its gap-filing rules, or its KB format.
- Automated KB tidying: moving, deduping, retiring or revalidating entries, or editing `index.md`
  or `log.md`. There is no debt there today, and RunLore's `lore curate` owns lifecycle.
- Auto-merging drafted knowledge in v1. The new class starts in `shadow` and needs
  `evidence: standard`, so promotion is possible later, not assumed.
- The `dead-links` oracle generalisation from revisions 1 and 2. It is no longer needed.
- Widening the `runlore` principal, cutting over `classAuthority: repository`, switching to Socket
  Mode, or changing existing caps.

## What exists today (evidence)

| Piece | State | Evidence |
|---|---|---|
| RunLore files a `knowledge-gap` issue after `recurrence_threshold` unresolved occurrences of a pattern | live: 8 open on runlore-kb, all by `app/runlore`, labels `runlore`, `triggered`, title `knowledge-gap: <namespace>/<name>` | `runlore/internal/config/config_catalog.go:245`; `runlore/internal/curate/forge.go`, `guard.go:133`; runlore-kb issues #172–#203 |
| Gap issue body | 7 of 8 read "RunLore could not resolve incidents on `<resource>` across N occurrences — needs seeded knowledge or a RunLore fix". #194 instead asks a human to reconsider a closed-unmerged entry, so it is out of scope. **No fingerprint** in the body. | `gh issue view 203 -R Smana/runlore-kb` and others |
| KB entry format | frontmatter `type` (Incident, Playbook, …), `title`, `description`, `resource`, `tags`, optional `fingerprint`; sections such as `## Symptom`, `## Cause`, `## Resolution`. Entries may live anywhere: root or `incidents/`. | runlore-kb `README.md`; `application-airflow-degraded.md` |
| RunLore reads the KB | `kb_search` (BM25 + outcome prior) during an investigation; **instant recall** only by incident fingerprint (`prior.FindFingerprint`) | `runlore/internal/investigate/kbsearch_tool.go`; `runlore/internal/app/investigate.go:909-913` |
| runlore-kb is onboarded on aws-0 | `triggerLabel: factory/ready`, `workflow.default: standard`, maintainers `[Smana]`, no `checks` | `kubectl --context aws-0 get repositories.maku.ogenki.io runlore-kb` |
| `kb-entries` class | `diffShape: added-entry`, `author.adopt` (RunLore), `requiredLabel: ready-to-merge`, `shadow` | ai-native-ref `mergepolicy-kb-entries.yaml`, `repository-runlore-kb.yaml` |
| `kb_search` for Maku runs | broker `roomTools.knowledge`, **`roles: [triager]` only** | ai-native-ref `infrastructure/base/room-broker/config.yaml:23-30` |
| Routine probe kinds | `none`, `actions-findings`, `dead-links`, `renovate-red`; **no issue-based probe** | `internal/factory/config/routines.go:44-49` |
| RunLore → Maku remediation handoff (`investigate` task, `factory/publish`) | live 2026-12-01, but the fix PR was **written by hand** (`cloud-native-ref#2969`) | ai-native-ref `results-aws-0-2026-12-01.md` (task `oh7qaleq`) |

## Design

### 1. Signal to task

- **v1, zero code (the demo path):** a maintainer labels a gap issue `factory/ready`. The
  existing issue intake files a task on runlore-kb, the repository the issue lives in.
- **v2, the routine (`kb-gaps`):** a new Maku probe kind, `issues`. The routine's spec gives
  `author` (e.g. `app/runlore`), `titlePrefix` (e.g. `knowledge-gap: `) and optional labels. Per
  run, the probe:
  - lists open issues in the bound repository that match;
  - skips any issue that already has a task, open or ended within `cooldown`;
  - skips any issue carrying an exclusion label (default `factory/skip`);
  - files at most `maxFindings` tasks, oldest first.

  Each task's text is the issue's title and body, sanitised like any issue intake, with a link
  back. Spend goes to `system:upkeep`, with the routine's `maxCostUSD`, `maxOpenPRs` and breaker.
  No merge-gate code changes.

  Binding on the runlore-kb `Repository`: `mode: pr`, weekly cron, `maxFindings: 2`,
  `maxOpenPRs: 2`.

### 2. The run

`workflow: standard`, an implementer then a reviewer. The prompt (`defaultPrompt`, plus an optional
repo prompt `.github/agent-factory/upkeep/kb-gaps.md`) asks for exactly **one new entry file**:

- **Type and place:** `type: Playbook`, at the repository root, named after the resource. This
  matches the existing root-level playbooks.
- **Frontmatter:** `resource: <namespace>/<name>`, taken from the issue title, and `tags`
  including `runlore` and `playbook`. No `fingerprint`: the gap issue carries none, and inventing
  one would mislead instant recall.
- **Sections:** `## Symptom`, `## Cause` (likely causes, each sourced), `## Resolution`
  (diagnostic and fix steps), and `## Sources`.
- **Research only from public sources:** the resource's manifests in `Smana/cloud-native-ref`,
  the upstream project's docs, and existing KB entries via `kb_search`. No cluster access.
- **Never edit `index.md`, `log.md`, or any existing entry.** The PR body says `Fixes #<gap>`.

`kb_search` and `kb_get` are opened to the implementer and reviewer **for runs on
`Smana/runlore-kb` only**. If the broker's `roomTools.knowledge.roles` cannot be scoped per
repository today, the plan decides between extending it (a small broker change) and doing without
it. Without it, the agent reads existing entries from the checkout. That works, because the KB is
the repository itself.

### 3. The merge class: `kb-gap-entries`

A new `MergePolicy`:
- `diffShape: added-entry`, with **one added `.md` file** at the root and no `companionFiles`;
- authored by the agents App (no `author.adopt`);
- `protectedFiles`: `^index\.md$`, `^log\.md$`, `^README\.md$`, `^\.github/`, `^incidents/`;
- `holdoutChecks: [validate, leak-scan]`, so `lore validate-kb` checks the frontmatter;
- a reviewer verdict is required, `evidence: standard`, `maxPerDay: 2`.

It is bound **`mode: shadow`**. Drafted knowledge cannot be checked by a machine: the shape proves
only "one new valid entry, nothing else touched". A human merges. Promotion to `live` is a later
owner decision once the shadow record exists.

`kb-entries` is unchanged and stays separate. It decides RunLore's own adopted PRs; this class
decides agent-drafted entries.

### 4. The loop

```mermaid
flowchart LR
  I[Incidents on resource X] --> R[RunLore investigates<br/>kb_search + recall]
  R -->|unresolved N times| G[knowledge-gap issue<br/>filed by RunLore]
  G -->|v1: maintainer labels factory/ready<br/>v2: kb-gaps routine| M[Maku run drafts<br/>one Playbook entry]
  M --> P[PR on runlore-kb<br/>kb-gap-entries, shadow]
  P -->|maintainer reviews + merges<br/>Fixes #gap| KB[(runlore-kb)]
  KB -->|git sync 5 min, BM25| R
```

Without Maku, the arrow from the gap issue to an entry is a person. Everything else is unchanged.

## Slices

**Slice 1: the gap leg, v1 (config only).**
1. ai-native-ref GitOps: the `kb-gap-entries` `MergePolicy` and its binding on runlore-kb
   (`shadow`). If needed, extend `roomTools.knowledge.roles`.
2. **Live:**
   1. Pick gap #195 (`apps/xplane-image-gallery-valkey`). It sits in the demo app's namespace and
      is safe to break.
   2. A maintainer labels it `factory/ready`.
   3. The run drafts the entry, and its PR gets a shadow decision.
   4. The maintainer reviews it, edits it if needed, and merges.
   5. A disclosed fault is seeded on the valkey instance in a scratch window, e.g. scaling it to 0
      or a bad password.
   6. RunLore investigates.
3. **Success:**
   - the investigation's `kb_search` returns the new entry (logged tool call);
   - the investigation reaches a verdict citing it, with confidence ≥ the platform's
     `minConfidence` (0.75);
   - no new `knowledge-gap` issue opens for that resource after the next `recurrence_threshold`
     occurrences.

   If RunLore still cannot resolve it, that is a finding about the entry's quality, recorded as
   such.

**Slice 2: the `kb-gaps` routine (v2, Maku code).** The `issues` probe kind (§1), test first:
- config validation (`author` or `titlePrefix` required, label filters, caps);
- matching and skipping (existing task, cooldown, `factory/skip`, closed issues);
- ordering and the `maxFindings` cap;
- the task text and the sanitiser applied;
- the docs: `upkeep-routines.md` and the routine catalog.

`task check`, then a Maku release. Then the GitOps binding on runlore-kb, and one scheduled run
that files a task for the oldest remaining gap.

**Slice 3: the remediation leg.** A seeded fault in a scratch namespace, whose fix lives in
`Smana/cloud-native-ref`:
1. The alert fires. RunLore investigates and files an `investigate` task.
2. The proposal appears. The maintainer applies `factory/publish`.
3. **A Maku implementer run opens the fix PR**, authored by the agents App.
4. The maintainer merges it. RunLore posts its verification.
5. The KB entry PR gets `ready-to-merge`. `kb-entries` records a shadow decision. The maintainer
   merges the entry.
6. The same fault is seeded again. RunLore logs `instant recall (catalog hit; skipping the loop)`
   with `entry=<path>`, and `recall_hits_total{result="verified"}` increments.

   Revision 2 used `Prior.EntryPath` as the signal. That is wrong: it is also set on a repeat
   fingerprint that was not recalled.

**Slice 4: publish.**
- Results in ai-native-ref, one runbook per leg, with ids, decision rows, costs and timings.
- A top-level **Use cases** section on maku.build (`website/content/docs/use-cases/`). Its first
  page, "A self-improving SRE loop", tells both legs from the records. It says plainly what stays
  human (reviewing drafted knowledge, `factory/publish`, merges), and that RunLore works without
  Maku.
- A `live` row in `status.md` citing the runbooks.

## Success criteria

- **Gap leg:**
  - a drafted entry PR from the agents App with a `kb-gap-entries` shadow decision;
  - a human merge closing the gap issue;
  - RunLore's next investigation on the resource finds the entry via `kb_search` and resolves at
    ≥ 0.75 confidence.
- **Routine:** `kb-gaps` files a task from a real gap issue on schedule, and skips issues that
  already have tasks.
- **Remediation leg:** a fix PR authored by the agents App, merged and verified; a `kb-entries`
  decision; an instant recall on the repeat.
- The Use cases page and the status row are live on maku.build.

## Risks and open questions

- **Quality of drafted knowledge without cluster access.** The agent sees manifests and docs, not
  the failing pods. The entry may be generic. Mitigations: the reviewer, the human merge, and the
  live re-test, which measures whether the entry actually helps.
- **Recall path.** No fingerprint means the entry is found only through `kb_search`. If BM25
  ranks it poorly, the test fails honestly. A possible later RunLore-side improvement, for
  RunLore's maintainers to decide: put the pattern's fingerprint in the gap issue.
- **Gap-issue lifecycle.** `Fixes #<gap>` closes the issue on merge. Whether RunLore reopens or
  re-files a gap for the same resource after more unresolved occurrences is RunLore's existing
  behaviour; the test observes it rather than changes it.
- **Seeding faults** touches the demo app on the shared cluster. Each seed is disclosed in the
  runbook and reverted within the window.
- **Cost:** the gap leg is one `standard` run, at most $5.10 by the workflow ceiling. The routine
  caps itself with `maxCostUSD` and `maxOpenPRs`. The remediation leg costs at most $2 to
  investigate, plus the implementer's ceiling.
