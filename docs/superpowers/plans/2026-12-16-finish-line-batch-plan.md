# The finish-line batch: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A task reaches a normal, non-admin merge, and less of the money spent goes to work that never merges: nine slices, one PR each, then one tagged release and a measured re-run of 10 headlamp-crossplane-trace slices on `gcp-0`.

**Architecture:** The factory records how every PR merged (`status.pullRequest.mergePath`, the `pr_outcomes_total` outcome split, two `maku stages` lines). A run stopped with its PR open goes to the reviewer once the factory vouches for its head itself (trailers plus App pushes, the evidence `humanCommit` already reads). `maku approve` posts an exact-head approval through the developer's `gh` and asks the factory, through a Task annotation, to re-read the task at once. Dollars bind whenever a run is priced; the binding cap reaches the pod, where the shared harness (`agent_run.py`, both drivers) warns once at 80 % and saves the branch before it stops itself. Stop messages name their true cause; a retried run continues from the branch.

**Tech Stack:** Go 1.27 (stdlib `testing`, controller-runtime fake client, `forgetest.Fake`), Python 3 `unittest` (`images/maku-harness/tests`), Hugo reader pages (`website/content/docs`), kubebuilder CRD generation (`task crd:gen`).

**Spec:** [`docs/superpowers/specs/2026-12-16-finish-line-batch-design.md`](../specs/2026-12-16-finish-line-batch-design.md). Decisions D1 to D27 are fixed there; this plan cites them by number. Reader pages never cite them.

**Implementation status (2026-12-16):** Tasks 1–16 (Slices 1–9) implemented and opened as PRs:
- Prereq: `#964` (`chore/go-1.27.5`, merged)
- Slice 1: `#975` (`feat/merge-path`) · Slice 2: `#976` (`feat/stopped-run-reviewed`) · Slice 3: `#977` (`feat/maku-approve`) · Slice 4: `#979` (`fix/truthful-stops`) · Slice 5: `#970` (`fix/reviewer-model-hold`) · Slice 6: `#980` (`feat/dollars-bind`) · Slice 7: `#973` (`feat/cap-in-the-pod`) · Slice 8: `#981` (`feat/continue-from-branch`) · Slice 9: `#971` (`fix/revision-clamp`).
- Task 17 (release `v0.62.0`, deploy to `gcp-0`, 10-slice re-run, results) remains unchecked until live execution.


## Global Constraints

- TDD: the failing test first, then the least code that passes it. `go test` always with `-race -count=1`.
- stdlib `testing` only in Go: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names. Python: `unittest`, `unittest.mock`, the `sys.path.insert(0, HERE)` import pattern of `images/maku-harness/tests/`.
- `task check` must exit 0 before each slice's PR (Docker running for the store tests); `task harness:test` too for slices 7 and 8, `task harness:opencode:test` for slice 7. Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrap with `%w`; injectable clock (`r.Now`); no `time.Sleep` outside tests: wait on `select` over `ctx.Done()` and a timer.
- A CRD type change is followed by `task crd:gen` and the regenerated files are committed (`crd:check`).
- No new config key unless this plan names it in a "Spec deviations" note (one: slice 7's optional gateway `prices.<alias>.cacheRead`). No new metric family. No egress-proxy change (D14).
- No secret on argv: `maku approve` shells out to the developer's own `gh`, which reads its own stored login.
- Reader pages pass `task docs`: no design ids (D1 to D27), no cluster names, no per-row status tags, no dead links, none of the banned vocabulary.
- One branch and one PR per slice, in build order 1 to 9 (D26). Each PR title and body in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run a command with `HOME=...` or `env -i`.

---

## Verified before planning (read at `ffd02aeb`)

| Question | Answer |
|---|---|
| Where a non-merger merge is classified | `(*Reconciler).mergedOutcome` `internal/factory/reconciler/merge.go:30-42`: `agent_merged` or `human_merged`. Its callers: `awaitingCI` `merge.go:53-68`, `prEnded` `implement.go:1511-1528`, `autoMerging` `merge.go:1341-1352`. `approved_merged` and `auto_merged` are recorded at `merge.go:1334` and `:1354`. |
| The outcome vocabulary | `outcomes()` `internal/factory/fmetrics/fmetrics.go:46-48`; description `:496-497`; `PROutcome` `:996-1002`. `task_usd_total` is labelled by the **task** outcome (`accepted`, `merged_human`, ...) at `:598-600`, `:1104-1106`. |
| Where a merge is recorded on the Task | `PullRequestRef` `api/factory/v1alpha1/task_types.go:1336-1430`: `MergedBy :1358`, `AutoMerged :1360`, `MergedHow :1373` (enum `class;approved`, the merger's merges only, cleared at `merge.go:1347` and `:1364`), `ApprovedBy :1378`, `HandedOffReason :1404`. |
| What `maku stages` folds | Ended **Tasks** (`stages.Fold`, `internal/factory/stages/report.go:96-280`), not metrics; `isMerged` `:350-355` is `accepted` or `merged_human`, the same split `task_usd_total` carries. CLI: `(Maku).stages` `internal/app/maku.go:1729-1800`. |
| Why a stopped run with an open PR escalates | The last `switch` of `implementing()` `implement.go:1124-1138`: only `Succeeded` reaches `afterWriter` (`:1350-1398`). |
| What the gate trusts as "reported" | `reportedHead` `merge.go:919-938` reads agent-authenticated handoffs and verdicts (`briefEvent`, `watch.go:197-208`). Callers: `merge.go:159` (`ArmInputs.ReportedHead`), `:751` (`head_unreported` re-entry), `:855` (`factoryMade`). `runEvidence` `arm.go:746` and `approvesHead` `arm.go:513-523` compare it with the PR head. |
| How the factory proves its own commits | `humanCommit` `merge.go:806-849`, `factoryCommits` `:945-961` (every commit's `Agent-Run` trailer is one of the task's implementer runs), `factoryPushed` `:1009-1011` (`pushChain` of the agents App, `pushCheck` `:978-984`, `pushDeadline` `:988`). |
| How a requeue is chosen | `Reconcile` `reconciler.go:540-543`: Escalated returns `escalatedPoll` (5 min, `:207-210`), everything else `cfg.Poll.Tasks.Duration` (30 s in the install). The Task watch (`reconciler.go:327-343`) has no predicate: an annotation patch reconciles at once. |
| How a human act reaches the factory | CLI `Client.Act` (`internal/maku/client.go:655-679`) over `/v1/ws`; broker `Actor.HandleVia` `internal/humanapi/acts.go:272-356` (kinds `:222-235`, gated kinds `:238-244`); runrequest `postAct` (`internal/runrequest/tasks.go:240-260`); factory routes `internal/factory/api/server.go:269-279`, which patch a Task annotation (`cancelTask`, `internal/factory/api/cancel.go:44-131`). |
| How the CLI already uses `gh` | `internal/maku/start.go:897-935` (`GHAddLabel`, `GH`): `exec.CommandContext("gh", ...)`, each value its own argument, gh's own stored login, `ghTimeout`, `capped` output. Confirmation: `(Maku).asker()` `maku.go:627-651`. |
| The reviewer's end | `reviewing()` `team.go:290-432`: `reason := r.finished(...)` `:310`, `cur.Reason = reason` `:315`, review-only `no_verdict` `:324-327`, `noVerdict` `:471-493`. No `envelope.ModelUnavailable` check; only `implementing()` calls `holdForModel` (`implement.go:1035-1037`). `holdForModel` `modelhold.go:39-59` already has a reviewer branch. |
| Where the run caps are decided | Meter `revocation` `internal/factory/meter/meter.go:1334-1353` (tokens revoke a priced run too, #465); admission `runFitsForCfg` `reconciler.go:1620-1626`, `tokensFit` `:1649-1656`, `runCapTokens` `:1661-1668`, `usdCapped` `:1702`, `taskLimit` `:1707`; USD defaults from tokens `config.go:1997-2006`. |
| What the pod is told | `runctl.Pod` `internal/runctl/pod.go:161`: prices at `:200-203`, no cap. The USD cap is the annotation `runs.AnnMaxMicroUSD` (`internal/factory/runs/runs.go:64-67`), set only for ceiling tasks (`implement.go:419-421`). |
| The harness | One `agent_run.py` for both images (`images/maku-opencode/Dockerfile:60-76`, `driver_for` `agent_run.py:366-377`). `StepLog` `:1495`, `scoper_count` `:1584-1599`, `cache_stats` `:1601-1622`, `describe` `:1630`, `stall_watch` `:1827-1840`, `drive` `:2273-2306`, `scoper_poll` `:2240-2248`, `checkpoint` `:2479`, `disrupted` `:2653-2665`, `main` `:2714`. The "no-commit watchdog" is the loop policy's stall rule (`loop_policy.py:16-18`, `State` `:304-331`). |
| The retried run's brief | `nextImplementer` `watch.go:53-130`; the first-brief branch `:77-98` (no PR yet); `resumeNoticeFor` `text.go:809-825`; `branchPushed` `implement.go:1190`. Run end reasons live on `status.runs[].reason`. |
| The revision's admission | `queued` `reconciler.go:1819-1834`: `NextRole` is empty for a revision, so `runFitsForCfg(cfg, t, "")` asks for a whole run; `implementerSpec` `implement.go:233-246` caps it at `RunTokens`. |

## Spec deviations (whole plan)

1. **Unmerged share is computed from Task records, not from `task_usd_total`.** `maku stages` folds Tasks; the metric and the fold both split on the task outcome (`accepted`/`merged_human` against the rest), so the two numbers agree. The PromQL is given in `reference/metrics.md` for adopters who read the metric.
2. **"The reference config comment 'token caps apply only to unpriced runs'" does not exist** (no hit in Go, charts, config or website). `reference/budgets.md:10-12` says the opposite (#465). Slice 6 rewrites those lines; D11 decides.
3. **Slice 4's item 7 (a reviewer rate limit narrated as `model_unavailable_quota`) is delivered by slice 5**, the same code path; slice 4 tests the narration in slice 5's test.
4. **There is no separate no-commit watchdog in the harness**: it is the loop policy's stall rule, on when `AGENT_LOOP` is set (implementer runs under a loop policy). Slice 7 adds warn-then-save to it; runs without a loop policy keep only the budget self-stop.
5. **Slice 7 needs one optional config field**: `prices.<alias>.cacheRead` on the run-controller's gateway price row (`internal/runctl/config.go:235-236`). Without a cache-read rate the harness would price cache reads at the input rate and warn several times too early. Unset, it falls back to the input rate (warns early, never late).
6. **`human_merged` is "a maintainer's APPROVED review of the merged head exists"**, not "the merging person approved it": GitHub's merged-by login and the approval's author need not match (an admin merging a colleague's approved head is not a bypass of review).

---

# Slice 1: merge path on the Task and `pr_outcomes_total`; `maku stages` merges by path and unmerged share (D8, D23)

Branch `feat/merge-path`.

## Task 1: Record how each pull request merged

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go:1368-1378` (add `MergePath` after `ApprovedBy`)
- Create: `internal/factory/reconciler/mergepath.go`
- Modify: `internal/factory/reconciler/merge.go:30-42` (`mergedOutcome`), `:63-67` (`awaitingCI`), `:1334`, `:1348-1354` (`autoMerging`)
- Modify: `internal/factory/reconciler/implement.go:1524-1525` (`prEnded`)
- Modify: `internal/factory/fmetrics/fmetrics.go:46-48`, `:496-497`, `:996-998`
- Test: `internal/factory/reconciler/mergepath_test.go` (create), `internal/factory/reconciler/agentmerge_test.go:20-50`, `internal/factory/reconciler/reconciler_test.go:670`, `internal/factory/fmetrics/fmetrics_test.go:125,158`
- Regenerate: `config/crd/`, `charts/` CRD copies (`task crd:gen`)

**Interfaces:**
- Produces: `PullRequestRef.MergePath string` (`json:"mergePath,omitempty"`, enum `auto;approved;human;by_hand;bypass;agent`); `byDesignReasons map[string]bool`; `approvedMergedHead(rc *config.Repository, pr forge.PR) bool`; `(*Reconciler).countMerge(ctx context.Context, t *v1alpha1.Task, class, outcome string)`. Outcome values `by_hand_merged` and `bypass_merged` join `outcomes()`.

- [x] **Step 1: Write the failing reconciler test** `internal/factory/reconciler/mergepath_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D23: a merge the merger did not make is human_merged only when a maintainer approved the merged
// head, by_hand_merged on a path the gate never merges, and bypass_merged otherwise. The Task
// records the same path the metric counts.
func TestAHumanMergeIsRecordedByItsPath(t *testing.T) {
	for name, c := range map[string]struct {
		phase, reason string
		reviews       []forge.Review
		outcome, path string
	}{
		"an approved head, merged by hand": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc"}}, "human_merged", "human"},
		"an approval of an older head": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "old"}}, "bypass_merged", "bypass"},
		"an approval by a stranger": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "someone", State: "APPROVED", Commit: "abc"}}, "bypass_merged", "bypass"},
		"no approval, at the gate":   {v1alpha1.PhaseAwaitingCI, "", nil, "bypass_merged", "bypass"},
		"a gate path, by design":     {v1alpha1.PhaseAwaitingHuman, "gate_path", nil, "by_hand_merged", "by_hand"},
		"a run skill, by design":     {v1alpha1.PhaseAwaitingHuman, "skill_path", nil, "by_hand_merged", "by_hand"},
		"an escalated task's bypass": {v1alpha1.PhaseEscalated, "budget-run", nil, "bypass_merged", "bypass"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, c.phase)
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Reason = c.reason })
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "def",
				Author: "ogenki-agents[bot]", HeadRef: "agent/3buqdlot", HeadSHA: "abc", Reviews: c.reviews})
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.PullRequest.MergePath != c.path {
				t.Fatalf("%s %s path %q, want Done %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.MergePath, c.path)
			}
			if !slices.Contains(g.metrics.recorded, "pr docs-links "+c.outcome) {
				t.Fatalf("want %s: %q", c.outcome, g.metrics.recorded)
			}
		})
	}
}

// The merger's own merges carry their path too.
func TestTheMergersMergeRecordsItsPath(t *testing.T) {
	for how, want := range map[string]string{"class": "auto", "approved": "approved"} {
		t.Run(how, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAutoMerging)
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.PullRequest.MergedHow = how })
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "ogenki-agent-merger[bot]",
				MergeCommitSHA: "def", Author: "ogenki-agents[bot]", HeadRef: "agent/3buqdlot", HeadSHA: "abc"})
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.PullRequest.MergePath != want {
				t.Fatalf("path %q, want %q", tk.Status.PullRequest.MergePath, want)
			}
		})
	}
}
```

- [x] **Step 2: Run it and see it fail to compile** (`MergePath` does not exist):

Run: `go test ./internal/factory/reconciler -run 'TestAHumanMergeIsRecordedByItsPath|TestTheMergersMergeRecordsItsPath' -race -count=1`
Expected: FAIL, `tk.Status.PullRequest.MergePath undefined`.

- [x] **Step 3: Add the field** in `api/factory/v1alpha1/task_types.go`, right after `ApprovedBy` (`:1378`):

```go
	// MergePath is how the pull request was merged, as pr_outcomes_total counts it: auto (the
	// merger, on the class's conditions), approved (the merger, on a maintainer's approval), human
	// (a person merged a head a maintainer approved), by_hand (a path the gate never merges: a run
	// skill, a gate path, an upkeep or steering path), bypass (a person merged a head no maintainer
	// approved) or agent (the agents App merged it). Empty until merged, and on Tasks merged before
	// it was recorded.
	// +kubebuilder:validation:Enum=auto;approved;human;by_hand;bypass;agent
	// +optional
	MergePath string `json:"mergePath,omitempty"`
```

Run: `task crd:gen`
Expected: `config/crd/` and the charts' CRD copies change; `git diff --stat` lists them.

- [x] **Step 4: Create `internal/factory/reconciler/mergepath.go`:**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
)

// byDesignReasons are the hand-offs no approval merges by design: a person with the ruleset's
// bypass merges them after reading them. A merge of one is by_hand_merged, never a bypass.
var byDesignReasons = map[string]bool{"skill_path": true, skillscan.HoldReason: true, "gate_path": true,
	"upkeep_path": true, "steering_path": true}

// approvedMergedHead: a maintainer's APPROVED review names the merged head.
func approvedMergedHead(rc *config.Repository, pr forge.PR) bool {
	for _, rv := range pr.Reviews {
		if rv.State == "APPROVED" && rv.Commit != "" && rv.Commit == pr.HeadSHA && rc.IsMaintainer(rv.Author) {
			return true
		}
	}
	return false
}

// countMerge counts a merge's outcome and records its path on the Task, the one place both are set.
func (r *Reconciler) countMerge(ctx context.Context, t *v1alpha1.Task, class, outcome string) {
	if ref := t.Status.PullRequest; ref != nil && strings.HasSuffix(outcome, "_merged") {
		ref.MergePath = strings.TrimSuffix(outcome, "_merged")
	}
	record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, outcome) })
}
```

(`skillscan.HoldReason` is `"skill_security"`, as `byHandReasons` `merge.go:555-558` spells it.)

- [x] **Step 5: Classify in `mergedOutcome`** (`merge.go:30-42`), replacing its body's first `return "human_merged"`:

```go
// mergedOutcome is the outcome of a merge the merger App did not make (D23): agent_merged when the
// agents App made it (PR12, logged at error level), by_hand_merged on a by-design path,
// human_merged when a maintainer approved the merged head, else bypass_merged.
func (r *Reconciler) mergedOutcome(cfg *config.Config, t *v1alpha1.Task, pr forge.PR) string {
	if cfg.AgentsLogin != "" && forge.SameLogin(pr.MergedBy, cfg.AgentsLogin) {
		r.log().Error("the agents App merged a pull request: an agent token merged past the factory's own merge",
			"task.id", t.Name, "pr", pr.Number, "merged_by", pr.MergedBy, "merge_commit", pr.MergeCommitSHA)
		return "agent_merged"
	}
	ref := t.Status.PullRequest
	switch {
	case byDesignReasons[t.Status.Reason] || (ref != nil && byDesignReasons[ref.HandedOffReason]):
		return "by_hand_merged"
	case approvedMergedHead(r.repo(cfg, t), pr):
		return "human_merged"
	}
	return "bypass_merged"
}
```

- [x] **Step 6: Route every merge count through `countMerge`.** Replace each `record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, X) })` whose `X` is a merge:
  - `merge.go:65` (`awaitingCI`): `r.countMerge(ctx, t, class, outcome)`
  - `merge.go:1334` (`autoMerging`, approved): `r.countMerge(ctx, t, class, "approved_merged")`
  - `merge.go:1349` (`autoMerging`, a human's): `r.countMerge(ctx, t, class, outcome)`
  - `merge.go:1354` (`autoMerging`, the class's): `r.countMerge(ctx, t, class, "auto_merged")`
  - `implement.go:1525` (`prEnded`): `r.countMerge(ctx, t, class, outcome)`

  The `"closed"`, `"reverted"` and `"follow_up"` counts stay as they are.

- [x] **Step 7: Widen the metric's vocabulary** (`fmetrics.go:46-48`):

```go
func outcomes() []string {
	return []string{"auto_merged", "approved_merged", "human_merged", "by_hand_merged", "bypass_merged", "agent_merged",
		"closed", "reverted", "follow_up"}
}
```

and the description at `:497`: `"PR outcomes by class: auto_merged, approved_merged, human_merged (a person merged a head a maintainer approved), by_hand_merged (a by-design by-hand path), bypass_merged (no approval of the merged head), agent_merged, closed, reverted, follow_up (§7, SC-11, AM1, D11)."`; the `PROutcome` doc comment at `:996-998` lists the same values.

- [x] **Step 8: Update the tests that pinned the old meaning.**
  - `agentmerge_test.go:26,28`: `"human_merged"` becomes `"bypass_merged"` (the rig's PR has no approval), and the `other` map at `:43` becomes `map[string]string{"agent_merged": "bypass_merged", "bypass_merged": "agent_merged"}`.
  - `reconciler_test.go:670`: `"pr review human_merged"` becomes `"pr review bypass_merged"`; `:677` `pr human_merged system:factory` becomes `pr bypass_merged system:factory`.
  - `fmetrics_test.go`: add `s.PROutcome(ctx, "docs-links", "bypass_merged")` after `:125` and the line `` `maku_factory_pr_outcomes_total{class="docs-links",outcome="bypass_merged",principal="other",repository="other"} 1`, `` to the `want` list after `:158`.

- [x] **Step 9: Run the packages:**

Run: `go test ./internal/factory/reconciler ./internal/factory/fmetrics -race -count=1`
Expected: PASS.

- [x] **Step 10: Commit**

```bash
git add api/factory/v1alpha1/task_types.go config/crd charts internal/factory/reconciler internal/factory/fmetrics
git commit -m "feat(factory): record each pull request's merge path and split human merges"
```

## Task 2: `maku stages` prints merges by path and the unmerged share; docs and dashboards

**Files:**
- Modify: `internal/factory/stages/report.go:35-42` (`Report`), `:143-194` (`Fold` loop), `:350-355` (beside `isMerged`)
- Modify: `internal/app/maku.go:1760-1762` (after the header line of `(Maku).stages`)
- Test: `internal/factory/stages/report_test.go`, `internal/app/maku_test.go` (after `TestMakuStagesByModel`, `:1633-1656`)
- Modify: `website/content/docs/reference/metrics.md:133`, `website/content/docs/reference/cli.md:108`
- Modify: `charts/agent-factory/files/dashboards/agents-overview.json:1292`, `agent-identity.json:403,409`, `agent-factory.json:181`

**Interfaces:**
- Consumes: `PullRequestRef.MergePath` (Task 1).
- Produces: `stages.Report.MergesByPath map[string]int` (`json:"mergesByPath,omitempty"`), `stages.Report.USD float64` (`json:"usd"`), `stages.Report.UnmergedUSD float64` (`json:"unmergedUSD"`); `mergePathOf(t *v1alpha1.Task) string` (`"unrecorded"` when empty).

- [x] **Step 1: Write the failing fold test** (append to `internal/factory/stages/report_test.go`; add `"maps"` to its imports):

```go
// D23: the report counts merged tasks by their merge path and the share of spend on tasks that never merged.
func TestTheReportCountsMergesByPathAndTheUnmergedShare(t *testing.T) {
	merged := func(path string, micro int64) v1alpha1.Task {
		tk := ended("docs", "accepted", stage("implement", micro, ""))
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 1, MergePath: path}
		return tk
	}
	tasks := []v1alpha1.Task{merged("approved", 1_000_000), merged("bypass", 1_000_000), merged("", 500_000),
		ended("docs", "failed", stage("implement", 2_500_000, ""))}
	for i := range tasks {
		tasks[i].Name = fmt.Sprintf("a%07d", i)
	}
	rep := Fold("owner/repo", tasks, 500)
	if want := map[string]int{"approved": 1, "bypass": 1, "unrecorded": 1}; !maps.Equal(rep.MergesByPath, want) {
		t.Fatalf("merges by path %v, want %v", rep.MergesByPath, want)
	}
	if rep.USD != 5 || rep.UnmergedUSD != 2.5 {
		t.Fatalf("usd %v unmerged %v, want 5 and 2.5", rep.USD, rep.UnmergedUSD)
	}
}
```

- [x] **Step 2: Run it and see it fail:**

Run: `go test ./internal/factory/stages -run TestTheReportCountsMergesByPathAndTheUnmergedShare -race -count=1`
Expected: FAIL, `rep.MergesByPath undefined`.

- [x] **Step 3: Implement.** In `Report` (`report.go:35-42`) add after `Merged`:

```go
	// MergesByPath counts merged tasks by status.pullRequest.mergePath (D23); "unrecorded" for
	// Tasks merged before the path was recorded.
	MergesByPath map[string]int `json:"mergesByPath,omitempty"`
	// USD is every folded task's spend; UnmergedUSD the part spent on tasks that never merged.
	USD         float64 `json:"usd"`
	UnmergedUSD float64 `json:"unmergedUSD"`
```

In `Fold`, keep two micro-dollar sums beside `rep` (`var total, unmerged int64`), and in the loop at `:145-151`:

```go
		rep.Tasks++
		merged := isMerged(t)
		micro := taskMicroUSD(t)
		total += micro
		if merged {
			rep.Merged++
			if rep.MergesByPath == nil {
				rep.MergesByPath = map[string]int{}
			}
			rep.MergesByPath[mergePathOf(t)]++
		} else {
			unmerged += micro
		}
```

and after the loop: `rep.USD, rep.UnmergedUSD = roundCents(float64(total)/1e6), roundCents(float64(unmerged)/1e6)`. Beside `isMerged`:

```go
// mergePathOf is a merged task's recorded merge path, "unrecorded" before it was recorded.
func mergePathOf(t *v1alpha1.Task) string {
	if pr := t.Status.PullRequest; pr != nil && pr.MergePath != "" {
		return pr.MergePath
	}
	return "unrecorded"
}
```

Run: `go test ./internal/factory/stages -race -count=1`
Expected: PASS.

- [x] **Step 4: Write the failing CLI test** (append to `internal/app/maku_test.go`):

```go
// D8, D23: maku stages prints the two exit numbers: merges by path, and the unmerged share of spend.
func TestMakuStagesPrintsMergesByPathAndTheUnmergedShare(t *testing.T) {
	b := newMakuBroker(t)
	b.stages = &stages.Report{Repository: "acme/app", Tasks: 5, Merged: 4, USD: 10, UnmergedUSD: 1.5,
		MergesByPath: map[string]int{"approved": 2, "by_hand": 1, "bypass": 1}, Classes: []stages.ClassReport{}}
	r, out := configured(t, b)
	if err := r.Run(t.Context(), []string{"stages", "--repository", "acme/app"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"merges by path: approved 2 · by_hand 1 · bypass 1",
		"unmerged spend: $1.50 of $10.00 (15%)"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, out.String())
		}
	}
}
```

Run: `go test ./internal/app -run TestMakuStagesPrintsMergesByPathAndTheUnmergedShare -race -count=1`
Expected: FAIL, the lines are missing.

- [x] **Step 5: Print them** in `(Maku).stages`, right after the header `Fprintf` (`maku.go:1760-1762`), before the `if by == "model"` branch:

```go
	if len(rep.MergesByPath) > 0 {
		parts := make([]string, 0, len(rep.MergesByPath))
		for _, p := range slices.Sorted(maps.Keys(rep.MergesByPath)) {
			parts = append(parts, fmt.Sprintf("%s %d", maku.SafeText(p), rep.MergesByPath[p]))
		}
		if _, err := fmt.Fprintf(r.Out, "merges by path: %s\n", strings.Join(parts, " · ")); err != nil {
			return err
		}
	}
	if rep.USD > 0 {
		if _, err := fmt.Fprintf(r.Out, "unmerged spend: %s of %s (%.0f%%)\n", roomview.Dollars(rep.UnmergedUSD),
			roomview.Dollars(rep.USD), 100*rep.UnmergedUSD/rep.USD); err != nil {
			return err
		}
	}
```

(add `"maps"` and `"slices"` to `maku.go`'s imports if absent).

Run: `go test ./internal/app -run 'TestMakuStages' -race -count=1`
Expected: PASS.

- [x] **Step 6: Docs and dashboards.**
  - `reference/metrics.md:133`: list `by_hand_merged` ("a person merged a by-design by-hand path: a run skill, a gate path, an upkeep or steering path") and `bypass_merged` ("a person merged a head no maintainer approved") beside `human_merged`, now "a person merged a head a maintainer approved". Under the table add: "The share of spend on tasks that never merged: `sum(maku_factory_task_usd_total{outcome!~\"accepted|merged_human\"}) / sum(maku_factory_task_usd_total)`; `maku stages` prints the same share from the Task records."
  - `reference/cli.md:108` (`stages` row): append "The first lines give merged tasks by merge path (`auto`, `approved`, `human`, `by_hand`, `bypass`, `agent`, `unrecorded` for tasks merged before the path was recorded) and the unmerged share of spend; `--json` carries them as `mergesByPath`, `usd` and `unmergedUSD`."
  - Dashboards: each regex `outcome=~"auto_merged|human_merged|approved_merged"` becomes `outcome=~"auto_merged|human_merged|approved_merged|by_hand_merged|bypass_merged"` (`agents-overview.json:1292`, `agent-identity.json:403` and `:409`); the description at `agent-factory.json:181` names the two new values.

Run: `task docs && bash charts/agent-factory/tests/monitoring/dashboards.sh`
Expected: both exit 0.

- [x] **Step 7: Gate, commit, PR**

```bash
task check
git add internal/factory/stages internal/app website/content/docs/reference charts/agent-factory/files/dashboards
git commit -m "feat(stages): print merges by path and the unmerged share of spend"
git push -u origin feat/merge-path
gh pr create --title "feat: record merge paths and print the finish-line numbers" --body "Splits human merges into human_merged, by_hand_merged and bypass_merged on the Task (status.pullRequest.mergePath) and in maku_factory_pr_outcomes_total, and makes maku stages print merges by path and the unmerged share of spend. Slice 1 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 2: a stopped run with an open PR goes to the reviewer; the factory vouches for the head (D13)

Branch `feat/stopped-run-reviewed`.

**Spec deviations:** none. The vouch is recorded on the stopped run's record (`status.runs[].vouchedHeadSHA`), not appended to the room: the room's reports stay agent-authenticated, and the factory's own status is the trusted record.

## Task 3: The factory vouches for a stopped run's head

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go:1100-1105` (`RunRecord`, after `HeadSHA`)
- Modify: `internal/factory/reconciler/merge.go:919-938` (`reportedHead`)
- Create: `internal/factory/reconciler/vouch.go`
- Modify: `internal/factory/reconciler/implement.go:1124-1138` (the final `switch` of `implementing`)
- Test: `internal/factory/reconciler/vouch_test.go` (create)
- Regenerate: `task crd:gen`

**Interfaces:**
- Produces: `RunRecord.VouchedHeadSHA string` (`json:"vouchedHeadSHA,omitempty"`, MaxLength 64); `stoppedWithPR map[string]bool`; `(*Reconciler).afterStoppedWriter(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error`; `vouchedHead(t *v1alpha1.Task) string`.
- Consumes: `factoryCommits`, `factoryPushed`, `pushDeadline`, `afterWriter`.

- [x] **Step 1: Write the failing test** `internal/factory/reconciler/vouch_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// stoppedRig runs a pair task's implementer, rid(0), to a stop with PR 12 open at head1: commits
// are the PR's commits, pushes the branch's activity, newest first.
func stoppedRig(t *testing.T, phase, reason string, commits []forge.Commit, pushes ...forge.Push) *rig {
	t.Helper()
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Cfg.Current().AgentsLogin = agentsApp
	g.r.Triage = staticWith("pair")
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.f.SetCommits(12, commits...)
	g.f.SetActivity("agent/3buqdlot", pushes...)
	g.finish(rid(0), phase, reason)
	return g
}

func agentCommit(sha string) forge.Commit {
	return forge.Commit{SHA: sha, Message: "feat: x\n\nAgent-Run: " + rid(0)}
}

func appCreated(head string) forge.Push {
	return forge.Push{Type: "branch_creation", Actor: agentsApp, Before: strings.Repeat("0", 40), After: head}
}

// D13: a run stopped with its pull request open, whose head the factory can vouch for (every commit
// claims one of the task's implementer runs, every push is the agents App's), goes to the reviewer
// instead of escalating, and the gate then treats the head as reported.
func TestAStoppedRunsPullRequestGoesToTheReviewer(t *testing.T) {
	for _, c := range []struct{ phase, reason string }{
		{"BudgetExhausted", "budget-run"}, {"Failed", "stalled"}, {"Failed", "not_met"},
	} {
		t.Run(c.reason, func(t *testing.T) {
			g := stoppedRig(t, c.phase, c.reason, []forge.Commit{agentCommit(head1)}, appCreated(head1))
			tk := g.reconcile(t, "3buqdlot", 2)
			if tk.Status.Phase != v1alpha1.PhaseReviewing || g.runs.specs[rid(1)].Role != "reviewer" {
				t.Fatalf("%s %s: want a reviewer", tk.Status.Phase, tk.Status.Reason)
			}
			if got := tk.Status.Runs[0].VouchedHeadSHA; got != head1 {
				t.Fatalf("vouched %q, want %q", got, head1)
			}
			if got, err := g.r.reportedHead(t.Context(), tk); err != nil || got != head1 {
				t.Fatalf("reported %q %v: the vouched head is the reported one", got, err)
			}
		})
	}
}

// The security note of D13: a human commit or a human push on a stopped run's branch never reaches
// the reviewer or the merger; the task escalates as it did before.
func TestAStoppedRunsHeadWithAHumanCommitStaysByHand(t *testing.T) {
	human := "9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d"
	for name, c := range map[string]struct {
		commits []forge.Commit
		pushes  []forge.Push
	}{
		"a commit without the trailer": {[]forge.Commit{agentCommit(human[:40]), {SHA: head1, Message: "fix by hand"}},
			[]forge.Push{appCreated(head1)}},
		"a push by a person": {[]forge.Commit{agentCommit(head1)},
			[]forge.Push{{Type: "push", Actor: "Smana", Before: human, After: head1}, appCreated(human)}},
		"the commit list truncated": {nil, []forge.Push{appCreated(head1)}},
	} {
		t.Run(name, func(t *testing.T) {
			g := stoppedRig(t, "BudgetExhausted", "budget-run", c.commits, c.pushes...)
			if c.commits == nil {
				g.f.SetCommitsTruncated(12)
			}
			g.r.Now = func() time.Time { return now.Add(time.Hour) } // past pushRecordGrace
			tk := g.reconcile(t, "3buqdlot", 2)
			if tk.Status.Phase == v1alpha1.PhaseReviewing || tk.Status.Runs[0].VouchedHeadSHA != "" {
				t.Fatalf("%s vouched %q: a head the factory cannot vouch for reached the reviewer", tk.Status.Phase, tk.Status.Runs[0].VouchedHeadSHA)
			}
			for _, s := range g.runs.specs {
				if s.Role == "reviewer" {
					t.Fatalf("a reviewer started on %s", name)
				}
			}
		})
	}
}
```

(add `"time"` to the imports; `staticWith`, `pr12At`, `head1`, `agentsApp`, `(*rig).finish` are the existing helpers of `team_test.go:33-84` and `tester_test.go:153`.)

- [x] **Step 2: Run it and see it fail to compile:**

Run: `go test ./internal/factory/reconciler -run 'TestAStoppedRuns' -race -count=1`
Expected: FAIL, `VouchedHeadSHA undefined`.

- [x] **Step 3: Add the field** to `RunRecord` after `HeadSHA` (`task_types.go:1105`):

```go
	// VouchedHeadSHA is the head of an implementer run that stopped with its pull request open,
	// vouched for by the factory itself: every commit claims one of the task's implementer runs and
	// every push of the branch is the agents App's (D13). It stands for the report the stopped run
	// never made; any later push moves the head away from it.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	VouchedHeadSHA string `json:"vouchedHeadSHA,omitempty"`
```

Run: `task crd:gen`

- [x] **Step 4: Create `internal/factory/reconciler/vouch.go`:**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
)

// stoppedWithPR are the implementer run ends whose open pull request goes to the reviewer (D13):
// the run spent its cap, stalled, or its judge was not satisfied. The reviewer decides whether the
// work is complete.
var stoppedWithPR = map[string]bool{"budget-run": true, envelope.EndStalled: true, envelope.EndNotMet: true}

// vouchedHead is the head the factory vouched for on the task's newest implementer run, "" when
// that run reported its own head or was not vouched for.
func vouchedHead(t *v1alpha1.Task) string {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if t.Status.Runs[i].Role == "implementer" {
			return t.Status.Runs[i].VouchedHeadSHA
		}
	}
	return ""
}

// afterStoppedWriter is D13: a stopped run never reports its head, so the factory vouches for it
// with the evidence humanCommit reads, the commits' trailers and the App's pushes. Vouched, the
// head is recorded on the run and the task goes on as a finished writer does; otherwise the pull
// request stays by-hand and the task escalates for reason, as before.
func (r *Reconciler) afterStoppedWriter(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return err
	}
	if pr.State != "OPEN" || pr.HeadSHA == "" {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	ok, err := r.factoryCommits(ctx, t, pr.HeadSHA)
	if err != nil {
		return err
	}
	if ok {
		pushed, err := r.factoryPushed(ctx, cfg, t, pr.HeadSHA)
		if err != nil {
			return err
		}
		switch {
		case pushed == pushUnrecorded && r.Now().Before(pushDeadline(t)):
			return nil // GitHub records the push a little after it lands: the next reconcile reads it again
		case pushed != pushFactory:
			ok = false
		}
	}
	if !ok {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	current(t).VouchedHeadSHA = pr.HeadSHA
	t.Status.PullRequest.HeadSHA = pr.HeadSHA
	r.log().Info("a stopped run's head is vouched for: the reviewer reads it", "task.id", t.Name,
		"run.id", current(t).ID, "reason", reason, "head", pr.HeadSHA)
	return r.afterWriter(ctx, cfg, t)
}
```

- [x] **Step 5: Make the vouched head the reported one.** At the end of `reportedHead` (`merge.go:937`), replace `return head, nil` with:

```go
	if v := vouchedHead(t); v != "" {
		return v, nil // D13: the newest implementer run stopped and the factory vouched for its head
	}
	return head, nil
```

(the newest implementer run decides: a later run that finishes reports its own head and carries no vouch.)

- [x] **Step 6: Route the stop** in `implementing()`'s final `switch` (`implement.go:1124`), as its second case:

```go
	case t.Status.PullRequest != nil && current(t).Role == "implementer" && stoppedWithPR[reason]:
		return r.afterStoppedWriter(ctx, cfg, t, reason)
```

- [x] **Step 7: Run the reconciler package** (the new tests and everything that escalated a stopped run before):

Run: `go test ./internal/factory/reconciler -race -count=1`
Expected: PASS. If an existing test asserted that a `budget-run`, `stalled` or `not_met` run **with an open PR** escalates, it now reads either Reviewing (when its fixture's commits and pushes are the factory's) or the same escalation (when they are not): update the assertion to the D13 behaviour and keep the test's name truthful.

- [x] **Step 8: Docs.** `website/content/docs/use/workflow/when-things-go-wrong.md`: in the section on runs that stop at their budget, add: "A run that stops at its budget, stalls, or whose acceptance check is not met, with its pull request already open, still goes to the reviewer when every commit on the branch is the factory's own; the reviewer decides whether the work is complete. A commit or push by anyone else keeps the pull request with a maintainer."

Run: `task docs`
Expected: exit 0.

- [x] **Step 9: Gate, commit, PR**

```bash
task check
git add api/factory/v1alpha1 config/crd charts internal/factory/reconciler website/content/docs/use/workflow/when-things-go-wrong.md
git commit -m "feat(factory): review a stopped run's open pull request when the factory can vouch for its head"
git push -u origin feat/stopped-run-reviewed
gh pr create --title "feat: send a stopped run's pull request to the reviewer" --body "A run stopped at its budget, stalled or not_met with its PR open goes to the reviewer once the factory vouches for its head (Agent-Run trailers of the task's runs, pushes by the agents App). Any foreign commit or pusher keeps the PR by-hand. Slice 2 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 3: `maku approve` (D10, D16, D17)

Branch `feat/maku-approve`.

**Spec deviations:** the "immediate reconcile" needs a new factory route (`POST /v1/tasks/{task}/approvals`) and a new room act kind (`approve`): the CLI only reaches the factory through the broker, and the broker only patches Tasks through the factory's routes. The annotation (`agents.ogenki.io/approved-head`) is written by that route; any Task patch reconciles at once (no predicate on the watch). The approval itself is posted by the developer's `gh`; the factory never posts or trusts an approval it did not read from GitHub.

## Task 4: The factory reads an approved head at once, stops a running reviewer, and polls an escalated PR every 30 s

**Files:**
- Modify: `api/factory/v1alpha1/task_phases.go` (beside `AnnotationStop`, `:50`)
- Create: `internal/factory/api/approve.go`; Modify: `internal/factory/api/server.go:270-279`
- Create: `internal/factory/reconciler/approvenow.go`; Modify: `internal/factory/reconciler/reconciler.go:540-543`, `:598-599`
- Modify: `internal/factory/reasons/reasons.go` (table, alphabetical)
- Test: `internal/factory/api/approve_test.go` (create), `internal/factory/reconciler/approvenow_test.go` (create), `internal/factory/reconciler/watch_test.go:1023-1033`

**Interfaces:**
- Produces: `v1alpha1.AnnotationApprovedHead = "agents.ogenki.io/approved-head"`; route `POST /v1/tasks/{task}/approvals` body `{"head":"<40-hex>"}` answering `ActResult{Result: "approve_noted"}` or `not_linked`, `not_maintainer`, `unknown_task`, `not_running`; `(*Reconciler).approveNow(ctx, cfg, t) (bool, error)`; reason `approved_early`.

- [x] **Step 1: Write the failing reconciler tests** `internal/factory/reconciler/approvenow_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// D16, D17: an approval of the head the reviewer is reading, announced by maku approve's
// annotation, stops the reviewer (its spend saved) and takes the task to the merge gate at once.
func TestAnEarlyApprovalStopsTheReviewer(t *testing.T) {
	for name, c := range map[string]struct {
		approved, annotated string
		toGate              bool
	}{
		"the head the reviewer reads":      {head1, head1, true},
		"no approval on GitHub yet":        {"", head1, false},
		"an approval of another head":      {head2, head1, false},
		"an annotation of another head":    {head1, head2, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := pairRig(t)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			p := pr12At(head1)
			if c.approved != "" {
				p.Reviews = []forge.Review{{ID: 9, Author: "Smana", State: "APPROVED", Commit: c.approved, At: now}}
			}
			g.f.SetPR(p)
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Annotations = map[string]string{v1alpha1.AnnotationApprovedHead: c.annotated}
			})
			tk := g.reconcile(t, "3buqdlot", 1)
			stopped := g.runs.patches[rid(1)][runs.AnnRevoked] == "manual"
			if c.toGate != (tk.Status.Phase == v1alpha1.PhaseAwaitingCI) || c.toGate != stopped {
				t.Fatalf("%s %s, reviewer stopped %t, want to the gate %t", tk.Status.Phase, tk.Status.Reason, stopped, c.toGate)
			}
			if c.toGate && tk.Status.Runs[1].Reason != "approved_early" {
				t.Fatalf("the reviewer's record: %+v", tk.Status.Runs[1])
			}
		})
	}
}

// D16: an Escalated task with an open pull request is read on the task poll, so a maintainer's
// approval or hand merge is seen within 30 s; without one it keeps the slow escalated poll.
func TestAnEscalatedTaskWithAnOpenPullRequestIsReadOnTheTaskPoll(t *testing.T) {
	g := newRig(t, escalatedTask(true), roomOf("3buqdlot"))
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", HeadSHA: "abc", HeadRef: "agent/3buqdlot", Author: "ogenki-agents[bot]"})
	res, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot"))
	if err != nil || res.RequeueAfter != 30*time.Second {
		t.Fatalf("%v %v, want the 30 s task poll", res, err)
	}
}
```

- [x] **Step 2: Run them and see them fail:**

Run: `go test ./internal/factory/reconciler -run 'TestAnEarlyApprovalStopsTheReviewer|TestAnEscalatedTaskWithAnOpenPullRequestIsReadOnTheTaskPoll' -race -count=1`
Expected: FAIL (`AnnotationApprovedHead` undefined).

- [x] **Step 3: Add the annotation** to `api/factory/v1alpha1/task_phases.go` after `AnnotationStop`:

```go
// AnnotationApprovedHead is the head a maintainer just approved with maku approve, written by the
// approvals route: its patch reconciles the task at once, and a reviewer still reading that head is
// stopped. The factory reads the approval itself from GitHub; the annotation only says "look now".
const AnnotationApprovedHead = "agents.ogenki.io/approved-head"

// AnnotationApprovedAt is a monotonic RFC3339Nano timestamp written alongside AnnotationApprovedHead
// so re-approving the same head always bumps ResourceVersion and triggers an immediate reconcile.
const AnnotationApprovedAt = "agents.ogenki.io/approved-at"
```

- [x] **Step 4: Create `internal/factory/reconciler/approvenow.go`:**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// reasonApprovedEarly ends a reviewer run a maintainer's approval made unnecessary (D17).
const reasonApprovedEarly = "approved_early"

// approveNow is D16 and D17: the annotation maku approve leaves names a head a maintainer approved.
// While the reviewer still reads that head and GitHub holds a maintainer's approval of it, the
// reviewer is stopped to save its spend and the task goes to the merge gate, which arms on the
// approval as on any other (approvesHead, its one-minute settle included). Anything else leaves the
// task as it is: the annotation only says "look now".
func (r *Reconciler) approveNow(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	head := t.Annotations[v1alpha1.AnnotationApprovedHead]
	rc := r.repo(cfg, t)
	if head == "" || !rc.Merge.ApproveToMerge || t.Status.PullRequest == nil || len(t.Status.Runs) == 0 {
		return false, nil
	}
	cur := current(t)
	if t.Status.Phase != v1alpha1.PhaseReviewing || cur.Role != "reviewer" || cur.HeadSHA != head {
		return false, nil
	}
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return false, err
	}
	approved := slices.ContainsFunc(pr.Reviews, func(rv forge.Review) bool {
		return rv.State == "APPROVED" && rv.Commit == head && rc.IsMaintainer(rv.Author)
	})
	if pr.State != "OPEN" || pr.HeadSHA != head || !approved {
		return false, nil
	}
	if err := r.Runs.Annotate(ctx, cur.ID, map[string]string{runs.AnnRevoked: "manual"}); err != nil {
		return false, err
	}
	if err := r.deleteRun(ctx, cur.ID); err != nil {
		return false, err
	}
	ended := metav1.NewTime(r.Now())
	cur.Phase, cur.Reason, cur.Finished = "Revoked", reasonApprovedEarly, &ended
	t.Status.PullRequest.HeadSHA = head
	r.to(t, v1alpha1.PhaseAwaitingCI, "maintainer_approved")
	r.log().Info("a maintainer approved the head under review: the reviewer is stopped", "task.id", t.Name,
		"run.id", cur.ID, "head", head)
	return true, nil
}
```

In `stepPhase` (`reconciler.go:598-599`):

```go
	case v1alpha1.PhaseReviewing:
		if done, err := r.approveNow(ctx, cfg, t); done || err != nil {
			return err
		}
		return r.reviewing(ctx, cfg, t)
```

In `Reconcile` (`reconciler.go:540-543`):

```go
	if t.Status.Phase == v1alpha1.PhaseEscalated && (t.Status.PullRequest == nil || t.Status.PullRequest.MergedAt != nil) {
		return ctrl.Result{RequeueAfter: escalatedPoll}, nil // D16: one with an open pull request is read on the task poll
	}
```

and amend `escalatedPoll`'s comment (`:207-209`): "An Escalated task with an open pull request is read on the task poll instead, so an approval or a hand merge is seen within it."

In `reasons.go`'s table add (alphabetical, after `"approval_stale"`):

```go
	"approved_early":              {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
```

Run: `go test ./internal/factory/reconciler ./internal/factory/reasons -race -count=1`
Expected: PASS. `TestAnEscalatedTaskIsPolledSlowly` (`watch_test.go:1024`) still passes: its task has no pull request.

- [x] **Step 5: Write the failing route test** `internal/factory/api/approve_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"net/http"
	"strings"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const approvedHead = "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"

func reviewingTask(name string) *factoryv1.Task {
	tk := cancelTask(name)
	tk.Status.Phase = factoryv1.PhaseReviewing
	tk.Status.PullRequest = &factoryv1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", HeadSHA: approvedHead}
	return tk
}

// D16: maku approve's route is a maintainer's with write, names a full head, and only annotates the
// task so it is read at once.
func TestTheApprovalsRouteAnnotatesTheTask(t *testing.T) {
	env := cancelEnv(t, reviewingTask("3buqdlot"))
	body := `{"head":"` + approvedHead + `"}`
	if got := actResult(t, postAct(t, env.srv, "requester", "/v1/tasks/3buqdlot/approvals", body)); got != "not_maintainer" {
		t.Fatalf("the requester, no maintainer: %q", got)
	}
	if rec := postAct(t, env.srv, "maint", "/v1/tasks/3buqdlot/approvals", `{"head":"abc"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short head: %d", rec.Code)
	}
	if got := actResult(t, postAct(t, env.srv, "maint", "/v1/tasks/3buqdlot/approvals", body)); got != "approve_noted" {
		t.Fatalf("a maintainer: %q", got)
	}
	if v := getActTask(t, env.client, "3buqdlot").Annotations[factoryv1.AnnotationApprovedHead]; v != approvedHead {
		t.Fatalf("annotation %q", v)
	}
	rec := postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/approvals", body)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "human_only") {
		t.Fatalf("a sponsored principal: %d %s", rec.Code, rec.Body.String())
	}
}
```

Run: `go test ./internal/factory/api -run TestTheApprovalsRouteAnnotatesTheTask -race -count=1`
Expected: FAIL, 404.

- [x] **Step 6: Create `internal/factory/api/approve.go`**, the cancellations handler's shape (`cancel.go:44-131`) with the maintainer rule only:

```go
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
)

// ApproveRoute is maku approve's "read it now" (D16): the developer's gh has posted the approval;
// this only annotates the task, whose patch reconciles it at once.
const ApproveRoute = "POST /v1/tasks/{task}/approvals"

// ApproveRequest names the head the maintainer approved.
type ApproveRequest struct {
	Head string `json:"head"`
}

// ActApproveNoted is the approvals route's success.
const ActApproveNoted = "approve_noted"

// approveTask annotates a live task with a pull request with the head a maintainer approved. The
// caller is a human resolved to their GitHub login through their own link, a maintainer of the
// task's repository with write there now.
func (s *Server) approveTask(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, ok := s.coordinationCaller(w, r)
	if !ok {
		return
	}
	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
		refuse(w, http.StatusForbidden, "human_only")
		return
	}
	var in ApproveRequest
	if !decodeStrict(w, r, &in) {
		return
	}
	if !envelope.ValidCommit(in.Head) || len(in.Head) != 40 {
		refuse(w, http.StatusBadRequest, "bad_head")
		return
	}
	ctx := r.Context()
	name := r.PathValue("task")
	if !envelope.ValidID(name) {
		reply(w, http.StatusOK, ActResult{Result: ActUnknownTask})
		return
	}
	for attempt := 1; ; attempt++ {
		t, found, err := s.existing(ctx, name)
		if err != nil {
			s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
			return
		}
		if !found {
			reply(w, http.StatusOK, ActResult{Result: ActUnknownTask})
			return
		}
		if attempt == 1 {
			rc := cfg.RepositoryFor(t.Spec.Repository)
			if rc == nil {
				refuse(w, http.StatusForbidden, "repository_not_allowed")
				return
			}
			login, code, reason := s.linkedLogin(ctx, p, t.Spec.Repository)
			switch reason {
			case "":
			case "not_linked":
				reply(w, http.StatusOK, ActResult{Result: ActNotLinked})
				return
			default:
				refuse(w, code, reason)
				return
			}
			canWrite, err := s.actLoginWrites(ctx, t.Spec.Repository, login)
			if err != nil {
				s.failAct(ctx, w, p.ID, "access_unverified", err)
				return
			}
			if !rc.IsMaintainer(login) || !canWrite {
				reply(w, http.StatusOK, ActResult{Result: ActNotMaintainer})
				return
			}
		}
		if factoryv1.TerminalPhase(t.Status.Phase) || t.Status.PullRequest == nil {
			reply(w, http.StatusOK, ActResult{Result: ActNotRunning})
			return
		}
		base := t.DeepCopy()
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		t.Annotations[factoryv1.AnnotationApprovedHead] = in.Head
		t.Annotations[factoryv1.AnnotationApprovedAt] = s.Now().UTC().Format(time.RFC3339Nano)
		err = s.Rooms.Patch(ctx, t, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
		if err == nil {
			reply(w, http.StatusOK, ActResult{Result: ActApproveNoted})
			return
		}
		if !apierrors.IsConflict(err) || attempt == 3 {
			s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
			return
		}
	}
}
```

Register it in `server.go` beside `CancelRoute` (`:278`): `mux.HandleFunc(ApproveRoute, s.approveTask)`. (The constant names `ActUnknownTask`, `ActNotLinked`, `ActNotMaintainer`, `ActNotRunning` are the ones `cancel.go` uses; if one is spelt differently in the package, use the package's.)

Run: `go test ./internal/factory/api ./internal/factory/reconciler -race -count=1`
Expected: PASS.

- [x] **Step 7: Commit**

```bash
git add api/factory/v1alpha1/task_phases.go internal/factory/api internal/factory/reconciler internal/factory/reasons
git commit -m "feat(factory): read a maku approve at once and stop a reviewer the approval made unnecessary"
```

## Task 5: The broker relays the `approve` act

**Files:**
- Modify: `internal/humanapi/acts.go:91-119` (interfaces), `:69-89` (`Action`), `:222-235` (`kinds`), `:330-347` (switch)
- Create: `internal/humanapi/approve.go`
- Modify: `internal/runrequest/tasks.go` (after `CancelTask`, `:147-153`)
- Test: `internal/humanapi/approve_test.go` (create), `internal/runrequest/tasks_test.go`

**Interfaces:**
- Consumes: route `POST /v1/tasks/{task}/approvals` (Task 4).
- Produces: `runrequest.Factory.ApproveTaskHuman(ctx context.Context, task, head, accessToken string) (string, error)`; `humanapi.TaskApprover`; act `{"kind":"approve","head":"<40-hex>"}`.

- [x] **Step 1: Write the failing act test** `internal/humanapi/approve_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"testing"
)

type fakeApprovals struct {
	fakeCancels
	heads []string
}

func (f *fakeApprovals) ApproveTaskHuman(_ context.Context, task, head, token string) (string, error) {
	f.heads = append(f.heads, task+" "+head+" "+token)
	return f.result, f.err
}

// D16: a room member's approve is forwarded with their own token and the head they read; the
// factory decides whether they may.
func TestTheApproveActIsForwarded(t *testing.T) {
	head := "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	a, _, _ := fixture("system:factory")
	fa := &fakeApprovals{fakeCancels: fakeCancels{result: "approve_noted"}}
	a.Cancels = fa
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: head}); f.Rejected != "" {
		t.Fatalf("%+v", f)
	}
	if len(fa.heads) != 1 || fa.heads[0] != "3kq7x2ma "+head+" tok-human:own" {
		t.Fatalf("calls %v", fa.heads)
	}
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: "abc"}); f.Rejected != rejectBadAction {
		t.Fatalf("a short head: %+v", f)
	}
	fa.result = "not_maintainer"
	if f := cancelAct(a, "human:own", Action{Kind: "approve", Head: head}); f.Rejected != "not_maintainer" {
		t.Fatalf("the factory's refusal: %+v", f)
	}
}
```

Run: `go test ./internal/humanapi -run TestTheApproveActIsForwarded -race -count=1`
Expected: FAIL (`Action.Head` undefined).

- [x] **Step 2: Implement.** `Action` gains `Head string `json:"head,omitempty"` // approve: the head the maintainer read`; `kinds` gains `"approve": policy.Chat,` (not added to `roomActKinds`: the factory's maintainer rule is the gate, as for `cancel`). Beside the other interfaces:

```go
// TaskApprover reaches the factory's approvals route with the caller's own token (D16);
// runrequest.Factory implements it.
type TaskApprover interface {
	ApproveTaskHuman(ctx context.Context, task, head, accessToken string) (string, error)
}
```

`internal/humanapi/approve.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/runrequest"
)

// approve forwards maku approve's "read it now" to POST /v1/tasks/{task}/approvals as p (D16). The
// approval itself is on GitHub, posted by the developer's own gh.
func (a *Actor) approve(ctx context.Context, p authn.Principal, room *v1alpha1.Room, act Action) (json.RawMessage, string) {
	if len(act.Head) != 40 || !envelope.ValidCommit(act.Head) {
		return nil, rejectBadAction
	}
	approver, _ := a.Cancels.(TaskApprover)
	if approver == nil || p.AccessToken == "" {
		return nil, rejectNoFactory
	}
	res, err := approver.ApproveTaskHuman(ctx, room.Name, act.Head, p.AccessToken)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		return nil, refused.Reason
	case err != nil:
		return nil, rejectNoFactory
	case res == "approve_noted":
		return envelope.Must(map[string]any{"result": res}), ""
	}
	return nil, res
}
```

In `HandleVia`'s switch (`acts.go:330-347`): `case "approve": ack.Result, why = a.approve(ctx, p, room, act)`. In `internal/runrequest/tasks.go`:

```go
// ApproveTaskHuman posts the head a maintainer approved with maku approve to POST
// /v1/tasks/{task}/approvals with accessToken (D16).
func (f Factory) ApproveTaskHuman(ctx context.Context, task, head, accessToken string) (string, error) {
	return f.postAct(ctx, "approvals", task, struct {
		Head string `json:"head"`
	}{head}, accessToken)
}
```

Add a case to the existing runrequest act-route test in `internal/runrequest/tasks_test.go` that asserts the path `/v1/tasks/3buqdlot/approvals` and body `{"head":"<sha>"}`, in the shape of that file's `CancelTask` case.

Run: `go test ./internal/humanapi ./internal/runrequest -race -count=1`
Expected: PASS.

- [x] **Step 3: Commit**

```bash
git add internal/humanapi internal/runrequest
git commit -m "feat(broker): relay a maintainer's approve act to the factory"
```

## Task 6: `maku approve <room>`

**Files:**
- Modify: `internal/maku/start.go` (after `GHAddLabel`, `:911`)
- Create: `internal/app/maku_approve.go`
- Modify: `internal/app/maku.go:46-210` (`makuUsage`), `:213-269` (`Maku` struct), `:351` (allow-list), `:392-469` (dispatch)
- Test: `internal/maku/gh_test.go`, `internal/app/maku_approve_test.go` (create)
- Modify: `website/content/docs/reference/cli.md:74-110` (table) and `:179-190` (room acts), `website/content/docs/use/workflow/merging.md` (`#approve-the-exact-head`)

**Interfaces:**
- Consumes: room act `approve` (Task 5), `GET /api/rooms/{id}/summary` (`Client.Summary`), `summary.Summary`'s `status.{phase,reasonCode,reason,next,repository,pr.{number,url,head},run.{role,outcome},lastVerdict,evidence}`.
- Produces: `maku.GHApprove(ctx context.Context, repo string, pr int, head string) error`; `Maku.Approve func(ctx context.Context, repo string, pr int, head string) error` (nil is `maku.GHApprove`); package vars `approveEvery = 5 * time.Second`, `approveFollowFor = 15 * time.Minute`, `approveStuckAfter = 3 * time.Minute`.

- [x] **Step 1: Write the failing gh test** (append to `internal/maku/gh_test.go`):

```go
// D10: the approval is the developer's own, of the exact head they were shown, each value its own
// argument: no token on argv, no shell.
func TestGHApproveArgs(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	head := "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	if err := GHApprove(t.Context(), "Smana/a", 12, head); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := "api\n-X\nPOST\nrepos/Smana/a/pulls/12/reviews\n-f\ncommit_id=" + head + "\n-f\nevent=APPROVE\n"; string(args) != want {
		t.Fatalf("%q, want %q", args, want)
	}
}
```

Run: `go test ./internal/maku -run TestGHApproveArgs -race -count=1`
Expected: FAIL, `undefined: GHApprove`.

- [x] **Step 2: Implement** after `GHAddLabel` in `start.go`:

```go
// GHApprove posts the developer's own APPROVE review of the exact head they were shown, through
// their gh (D10): gh reads its own stored login, so no credential is on argv.
func GHApprove(ctx context.Context, repo string, pr int, head string) error {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "-X", "POST", "repos/"+repo+"/pulls/"+strconv.Itoa(pr)+"/reviews", //nolint:gosec // gh, with a checked repository, a number and a checked sha, never through a shell
		"-f", "commit_id="+head, "-f", "event=APPROVE")
	var errOut bytes.Buffer
	cmd.Stderr = &capped{b: &errOut}
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh api reviews: %w: %s", err, OneLine(errOut.String()))
	}
	return nil
}
```

Run: `go test ./internal/maku -run TestGHApproveArgs -race -count=1`
Expected: PASS.

- [x] **Step 3: Write the failing command test** `internal/app/maku_approve_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

const approveHead = "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"

func approveSummary(phase, reasonCode, runRole, runOutcome string) string {
	return `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"` + phase + `","task":"26zfnuxm","repository":"acme/api","reasonCode":"` + reasonCode + `",` +
		`"reason":"words for ` + reasonCode + `","next":"the next step",` +
		`"run":{"id":"r2","role":"` + runRole + `","outcome":"` + runOutcome + `"},` +
		`"pr":{"number":12,"url":"https://github.com/acme/api/pull/12","head":"` + approveHead + `"}},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
}

// D10, D16, D17: maku approve shows the head and the evidence, asks, posts the approval of that
// exact head through gh, asks the factory to read it now, and follows the task until merged.
func TestApproveShowsAsksPostsAndFollowsToMerged(t *testing.T) {
	r, out := makuRig(t)
	defer func(e, f time.Duration) { approveEvery, approveFollowFor = e, f }(approveEvery, approveFollowFor)
	approveEvery, approveFollowFor = time.Millisecond, 5*time.Second
	summaries := []string{approveSummary("Reviewing", "", "reviewer", ""), approveSummary("AwaitingCI", "maintainer_approved", "reviewer", "revoked"),
		approveSummary("Done", "merged", "reviewer", "revoked")}
	r.broker.summary = summaries[0]
	var asked string
	r.Ask = func(q string) (bool, error) { asked = q; return true, nil }
	var posted string
	r.Approve = func(_ context.Context, repo string, pr int, head string) error {
		posted = repo + "#" + head
		r.broker.summary = summaries[1]
		go func() { time.Sleep(20 * time.Millisecond); r.broker.mu.Lock(); r.broker.summary = summaries[2]; r.broker.mu.Unlock() }()
		return nil
	}
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"PR #12 https://github.com/acme/api/pull/12", "head " + approveHead, "reviewer still running", "merged"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(asked, approveHead[:12]) || posted != "acme/api#"+approveHead {
		t.Fatalf("asked %q posted %q", asked, posted)
	}
	if len(r.broker.acts) != 1 || r.broker.acts[0]["kind"] != "approve" || r.broker.acts[0]["head"] != approveHead {
		t.Fatalf("acts %v", r.broker.acts)
	}
}

// D17: no approval while the implementer still runs; a refusal at the prompt posts nothing.
func TestApproveRefusesEarlyAndOnNo(t *testing.T) {
	r, _ := makuRig(t)
	r.broker.summary = approveSummary("Implementing", "", "implementer", "")
	r.Approve = func(context.Context, string, int, string) error { t.Fatal("posted"); return nil }
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err == nil || !strings.Contains(err.Error(), "implementer") {
		t.Fatalf("while the implementer runs: %v", err)
	}
	r.broker.summary = approveSummary("AwaitingHuman", "class_unarmed", "reviewer", "succeeded")
	r.Ask = func(string) (bool, error) { return false, nil }
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err == nil || len(r.broker.acts) != 0 {
		t.Fatalf("a no: %v %v", err, r.broker.acts)
	}
}

// D16: a task the gate keeps with a person after the approval ends the command with the exact reason.
func TestApproveSaysWhyItCannotMerge(t *testing.T) {
	r, out := makuRig(t)
	defer func(e, f, s time.Duration) { approveEvery, approveFollowFor, approveStuckAfter = e, f, s }(approveEvery, approveFollowFor, approveStuckAfter)
	approveEvery, approveFollowFor, approveStuckAfter = time.Millisecond, 5*time.Second, 10*time.Millisecond
	r.broker.summary = approveSummary("AwaitingHuman", "gate_path", "reviewer", "succeeded")
	r.Ask = func(string) (bool, error) { return true, nil }
	r.Approve = func(context.Context, string, int, string) error { return nil }
	err := r.Run(t.Context(), []string{"approve", "26zfnuxm"})
	if err == nil || !strings.Contains(err.Error(), "gate_path") || !strings.Contains(out.String(), "the next step") {
		t.Fatalf("%v\n%s", err, out.String())
	}
}
```

(The `time.Sleep` is in a test, which `forbidigo` allows. If `makuBroker.summary` is read without its mutex, take `b.mu` in the handler's read of `b.summary` at `maku_test.go` as part of this step, so `-race` passes.)

Run: `go test ./internal/app -run 'TestApprove' -race -count=1`
Expected: FAIL, `unknown command "approve"` or `r.Approve undefined`.

- [x] **Step 4: Implement `internal/app/maku_approve.go`:**

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/summary"
)

// How maku approve follows the task after the approval (D16): a summary read every approveEvery,
// for at most approveFollowFor; a task that sits with a person for approveStuckAfter after the
// approval (the gate's one-minute settle and its 30 s poll are inside it) ends the command with its
// reason. Variables so the tests run in milliseconds.
var (
	approveEvery      = 5 * time.Second
	approveFollowFor  = 15 * time.Minute
	approveStuckAfter = 3 * time.Minute
)

// approve runs `maku approve <room>` (D10, D16, D17): it shows the pull request's head and the
// evidence so far, asks, posts the developer's own approval of that exact head through gh, asks the
// factory to read the task now, then follows it until merged or until it says why it cannot merge.
func (r Maku) approve(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("approve", flag.ContinueOnError)
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("approve <room>: %w", errors.Join(err, errors.New("one room")))
	}
	room := pos[0]
	sum, err := r.readSummary(ctx, c, room)
	if err != nil {
		return err
	}
	st := sum.Status
	if st.PR == nil || st.PR.Number <= 0 || len(st.PR.Head) != 40 || !envelope.ValidCommit(st.PR.Head) || st.Repository == "" {
		return errors.New("approve: the room has no pull request with a known head")
	}
	if st.Run != nil && st.Run.Role == "implementer" && st.Run.Outcome == "" {
		return errors.New("approve: the implementer is still running: approve once it has ended")
	}
	head := st.PR.Head
	lines := []string{fmt.Sprintf("PR #%d %s", st.PR.Number, st.PR.URL), "head " + head}
	if st.Run != nil && st.Run.Role == "reviewer" && st.Run.Outcome == "" {
		lines = append(lines, "reviewer still running: approving stops it")
	} else if v := st.LastVerdict; v != nil {
		lines = append(lines, "reviewer: "+v.Verdict)
	}
	if ev := st.Evidence; ev != nil {
		if l := ev.ChecksLine(); l != "" {
			lines = append(lines, "checks: "+l)
		}
	}
	for _, l := range lines {
		if _, err := fmt.Fprintln(r.Out, maku.SafeText(l)); err != nil {
			return err
		}
	}
	ask := r.asker()
	if ask == nil {
		return errors.New("approve: a terminal is required to confirm; nothing was approved")
	}
	ok, err := ask(fmt.Sprintf("Approve head %s of PR #%d? [y/N] ", head[:12], st.PR.Number))
	if err != nil || !ok {
		return errors.Join(err, errors.New("approve: not confirmed; nothing was approved"))
	}
	post := r.Approve
	if post == nil {
		post = maku.GHApprove
	}
	if err := post(ctx, st.Repository, st.PR.Number, head); err != nil {
		return err
	}
	actCtx, cancel := context.WithTimeout(ctx, actTimeout)
	f, err := c.Act(actCtx, room, map[string]any{"kind": "approve", "head": head})
	cancel()
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("approved on GitHub, but the factory was not told: %s", maku.Explain(f.Rejected))
	}
	return r.followApproval(ctx, c, room)
}

// followApproval prints each new phase and reason until the task is merged, ends another way, or
// sits with a person for approveStuckAfter.
func (r Maku) followApproval(ctx context.Context, c maku.Client, room string) error {
	ctx, cancel := context.WithTimeout(ctx, approveFollowFor)
	defer cancel()
	approvedAt, seen := time.Now(), ""
	for {
		sum, err := r.readSummary(ctx, c, room)
		if err != nil {
			return err
		}
		st := sum.Status
		if line := st.Phase + " " + st.ReasonCode; line != seen {
			seen = line
			if _, err := fmt.Fprintln(r.Out, maku.SafeText(st.Phase+": "+st.Reason)); err != nil {
				return err
			}
		}
		switch {
		case st.Phase == factoryv1.PhaseDone && st.ReasonCode == "merged":
			_, err := fmt.Fprintln(r.Out, "merged")
			return err
		case factoryv1.TerminalPhase(st.Phase):
			return fmt.Errorf("not merged: %s (%s)", st.Reason, st.ReasonCode)
		case (st.Phase == factoryv1.PhaseAwaitingHuman || st.Phase == factoryv1.PhaseEscalated) && time.Since(approvedAt) > approveStuckAfter:
			if _, err := fmt.Fprintln(r.Out, maku.SafeText("What to do: "+st.Next)); err != nil {
				return err
			}
			return fmt.Errorf("not merged: %s (%s)", st.Reason, st.ReasonCode)
		}
		timer := time.NewTimer(approveEvery)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("not merged after %s: %s (%s)", approveFollowFor, st.Reason, st.ReasonCode)
		case <-timer.C:
		}
	}
}

// readSummary is the room's summary/v1.
func (r Maku) readSummary(ctx context.Context, c maku.Client, room string) (summary.Summary, error) {
	raw, err := c.Summary(ctx, room, 0)
	if err != nil {
		return summary.Summary{}, err
	}
	var sum summary.Summary
	if err := json.Unmarshal(raw, &sum); err != nil {
		return summary.Summary{}, fmt.Errorf("the broker's answer: %w", err)
	}
	return sum, nil
}
```

(`summary.Summary.Status` fields as `internal/summary/summary.go:238-318` names them: `Phase`, `Reason`, `ReasonCode`, `Next`, `Repository`, `Run *envelope.RunFact`, `PR *envelope.PRFact`, `LastVerdict`, `Evidence` with `ChecksLine()`; if a field is spelt differently there, use its spelling. `time.Since` reads the wall clock, as the CLI's other waits do; the factory's clock is not involved.)

Wire it in `maku.go`: `Maku` gains

```go
	// Approve posts the developer's approval of a head (maku approve); nil is maku.GHApprove.
	Approve func(ctx context.Context, repo string, pr int, head string) error
```

`"approve"` joins the allow-list at `:351`; the dispatch at `:392-469` gains `case "approve": return r.approve(ctx, c, args)`; `makuUsage` gains, after `cancel` (`:83`):

```
  approve <room>                  show the pull request's head and evidence, approve that exact head with your
                                  gh login, and follow the task until it is merged or says why it cannot be
```

Run: `go test ./internal/app ./internal/maku -race -count=1`
Expected: PASS (the help and completion tests read `makuUsage`, so they pick the command up).

- [x] **Step 5: Docs.**
  - `reference/cli.md`: a table row after `cancel` (`:107`): "| `approve <room>` | Shows the pull request's head and the evidence so far (reviewer verdict, or that the reviewer is still running; sandbox checks), asks, then approves that exact head with your own `gh` login and asks the factory to read the task at once. A reviewer still reading that head is stopped to save its spend. It follows the task and prints `merged`, or the reason it cannot merge and the next step. Maintainers with write only; not before the implementer has ended |"; and in the room-acts list (`:186-190`): "- `maku approve <room>` — approves the pull request's current head with your `gh` login and follows the task to its merge (maintainers with write only)."
  - `use/workflow/merging.md` `## Approve the exact head {#approve-the-exact-head}`: put `maku approve <room>` first as the way to approve, the `gh api ... commit_id=` command second.

Run: `task docs`
Expected: exit 0.

- [x] **Step 6: Gate, commit, PR**

```bash
task check
git add internal/app internal/maku website/content/docs
git commit -m "feat(cli): add maku approve, which approves the exact head and follows it to the merge"
git push -u origin feat/maku-approve
gh pr create --title "feat: maku approve and a fast merge after approval" --body "maku approve <room> shows the head and evidence, posts the developer's own approval of that exact head through gh, asks the factory to read the task at once (approvals route, Task annotation), stops a reviewer the approval made unnecessary, and follows the task until merged. An Escalated task with an open PR is read on the 30 s task poll. Slice 3 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 4: eight truthful stop messages; by-hand decided up front; docs corrected (D18, D20)

Branch `fix/truthful-stops`.

**Spec deviations:** item 7 (a reviewer rate limit narrated as `model_unavailable_quota`) ships in slice 5, where the reviewer's refusal is first recognised; item 5 is decided in the factory from the run's own times (the AgentRun's `PodFailed` stays as runctl and the Crossplane composition report it, `internal/runctl/status_test.go`'s `"deadline"` row): a run whose pod failed after its claim lived its whole `runMinutes` is a `deadline`.

## Task 7: The gate decides a by-hand path before asking for an approval (D18)

**Files:**
- Modify: `internal/factory/reconciler/arm.go` (after `withGatePath`, `:355-372`)
- Modify: `internal/factory/reconciler/merge.go:217` (after the diff-reading block, before `if d.Verdict == "arm" && !in.DiffRead`)
- Test: `internal/factory/reconciler/gatepath_test.go`
- Modify: `website/content/docs/use/workflow/merging.md:36` (and a `gate_path` row), `website/content/docs/use/workflow/when-things-go-wrong.md:70`

**Interfaces:**
- Produces: `byHandUpFront(d ArmDecision, in ArmInputs, rc *config.Repository, extra []string) ArmDecision`.

- [x] **Step 1: Write the failing test** (append to `gatepath_test.go`; add `"strings"` to imports):

```go
// D18: the gate reads the paths no approval covers before it asks for one, so the first hand-off of
// a pull request that changes a gate path says it is a maintainer's to merge by hand, and why.
func TestAGatePathIsSaidBeforeAnyApprovalIsAskedFor(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	off := false
	rc := &g.r.Cfg.Current().Repositories[0]
	rc.Merge.ApproveToMerge, rc.Merge.PolicyBot, rc.Merge.GateStatus = true, &off, new(true)
	rc.Classes = map[string]config.Class{"docs-links": {}, "workflows": {ProtectedFiles: []string{`^\.github/`}}}
	g.f.SetPullFiles(12, forge.FilePatch{Path: ".github/workflows/ci.yaml", Status: "modified"})
	g.f.SetChecks(12, green("SUCCESS"))
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "gate_path" {
		t.Fatalf("%s %s, want AwaitingHuman gate_path", tk.Status.Phase, tk.Status.Reason)
	}
	if c := strings.Join(g.f.Comments(12), "\n"); strings.Contains(c, "approve this pull request") {
		t.Fatalf("the first hand-off asked for an approval that cannot merge it:\n%s", c)
	}
}
```

Run: `go test ./internal/factory/reconciler -run TestAGatePathIsSaidBeforeAnyApprovalIsAskedFor -race -count=1`
Expected: FAIL, reason `no_policy_matched`.

- [x] **Step 2: Implement.** After `withGatePath` in `arm.go`:

```go
// byHandUpFront is D18: a decision that would ask for an approval is first held to the paths no
// approval covers (a run skill, an upkeep path, and without policy-bot a gate path), read on
// GitHub's list of the pull request's files, so the first hand-off already says "yours to merge,
// and why". It asks withGatePath what an approval of this diff would meet.
func byHandUpFront(d ArmDecision, in ArmInputs, rc *config.Repository, extra []string) ArmDecision {
	if probe := withGatePath(ArmDecision{Verdict: "arm", Reason: "maintainer_approved", Rows: d.Rows}, in, rc, extra); probe.Verdict == "human" {
		return probe
	}
	return d
}
```

In `merge.go`, after the closing brace of the `if d.Verdict == "arm" || d.Verdict == "shadow" && (...)` block (`:217`):

```go
	// D18: before asking for an approval, the paths no approval covers decide; the list of the
	// pull request's files is enough (renames' old paths included). Unreadable, the approval-time
	// check still holds.
	if d.Verdict == "human" && !in.DiffRead && r.approvalReturns(cfg, t, d.Reason) {
		if files, ferr := r.listedFiles(ctx, pr.Number); ferr == nil {
			probe := in
			probe.Stats, probe.DiffRead = files, true
			d = byHandUpFront(d, probe, r.repo(cfg, t), gateOf(r.repo(cfg, t), t.Spec.PredictedClass).ProtectedFiles)
		} else {
			r.log().Warn("pull request files unreadable: the by-hand paths are read at approval", "task.id", t.Name, "pr", pr.Number, "err", ferr)
		}
	}
```

Run: `go test ./internal/factory/reconciler -run 'GatePath|SkillGate|Skill' -race -count=1`
Expected: PASS.

- [x] **Step 3: Correct the docs** to match the code (`byHandReasons`, `merge.go:555-558`):
  - `merging.md:36` (`skill_path` row), "What you do": "Review the skill change; an approval does not merge it: a maintainer with the ruleset bypass merges it by hand ([run skills](...))". Add a row after it: "| `gate_path` | The diff changes a file a policy protects (a `protectedFiles` path), and the repository does not use policy-bot | Review it; an approval does not merge it: a maintainer with the ruleset bypass merges it by hand |". Replace the paragraph after the table ("The last row is the one an approval cannot fix…") with: "`skill_path`, `gate_path` and `human_commit_in_pr` are the reasons an approval cannot fix: the gate never merges them, so a maintainer with admin rights and the ruleset bypass merges them by hand, after reading them. The factory says so in its first message on the pull request."
  - `when-things-go-wrong.md:70` (`skill_path`): "On a PR: changes files under `.agents/skills/`: a maintainer reviews it and merges it by hand; an approval does not merge it".

Run: `task docs`
Expected: exit 0.

- [x] **Step 4: Commit**

```bash
git add internal/factory/reconciler website/content/docs/use/workflow
git commit -m "fix(factory): say a by-hand path before asking for an approval"
```

## Task 8: Seven stop messages tell the truth (D20 items 1-6 and 8)

**Files:**
- Modify: `internal/factory/reconciler/implement.go:1133-1137` (`default:` of the final switch), `:1028-1034` (deadline), `internal/factory/reconciler/vouch.go` (the escalate path)
- Modify: `internal/factory/reconciler/reconciler.go:993-1002` (`endFor`), `:1823-1827` (`queued`)
- Modify: `internal/factory/narrate/narrate.go:986-1026` (`hints`, `capHeldHint`, `EndedFor`), new events beside `NoVerdict` (`:1245`)
- Modify: `internal/factory/reasons/reasons.go:43` (`budget-run`), `:75` (`deadline`)
- Modify: `internal/factory/narrate/narrate.go:773-780` (`howAMaintainerMerges`), `internal/summary/waiting.go` (`nextStep`, `:296-330`)
- Modify: `internal/app/maku_why.go:41-50`
- Test: `internal/factory/reconciler/stops_test.go` (create), `internal/factory/narrate/narrate_test.go`, `internal/summary/waiting_test.go`, `internal/app/maku_why_test.go`

**Interfaces:**
- Produces: `(*Reconciler).escalateOnPR(ctx, cfg, t, reason string) error`; `narrate.StoppedOnPR(t *v1alpha1.Task, reason string) narrate.Event`; `narrate.EscalatedApprovalReturns(t *v1alpha1.Task) narrate.Event`; `deadlineEnd(run runs.Run, minutes int64) bool`; `narrate` helper `deeperOffered(t *v1alpha1.Task) bool`.

- [x] **Step 1: Write the failing reconciler tests** `internal/factory/reconciler/stops_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D20.1, D20.2: a run stopped with its pull request open that the factory cannot vouch for says so
// on the pull request, a comment and a maku/merge-gate status, and says that approving the head
// returns it to the gate.
func TestAStoppedRunSaysSoOnItsPullRequest(t *testing.T) {
	g := stoppedRig(t, "BudgetExhausted", "budget-run", []forge.Commit{{SHA: head1, Message: "fix by hand"}}, appCreated(head1))
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseEscalated {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	c := strings.Join(g.f.Comments(12), "\n")
	if !strings.Contains(c, "stopped before this pull request was reviewed") || !strings.Contains(c, "approving the current head returns it to the merge gate") {
		t.Fatalf("PR comments:\n%s", c)
	}
	if st := g.f.Statuses(head1); len(st) == 0 || st[len(st)-1].Context != GateStatusContext {
		t.Fatalf("statuses %+v", st)
	}
}

// D20.3 (#945): a provider billing hold that meets the task cap escalates as the provider's
// refusal, not as budget-task.
func TestABillingHoldIsNotOverwrittenByTheTaskCap(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	r := g.runs.runs[rid(0)]
	r.Tokens = 3_000_000 // the whole task cap
	g.runs.runs[rid(0)] = r
	g.refuse(rid(0), "model_unavailable_billing")
	g.reconcile(t, "3buqdlot", 1)
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "model_unavailable_billing" {
		t.Fatalf("%s %s, want Escalated model_unavailable_billing", tk.Status.Phase, tk.Status.Reason)
	}
}

// D20.5 (#156): a pod that failed after its claim lived its whole runMinutes hit its deadline.
func TestAPodDeadlineIsNarratedAsADeadline(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	tk := g.reconcile(t, "3buqdlot", 3)
	r := g.runs.runs[rid(0)]
	r.Phase, r.Reason = "Failed", "PodFailed"
	r.Created, r.Finished = now.Add(-time.Duration(tk.Spec.Budget.RunMinutes+1)*time.Minute), now
	g.runs.runs[rid(0)] = r
	g.log.end(rid(0), "Failed", "pod_lost")
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Runs[0].Reason != "deadline" {
		t.Fatalf("reason %q, want deadline", tk.Status.Runs[0].Reason)
	}
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); strings.Contains(c, "failed on its own") {
		t.Fatalf("narrated as a sandbox fault:\n%s", c)
	}
}
```

Run: `go test ./internal/factory/reconciler -run 'TestAStoppedRunSaysSo|TestABillingHold|TestAPodDeadline' -race -count=1`
Expected: FAIL on all three.

- [x] **Step 2: Implement items 1 and 2.** In `narrate.go` beside `NoVerdict`:

```go
// StoppedOnPR is said on the pull request of a run that stopped with it open and was not reviewed
// (D20.1): why, and the one normal next move.
func StoppedOnPR(t *v1alpha1.Task, reason string) Event {
	return Event{Key: fmt.Sprintf("stopped-pr-%d", len(t.Status.Runs)), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Agent factory task `%s` stopped before this pull request was reviewed: %s. Nothing merges it on its own: "+
			"a maintainer reads the diff, and approving the current head returns it to the merge gate, which merges it "+
			"(`maku approve <room>`, or a GitHub review of that head).", t.Name, Reason(reason))}
}

// EscalatedApprovalReturns is D20.2: an escalated task whose open pull request an approval returns
// to the merge gate says so, once per escalation.
func EscalatedApprovalReturns(t *v1alpha1.Task) Event {
	return Event{Key: fmt.Sprintf("escalated-approve-%d-%d", len(t.Status.Runs), t.Status.Retries), Class: ClassNeedsYou,
		Body: fmt.Sprintf("Agent factory task `%s`: approving the pull request's current head returns it to the merge gate, "+
			"which merges it if its checks hold (`maku approve <room>`, or a GitHub review of that head).", t.Name)}
}
```

In `reconciler.go` (beside `end`):

```go
// escalateOnPR is end(Escalated) for a run stopped with its pull request open (D20.1): the pull
// request itself carries a comment and, where the gate posts it, maku/merge-gate on its head.
func (r *Reconciler) escalateOnPR(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
	if ref := t.Status.PullRequest; ref != nil && ref.Number > 0 && ref.MergedAt == nil {
		if pr, err := r.readPR(ctx, t); err == nil && pr.State == "OPEN" && pr.HeadSHA != "" {
			if r.repo(cfg, t).Merge.PostsGateStatus() {
				_ = r.postGateStatus(ctx, t, pr.HeadSHA, forge.Checks{}, ArmDecision{Verdict: "escalate", Reason: reason}) // logged by postGateStatus
			}
			narrateOn(t, ref.Number, narrate.StoppedOnPR(t, reason))
		}
	}
	return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
}
```

Use it in `implementing()`'s `default:` (`implement.go:1136-1137`): `return r.escalateOnPR(ctx, cfg, t, reason)` (with no pull request it is `end` as before), and in `afterStoppedWriter` (slice 2) for both `return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)` lines. In `endFor` (`reconciler.go:1000`), after `r.finish(...)`:

```go
	if ref := t.Status.PullRequest; phase == v1alpha1.PhaseEscalated && ref != nil && ref.MergedAt == nil &&
		r.approvalReturns(cfg, t, reason) && reason != ReasonSplitProposed && reason != ReasonNeedsAuthor {
		narrateOn(t, ref.Number, narrate.EscalatedApprovalReturns(t))
	}
```

- [x] **Step 3: Implement item 3** in `queued` (`reconciler.go:1823`), first lines inside `if !runFitsForCfg(cfg, t, nextRunRole) {`:

```go
		if t.Status.ModelHolds > 0 && envelope.ModelUnavailable(t.Status.Reason) {
			// #945: the task is held on its provider's refusal; the cap it now meets is not the cause.
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, t.Status.Reason)
		}
```

- [x] **Step 4: Implement item 5.** In `implement.go`, beside `noPRReason`:

```go
// deadlineEnd: the run's pod failed after its claim had lived its whole runMinutes, so it met its
// wall clock (#156), not a fault of its own. The claim is created before the pod starts, so a
// claim that lived less cannot have met the pod's deadline.
func deadlineEnd(run runs.Run, minutes int64) bool {
	return run.Reason == runs.ReasonPodFailed && minutes > 0 && !run.Created.IsZero() && !run.Finished.IsZero() &&
		run.Finished.Sub(run.Created) >= time.Duration(minutes)*time.Minute
}
```

and after the `if reason == "pod_lost" { … }` block (`:1028-1033`), before `current(t).Reason = reason`:

```go
	if reason == runs.ReasonPodFailed && deadlineEnd(run, t.Spec.Budget.RunMinutes) {
		reason = "deadline"
	}
```

`reasons.go:75` `deadline`'s `Next`: "split the issue, or start it again on a workflow whose run is longer (`runMinutes`)".

- [x] **Step 5: Implement item 4** (never advise `retry deeper` where none is offered). In `narrate.go`:

```go
// deeperOffered: the task's workflow offers a deeper one and the task has not stepped up yet, so
// /factory retry deeper would run (D20.4); on the top of its ladder it is a silent no-op.
func deeperOffered(t *v1alpha1.Task) bool {
	p := t.Status.Profile
	return p != nil && p.Source != "escalation" && p.StepUp != nil && p.StepUp.To != "" && p.StepUp.To != p.Name
}

// capHeldSplitHint is capHeldHint where no deeper workflow is offered.
const capHeldSplitHint = "A plain `/factory retry` would stop at the same cap, so it is refused: split the issue into smaller ones, " +
	"or open a new task with a larger budget. Without either, it stops when its escalation expires."
```

and in `EndedFor` (`:1019-1021`): `h = capHeldHint` becomes `h = capHeldSplitHint; if deeperOffered(t) { h = capHeldHint }`. `reasons.go:43` `budget-run`'s `Next` drops the deeper advice: "a maintainer comments `/factory retry` to run it again, or splits the issue" (slice 8 refines it).

- [x] **Step 6: Implement item 6** (`changes_requested` says approve again). In `howAMaintainerMerges` (`narrate.go:773`), first:

```go
	if reason == "changes_requested" {
		return "the agent revises after a Request changes review; to merge it as it stands, the reviewer who asked for changes approves the current head again, and the merger merges it"
	}
```

and in `summary.nextStep` (`waiting.go:296`) a case `case "changes_requested": if byApproval { return "the agent revises it; to merge it as it stands, the reviewer approves the current head again: the merger merges it" }` before the default.

- [x] **Step 7: Implement item 8** (#942: a merged task keeps no stale next step). In `maku_why.go:41-50`, the `default:` branch:

```go
	default:
		line("%s: %s (%s)", st.Phase, st.Reason, st.ReasonCode)
		if !factoryv1.TerminalPhase(st.Phase) { // #942: a closed room has nothing left to do
			next := reasons.For(st.ReasonCode).Next
			if next == "" {
				next = st.Next
			}
			line("What to do: %s", next)
		}
```

(import `factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"`). Slice 3's 30 s poll of an Escalated task with an open PR is what records a hand merge after escalation as `merged` before the escalation can expire; slice 1 records its path (`bypass` or `human`).

- [x] **Step 8: Unit tests for the words.**
  - `internal/factory/narrate/narrate_test.go`: a table test `TestBudgetAdviceNeverOffersADeeperRetryThatCannotRun` over `EndedFor(t, PhaseEscalated, "budget-task", "")` with `Profile` `{Name: "careful", StepUp: nil}` (body lacks `retry deeper`, has `split the issue`) and `{Name: "standard", StepUp: &v1alpha1.StepUpStatus{Mode: "offered", To: "careful"}}` (body has `retry deeper`). Use the StepUp type name `ProfileStatus.StepUp` has in `task_types.go`.
  - `internal/summary/waiting_test.go`: `Waiting(&envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "changes_requested", MergeByApproval: true, PR: &envelope.PRFact{Number: 12}})` returns a next step containing `approves the current head again` and not `--admin`.
  - `internal/app/maku_why_test.go`:

```go
// #942: a merged task's why carries no stale next step.
func TestWhyOfAMergedTaskHasNothingToDo(t *testing.T) {
	r, out := makuRig(t)
	r.broker.summary = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"Done","task":"3buqdlot","reason":"merged","reasonCode":"merged"},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "What to do") {
		t.Fatalf("a closed room still says what to do:\n%s", got)
	}
}
```

Run: `go test ./internal/factory/... ./internal/summary ./internal/app -race -count=1`
Expected: PASS. Narration golden or wording tests that pinned the old `budget-run` next step or the old `changes_requested` bypass sentence are updated to the new words.

- [x] **Step 9: Docs.** `use/workflow/when-things-go-wrong.md`: the `changes_requested` row says "approve the current head again once the agent revised it, or to merge it as it stands"; the budget rows lose `retry deeper` as the advice; the `deadline` reason reads "the run hit its time limit: split the issue, or use a workflow with a longer run". `use/workflow/following-and-steering.md`: where it explains an escalation, add "If the task has an open pull request, approving its current head (`maku approve <room>`) returns it to the merge gate."

Run: `task docs`
Expected: exit 0.

- [x] **Step 10: Gate, commit, PR**

```bash
task check
git add internal website/content/docs
git commit -m "fix(factory): name each stop's true cause and its one next move"
git push -u origin fix/truthful-stops
gh pr create --title "fix: truthful stop messages and by-hand paths decided up front" --body "A stopped run's PR gets a comment and maku/merge-gate; escalations say approving the head returns the task to the gate; a billing hold is not overwritten by budget-task (#945); retry deeper is advised only where it runs; a pod deadline reads as a deadline (#156); changes_requested says approve again; maku why prints no stale next step on a closed room (#942); gate_path and skill_path are said before any approval is asked for, and the docs match the code. Slice 4 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 5: the reviewer's provider-error hold (D5, D19; and D20 item 7, #943)

Branch `fix/reviewer-model-hold`.

## Task 9: A reviewer refused by its provider is held, not `no_verdict`

**Files:**
- Modify: `internal/factory/reconciler/team.go:315-327` (`reviewing`)
- Modify: `internal/factory/reconciler/modelhold.go:51-56` (the reviewer branch: persona)
- Modify: `internal/factory/reconciler/approvenow.go` (a held reviewer)
- Test: `internal/factory/reconciler/modelhold_test.go`, `internal/factory/reconciler/approvenow_test.go`

**Interfaces:**
- Consumes: `holdForModel`, `clearModelHold`, `modelHeld` (`modelhold.go`), `approveNow` (slice 3).

- [x] **Step 1: Write the failing tests** (append to `modelhold_test.go`):

```go
// D19, #943: a reviewer refused by its provider is held with the implementer's backoff, spends no
// review round, and is narrated as the provider's refusal, not as a review without a verdict.
func TestAReviewerRefusedByItsProviderIsHeld(t *testing.T) {
	g := pairRig(t)
	g.refuse(rid(1), "model_unavailable_quota")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Reason != "model_unavailable_quota" || tk.Status.ModelHolds != 1 ||
		tk.Status.ReviewRounds != 0 || tk.Status.Verdict == "none" || tk.Status.NextRole != "reviewer" {
		t.Fatalf("%s %s holds %d rounds %d verdict %q next %q", tk.Status.Phase, tk.Status.Reason, tk.Status.ModelHolds,
			tk.Status.ReviewRounds, tk.Status.Verdict, tk.Status.NextRole)
	}
	if c := strings.Join(g.f.Comments(7), "\n"); strings.Contains(c, "without a verdict") || !strings.Contains(c, "the model provider refused: quota") {
		t.Fatalf("narration:\n%s", c)
	}
	g.reconcile(t, "3buqdlot", 2) // inside the backoff: no run starts
	if len(g.runs.specs) != 2 {
		t.Fatalf("%d runs inside the backoff", len(g.runs.specs))
	}
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk = g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseReviewing || g.runs.specs[rid(2)].Role != "reviewer" {
		t.Fatalf("%s: the reviewer runs again after the backoff", tk.Status.Phase)
	}
	g.finish(rid(2), "Succeeded", "agent_finished")
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.ModelHolds != 0 {
		t.Fatalf("another end resets the holds: %d", tk.Status.ModelHolds)
	}
}
```

and to `approvenow_test.go`:

```go
// D19: while a reviewer is held on its provider, maku approve still takes the task to the gate.
func TestAnApprovalTakesAHeldReviewToTheGate(t *testing.T) {
	g := pairRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.refuse(rid(1), "model_unavailable_quota")
	g.reconcile(t, "3buqdlot", 1)
	p := pr12At(head1)
	p.Reviews = []forge.Review{{ID: 9, Author: "Smana", State: "APPROVED", Commit: head1, At: now}}
	g.f.SetPR(p)
	g.patch(t, func(tk *v1alpha1.Task) { tk.Annotations = map[string]string{v1alpha1.AnnotationApprovedHead: head1} })
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.ModelHolds != 0 || tk.Status.NextRole != "" {
		t.Fatalf("%s holds %d next %q", tk.Status.Phase, tk.Status.ModelHolds, tk.Status.NextRole)
	}
}
```

Run: `go test ./internal/factory/reconciler -run 'TestAReviewerRefusedByItsProviderIsHeld|TestAnApprovalTakesAHeldReviewToTheGate' -race -count=1`
Expected: FAIL (the reviewer ends `no_verdict`'s path; the held approval does nothing).

- [x] **Step 2: Implement.** In `reviewing()` right after `cur.Reason = reason` (`team.go:315`):

```go
	if envelope.ModelUnavailable(reason) { // D19, #943: the reviewer's provider refusal holds the task as the implementer's does
		return r.holdForModel(ctx, cfg, t, reason)
	}
	clearModelHold(t)
```

In `holdForModel`'s reviewer branch (`modelhold.go:51-52`) keep a custom read role's name: `r.requestVerifier(t, cmp.Or(current(t).Persona, role))` (import `"cmp"`).

In `approveNow` (slice 3), accept a held review: replace the phase test with

```go
	held := t.Status.Phase == v1alpha1.PhaseQueued && t.Status.NextRole != "" && cur.Role == "reviewer" && envelope.ModelUnavailable(cur.Reason)
	if !held && (t.Status.Phase != v1alpha1.PhaseReviewing || cur.Role != "reviewer") || cur.HeadSHA != head {
		return false, nil
	}
```

and, after the approval check, run the stop only when `!held`; when `held`: `t.Status.NextRole = ""` and `clearModelHold(t)`. In `stepPhase`, call `approveNow` for `PhaseQueued` too, before `r.queued(ctx, cfg, t)`.

Run: `go test ./internal/factory/reconciler -race -count=1`
Expected: PASS. `TestNoVerdictRetriesThenEscalates` (`team_test.go:172`) is unchanged: `agent_error` is not a provider refusal.

- [x] **Step 3: Docs.** `use/workflow/when-things-go-wrong.md`: where it explains provider refusals, "A refusal by the model provider (a rate limit, a quota, billing or authentication) holds the task and runs the same work again after 1, 2, 4, 8, 16 and 30 minutes, whichever role was running, the reviewer included; after six refusals in a row it escalates with the provider's reason. `maku approve` still works while a review is held."

- [x] **Step 4: Gate, commit, PR**

```bash
task check
git add internal/factory/reconciler website/content/docs/use/workflow/when-things-go-wrong.md
git commit -m "fix(factory): hold a reviewer refused by its model provider instead of ending without a verdict"
git push -u origin fix/reviewer-model-hold
gh pr create --title "fix: hold a reviewer on a provider refusal" --body "A reviewer run that ends model_unavailable_* reuses the implementer's provider-error hold (backoff 1, 2, 4, 8, 16, 30 min, at most 6), spends no review round and is narrated as the provider's refusal (#943). maku approve still takes a held review to the gate. Slice 5 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 6: dollars bind when priced (D11)

Branch `feat/dollars-bind`.

**Spec deviations:** see whole-plan note 2. The reviewer's quarter-run floor and its clamp move into dollars too: with dollars binding, a reviewer would otherwise need a whole run in dollars (today's USD branch of `runFitsForCfg` has no floor), which is the #945 block in another unit.

## Task 10: Admission and the run's cap in dollars

**Files:**
- Modify: `internal/factory/reconciler/reconciler.go:1596-1626` (`runFits` comment, `runFitsForCfg`), `:1649-1668` (`tokensFit`, `runCapTokens`), `:1707-1712` (`taskLimit`)
- Modify: `internal/factory/reconciler/team.go:120` (`verifierSpec`), `:168` (`startReviewOnly`)
- Modify: `internal/factory/reconciler/implement.go:419-421` (`startRun`)
- Test: `internal/factory/reconciler/dollars_test.go` (create)

**Interfaces:**
- Produces: `partialRole(role string) bool` (`role == "reviewer"`; slice 9 adds `"revision"`); `runCapMicroUSD(t *v1alpha1.Task, role string) int64`.

- [x] **Step 1: Write the failing test** `internal/factory/reconciler/dollars_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

func pricedTask(usedMicro, usedTokens int64, unpriced string) *v1alpha1.Task {
	tk := issueTask("3buqdlot", 7, "x")
	tk.Spec.Budget.RunTokens, tk.Spec.Budget.TaskTokens = 1_500_000, 3_000_000
	tk.Spec.Budget.RunMicroUSD, tk.Spec.Budget.TaskMicroUSD = 2_550_000, 5_100_000
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: "aaaaaaaa", Role: "implementer", Tokens: usedTokens, CostMicroUSD: usedMicro, Unpriced: unpriced}}
	tk.Status.Usage.Tokens, tk.Status.Usage.CostMicroUSD = usedTokens, usedMicro
	return tk
}

// D11: dollars bind whenever every run is priced (the token caps then do not), with a reviewer's
// quarter-run floor in dollars; an unpriced run holds the task to its tokens.
func TestDollarsBindWhenPriced(t *testing.T) {
	for name, c := range map[string]struct {
		usedMicro, usedTokens int64
		unpriced, role        string
		fits                  bool
	}{
		"tokens spent, dollars left: an implementer starts": {1_000_000, 2_900_000, "", "implementer", true},
		"dollars short of a whole run":                      {3_000_000, 100, "", "implementer", false},
		"a reviewer needs a quarter run of dollars":         {4_400_000, 100, "", "reviewer", true},
		"a reviewer short of a quarter":                     {4_600_000, 100, "", "reviewer", false},
		"unpriced: the tokens bind":                         {0, 2_900_000, "unpriced", "implementer", false},
		"unpriced: a reviewer's quarter in tokens":          {0, 2_500_000, "unpriced", "reviewer", true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := runFitsForCfg(nil, pricedTask(c.usedMicro, c.usedTokens, c.unpriced), c.role); got != c.fits {
				t.Fatalf("fits %t, want %t", got, c.fits)
			}
		})
	}
	tk := pricedTask(4_400_000, 100, "")
	if got := runCapMicroUSD(tk, "reviewer"); got != 700_000 {
		t.Fatalf("the reviewer's cap %d, want what the task has left, 700000", got)
	}
	if got := runCapMicroUSD(tk, "implementer"); got != 2_550_000 {
		t.Fatalf("the implementer's cap %d, want the run cap", got)
	}
	if got := taskLimit(nil, tk, "implementer"); got != "task-usd" {
		t.Fatalf("limit %q", got)
	}
}
```

Run: `go test ./internal/factory/reconciler -run TestDollarsBindWhenPriced -race -count=1`
Expected: FAIL (`runCapMicroUSD` undefined).

- [x] **Step 2: Implement** in `reconciler.go`:

```go
// runFitsForCfg sizes the fit check by the role about to run (#475, D11). While every run of the
// task is priced, dollars alone decide: the token caps bind only unpriced runs. A reviewer needs a
// quarter of a run left (reviewFloorDiv) and starts capped at what remains (runCapMicroUSD,
// runCapTokens), so the task never passes its cap.
func runFitsForCfg(cfg *config.Config, t *v1alpha1.Task, role string) bool {
	if usdCapped(t) {
		b := t.Spec.Budget
		need := b.RunMicroUSD
		if partialRole(role) {
			need = b.RunMicroUSD / reviewFloorDiv
		}
		return b.TaskMicroUSD-chargedMicroUSD(t) >= need
	}
	return tokensFit(cfg, t, role)
}

// partialRole: a run of role starts on a partial remainder of the task's cap (a quarter run),
// capped at what remains.
func partialRole(role string) bool { return role == "reviewer" }

// runCapMicroUSD is the USD cap a run of role starts with while the task is priced: the run cap,
// and for a partial role no more than the task has left. 0 when the task is not priced.
func runCapMicroUSD(t *v1alpha1.Task, role string) int64 {
	b := t.Spec.Budget
	if !usdCapped(t) || b.RunMicroUSD <= 0 {
		return 0
	}
	if !partialRole(role) {
		return b.RunMicroUSD
	}
	return max(1, min(b.RunMicroUSD, b.TaskMicroUSD-chargedMicroUSD(t)))
}
```

`tokensFit` (`:1652`): `if role == "reviewer"` becomes `if partialRole(role)`; `runCapTokens` (`:1663`): `role != "reviewer"` becomes `!partialRole(role)`; `taskLimit`:

```go
func taskLimit(cfg *config.Config, t *v1alpha1.Task, role string) string {
	if usdCapped(t) {
		return "task-usd"
	}
	return "task-tokens"
}
```

Rewrite `runFits`'s comment (`:1596-1600`): "runFits: the task's cap still holds one whole implementer run (owner, 2026-10-07): in USD while every run is priced, in tokens otherwise (D11)." `verifierSpec` (`team.go:120`) and `startReviewOnly` (`team.go:168`) also set `s.MaxMicroUSD = runCapMicroUSD(t, runRole)` (`"reviewer"` in `startReviewOnly`). `startRun` (`implement.go:419`): `if t.Spec.MaxMicroUSD > 0 && s.MaxMicroUSD == 0 {` so a clamp set by the spec is kept.

- [x] **Step 3: Update the #465 tests.** `grep -n '465\|whatever the dollars\|runaway' internal/factory/reconciler/*_test.go` lists the admission tests that pinned "tokens bind beside dollars"; rewrite each priced case to the D11 rule (dollars decide; an unpriced run's tokens decide), keeping the unpriced cases as they are.

Run: `go test ./internal/factory/reconciler -race -count=1`
Expected: PASS.

- [x] **Step 4: Commit**

```bash
git add internal/factory/reconciler
git commit -m "feat(factory): admit and cap priced runs in dollars only"
```

## Task 11: The meter revokes a priced run on dollars only

**Files:**
- Modify: `internal/factory/meter/meter.go:1331-1353` (`revocation` and its comment)
- Test: `internal/factory/meter/usd_test.go:53` (`TestCohortRunsAreRevokedOnTheTokenCapUnderTheUSDCap`), `:416-440` (`TestARunIsRevokedAtItsTokenCapWhateverItCosts`), `:446-520` (priced subcase of `TestPricedCeilingRunUsesTierTokenCeilingAndUnpricedKeepsShrunkCap`)
- Modify: `website/content/docs/reference/budgets.md:4`, `:10`, `:12`, `:36`

- [x] **Step 1: Turn the token test into the D11 test.** Replace `TestARunIsRevokedAtItsTokenCapWhateverItCosts` (`usd_test.go:416-440`) with:

```go
// D11: a priced run is held to its dollars; its token cap no longer revokes it. The run cap on the
// plan card is the number that stops the run.
func TestAPricedRunIsNotRevokedOnTokensUnderItsDollars(t *testing.T) {
	st := &store{patches: map[string]map[string]string{}, runs: []runs.Run{standardRun("7lrzay4x")}}
	src := typed{}
	var revoked []revocation
	var fell []string
	m := usdMeter(st, src, &revoked, &fell)
	src["7lrzay4x"] = typedUsage(Usage{Input: 1_960_000, CacheRead: 1_900_000, Output: 40_000}) // 2.0 M tokens, under $2.55
	if err := m.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if usd := m.last["7lrzay4x"].usd; usd >= 2_550_000 {
		t.Fatalf("fixture: %d micro-USD is not under the cap", usd)
	}
	if len(revoked) != 0 {
		t.Fatalf("revocations %v: a priced run under its dollars runs on", revoked)
	}
}
```

Flip `TestCohortRunsAreRevokedOnTheTokenCapUnderTheUSDCap` (`:53`) and the priced subcase at `:511` the same way (no revocation under the dollars; rename the first to `TestCohortRunsAreHeldToTheirDollarsNotTokens`). `TestATierWithoutAUSDCapKeepsItsTokenCap` (`:107`) and `TestAnUnpricableRunFallsBackToItsTokenCap` (`:122`) stay: they are the unpriced runs.

Run: `go test ./internal/factory/meter -race -count=1`
Expected: FAIL on the flipped tests.

- [x] **Step 2: Implement** (`meter.go:1340-1343`): the token case becomes

```go
	case capUSD <= 0 && maxTokens > 0 && tokens >= maxTokens: // D11: tokens bind only an unpriced run
		return ReasonBudgetRun, LimitRunTokens
```

and the comment above `revocation` (`:1331-1333`): "revocation names why a live run must stop, and the limit that fired, in the order the design lists the caps (C5). A priced run is held to its dollars and an unpriced one to its tokens (D11): the cap on the plan card is the one that stops the run."

Run: `go test ./internal/factory/meter -race -count=1`
Expected: PASS.

- [x] **Step 3: Docs.** `reference/budgets.md`:
  - `:4` (description) and `:10`: "...except for a reviewer, which needs a quarter of a run's budget left and starts capped at what remains...".
  - `:12` replaced by: "With `meter.prices` set, both caps are in USD, and they are the caps that stop a run: the meter revokes a priced run at its run cap in dollars, and no run starts without a whole run's dollars left of the task's cap (a quarter for a reviewer). A cache read costs its own rate. The token caps bind only a run whose model has no price, such as a self-hosted model. A tier that omits `runUSD` or `taskUSD` caps at its token cap counted at $1.70 per million: the `standard` tier's 1.5 M and 3 M tokens become $2.55 and $5.10. Without prices both caps stay in tokens."
  - `:36` keeps "held to its token caps" for unpriced runs.

Run: `task docs`
Expected: exit 0.

- [x] **Step 4: Gate, commit, PR**

```bash
task check
git add internal/factory/meter website/content/docs/reference/budgets.md
git commit -m "feat(meter): revoke a priced run on its dollar cap only"
git push -u origin feat/dollars-bind
gh pr create --title "feat: dollars bind whenever a run is priced" --body "The meter and admission hold a priced run to its USD caps; token caps bind only unpriced (for example self-hosted) models. A reviewer needs a quarter run of dollars and is capped at what remains. Slice 6 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 7: the cap in the pod; 80 % wrap-up; harness self-stop with checkpoint; stall warn-then-save (D6, D12, D14)

Branch `feat/cap-in-the-pod`.

**Spec deviations:** whole-plan notes 4 and 5. The cap reaches the pod as `runs.AnnMaxMicroUSD`, which the factory now stamps on every priced run (it already means "this run's own USD cap", and the meter already takes the lower of it and the tier's); runctl's `Pod` turns it into env. A Crossplane composition that builds the pod (cloud-native-ref) must pass the same env: that is a cloud-native-ref change, checked in Task 17 before the re-run.

## Task 12: The binding cap reaches the pod

**Files:**
- Modify: `internal/factory/reconciler/implement.go:419-421` (`startRun`)
- Modify: `internal/runctl/config.go:235-236` (`AliasPrice`), its price validation (`:357`)
- Modify: `internal/runctl/pod.go:200-203`
- Modify: `charts/maku/values.yaml:417-420` (comment)
- Test: `internal/runctl/pod_test.go`, `internal/factory/reconciler/dollars_test.go`

**Interfaces:**
- Produces: pod env `AGENT_RUN_MAX_MICRO_USD` (priced) or `AGENT_RUN_MAX_TOKENS` (unpriced), `LLM_CACHE_READ_USD_PER_MTOK` (when the gateway row sets `cacheRead`); `AliasPrice.CacheRead string` (`json:"cacheRead,omitempty"`).

- [x] **Step 1: Write the failing pod test** (append to `internal/runctl/pod_test.go`):

```go
// D12: the run's binding cap reaches the harness: its USD cap when priced, else its token cap.
func TestPodCarriesTheBindingCap(t *testing.T) {
	priced := Model{Name: testModel.Name, BaseURL: testModel.BaseURL, Price: &AliasPrice{Input: "1.40", Output: "4.40", CacheRead: "0.26"}}
	for name, c := range map[string]struct {
		ann   string
		model Model
		want  map[string]string
	}{
		"priced": {"2550000", priced, map[string]string{"AGENT_RUN_MAX_MICRO_USD": "2550000", "LLM_CACHE_READ_USD_PER_MTOK": "0.26", "AGENT_RUN_MAX_TOKENS": ""}},
		"unpriced": {"", testModel, map[string]string{"AGENT_RUN_MAX_TOKENS": "1500000", "AGENT_RUN_MAX_MICRO_USD": ""}},
		"a cap without prices": {"2550000", testModel, map[string]string{"AGENT_RUN_MAX_TOKENS": "1500000", "AGENT_RUN_MAX_MICRO_USD": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			r := run("run-abcdefgh", func(r *v1alpha1.AgentRun) {
				r.Spec.Budget.MaxTokens = 1_500_000
				if c.ann != "" {
					r.Annotations = map[string]string{runs.AnnMaxMicroUSD: c.ann}
				}
			})
			env := harnessEnv(Pod(r, testConfig(t), c.model, "abcdefgh"))
			for k, v := range c.want {
				if env[k] != v {
					t.Fatalf("%s = %q, want %q", k, env[k], v)
				}
			}
		})
	}
}
```

(If `testModel` has fields other than `Name` and `BaseURL` that `Pod` needs, copy it: `priced := testModel; priced.Price = &AliasPrice{...}`.)

Run: `go test ./internal/runctl -run TestPodCarriesTheBindingCap -race -count=1`
Expected: FAIL.

- [x] **Step 2: Implement.** `AliasPrice`:

```go
// AliasPrice is one alias's input, output and cache-read rates, USD per million tokens, as decimal
// strings. CacheRead is optional: unset, the harness prices a cache read at the input rate.
type AliasPrice struct {
	Input     string `json:"input"`
	Output    string `json:"output"`
	CacheRead string `json:"cacheRead,omitempty"`
}
```

and the price validation (`config.go:357`) checks `CacheRead` like `Input` when it is set. In `pod.go`, replacing `:200-203`:

```go
	if m.Price != nil {
		env = append(env, corev1.EnvVar{Name: "LLM_INPUT_USD_PER_MTOK", Value: m.Price.Input},
			corev1.EnvVar{Name: "LLM_OUTPUT_USD_PER_MTOK", Value: m.Price.Output})
		if m.Price.CacheRead != "" {
			env = append(env, corev1.EnvVar{Name: "LLM_CACHE_READ_USD_PER_MTOK", Value: m.Price.CacheRead})
		}
	}
	// D12: the run's binding cap, for the harness's one wrap-up warning and its own stop: its USD cap
	// when the factory stamped one and the model has prices, else its token cap.
	if usd, err := strconv.ParseInt(r.Annotations[runs.AnnMaxMicroUSD], 10, 64); err == nil && usd > 0 && m.Price != nil {
		env = append(env, corev1.EnvVar{Name: "AGENT_RUN_MAX_MICRO_USD", Value: strconv.FormatInt(usd, 10)})
	} else if s.Budget.MaxTokens > 0 {
		env = append(env, corev1.EnvVar{Name: "AGENT_RUN_MAX_TOKENS", Value: strconv.FormatInt(s.Budget.MaxTokens, 10)})
	}
```

`charts/maku/values.yaml:417-419` comment: "An alias's USD per million tokens, its served model's meter.prices row, as strings: input, output and, optional, cacheRead ...".

In `startRun` (`implement.go:419-421`), after the ceiling task's line:

```go
	if s.MaxMicroUSD == 0 { // D12: every priced run carries its binding cap, for the pod
		s.MaxMicroUSD = runCapMicroUSD(t, s.Role)
	}
```

and add to `TestDollarsBindWhenPriced` (slice 6's file) a reconcile case: a priced task's first implementer spec has `MaxMicroUSD == 2_550_000` (`g.runs.specs[rid(0)].MaxMicroUSD`, after patching the task's budget with `RunMicroUSD`/`TaskMicroUSD` before the first reconcile).

Run: `go test ./internal/runctl ./internal/factory/reconciler -race -count=1 && task chart:check`
Expected: PASS.

- [x] **Step 3: Commit**

```bash
git add internal/runctl internal/factory/reconciler charts/maku/values.yaml
git commit -m "feat(runctl): pass the run's binding cap and cache-read price to the harness"
```

## Task 13: The harness warns once at 80 % and stops itself at its cap, saving the branch

**Files:**
- Modify: `images/maku-harness/agent_run.py`: constants near `:113-132`; `StepLog.__init__` `:1503-1505`, `__call__` `:1581-1582`, `scoper_count` `:1584-1599`, `cache_stats` `:1601-1622`, `describe` `:1630-1631`; `scoper_poll` `:2240-2248`; `drive` `:2298-2306`; `main` `:2825-2842`
- Modify: `internal/envelope/loopend.go:12-27`
- Create: `images/maku-harness/tests/test_run_budget.py`
- Test: `internal/envelope/loopend_test.go` (or the package's existing `LoopEnd` test)

**Interfaces:**
- Produces (Python): `WRAP_UP_SHARE = 0.8`; `WRAP_UP`; `END_BUDGET_RUN = "budget-run"`; `class RunBudget(kind, cap, prices)` with `add(prompt, completion, cache_read)` and `share()`; `run_budget(env) -> RunBudget | None`; `class BudgetSpent(Exception)` with `.share`; `nudge(cid, text, driver=None)`; `stop_and_save(env, cid, end, note, clock=time.monotonic, sleep=time.sleep) -> tuple[int, str, str]`; `StepLog(..., budget=None)`, `StepLog.budget_count()`, `StepLog.count_opencode(usage)`; `scoper_poll(cid, steps, env=None)`.
- Produces (Go): `envelope.EndBudgetRun = "budget-run"` in `LoopEnd`.

- [x] **Step 1: Write the failing Python tests** `images/maku-harness/tests/test_run_budget.py`:

```python
"""D12, D14: the run's binding cap in the pod, one wrap-up warning at 80 %, and the harness's own
stop at the cap, which saves the branch while the pod is alive."""
import io
import os
import sys
import unittest
from unittest import mock

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
sys.path.insert(0, HERE)
import agent_run  # noqa: E402

PRICED = {"AGENT_RUN_MAX_MICRO_USD": "1000000", "AGENT_RUN_MAX_TOKENS": "1500000",
          "LLM_INPUT_USD_PER_MTOK": "1.00", "LLM_OUTPUT_USD_PER_MTOK": "4.00", "LLM_CACHE_READ_USD_PER_MTOK": "0.10"}


def stats(prompt, completion, cache_read=0):
    return {"kind": "ConversationStateUpdateEvent", "key": "stats", "value": {"usage_to_metrics": {"agent": {
        "token_usages": [{"prompt_tokens": prompt, "completion_tokens": completion, "cache_read_tokens": cache_read}]}}}}


class FakeDriver:
    def __init__(self):
        self.sent = []

    def send(self, cid, text, run=True):
        self.sent.append((cid, text, run))


class RunBudgetTest(unittest.TestCase):
    def test_dollars_bind_when_priced(self):
        b = agent_run.run_budget(PRICED)
        self.assertEqual(b.kind, "usd")
        b.add(prompt=600_000, completion=50_000, cache_read=500_000)
        # 100k uncached at $1 + 500k cached at $0.10 + 50k out at $4
        self.assertAlmostEqual(b.spent, 0.1 + 0.05 + 0.2)
        self.assertAlmostEqual(b.share(), 0.35)

    def test_tokens_bind_unpriced(self):
        b = agent_run.run_budget({"AGENT_RUN_MAX_TOKENS": "1000"})
        self.assertEqual(b.kind, "tokens")
        b.add(prompt=700, completion=100, cache_read=600)
        self.assertAlmostEqual(b.share(), 0.8)

    def test_no_cap_no_budget(self):
        self.assertIsNone(agent_run.run_budget({}))
        self.assertIsNone(agent_run.run_budget({"AGENT_RUN_MAX_MICRO_USD": "x"}))

    def test_a_missing_cache_rate_is_the_input_rate(self):
        env = dict(PRICED)
        del env["LLM_CACHE_READ_USD_PER_MTOK"]
        b = agent_run.run_budget(env)
        b.add(prompt=500_000, completion=0, cache_read=500_000)
        self.assertAlmostEqual(b.spent, 0.5)


class WrapUpTest(unittest.TestCase):
    def steps(self):
        d = FakeDriver()
        return agent_run.StepLog("cid", budget=agent_run.run_budget(PRICED), driver=d), d

    def test_one_warning_at_80_percent_then_a_stop_at_the_cap(self):
        steps, d = self.steps()
        with mock.patch("sys.stdout", new=io.StringIO()):
            steps.describe(stats(700_000, 0))  # $0.70
            steps.budget_count()
            self.assertEqual(d.sent, [])
            steps.describe(stats(100_000, 0))  # $0.80
            steps.budget_count()
            steps.describe(stats(10_000, 0))
            steps.budget_count()
        self.assertEqual(len(d.sent), 1, "one warning only")
        cid, text, run = d.sent[0]
        self.assertEqual((cid, run), ("cid", False))
        self.assertIn("commit, push and open the pull request", text)
        steps.describe(stats(200_000, 0))
        with self.assertRaises(agent_run.BudgetSpent):
            steps.budget_count()

    def test_opencode_usage_counts(self):
        steps, _ = self.steps()
        steps.describe({"kind": "MessageEvent", "usage": {"input": 100_000, "output": 50_000, "reasoning": 0,
                                                           "cache": {"read": 500_000, "write": 0}}})
        self.assertAlmostEqual(steps.budget.spent, 0.1 + 0.05 + 0.2)


class StopAndSaveTest(unittest.TestCase):
    def test_an_implementer_saves_its_branch_before_it_stops(self):
        with mock.patch("agent_run.interrupt") as intr, mock.patch("agent_run.settle") as settle, \
                mock.patch("agent_run.checkpoint", return_value="pushed a checkpoint commit") as cp:
            code, end, note = agent_run.stop_and_save({"ROLE": "implementer"}, "cid", "budget-run", "the run reached its budget")
        self.assertEqual((code, end), (1, "budget-run"))
        intr.assert_called_once()
        settle.assert_called_once()
        cp.assert_called_once()

    def test_a_reviewer_never_checkpoints(self):
        with mock.patch("agent_run.interrupt"), mock.patch("agent_run.settle"), mock.patch("agent_run.checkpoint") as cp:
            agent_run.stop_and_save({"ROLE": "reviewer"}, "cid", "budget-run", "x")
        cp.assert_not_called()

    def test_scoper_poll_stops_at_the_budget(self):
        steps = agent_run.StepLog("cid")
        with mock.patch("agent_run.poll", side_effect=agent_run.BudgetSpent(1.0)), \
                mock.patch("agent_run.stop_and_save", return_value=(1, "budget-run", "n")) as stop:
            self.assertEqual(agent_run.scoper_poll("cid", steps, {"ROLE": "implementer"}), (1, "budget-run", "n"))
        stop.assert_called_once()


if __name__ == "__main__":
    unittest.main()
```

Run: `python3 -m unittest images/maku-harness/tests/test_run_budget.py -v` (from the repository root; the image's suite runs the same file under `task harness:test`)
Expected: FAIL, `AttributeError: module 'agent_run' has no attribute 'run_budget'`.

- [x] **Step 2: Implement in `agent_run.py`.** Constants beside the scoper's (`:113-132`):

```python
# D12: the one wrap-up warning, at a fixed share of the run's binding cap, and the harness's own stop at it.
WRAP_UP_SHARE = 0.8
WRAP_UP = ("You have used %d%% of this run's budget. Wrap up now: commit, push and open the pull request with what "
           "works, and say in it what is left. The run stops when its budget is spent.")
END_BUDGET_RUN = "budget-run"


class BudgetSpent(Exception):
    """The run spent its binding cap, as the harness reads its own responses (D12)."""

    def __init__(self, share: float):
        super().__init__("the run spent %d%% of its budget" % int(share * 100))
        self.share = share


class RunBudget:
    """D12: the run's binding cap as the pod was given it, and the spend the harness reads from its
    own responses. Dollars when the factory passed a USD cap and the model has prices, else tokens."""

    def __init__(self, kind: str, cap: float, prices: tuple = (0.0, 0.0, 0.0)):
        self.kind, self.cap, self.prices = kind, cap, prices
        self.spent, self.warned = 0.0, False

    def add(self, prompt: int, completion: int, cache_read: int) -> None:
        if self.kind == "tokens":
            self.spent += prompt + completion
            return
        inp, out, cached = self.prices
        self.spent += (max(prompt - cache_read, 0) * inp + cache_read * cached + completion * out) / 1e6

    def share(self) -> float:
        return self.spent / self.cap if self.cap > 0 else 0.0


def run_budget(env: dict) -> "RunBudget | None":
    """The run's binding cap from the pod's env, None when it carries none or an unreadable one."""
    try:
        micro = int(env.get("AGENT_RUN_MAX_MICRO_USD") or 0)
        tokens = int(env.get("AGENT_RUN_MAX_TOKENS") or 0)
        inp = float(env.get("LLM_INPUT_USD_PER_MTOK") or 0)
        out = float(env.get("LLM_OUTPUT_USD_PER_MTOK") or 0)
        cached = float(env.get("LLM_CACHE_READ_USD_PER_MTOK") or inp)
    except ValueError:
        return None
    if micro > 0 and inp > 0:
        return RunBudget("usd", micro / 1e6, (inp, out, cached))
    if tokens > 0:
        return RunBudget("tokens", float(tokens))
    return None


def nudge(cid: str, text: str, driver=None) -> None:
    """One message the running conversation reads at its next step (run=False). Never fails the run."""
    try:
        if driver is not None:
            driver.send(cid, text, run=False)
        else:
            http("POST", "/api/conversations/%s/events" % cid,
                 {"role": "user", "content": [{"type": "text", "text": text}], "run": False})
    except Exception as exc:  # noqa: BLE001 -- a nudge never fails the run
        print("agent-run: nudge failed: %s" % _short(exc, 200), file=sys.stderr, flush=True)
```

`scoper_count` (`:1588-1597`) sends through `nudge(self.cid, SCOPER_NUDGE % self.own, self.driver)` and keeps its `print`. `StepLog.__init__` gains the keyword `budget: "RunBudget | None" = None` and `self.budget = budget`. In `cache_stats`, after `cache_read = ...` (`:1618`):

```python
        if self.budget is not None:
            self.budget.add(int(usage.get("prompt_tokens") or 0), int(usage.get("completion_tokens") or 0), int(cache_read))
```

In `describe`, right after `kind = event.get("kind")` (`:1631`):

```python
        if kind in ("MessageEvent", "UsageEvent"):
            self.count_opencode(event.get("usage"))
```

Also in `images/maku-opencode/opencode_driver.py` (`_translate_message`, `:449-458`), emit a dedicated `{"id": f"{mid}:usage", "kind": "UsageEvent", "source": "agent", "usage": tokens}` whenever `msg.get("tokens")` is non-empty (and omit `"usage"` from the text-only `MessageEvent` to avoid double-counting), so tool-only assistant turns (where `texts` is empty) and streamed messages whose `tokens` arrive after `texts` are counted accurately.

and the two methods:

```python
    def count_opencode(self, usage) -> None:
        """OpenCode's per-message tokens (its MessageEvent's usage, input without the cache reads)."""
        if self.budget is None or not isinstance(usage, dict):
            return
        cache = usage.get("cache") if isinstance(usage.get("cache"), dict) else {}
        read = int(cache.get("read") or 0)
        self.budget.add(int(usage.get("input") or 0) + read, int(usage.get("output") or 0) + int(usage.get("reasoning") or 0), read)

    def budget_count(self) -> None:
        """D12: one wrap-up message at WRAP_UP_SHARE of the binding cap, then the harness's own stop at it."""
        share = self.budget.share()
        if share >= WRAP_UP_SHARE and not self.budget.warned:
            self.budget.warned = True
            nudge(self.cid, WRAP_UP % int(share * 100), self.driver)
            print("agent-run: wrap-up sent at %d%% of the run's budget" % int(share * 100), flush=True)
        if share >= 1:
            raise BudgetSpent(share)
```

At the end of `__call__` (`:1581-1582`): `if self.budget is not None: self.budget_count()`. The save-and-stop helper, beside `disrupted`:

```python
def stop_and_save(env: dict, cid: str, end: str, note: str, clock=time.monotonic, sleep=time.sleep) -> tuple:
    """D14: a stop the harness makes itself (its budget, the stall rule) interrupts the agent, saves what
    it has on the task branch while the pod is alive (implementers only), then ends the run with end."""
    interrupt(cid)
    settle(cid, clock, sleep)
    if env.get("ROLE") == "implementer":
        timed("checkpoint", CHECKPOINT_S, lambda: checkpoint(env, time.monotonic() + CHECKPOINT_S))
    return 1, end, note
```

`scoper_poll(cid, steps, env=None)` (`:2240`) adds, after its `except CallLimit` branch:

```python
    except BudgetSpent as exc:
        return stop_and_save(env or {}, cid, END_BUDGET_RUN, "the run reached its budget (%d%%)" % int(exc.share * 100))
```

`drive` (`:2298-2306`) adds the same `except BudgetSpent as exc: return stop_and_save(env, cid, END_BUDGET_RUN, "the run reached its budget (%d%%)" % int(exc.share * 100), clock, sleep)`. In `main`, the `StepLog(...)` at `:2825-2828` gains `budget=run_budget(env)`, and the dispatch's `scoper_poll(cid, steps)` becomes `scoper_poll(cid, steps, env)`.

`internal/envelope/loopend.go`: add `EndBudgetRun = "budget-run"` to the const block (its comment: "the harness's own stop at the run's binding cap (D12); the meter's revocation reads the same") and to `LoopEnd`'s list, so a harness self-stop ends the run `budget-run`, as the meter's would. Add `{"budget-run", true}` to the package's `LoopEnd` test table.

Run: `python3 -m unittest images/maku-harness/tests/test_run_budget.py images/maku-harness/tests/test_scoper_count.py images/maku-harness/tests/test_prompt_cache.py -v && go test ./internal/envelope ./internal/runwatch -race -count=1`
Expected: PASS.

- [x] **Step 3: Commit**

```bash
git add images/maku-harness internal/envelope
git commit -m "feat(harness): warn once at 80 percent of the run's cap and stop at it with the branch saved"
```

## Task 14: The stall rule warns, then saves before it stops (D6, D14)

**Files:**
- Modify: `images/maku-harness/loop_policy.py:16-18` (`STALL_GRACE_STEPS`), `:304-325` (`State.warned`, `load`)
- Modify: `images/maku-harness/agent_run.py:1827-1840` (`stall_watch`), `:2279` and `:2300-2302` (`drive`)
- Test: `images/maku-harness/tests/test_loop_run.py:103-134` (`StallWatchTest`), `:533-536` (`DriveTest.test_a_stall_interrupts_the_agent_and_asks_no_judge`)
- Modify: `website/content/docs/use/workflow/when-things-go-wrong.md`, `website/content/docs/reference/budgets.md`

**Interfaces:**
- Produces: `loop_policy.STALL_GRACE_STEPS = 20`; `State.warned: bool = False`; `agent_run.STALL_WARNING`; `stall_watch(env, steps, policy, state, path=LOOP_STATE, cid="", driver=None)`.

- [x] **Step 1: Rewrite the stall tests** (in `StallWatchTest`, `test_loop_run.py:103-134`; `watch` gains a `nudge` patch):

```python
    def watch(self, steps, commits, state=None):
        state = state or lp.State(start="s")
        path = os.path.join(tempfile.mkdtemp(), "loop.json")
        with mock.patch("agent_run.commits_since", return_value=commits) as since, \
                mock.patch("agent_run.nudge") as nudge:
            tick = agent_run.stall_watch({}, steps, POLICY, state, path, cid="cid")
            try:
                tick()
            finally:
                self.since, self.nudge = since, nudge
        return state, path

    def test_no_commit_by_the_limit_is_warned_once(self):
        state, path = self.watch(Steps(80), 0)
        self.nudge.assert_called_once()
        self.assertIn("committed nothing", self.nudge.call_args.args[1])
        self.assertTrue(lp.State.load(path, "x").warned)
        self.watch(Steps(90), 0, state)
        self.nudge.assert_not_called()

    def test_still_no_commit_twenty_steps_later_is_a_stall(self):
        state, _ = self.watch(Steps(80), 0)
        with self.assertRaises(agent_run.Stalled):
            self.watch(Steps(80 + lp.STALL_GRACE_STEPS), 0, state)

    def test_a_commit_after_the_warning_spends_the_rule(self):
        state, _ = self.watch(Steps(80), 0)
        state, _ = self.watch(Steps(95), 1, state)
        self.assertTrue(state.committed)
```

(`test_no_commit_by_the_limit_is_a_stall` is replaced by the two first tests above; the other existing tests stay.) In `DriveTest.test_a_stall_interrupts_the_agent_and_asks_no_judge` (`:533-536`) the expected note becomes `"no commit after 100 steps"` and the test patches `agent_run.checkpoint` (`return_value="pushed a checkpoint commit"`) with an `env` whose `ROLE` is `implementer`, asserting it was called once.

Run: `python3 -m unittest images/maku-harness/tests/test_loop_run.py -v`
Expected: FAIL (`STALL_GRACE_STEPS` and `warned` do not exist).

- [x] **Step 2: Implement.** `loop_policy.py` after `MAX_CONTINUATIONS` (`:20`):

```python
# D6: the stall rule warns at stallSteps and stops this many steps later if still nothing is committed.
STALL_GRACE_STEPS = 20
```

`State` gains `warned: bool = False  # the stall warning was sent` and `load`'s `ok` adds `and type(state.warned) is bool`. Docstring line 6 becomes "A run with no commit by `stallSteps` cumulative steps is warned once, and ends `stalled` `STALL_GRACE_STEPS` later if it still has none, with no judge." `agent_run.py`:

```python
STALL_WARNING = ("You have taken %d steps and committed nothing. Commit what works now: the run stops in %d steps "
                 "if nothing is committed.")


def stall_watch(env: dict, steps, policy, state, path: str = LOOP_STATE, cid: str = "", driver=None):
    """poll's on_tick under the loop policy: the step log, then the stall rule until the first commit.
    No commit by stall_steps is warned once (D6); still none STALL_GRACE_STEPS later is a stall."""
    def tick():
        steps()
        if state.committed or steps.steps < policy.stall_steps:
            return
        n = commits_since(env, state.start)
        if n is None:
            return  # never a stall on a guess
        if n > 0:
            state.committed = True
            save_state(state, path)
            return
        if not state.warned:
            state.warned = True
            save_state(state, path)
            nudge(cid, STALL_WARNING % (steps.steps, lp.STALL_GRACE_STEPS), driver)
        if steps.steps >= policy.stall_steps + lp.STALL_GRACE_STEPS:
            raise Stalled()
    return tick
```

(`lp` is how `agent_run.py` imports `loop_policy`; use its existing alias.) In `drive`, `stall_watch(...)` at `:2279` gains `cid=cid, driver=getattr(steps, "driver", None)`, and the `except Stalled:` branch becomes:

```python
    except Stalled:
        return stop_and_save(env, cid, "stalled", "no commit after %d steps" % (policy.stall_steps + lp.STALL_GRACE_STEPS), clock, sleep)
```

Run: `python3 -m unittest discover -s images/maku-harness/tests -v`
Expected: PASS.

- [x] **Step 3: Docs.** `use/workflow/when-things-go-wrong.md`, where budget and stalled runs are explained: "Near the end of its budget (80 %), the agent is told once to commit, push and open its pull request with what works. At the budget, or 20 steps after a warning that it has committed nothing in 80 steps, the run saves what it has on the task branch and stops." `reference/budgets.md`, after `:12`: "Each run is told its cap: it warns its agent once at 80 % and stops itself at the cap, saving its work on the task branch; the meter's revocation stays as the backstop."

Run: `task docs`
Expected: exit 0.

- [x] **Step 4: Gate, commit, PR**

```bash
task check && task harness:test && task harness:opencode:test
git add images/maku-harness website/content/docs
git commit -m "feat(harness): warn before the stall rule stops a run, and save its branch when it does"
git push -u origin feat/cap-in-the-pod
gh pr create --title "feat: the run's cap in the pod, a wrap-up warning and a saved stop" --body "The factory stamps every priced run's binding USD cap; runctl passes it (or the token cap) and an optional cache-read price to the pod. The shared harness (both drivers) counts its own spend, warns once at 80 %, and at the cap interrupts the agent, runs checkpoint() while the pod is alive and ends budget-run. The stall rule warns at 80 steps and stops 20 later, saving the branch. No egress change. Slice 7 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 8: the resume brief; retry once, then split (D14, D22)

Branch `feat/continue-from-branch`.

## Task 15: A retried run continues from the branch; a second budget stop advises a split

**Files:**
- Modify: `internal/factory/reconciler/text.go` (after `resumed`, `:839-845`)
- Modify: `internal/factory/reconciler/watch.go:91-92` (first-brief branch of `nextImplementer`)
- Modify: `internal/factory/narrate/narrate.go:1019-1022` (`EndedFor` hints)
- Modify: `internal/factory/reasons/reasons.go:43`
- Test: `internal/factory/reconciler/continue_test.go` (create)
- Modify: `website/content/docs/use/workflow/when-things-go-wrong.md`

**Interfaces:**
- Produces: `stopEnds map[string]bool`; `lastImplementerEnd(t *v1alpha1.Task) string`; `continueNotice(t *v1alpha1.Task) string`; `narrate.budgetStops(t *v1alpha1.Task) int`.

- [x] **Step 1: Write the failing test** `internal/factory/reconciler/continue_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D14, D22: a run stopped at its budget without a pull request leaves its work on the branch; the
// escalation says /factory retry continues from it, the retried brief says not to start over, and a
// second stop at the budget advises a split instead.
func TestARetryContinuesFromTheBranchThenASecondStopAdvisesASplit(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "branch_creation", Actor: agentsApp, Before: strings.Repeat("0", 40), After: head1})
	g.finish(rid(0), "BudgetExhausted", "budget-run")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(c, "saved on branch `agent/3buqdlot`") || strings.Contains(c, "retry deeper") {
		t.Fatalf("first stop's advice:\n%s", c)
	}
	g.f.SetComments(7, retryBy(77, "Smana", time.Minute))
	g.reconcile(t, "3buqdlot", 3)
	if text := g.runs.specs[rid(1)].TaskText; !strings.Contains(text, "continue from it; do not start over") {
		t.Fatalf("the retried brief:\n%s", text)
	}
	g.finish(rid(1), "BudgetExhausted", "budget-run")
	g.reconcile(t, "3buqdlot", 1)
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(c, "too large for one run") {
		t.Fatalf("second stop's advice:\n%s", c)
	}
}
```

Run: `go test ./internal/factory/reconciler -run TestARetryContinuesFromTheBranchThenASecondStopAdvisesASplit -race -count=1`
Expected: FAIL on the first advice.

- [x] **Step 2: Implement.** In `text.go` after `resumed`:

```go
// stopEnds are the implementer run ends whose work the harness saved on the task branch before it
// stopped (D14): its own stop at the budget, the meter's revocation, and the stall rule.
var stopEnds = map[string]bool{"budget-run": true, envelope.EndStalled: true}

// lastImplementerEnd is the end reason of the task's newest implementer run, "" when none.
func lastImplementerEnd(t *v1alpha1.Task) string {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if t.Status.Runs[i].Role == "implementer" {
			return t.Status.Runs[i].Reason
		}
	}
	return ""
}

// continueNotice opens a retried run's brief after a stop that saved its work (D14): continue from
// the branch, do not start over.
func continueNotice(t *v1alpha1.Task) string {
	return fmt.Sprintf("The previous run of agent factory task %s stopped before it finished (%s). Its work is saved on "+
		"branch agent/%s, the last commit possibly a checkpoint. Call room_read first, check the branch with git log, and "+
		"continue from it; do not start over.\n\n", t.Name, reasons.For(lastImplementerEnd(t)).Long, t.Name)
}
```

(import `"github.com/Smana/maku/internal/factory/reasons"` if `text.go` lacks it.) In `nextImplementer`'s first-brief branch, before `text := resumed(t, trigger) + firstBriefWithRoutine(...)` (`watch.go:91`):

```go
		cont := ""
		if trigger == "retry" && stopEnds[lastImplementerEnd(t)] {
			pushed, err := r.branchPushed(ctx, "agent/"+t.Name)
			if err != nil {
				return runs.Spec{}, nil, "", err
			}
			if pushed {
				cont = continueNotice(t)
			}
		}
```

and the line becomes `text := resumed(t, trigger) + cont + firstBriefWithRoutine(t, nonce, sc, rp, history, ls, sr)`.

In `narrate.go`, beside `capHeldHint`:

```go
// budgetStops counts the task's implementer runs that ended at their run cap (D22).
func budgetStops(t *v1alpha1.Task) int {
	n := 0
	for _, r := range t.Status.Runs {
		if r.Role == "implementer" && r.Reason == "budget-run" {
			n++
		}
	}
	return n
}
```

and in `EndedFor`'s hint block (`:1019-1022`), after the `budget-task` case:

```go
		if phase == v1alpha1.PhaseEscalated && reason == "budget-run" && t.Status.PullRequest == nil {
			h = fmt.Sprintf("Its work is saved on branch `agent/%s`: comment `/factory retry` on this issue to continue from it "+
				"(a maintainer only).", t.Name)
			if budgetStops(t) >= 2 {
				h = fmt.Sprintf("It has stopped at its run budget twice: this task is too large for one run. Split the issue into "+
					"smaller ones; branch `agent/%s` holds what was done so far.", t.Name)
			}
		}
```

`reasons.go:43` `budget-run` `Next`: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue".

Run: `go test ./internal/factory/... -race -count=1`
Expected: PASS (wording tests that pinned the old `budget-run` advice are updated to the new words).

- [x] **Step 3: Docs.** `use/workflow/when-things-go-wrong.md`, budget section: "A run that stops at its budget saves its work on the task branch. `/factory retry` runs it again from that branch; the agent is told to continue, not to start over. If the retried run stops at its budget too, the task is too large for one run: split the issue."

Run: `task docs`
Expected: exit 0.

- [x] **Step 4: Gate, commit, PR**

```bash
task check
git add internal/factory website/content/docs/use/workflow/when-things-go-wrong.md
git commit -m "feat(factory): continue a retried run from its saved branch and advise a split after two budget stops"
git push -u origin feat/continue-from-branch
gh pr create --title "feat: retry continues from the branch; a second budget stop advises a split" --body "A run stopped at its budget or stalled without a PR has its work on the task branch (slice 7); the retried brief says to continue from it. The first budget stop advises /factory retry, the second a split; retry deeper is never the budget stop's advice. Slice 8 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Slice 9: the revision clamp (D15)

Branch `fix/revision-clamp`.

## Task 16: A revision is admitted on a quarter run and capped at what remains

**Files:**
- Modify: `internal/factory/reconciler/reconciler.go` (`partialRole`, slice 6), `:1819-1822` (`queued`'s `nextRunRole`)
- Modify: `internal/factory/reconciler/watch.go:126-128` (the revise branch of `nextImplementer`)
- Test: `internal/factory/reconciler/dollars_test.go`
- Modify: `website/content/docs/reference/budgets.md:4`, `:10`

**Interfaces:**
- Consumes: `partialRole`, `runCapMicroUSD`, `runCapTokens` (slice 6).
- Produces: `revisionTrigger(trigger string) bool`; role key `"revision"` in `partialRole`.

- [x] **Step 1: Write the failing test** (append to `dollars_test.go`):

```go
// D15 (#945): a revision after the reviewer asked for changes is admitted like a reviewer: a
// quarter run left is enough, and its cap is what remains, so it never takes the task past its cap.
func TestARevisionIsAdmittedOnAQuarterAndCappedAtWhatRemains(t *testing.T) {
	g := pairRig(t)
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.Budget.RunMicroUSD, tk.Spec.Budget.TaskMicroUSD = 2_550_000, 5_100_000
		tk.Status.Usage.CostMicroUSD = 4_100_000 // $1.00 left: under a whole run, over a quarter
	})
	g.log.verdict(rid(1), "changes", head1, "Add a test.")
	g.finish(rid(1), "Succeeded", "agent_finished")
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.Runs[2].Trigger != "review" {
		t.Fatalf("%s %s: the revision did not start", tk.Status.Phase, tk.Status.Reason)
	}
	if got := g.runs.specs[rid(2)].MaxMicroUSD; got != 1_000_000 {
		t.Fatalf("the revision's cap %d, want what remains, 1000000", got)
	}
}
```

(if the rig's price sync rewrites `Status.Usage.CostMicroUSD` before `queued` reads it, set the same 4,100,000 on `tk.Status.Runs[0].CostMicroUSD` instead, which `chargedMicroUSD` sums through `Usage`.)

Run: `go test ./internal/factory/reconciler -run TestARevisionIsAdmittedOnAQuarterAndCappedAtWhatRemains -race -count=1`
Expected: FAIL, Escalated `budget-task`.

- [x] **Step 2: Implement.**

```go
// partialRole: a run of role starts on a partial remainder of the task's cap (a quarter run),
// capped at what remains: a reviewer, and a revision after changes were asked for (D15).
func partialRole(role string) bool { return role == "reviewer" || role == "revision" }

// revisionTrigger: the implementer run revises an open pull request after a review asked for changes.
func revisionTrigger(trigger string) bool { return trigger == "review" || trigger == "human" }
```

In `queued` (`reconciler.go:1819-1822`), after the `RoleRunRole` mapping:

```go
	if nextRunRole == "" && t.Status.PullRequest != nil && revisionTrigger(t.Status.NextTrigger) {
		nextRunRole = "revision" // D15: admitted like a reviewer
	}
```

In `nextImplementer`'s revise branch (`watch.go:126`), after `s := r.implementerSpec(cfg, t, resumed(t, trigger)+text)`:

```go
	if revisionTrigger(trigger) { // D15: a revision cannot take the task past its cap
		s.MaxTokens, s.MaxMicroUSD = runCapTokens(cfg, t, "revision"), runCapMicroUSD(t, "revision")
	}
```

Run: `go test ./internal/factory/reconciler -race -count=1`
Expected: PASS.

- [x] **Step 3: Docs.** `reference/budgets.md:4` and `:10`: "...except for a reviewer, or a revision after a review asked for changes, which needs a quarter of a run's budget left and starts capped at what remains...".

Run: `task docs`
Expected: exit 0.

- [x] **Step 4: Gate, commit, PR**

```bash
task check
git add internal/factory/reconciler website/content/docs/reference/budgets.md
git commit -m "fix(factory): admit a revision on a quarter run and cap it at what the task has left"
git push -u origin fix/revision-clamp
gh pr create --title "fix: admit a revision like a reviewer" --body "A revision after changes were requested needs a quarter run of budget left and is capped at what remains of the task, so one near-cap run and a review no longer escalate it as budget-task (#945). Slice 9 of docs/superpowers/plans/2026-12-16-finish-line-batch-plan.md."
```

---

# Release and re-run (D2, D21, D24, D27)

## Task 17: Tag, deploy, run 10 slices, record the exit numbers

**Files:**
- Modify: `website/content/docs/use/built-with-maku.md`, `website/content/docs/status.md`

- [ ] **Step 1: Tag one release** once PRs 1 to 9 are merged and `main`'s CI is green:

```bash
git switch main && git pull --ff-only
gh run list --branch main --limit 1   # the newest run on main: completed, success
git tag -a vX.Y.0 -m "vX.Y.0: the finish-line batch" && git push origin vX.Y.0
gh run watch "$(gh run list --workflow release.yaml --limit 1 --json databaseId -q '.[0].databaseId')"
```

(`vX.Y.0`: the next minor; pre-1.0 a behaviour change bumps the minor, `CONTRIBUTING.md`.)

- [ ] **Step 2: Deploy to `gcp-0`.** In cloud-native-ref, bump the image pins (maku-broker, maku-bridge, maku-factory, maku-harness, maku-run-controller, maku-slack, and the OpenCode harness image) and both charts to `vX.Y.0` by digest. Before merging the bump, check:
  - the factory config commits the budgets the re-run uses, unchanged during it: `standard` `runUSD: 2.55`, `taskUSD: 5.10`; `careful` steps up to `frontier` at `runUSD: 6.80`, `taskUSD: 13.60`; no out-of-band `$5.00` or `$8.50` cap;
  - the gateway price rows carry `cacheRead` for the implementer's and the reviewer's aliases;
  - if runs are built by the Crossplane composition rather than `maku-run-controller`, the composition passes `AGENT_RUN_MAX_MICRO_USD` / `AGENT_RUN_MAX_TOKENS` and `LLM_CACHE_READ_USD_PER_MTOK` as `runctl.Pod` does (slice 7);
  - `merge.approveToMerge: true` and `merge.gateStatus` as before for `Smana/headlamp-crossplane-trace`.

  After Flux reconciles, confirm the versions: `kubectl -n agent-system get deploy -o custom-columns=NAME:.metadata.name,IMAGE:.spec.template.spec.containers[0].image` (all at `vX.Y.0`).

- [ ] **Step 3: Run the next 10 slices** of headlamp-crossplane-trace (its `docs/` plan for v0.2 to v0.4, the next ten not yet merged), one issue each, the same workflow ladder. Rules, held for the whole re-run:
  - no `gh pr merge --admin` unless the factory's own message on the PR says it is by-hand (`skill_path`, `gate_path`, `human_commit_in_pr`);
  - approve with `maku approve <room>`; a slower or blocked normal path is written down as a finding, not worked around;
  - budgets as committed; a slice that does not fit is a finding.

- [ ] **Step 4: Read the exit numbers:**

```bash
maku stages --repository Smana/headlamp-crossplane-trace --last 10
maku stages --repository Smana/headlamp-crossplane-trace --last 10 --json > /tmp/claude-1000/finish-line-stages.json
```

Pass when: `merges by path` shows **no `bypass`**; every other merge is `approved` or `auto` (`by_hand` counted apart); `unmerged spend` is **under 20 %**.

- [ ] **Step 5: Record the result** in `website/content/docs/use/built-with-maku.md`: a new section "Finish-line re-run (vX.Y.0)" with a table of the 10 slices (issue, PR, merge path, spend, merged yes/no), the two exit numbers as `maku stages` printed them, and each finding (a slower path, a slice that did not fit) in one line. Numbers come only from `maku stages` and the Task records.

- [ ] **Step 6: Flip `status.md`.** Each new behaviour enters as "awaiting live proof" in the release's PRs (one row per slice under the "awaiting live proof" ledger near `status.md:56`, plus the `## New in vX.Y.0` section at `:255`); after a passing re-run, move them to the live ledger with the case study as their reference. A behaviour the re-run did not exercise stays "awaiting live proof".

Run: `task docs`
Expected: exit 0.

- [ ] **Step 7: Commit and PR**

```bash
git switch -c docs/finish-line-rerun
git add website/content/docs/use/built-with-maku.md website/content/docs/status.md
git commit -m "docs(website): record the finish-line re-run and its exit numbers"
git push -u origin docs/finish-line-rerun
gh pr create --title "docs: record the finish-line re-run" --body "Ten headlamp-crossplane-trace slices on vX.Y.0 with the committed budgets: merges by path and the unmerged share as maku stages printed them, and the findings."
```

---

## Self-review

**Spec coverage.**

| Spec item | Task |
|---|---|
| D8, D23 (instrument; three outcome values; Task records the path; two `maku stages` lines) | 1, 2 |
| D13 (stopped run with open PR to the reviewer; factory vouches; security note's test) | 3 |
| D10, D16, D17 (`maku approve`; exact head via `gh`; annotation reconcile; follow to merged; early approval stops the reviewer; 30 s poll for Escalated with a PR) | 4, 5, 6 |
| D18 (by-hand decided up front; docs corrected) | 7 |
| D20 items 1, 2, 3, 4, 5, 6, 8 | 8 |
| D20 item 7, D5, D19 (reviewer hold; approve works while held) | 9 |
| D11 (dollars bind when priced) | 10, 11 |
| D12, D14, D6 (cap in the pod; 80 % warning; self-stop with checkpoint; stall warn then save; both harnesses) | 12, 13, 14 |
| D14, D22 (resume brief; retry once, then split) | 15 |
| D15 (revision clamp) | 16 |
| D2, D21, D24, D27 (one release; committed budgets; exit numbers from `maku stages`; case study; `status.md`) | 17 |
| "New behaviour awaiting live proof" default | 17 step 6 |
| Security notes (no new credential; no egress; by-hand control kept) | 3 step 1, 6 step 2, 7, 13 |

**Placeholder scan.** No TBD or "similar to". Three steps tell the implementer to follow a spelling found in a named file rather than one this plan could not read in full: the `api` package's `Act*` result constants (Task 4), the `summary.Summary` status field names (Task 6) and `ProfileStatus.StepUp`'s type name (Task 8). Each names the file and the line range to read.

**Type consistency.** `MergePath` values (`auto`, `approved`, `human`, `by_hand`, `bypass`, `agent`) are `strings.TrimSuffix(outcome, "_merged")` of `outcomes()`, read by `stages.mergePathOf`. `VouchedHeadSHA` is read by `vouchedHead` and through `reportedHead` only. `AnnotationApprovedHead` is written by `approveTask` and read by `approveNow`. `partialRole`/`runCapMicroUSD` are defined in Task 10 and widened in Task 16; `stop_and_save`, `nudge`, `BudgetSpent`, `END_BUDGET_RUN` are defined in Task 13 and used in Task 14. `envelope.EndBudgetRun` equals `END_BUDGET_RUN` and the meter's `ReasonBudgetRun` (`"budget-run"`), the value `stoppedWithPR`, `stopEnds` and `budgetStops` read.
