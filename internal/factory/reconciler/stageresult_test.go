// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/runs"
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

			// A later run that says nothing replaces it: no judge read what that run left.
			g.log.verdict(rid(1), "changes", head1, "Add a test.")
			g.finish(rid(1), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 2)
			g.f.SetPR(pr12At(head2))
			g.log.handoff(rid(2), head2)
			g.finish(rid(2), "Succeeded", "agent_finished")
			wantResult(t, g.reconcile(t, "3buqdlot", 1), "judge", ResultSkipped, rid(2), "")
		})
	}
}

// The harness reports what its judge used, so the judge has its own line and the implementer's is without it.
// Only the split moves: the stages still add up to what the gateway metered.
func TestTheJudgesCostIsItsOwnLine(t *testing.T) {
	flash := config.Price{Input: 0.07, CacheRead: 0.01, Output: 0.4}
	served, alias := map[string]config.Price{"glm-5.3-flash": flash}, map[string]config.Price{config.DefaultJudge: flash}
	used := func(in int64) *envelope.JudgeUsage {
		return &envelope.JudgeUsage{Model: "glm-5.3-flash", InputTokens: in, CachedTokens: 1000, OutputTokens: 200}
	}
	for name, tc := range map[string]struct {
		prices map[string]config.Price
		used   *envelope.JudgeUsage
		judge  int64
	}{
		"priced by the model that served it": {served, used(9000), 650},
		"priced by its alias":                {alias, used(9000), 650},
		"never more than the run cost":       {served, used(90_000_000), 400_000},
		"no price for its model":             {map[string]config.Price{"glm-5.3": flash}, used(9000), 0},
		"an older harness reports none":      {served, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, issueTask("3buqdlot", 7, "x"))
			g.r.Triage = staticWith("pair")
			g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Judge: config.DefaultJudge}}
			g.r.Cfg.Current().Meter.Prices = tc.prices
			g.r.Costs = fakeCosts{rid(0): {MicroUSD: 400_000}}
			g.reconcile(t, "3buqdlot", 3)
			g.f.SetBranch("agent/3buqdlot", 12)
			g.f.SetPR(pr12At(head1))
			g.log.handoff(rid(0), head1)
			for i, word := range []string{"not_yet", "met"} { // each verdict carries the run's total so far
				ev := judgeEvent(int64(len(g.log.evs)+1), rid(0), word, "because")
				if tc.used != nil {
					so := *tc.used
					if i == 0 {
						so.InputTokens, so.OutputTokens = so.InputTokens/2, so.OutputTokens/2
					}
					var p envelope.MessagePayload
					_ = json.Unmarshal(ev.Payload, &p)
					p.JudgeUsage = &so
					ev.Payload, _ = json.Marshal(p)
				}
				g.log.evs = append(g.log.evs, ev)
			}
			g.finish(rid(0), "Succeeded", "agent_finished")
			tk := g.reconcile(t, "3buqdlot", 2)
			judge, implement := stageRecord(tk, "judge"), stageRecord(tk, "implement")
			if judge.MicroUSD != tc.judge || implement.MicroUSD != 400_000-tc.judge || judge.Result != ResultPassed {
				t.Errorf("judge %+v, implement %+v: want %d µ$ on the judge's line and the rest of 400000 on the implementer's", judge, implement, tc.judge)
			}
			var sum int64
			for _, st := range tk.Status.Stages {
				sum += st.MicroUSD
			}
			if sum != 400_000 || tk.Status.Usage.CostMicroUSD != 400_000 {
				t.Errorf("the stages add up to %d µ$ and the task to %d, want the metered 400000", sum, tk.Status.Usage.CostMicroUSD)
			}

			// A revision with no verdict of its own keeps the first run's split, and adds nothing to it.
			g.r.Costs = fakeCosts{rid(0): {MicroUSD: 400_000}, rid(2): {MicroUSD: 100_000}}
			g.log.verdict(rid(1), "changes", head1, "Add a test.")
			g.finish(rid(1), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 2)
			g.f.SetPR(pr12At(head2))
			g.log.handoff(rid(2), head2)
			g.finish(rid(2), "Succeeded", "agent_finished")
			tk = g.reconcile(t, "3buqdlot", 1)
			if judge, implement := stageRecord(tk, "judge"), stageRecord(tk, "implement"); judge.MicroUSD != tc.judge || implement.MicroUSD != 500_000-tc.judge {
				t.Errorf("after a second run: judge %+v, implement %+v, want %d and %d µ$", judge, implement, tc.judge, 500_000-tc.judge)
			}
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

// infraGate is the gate's inputs for tk's open pull request on head1, which changes infrastructure/app.yaml: every
// condition holds but the stages its live class requires.
func infraGate(c *config.Config, tk *v1alpha1.Task) ArmInputs {
	return ArmInputs{Cfg: c, Task: tk, ReportedHead: head1, Verifiers: verifiers(tk), DiffRead: true,
		Stats: []forge.FileStat{{Path: "infrastructure/app.yaml", Additions: 2}},
		PR: forge.PR{Number: 12, BaseRef: "main", HeadSHA: head1, Author: c.AgentsLogin,
			HeadMessage: "update\n\nAgent-Run: " + rid(0)},
		Checks: forge.Checks{Runs: []forge.Check{
			{Name: "Pre-commit checks", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
			{Name: "Kubernetes validation", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"}},
			Statuses: []forge.Status{{Context: "policy-bot: main", State: "SUCCESS", Creator: "ogenki-merge-gate[bot]"}}}}
}

// The gate counts a required stage by its record and nothing else: not a scope, not a configured judge.
func TestARequiredStageCountsOnlyWhenItPassed(t *testing.T) {
	scope := func(state string) func(*v1alpha1.Task) {
		return func(tk *v1alpha1.Task) { tk.Status.Scope = &v1alpha1.ScopeStatus{State: state, Seq: 3} }
	}
	record := func(result, commit string) func(*v1alpha1.Task, string) {
		return func(tk *v1alpha1.Task, stage string) {
			tk.Status.Stages = []v1alpha1.StageRecord{{Stage: stage, Result: result, Run: rid(0), Commit: commit}}
		}
	}
	configured := func(tk *v1alpha1.Task) {
		tk.Spec.Loop = &v1alpha1.Loop{StallSteps: 80, JudgeModel: config.DefaultJudge}
	}
	for name, tc := range map[string]struct {
		stage string
		edit  func(*v1alpha1.Task)
		with  func(*v1alpha1.Task, string)
		arms  bool
		says  string // in the hand-off
	}{
		"plan: a failed scope":           {"plan", scope("failed"), record(ResultFailed, ""), false, "`plan` failed"},
		"plan: a missing scope":          {"plan", scope("missing"), record(ResultFailed, ""), false, "`plan` failed"},
		"plan: an assumed scope":         {"plan", scope("assumed"), record(ResultFailed, ""), false, "`plan` failed"},
		"plan: in flight at the upgrade": {"plan", scope("ready"), nil, false, "`plan` has no recorded result"},
		"plan: skipped":                  {"plan", scope("missing"), record(ResultSkipped, ""), false, "`plan` was skipped"},
		"plan: approved":                 {"plan", scope("ready"), record(ResultPassed, ""), true, ""},
		"judge: configured, no verdict":  {"judge", configured, record(ResultSkipped, ""), false, "`judge` was skipped"},
		"judge: configured, no record":   {"judge", configured, nil, false, "`judge` has no recorded result"},
		"judge: not met":                 {"judge", configured, record(ResultFailed, head1), false, "`judge` failed"},
		"judge: another commit":          {"judge", configured, record(ResultPassed, head2), false, "`judge` passed on `" + head2[:7] + "`, not on this commit"},
		"judge: no reported commit":      {"judge", configured, record(ResultPassed, ""), false, "`judge` has no recorded result"},
		"judge: met on the head":         {"judge", configured, record(ResultPassed, head1), true, ""},
		"review: another commit":         {"review", nil, record(ResultPassed, head2), false, "`review` passed on `" + head2[:7] + "`, not on this commit"},
		"review: approved":               {"review", nil, record(ResultPassed, head1), true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, "# Change infra\n\n## Acceptance check\n`task check` passes.")
			g := shippedRig(t, tk)
			c := g.r.Cfg.Current()
			c.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{tc.stage}}
			tk = g.reconcile(t, tk.Name, 3)
			tk.Status.Verdict, tk.Status.PullRequest = "approve", &v1alpha1.PullRequestRef{Number: 12, HeadSHA: head1}
			tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Verdict: "approve", HeadSHA: head1})
			tk.Status.Stages = nil
			if tc.edit != nil {
				tc.edit(tk)
			}
			if tc.with != nil {
				tc.with(tk, tc.stage)
			}
			d := DecideArm(infraGate(c, tk))
			if arms := d.Verdict == "arm"; arms != tc.arms {
				t.Fatalf("%s %q (considered %s), want armed %v", d.Verdict, d.Reason, d.Rows.Considered, tc.arms)
			}
			if tc.arms {
				return
			}
			if !strings.Contains(d.Rows.Considered, "infra:"+reasonRequiredStageMissing) {
				t.Fatalf("considered %q, want infra refused for its stage", d.Rows.Considered)
			}
			ev := g.r.withRecord(c, narrate.WaitingForHuman(tk, d.Reason), tk, d, head1)
			if !strings.Contains(ev.Body, tc.says) || !strings.Contains(tk.Status.PullRequest.Decision, tc.says) {
				t.Fatalf("the hand-off does not say %q:\n%s", tc.says, ev.Body)
			}
		})
	}
}

// A judge runs inside the implementer's run: one the diff requires afterwards cannot run, so a maintainer decides.
func TestAJudgeRequiredByTheDiffGoesToAMaintainer(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "# Change infra\n\n## Acceptance check\n`task check` passes.")
	g := shippedRig(t, tk)
	c := g.r.Cfg.Current()
	c.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"judge"}}
	g.reconcile(t, tk.Name, 3)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.f.SetFileStats(forge.FileStat{Path: "infrastructure/app.yaml", Additions: 2})
	g.finish(rid(0), "Succeeded", "agent_finished")
	g.reconcile(t, "3buqdlot", 2)
	g.log.verdict(rid(1), "approve", head1, "ok")
	g.finish(rid(1), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 1)

	if req := tk.Status.Profile.Requires; req == nil || !slices.Contains(req.Unmet, "judge") || tk.Spec.Loop != nil && tk.Spec.Loop.JudgeModel != "" {
		t.Fatalf("requires %+v, loop %+v: want the judge unmet, and none configured", req, tk.Spec.Loop)
	}
	said := strings.Join(append(slices.Collect(maps.Values(g.log.states)), eventCommentBodies(g.f, 7)...), "\n")
	if strings.Contains(said, "running judge") || !strings.Contains(said, "`judge` runs inside the implementer's run, so it will not run now, and a maintainer decides") {
		t.Fatalf("the room and the issue say:\n%s", said)
	}
	d := DecideArm(infraGate(c, tk))
	if d.Verdict != "human" || d.Reason != reasonRequiredStageMissing {
		t.Fatalf("%s %q, want a maintainer", d.Verdict, d.Reason)
	}
	if ev := g.r.withRecord(c, narrate.WaitingForHuman(tk, d.Reason), tk, d, head1); !strings.Contains(ev.Body, "Required stages: `judge` did not run") {
		t.Fatalf("the hand-off:\n%s", ev.Body)
	}
}

// judgedRig is a task whose live policy requires the judge and the reviewer, its implementer's run rid(0) started
// and its pull request open on head1.
func judgedRig(t *testing.T) *rig {
	t.Helper()
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Triage = staticWith("pair")
	c := g.r.Cfg.Current()
	c.AgentsLogin = agentsApp
	c.Loops = map[string]config.Loop{"default": {Judge: config.DefaultJudge}}
	c.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"judge", "review"}}
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.f.SetFileStats(forge.FileStat{Path: "infrastructure/app.yaml", Additions: 2})
	g.f.SetCommits(12, agentCommit(head1))
	g.f.SetActivity("agent/3buqdlot", appCreated(head1))
	return g
}

func (g *rig) judge(run, verdict string) {
	g.log.evs = append(g.log.evs, judgeEvent(int64(len(g.log.evs)+1), run, verdict, "because"))
}

// revised is judgedRig past a run judged met on head1 and a reviewer that asked for changes: rid(2) is running.
func revised(t *testing.T) *rig {
	t.Helper()
	g := judgedRig(t)
	g.log.handoff(rid(0), head1)
	g.judge(rid(0), "met")
	g.finish(rid(0), "Succeeded", "agent_finished")
	wantResult(t, g.reconcile(t, "3buqdlot", 2), "judge", ResultPassed, rid(0), head1)
	g.log.verdict(rid(1), "changes", head1, "Add a test.")
	g.finish(rid(1), "Succeeded", "agent_finished")
	if tk := g.reconcile(t, "3buqdlot", 2); current(tk).ID != rid(2) || current(tk).Role != "implementer" {
		t.Fatalf("setup: %+v", tk.Status.Runs)
	}
	return g
}

// approved has reviewer rid(n) approve head, and returns the gate's decision on it.
func (g *rig) approved(t *testing.T, n int, head string) (*v1alpha1.Task, ArmDecision) {
	t.Helper()
	tk := g.reconcile(t, "3buqdlot", 1)
	if current(tk).ID != rid(n) || current(tk).Role != "reviewer" {
		t.Fatalf("setup: no reviewer %d: %s %q %+v", n, tk.Status.Phase, tk.Status.Reason, tk.Status.Runs)
	}
	g.log.verdict(rid(n), "approve", head, "ok")
	g.finish(rid(n), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 1)
	return tk, g.decide(t, tk, head)
}

func (g *rig) decide(t *testing.T, tk *v1alpha1.Task, head string) ArmDecision {
	t.Helper()
	in := infraGate(g.r.Cfg.Current(), tk)
	in.PR.HeadSHA = head
	var err error
	if in.ReportedHead, err = g.r.reportedHead(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	return DecideArm(in)
}

func wantMaintainer(t *testing.T, tk *v1alpha1.Task, d ArmDecision, says string) {
	t.Helper()
	if d.Verdict == "arm" || !strings.Contains(d.Rows.Considered, "infra:"+reasonRequiredStageMissing) {
		t.Fatalf("%s %q (considered %s) with the judge's record %+v, want a maintainer", d.Verdict, d.Reason, d.Rows.Considered, stageRecord(tk, "judge"))
	}
	if got := strings.Join(missingStages(tk, []string{"judge", "review"}, head1), ", "); !strings.Contains(got, says) {
		t.Fatalf("the gate says %q, want %q", got, says)
	}
}

func wantArmed(t *testing.T, tk *v1alpha1.Task, d ArmDecision) {
	t.Helper()
	if d.Verdict != "arm" {
		t.Fatalf("%s %q (considered %s), stages %+v: want it armed", d.Verdict, d.Reason, d.Rows.Considered, tk.Status.Stages)
	}
}

// unreadLog fails the next fails reads that hit selects; cut answers them with a log that never ends instead.
type unreadLog struct {
	*fakeLog
	hit   func(after int64, keep func(envelope.Event) bool) bool
	fails *int
	cut   bool
}

func (l unreadLog) EventsSince(ctx context.Context, room string, after int64, keep func(envelope.Event) bool) ([]envelope.Event, int64, error) {
	if keep == nil || *l.fails == 0 || !l.hit(after, keep) {
		return l.fakeLog.EventsSince(ctx, room, after, keep)
	}
	if l.cut {
		return nil, after + 1, nil
	}
	*l.fails--
	return nil, after, errors.New("connection reset")
}

// unread makes the next n reads of run's judge verdict fail, or of the reported head.
func (g *rig) unread(run string, head bool, n int) unreadLog {
	return unreadLog{fakeLog: g.log, fails: &n, hit: func(after int64, keep func(envelope.Event) bool) bool {
		verdict := keep(judgeEvent(1, run, "met", ""))
		handoff := keep(envelope.Event{RunID: run, Type: envelope.Handoff, Origin: envelope.OriginClient,
			Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + run}})
		if head {
			return after == 0 && handoff && !verdict
		}
		return verdict && !handoff && !keep(envelope.Event{RunID: run, Type: envelope.Message, Origin: envelope.OriginBroker})
	}}
}

// A run that dies before it hands off takes its verdict with it: the run that resumes it is judged on its own.
func TestALostRunsVerdictIsNotTheResumedRuns(t *testing.T) {
	for name, met := range map[string]bool{"the resumed run has no verdict": false, "the resumed run is judged met": true} {
		t.Run(name, func(t *testing.T) {
			g := judgedRig(t)
			g.judge(rid(0), "met")
			g.lose(rid(0), runs.ReasonPodLost)
			if tk := g.reconcile(t, "3buqdlot", 2); current(tk).ID != rid(1) || current(tk).Trigger != "resume" {
				t.Fatalf("setup: %+v", tk.Status.Runs)
			}
			g.f.SetPR(pr12At(head2))
			g.log.handoff(rid(1), head2)
			if met {
				g.judge(rid(1), "met")
			}
			g.finish(rid(1), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 1)
			tk, d := g.approved(t, 2, head2)
			if met {
				wantArmed(t, tk, d)
				return
			}
			wantMaintainer(t, tk, d, "`judge` was skipped")
		})
	}
}

// Every end of a later run replaces the pass of the run before it, on the same commit too.
func TestALaterRunsEndReplacesAnOldPass(t *testing.T) {
	for name, tc := range map[string]struct{ word, phase, reason, says string }{
		"not_met, no verdict":     {"", "Failed", envelope.EndNotMet, "`judge` failed"},
		"finished, no verdict":    {"", "Succeeded", "agent_finished", "`judge` was skipped"},
		"stalled, no verdict":     {"", "Failed", envelope.EndStalled, "`judge` was skipped"},
		"not_met after a met":     {"met", "Failed", envelope.EndNotMet, "`judge` failed"},
		"finished, a not_yet":     {"not_yet", "Succeeded", "agent_finished", "`judge` failed"},
		"finished, an impossible": {"impossible", "Succeeded", "agent_finished", "`judge` failed"},
	} {
		t.Run(name, func(t *testing.T) {
			g := revised(t)
			if tc.word != "" {
				g.judge(rid(2), tc.word)
			}
			g.finish(rid(2), tc.phase, tc.reason)
			g.reconcile(t, "3buqdlot", 1)
			tk, d := g.approved(t, 3, head1)
			wantMaintainer(t, tk, d, tc.says)
		})
	}
}

// judge_impossible escalates, and records that the judge failed.
func TestAnImpossibleTaskFailedItsJudge(t *testing.T) {
	g := revised(t)
	g.finish(rid(2), "Failed", envelope.EndJudgeImpossible)
	wantResult(t, g.reconcile(t, "3buqdlot", 1), "judge", ResultFailed, rid(2), head1)
}

// A verdict that cannot be read is waited for, then forgotten: it is neither a pass nor the pass before it.
func TestAnUnreadVerdictNeverLeavesAnOldPass(t *testing.T) {
	pass := func(g *rig) error {
		_, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot"))
		return err
	}
	t.Run("one failed read, then a not_yet", func(t *testing.T) {
		g := revised(t)
		g.judge(rid(2), "not_yet")
		g.finish(rid(2), "Succeeded", "agent_finished")
		g.r.Rooms = g.unread(rid(2), false, 1)
		_ = pass(g)
		if tk := g.get(t); tk.Status.Phase == v1alpha1.PhaseImplementing { // the pass retries
			g.reconcile(t, "3buqdlot", 1)
		}
		tk, d := g.approved(t, 3, head1)
		wantMaintainer(t, tk, d, "`judge` failed")
	})
	t.Run("a log too long to read", func(t *testing.T) {
		g := revised(t)
		g.judge(rid(2), "not_yet")
		g.finish(rid(2), "Succeeded", "agent_finished")
		l := g.unread(rid(2), false, 1)
		l.cut = true
		g.r.Rooms = l
		g.reconcile(t, "3buqdlot", 1) // it only grows: nothing to wait for
		tk, d := g.approved(t, 3, head1)
		wantMaintainer(t, tk, d, "`judge` has no recorded result")
	})
	t.Run("a room that stays unreadable", func(t *testing.T) {
		g := revised(t)
		g.judge(rid(2), "met")
		g.finish(rid(2), "Succeeded", "agent_finished")
		g.r.Rooms = g.unread(rid(2), false, 1000)
		err := pass(g)
		g.r.Now = func() time.Time { return now.Add(roomLogPatience - time.Second) }
		if tk := g.get(t); err == nil || pass(g) == nil || tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.Reason != "waiting_room_log" {
			t.Fatalf("%v: %s %q, want it waited for", err, tk.Status.Phase, tk.Status.Reason)
		}
		if n := strings.Count(strings.Join(g.metrics.recorded, "\n"), "loop_run "); n != 1 { // rid(0)'s
			t.Fatalf("%d loop runs counted while the verdict is waited for, want 1", n)
		}
		g.r.Now = func() time.Time { return now.Add(roomLogPatience) }
		g.reconcile(t, "3buqdlot", 1)
		tk, d := g.approved(t, 3, head1)
		wantMaintainer(t, tk, d, "`judge` has no recorded result")
	})
}

// One failed room read costs a pass nothing: the verdict's, or the commit's.
func TestOneFailedReadKeepsAPass(t *testing.T) {
	for name, head := range map[string]bool{"the verdict": false, "the commit": true} {
		t.Run(name, func(t *testing.T) {
			g := judgedRig(t)
			g.log.handoff(rid(0), head1)
			g.judge(rid(0), "met")
			g.finish(rid(0), "Succeeded", "agent_finished")
			g.r.Rooms = g.unread(rid(0), head, 1)
			_, _ = g.r.Reconcile(t.Context(), reqFor("3buqdlot"))
			if tk := g.get(t); tk.Status.Phase == v1alpha1.PhaseImplementing {
				g.reconcile(t, "3buqdlot", 1)
			}
			tk, d := g.approved(t, 1, head1)
			wantArmed(t, tk, d)
		})
	}
}

// The honest path: judged met, reviewed, armed, also when the factory restarts before it wrote the record.
func TestAJudgedAndReviewedHeadArms(t *testing.T) {
	for name, restart := range map[string]bool{"in one go": false, "after a restart": true} {
		t.Run(name, func(t *testing.T) {
			g := judgedRig(t)
			g.log.handoff(rid(0), head1)
			g.judge(rid(0), "met")
			g.finish(rid(0), "Succeeded", "agent_finished")
			before := g.get(t).Status
			tk := g.reconcile(t, "3buqdlot", 1)
			if restart { // the pass's write was lost, and another process reads the task
				tk.Status = before
				if err := g.c.Status().Update(t.Context(), tk); err != nil {
					t.Fatal(err)
				}
				g.r = &Reconciler{Client: g.r.Client, Ledger: g.r.Ledger, Namespace: g.r.Namespace, Cfg: g.r.Cfg, Forge: g.r.Forge, Merger: g.r.Merger,
					Runs: g.r.Runs, Rooms: g.r.Rooms, Triage: g.r.Triage, Metrics: g.r.Metrics, RoutineMetrics: g.r.RoutineMetrics,
					Now: g.r.Now, Nonce: g.r.Nonce, Log: g.r.Log, Owned: g.r.Owned, CanWrite: g.r.CanWrite}
				g.reconcile(t, "3buqdlot", 1)
			}
			tk, d := g.approved(t, 1, head1)
			wantArmed(t, tk, d)
		})
	}
}

// A run that never gives a result (its claim vanished) leaves none behind, for the judge and the reviewer alike.
func TestARunThatVanishesLeavesNoResult(t *testing.T) {
	t.Run("judge", func(t *testing.T) {
		g := revised(t)
		_ = g.runs.Delete(t.Context(), rid(2))
		tk := g.reconcile(t, "3buqdlot", 1)
		if got := stageRecord(tk, "judge"); tk.Status.Phase != v1alpha1.PhaseEscalated || got.Result != "" || got.Commit != "" {
			t.Fatalf("%s: the judge's record is %+v, want no result", tk.Status.Phase, got)
		}
	})
	t.Run("review", func(t *testing.T) {
		g := judgedRig(t)
		g.log.handoff(rid(0), head1)
		g.judge(rid(0), "met")
		g.finish(rid(0), "Succeeded", "agent_finished")
		g.reconcile(t, "3buqdlot", 1)
		tk, d := g.approved(t, 1, head1)
		wantArmed(t, tk, d)
		// A custom reviewer's changes send the task round again on the same head.
		g.r.requestVerifier(tk, "reviewer")
		if err := g.c.Status().Update(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
		if tk = g.reconcile(t, "3buqdlot", 1); current(tk).ID != rid(2) || current(tk).Role != "reviewer" {
			t.Fatalf("setup: %+v", tk.Status.Runs)
		}
		_ = g.runs.Delete(t.Context(), rid(2))
		tk = g.reconcile(t, "3buqdlot", 1)
		wantMaintainer(t, tk, g.decide(t, tk, head1), "`review` has no recorded result")
	})
}

// judgeUsed is a verdict that carries the run's judge usage so far, in input tokens.
func (g *rig) judgeUsed(run, verdict string, in int64) {
	g.log.evs = append(g.log.evs, judgeEvent(int64(len(g.log.evs)+1), run, verdict, "because"))
	ev := &g.log.evs[len(g.log.evs)-1]
	var p envelope.MessagePayload
	_ = json.Unmarshal(ev.Payload, &p)
	p.JudgeUsage = &envelope.JudgeUsage{Model: "glm-5.3-flash", InputTokens: in}
	ev.Payload = envelope.Must(p)
}

// wantCosts fails unless each run's judge cost is as given and the stages add up to the metered runs.
func wantCosts(t *testing.T, tk *v1alpha1.Task, judge ...int64) {
	t.Helper()
	var line, metered, stages int64
	for i, want := range judge {
		if got := tk.Status.Runs[i].JudgeMicroUSD; got != want {
			t.Fatalf("run %d: judge %d µ$, want %d", i, got, want)
		}
		line += want
	}
	for _, rec := range tk.Status.Runs {
		metered += rec.CostMicroUSD
	}
	for _, st := range tk.Status.Stages {
		stages += st.MicroUSD
	}
	if got := stageRecord(tk, "judge").MicroUSD; got != line || stages != metered || metered == 0 {
		t.Fatalf("the judge's line is %d µ$, want %d; the stages add up to %d, want the metered %d", got, line, stages, metered)
	}
}

func costRig(t *testing.T) *rig {
	t.Helper()
	g := judgedRig(t)
	g.r.Cfg.Current().Meter.Prices = map[string]config.Price{"glm-5.3-flash": {Input: 0.1}}
	g.r.Costs = fakeCosts{rid(0): {MicroUSD: 400_000}, rid(1): {MicroUSD: 100_000}}
	return g
}

// A lost run's judge is charged to that run, and the run that resumes it to its own words only.
func TestALostRunKeepsItsJudgesCost(t *testing.T) {
	for name, used := range map[string]int64{"the resumed run has a judge too": 20_000, "the resumed run has none": 0} {
		t.Run(name, func(t *testing.T) {
			g := costRig(t)
			g.judgeUsed(rid(0), "not_yet", 90_000)
			g.lose(rid(0), runs.ReasonPodLost)
			g.reconcile(t, "3buqdlot", 2)
			g.log.handoff(rid(1), head1)
			if used > 0 {
				g.judgeUsed(rid(1), "met", used)
			}
			g.finish(rid(1), "Succeeded", "agent_finished")
			wantCosts(t, g.reconcile(t, "3buqdlot", 2), 9_000, used/10) // the pass after the end adds the stages up
		})
	}
}

// A pass retried after a failed read charges the judge once; a log that cannot be read charges it nothing.
func TestAnUnreadJudgeCostsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		head, cut bool
		fails     int
		judge     int64
	}{
		"one failed read of the verdict":    {fails: 1, judge: 9_000},
		"one failed read of the commit":     {head: true, fails: 1, judge: 9_000},
		"a room that stays unreadable":      {fails: 1000},
		"a log too long to read to its end": {fails: 1, cut: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := costRig(t)
			g.log.handoff(rid(0), head1)
			g.judgeUsed(rid(0), "not_yet", 40_000)
			g.judgeUsed(rid(0), "met", 90_000)
			g.finish(rid(0), "Succeeded", "agent_finished")
			l := g.unread(rid(0), tc.head, tc.fails)
			l.cut = tc.cut
			g.r.Rooms = l
			_, _ = g.r.Reconcile(t.Context(), reqFor("3buqdlot"))
			g.r.Now = func() time.Time { return now.Add(roomLogPatience) }
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase == v1alpha1.PhaseImplementing {
				t.Fatalf("setup: still %s %q", tk.Status.Phase, tk.Status.Reason)
			}
			wantCosts(t, g.reconcile(t, "3buqdlot", 1), tc.judge)
		})
	}
}

// A run's judge figure is held to the run's cost when the task's usage settles, and not before: the meter can read
// the run long after its end.
func TestTheJudgesCostIsWithinItsRun(t *testing.T) {
	for name, tc := range map[string]struct{ first, last, judge int64 }{
		"more than the run cost": {5_000, 5_000, 5_000},
		"a late reading":         {5_000, 400_000, 9_000},
		"a run nobody metered":   {0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			tk := aSettled(now.Add(-time.Hour), 0)
			tk.Status.PhaseSince, tk.Status.UsageSettled = &metav1.Time{Time: now}, false
			tk.Status.Runs[0].JudgeMicroUSD = 9_000
			g := newRig(t, tk)
			g.r.Costs = fakeCosts{rid(0): {MicroUSD: tc.first}}
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.UsageSettled || tk.Status.Runs[0].JudgeMicroUSD != 9_000 {
				t.Fatalf("settled %t, %d µ$ before the usage settles, want the 9000 its tokens cost", tk.Status.UsageSettled, tk.Status.Runs[0].JudgeMicroUSD)
			}
			g.r.Costs = fakeCosts{rid(0): {MicroUSD: tc.last}}
			g.r.Now = func() time.Time { return now.Add(g.r.settleWindow(g.r.Cfg.Current())) }
			tk = g.reconcile(t, "3buqdlot", 1)
			if got, line := tk.Status.Runs[0].JudgeMicroUSD, stageRecord(tk, "judge").MicroUSD; !tk.Status.UsageSettled || got != tc.judge || line != tc.judge {
				t.Fatalf("settled %t, %d µ$ on the run and %d on the judge's line, want %d", tk.Status.UsageSettled, got, line, tc.judge)
			}
		})
	}
}

// The broker refuses such a report; one that gets past it is not priced.
func TestAnInvalidJudgeUsageCostsNothing(t *testing.T) {
	g := costRig(t)
	g.log.handoff(rid(0), head1)
	g.judgeUsed(rid(0), "met", -50_000_000)
	g.finish(rid(0), "Succeeded", "agent_finished")
	wantCosts(t, g.reconcile(t, "3buqdlot", 2), 0)
}

// The whole way, with a stage that only the diff shows to be required: a policy in shadow holds no live one up.
func TestALateStageHoldsOnlyWhatItsPolicyDecides(t *testing.T) {
	prose := []string{`^docs/.+\.md$`} // a live policy that nothing checks is served for prose only
	strict := config.Class{MaxModifiedLines: 20, AllowedFiles: prose, Requires: []string{"judge"}}
	loose := config.Class{Live: true, MaxModifiedLines: 100, AllowedFiles: prose}
	for name, tc := range map[string]struct {
		live   bool // the strict one
		loose  bool // beside it
		armed  int
		reason string // of the hand-off
		says   string // on the issue
	}{
		"shadow beside live": {loose: true, armed: 1, says: "`strict` is in shadow, so it holds nothing up"},
		"live beside live":   {live: true, loose: true, reason: reasonRequiredStageMissing, says: "a maintainer decides"},
		"shadow alone":       {reason: reasonNoPolicy, says: "`strict` is in shadow, so it holds nothing up"},
	} {
		t.Run(name, func(t *testing.T) {
			g := shippedRig(t, issueTask("3buqdlot", 7, "# Change the docs\n\n## Acceptance check\n`task check` passes."))
			c := g.r.Cfg.Current()
			c.AgentsLogin = agentsApp
			cl := strict
			cl.Live, cl.Shadow = tc.live, !tc.live
			c.Repositories[0].Classes = map[string]config.Class{"strict": cl}
			if tc.loose {
				c.Repositories[0].Classes["loose"] = loose
			}
			g.reconcile(t, "3buqdlot", 3)
			pr := pr12At(head1)
			pr.NodeID, pr.Author, pr.HeadMessage = "PR_12", agentsApp, "update\n\nAgent-Run: "+rid(0)
			g.f.SetBranch("agent/3buqdlot", 12)
			g.f.SetPR(pr)
			g.f.SetFileStats(forge.FileStat{Path: "docs/app.md", Status: "modified", Additions: 2})
			g.f.SetCommits(12, agentCommit(head1))
			g.f.SetActivity("agent/3buqdlot", appCreated(head1))
			g.f.SetChecks(12, green("SUCCESS"))
			g.log.handoff(rid(0), head1)
			g.finish(rid(0), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 2)
			g.log.verdict(rid(1), "approve", head1, "ok")
			g.finish(rid(1), "Succeeded", "agent_finished")
			tk := g.reconcile(t, "3buqdlot", 3)
			if req := tk.Status.Profile.Requires; req == nil || !slices.Contains(req.Unmet, "judge") {
				t.Fatalf("setup: requires %+v, want the judge unmet", req)
			}
			if len(g.f.Armed()) != tc.armed || tc.reason != "" && tk.Status.Reason != tc.reason {
				t.Fatalf("%d armed, %s %q (%s), want %d and %q", len(g.f.Armed()), tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Decision, tc.armed, tc.reason)
			}
			if said := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(said, tc.says) {
				t.Fatalf("the issue does not say %q:\n%s", tc.says, said)
			}
		})
	}
}
