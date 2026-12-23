// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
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
