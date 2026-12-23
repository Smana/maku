// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	roomv1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

func planGateRig(t *testing.T, author string) (*rig, *v1alpha1.Task) {
	t.Helper()
	tk := issueTask("3buqdlot", 7, "# Refactor storage\n\n## Acceptance check\n`go test ./...` passes.")
	tk.Spec.IssueAuthor = author
	tk.Spec.Outcome = config.OutcomePlanFirst
	g := shippedRig(t, tk)
	g.r.Cfg.Current().Outcomes = []string{config.OutcomeChange, config.OutcomePlanFirst}
	return g, tk
}

func endScoperReady(g *rig, t *testing.T, tk *v1alpha1.Task, runID string, sp *envelope.Split) *v1alpha1.Task {
	t.Helper()
	g.runs.set(runID, "Succeeded")
	sc := &envelope.Scope{
		State:      envelope.ScopeReady,
		Task:       "Refactor the storage layer without changing public signatures.",
		Touches:    []string{"internal/store/store.go"},
		Leave:      []string{"api/"},
		Plan:       []string{"Extract interface", "Update callers"},
		Acceptance: []envelope.Acceptance{{Check: "go test ./...", Proves: "all tests pass"}},
	}
	g.log.evs = append(g.log.evs, envelope.Event{
		Seq:   int64(len(g.log.evs) + 1),
		RunID: runID,
		Type:  envelope.Handoff,
		Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + runID, Role: "triager"},
		Payload: envelope.Must(envelope.HandoffPayload{
			FromRole: "triager",
			ToRole:   "implementer",
			Summary:  "plan ready",
			Commit:   strings.Repeat("c", 40),
			Scope:    sc,
			Split:    sp,
		}),
	})
	g.log.end(runID, "Succeeded", "agent_finished")
	return g.reconcile(t, tk.Name, 1)
}

func appendComment(g *rig, issue int, c forge.Comment) {
	existing, _ := g.f.AllComments(context.Background(), issue)
	g.f.SetComments(issue, append(existing, c)...)
}

func TestThePlanGateHoldsNoRun(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	// Received -> Triaged -> Queued -> Implementing (scoper)
	tk = g.reconcile(t, tk.Name, 3)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || len(tk.Status.Runs) != 1 || tk.Status.Runs[0].Role != "triager" {
		t.Fatalf("expected scoper running: phase=%s runs=%+v", tk.Status.Phase, tk.Status.Runs)
	}
	tk = endScoperReady(g, t, tk, rid(0), nil)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview {
		t.Fatalf("expected AwaitingHuman/plan_review, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if !slices.Contains(g.f.Added(7), LabelPlanProposed) {
		t.Fatalf("expected label %q on issue, got %v", LabelPlanProposed, g.f.Added(7))
	}
	// No implementer run was started; only the finished scoper run exists.
	if len(g.runs.specs) != 1 {
		t.Fatalf("expected no run started while waiting on plan gate, got %d runs", len(g.runs.specs))
	}
	// Plan comment carries bounded task, expected touches, acceptance checks, and the answers: no
	// split is offered for a plan that proposes no parts.
	comments := eventCommentBodies(g.f, 7)
	joined := strings.Join(comments, "\n")
	for _, want := range []string{
		"Refactor the storage layer",
		"internal/store/store.go",
		"go test ./...",
		"/factory plan approve",
		"/factory plan revise",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("plan comment missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "/factory plan split") {
		t.Fatalf("plan comment offers a split it did not propose:\n%s", joined)
	}
	// A subsequent reconcile while unanswered starts no run.
	tk = g.reconcile(t, tk.Name, 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || len(g.runs.specs) != 1 {
		t.Fatalf("expected task to hold in plan_review with no new run: phase=%s runs=%d", tk.Status.Phase, len(g.runs.specs))
	}
}

func TestApproveRunsTheApprovedScope(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)

	appendComment(g, 7, forge.Comment{ID: 101, Author: "alice", Body: "/factory plan approve", At: now.Add(5 * time.Minute)})
	// AwaitingHuman -> Queued -> Implementing (implementer, NOT a second scoper)
	tk = g.reconcile(t, tk.Name, 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("expected Implementing after approve, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if tk.Spec.Outcome != config.OutcomeChange {
		t.Fatalf("expected Spec.Outcome=change after approve, got %q", tk.Spec.Outcome)
	}
	if !slices.Contains(g.f.Removed(7), LabelPlanProposed) {
		t.Fatalf("expected label %q removed after approve, removed=%v", LabelPlanProposed, g.f.Removed(7))
	}
	if len(tk.Status.Runs) != 2 || tk.Status.Runs[1].Role != "implementer" {
		t.Fatalf("expected implementer run on approved scope, got %+v", tk.Status.Runs)
	}
	if !strings.Contains(g.runs.specs[rid(1)].TaskText, "Refactor the storage layer") {
		t.Fatalf("implementer brief did not carry approved scope:\n%s", g.runs.specs[rid(1)].TaskText)
	}
}

func TestReviseRunsTheScoperOnceMore(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)

	appendComment(g, 7, forge.Comment{ID: 102, Author: "alice", Body: "/factory plan revise Keep the cache layer untouched", At: now.Add(5 * time.Minute)})
	// AwaitingHuman -> Queued -> Implementing (second scoper run with note)
	tk = g.reconcile(t, tk.Name, 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || len(tk.Status.Runs) != 2 || tk.Status.Runs[1].Role != "triager" {
		t.Fatalf("expected second scoper run after revise: phase=%s runs=%+v", tk.Status.Phase, tk.Status.Runs)
	}
	if !strings.Contains(g.runs.specs[rid(1)].TaskText, "Keep the cache layer untouched") {
		t.Fatalf("second scoper brief did not include revision note:\n%s", g.runs.specs[rid(1)].TaskText)
	}
	// Second scoper finishes ready -> enters plan gate again.
	tk = endScoperReady(g, t, tk, rid(1), nil)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview {
		t.Fatalf("expected plan gate again after revised scoper, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if tk.Status.Plan == nil || tk.Status.Plan.Revisions != 1 {
		t.Fatalf("expected Revisions=1, got %+v", tk.Status.Plan)
	}
}

func TestASecondReviseGoesToAMaintainer(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)

	// First revise -> runs scoper once more -> back to plan gate.
	appendComment(g, 7, forge.Comment{ID: 102, Author: "alice", Body: "/factory plan revise First adjustment", At: now.Add(5 * time.Minute)})
	tk = g.reconcile(t, tk.Name, 2)
	tk = endScoperReady(g, t, tk, rid(1), nil)

	// Second revise -> escalates to a maintainer instead of starting a third scoper.
	appendComment(g, 7, forge.Comment{ID: 103, Author: "alice", Body: "/factory plan revise Second adjustment", At: now.Add(10 * time.Minute)})
	tk = g.reconcile(t, tk.Name, 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != ReasonPlanRevisionLimit {
		t.Fatalf("expected Escalated/%s on second revise, got %s/%s", ReasonPlanRevisionLimit, tk.Status.Phase, tk.Status.Reason)
	}
	if len(g.runs.specs) != 2 {
		t.Fatalf("expected no third run after second revise, got %d", len(g.runs.specs))
	}
}

func TestAnExpiredPlanGateSaysItIsParked(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)

	// Advance clock past DefaultPlanGateHours (72h).
	clock := now.Add(73 * time.Hour)
	g.r.Now = func() time.Time { return clock }
	tk = g.reconcile(t, tk.Name, 1)

	// Stays AwaitingHuman/plan_review (never expires into a run or stop on its own).
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview {
		t.Fatalf("parked plan gate should stay AwaitingHuman/plan_review, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if tk.Status.Plan == nil || !tk.Status.Plan.Parked {
		t.Fatalf("expected Plan.Parked=true, got %+v", tk.Status.Plan)
	}
	wantStatus := "parked: the plan was not answered in 72 hours; any of the three answers resumes it"
	if tk.Status.StatusComment == nil || !strings.Contains(tk.Status.StatusComment.Body, wantStatus) {
		t.Fatalf("status comment missing %q:\n%+v", wantStatus, tk.Status.StatusComment)
	}
	// One needs-you notification was posted, and reconciling again does not repeat it.
	parkedCount := 0
	for _, body := range eventCommentBodies(g.f, 7) {
		if strings.Contains(body, "needs you") {
			parkedCount++
		}
	}
	if parkedCount != 1 {
		t.Fatalf("expected 1 parked needs-you notification, got %d", parkedCount)
	}
	tk = g.reconcile(t, tk.Name, 1)
	parkedCount = 0
	for _, body := range eventCommentBodies(g.f, 7) {
		if strings.Contains(body, "needs you") {
			parkedCount++
		}
	}
	if parkedCount != 1 {
		t.Fatalf("expected parked notification posted once, got %d", parkedCount)
	}
	// Answering later still resumes it.
	appendComment(g, 7, forge.Comment{ID: 109, Author: "alice", Body: "/factory plan approve", At: clock.Add(time.Minute)})
	tk = g.reconcile(t, tk.Name, 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("expected parked plan to resume on approve, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

func TestPlanGateAutoApprovesAndSaysSo(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	g.r.Cfg.Current().Repositories[0].Workflow.PlanGate = "auto"

	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)
	if tk.Status.Phase != v1alpha1.PhaseQueued {
		t.Fatalf("expected planGate: auto to queue implementer at once, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if slices.Contains(g.f.Added(7), LabelPlanProposed) {
		t.Fatalf("auto plan gate should not apply %q", LabelPlanProposed)
	}
	foundRoomNote := false
	for _, s := range g.log.states {
		if strings.Contains(s, "planGate") && strings.Contains(s, "auto") {
			foundRoomNote = true
			break
		}
	}
	if !foundRoomNote {
		t.Fatalf("expected room note for planGate: auto, got %v", g.log.states)
	}
}

func TestOnlyTheAuthorOrAMaintainerAnswersThePlan(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)

	// Random bystander cannot approve.
	appendComment(g, 7, forge.Comment{ID: 201, Author: "stranger", Body: "/factory plan approve", At: now.Add(5 * time.Minute)})
	tk = g.reconcile(t, tk.Name, 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview {
		t.Fatalf("stranger should not be able to approve plan: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}

	// Repository maintainer (Smana) can approve.
	appendComment(g, 7, forge.Comment{ID: 202, Author: "Smana", Body: "/factory plan approve", At: now.Add(6 * time.Minute)})
	tk = g.reconcile(t, tk.Name, 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued {
		t.Fatalf("maintainer should be able to approve plan: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

func TestClassRequiringPlanMakesTaskPlanFirst(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "# Update infra\n\n## Acceptance check\n`task check` passes.")
	tk.Spec.IssueAuthor = "alice"
	tk.Spec.Intake = &v1alpha1.TaskIntake{Class: "infra", Login: "Smana"}
	g := shippedRig(t, tk)
	g.r.Cfg.Current().Defaults.PredictedClass = "infra"
	g.r.Cfg.Current().Repositories[0].Classes["infra"] = config.Class{
		Shadow:       true,
		AllowedFiles: []string{`^infrastructure/.*$`},
		Requires:     []string{"plan"},
	}

	tk = g.reconcile(t, tk.Name, 3) // Received -> Triaged -> Queued -> Implementing (scoper)
	if tk.Spec.Outcome != config.OutcomePlanFirst {
		t.Fatalf("class requiring plan should set Outcome=plan-first, got %q", tk.Spec.Outcome)
	}
	tk = endScoperReady(g, t, tk, rid(0), nil)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview {
		t.Fatalf("expected plan gate after scoper, got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

// infraNeedsPlan makes a rig's repository hold a class that requires a plan, and its task of it: plan-first
// by policy, not by label.
func infraNeedsPlan(t *testing.T) (*rig, *v1alpha1.Task) {
	t.Helper()
	tk := issueTask("3buqdlot", 7, "# Update infra\n\n## Acceptance check\n`task check` passes.")
	tk.Spec.Intake = &v1alpha1.TaskIntake{Class: "infra", Login: "Smana"}
	g := shippedRig(t, tk)
	g.r.Cfg.Current().Defaults.PredictedClass = "infra"
	g.r.Cfg.Current().Repositories[0].Classes["infra"] = config.Class{Live: true,
		AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"plan"}}
	return g, tk
}

// implementers counts the claims of the runs that write code.
func implementers(g *rig) int {
	n := 0
	for _, s := range g.runs.specs {
		if s.Role == "implementer" || s.Role == "tester" {
			n++
		}
	}
	return n
}

// A plan-first task whose planning run leaves no plan stops and says why: no code before an approved plan.
func TestAPlanFirstTaskWithoutAPlanStops(t *testing.T) {
	rigs := map[string]func(*testing.T) (*rig, *v1alpha1.Task){
		"labelled plan-first": func(t *testing.T) (*rig, *v1alpha1.Task) { return planGateRig(t, "alice") },
		"a class requires it": infraNeedsPlan,
	}
	for name, c := range map[string]struct{ phase, reason, says, outcome string }{
		"its run budget":       {"BudgetExhausted", "budget-run", "the planning agent ran out of budget", "budget"},
		"its tool-call limit":  {"Failed", "budget_calls", "the planning agent reached its tool-call limit", "budget_calls"},
		"finished, no handoff": {"Succeeded", "agent_finished", "the planning agent finished without handing off a plan", "missing"},
	} {
		for from, rigOf := range rigs {
			t.Run(from+", "+name, func(t *testing.T) {
				g, _ := rigOf(t)
				g.reconcile(t, "3buqdlot", 3)
				tk := endScoper(t, g, c.phase, c.reason)
				if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != ReasonPlanMissing {
					t.Fatalf("got %s/%s, want Escalated/plan_missing", tk.Status.Phase, tk.Status.Reason)
				}
				if tk = g.reconcile(t, "3buqdlot", 2); implementers(g) != 0 || tk.Status.Phase != v1alpha1.PhaseEscalated {
					t.Fatalf("code started with no plan: %s, runs %+v", tk.Status.Phase, tk.Status.Runs)
				}
				said := strings.Join(eventCommentBodies(g.f, 7), "\n")
				if !strings.Contains(said, "no plan was produced: "+c.says) || !strings.Contains(said, "`/factory retry`") ||
					!strings.Contains(said, "`/factory plan skip`") {
					t.Fatalf("the issue is not told why, or what next:\n%s", said)
				}
				if !slices.ContainsFunc(g.metrics.recorded, func(m string) bool {
					return strings.HasPrefix(m, "scoper ") && strings.HasSuffix(m, " "+c.outcome)
				}) {
					t.Fatalf("outcome %s not counted: %v", c.outcome, g.metrics.recorded)
				}
			})
		}
	}
}

func TestWhoOwesAPlan(t *testing.T) {
	planFirst := func(edit func(*v1alpha1.Task)) *v1alpha1.Task {
		tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Outcome: config.OutcomePlanFirst, ScopeMode: string(config.ScopeScoper)}}
		edit(tk)
		return tk
	}
	for name, c := range map[string]struct {
		task *v1alpha1.Task
		want bool
	}{
		"plan-first":                   {planFirst(func(*v1alpha1.Task) {}), true},
		"a revised plan":               {planFirst(func(tk *v1alpha1.Task) { tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanRevised} }), true},
		"an approved plan":             {planFirst(func(tk *v1alpha1.Task) { tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanApproved} }), false},
		"a part, its scope approved":   {planFirst(func(tk *v1alpha1.Task) { tk.Spec.Scope = &v1alpha1.TaskScope{} }), false},
		"an investigation":             {planFirst(func(tk *v1alpha1.Task) { tk.Spec.ScopeMode = string(config.ScopeOff) }), false},
		"any other task":               {planFirst(func(tk *v1alpha1.Task) { tk.Spec.Outcome = config.OutcomeChange }), false},
		"its scoper alone already ran": {planFirst(func(tk *v1alpha1.Task) { tk.Status.Runs = []v1alpha1.RunRecord{{Role: "triager"}} }), true},
		"its implementer already ran":  {planFirst(func(tk *v1alpha1.Task) { tk.Status.Runs = []v1alpha1.RunRecord{{Role: "implementer"}} }), false},
	} {
		if got := planOwed(c.task); got != c.want {
			t.Errorf("%s: planOwed = %v, want %v", name, got, c.want)
		}
	}
}

// A task queued for its implementer by a release that started it without a plan stops at the upgrade; one
// whose implementer already ran goes on.
func TestATaskQueuedWithoutAPlanAtTheUpgradeStops(t *testing.T) {
	queue := func(t *testing.T, runs ...v1alpha1.RunRecord) (*rig, *v1alpha1.Task) {
		g, _ := planGateRig(t, "alice")
		tk := g.reconcile(t, "3buqdlot", 2)
		tk.Status.Scope = &v1alpha1.ScopeStatus{State: "failed"}
		tk.Status.Runs, tk.Status.NextTrigger = runs, "initial"
		if err := g.c.Status().Update(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
		return g, g.reconcile(t, "3buqdlot", 1)
	}
	scoper := v1alpha1.RunRecord{ID: rid(0), Role: "triager", Persona: "scoper", Trigger: "initial", Reason: "budget-run"}
	if g, tk := queue(t, scoper); tk.Status.Reason != ReasonPlanMissing || implementers(g) != 0 {
		t.Fatalf("%s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
	}
	coded := v1alpha1.RunRecord{ID: rid(1), Role: "implementer", Trigger: "initial", Reason: "agent_finished"}
	if g, tk := queue(t, scoper, coded); implementers(g) != 1 {
		t.Fatalf("a task already coding was stopped: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

// planQuestion is a scope that asks, with the assumption it would make.
func planQuestion() envelope.Scope {
	return envelope.Scope{State: envelope.ScopeQuestion, Task: "Move the storage layer behind an interface.",
		Question: "Which backend stays the default?", Assumptions: []string{"Postgres stays the default."},
		Touches: []string{"internal/store/store.go"}, Plan: []string{"Extract the interface"},
		Acceptance: []envelope.Acceptance{{Check: "go test ./...", Proves: "all tests pass"}}}
}

// endRun ends run n with phase and reason, then reconciles once.
func endRun(t *testing.T, g *rig, n int, phase, reason string) *v1alpha1.Task {
	t.Helper()
	g.runs.set(rid(n), phase)
	g.log.end(rid(n), phase, reason)
	return g.reconcile(t, "3buqdlot", 1)
}

// planStops are the ends that leave a plan-first task escalated with no approved plan.
var planStops = map[string]struct {
	reason string
	stop   func(*testing.T, *rig) *v1alpha1.Task
}{
	"no plan":        {ReasonPlanMissing, func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "BudgetExhausted", "budget-run") }},
	"a failed run":   {ReasonScoperFailed, func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "Failed", "agent_error") }},
	"a stop by hand": {"manual", func(t *testing.T, g *rig) *v1alpha1.Task { return endRun(t, g, 0, "Revoked", "manual") }},
	"a question": {ReasonNeedsAuthor, func(t *testing.T, g *rig) *v1alpha1.Task {
		scopeHandoff(g, 0, planQuestion())
		return endRun(t, g, 0, "Succeeded", "agent_finished")
	}},
	"two rejections": {ReasonPlanRevisionLimit, func(t *testing.T, g *rig) *v1alpha1.Task {
		tk := endScoperReady(g, t, g.reconcile(t, "3buqdlot", 0), rid(0), nil)
		appendComment(g, 7, forge.Comment{ID: 11, Author: "alice", Body: "/factory plan revise Keep the cache", At: now.Add(time.Minute)})
		tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 2), rid(1), nil)
		appendComment(g, 7, forge.Comment{ID: 12, Author: "alice", Body: "/factory plan revise Not that file either", At: now.Add(2 * time.Minute)})
		return g.reconcile(t, tk.Name, 1)
	}},
}

// Whatever stopped a plan-first task, a retry goes back to planning: the implementer never starts without an
// approved plan. A question's retry shows the plan with its assumptions.
func TestARetryOfAPlanFirstTaskPlansAgain(t *testing.T) {
	for name, s := range planStops {
		for _, cmd := range []string{cmdRetry, cmdRetryDeeper, cmdRetryRescue} {
			t.Run(name+", "+cmd, func(t *testing.T) {
				g, _ := planGateRig(t, "alice")
				g.reconcile(t, "3buqdlot", 3)
				tk := s.stop(t, g)
				if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != s.reason {
					t.Fatalf("got %s/%s, want Escalated/%s", tk.Status.Phase, tk.Status.Reason, s.reason)
				}
				if cmd == cmdRetryRescue {
					tk.Status.Profile.Harness = config.HarnessOpenCode
					if err := g.c.Status().Update(t.Context(), tk); err != nil {
						t.Fatal(err)
					}
				}
				before := len(tk.Status.Runs)
				appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmd, At: now.Add(3 * time.Minute)})
				tk = g.reconcile(t, "3buqdlot", 2)
				if implementers(g) != 0 {
					t.Fatalf("code started with no approved plan: %+v", tk.Status.Runs)
				}
				if s.reason == ReasonNeedsAuthor && cmd == cmdRetry {
					if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview || len(tk.Status.Runs) != before {
						t.Fatalf("got %s/%s after %d runs, want the plan under review", tk.Status.Phase, tk.Status.Reason, len(tk.Status.Runs))
					}
					return
				}
				if len(tk.Status.Runs) != before+1 || current(tk).Role != "triager" || tk.Status.Phase != v1alpha1.PhaseImplementing {
					t.Fatalf("%s/%s, runs %+v: want a new scoper run", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
				}
			})
		}
	}
}

// A question, then a retry: the plan is shown with the assumption it rests on, and approving it runs on it.
// planGate auto approves a ready plan only, and a task with no issue has nobody to ask.
func TestAQuestionedPlanIsShownWithItsAssumptions(t *testing.T) {
	for name, edit := range map[string]func(*rig){
		"manual": func(*rig) {},
		"auto":   func(g *rig) { g.r.Cfg.Current().Repositories[0].Workflow.PlanGate = "auto" },
	} {
		t.Run(name, func(t *testing.T) {
			g, _ := planGateRig(t, "alice")
			edit(g)
			g.reconcile(t, "3buqdlot", 3)
			scopeHandoff(g, 0, planQuestion())
			endRun(t, g, 0, "Succeeded", "agent_finished")
			if asked := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(asked, "`/factory retry`, and its plan waits for approval") {
				t.Errorf("the question does not say a retry shows a plan:\n%s", asked)
			}
			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetry, At: now.Add(time.Minute)})
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Reason != ReasonPlanReview || tk.Status.Scope == nil || tk.Status.Scope.State != "assumed" ||
				tk.Status.Retries != 1 || !slices.Contains(g.f.Removed(7), LabelNeedsAuthor) {
				t.Fatalf("%s/%s scope %+v, retries %d, removed %v", tk.Status.Phase, tk.Status.Reason, tk.Status.Scope, tk.Status.Retries, g.f.Removed(7))
			}
			said := eventCommentBodies(g.f, 7)
			for _, want := range []string{"Move the storage layer", "Which backend stays the default?", "Postgres stays the default.", "/factory plan approve"} {
				if !strings.Contains(said[len(said)-1], want) {
					t.Errorf("the plan lacks %q:\n%s", want, said[len(said)-1])
				}
			}
			appendComment(g, 7, forge.Comment{ID: 78, Author: "alice", Body: cmdPlanApprove, At: now.Add(2 * time.Minute)})
			g.reconcile(t, "3buqdlot", 2)
			if s := g.runs.specs[rid(1)]; s.Role != "implementer" || !strings.Contains(s.TaskText, "first assumption") {
				t.Fatalf("the approved plan did not run on its assumption: %+v", s)
			}
		})
	}
}

// A schedule's task has no author to ask: its question becomes a plan with assumptions, still under review.
func TestAQuestionWithNoIssueWaitsForItsPlan(t *testing.T) {
	g, _ := planGateRig(t, "")
	tk := g.reconcile(t, "3buqdlot", 3)
	tk.Spec.Issue = 0
	st := tk.Status
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	scopeHandoff(g, 0, planQuestion())
	tk = endRun(t, g, 0, "Succeeded", "agent_finished")
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != ReasonPlanReview || implementers(g) != 0 {
		t.Fatalf("got %s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
	}
}

// After two rejections a retry plans once more, with the last note, and allows one more revision. The
// revision count never goes back: the API and the CLI name the plan a decision answers by it.
func TestARetryAfterTwoRejectionsGivesOnePlanAndOneRevision(t *testing.T) {
	g, _ := planGateRig(t, "alice")
	g.reconcile(t, "3buqdlot", 3)
	tk := planStops["two rejections"].stop(t, g)
	last := eventCommentBodies(g.f, 7)
	if !strings.Contains(last[len(last)-1], "`/factory retry`") {
		t.Fatalf("the limit does not say how to plan again:\n%s", last[len(last)-1])
	}
	round := tk.Status.Plan.Revisions
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetry, At: now.Add(3 * time.Minute)})
	tk = g.reconcile(t, "3buqdlot", 2)
	if !strings.Contains(g.runs.specs[rid(2)].TaskText, "Not that file either") {
		t.Fatalf("the new plan's brief lacks the last note:\n%s", g.runs.specs[rid(2)].TaskText)
	}
	tk = endScoperReady(g, t, tk, rid(2), nil)
	if tk.Status.Reason != ReasonPlanReview || tk.Status.Plan.Revisions < round || round != 2 {
		t.Fatalf("%s, revisions %d after %d", tk.Status.Reason, tk.Status.Plan.Revisions, round)
	}
	appendComment(g, 7, forge.Comment{ID: 78, Author: "alice", Body: "/factory plan revise Smaller", At: now.Add(4 * time.Minute)})
	tk = g.reconcile(t, "3buqdlot", 2)
	if len(tk.Status.Runs) != 4 || current(tk).Role != "triager" {
		t.Fatalf("the retry allowed no revision: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	endScoperReady(g, t, tk, rid(3), nil)
	appendComment(g, 7, forge.Comment{ID: 79, Author: "alice", Body: "/factory plan revise Again", At: now.Add(5 * time.Minute)})
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != ReasonPlanRevisionLimit || implementers(g) != 0 {
		t.Fatalf("got %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

// /factory plan skip starts the code of a stopped plan-first task without a plan. A maintainer's only, and
// recorded with who asked; anyone else is refused, the issue's author included.
func TestOnlyAMaintainerSkipsThePlan(t *testing.T) {
	for name, s := range planStops {
		t.Run(name, func(t *testing.T) {
			g, _ := planGateRig(t, "alice")
			g.reconcile(t, "3buqdlot", 3)
			before := len(s.stop(t, g).Status.Runs)
			appendComment(g, 7, forge.Comment{ID: 76, Author: "alice", Body: cmdPlanSkip, At: now.Add(3 * time.Minute)})
			tk := g.reconcile(t, "3buqdlot", 1)
			said := eventCommentBodies(g.f, 7)
			if tk.Status.Phase != v1alpha1.PhaseEscalated || !strings.Contains(said[len(said)-1], "`/factory plan skip` was not acted on") {
				t.Fatalf("the author skipped the plan: %s, last comment:\n%s", tk.Status.Phase, said[len(said)-1])
			}
			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(4 * time.Minute)})
			tk = g.reconcile(t, "3buqdlot", 2)
			if len(tk.Status.Runs) != before+1 || implementers(g) != 1 {
				t.Fatalf("%s/%s after %+v: want the implementer started", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
			}
			if p := tk.Status.Plan; p == nil || p.State != PlanSkipped || p.SkippedBy != "github:smana" || !tk.Status.Profile.Resolved {
				t.Fatalf("the skip is not recorded: %+v, profile %+v", p, tk.Status.Profile)
			}
			if said = eventCommentBodies(g.f, 7); !strings.Contains(strings.Join(said, "\n"), "started without an approved plan, as @Smana asked") {
				t.Fatalf("the issue does not say so:\n%s", strings.Join(said, "\n"))
			}
		})
	}
}

// A skipped plan never satisfies a policy that requires one.
func TestASkippedPlanIsNotAPlan(t *testing.T) {
	g, _ := infraNeedsPlan(t)
	g.reconcile(t, "3buqdlot", 3)
	endRun(t, g, 0, "BudgetExhausted", "budget-run")
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(time.Minute)})
	tk := g.reconcile(t, "3buqdlot", 2)
	if implementers(g) != 1 {
		t.Fatalf("not started: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	cfg := g.r.Cfg.Current()
	if got := missingRequiredStage(ArmInputs{Task: tk}, cfg, cfg.Repositories[0].Classes["infra"]); got != reasonRequiredStageMissing {
		t.Fatalf("got %q, want %s", got, reasonRequiredStageMissing)
	}
}

// A skip posted while the scoper still runs is held until the task stops without a plan.
func TestAnEarlyPlanSkipIsHeld(t *testing.T) {
	g, _ := planGateRig(t, "alice")
	g.reconcile(t, "3buqdlot", 3)
	g.r.Now = func() time.Time { return now.Add(time.Minute) } // past the last scan for early commands
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(30 * time.Second)})
	tk := g.reconcile(t, "3buqdlot", 1)
	if len(tk.Status.Held) != 1 || tk.Status.Held[0].Command != "skip-plan" {
		t.Fatalf("held %+v", tk.Status.Held)
	}
	endRun(t, g, 0, "BudgetExhausted", "budget-run")
	if tk = g.reconcile(t, "3buqdlot", 2); implementers(g) != 1 {
		t.Fatalf("the held skip did not start the work: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
}

// /factory plan split on a plan that proposes no parts is answered, and the plan stays under review.
func TestAPlanSplitWithNoSplitStaysInReview(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = g.reconcile(t, tk.Name, 3)
	tk = endScoperReady(g, t, tk, rid(0), nil)
	appendComment(g, 7, forge.Comment{ID: 101, Author: "alice", Body: cmdPlanSplit, At: now.Add(time.Minute)})
	tk = g.reconcile(t, tk.Name, 1)
	said := eventCommentBodies(g.f, 7)
	if tk.Status.Reason != ReasonPlanReview || tk.Status.Plan.State != PlanProposed || !strings.Contains(said[len(said)-1], "no split was proposed") {
		t.Fatalf("%s/%s, plan %+v, last comment:\n%s", tk.Status.Phase, tk.Status.Reason, tk.Status.Plan, said[len(said)-1])
	}
	appendComment(g, 7, forge.Comment{ID: 102, Author: "alice", Body: cmdPlanApprove, At: now.Add(2 * time.Minute)})
	if g.reconcile(t, tk.Name, 2); implementers(g) != 1 {
		t.Fatal("the plan could not be approved afterwards")
	}
}

// A deeper retry of a plan-first task that has no room, or never ran, goes back to Triaged as a plain retry
// does: its room and its dependencies are checked before the scoper starts.
func TestADeeperRetryBeforeAnyRunIsTriagedAgain(t *testing.T) {
	deeper := forge.Comment{ID: 77, Author: "Smana", Body: cmdRetryDeeper, At: now.Add(time.Minute)}

	t.Run("a foreign room", func(t *testing.T) {
		g, _ := planGateRig(t, "alice")
		foreign := &roomv1.Room{ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot", Namespace: "agent-system"},
			Spec: roomv1.RoomSpec{Owner: "human:someone", Driver: "human:someone", DataClass: "public", Repository: "Smana/cloud-native-ref"}}
		if err := g.c.Create(t.Context(), foreign); err != nil {
			t.Fatal(err)
		}
		if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != "foreign_room" {
			t.Fatalf("%s/%s", tk.Status.Phase, tk.Status.Reason)
		}
		if err := g.c.Delete(t.Context(), foreign); err != nil {
			t.Fatal(err)
		}
		appendComment(g, 7, deeper)
		if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseTriaged {
			t.Fatalf("%s with room %q, want Triaged", tk.Status.Phase, tk.Status.RoomRef)
		}
		tk := g.reconcile(t, "3buqdlot", 2)
		if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.RoomRef != "3buqdlot" || current(tk).Role != "triager" {
			t.Fatalf("%s, room %q, runs %+v: want the scoper", tk.Status.Phase, tk.Status.RoomRef, tk.Status.Runs)
		}
	})

	t.Run("a question at intake, its dependency open", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "# Refactor storage\n\nIt looks stale.")
		tk.Spec.Outcome, tk.Spec.DependsOn = config.OutcomePlanFirst, []int32{12}
		g := shippedRig(t, tk)
		g.r.Cfg.Current().Outcomes = []string{config.OutcomeChange, config.OutcomePlanFirst}
		g.f.SetIssue(forge.Issue{Number: 7, State: "OPEN"})
		g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
		if tk = g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != ReasonNeedsAuthor || len(tk.Status.Runs) != 0 {
			t.Fatalf("%s/%s", tk.Status.Phase, tk.Status.Reason)
		}
		appendComment(g, 7, deeper)
		tk = g.reconcile(t, "3buqdlot", 3)
		if tk.Status.Phase != v1alpha1.PhaseTriaged || tk.Status.Reason != ReasonWaitingDependency || len(g.runs.specs) != 0 {
			t.Fatalf("%s/%s with %d runs, want the dependency awaited", tk.Status.Phase, tk.Status.Reason, len(g.runs.specs))
		}
	})
}

// The release before this rule left the rejected plan in status.scope at plan_revision_limit. One retry plans
// again all the same, and a skip starts the code without that plan.
func TestARejectedPlanAnOlderReleaseKeptIsDropped(t *testing.T) {
	for _, cmd := range []string{cmdRetry, cmdRetryDeeper, cmdRetryRescue, cmdPlanSkip} {
		t.Run(cmd, func(t *testing.T) {
			g, tk := planGateRig(t, "alice")
			tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
			setStatus(t, g, tk.Name, func(tk *v1alpha1.Task) {
				tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, ReasonPlanRevisionLimit
				tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanEscalated, Revisions: 1}
				if cmd == cmdRetryRescue {
					tk.Status.Profile.Harness = config.HarnessOpenCode
				}
			})
			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmd, At: now.Add(time.Minute)})
			tk = g.reconcile(t, tk.Name, 2)
			if len(tk.Status.Runs) != 2 {
				t.Fatalf("%s/%s after %+v: want one more run", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
			}
			if cmd != cmdPlanSkip {
				if current(tk).Role != "triager" {
					t.Fatalf("got a %s run, want the scoper", current(tk).Role)
				}
				return
			}
			if s := g.runs.specs[rid(1)]; s.Role != "implementer" || strings.Contains(s.TaskText, "without changing public signatures") {
				t.Fatalf("the %s codes the plan its author rejected:\n%s", s.Role, s.TaskText)
			}
		})
	}
}

// A held skip answers the wait it was posted in: a plan that reaches review ends it, and that plan's review
// comment names it, so rejecting the plan twice starts no code.
func TestAHeldPlanSkipEndsWhenAPlanReachesReview(t *testing.T) {
	g, _ := planGateRig(t, "alice")
	g.reconcile(t, "3buqdlot", 3)
	g.r.Now = func() time.Time { return now.Add(time.Minute) } // past the last scan for early commands
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(30 * time.Second)})
	if tk := g.reconcile(t, "3buqdlot", 1); len(tk.Status.Held) != 1 {
		t.Fatalf("held %+v", tk.Status.Held)
	}
	tk := planStops["two rejections"].stop(t, g)
	if len(tk.Status.Held) != 0 || !slices.Contains(tk.Status.Handled, 77) {
		t.Errorf("the skip outlived the plan: held %+v, handled %v", tk.Status.Held, tk.Status.Handled)
	}
	if !commentWith(eventCommentBodies(g.f, 7), "**Posted before this plan existed, not applied:** `/factory plan skip` by @Smana") {
		t.Errorf("the plan's comment does not name the skip: %q", eventCommentBodies(g.f, 7))
	}
	if tk = g.reconcile(t, "3buqdlot", 2); implementers(g) != 0 || tk.Status.Reason != ReasonPlanRevisionLimit {
		t.Errorf("%s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
	}
}

// A deeper retry the caps refuse changes nothing: the next scoper still chooses the workflow.
func TestARefusedDeeperRetryLeavesTheWorkflowToTheScoper(t *testing.T) {
	g, _ := planGateRig(t, "alice")
	c := g.r.Cfg.Current()
	c.Evaluation.Mode = config.EvaluationApply
	fr := c.Tiers["frontier"]
	fr.TaskUSD = 13.60
	c.Tiers["frontier"] = fr
	g.reconcile(t, "3buqdlot", 3)
	tk := planStops["no plan"].stop(t, g)
	st := tk.Status
	tk.Spec.MaxMicroUSD = 2_000_000 // capped at $2.00: a step to careful does not fit
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetryDeeper, At: now.Add(time.Minute)})
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseEscalated || !slices.Contains(tk.Status.Handled, 77) {
		t.Fatalf("not refused: %s/%s", tk.Status.Phase, tk.Status.Reason)
	}
	if tk.Status.Profile.Resolved {
		t.Errorf("the refused retry settled the workflow: %+v", tk.Status.Profile)
	}
	appendComment(g, 7, forge.Comment{ID: 78, Author: "Smana", Body: cmdRetry, At: now.Add(2 * time.Minute)})
	g.reconcile(t, "3buqdlot", 2)
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "careful", "it moves a public interface"
	scopeHandoff(g, 1, sc)
	tk = endRun(t, g, 1, "Succeeded", "agent_finished")
	if p := tk.Status.Profile; tk.Status.Reason != ReasonPlanReview || p.Name != "careful" || p.Source != "scoper" {
		t.Fatalf("%s/%s, profile %+v: want the scoper's choice", tk.Status.Phase, tk.Status.Reason, p)
	}
}

// The Task CRD allows a revision note of 1024 characters: a longer comment is cut, on a character, or the API
// server refuses the status on every pass.
func TestALongRevisionNoteFitsTheCRD(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
	appendComment(g, 7, forge.Comment{ID: 101, Author: "alice", Body: "/factory plan revise " + strings.Repeat("é", 1500), At: now.Add(time.Minute)})
	tk = g.reconcile(t, tk.Name, 1)
	note := tk.Status.Plan.RevisionNote
	if n := utf8.RuneCountInString(note); n != 1024 || !utf8.ValidString(note) || !strings.HasPrefix(note, "éé") {
		t.Fatalf("a note of %d characters, valid %v", n, utf8.ValidString(note))
	}
}

// An approved split settles the plan: its parent owes none, so a skip there is answered as never applicable,
// while its parts run and once it is escalated.
func TestAPlanSkipOnAnApprovedSplitIsAnswered(t *testing.T) {
	for _, phase := range []string{v1alpha1.PhaseSplit, v1alpha1.PhaseEscalated} {
		t.Run(phase, func(t *testing.T) {
			g, tk := planGateRig(t, "alice")
			tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
			tk.Status.Phase, tk.Status.Reason, tk.Status.Plan.State = phase, "", PlanSplit
			if phase == v1alpha1.PhaseEscalated {
				tk.Status.Reason = ReasonBudgetFamily
			}
			tk.Status.Split = &v1alpha1.SplitStatus{State: SplitApproved, Seq: 1, Of: 2, ApprovedBy: "github:smana"}
			g.r.Now = func() time.Time { return now.Add(time.Minute) } // past the last scan for early commands
			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdPlanSkip, At: now.Add(30 * time.Second)})
			g.r.holdCommands(t.Context(), g.r.Cfg.Current(), tk)
			if len(tk.Status.Held) != 0 || !slices.Contains(tk.Status.Handled, 77) ||
				!slices.ContainsFunc(tk.Status.Outbox, func(n v1alpha1.Narration) bool {
					return strings.Contains(n.Body, "`/factory plan skip` was not acted on: this task does not wait for a plan")
				}) {
				t.Fatalf("held %+v, handled %v: want the skip answered", tk.Status.Held, tk.Status.Handled)
			}
		})
	}
}

// The release before this rule kept the rejected plan's parts too. The plan a retry brings proposes none, so
// /factory plan split has no parts to approve.
func TestARejectedPlansPartsAreDropped(t *testing.T) {
	for _, cmd := range []string{cmdRetry, cmdRetryDeeper, cmdRetryRescue} {
		t.Run(cmd, func(t *testing.T) {
			g, tk := planGateRig(t, "alice")
			tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
			setStatus(t, g, tk.Name, func(tk *v1alpha1.Task) {
				tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, ReasonPlanRevisionLimit
				tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanEscalated, Revisions: 1}
				tk.Status.Split = &v1alpha1.SplitStatus{State: SplitProposed, Seq: tk.Status.Scope.Seq, Of: 2}
				if cmd == cmdRetryRescue {
					tk.Status.Profile.Harness = config.HarnessOpenCode
				}
			})
			appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmd, At: now.Add(time.Minute)})
			tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 2), rid(1), nil)
			if tk.Status.Reason != ReasonPlanReview {
				t.Fatalf("%s/%s", tk.Status.Phase, tk.Status.Reason)
			}
			appendComment(g, 7, forge.Comment{ID: 78, Author: "Smana", Body: cmdPlanSplit, At: now.Add(2 * time.Minute)})
			tk = g.reconcile(t, tk.Name, 1)
			if tk.Status.Reason != ReasonPlanReview || !commentWith(eventCommentBodies(g.f, 7), "no split was proposed") {
				t.Fatalf("%s/%s, split %+v: the old plan's parts were approved", tk.Status.Phase, tk.Status.Reason, tk.Status.Split)
			}
		})
	}
}

// The release before this rule left the count at the limit as it was, and the decision that reached it on record.
// The plan a retry brings is a round of its own, so the API and the CLI can answer it.
func TestAPlanAfterAnOlderReleasesLimitIsANewRound(t *testing.T) {
	g, tk := planGateRig(t, "alice")
	tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
	setStatus(t, g, tk.Name, func(tk *v1alpha1.Task) {
		tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, ReasonPlanRevisionLimit
		tk.Status.Plan = &v1alpha1.PlanGateStatus{State: PlanEscalated, Revisions: 1} // the last decision's round
	})
	appendComment(g, 7, forge.Comment{ID: 77, Author: "Smana", Body: cmdRetry, At: now.Add(time.Minute)})
	tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 2), rid(1), nil)
	if tk.Status.Reason != ReasonPlanReview || tk.Status.Plan.Revisions != 2 {
		t.Fatalf("%s/%s, plan %+v: want round 2", tk.Status.Phase, tk.Status.Reason, tk.Status.Plan)
	}
}

// A skip sent while a plan is under review is answered at once and never held: the review's own answers decide,
// so rejecting every plan up to the limit starts no code.
func TestAPlanSkipDuringAReviewIsAnsweredNotHeld(t *testing.T) {
	for name, revised := range map[string]bool{"the first plan": false, "the revised plan": true} {
		t.Run(name, func(t *testing.T) {
			g, tk := planGateRig(t, "alice")
			clock, id := now, int64(100)
			g.r.Now = func() time.Time { return clock }
			say := func(who, body string, passes int) {
				clock, id = clock.Add(2*time.Minute), id+1
				appendComment(g, 7, forge.Comment{ID: id, Author: who, Body: body, At: clock})
				tk = g.reconcile(t, tk.Name, passes)
			}
			revise := func() {
				say("alice", "/factory plan revise Smaller", 2)
				tk = endScoperReady(g, t, tk, rid(1), nil)
			}
			tk = endScoperReady(g, t, g.reconcile(t, tk.Name, 3), rid(0), nil)
			if revised {
				revise()
			}
			say("Smana", cmdPlanSkip, 1)
			if tk.Status.Reason != ReasonPlanReview || len(tk.Status.Held) != 0 || !slices.Contains(tk.Status.Handled, id) {
				t.Errorf("%s/%s, held %+v: want the skip answered", tk.Status.Phase, tk.Status.Reason, tk.Status.Held)
			}
			if said := eventCommentBodies(g.f, 7); !commentWith(said, "`/factory plan skip` was not acted on: a plan is waiting for an answer") ||
				!strings.Contains(said[len(said)-1], cmdPlanApprove) || !strings.Contains(said[len(said)-1], cmdPlanRevise) {
				t.Errorf("the reply does not name the plan's answers:\n%s", said[len(said)-1])
			}
			if !revised {
				revise()
			}
			say("alice", "/factory plan revise Smaller still", 3)
			if tk.Status.Reason != ReasonPlanRevisionLimit || implementers(g) != 0 {
				t.Errorf("%s/%s with %d implementer runs", tk.Status.Phase, tk.Status.Reason, implementers(g))
			}
		})
	}
}
