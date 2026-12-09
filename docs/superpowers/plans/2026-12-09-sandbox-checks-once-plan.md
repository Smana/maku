# Sandbox checks once per head — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run a repository's sandbox check suite once per implementer head (only the steps selected by the diff, with exit code 77 reported as `skip`), hand a failure back to the implementer once in the same pod, publish the structured result to the room via a harness-only `room_checks` MCP tool, and quote the head-matching result in the reviewer's brief while removing the check toolchain and egress from reviewer runs.

**Architecture:** `agent_checks.py` gains optional `paths` regex selection, `--all`, exit-77 `skip`, `tree` SHA, and capped failed-step tails in `--json` output. `internal/envelope` adds `KindChecksResult` and `ChecksResult`; `internal/mcp` exposes the harness-only `room_checks` tool for implementers (redacted before append); `internal/summary`, `internal/roomview`, and `web/src/summary.ts` surface its 280-character summary text so the room shows one event. `agent_run.py` removes agent-written result reuse, updates `CHECKS_RULES`, adds one bounded fix round (`box_for`) placed inside `drive()` before the completion judge on judged runs (and at conversation end on unjudged runs), and publishes through `room_checks` with fallback to `room_progress`. `internal/factory/reconciler` turns off `withChecks` for `reviewer`, reads the newest implementer-chain `checks_result` matching the PR head, and renders it fenced as `CHECKS-DATA-<nonce>` in `ReviewerBrief` / `ForeignReviewerBrief`.

**Tech Stack:** Python 3 (harness `agent_checks.py`, `agent_run.py`, `unittest`), Go 1.27 (stdlib `testing`, `internal/envelope`, `internal/mcp`, `internal/summary`, `internal/roomview`, `internal/factory/reconciler`), TypeScript + Vitest (`web/`), Hugo docs (`website/content/docs/`).

**Spec:** [`docs/superpowers/specs/2026-12-09-sandbox-checks-once-design.md`](../specs/2026-12-09-sandbox-checks-once-design.md). Decisions D1–D7 are fixed; assumptions A1–A8 and the judged-run ordering are resolved below.

## Global Constraints

- stdlib `testing` only in Go: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race -count=1` on every `go test`.
- `task check` must exit 0 at the end (Docker running for store tests), plus `task harness:test` for the Python harness image. Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- No `fmt.Print*`, `log.*`, `slog.Default()` in library code; `ctx context.Context` first; never store a context in a struct; errors wrap with `%w`.
- Injectable clock (`now func() time.Time`); no `time.Sleep` outside tests.
- Never run a command with `HOME=...` or `env -i`.
- Reader pages under `website/content/docs` pass `task docs`: no design ids (`D1`–`D7`, `A1`–`A8`), no cluster names, no status tags, no dead links.
- Untrusted text (step tails, skip reasons, file lists) is always redacted before storage (`redact.Payload`) and fenced with nonce defanging before entering any prompt or brief.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| Where `agent-checks` validates and runs steps | `images/maku-harness/agent_checks.py`: `validate(doc)` (`:106-140`), `run_step()` (`:323-358`), `changed()` (`:361-363`), `touched(base, defined_by)` (`:366-370`), `checks()` (`:412-454`), `main()` (`:457-509`). Currently `checks()` does not emit `tree`, strips `tail` from `record` (`:440`), and treats `result != "pass"` as failure in `missing` (`:431`) and `stopOnFailure` (`:434`). |
| Where `agent-run` runs `final_checks` and `drive` | `images/maku-harness/agent_run.py`: `ProgressNotes.harness_call` (`:719-736`), `CHECKS_RULES` (`:756-761`), `checks_note` (`:1124-1140`), `_clean` (`:1143-1162`), `_run_tool` (`:1165-1198`), `final_checks` (`:1213-1265`), `box_for` (`:1610`), `hold_round` (`:1969-1996`), `drive` (`:2095-2213`), `main` (`:2511-2629`). Today `main()` calls `final_checks` at `:2612` *after* `drive()` returns `code == 0`; `evidence()` (`:1746-1756`) reads GitHub CI check runs (`wait_checks`), not `agent-checks`. |
| Where message kinds and payloads live | `internal/envelope/payloads.go`: `MessageKind` (`:20-37`), `MessagePayload` (`:69-95`). Note: `MessagePayload.Checks` (`:83`, `string`, `json:"checks,omitempty"`) is already taken by `review_verdict`, so the new structured field uses `ChecksResult *ChecksResult` (`json:"checksResult,omitempty"`). |
| Where harness-only MCP tools are registered | `internal/mcp/tools.go`: `RoomTools` (`:65-253`), with `room_judge` (`:142-161`) and `room_integration` (`:164-174`) setting `HarnessOnly: true`. `internal/mcp/tools_test.go:441-470` (`TestRolesMatchTheSpecTable`) asserts the exact tool list and `HarnessOnly` flags. |
| Where room message kinds are folded for UI / CLI | `internal/summary/summary.go:369-386` (notes come from `KindProgress`), `internal/roomview/changes.go:166-181` (milestones come from `KindProgress`), `web/src/summary.ts:179` (timeline filter lists allowed `kind` values explicitly). |
| Where the factory enables checks and builds reviewer briefs | `internal/factory/reconciler/implement.go:272-286` (`withChecks` checks `s.Role != "implementer" && s.Role != "reviewer" && s.Role != "tester"`), `internal/factory/reconciler/team.go:156-185` (`startReviewOnly` -> `ForeignReviewerBrief`) and `:193-221` (`startVerifier` -> `ReviewerBriefWithLessons`), `internal/factory/reconciler/text.go:1303-1342` (`ReviewerBrief`, `ReviewerBriefWithLessons`, `ForeignReviewerBrief`, `reviewerRules`), `internal/factory/reconciler/stepup.go:275-301` (`lastJudgeMessage` implementer-chain filter). |
| Existing tests that assert old behaviour | `internal/factory/reconciler/checks_test.go:21-53` (`reviewer` in `on`), `images/maku-harness/tests/test_agent_run_checks.py:54-60` (old `CHECKS_RULES`) and `:113-119` (agent file stands). |

## Decisions & Interpretations of the spec

1. **A1 (Harness-only result — accepted):** `final_checks` never accepts a result file written by the agent; it always executes `agent-checks --json` over its own undumpable pipe. `checks_note` drops the `by_agent` parameter / `"(the agent's own run)"` suffix.
2. **A2 (Ad-hoc implementer runs — accepted):** `CHECKS_RULES["implementer"]` tells the model not to run the whole suite before pushing because the harness runs it at the end and hands back one fix round; `agent-checks --step NAME` remains available at will.
3. **A3 (Fix round bounds — accepted):** One fix round per run, boxed by `box_for(deadline, clock)`. If `box_for` returns `None`, no fix round is started and the red result is published as round 1. If the fix round finishes with `HEAD` unchanged, `agent-checks` is not re-run and round 1's result is published. `skip` never triggers a fix round.
4. **A4 (`definedBy` disables selection — accepted):** When `touched(base, decl["definedBy"])` is non-empty, all steps are selected regardless of `paths`.
5. **A5 (Tester unchanged — accepted):** `withChecks` keeps `Checks: true` and `EgressProfiles` for `implementer` and `tester`, and disables them for `reviewer`.
6. **A6 & Judged-run ordering (owner sign-off recommended before execution):** Today `final_checks` runs in `main()` *after* `drive()` (`agent_run.py:2612`), and the judge reads GitHub CI checks, not `agent-checks`. Placing sandbox checks + the single fix round **inside `drive()`** (right after `hold_round` passes, before `evidence()` / `ask_judge()`, tracked by `checked_head` and `checks_fixed` without incrementing `state.sent`) ensures: (a) a fix round's new head is verified by `hold_round` and judged by the completion judge, (b) the fix round's `poll` inherits `BoxSpent` and `Stalled` enforcement, (c) if the judge later sends a continuation that moves `HEAD`, checks run once on that new head (with no second fix round) so the newest `checks_result` matches the final PR head, and (d) `main()` skips `final_checks` if `HEAD` was already checked in `drive()`. On unjudged runs (`policy` is `None` or `judge_model` is `None`), `final_checks` runs once at conversation end with its own single boxed fix round.
7. **A7 (`paths` regex syntax — accepted):** Each entry in `paths` must be a non-empty string that compiles with `re.compile`; invalid entries raise `Undeclared`. Docs specify the RE2 subset (matching `allowedFiles`). Steps count is also capped at 32 in `validate(doc)` to match `room_checks`.
8. **A8 (All-skip result — accepted):** When no step is selected, `agent-checks` still emits a result with every step `result: "skip"`, `reason: "not selected"`, `seconds: 0`, and `room_checks` publishes it. The reviewer's brief explicitly notes when every step was skipped ("no sandbox step covered this diff").
9. **Room UI / CLI single-event visibility:** To honour "the room shows one event, not two", `KindChecksResult` carries the 280-character `checks_note` in `MessagePayload.Text`, and `internal/summary/summary.go`, `internal/roomview/changes.go`, and `web/src/summary.ts` treat `KindChecksResult` alongside `KindProgress` for notes/milestones/timeline display.
10. **Skipped-run `room_checks` fields:** When `skipped` is set (`deadline`, `no result`, `unreadable result`), `steps` is empty, `round` is `1` or `2`, `tree` and `declaration` may be empty if unavailable, and `text` carries the `checks_note` summary line.

---

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `images/maku-harness/agent_checks.py` | Modify | `paths` schema validation (max 32 steps), `changed_paths()`, step selection + `--all` + `definedBy` override, exit-77 `skip`, `tree` SHA, capped `tail` in `--json` record, `stopOnFailure`/`missingTools` ignore `skip` |
| `images/maku-harness/tests/test_agent_checks.py` | Modify | Tests for `paths`, selection, uncommitted files, `definedBy`, `--all`, exit 77 (with/without output), `stopOnFailure` on skip, `tree`, `--json` tails |
| `internal/envelope/checks.go` | Create | `KindChecksResult`, `ChecksResult`, `ChecksStep`, caps, `Validate()` |
| `internal/envelope/checks_test.go` | Create | Table-driven validation tests for `ChecksResult` |
| `internal/envelope/payloads.go` | Modify | Add `KindChecksResult` constant and `ChecksResult *ChecksResult` field on `MessagePayload` |
| `internal/mcp/tools.go` | Modify | Add `room_checks` tool (`Roles: ["implementer"]`, `HarnessOnly: true`), schema, validation, `MaxPayload` guard |
| `internal/mcp/checks_test.go` | Create | Tests for `room_checks`: harness-only listing/call, valid & skipped payloads, unknown fields, oversize tails, invalid results |
| `internal/mcp/tools_test.go` | Modify | Add `room_checks` to `TestRolesMatchTheSpecTable` |
| `internal/summary/summary.go` | Modify | Fold `KindChecksResult` into `st.Notes` |
| `internal/summary/summary_test.go` | Modify | Assert `KindChecksResult` appears in summary notes |
| `internal/roomview/changes.go` | Modify | Emit `kindNote` milestone for `KindChecksResult` |
| `internal/roomview/changes_test.go` | Modify | Assert `KindChecksResult` appears in roomview milestones |
| `web/src/summary.ts` | Modify | Allow `kind === "checks_result"` in timeline message filter |
| `web/src/summary.test.ts` | Modify | Assert `checks_result` event is kept in timeline |
| `internal/humanapi/ui/dist/` | Regenerate | Built web bundle (`task ui:build`) |
| `images/maku-harness/agent_run.py` | Modify | Update `CHECKS_RULES`, remove agent-file reuse, add `ProgressNotes.checks()` with fallback, add fenced fix-round prompt & bounded single fix round in `drive()` and `final_checks()` |
| `images/maku-harness/tests/test_agent_run_checks.py` | Modify | Update rules/agent-file tests; add fix-round, unchanged-head, no-box, skip, judged-run ordering, and `room_checks` fallback tests |
| `internal/factory/reconciler/implement.go` | Modify | Remove `"reviewer"` from `withChecks` |
| `internal/factory/reconciler/checks_test.go` | Modify | Move `reviewer` from `on` to `off` in `TestASwitchedOnClassChecksItsPublicImplementerAndReviewer` |
| `internal/factory/reconciler/checks_brief.go` | Create | `lastChecksResult` (implementer-chain room query), `sandboxChecksBlock` (`CHECKS-DATA-<nonce>` formatter, stale/missing/all-skip/foreign/checks-off states, tail defanging) |
| `internal/factory/reconciler/text.go` | Modify | Update `reviewerRules`, wire `sandboxChecksBlock` into `ReviewerBriefWithLessons` and `ForeignReviewerBrief` |
| `internal/factory/reconciler/team.go` | Modify | Query `lastChecksResult` in `startVerifier` and pass to reviewer brief |
| `internal/factory/reconciler/reviewer_brief_test.go` | Modify | Tests for matching result, all-skip, failed tail + fence defanging, `definitionTouched`, stale head, missing result, checks off, foreign PR |
| `website/content/docs/use/make-a-repository-ready.md` | Modify | Document `paths` and exit code 77 |
| `website/content/docs/use/onboard-a-repository.md` | Modify | Document `paths` and exit code 77 in declaration reference |
| `website/content/docs/concepts/factory.md` | Modify | Update who runs checks (harness once per implementer head, reviewer reads brief + CI) |
| `website/content/docs/operate/upgrading.md` | Modify | Document behaviour change (no mode switch, backwards-compatible declarations, reviewer toolchain removed) |

---

## Task 1: `agent_checks.py` — `paths` selection, `--all`, exit-77 `skip`, `tree`, and `--json` tails

**Files:**
- Modify: `images/maku-harness/agent_checks.py`
- Test: `images/maku-harness/tests/test_agent_checks.py`

**Interfaces:**
- Consumes: `.github/agent-checks.yaml` on `DEFAULT_BRANCH`, `git` diff/merge-base/rev-parse.
- Produces: `validate(doc)` accepting optional `paths: list[str]` (compiled regexes, max 32 steps); `changed_paths(base) -> set[str]`; `step_selected(step, paths_changed, all_steps, def_touched) -> bool`; `checks(..., run_all=False)` emitting `tree`, exit-77 `skip` (last non-empty line cut at 200 chars), and capped `tail` on `fail`/`timeout` steps when `emit=True`; `--all` CLI flag.

- [ ] **Step 1: Write failing tests in `images/maku-harness/tests/test_agent_checks.py`.**

Add test methods covering:
1. `validate`: accepts `paths: ['^observability/.+\\.ya?ml$']`; refuses non-list `paths`, empty string entry, non-string entry, uncompilable regex (`'['`), and >32 steps.
2. Step selection: committed diff against merge-base selects matching step and marks non-matching step `result: "skip"`, `reason: "not selected"`, `seconds: 0` without starting its command; uncommitted tracked change selects matching step; `--all` runs all steps regardless of `paths`; changing a `definedBy` path disables selection and runs all steps; a step with no `paths` always runs.
3. Exit code 77: a step exiting 77 produces `result: "skip"`, `tail: []`, `reason` equal to the last non-empty output line (truncated to 200 chars), does NOT trigger `stopOnFailure`, is NOT overwritten by `missingTools` (`"toolchain incomplete"`), and leaves `agent-checks` exit code `0`. A step exiting 77 with no output produces `result: "skip"` and `reason: ""`.
4. All steps skipped: exits `0`, emits every step as `skip` with `reason: "not selected"`.
5. `--json` output: includes 40-hex `tree` (`git rev-parse HEAD^{tree}`), keeps `tail` (capped at `TAIL_LINES` lines per step and `SUMMARY_CAP` chars total) on `fail`/`timeout` steps only, and omits `tail` on `pass`/`skip` steps.

- [ ] **Step 2: Run the new tests and see them fail.**

```bash
python3 -m unittest images/maku-harness/tests/test_agent_checks.py -v
```

Expected: failures on `paths` unknown key, `--all` unrecognized argument, exit 77 reported as `fail`, `tree` missing, and `tail` stripped from `--json`.

- [ ] **Step 3: Implement the changes in `images/maku-harness/agent_checks.py`.**

Key edits:
1. Add constants: `MAX_STEPS = 32`, `SKIP_EXIT = 77`, `REASON_CAP = 200`.
2. In `validate(doc)` (`:123-135`):
   - Enforce `1 <= len(steps) <= MAX_STEPS`.
   - Allow `"paths"` in step keys: `{"name", "run", "ci", "timeoutMinutes", "stopOnFailure", "paths"}`.
   - When `"paths"` is present: require `isinstance(p, list) and all(isinstance(x, str) and x for x in p)` and compile each with `re.compile(x)` (catching `re.error` -> `raise Undeclared(...)`).
3. Extract `changed_paths(base: str) -> set[str]` from `touched(base, defined_by)` (`:366-370`):
   ```python
   def changed_paths(base: str) -> set[str]:
       """Paths changed since merge-base(base, HEAD), plus uncommitted tracked changes."""
       fork = git("merge-base", base, "HEAD").stdout.strip() or base
       return set(git("diff", "--no-ext-diff", "--no-textconv", "--name-only", fork, "HEAD").stdout.split()) | changed()
   ```
   Rewrite `touched(base, defined_by)` to filter `changed_paths(base)`.
4. Add `step_selected(step: dict, paths: set[str], run_all: bool, def_touched: bool) -> bool`:
   - Return `True` if `run_all` or `def_touched` or not `step.get("paths")`.
   - Otherwise return `any(re.search(pat, p) for pat in step["paths"] for p in paths)`.
5. In `run_step()` (`:355-358`):
   - Map `ended == "timeout"` -> `"timeout"`, `returncode == 0` -> `"pass"`, `returncode == SKIP_EXIT` -> `"skip"`, else `"fail"`.
   - For `"skip"`: find last non-empty stripped line in `tail` (if any), cut to `REASON_CAP`, set `"reason": reason` (when non-empty), and set `"tail": []`.
   - Keep `"tail": list(tail)` only when `result in ("fail", "timeout")`.
6. Add helper `_cap_tails(results: list[dict]) -> list[dict]` for `--json` output:
   - Copy each step; for `result in ("fail", "timeout")`, keep at most `TAIL_LINES` lines and share `SUMMARY_CAP` characters evenly across failed steps (trimming from the start of a tail so the end is preserved, matching `summary()`). For `pass`/`skip`, omit `tail`.
7. In `checks(..., run_all: bool = False)` (`:412-454`):
   - Compute `tree = git("rev-parse", "HEAD^{tree}").stdout.strip()`, `paths = changed_paths(base)`, `def_touched = touched(base, decl["definedBy"])`.
   - Inside the step loop: before running `s`, if `only is None` and not `step_selected(s, paths, run_all, bool(def_touched))`, append `{"name": s["name"], "ci": s["ci"], "result": "skip", "seconds": 0, "exit": None, "tail": [], "reason": "not selected"}` and `continue`.
   - Guard `missing` reason and `stopOnFailure` with `r["result"] in ("fail", "timeout")` (NOT `!= "pass"`).
   - Add `"tree": tree` to `res`.
   - When `emit=True`: emit `{**res, "steps": _cap_tails(results)}`. When `emit=False`: keep stripping `tail` from the `.json` file as today.
8. In `main()` (`:458-505`): add `--all` (`action="store_true"`, `"run every step, ignoring paths"`) and pass `run_all=args.all` to `checks(...)`.

- [ ] **Step 4: Re-run `test_agent_checks.py` and verify all pass.**

```bash
python3 -m unittest images/maku-harness/tests/test_agent_checks.py -v
```

Expected: all tests pass.

---

## Task 2: `internal/envelope` — `KindChecksResult` and `ChecksResult`

**Files:**
- Create: `internal/envelope/checks.go`
- Create: `internal/envelope/checks_test.go`
- Modify: `internal/envelope/payloads.go`

**Interfaces:**
- Consumes: `envelope.MessageKind`, `envelope.MessagePayload` (`internal/envelope/payloads.go:17, 69`).
- Produces: `const KindChecksResult MessageKind = "checks_result"`; `type ChecksResult struct`, `type ChecksStep struct`; `func (r ChecksResult) Validate() error`; `MessagePayload.ChecksResult *ChecksResult`.

- [ ] **Step 1: Write failing tests in `internal/envelope/checks_test.go`.**

```go
// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChecksResultValidate(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tree := strings.Repeat("b", 40)
	decl := strings.Repeat("c", 40)
	good := ChecksResult{
		Head:        sha,
		Tree:        tree,
		Declaration: decl,
		Round:       1,
		Seconds:     12.5,
		Steps: []ChecksStep{
			{Name: "kustomize-build", CI: "validate / kustomize", Result: "pass", Seconds: 10.2},
			{Name: "docs-links", CI: "docs / links", Result: "skip", Seconds: 0, Reason: "not selected"},
			{Name: "vmrule-tests", CI: "validate / vmrules", Result: "fail", Seconds: 2.3, Tail: []string{"boom"}},
		},
	}
	for name, mut := range map[string]struct {
		fn      func(*ChecksResult)
		wantErr bool
	}{
		"valid run":                      {func(*ChecksResult) {}, false},
		"valid round 2":                  {func(r *ChecksResult) { r.Round = 2 }, false},
		"valid skipped run":              {func(r *ChecksResult) { *r = ChecksResult{Head: sha, Round: 1, Skipped: "deadline"} }, false},
		"bad head sha":                   {func(r *ChecksResult) { r.Head = "abc" }, true},
		"bad tree sha on non-skipped":    {func(r *ChecksResult) { r.Tree = "abc" }, true},
		"bad declaration on non-skipped": {func(r *ChecksResult) { r.Declaration = "" }, true},
		"round 0 rejected":               {func(r *ChecksResult) { r.Round = 0 }, true},
		"round 3 rejected":               {func(r *ChecksResult) { r.Round = 3 }, true},
		"negative seconds rejected":      {func(r *ChecksResult) { r.Seconds = -1 }, true},
		"unknown skipped reason":         {func(r *ChecksResult) { *r = ChecksResult{Head: sha, Round: 1, Skipped: "other"} }, true},
		"skipped with steps rejected":    {func(r *ChecksResult) { r.Skipped = "deadline" }, true},
		"too many steps":                 {func(r *ChecksResult) { r.Steps = make([]ChecksStep, 33) }, true},
		"invalid step result":            {func(r *ChecksResult) { r.Steps[0].Result = "error" }, true},
		"invalid step name":              {func(r *ChecksResult) { r.Steps[0].Name = "BAD_NAME" }, true},
		"duplicate step name":            {func(r *ChecksResult) { r.Steps[1].Name = r.Steps[0].Name }, true},
		"tail on pass rejected":          {func(r *ChecksResult) { r.Steps[0].Tail = []string{"x"} }, true},
		"tail on skip rejected":          {func(r *ChecksResult) { r.Steps[1].Tail = []string{"x"} }, true},
		"tail over 60 lines rejected":    {func(r *ChecksResult) { r.Steps[2].Tail = make([]string, 61) }, true},
		"tail over 8000 chars rejected":  {func(r *ChecksResult) { r.Steps[2].Tail = []string{strings.Repeat("x", 8001)} }, true},
		"reason over 200 chars rejected": {func(r *ChecksResult) { r.Steps[1].Reason = strings.Repeat("r", 201) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := good
			r.Steps = append([]ChecksStep(nil), good.Steps...)
			mut.fn(&r)
			err := r.Validate()
			if (err != nil) != mut.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, mut.wantErr)
			}
		})
	}
	b, err := json.Marshal(MessagePayload{Kind: KindChecksResult, Text: "ok", Delivery: DeliveryNone, ChecksResult: &good})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got MessagePayload
	if err := json.Unmarshal(b, &got); err != nil || got.ChecksResult == nil || got.ChecksResult.Head != sha {
		t.Fatalf("roundtrip: %v %+v", err, got)
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/envelope -run TestChecksResultValidate -race -count=1
```

Expected: compile error (`undefined: ChecksResult`, `undefined: KindChecksResult`).

- [ ] **Step 3: Implement `internal/envelope/checks.go` and update `internal/envelope/payloads.go`.**

In `internal/envelope/payloads.go`:
- Add `KindChecksResult MessageKind = "checks_result"` next to `KindJudgeVerdict` (`:28`).
- Add `ChecksResult *ChecksResult `json:"checksResult,omitempty"`` on `MessagePayload` (`:85`, distinct from `Checks string`).

In `internal/envelope/checks.go`:
- Define `ChecksResult` with fields: `Head`, `Tree`, `Declaration`, `Round` (`int`), `Seconds` (`float64`), `Skipped` (`string`, `omitempty`), `Steps` (`[]ChecksStep`, `omitempty`), `DefinitionTouched`, `ChangedByChecks`, `MissingTools` (`[]string`, `omitempty`).
- Define `ChecksStep` with fields: `Name`, `CI`, `Result`, `Seconds` (`float64`), `Reason` (`string`, `omitempty`), `Tail` (`[]string`, `omitempty`).
- Enforce constants: `ChecksMaxSteps = 32`, `ChecksMaxTailLines = 60`, `ChecksMaxTailChars = 8000`, `ChecksMaxReasonChars = 200`, `ChecksMaxListItems = 64`, `ChecksMaxListItemBytes = 256`, valid `Skipped` in `{"deadline", "no result", "unreadable result"}`, valid `Result` in `{"pass", "fail", "timeout", "skip"}`, `stepNameRE = ^[a-z0-9][a-z0-9-]{0,39}$`, `sha40RE = ^[0-9a-f]{40}$`.
- Enforce: `Head` always 40 hex; `Round` 1 or 2; `Seconds >= 0` and finite (`!math.IsNaN`, `!math.IsInf`); if `Skipped != ""` then `Skipped` in allowed set, `len(Steps) == 0`, `Tree`/`Declaration` either empty or 40 hex; if `Skipped == ""` then `Tree` and `Declaration` are 40 hex, `len(Steps) <= 32`, unique valid step names, `Tail` only on `fail`/`timeout`, total tail chars across all steps `<= 8000`, per-step tail lines `<= 60`, `Reason` `<= 200` runes, and bounded list items for `DefinitionTouched`, `ChangedByChecks`, `MissingTools`.

- [ ] **Step 4: Run tests and verify pass.**

```bash
go test ./internal/envelope -race -count=1
```

---

## Task 3: `internal/mcp` — Harness-only `room_checks` tool

**Files:**
- Modify: `internal/mcp/tools.go`
- Create: `internal/mcp/checks_test.go`
- Modify: `internal/mcp/tools_test.go`

**Interfaces:**
- Consumes: `envelope.KindChecksResult`, `envelope.ChecksResult`, `envelope.ChecksResult.Validate()`, `mcpwire.DecodeArgs`, `appendAs` (`internal/mcp/tools.go:67`).
- Produces: `room_checks` tool in `RoomTools` (`Roles: []string{"implementer"}`, `Action: policy.Chat`, `HarnessOnly: true`, closed schema `additionalProperties: false`).

- [ ] **Step 1: Write failing tests in `internal/mcp/checks_test.go` and update `internal/mcp/tools_test.go:451`.**

Test cases in `internal/mcp/checks_test.go`:
1. `tools/list` without `X-Agent-Harness: 1` does NOT list `room_checks`; `tools/call` returns `not_permitted`.
2. `tools/list` with `X-Agent-Harness: 1` for an `implementer` lists `room_checks`; for a `reviewer` it does NOT.
3. Valid `room_checks` call (passing + skipped + failed with tail) appends an `envelope.Message` with `Kind: KindChecksResult`, `Text` set to the 280-char summary line, `ChecksResult` populated, `Delivery: DeliveryNone`, and redacts secrets in `tail`.
4. Valid skipped `room_checks` call (`skipped: "deadline"`) appends cleanly.
5. Refuses: unknown top-level field, unknown step field, missing/invalid `text` (empty, multiline, >280 runes, control chars), invalid `result` (outside the closed four), tail on a `pass` step, oversize tail (>8000 chars or >60 lines), >32 steps, bad `head` SHA, or payload exceeding `envelope.MaxPayload`.

Update `internal/mcp/tools_test.go:446-459` (`TestRolesMatchTheSpecTable`) to include `"room_checks": {[]string{"implementer"}, policy.Chat}` and `t2.Name == "room_checks"` in the `HarnessOnly` check.

- [ ] **Step 2: Run tests and see them fail.**

```bash
go test ./internal/mcp -run "TestRoomChecks|TestRolesMatchTheSpecTable" -race -count=1
```

Expected: failure (`room_checks` not found).

- [ ] **Step 3: Implement `room_checks` in `internal/mcp/tools.go`.**

Add `room_checks` beside `room_judge` (`internal/mcp/tools.go:161`):
- `Name: "room_checks"`, `Roles: []string{"implementer"}`, `Action: policy.Chat`, `HarnessOnly: true`.
- Closed JSON `InputSchema` (`additionalProperties: false` on top-level and `steps.items`) matching `text` + `envelope.ChecksResult` fields.
- Decode into struct embedding `envelope.ChecksResult` + `Text string` via `mcpwire.DecodeArgs` (which uses `DisallowUnknownFields`).
- Validate `text(a.Text, envelope.MaxHumanMessage) && utf8.RuneCountInString(a.Text) <= envelope.MaxProgressNote && !strings.ContainsAny(a.Text, "\n\r")`.
- Validate `a.ChecksResult.Validate()`.
- Build `p := envelope.MessagePayload{Kind: envelope.KindChecksResult, Text: a.Text, ChecksResult: &a.ChecksResult, Delivery: envelope.DeliveryNone}`.
- Guard `len(envelope.Must(p)) <= envelope.MaxPayload` before calling `appendAs(ctx, c, envelope.Message, p)`.

- [ ] **Step 4: Run `internal/mcp` tests.**

```bash
go test ./internal/mcp -race -count=1
```

---

## Task 4: Room UI, summary, and CLI visibility for `KindChecksResult`

**Files:**
- Modify: `internal/summary/summary.go`, `internal/summary/summary_test.go`
- Modify: `internal/roomview/changes.go`, `internal/roomview/changes_test.go`
- Modify: `web/src/summary.ts`, `web/src/summary.test.ts`
- Regenerate: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `envelope.KindChecksResult` (`internal/envelope/payloads.go`).
- Produces: `KindChecksResult` messages folded as notes in `summary.State.Notes`, `roomview.Milestone` (`kindNote`), and kept in the web UI timeline filter.

- [ ] **Step 1: Write failing tests in `summary_test.go`, `changes_test.go`, and `web/src/summary.test.ts`.**

Assert that an `envelope.Message` with `Kind: KindChecksResult` and `Text: "Harness (implementer): checks on aaaa...: 2 pass, 1 skip."` appears in:
- `summary.Fold` -> `st.Notes`
- `roomview.Changes` -> `kindNote` milestone
- `web/src/summary.ts` timeline filter

- [ ] **Step 2: Run the failing tests.**

```bash
go test ./internal/summary ./internal/roomview -race -count=1
npm --prefix web test -- summary.test.ts
```

- [ ] **Step 3: Implement the three one-line additions and rebuild the UI bundle.**

- `internal/summary/summary.go:370`: `case envelope.KindProgress, envelope.KindChecksResult:`
- `internal/roomview/changes.go:167`: `case envelope.KindProgress, envelope.KindChecksResult:`
- `web/src/summary.ts:179`: add `|| kind === "checks_result"`
- Rebuild bundle: `task ui:build`

- [ ] **Step 4: Verify Go + UI tests and bundle check.**

```bash
go test ./internal/summary ./internal/roomview -race -count=1
task ui:test
task ui:check
```

---

## Task 5: `agent_run.py` — harness-owned checks, single fix round, judged-run ordering, and `room_checks` publication

**Files:**
- Modify: `images/maku-harness/agent_run.py`
- Modify: `images/maku-harness/tests/test_agent_run_checks.py`

**Interfaces:**
- Consumes: `agent-checks --json` (Task 1), `room_checks` MCP tool (Task 3), `ProgressNotes.harness_call` (`:719`), `box_for` (`:1610`), `continue_conversation`, `poll`, `drive` (`:2095`).
- Produces: updated `CHECKS_RULES` (implementer only), `ProgressNotes.checks(res, text, round_num)` with fallback to `post_once(notes, text)`, `checks_continuation(res, fence, minutes)`, `run_checks_once(...)` / `final_checks(...)` with single boxed fix round, and `drive()` calling checks + fix round after `hold_round` and before `ask_judge()` (A6).

- [ ] **Step 1: Write/update failing tests in `images/maku-harness/tests/test_agent_run_checks.py`.**

1. Update `RuleTest.test_the_rule_is_the_roles_and_only_on_a_check_enabled_run_that_declares`:
   - Implementer rule states the harness runs checks when you finish and hands back a failure once; do not run the whole suite yourself; `agent-checks --step NAME` runs one step.
   - Reviewer rule is `""` (removed, D4).
2. Replace `test_the_agents_full_clean_result_for_the_head_stands` with `test_the_agents_file_never_stands`: even when a valid clean result file exists at `CHECKS_DIR/<head>.json`, the harness still invokes `agent-checks --json` and publishes its own result (A1).
3. Add `FixRoundTest`:
   - Failing step + box available -> sends one fenced continuation (`CHECKS-FIX-<nonce>`) containing failed step names and tails (with fence defanged), polls, re-runs `agent-checks --json` on new `HEAD`, publishes round 2 via `room_checks` (and does NOT start a second fix round even if round 2 still fails).
   - Failing step + `box_for` returns `None` -> no continuation, publishes round 1 red result.
   - Fix round ends with `HEAD` unchanged -> no second `agent-checks` run, publishes round 1 result.
   - Only `skip` steps (no `fail`/`timeout`) -> no fix round, publishes round 1 result.
4. Add `RoomChecksPublishTest`:
   - Calls `notes.checks(...)` -> invokes `harness_call("room_checks", ...)` with `text`, `head`, `tree`, `declaration`, `round`, `seconds`, `steps` (with failed tails), `definitionTouched`, `changedByChecks`, `missingTools`.
   - When `room_checks` is not exposed (`RuntimeError("room_checks is not exposed to this run")`), falls back to `post_once(notes, text)` and logs to stderr without failing the run (D7 compatibility).
5. Add `JudgedRunChecksOrderTest`:
   - In `drive()` with `policy.judge_model` set and `decl` provided: `hold_round` runs -> `agent-checks` runs -> on red, fix round runs (does NOT increment `state.sent`) -> `hold_round` re-runs -> `agent-checks` runs on new `HEAD` -> `room_checks` publishes -> `ask_judge()` runs on the fixed head.
   - When `drive()` already checked `HEAD`, `main()` does not run `final_checks` a second time.

- [ ] **Step 2: Run the tests and see them fail.**

```bash
python3 -m unittest images/maku-harness/tests/test_agent_run_checks.py -v
```

- [ ] **Step 3: Implement the changes in `images/maku-harness/agent_run.py`.**

1. Update `CHECKS_RULES` (`:756-761`):
   ```python
   CHECKS_RULES = {
       "implementer": "When you finish, the harness runs the repository's checks on your head and hands you any failure once. "
                      "Do not run the whole suite yourself before pushing; `agent-checks --step NAME` runs one step when you want to test a fix. "
                      "It runs the CI's fast subset; the CI stays the judge.",
   }
   ```
2. Update `checks_note(role: str, res: dict) -> str` (`:1124`): remove `by_agent` parameter and `"(the agent's own run)"`.
3. Add `ProgressNotes.checks(self, payload: dict) -> bool` beside `judge()` (`:745`):
   - Calls `self.harness_call("room_checks", payload)` and returns `True`.
   - On `Exception`, logs `"agent-run: room_checks not posted: %s"` to stderr and returns `False` so the caller degrades to `post_once(notes, text)`.
4. Add `checks_continuation(res: dict, fence: str, minutes: int | None) -> str`:
   - Formats failed/timed-out steps' names and tails between two `fence` (`CHECKS-FIX-<hex>`) lines, stripping `fence` from untrusted tail lines, naming the time box (`loop_policy._box(minutes)`), and instructing the model to fix, commit, push, and finish.
5. Refactor `final_checks` into:
   - `_execute_checks(env, decl, start_span, started, clock) -> dict`: always runs `_run_tool(decl, head, timeout)` (never trusts an agent file; moves any existing `<head>.json` aside to `<head>.agent.json`), handles `deadline` / `unreadable result`, publishes `<head>.json` locally, emits `CHECKS_SPAN`.
   - `_publish_checks(env, res, round_num, notes) -> None`: builds `checks_note`, prints log line, builds `room_checks` payload, calls `notes.checks(payload)` and falls back to `post_once(notes, text)` if it returns `False`.
   - `final_checks(env, decl, notes=None, start_span=None, started=0.0, clock=time.monotonic, cid=None, steps=None, deadline=None, already_checked_head=None)`:
     - Returns `None` if `not decl or env.get("ROLE") != "implementer"`.
     - If `already_checked_head == head`: returns `None` (already run & published in `drive()`).
     - Runs `_execute_checks(...)` as round 1.
     - If failed/timeout AND `cid` is provided AND `box_for(deadline, clock)` returns `seconds`: sends `checks_continuation`, polls with a box timer (interrupt + settle on `BoxSpent`), and if `head()` moved, runs `_execute_checks(...)` once more as round 2.
     - Calls `_publish_checks(env, res, round_num, notes)` and returns `res`.
6. Wire into `drive()` (`:2095-2145`):
   - Accept optional `decl=None, start_span=None, started=0.0`.
   - Track `checked_head = None` and `checks_fixed = False`.
   - After `hold_round` passes (`code == 0`), when `decl and env.get("ROLE") == "implementer"` and `head() != checked_head`:
     - Run `_execute_checks(...)`; `round_num = 2 if checks_fixed else 1`.
     - If any step is `fail`/`timeout` and `not checks_fixed`:
       - Compute `seconds = box_for(deadline, clock)`.
       - If `seconds is not None`: set `checks_fixed = True`, `fix_before = head()`, send `checks_continuation`, `boxed(seconds, "sandbox checks failed")`, and `continue` (no `state.sent` increment!).
     - Otherwise (passed, or `checks_fixed`, or no box): set `checked_head = head()`, call `_publish_checks(env, res, round_num, notes)`, and proceed to `ask_judge()`.
   - Also handle the case where `checks_fixed` is `True` and the fix round ended with `head() == fix_before`: publish the saved round-1 result without re-running `agent-checks`!
   - Return `checked_head` (or store on a small dict/out param) so `main()` passes `already_checked_head` to `final_checks(...)`.

- [ ] **Step 4: Run all harness Python tests.**

```bash
python3 -m unittest discover -s images/maku-harness/tests -p 'test_*.py'
```

Expected: all pass.

---

## Task 6: `internal/factory/reconciler` — Disable checks and check egress on reviewer runs (D4)

**Files:**
- Modify: `internal/factory/reconciler/implement.go`
- Modify: `internal/factory/reconciler/checks_test.go`

**Interfaces:**
- Consumes: `(*Reconciler).withChecks` (`internal/factory/reconciler/implement.go:272`).
- Produces: `s.Checks = false`, `s.EgressProfiles = nil` for `s.Role == "reviewer"`; unchanged for `"implementer"` and `"tester"`.

- [ ] **Step 1: Update `internal/factory/reconciler/checks_test.go:21-53` so `reviewer` is asserted in `off`, not `on`.**

Move `g.r.verifierSpec(g.r.Cfg.Current(), task("checked", "public"), "reviewer")` from `on` to `off` (and update the test comment/name to reflect implementer and tester only).

- [ ] **Step 2: Run the test and see it fail.**

```bash
go test ./internal/factory/reconciler -run TestASwitchedOnClassChecks -race -count=1
```

Expected: failure (`reviewer public: spec.loop written on a run without checks`).

- [ ] **Step 3: Update `withChecks` in `internal/factory/reconciler/implement.go:269-277`.**

Change:
```go
if !r.checksOn(cfg, t) || t.Spec.DataClass != "public" || (s.Role != "implementer" && s.Role != "tester") {
	s.Checks, s.EgressProfiles = false, nil
	return
}
```
Update the doc comment above `withChecks` to state "public implementer or tester run".

- [ ] **Step 4: Run tests and verify pass.**

```bash
go test ./internal/factory/reconciler -run "TestASwitchedOnClassChecks|TestChecksJoin|TestTheRepositorysRuntime" -race -count=1
```

---

## Task 7: `internal/factory/reconciler` — Read `checks_result` and render fenced `## Sandbox checks` in reviewer briefs

**Files:**
- Create: `internal/factory/reconciler/checks_brief.go`
- Modify: `internal/factory/reconciler/text.go`
- Modify: `internal/factory/reconciler/team.go`
- Modify: `internal/factory/reconciler/reviewer_brief_test.go`

**Interfaces:**
- Consumes: `envelope.KindChecksResult`, `envelope.ChecksResult` (Task 2), `(*Reconciler).roomTail` (same implementer-chain filter as `lastJudgeMessage`, `stepup.go:275-301`), `scopeDefang` / `clean` (`text.go:1293`).
- Produces:
  - `type SandboxChecks struct { Result *envelope.ChecksResult; Cause string }`
  - `func (r *Reconciler) sandboxChecksFor(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, headSHA string) SandboxChecks`
  - `func sandboxChecksBlock(sc SandboxChecks, sha, nonce string) string`
  - Updated `ReviewerBriefWithChecks` (keeping `ReviewerBrief` and `ReviewerBriefWithLessons` backwards-compatible for callers/tests, or threading `SandboxChecks` cleanly) and `ForeignReviewerBrief`.
  - Updated `reviewerRules` (`text.go:1335`).

- [ ] **Step 1: Write failing tests in `internal/factory/reconciler/reviewer_brief_test.go`.**

Test cases:
1. Matching `checks_result` on `pr.HeadSHA`: renders `## Sandbox checks`, `CHECKS-DATA-<nonce>` fence, one aligned line per step (`pass`/`fail`/`timeout`/`skip`, name, seconds, `(ci: ...)` or reason), failed step tails inside the fence, and `definitionTouched` warning when non-empty.
2. All-skip `checks_result` (A8): renders the steps and explicitly states that no sandbox step covered the diff, pointing to CI.
3. Tail fence-breakout defense: a tail or skip reason containing `CHECKS-DATA-<nonce>` or `<nonce>` is defanged (`⟦nonce⟧`) and sanitized with `clean(...)`.
4. No matching result causes:
   - Stale head (implementer published a result for a different SHA -> head moved after the run)
   - Implementer ran with checks on, no `checks_result` in room (run ended before its checks, or older harness image)
   - Skipped run (`Result.Skipped == "deadline"` etc.)
   - Checks disabled for the task (`!checksOn` or non-public)
   - Foreign PR (`ForeignReviewerBrief`)
   All name the cause and state that CI's runs on the head are the check evidence.
5. `reviewerRules` contains the instruction to read the sandbox result and CI runs and not re-run the repository's suite, while keeping `"cite the command you ran and its output, or the check run you read"`.
6. Integration test with `startVerifier` (`team.go`): verifies the reconciler reads only from the newest implementer chain (agent actor, origin client) and ignores forged/human/other-run `checks_result` messages.

- [ ] **Step 2: Run the tests and see them fail.**

```bash
go test ./internal/factory/reconciler -run "TestReviewerBrief|TestTheReviewerBrief|TestSandboxChecks" -race -count=1
```

- [ ] **Step 3: Implement `checks_brief.go`, update `text.go` and `team.go`.**

In `internal/factory/reconciler/checks_brief.go`:
- `sandboxChecksFor(ctx, cfg, t, headSHA)`:
  - If `!r.checksOn(cfg, t) || t.Spec.DataClass != "public"`: return `SandboxChecks{Cause: "checks are off for this task"}`.
  - Find the newest implementer chain in `t.Status.Runs` (identical to `lastJudgeMessage` in `stepup.go:275-290`). If none: return `SandboxChecks{Cause: "no implementer run recorded"}`.
  - Scan `roomTail` for `KindChecksResult` messages from `chain[e.RunID] && e.Origin == OriginClient && e.Actor.Kind == ActorAgent && e.Actor.ID == "agent:"+e.RunID && e.Type == Message`.
  - Pick the newest event whose `p.ChecksResult != nil && p.ChecksResult.Head == headSHA`.
  - If found: return `SandboxChecks{Result: p.ChecksResult}`.
  - If a `checks_result` existed for a different head: return `SandboxChecks{Cause: "the pull request head moved after the implementer's checks"}`.
  - Otherwise: return `SandboxChecks{Cause: "the implementer run recorded no sandbox check result"}`.
- `sandboxChecksBlock(sc SandboxChecks, sha, nonce string) string`:
  - Format `## Sandbox checks` section matching the spec's layout (`CHECKS-DATA-<nonce>`).
  - Defang all untrusted strings (`step.Reason`, `step.Tail`, `DefinitionTouched`, `ChangedByChecks`, `MissingTools`) with `clean(...)` + `strings.ReplaceAll(..., nonce, "⟦nonce⟧")`.
  - Handle `sc.Result == nil`, `sc.Result.Skipped != ""`, all-steps-skipped (A8), and normal results (with `definitionTouched` callout and failed step tails).

In `internal/factory/reconciler/text.go`:
- Update `reviewerRules` (`:1335`): add `"The sandbox result below and the pull request's CI runs are your check evidence; do not re-run the repository's check suite."`
- Update `ReviewerBriefWithLessons` (or add `ReviewerBriefWithChecks` called by `team.go:211` and defaulted by `ReviewerBriefWithLessons`) to include `sandboxChecksBlock(sc, sha, nonce)` in `fit(...)`'s `extra` argument.
- Update `ForeignReviewerBrief` (`:1321`) to include `sandboxChecksBlock(SandboxChecks{Cause: "the factory did not write this pull request"}, pr.HeadSHA, nonce)`.

In `internal/factory/reconciler/team.go:211`:
- Call `checks := r.sandboxChecksFor(ctx, cfg, t, pr.HeadSHA)` and pass `checks` into the reviewer brief builder.

- [ ] **Step 4: Run reconciler tests.**

```bash
go test ./internal/factory/reconciler -race -count=1
```

---

## Task 8: Reader documentation

**Files:**
- Modify: `website/content/docs/use/make-a-repository-ready.md`
- Modify: `website/content/docs/use/onboard-a-repository.md`
- Modify: `website/content/docs/concepts/factory.md`
- Modify: `website/content/docs/operate/upgrading.md`

- [ ] **Step 1: Update the four reader pages.**
  - `make-a-repository-ready.md` and `onboard-a-repository.md`: document optional `paths` (RE2 regexes matched against changed files since merge-base; omitted means always run; `definedBy` changes run every step; `agent-checks --all` runs every step) and exit code `77` (reported as `skip`, last non-empty output line as reason).
  - `concepts/factory.md`: explain that the harness runs selected checks once when an implementer finishes, gives one bounded fix round on failure, publishes the result to the room, and quotes it in the reviewer's brief; reviewers install no check toolchain and rely on the brief + CI.
  - `operate/upgrading.md`: document the outright behaviour change (no mode switch), backwards compatibility with declarations without `paths`, and rolling-upgrade compatibility between broker, factory, and harness images.
  - Follow `task docs` rules: no design IDs (`D1`–`D7`, `A1`–`A8`), no cluster names, no per-row status tags.

- [ ] **Step 2: Run docs and vocabulary checks.**

```bash
task docs
```

---

## Task 9: Final verification

- [ ] **Step 1: Run the full repository quality gate.**

```bash
task check
```

Expected: exit 0 (covers `spdx`, `tidy`, `lint`, `vuln`, `test`, `crd:check`, `chart:check`, `quickstart:check`, `migrations`, `docs`, `names`, `scripts`, `ui:test`, `ui:check`).

- [ ] **Step 2: Run the harness image test suite.**

```bash
task harness:test
```

Expected: exit 0 (`docker build --target test images/maku-harness` passes all Python tests).
