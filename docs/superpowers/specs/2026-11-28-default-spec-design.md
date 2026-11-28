# Default spec and multi-task intake: design

**Status:** design, decided by the owner in a grilling session (2026-11-28). **Scope:**
`internal/factory/sanitize` (`CheckDraft`, `DecisionRecords`), `internal/intake` (`floor.go`,
`refusal.go`, `model.go`, `prompt.go`, `compose.go`), `internal/factory/issuebody` (`acceptance.go`,
scope extraction), `internal/config` (`WholePlans`), `internal/humanapi` (`handoff.go`,
`handoffStartRoute`), `web/src/newtask.ts`, `internal/factory/reconciler` (`text.go`: `FirstBrief`,
`ReviewerBrief`, `ScoperBrief`), `internal/maku/skill/maku-handoff` (`SKILL.md`,
`references/issue-template.md`), and the v5 roadmap entry in `website/content/docs/status.md`.
**Not here:** framework-specific SDD adapters/bundlers, a separate `/maku spec` verb, `Spec: <path>`
parsing/SHA pinning, local `.md` spec-saving workflows, or autonomous agent rewrites of downstream
issues (see [Not in this spec](#not-in-this-spec)).

## Conclusion

Maku ships **one elastic Default Spec** — and that is all. There are no user-facing SDD modes, no
framework selectors, no "tier" jargon, and no second intake verb.

- **Tiny changes stay instant.** A short, concrete request flows through `/maku handoff` straight to
  the broker's planner with zero local file reads and produces today's 3-section issue, omitting
  every optional section.
- **Larger features and multi-PR work scale cleanly in the same format.** The same issue body
  accepts feature headings (`## Goal` / `## Requirements`) alongside bug headings (`## What is
  wrong` / `## What it should be`), keeps `## Acceptance check` required, and adds optional
  `## Scope` (`Touches` / `Leave alone`), `## Decisions`, and `## Checklist`.
- **External SDD frameworks work transparently with zero framework code in Maku.** Because
  Superpowers, GitHub Spec Kit, OpenSpec, and Kiro all run inside a developer's coding agent, that
  agent already reads any local spec file or folder. Adding a deterministic **`handoff(draft)`**
  submit path on the broker lets the local agent compile 1 to 5 PR-sized slices into Maku's Default
  Spec and pass them through Maku's exact readiness gate (`CheckDraft`, `ApplyFloor`, 14 KiB cap,
  secret redaction, workflow catalogue, and `start` confirmation form) at **$0 broker LLM cost**.
- **One Maku `Task` equals one independently CI-green PR targeting `main`.** Commit-sized checklist
  items from a spec stay inside a single PR's `## Checklist`; genuinely multi-PR features compile
  into 2 to 5 `dependsOn`-linked issues, filed together by default (`wholePlans: true`,
  `maxIssues: 5`) across CLI, MCP, Slack, and Web UI.

```mermaid
flowchart LR
  subgraph entry["Single entry: /maku handoff (or Slack / CLI / Web)"]
    SMALL["Tiny / concrete fix<br/>(no repo reads)"]
    BIG["Existing spec (any SDD / chat)<br/>or cold multi-file feature"]
  end

  subgraph local["Local coding agent (when BIG)"]
    COMPILE["Read repo or spec<br/>Ask only blocking gaps<br/>Compile 1–5 PR slices<br/>into Default Spec"]
  end

  subgraph broker["maku-broker (one readiness contract)"]
    LLM["handoff(text)<br/>broker planner"]
    DRAFT["handoff(draft)<br/>deterministic, $0 LLM"]
    CHECK["CheckDraft + ApplyFloor<br/>14 KiB cap + redaction<br/>workflow & budget card"]
    START["start confirmation form<br/>(files 1–5 issues w/ dependsOn)"]
  end

  subgraph factory["maku-factory"]
    ONE["1 Task (quick / standard)"]
    DAG["2–5 Tasks via dependsOn<br/>(standard w/ ## Scope forwarded)"]
  end

  SMALL --> LLM --> CHECK
  BIG --> COMPILE --> DRAFT --> CHECK
  CHECK -->|"gaps remain"| COMPILE
  CHECK -->|"ready"| START
  START -->|"1 slice"| ONE
  START -->|"N slices"| DAG
```

## Why: from "Bring Your Own SDD" to One Transparent Default Spec

The v5 roadmap planned "Spec-driven development intake" to start complex tasks (and sets of tasks)
cleanly without making tiny changes heavy. Comparing the common SDD tools highlights two facts:

| Framework | Authoring artifacts | Core execution primitives |
|---|---|---|
| **Superpowers** | `docs/superpowers/{specs,plans}/YYYY-MM-DD-*.md` | Goals, non-goals / rejected approaches, exact files, TDD verify commands |
| **GitHub Spec Kit** | `specs/<###-feat>/{spec,plan,tasks}.md` + `.specify/memory/constitution.md` | What/Why vs. How, `[NEEDS CLARIFICATION]` markers, phased checklist |
| **OpenSpec** | `openspec/changes/<name>/{proposal,design,tasks}.md` + `specs/*/spec.md` | RFC 2119 requirements, delta scope, testable scenarios, checklist |
| **Kiro** | `.kiro/specs/<feat>/{requirements,design,tasks}.md` | EARS (`WHEN…SHALL`), design boundaries, requirement-linked tasks |
| **Maku today** | GitHub issue body (`issue-template.md`) | 3 bug sections, `[NEEDS CLARIFICATION]`, `## Decisions` (`D<n>`/`A<n>`), `ApplyFloor` |

1. **Every SDD framework converges on the same four execution primitives** — intent/requirements,
   scope boundaries, concrete acceptance checks, and ordered work — while diverging sharply on
   directory layout and ceremony.
2. **Every major SDD framework already runs inside a developer's coding agent.** Maintaining N Go
   parsers or directory bundlers inside Maku would chase upstream churn and add user-facing choices
   that violate Maku's simplicity rule (compare how the workflows review collapsed six internal
   notions into `quick`, `standard`, and `careful`).
3. **SDD `tasks.md` checkboxes do not map 1-to-1 to Maku `Task`s.** SDD checklists are 5-minute
   commit steps; a Maku `Task` is a full sandboxed, reviewed, CI-gated PR lifecycle. Compiling into
   1 to 5 independently CI-green PR slices (with commit steps inside `## Checklist`) bridges that
   gap cleanly.

## Decisions

Every numbered decision from the 2026-11-28 grilling session (Q1–Q16), including the Q15
simplification pivot that superseded the earlier BYO-SDD adapter branches.

| # | Decision | Rejected |
|---|---|---|
| D1 | **One canonical Maku Default Spec as the sole internal contract** (initially paired with a thin BYO-SDD compiler; simplified in D15 so external SDD translation lives in the user's coding agent with zero framework code in Maku) | Maku-only with no external spec path; native per-framework parsers inside the factory |
| D2 | **Self-contained GitHub issue(s) are the source of truth when running.** Never require a pre-merge spec PR before implementation can start | Mandatory spec PR committed to git first; thin child issues pointing back to a parent issue; per-repo storage mode toggle |
| D3 | **Hybrid execution boundary:** local coding harnesses author and compile interactively (repo-grounded, private-repo safe, `$0` broker LLM); the broker owns deterministic readiness validation (`CheckDraft` + `ApplyFloor` + redaction + budget/start); the scoper handles pure-GitHub issues | Broker-side LLM compilation for every surface; local-MCP-only with no broker or GitHub path |
| D4 | **Keep `/maku handoff` fast for tiny fixes** (initially paired with an explicit `/maku spec` verb; simplified in D15 to a single `/maku handoff` verb with smart routing in D16) | LLM auto-classifier on broker deciding ceremony level; three separate verbs (`handoff` / `spec` / `import`) |
| D5 | **1 Maku `Task` = 1 independently CI-green PR targeting `main`, linked via `dependsOn`.** Default to 1 PR (keeping commit-sized steps in `## Checklist`); split into 2–5 PR slices only on mergeable boundaries | Long-lived shared feature branch / stacked PRs; 1-to-1 mapping from SDD `tasks.md` checkboxes to Maku `Task`s |
| D6 | **Backward-compatible superset schema:** accept bug headings (`## What is wrong` / `## What it should be`) **or** feature headings (`## Goal` / `## Requirements`), require `## Acceptance check`, and add optional `## Scope` (`Touches` / `Leave alone`), `## Decisions`, and `## Checklist`. RFC 2119 encouraged; EARS and `Given/When/Then` allowed, never forced | Breaking migration away from bug headings; mandatory EARS or Gherkin grammar; adopting OpenSpec or Spec Kit format verbatim |
| D7 | **Zero AST parsers for external SDDs** (originally directory-convention file bundling + LLM compile; superseded by D15: drop convention bundlers in Maku too because the user's coding agent already reads any repo spec files) | Deterministic Go structural extractors for Spec Kit / OpenSpec / Kiro |
| D8 | **Deterministic `handoff(draft)` submit path on the broker** (zero broker LLM call): accepts locally compiled `issues[]` + `dependsOn`, runs `CheckDraft` + `ApplyFloor` + 14 KiB cap + redaction + workflow/budget decoration, stores the handoff ID, and reuses the existing `start` / `wholePlans` confirmation flow | Bypassing broker validation with direct `gh issue create`; re-running broker LLM planner over raw spec text |
| D9 | **Pre-specced tasks keep the repository's default workflow (usually `standard`), skipping redundant scoper spend.** Forward issue `## Scope` (`Touches` and `Leave alone`) into both `ImplementerBrief` and `ReviewerBrief` as advisory guidance; maintainers may still opt into `careful` / `plan-first` / `testFirst` at confirmation | Auto-promoting specced tasks to `careful`; hard-blocking PR diffs on any file outside `Touches` |
| D10 | **Raise `intake.maxIssues` from 3 to 5** (matching split `MaxChildren=5` and `MaxDependsOn=4`), **default `human.intake.wholePlans` to `true`** (still overridable to `false` and gated by confirmation + summed budget ceiling), and **bring Web UI `POST /api/handoffs/{id}/start` + `web/src/newtask.ts` to parity** with CLI/MCP/Slack | Keeping `wholePlans` off by default; widening to 8–10 issues; deferring Web UI parity |
| D11 | **Pure-GitHub committed specs need no custom parser** (originally an explicit `Spec: <path>` parser + default-branch SHA pinning; simplified in D15 to a single prompt rule in `ScoperBrief` telling the scoper to read any repo spec file named in the issue and treat its decisions as settled) | Auto-scanning `specs/` on unrelated issues; forcing `careful` on every spec reference |
| D12 | **Mid-DAG spec drift reuses existing `dependsOn` pause (`waiting_dependency`) / drop (`dependency_dropped`) and escalates to a human in the room.** Agents never autonomously rewrite downstream sibling issues or committed spec files | Agent-proposed downstream issue rewrites; auto-cancelling downstream slices immediately on upstream escalation |
| D13 | **Keep the git working tree clean by default** — handoff files directly to GitHub issues and writes a local `.md` spec file only if the developer explicitly asks | Always saving a local `.md` spec file before handoff; prompting every session to choose where to save |
| D14 | **Collapsed into one cohesive milestone** (originally two stages before D15 cut the Stage-2 SDD parser/bundler surface) | Shipping separate SDD bundler and `Spec: <path>` stages |
| D15 | **Simplification pivot — One Transparent Default Spec, and that is all.** Cut all BYO-SDD framework adapters/bundlers, `/maku spec`, `Spec: <path>` parsing/SHA pinning, "Tier 0/1/2" jargon, and local save prompts. Keep only the five cohesive changes below so the UX stays almost invisible | Keeping explicit BYO-SDD bundlers and `/maku spec` |
| D16 | **Smart routing inside the single `/maku handoff` verb:** a short, concrete cold request calls broker `handoff(text)` immediately with zero repo reads; an existing spec/design in session or file **or** a cold multi-file feature request lets the local coding agent read the repo/spec, ask only blocking gaps, compile 1–5 Default Spec slices, and submit via `handoff(draft)` | Strict split where every cold `/maku handoff` hits broker `handoff(text)` without reading the repo |

## The changes

### 1. One elastic Default Spec schema (D6, D15)

`references/issue-template.md` and `sanitize.CheckDraft` accept one progressive template with two
equivalent opening pairs (bug or feature) and three optional sections:

```markdown
## Goal                          <!-- or "## What is wrong" -->
<problem or capability, 2–5 lines>

## Requirements                  <!-- or "## What it should be" -->
- The broker MUST …
- WHEN <trigger>, the reconciler SHALL …   <!-- optional EARS / Given-When-Then -->

## Scope                         <!-- optional; omitted on tiny fixes -->
Touches: internal/intake/, internal/humanapi/
Leave alone: internal/store/

## Checklist                     <!-- optional; commit-sized steps inside THIS single PR -->
- [ ] Update draft validator for feature headings
- [ ] Add table-driven tests

## Acceptance check              <!-- REQUIRED -->
- `go test -race ./internal/intake/...` exits 0

## Decisions                     <!-- optional; append-only D<n> / A<n> records -->
D1 [g1]: <choice>, because <reason>
A2 [g2]: assumed <answer>, because <why>
```

Exact rules across packages:

1. **`sanitize.CheckDraft` (`internal/factory/sanitize/draft.go`):**
   - Required sections, in order (per-slot):
     1. `## What is wrong` **or** `## Goal`
     2. `## What it should be` **or** `## Requirements`
     3. `## Acceptance check`
   - Optional sections, when present, appear in this order: `## Scope` and `## Checklist` (between
     section 2 and `## Acceptance check`, in that order if both appear), and `## Decisions` (after
     `## Acceptance check`, keeping `## Decisions` as the append-only tail so `revise.go`,
     `handoff.go`, `maku/answer.go`, and `factory/api/answers.go` keep appending records cleanly).
     Duplicate canonical headings are refused with `invalid_draft`.
   - **Size-cap alignment:** Factory admission rejects `len(t.Spec.Text) > caps.maxTextBytes`, whose
     hard ceiling is **14 KiB** (`MaxTextCeiling = 14336` in `internal/factory/config/config.go`),
     whereas `CheckDraft` and `intake` currently allow a 16 KiB body (`maxDraftBody = 16 << 10`).
     Tighten `CheckDraft` so `len("# " + title + "\n\n" + body) <= 14336` (matching
     `MaxTextCeiling`), guaranteeing no validated issue passes intake only to bounce at admission as
     `text_too_long`.
2. **`sanitize.DecisionRecords` (`internal/factory/sanitize/clarification.go`):**
   - Stop scanning `## Decisions` at the next `## ` heading (matching `sectionRange` in
     `internal/factory/issuebody/acceptance.go`) as defensive hygiene in case a human adds a custom
     trailing section on GitHub.
   - `CheckFinalDraft` keeps refusing any live or malformed `[NEEDS CLARIFICATION: …]` marker
     anywhere in the body.
3. **`intake.ApplyFloor` (`internal/intake/floor.go`):**
   - Read the second section from `## What it should be` **or** `## Requirements` (both map to gap
     section `what-it-should-be`), and the first section from `## What is wrong` **or** `## Goal`
     (both map to `what-is-wrong`).
   - Treat an explicit `## Scope` section that names a file, path, or component as satisfying the
     scope floor (`namesComponent`), so a compiled slice with `Touches:` never gets a spurious
     scope gap.
4. **`issuebody.PlaceAcceptance` (`internal/factory/issuebody/acceptance.go`):**
   - Recognize both `## What it should be` and `## Requirements` (and `## Scope` when present) when
     inserting a missing `## Acceptance check` section.
   - Add a pure `issuebody.Scope(body string) (touches, leave []string)` helper reading `## Scope`
     (bounded by the next `## ` heading). It recognizes `Touches:` / `Leave alone:` / `Out of
     scope:` (inline comma-separated or indented/bulleted lines) and returns normalized, single-line
     items (capped to the same bounds as `envelope.Scope`: at most 10 items of 200 bytes each).
5. **Broker planner prompt (`internal/intake/prompt.go`):**
   - Update `systemPrompt` so broker-planned issues (Slack, Web UI, CLI, cold fast-path MCP) also
     know the feature headings (`## Goal` / `## Requirements`), optional `## Scope` / `## Checklist`,
     and the raised 1–5 issue limit when a request genuinely spans multiple independently mergeable
     PRs — while keeping the rule: *default to one issue for one change; never split a single PR
     into commit steps.*

### 2. Broker deterministic `handoff(draft)` submit path (D3, D8)

Extend `handoffArgs` (`internal/humanapi/handoff.go`) and `handoffSchema` with a third mutually
exclusive mode alongside `{text, …}` (broker LLM) and `{id, answer | acceptRest}` (continuation):

```json
{
  "repository": "owner/name",
  "issues": [
    {
      "title": "intake: support feature headings in default spec",
      "body": "## Goal\n…\n## Requirements\n…\n## Scope\n…\n## Acceptance check\n…",
      "dependsOn": [],
      "outcome": "change",
      "workflow": "standard"
    }
  ]
}
```

Contract:

1. **Mutual exclusion:** `issues` cannot be combined with `text`, `id`, `answer`, or `acceptRest`.
   `issues` has `1..5` items (`maxIssues = 5`); each item carries required `title` and `body`,
   optional `dependsOn` (`[]int`, 1-based indices strictly earlier than the issue's own 1-based
   index, at most 4 entries), optional `outcome` (`change`, `plan-first`, `report`), and optional
   `workflow` hint (validated against the repository's live catalogue, ignored/refused like
   `suggestion` if unknown).
2. **Zero broker LLM call and zero `dailyPlans` spend:** The broker never calls the planner model
   and never consumes a `dailyPlans` LLM quota slot (rate limiting via `s.mcpAllow` still applies).
   The path works even when the broker's LLM planner client is disabled, as long as the handoff
   store, repository catalogue, and redactor are wired.
3. **Full readiness pipeline:** For `issues`, the broker:
   - Resolves `repository` against the served catalogue and the caller's access (same candidate
     check as `handoff(text)`; fails closed if unserved or unreadable).
   - Runs `sanitize.CheckDraft` (enforcing the 14 KiB combined `# title\n\nbody` bound and heading
     order), `sanitize.ClarificationMarkers`, `sanitize.DecisionRecords`, and `dependsOn` DAG
     validation on every issue. Structural errors return a structured refusal naming the 1-based
     issue index and reason so the local agent can fix and re-submit.
   - Runs secret redaction (`internal/redact`) across every title and body before storing anything.
   - Composes a canonical `plan/v1` (`Plan`) with workflow choices and summed USD ceiling from the
     live catalogue.
   - Runs `intake.ApplyFloor` across all slices. If any slice has a live clarification marker or
     fails the floor (for example, missing an observable requirement or concrete acceptance check),
     `handoff` stores the plan and returns the standard `question` / `ready: false` response so the
     existing continuation loop (`{id, answer | acceptRest}`) resolves it cleanly without a second
     protocol.
   - When no gaps remain, stores the `store.Handoff` row and returns `{id, text, ready: true,
     workflow, budget}` — feeding the **exact same `start` tool and confirmation form** used by
     `handoff(text)`.
4. **HTTP route parity:** `POST /api/handoffs` accepts the same optional `issues` payload as the
   MCP `handoff` tool (decoded strictly), so CLI/automated clients share one schema.

### 3. Multi-PR DAGs on by default and Web UI parity (D5, D10, D12)

1. **`maxIssues = 5`:** Raise `maxIssues` in `internal/intake/refusal.go` from `3` to `5`, aligning
   intake with `envelope.MaxChildren` (5) and `intake.MaxDependsOn` (4). Every slice's `dependsOn`
   stays strictly acyclic (`1 <= dep < index`, at most 4 items).
2. **`human.intake.wholePlans` defaults to `true`:**
   - Change `IntakeConfig.WholePlans` (`internal/config/config.go`) from `bool` to `*bool`, with
     `IntakeWholePlans()` returning `true` when `nil` and `*c.Human.Intake.WholePlans` when set.
     Existing configs that explicitly set `wholePlans: false` continue to restrict filing to issue
     #1 (and refuse multi-issue Slack plans); omitted configs now file whole confirmed plans by
     default.
   - Update `charts/maku` values/schema defaults and render tests accordingly.
3. **Web UI `wholePlans` parity (`internal/humanapi/handoff.go`, `web/src/newtask.ts`):**
   - Update `handoffStartRoute` (`POST /api/handoffs/{id}/start`) so when `draft.WholePlans &&
     len(checked.Plan.Issues) > 1`, it validates every slice with `checkFinalDraft` first, then
     files each issue in plan order through `s.IssueStarter.StartIssue`, appending
     `\n\nWaits for #N\n\n<!-- maku depends-on: #N -->\n` using the already-filed GitHub issue
     numbers (matching `createWholePlan` in `runcreate.go` and `fileInOrder` in
     `internal/maku/start.go`), and calls `s.HandoffStarts.RecordHandoffStart` for each filed issue.
   - Extend `handoffStartResponse` with `issues []handoffStartIssue` while keeping top-level
     `issue`, `url`, and `labels` populated from issue #1 for backward compatibility.
   - Update `web/src/newtask.ts` to preview all slices (title, dependencies, body preview, summed
     ceiling) when `checked.wholePlans && checked.issues.length > 1`, and render all created issue
     links after start.
4. **Mid-DAG drift and failure handling (D12):**
   - No new state machine is added. Existing `internal/factory/reconciler/depends.go` pauses
     downstream slices in `waiting_dependency` while an upstream slice is open or escalated, and
     drops them (`dependency_dropped`) if an upstream issue closes unmerged. If an implementer
     discovers a spec contradiction, it escalates in the room; a human edits the remaining issue(s)
     and retries.

### 4. Forward issue `## Scope` on `standard` and close reviewer `Leave` gap (D9)

Pre-specced tasks default to the repository's configured workflow (typically `standard`, no scoper)
so teams do not pay scoper cost twice. To preserve scope discipline without a scoper:

1. **Implementer (`firstBriefWithRoutine`, `internal/factory/reconciler/text.go`):**
   - When `sc == nil` (no scoper ran) and `issuebody.Scope(t.Spec.Text)` returns non-empty
     `touches` or `leave`, inject a fenced `ISSUE-SCOPE-DATA-<nonce>` block (sanitized and defanged
     the same way as `scopeBlock`, marked as untrusted issue data when `t.Spec.Source.Trust ==
     "untrusted"`): *"Work within these paths and leave the listed paths alone; these are advisory
     boundaries from the issue."*
   - When `sc != nil`, the scoper's `scopeBlock` already carries `Touches` and `Leave alone` (and
     reconciles them with the repo); no duplicate block is added.
2. **Reviewer (`reviewerChecks`, `internal/factory/reconciler/text.go`):**
   - Include `## Leave alone` alongside `## Touches` in `SCOPE-DATA-<nonce>` when `sc != nil`
     (closing the existing omission of `sc.Scope.Leave` from `ReviewerBrief`).
   - When `sc == nil` and `issuebody.Scope(t.Spec.Text)` is non-empty, include `## Touches` and
     `## Leave alone` in `reviewerChecks` (fenced as `ISSUE-SCOPE-DATA-<nonce>`) so the reviewer
     checks PR scope drift on `standard` runs too.
   - `reviewerRules` already instructs flagging files outside touches; extend the one sentence to
     include paths listed under `Leave alone`.
3. **Advisory, not hard-blocking:** Unlike split-part `Scope.Files`, issue `## Scope` never
   hard-escalates the PR diff automatically (avoiding false positives on `go.mod`, test helpers, or
   generated files); the reviewer flags genuine out-of-scope edits instead.

### 5. Smart single `/maku handoff` skill and 1-line `ScoperBrief` rule (D2, D13, D15, D16)

1. **`internal/maku/skill/maku-handoff/SKILL.md`:**
   - Keep `/maku handoff` as the single handoff verb and update its trigger description so it no
     longer forbids reading a spec the user already has or inspecting the repo for a multi-file
     feature.
   - Replace Step 1 with a crisp two-branch routing rule:
     - **Short, concrete cold request** (single bug, doc tweak, config fix, or small self-contained
       change with no spec file or prior design in chat): call `handoff({text, repository?})`
       immediately with zero repo reads — identical to today.
     - **Existing spec/design** (user points to any spec/plan file or folder — Superpowers, Spec
       Kit, OpenSpec, Kiro, RFC — or hands off a design already discussed in chat) **or a cold
       multi-file feature request**: read the spec or relevant repo files, resolve any blocking
       ambiguities with concise questions (one at a time, with recommendations) only when genuinely
       open, compile **1 to 5 independently CI-green PR slices** in the Default Spec format (default
       to 1 PR; group commit-sized steps into `## Checklist`; never edit git or save a local `.md`
       file unless explicitly asked), and submit via `handoff({repository, issues})`.
   - From that point on, both branches share the exact same flow: if `handoff` returns a `question`,
     ask it and continue by `id`; once `ready: true`, show the plan and call `start` immediately.
2. **`internal/maku/skill/maku-handoff/references/issue-template.md`:**
   - Document both bug and feature opening headings, the optional `## Scope`, `## Decisions`, and
     `## Checklist` sections, the 14 KiB size bound, and the 1-Task = 1-CI-green-PR rule.
3. **`ScoperBrief` (`internal/factory/reconciler/text.go`, `scoperHow`):**
   - Add one sentence beside the existing settled-Decisions rule: *"If the issue names a spec or
     design file committed in this repository, read it from the checkout and treat its settled
     decisions and scope boundaries as authoritative unless the issue overrides them."*
4. **Roadmap sync (`website/content/docs/status.md`):**
   - Update the v5 row *"Spec-driven development intake"* to reflect the shipped decision: one
     transparent elastic Default Spec with deterministic `handoff(draft)` multi-PR intake (`1..5`
     slices via `dependsOn`) that coding agents compile into from any local spec or conversation.

## Verification

The implementation plan must include table-driven tests covering:

- `internal/factory/sanitize`: bug headings, feature headings, per-slot combinations (accepting
  `## What is wrong` or `## Goal` in slot 1, and `## What it should be` or `## Requirements` in
  slot 2), optional `## Scope` and `## Checklist` ordering, duplicate headings refused, combined
  `# title\n\nbody` > 14 KiB refused, and `DecisionRecords` stopping cleanly before a trailing
  `## Checklist`.
- `internal/intake`: `ApplyFloor` on feature headings (`## Goal` / `## Requirements`), `## Scope`
  satisfying `namesComponent`, `maxIssues = 5` accepted and 6 refused, acyclic `dependsOn` up to 4
  accepted and cycles/forward refs refused.
- `internal/factory/issuebody`: `PlaceAcceptance` with `## Requirements` and `## Scope`, and
  `Scope()` parsing inline and bulleted `Touches` / `Leave alone` / `Out of scope` with bounds.
- `internal/config` & `charts/maku`: `WholePlans` `nil` → `true`, explicit `false` → `false`,
  explicit `true` → `true`, plus `task chart:check`.
- `internal/humanapi`: `handoff(draft)` happy path (1 issue and 3–5 issues with `dependsOn`), zero
  LLM planner calls verified, works with nil LLM planner client, structural refusal with issue
  index, secret redaction refusal, `ApplyFloor` gap returning `ready: false` + continuation by `id`,
  mutual exclusion with `text`/`id`, and `handoffStartRoute` filing all issues in order with
  `depends-on` markers and recording `HandoffStart` for each.
- `web/`: `vitest` tests for multi-issue preview and start response rendering in `newtask.ts` plus
  `task ui:test` and `task ui:check`.
- `internal/factory/reconciler`: `FirstBrief` and `ReviewerBrief` forwarding `ISSUE-SCOPE-DATA`
  when `sc == nil`, `ReviewerBrief` including `sc.Scope.Leave` when `sc != nil`, defanging/fencing
  of untrusted `## Scope` text, and `ScoperBrief` carrying the committed-spec rule.
- `internal/maku/skill`: updated `SKILL.md` and `issue-template.md` front-matter and allowed-tools
  invariants.

The repository gate is `task check`.

## Not in this spec

Explicitly out of scope (cut in D15 to keep the UX transparent and avoid maintenance bloat):

- Framework-specific SDD parsers or directory bundlers inside Maku (Superpowers, GitHub Spec Kit,
  OpenSpec, Kiro) — handled natively by the developer's coding agent compiling to `handoff(draft)`.
- A separate `/maku spec` verb or user-facing "Tier 0 / 1 / 2" concepts.
- An issue-level `Spec: <path>` parser with default-branch blob/tree SHA pinning in the reconciler.
- Plain-CLI `maku start --from <dir>` multi-file SDD bundling without a coding agent.
- Interactive local `.md` spec-file saving prompts or mandatory pre-merge spec PRs.
- Hard diff-enforcement of advisory `## Scope` `Touches`, or autonomous agent rewrites of
  downstream sibling issues on mid-DAG drift.
