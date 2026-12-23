# Workflow guarantees: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A plan-first task writes no code before a plan is approved, the merge gate counts a required stage only when it recorded a pass, and settings that do nothing are refused.

**Architecture:** One predicate, `planOwed`, says whether a task still needs a plan. Every end of the scoper asks it, and the door to `Implementing` asks it again. Each stage writes its result, its run and its commit to `Task.status.stages[]`, and `missingRequiredStage` reads only that. One function, `Config.TaskTier`, gives the tier a task gets under a repository's cap, for the texts, the offers and the catalogue alike.

**Tech Stack:** Go (standard library `testing`), controller-gen for the CRDs, TypeScript and vitest in `web/`, Python 3 (`unittest`) in the harness images and `scripts/`, Hugo pages.

**Spec:** [`docs/superpowers/specs/2026-12-23-workflow-guarantees-design.md`](../specs/2026-12-23-workflow-guarantees-design.md). Decisions WG1 to WG10 are fixed there. Reader pages never cite them.

## Global Constraints

- Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- TDD with the standard library only. One test: `go test ./internal/factory/reconciler -run TestX -count=1`. `task check` exits 0 before each pull request (it needs Docker).
- No new dependency. The CRD changes are additive. The order of an upgrade stays: CRDs, broker, factory, harness images.
- **Never edit a generated file by hand.** `task crd:gen` writes the CRDs, their chart copies and the schemas. `hack/docs.sh` writes the reason table and `web/src/reasons.ts` from Go. `npm ci && npm run build` in `web/` writes `internal/humanapi/ui/dist/`. Each task names what it regenerates.
- Never run a command with `HOME=...` or `env -i`.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names.
- The diffs are cut to one line of context (none for the pages). Apply them by content, not by line number. In a long table row, `…` stands for the part that does not change.

## Pull requests

| # | Branch | Title | Tasks | Needs merged first |
|---|---|---|---|---|
| 1 | `fix/plan-first-needs-a-plan` | `fix(factory): a plan-first task never codes without an approved plan` | 1 to 3 | Nothing. This is the fault a user can hit today |
| 2 | `fix/required-stage-results` | `fix(factory): count a required stage only when it passed` | 4 to 6 | 1, and the merge gate safety change that carries MS3 to MS5 (Tasks 3 to 5 of [its plan](2026-12-23-merge-gate-safety-plan.md)) |
| 3 | `fix/step-up-cap-and-rounds` | `fix(factory): quote the repository's cap, and count rounds per reviewer` | 7, 8 | Nothing |
| 4 | `fix/refuse-idle-settings` | `fix(config): refuse the workflow settings that do nothing` | 9, 10 | Nothing. Its upgrade note lists the five messages |
| 5 | `feat/measure-workflows` | `feat(factory): show what the judge costs and how each workflow does` | 11, 12 | 2, for Task 11. The broker, the factory and the harness images release together |

The diffs are made in this order. Taken out of order, 3 and 4 conflict in test files and in the upgrade note, and 3 on one line of `team.go` (the `if` before `roundsExhausted`).

Task 12 changes `scripts/public-record.py` and its page. So do [the record fixes](2026-12-23-record-fixes-and-compare-plan.md), [measured error rates](2026-12-23-measured-error-rates-plan.md) and [the live prose audit](2026-12-23-live-prose-audit-plan.md), merged in #1117 after these diffs were made. Whichever comes second is cut again. In `scripts/public-record_test.sh`, keep Task 12's block before the shared examples of the evidence plan: those rewrite the fake pull requests.

## Verified before planning

Every task is a commit in a scratch clone, on `9fe288c3`. The diffs below are those commits.

| Question | Answer |
|---|---|
| Do the tests fail first? | Each red step below was run, and its output is quoted |
| Which Go suites pass on the last commit? | `reconciler`, `config`, `resources`, `catalogue`, `api`, `narrate`, `reasons`, `stages`, `fmetrics`, `configsource`, `intake`, `meter` and `drills` under `internal/factory`; `app`, `summary`, `roomview`, `envelope`, `mcp`, `bridgeapi`, `humanapi`, `maku`, `skillrec` and `chat/slack` under `internal`; `api/factory/v1alpha1`. Without `-race` |
| Lint, UI and pages? | `hack/lint.sh` on the changed packages: 0 issues. `go vet`: clean. vitest: 2179 passed, 9 skipped; `tsc` is clean. `hack/docs.sh`, `names.sh`, `vocabulary.sh`, `claims.sh`, `spdx.sh`, `site-data_test.sh` (it builds the site) and `scripts/public-record_test.sh` pass |
| Are the generated files what the generators write? | Yes: `task crd:gen`, `npm run build` and `hack/docs.sh` leave the last commit unchanged |
| Does this merge with the merge gate safety plan? | Yes. The two branches were merged: only the built `app.js` conflicts, and the `reconciler` suite passes on the result |
| And with the evidence and onboarding plans? | Text conflicts only: `app.js` in both, the upgrade note and `public-record_test.sh` in the first, one neighbouring line of `reasons.go` (and the `reasons.ts` made from it) in the second. Keep both sides, regenerate, and collect `record.json` again. No suite ran on those two merges |
| Does a platform in use still load? | The reference platform's 14 objects and process config were assembled with the new code: 14 accepted, 0 refused. Task 9 keeps an anonymous copy as a test |
| Can the judge's cost be metered apart? | No. The gateway counts a run's tokens by model, and the judge may share the implementer's model. The judge's own response carries its `usage`, which nothing read. Task 11 reports it |
| Do the harness tests run? | On the host, without the agent's SDK: 329 tests in five modules, and the 45 that fail are the same 45 as before the change. The tests that Task 11 adds pass |
| What does the record show with real data? | Collected on 23 December: `careful` 41 ended tasks, 21 merged, median $2.26, 1.8 runs after the first; `standard` 93, 57, $0.63, 1.4; `quick` 10, 0; `thorough` 3, 1 |
| **Not run** | `task check` as a whole, `-race`, the envtest cases (skipped without `KUBEBUILDER_ASSETS`), the harness images' own test stage, `mcp-conformance`, any cluster, any live task. No real judge response was read, so its `usage` shape is the chat-completions one the repository's fakes use |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| WG2: one more revision after a retry | `status.plan.revisions` counts on and never resets, so its CRD maximum goes from 4 to 256 | The revision number is part of a comment's key. A reset would hide the second plan's comments |
| WG2: `/factory retry deeper` returns to planning | On a question it plans again, where a plain retry shows the plan with its assumptions | The deeper workflow should read the question with its own budget |
| WG2, "with the assumptions shown" | The proposed plan gains `assumptions`, shown on the task page and in Slack | The plan card had no place for them |
| WG3 names a command | It is an issue comment only: no API route, no CLI verb, no Slack button | The smallest thing that meets it. The stopped task's comment names the command |
| WG3: `/factory plan split` answers "no split was proposed" | The API's `/plans` route answers it too, and the Slack card stays open | Both sent the same act, and it ended the review there as well |
| WG4: the result beside each stage that already appears | On the workflow card, beside the stages a policy requires | No surface listed a task's stages one by one |
| WG4: a judge's record is renewed by the run that moves the head | A run that ends with no verdict leaves the earlier record, on its own commit | The commit no longer matches the head, so the gate still reads it as missing |
| WG5 | A judge required too late stays unmet even if a later step-up runs one | `requires.unmet` is settled once per diff, as for `plan` and `tests` |
| WG6: after a step-up | The same function runs for the workflow a scoper picks | That path lost the stages too |
| WG7: `EffectiveBudgetTier` is the only source | `Config.TaskTier` wraps it | A task on an uncapped repository keeps its own tier when it is the higher one |
| WG8 | New field `status.runsBeforeStep` | Rounds restart at a step-up, as they do today, and nothing recorded where it happened |
| WG9: `{role: tester}` on a repository that can run it | Refused for the default workflow and the workflows of its schedules, on public data only | A step-up never runs the target's tester, and a label's choice is not known at load |
| WG9: a `loops.<name>` row for a list-form workflow is ignored | Refused for every key but `models` | `ModelFor` does read `models` from that row (`internal/factory/config/config.go:3030`) |
| WG9: delete `MaxReviewRoundsFor` and `SmallBudget` | The code behind `allowed` and `addStages` goes too | Nothing reaches it once both are refused |
| WG10: the harness already counts the judge's responses | It did not read their `usage`. Now `room_judge` carries the judge's tokens for the run so far, and the factory prices them, never above the run's metered cost | No new metering path. The split is the harness's report, for people: no cap reads it |
| WG10: the implement stage no longer includes them | It keeps the cost of a judge whose run posted no verdict, and of one with no price | The tokens travel with the verdict |
| WG10: a workflow with fewer than 10 finished tasks | "Finished" is: ended after at least one run, under the workflow the task ended with. The median needs 10 priced tasks | Escalated and closed tasks are the cost of a workflow too |
| Rollout: 5 needs nothing | Task 11 needs pull request 2 | The cost is noted beside the result, in the file Task 4 creates |

**A premise to correct.** The question behind WG10 said that `careful` had run 6 times with no merge. The public record, once it reads the status comments, shows 41 ended tasks and 21 merges since 26 September. A second count with separate code gives the same. The decision to measure stands. The review on 31 March starts from these numbers.

## Every way into the code, for a plan-first task

`Implementing` starts a coding run from `Queued` only. Each row reaches it, or used to.

| Path | Now | Test |
|---|---|---|
| The plan is approved | Codes | `TestApproveRunsTheApprovedScope` |
| `planGate: auto`, on a `ready` plan | Codes, and says so | `TestPlanGateAutoApprovesAndSaysSo` |
| The scoper ends `budget-run`, `budget_calls`, or with no scope | `Escalated`, `plan_missing` | `TestAPlanFirstTaskWithoutAPlanStops` |
| A class with `requires: [plan]` made it plan-first | The same | `TestClassRequiringPlanMakesTaskPlanFirst`, `TestAPlanFirstTaskWithoutAPlanStops` ("a class requires it") |
| A question, then `/factory retry` | Shows the plan with its assumptions, under `auto` too | `TestAQuestionedPlanIsShownWithItsAssumptions` |
| A question on a task with no issue | Waits for its plan | `TestAQuestionWithNoIssueWaitsForItsPlan` |
| A question asked at intake, then answered | The scoper runs; the task still owes a plan | `TestWhoOwesAPlan` (no test of its own) |
| `/factory retry` after the revision limit | One planning run, then one revision | `TestARetryAfterTwoRejectionsGivesOnePlanAndOneRevision` |
| `/factory retry` or `retry deeper` after `plan_missing`, `scoper_failed` or a manual stop; the rescue on another harness | Plans again | `TestARetryOfAPlanFirstTaskPlansAgain` |
| `/factory plan split` on a plan with no split | Stays in review | `TestAPlanSplitWithNoSplitStaysInReview` |
| A part of an approved split | Codes: its plan was approved with the split | `TestWhoOwesAPlan`, `TestAPartsPlanHasPassed` |
| `/factory plan skip`, by a maintainer | Codes, recorded as `skipped` | `TestOnlyAMaintainerSkipsThePlan` |
| The same, sent before the task stops | Held, then applied | `TestAnEarlyPlanSkipIsHeld` |
| Already queued without a plan at the upgrade | `plan_missing` | `TestATaskQueuedWithoutAPlanAtTheUpgradeStops` |
| Already coding at the upgrade | Goes on | the same test |

An investigation and a task that is not plan-first owe no plan (`TestWhoOwesAPlan`). A scoper resumed after an infrastructure failure is still the scoper's own run.

---

# Pull request 1: plan-first

### Task 1: No plan, no code (WG1)

**Files:**
- Modify: `internal/factory/fmetrics/fmetrics.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/factory/reconciler/plangate.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/scoper.go`, `internal/summary/runstatus.go`, `internal/summary/waiting.go`
- Test: `internal/factory/reconciler/plangate_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/config.md`, `website/content/docs/reference/narration.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`, `web/src/reasons.ts`

**Interfaces:**
- Produces: `ReasonPlanMissing = "plan_missing"`; `func planOwed(t *v1alpha1.Task) bool`, true while a plan-first task has no approved plan; `func (r *Reconciler) planMissing(ctx, cfg, t, outcome string) error`, which ends the scoper's run as `Escalated`. Tasks 2 and 3 call both.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/reconciler/plangate_test.go
@@ -288 +288,109 @@ func TestClassRequiringPlanMakesTaskPlanFirst(t *testing.T) {
 }
+
+// infraNeedsPlan makes a rig's repository hold a class that requires a plan, and its task of it: plan-first
+// by policy, not by label.
+func infraNeedsPlan(t *testing.T) (*rig, *v1alpha1.Task) {
+	t.Helper()
+	tk := issueTask("3buqdlot", 7, "# Update infra\n\n## Acceptance check\n`task check` passes.")
+	tk.Spec.Intake = &v1alpha1.TaskIntake{Class: "infra", Login: "Smana"}
+	g := shippedRig(t, tk)
+	g.r.Cfg.Current().Defaults.PredictedClass = "infra"
+	g.r.Cfg.Current().Repositories[0].Classes["infra"] = config.Class{Live: true,
+		AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"plan"}}
+	return g, tk
+}
+
+// implementers counts the claims of the runs that write code.
+func implementers(g *rig) int {
+	n := 0
+	for _, s := range g.runs.specs {
+		if s.Role == "implementer" || s.Role == "tester" {
+			n++
+		}
+	}
+	return n
+}
+
+// A plan-first task whose planning run leaves no plan stops and says why: no code before an approved plan.
+func TestAPlanFirstTaskWithoutAPlanStops(t *testing.T) {
+	rigs := map[string]func(*testing.T) (*rig, *v1alpha1.Task){
+		"labelled plan-first": func(t *testing.T) (*rig, *v1alpha1.Task) { return planGateRig(t, "alice") },
+		"a class requires it": infraNeedsPlan,
+	}
+	for name, c := range map[string]struct{ phase, reason, says, outcome string }{
+		"its run budget":       {"BudgetExhausted", "budget-run", "the planning agent ran out of budget", "budget"},
+		"its tool-call limit":  {"Failed", "budget_calls", "the planning agent reached its tool-call limit", "budget_calls"},
+		"finished, no handoff": {"Succeeded", "agent_finished", "the planning agent finished without handing off a plan", "missing"},
+	} {
+		for from, rigOf := range rigs {
+			t.Run(from+", "+name, func(t *testing.T) {
+				g, _ := rigOf(t)
+				g.reconcile(t, "3buqdlot", 3)
+				tk := endScoper(t, g, c.phase, c.reason)
+				if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != ReasonPlanMissing {
+					t.Fatalf("got %s/%s, want Escalated/plan_missing", tk.Status.Phase, tk.Status.Reason)
+				}
+				if tk = g.reconcile(t, "3buqdlot", 2); implementers(g) != 0 || tk.Status.Phase != v1alpha1.PhaseEscalated {
+					t.Fatalf("code started with no plan: %s, runs %+v", tk.Status.Phase, tk.Status.Runs)
+				}
+				said := strings.Join(eventCommentBodies(g.f, 7), "\n")
+				if !strings.Contains(said, "no plan was produced: "+c.says) || !strings.Contains(said, "`/factory retry`") {
+					t.Fatalf("the issue is not told why, or what next:\n%s", said)
+				}
+				if !slices.ContainsFunc(g.metrics.recorded, func(m string) bool {
+					return strings.HasPrefix(m, "scoper ") && strings.HasSuffix(m, " "+c.outcome)
+				}) {
+					t.Fatalf("outcome %s not counted: %v", c.outcome, g.metrics.recorded)
+				}
+			})
+		}
+	}
+}
+
+func TestWhoOwesAPlan(t *testing.T) {
+	planFirst := func(edit func(*v1alpha1.Task)) *v1alpha1.Task {
+		tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Outcome: config.OutcomePlanFirst, ScopeMode: string(config.ScopeScoper)}}
+		edit(tk)
+		return tk
+	}
+	for name, c := range map[string]struct {
+		task *v1alpha1.Task
+		want bool
+	}{
+		"plan-first":                   {planFirst(func(*v1alpha1.Task) {}), true},
+		"a revised plan":               {planFirst(func(tk *v1alpha1.Task) { tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanRevised} }), true},
+		"an approved plan":             {planFirst(func(tk *v1alpha1.Task) { tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanApproved} }), false},
+		"a part, its scope approved":   {planFirst(func(tk *v1alpha1.Task) { tk.Spec.Scope = &v1alpha1.TaskScope{} }), false},
+		"an investigation":             {planFirst(func(tk *v1alpha1.Task) { tk.Spec.ScopeMode = string(config.ScopeOff) }), false},
+		"any other task":               {planFirst(func(tk *v1alpha1.Task) { tk.Spec.Outcome = config.OutcomeChange }), false},
+		"its scoper alone already ran": {planFirst(func(tk *v1alpha1.Task) { tk.Status.Runs = []v1alpha1.RunRecord{{Role: "triager"}} }), true},
+		"its implementer already ran":  {planFirst(func(tk *v1alpha1.Task) { tk.Status.Runs = []v1alpha1.RunRecord{{Role: "implementer"}} }), false},
+	} {
+		if got := planOwed(c.task); got != c.want {
+			t.Errorf("%s: planOwed = %v, want %v", name, got, c.want)
+		}
+	}
+}
+
+// A task queued for its implementer by a release that started it without a plan stops at the upgrade; one
+// whose implementer already ran goes on.
+func TestATaskQueuedWithoutAPlanAtTheUpgradeStops(t *testing.T) {
+	queue := func(t *testing.T, runs ...v1alpha1.RunRecord) (*rig, *v1alpha1.Task) {
+		g, _ := planGateRig(t, "alice")
+		tk := g.reconcile(t, "3buqdlot", 2)
+		tk.Status.Scope = &v1alpha1.ScopeStatus{State: "failed"}
+		tk.Status.Runs, tk.Status.NextTrigger = runs, "initial"
+		if err := g.c.Status().Update(t.Context(), tk); err != nil {
+			t.Fatal(err)
+		}
+		return g, g.reconcile(t, "3buqdlot", 1)
+	}
+	scoper := v1alpha1.RunRecord{ID: rid(0), Role: "triager", Persona: "scoper", Trigger: "initial", Reason: "budget-run"}
+	if g, tk := queue(t, scoper); tk.Status.Reason != ReasonPlanMissing || implementers(g) != 0 {
+		t.Fatalf("%s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
+	}
+	coded := v1alpha1.RunRecord{ID: rid(1), Role: "implementer", Trigger: "initial", Reason: "agent_finished"}
+	if g, tk := queue(t, scoper, coded); implementers(g) != 1 {
+		t.Fatalf("a task already coding was stopped: %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'TestAPlanFirstTaskWithoutAPlanStops|TestWhoOwesAPlan|TestATaskQueuedWithoutAPlanAtTheUpgradeStops' -count=1
```

Expected: `undefined: ReasonPlanMissing`. With the constant alone, the six cases of the first test say `got Queued/, want Escalated/plan_missing`, and the upgrade test says `Implementing/ with 1 implementer runs`.

- [ ] **Step 3: Stop the task at each end of the scoper, and at the door to the code**

```diff
+++ internal/factory/fmetrics/fmetrics.go
@@ -154,3 +154,3 @@ func stageEffects() []string {
 		"not_needed", "asked_answered", "asked_assumed",
-		"ready", "asked", "answer_changed_scope", "failed_open",
+		"ready", "asked", "answer_changed_scope", "failed_open", "no_plan",
 		"proposed_accepted", "proposed_declined", "not_proposed",
+++ internal/factory/narrate/narrate.go
@@ -1015,2 +1015,17 @@ func hints() map[string]string {
 
+// planMissingCause is why a plan-first task's last planning run left no plan.
+func planMissingCause(t *v1alpha1.Task) string {
+	end := ""
+	if n := len(t.Status.Runs); n > 0 {
+		end = t.Status.Runs[n-1].Reason
+	}
+	switch end {
+	case "budget-run":
+		return "the planning agent ran out of budget"
+	case envelope.EndBudgetCalls:
+		return "the planning agent reached its tool-call limit"
+	}
+	return "the planning agent finished without handing off a plan"
+}
+
 // deeperOffered: the task's workflow offers a deeper one and the task has not stepped up yet, so
@@ -1058,2 +1073,5 @@ func EndedFor(t *v1alpha1.Task, phase, reason, payer string, maintainers ...stri
 	why := Reason(reason)
+	if reason == "plan_missing" {
+		why = "no plan was produced: " + planMissingCause(t) + ", so no code was written"
+	}
 	if reason == "budget-person" && strings.HasPrefix(payer, "system:") {
+++ internal/factory/reasons/reasons.go
@@ -167,2 +167,3 @@ var table = map[string]Words{
 	"patch_too_large":               {Short: "exceeds the file or line limit", Long: "it changes more files or lines than its class allows", Next: ""},
+	"plan_missing":                  {Short: "no plan was produced", Long: "no plan was produced, so no code was written", Next: "a maintainer comments `/factory retry` to run the planning agent again"},
 	"plan_review":                   {Short: "waiting on plan approval", Long: "the scoper proposed a plan and waits for the author or a maintainer to approve, revise, or split it", Next: "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`"},
+++ internal/factory/reconciler/plangate.go
@@ -22,2 +22,3 @@ const (
 	ReasonPlanRevisionLimit = "plan_revision_limit"
+	ReasonPlanMissing       = "plan_missing"
 	LabelPlanProposed       = "factory/plan-proposed"
@@ -52,2 +53,23 @@ func planGateApplies(t *v1alpha1.Task) bool {
 
+// planOwed: t promised a plan before any code and has none approved. A part of a split carries its approved
+// scope, and an investigation or a review writes no code: neither plans a scoper. A task whose implementer or
+// tester already ran began before this rule, and goes on.
+func planOwed(t *v1alpha1.Task) bool {
+	return planGateApplies(t) && scoperPlanned(t) && !slices.ContainsFunc(t.Status.Runs, func(rec v1alpha1.RunRecord) bool {
+		return rec.Role == "implementer" || rec.Role == "tester"
+	})
+}
+
+// planMissing stops a plan-first task whose planning run left no plan. status.scope stays unset, so whatever
+// starts the task's next run starts the scoper. outcome counts the scoper run, "" when it is already counted.
+func (r *Reconciler) planMissing(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, outcome string) error {
+	r.log().Warn("a plan-first task has no approved plan: it stops before any code", "task.id", t.Name, "outcome", outcome)
+	t.Status.Scope = nil
+	r.noteStage(t, "plan", "no_plan")
+	if class := t.Spec.PredictedClass; outcome != "" {
+		record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, outcome) })
+	}
+	return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonPlanMissing)
+}
+
 func (r *Reconciler) autoApprovePlanGate(ctx context.Context, cfg *config.Config, t *v1alpha1.Task,
+++ internal/factory/reconciler/reconciler.go
@@ -2038,2 +2038,6 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
+	// The last door before code: whatever queued a plan-first task, only its scoper starts without a plan.
+	if planOwed(t) && !scoperDue(t) {
+		return r.planMissing(ctx, cfg, t, "")
+	}
 	// Drive the next pre-implementer or implementer stage from the compiled stage list (WR11).
+++ internal/factory/reconciler/scoper.go
@@ -95,2 +95,4 @@ func (r *Reconciler) scoped(ctx context.Context, cfg *config.Config, t *v1alpha1
 	switch {
+	case sc == nil && phase == "Succeeded" && planOwed(t):
+		return r.planMissing(ctx, cfg, t, "missing")
 	case sc == nil && phase == "Succeeded":
@@ -138,3 +140,4 @@ func (r *Reconciler) lastScope(ctx context.Context, t *v1alpha1.Task) (*envelope
 // tool-call limit (HR2: the harness's budget_calls), fail open as designed (drill 6ysg5vvt): the
-// task runs whole, unscoped, and the room says the scope was not checked. Every other end is a
+// task runs whole, unscoped, and the room says the scope was not checked. A plan-first task stops there
+// instead (planMissing): its promise is no code before an approved plan. Every other end is a
 // failure of the scoper or its infrastructure, and the implementer never starts unscoped after it
@@ -144,6 +147,10 @@ func (r *Reconciler) lastScope(ctx context.Context, t *v1alpha1.Task) (*envelope
 func (r *Reconciler) scoperFailed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
-	switch reason {
-	case "budget-run":
+	switch {
+	case reason == "budget-run" && planOwed(t):
+		return r.planMissing(ctx, cfg, t, "budget")
+	case reason == envelope.EndBudgetCalls && planOwed(t):
+		return r.planMissing(ctx, cfg, t, envelope.EndBudgetCalls)
+	case reason == "budget-run":
 		return r.scopeNotChecked(ctx, cfg, t, "the scoper ran out of budget before handing off", "failed", "budget")
-	case envelope.EndBudgetCalls:
+	case reason == envelope.EndBudgetCalls:
 		return r.scopeNotChecked(ctx, cfg, t, "the scoper reached its tool-call limit before handing off", "failed", envelope.EndBudgetCalls)
+++ internal/summary/runstatus.go
@@ -93,3 +93,4 @@ func failureWords() map[string]string {
 		"model_unavailable_quota": "the model provider refused: quota", "scoper_failed": "the scope was not checked",
-		"agent_stuck": "the agent was stuck", "stuck": "no activity", "stalled": "no progress",
+		"plan_missing": "no plan was produced",
+		"agent_stuck":  "the agent was stuck", "stuck": "no activity", "stalled": "no progress",
 		"not_met": "the acceptance checks are unmet", "judge_impossible": "cannot be done as asked", "pod_lost": "the sandbox was lost",
+++ internal/summary/waiting.go
@@ -227,2 +227,4 @@ var summaryReasonCodes = []string{
 	"plan_review",
+	"plan_missing",
+	"plan_revision_limit",
 	"budget-family",
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -120,0 +121,4 @@ status field only, but an older CRD drops what the factory writes there.
+- **A plan-first task writes no code before a plan is approved.** A scoper that ran out of budget, reached its tool-call
+  limit or left no plan used to start the implementer anyway. The task now stops as `plan_missing`, and `/factory retry`
+  plans again. So does a task a policy made plan-first with `requires: [plan]`. A task queued for its implementer without a
+  plan at the upgrade stops the same way; one already coding goes on.
+++ website/content/docs/reference/config.md
@@ -420 +420,2 @@ limits (the run cap or the tool-call limit) or after finishing with no scope sta
-unscoped, and the room says "scope not checked". Any other failure of the scoper (an agent error, a
+unscoped, and the room says "scope not checked". A [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}})
+task never does: with no plan it escalates as `plan_missing`, and no code is written. Any other failure of the scoper (an agent error, a
+++ website/content/docs/reference/narration.md
@@ -209,0 +210 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
+| `plan_missing` | A `plan-first` task's scoper produced no plan: it ran out of budget, reached its tool-call limit, or finished without handing one off. The comment says which. No code was written. `/factory retry` runs the scoper again |
+++ website/content/docs/use/workflow/plans-and-splits.md
@@ -51,0 +52,3 @@ Label the issue `plan-first` (or tick **Plan first** in the New task form or the
+No plan, no code. When the scoper runs out of budget, reaches its tool-call limit or ends without a plan, the task stops
+(`plan_missing`) and says why. A maintainer's `/factory retry` plans again.
+
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
bash hack/docs.sh && (cd web && npm ci && npm run build)
go test ./internal/factory/reconciler ./internal/factory/reasons ./internal/factory/narrate ./internal/summary -count=1
```

Expected: four `ok` lines. `web/src/reasons.ts` and `internal/humanapi/ui/dist/assets/app.js` changed.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "fix(factory): a plan-first task writes no code when its scoper leaves no plan"
```

### Task 2: A retry goes back to planning (WG2)

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/chat/slack/plancard.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/factory/reconciler/effects.go`, `internal/factory/reconciler/plangate.go`, `internal/factory/reconciler/scoper.go`, `internal/factory/reconciler/stepup.go`, `internal/factory/reconciler/watch.go`, `internal/summary/summary.go`, `web/src/needs.ts`, `web/src/summary.ts`
- Test: `internal/factory/reconciler/plangate_test.go`, `internal/summary/summary_test.go`, `web/test/needs.test.ts`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/narration.md`, `website/content/docs/use/cheat-sheet.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `config/crd/maku.ogenki.io_tasks.yaml`, `internal/humanapi/ui/dist/assets/app.js`, `web/src/reasons.ts`

**Interfaces:**
- Consumes: `planOwed`, `planMissing` (Task 1).
- Produces: `func (r *Reconciler) showAssumedPlan(ctx, cfg, t, c forge.Comment) (bool, error)`, which puts a questioned plan in review; the plan state `assumed`; `summary.ProposedPlan.Assumptions []string`.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/reconciler/plangate_test.go
@@ -396 +396,162 @@ func TestATaskQueuedWithoutAPlanAtTheUpgradeStops(t *testing.T) {
 }
+
+// planQuestion is a scope that asks, with the assumption it would make.
+func planQuestion() envelope.Scope {
+	return envelope.Scope{State: envelope.ScopeQuestion, Task: "Move the storage layer behind an interface.",
+		Question: "Which backend stays the default?", Assumptions: []string{"Postgres stays the default."},
+		Touches: []string{"internal/store/store.go"}, Plan: []string{"Extract the interface"},
+		Acceptance: []envelope.Acceptance{{Check: "go test ./...", Proves: "all tests pass"}}}
+}
+
+// endRun ends run n with phase and reason, then reconciles once.
+func endRun(t *testing.T, g *rig, n int, phase, reason string) *v1alpha1.Task {
+	t.Helper()
+	g.runs.set(rid(n), phase)
+	g.log.end(rid(n), phase, reason)
+	return g.reconcile(t, "3buqdlot", 1)
+}
+
+// planStops are the ends that leave a plan-first task escalated with no approved plan.
+var planStops = map[string]struct {
+	reason string
+	stop   func(*testing.T, *rig) *v1alpha1.Task
+}{
+	"no plan":        {ReasonPlanMissing, func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "BudgetExhausted", "budget-run") }},
+	"a failed run":   {ReasonScoperFailed, func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "Failed", "agent_error") }},
+	"a stop by hand": {"manual", func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "Revoked", "manual") }},
+	"a question": {ReasonNeedsAuthor, func(t *testing.T, g *rig) *v1alpha1.Task {
+		scopeHandoff(g, 0, planQuestion())
+		return endRun(t, g, 0, "Succeeded", "agent_finished")
+	}},
+	"two rejections": {ReasonPlanRevisionLimit, func(t *testing.T, g *rig) *v1alpha1.Task {
+		tk := endScoperReady(g, t, g.reconcile(t, "3buqdlot", 0), rid(0), nil)
+		appendComment(g, 7, forge.Comment{ID: 11, Author: "alice", Body: "/factory plan revise Keep the cache", At: now.Add(time.Minute)})
+		tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 2), rid(1), nil)
+		appendComment(g, 7, forge.Comment{ID: 12, Author: "alice", Body: "/factory plan revise Not that file either", At: now.Add(2 * time.Minute)})
+		return g.reconcile(t, tk.Name, 1)
+	}},
+}
+
+// Whatever stopped a plan-first task, a retry goes back to planning: the implementer never starts without an
+// approved plan. A question's retry shows the plan with its assumptions.
+func TestARetryOfAPlanFirstTaskPlansAgain(t *testing.T) {
+	for name, s := range planStops {
+		for _, cmd := range []string{cmdRetry, cmdRetryDeeper, cmdRetryRescue} {
+			t.Run(name+", "+cmd, func(t *testing.T) {
+				g, _ := planGateRig(t, "alice")
+				g.reconcile(t, "3buqdlot", 3)
+				tk := s.stop(t, g)
+				if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != s.reason {
+					t.Fatalf("got %s/%s, want Escalated/%s", tk.Status.Phase, tk.Status.Reason, s.reason)
+				}
+				if cmd == cmdRetryRescue {
+					tk.Status.Profile.Harness = config.HarnessOpenCode
+					if err := g.c.Status().Update(t.Context(), tk); err != nil {
+						t.Fatal(err)
+					}
+				}
+				before := len(tk.Status.Runs)
+				appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmd, At: now.Add(3 * time.Minute)})
+				tk = g.reconcile(t, "3buqdlot", 2)
+				if implementers(g) != 0 {
+					t.Fatalf("code started with no approved plan: %+v", tk.Status.Runs)
+				}
+				if s.reason == ReasonNeedsAuthor && cmd == cmdRetry {
+					if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview || len(tk.Status.Runs) != before {
+						t.Fatalf("got %s/%s after %d runs, want the plan under review", tk.Status.Phase, tk.Status.Reason, len(tk.Status.Runs))
+					}
+					return
+				}
+				if len(tk.Status.Runs) != before+1 || current(tk).Role != "triager" || tk.Status.Phase != v1alpha1.PhaseImplementing {
+					t.Fatalf("%s/%s, runs %+v: want a new scoper run", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
+				}
+			})
+		}
+	}
+}
+
+// A question, then a retry: the plan is shown with the assumption it rests on, and approving it runs on it.
+// planGate auto approves a ready plan only, and a task with no issue has nobody to ask.
+func TestAQuestionedPlanIsShownWithItsAssumptions(t *testing.T) {
+	for name, edit := range map[string]func(*rig){
+		"manual": func(*rig) {},
+		"auto":   func(g *rig) { g.r.Cfg.Current().Repositories[0].Workflow.PlanGate = "auto" },
+	} {
+		t.Run(name, func(t *testing.T) {
+			g, _ := planGateRig(t, "alice")
+			edit(g)
+			g.reconcile(t, "3buqdlot", 3)
+			scopeHandoff(g, 0, planQuestion())
+			endRun(t, g, 0, "Succeeded", "agent_finished")
+			if asked := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(asked, "`/factory retry`, and its plan waits for approval") {
+				t.Errorf("the question does not say a retry shows a plan:\n%s", asked)
+			}
+			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetry, At: now.Add(time.Minute)})
+			tk := g.reconcile(t, "3buqdlot", 1)
+			if tk.Status.Reason != ReasonPlanReview || tk.Status.Scope == nil || tk.Status.Scope.State != "assumed" ||
+				tk.Status.Retries != 1 || !slices.Contains(g.f.Removed(7), LabelNeedsAuthor) {
+				t.Fatalf("%s/%s scope %+v, retries %d, removed %v", tk.Status.Phase, tk.Status.Reason, tk.Status.Scope, tk.Status.Retries, g.f.Removed(7))
+			}
+			said := eventCommentBodies(g.f, 7)
+			for _, want := range []string{"Move the storage layer", "Which backend stays the default?", "Postgres stays the default.", "/factory plan approve"} {
+				if !strings.Contains(said[len(said)-1], want) {
+					t.Errorf("the plan lacks %q:\n%s", want, said[len(said)-1])
+				}
+			}
+			appendComment(g, 7, forge.Comment{ID: 78, Author: "alice", Body: cmdPlanApprove, At: now.Add(2 * time.Minute)})
+			g.reconcile(t, "3buqdlot", 2)
+			if s := g.runs.specs[rid(1)]; s.Role != "implementer" || !strings.Contains(s.TaskText, "first assumption") {
+				t.Fatalf("the approved plan did not run on its assumption: %+v", s)
+			}
+		})
+	}
+}
+
+// A schedule's task has no author to ask: its question becomes a plan with assumptions, still under review.
+func TestAQuestionWithNoIssueWaitsForItsPlan(t *testing.T) {
+	g, _ := planGateRig(t, "")
+	tk := g.reconcile(t, "3buqdlot", 3)
+	tk.Spec.Issue = 0
+	st := tk.Status
+	if err := g.c.Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	tk.Status = st
+	scopeHandoff(g, 0, planQuestion())
+	tk = endRun(t, g, 0, "Succeeded", "agent_finished")
+	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview || implementers(g) != 0 {
+		t.Fatalf("got %s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
+	}
+}
+
+// After two rejections a retry plans once more, with the last note, and allows one more revision. The
+// revision count never goes back: the API and the CLI name the plan a decision answers by it.
+func TestARetryAfterTwoRejectionsGivesOnePlanAndOneRevision(t *testing.T) {
+	g, _ := planGateRig(t, "alice")
+	g.reconcile(t, "3buqdlot", 3)
+	tk := planStops["two rejections"].stop(t, g)
+	last := eventCommentBodies(g.f, 7)
+	if !strings.Contains(last[len(last)-1], "`/factory retry`") {
+		t.Fatalf("the limit does not say how to plan again:\n%s", last[len(last)-1])
+	}
+	round := tk.Status.Plan.Revisions
+	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetry, At: now.Add(3 * time.Minute)})
+	tk = g.reconcile(t, "3buqdlot", 2)
+	if !strings.Contains(g.runs.specs[rid(2)].TaskText, "Not that file either") {
+		t.Fatalf("the new plan's brief lacks the last note:\n%s", g.runs.specs[rid(2)].TaskText)
+	}
+	tk = endScoperReady(g, t, tk, rid(2), nil)
+	if tk.Status.Reason != ReasonPlanReview || tk.Status.Plan.Revisions < round || round != 2 {
+		t.Fatalf("%s, revisions %d after %d", tk.Status.Reason, tk.Status.Plan.Revisions, round)
+	}
+	appendComment(g, 7, forge.Comment{ID: 78, Author: "alice", Body: "/factory plan revise Smaller", At: now.Add(4 * time.Minute)})
+	tk = g.reconcile(t, "3buqdlot", 2)
+	if len(tk.Status.Runs) != 4 || current(tk).Role != "triager" {
+		t.Fatalf("the retry allowed no revision: %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+	endScoperReady(g, t, tk, rid(3), nil)
+	appendComment(g, 7, forge.Comment{ID: 79, Author: "alice", Body: "/factory plan revise Again", At: now.Add(5 * time.Minute)})
+	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != ReasonPlanRevisionLimit || implementers(g) != 0 {
+		t.Fatalf("got %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+}
+++ internal/summary/summary_test.go
@@ -669,3 +669,3 @@ func TestDescribeOutputPush(t *testing.T) {
 
-// While a plan-first task waits in plan review, the summary carries the scoper's ready plan, so the
+// While a plan-first task waits in plan review, the summary carries the scoper's plan, so the
 // room shows what it asks a maintainer to approve; any other state carries none (gcp-0, 2026-11-25).
@@ -680,2 +680,7 @@ func TestPlanReviewCarriesTheProposedPlan(t *testing.T) {
 	}
+	// A question nobody answered: the plan is shown with the assumption it rests on.
+	scope.State, scope.Question, scope.Assumptions = envelope.ScopeQuestion, "Which page?", []string{"The runbook."}
+	if p := view(st, "r", "https://x/r/r", owner(), 0, time.Now()).Status.ProposedPlan; p == nil || !slices.Equal(p.Assumptions, scope.Assumptions) {
+		t.Fatalf("an assumed plan %+v", p)
+	}
 	st.Facts.Phase, st.Facts.Reason = "Implementing", ""
+++ web/test/needs.test.ts
@@ -995,2 +995,7 @@ describe("the plan-review card shows the proposed plan (gcp-0, 2026-11-25)", ()
   });
+  it("says what the plan assumes, before its steps", () => {
+    const li = needCard(item, { hands: {}, plan: { ...plan, assumptions: ["Runbook 08 replaces 07."] } });
+    expect(li.querySelector(".need-plan-head")?.textContent).toBe("It assumes");
+    expect(li.querySelector("details.need-plan li")?.textContent).toBe("Runbook 08 replaces 07.");
+  });
   it("takes the plan from the room's summary", () => {
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'TestARetry|TestAQuestion' -count=1
go test ./internal/summary -run TestPlanReviewCarriesTheProposedPlan -count=1
```

Expected, among others: `Escalated/plan_missing after 1 runs, want the plan under review` for the question, `Queued/ scope &{State:assumed Seq:1}` for the task with no issue, and `the limit does not say how to plan again` for the second rejection.

- [ ] **Step 3: Send the retry to the scoper**

```diff
+++ api/factory/v1alpha1/task_types.go
@@ -940,5 +940,6 @@ type PlanGateStatus struct {
 	State string `json:"state,omitempty"`
-	// Revisions counts how many times the plan was revised via /factory plan revise (at most 1).
+	// Revisions counts the answers that sent a plan back (/factory plan revise). It never goes down: a decision
+	// names the plan it answers by it. Bounded as status.runs is.
 	// +kubebuilder:validation:Minimum=0
-	// +kubebuilder:validation:Maximum=4
+	// +kubebuilder:validation:Maximum=256
 	// +optional
+++ internal/chat/slack/plancard.go
@@ -226,2 +226,5 @@ func planSummary(p *summary.ProposedPlan) string {
 	b.WriteString("Plan: " + answerText(p.Task))
+	for _, s := range p.Assumptions {
+		b.WriteString("\nAssumes: " + answerText(s))
+	}
 	for i, s := range p.Steps {
+++ internal/factory/narrate/narrate.go
@@ -366,5 +366,9 @@ func NeedsAuthor(t *v1alpha1.Task, question, assumption string, maintainers []st
 	}
+	planned := ""
+	if t.Spec.Outcome == config.OutcomePlanFirst {
+		planned = ", and its plan waits for approval"
+	}
 	b.WriteString("\n\n**To answer**, edit this issue's title or body: the factory reads the issue as it was labelled, " +
 		"never its comments. Then a maintainer re-applies `factory/ready`. **To proceed on the assumption**, a maintainer " +
-		"comments `/factory retry`. Without either, the task stops when its escalation expires.")
+		"comments `/factory retry`" + planned + ". Without either, the task stops when its escalation expires.")
 	if len(maintainers) > 0 {
@@ -418,2 +422,11 @@ func PlanProposed(t *v1alpha1.Task, sc *envelope.Scope, sp *envelope.Split, room
 		b.WriteString(summary(sc.Task, maxBody/3))
+		if sc.Question != "" {
+			b.WriteString("\n\n**The scoper asked, and nobody answered:**\n\n" + summary(sc.Question, 500))
+		}
+		if len(sc.Assumptions) > 0 {
+			b.WriteString("\n\n**It assumes:**\n")
+			for _, a := range sc.Assumptions {
+				fmt.Fprintf(&b, "- %s\n", prose(strings.Join(strings.Fields(a), " "), 300))
+			}
+		}
 		if len(sc.Touches) > 0 {
@@ -490,3 +503,5 @@ func PlanRevisionLimit(t *v1alpha1.Task, actor string, maintainers []string, roo
 	var b strings.Builder
-	fmt.Fprintf(&b, "Agent factory task `%s`: @%s asked to revise the plan a second time. Each task allows one plan revision, so a maintainer decides next (room: [the room](%s)).",
+	fmt.Fprintf(&b, "Agent factory task `%s`: @%s asked to revise the plan a second time, so a maintainer decides next (room: [the room](%s)). "+
+		"**To plan again** with that note, a maintainer comments `/factory retry`: it gives one more plan, and one more revision. "+
+		"Without it, the task stops when its escalation expires.",
 		t.Name, actor, room)
+++ internal/factory/reasons/reasons.go
@@ -169,3 +169,3 @@ var table = map[string]Words{
 	"plan_review":                   {Short: "waiting on plan approval", Long: "the scoper proposed a plan and waits for the author or a maintainer to approve, revise, or split it", Next: "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`"},
-	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer reviews the plan and chooses `/factory retry` or edits the issue"},
+	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer comments `/factory retry` for one more plan with the last note, or edits the issue"},
 	"pod_lost":                      {Short: "the sandbox was lost", Long: "the sandbox was lost (spot reclaim or eviction)", Next: ""},
+++ internal/factory/reconciler/effects.go
@@ -22,2 +22,5 @@ const maxStages = 16
 func stageOf(run v1alpha1.RunRecord) string {
+	if run.Role == "triager" && run.Persona == "scoper" { // a step taken before any plan plans first
+		return "plan"
+	}
 	if run.Trigger == TriggerEscalation {
@@ -25,5 +28,2 @@ func stageOf(run v1alpha1.RunRecord) string {
 	}
-	if run.Role == "triager" && run.Persona == "scoper" {
-		return "plan"
-	}
 	switch run.Role {
+++ internal/factory/reconciler/plangate.go
@@ -35,2 +35,4 @@ const (
 
+	// maxPlanRevisions is how often one plan may be sent back before a maintainer decides. Their retry plans
+	// again and allows as many more.
 	maxPlanRevisions = 1
@@ -68,4 +70,4 @@ func (r *Reconciler) planMissing(ctx context.Context, cfg *config.Config, t *v1a
 	r.noteStage(t, "plan", "no_plan")
-	if class := t.Spec.PredictedClass; outcome != "" {
-		record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, outcome) })
+	if outcome != "" {
+		r.countScoper(ctx, t, outcome)
 	}
@@ -93,4 +95,25 @@ func (r *Reconciler) autoApprovePlanGate(ctx context.Context, cfg *config.Config
 
+// showAssumedPlan answers a plain retry of a plan-first task its scoper bounced (SC8 (b)): the plan and the
+// assumptions it rests on go to review, with no second scoper run. False when the room no longer holds the
+// scope: the caller plans again.
+func (r *Reconciler) showAssumedPlan(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c forge.Comment) (bool, error) {
+	if !planOwed(t) || t.Status.Reason != ReasonNeedsAuthor {
+		return false, nil
+	}
+	sc, err := r.taskScope(ctx, t)
+	if sc == nil || err != nil {
+		return false, err
+	}
+	markHandled(t, c.ID)
+	r.leaveBounce(ctx, t, "retry")
+	t.Status.Retries++
+	t.Status.RetriedBy = v1alpha1.Person(c.Author)
+	r.intervention(ctx, cfg, t, "retry")
+	return true, r.enterPlanGate(ctx, cfg, t, assumed(sc.Scope), nil, sc.Seq, "assumed")
+}
+
+// enterPlanGate puts the scoper's plan to review. state is status.scope's: ready, or assumed for the plan of a
+// question nobody answered.
 func (r *Reconciler) enterPlanGate(ctx context.Context, cfg *config.Config, t *v1alpha1.Task,
-	sc *envelope.Scope, sp *envelope.Split, seq int64) error {
+	sc *envelope.Scope, sp *envelope.Split, seq int64, state string) error {
 	if err := r.resolveProfile(ctx, cfg, t, sc); err != nil {
@@ -103,3 +126,3 @@ func (r *Reconciler) enterPlanGate(ctx context.Context, cfg *config.Config, t *v
 	}
-	t.Status.Scope = &v1alpha1.ScopeStatus{State: "ready", Seq: seq}
+	t.Status.Scope = &v1alpha1.ScopeStatus{State: state, Seq: seq}
 	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, sc != nil))
@@ -118,4 +141,3 @@ func (r *Reconciler) enterPlanGate(ctx context.Context, cfg *config.Config, t *v
 	}
-	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
-	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, "ready") })
+	n, name := t.Spec.Issue, t.Name
 	if n > 0 {
@@ -200,5 +222,11 @@ func (r *Reconciler) applyPlanRevise(ctx context.Context, cfg *config.Config, t
 	r.leavePlanGate(ctx, t, PlanRevised)
-	if t.Status.Plan.Revisions >= maxPlanRevisions {
+	// Revisions only grows: a decision names the plan it answers by it. The note and the empty scope are what
+	// a retry plans again from, after the limit too.
+	last := t.Status.Plan.Revisions%(maxPlanRevisions+1) == maxPlanRevisions
+	t.Status.Plan.Revisions++
+	t.Status.Plan.RevisionNote = ans.note
+	t.Status.Scope = nil
+	t.Status.Split = nil
+	if last {
 		t.Status.Plan.State = PlanEscalated
-		t.Status.Plan.RevisionNote = ""
 		r.to(t, v1alpha1.PhaseEscalated, ReasonPlanRevisionLimit)
@@ -209,6 +237,2 @@ func (r *Reconciler) applyPlanRevise(ctx context.Context, cfg *config.Config, t
 	}
-	t.Status.Plan.Revisions++
-	t.Status.Plan.RevisionNote = ans.note
-	t.Status.Scope = nil
-	t.Status.Split = nil
 	t.Status.NextTrigger = "plan_revise"
+++ internal/factory/reconciler/scoper.go
@@ -106,3 +106,4 @@ func (r *Reconciler) scoped(ctx context.Context, cfg *config.Config, t *v1alpha1
 		}
-		return r.enterPlanGate(ctx, cfg, t, sc, split, seq)
+		r.countScoper(ctx, t, "ready")
+		return r.enterPlanGate(ctx, cfg, t, sc, split, seq, "ready")
 	case sc.State == envelope.ScopeReady && split != nil:
@@ -111,2 +112,5 @@ func (r *Reconciler) scoped(ctx context.Context, cfg *config.Config, t *v1alpha1
 		return r.scopeEnd(ctx, cfg, t, sc, "ready", seq)
+	case t.Spec.Issue == 0 && planOwed(t): // nobody to ask, and a plan to approve: it shows its assumptions
+		r.countScoper(ctx, t, "assumed")
+		return r.enterPlanGate(ctx, cfg, t, assumed(*sc), nil, seq, "assumed")
 	case t.Spec.Issue == 0: // a schedule has no author to ask
@@ -158,4 +162,3 @@ func (r *Reconciler) scoperFailed(ctx context.Context, cfg *config.Config, t *v1
 	r.log().Warn("the scoper failed; the task escalates instead of running unscoped", "task.id", t.Name, "reason", reason)
-	class := t.Spec.PredictedClass
-	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, "failed") })
+	r.countScoper(ctx, t, "failed")
 	return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonScoperFailed)
@@ -197,2 +200,8 @@ func (r *Reconciler) unstatedSplit(ctx context.Context, t *v1alpha1.Task) {
 
+// countScoper counts one ended scoper run by its outcome.
+func (r *Reconciler) countScoper(ctx context.Context, t *v1alpha1.Task, outcome string) {
+	class := t.Spec.PredictedClass
+	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, outcome) })
+}
+
 // scopeEnd records the scoper's outcome, resolves the profile on sc (nil: no scope) and queues the
@@ -221,4 +230,3 @@ func (r *Reconciler) scopeEndAs(ctx context.Context, cfg *config.Config, t *v1al
 	}
-	class := t.Spec.PredictedClass
-	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, outcome) })
+	r.countScoper(ctx, t, outcome)
 	t.Status.NextTrigger = "initial" // the scoper's run was no attempt at the work
@@ -233,4 +241,4 @@ func (r *Reconciler) bounce(ctx context.Context, cfg *config.Config, t *v1alpha1
 	r.noteStage(t, "plan", planEffect(nil, nil, true, true))
-	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
-	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, "question") })
+	n, name := t.Spec.Issue, t.Name
+	r.countScoper(ctx, t, "question")
 	record(ctx, func(ctx context.Context) {
@@ -281,2 +289,18 @@ func (r *Reconciler) taskScope(ctx context.Context, t *v1alpha1.Task) (*Scoped,
 
+// unbounce is a bounced task run on without its author's answer (SC8 (b)): on the scoper's first assumption,
+// with no second scoper run. One that still owes a plan is planned again.
+func (r *Reconciler) unbounce(ctx context.Context, t *v1alpha1.Task) {
+	if t.Status.Reason != ReasonNeedsAuthor {
+		return
+	}
+	r.leaveBounce(ctx, t, "retry")
+	switch {
+	case t.Status.Scope == nil: // bounced at intake, before any scoper
+	case planOwed(t):
+		t.Status.Scope = nil
+	default:
+		t.Status.Scope.State = "assumed"
+	}
+}
+
 // leaveBounce is a needs_author task leaving Escalated (SC8, SC12): the label goes, and exit, when
+++ internal/factory/reconciler/stepup.go
@@ -162,2 +162,5 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, by string, handledID int64) error {
+	if planOwed(t) { // no scope ever settled its workflow: the one it was given steps
+		resolveUnscoped(t)
+	}
 	p := t.Status.Profile
@@ -218,8 +221,3 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 	r.leaveSplit(ctx, t, SplitDeclined)
-	if t.Status.Reason == ReasonNeedsAuthor {
-		r.leaveBounce(ctx, t, "retry")
-		if t.Status.Scope != nil {
-			t.Status.Scope.State = "assumed"
-		}
-	}
+	r.unbounce(ctx, t)
 	t.Status.Retries++
+++ internal/factory/reconciler/watch.go
@@ -597,6 +597,3 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 			r.leaveSplit(ctx, t, SplitDeclined)
-			if t.Status.Reason == ReasonNeedsAuthor && t.Status.Scope != nil {
-				r.leaveBounce(ctx, t, "retry")
-				t.Status.Scope.State = "assumed"
-			}
+			r.unbounce(ctx, t)
 			after := t.Status.Reason
@@ -633,10 +630,8 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	}
+	if shown, err := r.showAssumedPlan(ctx, cfg, t, c); shown || err != nil {
+		return err
+	}
 	markHandled(t, c.ID)
 	r.leaveSplit(ctx, t, SplitDeclined) // SL4 (b): the task runs whole on its scope
-	if t.Status.Reason == ReasonNeedsAuthor {
-		r.leaveBounce(ctx, t, "retry")
-		if t.Status.Scope != nil {
-			t.Status.Scope.State = "assumed" // SC8 (b): no second scoper run
-		}
-	}
+	r.unbounce(ctx, t)
 	after := t.Status.Reason
+++ internal/summary/summary.go
@@ -247,4 +247,4 @@ type Action struct {
 
-// ProposedPlan is a ready scope as the room shows it in plan review: the bounded task, the files it
-// expects to touch, its steps and its acceptance checks.
+// ProposedPlan is the scope as the room shows it in plan review: the bounded task, the files it
+// expects to touch, its steps, its acceptance checks and what it assumes.
 type ProposedPlan struct {
@@ -254,2 +254,4 @@ type ProposedPlan struct {
 	Acceptance []envelope.Acceptance `json:"acceptance,omitempty"`
+	// Assumptions are what the scoper took for granted, the answer to its own question among them.
+	Assumptions []string `json:"assumptions,omitempty"`
 }
@@ -667,5 +669,6 @@ func View(st State, room, url string, sub matrix.Subject, standing GitHubStandin
 	}
-	if st.Facts != nil && st.Facts.Phase == "AwaitingHuman" && st.Facts.Reason == "plan_review" && st.Scope != nil && st.Scope.State == envelope.ScopeReady {
+	if st.Facts != nil && st.Facts.Phase == "AwaitingHuman" && st.Facts.Reason == "plan_review" && st.Scope != nil {
 		s.Status.ProposedPlan = &ProposedPlan{Task: st.Scope.Task, Touches: slices.Clone(st.Scope.Touches),
-			Steps: slices.Clone(st.Scope.Plan), Acceptance: slices.Clone(st.Scope.Acceptance)}
+			Steps: slices.Clone(st.Scope.Plan), Acceptance: slices.Clone(st.Scope.Acceptance),
+			Assumptions: slices.Clone(st.Scope.Assumptions)}
 	}
+++ web/src/needs.ts
@@ -191,2 +191,3 @@ export function planFold(p: ProposedPlan): HTMLDetailsElement {
   };
+  list("It assumes", p.assumptions);
   list("Steps", p.steps, true);
+++ web/src/summary.ts
@@ -91,4 +91,4 @@ export interface CoordinationFlow { planVersion: number; planHash: string; nodes
 // ProposedPlan is summary/v1's status.proposedPlan: the bounded task, the files it expects to touch,
-// its steps and its acceptance checks.
-export interface ProposedPlan { task: string; touches?: string[]; steps?: string[]; acceptance?: { check: string; proves: string }[] }
+// its steps, its acceptance checks and what it assumes.
+export interface ProposedPlan { task: string; touches?: string[]; steps?: string[]; acceptance?: { check: string; proves: string }[]; assumptions?: string[] }
 
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -124,0 +125,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **Retrying a plan-first task plans again.** After a question, `/factory retry` shows the plan with its assumptions for
+  approval, where it started the implementer. After a second revision it runs the scoper once more, where it coded the
+  rejected plan. `planGate: auto` approves a plan the scoper is sure of, never one that rests on an unanswered question.
+++ website/content/docs/reference/api.md
@@ -608 +608 @@ keeps only the notes after `seq` N; pass back the number of the previous answer'
-…k waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's ready plan, `{task, touches?, steps?, acceptance?: [{check, proves}]}`, agent-written text the room shows beside its Needs-you card. `proj…
+…k waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `proj…
+++ website/content/docs/reference/narration.md
@@ -194 +194 @@ An approval counts only once the head has stopped moving. GitHub must have recor
-…s `/factory plan approve`, `/factory plan revise <comment>` (once per task; a second revise escalates as `plan_revision_limit`), or `/factory plan split` (or calls `POST /v1/tasks/{task}/plans`). …
+…s `/factory plan approve`, `/factory plan revise <comment>` (once per plan; a second revise escalates as `plan_revision_limit`, and `/factory retry` then plans once more with that note), or `/factory plan split` (or calls `POST /v1/tasks/{task}/plans`). …
+++ website/content/docs/use/cheat-sheet.md
@@ -45 +45 @@ Start an issue body with these lines and label it `factory/ready` (maintainers o
-| `/factory plan revise <comment>` | The scoper re-plans once with that comment |
+| `/factory plan revise <comment>` | The scoper re-plans once with that comment. After a second one, a maintainer's `/factory retry` plans again |
+++ website/content/docs/use/workflow/plans-and-splits.md
@@ -54,0 +55,4 @@ No plan, no code. When the scoper runs out of budget, reaches its tool-call limi
+When the scoper has a question instead (`needs_author`), `/factory retry` shows the plan with its assumptions for approval. A
+second revision goes to a maintainer (`plan_revision_limit`): `/factory retry` then gives one more plan, with the last note,
+and one more revision.
+
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen && bash hack/docs.sh && (cd web && npm run build && npx tsc --noEmit && npx vitest run test/needs.test.ts)
go test ./internal/factory/reconciler ./internal/factory/narrate ./internal/summary ./internal/chat/slack ./internal/maku -count=1
```

Expected: vitest `71 passed`, five `ok` lines. `task crd:gen` changed the maximum of `plan.revisions` in the two copies of `maku.ogenki.io_tasks.yaml`.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "fix(factory): a retried plan-first task goes back to planning"
```

### Task 3: `/factory plan skip` (WG3)

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/chat/slack/plancard.go`, `internal/factory/api/acts.go`, `internal/factory/fmetrics/fmetrics.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/factory/reconciler/held.go`, `internal/factory/reconciler/plangate.go`, `internal/factory/reconciler/requires.go`, `internal/factory/reconciler/watch.go`, `internal/humanapi/chatloop.go`
- Test: `internal/chat/slack/plancard_test.go`, `internal/factory/api/acts_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/factory/reconciler/plangate_test.go`
- Docs: `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/metrics.md`, `website/content/docs/reference/narration.md`, `website/content/docs/reference/task-crd.md`, `website/content/docs/use/cheat-sheet.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `config/crd/maku.ogenki.io_tasks.yaml`, `internal/humanapi/ui/dist/assets/app.js`, `web/src/reasons.ts`

**Interfaces:**
- Consumes: `planOwed` (Task 1).
- Produces: the plan state `skipped` with `status.plan.skippedBy`; `func (r *Reconciler) planSkip(ctx, cfg, t, pr forge.PR) (bool, error)`; the held command `skip-plan`; `narrate.PlanSkipped(t, actor)`. Task 4 records a skipped plan's result.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/chat/slack/plancard_test.go
@@ -281,2 +281,16 @@ func TestPauseRefusals(t *testing.T) {
 
+// Splitting a plan that proposes no parts is answered on the Confirm only: the plan's card keeps its openers.
+func TestSplittingAPlanWithNoPartsLeavesItsCardOpen(t *testing.T) {
+	rig, _ := pauseRig(t, "plan_review", "plan", "split")
+	rig.webhook(pauseEvent("plan_review"))
+	card := rig.lastPost()
+	pressAct(t, rig, "U02DEF", card.ts, actionPlanSplit, pauseButtons(t, card)[1].Value, "1729.0601")
+	confirm := rig.lastPost()
+	rig.broker.actAnswer = "no_split"
+	pressConfirm(t, rig, "U02DEF", confirm, "1729.0602")
+	if edits := rig.slack.proposalEdits(); len(edits) != 1 || edits[0].ts != confirm.ts || edits[0].text != actNoSplitLine {
+		t.Fatalf("edits = %+v, want %q on the Confirm only", edits, actNoSplitLine)
+	}
+}
+
 // m5: a split decided twice points to the split's own GitHub commands, not /factory plan.
+++ internal/factory/api/acts_test.go
@@ -695,2 +695,6 @@ func TestPlanRouteApproveReviseSplit(t *testing.T) {
 	}
+	// A split the plan does not propose is refused, and the round stays open for the plan's other answers.
+	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/plans", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"split"}`)); got != api.ActNoSplit {
+		t.Fatalf("split with no split: got %q, want %q", got, api.ActNoSplit)
+	}
 	// Maintainer approves via /plans and writes the plan-decision annotation.
+++ internal/factory/narrate/narrate_test.go
@@ -884,2 +884,3 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"PlanRevisionLimit":        {PlanRevisionLimit(tk, "alice", []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
+		"PlanSkipped":              {PlanSkipped(tk, "smana"), ClassChanged},
 		"Revising":                 {Revising(tk, "smana"), ClassChanged},
+++ internal/factory/reconciler/plangate_test.go
@@ -336,3 +336,4 @@ func TestAPlanFirstTaskWithoutAPlanStops(t *testing.T) {
 				said := strings.Join(eventCommentBodies(g.f, 7), "\n")
-				if !strings.Contains(said, "no plan was produced: "+c.says) || !strings.Contains(said, "`/factory retry`") {
+				if !strings.Contains(said, "no plan was produced: "+c.says) || !strings.Contains(said, "`/factory retry`") ||
+					!strings.Contains(said, "`/factory plan skip`") {
 					t.Fatalf("the issue is not told why, or what next:\n%s", said)
@@ -557 +558,79 @@ func TestARetryAfterTwoRejectionsGivesOnePlanAndOneRevision(t *testing.T) {
 }
+
+// /factory plan skip starts the code of a stopped plan-first task without a plan. A maintainer's only, and
+// recorded with who asked; anyone else is refused, the issue's author included.
+func TestOnlyAMaintainerSkipsThePlan(t *testing.T) {
+	for name, s := range planStops {
+		t.Run(name, func(t *testing.T) {
+			g, _ := planGateRig(t, "alice")
+			g.reconcile(t, "3buqdlot", 3)
+			before := len(s.stop(t, g).Status.Runs)
+			appendComment(g, 7, forge.Comment{ID: 76, Author: "alice", Body: cmdPlanSkip, At: now.Add(3 * time.Minute)})
+			tk := g.reconcile(t, "3buqdlot", 1)
+			said := eventCommentBodies(g.f, 7)
+			if tk.Status.Phase != v1alpha1.PhaseEscalated || !strings.Contains(said[len(said)-1], "`/factory plan skip` was not acted on") {
+				t.Fatalf("the author skipped the plan: %s, last comment:\n%s", tk.Status.Phase, said[len(said)-1])
+			}
+			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(4 * time.Minute)})
+			tk = g.reconcile(t, "3buqdlot", 2)
+			if len(tk.Status.Runs) != before+1 || implementers(g) != 1 {
+				t.Fatalf("%s/%s after %+v: want the implementer started", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
+			}
+			if p := tk.Status.Plan; p == nil || p.State != PlanSkipped || p.SkippedBy != "github:smana" || !tk.Status.Profile.Resolved {
+				t.Fatalf("the skip is not recorded: %+v, profile %+v", p, tk.Status.Profile)
+			}
+			if said = eventCommentBodies(g.f, 7); !strings.Contains(strings.Join(said, "\n"), "started without an approved plan, as @Smana asked") {
+				t.Fatalf("the issue does not say so:\n%s", strings.Join(said, "\n"))
+			}
+		})
+	}
+}
+
+// A skipped plan never satisfies a policy that requires one.
+func TestASkippedPlanIsNotAPlan(t *testing.T) {
+	g, _ := infraNeedsPlan(t)
+	g.reconcile(t, "3buqdlot", 3)
+	endRun(t, g, 0, "BudgetExhausted", "budget-run")
+	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(time.Minute)})
+	tk := g.reconcile(t, "3buqdlot", 2)
+	if implementers(g) != 1 {
+		t.Fatalf("not started: %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+	cfg := g.r.Cfg.Current()
+	if got := missingRequiredStage(ArmInputs{Task: tk}, cfg, cfg.Repositories[0].Classes["infra"]); got != reasonRequiredStageMissing {
+		t.Fatalf("got %q, want %s", got, reasonRequiredStageMissing)
+	}
+}
+
+// A skip posted while the scoper still runs is held until the task stops without a plan.
+func TestAnEarlyPlanSkipIsHeld(t *testing.T) {
+	g, _ := planGateRig(t, "alice")
+	g.reconcile(t, "3buqdlot", 3)
+	g.r.Now = func() time.Time { return now.Add(time.Minute) } // past the last scan for early commands
+	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(30 * time.Second)})
+	tk := g.reconcile(t, "3buqdlot", 1)
+	if len(tk.Status.Held) != 1 || tk.Status.Held[0].Command != "skip-plan" {
+		t.Fatalf("held %+v", tk.Status.Held)
+	}
+	endRun(t, g, 0, "BudgetExhausted", "budget-run")
+	if tk = g.reconcile(t, "3buqdlot", 2); implementers(g) != 1 {
+		t.Fatalf("the held skip did not start the work: %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+}
+
+// /factory plan split on a plan that proposes no parts is answered, and the plan stays under review.
+func TestAPlanSplitWithNoSplitStaysInReview(t *testing.T) {
+	g, tk := planGateRig(t, "alice")
+	tk = g.reconcile(t, tk.Name, 3)
+	tk = endScoperReady(g, t, tk, rid(0), nil)
+	appendComment(g, 7, forge.Comment{ID: 101, Author: "alice", Body: cmdPlanSplit, At: now.Add(time.Minute)})
+	tk = g.reconcile(t, tk.Name, 1)
+	said := eventCommentBodies(g.f, 7)
+	if tk.Status.Reason != ReasonPlanReview || tk.Status.Plan.State != PlanProposed || !strings.Contains(said[len(said)-1], "no split was proposed") {
+		t.Fatalf("%s/%s, plan %+v, last comment:\n%s", tk.Status.Phase, tk.Status.Reason, tk.Status.Plan, said[len(said)-1])
+	}
+	appendComment(g, 7, forge.Comment{ID: 102, Author: "alice", Body: cmdPlanApprove, At: now.Add(2 * time.Minute)})
+	if g.reconcile(t, tk.Name, 2); implementers(g) != 1 {
+		t.Fatal("the plan could not be approved afterwards")
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'PlanSkip|SkipsThePlan|SkippedPlan|TestAPlanSplitWithNoSplit' -count=1
go test ./internal/chat/slack -run TestSplittingAPlanWithNoPartsLeavesItsCardOpen -count=1
```

Expected: `not started: Escalated/plan_missing`, `held []`, and `Escalated/split_proposed, plan &{State:escalated` for the split that nobody proposed.

- [ ] **Step 3: Add the command, and keep a plan with no split in review**

```diff
+++ api/factory/v1alpha1/task_types.go
@@ -937,5 +937,9 @@ type ScopeStatus struct {
 type PlanGateStatus struct {
-	// +kubebuilder:validation:Enum=proposed;approved;revised;split;escalated
+	// +kubebuilder:validation:Enum=proposed;approved;revised;split;escalated;skipped
 	// +optional
 	State string `json:"state,omitempty"`
+	// SkippedBy is the maintainer whose /factory plan skip started the work without a plan, github:<login>.
+	// +kubebuilder:validation:MaxLength=64
+	// +optional
+	SkippedBy string `json:"skippedBy,omitempty"`
 	// Revisions counts the answers that sent a plan back (/factory plan revise). It never goes down: a decision
@@ -1542,3 +1546,3 @@ type HeldCommand struct {
 	// The command, without its /factory prefix.
-	// +kubebuilder:validation:Enum=retry;retry-deeper;retry-openhands;split;fix;plan-approve;plan-revise;plan-split
+	// +kubebuilder:validation:Enum=retry;retry-deeper;retry-openhands;split;skip-plan;fix;plan-approve;plan-revise;plan-split
 	Command string `json:"command"`
+++ internal/chat/slack/plancard.go
@@ -370,3 +370,3 @@ func (a *App) closePause(ctx context.Context, channel string, p ActPayload, code
 	settled := (p.Action == actPlanRevise && code == "plan_revised") || (fixedLine(p.Action) && pauseSettled(code))
-	if !settled {
+	if !settled || (p.Action == actPlanSplit && code == "no_split") { // the plan proposes no parts, and still waits
 		return
+++ internal/factory/api/acts.go
@@ -410,2 +410,7 @@ func (s *Server) planTask(w http.ResponseWriter, r *http.Request) {
 		}
+		// Refused before it is written: a decision on record would lock the plan's other answers out.
+		if s := t.Status.Split; in.Decision == "split" && (s == nil || s.State != "proposed") {
+			reply(w, http.StatusOK, ActResult{Result: ActNoSplit})
+			return
+		}
 		var round int32
+++ internal/factory/fmetrics/fmetrics.go
@@ -54,3 +54,3 @@ func taskOutcomes() []string {
 func interventions() []string {
-	return []string{"stop", "retry", "request_changes", "steer", "takeover", "approve", "split", "needs_author", "human_commit", "escalated"}
+	return []string{"stop", "retry", "request_changes", "steer", "takeover", "approve", "split", "needs_author", "human_commit", "escalated", "plan_skip"}
 }
@@ -154,3 +154,3 @@ func stageEffects() []string {
 		"not_needed", "asked_answered", "asked_assumed",
-		"ready", "asked", "answer_changed_scope", "failed_open", "no_plan",
+		"ready", "asked", "answer_changed_scope", "failed_open", "no_plan", "skipped",
 		"proposed_accepted", "proposed_declined", "not_proposed",
+++ internal/factory/narrate/narrate.go
@@ -505,3 +505,3 @@ func PlanRevisionLimit(t *v1alpha1.Task, actor string, maintainers []string, roo
 		"**To plan again** with that note, a maintainer comments `/factory retry`: it gives one more plan, and one more revision. "+
-		"Without it, the task stops when its escalation expires.",
+		"**To start without a plan**, a maintainer comments `/factory plan skip`. Without either, the task stops when its escalation expires.",
 		t.Name, actor, room)
@@ -513,2 +513,9 @@ func PlanRevisionLimit(t *v1alpha1.Task, actor string, maintainers []string, roo
 
+// PlanSkipped says a maintainer started a plan-first task's work with no approved plan.
+func PlanSkipped(t *v1alpha1.Task, actor string) Event {
+	return Event{Key: fmt.Sprintf("plan-skipped-%d", t.Status.Retries), Class: ClassChanged, Body: fmt.Sprintf(
+		"Agent factory task `%s`: the work is started without an approved plan, as @%s asked. A merge policy that requires a plan "+
+			"will not merge its pull request by itself.", t.Name, actor)}
+}
+
 // Revising says a maintainer's review sent the task back for another run (Δ5), once per round.
@@ -1030,2 +1037,6 @@ func hints() map[string]string {
 
+// planMissingHint is Escalated's hint for a plan-first task with no plan.
+const planMissingHint = "**To plan again**, a maintainer comments `/factory retry` on this issue. **To start without a plan**, a maintainer " +
+	"comments `/factory plan skip`. Without either, it stops when its escalation expires."
+
 // planMissingCause is why a plan-first task's last planning run left no plan.
@@ -1125,2 +1136,5 @@ func EndedFor(t *v1alpha1.Task, phase, reason, payer string, maintainers ...stri
 		}
+		if phase == v1alpha1.PhaseEscalated && reason == "plan_missing" {
+			h = planMissingHint
+		}
 		b.WriteString("\n\n" + h)
+++ internal/factory/reasons/reasons.go
@@ -167,5 +167,5 @@ var table = map[string]Words{
 	"patch_too_large":               {Short: "exceeds the file or line limit", Long: "it changes more files or lines than its class allows", Next: ""},
-	"plan_missing":                  {Short: "no plan was produced", Long: "no plan was produced, so no code was written", Next: "a maintainer comments `/factory retry` to run the planning agent again"},
+	"plan_missing":                  {Short: "no plan was produced", Long: "no plan was produced, so no code was written", Next: "a maintainer comments `/factory retry` to plan again, or `/factory plan skip` to start without a plan"},
 	"plan_review":                   {Short: "waiting on plan approval", Long: "the scoper proposed a plan and waits for the author or a maintainer to approve, revise, or split it", Next: "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`"},
-	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer comments `/factory retry` for one more plan with the last note, or edits the issue"},
+	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer comments `/factory retry` for one more plan with the last note, or `/factory plan skip` to start without a plan"},
 	"pod_lost":                      {Short: "the sandbox was lost", Long: "the sandbox was lost (spot reclaim or eviction)", Next: ""},
+++ internal/factory/reconciler/held.go
@@ -49,2 +49,3 @@ var heldVerbs = []struct{ name, verb string }{
 	{"split", cmdSplit},
+	{"skip-plan", cmdPlanSkip}, // not plan-skip: it answers an escalation, never a plan
 	{"fix", cmdFix},
@@ -98,2 +99,4 @@ func (r *Reconciler) heldTarget(t *v1alpha1.Task, name string) bool {
 			t.Status.Split != nil && t.Status.Split.State == SplitProposed
+	case "skip-plan":
+		return t.Status.Phase == v1alpha1.PhaseEscalated && planOwed(t)
 	case "fix":
@@ -111,2 +114,4 @@ func heldWhen(name string) string {
 		return "proposes a split"
+	case "skip-plan":
+		return "stops without an approved plan"
 	case "fix":
@@ -131,2 +136,6 @@ func notApplicable(t *v1alpha1.Task, name string) string {
 		}
+	case "skip-plan":
+		if !planOwed(t) {
+			return "this task does not wait for a plan"
+		}
 	case "plan":
+++ internal/factory/reconciler/plangate.go
@@ -30,2 +30,3 @@ const (
 	PlanEscalated = "escalated"
+	PlanSkipped   = "skipped"
 
@@ -34,2 +35,3 @@ const (
 	cmdPlanSplit   = "/factory plan split"
+	cmdPlanSkip    = "/factory plan skip"
 
@@ -52,3 +54,3 @@ func planGateApplies(t *v1alpha1.Task) bool {
 	}
-	return t.Status.Plan == nil || t.Status.Plan.State != PlanApproved
+	return t.Status.Plan == nil || (t.Status.Plan.State != PlanApproved && t.Status.Plan.State != PlanSkipped)
 }
@@ -114,2 +116,41 @@ func (r *Reconciler) showAssumedPlan(ctx context.Context, cfg *config.Config, t
 
+// planSkip answers a maintainer's /factory plan skip on a stopped plan-first task: the work starts with no
+// approved plan, recorded with who asked. A question's scope goes with it, as its assumption; nothing else does.
+func (r *Reconciler) planSkip(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
+	if !planOwed(t) {
+		return false, nil
+	}
+	c, ok, err := r.command(ctx, cfg, t, pr, cmdPlanSkip)
+	if err != nil || !ok {
+		return false, err
+	}
+	if RetryHeld(cfg, t) { // as a retry's: Queued would only escalate it again
+		markHandled(t, c.ID)
+		narrateLater(t, narrate.TaskCapHolds(t, c.ID))
+		return true, nil
+	}
+	if err := r.resolveRetried(ctx, cfg, t); err != nil {
+		return true, err
+	}
+	resolveUnscoped(t)
+	markHandled(t, c.ID)
+	by := v1alpha1.Person(c.Author)
+	if t.Status.Plan == nil {
+		t.Status.Plan = &v1alpha1.PlanGateStatus{}
+	}
+	t.Status.Plan.State, t.Status.Plan.SkippedBy, t.Status.Plan.RevisionNote = PlanSkipped, by, ""
+	r.unbounce(ctx, t)
+	if t.Status.Scope == nil {
+		t.Status.Scope = &v1alpha1.ScopeStatus{State: "missing"} // no scoper is due
+	}
+	r.noteStage(t, "plan", "skipped")
+	t.Status.Retries++
+	t.Status.RetriedBy = by
+	t.Status.NextTrigger = "initial"
+	r.intervention(ctx, cfg, t, "plan_skip")
+	r.to(t, retryPhase(t), "")
+	narrateLater(t, narrate.PlanSkipped(t, c.Author))
+	return true, nil
+}
+
 // enterPlanGate puts the scoper's plan to review. state is status.scope's: ready, or assumed for the plan of a
@@ -245,4 +286,3 @@ func (r *Reconciler) applyPlanSplit(ctx context.Context, cfg *config.Config, t *
 		markHandled(t, ans.id)
-		r.leavePlanGate(ctx, t, PlanEscalated)
-		r.to(t, v1alpha1.PhaseEscalated, ReasonSplitProposed)
+		narrateLater(t, narrate.CommandNotApplicable(t, ans.id, cmdPlanSplit, "no split was proposed. The plan still waits for an answer"))
 		return nil
+++ internal/factory/reconciler/requires.go
@@ -537,3 +537,3 @@ func missingRequiredStage(in ArmInputs, cfg *config.Config, cl config.Class) str
 		case "plan":
-			if in.Task.Status.Scope == nil && in.Task.Spec.Scope == nil {
+			if p := in.Task.Status.Plan; (p != nil && p.State == PlanSkipped) || (in.Task.Status.Scope == nil && in.Task.Spec.Scope == nil) {
 				return reasonRequiredStageMissing
+++ internal/factory/reconciler/watch.go
@@ -608,2 +608,5 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	}
+	if skipped, err := r.planSkip(ctx, cfg, t, pr); skipped || err != nil {
+		return err
+	}
 	c, deeper, ok, err := r.retryCommand(ctx, cfg, t, pr)
+++ internal/humanapi/chatloop.go
@@ -71,3 +71,3 @@ const (
 var (
-	chatPlanResults = []string{"plan_approved", "plan_revised", "plan_split", chatNoPlan, slackNotAllowed,
+	chatPlanResults = []string{"plan_approved", "plan_revised", "plan_split", chatNoPlan, chatNoSplit, slackNotAllowed,
 		slackNotLinked, chatUnknownTask, slackAlreadyDecided}
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/concepts/factory.md
@@ -57 +57 @@ No command or review is dropped without an answer:
-…/factory retry`, `retry deeper`, `retry harness=openhands`, `split`, `fix`) posted on the task's issue before the task is in the phase it ap…
+…/factory retry`, `retry deeper`, `retry harness=openhands`, `split`, `plan skip`, `fix`) posted on the task's issue before the task is in the phase it ap…
+++ website/content/docs/operate/upgrading.md
@@ -127 +127 @@ status field only, but an older CRD drops what the factory writes there.
-  rejected plan. `planGate: auto` approves a plan the scoper is sure of, never one that rests on an unanswered question.
+  rejected plan. A maintainer's new `/factory plan skip` starts the code without a plan. `planGate: auto` approves a plan the scoper is sure of, never one that rests on an unanswered question.
+++ website/content/docs/reference/api.md
@@ -1977 +1977,2 @@ with `onBehalfOf`. Body (`application/json`, at most 4 KiB, unknown fields refus
-  plan_split, no_plan, not_linked, not_allowed, unknown_task, already_decided}`.
+  plan_split, no_plan, no_split, not_linked, not_allowed, unknown_task, already_decided}`; `no_split` refuses a
+  `split` of a plan that proposes none, and leaves the plan open.
+++ website/content/docs/reference/metrics.md
@@ -158 +158 @@ Exported by `maku-slack` on its ops port (`:9090`). Labels are closed sets only;
-…`, `retry`, `request_changes`, `steer`, `takeover`, `approve`, `split`; or the factory needing one: `needs_author` (the scoper bounced to th…
+…`, `retry`, `request_changes`, `steer`, `takeover`, `approve`, `split`, `plan_skip`; or the factory needing one: `needs_author` (the scoper bounced to th…
+++ website/content/docs/reference/narration.md
@@ -210 +210 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
-| `plan_missing` | A `plan-first` task's scoper produced no plan: it ran out of budget, reached its tool-call limit, or finished without handing one off. The comment says which. No code was written. `/factory retry` runs the scoper again |
+| `plan_missing` | A `plan-first` task's scoper produced no plan: it ran out of budget, reached its tool-call limit, or finished without handing one off. The comment says which. No code was written. `/factory retry` runs the scoper again; `/factory plan skip` starts the implementer without a plan |
+++ website/content/docs/reference/task-crd.md
@@ -73 +73 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
-| `status.plan` | A plan-first task's plan gate: `state`, `revisions`, `parked`, `revisionNote` |
+| `status.plan` | A plan-first task's plan gate: `state` (`skipped` after `/factory plan skip`, by `skippedBy`), `revisions`, `parked`, `revisionNote` |
@@ -85 +85 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
-…nt), `command` (`retry`, `retry-deeper`, `retry-openhands`, `split`, `fix`, `plan-approve`, `plan-revise`, `plan-split`), `author`, `at`. Ea…
+…nt), `command` (`retry`, `retry-deeper`, `retry-openhands`, `split`, `skip-plan`, `fix`, `plan-approve`, `plan-revise`, `plan-split`), `author`, `at`. Ea…
+++ website/content/docs/use/cheat-sheet.md
@@ -46 +46,2 @@ Start an issue body with these lines and label it `factory/ready` (maintainers o
-| `/factory plan split` | Splits the plan into parts |
+| `/factory plan split` | Splits the plan into parts, when it proposes some |
+| `/factory plan skip` | Starts a stopped plan-first task without a plan. A maintainer only |
+++ website/content/docs/use/workflow/plans-and-splits.md
@@ -53 +53,2 @@ No plan, no code. When the scoper runs out of budget, reaches its tool-call limi
-(`plan_missing`) and says why. A maintainer's `/factory retry` plans again.
+(`plan_missing`) and says why. A maintainer's `/factory retry` plans again; their `/factory plan skip` starts the
+implementer without a plan. A skipped plan is recorded with who asked, and never counts as the plan a merge policy requires.
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen && bash hack/docs.sh && (cd web && npm run build)
go test ./internal/factory/reconciler ./internal/factory/narrate ./internal/factory/api ./internal/factory/fmetrics ./internal/chat/slack ./internal/humanapi ./internal/app -count=1
```

Expected: seven `ok` lines.

- [ ] **Step 6: Commit, then open pull request 1**

```bash
git add -A && git commit -m "feat(factory): /factory plan skip starts a stopped plan-first task"
task check
```

---

# Pull request 2: stage records

Start it from `main` once pull request 1 and the merge gate safety change of the decision's order are in. Both touch how `decideAmong` reaches `missingRequiredStage`; this one stays inside that function and its helpers.

### Task 4: Each stage records its result (WG4)

**Files:**
- Create: `internal/factory/reconciler/stageresult.go`
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/envelope/policy.go`, `internal/factory/reconciler/coordination_child.go`, `internal/factory/reconciler/effects.go`, `internal/factory/reconciler/facts.go`, `internal/factory/reconciler/implement.go`, `internal/factory/reconciler/plangate.go`, `internal/factory/reconciler/scoper.go`, `internal/factory/reconciler/split.go`, `internal/factory/reconciler/team.go`, `internal/factory/reconciler/tester.go`, `internal/factory/stages/report.go`, `internal/roomview/workflowcard.go`, `web/src/profile.ts`, `web/src/summary.ts`
- Test: `internal/envelope/policy_test.go`, `internal/factory/reconciler/stageresult_test.go`, `internal/factory/stages/report_test.go`, `internal/roomview/progress_test.go`, `internal/roomview/testdata/progress.json`, `internal/roomview/workflowcard_test.go`, `web/test/profile.test.ts`
- Docs: `website/content/docs/reference/task-crd.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `config/crd/maku.ogenki.io_tasks.yaml`, `internal/humanapi/ui/dist/assets/app.js`

**Interfaces:**
- Consumes: the plan states of Tasks 1 to 3.
- Produces: `StageRecord.Result`, `.Run`, `.Commit`; `ResultPassed`, `ResultFailed`, `ResultSkipped`; `func (r *Reconciler) noteResult(t, stage, result, run, commit string)`; `func stageRecord(t, stage string) v1alpha1.StageRecord`; `envelope.ProfileFact.StageResults map[string]string`. Tasks 5 and 11 read them.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/envelope/policy_test.go
@@ -89,2 +89,5 @@ func TestProfileFactValidate(t *testing.T) {
 		{"the explanation is bounded", func(p *ProfileFact) { p.Why = strings.Repeat("é", 201) }, false},
+		{"a stage's result", func(p *ProfileFact) { p.StageResults = map[string]string{"plan": "passed", "judge": "skipped"} }, true},
+		{"a result is an enum", func(p *ProfileFact) { p.StageResults = map[string]string{"plan": "ready"} }, false},
+		{"a result's stage is an enum", func(p *ProfileFact) { p.StageResults = map[string]string{"implement": "passed"} }, false},
 	} {
+++ internal/factory/stages/report_test.go
@@ -48,5 +48,8 @@ func TestTheReportFoldsStagesByClass(t *testing.T) {
 		ended("docs", "accepted", stage("implement", 400_000, ""), stage("review", 90_000, "approve_agreed")),
-		ended("docs", "failed", stage("implement", 2_550_000, "")),
+		ended("docs", "failed", stage("implement", 2_550_000, ""), v1alpha1.StageRecord{Stage: "plan", Result: "passed"}), // a part's
 	}
 	rep := Fold("owner/repo", tasks, 500)
+	if got := rep.Classes[0].Stage("plan"); got.Tasks != 0 {
+		t.Fatalf("a plan no run of the task made: %+v", got)
+	}
 	if rep.Repository != "owner/repo" || rep.Tasks != 2 || rep.Merged != 1 || len(rep.Classes) != 1 {
+++ internal/roomview/progress_test.go
@@ -20,3 +20,5 @@ type progressCase struct {
 	Runs []envelope.RunFact `json:"runs"`
-	Want string             `json:"want"`
+	// Results is how a stage last ended, by stage.
+	Results map[string]string `json:"results"`
+	Want    string            `json:"want"`
 }
@@ -35,3 +37,3 @@ func TestProgressMarksStagesThatRan(t *testing.T) {
 			done, rest := Progress(c.Path, c.Runs)
-			got := PathLine(WorkflowCard{Done: done, Path: rest}, func(s string) string { return s })
+			got := PathLine(WorkflowCard{Done: done, Path: rest, Results: c.Results}, func(s string) string { return s })
 			if got != c.Want {
+++ internal/roomview/testdata/progress.json
@@ -38,2 +38,11 @@
    "want": "implementer ✓ · reviewer ✓ · CI → merge gate"},
+  {"name": "a scoper that finished with no plan",
+   "path": ["scoper", "implementer", "reviewer", "CI", "merge gate"], "results": {"plan": "failed"},
+   "runs": [{"persona": "scoper", "role": "scoper", "outcome": "succeeded"}],
+   "want": "scoper (failed) · implementer → reviewer → CI → merge gate"},
+  {"name": "a passed plan, and nothing to test",
+   "path": ["scoper", "tester", "implementer", "CI", "merge gate"], "results": {"plan": "passed", "tests": "skipped"},
+   "runs": [{"persona": "scoper", "role": "scoper", "outcome": "succeeded"},
+            {"persona": "tester", "role": "tester", "outcome": "succeeded"}],
+   "want": "scoper ✓ · tester (skipped) · implementer → CI → merge gate"},
   {"name": "a run with only a role",
+++ internal/roomview/workflowcard_test.go
@@ -119,6 +119,7 @@ func TestTheCardNamesTheRequiringClass(t *testing.T) {
 			RequiredBy:      "infrastructure",
-			RequiredStages:  []string{"plan"},
+			RequiredStages:  []string{"plan", "judge"},
+			StageResults:    map[string]string{"plan": "passed"},
 		},
 	}, "Update ingress")
-	if !strings.Contains(card.Reason, "; the class infrastructure requires a plan") {
+	if !strings.Contains(card.Reason, "; the class infrastructure requires a plan (passed) and a judge") {
 		t.Fatalf("Reason = %q", card.Reason)
+++ web/test/profile.test.ts
@@ -56,5 +56,5 @@ test("Will run marks the stages that ran, as roomview.PathLine does", async () =
   const { default: cases } = await import("../../internal/roomview/testdata/progress.json");
-  for (const c of cases as { name: string; path: string[]; runs: { persona?: string; role?: string; outcome?: string; verdict?: string }[]; want: string }[]) {
+  for (const c of cases as { name: string; path: string[]; runs: { persona?: string; role?: string; outcome?: string; verdict?: string }[]; results?: Record<string, string>; want: string }[]) {
     const runs = c.runs.map((r) => ({ persona: r.persona ?? "", role: r.role ?? "", outcome: r.outcome, verdict: r.verdict }));
-    expect(pathWords(progress(c.path, runs)), c.name).toBe(c.want);
+    expect(pathWords(progress(c.path, runs), c.results), c.name).toBe(c.want);
   }
```

Create `internal/factory/reconciler/stageresult_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// wantResult fails unless stage's record says result, by run, about commit.
func wantResult(t *testing.T, tk *v1alpha1.Task, stage, result, run, commit string) {
	t.Helper()
	if got := stageRecord(tk, stage); got.Result != result || got.Run != run || got.Commit != commit {
		t.Fatalf("%s: recorded %q by %q on %q, want %q by %q on %q", stage, got.Result, got.Run, got.Commit, result, run, commit)
	}
}

func TestAPlansResult(t *testing.T) {
	scoper := func(sc *envelope.Scope, reason string) func(*testing.T) *v1alpha1.Task {
		return func(t *testing.T) *v1alpha1.Task {
			g := scoperRig(t)
			if sc != nil {
				scopeHandoff(g, 0, *sc)
			}
			if reason != "" {
				return endScoper(t, g, "BudgetExhausted", reason)
			}
			return endScoper(t, g, "Succeeded", "agent_finished")
		}
	}
	planFirst := func(after func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task) func(*testing.T) *v1alpha1.Task {
		return func(t *testing.T) *v1alpha1.Task {
			g, tk := planGateRig(t, "alice")
			return after(t, g, g.reconcile(t, tk.Name, 3))
		}
	}
	say := func(g *rig, author, body string) {
		appendComment(g, 7, forge.Comment{ID: 90, Author: author, Body: body, At: now.Add(time.Minute)})
	}
	ready, question := readyScope(), questionScope()
	for name, tc := range map[string]struct {
		task        func(*testing.T) *v1alpha1.Task
		result, run string
	}{
		"no plan gate, a ready scope": {scoper(&ready, ""), ResultPassed, rid(0)},
		"no plan gate, no scope":      {scoper(nil, ""), ResultFailed, rid(0)},
		"no plan gate, out of budget": {scoper(nil, "budget-run"), ResultFailed, rid(0)},
		"a question":                  {scoper(&question, ""), ResultFailed, rid(0)},
		"a plan under review": {planFirst(func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			return endScoperReady(g, t, tk, rid(0), nil)
		}), "", ""},
		"a person approved it": {planFirst(func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			endScoperReady(g, t, tk, rid(0), nil)
			say(g, "alice", cmdPlanApprove)
			return g.reconcile(t, tk.Name, 1)
		}), ResultPassed, ""},
		"planGate auto approved it": {planFirst(func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			g.r.Cfg.Current().Repositories[0].Workflow.PlanGate = "auto"
			return endScoperReady(g, t, tk, rid(0), nil)
		}), ResultPassed, rid(0)},
		"no plan on a plan-first task": {planFirst(func(t *testing.T, g *rig, _ *v1alpha1.Task) *v1alpha1.Task {
			return endRun(t, g, 0, "BudgetExhausted", "budget-run")
		}), ResultFailed, rid(0)},
		"a maintainer skipped it": {planFirst(func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			endRun(t, g, 0, "BudgetExhausted", "budget-run")
			say(g, "Smana", cmdPlanSkip)
			return g.reconcile(t, tk.Name, 1)
		}), ResultSkipped, ""},
	} {
		t.Run(name, func(t *testing.T) { wantResult(t, tc.task(t), "plan", tc.result, tc.run, "") })
	}
}

func TestATestContractsResult(t *testing.T) {
	files, ids := []string{"scripts/ci/tests/test_a.py"}, []string{"a::one"}
	for name, tc := range map[string]struct {
		setup          func(*rig)
		result, commit string
	}{
		"accepted":        {func(g *rig) { g.pushed(agentsApp); g.contractIs(contractSHA, rid(0), files, ids) }, ResultPassed, contractSHA},
		"invalid":         {func(g *rig) { g.pushed(agentsApp); g.contractIs(contractSHA, rid(9), files, ids) }, ResultFailed, ""},
		"nothing to test": {func(g *rig) { g.harnessNote(rid(0), "Harness (tester): not_testable: prose only") }, ResultSkipped, ""},
		"not red":         {func(g *rig) { g.harnessNote(rid(0), "Harness (tester): contract_not_red: all pass") }, ResultFailed, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := testerRig(t, nil)
			tc.setup(g)
			wantResult(t, g.endTester(t, "Succeeded", "agent_finished"), "tests", tc.result, rid(0), tc.commit)
		})
	}
}

// The judge's result is its last word in the run that moved the head, about the commit that run reported.
func TestAJudgesResult(t *testing.T) {
	for name, tc := range map[string]struct {
		words          []string
		result, commit string
	}{
		"met":        {[]string{"not_yet", "met"}, ResultPassed, head1},
		"not yet":    {[]string{"not_yet"}, ResultFailed, head1},
		"impossible": {[]string{"impossible"}, ResultFailed, head1},
		"no verdict": {nil, ResultSkipped, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, issueTask("3buqdlot", 7, "x"))
			g.r.Triage = staticWith("pair")
			g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Judge: config.DefaultJudge}}
			g.reconcile(t, "3buqdlot", 3)
			g.f.SetBranch("agent/3buqdlot", 12)
			g.f.SetPR(pr12At(head1))
			g.log.handoff(rid(0), head1)
			for _, w := range tc.words {
				g.log.evs = append(g.log.evs, judgeEvent(int64(len(g.log.evs)+1), rid(0), w, "because"))
			}
			g.finish(rid(0), "Succeeded", "agent_finished")
			wantResult(t, g.reconcile(t, "3buqdlot", 2), "judge", tc.result, rid(0), tc.commit)

			// A later run that says nothing leaves the record on the commit it was about.
			g.log.verdict(rid(1), "changes", head1, "Add a test.")
			g.finish(rid(1), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 2)
			g.f.SetPR(pr12At(head2))
			g.log.handoff(rid(2), head2)
			g.finish(rid(2), "Succeeded", "agent_finished")
			wantResult(t, g.reconcile(t, "3buqdlot", 1), "judge", tc.result, rid(0), tc.commit)
		})
	}
}

func TestAReviewsResult(t *testing.T) {
	for name, tc := range map[string]struct{ verdict, commit, result string }{
		"approve":                 {"approve", head1, ResultPassed},
		"changes":                 {"changes", head1, ResultFailed},
		"no verdict":              {"", "", ResultFailed},
		"approve of another head": {"approve", head2, ResultFailed},
	} {
		t.Run(name, func(t *testing.T) {
			g := pairRig(t)
			if tc.verdict != "" {
				g.log.verdict(rid(1), tc.verdict, tc.commit, "Because.")
			}
			g.finish(rid(1), "Succeeded", "agent_finished")
			tk := g.reconcile(t, "3buqdlot", 1)
			wantResult(t, tk, "review", tc.result, rid(1), head1)
			if tk.Status.Profile == nil {
				tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "standard", Source: "repository", Cohort: "treatment"}
			}
			if f := factsOf(tk); f.Profile.StageResults["review"] != tc.result || f.Validate() != nil {
				t.Fatalf("the room's facts say %v (%v)", f.Profile.StageResults, f.Validate())
			}
		})
	}
}

// A part starts with its parent's approved scope: its plan has passed, and is no stage of the part's cost.
func TestAPartsPlanHasPassed(t *testing.T) {
	g := proposed(t)
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	g.f.SetComments(7, splitBy(81, "Smana"))
	g.reconcile(t, "3buqdlot", 3)
	var list v1alpha1.TaskList
	if err := g.c.List(t.Context(), &list); err != nil {
		t.Fatal(err)
	}
	parts := 0
	for i := range list.Items {
		if p := &list.Items[i]; p.Spec.Parent != nil {
			parts++
			tk := g.reconcile(t, p.Name, 1)
			wantResult(t, tk, "plan", ResultPassed, "", "")
			g.metrics.stages = nil
			g.r.countStages(t.Context(), g.r.Cfg.Current(), tk, "accepted")
			if len(g.metrics.stages) != 0 {
				t.Fatalf("a stage no run of the part ran is counted: %v", g.metrics.stages)
			}
		}
	}
	if parts == 0 {
		t.Fatal("no part was opened")
	}
}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'Result|TestAPartsPlanHasPassed' -count=1
go test ./internal/envelope ./internal/roomview ./internal/factory/stages -count=1
```

Expected: build errors, `undefined: stageRecord`, `undefined: ResultPassed`, `p.StageResults undefined` and `unknown field Results in struct literal of type WorkflowCard`.

- [ ] **Step 3: Record the result where each stage ends**

```diff
+++ api/factory/v1alpha1/task_types.go
@@ -908,2 +908,15 @@ type StageRecord struct {
 	Effect string `json:"effect,omitempty"`
+	// Result is how the stage last ended, on a plan, tests, judge or review stage. The merge gate reads it for
+	// the stages a MergePolicy requires, and reads nothing else.
+	// +kubebuilder:validation:Enum=passed;failed;skipped
+	// +optional
+	Result string `json:"result,omitempty"`
+	// Run is the run that produced the result; empty when a person answered.
+	// +kubebuilder:validation:MaxLength=253
+	// +optional
+	Run string `json:"run,omitempty"`
+	// Commit is the head the result speaks about; empty for a plan, which has none.
+	// +kubebuilder:validation:MaxLength=64
+	// +optional
+	Commit string `json:"commit,omitempty"`
 	// +optional
+++ internal/envelope/policy.go
@@ -96,2 +96,5 @@ type ProfileFact struct {
 	RequiredStages []string `json:"requiredStages,omitempty"`
+	// StageResults is how each stage a merge policy may require last ended, by stage: a word of
+	// StageResultWords. A stage that has not ended is absent.
+	StageResults map[string]string `json:"stageResults,omitempty"`
 }
@@ -119,3 +122,15 @@ var ProfileRefusalCodes = []string{"profile_unknown", "profile_not_offered", "no
 
+// ResultStages are the stages whose end is recorded, and StageResultWords how one ends: the Task CRD's
+// status.stages[].result enum.
+var (
+	ResultStages     = []string{"plan", "tests", "judge", "review"}
+	StageResultWords = []string{"passed", "failed", "skipped"}
+)
+
 func (p ProfileFact) validate() error {
+	for stage, result := range p.StageResults {
+		if !slices.Contains(ResultStages, stage) || !slices.Contains(StageResultWords, result) {
+			return errors.New("stageResults is " + strings.Join(ResultStages, ", ") + ", each " + strings.Join(StageResultWords, ", "))
+		}
+	}
 	switch {
+++ internal/factory/reconciler/coordination_child.go
@@ -83,2 +83,3 @@ func (r *Reconciler) receivedCoordinationChild(ctx context.Context, cfg *config.
 	t.Status.Classification = &v1alpha1.Classification{Tier: c.Tier, Classifier: "coordination", Fallback: "static"}
+	r.noteResult(t, "plan", ResultPassed, "", "") // the confirmed plan's
 	// The generation's own share of the lifetime allocation: its Task's cap (MR8).
+++ internal/factory/reconciler/effects.go
@@ -318,2 +318,5 @@ func (r *Reconciler) finalizeStages(ctx context.Context, _ *config.Config, t *v1
 
+// resultOnly: the record holds a result and no run of the task ran the stage, as an approved split's plan on a part.
+func resultOnly(st v1alpha1.StageRecord) bool { return st.Runs == 0 && st.Effect == "" }
+
 // countStages records each uncounted stage's cost and effect into fmetrics once at task end (WR5).
@@ -327,3 +330,3 @@ func (r *Reconciler) countStages(ctx context.Context, cfg *config.Config, t *v1a
 		st := &t.Status.Stages[i]
-		if st.Counted {
+		if st.Counted || resultOnly(*st) {
 			continue
+++ internal/factory/reconciler/facts.go
@@ -128,2 +128,10 @@ func factsOf(t *v1alpha1.Task) envelope.TaskFacts {
 		}
+		for _, st := range t.Status.Stages {
+			if st.Result != "" {
+				if pf.StageResults == nil {
+					pf.StageResults = map[string]string{}
+				}
+				pf.StageResults[st.Stage] = st.Result
+			}
+		}
 		if t.Spec.Budget.TaskMicroUSD > 0 {
+++ internal/factory/reconciler/implement.go
@@ -1137,3 +1137,5 @@ func (r *Reconciler) implementing(ctx context.Context, cfg *config.Config, t *v1
 		if t.Spec.Loop.JudgeModel != "" && r.Rooms != nil {
-			if v, jerr := r.lastJudgeVerdict(ctx, t); jerr == nil && v != "" {
+			if v, jerr := r.lastJudgeVerdict(ctx, t); jerr != nil {
+				r.log().Warn("the judge's verdict was not read, so no result is recorded", "task.id", t.Name, "err", jerr)
+			} else {
 				if eff := judgeEffect(v, false); eff != "" {
@@ -1141,2 +1143,3 @@ func (r *Reconciler) implementing(ctx context.Context, cfg *config.Config, t *v1
 				}
+				r.noteJudgeResult(ctx, t, v)
 			}
+++ internal/factory/reconciler/plangate.go
@@ -72,2 +72,3 @@ func (r *Reconciler) planMissing(ctx context.Context, cfg *config.Config, t *v1a
 	r.noteStage(t, "plan", "no_plan")
+	r.notePlanFailed(t)
 	if outcome != "" {
@@ -146,2 +147,3 @@ func (r *Reconciler) planSkip(ctx context.Context, cfg *config.Config, t *v1alph
 	r.noteStage(t, "plan", "skipped")
+	r.noteResult(t, "plan", ResultSkipped, "", "")
 	t.Status.Retries++
@@ -169,2 +171,3 @@ func (r *Reconciler) enterPlanGate(ctx context.Context, cfg *config.Config, t *v
 	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, sc != nil))
+	r.noteResult(t, "plan", "", "", "") // a person decides
 	var validSplit *envelope.Split
@@ -243,2 +246,3 @@ func (r *Reconciler) applyPlanApprove(ctx context.Context, _ *config.Config, t *
 	r.leavePlanGate(ctx, t, PlanApproved)
+	r.noteResult(t, "plan", ResultPassed, "", "")
 	t.Status.Plan.RevisionNote = ""
@@ -300,2 +304,3 @@ func (r *Reconciler) applyPlanSplit(ctx context.Context, cfg *config.Config, t *
 	r.leavePlanGate(ctx, t, PlanSplit)
+	r.noteResult(t, "plan", ResultPassed, "", "")
 	t.Status.Split.State = SplitApproved
+++ internal/factory/reconciler/scoper.go
@@ -163,2 +163,3 @@ func (r *Reconciler) scoperFailed(ctx context.Context, cfg *config.Config, t *v1
 	r.countScoper(ctx, t, "failed")
+	r.notePlanFailed(t)
 	return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonScoperFailed)
@@ -224,2 +225,7 @@ func (r *Reconciler) scopeEndAs(ctx context.Context, cfg *config.Config, t *v1al
 	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, sc != nil))
+	if state == "ready" {
+		r.noteResult(t, "plan", ResultPassed, current(t).ID, "")
+	} else {
+		r.notePlanFailed(t)
+	}
 	if state == "assumed" {
@@ -241,2 +247,3 @@ func (r *Reconciler) bounce(ctx context.Context, cfg *config.Config, t *v1alpha1
 	r.noteStage(t, "plan", planEffect(nil, nil, true, true))
+	r.notePlanFailed(t)
 	n, name := t.Spec.Issue, t.Name
+++ internal/factory/reconciler/split.go
@@ -102,2 +102,3 @@ func (r *Reconciler) proposeSplit(ctx context.Context, cfg *config.Config, t *v1
 	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, true))
+	r.noteResult(t, "plan", ResultPassed, current(t).ID, "")
 	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
@@ -497,2 +498,3 @@ func (r *Reconciler) receivedChild(ctx context.Context, cfg *config.Config, t *v
 	t.Status.Classification = &v1alpha1.Classification{Tier: t.Spec.Budget.Tier, Classifier: "split", Fallback: "static"}
+	r.noteResult(t, "plan", ResultPassed, "", "") // the approved split's
 	recordConfig(cfg, t)
+++ internal/factory/reconciler/team.go
@@ -432,2 +432,3 @@ func (r *Reconciler) reviewing(ctx context.Context, cfg *config.Config, t *v1alp
 			r.noteReviewStage(t, false)
+			r.noteResult(t, "review", ResultPassed, cur.ID, cur.HeadSHA)
 			r.recordReady(ctx, t, &pr)
@@ -465,2 +466,3 @@ func (r *Reconciler) reviewing(ctx context.Context, cfg *config.Config, t *v1alp
 	r.noteReviewStage(t, false)
+	r.noteResult(t, "review", ResultFailed, cur.ID, cur.HeadSHA)
 	if t.Status.ReviewRounds >= maxR {
@@ -519,2 +521,3 @@ func (r *Reconciler) noVerdict(ctx context.Context, cfg *config.Config, t *v1alp
 		r.noteReviewStage(t, false)
+		r.noteResult(t, "review", ResultFailed, cur.ID, cur.HeadSHA)
 	} else {
+++ internal/factory/reconciler/tester.go
@@ -129,2 +129,3 @@ func (r *Reconciler) testerEnded(ctx context.Context, cfg *config.Config, t *v1a
 		}
+		r.noteResult(t, "tests", ResultFailed, current(t).ID, "")
 		record(ctx, func(ctx context.Context) { r.Metrics.ContractEnd(ctx, t.Spec.PredictedClass, end) })
@@ -133,2 +134,3 @@ func (r *Reconciler) testerEnded(ctx context.Context, cfg *config.Config, t *v1a
 		t.Status.Contract = c
+		r.noteResult(t, "tests", ResultPassed, c.RunID, c.Commit)
 		end = "ready"
@@ -139,2 +141,7 @@ func (r *Reconciler) testerEnded(ctx context.Context, cfg *config.Config, t *v1a
 		}
+		if end == "not_testable" {
+			r.noteResult(t, "tests", ResultSkipped, current(t).ID, "")
+		} else {
+			r.noteResult(t, "tests", ResultFailed, current(t).ID, "")
+		}
 		narrateLater(t, narrate.NoContract(t, end))
+++ internal/factory/stages/report.go
@@ -184,2 +184,5 @@ func Fold(repository string, tasks []v1alpha1.Task, last int) Report {
 		for _, st := range t.Status.Stages {
+			if st.Runs == 0 && st.Effect == "" {
+				continue // a result no run of this task produced: an approved split's plan, on a part
+			}
 			stages := modelAt(modelOf(t, roleOfStage(st.Stage))).stages
@@ -197,2 +200,5 @@ func Fold(repository string, tasks []v1alpha1.Task, last int) Report {
 		for _, st := range t.Status.Stages {
+			if st.Runs == 0 && st.Effect == "" {
+				continue
+			}
 			sa, ok := ca.stages[st.Stage]
+++ internal/roomview/workflowcard.go
@@ -25,5 +25,8 @@ type WorkflowCard struct {
 	Done              []string // stages that already ran and succeeded, shown first with a ✓
-	CeilingUSD        float64
-	StepUpUSD         float64 // 0: no step-up line
-	StepUpTo          string  // the workflow a step-up runs, when known
+	// Results is how a stage last ended, by stage (envelope.ResultStages): a stage in Done that did not pass
+	// shows the word in place of the ✓.
+	Results    map[string]string
+	CeilingUSD float64
+	StepUpUSD  float64 // 0: no step-up line
+	StepUpTo   string  // the workflow a step-up runs, when known
 	// ConfirmedUSD is the cost a person confirmed (the task's cap), WorkflowCeilingUSD the
@@ -149,3 +152,3 @@ func CardOf(f *envelope.TaskFacts, title string) WorkflowCard {
 	if cls := clean(p.RequiredBy); cls != "" && len(p.RequiredStages) > 0 {
-		reason += "; the class " + cls + " requires " + requiredStageWords(p.RequiredStages)
+		reason += "; the class " + cls + " requires " + requiredStageWords(p.RequiredStages, p.StageResults)
 	}
@@ -168,2 +171,3 @@ func CardOf(f *envelope.TaskFacts, title string) WorkflowCard {
 		Done:        done,
+		Results:     p.StageResults,
 		CeilingUSD:  float64(ceiling) / 1e6,
@@ -225,4 +229,7 @@ func Progress(path []string, runs []envelope.RunFact) (done, rest []string) {
 
-// PathLine is the Will run row: the done stages each with a ✓, then what is still to run, each
-// step through text (the surface's escaping). Empty when there is neither.
+// resultStage is the stage a step of the path is recorded under.
+var resultStage = map[string]string{"scoper": "plan", "tester": "tests", "reviewer": "review"}
+
+// PathLine is the Will run row: the done stages each with a ✓, or its result when it did not pass, then
+// what is still to run, each step through text (the surface's escaping). Empty when there is neither.
 func PathLine(c WorkflowCard, text func(string) string) string {
@@ -230,3 +237,7 @@ func PathLine(c WorkflowCard, text func(string) string) string {
 	for _, st := range c.Done {
-		parts = append(parts, text(st)+" ✓")
+		mark := " ✓"
+		if res := c.Results[resultStage[st]]; res != "" && res != "passed" {
+			mark = " (" + text(res) + ")"
+		}
+		parts = append(parts, text(st)+mark)
 	}
@@ -242,15 +253,15 @@ func PathLine(c WorkflowCard, text func(string) string) string {
 
-func requiredStageWords(stages []string) string {
+// requiredStageWords lists the required stages, each with its result once it has one.
+func requiredStageWords(stages []string, results map[string]string) string {
+	words := map[string]string{"plan": "a plan", "tests": "tests", "judge": "a judge", "review": "a review"}
 	var parts []string
 	for _, st := range stages {
-		switch st {
-		case "plan":
-			parts = append(parts, "a plan")
-		case "tests":
-			parts = append(parts, "tests")
-		case "judge":
-			parts = append(parts, "a judge")
-		case "review":
-			parts = append(parts, "a review")
+		word, ok := words[st]
+		if !ok {
+			continue
+		}
+		if res := clean(results[st]); res != "" {
+			word += " (" + res + ")"
 		}
+		parts = append(parts, word)
 	}
+++ web/src/profile.ts
@@ -97,5 +97,11 @@ export function progress(path: string[], runs: RunLike[]): { done: string[]; res
 
-// pathWords is the Will run row, as roomview.PathLine words it: `scoper ✓ · implementer → reviewer`.
-export function pathWords(p: { done: string[]; rest: string[] }): string {
-  const parts = p.done.map((s) => `${s} \u2713`);
+const RESULT_STAGE: Record<string, string> = { scoper: "plan", tester: "tests", reviewer: "review" };
+
+// pathWords is the Will run row, as roomview.PathLine words it: `scoper ✓ · implementer → reviewer`, or
+// `scoper (failed)` for a stage that ran and did not pass.
+export function pathWords(p: { done: string[]; rest: string[] }, results: Record<string, string> = {}): string {
+  const parts = p.done.map((s) => {
+    const result = results[RESULT_STAGE[s] ?? ""];
+    return result && result !== "passed" ? `${s} (${result})` : `${s} \u2713`;
+  });
   if (p.rest.length > 0) parts.push(p.rest.join(" \u2192 "));
@@ -158,3 +164,3 @@ export function workflowCard(
 
-  const line = pathWords(progress(pathOf(profile, flow), flow?.nodes ?? []));
+  const line = pathWords(progress(pathOf(profile, flow), flow?.nodes ?? []), profile.stageResults);
   if (line) head.append(cardRow("Will run", line));
+++ web/src/summary.ts
@@ -118,3 +118,4 @@ export interface Summary {
       requested?: string; refused?: string; ceilingMicroUSD?: number; stepUpCeilingMicroUSD?: number; stepUpTo?: string;
-      confirmedMicroUSD?: number; workflowCeilingMicroUSD?: number; description?: string; path?: string[] };
+      confirmedMicroUSD?: number; workflowCeilingMicroUSD?: number; description?: string; path?: string[];
+      stageResults?: Record<string, string> }; // how a stage last ended, by stage: passed, failed or skipped
     // spend is the task's dollars, beside budget's tokens, and spendFinal is CD23: the factory's claim
```

Create `internal/factory/reconciler/stageresult.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// The results of status.stages[].result: a closed list. Empty is a stage that has not ended.
const (
	ResultPassed  = "passed"
	ResultFailed  = "failed"
	ResultSkipped = "skipped"
)

// noteResult records how stage ended: run produced it ("" for a person's answer, or an approved split's part) and
// commit is the head it speaks about ("" for a plan). A stage that runs again replaces its result.
func (r *Reconciler) noteResult(t *v1alpha1.Task, stage, result, run, commit string) {
	r.noteStage(t, stage, "")
	for i := range t.Status.Stages {
		if st := &t.Status.Stages[i]; st.Stage == stage {
			st.Result, st.Run, st.Commit = result, run, commit
		}
	}
}

// notePlanFailed records that t's last scoper run left no plan to work from. Without one, nothing is recorded.
func (r *Reconciler) notePlanFailed(t *v1alpha1.Task) {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if stageOfTaskRun(t, t.Status.Runs[i]) == "plan" {
			r.noteResult(t, "plan", ResultFailed, t.Status.Runs[i].ID, "")
			return
		}
	}
}

// noteJudgeResult records the completion judge's last word in the implementer run that just ended, about the
// commit that run reported. A run with no verdict leaves an earlier record on the commit it was about.
func (r *Reconciler) noteJudgeResult(ctx context.Context, t *v1alpha1.Task, verdict string) {
	result := ResultFailed
	switch verdict {
	case "met":
		result = ResultPassed
	case "":
		if stageRecord(t, "judge").Result == "" {
			r.noteResult(t, "judge", ResultSkipped, current(t).ID, "")
		}
		return
	}
	head, err := r.reportedHead(ctx, t)
	if err != nil { // recorded on no commit, a verdict never counts at the gate
		r.log().Warn("the judged commit was not read", "task.id", t.Name, "err", err)
	}
	r.noteResult(t, "judge", result, current(t).ID, head)
}

// stageRecord is t's record of stage, zero when it has none.
func stageRecord(t *v1alpha1.Task, stage string) v1alpha1.StageRecord {
	if i := slices.IndexFunc(t.Status.Stages, func(st v1alpha1.StageRecord) bool { return st.Stage == stage }); i >= 0 {
		return t.Status.Stages[i]
	}
	return v1alpha1.StageRecord{}
}
```

- [ ] **Step 4: Update the page**

```diff
+++ website/content/docs/reference/task-crd.md
@@ -63 +63 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
-| `status.stages[]` | Each workflow stage's `stage`, `runs`, `microUSD`, `seconds` (sum of finished runs' `finished - started` in whole seconds), `effect`, and `counted` |
+| `status.stages[]` | Each workflow stage's `stage`, `runs`, `microUSD`, `seconds` (sum of finished runs' `finished - started` in whole seconds), `effect`, and `counted`. A `plan`, `tests`, `judge` or `review` stage also has its `result` (`passed`, `failed`, `skipped`), the `run` that produced it (empty when a person answered) and the `commit` it speaks about (empty for a plan) |
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen && (cd web && npm run build && npx tsc --noEmit && npx vitest run test/profile.test.ts)
go test ./internal/factory/reconciler ./internal/factory/stages ./internal/envelope ./internal/roomview -count=1
```

Expected: vitest `7 passed`, four `ok` lines.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "feat(factory): each stage a policy can require records its result"
```

### Task 5: The gate reads the record (WG4, WG5)

**Files:**
- Modify: `internal/factory/reasons/reasons.go`, `internal/factory/reconciler/merge.go`, `internal/factory/reconciler/requires.go`
- Test: `internal/factory/reconciler/requires_test.go`, `internal/factory/reconciler/stageresult_test.go`
- Docs: `website/content/docs/concepts/factory.md`, `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`, `web/src/reasons.ts`

**Interfaces:**
- Consumes: `stageRecord`, `noteResult` and the result constants (Task 4).
- Produces: `func missingStages(t *v1alpha1.Task, requires []string, head string) []string`, one sentence per stage that did not pass. `missingRequiredStage` keeps its signature, so the merge gate safety plan's callers do not change.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/reconciler/requires_test.go
@@ -221,3 +221,2 @@ func TestLateDiffRequiresByPosition(t *testing.T) {
 		wantTemplate string
-		wantJudge    bool
 		wantNextRole string
@@ -245,9 +244,9 @@ func TestLateDiffRequiresByPosition(t *testing.T) {
 		{
-			name:         "late review and judge are still added in place",
+			name:         "late review is still added in place, a late judge is unmet",
 			requires:     []string{"review", "judge"},
 			workflow:     config.WorkflowQuick,
-			wantUnmet:    nil,
+			wantUnmet:    []string{"judge"},
 			wantTemplate: "pair",
-			wantJudge:    true,
 			wantNextRole: "reviewer",
+			wantNarrate:  "required_stage_missing",
 		},
@@ -292,5 +291,2 @@ func TestLateDiffRequiresByPosition(t *testing.T) {
 			}
-			if tc.wantJudge && (tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "") {
-				t.Errorf("expected JudgeModel set, got %+v", tk.Spec.Loop)
-			}
 			if g.runs.specs[rid(1)].Role != tc.wantNextRole {
+++ internal/factory/reconciler/stageresult_test.go
@@ -5,2 +5,5 @@ package reconciler
 import (
+	"maps"
+	"slices"
+	"strings"
 	"testing"
@@ -12,2 +15,3 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/narrate"
 )
@@ -186 +190,114 @@ func TestAPartsPlanHasPassed(t *testing.T) {
 }
+
+// infraGate is the gate's inputs for tk's open pull request on head1, which changes infrastructure/app.yaml: every
+// condition holds but the stages its live class requires.
+func infraGate(c *config.Config, tk *v1alpha1.Task) ArmInputs {
+	return ArmInputs{Cfg: c, Task: tk, ReportedHead: head1, Verifiers: verifiers(tk), DiffRead: true,
+		Stats: []forge.FileStat{{Path: "infrastructure/app.yaml", Additions: 2}},
+		PR: forge.PR{Number: 12, BaseRef: "main", HeadSHA: head1, Author: c.AgentsLogin,
+			HeadMessage: "update\n\nAgent-Run: " + rid(0)},
+		Checks: forge.Checks{Runs: []forge.Check{
+			{Name: "Pre-commit checks", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
+			{Name: "Kubernetes validation", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"}},
+			Statuses: []forge.Status{{Context: "policy-bot: main", State: "SUCCESS", Creator: "ogenki-merge-gate[bot]"}}}}
+}
+
+// The gate counts a required stage by its record and nothing else: not a scope, not a configured judge.
+func TestARequiredStageCountsOnlyWhenItPassed(t *testing.T) {
+	scope := func(state string) func(*v1alpha1.Task) {
+		return func(tk *v1alpha1.Task) { tk.Status.Scope = &v1alpha1.ScopeStatus{State: state, Seq: 3} }
+	}
+	record := func(result, commit string) func(*v1alpha1.Task, string) {
+		return func(tk *v1alpha1.Task, stage string) {
+			tk.Status.Stages = []v1alpha1.StageRecord{{Stage: stage, Result: result, Run: rid(0), Commit: commit}}
+		}
+	}
+	configured := func(tk *v1alpha1.Task) {
+		tk.Spec.Loop = &v1alpha1.Loop{StallSteps: 80, JudgeModel: config.DefaultJudge}
+	}
+	for name, tc := range map[string]struct {
+		stage string
+		edit  func(*v1alpha1.Task)
+		with  func(*v1alpha1.Task, string)
+		arms  bool
+		says  string // in the hand-off
+	}{
+		"plan: a failed scope":           {"plan", scope("failed"), record(ResultFailed, ""), false, "`plan` failed"},
+		"plan: a missing scope":          {"plan", scope("missing"), record(ResultFailed, ""), false, "`plan` failed"},
+		"plan: an assumed scope":         {"plan", scope("assumed"), record(ResultFailed, ""), false, "`plan` failed"},
+		"plan: in flight at the upgrade": {"plan", scope("ready"), nil, false, "`plan` has no recorded result"},
+		"plan: skipped":                  {"plan", scope("missing"), record(ResultSkipped, ""), false, "`plan` was skipped"},
+		"plan: approved":                 {"plan", scope("ready"), record(ResultPassed, ""), true, ""},
+		"judge: configured, no verdict":  {"judge", configured, record(ResultSkipped, ""), false, "`judge` was skipped"},
+		"judge: configured, no record":   {"judge", configured, nil, false, "`judge` has no recorded result"},
+		"judge: not met":                 {"judge", configured, record(ResultFailed, head1), false, "`judge` failed"},
+		"judge: another commit":          {"judge", configured, record(ResultPassed, head2), false, "`judge` passed on `" + head2[:7] + "`, not on this commit"},
+		"judge: no reported commit":      {"judge", configured, record(ResultPassed, ""), false, "`judge` has no recorded result"},
+		"judge: met on the head":         {"judge", configured, record(ResultPassed, head1), true, ""},
+		"review: another commit":         {"review", nil, record(ResultPassed, head2), false, "`review` passed on `" + head2[:7] + "`, not on this commit"},
+		"review: approved":               {"review", nil, record(ResultPassed, head1), true, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			tk := issueTask("3buqdlot", 7, "# Change infra\n\n## Acceptance check\n`task check` passes.")
+			g := shippedRig(t, tk)
+			c := g.r.Cfg.Current()
+			c.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{tc.stage}}
+			tk = g.reconcile(t, tk.Name, 3)
+			tk.Status.Verdict, tk.Status.PullRequest = "approve", &v1alpha1.PullRequestRef{Number: 12, HeadSHA: head1}
+			tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Verdict: "approve", HeadSHA: head1})
+			tk.Status.Stages = nil
+			if tc.edit != nil {
+				tc.edit(tk)
+			}
+			if tc.with != nil {
+				tc.with(tk, tc.stage)
+			}
+			d := DecideArm(infraGate(c, tk))
+			if arms := d.Verdict == "arm"; arms != tc.arms {
+				t.Fatalf("%s %q (considered %s), want armed %v", d.Verdict, d.Reason, d.Rows.Considered, tc.arms)
+			}
+			if tc.arms {
+				return
+			}
+			if !strings.Contains(d.Rows.Considered, "infra:"+reasonRequiredStageMissing) {
+				t.Fatalf("considered %q, want infra refused for its stage", d.Rows.Considered)
+			}
+			ev := g.r.withRecord(c, narrate.WaitingForHuman(tk, d.Reason), tk, d, head1)
+			if !strings.Contains(ev.Body, tc.says) || !strings.Contains(tk.Status.PullRequest.Decision, tc.says) {
+				t.Fatalf("the hand-off does not say %q:\n%s", tc.says, ev.Body)
+			}
+		})
+	}
+}
+
+// A judge runs inside the implementer's run: one the diff requires afterwards cannot run, so a maintainer decides.
+func TestAJudgeRequiredByTheDiffGoesToAMaintainer(t *testing.T) {
+	tk := issueTask("3buqdlot", 7, "# Change infra\n\n## Acceptance check\n`task check` passes.")
+	g := shippedRig(t, tk)
+	c := g.r.Cfg.Current()
+	c.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"judge"}}
+	g.reconcile(t, tk.Name, 3)
+	g.f.SetBranch("agent/3buqdlot", 12)
+	g.f.SetPR(pr12At(head1))
+	g.f.SetFileStats(forge.FileStat{Path: "infrastructure/app.yaml", Additions: 2})
+	g.finish(rid(0), "Succeeded", "agent_finished")
+	g.reconcile(t, "3buqdlot", 2)
+	g.log.verdict(rid(1), "approve", head1, "ok")
+	g.finish(rid(1), "Succeeded", "agent_finished")
+	tk = g.reconcile(t, "3buqdlot", 1)
+
+	if req := tk.Status.Profile.Requires; req == nil || !slices.Contains(req.Unmet, "judge") || tk.Spec.Loop != nil && tk.Spec.Loop.JudgeModel != "" {
+		t.Fatalf("requires %+v, loop %+v: want the judge unmet, and none configured", req, tk.Spec.Loop)
+	}
+	said := strings.Join(append(slices.Collect(maps.Values(g.log.states)), eventCommentBodies(g.f, 7)...), "\n")
+	if strings.Contains(said, "running judge") || !strings.Contains(said, "`judge` runs inside the implementer's run, so it will not run now, and a maintainer decides") {
+		t.Fatalf("the room and the issue say:\n%s", said)
+	}
+	d := DecideArm(infraGate(c, tk))
+	if d.Verdict != "human" || d.Reason != reasonRequiredStageMissing {
+		t.Fatalf("%s %q, want a maintainer", d.Verdict, d.Reason)
+	}
+	if ev := g.r.withRecord(c, narrate.WaitingForHuman(tk, d.Reason), tk, d, head1); !strings.Contains(ev.Body, "Required stages: `judge` did not run") {
+		t.Fatalf("the hand-off:\n%s", ev.Body)
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'TestARequiredStageCountsOnlyWhenItPassed|TestAJudgeRequiredByTheDiffGoesToAMaintainer|TestLateDiffRequiresByPosition' -count=1
```

Expected: ten of the fourteen rows say `arm "" (considered docs-links:class_mismatch), want armed false`; the late judge says `Unmet:[] DiffChecked:true … want the judge unmet, and none configured`.

- [ ] **Step 3: Read the record, and nothing else**

```diff
+++ internal/factory/reasons/reasons.go
@@ -198,3 +198,3 @@ var table = map[string]Words{
 	"release_age_red":               {Short: "the release age check failed", Long: "the release age check failed, or was not posted by the adopted login", Next: ""},
-	"required_stage_missing":        {Short: "a required stage could not run", Long: "a stage required by the merge policy could not run on this repository", Next: ""},
+	"required_stage_missing":        {Short: "a required stage did not pass", Long: "a stage the merge policy requires has no passing result on this commit", Next: ""},
 	"rereview_verdict_stale":        {Short: "the factory moved its head after the ap…", Long: "the factory moved its head after the approval, so it is reviewed again", Next: ""},
+++ internal/factory/reconciler/merge.go
@@ -547,2 +547,8 @@ func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha
 	details := narrate.DecisionDetails(d.Rows, classes)
+	if missing := missingStagesOf(t, d, class, classes, head); missing != "" {
+		if details != "" {
+			details += "; "
+		}
+		details += missing
+	}
 	if d.Detail != "" {
+++ internal/factory/reconciler/requires.go
@@ -338,4 +338,4 @@ func (r *Reconciler) applyLatePlanRequires(ctx context.Context, cfg *config.Conf
 // applyLateDiffRequires evaluates class requirements against the PR diff after the first push
-// (Task E1/E7). Stages that follow implementation (review, judge) are added in place; stages that
-// precede it (plan, tests) are recorded unmet without requeueing so the merge gate hands off to a
+// (Task E1/E7). A review, which follows implementation, is added in place. The stages that precede it (plan,
+// tests) or run inside it (judge) are recorded unmet without requeueing, so the merge gate hands off to a
 // maintainer.
@@ -399,2 +399,15 @@ func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Conf
 	var notes []roomNote
+	unmet := func(class, stage, why string) {
+		if cr := ensureRequires(t.Status.Profile); cr != nil {
+			if cr.By == "" {
+				cr.By = class
+			}
+			cr.Unmet = appendUnique(cr.Unmet, stage)
+		}
+		key := fmt.Sprintf("required-stage-unmet-%s-%s", class, stage)
+		body := fmt.Sprintf("Maku task `%s`: class `%s` requires `%s` for files changed in the diff; %s (`%s`).",
+			t.Name, class, stage, why, reasonRequiredStageMissing)
+		narrateLater(t, narrate.Event{Key: key, Class: narrate.ClassChanged, Body: body})
+		notes = append(notes, roomNote{key: key, msg: body})
+	}
 	for _, class := range classes {
@@ -405,20 +418,4 @@ func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Conf
 			case "plan":
-				if t.Status.Scope == nil && t.Spec.Scope == nil {
-					if cr := ensureRequires(t.Status.Profile); cr != nil {
-						if cr.By == "" {
-							cr.By = class
-						}
-						cr.Unmet = appendUnique(cr.Unmet, "plan")
-					}
-					body := fmt.Sprintf("Maku task `%s`: class `%s` requires `plan` for files changed in the diff; `plan` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer (`%s`).",
-						t.Name, class, reasonRequiredStageMissing)
-					narrateLater(t, narrate.Event{
-						Key:   fmt.Sprintf("required-stage-unmet-%s-plan", class),
-						Class: narrate.ClassChanged,
-						Body:  body,
-					})
-					notes = append(notes, roomNote{
-						key: fmt.Sprintf("required-stage-unmet-%s-plan", class),
-						msg: body,
-					})
+				if stageRecord(t, "plan").Result != ResultPassed {
+					unmet(class, req, "`plan` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer")
 				}
@@ -431,14 +428,4 @@ func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Conf
 			case "judge":
-				if t.Spec.Loop == nil {
-					t.Spec.Loop = &v1alpha1.Loop{
-						StallSteps:    config.DefaultStallSteps,
-						Continuations: config.DefaultContinuations,
-						JudgeModel:    config.DefaultJudge,
-					}
-					specChanged = true
-					added = append(added, "judge")
-				} else if t.Spec.Loop.JudgeModel == "" {
-					t.Spec.Loop.JudgeModel = config.DefaultJudge
-					specChanged = true
-					added = append(added, "judge")
+				if t.Spec.Loop == nil || t.Spec.Loop.JudgeModel == "" {
+					unmet(class, req, "`judge` runs inside the implementer's run, so it will not run now, and a maintainer decides")
 				}
@@ -448,19 +435,3 @@ func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Conf
 				}
-				if cr := ensureRequires(t.Status.Profile); cr != nil {
-					if cr.By == "" {
-						cr.By = class
-					}
-					cr.Unmet = appendUnique(cr.Unmet, "tests")
-				}
-				body := fmt.Sprintf("Maku task `%s`: class `%s` requires `tests` for files changed in the diff; `tests` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer (`%s`).",
-					t.Name, class, reasonRequiredStageMissing)
-				narrateLater(t, narrate.Event{
-					Key:   fmt.Sprintf("required-stage-unmet-%s-tests", class),
-					Class: narrate.ClassChanged,
-					Body:  body,
-				})
-				notes = append(notes, roomNote{
-					key: fmt.Sprintf("required-stage-unmet-%s-tests", class),
-					msg: body,
-				})
+				unmet(class, req, "`tests` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer")
 			}
@@ -525,32 +496,55 @@ func requiresAgreement(triageStages, diffStages []string) (result string, ok boo
 
-// missingRequiredStage reports reasonRequiredStageMissing when a stage declared in cl.Requires (or
-// recorded as unmet on t.Status.Profile.Requires.Unmet) did not run on the task (WR6, E7).
-func missingRequiredStage(in ArmInputs, cfg *config.Config, cl config.Class) string {
-	if in.Task == nil {
+// missingRequiredStage reports reasonRequiredStageMissing when a stage cl.Requires has no passing record on the
+// head, or a stage was recorded unmet (WR6, E7). It reads status.stages and nothing else: a scope, a configured
+// judge or a contract says that a stage was set up, not how it ended.
+func missingRequiredStage(in ArmInputs, _ *config.Config, cl config.Class) string {
+	if in.Task == nil || len(missingStages(in.Task, cl.Requires, in.PR.HeadSHA)) == 0 {
 		return ""
 	}
-	if p := in.Task.Status.Profile; p != nil && p.Requires != nil && len(p.Requires.Unmet) > 0 {
-		return reasonRequiredStageMissing
+	return reasonRequiredStageMissing
+}
+
+// missingStages says what is recorded for each stage of requires that does not count on head, and for each stage
+// recorded unmet.
+func missingStages(t *v1alpha1.Task, requires []string, head string) []string {
+	var unmet, out []string
+	if p := t.Status.Profile; p != nil && p.Requires != nil {
+		unmet = p.Requires.Unmet
+	}
+	for _, stage := range appendUnique(slices.Clone(requires), unmet...) {
+		rec := stageRecord(t, stage)
+		// A plan has no head, and the contract's own gate row checks its commit against the head.
+		bound := stage == "judge" || stage == "review"
+		switch {
+		case rec.Result == ResultFailed:
+			out = append(out, "`"+stage+"` failed")
+		case rec.Result == ResultSkipped:
+			out = append(out, "`"+stage+"` was skipped")
+		case slices.Contains(unmet, stage):
+			out = append(out, "`"+stage+"` did not run")
+		case rec.Result == "" || bound && rec.Commit == "":
+			out = append(out, "`"+stage+"` has no recorded result")
+		case bound && rec.Commit != head:
+			out = append(out, fmt.Sprintf("`%s` passed on `%.7s`, not on this commit", stage, rec.Commit))
+		}
 	}
-	for _, req := range cl.Requires {
-		switch req {
-		case "plan":
-			if p := in.Task.Status.Plan; (p != nil && p.State == PlanSkipped) || (in.Task.Status.Scope == nil && in.Task.Spec.Scope == nil) {
-				return reasonRequiredStageMissing
-			}
-		case "tests":
-			if in.Task.Status.Contract == nil {
-				return reasonRequiredStageMissing
-			}
-		case "review":
-			if !slices.Contains(cfg.Templates[in.Task.Spec.Template].Roles, "reviewer") || in.Task.Status.Verdict != "approve" {
-				return reasonRequiredStageMissing
-			}
-		case "judge":
-			if in.Task.Spec.Loop == nil || in.Task.Spec.Loop.JudgeModel == "" {
-				return reasonRequiredStageMissing
-			}
+	return out
+}
+
+// missingStagesOf is missingStages for every policy that decision d refused for its stages, "" when none was.
+func missingStagesOf(t *v1alpha1.Task, d ArmDecision, class string, classes map[string]config.Class, head string) string {
+	var requires []string
+	refused := d.Reason == reasonRequiredStageMissing
+	if refused {
+		requires = appendUnique(requires, classes[class].Requires...)
+	}
+	for _, c := range strings.Split(d.Rows.Considered, ",") {
+		if name, reason, _ := strings.Cut(c, ":"); reason == reasonRequiredStageMissing {
+			refused, requires = true, appendUnique(requires, classes[name].Requires...)
 		}
 	}
-	return ""
+	if !refused {
+		return ""
+	}
+	return "Required stages: " + strings.Join(missingStages(t, requires, head), ", ")
 }
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/concepts/factory.md
@@ -158 +158 @@ Triage selects the workflow by first match: (1) a maintainer's pin, (2) task sou
-…nless `workflow.planGate` is `auto`). On the first pull request diff, late `review` and `judge` requirements are still added in place, while `plan` and `tests` requirements first seen on the diff are recorded unmet rather than r…
+…nless `workflow.planGate` is `auto`). On the first pull request diff, a late `review` requirement is still added in place, while `plan`, `tests` and `judge` requirements first seen on the diff are recorded unmet rather than r…
+++ website/content/docs/operate/upgrading.md
@@ -127,0 +128,5 @@ status field only, but an older CRD drops what the factory writes there.
+- **A required stage counts only when it passed.** For `requires: [plan, tests, judge, review]`, the gate now reads the
+  result each stage recorded, and the judge's and the reviewer's must be about the commit to merge. A plan that failed
+  and a judge that gave no verdict used to count. A judge required only by the diff no longer says it is running: a
+  maintainer decides. A task in flight at the upgrade has no recorded result, so under a policy with `requires` it goes to a
+  maintainer as `required_stage_missing`. Upgrade `agent-factory-crds` first: an older CRD drops the results.
+++ website/content/docs/reference/merge-policies.md
@@ -142,5 +142,4 @@ gate for `/factory plan approve` unless `workflow.planGate` is `auto`. Late eval
-against the scoper's `touches` list before implementation, and against the first pull request diff:
-stages that follow implementation (`review` and `judge`) are added in place, while stages that
-precede it (`plan` and `tests`) are never run retroactively — they are recorded unmet, narrated to
-the issue and room, and the merge gate hands the pull request to a maintainer with
-`required_stage_missing`. `tests` is added at triage or from the scoper's plan only when the
+against the scoper's `touches` list before implementation, and against the first pull request diff.
+A `review` required only by the diff still runs. A `plan`, `tests` or `judge` required only by the
+diff is too late: it is recorded unmet, the issue and the room say so, and the merge gate hands the
+pull request to a maintainer with `required_stage_missing`. `tests` is added at triage or from the scoper's plan only when the
@@ -149,0 +149,13 @@ and handed off with `required_stage_missing`.
+The gate counts a required stage only when the stage recorded that it passed
+([`status.stages[]`]({{< relref "/docs/reference/task-crd.md" >}})):
+
+| Stage | Passes when |
+|---|---|
+| `plan` | A person approved the plan, or `workflow.planGate: auto` did. An approved split passes for its parts. `/factory plan skip` never passes |
+| `tests` | The factory accepted the tester's contract |
+| `judge` | The judge found the work done, on the commit to merge |
+| `review` | The built-in reviewer approved the commit to merge |
+
+Anything else is `required_stage_missing`, and the hand-off names each stage and what is recorded: a
+judge that failed, a judge that passed on an earlier commit, or no result at all.
+
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
bash hack/docs.sh && (cd web && npm run build)
go test ./internal/factory/reconciler ./internal/factory/reasons ./internal/factory/narrate ./internal/summary -count=1
```

Expected: four `ok` lines.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "fix(factory): the gate counts a required stage only when it recorded a pass"
```

### Task 6: A step-up keeps what a policy required (WG6)

**Files:**
- Modify: `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/requires.go`
- Test: `internal/factory/reconciler/stepup_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/merge-policies.md`

**Interfaces:**
- Produces: `func requireInSpec(cfg *config.Config, t *v1alpha1.Task, stage string) bool`, the one place that adds a required review or judge to a task's spec. Triage, a late plan, a late diff and a step-up call it.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/reconciler/stepup_test.go
@@ -800 +800,62 @@ func TestAStepNotTakenIsOfferedWithItsReason(t *testing.T) {
 }
+
+// A step rebuilds the spec from the next workflow. The stages a policy required come back with it.
+func TestAStepKeepsTheStagesAPolicyRequired(t *testing.T) {
+	for _, tc := range []struct{ from, requires, to string }{
+		{config.WorkflowQuick, "judge", config.WorkflowStandard},
+		{config.WorkflowQuick, "review", config.WorkflowStandard},
+		{config.WorkflowStandard, "judge", config.WorkflowCareful},
+	} {
+		for how, step := range map[string]func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task{
+			"automatic": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task { return g.fail(t, tk, "stalled") },
+			"asked for": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
+				tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, "stalled"
+				if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
+					t.Fatal(err)
+				}
+				return tk
+			},
+		} {
+			t.Run(tc.from+" with a required "+tc.requires+", "+how, func(t *testing.T) {
+				cf := ladderCfg()
+				cf.Repositories[0].Classes["review"] = config.Class{Live: true, Requires: []string{tc.requires}}
+				g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
+					tk.Status.Profile.Name = tc.from
+					tk.Status.Usage.CostMicroUSD = 100_000
+				})
+				if _, err := g.r.applyClassRequires(t.Context(), cf, tk, tk.Status.Profile, "review"); err != nil {
+					t.Fatal(err)
+				}
+				st := tk.Status
+				if err := g.c.Update(t.Context(), tk); err != nil {
+					t.Fatal(err)
+				}
+				tk.Status = st
+				tk = step(t, g, tk)
+				if tk.Status.Profile.Name != tc.to {
+					t.Fatalf("setup: %s/%s under %s", tk.Status.Phase, tk.Status.Reason, tk.Status.Profile.Name)
+				}
+				judged := tk.Spec.Loop != nil && tk.Spec.Loop.JudgeModel != ""
+				reviewed := slices.Contains(cf.Templates[tk.Spec.Template].Roles, "reviewer")
+				if tc.requires == "judge" && !judged || tc.requires == "review" && !reviewed {
+					t.Fatalf("the required %s is gone: template %s, loop %+v", tc.requires, tk.Spec.Template, tk.Spec.Loop)
+				}
+			})
+		}
+	}
+}
+
+// So does the scoper's pick, which rebuilds the spec the same way.
+func TestTheScopersPickKeepsTheStagesAPolicyRequired(t *testing.T) {
+	cf := ladderCfg()
+	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
+		tk.Status.Profile.Name = config.WorkflowQuick
+		tk.Status.Profile.Requires = &v1alpha1.ClassRequiresStatus{By: "review", Stages: []string{"judge", "review"}}
+	})
+	if err := g.r.applyProfile(t.Context(), cf, tk, profileDecision{Name: config.WorkflowStandard, Source: "scoper"}); err != nil {
+		t.Fatal(err)
+	}
+	if tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "" || tk.Spec.Template != "pair" {
+		t.Fatalf("template %s, loop %+v", tk.Spec.Template, tk.Spec.Loop)
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'KeepsTheStagesAPolicyRequired|KeepTheStages' -count=1
```

Expected: `the required judge is gone: template pair, loop &{StallSteps:80 Continuations:2 JudgeModel:}`.

- [ ] **Step 3: Apply the required stages after each change of workflow**

```diff
+++ internal/factory/reconciler/reconciler.go
@@ -1415,3 +1415,4 @@ func (r *Reconciler) received(ctx context.Context, cfg *config.Config, t *v1alph
 // tier only when above t's, through the same ceiling as triage so a sponsored task's cap holds. An
-// empty name is default's row. A skill request keeps its own shape (skillRequestShape).
+// empty name is default's row. A review or a judge that a policy required is added back. A skill request
+// keeps its own shape (skillRequestShape).
 func (r *Reconciler) profileSpec(cfg *config.Config, t *v1alpha1.Task, name string, p config.HarnessProfile) {
@@ -1437,2 +1438,8 @@ func (r *Reconciler) profileSpec(cfg *config.Config, t *v1alpha1.Task, name stri
 		t.Spec.Search = false
+	} else if p := t.Status.Profile; p != nil && p.Requires != nil {
+		// A task already triaged moves to another workflow: the stages a policy required go with it. Its plan
+		// and tests ran, or not, before this workflow, and stay as they are.
+		for _, stage := range p.Requires.Stages {
+			requireInSpec(cfg, t, stage)
+		}
 	}
+++ internal/factory/reconciler/requires.go
@@ -114,2 +114,25 @@ func ensureRequires(p *v1alpha1.ProfileStatus) *v1alpha1.ClassRequiresStatus {
 
+// requireInSpec adds stage to t's spec, for the two stages the spec carries: review and judge. False when the
+// workflow has it already, and for any other stage.
+func requireInSpec(cfg *config.Config, t *v1alpha1.Task, stage string) bool {
+	switch stage {
+	case "review":
+		if slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
+			return false
+		}
+		t.Spec.Template = "pair"
+		return true
+	case "judge":
+		if t.Spec.Loop == nil {
+			t.Spec.Loop = &v1alpha1.Loop{StallSteps: config.DefaultStallSteps, Continuations: config.DefaultContinuations}
+		}
+		if t.Spec.Loop.JudgeModel != "" {
+			return false
+		}
+		t.Spec.Loop.JudgeModel = config.DefaultJudge
+		return true
+	}
+	return false
+}
+
 // applyClassRequires adds stages required by class to t's spec and profile at triage, never
@@ -141,18 +164,5 @@ func (r *Reconciler) applyClassRequires(ctx context.Context, cfg *config.Config,
 			t.Spec.Outcome = config.OutcomePlanFirst
-		case "review":
-			if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
-				t.Spec.Template = "pair"
-				added = append(added, "review")
-			}
-		case "judge":
-			if t.Spec.Loop == nil {
-				t.Spec.Loop = &v1alpha1.Loop{
-					StallSteps:    config.DefaultStallSteps,
-					Continuations: config.DefaultContinuations,
-					JudgeModel:    config.DefaultJudge,
-				}
-				added = append(added, "judge")
-			} else if t.Spec.Loop.JudgeModel == "" {
-				t.Spec.Loop.JudgeModel = config.DefaultJudge
-				added = append(added, "judge")
+		case "review", "judge":
+			if requireInSpec(cfg, t, req) {
+				added = append(added, req)
 			}
@@ -254,21 +264,6 @@ func (r *Reconciler) applyLatePlanRequires(ctx context.Context, cfg *config.Conf
 			switch req {
-			case "review":
-				if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
-					t.Spec.Template = "pair"
-					specChanged = true
-					added = append(added, "review")
-				}
-			case "judge":
-				if t.Spec.Loop == nil {
-					t.Spec.Loop = &v1alpha1.Loop{
-						StallSteps:    config.DefaultStallSteps,
-						Continuations: config.DefaultContinuations,
-						JudgeModel:    config.DefaultJudge,
-					}
-					specChanged = true
-					added = append(added, "judge")
-				} else if t.Spec.Loop.JudgeModel == "" {
-					t.Spec.Loop.JudgeModel = config.DefaultJudge
+			case "review", "judge":
+				if requireInSpec(cfg, t, req) {
 					specChanged = true
-					added = append(added, "judge")
+					added = append(added, req)
 				}
@@ -422,6 +417,5 @@ func (r *Reconciler) applyLateDiffRequires(ctx context.Context, cfg *config.Conf
 			case "review":
-				if !slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
-					t.Spec.Template = "pair"
+				if requireInSpec(cfg, t, req) {
 					specChanged = true
-					added = append(added, "review")
+					added = append(added, req)
 				}
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -132,0 +133,2 @@ status field only, but an older CRD drops what the factory writes there.
+- **A step-up keeps the review and the judge a policy required.** The next workflow used to drop them, and the pull request
+  then waited as `required_stage_missing`.
+++ website/content/docs/reference/merge-policies.md
@@ -138 +138,2 @@ stages for tasks touching its paths. Class requirements add stages to whatever w
-and never remove one (`quick` under a class requiring `review` runs the reviewer). Requirements are
+and never remove one (`quick` under a class requiring `review` runs the reviewer, and so does the
+workflow it steps up to). Requirements are
```

- [ ] **Step 5: Run the tests**

```bash
go test ./internal/factory/reconciler -count=1
```

Expected: `ok`.

- [ ] **Step 6: Commit, then open pull request 2**

```bash
git add -A && git commit -m "fix(factory): a step-up keeps the review and the judge a policy required"
task check
```

---

# Pull request 3: budgets and rounds

### Task 7: One ceiling, everywhere (WG7)

**Files:**
- Modify: `internal/factory/api/acts.go`, `internal/factory/catalogue/catalogue.go`, `internal/factory/config/definition.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reconciler/facts.go`, `internal/factory/reconciler/stepup.go`
- Test: `internal/factory/api/acts_test.go`, `internal/factory/catalogue/catalogue_test.go`, `internal/factory/config/workflows_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/factory/reconciler/stepup_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/narration.md`, `website/content/docs/use/workflow/plans-and-splits.md`

**Interfaces:**
- Produces: `func (c *Config) TaskTier(r *Repository, workflow, current string) string`, the tier a task gets when it takes `workflow`: the repository's cap, else never below `current`. `narrate.StepUpCapped(from, to, trigger string, capMicroUSD, leftMicroUSD int64, byRepository bool) Event`, keyed `step-up-capped`. `narrate.ProfileEscalated` takes `scoped, judged bool`.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/api/acts_test.go
@@ -517,2 +517,26 @@ func TestRetryDeeperAnswersItsOwnCodes(t *testing.T) {
 
+// Under a repository's cap, a deeper retry costs the cap, and is refused when one run no longer fits.
+func TestRetryDeeperCostsTheRepositorysCap(t *testing.T) {
+	fits := makeActTask("3buqdlot", factoryv1.PhaseEscalated, "stalled")
+	fits.Status.Profile = &factoryv1.ProfileStatus{Name: "standard", Source: "repository", Cohort: "treatment", Resolved: true}
+	fits.Status.Usage.CostMicroUSD = 100_000
+	spent := makeActTask("4buqdlot", factoryv1.PhaseEscalated, "stalled")
+	spent.Status.Profile = fits.Status.Profile.DeepCopy()
+	spent.Status.Usage.CostMicroUSD = 900_000
+	env := newActEnv(t, fits, spent)
+	cfg := env.srv.Cfg.Current()
+	cfg.HarnessProfiles = map[string]config.HarnessProfile{"standard": {Template: "pair", StepUp: "careful"}, "careful": {Template: "pair", Tier: "frontier"}}
+	cfg.Tiers["light"] = config.Tier{Model: "agent-default", TaskUSD: 1, RunUSD: 0.5}
+	cfg.Tiers["frontier"] = config.Tier{Model: "tier-frontier", TaskUSD: 13.60, RunUSD: 6.80}
+	cfg.Repositories[0].Workflow.Budget = "light"
+	var res api.ActResult
+	rec := postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/retries", `{"onBehalfOf":"slack:T01ABC/UMAINT","deeper":true}`)
+	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Result != api.ActSteppedUp || res.CeilingMicroUSD != 1_000_000 {
+		t.Fatalf("deeper under the cap: %+v err=%v", res, err)
+	}
+	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/4buqdlot/retries", `{"onBehalfOf":"slack:T01ABC/UMAINT","deeper":true}`)); got != api.ActDeeperOverCap {
+		t.Fatalf("deeper past the cap: got %q, want %q", got, api.ActDeeperOverCap)
+	}
+}
+
 // gcp-0, 2026-11-25: a list-form target (budget: frontier) is costed at its own tier, so a deeper
+++ internal/factory/catalogue/catalogue_test.go
@@ -335 +335,21 @@ func TestProfilePathListFormWithCustomRole(t *testing.T) {
 }
+
+// Every ceiling the catalogue shows is the one a task gets: the repository's cap beats the workflow's budget.
+func TestACatalogueShowsTheCapATaskGets(t *testing.T) {
+	cfg := live()
+	cfg.Tiers["light"] = config.Tier{TaskUSD: 1}
+	standard := cfg.HarnessProfiles["standard"]
+	standard.StepUp = "careful"
+	cfg.HarnessProfiles["standard"] = standard
+	for budget, want := range map[string][3]float64{"": {4, 8, 8}, "light": {1, 1, 1}} { // the workflow, its step, the class
+		cfg.Repositories[0].Workflow.Budget = budget
+		c, ok := Build(cfg, "Smana/cloud-native-ref", true)
+		if !ok {
+			t.Fatal("not built")
+		}
+		p := c.Profiles["standard"]
+		if got := [3]float64{p.CeilingUSD, p.StepUpCeilingUSD, c.Classes[0].CeilingUSD}; got != want {
+			t.Errorf("workflow.budget %q: ceilings %v, want %v", budget, got, want)
+		}
+	}
+}
+++ internal/factory/config/workflows_test.go
@@ -443 +443,18 @@ func TestRepositoryWorkflowSmall(t *testing.T) {
 }
+
+// A step never lowers a task's tier, except to the cap its repository set.
+func TestATasksTierUnderAWorkflow(t *testing.T) {
+	c := &Config{HarnessProfiles: map[string]HarnessProfile{"quick": {Budget: "light"}, "careful": {Budget: "frontier"}}}
+	for _, tc := range []struct{ cap, workflow, current, want string }{
+		{"", "careful", "standard", "frontier"},
+		{"", "careful", "", "frontier"},
+		{"", "quick", "standard", "standard"},
+		{"light", "careful", "standard", "light"},
+		{"standard", "careful", "light", "standard"},
+	} {
+		r := &Repository{Workflow: RepositoryWorkflow{Budget: tc.cap}}
+		if got := c.TaskTier(r, tc.workflow, tc.current); got != tc.want {
+			t.Errorf("cap %q, %s from %q: %q, want %q", tc.cap, tc.workflow, tc.current, got, tc.want)
+		}
+	}
+}
+++ internal/factory/narrate/narrate_test.go
@@ -772,3 +772,3 @@ func TestProfileChosen(t *testing.T) {
 func TestProfileEscalated(t *testing.T) {
-	ev := ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2)
+	ev := ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2, 0, false, true)
 	for _, want := range []string{"from `standard` to `careful`", "a run that made no new commit", "New ceiling: $13.60", "`factory/stop`"} {
@@ -781,3 +781,3 @@ func TestProfileEscalated(t *testing.T) {
 	}
-	withSpent := ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2, 1_840_000)
+	withSpent := ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2, 1_840_000, false, true)
 	if !strings.Contains(withSpent.Body, "$1.84 spent so far") {
@@ -790,3 +790,2 @@ func TestAnOfferSaysWhyItDidNotStep(t *testing.T) {
 		"pinned":    "a maintainer pinned its workflow",
-		"capped":    "its budget is capped below $13.60",
 		"ask":       "this repository asks first",
@@ -801,2 +800,18 @@ func TestAnOfferSaysWhyItDidNotStep(t *testing.T) {
 
+func TestAStepTheCapStoppedSaysSo(t *testing.T) {
+	for _, tc := range []struct {
+		limit, left  int64
+		byRepository bool
+		want         string
+	}{
+		{1_000_000, 100_000, true, "Maku did not step it up to `careful`: this repository's cap of $1.00 for a task leaves $0.10, less than one run."},
+		{13_600_000, 0, false, "the cap of $13.60 for a task leaves $0.00, less than one run."},
+		{13_600_000, -1, false, "the cap of $13.60 for a task leaves less than one run."},
+	} {
+		if e := StepUpCapped("standard", "careful", "stalled", tc.limit, tc.left, tc.byRepository); e.Class != ClassChanged || !strings.Contains(e.Body, tc.want) {
+			t.Errorf("got %+v, want %q", e, tc.want)
+		}
+	}
+}
+
 // WF1: a refused pin names the workflow, whichever label pinned it.
@@ -945,3 +960,4 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"TriageNote":               {TriageNote(0, "note"), ClassChanged},
-		"ProfileEscalated":         {ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2), ClassChanged},
+		"ProfileEscalated":         {ProfileEscalated("standard", "careful", "stalled", 13_600_000, 2, 0, false, true), ClassChanged},
+		"StepUpCapped":             {StepUpCapped("standard", "careful", "stalled", 1_000_000, 100_000, true), ClassChanged},
 		"StepUpOffered":            {StepUpOffered(tk, "standard", "careful", "budget-run", 13_600_000, "pinned"), ClassNeedsYou},
+++ internal/factory/reconciler/stepup_test.go
@@ -246,3 +246,3 @@ func TestAListFormTargetIsCostedAtItsBudgetTier(t *testing.T) {
 	})
-	if got := targetCeilingMicroUSD(cf, tk, cf.HarnessProfiles["careful"]); got != int64(cf.Tiers["frontier"].TaskUSD*1e6) {
+	if got := targetCeilingMicroUSD(cf, &cf.Repositories[0], tk, "careful"); got != int64(cf.Tiers["frontier"].TaskUSD*1e6) {
 		t.Fatalf("careful's ceiling %d, want the frontier tier's", got)
@@ -861 +861,113 @@ func TestTheScopersPickKeepsTheStagesAPolicyRequired(t *testing.T) {
 }
+
+// cappedRig is a standard task on a repository that caps its workflows at the light tier, $1.00 a task and $0.50 a
+// run, with spent micro-dollars used.
+func cappedRig(t *testing.T, spent int64) (*rig, *v1alpha1.Task) {
+	t.Helper()
+	cf := ladderCfg()
+	cf.Budgets.EnforceTask = true
+	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20, RunUSD: 0.5, TaskUSD: 1}
+	cf.Repositories[0].Workflow.Budget = "light"
+	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
+		tk.Status.Profile.Name = config.WorkflowStandard
+		tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = spent, spent
+	})
+	tk.Spec.Budget = triage.BudgetFor(cf, "light")
+	st := tk.Status
+	if err := g.c.Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	tk.Status = st
+	return g, tk
+}
+
+// outbox is every text tk still has to post.
+func outbox(tk *v1alpha1.Task) string {
+	var b strings.Builder
+	for _, o := range tk.Status.Outbox {
+		b.WriteString(o.Body + "\n")
+	}
+	return b.String()
+}
+
+// The repository's cap holds under the deeper workflow too: the step says what the task gets.
+func TestAStepQuotesTheRepositorysCap(t *testing.T) {
+	for how, step := range map[string]func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task{
+		"automatic": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task { return g.fail(t, tk, "stalled") },
+		"asked for": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
+			tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, "stalled"
+			if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
+				t.Fatal(err)
+			}
+			return tk
+		},
+	} {
+		t.Run(how, func(t *testing.T) {
+			g, tk := cappedRig(t, 100_000)
+			if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.Profile.StepUpCeilingMicroUSD != 1_000_000 {
+				t.Fatalf("the card says a step-up costs %d", f.Profile.StepUpCeilingMicroUSD)
+			}
+			tk = step(t, g, tk)
+			s := tk.Status.Profile.StepUp
+			if tk.Status.Profile.Name != config.WorkflowCareful || s == nil || s.CeilingMicroUSD != 1_000_000 || tk.Spec.Budget.TaskMicroUSD != 1_000_000 {
+				t.Fatalf("%s, step %+v, budget %+v", tk.Status.Profile.Name, s, tk.Spec.Budget)
+			}
+			if said := outbox(tk); !strings.Contains(said, "New ceiling: $1.00") || strings.Contains(said, "$13.60") {
+				t.Fatalf("it says:\n%s", said)
+			}
+		})
+	}
+}
+
+// A step whose first run does not fit under the cap neither runs nor is offered: the command would be refused.
+func TestAStepThatDoesNotFitTheCapIsNotOffered(t *testing.T) {
+	for _, reason := range []string{"budget-task", "stalled"} {
+		t.Run(reason, func(t *testing.T) {
+			g, tk := cappedRig(t, 900_000)
+			tk = g.fail(t, tk, reason)
+			wantEscalated(t, tk, reason)
+			said := outbox(tk)
+			if tk.Status.Profile.StepUp != nil || strings.Contains(said, "$13.60") || strings.Contains(said, "/factory retry deeper") {
+				t.Fatalf("offered %+v:\n%s", tk.Status.Profile.StepUp, said)
+			}
+			if !strings.Contains(said, "this repository's cap of $1.00 for a task leaves $0.10, less than one run") {
+				t.Fatalf("it does not say that the repository's cap stopped the step:\n%s", said)
+			}
+		})
+	}
+	t.Run("the workflow's own cap", func(t *testing.T) {
+		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
+			tk.Status.Profile.Name = config.WorkflowStandard
+			tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = 13_000_000, 13_000_000
+		})
+		tk = g.fail(t, tk, "stalled")
+		if said := outbox(tk); tk.Status.Profile.StepUp != nil || !strings.Contains(said, "the cap of $13.60 for a task leaves $0.60, less than one run") {
+			t.Fatalf("offered %+v:\n%s", tk.Status.Profile.StepUp, said)
+		}
+	})
+}
+
+// The step's text promises a planning run only when one comes next.
+func TestAStepSaysWhichRunComesNext(t *testing.T) {
+	t.Run("the implementer", func(t *testing.T) {
+		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Name = config.WorkflowStandard })
+		tk = g.fail(t, tk, "stalled")
+		if said := outbox(tk); strings.Contains(said, "scoped first") || !strings.Contains(said, "It runs once more, judged before review, on the same branch") {
+			t.Fatalf("it says:\n%s", said)
+		}
+		if tk = g.reconcile(t, tk.Name, 1); current(tk).Role != "implementer" {
+			t.Fatalf("setup: the next run is %+v", current(tk))
+		}
+	})
+	t.Run("the scoper", func(t *testing.T) {
+		g, tk := planGateRig(t, "alice")
+		g.reconcile(t, tk.Name, 3)
+		tk = endRun(t, g, 0, "BudgetExhausted", "budget-run")
+		if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
+			t.Fatal(err)
+		}
+		if said := outbox(tk); !strings.Contains(said, "It runs once more, scoped first and judged before review") {
+			t.Fatalf("it says:\n%s", said)
+		}
+	})
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/config ./internal/factory/catalogue ./internal/factory/api ./internal/factory/narrate ./internal/factory/reconciler -run 'TaskTier|TierUnderAWorkflow|CapATaskGets|RepositorysCap|TheCap|WhichRunComesNext' -count=1
```

Expected: the new names do not build. With them stubbed: `workflow.budget "light": ceilings [4 8 8], want [1 1 1]`, `CeilingMicroUSD:13600000` where $1.00 is the cap, and `It runs once more, scoped first and judged before review` on a step whose next run is the implementer.

- [ ] **Step 3: Read the tier from one function, and offer only a step that fits**

```diff
+++ internal/factory/api/acts.go
@@ -659,14 +659,6 @@ func planDeeperRetry(cfg *config.Config, t *factoryv1.Task) (target string, ceil
 	}
-	v, ok := cfg.Workflow(target)
-	if !ok {
+	if _, ok := cfg.Workflow(target); !ok {
 		return "", 0, ActNoDeeperWorkflow
 	}
-	tiers := []string{"light", "standard", "frontier"}
-	tier := t.Spec.Budget.Tier
-	if tier == "" {
-		tier = "standard"
-	}
-	if vt := v.EffectiveTier(); slices.Index(tiers, vt) > slices.Index(tiers, tier) {
-		tier = vt // a list-form workflow's budget: names its tier, not tier:
-	}
+	tier := cfg.TaskTier(cfg.RepositoryFor(t.Spec.Repository), target, t.Spec.Budget.Tier)
 	if usd := cfg.Tiers[tier].TaskUSD; usd > 0 {
+++ internal/factory/catalogue/catalogue.go
@@ -145,10 +145,5 @@ func offered(name string, cl config.Class) bool {
 
-// ceilingOf is what a task may spend: the task cap of the tier the repository's default workflow
-// runs at, else of the standard tier.
+// ceilingOf is what a task may spend: the task cap of the tier the repository's default workflow runs at.
 func ceilingOf(cfg *config.Config, rc *config.Repository) float64 {
-	tier := "standard"
-	if p, ok := cfg.Workflow(rc.DefaultWorkflow()); ok && p.EffectiveTier() != "" {
-		tier = p.EffectiveTier()
-	}
-	return cfg.Tiers[tier].TaskUSD
+	return cfg.Tiers[cfg.TaskTier(rc, rc.DefaultWorkflow(), "standard")].TaskUSD
 }
@@ -156,6 +151,3 @@ func ceilingOf(cfg *config.Config, rc *config.Repository) float64 {
 func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.HarnessProfile) Profile {
-	tier := "standard"
-	if p.EffectiveTier() == "frontier" {
-		tier = "frontier"
-	}
+	tier := cfg.TaskTier(rc, name, "standard")
 	tmplName := cfg.TemplateForProfile(name, p)
@@ -165,8 +157,4 @@ func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.
 		out.StepUp = p.StepUp
-		if target, ok := cfg.Workflow(p.StepUp); ok {
-			tTier := tier
-			if target.EffectiveTier() == "frontier" {
-				tTier = "frontier"
-			}
-			out.StepUpCeilingUSD = cfg.Tiers[tTier].TaskUSD
+		if cfg.IsWorkflow(p.StepUp) {
+			out.StepUpCeilingUSD = cfg.Tiers[cfg.TaskTier(rc, p.StepUp, tier)].TaskUSD
 		}
+++ internal/factory/config/definition.go
@@ -6,2 +6,3 @@ import (
 	"bytes"
+	"cmp"
 	"encoding/json"
@@ -394,2 +395,16 @@ func (c *Config) EffectiveBudgetTier(r *Repository, workflow string) string {
 
+// TaskTier is the budget tier a task now at tier current runs at under workflow on r: the workflow's, and never
+// below current, unless r caps its workflows (workflow.budget): then the capped tier, whatever current is.
+// Every ceiling shown for a step or in the catalogue reads it, so none names more than the task gets.
+func (c *Config) TaskTier(r *Repository, workflow, current string) string {
+	if r != nil && r.Workflow.Budget != "" {
+		return c.EffectiveBudgetTier(r, workflow)
+	}
+	tier := cmp.Or(current, "standard")
+	if p, ok := c.Workflow(workflow); ok && slices.Index(tiers(), p.EffectiveTier()) > slices.Index(tiers(), tier) {
+		return p.EffectiveTier()
+	}
+	return tier
+}
+
 // MaxCandidateDefinitionBytes bounds an unstored candidate workflow YAML sent to dry-run.
+++ internal/factory/narrate/narrate.go
@@ -1619,15 +1619,21 @@ func formatMicroUSD(micro int64) string {
 // ProfileEscalated announces that Maku stepped a task up once to a deeper workflow, naming what
-// changed, why, the new ceiling (and settled spend when known), and how to stop it (WR4).
-func ProfileEscalated(from, to, trigger string, ceilingMicroUSD int64, run int, spentMicroUSD ...int64) Event {
+// changed, why, the new ceiling (and settled spend when known), and how to stop it (WR4). scoped: a planning
+// run comes next. judged: the new workflow's completion judge reads the work.
+func ProfileEscalated(from, to, trigger string, ceilingMicroUSD int64, run int, spentMicroUSD int64, scoped, judged bool) Event {
 	var b strings.Builder
 	fmt.Fprintf(&b, "Maku stepped this task up from `%s` to `%s`: %s.\n", from, to, stepUpTriggerPhrase(trigger))
-	if to == "careful" {
-		b.WriteString("It runs once more, scoped first and judged before review, on the same branch and pull request.\n")
-	} else {
-		b.WriteString("It runs once more on the same branch and pull request.\n")
-	}
+	how := ""
+	switch {
+	case scoped && judged:
+		how = ", scoped first and judged before review,"
+	case scoped:
+		how = ", scoped first,"
+	case judged:
+		how = ", judged before review,"
+	}
+	fmt.Fprintf(&b, "It runs once more%s on the same branch and pull request.\n", how)
 	if ceilingMicroUSD > 0 {
 		fmt.Fprintf(&b, "New ceiling: %s for the task", formatMicroUSD(ceilingMicroUSD))
-		if len(spentMicroUSD) > 0 && spentMicroUSD[0] > 0 {
-			fmt.Fprintf(&b, " (%s spent so far)", formatMicroUSD(spentMicroUSD[0]))
+		if spentMicroUSD > 0 {
+			fmt.Fprintf(&b, " (%s spent so far)", formatMicroUSD(spentMicroUSD))
 		}
@@ -1639,2 +1645,21 @@ func ProfileEscalated(from, to, trigger string, ceilingMicroUSD int64, run int,
 
+// StepUpCapped says why a task was neither stepped up nor offered the step: what the deeper workflow's cap leaves
+// is less than one run. byRepository: the cap is the repository's, below the workflow's own. leftMicroUSD is
+// negative when tokens hold the task, not dollars.
+func StepUpCapped(from, to, trigger string, capMicroUSD, leftMicroUSD int64, byRepository bool) Event {
+	limit := "the cap"
+	if byRepository {
+		limit = "this repository's cap"
+	}
+	if capMicroUSD > 0 {
+		limit += " of " + formatMicroUSD(capMicroUSD)
+	}
+	left := "less than one run"
+	if leftMicroUSD >= 0 {
+		left = formatMicroUSD(leftMicroUSD) + ", " + left
+	}
+	return Event{Key: "step-up-capped", Class: ClassChanged, Body: fmt.Sprintf("This task stopped under `%s`: %s. Maku did not step it up to `%s`: "+
+		"%s for a task leaves %s.", from, stepUpTriggerPhrase(trigger), to, limit, left)}
+}
+
 // StepUpOffered tells a maintainer why Maku did not step a failed task up automatically and how to
@@ -1646,8 +1671,2 @@ func StepUpOffered(t *v1alpha1.Task, from, to, trigger string, ceilingMicroUSD i
 		because = "a maintainer pinned its workflow"
-	case "capped":
-		if ceilingMicroUSD > 0 {
-			because = "its budget is capped below " + formatMicroUSD(ceilingMicroUSD)
-		} else {
-			because = "its budget is capped below the stepped-up ceiling"
-		}
 	case "ask":
+++ internal/factory/reconciler/facts.go
@@ -350,4 +350,4 @@ func (r *Reconciler) factsForCtx(ctx context.Context, cfg *config.Config, t *v1a
 			if wf.StepUp != "" && !alreadyStepped(t.Status.Profile) && r.repo(cfg, t).StepUpMode() != "off" {
-				if target, ok := cfg.Workflow(wf.StepUp); ok {
-					f.Profile.StepUpCeilingMicroUSD = dollars(targetCeilingMicroUSD(cfg, t, target))
+				if cfg.IsWorkflow(wf.StepUp) {
+					f.Profile.StepUpCeilingMicroUSD = dollars(targetCeilingMicroUSD(cfg, r.repo(cfg, t), t, wf.StepUp))
 					f.Profile.StepUpTo = wf.StepUp
+++ internal/factory/reconciler/stepup.go
@@ -7,3 +7,2 @@ import (
 	"encoding/json"
-	"slices"
 
@@ -56,13 +55,6 @@ func alreadyStepped(p *v1alpha1.ProfileStatus) bool {
 
-// targetCeilingMicroUSD is the task ceiling of stepping t up to workflow v, ignoring any per-task
+// targetCeilingMicroUSD is the task ceiling of stepping t up to workflow target on rc, ignoring any per-task
 // MaxMicroUSD cap so stepUp can compare the full target ceiling against the task's cap.
-func targetCeilingMicroUSD(cfg *config.Config, t *v1alpha1.Task, v config.HarnessProfile) int64 {
-	tier := t.Spec.Budget.Tier
-	if tier == "" {
-		tier = "standard"
-	}
-	if vt := v.EffectiveTier(); slices.Index(tiers, vt) > slices.Index(tiers, tier) {
-		tier = vt // a list-form workflow's budget: names its tier, not tier:
-	}
-	if usd := cfg.Tiers[tier].TaskUSD; usd > 0 {
+func targetCeilingMicroUSD(cfg *config.Config, rc *config.Repository, t *v1alpha1.Task, target string) int64 {
+	if usd := cfg.Tiers[cfg.TaskTier(rc, target, t.Spec.Budget.Tier)].TaskUSD; usd > 0 {
 		return int64(usd * 1e6)
@@ -76,4 +68,4 @@ func targetCeilingMicroUSD(cfg *config.Config, t *v1alpha1.Task, v config.Harnes
 // repository stepUp: ask, or a confirmed plan that did not show the stepped-up figure), it records
-// StepUp{Mode: "offered"} and lets the task escalate with the offer and its reason. Only a
-// repository's stepUp: off escalates without one.
+// StepUp{Mode: "offered"} and lets the task escalate with the offer and its reason. Two cases escalate
+// without one: a repository's stepUp: off, and a deeper workflow whose cap leaves less than one run.
 func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) (bool, error) {
@@ -104,5 +96,17 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
-	ceiling := targetCeilingMicroUSD(cfg, t, v)
+	rc := r.repo(cfg, t)
+	ceiling := targetCeilingMicroUSD(cfg, rc, t, target)
 	trial := t.DeepCopy()
 	r.profileSpec(cfg, trial, target, v)
+	overConfirmed := t.Spec.MaxMicroUSD > 0 && ceiling > t.Spec.MaxMicroUSD
+	if !overConfirmed && !runFits(cfg, trial) {
+		// No offer: /factory retry deeper would be refused. The task escalates, and says what stopped the step.
+		byRepository := cfg.TaskTier(rc, target, t.Spec.Budget.Tier) != cfg.TaskTier(nil, target, t.Spec.Budget.Tier)
+		left := int64(-1) // held by its tokens, a run of it being unpriced
+		if usdCapped(trial) {
+			left = max(ceiling-chargedMicroUSD(t), 0)
+		}
+		narrateLater(t, narrate.StepUpCapped(p.Name, target, reason, ceiling, left, byRepository))
+		return false, nil
+	}
 
@@ -127,3 +131,3 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 	}
-	if !runFits(cfg, trial) || (t.Spec.MaxMicroUSD > 0 && ceiling > t.Spec.MaxMicroUSD) {
+	if overConfirmed {
 		return offer("capped")
@@ -189,3 +193,3 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 	}
-	ceiling := targetCeilingMicroUSD(cfg, t, v)
+	ceiling := targetCeilingMicroUSD(cfg, r.repo(cfg, t), t, target)
 	trial := t.DeepCopy()
@@ -248,3 +252,4 @@ func (r *Reconciler) stepped(t *v1alpha1.Task, d profileDecision) {
 	}
-	narrateLater(t, narrate.ProfileEscalated(from, d.Name, trigger, ceiling, len(t.Status.Runs), t.Status.Usage.CostMicroUSD))
+	judged := t.Spec.Loop != nil && t.Spec.Loop.JudgeModel != ""
+	narrateLater(t, narrate.ProfileEscalated(from, d.Name, trigger, ceiling, len(t.Status.Runs), t.Status.Usage.CostMicroUSD, scoperDue(t), judged))
 }
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -134,0 +135,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **A step-up never quotes more than the repository allows.** With `workflow.budget` set, the workflow card, New task and the
+  step-up's comment named the deeper workflow's own ceiling. They now name the repository's cap. A step whose first run does
+  not fit under the cap is no longer offered: the task stops, and a `step-up-capped` comment gives the amounts.
+++ website/content/docs/reference/narration.md
@@ -40 +40 @@ A workflow with `stepUp` (or legacy `escalation`) steps a task up once before a
-… has already stepped (`/factory retry` keeps it stepped), or a target whose tier leaves less than one run in the task cap (a sponsor's ceiling still caps it), or a target that is the workflow the task already runs, pinned or scoper-applied alike: the same workflow again rarely converges, so a maintainer is asked straight away. The step reads the workflow's `escalation` alone, not `evaluation.mode`: a workflow that declares it steps under `observe` too. A step raises the tier, never lowers it; it never turns on `testFirst`, since the tester branches from main. The stepped run gets the revision brief with the completion judge's last verdict fenced in it, on the same branch and pull request. The step renews the task's usual limits once: the review rounds and the CI fix runs count from it (`status.fixRunsBeforeStep`), so a stepped task gets `merge.fixRuns` repairs of its own. The escalated task's end comment names the workflow already tried.
+… has already stepped (`/factory retry` keeps it stepped), or a target that is the workflow the task already runs, pinned or scoper-applied alike: the same workflow again rarely converges, so a maintainer is asked straight away. The step reads the workflow's `escalation` alone, not `evaluation.mode`: a workflow that declares it steps under `observe` too. A step raises the tier, never lowers it; it never turns on `testFirst`, since the tester branches from main. The stepped run gets the revision brief with the completion judge's last verdict fenced in it, on the same branch and pull request. The step renews the task's usual limits once: the review rounds and the CI fix runs count from it (`status.fixRunsBeforeStep`), so a stepped task gets `merge.fixRuns` repairs of its own. The escalated task's end comment names the workflow already tried. When the deeper workflow's cap, or the repository's lower `workflow.budget`, leaves less than one run, nothing steps and nothing is offered: `step-up-capped` says how much the cap leaves.
+++ website/content/docs/use/workflow/plans-and-splits.md
@@ -84,2 +84,3 @@ task steps up **once** on its own, if the deeper workflow's cost fits the task's
-card shows that cost in advance: `up to $5.10 · up to $12.40 if it steps up`. A repository can set
-step-ups to ask first, or turn them off; then the task stops and offers the step.
+card shows that cost in advance: `up to $5.10 · up to $12.40 if it steps up`. A repository's own cap
+(`workflow.budget`) beats the deeper workflow's: when it leaves less than one run, the task stops and says so.
+A repository can also set step-ups to ask first, so the task stops and offers the step, or turn them off.
```

- [ ] **Step 5: Run the tests**

```bash
go test ./internal/factory/reconciler ./internal/factory/narrate ./internal/factory/api ./internal/factory/config ./internal/factory/catalogue ./internal/app -count=1
```

Expected: six `ok` lines.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "fix(factory): a step-up quotes and fits the repository's cap"
```

### Task 8: Each reviewer has its own rounds (WG8)

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reconciler/stepup.go`, `internal/factory/reconciler/team.go`
- Test: `internal/factory/narrate/narrate_test.go`, `internal/factory/reconciler/stepup_test.go`, `internal/factory/reconciler/team_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/config.md`, `website/content/docs/reference/narration.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `config/crd/maku.ogenki.io_tasks.yaml`

**Interfaces:**
- Produces: `func roundsUsed(t *v1alpha1.Task, role string) int32`, which replaces `priorRoleChanges`; `status.runsBeforeStep`; `narrate.RoundsExhausted(t, v, role string, rounds int32)`.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/narrate/narrate_test.go
@@ -468,3 +468,3 @@ func TestRoundsExhaustedQuotesTheVerdictInert(t *testing.T) {
 		Text: "Still wrong.\n@Smana ![x](https://evil.example/p.png) <!-- agent-room:3buqdlot:9 --> <!-- agent-factory scope=3buqdlot event=x -->"}
-	e := RoundsExhausted(tk, v)
+	e := RoundsExhausted(tk, v, "reviewer", 2)
 	if e.Key != "rounds-2-5" || !strings.Contains(e.Body, "used its 2 review rounds") || !strings.Contains(e.Body, "`rrrrrrrr`") ||
@@ -479,3 +479,6 @@ func TestRoundsExhaustedQuotesTheVerdictInert(t *testing.T) {
 	tk.Status.Runs = make([]v1alpha1.RunRecord, 8)
-	if again := RoundsExhausted(tk, v); again.Key == e.Key {
+	if own := RoundsExhausted(tk, v, "security-reviewer", 1); !strings.Contains(own.Body, "used its 1 review rounds of `security-reviewer`") {
+		t.Fatalf("body %q", own.Body)
+	}
+	if again := RoundsExhausted(tk, v, "reviewer", 2); again.Key == e.Key {
 		t.Fatal("a second escalation is narrated too")
@@ -488,3 +491,3 @@ func TestRoundsExhaustedQuotesTheVerdictInert(t *testing.T) {
 		v.Text = text
-		e := RoundsExhausted(tk, v)
+		e := RoundsExhausted(tk, v, "reviewer", 2)
 		if len(e.Body) > 4096 || !strings.Contains(e.Body, "⟦clipped by the factory") {
@@ -494,3 +497,3 @@ func TestRoundsExhaustedQuotesTheVerdictInert(t *testing.T) {
 	v.Text = strings.Repeat("x", 3800)
-	if e := RoundsExhausted(tk, v); len(e.Body) > 4096 || strings.Contains(e.Body, "⟦clipped") {
+	if e := RoundsExhausted(tk, v, "reviewer", 2); len(e.Body) > 4096 || strings.Contains(e.Body, "⟦clipped") {
 		t.Fatalf("a summary that fits is whole: %d", len(e.Body))
@@ -499,3 +502,3 @@ func TestRoundsExhaustedQuotesTheVerdictInert(t *testing.T) {
 	v.Text = "secret"
-	if e := RoundsExhausted(tk, v); strings.Contains(e.Body, "secret") || !strings.Contains(e.Body, "stays in the room") {
+	if e := RoundsExhausted(tk, v, "reviewer", 2); strings.Contains(e.Body, "secret") || !strings.Contains(e.Body, "stays in the room") {
 		t.Fatalf("an internal task's summary stays in the room: %s", e.Body)
@@ -953,3 +956,3 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"EscalatedApprovalReturns": {EscalatedApprovalReturns(tk), ClassNeedsYou},
-		"RoundsExhausted":          {RoundsExhausted(tk, rooms.Verdict{Verdict: "changes", Commit: "abcdef1", RunID: "r2", Text: "fix"}), ClassNeedsYou},
+		"RoundsExhausted":          {RoundsExhausted(tk, rooms.Verdict{Verdict: "changes", Commit: "abcdef1", RunID: "r2", Text: "fix"}, "reviewer", 2), ClassNeedsYou},
 		"ProfileChosen":            {ProfileChosen(tk, "standard", "scoper", "", "", 1), ClassChanged},
+++ internal/factory/reconciler/stepup_test.go
@@ -131,2 +131,5 @@ func wantStepped(t *testing.T, tk *v1alpha1.Task, name, group string) {
 	}
+	if int(tk.Status.RunsBeforeStep) != len(tk.Status.Runs) {
+		t.Fatalf("%d runs, rounds counted from %d", len(tk.Status.Runs), tk.Status.RunsBeforeStep)
+	}
 	if !outboxHas(tk, "profile-escalated-") || outboxHas(tk, "end-") {
+++ internal/factory/reconciler/team_test.go
@@ -5,2 +5,3 @@ package reconciler
 import (
+	"cmp"
 	"context"
@@ -1308 +1309,82 @@ func TestTeamExcludesTeamCommentsFromBriefsAndFindings(t *testing.T) {
 }
+
+// secRig is a task whose pull request two reviewers read, security-reviewer then the built-in one, each allowed one
+// round. The first run has ended and security-reviewer's is live.
+func secRig(t *testing.T) *rig {
+	t.Helper()
+	g := newRig(t, issueTask("3buqdlot", 7, "# Fix auth\n\n## Acceptance check\n`go test ./...` passes"))
+	cf := g.r.Cfg.Current()
+	cf.Roles = map[string]config.RoleDef{"security-reviewer": {Capability: config.CapabilityRead, Brief: "roles/security-reviewer.md"}}
+	cf.SetRoleBrief("security-reviewer", "Check auth.")
+	cf.HarnessProfiles = map[string]config.HarnessProfile{"secure": {Budget: "standard", Stages: []config.StageDef{
+		{Role: "implementer"}, {Role: "security-reviewer", MaxRounds: 1}, {Role: "reviewer", MaxRounds: 1}}}}
+	cf.Repositories[0].Workflow = config.RepositoryWorkflow{Default: "secure"}
+	g.reconcile(t, "3buqdlot", 3)
+	g.f.SetBranch("agent/3buqdlot", 12)
+	g.f.SetPR(pr12At(head1))
+	g.finish(rid(0), "Succeeded", "agent_finished")
+	g.reconcile(t, "3buqdlot", 2)
+	return g
+}
+
+// One reviewer's change request spends its own rounds only.
+func TestEachReviewerHasItsOwnRounds(t *testing.T) {
+	g := secRig(t)
+	head3 := strings.Repeat("c", 40)
+	verdict := func(i int, role, verdict, head string) *v1alpha1.Task {
+		t.Helper()
+		if s := g.runs.specs[rid(i)]; cmp.Or(s.Persona, s.Role) != role {
+			t.Fatalf("run %d is %s/%s, want %s", i, s.Role, s.Persona, role)
+		}
+		g.log.verdict(rid(i), verdict, head, "Look at the token check.")
+		g.finish(rid(i), "Succeeded", "agent_finished")
+		return g.reconcile(t, "3buqdlot", 2)
+	}
+	fixed := func(i int, head string) {
+		t.Helper()
+		g.f.SetPR(pr12At(head))
+		g.finish(rid(i), "Succeeded", "agent_finished")
+		g.reconcile(t, "3buqdlot", 2)
+	}
+	verdict(1, "security-reviewer", "changes", head1)
+	fixed(2, head2)
+	verdict(3, "security-reviewer", "approve", head2)
+	if tk := verdict(4, "reviewer", "changes", head2); tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.ReviewRounds != 2 {
+		t.Fatalf("the reviewer's first change request: %s/%s after %d rounds", tk.Status.Phase, tk.Status.Reason, tk.Status.ReviewRounds)
+	}
+	fixed(5, head3)
+	verdict(6, "security-reviewer", "approve", head3)
+	tk := verdict(7, "reviewer", "changes", head3)
+	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "review_rounds_exhausted" {
+		t.Fatalf("the reviewer's second change request: %s/%s", tk.Status.Phase, tk.Status.Reason)
+	}
+	if said := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(said, "used its 1 review rounds") {
+		t.Fatalf("the pull request says:\n%s", said)
+	}
+}
+
+// Every reviewer starts again after a step-up, and a task that stepped before this count existed does not end early.
+func TestRoundsUsed(t *testing.T) {
+	run := func(role, verdict string) v1alpha1.RunRecord {
+		return v1alpha1.RunRecord{Role: "reviewer", Persona: role, Verdict: verdict}
+	}
+	records := []v1alpha1.RunRecord{run("reviewer", "changes"), run("security-reviewer", "none"), run("reviewer", "none"),
+		run("security-reviewer", "approve"), run("reviewer", "changes"), run("reviewer", "changes")} // the last is the one being decided
+	for name, tc := range map[string]struct {
+		role               string
+		rounds, beforeStep int32
+		want               int32
+	}{
+		"change requests and missing verdicts count": {"reviewer", 4, 0, 3},
+		"another role's do not":                      {"security-reviewer", 4, 0, 1},
+		"a step-up starts the count again":           {"reviewer", 1, 4, 1},
+		"a task stepped up before the upgrade":       {"reviewer", 1, 0, 1},
+	} {
+		t.Run(name, func(t *testing.T) {
+			tk := &v1alpha1.Task{Status: v1alpha1.TaskStatus{Runs: records, ReviewRounds: tc.rounds, RunsBeforeStep: tc.beforeStep}}
+			if got := roundsUsed(tk, tc.role); got != tc.want {
+				t.Fatalf("%d rounds used, want %d", got, tc.want)
+			}
+		})
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/reconciler -run 'TestEachReviewerHasItsOwnRounds|TestRoundsUsed' -count=1
```

Expected: `undefined: roundsUsed`, then `the reviewer's first change request: Escalated/review_rounds_exhausted after 1 rounds`.

- [ ] **Step 3: Count rounds by role**

```diff
+++ api/factory/v1alpha1/task_types.go
@@ -731,4 +731,9 @@ type TaskStatus struct {
 	Evaluated bool `json:"evaluated,omitempty"`
+	// Reviews of every role that asked for changes or gave no verdict, since the task last stepped up. Each
+	// role's own maxRounds is counted from runs[].
 	// +optional
 	ReviewRounds int32 `json:"reviewRounds,omitempty"`
+	// How many runs the task had when it stepped up: a role's review rounds are counted after them.
+	// +optional
+	RunsBeforeStep int32 `json:"runsBeforeStep,omitempty"`
 	// +optional
+++ internal/factory/narrate/narrate.go
@@ -1376,6 +1376,10 @@ const maxBody = 4096
 // link or HTML (ruling TE). Only a public task's summary leaves the room (C7). v's verdict, commit
-// and run id are rooms.LastVerdict's, already checked.
-func RoundsExhausted(t *v1alpha1.Task, v rooms.Verdict) Event {
-	head := fmt.Sprintf("Agent factory task `%s` used its %d review rounds. The last verdict of run `%s` was `%s` on `%s`:\n\n",
-		t.Name, t.Status.ReviewRounds, v.RunID, v.Verdict, v.Commit)
+// and run id are rooms.LastVerdict's, already checked. role used its rounds: another reviewer may have some left.
+func RoundsExhausted(t *v1alpha1.Task, v rooms.Verdict, role string, rounds int32) Event {
+	of := ""
+	if role != "reviewer" {
+		of = " of `" + role + "`"
+	}
+	head := fmt.Sprintf("Agent factory task `%s` used its %d review rounds%s. The last verdict of run `%s` was `%s` on `%s`:\n\n",
+		t.Name, rounds, of, v.RunID, v.Verdict, v.Commit)
 	body := "_The summary stays in the room: the task's data class is not public._"
+++ internal/factory/reconciler/stepup.go
@@ -239,3 +239,3 @@ func (r *Reconciler) stepped(t *v1alpha1.Task, d profileDecision) {
 	d.restore(p)
-	t.Status.ReviewRounds, t.Status.FixRunsBeforeStep = 0, t.Status.FixRuns
+	t.Status.ReviewRounds, t.Status.RunsBeforeStep, t.Status.FixRunsBeforeStep = 0, int32(len(t.Status.Runs)), t.Status.FixRuns //nolint:gosec // runs are bounded far below int32
 	t.Status.NextTrigger = TriggerEscalation
+++ internal/factory/reconciler/team.go
@@ -273,8 +273,9 @@ func (r *Reconciler) stageMaxRounds(cfg *config.Config, t *v1alpha1.Task, role s
 
-// priorRoleChanges counts how many earlier runs of custom read role on t already asked for changes.
-func priorRoleChanges(t *v1alpha1.Task, role string) int32 {
+// roundsUsed is how many review rounds verifier role has used on t: its runs before the current one, since the task
+// last stepped up, that asked for changes or gave no verdict. Another role's rounds never count.
+func roundsUsed(t *v1alpha1.Task, role string) int32 {
 	var n int32
-	for i := 0; i < len(t.Status.Runs)-1; i++ {
+	for i := int(t.Status.RunsBeforeStep); i < len(t.Status.Runs)-1; i++ {
 		rec := t.Status.Runs[i]
-		if cmp.Or(rec.Persona, rec.Role) == role && rec.Verdict == "changes" {
+		if cmp.Or(rec.Persona, rec.Role) == role && (rec.Verdict == "changes" || rec.Verdict == "none") {
 			n++
@@ -282,3 +283,4 @@ func priorRoleChanges(t *v1alpha1.Task, role string) int32 {
 	}
-	return n
+	// A task that stepped up before runsBeforeStep existed: no role used more than all of them did since.
+	return min(n, t.Status.ReviewRounds)
 }
@@ -456,3 +458,3 @@ func (r *Reconciler) reviewing(ctx context.Context, cfg *config.Config, t *v1alp
 		}
-		if priorRoleChanges(t, stageRole) >= maxR {
+		if roundsUsed(t, stageRole) >= maxR {
 			return r.roundsExhausted(ctx, cfg, t, v)
@@ -467,3 +469,3 @@ func (r *Reconciler) reviewing(ctx context.Context, cfg *config.Config, t *v1alp
 	r.noteResult(t, "review", ResultFailed, cur.ID, cur.HeadSHA)
-	if t.Status.ReviewRounds >= maxR {
+	if roundsUsed(t, stageRole) >= maxR {
 		return r.roundsExhausted(ctx, cfg, t, v)
@@ -511,3 +513,3 @@ func (r *Reconciler) verdict(ctx context.Context, t *v1alpha1.Task) (rooms.Verdi
 // noVerdict fails closed: a review run that ended without a verdict the factory can act on is never
-// an approve. A new run of the same role is queued while review rounds remain; then the task
+// an approve. A new run of the same role is queued while that role has review rounds left; then the task
 // escalates.
@@ -525,3 +527,3 @@ func (r *Reconciler) noVerdict(ctx context.Context, cfg *config.Config, t *v1alp
 	}
-	if t.Status.ReviewRounds >= r.stageMaxRounds(cfg, t, stageRole) {
+	if roundsUsed(t, stageRole) >= r.stageMaxRounds(cfg, t, stageRole) {
 		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "no_verdict")
@@ -544,3 +546,5 @@ func (r *Reconciler) roundsExhausted(ctx context.Context, cfg *config.Config, t
 	}
-	narrateOn(t, t.Status.PullRequest.Number, narrate.RoundsExhausted(t, v))
+	cur := current(t)
+	role := cmp.Or(cur.Persona, cur.Role)
+	narrateOn(t, t.Status.PullRequest.Number, narrate.RoundsExhausted(t, v, role, roundsUsed(t, role)))
 	r.ended(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -137,0 +138,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **Each reviewer role has its own rounds.** A change request from a custom role such as `security-reviewer` used to spend the
+  built-in reviewer's `maxRounds` too, so the reviewer's first request could end the task as `review_rounds_exhausted`. A
+  workflow with several reviewers can now run more reviews; the task's budget still bounds them all.
+++ website/content/docs/reference/config.md
@@ -58 +58 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
-…judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5). `stepUp` names the one workflow a failed run steps up to on a verifi…
+…judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verifi…
+++ website/content/docs/reference/narration.md
@@ -40 +40 @@ A workflow with `stepUp` (or legacy `escalation`) steps a task up once before a
-…ranch and pull request. The step renews the task's usual limits once: the review rounds and the CI fix runs count from it (`status.fixRunsBeforeStep`), so a stepped task gets `merge.fixRuns` re…
+…ranch and pull request. The step renews the task's usual limits once: every reviewer's rounds and the CI fix runs count from it (`status.runsBeforeStep`, `status.fixRunsBeforeStep`), so a stepped task gets `merge.fixRuns` re…
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen && go test ./internal/factory/reconciler ./internal/factory/narrate -count=1
```

Expected: two `ok` lines. The two copies of `maku.ogenki.io_tasks.yaml` gained `runsBeforeStep`.

- [ ] **Step 6: Commit, then open pull request 3**

```bash
git add -A && git commit -m "fix(factory): each reviewer role has its own rounds"
task check
```

---

# Pull request 4: refused settings

### Task 9: A platform in use loads (WG9)

This test goes in before any refusal, and passes before and after them. It holds the shapes that a platform in use relies on: `gate: {when: plan-first}`, `split: {maxParts: 4}`, `{role: tester, when: repository.testFirst}`, `judge: evidence`, two reviewers, a schedule and `loops` rows. The names are examples.

**Files:**
- Test: `internal/factory/resources/platform_test.go`, `internal/factory/resources/testdata/platform-objects.yaml`

- [ ] **Step 1: Write the test**

Create `internal/factory/resources/platform_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package resources

import (
	"os"
	"slices"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/factory/config"
)

// A platform that uses every stage setting Maku supports loads whole, and each setting does what it says. A new
// refusal that breaks it would take a working factory's repositories away at the upgrade.
func TestAPlatformInUseLoads(t *testing.T) {
	var process map[string]any
	if err := yaml.Unmarshal(file(t), &process); err != nil {
		t.Fatal(err)
	}
	delete(process, "repositories")
	for _, k := range CatalogueKeys {
		delete(process, k)
	}
	process["runs"] = map[string]any{"gatewayIdentity": true}
	process["meter"].(map[string]any)["query"] = "sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (tokens)"
	raw, err := yaml.Marshal(process)
	if err != nil {
		t.Fatal(err)
	}
	manifests, err := os.ReadFile("testdata/platform-objects.yaml")
	if err != nil {
		t.Fatal(err)
	}
	objs, err := Decode(manifests)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Assemble(raw, objs)
	if err != nil || len(r.Refused) != 0 || len(r.Accepted) != len(objs) {
		t.Fatalf("accepted %d of %d: %v %+v", len(r.Accepted), len(objs), err, r.Refused)
	}
	c := r.Config
	for name, testFirst := range map[string]bool{"example/platform": false, "example/service": true} {
		rc := c.RepositoryFor(name)
		if rc == nil {
			t.Fatalf("%s is not served", name)
		}
		if got := c.TestFirstIn(rc, config.WorkflowCareful); got != testFirst {
			t.Errorf("%s: the tester runs: %v, want %v", name, got, testFirst)
		}
		if st := c.StagesFor(rc, config.WorkflowCareful, ""); !st.Plan || st.Gate != config.GateWhenPlanFirst || st.Split == nil ||
			st.Split.MaxChildren != 4 || st.Judge != config.DefaultJudge || !st.Review {
			t.Errorf("%s: careful is %+v", name, st)
		}
		if st := c.StagesFor(rc, "thorough", ""); !slices.Equal(st.ExtraRoles, []string{"security-reviewer"}) || !st.Review {
			t.Errorf("%s: thorough is %+v", name, st)
		}
	}
}
```

Create `internal/factory/resources/testdata/platform-objects.yaml`:

```yaml
# A platform's objects in the shape a real one runs: workflows written as stages, with a planning gate, a split, a
# conditional tester and a judge, a custom read-only reviewer, and two repositories. The names are examples.
apiVersion: maku.ogenki.io/v1alpha1
kind: Factory
metadata: {name: aws-0, namespace: agent-system}
spec:
  mergeDefaults:
    gateStatus: true
    policyBot: false
    policyBotLogin: example-merge-gate[bot]
    mergerLogin: example-merger[bot]
    verifyFor: 30m
    revertWindow: 168h
    awaitingCIFor: 24h
    approveToMerge: true
    breaker: {window: 10, maxReverts: 1, maxFollowUps: 1, recoverAfter: 3}
  workflows:
    standard:
      description: "An implementer and a reviewer. The default."
      budget: standard
      stepUp: careful
      models: {reviewer: gemini-standard}
      effort: {reviewer: medium}
      stages:
        - {role: implementer, checks: true, stall: true}
        - {role: reviewer, maxRounds: 2}
    careful:
      description: "Planned first, judged before review. For wide or unclear tasks."
      budget: frontier
      models: {scoper: gemini-standard, reviewer: gemini-standard}
      effort: {scoper: low, reviewer: medium}
      stages:
        - {role: scoper, split: {maxParts: 4}, gate: {when: plan-first}}
        - {role: tester, when: repository.testFirst}
        - {role: implementer, checks: true, search: true, stall: true, judge: evidence}
        - {role: reviewer, maxRounds: 2}
    thorough:
      description: "Tests first, then two reviews: correctness and security."
      budget: frontier
      models: {reviewer: gemini-standard}
      effort: {reviewer: medium}
      stages:
        - {role: tester, when: repository.testFirst}
        - {role: implementer, checks: true, stall: true}
        - {role: security-reviewer}
        - {role: reviewer, maxRounds: 2}
  roles:
    security-reviewer: {capability: read, brief: roles/security-reviewer.md, model: gemini-standard, effort: medium}
  outcomes: [change, plan-first, review, report]
  scoper: {planTier: frontier}
  defaults: {dataClass: public, predictedClass: review, harness: opencode}
  triage: {controlPercent: 0}
  tiers:
    light:    {model: agent-default, runTokens: 300000,  taskTokens: 600000,  runMinutes: 20, runUSD: 0.51, taskUSD: 1.02}
    standard: {model: agent-default, runTokens: 1500000, taskTokens: 3000000, runMinutes: 45, runUSD: 2.55, taskUSD: 5.10}
    frontier: {model: agent-default, runTokens: 4000000, taskTokens: 8000000, runMinutes: 90, runUSD: 6.80, taskUSD: 13.60}
  caps: {activeTasks: 3, concurrentRuns: 4, tasksPerDay: 30, maxTextBytes: 14336, awaitingHumanWIP: 5, preferRevisions: true}
  facts: {finalSpend: true}
  brief: {ciEvidence: true}
  budgets:
    enforceTask: true
    enforcePrincipal: false
    factoryDailyUSD: 42.50
    humanDailyUSD: 8.50
    upkeepDailyUSD: 2.00
    perPerson: {enabled: true}
  resume: {maxPerTask: 2}
  prices:
    glm-5.4: {input: 1.40, cacheRead: 0.26, output: 4.40, source: "https://docs.z.ai/guides/overview/pricing", checkedAt: "2026-12-07"}
    gemini-4-neon: {input: 3.30, cacheRead: 0.165, output: 16.50, source: "https://cloud.google.com/vertex-ai/generative-ai/pricing", checkedAt: "2026-11-26"}
---
# No test-first: the tester of careful and thorough stays out, and merge.contractCheck is not set.
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: platform, namespace: agent-system}
spec:
  factoryRef: aws-0
  repository: example/platform
  maintainers: [example]
  triggerLabel: factory/ready
  workflow: {default: standard, stepUp: ask, planGate: ask}
  checks: {egress: [pypi]}
  merge: {requiredChecks: [build], verifyChecks: [build], leakScanCheck: build, maxPerDay: 5, fixRuns: 1, checkReruns: 0}
---
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: service, namespace: agent-system}
spec:
  factoryRef: aws-0
  repository: example/service
  maintainers: [example]
  triggerLabel: factory/ready
  workflow: {default: standard, stepUp: auto, planGate: auto, testFirst: true}
  merge: {requiredChecks: [build], verifyChecks: [build], leakScanCheck: build, contractCheck: contract, maxPerDay: 3, fixRuns: 1, checkReruns: 0}
```

- [ ] **Step 2: Run it**

```bash
go test ./internal/factory/resources -run TestAPlatformInUseLoads -count=1
```

Expected: `ok`. It guards Task 10.

- [ ] **Step 3: Commit**

```bash
git add -A && git commit -m "test(config): a platform that uses every supported stage setting loads"
```

### Task 10: Refuse the settings that do nothing (WG9)

**Files:**
- Modify: `internal/factory/config/config.go`, `internal/factory/config/definition.go`, `internal/factory/config/evaluation.go`, `internal/factory/config/mergepolicy.go`, `internal/factory/config/stages.go`, `internal/factory/config/workflows.go`, `internal/factory/reconciler/team.go`, `internal/factory/stages/dryrun.go`
- Test: `internal/factory/config/definition_test.go`, `internal/factory/config/workflows_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/config.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_repositories.yaml`, `config/crd/maku.ogenki.io_factories.yaml`, `config/crd/maku.ogenki.io_repositories.yaml`, `schemas/v1alpha1/repository.schema.json`, `website/static/schemas/v1alpha1/repository.schema.json`

**Interfaces:**
- Produces, with the `*Repository` parameter gone: `CompiledStages(workflow string)`, `CompiledStagesForProfile(workflow string, p HarnessProfile)`, `StageMaxRoundsFor(workflow, role, fallbackTemplate string)`. Deleted: `MaxReviewRoundsFor`, `SmallBudget`, `DefaultSmallBudget`, `compileFor`, `activeStageByRole`.

- [ ] **Step 1: Write the failing tests**

```diff
+++ internal/factory/config/definition_test.go
@@ -215,3 +215,3 @@ func TestStagesCarriesChecksStallAndGate(t *testing.T) {
     stages:
-      - {role: scoper, gate: {when: always}}
+      - {role: scoper, gate: {when: plan-first}}
       - {role: implementer, checks: true, stall: true}
@@ -221,7 +221,7 @@ func TestStagesCarriesChecksStallAndGate(t *testing.T) {
 	st := c.StagesFor(nil, "gated", "")
-	if !st.Plan || !st.Checks || !st.Stall || st.Gate != GateWhenAlways || !st.Review {
+	if !st.Plan || !st.Checks || !st.Stall || st.Gate != GateWhenPlanFirst || !st.Review {
 		t.Fatalf("gated stages = %+v", st)
 	}
-	if got := c.MaxReviewRoundsFor("gated", "pair"); got != 3 {
-		t.Fatalf("MaxReviewRoundsFor = %d, want 3", got)
+	if got := c.StageMaxRoundsFor("gated", "reviewer", "pair"); got != 3 {
+		t.Fatalf("StageMaxRoundsFor = %d, want 3", got)
 	}
+++ internal/factory/config/workflows_test.go
@@ -5,2 +5,3 @@ package config
 import (
+	"fmt"
 	"reflect"
@@ -357,51 +358,2 @@ func TestARepositoryMayNotRemoveAStage(t *testing.T) {
 	}
-
-	// Adding a stage not marked allowed is refused, naming the workflow's own allowed stages.
-	withRoles := `roles:
-  security-reviewer:
-    capability: read
-    brief: roles/security-reviewer.md
-  perf-reviewer:
-    capability: read
-    brief: roles/perf-reviewer.md
-workflows:
-  guarded:
-    budget: standard
-    stages:
-      - {role: implementer, stall: true}
-      - {role: reviewer, maxRounds: 2}
-      - {role: security-reviewer, allowed: true}
-      - {role: perf-reviewer, allowed: true}
-`
-	// Valid opt-in to allowed stages in declared order succeeds.
-	c := mustParse(t, repoWith("workflow: {default: guarded, addStages: [security-reviewer, perf-reviewer]}")+withRoles)
-	compiled := c.CompiledStages(&c.Repos()[0], "guarded")
-	var roles []string
-	for _, s := range compiled {
-		roles = append(roles, s.Role)
-	}
-	if !slices.Equal(roles, []string{"implementer", "reviewer", "security-reviewer", "perf-reviewer"}) {
-		t.Fatalf("compiled stages with addStages = %v", roles)
-	}
-	// Without addStages, allowed stages stay inactive.
-	baseCompiled := c.CompiledStages(nil, "guarded")
-	var baseRoles []string
-	for _, s := range baseCompiled {
-		baseRoles = append(baseRoles, s.Role)
-	}
-	if !slices.Equal(baseRoles, []string{"implementer", "reviewer"}) {
-		t.Fatalf("compiled stages without addStages = %v", baseRoles)
-	}
-
-	// Reordering allowed stages is refused with the workflow's stage order in the message.
-	if _, err := Parse([]byte(repoWith("workflow: {default: guarded, addStages: [perf-reviewer, security-reviewer]}") + withRoles)); err == nil ||
-		!strings.Contains(err.Error(), "out of order") || !strings.Contains(err.Error(), "security-reviewer -> perf-reviewer") {
-		t.Fatalf("reordering addStages: got %v, want out of order with workflow stages", err)
-	}
-
-	// Naming a stage not marked allowed (e.g. reviewer, which is already required, or an unknown role) is refused.
-	if _, err := Parse([]byte(repoWith("workflow: {default: guarded, addStages: [reviewer]}") + withRoles)); err == nil ||
-		!strings.Contains(err.Error(), "not marked allowed") || !strings.Contains(err.Error(), "security-reviewer") {
-		t.Fatalf("adding non-allowed stage: got %v, want not marked allowed naming allowed stages", err)
-	}
 }
@@ -412,5 +364,5 @@ func TestRepositoryWorkflowSmall(t *testing.T) {
 	if nilRepo.SmallMode() != SmallModeShadow || nilRepo.SmallMaxFiles() != DefaultSmallMaxFiles ||
-		nilRepo.SmallMaxLines() != DefaultSmallMaxLines || nilRepo.SmallBudget() != DefaultSmallBudget {
-		t.Fatalf("unexpected defaults on nil repo: mode=%q files=%d lines=%d budget=%q",
-			nilRepo.SmallMode(), nilRepo.SmallMaxFiles(), nilRepo.SmallMaxLines(), nilRepo.SmallBudget())
+		nilRepo.SmallMaxLines() != DefaultSmallMaxLines {
+		t.Fatalf("unexpected defaults on nil repo: mode=%q files=%d lines=%d",
+			nilRepo.SmallMode(), nilRepo.SmallMaxFiles(), nilRepo.SmallMaxLines())
 	}
@@ -418,8 +370,7 @@ func TestRepositoryWorkflowSmall(t *testing.T) {
 	// Valid modes including YAML 1.1 unquoted off.
-	for _, mode := range []string{"off", "shadow", "live"} {
+	for _, mode := range []string{"off", "shadow"} {
 		c := mustParse(t, repoWith("workflow: {small: {mode: "+mode+", maxFiles: 5, maxLines: 100, budget: standard}}"))
 		r := c.Repos()[0]
-		if r.SmallMode() != mode || r.SmallMaxFiles() != 5 || r.SmallMaxLines() != 100 || r.SmallBudget() != "standard" {
-			t.Fatalf("mode %q: got mode=%q files=%d lines=%d budget=%q",
-				mode, r.SmallMode(), r.SmallMaxFiles(), r.SmallMaxLines(), r.SmallBudget())
+		if r.SmallMode() != mode || r.SmallMaxFiles() != 5 || r.SmallMaxLines() != 100 {
+			t.Fatalf("mode %q: got mode=%q files=%d lines=%d", mode, r.SmallMode(), r.SmallMaxFiles(), r.SmallMaxLines())
 		}
@@ -460 +411,46 @@ func TestATasksTierUnderAWorkflow(t *testing.T) {
 }
+
+// A setting that would do nothing is refused at load, with what to use instead.
+func TestASettingThatDoesNothingIsRefused(t *testing.T) {
+	stages := func(list string) string {
+		return "\nworkflows:\n  w: {budget: standard, stages: [" + list + "]}\n"
+	}
+	const plain = "{role: implementer}, {role: reviewer, maxRounds: 2}"
+	onW := repoWith("workflow: {default: w}")
+	for name, tc := range map[string]struct{ raw, want string }{
+		"gate always": {onW + stages("{role: scoper, gate: {when: always}}, "+plain),
+			"gate.when always is not supported yet: use the plan-first label, or gate: {when: plan-first}"},
+		"small live": {repoWith("workflow: {small: {mode: live}}"),
+			"workflow.small.mode live is not supported yet: use shadow or off"},
+		"an allowed stage": {onW + stages("{role: scoper, allowed: true}, "+plain),
+			"stages[0] (scoper): allowed is not supported yet: define a workflow with the stage and choose it with workflow.default"},
+		"addStages": {repoWith("workflow: {default: w, addStages: [reviewer]}") + stages(plain),
+			"workflow.addStages is not supported yet: define a workflow with the stages and choose it with workflow.default"},
+		"a tester with no contract check": {onW + stages("{role: tester}, "+plain),
+			"workflow w always runs the tester: set merge.contractCheck, or every task would end contract_check_unset"},
+		"a schedule's tester with no contract check": {repoWith("schedules: [{name: weekly, cron: \"0 6 * * 1\", class: docs, workflow: w, text: Tidy.}]") +
+			stages("{role: tester}, "+plain), "workflow w always runs the tester: set merge.contractCheck"},
+		"a loops row beside stages": {onW + stages(plain) + "loops:\n  w: {judge: tier-light, tests: true, stallSteps: 10}\n",
+			"loops.w: workflow w is written as stages, so the row's stallSteps, judge, tests are ignored: move them to its stages"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if _, err := Parse([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
+				t.Fatalf("got %v\nwant %s", err, tc.want)
+			}
+		})
+	}
+}
+
+// What works beside a refused setting still loads.
+func TestASettingThatWorksIsNotRefused(t *testing.T) {
+	const tdd = "\nworkflows:\n  tdd: {budget: standard, stages: [{role: tester%s}, {role: implementer}, {role: reviewer, maxRounds: 2}]}\n"
+	for name, raw := range map[string]string{
+		"a tester in a workflow no task of the repository starts on": clean + fmt.Sprintf(tdd, ""),
+		"a tester where the repository asks for it":                  repoWith("workflow: {default: tdd}") + fmt.Sprintf(tdd, ", when: repository.testFirst"),
+		"a row of models beside stages": clean + gatewayIdentity +
+			"\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\nloops:\n  w: {models: {implementer: {standard: gemini-standard}}}\n",
+		"a row another workflow names": clean + "\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\n  old: {template: pair, loop: w}\nloops:\n  w: {stallSteps: 10}\n",
+	} {
+		t.Run(name, func(t *testing.T) { mustParse(t, raw) })
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

```bash
go test ./internal/factory/config -run 'TestASettingThat' -count=1
```

Expected: six rows of `TestASettingThatDoesNothingIsRefused` say `got <nil>`; the `addStages` row gets the old message, `stage "reviewer" is not marked allowed in workflow w`. `TestASettingThatWorksIsNotRefused` passes.

- [ ] **Step 3: Refuse them, and delete the code behind them**

```diff
+++ internal/factory/config/config.go
@@ -2142,3 +2142,3 @@ func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
 	var carefulTestsWarn string
-	if row, ok := c.Loops[WorkflowCareful]; ok && !row.testsSet && !row.Tests {
+	if row, ok := c.Loops[WorkflowCareful]; ok && !row.testsSet && !row.Tests && len(c.HarnessProfiles[WorkflowCareful].Stages) == 0 {
 		row.Tests = true
@@ -3270,2 +3270,5 @@ func (c *Config) validateLoops(bad func(string, ...any)) {
 		}
+		if keys := c.ignoredKeys(name); len(keys) > 0 {
+			bad("loops.%s: workflow %s is written as stages, so the row's %s are ignored: move them to its stages", name, name, strings.Join(keys, ", "))
+		}
 		if s := row.StallSteps; s != nil && (*s < 1 || *s > MaxStallSteps) {
+++ internal/factory/config/definition.go
@@ -28,3 +28,4 @@ const JudgeEvidence = "evidence"
 
-// GateWhenPlanFirst and GateWhenAlways are the valid gate.when values on a scoper stage.
+// GateWhenPlanFirst is the gate.when a scoper stage takes. GateWhenAlways is refused: the CRD keeps it, so an
+// object already stored still reads.
 const (
@@ -50,8 +51,2 @@ var stageRank = map[string]int{
 func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error) {
-	return c.compileFor(name, p, nil)
-}
-
-// compileFor validates p.Stages in full and resolves active Stages and Template with repository
-// opt-in addStages applied to stages marked allowed (WR11, WR12).
-func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (Stages, Template, error) {
 	var errs []error
@@ -125,3 +120,5 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 
-		active := !s.Allowed || slices.Contains(addStages, s.Role)
+		if s.Allowed {
+			bad("stages[%d] (%s): allowed is not supported yet: define a workflow with the stage and choose it with workflow.default", i, s.Role)
+		}
 
@@ -130,5 +127,5 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 {
-				bad("stages[%d] (scoper): accepts split, gate and allowed only", i)
+				bad("stages[%d] (scoper): accepts split and gate only", i)
 			}
-			var sp *SplitPolicy
+			st.Plan = true
 			if s.Split != nil {
@@ -137,3 +134,3 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 				} else {
-					sp = &SplitPolicy{
+					st.Split = &SplitPolicy{
 						MaxChildren: s.Split.MaxParts,
@@ -143,3 +140,3 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 					if c != nil {
-						sp.FamilyUSD = 4 * c.Tiers[DefaultChildTier].TaskUSD
+						st.Split.FamilyUSD = 4 * c.Tiers[DefaultChildTier].TaskUSD
 					}
@@ -147,18 +144,10 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			}
-			var gate string
 			if s.Gate != nil {
 				switch s.Gate.When {
-				case GateWhenPlanFirst, GateWhenAlways:
-					gate = s.Gate.When
+				case GateWhenPlanFirst:
+					st.Gate = s.Gate.When
+				case GateWhenAlways:
+					bad("stages[%d] (scoper): gate.when always is not supported yet: use the plan-first label, or gate: {when: plan-first}", i)
 				default:
-					bad("stages[%d] (scoper): gate.when %q is %s or %s", i, s.Gate.When, GateWhenPlanFirst, GateWhenAlways)
-				}
-			}
-			if active {
-				st.Plan = true
-				if sp != nil {
-					st.Split = sp
-				}
-				if gate != "" {
-					st.Gate = gate
+					bad("stages[%d] (scoper): gate.when %q is not %s", i, s.Gate.When, GateWhenPlanFirst)
 				}
@@ -171,7 +160,5 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			if s.Checks || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 || s.Split != nil || s.Gate != nil {
-				bad("stages[%d] (tester): accepts when and allowed only", i)
-			}
-			if active {
-				st.Tests = true
+				bad("stages[%d] (tester): accepts when only", i)
 			}
+			st.Tests = true
 
@@ -179,5 +166,2 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			implementers++
-			if s.Allowed {
-				bad("stages[%d] (implementer): implementer cannot be marked allowed", i)
-			}
 			if s.When != "" || s.Split != nil || s.Gate != nil {
@@ -205,3 +189,3 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
-				bad("stages[%d] (reviewer): accepts maxRounds and allowed only", i)
+				bad("stages[%d] (reviewer): accepts maxRounds only", i)
 			}
@@ -210,7 +194,5 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			}
-			if active {
-				st.Review = true
-				tmpl.Roles = []string{"implementer", "reviewer"}
-				tmpl.MaxReviewRounds = s.MaxRounds
-			}
+			st.Review = true
+			tmpl.Roles = []string{"implementer", "reviewer"}
+			tmpl.MaxReviewRounds = s.MaxRounds
 
@@ -218,3 +200,3 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
-				bad("stages[%d] (%s): accepts maxRounds and allowed only", i, s.Role)
+				bad("stages[%d] (%s): accepts maxRounds only", i, s.Role)
 			}
@@ -223,5 +205,3 @@ func (c *Config) compileFor(name string, p HarnessProfile, addStages []string) (
 			}
-			if active {
-				st.ExtraRoles = append(st.ExtraRoles, s.Role)
-			}
+			st.ExtraRoles = append(st.ExtraRoles, s.Role)
 		}
@@ -273,17 +253,2 @@ func stageByRole(p HarnessProfile, role string) (StageDef, bool) {
 
-// activeStageByRole returns the StageDef with role if it is active (not marked allowed, or named
-// in addStages).
-func activeStageByRole(p HarnessProfile, role string, addStages []string) (StageDef, bool) {
-	for _, s := range p.Stages {
-		if s.Role != role {
-			continue
-		}
-		if s.Allowed && !slices.Contains(addStages, s.Role) {
-			return StageDef{}, false
-		}
-		return s, true
-	}
-	return StageDef{}, false
-}
-
 // IsCustomReadRole reports whether name is a declared custom role with the read capability.
@@ -297,6 +262,5 @@ func (c *Config) IsCustomReadRole(name string) bool {
 
-// CompiledStages returns the active stages of workflow on repository r in linear run order,
-// resolving both list-form definitions and legacy workflows. Stages marked allowed are included
-// only when r names them in workflow.addStages (WR12).
-func (c *Config) CompiledStages(r *Repository, workflow string) []StageDef {
+// CompiledStages returns the stages of workflow in linear run order, resolving both list-form definitions and legacy
+// workflows.
+func (c *Config) CompiledStages(workflow string) []StageDef {
 	if c == nil {
@@ -308,8 +272,8 @@ func (c *Config) CompiledStages(r *Repository, workflow string) []StageDef {
 	}
-	return c.CompiledStagesForProfile(r, workflow, p)
+	return c.CompiledStagesForProfile(workflow, p)
 }
 
-// CompiledStagesForProfile returns the active stages of profile p (named workflow) on repository r
-// in linear run order. Used by both the reconciler and workflow dry-run (WR11, WR12).
-func (c *Config) CompiledStagesForProfile(r *Repository, workflow string, p HarnessProfile) []StageDef {
+// CompiledStagesForProfile returns the stages of profile p (named workflow) in linear run order. Used by both the
+// reconciler and workflow dry-run (WR11).
+func (c *Config) CompiledStagesForProfile(workflow string, p HarnessProfile) []StageDef {
 	if c == nil || p.Template == TemplateNone {
@@ -317,15 +281,4 @@ func (c *Config) CompiledStagesForProfile(r *Repository, workflow string, p Harn
 	}
-	var addStages []string
-	if r != nil {
-		addStages = r.Workflow.AddStages
-	}
 	if len(p.Stages) > 0 {
-		out := make([]StageDef, 0, len(p.Stages))
-		for _, s := range p.Stages {
-			if s.Allowed && !slices.Contains(addStages, s.Role) {
-				continue
-			}
-			out = append(out, s)
-		}
-		return out
+		return slices.Clone(p.Stages)
 	}
@@ -361,6 +314,6 @@ func (c *Config) CompiledStagesForProfile(r *Repository, workflow string, p Harn
 
-// StageMaxRoundsFor returns the review round cap for role in workflow on repository r, falling back
+// StageMaxRoundsFor returns the review round cap for role in workflow, falling back
 // to fallbackTemplate's MaxReviewRounds for built-in reviewer when the workflow does not name it.
-func (c *Config) StageMaxRoundsFor(r *Repository, workflow, role, fallbackTemplate string) int32 {
-	for _, s := range c.CompiledStages(r, workflow) {
+func (c *Config) StageMaxRoundsFor(workflow, role, fallbackTemplate string) int32 {
+	for _, s := range c.CompiledStages(workflow) {
 		if s.Role == role {
@@ -577,13 +530 @@ func (c *Config) compiledSplit(p HarnessProfile) *SplitPolicy {
 }
-
-// MaxReviewRoundsFor returns the review round cap for workflow, reading the compiled reviewer
-// stage when workflow uses the list form, else fallbackTemplate's MaxReviewRounds.
-func (c *Config) MaxReviewRoundsFor(workflow, fallbackTemplate string) int32 {
-	if p, ok := c.Workflow(workflow); ok && len(p.Stages) > 0 {
-		if rev, has := stageByRole(p, "reviewer"); has {
-			return rev.MaxRounds
-		}
-		return 0
-	}
-	return c.Templates[fallbackTemplate].MaxReviewRounds
-}
+++ internal/factory/config/evaluation.go
@@ -201,2 +201,30 @@ func (c *Config) inheritedKeys(name string) []string {
 
+// ignoredKeys are the keys of name's row that nothing reads: workflow name is written as stages, which set them, and
+// no other workflow names the row. models is read either way.
+func (c *Config) ignoredKeys(name string) []string {
+	if len(c.HarnessProfiles[name].Stages) == 0 {
+		return nil
+	}
+	for _, p := range c.HarnessProfiles {
+		if string(p.Loop) == name {
+			return nil
+		}
+	}
+	row := c.Loops[name]
+	var keys []string
+	for _, k := range []struct {
+		key string
+		set bool
+	}{
+		{"ask", row.Ask != nil}, {"plan", row.Plan != nil}, {"review", row.Review != nil}, {"stallSteps", row.StallSteps != nil},
+		{"continuations", row.Continuations != nil}, {"judge", row.Judge != ""}, {"scope", row.Scope != ""},
+		{"search", row.searchSet || row.Search}, {"tests", row.testsSet || row.Tests}, {"split", row.Split != nil},
+	} {
+		if k.set {
+			keys = append(keys, k.key)
+		}
+	}
+	return keys
+}
+
 // inheritanceWarnings name, for each row but default's, the keys it now inherits from default's
+++ internal/factory/config/mergepolicy.go
@@ -63,3 +63,4 @@ type StageDef struct {
 	Gate      *GateDef  `json:"gate,omitempty"`
-	// Allowed marks this stage optional for repositories to opt into via Repository.spec.workflow.addStages (WR12).
+	// Allowed would mark this stage optional for repositories to opt into via Repository.spec.workflow.addStages
+	// (WR12). Not supported yet: true is refused at load.
 	Allowed bool `json:"allowed,omitempty"`
@@ -79,3 +80,3 @@ type SplitDef struct {
 type GateDef struct {
-	// When is plan-first or always.
+	// When is plan-first. always is not supported yet: it is refused at load.
 	// +kubebuilder:validation:Enum=plan-first;always
+++ internal/factory/config/stages.go
@@ -12,3 +12,3 @@ type Stages struct {
 	Split                            *SplitPolicy // nil is no split
-	Gate                             string       // "" | "plan-first" | "always"
+	Gate                             string       // "" | "plan-first"
 	// ExtraRoles lists active custom read roles after implementer, in compiled stage order.
@@ -51,3 +51,3 @@ func (c *Config) TemplateForProfile(name string, p HarnessProfile) string {
 	if len(p.Stages) > 0 {
-		if _, hasReviewer := activeStageByRole(p, "reviewer", nil); hasReviewer {
+		if _, hasReviewer := stageByRole(p, "reviewer"); hasReviewer {
 			return "pair"
@@ -89,7 +89,3 @@ func (c *Config) StagesFor(r *Repository, workflow, class string) Stages {
 	if len(p.Stages) > 0 {
-		var addStages []string
-		if r != nil {
-			addStages = r.Workflow.AddStages
-		}
-		st, _, err := c.compileFor(workflow, p, addStages)
+		st, _, err := c.compile(workflow, p)
 		if err != nil {
@@ -97,3 +93,3 @@ func (c *Config) StagesFor(r *Repository, workflow, class string) Stages {
 		}
-		if ts, hasTester := activeStageByRole(p, "tester", addStages); hasTester && ts.When == TestWhenRepositoryTestFirst {
+		if ts, hasTester := stageByRole(p, "tester"); hasTester && ts.When == TestWhenRepositoryTestFirst {
 			st.Tests = r != nil && r.Workflow.TestFirst
+++ internal/factory/config/workflows.go
@@ -6,2 +6,3 @@ import (
 	"bytes"
+	"cmp"
 	"encoding/json"
@@ -10,3 +11,2 @@ import (
 	"slices"
-	"strings"
 	"time"
@@ -20,3 +20,4 @@ const (
 
-	// SmallModeOff, SmallModeShadow and SmallModeLive are the valid values for workflow.small.mode (D6).
+	// SmallModeOff and SmallModeShadow are the values workflow.small.mode takes (D6). SmallModeLive is refused:
+	// the CRD keeps it, so an object already stored still reads.
 	SmallModeOff    = "off"
@@ -25,3 +26,3 @@ const (
 
-	// DefaultSmallMaxFiles, DefaultSmallMaxLines and DefaultSmallBudget are the defaults for workflow.small (D4, A1).
+	// DefaultSmallMaxFiles and DefaultSmallMaxLines are the defaults for workflow.small (D4, A1).
 	DefaultSmallMaxFiles = 3
@@ -33,4 +34,2 @@ const (
 	maxSmallMaxLines     = 500
-
-	DefaultSmallBudget = "light"
 )
@@ -200,4 +199,4 @@ type RepositoryWorkflow struct {
 	Budget string `json:"budget,omitempty"`
-	// AddStages enables optional stages marked allowed on the repository's default workflow (WR12).
-	// Removing, reordering, or naming a stage not marked allowed is refused at admission.
+	// AddStages would enable optional stages marked allowed on the repository's default workflow (WR12). Not
+	// supported yet: any entry is refused at load.
 	// +kubebuilder:validation:MaxItems=8
@@ -205,3 +204,3 @@ type RepositoryWorkflow struct {
 	AddStages []string `json:"addStages,omitempty"`
-	// Small configures the size-aware small lane (D4, D5, D6): mode (off, shadow, live; default shadow),
+	// Small configures the size-aware small lane (D4, D5, D6): mode (off or shadow; default shadow),
 	// maxFiles (1..10; default 3), maxLines (1..500; default 50) and budget (light, standard; default light).
@@ -214,3 +213,3 @@ type RepositoryWorkflow struct {
 type RepositoryWorkflowSmall struct {
-	// Mode controls whether the size rule is off, shadow (default) or live.
+	// Mode controls whether the size rule is off or shadow (default). live is not supported yet: it is refused at load.
 	// +kubebuilder:validation:Enum=off;shadow;live
@@ -258,3 +257,3 @@ func (s *RepositoryWorkflowSmall) UnmarshalJSON(b []byte) error {
 		if err := json.Unmarshal(raw.Mode, &v); err != nil {
-			return fmt.Errorf("workflow.small.mode is off, shadow or live: %s", m)
+			return fmt.Errorf("workflow.small.mode is off or shadow: %s", m)
 		}
@@ -265,3 +264,3 @@ func (s *RepositoryWorkflowSmall) UnmarshalJSON(b []byte) error {
 
-// SmallMode is the repository's small-lane mode: off, shadow (default) or live.
+// SmallMode is the repository's small-lane mode: off or shadow (the default).
 func (r *Repository) SmallMode() string {
@@ -289,10 +288,2 @@ func (r *Repository) SmallMaxLines() int {
 
-// SmallBudget returns the small-lane budget tier, defaulting to DefaultSmallBudget.
-func (r *Repository) SmallBudget() string {
-	if r != nil && r.Workflow.Small != nil && r.Workflow.Small.Budget != "" {
-		return r.Workflow.Small.Budget
-	}
-	return DefaultSmallBudget
-}
-
 // StepUpMode is the repository's step-up policy: auto (default), ask, or off.
@@ -333,3 +324,3 @@ func (w *RepositoryWorkflow) UnmarshalJSON(b []byte) error {
 			if _, ok := keys[forbidden]; ok {
-				return fmt.Errorf("workflow.%s: a repository may not remove or reorder workflow stages; use addStages for stages the workflow marks allowed (WR12)", forbidden)
+				return fmt.Errorf("workflow.%s: a repository may not remove or reorder workflow stages: define a workflow and choose it with workflow.default (WR12)", forbidden)
 			}
@@ -463,3 +454,3 @@ func (c *Config) TestFirstIn(r *Repository, workflow string) bool {
 	if len(p.Stages) > 0 {
-		ts, has := activeStageByRole(p, "tester", r.Workflow.AddStages)
+		ts, has := stageByRole(p, "tester")
 		if !has {
@@ -486,2 +477,23 @@ func (s Schedule) WorkflowOr() string {
 
+// testerNeedsCheck names the workflows of r's own tasks that always run the tester while r names no
+// merge.contractCheck: its default's, and its schedules'. Only a public task runs a tester.
+func (c *Config) testerNeedsCheck(r *Repository) []string {
+	if r.Merge.ContractCheck != "" {
+		return nil
+	}
+	var out []string
+	add := func(workflow, dataClass string) {
+		if p, ok := c.Workflow(workflow); ok && dataClass == "public" && !slices.Contains(out, workflow) {
+			if s, has := stageByRole(p, "tester"); has && s.When == "" {
+				out = append(out, workflow)
+			}
+		}
+	}
+	add(r.DefaultWorkflow(), c.Defaults.DataClass)
+	for _, s := range r.Schedules {
+		add(s.WorkflowOr(), cmp.Or(s.DataClass, c.Defaults.DataClass))
+	}
+	return out
+}
+
 // validateWorkflow is a repository's workflow block and its schedules' workflows (WF3, WF7).
@@ -507,4 +519,8 @@ func (c *Config) validateWorkflow(r *Repository, bad func(string, ...any)) {
 	if sm := r.Workflow.Small; sm != nil {
-		if sm.Mode != "" && sm.Mode != SmallModeOff && sm.Mode != SmallModeShadow && sm.Mode != SmallModeLive {
-			bad("workflow.small.mode %q is not one of off, shadow, live", sm.Mode)
+		switch sm.Mode {
+		case "", SmallModeOff, SmallModeShadow:
+		case SmallModeLive:
+			bad("workflow.small.mode live is not supported yet: use shadow or off")
+		default:
+			bad("workflow.small.mode %q is not one of off, shadow", sm.Mode)
 		}
@@ -533,40 +549,9 @@ func (c *Config) validateWorkflow(r *Repository, bad func(string, ...any)) {
 		}
-		if len(r.Workflow.AddStages) > 0 {
-			var allowedRoles []string
-			stagePos := map[string]int{}
-			allowedSet := map[string]bool{}
-			var orderNames []string
-			for i, s := range wf.Stages {
-				stagePos[s.Role] = i
-				orderNames = append(orderNames, s.Role)
-				if s.Allowed {
-					allowedRoles = append(allowedRoles, s.Role)
-					allowedSet[s.Role] = true
-				}
-			}
-			seen := map[string]bool{}
-			lastPos := -1
-			for _, role := range r.Workflow.AddStages {
-				if seen[role] {
-					bad("workflow.addStages: duplicate stage %q", role)
-					continue
-				}
-				seen[role] = true
-				if !allowedSet[role] {
-					allowedDesc := "none"
-					if len(allowedRoles) > 0 {
-						allowedDesc = strings.Join(allowedRoles, ", ")
-					}
-					bad("workflow.addStages: stage %q is not marked allowed in workflow %s (allowed: %s) (WR12)", role, wfName, allowedDesc)
-					continue
-				}
-				pos := stagePos[role]
-				if pos < lastPos {
-					bad("workflow.addStages: stage %q is out of order for workflow %s (stages: %s) (WR12)", role, wfName, strings.Join(orderNames, " -> "))
-				}
-				if pos > lastPos {
-					lastPos = pos
-				}
-			}
-		}
+	}
+	if len(r.Workflow.AddStages) > 0 {
+		bad("workflow.addStages is not supported yet: define a workflow with the stages and choose it with workflow.default")
+	}
+	for _, name := range c.testerNeedsCheck(r) {
+		bad("workflow %s always runs the tester: set merge.contractCheck, or every task would end contract_check_unset; or give the tester when: %s",
+			name, TestWhenRepositoryTestFirst)
 	}
+++ internal/factory/reconciler/team.go
@@ -38,5 +38,4 @@ const roomLogPatience = 30 * time.Minute
 func (r *Reconciler) compiledStagesForTask(cfg *config.Config, t *v1alpha1.Task) []config.StageDef {
-	rc := r.repo(cfg, t)
 	wf := r.workflow(cfg, t)
-	list := slices.Clone(cfg.CompiledStages(rc, wf))
+	list := slices.Clone(cfg.CompiledStages(wf))
 	hasRole := func(role string) bool {
@@ -270,3 +269,3 @@ func (r *Reconciler) stageMaxRounds(cfg *config.Config, t *v1alpha1.Task, role s
 	}
-	return cfg.StageMaxRoundsFor(r.repo(cfg, t), r.workflow(cfg, t), role, fallback)
+	return cfg.StageMaxRoundsFor(r.workflow(cfg, t), role, fallback)
 }
+++ internal/factory/stages/dryrun.go
@@ -292,3 +292,3 @@ func simulatedTaskStages(cfg *config.Config, workflowName string, p config.Harne
 	}
-	compiled := cfg.CompiledStagesForProfile(rc, workflowName, p)
+	compiled := cfg.CompiledStagesForProfile(workflowName, p)
 
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -140,0 +141,12 @@ status field only, but an older CRD drops what the factory writes there.
+- **Settings that did nothing are now refused.** Check your `Factory` and `Repository` objects before the upgrade, with the
+  new release's `maku config validate`: after a restart, the factory does not serve a refused object. The message says what
+  to use instead, there and in the object's `Accepted` condition.
+
+  | Setting | Use instead |
+  |---|---|
+  | `gate: {when: always}` on a scoper stage | The `plan-first` label, or `gate: {when: plan-first}` |
+  | `workflow.small.mode: live` | `shadow` or `off` |
+  | `allowed: true` on a stage, and `workflow.addStages` | A workflow with the stage, chosen with `workflow.default` |
+  | `{role: tester}` without `when`, on a repository whose default workflow or schedule runs it and that sets no `merge.contractCheck` | Set `merge.contractCheck`, or give the stage `when: repository.testFirst` |
+  | A `loops.<name>` row for a workflow written as `stages` | Move its settings to the stages. A row that holds only `models` still loads |
+
+++ website/content/docs/reference/config.md
@@ -58 +58 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
-…: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first \| always}`; `tester` takes `when: repository.testFirst`; `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence`…
+…: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence`…
@@ -290 +290,2 @@ after a class is refused. A task reads its workflow's `loop`, else the row named
-workflow, else `default`'s.
+workflow, else `default`'s. A workflow written as `stages` takes its settings from them: its row may
+hold `models` only, and any other key is refused.
@@ -330 +331,2 @@ deployed, so every task is `standard`).
-`parallel` (`1` or `2`, default `1`) lets two parts of one split run at once. Two parts run
+`parallel` (`1` or `2`, default `1`) lets two parts of one split run at once. It is read here only: a
+workflow written as `stages` splits with `split: {maxParts}` and runs one part at a time. Two parts run
+++ website/content/docs/use/workflow/plans-and-splits.md
@@ -74 +74,2 @@ lanes on the room's rail, a table in the issue's status comment, a Slack line an
-**Two parts at once.** Where the factory sets `split.parallel: 2` on the workflow, two parts run
+**Two parts at once.** Where the factory sets `split.parallel: 2` on the workflow's
+[`loops` row]({{< relref "/docs/reference/config.md#split" >}}), two parts run
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen
go test ./internal/factory/config ./internal/factory/resources ./internal/factory/reconciler ./internal/factory/configsource ./internal/factory/stages ./internal/factory/catalogue ./internal/factory/api ./internal/app -count=1
```

Expected: eight `ok` lines. Only descriptions changed in the CRDs and in both copies of `repository.schema.json`: the enum values stay.

- [ ] **Step 6: Commit, then open pull request 4**

```bash
git add -A && git commit -m "fix(config): refuse the workflow settings that do nothing"
task check
```

---

# Pull request 5: measurement

### Task 11: The judge's cost is a line of its own (WG10)

The harness adds up the `usage` of its judge's responses and sends the total with each verdict. The factory prices it, moves it from `implement` to `judge`, and never moves more than the run's metered cost. An older broker refuses the new field, so the harness then sends the verdict without it. The shared `agent_run.py` ships in the three harness images.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `images/maku-harness/agent_run.py`, `internal/envelope/payloads.go`, `internal/factory/meter/meter.go`, `internal/factory/reconciler/effects.go`, `internal/factory/reconciler/implement.go`, `internal/factory/reconciler/stageresult.go`, `internal/factory/reconciler/stepup.go`, `internal/factory/stages/dryrun.go`, `internal/mcp/tools.go`
- Test: `images/maku-harness/tests/test_agent_run.py`, `images/maku-harness/tests/test_agent_run_contract.py`, `images/maku-harness/tests/test_loop_run.py`, `internal/factory/reconciler/stageresult_test.go`, `internal/factory/stages/dryrun_test.go`, `internal/mcp/tools_test.go`
- Docs: `website/content/docs/operate/upgrading.md`, `website/content/docs/reference/event-envelope.md`, `website/content/docs/reference/metrics.md`, `website/content/docs/reference/task-crd.md`
- Generated: `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `config/crd/maku.ogenki.io_tasks.yaml`

**Interfaces:**
- Consumes: `noteJudgeResult`, `stageRecord` (Task 4).
- Produces: `envelope.JudgeUsage{Model, InputTokens, CachedTokens, OutputTokens}` with `Validate() error`; `room_judge`'s optional `usage`; `status.runs[].judgeMicroUSD`; `meter.PriceOf(prices, u ModelUsage, models ...string) (int64, bool)`. `lastJudgeMessage` now returns the run that spoke, `""` when none did.

- [ ] **Step 1: Write the failing tests**

```diff
+++ images/maku-harness/tests/test_agent_run.py
@@ -474,2 +474,3 @@ class FakeMCP(http.server.BaseHTTPRequestHandler):
     judge_tool = "room_judge"
+    judge_usage = True  # False: a broker from before room_judge took one
     timings_tool = "room_timings"
@@ -514,2 +515,4 @@ class FakeMCP(http.server.BaseHTTPRequestHandler):
                 result = {"isError": True, "content": [{"type": "text", "text": "rate_limited: one progress note a minute"}]}
+            elif not type(self).judge_usage and "usage" in body["params"]["arguments"]:
+                result = {"isError": True, "content": [{"type": "text", "text": 'bad_args: unknown field "usage"'}]}
             else:
@@ -696,2 +699,15 @@ class ProgressNotesTest(unittest.TestCase):
 
+    def test_a_judge_verdict_carries_the_judges_tokens(self):
+        used = {"model": "glm-5.3-flash", "inputTokens": 9000, "cachedTokens": 0, "outputTokens": 200}
+        self.notes.judge("met", "ok", ["diff"], used)
+        self.assertEqual(FakeMCP.calls[-1]["params"]["arguments"]["usage"], used)
+
+    def test_an_older_broker_still_gets_the_verdict(self):
+        FakeMCP.judge_usage = False
+        self.addCleanup(setattr, FakeMCP, "judge_usage", True)
+        self.notes.judge("met", "ok", ["diff"], {"inputTokens": 9000})
+        calls = [c["params"]["arguments"] for c in FakeMCP.calls if c.get("method") == "tools/call"]
+        self.assertEqual(["usage" in c for c in calls], [True, False])
+        self.assertEqual(calls[-1], {"verdict": "met", "reason": "ok", "evidence": ["diff"]})
+
     def test_a_judge_verdict_is_best_effort_and_prefixed_names_are_found(self):
+++ images/maku-harness/tests/test_agent_run_contract.py
@@ -489,3 +489,3 @@ class DriveContractTest(unittest.TestCase):
 
-        def judge(env, model, message):
+        def judge(env, model, message, used):
             self.judged.append(message)
+++ images/maku-harness/tests/test_loop_run.py
@@ -218,3 +218,3 @@ class FakeLLM(http.server.BaseHTTPRequestHandler):
     """The identity proxy's chat completions route as the judge's call reaches it."""
-    requests, status, content = [], 200, ""
+    requests, status, content, usage = [], 200, "", None
 
@@ -223,3 +223,6 @@ class FakeLLM(http.server.BaseHTTPRequestHandler):
         FakeLLM.requests.append((self.path, dict(self.headers), body))
-        out = json.dumps({"model": "glm-5.3-flash", "choices": [{"message": {"role": "assistant", "content": FakeLLM.content}}]}).encode()
+        reply = {"model": "glm-5.3-flash", "choices": [{"message": {"role": "assistant", "content": FakeLLM.content}}]}
+        if FakeLLM.usage is not None:
+            reply["usage"] = FakeLLM.usage
+        out = json.dumps(reply).encode()
         self.send_response(FakeLLM.status)
@@ -235,3 +238,3 @@ class FakeProxy:
     def setUp(self):
-        FakeLLM.requests, FakeLLM.status, FakeLLM.content = [], 200, '{"verdict": "met"}'
+        FakeLLM.requests, FakeLLM.status, FakeLLM.content, FakeLLM.usage = [], 200, '{"verdict": "met"}', None
         server = http.server.HTTPServer(("127.0.0.1", 0), FakeLLM)
@@ -288,2 +291,17 @@ class AskJudgeTest(FakeProxy, unittest.TestCase):
 
+    def test_the_judges_tokens_add_up_over_a_run(self):
+        env, used = {"LLM_BASE_URL": self.url + "/v1"}, {}
+        FakeLLM.usage = {"prompt_tokens": 9000, "completion_tokens": 200, "prompt_tokens_details": {"cached_tokens": 1000}}
+        agent_run.ask_judge(env, "tier-light", "evidence", used)
+        FakeLLM.content = ""  # an empty answer was paid for too
+        FakeLLM.usage = {"prompt_tokens": 1000, "completion_tokens": 50}
+        agent_run.ask_judge(env, "tier-light", "evidence", used)
+        want = {"model": "glm-5.3-flash", "inputTokens": 10000, "cachedTokens": 1000, "outputTokens": 250}
+        self.assertEqual(used, want)
+        for usage in (None, "many", {"prompt_tokens": None}, {"prompt_tokens": -5, "completion_tokens": True}):
+            with self.subTest(usage=usage):  # an endpoint that reports none, or nonsense: nothing is added
+                FakeLLM.usage = usage
+                self.assertIsNotNone(agent_run.ask_judge(env, "tier-light", "evidence", used))
+                self.assertEqual(used, want)
+
     def test_judge_base_url_without_judge_model_is_no_answer(self):
@@ -468,3 +486,3 @@ class DriveTest(unittest.TestCase):
         class Notes:
-            def judge(self, kind, reason, evidence):
+            def judge(self, kind, reason, evidence, used):
                 posted.append((kind, evidence))
@@ -477,2 +495,18 @@ class DriveTest(unittest.TestCase):
 
+    def test_each_verdict_reports_the_judges_tokens_so_far(self):
+        posted = []
+
+        class Notes:
+            def judge(self, kind, reason, evidence, used):
+                posted.append((kind, dict(used)))
+
+        answers = iter([self.answer("not_yet", "lint fails"), self.answer("met")])
+
+        def ask(env, model, message, used):
+            used["inputTokens"] = used.get("inputTokens", 0) + 9000
+            return next(answers)
+
+        self.drive([0, 0], ask, notes=Notes())
+        self.assertEqual(posted, [("not_yet", {"inputTokens": 9000}), ("met", {"inputTokens": 18000})])
+
     def test_no_verdict_with_a_known_failing_check_is_not_met(self):
+++ internal/factory/reconciler/stageresult_test.go
@@ -5,2 +5,3 @@ package reconciler
 import (
+	"encoding/json"
 	"maps"
@@ -138,2 +139,75 @@ func TestAJudgesResult(t *testing.T) {
 
+// The harness reports what its judge used, so the judge has its own line and the implementer's is without it.
+// Only the split moves: the stages still add up to what the gateway metered.
+func TestTheJudgesCostIsItsOwnLine(t *testing.T) {
+	flash := config.Price{Input: 0.07, CacheRead: 0.01, Output: 0.4}
+	served, alias := map[string]config.Price{"glm-5.3-flash": flash}, map[string]config.Price{config.DefaultJudge: flash}
+	used := func(in int64) *envelope.JudgeUsage {
+		return &envelope.JudgeUsage{Model: "glm-5.3-flash", InputTokens: in, CachedTokens: 1000, OutputTokens: 200}
+	}
+	for name, tc := range map[string]struct {
+		prices map[string]config.Price
+		used   *envelope.JudgeUsage
+		judge  int64
+	}{
+		"priced by the model that served it": {served, used(9000), 650},
+		"priced by its alias":                {alias, used(9000), 650},
+		"never more than the run cost":       {served, used(90_000_000), 400_000},
+		"no price for its model":             {map[string]config.Price{"glm-5.3": flash}, used(9000), 0},
+		"an older harness reports none":      {served, nil, 0},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := newRig(t, issueTask("3buqdlot", 7, "x"))
+			g.r.Triage = staticWith("pair")
+			g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Judge: config.DefaultJudge}}
+			g.r.Cfg.Current().Meter.Prices = tc.prices
+			g.r.Costs = fakeCosts{rid(0): {MicroUSD: 400_000}}
+			g.reconcile(t, "3buqdlot", 3)
+			g.f.SetBranch("agent/3buqdlot", 12)
+			g.f.SetPR(pr12At(head1))
+			g.log.handoff(rid(0), head1)
+			for i, word := range []string{"not_yet", "met"} { // each verdict carries the run's total so far
+				ev := judgeEvent(int64(len(g.log.evs)+1), rid(0), word, "because")
+				if tc.used != nil {
+					so := *tc.used
+					if i == 0 {
+						so.InputTokens, so.OutputTokens = so.InputTokens/2, so.OutputTokens/2
+					}
+					var p envelope.MessagePayload
+					_ = json.Unmarshal(ev.Payload, &p)
+					p.JudgeUsage = &so
+					ev.Payload, _ = json.Marshal(p)
+				}
+				g.log.evs = append(g.log.evs, ev)
+			}
+			g.finish(rid(0), "Succeeded", "agent_finished")
+			tk := g.reconcile(t, "3buqdlot", 2)
+			judge, implement := stageRecord(tk, "judge"), stageRecord(tk, "implement")
+			if judge.MicroUSD != tc.judge || implement.MicroUSD != 400_000-tc.judge || judge.Result != ResultPassed {
+				t.Errorf("judge %+v, implement %+v: want %d µ$ on the judge's line and the rest of 400000 on the implementer's", judge, implement, tc.judge)
+			}
+			var sum int64
+			for _, st := range tk.Status.Stages {
+				sum += st.MicroUSD
+			}
+			if sum != 400_000 || tk.Status.Usage.CostMicroUSD != 400_000 {
+				t.Errorf("the stages add up to %d µ$ and the task to %d, want the metered 400000", sum, tk.Status.Usage.CostMicroUSD)
+			}
+
+			// A revision with no verdict of its own keeps the first run's split, and adds nothing to it.
+			g.r.Costs = fakeCosts{rid(0): {MicroUSD: 400_000}, rid(2): {MicroUSD: 100_000}}
+			g.log.verdict(rid(1), "changes", head1, "Add a test.")
+			g.finish(rid(1), "Succeeded", "agent_finished")
+			g.reconcile(t, "3buqdlot", 2)
+			g.f.SetPR(pr12At(head2))
+			g.log.handoff(rid(2), head2)
+			g.finish(rid(2), "Succeeded", "agent_finished")
+			tk = g.reconcile(t, "3buqdlot", 1)
+			if judge, implement := stageRecord(tk, "judge"), stageRecord(tk, "implement"); judge.MicroUSD != tc.judge || implement.MicroUSD != 500_000-tc.judge {
+				t.Errorf("after a second run: judge %+v, implement %+v, want %d and %d µ$", judge, implement, tc.judge, 500_000-tc.judge)
+			}
+		})
+	}
+}
+
 func TestAReviewsResult(t *testing.T) {
+++ internal/factory/stages/dryrun_test.go
@@ -140,2 +140,17 @@ func TestADryRunDropsARemovedStagesCost(t *testing.T) {
 
+// A judge's cost is a line of its own in the task's stages, and part of the implementer in a dry run.
+func TestADryRunKeepsTheJudgesCost(t *testing.T) {
+	cfg := dryRunTestConfig()
+	tasks := []v1alpha1.Task{endedTask("3buqdlot", time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC), "docs", "careful",
+		v1alpha1.StageRecord{Stage: "plan", Runs: 1, MicroUSD: 60_000},
+		v1alpha1.StageRecord{Stage: "implement", Runs: 1, MicroUSD: 390_000},
+		v1alpha1.StageRecord{Stage: "judge", MicroUSD: 10_000, Effect: "met_merged"},
+		v1alpha1.StageRecord{Stage: "review", Runs: 1, MicroUSD: 140_000},
+	)}
+	row := DryRun(cfg, config.WorkflowCareful, cfg.HarnessProfiles[config.WorkflowCareful], "acme/app", tasks, 20).Rows[0]
+	if row.EstimateUSD == nil || *row.EstimateUSD != 0.60 || row.CostUSD != 0.60 || slices.Contains(row.Ran, "judge") {
+		t.Fatalf("row = %+v, want the same workflow estimated at its own $0.60", row)
+	}
+}
+
 func TestADryRunSaysWhenItHasNoFigure(t *testing.T) {
+++ internal/mcp/tools_test.go
@@ -690,3 +690,4 @@ func TestJudgeVerdictIsAMessage(t *testing.T) {
 	out, err := tool(tools(log), "room_judge").Call(t.Context(), impl,
-		json.RawMessage(`{"verdict":"not_yet","reason":"check:validate failed.","evidence":["check:validate","diff"]}`))
+		json.RawMessage(`{"verdict":"not_yet","reason":"check:validate failed.","evidence":["check:validate","diff"],`+
+			`"usage":{"model":"glm-5.3-flash","inputTokens":9000,"cachedTokens":1000,"outputTokens":200}}`))
 	if err != nil {
@@ -707,4 +708,11 @@ func TestJudgeVerdictIsAMessage(t *testing.T) {
 	}
+	if u := p.JudgeUsage; u == nil || *u != (envelope.JudgeUsage{Model: "glm-5.3-flash", InputTokens: 9000, CachedTokens: 1000, OutputTokens: 200}) {
+		t.Fatalf("usage = %+v", u)
+	}
 	for _, bad := range []string{`{"verdict":"done","reason":"x","evidence":["diff"]}`, `{"verdict":"met","reason":"","evidence":["diff"]}`,
-		`{"verdict":"met","reason":"x","evidence":[]}`, `{"verdict":"met","reason":"x","evidence":["a\nb"]}`} {
+		`{"verdict":"met","reason":"x","evidence":[]}`, `{"verdict":"met","reason":"x","evidence":["a\nb"]}`,
+		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"inputTokens":-1}}`,
+		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"inputTokens":1,"cachedTokens":2}}`,
+		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"model":"a b"}}`,
+		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"dollars":1}}`} {
 		if _, err := tool(tools(log), "room_judge").Call(t.Context(), impl, json.RawMessage(bad)); err == nil {
```

- [ ] **Step 2: Run them to see them fail**

```bash
(cd images/maku-harness && python3 -m unittest tests.test_loop_run.AskJudgeTest tests.test_loop_run.DriveTest tests.test_agent_run.ProgressNotesTest)
go test ./internal/mcp -run TestJudgeVerdictIsAMessage -count=1
go test ./internal/factory/stages -run TestADryRunKeepsTheJudgesCost -count=1
go test ./internal/factory/reconciler -run TestTheJudgesCostIsItsOwnLine -count=1
```

Expected: `ask_judge() takes 3 positional arguments but 4 were given`, `ProgressNotes.judge() takes 4 positional arguments but 5 were given`, and `undefined: envelope.JudgeUsage`. With the types alone, the reconciler says `want 650 µ$ on the judge's line and the rest of 400000 on the implementer's`. The dry-run test fails only once a judge line has a cost: `want the same workflow estimated at its own $0.60`. On a host without `opentelemetry`, `test_each_note_is_a_child_span_of_the_run_and_its_rpcs_carry_it` fails before and after.

- [ ] **Step 3: Report the tokens, carry them, price them**

```diff
+++ api/factory/v1alpha1/task_types.go
@@ -1143,2 +1143,7 @@ type RunRecord struct {
 	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
+	// The completion judge's part of costMicroUSD, priced from the tokens the harness reported: a split
+	// for people, which no cap reads.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	JudgeMicroUSD int64 `json:"judgeMicroUSD,omitempty"`
 	// Why the meter could not price the run: its task is then held to TaskTokens.
+++ images/maku-harness/agent_run.py
@@ -881,8 +881,14 @@ class ProgressNotes:
 
-    def judge(self, kind: str, reason: str, evidence: list) -> None:
-        """Posts the completion judge's verdict as a room event (O15), through the run's own MCP route.
-        Best effort: a verdict that cannot be posted is still in the harness log."""
+    def judge(self, kind: str, reason: str, evidence: list, used: dict | None = None) -> None:
+        """Posts the completion judge's verdict as a room event (O15), through the run's own MCP route,
+        with the tokens the judge used so far in this run. Best effort: a verdict that cannot be posted
+        is still in the harness log."""
+        args = {"verdict": kind, "reason": _short(reason, loop_policy.REASON_MAX), "evidence": list(evidence)[:20]}
         try:
-            self.harness_call("room_judge", {"verdict": kind, "reason": _short(reason, loop_policy.REASON_MAX),
-                                             "evidence": list(evidence)[:20]})
+            try:
+                self.harness_call("room_judge", dict(args, usage=dict(used)) if used else args)
+            except RuntimeError:
+                if not used:
+                    raise
+                self.harness_call("room_judge", args)  # an older broker refuses the tokens: the verdict matters more
         except Exception as exc:  # noqa: BLE001 -- a verdict note must never fail the run
@@ -2275,3 +2281,19 @@ NO_REDIRECT = urllib.request.build_opener(_NoRedirect)
 
-def ask_judge(env: dict, model: str, message: str) -> tuple[str, str] | None:
+def add_judge_usage(used: dict, reply) -> None:
+    """Adds one judge response's tokens to used, the run's total so far as room_judge takes it. A response
+    with no usage, or with counts that are not counts, adds nothing."""
+    usage = reply.get("usage") if isinstance(reply, dict) else None
+    if not isinstance(usage, dict):
+        return
+    details = usage.get("prompt_tokens_details")
+    cached = details.get("cached_tokens") if isinstance(details, dict) else 0
+    got = (usage.get("prompt_tokens"), cached or 0, usage.get("completion_tokens"))
+    if any(type(n) is not int or n < 0 for n in got):
+        return
+    used["model"] = str(reply.get("model") or "")
+    for key, n in zip(("inputTokens", "cachedTokens", "outputTokens"), got):
+        used[key] = used.get(key, 0) + n
+
+
+def ask_judge(env: dict, model: str, message: str, used: dict | None = None) -> tuple[str, str] | None:
     """The judge's answer and the model that gave it, in a fresh context with no tools (loops L2), or
@@ -2282,3 +2304,3 @@ def ask_judge(env: dict, model: str, message: str) -> tuple[str, str] | None:
     runtime, no proxy) it is a direct chat-completions call whose model is the environment's JUDGE_MODEL,
-    not model."""
+    not model. used, when given, gains the call's tokens."""
     direct = env.get("JUDGE_BASE_URL")
@@ -2315,2 +2337,4 @@ def ask_judge(env: dict, model: str, message: str) -> tuple[str, str] | None:
             reply = json.loads(resp.read(1 << 20))
+        if used is not None:
+            add_judge_usage(used, reply)  # before the answer is read: an empty one was paid for too
         content = reply["choices"][0]["message"]["content"]
@@ -2515,2 +2539,3 @@ def drive(env: dict, cid: str, steps, policy, state, task: str, path: str = LOOP
     checked_head, checks_fixed, fix_before, saved_res = None, False, None, None
+    judged = {}  # the tokens the judge used so far in this run, reported with each verdict
     while True:
@@ -2568,3 +2593,3 @@ def drive(env: dict, cid: str, steps, policy, state, task: str, path: str = LOOP
             while True:
-                answer = ask_judge(env, policy.judge_model, message)
+                answer = ask_judge(env, policy.judge_model, message, judged)
                 if answer is None:
@@ -2601,3 +2626,3 @@ def drive(env: dict, cid: str, steps, policy, state, task: str, path: str = LOOP
             if notes is not None and v.kind != "invalid":
-                notes.judge(v.kind, v.reason, v.evidence)
+                notes.judge(v.kind, v.reason, v.evidence, judged)
             print("agent-run judge %d: %s by %s, evidence %s: %s" % (rounds, v.kind, answer[1] or "?", ",".join(v.evidence) or "-",
+++ internal/envelope/payloads.go
@@ -92,3 +92,6 @@ type MessagePayload struct {
 	Evidence []string    `json:"evidence,omitempty"` // the ids a judge_verdict cited
-	Commit   string      `json:"commit,omitempty"`
+	// JudgeUsage is the tokens the completion judge used so far in the run, on a judge_verdict: the harness's
+	// report, never a meter. Additive.
+	JudgeUsage *JudgeUsage `json:"judgeUsage,omitempty"`
+	Commit     string      `json:"commit,omitempty"`
 	// PullRequest is the pull request a review_verdict is about (SP2 design §3).
@@ -130,2 +133,28 @@ type MessagePayload struct {
 
+// maxJudgeTokens bounds each count of a JudgeUsage: far above any run, and far below an overflow once priced.
+const maxJudgeTokens = 1_000_000_000
+
+var judgeModel = regexp.MustCompile(`^[A-Za-z0-9._:@/-]{0,128}$`)
+
+// JudgeUsage is what a run's completion judge used, summed over its calls. InputTokens counts CachedTokens inside it.
+type JudgeUsage struct {
+	Model        string `json:"model,omitempty"` // the model that answered
+	InputTokens  int64  `json:"inputTokens,omitempty"`
+	CachedTokens int64  `json:"cachedTokens,omitempty"`
+	OutputTokens int64  `json:"outputTokens,omitempty"`
+}
+
+// Validate refuses a model that is not a plain name and counts that are not counts.
+func (u JudgeUsage) Validate() error {
+	switch {
+	case !judgeModel.MatchString(u.Model):
+		return errors.New("the judge's model is at most 128 letters, digits and ._:@/-")
+	case min(u.InputTokens, u.CachedTokens, u.OutputTokens) < 0 || max(u.InputTokens, u.OutputTokens) > maxJudgeTokens:
+		return fmt.Errorf("the judge's tokens are 0 to %d", maxJudgeTokens)
+	case u.CachedTokens > u.InputTokens:
+		return errors.New("the judge's cached tokens are part of its input")
+	}
+	return nil
+}
+
 // CapabilityFindingRecord is the closed, secret-free metadata stored on a capability_finding message.
+++ internal/factory/meter/meter.go
@@ -197,2 +197,12 @@ func cost(p config.Price, u Usage) int64 {
 
+// PriceOf is what u costs in micro-USD at the list price of the first of models that has one; false when none has.
+func PriceOf(prices map[string]config.Price, u ModelUsage, models ...string) (int64, bool) {
+	for _, m := range models {
+		if p, ok := prices[m]; ok {
+			return cost(p, Usage{Input: u.Input, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Output: u.Output}), true
+		}
+	}
+	return 0, false
+}
+
 // inputExcludesCache is true of an input below its cache tokens: only a gateway that reports
+++ internal/factory/reconciler/effects.go
@@ -76,3 +76,4 @@ func (r *Reconciler) noteStage(t *v1alpha1.Task, stage, effect string) {
 
-// syncStageCosts updates runs, microUSD, and seconds on t.Status.Stages from t.Status.Runs.
+// syncStageCosts updates runs, microUSD, and seconds on t.Status.Stages from t.Status.Runs. The judge works inside
+// an implementer run: its part of that run's cost goes to its own stage, so the stages still add up to the runs.
 func syncStageCosts(t *v1alpha1.Task) {
@@ -88,7 +89,3 @@ func syncStageCosts(t *v1alpha1.Task) {
 	by := map[string]*agg{}
-	for _, rec := range t.Status.Runs {
-		s := stageOfTaskRun(t, rec)
-		if s == "" {
-			continue
-		}
+	stage := func(s string) *agg {
 		a, ok := by[s]
@@ -99,4 +96,15 @@ func syncStageCosts(t *v1alpha1.Task) {
 		}
+		return a
+	}
+	for _, rec := range t.Status.Runs {
+		s := stageOfTaskRun(t, rec)
+		if s == "" {
+			continue
+		}
+		a, judge := stage(s), min(rec.JudgeMicroUSD, rec.CostMicroUSD)
 		a.runs++
-		a.micro += rec.CostMicroUSD
+		a.micro += rec.CostMicroUSD - judge
+		if judge > 0 {
+			stage("judge").micro += judge
+		}
 		if rec.Started != nil && rec.Finished != nil {
+++ internal/factory/reconciler/implement.go
@@ -1137,9 +1137,12 @@ func (r *Reconciler) implementing(ctx context.Context, cfg *config.Config, t *v1
 		if t.Spec.Loop.JudgeModel != "" && r.Rooms != nil {
-			if v, jerr := r.lastJudgeVerdict(ctx, t); jerr != nil {
+			if p, by, jerr := r.lastJudgeMessage(ctx, t); jerr != nil {
 				r.log().Warn("the judge's verdict was not read, so no result is recorded", "task.id", t.Name, "err", jerr)
 			} else {
-				if eff := judgeEffect(v, false); eff != "" {
+				if eff := judgeEffect(p.Verdict, false); eff != "" {
 					r.noteStage(t, "judge", eff)
 				}
-				r.noteJudgeResult(ctx, t, v)
+				r.noteJudgeResult(ctx, t, p.Verdict)
+				if by == current(t).ID {
+					noteJudgeCost(cfg, t, p.JudgeUsage)
+				}
 			}
+++ internal/factory/reconciler/stageresult.go
@@ -9,2 +9,5 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/meter"
 )
@@ -59,2 +62,13 @@ func (r *Reconciler) noteJudgeResult(ctx context.Context, t *v1alpha1.Task, verd
 
+// noteJudgeCost prices the tokens the harness says its judge used in the implementer run that just ended, by the
+// model that answered, else by the judge's alias. With no report or no price, the implement stage keeps the cost.
+func noteJudgeCost(cfg *config.Config, t *v1alpha1.Task, u *envelope.JudgeUsage) {
+	if u == nil {
+		return
+	}
+	micro, _ := meter.PriceOf(cfg.Meter.Prices, meter.ModelUsage{Input: u.InputTokens, CacheRead: u.CachedTokens, Output: u.OutputTokens},
+		u.Model, t.Spec.Loop.JudgeModel)
+	current(t).JudgeMicroUSD = micro
+}
+
 // stageRecord is t's record of stage, zero when it has none.
+++ internal/factory/reconciler/stepup.go
@@ -259,7 +259,4 @@ func (r *Reconciler) stepped(t *v1alpha1.Task, d profileDecision) {
 func (r *Reconciler) lastJudge(ctx context.Context, t *v1alpha1.Task) (string, error) {
-	p, ok, err := r.lastJudgeMessage(ctx, t)
-	if err != nil || !ok {
-		return "", err
-	}
-	return p.Text, nil
+	p, _, err := r.lastJudgeMessage(ctx, t)
+	return p.Text, err
 }
@@ -269,10 +266,8 @@ func (r *Reconciler) lastJudge(ctx context.Context, t *v1alpha1.Task) (string, e
 func (r *Reconciler) lastJudgeVerdict(ctx context.Context, t *v1alpha1.Task) (string, error) {
-	p, ok, err := r.lastJudgeMessage(ctx, t)
-	if err != nil || !ok {
-		return "", err
-	}
-	return p.Verdict, nil
+	p, _, err := r.lastJudgeMessage(ctx, t)
+	return p.Verdict, err
 }
 
-func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (envelope.MessagePayload, bool, error) {
+// lastJudgeMessage is that verdict's message and the run that posted it; "" when there is none.
+func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (envelope.MessagePayload, string, error) {
 	i := len(t.Status.Runs) - 1
@@ -282,3 +277,3 @@ func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (en
 	if i < 0 {
-		return envelope.MessagePayload{}, false, nil
+		return envelope.MessagePayload{}, "", nil
 	}
@@ -294,3 +289,3 @@ func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (en
 	if err != nil || !complete {
-		return envelope.MessagePayload{}, false, err
+		return envelope.MessagePayload{}, "", err
 	}
@@ -299,6 +294,6 @@ func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (en
 		if json.Unmarshal(evs[j].Payload, &p) == nil && p.Kind == envelope.KindJudgeVerdict {
-			return p, true, nil
+			return p, evs[j].RunID, nil
 		}
 	}
-	return envelope.MessagePayload{}, false, nil
+	return envelope.MessagePayload{}, "", nil
 }
+++ internal/factory/stages/dryrun.go
@@ -63,3 +63,3 @@ func canonicalStageKey(name string) string {
 		return "tests"
-	case "implementer", "implement":
+	case "implementer", "implement", "judge": // the judge works inside the implementer's run, and has no stage of its own
 		return "implement"
+++ internal/mcp/tools.go
@@ -143,8 +143,9 @@ func RoomTools(log Log, red Redactor, now func() time.Time) []Tool {
 			Description: "The harness's completion judge records its verdict on your finished conversation: met, not_yet or impossible, a reason and the evidence ids it cited. Only the harness's own client lists or may call it; it is never on the model's list.",
-…"maxItems":20,"items":{"type":"string","minLength":1,"maxLength":200}}}}`),
+…"maxItems":20,"items":{"type":"string","minLength":1,"maxLength":200}},"usage":{"type":"object","additionalProperties":false,"properties":{"model":{"type":"string","maxLength":128},"inputTokens":{"type":"integer","minimum":0},"cachedTokens":{"type":"integer","minimum":0},"outputTokens":{"type":"integer","minimum":0}}}}}`),
 			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
 				var a struct {
-					Verdict  string   `json:"verdict"`
-					Reason   string   `json:"reason"`
-					Evidence []string `json:"evidence"`
+					Verdict  string               `json:"verdict"`
+					Reason   string               `json:"reason"`
+					Evidence []string             `json:"evidence"`
+					Usage    *envelope.JudgeUsage `json:"usage"`
 				}
@@ -158,4 +159,9 @@ func RoomTools(log Log, red Redactor, now func() time.Time) []Tool {
 				}
+				if a.Usage != nil {
+					if err := a.Usage.Validate(); err != nil {
+						return nil, argError(err.Error())
+					}
+				}
 				return appendAs(ctx, c, envelope.Message, envelope.MessagePayload{Kind: envelope.KindJudgeVerdict, Text: a.Reason,
-					Verdict: a.Verdict, Evidence: a.Evidence, Delivery: envelope.DeliveryNone})
+					Verdict: a.Verdict, Evidence: a.Evidence, JudgeUsage: a.Usage, Delivery: envelope.DeliveryNone})
 			}},
```

- [ ] **Step 4: Update the pages**

```diff
+++ website/content/docs/operate/upgrading.md
@@ -152,0 +153,3 @@ status field only, but an older CRD drops what the factory writes there.
+- **The judge's cost has its own line.** It was part of `implement`. The new harness images report the tokens the judge
+  used, and the factory prices them, so a task's `judge` stage now carries a cost and its total does not change. Upgrade
+  the broker, the factory and the harness images together. With any of them older, the cost stays in `implement`.
+++ website/content/docs/reference/event-envelope.md
@@ -119 +119 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
-…idence[]}`: the harness's completion judge's answer, `text` its reason. `task_amended` is a human's change to the task specification appende…
+…idence[]}`: the harness's completion judge's answer, `text` its reason; and `judgeUsage` (additive), `{model, inputTokens, cachedTokens, outputTokens}`: what the judge used so far in the run, as the harness counted it. `task_amended` is a human's change to the task specification appende…
+++ website/content/docs/reference/metrics.md
@@ -253 +253 @@ went. `maku stages` reads the same records from the `Task` objects.
-| `maku_factory_stage_cost_usd` | histogram | `repository`, `class`, `stage` | USD one stage of an ended task spent |
+| `maku_factory_stage_cost_usd` | histogram | `repository`, `class`, `stage` | USD one stage of an ended task spent. `judge` is the part the harness reported, taken out of the implementer's |
+++ website/content/docs/reference/task-crd.md
@@ -62,2 +62,2 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
-…`), `round`, `phase`, `reason`, `verdict`, `tokens`, `costMicroUSD`, `unpriced`, `startSeq`, `headSHA`, `started`, `finished`, `timings` (op…
-…uns' `finished - started` in whole seconds), `effect`, and `counted`. A `plan`, `tests`, `judge` or `review` stage also has its `result` (`p…
+…`), `round`, `phase`, `reason`, `verdict`, `tokens`, `costMicroUSD`, `judgeMicroUSD` (the completion judge's part of it, priced from the tokens the harness reported), `unpriced`, `startSeq`, `headSHA`, `started`, `finished`, `timings` (op…
+…uns' `finished - started` in whole seconds), `effect`, and `counted`. The judge works inside an implementer run, so its line has a cost and no `runs`, and the `implement` line is without that cost: the stages add up to the runs. A `plan`, `tests`, `judge` or `review` stage also has its `result` (`p…
```

- [ ] **Step 5: Regenerate, and run the tests**

```bash
task crd:gen
go test ./internal/factory/reconciler ./internal/factory/stages ./internal/factory/meter ./internal/mcp ./internal/envelope ./internal/app -count=1
task harness:test   # needs Docker: every harness suite, against the SDK in the image
```

Expected: six `ok` lines, and `OK` from the harness suites.

- [ ] **Step 6: Commit**

```bash
git add -A && git commit -m "feat(factory): the judge's cost is a line of its own"
```

### Task 12: The public record has a table per workflow (WG10)

**Files:**
- Modify: `scripts/public-record.py`, `website/layouts/_shortcodes/record.html`
- Test: `hack/site-data_test.sh`, `scripts/public-record_test.sh`
- Docs: `docs/superpowers/specs/2026-12-22-adoption-programme-design.md`, `website/content/docs/concepts/record.md`
- Generated: `website/data/record.json`

**Interfaces:**
- Produces, in each month of `record.json`: `workflows: [{workflow, tasks, merged, median_usd, runs_after_first}]`. A figure with fewer than ten tasks behind it is `null`, which the page prints as "too few to say".

- [ ] **Step 1: Write the failing tests**

```diff
+++ hack/site-data_test.sh
@@ -39,3 +39,6 @@ cp "$repo/website/data/compare.json" "$data/compare.json"
 
-jq '.months[0].cost.median_finished_usd = null | .months += [.months[0] | .month = "2026-11"]' \
+jq '.months[0].cost.median_finished_usd = null
+    | .months[0].workflows = [{workflow: "careful", tasks: 3, merged: 0, median_usd: null, runs_after_first: null},
+                              {workflow: "standard", tasks: 30, merged: 12, median_usd: 0.5, runs_after_first: 0}]
+    | .months += [.months[0] | .month = "2026-11"]' \
   "$repo/website/data/record.json" > "$data/record.json"
@@ -44,2 +47,7 @@ page="$tmp/site/docs/concepts/record/index.html"
 grep -q 'Median cost of a finished task: <strong>not measured' "$page" || { echo "FAIL: an unread figure is not shown as not measured" >&2; exit 1; }
+grep -q '<code>careful</code></th><td>3</td><td>0</td><td>too few to say</td><td>too few to say</td>' "$page" ||
+  { echo "FAIL: a workflow with few tasks shows a figure" >&2; exit 1; }
+# shellcheck disable=SC2016 # a price
+grep -q '<code>standard</code></th><td>30</td><td>12</td><td>$0.50</td><td>0.0</td>' "$page" ||
+  { echo "FAIL: a workflow's figures are not on the page" >&2; exit 1; }
 grep -q '<li>2026-11: ' "$page" || { echo "FAIL: an earlier month left the page" >&2; exit 1; }
+++ scripts/public-record_test.sh
@@ -4,3 +4,4 @@
 # only the factory App's comments are read, a drill is never an earned merge, an unpriced task stays
-# unpriced, a private repository stops it, and a second run in the same month replaces the entry.
+# unpriced, a workflow with fewer than ten tasks has a count and no figure, a private repository stops it, and
+# a second run in the same month replaces the entry.
 set -euo pipefail
@@ -77,3 +78,26 @@ expect "$(get '.months[0].cost | [.median_finished_usd, .spent_usd, .unfinished_
 
-if PRIVATE=true collect 2026-11-04; then echo "FAIL: a private repository was read" >&2; exit 1; fi
+# status WORKFLOW PR: the factory's status comment, the only place that names a task's workflow.
+# shellcheck disable=SC2016 # the dollars are prices
+status() { printf 'Factory status · done\nWorkflow: %s · up to $5.10\nPR: [#%s](https://github.com/o/r/pull/%s)\n\n<!-- agent-factory issue-status -->' "$1" "$2" "$2"; }
+# shellcheck disable=SC2016 # the dollars are prices
+{
+  cat "$tmp/comments.json"
+  for i in 1 2 3 4 5 6 7 8 9 10; do # ten tasks of $1 to $10 in one run or three, six of them on a merged pull request
+    comment "3$i" "$((200 + i))" 'factory[bot]' "$(status standard "$((i <= 6 ? 1 : 6))")"
+    comment "4$i" "$((200 + i))" 'factory[bot]' "$(end "\$$i.00 (9 k tokens)" "done-$((i % 2 ? 1 : 3))")"
+  done
+  comment 50 301 'factory[bot]' "$(status careful 6)"
+  comment 51 301 'factory[bot]' "$(end '$2.00 (9 k tokens)' escalated-4-1)"
+  comment 52 302 'factory[bot]' "$(status careful 6)" # not ended
+  comment 53 303 'factory[bot]' "$(status careful 6)"
+  comment 54 303 'factory[bot]' "$(end '$0.00 (0 tokens)' rejected-0)" # no run started
+  comment 55 304 'someone' "$(status careful 1)"
+  comment 56 304 'factory[bot]' "$(end '$1.00 (9 k tokens)' done-1)" # its workflow is not known
+} | jq -s 'map(if type == "array" then .[] else . end)' > "$tmp/c3.json" && mv "$tmp/c3.json" "$tmp/comments.json"
+collect 2026-11-04
+expect "$(get '.months[0].workflows')" \
+  '[{"workflow":"careful","tasks":1,"merged":0,"median_usd":null,"runs_after_first":null},{"workflow":"standard","tasks":10,"merged":6,"median_usd":5.5,"runs_after_first":1.0}]' \
+  "the workflows"
+
+if PRIVATE=true collect 2026-11-05; then echo "FAIL: a private repository was read" >&2; exit 1; fi
 grep -q 'o/r is private' "$tmp/log" || { echo "FAIL: the refusal does not name the repository" >&2; exit 1; }
```

- [ ] **Step 2: Run them to see them fail**

```bash
bash scripts/public-record_test.sh; bash hack/site-data_test.sh
```

Expected: `FAIL: the workflows: got null, want [{"workflow":"careful",…`, then `FAIL: a workflow with few tasks shows a figure`.

- [ ] **Step 3: Read the workflow from the status comment**

```diff
+++ scripts/public-record.py
@@ -22,3 +22,7 @@ import sys
 MARK = re.compile(r"<!-- agent-factory .*?event=([a-z_-]+?)(?:-\d+)? ")
-END = re.compile(r"event=end-([a-z_]+)")
+END = re.compile(r"event=end-([a-z_]+)(?:-(\d+))?")  # the phase, then how many runs the task started
+STATUS = "<!-- agent-factory issue-status -->"
+WORKFLOW = re.compile(r"^Workflow: ([a-z0-9-]+)", re.M)
+PULL = re.compile(r"^PR: \[?#(\d+)", re.M)
+MIN_TASKS = 10  # a workflow with fewer gets its counts and no figure
 SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
@@ -98,4 +102,8 @@ def summarise(repo, pulls, comments, src):
         body, spent = closing[-1], SPENT.search(closing[-1])
+        status = next((b for b in reversed(bodies) if STATUS in b), "")
+        workflow, pull = WORKFLOW.search(status), PULL.search(status)
+        pr = prs.get(int(pull[1])) if pull else None
         ends.append({"done": END.search(body)[1] == "done", "usd": float(spent[2]) if spent else None,
-                     "floor": bool(spent and spent[1])})
+                     "floor": bool(spent and spent[1]), "runs": int(END.search(body)[2] or 0),
+                     "workflow": workflow and workflow[1], "merged": bool(pr and pr["merged_at"])})
     return {
@@ -121,2 +129,15 @@ def cost(ends):
 
+def workflows(ends):
+    """One row per workflow a status comment names, over its ended tasks that started a run. The page prints a
+    null figure as "too few to say"."""
+    rows = []
+    for name in sorted({e["workflow"] for e in ends if e["workflow"] and e["runs"]}):
+        own = [e for e in ends if e["workflow"] == name and e["runs"]]
+        usd = [e["usd"] for e in own if e["usd"] is not None]
+        rows.append({"workflow": name, "tasks": len(own), "merged": sum(e["merged"] for e in own),
+                     "median_usd": round(statistics.median(usd), 2) if len(usd) >= MIN_TASKS else None,
+                     "runs_after_first": round(statistics.fmean(e["runs"] - 1 for e in own), 1) if len(own) >= MIN_TASKS else None})
+    return rows
+
+
 def main():
@@ -135,2 +156,3 @@ def main():
              "policies": [r for p in parts for r in p["policies"]],
+             "workflows": workflows([e for p in parts for e in p["ends"]]),
              "cost": cost([e for p in parts for e in p["ends"]])}
+++ website/layouts/_shortcodes/record.html
@@ -24,2 +24,13 @@ A null figure prints as "not measured", never as 0. */ -}}
 </tbody></table></div>
+{{- else if eq $part "workflows" -}}
+{{- with $m.workflows -}}
+<div class="maku-table" role="region" aria-label="Tasks by workflow" tabindex="0">
+<table class="maku-record">
+<thead><tr><th scope="col">Workflow</th><th scope="col">Tasks ended</th><th scope="col">Of those, merged</th><th scope="col">Median cost</th><th scope="col">Runs after the first, on average</th></tr></thead>
+<tbody>
+{{- range . }}
+<tr><th scope="row"><code>{{ .workflow }}</code></th><td>{{ .tasks }}</td><td>{{ .merged }}</td><td>{{ if eq .median_usd nil }}too few to say{{ else }}${{ lang.FormatNumber 2 .median_usd }}{{ end }}</td><td>{{ if eq .runs_after_first nil }}too few to say{{ else }}{{ lang.FormatNumber 1 .runs_after_first }}{{ end }}</td></tr>
+{{- end }}
+</tbody></table></div>
+{{- else }}<p>Not collected this month.</p>{{ end -}}
 {{- else if eq $part "cost" -}}
```

- [ ] **Step 4: Update the page, and the list for 31 March**

```diff
+++ docs/superpowers/specs/2026-12-22-adoption-programme-design.md
@@ -121,0 +122,5 @@ GitHub data and never enter this public repository.
+**Decide the same day: keep, change or remove the judge.** It runs in `careful` only. Read the public record's table by
+workflow, and the `judge` line of `maku stages` for what it cost and changed. On 23 December, `careful` had 41 ended tasks,
+21 merged, at a median of $2.26; `standard` had 93, 57 and $0.63. People choose the workflow and a failed task steps up to
+`careful`, so read the difference as a question, not a result.
+
+++ website/content/docs/concepts/record.md
@@ -24,0 +25,8 @@ A **drill** is a merge made to prove that the revert works. It never counts as e
+## By workflow
+
+A [workflow]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) decides which agents work on a task: `careful` adds a plan and a judge to what `standard` does. This table shows whether they pay for themselves.
+
+{{< record "workflows" >}}
+
+It counts ended tasks that ran at least once and whose status comment names their workflow, under the workflow they ended with. Planning and review runs count as runs. A figure needs at least ten tasks. People choose the workflow, and harder tasks may get the careful one, so a difference between two rows does not show its cause.
+
```

- [ ] **Step 5: Collect the month again, and run the tests**

```bash
scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json
bash scripts/public-record_test.sh && bash hack/site-data_test.sh && bash hack/docs.sh
```

Expected: `2026-12, 4 repositories`, then three passes. The script only reads public data, through `gh`. Copy the figures it finds into the paragraph of Step 4 if they moved.

- [ ] **Step 6: Commit, then open pull request 5**

```bash
git add -A && git commit -m "feat(record): count tasks, merges, cost and runs per workflow"
task check
```

---

## Acceptance, and what proves it

| # | Spec | Test |
|---|---|---|
| 1 | No plan: `Escalated`, `plan_missing`, no implementer run | `TestAPlanFirstTaskWithoutAPlanStops` |
| 2 | A question, then a retry: `plan_review` with the assumptions | `TestAQuestionedPlanIsShownWithItsAssumptions`, `TestPlanReviewCarriesTheProposedPlan` |
| 3 | Two rejections, then a retry: a scoper run | `TestARetryAfterTwoRejectionsGivesOnePlanAndOneRevision` |
| 4 | `plan skip`: maintainers only, recorded | `TestOnlyAMaintainerSkipsThePlan`, `TestASkippedPlanIsNotAPlan` |
| 5 | A required plan or judge that did not pass does not arm | `TestARequiredStageCountsOnlyWhenItPassed` |
| 6 | `quick` with a required judge keeps it in `standard` | `TestAStepKeepsTheStagesAPolicyRequired` |
| 7 | Under a $1.00 cap, no $13.60 and no refused command | `TestAStepQuotesTheRepositorysCap`, `TestAStepThatDoesNotFitTheCapIsNotOffered`, `TestRetryDeeperCostsTheRepositorysCap` |
| 8 | Two reviewers, one change request each | `TestEachReviewerHasItsOwnRounds` |
| 9 | Each refusal with its message, and the platform loads | `TestASettingThatDoesNothingIsRefused`, `TestASettingThatWorksIsNotRefused`, `TestAPlatformInUseLoads` |
| 10 | The judge's cost apart, the sum unchanged | `TestTheJudgesCostIsItsOwnLine` |

## Seen on the way, and left alone

- A revision note over 1024 bytes exceeds the CRD's `revisionNote` limit, so the status update is refused. It was so before.
- A plain retry plans again on the same planning budget. A plan that ran out of it needs `/factory retry deeper` or a smaller issue.
- `workflow.small.budget` is still accepted, and nothing reads it. The spec's list does not name it.
- A verdict of the judge carries no commit. Its record uses the head the run reported.
