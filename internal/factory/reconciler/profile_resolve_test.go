// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/intake"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/factory/triage"
)

const testsDecl = "tests:\n  paths: [tests/]\n"

// resolveCfg is profileCfg with two other workflows, search first and careful (its tester the
// repository's opt-in), and mode.
func resolveCfg(mode string, percent int) *config.Config {
	c := profileCfg(true)
	steps := int32(7)
	steps40 := int32(40)
	c.Loops["review-search"] = config.Loop{StallSteps: &steps, Search: true}
	c.Loops["careful"] = config.Loop{StallSteps: &steps40, Search: true, Scope: config.ScopeScoper, Tests: true}
	c.HarnessProfiles["review-search"] = config.HarnessProfile{Loop: "review-search", Description: "search first"}
	c.HarnessProfiles["careful"] = config.HarnessProfile{Loop: "careful", Description: "tests first"} // the repository's tester runs on a row with tests: true (WF7)
	c.Repositories[0].Workflow.TestFirst = true
	c.Evaluation = config.Evaluation{Mode: mode, ControlPercent: percent}
	return c
}

// triagedRig is a review task past triage under cf, its checks declaration decl.
func triagedRig(t *testing.T, cf *config.Config, label, decl string) (*rig, *v1alpha1.Task) {
	t.Helper()
	g := profileRig(t, cf, issueTask("3buqdlot", 7, "fix it"), label)
	if decl != "" {
		g.f.SetMainFiles(map[string]string{".github/agent-checks.yaml": decl})
	}
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Profile == nil {
		t.Fatal("no profile at triage")
	}
	return g, tk
}

func TestResolutionTable(t *testing.T) {
	type want struct {
		name, source, reason, recommended string
		steps                             int32
		testFirst                         bool
	}
	floor := func(source, reason, rec string) want { return want{"review-floor", source, reason, rec, 40, false} }
	for name, c := range map[string]struct {
		mode, label, profile, decl string
		percent                    int
		internal, failed           bool
		want                       want
	}{
		"applied":       {mode: "apply", profile: "review-search", want: want{"review-search", "scoper", "", "review-search", 7, false}},
		"applied tests": {mode: "apply", profile: "careful", decl: testsDecl, want: want{"careful", "scoper", "", "careful", 40, true}},
		"absent":        {mode: "apply", want: floor("repository", "none", "")},
		"the floor":     {mode: "apply", profile: "review-floor", want: floor("repository", "none", "review-floor")},
		"unknown":       {mode: "apply", profile: "zzz", want: floor("repository", "unknown", "zzz")},
		// WF7: an internal task runs no tester, so careful applies without reading the tests paths.
		"internal":       {mode: "apply", profile: "careful", internal: true, want: want{"careful", "scoper", "", "careful", 40, true}},
		"no tests paths": {mode: "apply", profile: "careful", want: floor("repository", "no_tests_paths", "careful")},
		"observe":        {mode: "observe", profile: "review-search", want: floor("repository", "observe", "review-search")},
		"control":        {mode: "apply", percent: 100, profile: "review-search", want: floor("control", "", "review-search")},
		// P8: a class label is no pin: the scoper's pick applies as for any task.
		"labelled":          {mode: "apply", label: "class:review", profile: "review-search", want: want{"review-search", "scoper", "", "review-search", 7, false}},
		"labelled, control": {mode: "apply", label: "class:review", percent: 100, profile: "review-search", want: floor("control", "", "review-search")},
		"scoper failed":     {mode: "apply", failed: true, want: floor("repository", "scoper_failed", "")},
		"control, failed":   {mode: "apply", percent: 100, failed: true, want: floor("control", "scoper_failed", "")},
	} {
		t.Run(name, func(t *testing.T) {
			g, tk := triagedRig(t, resolveCfg(c.mode, c.percent), c.label, c.decl)
			if c.internal {
				tk.Spec.DataClass = "internal"
			}
			tier := tk.Spec.Budget.Tier
			var sc *envelope.Scope
			if !c.failed {
				s := readyScope()
				s.Profile = c.profile
				if c.profile != "" {
					s.ProfileWhy = "because"
				}
				sc = &s
			}
			if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, sc); err != nil {
				t.Fatal(err)
			}
			p := tk.Status.Profile
			if p == nil || !p.Resolved || p.Name != c.want.name || p.Source != c.want.source || p.Reason != c.want.reason ||
				p.Recommended != c.want.recommended || p.TestFirst != c.want.testFirst || !p.Checks {
				t.Fatalf("profile %+v, want %+v", p, c.want)
			}
			if want := g.r.Cfg.Current().WorkflowHash(c.want.name); p.Hash != want {
				t.Fatalf("hash %q, want %q", p.Hash, want)
			}
			if c.want.recommended != "" && p.Why != "because" {
				t.Fatalf("why %q", p.Why)
			}
			if tk.Spec.Template != "pair" || tk.Spec.Loop == nil || tk.Spec.Loop.StallSteps != c.want.steps || tk.Spec.Budget.Tier != tier {
				t.Fatalf("spec %s %+v %s", tk.Spec.Template, tk.Spec.Loop, tk.Spec.Budget.Tier)
			}
			hasChosen := slices.ContainsFunc(tk.Status.Outbox, func(o v1alpha1.Narration) bool {
				return o.Key == "profile-chosen-0" && strings.Contains(o.Body, c.want.name)
			})
			if wantChosen := c.want.source == "scoper"; hasChosen != wantChosen {
				t.Fatalf("outbox %+v (want profile-chosen=%v)", tk.Status.Outbox, wantChosen)
			}
			rec := c.want.recommended
			switch rec {
			case "":
				rec = "none"
			case "zzz", "review-other":
				rec = "other"
			}
			cohort := "treatment"
			if c.percent == 100 {
				cohort = "control"
			}
			want := []string{fmt.Sprintf("profile review %s %s %v", cohort, rec, c.want.source == "scoper")}
			got := slices.DeleteFunc(slices.Clone(g.metrics.recorded), func(m string) bool { return !strings.HasPrefix(m, "profile ") })
			if !slices.Equal(got, want) {
				t.Fatalf("metrics %q, want %q", got, want)
			}
		})
	}
}

type fileAtErrorMerger struct {
	forge.Merger
	err error
}

func (m *fileAtErrorMerger) FileAt(ctx context.Context, path, ref string) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	return m.Merger.FileAt(ctx, path, ref)
}

func TestResolutionRetriesChecksReadErrors(t *testing.T) {
	g, tk := triagedRig(t, resolveCfg("apply", 0), "", testsDecl)
	merger := &fileAtErrorMerger{Merger: g.f, err: errors.New("GitHub is temporarily unavailable")}
	g.r.Merger = merger
	sc := readyScope()
	sc.Profile = "careful"

	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err == nil {
		t.Fatal("the checks read should fail")
	}
	if p := tk.Status.Profile; p.Resolved || countProfile(g.metrics.recorded) != 0 {
		t.Fatalf("the failed read resolved the profile: %+v, metrics %v", p, g.metrics.recorded)
	}

	merger.err = nil
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
		t.Fatal(err)
	}
	if p := tk.Status.Profile; !p.Resolved || p.Name != "careful" || p.Source != "scoper" || !p.TestFirst {
		t.Fatalf("profile after retry %+v", p)
	}
}

// The step that resolves fails its status write: the replay writes the spec once, queues one line
// and counts once.
func TestResolutionReplaysOnce(t *testing.T) {
	cf := resolveCfg("apply", 0)
	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
	g := profileRig(t, cf, issueTask("3buqdlot", 7, "# Fix the link\n\n## Acceptance check\nthe link resolves"), "")
	g.f.SetFile(".github/agent-factory/steering/review.md", reviewNote)
	if tk := g.reconcile(t, "3buqdlot", 3); len(tk.Status.Runs) != 1 {
		t.Fatalf("%s %s %+v %q", tk.Status.Phase, tk.Spec.ScopeMode, tk.Status.Runs, tk.Status.Reason)
	}
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "review-search", "because"
	scopeHandoff(g, 0, sc)
	g.runs.set(rid(0), "Succeeded")
	g.log.end(rid(0), "Succeeded", "agent_finished")
	updates, failed := 0, false
	g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, cl client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			updates++
			return cl.Update(ctx, o, opts...)
		},
		SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if tk, ok := o.(*v1alpha1.Task); ok && tk.Status.Profile != nil && tk.Status.Profile.Resolved && !failed {
				failed = true
				return errors.New("status write refused")
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil || !failed {
		t.Fatalf("the status write should fail: %v", err)
	}
	if n := countProfile(g.metrics.recorded); n != 0 {
		t.Fatalf("counted before the write: %v", g.metrics.recorded)
	}
	hash, w := cf.WorkflowHash("review-search"), cf.HarnessProfiles["review-search"]
	w.Effort = map[string]config.Effort{"reviewer": "low"} // the workflow changes before the replay: the task took the old one
	cf.HarnessProfiles["review-search"] = w
	tk := g.reconcile(t, "3buqdlot", 1)
	if p := tk.Status.Profile; p == nil || p.Name != "review-search" || p.Hash != hash || !p.Resolved || tk.Status.Phase != v1alpha1.PhaseQueued ||
		tk.Status.Scope == nil || tk.Status.Scope.State != "ready" || tk.Spec.ScopeMode != string(config.ScopeScoper) {
		t.Fatalf("%s %q %+v %+v", tk.Status.Phase, tk.Status.Reason, tk.Status.Runs, p)
	}
	keys := 0
	for _, o := range tk.Status.Outbox {
		if strings.HasPrefix(o.Key, "profile-chosen-") {
			keys++
		}
	}
	if updates != 1 || keys+len(slices.DeleteFunc(slices.Clone(tk.Status.Narrated), func(k string) bool { return !strings.HasPrefix(k, "profile-chosen-") })) != 1 ||
		countProfile(g.metrics.recorded) != 1 {
		t.Fatalf("updates %d, outbox %+v narrated %v, metrics %v", updates, tk.Status.Outbox, tk.Status.Narrated, g.metrics.recorded)
	}
}

func countProfile(ms []string) int {
	n := 0
	for _, m := range ms {
		if strings.HasPrefix(m, "profile ") {
			n++
		}
	}
	return n
}

// A profile frozen at resolution holds when config drops it: checks and the tester as frozen.
func TestADeletedProfileKeepsTheFrozenOne(t *testing.T) {
	cf := resolveCfg("apply", 0)
	g, tk := triagedRig(t, cf, "", testsDecl)
	declares(g, tk.Spec.Repository)
	sc := readyScope()
	sc.Profile = "careful"
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
		t.Fatal(err)
	}
	delete(cf.HarnessProfiles, "careful")
	cf.Repositories[0].Workflow.TestFirst = false
	if !g.r.testFirst(g.r.Cfg.Current(), tk) || !g.r.implementerSpec(g.r.Cfg.Current(), tk, "brief").Checks || !g.r.testerDue(g.r.Cfg.Current(), tk) {
		t.Fatalf("testFirst %v checks %v", g.r.testFirst(g.r.Cfg.Current(), tk), g.r.implementerSpec(g.r.Cfg.Current(), tk, "brief").Checks)
	}
}

func TestResolutionNeverLowersTheTier(t *testing.T) {
	cf := resolveCfg("apply", 0)
	g, tk := triagedRig(t, cf, "", "")
	tk.Spec.Budget = triage.BudgetFor(cf, "frontier")
	sc := readyScope()
	sc.Profile = "review-search"
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
		t.Fatal(err)
	}
	if tk.Status.Profile.Name != "review-search" || tk.Spec.Budget.Tier != "frontier" {
		t.Fatalf("%+v %s", tk.Status.Profile, tk.Spec.Budget.Tier)
	}
}

func TestASplitChildKeepsToday(t *testing.T) {
	cf := resolveCfg("apply", 0)
	g, tk := triagedRig(t, cf, "", "")
	tk.Spec.Parent = &v1alpha1.Parent{Task: "parent1"}
	before := *tk.Status.Profile
	sc := readyScope()
	sc.Profile = "review-search"
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*tk.Status.Profile, before) || len(tk.Status.Outbox) != 0 || countProfile(g.metrics.recorded) != 0 {
		t.Fatalf("%+v %+v", tk.Status.Profile, tk.Status.Outbox)
	}
}

// harnessed gives c's repository a default workflow and one other, applied.
func harnessed(c *config.Config) {
	c.HarnessProfiles = map[string]config.HarnessProfile{"review-floor": {}, "review-wide": {Checks: new(true), Description: "wide"}}
	c.Repositories[0].Workflow.Default = "review-floor"
	c.Evaluation.Mode = config.EvaluationApply
}

// harnessedScoper is a scoper-mode task under harnessed config, edited before triage, past its scoper's start.
func harnessedScoper(t *testing.T, edit func(*v1alpha1.Task)) *rig {
	t.Helper()
	tk := issueTask("3buqdlot", 7, "# Fix the link\n\n## Acceptance check\nthe link resolves")
	if edit != nil {
		edit(tk)
	}
	g := newRig(t, tk)
	g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Scope: config.ScopeScoper}}
	g.r.Cfg.Current().Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
	harnessed(g.r.Cfg.Current())
	g.f.SetFile(".github/agent-factory/steering/review.md", reviewNote)
	g.reconcile(t, "3buqdlot", 3)
	return g
}

// wantResolved checks tk's profile and its profile-chosen narrations (queued or posted).
func wantResolved(t *testing.T, tk *v1alpha1.Task, name, source, reason string, narrations int) {
	t.Helper()
	p := tk.Status.Profile
	if p == nil || !p.Resolved || p.Name != name || p.Source != source || p.Reason != reason {
		t.Fatalf("%s %+v, want %s %s %s", tk.Status.Phase, p, name, source, reason)
	}
	n := 0
	for _, o := range tk.Status.Outbox {
		if strings.HasPrefix(o.Key, "profile-chosen-") {
			n++
		}
	}
	for _, k := range tk.Status.Narrated {
		if strings.HasPrefix(k, "profile-chosen-") {
			n++
		}
	}
	if n != narrations {
		t.Fatalf("%d profile-chosen narrations, want %d: %+v %v", n, narrations, tk.Status.Outbox, tk.Status.Narrated)
	}
}

// Every scoper end that queues the task itself resolves its profile first.
func TestEveryRunnableScoperEndResolves(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		g := harnessedScoper(t, nil)
		tk := endScoper(t, g, "Succeeded", "agent_finished")
		if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Scope.State != "missing" {
			t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Scope)
		}
		wantResolved(t, tk, "review-floor", "repository", "scoper_failed", 0)
	})
	t.Run("assumed, no issue yet", func(t *testing.T) {
		g := harnessedScoper(t, func(tk *v1alpha1.Task) { tk.Spec.Issue = 0 })
		scopeHandoff(g, 0, questionScope())
		tk := endScoper(t, g, "Succeeded", "agent_finished")
		if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Scope.State != "assumed" {
			t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Scope)
		}
		wantResolved(t, tk, "review-floor", "repository", "none", 0)
	})
	t.Run("assumed on retry", func(t *testing.T) {
		g := harnessedScoper(t, nil)
		scopeHandoff(g, 0, questionScope())
		if tk := endScoper(t, g, "Succeeded", "agent_finished"); tk.Status.Profile.Resolved {
			t.Fatalf("a bounce waits unresolved: %+v", tk.Status.Profile)
		}
		g.r.Now = func() time.Time { return now.Add(time.Hour) }
		g.f.SetComments(7, retryBy(77, "smana", -30*time.Minute))
		tk := g.reconcile(t, "3buqdlot", 1)
		if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Scope.State != "assumed" {
			t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Scope)
		}
		wantResolved(t, tk, "review-floor", "repository", "none", 0)
	})
}

// harnessedSplit is a split rig under harnessed config whose scoper recommends review-wide with a
// split of n parts.
func harnessedSplit(t *testing.T, n int) (*rig, *v1alpha1.Task) {
	t.Helper()
	g := splitRigWith(t, "frontier", false, nil)
	harnessed(g.r.Cfg.Current())
	g.reconcile(t, "3buqdlot", 3)
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "review-wide", "two pages"
	splitHandoffOf(g, 0, sc, parts(n))
	return g, endScoper(t, g, "Succeeded", "agent_finished")
}

func TestASplitResolvesWhenTheTaskRunsWhole(t *testing.T) {
	t.Run("ignored", func(t *testing.T) {
		_, tk := harnessedSplit(t, 4) // over maxChildren 3
		if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Split.State != SplitIgnored {
			t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Split)
		}
		wantResolved(t, tk, "review-wide", "scoper", "", 1)
	})
	t.Run("declined by a retry", func(t *testing.T) {
		g, tk := harnessedSplit(t, 2)
		if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Profile.Resolved {
			t.Fatalf("a proposal waits unresolved: %s %+v", tk.Status.Phase, tk.Status.Profile)
		}
		g.r.Now = func() time.Time { return now.Add(time.Hour) }
		g.f.SetComments(7, retryBy(77, "Smana", -30*time.Minute))
		tk = g.reconcile(t, "3buqdlot", 1)
		if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Split.State != "declined" {
			t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Split)
		}
		wantResolved(t, tk, "review-wide", "scoper", "", 1)
	})
	t.Run("approved", func(t *testing.T) {
		g, _ := harnessedSplit(t, 2)
		g.r.Now = func() time.Time { return now.Add(time.Hour) }
		g.f.SetComments(7, splitBy(80, "Smana"))
		tk := g.reconcile(t, "3buqdlot", 1)
		if tk.Status.Split.State != SplitApproved || tk.Status.Profile == nil || tk.Status.Profile.Resolved {
			t.Fatalf("%s %+v %+v", tk.Status.Phase, tk.Status.Split, tk.Status.Profile)
		}
	})
}

// A harness class whose row runs no scoper resolves as it is queued, once, uncounted.
func TestAnUnscopedTaskResolvesAtAdmission(t *testing.T) {
	cf := resolveCfg("apply", 0)
	steps := int32(40)
	cf.Loops["review-floor"] = config.Loop{StallSteps: &steps}
	g := profileRig(t, cf, issueTask("3buqdlot", 7, "fix it"), "")
	failed := false
	g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if tk, ok := o.(*v1alpha1.Task); ok && tk.Status.Phase == v1alpha1.PhaseQueued && !failed {
				failed = true
				return errors.New("status write refused")
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	g.reconcile(t, "3buqdlot", 1) // Received → Triaged
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil || !failed {
		t.Fatalf("the Queued write should fail: %v", err)
	}
	tk := g.reconcile(t, "3buqdlot", 2) // Triaged → Queued, then the run
	if tk.Spec.ScopeMode != string(config.ScopeOff) {
		t.Fatalf("scope %s", tk.Spec.ScopeMode)
	}
	wantResolved(t, tk, "review-floor", "repository", "", 0)
	if p := tk.Status.Profile; p.Recommended != "" || p.Why != "" || countProfile(g.metrics.recorded) != 0 {
		t.Fatalf("%+v %v", p, g.metrics.recorded)
	}
}

// flakyLog fails the next EventsSince once when armed, as a broker outage would.
type flakyLog struct {
	*fakeLog
	fail bool
}

func (l *flakyLog) EventsSince(ctx context.Context, room string, after int64, keep func(envelope.Event) bool) ([]envelope.Event, int64, error) {
	if l.fail {
		l.fail = false
		return nil, 0, errors.New("broker down")
	}
	return l.fakeLog.EventsSince(ctx, room, after, keep)
}

// A question scope bounced for an answer runs assumed on retry, on the floor.
func TestAnAssumedRetryAppliesNoRecommendation(t *testing.T) {
	g := harnessedScoper(t, nil)
	scopeHandoff(g, 0, questionScope())
	if tk := endScoper(t, g, "Succeeded", "agent_finished"); tk.Status.Reason != ReasonNeedsAuthor {
		t.Fatalf("%s %q", tk.Status.Phase, tk.Status.Reason)
	}
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	g.f.SetComments(7, retryBy(77, "smana", -30*time.Minute))
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Scope.State != "assumed" || tk.Status.Profile.Recommended != "" {
		t.Fatalf("%+v %+v", tk.Status.Scope, tk.Status.Profile)
	}
	wantResolved(t, tk, "review-floor", "repository", "none", 0)
}

// A broker error reading the scope leaves the retry unhandled; the next reconcile replays it once.
func TestABrokerErrorReplaysTheRetry(t *testing.T) {
	g := harnessedScoper(t, nil)
	scopeHandoff(g, 0, questionScope())
	endScoper(t, g, "Succeeded", "agent_finished")
	fl := &flakyLog{fakeLog: g.log, fail: true}
	g.r.Rooms = fl
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	g.f.SetComments(7, retryBy(77, "smana", -30*time.Minute))
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil {
		t.Fatal("the broker error should surface")
	}
	tk := g.reconcile(t, "3buqdlot", 0)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Retries != 0 || slices.Contains(tk.Status.Handled, 77) ||
		tk.Status.Scope.State != "question" || tk.Status.Profile.Resolved {
		t.Fatalf("the retry changed state: %s %d %v %+v %+v", tk.Status.Phase, tk.Status.Retries, tk.Status.Handled, tk.Status.Scope, tk.Status.Profile)
	}
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Retries != 1 {
		t.Fatalf("%s %d", tk.Status.Phase, tk.Status.Retries)
	}
	wantResolved(t, tk, "review-floor", "repository", "none", 0)
}

// A refused spec write leaves the profile unresolved, unnarrated and uncounted; the next try applies once.
func TestARefusedSpecWriteLeavesItUnresolved(t *testing.T) {
	g, tk := triagedRig(t, resolveCfg("apply", 0), "", "")
	refuse := true
	g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
		Update: func(ctx context.Context, cl client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			if refuse {
				refuse = false
				return errors.New("spec write refused")
			}
			return cl.Update(ctx, o, opts...)
		}})
	sc := readyScope()
	sc.Profile = "review-search"
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err == nil {
		t.Fatal("the refusal should surface")
	}
	if p := tk.Status.Profile; p.Resolved || p.Name != "review-floor" || p.Recommended != "" || len(tk.Status.Outbox) != 0 || countProfile(g.metrics.recorded) != 0 {
		t.Fatalf("%+v %+v %v", p, tk.Status.Outbox, g.metrics.recorded)
	}
	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
		t.Fatal(err)
	}
	if p := tk.Status.Profile; !p.Resolved || p.Name != "review-search" || tk.Spec.Loop.StallSteps != 7 || len(tk.Status.Outbox) != 1 || countProfile(g.metrics.recorded) != 1 {
		t.Fatalf("%+v %+v %v", p, tk.Status.Outbox, g.metrics.recorded)
	}
}

// The spec write landed and the status write did not; the config then turns the mode to observe.
// The replay recovers the persisted decision: spec and status agree, one narration, one count.
func TestAReplayRecoversThePersistedResolution(t *testing.T) {
	cf := resolveCfg("apply", 0)
	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
	g := profileRig(t, cf, issueTask("3buqdlot", 7, "# Fix the link\n\n## Acceptance check\nthe link resolves"), "")
	g.f.SetFile(".github/agent-factory/steering/review.md", reviewNote)
	g.reconcile(t, "3buqdlot", 3)
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "review-search", "because"
	scopeHandoff(g, 0, sc)
	g.runs.set(rid(0), "Succeeded")
	g.log.end(rid(0), "Succeeded", "agent_finished")
	failed := false
	g.r.Client = interceptor.NewClient(g.c.(client.WithWatch), interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if tk, ok := o.(*v1alpha1.Task); ok && tk.Status.Profile != nil && tk.Status.Profile.Resolved && !failed {
				failed = true
				return errors.New("status write refused")
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		}})
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil || !failed {
		t.Fatalf("the status write should fail: %v", err)
	}
	if stored := g.get(t); stored.Spec.Loop == nil || stored.Spec.Loop.StallSteps != 7 || stored.Status.Profile.Resolved {
		t.Fatalf("the spec write landed alone: %+v %+v", stored.Spec.Loop, stored.Status.Profile)
	}
	// Between the two writes the config changes under the task: observe, and the workflow is gone.
	// The persisted decision binds: status, narration, the recommendation count and the outcome's
	// label all say what was decided.
	cf.Evaluation.Mode = config.EvaluationObserve
	delete(cf.HarnessProfiles, "review-search")
	tk := g.reconcile(t, "3buqdlot", 1)
	wantResolved(t, tk, "review-search", "scoper", "", 1)
	if tk.Spec.Loop == nil || tk.Spec.Loop.StallSteps != 7 || tk.Status.Profile.Recommended != "review-search" || tk.Status.Profile.Why != "because" {
		t.Fatalf("%+v %+v", tk.Spec.Loop, tk.Status.Profile)
	}
	if c := g.f.Comments(7); !strings.Contains(c[len(c)-1], "`review-search`") || !strings.Contains(c[len(c)-1], "```\nbecause\n```") {
		t.Fatalf("narration %q", c[len(c)-1])
	}
	if got := slices.DeleteFunc(slices.Clone(g.metrics.recorded), func(m string) bool { return !strings.HasPrefix(m, "profile ") }); !slices.Equal(got, []string{"profile review treatment review-search true"}) {
		t.Fatalf("metrics %q", got)
	}
	tk.Annotations[v1alpha1.AnnotationStop] = "true"
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	g.reconcile(t, "3buqdlot", 1)
	g.settled(t, "3buqdlot")
	if got := taskOutcomes(g.metrics.recorded); len(got) != 1 || !strings.Contains(got[0], "review-search scoper review-search stopped") {
		t.Fatalf("outcome %q", got)
	}
	if got := interventions(g.metrics.recorded); !slices.Equal(got, []string{"intervention stop treatment review-search review-search"}) {
		t.Fatalf("interventions %q", got)
	}
}

// R31: a task with no issue (a planned one's, before it is filed) resolves its workflow before it has a pull request, so
// the announcement has nowhere to go yet. It stays in the outbox, is posted once the pull request
// exists, and once only.
func TestAProfileAnnouncementWaitsForATarget(t *testing.T) {
	cf := resolveCfg("apply", 0)
	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
	tk := issueTask("3buqdlot", 0, "# Fix the link\n\n## Acceptance check\nthe link resolves")
	g := profileRig(t, cf, tk, "")
	g.f.SetFile(".github/agent-factory/steering/review.md", reviewNote)
	g.reconcile(t, "3buqdlot", 3)
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "review-search", "because"
	scopeHandoff(g, 0, sc)
	g.runs.set(rid(0), "Succeeded")
	g.log.end(rid(0), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2)
	if p := tk.Status.Profile; p == nil || !p.Resolved || p.Name != "review-search" {
		t.Fatalf("%+v", p)
	}
	pending := slices.IndexFunc(tk.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, "profile-chosen-") })
	if pending < 0 || tk.Status.Outbox[pending].Number != 0 || len(g.f.Comments(12)) != 0 || slices.ContainsFunc(tk.Status.Narrated, func(k string) bool { return strings.HasPrefix(k, "profile-chosen-") }) {
		t.Fatalf("pending: %+v %v", tk.Status.Outbox, tk.Status.Narrated)
	}
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", HeadRef: "agent/3buqdlot", HeadSHA: "abc", Author: "ogenki-agents[bot]", State: "OPEN"})
	g.log.handoff(rid(1), "abc")
	g.finish(rid(1), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2)
	if tk.Status.PullRequest == nil || tk.Status.PullRequest.Number != 12 {
		t.Fatalf("%+v", tk.Status.PullRequest)
	}
	// R34: each claim carries the cohort and the profile the task ran under when it started.
	if s0, s1 := g.runs.specs[rid(0)], g.runs.specs[rid(1)]; s0.Cohort != "treatment" || s0.Profile != "review-floor" || s1.Cohort != "treatment" || s1.Profile != "review-search" {
		t.Fatalf("claims %q %q / %q %q", s0.Cohort, s0.Profile, s1.Cohort, s1.Profile)
	}
	announced := func() int {
		n := 0
		for _, c := range g.f.Comments(12) {
			if strings.Contains(c, "runs the workflow `review-search`") {
				n++
			}
		}
		return n
	}
	if got := g.f.Comments(12); announced() != 1 || !strings.Contains(got[0], "runs the workflow") {
		t.Fatalf("posted first, once: %q", got)
	}
	tk = g.reconcile(t, "3buqdlot", 2)
	if announced() != 1 || slices.ContainsFunc(tk.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, "profile-chosen-") }) {
		t.Fatalf("once: %q %+v", g.f.Comments(12), tk.Status.Outbox)
	}
}

// R31's other end: a task that ends with no target drops the waiting announcement, so its outbox
// empties and the task closes.
func TestAWaitingAnnouncementIsDroppedAtTheEnd(t *testing.T) {
	cf := resolveCfg("apply", 0)
	cf.Tiers["light"] = config.Tier{Model: "agent-default", RunTokens: 300_000, TaskTokens: 600_000, RunMinutes: 20}
	tk := issueTask("3buqdlot", 0, "# Fix the link\n\n## Acceptance check\nthe link resolves")
	g := profileRig(t, cf, tk, "")
	g.f.SetFile(".github/agent-factory/steering/review.md", reviewNote)
	g.reconcile(t, "3buqdlot", 3)
	sc := readyScope()
	sc.Profile = "review-search"
	scopeHandoff(g, 0, sc)
	g.finish(rid(0), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2)
	if !slices.ContainsFunc(tk.Status.Outbox, func(o v1alpha1.Narration) bool { return strings.HasPrefix(o.Key, "profile-chosen-") }) {
		t.Fatalf("%+v", tk.Status.Outbox)
	}
	tk.Annotations[v1alpha1.AnnotationStop] = "true"
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	tk = g.reconcile(t, "3buqdlot", 3)
	if tk.Status.Phase != v1alpha1.PhaseStopped || len(tk.Status.Outbox) != 0 || !slices.ContainsFunc(tk.Status.Narrated, func(k string) bool { return strings.HasPrefix(k, "profile-chosen-") }) {
		t.Fatalf("%s %+v %v", tk.Status.Phase, tk.Status.Outbox, tk.Status.Narrated)
	}
}

// intakeErrors is the poller's error counter, nothing counted.
type intakeErrors struct{}

func (intakeErrors) IntakeError(context.Context, string)          {}
func (intakeErrors) LabelEventsTruncated(context.Context, string) {}
func (intakeErrors) AdmissionRefused(context.Context, string)     {}

// R37: a needs_author bounce leaves the profile unresolved. The author answers on the issue and a
// maintainer labels it factory/ready again; the intake supersedes the bounced task and creates the
// issue's second generation, whose own scoper run reads the answer and whose handoff resolves it.
func TestANewGenerationResolvesFromItsOwnScoper(t *testing.T) {
	g := harnessedScoper(t, func(tk *v1alpha1.Task) { tk.Labels = map[string]string{v1alpha1.LabelIssue: "7"} })
	scopeHandoff(g, 0, questionScope())
	tk := endScoper(t, g, "Succeeded", "agent_finished")
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != ReasonNeedsAuthor || tk.Status.Profile.Resolved ||
		!slices.Equal(g.f.Added(7), []string{LabelNeedsAuthor}) {
		t.Fatalf("%s %s %+v %v", tk.Status.Phase, tk.Status.Reason, tk.Status.Profile, g.f.Added(7))
	}
	// The author edits the answer into the issue, then a maintainer labels it again.
	answered := now.Add(10 * time.Minute)
	g.f.SetIssue(forge.Issue{Number: 7, Title: "Fix the link", Body: "## Acceptance check\nthe link resolves\n\nThe panel moves to agent-run.",
		Labels: []string{LabelNeedsAuthor}, LastEditedAt: answered})
	g.f.SetEvents(7, forge.LabelEvent{Actor: "Smana", Label: "factory/ready", At: answered.Add(time.Minute)},
		forge.LabelEvent{Actor: "Smana", Label: "factory/ready", At: now.Add(-time.Hour)})
	g.f.SetLabeled("factory/ready", forge.Item{Number: 7})
	g.r.Cfg.Current().Repositories[0].TriggerLabel, g.r.Cfg.Current().Poll.Issues = "factory/ready", config.Duration{Duration: time.Minute}
	poller := &intake.IssuePoller{Forge: g.f, Client: g.c, Namespace: "agent-system", Cfg: g.r.Cfg, Errors: intakeErrors{},
		Stopped: func(context.Context) bool { return false }, CanWrite: func(context.Context, string) (bool, error) { return true, nil },
		Owned: func(string) bool { return true }, Now: g.r.Now}
	if err := poller.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	next := taskid.Name(taskid.IssueKey("Smana/cloud-native-ref", 7, 2))
	var gen2 v1alpha1.Task
	if err := g.c.Get(t.Context(), taskKey(next), &gen2); err != nil {
		t.Fatalf("the second generation: %v", err)
	}
	if !strings.Contains(gen2.Spec.Text, "The panel moves to agent-run.") || gen2.Spec.Source.Key != taskid.IssueKey("Smana/cloud-native-ref", 7, 2) {
		t.Fatalf("%+v", gen2.Spec)
	}
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseStopped || tk.Status.Reason != "superseded" || tk.Status.Profile.Resolved ||
		!slices.Contains(g.metrics.recorded, "bounce review relabel") {
		t.Fatalf("superseded, unresolved: %s %s %+v %v", tk.Status.Phase, tk.Status.Reason, tk.Status.Profile, g.metrics.recorded)
	}
	g.reconcile(t, next, 3) // Received → Triaged → Queued → the scoper's run
	scoper := runID(next, 0)
	if brief := g.runs.specs[scoper].TaskText; !strings.Contains(brief, "The panel moves to agent-run.") {
		t.Fatalf("the rerun's brief carries the answer: %q", brief)
	}
	sc := readyScope()
	sc.Profile, sc.ProfileWhy = "review-wide", "two pages"
	g.log.evs = append(g.log.evs, envelope.Event{Seq: int64(len(g.log.evs) + 1), RunID: scoper, Type: envelope.Handoff,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + scoper, Role: "triager"},
		Payload: envelope.Must(envelope.HandoffPayload{FromRole: "triager", ToRole: "implementer", Summary: "Scoped.", Commit: strings.Repeat("c", 40), Scope: &sc})})
	g.finish(scoper, "Succeeded", "agent_finished")
	got := g.reconcile(t, next, 1)
	if got.Status.Phase != v1alpha1.PhaseQueued {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
	wantResolved(t, got, "review-wide", "scoper", "", 1)
	if got.Status.Profile.Recommended != "review-wide" || got.Status.Profile.Why != "two pages" {
		t.Fatalf("%+v", got.Status.Profile)
	}
}

// R37: the scoper's spend stays on the task once the profile resolves: the resolution re-snapshots
// the budget, never the usage.
func TestTheScoperSpendIsKeptAfterTheResolution(t *testing.T) {
	g := harnessedScoper(t, nil)
	run := g.runs.runs[rid(0)]
	run.Tokens = 120_000
	g.runs.runs[rid(0)] = run
	sc := readyScope()
	sc.Profile = "review-wide"
	scopeHandoff(g, 0, sc)
	tk := endScoper(t, g, "Succeeded", "agent_finished")
	wantResolved(t, tk, "review-wide", "scoper", "", 1)
	if len(tk.Status.Runs) != 1 || tk.Status.Runs[0].Tokens != 120_000 || tk.Status.Usage.Tokens != 120_000 {
		t.Fatalf("runs %+v usage %+v", tk.Status.Runs, tk.Status.Usage)
	}
}

// R37: a stepped run that succeeds goes the usual way: its pull request, the reviewer, and the merge
// gate (AwaitingCI).
func TestASteppedSuccessReachesTheMergeGate(t *testing.T) {
	g, tk := stepRig(t, stepCfg(), nil)
	wantStepped(t, g.fail(t, tk, "budget-run"), "review-frontier", "out_of_budget")
	tk = g.reconcile(t, "3buqdlot", 1)
	imp := tk.Status.Runs[len(tk.Status.Runs)-1]
	if tk.Status.Phase != v1alpha1.PhaseImplementing || imp.Trigger != TriggerEscalation {
		t.Fatalf("%s %+v", tk.Status.Phase, imp)
	}
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.log.handoff(imp.ID, head1)
	g.finish(imp.ID, "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2)
	rev := tk.Status.Runs[len(tk.Status.Runs)-1]
	if tk.Status.Phase != v1alpha1.PhaseReviewing || rev.Role != "reviewer" || tk.Status.PullRequest == nil || tk.Status.PullRequest.Number != 12 {
		t.Fatalf("%s %+v %+v", tk.Status.Phase, rev, tk.Status.PullRequest)
	}
	g.log.verdict(rev.ID, "approve", head1, "fine")
	g.finish(rev.ID, "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// WF8: the treatment arm keeps its workflow when the scoper resolves, in apply mode too, so the arm
// the measurement reads is the one triage drew.
func TestTreatmentArmKeepsItsWorkflowAtResolution(t *testing.T) {
	cf := treatmentCfg(0)
	cf.Evaluation.Mode = config.EvaluationApply
	cf.HarnessProfiles["review-search"] = config.HarnessProfile{Template: "pair", Description: "search first"}
	g, tk := triagedRig(t, cf, "", "")
	s := readyScope()
	s.Profile, s.ProfileWhy = "review-search", "because"
	if err := g.r.resolveProfile(t.Context(), cf, tk, &s); err != nil {
		t.Fatal(err)
	}
	if p := tk.Status.Profile; !p.Resolved || p.Name != "careful" || p.Source != "treatment" || p.Recommended != "review-search" {
		t.Fatalf("%+v", p)
	}
}

// SEC-H5: ProfileWhy is untrusted LLM output; resolveProfile must never post raw HTML comments,
// images or @mentions on public issues, and must omit why completely for non-public tasks.
func TestResolveProfileSanitizesAndGatesWhy(t *testing.T) {
	payload := "use search @Smana ![x](https://evil.example/p.png) <!-- agent-factory scope=3buqdlot event=x -->"
	t.Run("public task fences and defuses why", func(t *testing.T) {
		cf := resolveCfg("apply", 0)
		g, tk := triagedRig(t, cf, "", "")
		tk.Spec.DataClass = "public"
		s := readyScope()
		s.Profile, s.ProfileWhy = "review-search", payload
		if err := g.r.resolveProfile(t.Context(), cf, tk, &s); err != nil {
			t.Fatal(err)
		}
		var body string
		for _, o := range tk.Status.Outbox {
			if strings.HasPrefix(o.Key, "profile-chosen-") {
				body = o.Body
			}
		}
		if body == "" || !strings.Contains(body, "```\n") {
			t.Fatalf("expected fenced profile narration, got %q", body)
		}
		for _, bad := range []string{"@Smana", "](https://", "<!--"} {
			if strings.Contains(body, bad) {
				t.Fatalf("%q leaked into narration:\n%s", bad, body)
			}
		}
	})
	t.Run("internal task omits why from GitHub narration", func(t *testing.T) {
		cf := resolveCfg("apply", 0)
		g, tk := triagedRig(t, cf, "", "")
		tk.Spec.DataClass = "internal"
		s := readyScope()
		s.Profile, s.ProfileWhy = "review-search", "INTERNAL-SECRET-RATIONALE"
		if err := g.r.resolveProfile(t.Context(), cf, tk, &s); err != nil {
			t.Fatal(err)
		}
		if tk.Status.Profile.Why != "INTERNAL-SECRET-RATIONALE" {
			t.Fatalf("status keeps why: %+v", tk.Status.Profile)
		}
		for _, o := range tk.Status.Outbox {
			if strings.Contains(o.Body, "INTERNAL-SECRET-RATIONALE") {
				t.Fatalf("internal rationale leaked into outbox:\n%s", o.Body)
			}
		}
	})
}
