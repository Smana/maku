// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/triage"
)

// stepCfg is resolveCfg with the spec's escalation on the review-floor workflow (WF7): outOfBudget to
// review-frontier, notConverged to review-search.
func stepCfg() *config.Config {
	c := resolveCfg("apply", 0)
	c.HarnessProfiles["review-frontier"] = config.HarnessProfile{Template: "pair", Tier: "frontier", Description: "a large change"}
	escalate(c, &config.Escalation{OutOfBudget: "review-frontier", NotConverged: "review-search"})
	return c
}

// ladderCfg is resolveCfg("observe", 0) with the shipped workflow ladder (quick -> standard -> careful).
func ladderCfg() *config.Config {
	c := resolveCfg("observe", 0)
	wfs, tmpls, loops := config.ShippedWorkflows()
	for k, v := range tmpls {
		if _, ok := c.Templates[k]; !ok {
			c.Templates[k] = v
		}
	}
	for k, v := range wfs {
		c.HarnessProfiles[k] = v
	}
	for k, v := range loops {
		c.Loops[k] = v
	}
	return c
}

// escalate sets the review-floor workflow's escalation to e.
func escalate(c *config.Config, e *config.Escalation) {
	p := c.HarnessProfiles["review-floor"]
	p.Escalation = e
	c.HarnessProfiles["review-floor"] = p
}

// stepRig is a review task under cf whose first implementer run, rid(0), has ended: its profile
// resolved to the floor, its room open, unscoped.
func stepRig(t *testing.T, cf *config.Config, edit func(*v1alpha1.Task)) (*rig, *v1alpha1.Task) {
	t.Helper()
	tk := issueTask("3buqdlot", 7, "fix it")
	tk.Spec.PredictedClass, tk.Spec.Template = "review", "pair"
	tk.Spec.Budget = triage.BudgetFor(cf, "standard")
	start := metav1.NewTime(now.Add(-time.Hour))
	tk.Status = v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing, RoomRef: "3buqdlot", PhaseSince: &start,
		Profile: &v1alpha1.ProfileStatus{Name: "review-floor", Source: "repository", Cohort: "treatment", Reason: "none", Checks: true, Resolved: true},
		Runs:    []v1alpha1.RunRecord{{ID: rid(0), Role: "implementer", Trigger: "initial", StartSeq: 1, Started: &start}}}
	if edit != nil {
		edit(tk)
	}
	g := newRig(t, tk, roomOf("3buqdlot"))
	g.r.Cfg = cf
	g.r.Triage = triage.Static{Template: "solo"}
	st := tk.Status
	tk = g.get(t)
	tk.Status = st
	wfName := tk.Status.Profile.Name
	p, _ := cf.Workflow(wfName)
	profileSpec(g.r.Cfg.Current(), tk, wfName, p)
	tk.Spec.ScopeMode = string(config.ScopeOff)
	tk.Spec.Budget.Tier = "standard"
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	return g, g.get(t)
}

func (g *rig) get(t *testing.T) *v1alpha1.Task {
	t.Helper()
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}, &tk); err != nil {
		t.Fatal(err)
	}
	return &tk
}

// fail ends tk escalated for reason and writes its status, as a reconcile pass would.
func (g *rig) fail(t *testing.T, tk *v1alpha1.Task, reason string) *v1alpha1.Task {
	t.Helper()
	if err := g.r.end(t.Context(), g.r.Cfg.Current(), tk, v1alpha1.PhaseEscalated, reason); err != nil {
		t.Fatal(err)
	}
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	return g.get(t)
}

func outboxHas(tk *v1alpha1.Task, key string) bool {
	return slices.ContainsFunc(tk.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, key) })
}

func wantStepped(t *testing.T, tk *v1alpha1.Task, name, group string) {
	t.Helper()
	p := tk.Status.Profile
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.NextTrigger != TriggerEscalation || tk.Status.ReviewRounds != 0 ||
		p.Name != name || p.Source != "escalation" || p.Reason != group || p.Cohort != "treatment" || !p.Checks || p.TestFirst {
		t.Fatalf("%s %q %d %+v", tk.Status.Phase, tk.Status.NextTrigger, tk.Status.ReviewRounds, p)
	}
	if tk.Status.FixRunsBeforeStep != tk.Status.FixRuns { // R33: the repairs spent so far are the step's baseline
		t.Fatalf("fix runs %d, baseline %d", tk.Status.FixRuns, tk.Status.FixRunsBeforeStep)
	}
	if int(tk.Status.RunsBeforeStep) != len(tk.Status.Runs) {
		t.Fatalf("%d runs, rounds counted from %d", len(tk.Status.Runs), tk.Status.RunsBeforeStep)
	}
	if !outboxHas(tk, "profile-escalated-") || outboxHas(tk, "end-") {
		t.Fatalf("outbox %+v", tk.Status.Outbox)
	}
}

func wantEscalated(t *testing.T, tk *v1alpha1.Task, reason string) {
	t.Helper()
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != reason || outboxHas(tk, "profile-escalated-") {
		t.Fatalf("%s %q %+v %+v", tk.Status.Phase, tk.Status.Reason, tk.Status.Profile, tk.Status.Outbox)
	}
}

func TestStepTable(t *testing.T) {
	for reason, want := range map[string][2]string{
		"budget-run": {"review-frontier", "out_of_budget"}, "stalled": {"review-frontier", "out_of_budget"},
		"not_met": {"review-search", "not_converged"}, "review_rounds_exhausted": {"review-search", "not_converged"},
		"ci_red": {}, "judge_impossible": {}, "needs_author": {}, "budget-task": {},
	} {
		t.Run(reason, func(t *testing.T) {
			g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
				tk.Status.ReviewRounds, tk.Status.FixRuns = 2, 1
				if reason == "review_rounds_exhausted" { // the review loop's verdict ends a reviewer's run
					tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
				}
			})
			got := g.fail(t, tk, reason)
			if want[0] == "" {
				wantEscalated(t, got, reason)
				if got.Spec.Budget.Tier != "standard" {
					t.Fatalf("tier %s", got.Spec.Budget.Tier)
				}
				return
			}
			wantStepped(t, got, want[0], want[1])
			if h := g.r.Cfg.Current().WorkflowHash(want[0]); got.Status.Profile.Hash != h {
				t.Fatalf("hash %q, want %q", got.Status.Profile.Hash, h)
			}
			if tier := map[string]string{"review-frontier": "frontier", "review-search": "standard"}[want[0]]; got.Spec.Budget.Tier != tier {
				t.Fatalf("tier %s", got.Spec.Budget.Tier)
			}
			if want[0] == "review-search" && (got.Spec.Loop == nil || got.Spec.Loop.StallSteps != 7) {
				t.Fatalf("loop %+v", got.Spec.Loop)
			}
		})
	}
}

// WP2: the step replaces the workflow and its version, and keeps the ones the task leaves.
func TestAStepKeepsTheVersionItLeaves(t *testing.T) {
	const was = "0123456789ab"
	for name, asked := range map[string]bool{"on its own": false, "on a person's request": true} {
		t.Run(name, func(t *testing.T) {
			cf := stepCfg()
			if asked {
				cf.Repositories[0].Workflow.StepUp = "ask"
			}
			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Hash = was })
			tk = g.fail(t, tk, "not_met")
			if asked {
				if err := g.r.stepUpBy(t.Context(), cf, tk, "smana", 77); err != nil {
					t.Fatal(err)
				}
			}
			if p := tk.Status.Profile; p.StepUp == nil || p.StepUp.FromHash != was || p.Hash != cf.WorkflowHash("review-search") {
				t.Fatalf("it runs version %q, and the step says %+v, want it from %q", p.Hash, p.StepUp, was)
			}
		})
	}
}

func TestStepOnce(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Source, tk.Status.Profile.Reason = "review-frontier", "escalation", "out_of_budget"
	})
	got := g.fail(t, tk, "stalled")
	wantEscalated(t, got, "stalled")
	i := slices.IndexFunc(got.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, "end-") })
	if i < 0 || !strings.Contains(got.Status.Outbox[i].Body, "`review-frontier`") {
		t.Fatalf("%+v", got.Status.Outbox)
	}
}

func TestNoStepInControl(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Source, tk.Status.Profile.Cohort = "control", "control"
	})
	wantEscalated(t, g.fail(t, tk, "stalled"), "stalled")
}

// WF8: a treatment-arm task keeps its workflow to the end, as a control task keeps its floor, so
// neither arm's figures carry a step.
func TestNoStepInTheTreatmentArm(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Source = "treatment" })
	wantEscalated(t, g.fail(t, tk, "stalled"), "stalled")
}

func TestNoStepWithoutAResolvedProfile(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Resolved = false })
	wantEscalated(t, g.fail(t, tk, "stalled"), "stalled")
}

func TestNoStepWithoutAGroup(t *testing.T) {
	cf := stepCfg()
	escalate(cf, &config.Escalation{OutOfBudget: "review-frontier"})
	g, tk := stepRig(t, cf, nil)
	wantEscalated(t, g.fail(t, tk, "not_met"), "not_met")
}

func TestNoStepWithoutReserve(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Runs[0].Tokens, tk.Status.Runs[0].CostMicroUSD = 5_000_000, 10_000_000
		tk.Status.Usage.Tokens, tk.Status.Usage.CostMicroUSD = 5_000_000, 10_000_000
	})
	got := g.fail(t, tk, "stalled")
	wantEscalated(t, got, "stalled")
	if got.Spec.Budget.Tier != "standard" || got.Status.Profile.Name != "review-floor" {
		t.Fatalf("%s %+v", got.Spec.Budget.Tier, got.Status.Profile)
	}
}

func TestACappedTaskAsksBeforeItStepsUp(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name = "standard"
		tk.Spec.MaxMicroUSD = 2_000_000 // a Slack request capped at $2.00
	})
	got := g.fail(t, tk, "stalled")
	if got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Profile.StepUp == nil || got.Status.Profile.StepUp.Mode != "offered" {
		t.Fatalf("a capped task stepped up: %+v", got.Status.Profile)
	}
}

// gcp-0, 2026-11-25: the shipped careful is list-form (budget: frontier, no tier:). Costed at its
// real ceiling, it does not fit a task confirmed at the standard ceiling: the step is offered, and the
// offer says how to confirm the higher cost instead of naming a retry the cap would refuse.
func TestAListFormTargetIsCostedAtItsBudgetTier(t *testing.T) {
	cf := ladderCfg()
	confirmed := int64(cf.Tiers["standard"].TaskUSD * 1e6)
	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name = "standard"
		tk.Spec.MaxMicroUSD = confirmed
	})
	if got := deeperUnder(cf, tk, "careful").CeilingMicroUSD; got != int64(cf.Tiers["frontier"].TaskUSD*1e6) {
		t.Fatalf("careful's ceiling %d, want the frontier tier's", got)
	}
	got := g.fail(t, tk, "stalled")
	wantEscalated(t, got, "stalled")
	if s := got.Status.Profile.StepUp; got.Status.Profile.Name != "standard" || s == nil || s.Mode != "offered" || s.To != "careful" {
		t.Fatalf("a step over the confirmed cost ran: %+v", got.Status.Profile)
	}
	var body string
	for _, o := range got.Status.Outbox {
		if strings.HasPrefix(o.Key, "step-up-offered") {
			body = o.Body
		}
	}
	if !strings.Contains(body, "costs more than the") || !strings.Contains(body, "confirm the higher cost") ||
		!strings.Contains(body, "maku start --workflow careful") || strings.Contains(body, "/factory retry deeper") {
		t.Fatalf("offer %q", body)
	}
}

// A refused spec write leaves the status as it was: no step recorded, nothing narrated or queued.
func TestARefusedStepWriteChangesNothing(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	refuse := true
	g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, cl client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			if refuse {
				refuse = false
				return errors.New("spec write refused")
			}
			return cl.Update(ctx, o, opts...)
		}})
	before := tk.Status.DeepCopy()
	if err := g.r.end(t.Context(), g.r.Cfg.Current(), tk, v1alpha1.PhaseEscalated, "stalled"); err == nil {
		t.Fatal("the refusal should surface")
	}
	if tk.Status.Phase != before.Phase || !reflect.DeepEqual(*tk.Status.Profile, *before.Profile) || tk.Status.NextTrigger != "" || len(tk.Status.Outbox) != 0 {
		t.Fatalf("%+v", tk.Status)
	}
	stored := g.get(t)
	if stored.Spec.Budget.Tier != "standard" || stored.Status.Profile.Name != "review-floor" || stored.Status.Profile.Source != "repository" {
		t.Fatalf("%s %+v", stored.Spec.Budget.Tier, stored.Status.Profile)
	}
	if err := g.r.end(t.Context(), g.r.Cfg.Current(), stored, v1alpha1.PhaseEscalated, "stalled"); err != nil {
		t.Fatal(err)
	}
	wantStepped(t, stored, "review-frontier", "out_of_budget")
	if got := g.get(t); got.Spec.Budget.Tier != "frontier" {
		t.Fatalf("stored tier %s", got.Spec.Budget.Tier)
	}
}

func TestRetryAfterAStepNeverStepsAgain(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	tk = g.fail(t, tk, "stalled")
	wantStepped(t, tk, "review-frontier", "out_of_budget")
	tk = g.fail(t, tk, "stalled") // the stepped run fails too
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Profile.Name != "review-frontier" {
		t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Profile)
	}
	since := metav1.NewTime(now.Add(-10 * time.Minute))
	tk.Status.PhaseSince = &since
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	g.f.SetComments(7, retryBy(77, "smana", time.Minute))
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Profile.Source != "escalation" {
		t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Profile)
	}
	tk = g.reconcile(t, "3buqdlot", 1)
	last := tk.Status.Runs[len(tk.Status.Runs)-1]
	if tk.Status.Phase != v1alpha1.PhaseImplementing || last.Trigger != "retry" || g.runs.specs[last.ID].Tier != "frontier" {
		t.Fatalf("%s %+v %s", tk.Status.Phase, last, g.runs.specs[last.ID].Tier)
	}
	if tk = g.fail(t, tk, "stalled"); tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "stalled" {
		t.Fatalf("%s %q", tk.Status.Phase, tk.Status.Reason)
	}
}

func judgeEvent(seq int64, run, verdict, text string) envelope.Event {
	p, _ := json.Marshal(envelope.MessagePayload{Kind: envelope.KindJudgeVerdict, Verdict: verdict, Text: text, Delivery: envelope.DeliveryNone})
	return envelope.Event{Seq: seq, RunID: run, Type: envelope.Message, Origin: envelope.OriginClient,
		Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + run}, Payload: p}
}

func TestTheStepBriefCarriesTheJudge(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	g.log.evs = append(g.log.evs, judgeEvent(3, rid(0), "not_yet", "an older verdict"),
		judgeEvent(5, rid(0), "not_yet", "check:validate still fails on docs/a.md"))
	wantStepped(t, g.fail(t, tk, "not_met"), "review-search", "not_converged")
	tk = g.reconcile(t, "3buqdlot", 1)
	last := tk.Status.Runs[len(tk.Status.Runs)-1]
	text := g.runs.specs[last.ID].TaskText
	fence := "JUDGE-DATA-n0nce234"
	i, j := strings.Index(text, fence), strings.LastIndex(text, fence)
	if last.Trigger != TriggerEscalation || i < 0 || i == j || !strings.Contains(text[i:j], "> check:validate still fails on docs/a.md") ||
		strings.Contains(text, "an older verdict") {
		t.Fatalf("%s %q", last.Trigger, text)
	}
}

// Out of review rounds after a verifier's run, the task steps, or narrates the last verdict when it declines.
func TestRoundsExhaustedNarratedOnlyWhenNotStepped(t *testing.T) {
	for name, c := range map[string]struct {
		cohort, role string
		want         int
	}{"stepped": {"treatment", "reviewer", 0}, "declined": {"control", "reviewer", 1}} {
		t.Run(name, func(t *testing.T) {
			g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
				tk.Status.Profile.Cohort = c.cohort
				tk.Status.ReviewRounds = 2
				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12}
				tk.Status.Runs[0].Role = c.role
			})
			if err := g.r.roundsExhausted(t.Context(), g.r.Cfg.Current(), tk, rooms.Verdict{RunID: rid(0), Verdict: "changes", Commit: "abc"}); err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, o := range tk.Status.Outbox {
				if strings.HasPrefix(o.Key, "rounds-") {
					n++
				}
			}
			if n != c.want || (c.want == 1) != (tk.Status.Phase == v1alpha1.PhaseEscalated) {
				t.Fatalf("%s %d %+v", tk.Status.Phase, n, tk.Status.Outbox)
			}
		})
	}
}

// A run's own budget-run, stalled or not_met steps only when it was the implementer's;
// review_rounds_exhausted only after the reviewer's run that exhausted them.
func TestOnlyAnImplementersEndSteps(t *testing.T) {
	for _, c := range []struct{ role, reason string }{{"reviewer", "budget-run"}, {"tester", "budget-run"}, {"reviewer", "stalled"},
		{"tester", "stalled"}, {"reviewer", "not_met"}, {"triager", "budget-run"}, {"", "budget-run"}, {"", "review_rounds_exhausted"},
		{"implementer", "review_rounds_exhausted"}, {"tester", "review_rounds_exhausted"}} {
		role := c.role
		t.Run(role+" "+c.reason, func(t *testing.T) {
			g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
				if role == "" {
					tk.Status.Runs = nil
				} else {
					tk.Status.Runs[0].Role = role
				}
			})
			wantEscalated(t, g.fail(t, tk, c.reason), c.reason)
		})
	}
}

func TestTheJudgeNoteWalksTheResumedChain(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "implementer", Trigger: "resume", StartSeq: 6})
	})
	g.log.evs = append(g.log.evs, judgeEvent(2, rid(0), "not_yet", "older"), judgeEvent(4, rid(0), "not_yet", "the lost run's verdict"))
	if got, err := g.r.lastJudge(t.Context(), tk); err != nil || got != "the lost run's verdict" {
		t.Fatalf("%q %v", got, err)
	}
	g.log.evs = append(g.log.evs, judgeEvent(7, rid(1), "not_yet", "the resumed run's verdict"))
	if got, _ := g.r.lastJudge(t.Context(), tk); got != "the resumed run's verdict" {
		t.Fatalf("%q", got)
	}
	g.r.Rooms = endlessLog{g.log}
	if got, err := g.r.lastJudge(t.Context(), tk); err != nil || got != "" {
		t.Fatalf("an incomplete tail gave %q %v", got, err)
	}
}

func TestJudgeBlockFits(t *testing.T) {
	for name, text := range map[string]string{"plain": "check failed", "multiline": "one\ntwo\nthree", "utf-8": strings.Repeat("é", 40)} {
		t.Run(name, func(t *testing.T) {
			whole := judgeBlock(text, "n0nce234", 1<<20)
			if got := judgeBlock(text, "n0nce234", len(whole)); got != whole {
				t.Fatalf("an exact fit clipped: %q", got)
			}
			for room := len(whole) - 1; room > len(whole)-8; room-- {
				got := judgeBlock(text, "n0nce234", room)
				if len(got) > room || !utf8.ValidString(got) {
					t.Fatalf("room %d: %d bytes %q", room, len(got), got)
				}
			}
		})
	}
}

// A saturated revision brief still carries the judge's note, and quotes only the messages it shows.
func TestASaturatedStepBriefKeepsTheJudge(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	g.log.evs = append(g.log.evs, judgeEvent(5, rid(0), "not_yet", "check:validate still fails"))
	for i := range 8 {
		g.log.queue = append(g.log.queue, rooms.Queued{Ref: int64(10 + i), Author: "system:factory", Text: strings.Repeat("q", 3000)})
	}
	g.fail(t, tk, "not_met")
	tk = g.reconcile(t, "3buqdlot", 1)
	last := tk.Status.Runs[len(tk.Status.Runs)-1]
	text := g.runs.specs[last.ID].TaskText
	if !strings.Contains(text, "> check:validate still fails") || len(text) > reviseCap+len(ResumeNotice(tk)) {
		t.Fatalf("%d bytes, judge note %v", len(text), strings.Contains(text, "check:validate"))
	}
	if n := strings.Count(text, strings.Repeat("q", 3000)); n == 8 || n == 0 {
		t.Fatalf("%d whole messages quoted", n)
	}
}

// A pair task out of review rounds steps to the notConverged profile and runs its implementer again.
func TestARoundsExhaustedReviewSteps(t *testing.T) {
	g := pairRig(t)
	steps := int32(7)
	g.r.Cfg.Current().Loops = map[string]config.Loop{"review-search": {StallSteps: &steps}}
	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{
		"review-floor": {Escalation: &config.Escalation{NotConverged: "review-search"}}, "review-search": {Loop: "review-search"}}
	tk := g.get(t)
	tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "review-floor", Source: "repository", Cohort: "treatment", Resolved: true}
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	for i, rv := range []string{rid(1), rid(3), rid(5)} {
		g.log.verdict(rv, "changes", head1, "still wrong")
		g.finish(rv, "Succeeded", "agent_finished")
		tk = g.reconcile(t, "3buqdlot", 2)
		if i < 2 {
			g.finish(rid(2*i+2), "Succeeded", "agent_finished")
			g.reconcile(t, "3buqdlot", 2)
		}
	}
	p := tk.Status.Profile
	if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.ReviewRounds != 0 || p.Name != "review-search" ||
		p.Source != "escalation" || p.Reason != "not_converged" || tk.Status.Runs[6].Trigger != TriggerEscalation ||
		tk.Spec.Loop == nil || tk.Spec.Loop.StallSteps != 7 || strings.Contains(strings.Join(g.f.Comments(12), "\n"), "review rounds") {
		t.Fatalf("%s %d %+v %+v %+v", tk.Status.Phase, tk.Status.ReviewRounds, p, tk.Status.Runs, tk.Spec.Loop)
	}
}

// Out of review rounds, the last run is the verifier's: the note is still the implementer's verdict.
func TestAReviewEndedStepBriefCarriesTheImplementersJudge(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.ReviewRounds = 2
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
	})
	g.log.evs = append(g.log.evs, judgeEvent(3, rid(0), "not_yet", "the implementer's verdict"))
	if err := g.r.roundsExhausted(t.Context(), g.r.Cfg.Current(), tk, rooms.Verdict{RunID: rid(1), Verdict: "changes"}); err != nil {
		t.Fatal(err)
	}
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	wantStepped(t, g.get(t), "review-search", "not_converged")
	// R37: the reviewer's last findings are in the stepped brief too, after the reviewer's start.
	g.log.evs = append(g.log.evs, envelope.Event{Seq: 5, RunID: rid(1), Type: envelope.Message, Origin: envelope.OriginClient,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + rid(1), Role: "reviewer"},
		Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindReviewVerdict, Verdict: "changes", Commit: "abc1234", Text: "the reviewer's findings", Delivery: envelope.DeliveryNone})})
	tk = g.reconcile(t, "3buqdlot", 1)
	last := tk.Status.Runs[len(tk.Status.Runs)-1]
	if text := g.runs.specs[last.ID].TaskText; last.Trigger != TriggerEscalation || !strings.Contains(text, "> the implementer's verdict") ||
		!strings.Contains(text, "Last review verdict (changes") || !strings.Contains(text, "the reviewer's findings") {
		t.Fatalf("%s %q", last.Trigger, text)
	}
}

// WR4: a pinned workflow (label source) asks the maintainer instead of stepping up automatically.
func TestAPinnedTaskAsksInsteadOfStepping(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Source, tk.Status.Profile.Cohort = "standard", "label", "labeled"
	})
	got := g.fail(t, tk, "budget-run")
	if got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Profile.Name != "standard" ||
		got.Status.Profile.StepUp == nil || got.Status.Profile.StepUp.Mode != "offered" || got.Status.Profile.StepUp.To != "careful" {
		t.Fatalf("%s %+v %+v", got.Status.Phase, got.Status.Profile, got.Status.Profile.StepUp)
	}
}

func TestAStandardTaskStepsUpToCarefulOnce(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Name = "standard" })
	got := g.fail(t, tk, "stalled")
	s := got.Status.Profile.StepUp
	if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "careful" || s == nil ||
		s.From != "standard" || s.To != "careful" || s.Trigger != "stalled" || s.Mode != "auto" {
		t.Fatalf("%s %+v %+v", got.Status.Phase, got.Status.Profile, s)
	}
	again := g.fail(t, got, "stalled")
	if again.Status.Phase != v1alpha1.PhaseEscalated || again.Status.Reason != "stalled" || again.Status.Profile.Name != "careful" {
		t.Fatalf("second failure did not escalate: %s %q %+v", again.Status.Phase, again.Status.Reason, again.Status.Profile)
	}
}

// D15 on the step too (room 26jhssij): careful's template is pair and its loop has a judge, and the
// step used to write both onto a skill request. The step keeps one implementer and no judge.
func TestASteppedSkillRequestStaysSoloWithNoJudge(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name = "standard"
		tk.Spec.PredictedClass = triage.SkillClass
		tk.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestGenerate, Sentence: "Release notes"}
	})
	got := g.fail(t, tk, "stalled")
	if got.Status.Profile.Name != "careful" {
		t.Fatalf("not stepped: %s %+v", got.Status.Phase, got.Status.Profile)
	}
	if got.Spec.Template != "solo" || got.Spec.ScopeMode != string(config.ScopeOff) || (got.Spec.Loop != nil && got.Spec.Loop.JudgeModel != "") {
		t.Fatalf("template %q scope %q loop %+v, want solo, off and no judge", got.Spec.Template, got.Spec.ScopeMode, got.Spec.Loop)
	}
}

func TestLadderTriggersIncludeCIRedAndBudgetTask(t *testing.T) {
	for _, reason := range []string{"budget-run", "budget-task", "stalled", "not_met", "review_rounds_exhausted", "ci_red"} {
		t.Run(reason, func(t *testing.T) {
			g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name = "standard"
				if reason == "review_rounds_exhausted" {
					tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
				}
			})
			got := g.fail(t, tk, reason)
			s := got.Status.Profile.StepUp
			if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "careful" || s == nil || s.Trigger != reason || s.Mode != "auto" {
				t.Fatalf("%s: %s %+v %+v", reason, got.Status.Phase, got.Status.Profile, s)
			}
		})
	}
}

func TestAConfirmedPlanStepsOnlyWhenTheFigureWasShown(t *testing.T) {
	for shown, phase := range map[bool]string{true: v1alpha1.PhaseQueued, false: v1alpha1.PhaseEscalated} {
		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
			tk.Status.Profile.Name = "standard"
			tk.Spec.Intake = &v1alpha1.TaskIntake{StepUpShown: shown}
		})
		got := g.fail(t, tk, "stalled")
		if got.Status.Phase != phase {
			t.Errorf("stepUpShown=%v: phase %s, want %s", shown, got.Status.Phase, phase)
		}
		if !shown && (got.Status.Profile.StepUp == nil || got.Status.Profile.StepUp.Mode != "offered") {
			t.Errorf("stepUpShown=false: want offered stepUp, got %+v", got.Status.Profile.StepUp)
		}
	}
}

// The amount was shown: a task on the repository's default workflow steps up by itself. A picked workflow still asks, and so
// does a repository that wants to be asked; one that turned the step off still gets none.
func TestAShownStepUpIsTakenOnTheDefaultWorkflowAlone(t *testing.T) {
	for _, tc := range []struct {
		name, source, stepUp string
		phase, mode          string
	}{
		{"the default workflow", "repository", "", v1alpha1.PhaseQueued, "auto"},
		{"a picked workflow", "label", "", v1alpha1.PhaseEscalated, "offered"},
		{"a repository that asks", "repository", "ask", v1alpha1.PhaseEscalated, "offered"},
		{"a repository without a step", "repository", "off", v1alpha1.PhaseEscalated, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cf := ladderCfg()
			cf.Repositories[0].Workflow.StepUp = tc.stepUp
			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name, tk.Status.Profile.Source = "standard", tc.source
				tk.Spec.Intake = &v1alpha1.TaskIntake{StepUpShown: true}
			})
			got, mode := g.fail(t, tk, "stalled"), ""
			if s := got.Status.Profile.StepUp; s != nil {
				mode = s.Mode
			}
			if got.Status.Phase != tc.phase || mode != tc.mode {
				t.Fatalf("phase %s, step-up %q, want %s and %q", got.Status.Phase, mode, tc.phase, tc.mode)
			}
		})
	}
}

func TestARepositoryMaySwitchTheStepOffOrToAsk(t *testing.T) {
	t.Run("off", func(t *testing.T) {
		cf := ladderCfg()
		cf.Repositories[0].Workflow.StepUp = "off"
		g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Name = "standard" })
		got := g.fail(t, tk, "stalled")
		wantEscalated(t, got, "stalled")
		if got.Status.Profile.StepUp != nil {
			t.Fatalf("off recorded StepUp: %+v", got.Status.Profile.StepUp)
		}
	})
	t.Run("ask", func(t *testing.T) {
		cf := ladderCfg()
		cf.Repositories[0].Workflow.StepUp = "ask"
		g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Name = "standard" })
		got := g.fail(t, tk, "stalled")
		wantEscalated(t, got, "stalled")
		if got.Status.Profile.StepUp == nil || got.Status.Profile.StepUp.Mode != "offered" || got.Status.Profile.StepUp.To != "careful" {
			t.Fatalf("ask: StepUp = %+v", got.Status.Profile.StepUp)
		}
	})
}

func TestNeverAStepOnImpossibleOrAQuestion(t *testing.T) {
	for _, reason := range []string{"judge_impossible", "needs_author", "split_proposed", "manual"} {
		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Name = "standard" })
		wantEscalated(t, g.fail(t, tk, reason), reason)
	}
}

func TestRetryDeeperStepsAPinnedTaskOnAMaintainersWord(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Source, tk.Status.Profile.Cohort = "standard", "label", "labeled"
	})
	tk = g.fail(t, tk, "budget-run") // offered, not stepped
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Profile.StepUp == nil || tk.Status.Profile.StepUp.Mode != "offered" {
		t.Fatalf("expected offered escalation: %s %+v", tk.Status.Phase, tk.Status.Profile)
	}
	c := retryBy(88, "Smana", 0)
	c.At = now.Add(time.Minute)
	c.Body = "/factory retry deeper"
	g.f.SetComments(7, c)
	got := g.reconcile(t, "3buqdlot", 1)
	s := got.Status.Profile.StepUp
	if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "careful" || s == nil || s.Mode != "manual" || s.By != "Smana" {
		t.Fatalf("%s %+v %+v", got.Status.Phase, got.Status.Profile, s)
	}
	if got.Status.RoomRef != tk.Status.RoomRef || got.Name != tk.Name {
		t.Fatal("a deeper retry made a new task or room")
	}
}

func TestRetryDeeperIsAMaintainersOnly(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Source = "standard", "label"
	})
	_ = g.fail(t, tk, "budget-run")
	c := retryBy(89, "bob", 0)
	c.At = now.Add(time.Minute)
	c.Body = "/factory retry deeper"
	g.f.SetComments(7, c)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Profile.Name != "standard" {
		t.Fatalf("non-maintainer moved task: %s %+v", got.Status.Phase, got.Status.Profile)
	}
}

func TestRetryDeeperOnANoOpTask(t *testing.T) {
	g, _ := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Phase = v1alpha1.PhaseNoOp
		tk.Status.Reason = "no_pr"
		tk.Status.Profile.Name = "standard"
	})
	c := retryBy(90, "Smana", time.Minute)
	c.Body = "/factory retry deeper"
	g.f.SetComments(7, c)
	got := g.reconcile(t, "3buqdlot", 1)
	s := got.Status.Profile.StepUp
	if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "careful" || s == nil || s.Mode != "manual" || s.By != "Smana" {
		t.Fatalf("%s %+v %+v", got.Status.Phase, got.Status.Profile, s)
	}
}

func TestAPlainRetryKeepsTheWorkflow(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Source = "standard", "label"
	})
	_ = g.fail(t, tk, "agent_error")
	c := retryBy(91, "Smana", 0)
	c.At = now.Add(time.Minute)
	g.f.SetComments(7, c)
	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "standard" || got.Status.Profile.StepUp != nil {
		t.Fatalf("plain retry changed workflow: %s %+v", got.Status.Phase, got.Status.Profile)
	}
}

// R37: the stepped run continues the task's work: the same branch, the same pull request, and the
// revision brief, not a first brief.
func TestAStepKeepsTheBranchAndThePullRequest(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", HeadSHA: "abc"}
	})
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At("abc"))
	g.log.handoff(rid(0), "abc")
	wantStepped(t, g.fail(t, tk, "budget-run"), "review-frontier", "out_of_budget")
	tk = g.reconcile(t, "3buqdlot", 1)
	last := tk.Status.Runs[len(tk.Status.Runs)-1]
	s := g.runs.specs[last.ID]
	if tk.Status.Phase != v1alpha1.PhaseImplementing || last.Trigger != TriggerEscalation || s.Branch != "agent/3buqdlot" || s.BaseRef != "main" ||
		s.Tier != "frontier" || tk.Status.PullRequest == nil || tk.Status.PullRequest.Number != 12 || tk.Status.PullRequest.URL != "https://github.com/Smana/cloud-native-ref/pull/12" {
		t.Fatalf("%s %+v %+v", tk.Status.Phase, s, tk.Status.PullRequest)
	}
	if !strings.Contains(s.TaskText, "keep working on branch agent/3buqdlot and update its pull request #12") || strings.Contains(s.TaskText, "TASK-DATA-") {
		t.Fatalf("a revision brief, not a first one: %q", s.TaskText)
	}
}

// The step's spec write landed and its status write did not; the class then loses its escalation
// mapping. The replay recovers the persisted step: spec and status agree, one narration.
func TestAReplayRecoversThePersistedStep(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	if err := g.r.end(t.Context(), g.r.Cfg.Current(), tk, v1alpha1.PhaseEscalated, "stalled"); err != nil {
		t.Fatal(err)
	}
	stored := g.get(t) // the spec write landed, the status write never happened
	if stored.Spec.Budget.Tier != "frontier" || stored.Status.Profile.Source != "repository" {
		t.Fatalf("%s %+v", stored.Spec.Budget.Tier, stored.Status.Profile)
	}
	escalate(g.r.Cfg.Current(), nil)
	if err := g.r.end(t.Context(), g.r.Cfg.Current(), stored, v1alpha1.PhaseEscalated, "stalled"); err != nil {
		t.Fatal(err)
	}
	wantStepped(t, stored, "review-frontier", "out_of_budget")
	n := 0
	for _, o := range stored.Status.Outbox {
		if strings.HasPrefix(o.Key, "profile-escalated-") {
			n++
		}
	}
	if n != 1 || stored.Spec.Budget.Tier != "frontier" {
		t.Fatalf("%d narrations, tier %s", n, stored.Spec.Budget.Tier)
	}
}

// P10: escalation never steps to the profile a task already runs, pinned or scoper-applied alike:
// a maintainer is asked straight away. A floor task still steps to the target.
func TestStepUpSkipsActiveProfile(t *testing.T) {
	for name, c := range map[string]struct {
		profile, source, cohort string
		stepped                 bool
	}{
		"pinned review-frontier":         {"review-frontier", "label", "labeled", false},
		"scoper-applied review-frontier": {"review-frontier", "scoper", "treatment", false},
		"floor review-floor":             {"review-floor", "floor", "treatment", true},
	} {
		t.Run(name, func(t *testing.T) {
			g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name, tk.Status.Profile.Source, tk.Status.Profile.Cohort = c.profile, c.source, c.cohort
			})
			got := g.fail(t, tk, "budget-run")
			if !c.stepped {
				wantEscalated(t, got, "budget-run")
				if got.Status.Profile.Name != c.profile || got.Status.Profile.Source != c.source {
					t.Fatalf("%+v", got.Status.Profile)
				}
				return
			}
			wantStepped(t, got, "review-frontier", "out_of_budget")
		})
	}
}

// ntgwm27i (ai-native-ref#508): a rescued task whose newest run is a reviewer's hits the task cap
// before its retry starts. budget-task stops the next run, whatever role the last one had: the task
// steps up as any unpinned task does, never escalating without a step or an offer.
func TestABudgetTaskStepsUpWhateverRoleRanLast(t *testing.T) {
	g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name, tk.Status.Profile.Cohort, tk.Status.Profile.Harness = "standard", "rescue", "openhands"
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
	})
	got := g.fail(t, tk, "budget-task")
	s := got.Status.Profile.StepUp
	if got.Status.Phase != v1alpha1.PhaseQueued || got.Status.Profile.Name != "careful" || s == nil || s.Trigger != "budget-task" || s.Mode != "auto" {
		t.Fatalf("%s %q %+v %+v", got.Status.Phase, got.Status.Reason, got.Status.Profile, s)
	}
}

// A step that exists but is not taken is offered, with the reason it was not: a run of a role the
// trigger does not step, or an arm of the workflow evaluation. Never a bare escalation.
func TestAStepNotTakenIsOfferedWithItsReason(t *testing.T) {
	for name, edit := range map[string]func(*v1alpha1.Task){
		"role": func(tk *v1alpha1.Task) {
			tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
		},
		"measured": func(tk *v1alpha1.Task) { tk.Status.Profile.Cohort = "control" },
	} {
		t.Run(name, func(t *testing.T) {
			g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name = "standard"
				edit(tk)
			})
			got := g.fail(t, tk, "stalled")
			wantEscalated(t, got, "stalled")
			s := got.Status.Profile.StepUp
			if s == nil || s.Mode != "offered" || s.To != "careful" || !outboxHas(got, "step-up-offered") {
				t.Fatalf("StepUp %+v outbox %+v", s, got.Status.Outbox)
			}
			for _, o := range got.Status.Outbox {
				if strings.HasPrefix(o.Key, "step-up-offered") && !strings.Contains(o.Body, "/factory retry deeper") {
					t.Fatalf("offer %q", o.Body)
				}
			}
		})
	}
}

// cappedRig is a standard task on a repository that caps its workflows at the light tier, $1.00 a task and $0.50 a
// run, with spent micro-dollars used.
func cappedRig(t *testing.T, spent int64) (*rig, *v1alpha1.Task) {
	t.Helper()
	cf := ladderCfg()
	cf.Budgets.EnforceTask = true
	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20, RunUSD: 0.5, TaskUSD: 1}
	cf.Repositories[0].Workflow.Budget = "light"
	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name = config.WorkflowStandard
		tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = spent, spent
	})
	tk.Spec.Budget = triage.BudgetFor(cf, "light")
	st := tk.Status
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	return g, tk
}

// outbox is every text tk still has to post.
func outbox(tk *v1alpha1.Task) string {
	var b strings.Builder
	for _, o := range tk.Status.Outbox {
		b.WriteString(o.Body + "\n")
	}
	return b.String()
}

// The repository's cap holds under the deeper workflow too: the step says what the task gets.
func TestAStepQuotesTheRepositorysCap(t *testing.T) {
	for how, step := range map[string]func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task{
		"automatic": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task { return g.fail(t, tk, "stalled") },
		"asked for": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, "stalled"
			if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
				t.Fatal(err)
			}
			return tk
		},
	} {
		t.Run(how, func(t *testing.T) {
			g, tk := cappedRig(t, 100_000)
			if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.Profile.StepUpCeilingMicroUSD != 1_000_000 {
				t.Fatalf("the card says a step-up costs %d", f.Profile.StepUpCeilingMicroUSD)
			}
			tk = step(t, g, tk)
			s := tk.Status.Profile.StepUp
			if tk.Status.Profile.Name != config.WorkflowCareful || s == nil || s.CeilingMicroUSD != 1_000_000 || tk.Spec.Budget.TaskMicroUSD != 1_000_000 {
				t.Fatalf("%s, step %+v, budget %+v", tk.Status.Profile.Name, s, tk.Spec.Budget)
			}
			if said := outbox(tk); !strings.Contains(said, "New ceiling: $1.00") || strings.Contains(said, "$13.60") {
				t.Fatalf("it says:\n%s", said)
			}
		})
	}
}

// A step whose first run does not fit under the cap neither runs nor is offered: the command would be refused.
func TestAStepThatDoesNotFitTheCapIsNotOffered(t *testing.T) {
	for _, reason := range []string{"budget-task", "stalled"} {
		t.Run(reason, func(t *testing.T) {
			g, tk := cappedRig(t, 900_000)
			tk = g.fail(t, tk, reason)
			wantEscalated(t, tk, reason)
			said := outbox(tk)
			if tk.Status.Profile.StepUp != nil || strings.Contains(said, "$13.60") || strings.Contains(said, "/factory retry deeper") {
				t.Fatalf("offered %+v:\n%s", tk.Status.Profile.StepUp, said)
			}
			if !strings.Contains(said, "this repository's cap of $1.00 for a task leaves $0.10, less than one run") {
				t.Fatalf("it does not say that the repository's cap stopped the step:\n%s", said)
			}
		})
	}
	t.Run("the workflow's own cap", func(t *testing.T) {
		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
			tk.Status.Profile.Name = config.WorkflowStandard
			tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = 13_000_000, 13_000_000
		})
		tk = g.fail(t, tk, "stalled")
		if said := outbox(tk); tk.Status.Profile.StepUp != nil || !strings.Contains(said, "the cap of $13.60 for a task leaves $0.60, less than one run") {
			t.Fatalf("offered %+v:\n%s", tk.Status.Profile.StepUp, said)
		}
	})
}

// An offer made while a run still fitted does not outlive the cap: nothing proposes the retry it would refuse.
func TestAnEarlierOfferEndsAtTheCap(t *testing.T) {
	g, tk := cappedRig(t, 100_000)
	g.r.Cfg.Current().Repositories[0].Workflow.StepUp = "ask"
	tk = g.fail(t, tk, "stalled")
	if s := tk.Status.Profile.StepUp; s == nil || s.Mode != "offered" {
		t.Fatalf("setup: the step is not offered: %+v", s)
	}
	tk.Status.Outbox = nil
	tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseImplementing, ""
	tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = 900_000, 900_000
	tk = g.fail(t, tk, "budget-task")
	wantEscalated(t, tk, "budget-task")
	if said := outbox(tk); tk.Status.Profile.StepUp != nil || strings.Contains(said, "/factory retry deeper") {
		t.Fatalf("offered %+v:\n%s", tk.Status.Profile.StepUp, said)
	}
	if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.Profile.StepUp != nil {
		t.Fatalf("the facts offer %+v", f.Profile.StepUp)
	}
}

// Whatever else holds a step back, one over the confirmed cost says how to confirm more, never a refused retry.
func TestAStepOverTheConfirmedCostNamesNoRefusedRetry(t *testing.T) {
	for name, edit := range map[string]func(*v1alpha1.Task){
		"a reviewer's run": func(tk *v1alpha1.Task) {
			tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "review", StartSeq: 4})
		},
		"the control arm": func(tk *v1alpha1.Task) { tk.Status.Profile.Cohort = "control" },
	} {
		t.Run(name, func(t *testing.T) {
			g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name = config.WorkflowStandard
				tk.Spec.MaxMicroUSD = 5_100_000
				edit(tk)
			})
			tk = g.fail(t, tk, "stalled")
			if said := outbox(tk); strings.Contains(said, "/factory retry deeper") || !strings.Contains(said, "maku start --workflow careful") {
				t.Fatalf("it says:\n%s", said)
			}
		})
	}
}

// A tier raised in the config does not raise a running task's budget: the text quotes the budget.
func TestTheCapQuotedIsTheTasksOwn(t *testing.T) {
	g, tk := cappedRig(t, 900_000)
	light := g.r.Cfg.Current().Tiers["light"]
	light.TaskUSD = 2
	g.r.Cfg.Current().Tiers["light"] = light
	tk = g.fail(t, tk, "stalled")
	if said := outbox(tk); !strings.Contains(said, "this repository's cap of $1.00 for a task leaves $0.10, less than one run") {
		t.Fatalf("it says:\n%s", said)
	}
}

// Every path of a step quotes the budget the task is held to, not a tier's price raised since.
func TestAStepQuotesTheTasksOwnBudget(t *testing.T) {
	for how, step := range map[string]func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task{
		"automatic": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task { return g.fail(t, tk, "stalled") },
		"asked for": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
			tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, "stalled"
			if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
				t.Fatal(err)
			}
			return tk
		},
	} {
		t.Run(how, func(t *testing.T) {
			g, tk := cappedRig(t, 100_000)
			light := g.r.Cfg.Current().Tiers["light"]
			light.TaskUSD = 2
			g.r.Cfg.Current().Tiers["light"] = light
			if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.Profile.StepUpCeilingMicroUSD != 1_000_000 {
				t.Errorf("the card says a step-up costs %d", f.Profile.StepUpCeilingMicroUSD)
			}
			tk = step(t, g, tk)
			s := tk.Status.Profile.StepUp
			if s == nil || s.CeilingMicroUSD != tk.Spec.Budget.TaskMicroUSD || !strings.Contains(outbox(tk), "New ceiling: $1.00") {
				t.Fatalf("step %+v, budget %+v:\n%s", s, tk.Spec.Budget, outbox(tk))
			}
		})
	}
}

// The card's offer quotes what /factory retry deeper would give now, not the ceiling recorded with the offer.
func TestTheOffersFactQuotesTheCommandsCeiling(t *testing.T) {
	cf := ladderCfg()
	cf.Repositories[0].Workflow.StepUp = "ask"
	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Name = config.WorkflowStandard })
	tk = g.fail(t, tk, "budget-task")
	tk.Status.Profile.StepUp.CeilingMicroUSD = 1 // what it said when the offer was made
	_, want, taken := DeeperRetry(cf, tk)
	if su := g.r.factsFor(cf, tk).Profile.StepUp; !taken || su == nil || su.CeilingMicroUSD != want {
		t.Fatalf("the card offers %+v, the command gives %d (taken %v)", su, want, taken)
	}
}

// Every text and the room's facts name /factory retry deeper exactly when the command would be taken.
func TestTheDeeperRetryIsNamedOnlyWhenItWouldBeTaken(t *testing.T) {
	for name, tc := range map[string]struct {
		confirmed int64
		taken     bool
	}{
		"over the confirmed cost":   {5_100_000, false},
		"within the confirmed cost": {20_000_000, true},
		"no confirmed cost":         {0, true},
	} {
		t.Run(name, func(t *testing.T) {
			cf := ladderCfg()
			cf.Repositories[0].Workflow.StepUp = "ask"
			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name = config.WorkflowStandard
				tk.Spec.MaxMicroUSD = tc.confirmed
			})
			tk = g.fail(t, tk, "budget-task")
			wantEscalated(t, tk, "budget-task")
			said := outbox(tk)
			if got := strings.Contains(said, "/factory retry deeper"); got != tc.taken {
				t.Errorf("the command is named: %v, want %v:\n%s", got, tc.taken, said)
			}
			if got := g.r.factsFor(cf, tk).Profile.StepUp != nil; got != tc.taken {
				t.Errorf("the facts offer the step: %v, want %v", got, tc.taken)
			}
			if err := g.r.stepUpBy(t.Context(), cf, tk, "smana", 77); err != nil {
				t.Fatal(err)
			}
			if got := tk.Status.Profile.Source == "escalation"; got != tc.taken {
				t.Errorf("the command is taken: %v, want %v", got, tc.taken)
			}
		})
	}
}

// An offer names one workflow: the command runs that one, not another failure's.
func TestTheDeeperRetryRunsTheWorkflowOffered(t *testing.T) {
	cf := stepCfg()
	cf.Repositories[0].Workflow.StepUp = "ask"
	g, tk := stepRig(t, cf, nil)
	tk = g.fail(t, tk, "not_met")
	if s := tk.Status.Profile.StepUp; s == nil || s.To != "review-search" {
		t.Fatalf("setup: offered %+v", s)
	}
	if err := g.r.stepUpBy(t.Context(), cf, tk, "smana", 77); err != nil {
		t.Fatal(err)
	}
	if p := tk.Status.Profile; p.Name != "review-search" || p.Hash != cf.WorkflowHash("review-search") {
		t.Fatalf("it runs %s, hash %q", p.Name, p.Hash)
	}
}

// The step's text promises a planning run only when one comes next.
func TestAStepSaysWhichRunComesNext(t *testing.T) {
	t.Run("the implementer", func(t *testing.T) {
		g, tk := stepRig(t, ladderCfg(), func(tk *v1alpha1.Task) { tk.Status.Profile.Name = config.WorkflowStandard })
		tk = g.fail(t, tk, "stalled")
		if said := outbox(tk); strings.Contains(said, "scoped first") || !strings.Contains(said, "It runs once more, judged before review, on the same branch") {
			t.Fatalf("it says:\n%s", said)
		}
		if tk = g.reconcile(t, tk.Name, 1); current(tk).Role != "implementer" {
			t.Fatalf("setup: the next run is %+v", current(tk))
		}
	})
	t.Run("the scoper", func(t *testing.T) {
		g, tk := planGateRig(t, "alice")
		g.reconcile(t, tk.Name, 3)
		tk = endRun(t, g, 0, "BudgetExhausted", "budget-run")
		if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
			t.Fatal(err)
		}
		if said := outbox(tk); !strings.Contains(said, "It runs once more, scoped first and judged before review") {
			t.Fatalf("it says:\n%s", said)
		}
	})
}

// A step rebuilds the spec from the next workflow. The stages a policy required come back with it.
func TestAStepKeepsTheStagesAPolicyRequired(t *testing.T) {
	for _, tc := range []struct{ from, requires, to string }{
		{config.WorkflowQuick, "judge", config.WorkflowStandard},
		{config.WorkflowQuick, "review", config.WorkflowStandard},
		{config.WorkflowStandard, "judge", config.WorkflowCareful},
	} {
		for how, step := range map[string]func(*testing.T, *rig, *v1alpha1.Task) *v1alpha1.Task{
			"automatic": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task { return g.fail(t, tk, "stalled") },
			"asked for": func(t *testing.T, g *rig, tk *v1alpha1.Task) *v1alpha1.Task {
				tk.Status.Phase, tk.Status.Reason = v1alpha1.PhaseEscalated, "stalled"
				if err := g.r.stepUpBy(t.Context(), g.r.Cfg.Current(), tk, "smana", 77); err != nil {
					t.Fatal(err)
				}
				return tk
			},
		} {
			t.Run(tc.from+" with a required "+tc.requires+", "+how, func(t *testing.T) {
				cf := ladderCfg()
				cf.Repositories[0].Classes["review"] = config.Class{Live: true, Requires: []string{tc.requires}}
				g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
					tk.Status.Profile.Name = tc.from
					tk.Status.Usage.CostMicroUSD = 100_000
				})
				if _, err := g.r.applyClassRequires(t.Context(), cf, tk, tk.Status.Profile, "review"); err != nil {
					t.Fatal(err)
				}
				st := tk.Status
				if err := g.c.Update(t.Context(), tk); err != nil {
					t.Fatal(err)
				}
				tk.Status = st
				tk = step(t, g, tk)
				if tk.Status.Profile.Name != tc.to {
					t.Fatalf("setup: %s/%s under %s", tk.Status.Phase, tk.Status.Reason, tk.Status.Profile.Name)
				}
				judged := tk.Spec.Loop != nil && tk.Spec.Loop.JudgeModel != ""
				reviewed := slices.Contains(cf.Templates[tk.Spec.Template].Roles, "reviewer")
				if tc.requires == "judge" && !judged || tc.requires == "review" && !reviewed {
					t.Fatalf("the required %s is gone: template %s, loop %+v", tc.requires, tk.Spec.Template, tk.Spec.Loop)
				}
			})
		}
	}
}

// So does the scoper's pick, which rebuilds the spec the same way.
func TestTheScopersPickKeepsTheStagesAPolicyRequired(t *testing.T) {
	cf := ladderCfg()
	g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
		tk.Status.Profile.Name = config.WorkflowQuick
		tk.Status.Profile.Requires = &v1alpha1.ClassRequiresStatus{By: "review", Stages: []string{"judge", "review"}}
	})
	if err := g.r.applyProfile(t.Context(), cf, tk, profileDecision{Name: config.WorkflowStandard, Source: "scoper"}); err != nil {
		t.Fatal(err)
	}
	if tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "" || tk.Spec.Template != "pair" {
		t.Fatalf("template %s, loop %+v", tk.Spec.Template, tk.Spec.Loop)
	}
}

// A stage the workflow already ran is required all the same when the policy is matched late, from the plan or
// from the diff: a step to a workflow without it brings it back.
func TestAStepKeepsALateRequirementTheWorkflowAlreadyMet(t *testing.T) {
	for name, late := range map[string]func(*rig, *v1alpha1.Task) error{
		"the plan": func(g *rig, tk *v1alpha1.Task) error {
			return g.r.applyLatePlanRequires(t.Context(), g.r.Cfg.Current(), tk, []string{"infrastructure/app.yaml"})
		},
		"the diff": func(g *rig, tk *v1alpha1.Task) error {
			tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, HeadSHA: head1}
			g.f.SetFileStats(forge.FileStat{Path: "infrastructure/app.yaml", Additions: 2})
			return g.r.applyLateDiffRequires(t.Context(), g.r.Cfg.Current(), tk)
		},
	} {
		t.Run(name, func(t *testing.T) {
			cf := ladderCfg()
			cf.Repositories[0].Classes["infra"] = config.Class{Live: true, AllowedFiles: []string{`^infrastructure/.*$`}, Requires: []string{"judge", "review"}}
			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Name = config.WorkflowCareful })
			if !slices.Contains(cf.Templates[tk.Spec.Template].Roles, "reviewer") || tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "" {
				t.Fatalf("setup: template %s, loop %+v", tk.Spec.Template, tk.Spec.Loop)
			}
			if err := late(g, tk); err != nil {
				t.Fatal(err)
			}
			if err := g.r.applyProfile(t.Context(), cf, tk, profileDecision{Name: config.WorkflowQuick, Source: "escalation"}); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(cf.Templates[tk.Spec.Template].Roles, "reviewer") || tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "" {
				t.Fatalf("template %s, loop %+v, requires %+v: a required stage is gone", tk.Spec.Template, tk.Spec.Loop, tk.Status.Profile.Requires)
			}
		})
	}
}
