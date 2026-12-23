// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

func tenMerges() []Merge {
	ms := make([]Merge, 10)
	for i := range ms {
		ms[i] = Merge{Number: 100 + i, At: now.Add(-time.Duration(i) * time.Hour)}
	}
	return ms
}

// MC8, M5: one follow-up or one regression in 10 demotes with maxFollowUps 1; with 0, as before,
// neither does; an eleventh clean merge pushes it out of the window.
func TestFollowUpsAndRegressionsDemote(t *testing.T) {
	on, off := config.Breaker{Window: 10, MaxReverts: 1, MaxFollowUps: 1}, config.Breaker{Window: 10, MaxReverts: 1}
	for _, bad := range []func(*Merge){func(m *Merge) { m.FollowUp = true }, func(m *Merge) { m.Regression = true }} {
		ms := tenMerges()
		bad(&ms[9])
		if d, _ := Demoted(ms, on); !d {
			t.Fatal("one bad outcome in 10 demotes")
		}
		if d, _ := Demoted(ms, off); d {
			t.Fatal("maxFollowUps 0 counts none")
		}
		if d, _ := Demoted(append(ms, Merge{Number: 99, At: now.Add(time.Hour)}), on); d {
			t.Fatal("an eleventh clean merge pushes it out")
		}
	}
}

// Offline proof 5, v2 G1's shape: with every Task deleted, the labels alone keep the class
// demoted: a human merge of the class (factory/merged) and its follow-up's label.
func TestADemotionOnFollowUpSurvivesEveryTaskDeleted(t *testing.T) {
	g := declaredRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1, MaxFollowUps: 1}
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedBy: "Smana", MergedAt: now.Add(-48 * time.Hour),
		Labels: []string{MergedLabel("dead-links")}})
	g.f.SetPR(forge.PR{Number: 41, State: "MERGED", MergedBy: "Smana", MergedAt: now.Add(-24 * time.Hour),
		Labels: []string{FollowUpOfLabel(40)}})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "class_paused" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	g = declaredRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1, MaxFollowUps: 1}
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedBy: "renovate[bot]", MergedAt: now.Add(-48 * time.Hour),
		Labels: []string{MergedLabel("dead-links"), RegressionLabel}})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "class_paused" {
		t.Fatalf("a regression label demotes: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// Nobody but a maintainer or the merger takes a label back, whatever a search by label finds: a
// follow-up the factory's comment names, and a merge's regression, still count.
func TestAnOutsidersRemovalHidesNothingFromTheBreaker(t *testing.T) {
	for by, paused := range map[string]bool{"mallory": true, "Smana": false, "ogenki-agent-merger[bot]": false} {
		for name, removed := range map[string]struct {
			number int
			label  string
		}{"follow-up": {41, FollowUpOfLabel(40)}, "regression": {40, RegressionLabel}} {
			t.Run(name+" removed by "+by, func(t *testing.T) {
				g := declaredRig(t)
				followUpBreaker(g)
				g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
				g.f.SetPR(forge.PR{Number: 41, State: "MERGED", MergedAt: now.Add(-24 * time.Hour)})
				g.f.SetComments(40, forge.Comment{Author: g.r.Cfg.Current().FactoryLogin, Body: "<!-- agent-factory scope=x event=follow-up-41 -->"})
				evs := []forge.LabelEvent{{Actor: "ogenki-agent-merger[bot]", Label: removed.label, At: now.Add(-23 * time.Hour)},
					{Actor: by, Label: removed.label, At: now.Add(-22 * time.Hour), Removed: true}}
				if removed.number == 40 {
					evs = append(evs, forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: MergedLabel("dead-links"), At: now.Add(-48 * time.Hour)})
				}
				g.f.SetEvents(removed.number, evs...)
				if tk := g.reconcile(t, "3buqdlot", 1); (tk.Status.Reason == "class_paused") != paused {
					t.Fatalf("%s %s, want paused %v", tk.Status.Phase, tk.Status.Reason, paused)
				}
			})
		}
	}
}

// shortEvents is a forge whose Record holds none of the label events: every one is older than it reads.
type shortEvents struct{ TaskForge }

func (s shortEvents) Record(ctx context.Context, n int) (evidence.PR, error) {
	p, err := s.TaskForge.Record(ctx, n)
	p.LabelEvents, p.EventsCut = nil, true
	return p, err
}

// The removal is buried under more label changes than one read holds: the label's own history decides,
// and one too long for that too counts against the policy.
func TestABuriedRemovalHidesNothingFromTheBreaker(t *testing.T) {
	const merger = "ogenki-agent-merger[bot]"
	for name, tc := range map[string]struct {
		by      string // who removed the label; "" when only an outsider ever touched it
		endless bool
		paused  bool
	}{
		"by an outsider":            {by: "mallory", paused: true},
		"by a maintainer":           {by: "Smana"},
		"an outsider's own label":   {},
		"in a history past the cap": {endless: true, paused: true},
	} {
		for what, removed := range map[string]struct {
			number int
			label  string
		}{"follow-up": {41, FollowUpOfLabel(40)}, "regression": {40, RegressionLabel}} {
			t.Run(what+" removed "+name, func(t *testing.T) {
				g := declaredRig(t)
				followUpBreaker(g)
				g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
				g.f.SetPR(forge.PR{Number: 41, State: "MERGED", MergedAt: now.Add(-24 * time.Hour)})
				g.f.SetComments(40, forge.Comment{Author: g.r.Cfg.Current().FactoryLogin, Body: "<!-- agent-factory scope=x event=follow-up-41 -->"})
				added, by := merger, tc.by
				if by == "" {
					added, by = "mallory", "mallory"
				}
				evs := []forge.LabelEvent{{Actor: added, Label: removed.label, At: now.Add(-23 * time.Hour)},
					{Actor: by, Label: removed.label, At: now.Add(-22 * time.Hour), Removed: true}}
				if removed.number == 40 {
					evs = append(evs, forge.LabelEvent{Actor: merger, Label: MergedLabel("dead-links"), At: now.Add(-48 * time.Hour)})
				}
				g.f.SetEvents(removed.number, evs...)
				if tc.endless {
					g.f.SetEventsTruncated(removed.number)
				}
				g.r.Forge = shortEvents{g.r.Forge}
				if tk := g.reconcile(t, "3buqdlot", 1); (tk.Status.Reason == "class_paused") != tc.paused {
					t.Fatalf("%s %s, want paused %v", tk.Status.Phase, tk.Status.Reason, tc.paused)
				}
			})
		}
	}
}

type shortComments struct{ TaskForge }

func (s shortComments) Record(ctx context.Context, n int) (evidence.PR, error) {
	p, err := s.TaskForge.Record(ctx, n)
	p.Comments, p.CommentsCut = nil, true
	return p, err
}

// More comments than are read may hold the factory's word of a follow-up: it counts against the policy.
func TestUnreadCommentsHideNoFollowUpFromTheBreaker(t *testing.T) {
	g := declaredRig(t)
	followUpBreaker(g)
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
	g.r.Forge = shortComments{g.r.Forge}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "class_paused" {
		t.Fatalf("%s %s, want paused", tk.Status.Phase, tk.Status.Reason)
	}
}

// The breaker reads the factory's word of a follow-up as the factory last wrote it: nobody takes one back
// or adds one by an edit. One that cannot be read counts against the policy.
func TestTheBreakerReadsAFollowUpAsTheFactoryWroteIt(t *testing.T) {
	const follow, factory = "<!-- agent-factory scope=x event=follow-up-41 -->", "ogenki-agent-factory[bot]"
	for name, tc := range map[string]struct {
		posted string
		edits  [][2]string // login, text
		lose   bool
		paused bool
	}{
		"never edited":                           {posted: follow, paused: true},
		"edited by the factory":                  {posted: "x", edits: [][2]string{{factory, follow}}, paused: true},
		"taken out by an outsider":               {posted: follow, edits: [][2]string{{"mallory", "x"}}, paused: true},
		"written by an outsider":                 {posted: "x", edits: [][2]string{{"mallory", follow}}},
		"by an outsider, then by the factory":    {posted: follow, edits: [][2]string{{"mallory", follow}, {factory, "x"}}},
		"by an outsider, its history unreadable": {posted: "x", edits: [][2]string{{"mallory", "y"}}, lose: true, paused: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := declaredRig(t)
			g.r.Cfg.Current().FactoryLogin = factory
			followUpBreaker(g)
			g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
			g.f.SetPR(forge.PR{Number: 41, State: "MERGED", MergedAt: now.Add(-24 * time.Hour)})
			// An outsider took the label off, so only the comment names the follow-up.
			g.f.SetEvents(41, forge.LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: FollowUpOfLabel(40), At: now.Add(-23 * time.Hour)},
				forge.LabelEvent{Actor: "mallory", Label: FollowUpOfLabel(40), At: now.Add(-22 * time.Hour), Removed: true})
			g.f.SetComments(40, forge.Comment{ID: 900, NodeID: "IC_900", Author: factory, Body: tc.posted, At: now.Add(-24 * time.Hour)})
			for _, e := range tc.edits {
				if err := g.f.EditCommentAs(e[0], 900, e[1]); err != nil {
					t.Fatal(err)
				}
			}
			if tc.lose {
				g.f.LoseCommentVersions("IC_900")
			}
			if tk := g.reconcile(t, "3buqdlot", 1); (tk.Status.Reason == "class_paused") != tc.paused {
				t.Fatalf("%s %s, want paused %v", tk.Status.Phase, tk.Status.Reason, tc.paused)
			}
		})
	}
}

func followUpBreaker(g *rig) {
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1, MaxFollowUps: 1}
}

// A fix in review is not yet a fix: an OPEN follow-up-of pull request demotes nothing.
func TestAnOpenFollowUpDoesNotDemote(t *testing.T) {
	g := declaredRig(t)
	followUpBreaker(g)
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedBy: "Smana", MergedAt: now.Add(-48 * time.Hour),
		Labels: []string{MergedLabel("dead-links")}})
	g.f.SetPR(forge.PR{Number: 41, State: "OPEN", Labels: []string{FollowUpOfLabel(40)}})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// A merge carrying both labels is one ledger entry: a duplicate would take two window slots and
// push an older follow-up out.
func TestAMergeWithBothLabelsIsOneLedgerEntry(t *testing.T) {
	g := declaredRig(t)
	followUpBreaker(g)
	for i := range 9 {
		g.f.SetPR(forge.PR{Number: 50 + i, State: "MERGED", MergedAt: now.Add(-time.Duration(i+1) * time.Hour),
			Labels: []string{MergedLabel("dead-links"), AutoMergedLabel("dead-links")}})
	}
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-72 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
	g.f.SetPR(forge.PR{Number: 41, State: "MERGED", MergedAt: now.Add(-71 * time.Hour), Labels: []string{FollowUpOfLabel(40)}})
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	byClass, err := g.r.githubLedger(t.Context(), g.r.repo(g.r.Cfg.Current(), &tk))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(byClass["dead-links"]); n != 10 {
		t.Fatalf("ten merges, one entry each: %d", n)
	}
	if d, _ := Demoted(byClass["dead-links"], g.r.repo(g.r.Cfg.Current(), &tk).Merge.Breaker); !d {
		t.Fatal("the tenth merge's follow-up is inside the window")
	}
}

// An unread outcome is an unread ledger: each new read that fails leaves the task unarmed.
func TestAFailedOutcomeReadArmsNothing(t *testing.T) {
	for name, label := range map[string]string{"merged": MergedLabel("dead-links"), "regression": RegressionLabel,
		"follow-up": FollowUpOfLabel(40)} {
		t.Run(name, func(t *testing.T) {
			g := declaredRig(t)
			followUpBreaker(g)
			g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
			g.f.FailLabelReadsFor(label, errors.New("github down"))
			if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}}); err == nil {
				t.Fatal("an unread outcome is an error the reconcile retries")
			}
			if len(g.f.Armed()) != 0 {
				t.Fatalf("%v", g.f.Armed())
			}
		})
	}
}

// A full page of labelled pull requests whose oldest is still inside the window may hide newer
// merges: the ledger is incomplete, so nothing arms (fail closed) and a maintainer decides.
func TestAFullPageInsideTheWindowIsTruncated(t *testing.T) {
	// All merged days ago (never today); the higher the number, the more recent the merge, except
	// the oldest created, whose merge time is the argument.
	fill := func(g *rig, oldestMergedAgo time.Duration) {
		for i := range ledgerPage {
			ago := 100*time.Hour + time.Duration(ledgerPage-i)*3*time.Hour
			if i == 0 {
				ago = oldestMergedAgo
			}
			g.f.SetPR(forge.PR{Number: 200 + i, State: "MERGED", MergedAt: now.Add(-ago), Labels: []string{MergedLabel("dead-links")}})
		}
	}
	g := declaredRig(t)
	followUpBreaker(g)    // the extended ledger reads, and the truncation check with them, are keyed on
	fill(g, 90*time.Hour) // the oldest created merged most recently: older pages could hold more
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ledger_truncated" ||
		len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	g = declaredRig(t)
	followUpBreaker(g)
	fill(g, 500*time.Hour) // the oldest merged longest ago: the page holds the window
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// The regression read is repo-wide: a full page whose oldest was created after a windowed merge
// may have dropped that merge's label.
func TestAFullRegressionPageThatMissesTheWindowIsTruncated(t *testing.T) {
	g := declaredRig(t)
	followUpBreaker(g)
	g.f.SetPR(forge.PR{Number: 40, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{MergedLabel("dead-links")}})
	for i := range ledgerPage {
		g.f.SetPR(forge.PR{Number: 300 + i, State: "MERGED", MergedAt: now.Add(-72 * time.Hour), Labels: []string{RegressionLabel}})
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "ledger_truncated" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// CP1: the wait between two runs of a task, recorded when the second run launches, by its role.
func TestASecondRunRecordsTheWaitSinceTheFirstEnded(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Triage = staticWith("pair")
	tk := g.reconcile(t, "3buqdlot", 3) // → Implementing; the first run launches
	if len(tk.Status.Runs) != 1 {
		t.Fatalf("runs: %+v", tk.Status.Runs)
	}
	for _, m := range g.metrics.recorded {
		if strings.HasPrefix(m, "run_wait ") {
			t.Fatalf("the first run of a task records no wait: %q", g.metrics.recorded)
		}
	}
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.finish(rid(0), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 1) // the implementer's end is recorded
	if len(tk.Status.Runs) != 1 || tk.Status.Runs[0].Finished == nil || !tk.Status.Runs[0].Finished.Time.Equal(now) {
		t.Fatalf("the implementer's end is stamped: %+v", tk.Status.Runs)
	}
	g.r.Now = func() time.Time { return now.Add(7 * time.Minute) }
	tk = g.reconcile(t, "3buqdlot", 1) // the reviewer launches
	if tk.Status.Phase != v1alpha1.PhaseReviewing || len(tk.Status.Runs) != 2 {
		t.Fatalf("%s %+v", tk.Status.Phase, tk.Status.Runs)
	}
	if !slices.Contains(g.metrics.recorded, "run_wait reviewer 420") {
		t.Fatalf("the wait is the reviewer's, since the implementer ended: %q", g.metrics.recorded)
	}
}

// CP1: a run whose predecessor is still running records no wait.
func TestRunWaitNeedsThePreviousRunEnded(t *testing.T) {
	started := metav1.NewTime(now.Add(-time.Hour))
	for name, runs := range map[string][]v1alpha1.RunRecord{
		"no run yet":    nil,
		"still running": {{ID: "runone12", Role: "implementer", Started: &started}},
	} {
		t.Run(name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, "x")
			tk.Status.Runs = runs
			if waitSinceEnded(tk) != nil {
				t.Fatalf("a wait needs an ended previous run: %+v", runs)
			}
		})
	}
	tk := issueTask("3buqdlot", 7, "x")
	ended := metav1.NewTime(now.Add(-time.Hour))
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: "runone12", Role: "implementer", Started: &started, Finished: &ended},
		{ID: "runtwo12", Role: "reviewer", Started: &started}}
	if got := waitSinceEnded(tk); got != nil {
		t.Fatalf("the most recent run governs: %+v", got)
	}
	tk.Status.Runs[1].Finished = &ended
	if got := waitSinceEnded(tk); got == nil || !got.Time.Equal(now.Add(-time.Hour)) {
		t.Fatalf("the latest ended run's end: %+v", got)
	}
}
