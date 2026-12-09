# Run timings and a latency objective — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Record where every agent run's wall-clock time goes (in the Task status and in Prometheus), show per-run durations on the issue status comment's `Path:` line, alert when small-change `standard` tasks miss the 10m median / 20m p90 latency objective over 7 days, and enforce a CI wall-clock budget on harness overhead in `quickstart-e2e`.

**Architecture:** `agent_run.py` times each harness phase (`boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`), counts harness `agent-checks` runs and conversation steps, and publishes one numeric-only `run_timings` message through a new harness-only MCP tool `room_timings` on `:8090`. When a run ends, the factory reconciler folds that summary into `RunRecord.timings`, sums `StageRecord.seconds`, and emits four run-level Prometheus families (`run_duration_seconds`, `run_phase_seconds`, `run_step_seconds`, `check_runs_total`). Using `Additions + Deletions` added to the existing GraphQL `PullRequest` query and a `PullRequestRef.ReadyAt` latch, the reconciler records `time_to_ready_seconds` once at the A1 instant and `time_to_merge_seconds` once at merge. The status comment renders per-run minutes via `summary.StripWithDurations`, keeping `maku status` and the room page unchanged. The `agent-factory` chart adds 7-day recording rules, `MakuFactorySmallChangeSlow`, and a "Where a run's time goes" panel group; `hack/quickstart/e2e.sh` enforces a CI budget on the harness phases read from the room log.

**Tech Stack:** Go 1.27 (stdlib `testing`, controller-gen), Python 3 (`images/maku-harness`, `unittest`), OpenTelemetry Go metrics (`internal/factory/fmetrics`, `metrics.MakuName`), Helm 4 + `promtool` + `dashboards.py`, Bash (`hack/quickstart/e2e.sh`, `shellcheck`), Hugo docs.

**Spec:** [`docs/superpowers/specs/2026-12-09-run-timings-and-latency-objective-design.md`](../specs/2026-12-09-run-timings-and-latency-objective-design.md) (PR #921). Decisions D1–D4 are fixed; open assumptions A1–A7 and the two open points are resolved below.

## Global Constraints

- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- `task check` must exit 0 at the end (Docker running for store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- No `fmt.Print*`, `log.*`, `slog.Default()` in library code; `ctx context.Context` first; never store a context in a struct; errors wrap with `%w`.
- Injectable clock: `Now func() time.Time`; no `time.Sleep` outside tests.
- Bounded metric labels: every label passes through a closed vocabulary (`oneOf(..., other)`) or strict regex (`modelRE`, `workflowRE`).
- Factory metrics use the Go prefix `agent_factory_`; `metrics.MakuName` renames them to `maku_factory_` on scrape.
- CRD changes regenerate `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/`, and `charts/agent-factory-crds/files/` via `task crd:gen` (`task crd:check` must pass).
- Chart rules and dashboard queries must be pure PromQL (`charts/agent-factory/tests/promql-only.sh`), every alert must have a `promtool` test (`charts/agent-factory/tests/monitoring.sh`), and every dashboard query must parse under `promtool check rules` (`charts/agent-factory/tests/monitoring/dashboards.sh`).
- Reader pages under `website/content/docs` pass `task docs` and `task names`: no design ids (`D1`, `A1`), no cluster names, no per-row status tags, no pre-rebrand names.
- Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| How harness-only MCP tools work | `internal/mcp/tools.go:142` (`room_judge`) and `:164` (`room_integration`) set `HarnessOnly: true`, `Action: policy.Chat`, and append `envelope.Message` with a reserved `MessageKind` and `Delivery: envelope.DeliveryNone`. `internal/mcp/server.go:103` gates listing and calls on `(!t.HarnessOnly \|\| harness)`. `internal/mcp/tools_test.go:451-458` asserts the exact tool roster and `HarnessOnly` flags. |
| Whether `mcp_*` metrics allow `room_timings` | Yes: `internal/metrics/mcp.go:30` validates tool names with `mcpToolRE = ^[a-z][a-z0-9_]{0,63}$`, no hardcoded tool list. |
| Whether `summary.go` ignores unknown `MessageKind` | Yes: `internal/summary/summary.go:369-386` only acts on `KindProgress`, `KindJudgeVerdict`, `KindReviewVerdict`, `KindTaskAmended`. |
| Where `agent_run.py` times phases and posts harness calls | `images/maku-harness/agent_run.py`: `BOOT_SPAN`/`CLONE_SPAN` (`:774`), `INSTALL_SPAN`/`CHECKS_SPAN` (`:768`), `ProgressNotes.harness_call` (`:719`), `final_checks` (`:1213`), `StepLog.steps` (`:1366`), `main()` (`:2511-2663`). `notes` is created at `:2581` (after `boot`/`clone`/`install`), so early failures or `SIGTERM` before `:2581` have `notes is None`. No `fix` phase exists yet. |
| What `RunRecord` and `StageRecord` hold today | `api/factory/v1alpha1/task_types.go:829-843` (`StageRecord`: `Stage`, `Runs`, `MicroUSD`, `Effect`, `Counted`) and `:994-1064` (`RunRecord`: `ID`, `Role`, `Persona`, `Trigger`, `Round`, `Phase`, `Reason`, `Verdict`, `Started`, `Finished`, `Provenance`, etc.). `PullRequestRef` (`:1230-1310`) has `HandedOffAt` (`:1290`) and `MergedAt` (`:1286`), but no `ReadyAt`. |
| What `RunRecord.Started` represents | Claim creation time (`internal/factory/reconciler/implement.go:200-202, 495-498`), not container start. `Finished - Started` therefore includes pod scheduling, image pull, and teardown. |
| Where runs end in the reconciler | `(*Reconciler).finished(ctx, t, run)` (`internal/factory/reconciler/implement.go:948-970`), called from `implementing` (`implement.go:1010`), `reviewing`/`testing` (`team.go:309`), and `integration` (`integration.go:225`). `run` (`runs.Run`) carries `run.Model` (`internal/factory/runs/runs.go:536`), the model alias. |
| Where `StageRecord` is aggregated | `syncStageCosts(t)` in `internal/factory/reconciler/effects.go:77-114` sums `Runs` and `MicroUSD` per stage from `t.Status.Runs`. |
| How PR changed lines are read today | `forge.PR` (`internal/factory/forge/forge.go:200-230`) has no `Additions`/`Deletions`. `(*GitHub).PullRequest` (`internal/factory/forge/github.go:1110-1165`) is a single GraphQL query on `pullRequest` called by `r.readPR` at reviewer approve (`team.go:370`), merge (`merge.go:1303`), and PR polls. Adding `Additions` and `Deletions` there costs zero extra API calls. |
| Where the status comment's `Path:` line is built | `internal/factory/narrate/status.go:59-61` prints `wf.Strip`, populated by `internal/factory/reconciler/status_comment.go:33` via `summary.Strip(fl)`. `fl.Nodes` already carry `StartedAt` and `EndedAt` (`status_comment.go:27`). `summary.Strip` has 5 callers (`status_comment.go`, `facts.go`, `roomview/card.go`, `chat/slack/answers.go`, `humanapi/tasktool.go`). |
| Where monitoring rules, dashboards and tests live | `charts/agent-factory/files/rules/{recording.yaml,factory.yaml}`, `charts/agent-factory/files/dashboards/agent-factory.json` (39 panels, max `id: 70`, max `y: 153`), `charts/agent-factory/tests/{monitoring.sh,promql-only.sh}`, `charts/agent-factory/tests/monitoring/{dashboards.sh,dashboards.py,*.test.yaml}`. |
| How `quickstart-e2e` inspects the room log | `hack/quickstart/e2e.sh:115-117` runs `kubectl -n maku exec rooms-1 -c postgres -- psql -d rooms -tAc ...` against the `events` table after `maku run` succeeds. |

---

## Decisions & Interpretations of the spec

The spec's open assumptions (A1–A7) and two open points are resolved as follows. **Items marked `[owner sign-off]` should be confirmed on PR #921 before executing those tasks:**

1. **Event carrier (open point 1):** `envelope.Message` with `KindRunTimings MessageKind = "run_timings"`, `Delivery: envelope.DeliveryNone`, `Text: ""`, and `Timings *RunTimings` on `MessagePayload`. Matches `room_judge` and `room_integration` (`:8090` MCP tools write `envelope.Message`, not bridge `:8443` `state_changed`).
2. **Pod start (open point 2):** Keep `RunRecord.Started` as claim creation time; do not add a separate pod-start field. `run_duration_seconds` measures `Finished - Started` (including scheduling/image pull), while `run_phase_seconds` measures in-container harness phases; the gap is pod startup/teardown overhead.
3. **A1 (`[owner sign-off]` — "ready for its human" + CRD latch):** Scoped to **PR-bearing tasks** (`t.Status.PullRequest != nil`): recorded once at the earlier of (a) a valid reviewer `approve` on the current PR head (`team.go:390`) or (b) the first entry to `PhaseAwaitingHuman` with a PR (`reconciler.go:667`). Pre-PR `PhaseAwaitingHuman` waits (such as `ReasonPlanReview` on `careful` or a scoper question) do not trigger `time_to_ready_seconds`. Persisted via an additive third CRD field `PullRequestRef.ReadyAt *metav1.Time` so reconciles and restarts never double-count.
4. **A2 (closed phase list):** `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`. Absent phases are omitted by the harness and not observed on `run_phase_seconds`. `fix` is accepted by the schema/metrics now and omitted by `agent_run.py` until `sandbox-checks-once` adds a fix loop.
5. **A3 (`[owner sign-off]` — `steps` & `run_step_seconds`):** Included. `agent_run.py` reports `steps: steps.steps` (capped `0..10000`). The factory records `run_step_seconds{role, model}` as `float64(conversation) / float64(steps)` only when `steps > 0 && conversation > 0`, using `run.Model` (claim's model alias, bounded by `modelRE`, else `other`).
6. **A4 (`[owner sign-off]` — status comment `Path:` line):** Kept strictly to the issue status comment by adding `summary.StripWithDurations(fl)` and calling it only from `reconciler/status_comment.go:33` (leaving `summary.Strip` unchanged for `maku status`, Slack, and the web UI). Displays per-run minutes from `FlowNode.StartedAt`/`EndedAt` (`28m`, `3m`; `<1m` for `1..59s`; omitted for running/planned/untimed nodes), matching the spec's example (`implementer ✓ 28m · scoper ✓ 3m · implementer ✓ 16m · reviewer ✓ 22m`).
7. **A5 (alert volume & hold):** `MakuFactorySmallChangeSlow` requires `maku:small_change_ready_7d_count >= 10` and `for: 1h`, warning severity, firing when `maku:small_change_ready_within_600s_7d_ratio < 0.5` OR `maku:small_change_ready_within_1200s_7d_ratio < 0.9`.
8. **A6 (CI budget scope & sequencing):** Covers `boot + clone + conversation + other` from the `run_timings` event in the room log. Because measuring requires `room_timings` to be emitted, the 10-run CI measurement happens in Task 10 (after Tasks 1–3) rather than before Task 1.
9. **A7 (best-effort summary on crash/OOM):** A run that exits without publishing `run_timings` still records `run_duration_seconds` and `StageRecord.seconds`; `RunRecord.timings` stays nil and no `run_phase_seconds` / `run_step_seconds` / `check_runs_total` are recorded.
10. **Label vocabularies & histogram buckets:**
    - `role`: `costRoles()` (`implementer`, `reviewer`, `tester`, `triager`, `scoper`, else `other`).
    - `trigger`: `initial`, `review`, `human`, `ci`, `retry`, `resume`, `escalation`, `plan_revise`, else `other`.
    - `size`: `le50` (`<= 50`), `le200` (`51..200`), `gt200` (`> 200`), else `other` (when PR lines could not be read).
    - `how` (on `time_to_merge_seconds`): `auto`, `approved`, `human`, else `other`.
    - `workflow`: `workflowRE` (`^[a-z0-9][a-z0-9_-]{0,31}$`), else `other`.
    - Buckets:
      - `time_to_ready_seconds`, `time_to_merge_seconds`: `{120, 300, 600, 900, 1200, 1800, 3600, 7200}` (exact 600s and 1200s boundaries).
      - `run_duration_seconds`: `{30, 60, 120, 300, 600, 900, 1200, 1800, 2700, 3600}`.
      - `run_phase_seconds`: `{5, 15, 30, 60, 120, 300, 600, 900, 1800}`.
      - `run_step_seconds`: `{1, 2, 5, 10, 20, 30, 60, 120, 300}`.

---

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/envelope/timings.go` | Create | `KindRunTimings`, `RunTimings`, `TimingsPhases`, `Validate` |
| `internal/envelope/timings_test.go` | Create | validation bounds, unknown phases, JSON round-trip |
| `internal/envelope/payloads.go` | Modify | add `KindRunTimings` and `MessagePayload.Timings` |
| `internal/mcp/tools.go` | Modify | add harness-only `room_timings` tool (all roles) |
| `internal/mcp/tools_test.go` | Modify | update tool roster test; add `TestRoomTimings` |
| `images/maku-harness/agent_run.py` | Modify | `PhaseTimer`, harness `check_runs` counter, `ProgressNotes.timings`, `finally` publish |
| `images/maku-harness/tests/test_agent_run.py` | Modify | phase sum within 1s, unexposed tool ignored, SIGTERM best-effort publish |
| `api/factory/v1alpha1/task_types.go` | Modify | `RunTimings`, `RunRecord.Timings`, `StageRecord.Seconds`, `PullRequestRef.ReadyAt` |
| `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/`, `charts/agent-factory-crds/files/` | Regenerate | `task crd:gen` |
| `internal/factory/forge/forge.go`, `github.go`, `github_test.go` | Modify | `PR.Additions`, `PR.Deletions`, `PR.ChangedLines()`, GraphQL fields |
| `internal/factory/fmetrics/timings.go` | Create | 6 timing instruments, closed vocabularies, recording methods |
| `internal/factory/fmetrics/timings_test.go` | Create | metric names, buckets, closed labels |
| `internal/factory/fmetrics/fmetrics.go` | Modify | wire `registerTimings` into `New` and `Set` |
| `internal/factory/rooms/rooms.go`, `rooms_test.go` | Modify | `LastRunTimings(evs, runID)` |
| `internal/factory/reconciler/timings.go` | Create | `recordRunTimings`, `recordReady`, `recordMerged`, `sizeBucket`, `workflowLabel` |
| `internal/factory/reconciler/timings_test.go` | Create | run end with/without summary, stage seconds, A1 once across reconciles, merge timing |
| `internal/factory/reconciler/reconciler.go`, `implement.go`, `effects.go`, `team.go`, `merge.go`, `reconciler_test.go` | Modify | extend `metrics` interface; call timing helpers at run end, ready, merge, and stage sync |
| `internal/summary/flow.go`, `flow_test.go` | Modify | add `StripWithDurations(f *Flow)` |
| `internal/factory/reconciler/status_comment.go` | Modify | use `summary.StripWithDurations(fl)` |
| `internal/factory/narrate/status_test.go` | Modify | verify status comment `Path:` line with and without minutes |
| `charts/agent-factory/files/rules/recording.yaml` | Modify | 3 recording rules for 7d small-change ready count & 600s/1200s shares |
| `charts/agent-factory/files/rules/factory.yaml` | Modify | `MakuFactorySmallChangeSlow` alert |
| `charts/agent-factory/files/dashboards/agent-factory.json` | Modify | "Where a run's time goes" row + 3 panels (IDs 71–73) |
| `charts/agent-factory/tests/monitoring/latency.test.yaml` | Create | `promtool` tests for recording rules and `MakuFactorySmallChangeSlow` |
| `hack/quickstart/e2e.sh` | Modify | read `run_timings` from Postgres, enforce CI overhead budget |
| `website/content/docs/{operate/failures.md,operate/upgrading.md,reference/alerts.md,reference/metrics.md,reference/narration.md,reference/api.md,reference/room-log.md,reference/task-crd.md}` | Modify | document alert, runbook, metrics, tool, event, CRD fields, path line |

---

## Task 1: `internal/envelope` — `KindRunTimings` and `RunTimings` payload

**Files:**
- Create: `internal/envelope/timings.go`
- Test: `internal/envelope/timings_test.go`
- Modify: `internal/envelope/payloads.go`

**Interfaces:**
- Consumes: `envelope.MessageKind`, `envelope.MessagePayload` (`internal/envelope/payloads.go:17-95`).
- Produces: `const KindRunTimings MessageKind = "run_timings"`; `const MaxPhaseSeconds = 86400`, `MaxCheckRuns = 8`, `MaxTimingSteps = 10000`; `func TimingPhases() []string`; `type RunTimings struct { Phases map[string]int; CheckRuns int; Steps int }`; `func (t RunTimings) Validate() error`; `MessagePayload.Timings *RunTimings`.

- [ ] **Step 1: Write the failing test.** Create `internal/envelope/timings_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"encoding/json"
	"testing"
)

func TestRunTimingsValidate(t *testing.T) {
	for name, c := range map[string]struct {
		in      RunTimings
		wantErr bool
	}{
		"valid subset of phases": {RunTimings{
			Phases:    map[string]int{"boot": 12, "clone": 8, "conversation": 180, "other": 2},
			CheckRuns: 1,
			Steps:     14,
		}, false},
		"all seven phases at bounds": {RunTimings{
			Phases:    map[string]int{"boot": 0, "clone": 1, "install": 2, "conversation": 86400, "checks": 3, "fix": 4, "other": 5},
			CheckRuns: 8,
			Steps:     10000,
		}, false},
		"empty phases rejected":        {RunTimings{}, true},
		"unknown phase rejected":       {RunTimings{Phases: map[string]int{"waiting": 5}}, true},
		"negative phase rejected":      {RunTimings{Phases: map[string]int{"boot": -1}}, true},
		"oversize phase rejected":      {RunTimings{Phases: map[string]int{"boot": 86401}}, true},
		"negative checkRuns rejected":  {RunTimings{Phases: map[string]int{"boot": 1}, CheckRuns: -1}, true},
		"oversize checkRuns rejected":  {RunTimings{Phases: map[string]int{"boot": 1}, CheckRuns: 9}, true},
		"negative steps rejected":      {RunTimings{Phases: map[string]int{"boot": 1}, Steps: -1}, true},
		"oversize steps rejected":      {RunTimings{Phases: map[string]int{"boot": 1}, Steps: 10001}, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.in.Validate()
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate() = %v, wantErr = %v", err, c.wantErr)
			}
		})
	}
}

func TestMessagePayloadTimingsRoundTrip(t *testing.T) {
	in := MessagePayload{
		Kind:     KindRunTimings,
		Delivery: DeliveryNone,
		Timings:  &RunTimings{Phases: map[string]int{"boot": 5, "conversation": 40}, CheckRuns: 1, Steps: 4},
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got MessagePayload
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindRunTimings || got.Timings == nil || got.Timings.Phases["boot"] != 5 || got.Timings.Steps != 4 {
		t.Fatalf("round-trip = %+v", got)
	}
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/envelope -run 'TestRunTimingsValidate|TestMessagePayloadTimingsRoundTrip' -race -count=1
```

Expected: build failure (`undefined: RunTimings`, `undefined: KindRunTimings`).

- [ ] **Step 3: Implement.** Create `internal/envelope/timings.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"errors"
	"fmt"
	"slices"
)

// KindRunTimings is a harness-reported numeric summary of where a run's wall-clock went.
// No text field exists; only the factory reads it from the run it started.
const KindRunTimings MessageKind = "run_timings"

// Bounds on a RunTimings payload.
const (
	MaxPhaseSeconds = 86400
	MaxCheckRuns    = 8
	MaxTimingSteps  = 10000
)

// TimingPhases is the closed list of harness phase names.
func TimingPhases() []string {
	return []string{"boot", "clone", "install", "conversation", "checks", "fix", "other"}
}

// RunTimings is the numeric-only timings summary published by the harness as a run ends.
type RunTimings struct {
	Phases    map[string]int `json:"phases"`
	CheckRuns int            `json:"checkRuns,omitempty"`
	Steps     int            `json:"steps,omitempty"`
}

// Validate refuses unknown phases, empty phase maps, or out-of-range counts.
func (t RunTimings) Validate() error {
	if len(t.Phases) == 0 {
		return errors.New("timings phases must not be empty")
	}
	allowed := TimingPhases()
	for k, v := range t.Phases {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown timings phase %q", k)
		}
		if v < 0 || v > MaxPhaseSeconds {
			return fmt.Errorf("timings phase %q = %d out of range [0,%d]", k, v, MaxPhaseSeconds)
		}
	}
	if t.CheckRuns < 0 || t.CheckRuns > MaxCheckRuns {
		return fmt.Errorf("timings checkRuns = %d out of range [0,%d]", t.CheckRuns, MaxCheckRuns)
	}
	if t.Steps < 0 || t.Steps > MaxTimingSteps {
		return fmt.Errorf("timings steps = %d out of range [0,%d]", t.Steps, MaxTimingSteps)
	}
	return nil
}
```

Add `Timings *RunTimings \`json:"timings,omitempty"\`` to `MessagePayload` in `internal/envelope/payloads.go`.

- [ ] **Step 4: Run tests.**

```bash
go test ./internal/envelope -race -count=1
```

Expected: PASS.

---

## Task 2: `internal/mcp` — Harness-only `room_timings` tool

**Files:**
- Modify: `internal/mcp/tools.go`
- Modify: `internal/mcp/tools_test.go`

**Interfaces:**
- Consumes: `envelope.KindRunTimings`, `envelope.RunTimings`, `mcpwire.DecodeArgs`.
- Produces: `room_timings` entry in `RoomTools` with `Roles: allRoles`, `Action: policy.Chat`, `HarnessOnly: true`.

- [ ] **Step 1: Write the failing tests.** In `internal/mcp/tools_test.go`:
  - Update the tool roster test (around `:451`) to include `"room_timings": {allRoles, policy.Chat}` and include `t2.Name == "room_timings"` in the `HarnessOnly` check.
  - Add `TestRoomTimings` verifying:
    - valid call appends `envelope.Message` with `Kind: envelope.KindRunTimings`, `Delivery: envelope.DeliveryNone`, `Text: ""`, `Timings` matching arguments;
    - refuses unknown phase (`{"phases":{"idle":1}}`), negative value (`{"phases":{"boot":-1}}`), oversize value (`{"phases":{"boot":90000}}`), string value (`{"phases":{"boot":"10"}}`), unknown extra field (`{"phases":{"boot":1},"note":"hi"}`), oversize `checkRuns` (9), negative `steps` (-1);
    - is listed/callable for all four roles when `harness == true` and hidden/refused (`not_permitted`) for every role when `harness == false`.

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/mcp -run 'TestRoomTools|TestRoomTimings' -race -count=1
```

Expected: FAIL (tool `room_timings` not found).

- [ ] **Step 3: Implement.** In `internal/mcp/tools.go`, add `room_timings` right after `room_integration`:

```go
		{Name: "room_timings", Roles: allRoles, Action: policy.Chat, HarnessOnly: true,
			Description: "The harness records numeric-only phase durations, check run count, and conversation step count as the run ends. Only the harness's own client lists or may call it; it is never on the model's list.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["phases"],"properties":{"phases":{"type":"object","additionalProperties":false,"properties":{"boot":{"type":"integer","minimum":0,"maximum":86400},"clone":{"type":"integer","minimum":0,"maximum":86400},"install":{"type":"integer","minimum":0,"maximum":86400},"conversation":{"type":"integer","minimum":0,"maximum":86400},"checks":{"type":"integer","minimum":0,"maximum":86400},"fix":{"type":"integer","minimum":0,"maximum":86400},"other":{"type":"integer","minimum":0,"maximum":86400}}},"checkRuns":{"type":"integer","minimum":0,"maximum":8},"steps":{"type":"integer","minimum":0,"maximum":10000}}}`),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
				var a envelope.RunTimings
				if mcpwire.DecodeArgs(args, &a) != nil || a.Validate() != nil {
					return nil, argError("phases is a map of known phase names to whole seconds [0,86400]; checkRuns [0,8]; steps [0,10000]")
				}
				return appendAs(ctx, c, envelope.Message, envelope.MessagePayload{
					Kind:     envelope.KindRunTimings,
					Timings:  &a,
					Delivery: envelope.DeliveryNone,
				})
			}},
```

- [ ] **Step 4: Run tests.**

```bash
go test ./internal/mcp -race -count=1
```

Expected: PASS.

---

## Task 3: `images/maku-harness/agent_run.py` — Phase timer, check-run counter, and `room_timings` publisher

**Files:**
- Modify: `images/maku-harness/agent_run.py`
- Modify: `images/maku-harness/tests/test_agent_run.py`

**Interfaces:**
- Consumes: `room_timings` via `ProgressNotes.harness_call("room_timings", payload)`, `StepLog.steps`, `final_checks` (`_run_tool`).
- Produces: `PhaseTimer` class, `ProgressNotes.timings(payload)` (best-effort), `publish_timings(...)` called once before exit and on `SIGTERM` in `finally`.

- [ ] **Step 1: Write the failing Python tests.** In `images/maku-harness/tests/test_agent_run.py`:
  - `test_phase_timer_sums_to_wall_clock_within_one_second`: drive `PhaseTimer` with a fake monotonic clock through `boot`, `clone`, `install`, `conversation`, `checks`, plus unmeasured gaps; assert `sum(payload["phases"].values())` is within 1s of `total`, absent phases (e.g. `fix`) are omitted, and all values are ints in `[0, 86400]`.
  - `test_timings_posted_through_room_timings_and_unexposed_ignored`: expose `room_timings` in `FakeMCP`, assert `notes.timings(payload)` sends `{"phases": ..., "checkRuns": ..., "steps": ...}` with `X-Agent-Harness: 1`; then hide `room_timings` and assert `notes.timings(payload)` logs and does not raise.
  - `test_final_checks_counts_harness_check_runs`: assert `check_runs` increments when `_run_tool` runs and stays 0 when agent's clean result is reused.
  - `test_signalled_run_still_tries_timings_once`: simulate `SystemExit` (SIGTERM) during conversation, assert `room_timings` is attempted once in `finally` before `revoke`, and never posted twice on normal exit.

- [ ] **Step 2: Run Python tests and see them fail.**

```bash
python3 -m unittest discover -s images/maku-harness/tests -p 'test_agent_run.py'
```

Expected: FAIL (`AttributeError: module 'agent_run' has no attribute 'PhaseTimer'`).

- [ ] **Step 3: Implement in `images/maku-harness/agent_run.py`.**
  - Add `PhaseTimer(clock=time.monotonic, started=None)`:
    - `record(phase: str, elapsed: float)` (or context manager `phase(name)`) accumulates float seconds for `boot`, `clone`, `install`, `conversation`, `checks`, `fix`.
    - `summary(check_runs: int = 0, steps: int = 0) -> dict`: rounds each recorded phase to `int(round(v))`, clamps to `[0, 86400]`, computes `other = max(0, int(round(total)) - sum(named))` (included whenever `other > 0` or `named` is empty), clamps `checkRuns` to `[0, 8]` and `steps` to `[0, 10000]`.
  - Add `ProgressNotes.timings(self, payload: dict) -> None` (exact sibling of `judge()`): calls `self.harness_call("room_timings", payload)` inside `try/except Exception`, logging `"agent-run: timings not posted: %s"` to stderr on error.
  - In `final_checks(...)`: accept optional `timer=None` or return/record whether `_run_tool` ran so `main()` increments `check_runs` when the harness actually invoked `_run_tool`.
  - In `main()`:
    - Initialize `timer = PhaseTimer(started=started)`, `check_runs = 0`, `timings_posted = False`.
    - Wrap `boot(...)` in `timer.phase("boot")`, `clone(...)` in `timer.phase("clone")`, `install_toolchain(...)` in `timer.phase("install")`, the conversation (`drive` / `contract_loop` / `scoper_poll`) in `timer.phase("conversation")`, and `final_checks(...)` in `timer.phase("checks")`.
    - Helper `_post_timings(timeout_s=None)`: if `timings_posted` or not `env.get("MCP_URL")`, return; set `timings_posted = True`; lazily build `ProgressNotes` if `notes is None`; call `notes.timings(timer.summary(check_runs=check_runs, steps=steps.steps if steps else 0))` (wrapped in `timed("timings", timeout_s, ...)` when `signalled` so it never starves `driver.stop`/`revoke`).
    - Call `_post_timings()` right before `notes.close()` on the normal path, and in `finally:` call `_post_timings(timeout_s=3)` if `not timings_posted` (handles `SIGTERM` and early failures like `egress_install_open`).

- [ ] **Step 4: Run Python tests.**

```bash
python3 -m unittest discover -s images/maku-harness/tests -p 'test_agent_run.py'
```

Expected: PASS.

---

## Task 4: `api/factory/v1alpha1` — Additive CRD fields and codegen

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`
- Regenerate: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`

**Interfaces:**
- Produces: `type RunTimings struct` (seven optional `*int32` phase fields + `CheckRuns *int32`, `Steps *int32`); `RunRecord.Timings *RunTimings`; `StageRecord.Seconds int64`; `PullRequestRef.ReadyAt *metav1.Time`.

- [ ] **Step 1: Add the additive fields to `api/factory/v1alpha1/task_types.go`.**
  - On `StageRecord` (`:829`):
    ```go
    // Seconds is the sum of the stage's finished runs (finish minus start), in whole seconds.
    // +kubebuilder:validation:Minimum=0
    // +optional
    Seconds int64 `json:"seconds,omitempty"`
    ```
  - On `RunRecord` (`:1063`):
    ```go
    // Timings is the harness's numeric-only phase breakdown, check run count, and step count.
    // +optional
    Timings *RunTimings `json:"timings,omitempty"`
    ```
  - Define `RunTimings` beside `RunRecord`:
    ```go
    // RunTimings is a run's phase durations in whole seconds, harness check run count, and step count.
    type RunTimings struct {
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Boot *int32 `json:"boot,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Clone *int32 `json:"clone,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Install *int32 `json:"install,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Conversation *int32 `json:"conversation,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Checks *int32 `json:"checks,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Fix *int32 `json:"fix,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=86400
    	// +optional
    	Other *int32 `json:"other,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=8
    	// +optional
    	CheckRuns *int32 `json:"checkRuns,omitempty"`
    	// +kubebuilder:validation:Minimum=0
    	// +kubebuilder:validation:Maximum=10000
    	// +optional
    	Steps *int32 `json:"steps,omitempty"`
    }
    ```
  - On `PullRequestRef` (`:1294`, beside `HandedOffAt`):
    ```go
    // ReadyAt is the first instant the pull request was ready for its human: the earlier of a valid
    // reviewer approve or the first hand-off to a maintainer. Set once; latches time_to_ready_seconds.
    // +optional
    ReadyAt *metav1.Time `json:"readyAt,omitempty"`
    ```

- [ ] **Step 2: Regenerate CRDs and deepcopy, and verify.**

```bash
task crd:gen && go test ./api/... -race -count=1
```

Expected: `config/crd/maku.ogenki.io_tasks.yaml` and `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml` updated cleanly; `go test ./api/...` passes.

---

## Task 5: `internal/factory/forge` — Expose `Additions` and `Deletions` on `forge.PR`

**Files:**
- Modify: `internal/factory/forge/forge.go`
- Modify: `internal/factory/forge/github.go`
- Modify: `internal/factory/forge/github_test.go`

**Interfaces:**
- Produces: `PR.Additions int`, `PR.Deletions int`, `func (p PR) ChangedLines() int`.

- [ ] **Step 1: Write the failing test.** In `internal/factory/forge/github_test.go`, extend the existing `PullRequest` GraphQL test fixture to return `"additions": 18, "deletions": 7` and assert `pr.Additions == 18`, `pr.Deletions == 7`, `pr.ChangedLines() == 25`.

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/factory/forge -run TestPullRequest -race -count=1
```

Expected: build failure (`pr.Additions undefined`).

- [ ] **Step 3: Implement.**
  - Add `Additions int` and `Deletions int` to `type PR struct` in `internal/factory/forge/forge.go:200`, plus `func (p PR) ChangedLines() int { return p.Additions + p.Deletions }`.
  - Add `Additions int` and `Deletions int` to the `PullRequest` GraphQL query struct in `internal/factory/forge/github.go:1113` and copy them onto the returned `PR`.

- [ ] **Step 4: Run tests.**

```bash
go test ./internal/factory/forge -race -count=1
```

Expected: PASS.

---

## Task 6: `internal/factory/fmetrics` — Six timing instruments with closed vocabularies

**Files:**
- Create: `internal/factory/fmetrics/timings.go`
- Test: `internal/factory/fmetrics/timings_test.go`
- Modify: `internal/factory/fmetrics/fmetrics.go`

**Interfaces:**
- Consumes: `fmetrics.Set`, `costRoles()`, `modelRE`, `oneOf()`, `envelope.TimingPhases()`.
- Produces:
  - `(*Set).RunDuration(ctx, role, trigger string, d time.Duration)` -> `agent_factory_run_duration_seconds`
  - `(*Set).RunPhase(ctx, role, phase string, d time.Duration)` -> `agent_factory_run_phase_seconds`
  - `(*Set).RunStep(ctx, role, model string, seconds float64)` -> `agent_factory_run_step_seconds`
  - `(*Set).CheckRuns(ctx, role string, n int)` -> `agent_factory_check_runs_total`
  - `(*Set).TimeToReady(ctx, workflow, size string, d time.Duration)` -> `agent_factory_time_to_ready_seconds`
  - `(*Set).TimeToMerge(ctx, workflow, size, how string, d time.Duration)` -> `agent_factory_time_to_merge_seconds`

- [ ] **Step 1: Write the failing test.** Create `internal/factory/fmetrics/timings_test.go` asserting:
  - All six families are scraped under `maku_factory_*` names (`maku_factory_run_duration_seconds`, `maku_factory_run_phase_seconds`, `maku_factory_run_step_seconds`, `maku_factory_check_runs_total`, `maku_factory_time_to_ready_seconds`, `maku_factory_time_to_merge_seconds`).
  - `time_to_ready_seconds` and `time_to_merge_seconds` expose exact `le="600"` and `le="1200"` buckets.
  - Every label value outside its closed vocabulary (`role`, `trigger`, `phase`, `model`, `workflow`, `size`, `how`) is coerced to `"other"`.
  - Negative durations and non-positive `CheckRuns` / `RunStep` values are ignored (never panic or record negative samples).

- [ ] **Step 2: Run it and see it fail.**

```bash
go test ./internal/factory/fmetrics -run TestRunTimingsMetrics -race -count=1
```

Expected: build failure (`s.RunDuration undefined`, etc.).

- [ ] **Step 3: Implement.** Create `internal/factory/fmetrics/timings.go` with the bucket slices, closed vocabularies (`runTriggers`, `sizeBuckets`, `mergeHows`, `workflowRE`), `registerTimings(meter)`, and the six recording methods. Add the six instrument fields to `Set` in `internal/factory/fmetrics/fmetrics.go` and call `s.registerTimings(meter)` in `New`.

- [ ] **Step 4: Run tests.**

```bash
go test ./internal/factory/fmetrics -race -count=1
```

Expected: PASS (including `makunames_test.go`).

---

## Task 7: `internal/factory/rooms` & `internal/factory/reconciler` — Fold timings, stage seconds, ready & merge latency

**Files:**
- Modify: `internal/factory/rooms/rooms.go`, `internal/factory/rooms/rooms_test.go`
- Create: `internal/factory/reconciler/timings.go`
- Test: `internal/factory/reconciler/timings_test.go`
- Modify: `internal/factory/reconciler/reconciler.go`, `implement.go`, `effects.go`, `team.go`, `merge.go`, `reconciler_test.go`

**Interfaces:**
- Consumes: `envelope.KindRunTimings`, `envelope.RunTimings`, `v1alpha1.RunTimings`, `forge.PR.ChangedLines()`, `fmetrics` methods from Task 6.
- Produces: `rooms.LastRunTimings(evs []envelope.Event, runID string) (envelope.RunTimings, bool)`; reconciler `recordRunTimings`, `recordReady`, `recordMerged`, `sizeBucket(lines int) string`; `syncStageCosts` also computes `StageRecord.Seconds`.

- [ ] **Step 1: Write failing tests for `rooms.LastRunTimings`.** In `internal/factory/rooms/rooms_test.go`, test:
  - returns the last valid `KindRunTimings` message for `runID` from `ActorAgent` (`ev.RunID == runID`);
  - ignores other runs, malformed payloads, and invalid timings (`Validate() != nil`).

- [ ] **Step 2: Implement `LastRunTimings` in `internal/factory/rooms/rooms.go` and run `go test ./internal/factory/rooms -race -count=1`.**

- [ ] **Step 3: Write failing tests in `internal/factory/reconciler/timings_test.go`.** Cover:
  - Run ends with a `run_timings` event in the room: fills `RunRecord.Timings` once, updates `StageRecord.Seconds`, emits `RunDuration`, `RunPhase` (only for present phases), `RunStep` (`conversation / steps`, with `run.Model`), and `CheckRuns`.
  - Run ends without a `run_timings` event (A7: OOM/deadline): leaves `RunRecord.Timings == nil`, fills `StageRecord.Seconds`, emits `RunDuration` only.
  - Re-reconciling after `cur.Finished` is already set does NOT double-emit run metrics or overwrite `RunRecord.Timings`.
  - `steps == 0` or `conversation == 0` does NOT emit `RunStep`.
  - A1 ready instant:
    - reviewer `approve` on current head sets `PullRequestRef.ReadyAt` and records `TimeToReady(workflow, size, d)` once; subsequent hand-off to human or re-reconcile does NOT record again;
    - first `PhaseAwaitingHuman` with a PR sets `PullRequestRef.ReadyAt` and records `TimeToReady` once;
    - `PhaseAwaitingHuman` without a PR (e.g. `ReasonPlanReview`) does NOT record `TimeToReady`.
  - `sizeBucket`: `<= 50` -> `le50`, `51..200` -> `le200`, `> 200` -> `gt200`.
  - Merge records `TimeToMerge(workflow, size, how, d)` once for `auto`, `approved`, and `human` merges.

- [ ] **Step 4: Run tests and see them fail.**

```bash
go test ./internal/factory/reconciler -run 'TestRunTimings|TestTimeToReady|TestTimeToMerge' -race -count=1
```

- [ ] **Step 5: Implement.**
  - Extend `metrics` interface in `internal/factory/reconciler/reconciler.go:115` and `fakeMetrics` in `reconciler_test.go` with the six methods.
  - Create `internal/factory/reconciler/timings.go`:
    - `recordRunTimings(ctx, t, cur, run)`: runs once when `cur.Finished` transitions from nil to non-nil in `implement.go:950`; computes `d = cur.Finished.Sub(cur.Started.Time)`, emits `RunDuration(ctx, roleLabel, cur.Trigger, d)`; reads room tail for `e.Type == envelope.Message && e.RunID == cur.ID`; if `rooms.LastRunTimings` succeeds, populates `cur.Timings`, emits `RunPhase` per present phase, `CheckRuns` if `> 0`, and `RunStep` if `steps > 0 && conversation > 0` with `run.Model`.
    - `sizeBucket(lines int) string`: `le50` / `le200` / `gt200`.
    - `workflowLabel(t *v1alpha1.Task) string`: `t.Status.Profile.Name` if non-empty, else `"standard"`.
    - `recordReady(ctx, t, pr *forge.PR)`: no-op if `t.Status.PullRequest == nil || t.Status.PullRequest.ReadyAt != nil`; if `pr == nil`, best-effort `r.readPR(ctx, t)` (on error, falls back to `size = "other"` rather than blocking the transition); sets `ref.ReadyAt = &now`; calls `r.Metrics.TimeToReady(ctx, workflowLabel(t), size, now.Sub(t.CreationTimestamp.Time))`.
    - `recordMerged(ctx, t, pr forge.PR, how string)`: calls `r.Metrics.TimeToMerge(ctx, workflowLabel(t), sizeBucket(pr.ChangedLines()), how, mergedAt.Sub(t.CreationTimestamp.Time))`.
  - Update `syncStageCosts(t)` in `internal/factory/reconciler/effects.go:77` to also accumulate `a.seconds += max(0, int64(rec.Finished.Sub(rec.Started.Time).Round(time.Second)/time.Second))` when `rec.Started != nil && rec.Finished != nil` and assign `t.Status.Stages[idx].Seconds = a.seconds`.
  - Call `r.recordRunTimings(ctx, t, cur, run)` inside `if cur.Finished == nil` in `implement.go:950`.
  - Call `r.recordReady(ctx, t, &pr)` in `team.go:390` (after valid reviewer `approve`), and call `r.recordReady(ctx, t, nil)` whenever `t.Status.Phase == v1alpha1.PhaseAwaitingHuman && t.Status.PullRequest != nil && t.Status.PullRequest.ReadyAt == nil` (in `Reconcile` after state handlers, covering every PR hand-off site uniformly).
  - Call `r.recordMerged(ctx, t, pr, how)` at all merge sites (`merge.go:66` `"human"`, `merge.go:1319` `"approved"`, `merge.go:1333` `"human"`, `merge.go:1336` `"auto"`, `implement.go:1503` `"human"`).

- [ ] **Step 6: Run reconciler tests.**

```bash
go test ./internal/factory/reconciler -race -count=1
```

Expected: PASS.

---

## Task 8: `internal/summary`, `reconciler/status_comment.go`, `narrate` — Path line with minutes per run (A4)

**Files:**
- Modify: `internal/summary/flow.go`, `internal/summary/flow_test.go`
- Modify: `internal/factory/reconciler/status_comment.go`
- Modify: `internal/factory/narrate/status_test.go`

**Interfaces:**
- Produces: `func StripWithDurations(f *Flow) string` in `internal/summary` (keeps `Strip(f)` unchanged so `maku status`, Slack, and the web UI are unaffected).

- [ ] **Step 1: Write the failing tests.**
  - In `internal/summary/flow_test.go`: `TestStripWithDurations` covering:
    - finished nodes with `StartedAt` and `EndedAt`: `implementer ✓ 28m · scoper ✓ 3m · implementer ✓ 16m · reviewer ✓ 22m`;
    - sub-minute finished node (`1..59s`): `scoper ✓ <1m`;
    - running node (`EndedAt.IsZero()`): `implementer ●` (no duration);
    - legacy node without `StartedAt`: `implementer ✓` (no duration);
    - planned ghosts: `reviewer ○` (no duration);
    - `Strip(f)` continues to omit durations.
  - In `internal/factory/narrate/status_test.go`: verify `Status` renders `Path: implementer ✓ 28m · scoper ✓ 3m` when `wf.Strip` carries durations and `Path: implementer ✓ · reviewer ○` without.

- [ ] **Step 2: Run tests and see them fail.**

```bash
go test ./internal/summary ./internal/factory/narrate -run 'TestStripWithDurations|TestStatus' -race -count=1
```

- [ ] **Step 3: Implement.**
  - In `internal/summary/flow.go`, extract shared helper `strip(f *Flow, withDurations bool) string`, have `Strip(f)` call `strip(f, false)` and `StripWithDurations(f)` call `strip(f, true)`. Format finished durations as `fmt.Sprintf("%dm", int(d.Round(time.Minute)/time.Minute))` when `d >= time.Minute`, or `"<1m"` when `d > 0 && d < time.Minute`.
  - In `internal/factory/reconciler/status_comment.go:33`, change `sf.Strip = summary.Strip(fl)` to `sf.Strip = summary.StripWithDurations(fl)`.

- [ ] **Step 4: Run tests.**

```bash
go test ./internal/summary ./internal/factory/narrate ./internal/factory/reconciler -race -count=1
```

Expected: PASS.

---

## Task 9: `charts/agent-factory` — Recording rules, alert, Grafana dashboard, and monitoring tests

**Files:**
- Modify: `charts/agent-factory/files/rules/recording.yaml`
- Modify: `charts/agent-factory/files/rules/factory.yaml`
- Modify: `charts/agent-factory/files/dashboards/agent-factory.json`
- Create: `charts/agent-factory/tests/monitoring/latency.test.yaml`

**Interfaces:**
- Consumes: `maku_factory_time_to_ready_seconds_{bucket,count}`, `maku_factory_run_phase_seconds_{sum,count}`, `maku_factory_run_step_seconds_{bucket,sum,count}`.
- Produces:
  - Recording rules in `maku-recording`: `maku:small_change_ready_7d_count`, `maku:small_change_ready_within_600s_7d_ratio`, `maku:small_change_ready_within_1200s_7d_ratio`.
  - Alert in `maku-factory`: `MakuFactorySmallChangeSlow` (`severity: warning`, `for: 1h`, `dashboard: "/d/agent-factory?viewPanel=71"`, `runbook_url: "__DOCS__/operations/failures.md#factory-alerts"`).
  - Dashboard panels in `agent-factory.json`: row + Panel 71 ("Where a run's time goes"), Panel 72 ("Conversation seconds per step by model"), Panel 73 ("Small-change latency objective (7d)").

- [ ] **Step 1: Add the three recording rules to `charts/agent-factory/files/rules/recording.yaml`.**

```yaml
  # Small-change (<=50 lines) standard-workflow latency objective over a rolling 7 days.
  - record: maku:small_change_ready_7d_count
    expr: sum(increase(maku_factory_time_to_ready_seconds_count{workflow="standard", size="le50"}[7d]))
  - record: maku:small_change_ready_within_600s_7d_ratio
    expr: sum(increase(maku_factory_time_to_ready_seconds_bucket{workflow="standard", size="le50", le="600"}[7d])) / clamp_min(sum(increase(maku_factory_time_to_ready_seconds_count{workflow="standard", size="le50"}[7d])), 1)
  - record: maku:small_change_ready_within_1200s_7d_ratio
    expr: sum(increase(maku_factory_time_to_ready_seconds_bucket{workflow="standard", size="le50", le="1200"}[7d])) / clamp_min(sum(increase(maku_factory_time_to_ready_seconds_count{workflow="standard", size="le50"}[7d])), 1)
```

- [ ] **Step 2: Add `MakuFactorySmallChangeSlow` to `charts/agent-factory/files/rules/factory.yaml`.**

```yaml
  - alert: MakuFactorySmallChangeSlow
    expr: (maku:small_change_ready_7d_count >= 10) and ((maku:small_change_ready_within_600s_7d_ratio < 0.5) or (maku:small_change_ready_within_1200s_7d_ratio < 0.9))
    for: 1h
    labels:
      severity: warning
    annotations:
      summary: "Small-change standard tasks missed the 7-day latency objective"
      description: "Over the last 7 days, fewer than 50% of <=50-line standard tasks reached ready within 10 minutes or fewer than 90% within 20 minutes. Open the per-phase panel to separate model time (conversation s/step), repository checks/install, and cluster boot."
      runbook_url: "__DOCS__/operations/failures.md#factory-alerts"
      dashboard: "/d/agent-factory?viewPanel=71"
```

- [ ] **Step 3: Create `charts/agent-factory/tests/monitoring/latency.test.yaml`.**
  - Test case 1: 12 tasks in window, 5 within 600s (0.417 < 0.5) and 11 within 1200s (0.917) -> `MakuFactorySmallChangeSlow` fires after 1h.
  - Test case 2: 12 tasks in window, 8 within 600s (0.667) and 10 within 1200s (0.833 < 0.9) -> `MakuFactorySmallChangeSlow` fires after 1h.
  - Test case 3: 9 tasks in window (< 10), 0 within 600s -> stays silent.
  - Test case 4: 12 tasks in window, 8 within 600s (0.667) and 11 within 1200s (0.917) -> stays silent.

- [ ] **Step 4: Add the three panels to `charts/agent-factory/files/dashboards/agent-factory.json` (starting at `y: 153`, IDs 71–74).**
  - Panel 74 (row): `"Run timings & latency objective"` (`y: 153, h: 1`).
  - Panel 71 (timeseries, stacked bars): `"Where a run's time goes"` — `sum by (role, phase) (increase(maku_factory_run_phase_seconds_sum[$__rate_interval])) / clamp_min(sum by (role, phase) (increase(maku_factory_run_phase_seconds_count[$__rate_interval])), 1)`.
  - Panel 72 (timeseries): `"Conversation seconds per step by model"` — `histogram_quantile(0.5, sum by (le, role, model) (rate(maku_factory_run_step_seconds_bucket[$__rate_interval])))`.
  - Panel 73 (timeseries): `"Small-change latency objective (7d)"` — `maku:small_change_ready_within_600s_7d_ratio` (target 0.5) and `maku:small_change_ready_within_1200s_7d_ratio` (target 0.9).

- [ ] **Step 5: Run all chart monitoring and dashboard checks.**

```bash
bash charts/agent-factory/tests/monitoring.sh
bash charts/agent-factory/tests/promql-only.sh
bash charts/agent-factory/tests/monitoring/dashboards.sh
```

Expected: all three exit 0.

---

## Task 10: `hack/quickstart/e2e.sh` — Measure and enforce CI harness overhead budget (D4, A6)

**Files:**
- Modify: `hack/quickstart/e2e.sh`

**Interfaces:**
- Consumes: `events` table in `rooms` Postgres (`kind = 'run_timings'`, `payload->'timings'->'phases'`).
- Produces: `HARNESS_OVERHEAD_BUDGET_S` constant with measurement date & p95 sample note; post-run assertion failing if missing or `boot + clone + conversation + other > HARNESS_OVERHEAD_BUDGET_S`.

- [ ] **Step 1: Measure baseline on CI (10 runs).** Once Tasks 1–3 are on the branch, run `quickstart-e2e` 10 times on GitHub Actions (`ubuntu-latest`), collecting `boot`, `clone`, `conversation`, `other` from the `run_timings` event for each run. Compute `budget = ceil(p95 * 1.3)`.

- [ ] **Step 2: Add the budget check to `hack/quickstart/e2e.sh` right after line 117.**

```bash
# Harness overhead budget (boot + clone + conversation + other, excluding image pull/scheduling).
# Measured on YYYY-MM-DD over 10 CI runs: p50=XXs, p95=YYs; budget = ceil(p95 * 1.3).
HARNESS_OVERHEAD_BUDGET_S=<MEASURED>
timings_json=$(kubectl -n maku exec rooms-1 -c postgres -- psql -d rooms -tAc \
  "select payload->'timings'->'phases' from events where room_id='$room' and type='message' and payload->>'kind'='run_timings' order by seq desc limit 1")
[[ -n $timings_json ]] || { echo "room $room has no run_timings event" >&2; exit 1; }
overhead=$(yq -p=json '(.boot // 0) + (.clone // 0) + (.conversation // 0) + (.other // 0)' <<<"$timings_json")
echo "harness timings ($room): $timings_json (overhead=${overhead}s, budget=${HARNESS_OVERHEAD_BUDGET_S}s)"
((overhead <= HARNESS_OVERHEAD_BUDGET_S)) || {
  echo "harness overhead ${overhead}s exceeded CI budget ${HARNESS_OVERHEAD_BUDGET_S}s: $timings_json" >&2
  exit 1
}
```

- [ ] **Step 3: Run quickstart offline checks.**

```bash
task quickstart:check
```

Expected: `bash -n`, `shellcheck`, and `lib_test.sh` all pass.

---

## Task 11: Reader docs & final quality gate

**Files:**
- Modify: `website/content/docs/operate/failures.md` (add `MakuFactorySmallChangeSlow` to the symptom table and factory alerts section)
- Modify: `website/content/docs/reference/alerts.md` (add `MakuFactorySmallChangeSlow` entry and runbook step)
- Modify: `website/content/docs/reference/metrics.md` (document the 6 new `maku_factory_*` families and 3 recording rules)
- Modify: `website/content/docs/reference/narration.md` (document per-run minutes on the status comment's `Path:` line)
- Modify: `website/content/docs/reference/api.md` (document harness-only `room_timings` tool)
- Modify: `website/content/docs/reference/room-log.md` (document `message{kind: run_timings}`)
- Modify: `website/content/docs/reference/task-crd.md` (document `RunRecord.timings`, `StageRecord.seconds`, `PullRequestRef.readyAt`)
- Modify: `website/content/docs/operate/upgrading.md` (note the additive Task status fields)

- [ ] **Step 1: Update the reader pages above**, following `task docs` and `task names` rules (no design IDs, no cluster names, no per-row status tags, valid relative links/anchors).

- [ ] **Step 2: Run the full quality gate and harness test suite.**

```bash
task check
python3 -m unittest discover -s images/maku-harness/tests
```

Expected: both exit 0 with zero diffs on generated CRDs, schemas, and docs.
