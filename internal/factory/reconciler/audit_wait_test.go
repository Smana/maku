// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// waiting is auditRig's task handed off at the gate: asked about with four merges behind it, or behind
// another audit, #50, with eight.
func waiting(t *testing.T, reason string) *rig {
	t.Helper()
	g := auditRig(t)
	g.f.Now = func() time.Time { return now }
	if reason == reasonAuditPending {
		mergedAlone(g, 8)
		asked(g, 50, "OPEN", "asked", 4*time.Hour)
	} else {
		mergedAlone(g, 4)
	}
	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Reason != reason {
		t.Fatalf("setup: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
	return g
}

// setTask changes the task's object, status included.
func setTask(t *testing.T, g *rig, change func(*v1alpha1.Task)) {
	t.Helper()
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	change(&tk)
	st := *tk.Status.DeepCopy()
	if err := g.c.Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = st
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
}

// CS4: an audit is ended by its answer only. Closed for want of a review it would read as no answer,
// whatever its task waits for since, a draft included.
func TestAnAuditIsNeverClosedAsStale(t *testing.T) {
	for name, c := range map[string]struct {
		asked, draft bool
		reason       string
		closed       bool
	}{
		"asked":                              {asked: true, reason: reasonAuditSample},
		"asked, then refused something else": {asked: true, reason: "no_approving_verdict"},
		"asked, then made a draft":           {asked: true, reason: "no_approving_verdict", draft: true},
		"waits behind another audit":         {reason: reasonAuditPending},
		"waits, a draft":                     {reason: reasonAuditPending, draft: true},
		"never asked":                        {reason: "no_approving_verdict", closed: true},
		"never asked, a draft":               {reason: "no_approving_verdict", draft: true, closed: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := waiting(t, reasonAuditSample)
			setPR(g, 12, func(pr *forge.PR) {
				pr.Draft = c.draft
				if !c.asked {
					pr.Labels = nil
				}
			})
			if !c.asked {
				g.f.SetEvents(12)
			}
			setTask(t, g, func(tk *v1alpha1.Task) { tk.Status.Reason = c.reason })
			at := now
			g.r.Now = func() time.Time { return at }
			g.f.Now = g.r.Now
			for range 20 {
				at = at.Add(24 * time.Hour)
				g.reconcile(t, "3buqdlot", 1)
			}
			if closed := g.f.Closed(12); closed != c.closed {
				t.Fatalf("closed %v", closed)
			}
			if c.draft {
				return
			}
			said := strings.Join(g.f.Comments(7), "\n")
			want := "closes itself after 14 days"
			if c.asked {
				want = "Maku still waits for your answer on #12"
			} else if c.reason == reasonAuditPending {
				want = "waits for your answer on an open pull request labelled `factory/audit:docs`"
			}
			if strings.Count(said, want) != 1 || !c.closed && strings.Contains(said, "closes itself") {
				t.Fatalf("reminders:\n%s", said)
			}
		})
	}
}

// AM5: with approveToMerge, a decision that waited behind an audit returns to the gate once the audit is
// answered, and only then, on the head that waited, while no maintainer took the pull request up.
func TestAnAnsweredAuditReturnsWhatWaited(t *testing.T) {
	answer := func(g *rig) { asked(g, 50, "MERGED", "asked", 4*time.Hour) }
	for name, c := range map[string]struct {
		set     func(*rig)
		off     bool
		returns bool
	}{
		"answered":                     {set: answer, returns: true},
		"not answered":                 {set: func(*rig) {}},
		"answered, no approveToMerge":  {set: answer, off: true},
		"answered, and the head moved": {set: func(g *rig) { answer(g); setPR(g, 12, func(pr *forge.PR) { pr.HeadSHA = "def" }) }},
		"answered, and a maintainer reviewed": {set: func(g *rig) {
			answer(g)
			setPR(g, 12, func(pr *forge.PR) {
				pr.Reviews = append(pr.Reviews, forge.Review{ID: 9, Author: "Smana", State: "COMMENTED", Commit: "abc", At: now.Add(time.Minute)})
			})
		}},
		"closed by nobody who may answer": {set: func(g *rig) {
			asked(g, 50, "CLOSED", "asked", 4*time.Hour)
			g.f.SetClosedBy(50, factoryApp)
		}, returns: true}, // the gate asks about this one instead
	} {
		t.Run(name, func(t *testing.T) {
			g := waiting(t, reasonAuditPending)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = !c.off
			g.r.Now = func() time.Time { return now.Add(2 * time.Minute) }
			c.set(g)
			tk := g.reconcile(t, "3buqdlot", 1)
			if got := tk.Status.Reason == "reentered_audit_answered" && tk.Status.Phase == v1alpha1.PhaseAwaitingCI; got != c.returns || !got && tk.Status.Reason != reasonAuditPending {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// A return behind an answered audit is no flap: many wait for one answer, and those held again wait for the
// next, however many it takes.
func TestAReturnBehindAnAuditIsNotCounted(t *testing.T) {
	g := waiting(t, reasonAuditPending)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	setTask(t, g, func(tk *v1alpha1.Task) { tk.Status.GateReentries = maxGateReentries })
	asked(g, 50, "MERGED", "asked", 4*time.Hour)
	g.r.Now = func() time.Time { return now.Add(2 * time.Minute) }
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "reentered_audit_answered" || tk.Status.GateReentries != maxGateReentries {
		t.Fatalf("%s %s, %d returns", tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries)
	}
}

// Twenty wait at one audit in five: every one is merged or asked about once a maintainer answers in turn.
func TestAllThatWaitsIsDecided(t *testing.T) {
	g := auditRig(t)
	cfg := g.r.Cfg.Current()
	cfg.MergeGuardrails.AuditEvery = 5
	rc := &cfg.Repositories[0]
	rc.Merge.ApproveToMerge = true
	clock := now
	g.r.Now = func() time.Time { return clock }
	var open []int
	left := map[int]*v1alpha1.Task{}
	gate := func(n int) {
		clock = clock.Add(time.Second)
		pr, _ := g.f.PullRequest(t.Context(), n)
		d, err := g.r.audited(t.Context(), cfg, rc, ArmInputs{PR: pr, Stats: []forge.FileStat{{Path: "a.md"}}}, gatePolicy{}, ArmDecision{Verdict: "arm", Matched: "docs"})
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case d.Verdict == "arm":
			g.f.SetPR(forge.PR{Number: n, State: "MERGED", MergedBy: merger, MergedAt: clock, Labels: []string{AutoMergedLabel("docs")}})
			delete(left, n)
		case d.Reason == reasonAuditSample:
			c := recordAt("h", askedChange, 0)
			c.At = clock
			g.f.SetComments(n, c)
			open = append(open, n)
			delete(left, n)
		default:
			tk := left[n]
			if tk == nil {
				tk = awaiting()
				tk.Spec.PredictedClass = "docs"
				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: n, HeadSHA: "h"}
				left[n] = tk
			}
			at := metav1.NewTime(clock)
			tk.Status.Phase, tk.Status.Reason, tk.Status.PhaseSince = v1alpha1.PhaseAwaitingHuman, reasonAuditPending, &at
		}
	}
	for n := 1000; n < 1029; n++ {
		g.f.SetPR(forge.PR{Number: n, State: "OPEN", HeadSHA: "h"})
		g.f.SetPullFiles(n, askedChange)
		gate(n)
	}
	if len(left) != 20 || len(open) != 1 {
		t.Fatalf("setup: %d wait, %d asked", len(left), len(open))
	}
	for answers := 0; len(left) > 0; answers++ {
		if len(open) == 0 || answers == 20 {
			t.Fatalf("%d wait for ever after %d answers", len(left), answers)
		}
		clock = clock.Add(time.Hour)
		setPR(g, open[0], func(pr *forge.PR) { pr.State, pr.MergedBy, pr.MergedAt = "MERGED", "Smana", clock })
		open = open[1:]
		var back []int
		for _, n := range slices.Sorted(maps.Keys(left)) {
			pr, _ := g.f.PullRequest(t.Context(), n)
			ok, err := g.r.reenter(t.Context(), cfg, left[n], pr)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				back = append(back, n)
			}
		}
		for _, n := range back {
			gate(n)
		}
	}
}

// Renovate's own waits return as Maku's do, on the head Renovate has pushed meanwhile too: the gate
// decides it again whole.
func TestAnAdoptedWaitReturnsOnceTheAuditIsAnswered(t *testing.T) {
	for name, c := range map[string]struct {
		answered, moved, off, back bool
	}{
		"answered":                    {answered: true, back: true},
		"answered, rebased":           {answered: true, moved: true, back: true},
		"not answered":                {},
		"not answered, rebased":       {moved: true},
		"answered, no approveToMerge": {answered: true, off: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := adoptRig(t)
			liveClass(g)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = !c.off
			tk := g.reconcile(t, adoptTask, 0)
			since := metav1.NewTime(now.Add(-time.Hour))
			tk.Status.Phase, tk.Status.Reason, tk.Status.PhaseSince, tk.Status.GateReentries = v1alpha1.PhaseAwaitingHuman, reasonAuditPending, &since, maxGateReentries
			if err := g.c.Status().Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			rc := &g.r.Cfg.Current().Repositories[0]
			g.r.keepAuditState(rc, "deps-patch", auditState{Alone: 8, Open: !c.answered})
			if c.moved {
				g.cleanHead(newHead)
			}
			tk = g.reconcile(t, adoptTask, 1)
			if back := tk.Status.Reason == "reentered_audit_answered"; back != c.back || tk.Status.GateReentries != maxGateReentries || !back && tk.Status.Reason != reasonAuditPending {
				t.Fatalf("%s %s %d", tk.Status.Phase, tk.Status.Reason, tk.Status.GateReentries)
			}
		})
	}
}

// The question what waits is told about has its number when the last minute's reading has it.
func TestAWaitIsRemindedOfTheOpenQuestion(t *testing.T) {
	g := waiting(t, reasonAuditPending)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	at := now.Add(49 * time.Hour)
	g.r.Now = func() time.Time { return at }
	g.reconcile(t, "3buqdlot", 2)
	if said := strings.Join(g.f.Comments(7), "\n"); !strings.Contains(said, "waits for your answer on #50") || !strings.Contains(said, "decides #12 again") {
		t.Fatalf("%s", said)
	}
}

// An approval merges the head the gate decided and no other: once the question moved to a new head, no
// words ask for one there.
func TestAMovedAuditAsksForNoApproval(t *testing.T) {
	const byHand = "an approval does not merge this commit"
	for head, moved := range map[string]bool{"abc": false, "up1": true} {
		t.Run(head, func(t *testing.T) {
			g := waiting(t, reasonAuditSample)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			setPR(g, 12, func(pr *forge.PR) { pr.HeadSHA = head })
			tk := g.reconcile(t, "3buqdlot", 3)
			if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.MergeByApproval == moved {
				t.Fatalf("the facts say an approval merges: %v", f.MergeByApproval)
			}
			if status := tk.Status.StatusComment.Body; strings.Contains(status, "approves") == moved {
				t.Fatalf("status: %s", status)
			}
			for _, reviews := range [][]forge.Review{nil, {{ID: 9, Author: "Smana", State: "APPROVED", Commit: "other", At: now.Add(time.Minute)}}} {
				at := now.Add(60 * time.Hour)
				if reviews != nil {
					at = at.Add(100 * time.Hour)
				}
				g.r.Now = func() time.Time { return at }
				setPR(g, 12, func(pr *forge.PR) { pr.Reviews = reviews })
				n := len(g.f.Comments(7))
				g.reconcile(t, "3buqdlot", 2)
				if said := strings.Join(g.f.Comments(7)[n:], "\n"); said == "" || strings.Contains(said, byHand) != moved {
					t.Fatalf("approved %v: %q", reviews != nil, said)
				}
			}
		})
	}
}

// Many wait behind one audit, each looked at twice a minute: together they read GitHub once a minute.
func TestWhatWaitsBehindAnAuditReadsOnceAMinute(t *testing.T) {
	g := waiting(t, reasonAuditPending)
	asked(g, 51, "OPEN", "asked", time.Hour) // a stranger's, whose events say so at each read
	g.f.SetEvents(51, forge.LabelEvent{Actor: "mallory", Label: AuditLabel("docs"), At: now})
	reads := map[string]int{}
	g.r.Forge = countedAudit{g.f, 51, reads}
	clock := now.Add(time.Hour)
	g.r.Now = func() time.Time { return clock }
	cfg := g.r.Cfg.Current()
	before := len(g.f.LabelReads())
	for range 120 { // an hour
		for range 20 {
			if back, err := g.r.auditAnswered(t.Context(), cfg, &cfg.Repositories[0], "docs", 12); err != nil || back {
				t.Fatal(back, err)
			}
		}
		clock = clock.Add(30 * time.Second)
	}
	if lists := len(g.f.LabelReads()) - before; lists != 120 || reads["events"] != 60 {
		t.Fatalf("%d lists and %d event reads an hour, want 120 and 60", lists, reads["events"])
	}
}

// What the gate just read is what those that wait see: the audit it asks for keeps them waiting, else each
// would go to the gate and back until its returns are spent.
func TestTheGatesReadingReachesWhatWaits(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 8)
	cfg := g.r.Cfg.Current()
	rc := &cfg.Repositories[0]
	if back, err := g.r.auditAnswered(t.Context(), cfg, rc, "docs", 30); err != nil || !back {
		t.Fatal(back, err)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonAuditSample { // the gate asks about #12
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if back, err := g.r.auditAnswered(t.Context(), cfg, rc, "docs", 30); err != nil || back {
		t.Fatal(back, err)
	}
}

// The merge the gate just let go counts for what waits too: it may be the policy's last before the answer.
func TestTheGatesMergeReachesWhatWaits(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 7)
	asked(g, 50, "OPEN", "asked", 4*time.Hour)
	cfg := g.r.Cfg.Current()
	rc := &cfg.Repositories[0]
	if back, err := g.r.auditAnswered(t.Context(), cfg, rc, "docs", 30); err != nil || !back {
		t.Fatal(back, err)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if back, err := g.r.auditAnswered(t.Context(), cfg, rc, "docs", 30); err != nil || back {
		t.Fatal(back, err)
	}
}

// countedFiles counts the reads of a pull request's files.
type countedFiles struct {
	forge.Merger
	n *int
}

func (c countedFiles) PullFiles(ctx context.Context, n int) ([]forge.FilePatch, error) {
	*c.n++
	return c.Merger.PullFiles(ctx, n)
}

// CS4: an "Update branch" or a rebase of the pull request asked about gets the question's record at its new
// head, without a pass of the gate, so a maintainer's merge there is an agreement. Another change gets
// none, and its merge is a wrong call. Maku's own pull requests and adopted ones alike.
func TestAnUpdatedBranchIsAskedAboutAgain(t *testing.T) {
	for _, kind := range []string{"issue", "adopt"} {
		for name, c := range map[string]struct {
			change   forge.FilePatch
			set      func(*rig)
			recorded bool
			want     string
		}{
			"the same change":     {change: askedChange, recorded: true, want: agreed},
			"another change":      {change: otherChange, want: wrong},
			"a patch not shown":   {change: forge.FilePatch{Path: testFile, Status: "modified", PatchMissing: true}, want: noAnswer},
			"no record to repeat": {change: askedChange, set: func(g *rig) { g.f.SetComments(12) }, want: noAnswer},
		} {
			t.Run(kind+", "+name, func(t *testing.T) {
				g := waiting(t, reasonAuditSample)
				setTask(t, g, func(tk *v1alpha1.Task) { tk.Spec.Source.Kind = kind })
				if c.set != nil {
					c.set(g)
				}
				files := 0
				g.r.Merger = countedFiles{g.f, &files}
				for _, head := range []string{"up1", "up2"} {
					files = 0
					setPR(g, 12, func(pr *forge.PR) { pr.HeadSHA = head })
					g.f.SetPullFiles(12, c.change)
					tk := g.reconcile(t, "3buqdlot", 4)
					if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != reasonAuditSample || files > 1 {
						t.Fatalf("%s %s, %d reads of the files", tk.Status.Phase, tk.Status.Reason, files)
					}
					n := strings.Count(strings.Join(g.f.Comments(12), "\n"), "<!-- agent-factory-decision head="+head+" class=docs decision=human:audit_sample ")
					if n != map[bool]int{true: 1, false: 0}[c.recorded] {
						t.Fatalf("%d records at %s in\n%s", n, head, strings.Join(g.f.Comments(12), "\n"))
					}
				}
				setPR(g, 12, func(pr *forge.PR) { pr.State, pr.MergedBy, pr.MergedAt = "MERGED", "Smana", now })
				g.reconcile(t, "3buqdlot", 1)
				cfg := g.r.Cfg.Current()
				got := noAnswer
				if slices.Contains(g.f.Added(12), WrongLabel) {
					got = wrong
				} else if at, err := g.r.settleAudit(t.Context(), cfg, &cfg.Repositories[0], "docs", forge.LabelledPull{Number: 12, State: "MERGED"}); err != nil {
					t.Fatal(err)
				} else if !at.IsZero() {
					got = agreed
				}
				if got != c.want {
					t.Fatalf("%s, want %s", got, c.want)
				}
			})
		}
	}
}

// The gate never decides on what the waiting tasks read: a question answered, or a merge made, a second ago
// counts.
func TestTheGateReadsTheAuditAfresh(t *testing.T) {
	g := auditRig(t)
	mergedAlone(g, 8)
	asked(g, 50, "OPEN", "asked", 4*time.Hour)
	rc := &g.r.Cfg.Current().Repositories[0]
	g.r.keepAuditState(rc, "docs", auditState{Alone: 0}) // a reading that lets the merge go
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != reasonAuditPending {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// Nothing is asked again of a task that waits for something else, nor at a head that moved while its change
// was read. A record not posted yet is looked for again.
func TestAnAuditIsNotAskedAgainTooSoon(t *testing.T) {
	records := func(g *rig, head string) int {
		return strings.Count(strings.Join(g.f.Comments(12), "\n"), "<!-- agent-factory-decision head="+head+" class=docs decision=human:audit_sample ")
	}
	move := func(g *rig) { setPR(g, 12, func(pr *forge.PR) { pr.HeadSHA = "up1" }) }
	t.Run("another reason", func(t *testing.T) {
		g := waiting(t, reasonAuditSample)
		setTask(t, g, func(tk *v1alpha1.Task) { tk.Status.Reason = "no_approving_verdict" })
		move(g)
		if g.reconcile(t, "3buqdlot", 2); records(g, "up1") != 0 {
			t.Fatal("asked again")
		}
	})
	t.Run("the head moves", func(t *testing.T) {
		g := waiting(t, reasonAuditSample)
		move(g)
		g.r.Merger = movingHead{g.f}
		if g.reconcile(t, "3buqdlot", 1); records(g, "up1") != 0 {
			t.Fatal("asked again at a head whose change was not the one read")
		}
	})
	t.Run("the record comes late", func(t *testing.T) {
		g := waiting(t, reasonAuditSample)
		posted, err := g.f.AllComments(t.Context(), 12)
		if err != nil {
			t.Fatal(err)
		}
		g.f.SetComments(12)
		move(g)
		g.reconcile(t, "3buqdlot", 1)
		g.f.SetComments(12, posted...)
		if g.reconcile(t, "3buqdlot", 2); records(g, "up1") != 1 {
			t.Fatal("not asked again once the record was there")
		}
	})
}

// A draft gets no reminder, as before the audit; an audit already approved is reminded as approved.
func TestAnAuditsReminderFitsItsPullRequest(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*forge.PR)
		want string
	}{
		"a draft": {set: func(pr *forge.PR) { pr.Draft = true }},
		"approved": {want: "is approved and has waited 48 hours for a merge", set: func(pr *forge.PR) {
			pr.Reviews = []forge.Review{{ID: 9, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(time.Minute)}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := waiting(t, reasonAuditSample) // approveToMerge is off: the approval returns nothing
			setPR(g, 12, c.set)
			at := now.Add(15 * 24 * time.Hour)
			g.r.Now = func() time.Time { return at }
			g.reconcile(t, "3buqdlot", 2)
			said := strings.Join(g.f.Comments(7), "\n")
			if strings.Contains(said, "still waits for your answer") || !strings.Contains(said, c.want) || g.f.Closed(12) {
				t.Fatalf("closed %v:\n%s", g.f.Closed(12), said)
			}
		})
	}
}

// A first record that is gone would let the next one, of a changed head, pass for it: the question's own
// follows its label within minutes.
func TestALateFirstRecordIsNotTheQuestions(t *testing.T) {
	for late, want := range map[time.Duration]string{10 * time.Minute: agreed, 10*time.Minute + time.Second: noAnswer} {
		g := answerRig(t, "MERGED", "changed")
		g.f.SetPullFiles(50, otherChange)
		g.f.SetComments(50, recordAt("changed", otherChange, 30*time.Minute-late))
		if got := answerOf(t, g); got != want {
			t.Errorf("%s after the label: %s, want %s", late, got, want)
		}
	}
}

// A branch whose question stands at no new head is asked for no approval either, and put back to the head
// asked about it is again.
func TestAMovedBranchIsOfferedAgainOnceItIsBack(t *testing.T) {
	g := waiting(t, reasonAuditSample)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.f.SetPullFiles(12, otherChange)
	for _, c := range []struct {
		head    string
		offered bool
	}{{"other", false}, {"abc", true}, {"up1", false}} {
		setPR(g, 12, func(pr *forge.PR) { pr.HeadSHA = c.head })
		tk := g.reconcile(t, "3buqdlot", 3)
		if f := g.r.factsFor(g.r.Cfg.Current(), tk); f.MergeByApproval != c.offered {
			t.Fatalf("%s: the facts say %v", c.head, f.MergeByApproval)
		}
		if status := tk.Status.StatusComment.Body; strings.Contains(status, "approves") != c.offered {
			t.Fatalf("%s: %s", c.head, status)
		}
	}
}

// Maku decides what waited again only when it can: with approveToMerge, at the head that waited, and while
// no maintainer took the pull request up.
func TestAPendingReminderPromisesOnlyWhatMakuDoes(t *testing.T) {
	for name, c := range map[string]struct {
		approve, returns bool
		set              func(*forge.PR)
	}{
		"approveToMerge": {approve: true, returns: true},
		"without it":     {},
		"the head moved": {approve: true, set: func(pr *forge.PR) { pr.HeadSHA = "up1" }},
		"a maintainer commented": {approve: true, set: func(pr *forge.PR) {
			pr.Comments = []forge.Comment{{Author: "Smana", At: now.Add(time.Minute), Body: "looking"}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := waiting(t, reasonAuditPending)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = c.approve
			if c.set != nil {
				setPR(g, 12, c.set)
			}
			at := now.Add(60 * time.Hour)
			g.r.Now = func() time.Time { return at }
			g.reconcile(t, "3buqdlot", 2)
			said := strings.Join(g.f.Comments(7), "\n")
			if !strings.Contains(said, "waits for your answer on") || strings.Contains(said, "decides #12 again") != c.returns ||
				strings.Contains(said, "#12 is yours to merge or close") == c.returns {
				t.Fatalf("%s", said)
			}
		})
	}
}

// countedAsks counts the reads of who asked about a pull request.
type countedAsks struct {
	TaskForge
	reads *int
}

func (f countedAsks) LabelEventsBy(ctx context.Context, n int, actor string, since time.Time) ([]forge.LabelEvent, error) {
	*f.reads++
	return f.TaskForge.LabelEventsBy(ctx, n, actor, since)
}

// An audit that waits for something else is looked at every pass for weeks: that it was asked is read once.
func TestThatItWasAskedIsReadOnce(t *testing.T) {
	g := waiting(t, reasonAuditSample)
	setTask(t, g, func(tk *v1alpha1.Task) { tk.Status.Reason = "ci_red" })
	at := now.Add(15 * 24 * time.Hour)
	g.r.Now = func() time.Time { return at }
	reads := 0
	g.r.Forge = countedAsks{g.r.Forge, &reads}
	g.reconcile(t, "3buqdlot", 6)
	if reads != 1 || g.f.Closed(12) {
		t.Fatalf("%d reads, closed %v", reads, g.f.Closed(12))
	}
}

// After a revision the gate asks at the task's new head: what was seen at the one before says nothing of it.
func TestARevisedAuditTakesAnApprovalAtOnce(t *testing.T) {
	g := waiting(t, reasonAuditSample)
	cfg := g.r.Cfg.Current()
	cfg.Repositories[0].Merge.ApproveToMerge = true
	tk := g.reconcile(t, "3buqdlot", 1) // sees "abc"
	tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{})
	tk.Status.PullRequest.HeadSHA = "rev1"
	tk.Status.Outbox = append(tk.Status.Outbox, v1alpha1.Narration{Key: fmt.Sprintf("human-%s-%d head=rev1", reasonAuditSample, len(tk.Status.Runs))})
	if g.r.auditMoved(cfg, tk) || !g.r.factsFor(cfg, tk).MergeByApproval {
		t.Fatal("says no approval merges the head it asks about")
	}
}
