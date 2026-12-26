// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// CS4, one in five: four merges alone, then a question; four more while it waits, then nothing.
func TestAuditReason(t *testing.T) {
	for name, c := range map[string]struct {
		st   auditState
		want string
	}{
		"the fourth merges alone":                {auditState{Alone: 3}, ""},
		"the fifth is asked":                     {auditState{Alone: 4}, reasonAuditSample},
		"it goes on while one waits":             {auditState{Alone: 4, Open: true}, ""},
		"up to the next one due":                 {auditState{Alone: 7, Open: true}, ""},
		"then every decision waits":              {auditState{Alone: 8, Open: true}, reasonAuditPending},
		"a new head of an audit is still asked":  {auditState{Alone: 0, Asked: true}, reasonAuditSample},
		"an audit closed as stale answers none":  {auditState{Alone: 8}, reasonAuditSample},
		"a policy that merged many before CS4":   {auditState{Alone: 30}, reasonAuditSample},
		"and waits at once while it is answered": {auditState{Alone: 30, Open: true}, reasonAuditPending},
	} {
		if got := auditReason(c.st, 5); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for every := 2; every <= 10; every++ { // an absent maintainer: never more than 2*(every-1) alone
		st := auditState{}
		for range 100 {
			switch auditReason(st, every) {
			case "":
				st.Alone++
			case reasonAuditSample:
				st.Open = true
			}
		}
		if st.Alone != 2*(every-1) {
			t.Errorf("one in %d: %d merges alone after the last answer, want %d", every, st.Alone, 2*(every-1))
		}
	}
}

// auditRig is mergeRig with a live prose policy, docs, and its reviewer's approve of the head.
func auditRig(t *testing.T) *rig {
	t.Helper()
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	cfg := g.r.Cfg.Current()
	cfg.Repositories[0].Classes = map[string]config.Class{"docs": {Live: true, AllowedFiles: []string{`^.+\.md$`}}}
	auditTask(t, g)
	return g
}

// auditTask is the rig's task under docs, a prose diff and its reviewer's approve of the head.
func auditTask(t *testing.T, g *rig) {
	t.Helper()
	g.r.Cfg.Current().Templates = map[string]config.Template{"solo": {Roles: []string{"implementer", "reviewer"}}}
	predict(t, g, "docs")
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	at := metav1.NewTime(now.Add(-20 * time.Minute))
	tk.Status.Verdict = "approve"
	tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "reviewer", Trigger: "initial", Phase: "Succeeded",
		Started: &at, Finished: &at, Verdict: "approve", HeadSHA: "abc"})
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	g.f.SetLabelEvents(true) // AddLabels records the merger's event, as GitHub does
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetFiles(map[string]string{testFile: "Old prose.\n"}, map[string]string{testFile: "New prose.\n"})
	g.f.SetPullFiles(12, askedChange)
	g.f.SetClosedBy(12, "Smana")
}

// askedChange is the change every audit of these tests is asked about, otherChange another one.
var (
	askedChange = forge.FilePatch{Path: testFile, Status: "modified", Patch: "@@ -1 +1 @@\n-Old prose.\n+New prose."}
	otherChange = forge.FilePatch{Path: testFile, Status: "modified", Patch: "@@ -1 +1 @@\n-Old prose.\n+Better prose."}
)

// recordAt is the comment that asks about docs' change at head.
func recordAt(head string, change forge.FilePatch, ago time.Duration) forge.Comment {
	return forge.Comment{Author: factoryApp, At: now.Add(-ago), Body: "Asked.\n\n" + decision.Marker(head, "docs", "human", reasonAuditSample,
		decision.Rows{Reviewer: "m", Change: forge.Fingerprint([]forge.FilePatch{change})})}
}

// mergedAlone gives docs n merges of its own, one an hour, the newest an hour ago, on GitHub only:
// what a rebuilt factory reads.
func mergedAlone(g *rig, n int) {
	for i := range n {
		g.f.SetPR(forge.PR{Number: 100 + i, State: "MERGED", MergedBy: merger, MergedAt: now.Add(-time.Duration(n-i) * time.Hour),
			Labels: []string{AutoMergedLabel("docs")}})
	}
}

// asked is pull request n, audited at head "asked" the given time ago, now in state with labels, by a
// maintainer. At head "other" its change is another; at any other head it is the one asked about.
func asked(g *rig, n int, state, head string, ago time.Duration, labels ...string) {
	g.f.SetPR(forge.PR{Number: n, State: state, HeadSHA: head, MergedBy: "Smana", Labels: append([]string{AuditLabel("docs")}, labels...)})
	evs := []forge.LabelEvent{{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-ago)}}
	for _, l := range labels {
		evs = append(evs, forge.LabelEvent{Actor: merger, Label: l, At: now.Add(-ago)})
	}
	g.f.SetEvents(n, evs...)
	g.f.SetComments(n, recordAt("asked", askedChange, ago))
	g.f.SetPullFiles(n, askedChange)
	if head == "other" {
		g.f.SetPullFiles(n, otherChange)
	}
	g.f.SetClosedBy(n, "Smana")
}

// setPR changes pull request n and leaves its events alone, which SetPR adds to.
func setPR(g *rig, n int, change func(*forge.PR)) {
	pr, _ := g.f.PullRequest(context.Background(), n)
	evs := slices.Clone(events(g, n))
	change(&pr)
	g.f.SetPR(pr)
	g.f.SetEvents(n, evs...)
}

// events are the audit's and the wrong call's events on n.
func events(g *rig, n int) []forge.LabelEvent {
	a, _ := g.f.LabelHistory(context.Background(), n, AuditLabel("docs"))
	w, _ := g.f.LabelHistory(context.Background(), n, WrongLabel)
	return append(a, w...)
}

// CS4: the count survives a lost cluster (labels only), and an unanswered audit stops the policy.
func TestALiveProsePolicyIsAudited(t *testing.T) {
	const h = time.Hour
	for name, c := range map[string]struct {
		set    func(*rig)
		reason string // "" merges alone
	}{
		"three merges since the start":        {func(g *rig) { mergedAlone(g, 3) }, ""},
		"the fifth decision":                  {func(g *rig) { mergedAlone(g, 4) }, reasonAuditSample},
		"an agreed audit restarts the count":  {func(g *rig) { mergedAlone(g, 6); asked(g, 50, "MERGED", "asked", 3*h+h/2) }, ""},
		"an audit waits, the next is not due": {func(g *rig) { mergedAlone(g, 7); asked(g, 50, "OPEN", "asked", 3*h) }, ""},
		"an audit waits, the next is due":     {func(g *rig) { mergedAlone(g, 8); asked(g, 50, "OPEN", "asked", 4*h) }, reasonAuditPending},
		"an audit the factory closed is no answer": {func(g *rig) {
			mergedAlone(g, 5)
			asked(g, 50, "CLOSED", "asked", h/2)
			g.f.SetClosedBy(50, factoryApp)
		}, reasonAuditSample},
		"an audit label nobody trusted put is none": {func(g *rig) {
			mergedAlone(g, 8)
			asked(g, 50, "OPEN", "asked", h)
			g.f.SetEvents(50, forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now})
		}, reasonAuditSample},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			c.set(g)
			tk := g.reconcile(t, "3buqdlot", 1)
			if c.reason == "" {
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Added(12)) != 0 {
					t.Fatalf("%s %s %v, want a merge", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
				}
				return
			}
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != c.reason || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s armed=%v, want %s", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), c.reason)
			}
			if got := slices.Contains(g.f.Added(12), AuditLabel("docs")); got != (c.reason == reasonAuditSample) {
				t.Fatalf("labelled an audit: %v (%s)", got, c.reason)
			}
		})
	}
}

// The question names the policy and the rate, and carries the decision's record, which the evidence
// and the settling both read.
func TestAnAuditAsksOnThePullRequest(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().MergeGuardrails.AuditEvery = 3
	mergedAlone(g, 2)
	g.reconcile(t, "3buqdlot", 2)
	c := strings.Join(g.f.Comments(12), "\n")
	for _, want := range []string{"Policy `docs` would have merged this. Maku asks you about one in three: merge it unchanged if you agree.",
		"at most 2 more", "head=abc class=docs decision=human:audit_sample ", " signal=none ",
		" change=" + forge.Fingerprint([]forge.FilePatch{askedChange}) + " "} {
		if !strings.Contains(c, want) {
			t.Errorf("no %q in:\n%s", want, c)
		}
	}
}

// refusing is a merger GitHub refuses labels to.
type refusing struct{ *forgetest.Fake }

func (refusing) AddLabels(context.Context, int, ...string) error { return errors.New("github down") }

// A question GitHub did not record is not asked, and nothing merges in its place.
func TestAnUnwrittenAuditMergesNothing(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 4)
	g.r.Merger = refusing{g.f}
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyFor("3buqdlot")}); err == nil || len(g.f.Armed()) != 0 {
		t.Fatalf("err=%v armed=%v, want an error and no merge", err, g.f.Armed())
	}
}

// Owner decision 8 of 2026-11-26: a close, or any change before the merge, is a wrong call. It is
// read from GitHub by the policy's next decision, so a lost Task loses nothing, and it pauses the
// policy even where maxFollowUps is 0.
func TestAnAnsweredAuditIsSettled(t *testing.T) {
	for name, c := range map[string]struct {
		state, head string
		takenBack   bool
		wrong       bool
	}{
		"merged unchanged": {state: "MERGED", head: "asked"},
		"merged changed":   {state: "MERGED", head: "other", wrong: true},
		"closed":           {state: "CLOSED", head: "asked", wrong: true},
		"closed, and a maintainer took the call back": {state: "CLOSED", head: "asked", takenBack: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			asked(g, 50, c.state, c.head, time.Hour)
			if c.takenBack {
				g.f.SetEvents(50, forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-time.Hour)},
					forge.LabelEvent{Actor: merger, Label: WrongLabel, At: now.Add(-50 * time.Minute)},
					forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-40 * time.Minute), Removed: true})
			}
			tk := g.reconcile(t, "3buqdlot", 1)
			if got := slices.Contains(g.f.Added(50), WrongLabel); got != c.wrong {
				t.Fatalf("labelled wrong: %v, want %v", got, c.wrong)
			}
			if c.wrong && tk.Status.Reason != "class_paused" || !c.wrong && tk.Status.Phase != v1alpha1.PhaseAutoMerging {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// The task that asked settles its own audit when it ends, without waiting for the next decision.
func TestAnAuditsOwnTaskSettlesIt(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 4)
	g.reconcile(t, "3buqdlot", 2)
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.State = "CLOSED"
	g.f.SetPR(pr)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseClosed || !slices.Contains(g.f.Added(12), WrongLabel) {
		t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(12))
	}
}

// The question offers an approval: the merger then merges the audited commit, and is not asked again.
func TestAnApprovedAuditMerges(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	mergedAlone(g, 4)
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != reasonAuditSample {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "approve this pull request") {
		t.Fatalf("no offer in:\n%s", c)
	}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = append(pr.Reviews, forge.Review{ID: 7, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)})
	g.f.SetPR(pr)
	g.approvalSettles()
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// CS2's belt: whatever the policy's patterns, a live unchecked policy merges prose files only.
func TestAnUncheckedPolicyMergesProseOnly(t *testing.T) {
	g := auditRig(t)
	g.r.Cfg.Current().Repositories[0].Classes["docs"] = config.Class{Live: true, AllowedFiles: []string{`^docs/.+$`, `^.+\.(md|go)$`}}
	g.f.SetFiles(map[string]string{"main.go": "a\n"}, map[string]string{"main.go": "b\n"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonUnchecked || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

const factoryApp = "ogenki-agent-factory[bot]"

// An asked pull request is a maintainer's until they answer, whatever happened to its label, how many
// audits came after it, and whichever policy its next commit falls under.
func TestAnAskedPullRequestNeverMergesAlone(t *testing.T) {
	ask := func(g *rig) {
		pr, _ := g.f.PullRequest(context.Background(), 12)
		pr.Labels = []string{AuditLabel("docs")}
		g.f.SetPR(pr)
		g.f.SetEvents(12, forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-time.Hour)})
	}
	unlabel := func(g *rig, who string) {
		pr, _ := g.f.PullRequest(context.Background(), 12)
		pr.Labels = nil
		g.f.SetPR(pr)
		g.f.SetEvents(12, forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-time.Hour)},
			forge.LabelEvent{Actor: who, Label: AuditLabel("docs"), At: now.Add(-time.Minute), Removed: true})
	}
	for name, c := range map[string]struct {
		set   func(*rig)
		label bool // the question's label is put back
	}{
		"its label on":                                 {ask, false},
		"its label removed by a stranger":              {func(g *rig) { unlabel(g, "mallory") }, true},
		"its label removed by a maintainer: no answer": {func(g *rig) { unlabel(g, "Smana") }, true},
		"its label written, its event not shown yet":   {func(g *rig) { ask(g); g.f.SetEvents(12) }, false},
		"many audits since": {func(g *rig) {
			ask(g)
			for i := range auditReads + 5 {
				asked(g, 200+i, "MERGED", "asked", time.Minute)
			}
		}, false},
		"now under a policy a shape checks": {func(g *rig) {
			ask(g)
			g.f.SetFiles(map[string]string{testFile: "[x](old.md)"}, map[string]string{testFile: "[x](new.md)"})
			g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Live: true}}
		}, false},
		"asked by the merger before mergerLogin changed": {func(g *rig) {
			ask(g)
			g.f.SetEvents(12, forge.LabelEvent{Actor: "old-merger[bot]", Label: AuditLabel("docs"), At: now.Add(-time.Hour)})
		}, false},
		"its label history cut": {func(g *rig) { ask(g); g.f.SetEvents(12); g.f.SetEventsTruncated(12) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			c.set(g)
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != reasonAuditSample || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
			if got := slices.Contains(g.f.Added(12), AuditLabel("docs")); got != c.label {
				t.Fatalf("label put back: %v", got)
			}
			if tk = g.reconcile(t, "3buqdlot", 3); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || len(g.f.Armed()) != 0 {
				t.Fatalf("later: %s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
		})
	}
}

// failingAudit breaks the reads the audit makes of one pull request.
type failingAudit struct {
	TaskForge
	by, events, history, pull, record, state int // the pull request each read fails on
}

var errDown = errors.New("github down")

func (f *failingAudit) LabelEventsBy(ctx context.Context, n int, actor string, since time.Time) ([]forge.LabelEvent, error) {
	if n == f.by {
		return nil, errDown
	}
	return f.TaskForge.LabelEventsBy(ctx, n, actor, since)
}

func (f *failingAudit) LabelEvents(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	if n == f.events {
		return nil, errDown
	}
	return f.TaskForge.LabelEvents(ctx, n, label)
}

func (f *failingAudit) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	if n == f.history {
		return nil, errDown
	}
	return f.TaskForge.LabelHistory(ctx, n, label)
}

func (f *failingAudit) PullRequest(ctx context.Context, n int) (forge.PR, error) {
	if n == f.pull {
		return forge.PR{}, errDown
	}
	return f.TaskForge.PullRequest(ctx, n)
}

func (f *failingAudit) Record(ctx context.Context, n int) (evidence.PR, error) {
	if n == f.record {
		return evidence.PR{}, errDown
	}
	return f.TaskForge.Record(ctx, n)
}

func (f *failingAudit) IssueState(ctx context.Context, n int) (forge.IssueStatus, error) {
	if n == f.state {
		return forge.IssueStatus{}, errDown
	}
	return f.TaskForge.IssueState(ctx, n)
}

// A count that cannot be read merges nothing and hands nothing off: the task stays at the gate, and
// the pass that reads it decides.
func TestAnUnreadableCountIsRetried(t *testing.T) {
	fail := func(f failingAudit) func(*rig) {
		return func(g *rig) { f.TaskForge = g.f; g.r.Forge = &f }
	}
	for name, breaks := range map[string]func(*rig){
		"the audits":           func(g *rig) { g.f.FailLabelReadsFor(AuditLabel("docs"), errDown) },
		"the merges":           func(g *rig) { g.f.FailLabelReadsFor(AutoMergedLabel("docs"), errDown) },
		"whether it was asked": fail(failingAudit{by: 12}),
		"who put an audit":     fail(failingAudit{events: 50}),
		"an answer's wrong":    fail(failingAudit{history: 50}),
		"an answer":            fail(failingAudit{pull: 50}),
		"what it was asked at": fail(failingAudit{record: 50}),
		"who closed it": func(g *rig) {
			setPR(g, 50, func(pr *forge.PR) { pr.State = "CLOSED" })
			g.r.Forge = &failingAudit{TaskForge: g.f, state: 50}
		},
		"what was merged": func(g *rig) {
			setPR(g, 50, func(pr *forge.PR) { pr.HeadSHA = "rebased" })
			g.f.FailPullFiles(50, errDown)
		},
		"a maintainer's access": func(g *rig) {
			g.f.SetEvents(50, forge.LabelEvent{Actor: "Smana", Label: AuditLabel("docs"), At: now.Add(-time.Hour)})
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { return false, errDown }
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			mergedAlone(g, 3)
			asked(g, 50, "MERGED", "asked", time.Hour)
			cfg := g.r.Cfg.Current()
			if _, err := g.r.githubLedger(t.Context(), &cfg.Repositories[0]); err != nil { // the breaker's own read is cached
				t.Fatal(err)
			}
			breaks(g)
			for range 3 {
				if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyFor("3buqdlot")}); err == nil {
					t.Fatal("no error")
				}
			}
			var tk v1alpha1.Task
			if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
				t.Fatal(err)
			}
			if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || len(g.f.Armed()) != 0 || len(g.f.Added(12)) != 0 {
				t.Fatalf("%s %s armed=%v %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), g.f.Added(12))
			}
			g.f.FailLabelReadsFor(AuditLabel("docs"), nil)
			g.f.FailLabelReadsFor(AutoMergedLabel("docs"), nil)
			g.f.FailPullFiles(50, nil)
			g.f.SetClosedBy(50, factoryApp) // where it was closed: no answer, and no wrong call
			g.r.Forge = g.f
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { return true, nil }
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
				t.Fatalf("read again: %s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// What GitHub will never show whole is no error, which would stop the policy for good, and no
// answer: the next question comes sooner.
func TestAnAnswerThatCannotBeProvenIsNone(t *testing.T) {
	for name, set := range map[string]func(*rig){
		"its label history cut": func(g *rig) { g.f.SetEvents(50); g.f.SetEventsTruncated(50) },
		"its record missing":    func(g *rig) { g.f.SetComments(50) },
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			mergedAlone(g, 4)
			asked(g, 50, "MERGED", "asked", time.Minute)
			set(g)
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonAuditSample || slices.Contains(g.f.Added(50), WrongLabel) {
				t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Added(50))
			}
		})
	}
}

// Labels are anybody's text: a stranger's neither hides a wrong call nor makes one.
func TestAStrangersLabelsDoNotAnswer(t *testing.T) {
	const minute = time.Minute
	audit := forge.LabelEvent{Actor: merger, Label: AuditLabel("docs"), At: now.Add(-time.Hour)}
	wrong := func(who string, ago time.Duration, removed bool) forge.LabelEvent {
		return forge.LabelEvent{Actor: who, Label: WrongLabel, At: now.Add(-ago), Removed: removed}
	}
	for name, c := range map[string]struct {
		events []forge.LabelEvent
		wrong  bool
	}{
		"factory/wrong put and removed by a stranger":           {[]forge.LabelEvent{audit, wrong("mallory", 5*minute, false), wrong("mallory", 4*minute, true)}, true},
		"factory/wrong by a maintainer while it was still open": {[]forge.LabelEvent{audit, wrong("Smana", 30*minute, false), wrong(factoryApp, 29*minute, true)}, true},
		"factory/audit by a stranger":                           {[]forge.LabelEvent{{Actor: "mallory", Label: AuditLabel("docs"), At: now.Add(-time.Hour)}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			asked(g, 50, "CLOSED", "asked", time.Hour)
			pr, _ := g.f.PullRequest(t.Context(), 50)
			pr.ClosedAt = now.Add(-10 * minute)
			g.f.SetPR(pr)
			g.f.SetEvents(50, c.events...)
			tk := g.reconcile(t, "3buqdlot", 1)
			if got := slices.Contains(g.f.Added(50), WrongLabel); got != c.wrong || (tk.Status.Reason == "class_paused") != c.wrong {
				t.Fatalf("labelled wrong %v, %s %s, want %v", got, tk.Status.Phase, tk.Status.Reason, c.wrong)
			}
		})
	}
}

// A closed audit merged nothing and still pauses its policy, when both labels are to be trusted.
func TestAClosedAuditPausesItsPolicy(t *testing.T) {
	for name, c := range map[string]struct {
		by     string
		class  string
		paused bool
	}{
		"asked by the merger":             {merger, "docs", true},
		"labelled an audit by a stranger": {"mallory", "docs", false},
		"another policy's":                {merger, "docs-links", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := auditRig(t)
			g.f.SetPR(forge.PR{Number: 50, State: "CLOSED", Labels: []string{AuditLabel(c.class), WrongLabel}})
			g.f.SetEvents(50, forge.LabelEvent{Actor: c.by, Label: AuditLabel(c.class), At: now.Add(-2 * time.Hour)},
				forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-time.Hour)})
			cfg := g.r.Cfg.Current()
			if got, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs"); err != nil || got != c.paused {
				t.Fatal(got, err)
			}
		})
	}
}

// A cut-over repository's policies are its file's: they are audited, and its wrong calls counted, though
// the central config names no such class.
func TestARepositorysOwnPolicyIsAudited(t *testing.T) {
	prose := config.Class{Live: true, AllowedFiles: []string{`^.+\.md$`}}
	for name, c := range map[string]struct {
		set    func(*rig)
		reason string
	}{
		"the fifth":    {func(g *rig) { mergedAlone(g, 4) }, reasonAuditSample},
		"a wrong call": {func(g *rig) { asked(g, 50, "CLOSED", "asked", time.Hour) }, "class_paused"},
	} {
		t.Run(name, func(t *testing.T) {
			g := cutOverRig(t, snapshotOf(map[string]mergepolicy.Resolved{"docs": {Class: prose}}), nil)
			auditTask(t, g)
			c.set(g)
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != c.reason || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
		})
	}
}

// An adopted pull request runs no plan and no tests stage: a policy that requires them of one has nothing
// to check the meaning, and merges nothing alone.
func TestAnAdoptedPolicyIsNotCheckedByStagesItNeverRuns(t *testing.T) {
	for name, req := range map[string][]string{"no requires": nil, "requires a plan and tests": {"plan", "tests"}} {
		for _, served := range []bool{true, false} { // the gate has its own look, whatever was served
			t.Run(fmt.Sprintf("%s, served %v", name, served), func(t *testing.T) {
				g := kbRig(t)
				cl := kbClass()
				cl.Shadow, cl.Live, cl.Requires = false, true, req
				cl.AllowedFiles, cl.CompanionFiles = []string{`^entries/[^/]+\.yaml$`}, nil
				if served {
					var held *config.BindingRefusal
					if cl, held = config.Serve("deps-patch", cl); held == nil || cl.Live {
						t.Fatalf("served live: %+v", held)
					}
				}
				g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"deps-patch": cl}
				g.f.SetFiles(map[string]string{"entries/a.yaml": ""}, map[string]string{"entries/a.yaml": strings.Repeat("a: b\n", 3)})
				g.f.SetFileStats(forge.FileStat{Path: "entries/a.yaml", Status: "added", Additions: 3})
				tk := g.reconcile(t, adoptTask, 1)
				want := reasonUnchecked
				if served {
					want = "shadow_would_arm"
				}
				if tk.Status.Reason != want || len(g.f.Armed()) != 0 {
					t.Fatalf("%s %s armed=%v, want %s", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), want)
				}
			})
		}
	}
}

// A stranger's factory/auto-merged label costs one history read, not one at each reading of the count.
func TestAStrangersMergeLabelIsReadOnce(t *testing.T) {
	g := auditRig(t)
	label := AutoMergedLabel("docs")
	g.f.SetPR(forge.PR{Number: 100, State: "MERGED", MergedAt: now.Add(-time.Hour), Labels: []string{label}})
	g.f.SetEvents(100, forge.LabelEvent{Actor: "mallory", Label: label, At: now.Add(-time.Hour)})
	g.f.SetUpdatedAt(100, now.Add(-time.Hour))
	reads := 0
	g.r.Forge = mergeHistories{g.r.Forge, &reads}
	rc := &g.r.Cfg.Current().Repositories[0]
	p := forge.LabelledPull{Number: 100, UpdatedAt: now.Add(-time.Hour)}
	for range 2 {
		if ok, err := g.r.mergedAloneBy(t.Context(), rc, "docs", p); err != nil || ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	if reads != 1 {
		t.Fatalf("%d history reads", reads)
	}
}

type mergeHistories struct {
	TaskForge
	n *int
}

func (f mergeHistories) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	*f.n++
	return f.TaskForge.LabelHistory(ctx, n, label)
}
