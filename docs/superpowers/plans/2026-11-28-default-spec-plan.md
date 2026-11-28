# Default spec and multi-task intake: implementation plan

**Spec:** [`docs/superpowers/specs/2026-11-28-default-spec-design.md`](../specs/2026-11-28-default-spec-design.md)
(Decisions D1–D16, including the D15 simplification pivot to One Transparent Default Spec).

**Goal:** Ship Maku's one elastic Default Spec, deterministic `handoff(draft)` submission ($0 broker
LLM, private-repo safe), multi-PR `wholePlans` on by default (`maxIssues: 5`) with Web UI parity,
advisory `## Scope` forwarding on `standard`, and smart routing in the single `/maku handoff` skill.

**Architecture summary:**
- **Canonical issue body order:** (`## What is wrong` | `## Goal`) → (`## What it should be` |
  `## Requirements`) → optional `## Scope` → optional `## Checklist` → `## Acceptance check` →
  optional `## Decisions` (kept as the append-only tail).
- **Combined size bound:** `len("# " + title + "\n\n" + body) <= 14336` (14 KiB `MaxTextCeiling`).
- **Deterministic draft-submit:** `handoff({repository?, issues: [...]})` skips the broker LLM,
  validates every slice through `sanitize.CheckDraft` + markers + decisions + `dependsOn` +
  `internal/redact` + `intake.ApplyFloor`, decorates workflow/budget from the live catalogue, and
  stores the handoff ID for the existing `start` / `wholePlans` confirmation flow (with deterministic
  continuation on `{id, answer}` / `{id, acceptRest: true}`).

---

## Task 1: Elastic Default Spec schema, floor, and scope parser

**Files:**
- Modify: `internal/factory/sanitize/draft.go`, `internal/factory/sanitize/draft_test.go`
- Modify: `internal/factory/sanitize/clarification.go`, `internal/factory/sanitize/clarification_test.go`
- Modify: `internal/factory/issuebody/acceptance.go`, `internal/factory/issuebody/acceptance_test.go`
- Create: `internal/factory/issuebody/scope.go`, `internal/factory/issuebody/scope_test.go`
- Modify: `internal/intake/refusal.go`, `internal/intake/model.go`, `internal/intake/floor.go`,
  `internal/intake/prompt.go`, `internal/intake/composer.go`, `internal/intake/revise.go`
- Modify tests: `internal/intake/floor_test.go`, `internal/intake/plan_test.go`,
  `internal/intake/model_test.go`, `internal/intake/composer_test.go`, `internal/intake/revise_test.go`

**Steps:**
1. Write failing tests in `internal/factory/sanitize/draft_test.go` and `clarification_test.go`:
   - Feature headings (`## Goal` / `## Requirements`) and per-slot mix accepted.
   - Optional `## Scope` and `## Checklist` accepted in order before `## Acceptance check`; out-of-order
     or duplicate canonical headings refused (`invalid_draft`).
   - Combined `# title\n\nbody` > 14336 bytes refused (`invalid_draft: the issue is at most 14 KiB`).
   - `DecisionRecords` stops cleanly before a trailing custom `## ` heading.
2. Implement `CheckDraft` and `DecisionRecords` updates; export `MaxDraftText = 14 << 10` (14336) in
   `sanitize`.
3. Write failing tests in `internal/factory/issuebody/scope_test.go` and `acceptance_test.go`:
   - `Scope(body)` parses `Touches:` and `Leave alone:` / `Out of scope:` (inline comma-separated and
     bulleted lists), stops at next `## ` heading, defangs/trims lines, caps at 10 items × 200 bytes.
   - `PlaceAcceptance` handles `## Requirements`, `## Scope`, and `## Checklist` when inserting
     `## Acceptance check`.
4. Implement `issuebody.Scope` and update `PlaceAcceptance`.
5. Write failing tests in `internal/intake/floor_test.go`, `plan_test.go`, `model_test.go`:
   - `ApplyFloor` recognizes `## Goal` / `## Requirements` and treats `## Scope` naming a file/path/
     component as satisfying the scope floor.
   - `maxIssues = 5` accepted (6 refused); `dependsOn` up to 4 acyclic entries accepted.
   - `maxBodyBytes` aligned to `sanitize.MaxDraftText` (14 KiB).
6. Implement `intake` updates (`refusal.go`, `model.go`, `floor.go`, `prompt.go`, `composer.go`,
   `revise.go`) and update affected unit tests.
7. Verify: `go test -race -count=1 ./internal/factory/sanitize/... ./internal/factory/issuebody/... ./internal/intake/...`

---

## Task 2: `human.intake.wholePlans` default `true` and broker deterministic `handoff(draft)`

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`
- Modify: `internal/humanapi/handoff.go`, `internal/humanapi/handoff_test.go`,
  `internal/humanapi/intake.go`, `internal/humanapi/server.go` (if `WholePlans` lives on `Server`),
  `internal/app/broker.go`
- Modify: `internal/maku/handoffnext.go`, `internal/maku/workspacerepo.go`,
  `internal/maku/handoffnext_test.go`, `internal/maku/workspacerepo_test.go`,
  `internal/maku/client.go`

**Steps:**
1. Write failing tests in `internal/config/config_test.go`:
   - Omitted `human.intake.wholePlans` defaults to `true`.
   - Explicit `wholePlans: false` returns `false`; `wholePlans: true` returns `true`.
2. Change `IntakeConfig.WholePlans` to `*bool`, update `IntakeWholePlans()` to return `true` when
   `nil`, and wire `Server.WholePlans` on `humanapi.Server` (from `cfg.IntakeWholePlans()`) so
   `wholePlans()` works consistently even when `s.Intake == nil`. Check any existing tests in
   `internal/humanapi` and `internal/slackapp` expecting `WholePlans: false` default (explicitly set
   `WholePlans: false` in tests specifically testing the off-switch).
3. Write failing tests in `internal/humanapi/handoff_test.go`:
   - `handoff({repository, issues})` with 1 issue and 3–5 issues (`dependsOn`), asserting zero
     planner LLM calls, works with `s.Intake.Model == nil` and with `s.Intake == nil` (when
     `Catalogue` + `Handoffs` + `Actor.Redactor` are wired), and works on private repositories
     without `InternalModel`.
   - Structural refusals (empty/6 issues, bad heading, >14 KiB, bad `dependsOn`, secret detected)
     return closed refusal naming the 1-based issue index.
   - `ApplyFloor` gap on a submitted draft returns `ready: false` + `question`; continuation via
     `{id, answer}` and `{id, acceptRest: true}` resolves deterministically with zero broker LLM
     call.
   - Mutual exclusion (`issues` with `text` or `id`) returns `invalid_arguments`.
   - `POST /api/handoffs` accepts the same `issues` payload.
4. Implement `handoffDraftIssue`, `handoffArgs.Issues`, `handoffSchema`, `executeDraftHandoff`, and
   deterministic continuation for stored draft handoffs (`intakeArgs.Draft = true`) in
   `internal/humanapi/handoff.go`.
5. Update `internal/maku/handoffnext.go` (`handoffGuide`, `handoffArgHelp["issues"]`,
   `continuationOnly`) and `internal/maku/workspacerepo.go` (fill `repository` for draft handoffs
   without injecting `context`), plus `internal/maku/client.go` (`HandoffRequest.Issues`,
   `HandoffStartResponse.Issues`) with unit tests.
6. Verify: `go test -race -count=1 ./internal/config/... ./internal/humanapi/... ./internal/maku/... ./internal/slackapp/...`

---

## Task 3: Web UI `wholePlans` start parity

**Files:**
- Modify: `internal/humanapi/handoff.go`, `internal/humanapi/handoff_test.go`
- Modify: `web/src/newtask.ts`, `web/src/newtask.test.ts` (or existing newtask test file)
- Rebuild: `internal/humanapi/ui/dist/`

**Steps:**
1. Write failing tests in `internal/humanapi/handoff_test.go`:
   - `POST /api/handoffs/{id}/start` with `wholePlans: true` and a 3-issue DAG validates every slice
     before filing, files all 3 issues in order via `IssueStarter.StartIssue`, appends
     `Waits for #N` + `<!-- maku depends-on: #N -->` using filed GitHub issue numbers, records
     `HandoffStart` for each issue, and returns `issues: [...]` alongside top-level `issue`/`url`/
     `labels` from issue #1.
   - With `wholePlans: false`, files issue #1 only.
2. Implement multi-issue filing in `handoffStartRoute` (reusing `appendDependsOn` from `runcreate.go`).
3. Write failing `vitest` tests for `web/src/newtask.ts`:
   - Multi-issue preview when `wholePlans && issues.length > 1` shows every slice (index, title,
     dependency note, body) and total cost ceiling.
   - Start response with `issues.length > 1` links every created GitHub issue.
4. Implement multi-issue preview and started links in `web/src/newtask.ts`, run `npm test` + `tsc --noEmit`
   + `npm run build` in `web/` so `internal/humanapi/ui/dist/` is synced.
5. Verify: `go test -race -count=1 ./internal/humanapi/...` and `web/` tests/build.

---

## Task 4: Forward issue `## Scope` in `reconciler` and update `ScoperBrief`

**Files:**
- Modify: `internal/factory/reconciler/text.go`, `internal/factory/reconciler/text_test.go`

**Steps:**
1. Write failing tests in `internal/factory/reconciler/text_test.go`:
   - `FirstBrief` when `sc == nil` and issue has `## Scope` (`Touches` / `Leave alone`) includes
     fenced `ISSUE-SCOPE-DATA-<nonce>` (marked untrusted when `Trust == "untrusted"`, nonce defanged);
     when `sc != nil`, does not duplicate `ISSUE-SCOPE-DATA`.
   - `ReviewerBrief` includes `## Leave alone` alongside `## Touches` when `sc != nil`, and includes
     fenced `ISSUE-SCOPE-DATA-<nonce>` when `sc == nil` and issue has `## Scope`.
   - Resumed brief at `MaxTextCeiling` still stays under 16 KiB (`fit` keeps cap invariant).
   - `ScoperBrief` includes the committed-spec reading rule.
2. Implement `issueScopeBlock`, wire into `firstBriefWithRoutine` and `reviewerChecks`, add `Leave`
   to `reviewerChecks` (when `sc != nil`) + mention `Leave alone` in `reviewerRules`, and add the
   1-line committed-spec rule to `scoperHow`.
3. Verify: `go test -race -count=1 ./internal/factory/reconciler/...`

---

## Task 5: Update `maku-handoff` skill, issue template, and roadmap status

**Files:**
- Modify: `internal/maku/skill/maku-handoff/SKILL.md`
- Modify: `internal/maku/skill/maku-handoff/references/issue-template.md`
- Modify: `internal/maku/skill/skill_test.go`
- Modify: `website/content/docs/status.md`

**Steps:**
1. Update `internal/maku/skill/maku-handoff/SKILL.md` with the smart two-branch `/maku handoff`
   routing rule (concrete cold request → instant `handoff(text)`; existing spec/design or cold
   multi-file feature → read repo/spec, ask only blocking gaps, compile 1–5 CI-green PR slices in
   Default Spec format, keep git clean, submit `handoff({repository?, issues})`).
2. Update `internal/maku/skill/maku-handoff/references/issue-template.md` with the elastic Default
   Spec format, 14 KiB bound, and 1-Task = 1-CI-green-PR rule.
3. Update `website/content/docs/status.md` v5 row (*"Spec-driven development intake"*) to match the
   decided One Transparent Default Spec design.
4. Update `internal/maku/skill/skill_test.go` assertions as needed and verify:
   `go test -race -count=1 ./internal/maku/skill/...` and `hack/docs*.sh`, `hack/vocabulary*.sh`,
   `hack/names*.sh`.

---

## Task 6: Full verification gate

Run all applicable quality checks across the repository:
- `bash hack/spdx.sh`
- `go mod tidy -diff`
- `go test -race -count=1 ./...` (excluding or including Docker-backed store tests depending on
  sandbox Docker access; report clearly if anything needs host access)
- `bash hack/docs_test.sh && bash hack/docs.sh && bash hack/vocabulary_test.sh && bash hack/vocabulary.sh && bash hack/names_test.sh && bash hack/names.sh`
- `cd web && npx tsc --noEmit && npx vitest run && npm run build`
- `git diff --stat` review.
