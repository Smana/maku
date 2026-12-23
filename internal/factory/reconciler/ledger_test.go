// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// G1 (v2 live auto-merge, D1): a rebuild deletes every Task, and with them the breaker's Task
// view. The labels on GitHub are what survives: an auto-merge of the class and a revert PR of it
// demote the class on a factory that has no Task of either.
func TestARebuiltFactoryReadsADemotedClassFromGitHub(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reverted bool
		want     string
	}{
		{"a labelled revert of a labelled merge demotes", true, "class_paused"},
		{"a labelled merge alone does not", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-48 * time.Hour),
				Labels: []string{AutoMergedLabel("docs-links")}})
			if tc.reverted {
				g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
			}
			tk := g.reconcile(t, "3buqdlot", 1)
			if tc.want == "" {
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging {
					t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
				}
				return
			}
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != tc.want || len(g.f.Armed()) != 0 {
				t.Fatalf("%s %s %v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
			}
		})
	}
}

// Human path AM6: a revert PR carrying factory/drill does not count as a revert of what it
// reverts, on GitHub's side (a rebuild) as on the Task's, when the merger or a maintainer added
// the label: verified as factory/revert is. Anyone else's, or an unverified one, counts, and nobody
// else takes theirs back.
func TestADrillRevertDoesNotTripTheBreaker(t *testing.T) {
	for _, tc := range []struct {
		name   string
		actors []string // who added factory/drill to the revert PR, or with "-" removed it, oldest first
		paused bool
	}{
		{"the merger's copy", []string{"ogenki-agent-merger[bot]"}, false},
		{"a maintainer's", []string{"Smana"}, false},
		{"a non-maintainer's", []string{"mallory"}, true},
		{"a non-maintainer's re-add after a maintainer's", []string{"Smana", "mallory"}, false},
		{"a maintainer's, removed by a non-maintainer", []string{"Smana", "-mallory"}, false},
		{"a maintainer's, removed by a maintainer", []string{"Smana", "-Smana"}, true},
		{"no event read", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-48 * time.Hour),
				Labels: []string{AutoMergedLabel("docs-links")}})
			g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9), DrillLabel}})
			evs := []forge.LabelEvent{{Actor: "ogenki-agent-merger[bot]", Label: RevertOfLabel(9), At: now.Add(-47 * time.Hour)}}
			for i, a := range tc.actors {
				a, removed := strings.CutPrefix(a, "-")
				evs = append(evs, forge.LabelEvent{Actor: a, Label: DrillLabel, At: now.Add(time.Duration(i-47) * time.Hour), Removed: removed})
				if removed {
					g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
				}
			}
			g.f.SetEvents(30, evs...)
			got := g.reconcile(t, "3buqdlot", 1)
			if paused := got.Status.Reason == "class_paused"; paused != tc.paused ||
				(!paused && got.Status.Phase != v1alpha1.PhaseAutoMerging) {
				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
			}
		})
	}
}

// GitHub's Revert button puts no factory label on its pull request: merged, it counts for the
// breaker as the factory's own does, found by its body, a maintainer's drill aside.
func TestGitHubsOwnRevertTripsTheBreaker(t *testing.T) {
	const body = "Reverts Smana/cloud-native-ref#9"
	merged := now.Add(-47 * time.Hour)
	edited := func(by string, at time.Time) evidence.Revert {
		return evidence.Revert{Body: body, State: "MERGED", MergedAt: merged, EditedAt: at, Editor: by}
	}
	was := func(merge, now string) []evidence.BodyVersion {
		return []evidence.BodyVersion{{At: merged.Add(time.Minute), Editor: "mallory", Text: now}, {At: merged.Add(-time.Hour), Editor: "mallory", Text: merge}}
	}
	drill := []evidence.Label{{Name: DrillLabel}}
	for _, tc := range []struct {
		name      string
		revert    evidence.Revert
		drilledBy string // who added factory/drill to it
		truncated bool
		paused    bool
		texts     []evidence.BodyVersion // unset, the edit history is unread
	}{
		{name: "merged", revert: evidence.Revert{Body: body, State: "MERGED"}, paused: true},
		{name: "the repository in another case", revert: evidence.Revert{Body: "Reverts smana/Cloud-Native-Ref#9", State: "MERGED"}, paused: true},
		{name: "a sentence that says it never does", revert: evidence.Revert{Body: "this never " + body, State: "MERGED"}},
		{name: "edited by its author before the merge", revert: edited("mallory", merged.Add(-time.Minute)), paused: true},
		{name: "written by its author after the merge", revert: edited("mallory", merged.Add(time.Minute)), texts: was("none", body)},
		{name: "emptied by its author after the merge", revert: evidence.Revert{Body: "none", State: "MERGED", MergedAt: merged,
			EditedAt: merged.Add(time.Minute), Editor: "mallory"}, texts: was(body, "none"), paused: true},
		{name: "edited after the merge by a deleted account", revert: edited("", merged.Add(time.Minute)), texts: was("none", body)},
		{name: "edited after the merge, its history unread", revert: edited("mallory", merged.Add(time.Minute))},
		{name: "edited after the merge by a maintainer", revert: edited("Smana", merged.Add(time.Minute)), paused: true},
		{name: "edited after the merge by the merger", revert: edited("ogenki-agent-merger[bot]", merged.Add(time.Minute)), paused: true},
		{name: "still open", revert: evidence.Revert{Body: body, State: "OPEN"}},
		{name: "closed unmerged", revert: evidence.Revert{Body: body, State: "CLOSED"}},
		{name: "of another pull request", revert: evidence.Revert{Body: "Reverts Smana/cloud-native-ref#91", State: "MERGED"}},
		{name: "of another repository's", revert: evidence.Revert{Body: "Reverts Smana/other#9", State: "MERGED"}},
		{name: "a revert-of label anyone added", revert: evidence.Revert{State: "MERGED", Labels: []evidence.Label{{Name: RevertOfLabel(9)}}}},
		{name: "a revert-of label anyone added under more label changes than one search reads", revert: evidence.Revert{State: "MERGED", EventsCut: true,
			Labels: []evidence.Label{{Name: RevertOfLabel(9)}}}},
		{name: "a maintainer's drill label anyone removed", revert: evidence.Revert{Body: body, State: "MERGED"}, drilledBy: "Smana"},
		{name: "a maintainer's drill", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "Smana"},
		{name: "a drill label anyone added", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "mallory", paused: true},
		{name: "a drill label whose history is too long", revert: evidence.Revert{Body: body, State: "MERGED", Labels: drill}, drilledBy: "mallory", truncated: true, paused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
			tc.revert.Number = 30
			g.f.SetReverts(tc.revert)
			if tc.texts != nil {
				g.f.SetBodyVersions(30, tc.texts...)
			}
			g.f.SetEvents(30, forge.LabelEvent{Actor: tc.drilledBy, Label: DrillLabel, At: now.Add(-47 * time.Hour)})
			if tc.truncated {
				g.f.SetEventsTruncated(30)
			}
			got := g.reconcile(t, "3buqdlot", 1)
			if paused := got.Status.Reason == "class_paused"; paused != tc.paused || (!paused && got.Status.Phase != v1alpha1.PhaseAutoMerging) {
				t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
			}
		})
	}
}

// The labelled ledger is read once per process; a revert made since is on no Task, so the breaker
// reads GitHub's own again.
func TestGitHubsOwnRevertIsSeenWhileTheFactoryRuns(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	cfg := g.r.Cfg.Current()
	for _, step := range []struct {
		at     time.Duration
		paused bool
	}{{0, false}, {4 * time.Minute, false}, {5 * time.Minute, true}} {
		g.r.Now = func() time.Time { return now.Add(step.at) }
		got, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links")
		if err != nil || got != step.paused {
			t.Fatalf("after %s: paused %v %v", step.at, got, err)
		}
		g.f.SetReverts(evidence.Revert{Number: 30, Body: "Reverts Smana/cloud-native-ref#9", State: "MERGED"})
	}
}

// The search for reverts is bounded, or a repository's old ones would fill it for good. The bound is the
// evidence's look-back, or the oldest merge a policy's breaker still counts when that is older.
func TestTheRevertSearchReachesWhatTheBreakerCounts(t *testing.T) {
	const day = 24 * time.Hour
	for name, tc := range map[string]struct {
		merged []time.Duration // ago
		since  time.Duration
	}{
		"no merge":                        {nil, evidence.Lookback},
		"recent merges":                   {[]time.Duration{2 * day}, evidence.Lookback},
		"a merge older than the evidence": {[]time.Duration{2 * day, 300 * day}, 300 * day},
		"one past the breaker's window":   {[]time.Duration{1 * day, 2 * day, 300 * day}, evidence.Lookback},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			cfg := g.r.Cfg.Current()
			cfg.Repositories[0].Merge.Breaker.Window = 2
			for i, ago := range tc.merged {
				g.f.SetPR(forge.PR{Number: 9 - i, State: "MERGED", MergedAt: now.Add(-ago), Labels: []string{AutoMergedLabel("docs-links")}})
			}
			g.f.SetReverts(evidence.Revert{Number: 30, Body: "Reverts Smana/cloud-native-ref#8", State: "MERGED", MergedAt: now.Add(-299 * day)})
			got, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links")
			if want := tc.since == 300*day; err != nil || got != want {
				t.Fatalf("paused %v %v, want %v", got, err, want)
			}
			if got := g.f.RevertsSince(); !got.Equal(now.Add(-tc.since)) {
				t.Fatalf("searched since %s, want %s", got, now.Add(-tc.since))
			}
		})
	}
}

// Nobody can say who added a label last once its history is past the page cap: the revert it marks
// counts, since a revert dropped is a breaker that does not trip.
func TestATruncatedLabelHistoryHidesNoRevert(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
	g.f.SetEventsTruncated(30)
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Reason != "class_paused" {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
}

// D1: the daily cap counts today's labelled merges of every class, which a rebuild keeps.
func TestTheDailyCapCountsTodaysLabelledMerges(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.MaxPerDay = 1
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetPR(forge.PR{Number: 5, State: "MERGED", MergedAt: now.Add(-time.Hour), Labels: []string{AutoMergedLabel("revert")}})
	g.f.SetPR(forge.PR{Number: 4, State: "MERGED", MergedAt: now.Add(-30 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "auto_merge_cap" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// The ledger is the breaker's input: unread, nothing merges on a guess.
func TestAnUnreadLedgerDecidesNothing(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.FailLabelReads(errors.New("github down"))
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}}); err == nil {
		t.Fatal("an unread ledger is an error the reconcile retries")
	}
	if len(g.f.Armed()) != 0 {
		t.Fatalf("%v", g.f.Armed())
	}
	g.f.FailLabelReads(nil)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("a later read decides: %s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// D1: the merge the factory saw land is labelled with its class, through the merger App.
func TestAnAutoMergeIsLabelledWithItsClass(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if slices.Contains(g.f.Added(12), AutoMergedLabel("docs-links")) {
		t.Fatal("labelled before GitHub reports the merge")
	}
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergeCommitSHA: "m1"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseVerifying {
		t.Fatal(tk.Status.Phase)
	}
	if a := g.f.Added(12); !slices.Equal(a, []string{"factory/auto-merged:docs-links"}) {
		t.Fatalf("%q", a)
	}
}

// D1: a human's merge is not an auto-merge, and is never labelled as one.
func TestAHumanMergeIsNotLabelled(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAutoMerging)
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1"})
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseDone {
		t.Fatal(tk.Status.Phase)
	}
	if a := g.f.Added(12); len(a) != 0 {
		t.Fatalf("%q", a)
	}
}

// D1: the revert PR names what it reverts in a label, once, whatever its state.
func TestARevertPRIsLabelledWithWhatItReverts(t *testing.T) {
	g := revertedRig(t)
	if a := g.f.Added(901); !slices.Equal(a, []string{"factory/revert-of:#12"}) {
		t.Fatalf("%q", a)
	}
	g.f.SetPR(forge.PR{Number: 901, NodeID: "PR_revert", State: "MERGED", Labels: []string{RevertOfLabel(12)}})
	g.reconcile(t, "3buqdlot", 1)
	if a := g.f.Added(901); len(a) != 1 {
		t.Fatalf("labelled once: %q", a)
	}
}

// revertedRig is the docs-links task auto-merged, main red, reverted by #901 (open), and that
// revert PR read once by the revert watch.
func revertedRig(t *testing.T) *rig {
	t.Helper()
	g := mergeRig(t, v1alpha1.PhaseVerifying)
	var tk v1alpha1.Task
	_ = g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &tk)
	merged := metav1.NewTime(now)
	tk.Status.PullRequest.MergeCommitSHA, tk.Status.PullRequest.AutoMerged, tk.Status.PullRequest.MergedAt = "m1", true, &merged
	_ = g.c.Status().Update(t.Context(), &tk)
	red := green("SUCCESS")
	red.Runs[0].State = "FAILURE"
	g.f.SetCommitChecks("m1", red.Runs...)
	got := g.reconcile(t, "3buqdlot", 1)
	g.f.SetPR(forge.PR{Number: got.Status.PullRequest.RevertNumber, NodeID: "PR_revert", State: "OPEN"})
	g.reconcile(t, "3buqdlot", 1)
	return g
}

// D2: the shadow record carries the head it judged, so a later human merge can be compared with
// it (D3), and a new head is a new decision.
func TestTheShadowRecordCarriesItsHead(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if c := strings.Join(g.f.Comments(12), "\n"); !strings.Contains(c, "event=would-arm-1 head=abc paused=false capped=false -->") {
		t.Fatalf("%q", c)
	}
}

// recordHas is whether comment c carries a record whose fields before reviewer= end with tail; a
// declared class's resolved= (B13) and a held decision's signal= (CS1) may sit between them.
func recordHas(c, tail string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(tail) + `( resolved=[0-9a-f]{12})?( signal=[a-z:-]+)? at=\S+ reviewer=`).MatchString(c)
}

// AM8: the comment a decision posts carries its record on a line of its own (R-m11), the would-arm,
// the hand-off and the arm alike, and leaves the event's marker as the evidence reads it. Counts of a
// diff the decision did not read print "-" (R-m7); a diff read keeps them, steering_path's included.
func TestTheDecisionCommentCarriesItsRecord(t *testing.T) {
	greenRig := func(t *testing.T) *rig {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.f.SetChecks(12, green("SUCCESS"))
		return g
	}
	classes := func(g *rig, docsLinks config.Class) {
		g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": docsLinks, "revert": {Shadow: true}}
	}
	for _, tc := range []struct {
		name   string
		rig    func(t *testing.T) *rig
		want   string
		signal string // CS1: what judged the meaning of a decision that held, "" on a refusal
	}{
		{"would-arm, diff read", func(t *testing.T) *rig {
			g := greenRig(t)
			classes(g, config.Class{Shadow: true}) // docs-links' built-in shape reads the diff
			g.f.SetFileStats(forge.FileStat{Path: testFile, Status: "modified", Additions: 1, Deletions: 1})
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=docs-links decision=shadow:shadow_would_arm files=1/0 lines=2/0 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=none -->", "links-only:ok"},
		{"would-arm, the diff read for the selection", func(t *testing.T) *rig {
			g := greenRig(t)
			predict(t, g, "plain") // a shape and no file condition: MR1 reads the diff all the same
			g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"plain": {Shadow: true, DiffShape: "links-only"}}
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=plain decision=shadow:shadow_would_arm files=1/0 lines=2/0 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=none -->", "links-only:ok"},
		{"no policy matched: no class, the rows before any policy", func(t *testing.T) *rig {
			g := greenRig(t)
			g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {}, "revert": {Live: true, Oracle: &config.Oracle{Probe: "x"}}}
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=- decision=human:no_policy_matched files=-/0 lines=-/0 shape=- holdout=- oracle=- age=- evidence=ok paused=- capped=- reviewer=none -->", ""},
		{"policy_pending stops before the breaker and the count", func(t *testing.T) *rig {
			g := greenRig(t)
			classes(g, config.Class{Shadow: true})
			g.f.SetChecks(12, green("PENDING"))
			return g
		}, "class=- decision=human:policy_pending files=-/0 lines=-/0 shape=- holdout=- oracle=- age=- evidence=- paused=- capped=- reviewer=none -->", ""},
		{"steering_path, diff read", func(t *testing.T) *rig {
			g := greenRig(t)
			classes(g, config.Class{Shadow: true})
			g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Scope: config.ScopeSteering}}
			g.f.SetFileStats(forge.FileStat{Path: ".github/agent-factory/steering/docs.md", Status: "modified", Additions: 2, Deletions: 1})
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=- decision=human:steering_path files=1/0 lines=3/0 shape=- holdout=- oracle=- age=- evidence=ok paused=- capped=- reviewer=none -->", ""},
		{"diff too large", func(t *testing.T) *rig {
			g := declaredRig(t)
			g.f.SetDiffError(forge.ErrDiffTooLarge)
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=- decision=human:patch_too_large files=-/0 lines=-/0 ", ""},
		{"armed", func(t *testing.T) *rig {
			g := greenRig(t)
			classes(g, config.Class{Live: true})
			g.f.SetFileStats(forge.FileStat{Path: testFile, Status: "modified", Additions: 1, Deletions: 1})
			return g
		}, "\n\n<!-- agent-factory-decision head=abc class=docs-links decision=arm:armed files=1/0 lines=2/0 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=none -->", "links-only:ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := tc.rig(t)
			var logs bytes.Buffer
			g.r.Log = slog.New(slog.NewTextHandler(&logs, nil))
			g.reconcile(t, "3buqdlot", 1)
			// B13: a declared class's record names its resolved hash, before reviewer=.
			want := tc.want
			if m := regexp.MustCompile(`class=(\S+)`).FindStringSubmatch(want); m != nil {
				if cl, ok := g.r.Cfg.Current().RepositoryFor(awaiting().Spec.Repository).Class(m[1]); ok {
					want = strings.Replace(want, " reviewer=", " resolved="+config.ShortHash(config.ResolvedHash(cl))+" reviewer=", 1)
				}
			}
			c := strings.Join(append(g.f.Comments(12), g.f.Comments(7)...), "\n")
			// W11: but for signal= and at=, the record is byte-identical to the one before correctness signals.
			if bare := regexp.MustCompile(` (signal|at)=\S+`).ReplaceAllString(c, ""); !strings.Contains(bare, want) {
				t.Fatalf("%q\nwant %q", c, want)
			}
			if tc.signal == "" && strings.Contains(c, " signal=") {
				t.Fatalf("a refusal records a signal: %q", c)
			}
			if tc.signal != "" && !strings.Contains(c, " signal="+tc.signal+" at=2026-09-27T10:00:00Z reviewer=") {
				t.Fatalf("want signal=%s before reviewer=: %q", tc.signal, c)
			}
			// The same record, as the log line every non-wait decision writes.
			if l := logs.String(); !strings.Contains(l, `msg="merge decision"`) || !strings.Contains(l, "head=abc") || !strings.Contains(l, "rows=") {
				t.Fatalf("no merge decision log line: %s", l)
			}
		})
	}
}

// predict sets the stored task's predicted class.
func predict(t *testing.T, g *rig, class string) {
	t.Helper()
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	tk.Spec.PredictedClass = class
	if err := g.c.Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
}

// D2: every decision the gate acts on is counted by class, verdict and reason; a wait is not one.
func TestTheGateCountsItsDecisions(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	pending := green("SUCCESS")
	pending.Runs[0].State = "PENDING"
	g.f.SetChecks(12, pending)
	g.reconcile(t, "3buqdlot", 1)
	if slices.ContainsFunc(g.metrics.recorded, func(s string) bool { return strings.HasPrefix(s, "merge_decision ") }) {
		t.Fatalf("a wait is no decision: %q", g.metrics.recorded)
	}
	g.f.SetChecks(12, green("SUCCESS"))
	g.reconcile(t, "3buqdlot", 1)
	if !slices.Contains(g.metrics.recorded, "merge_decision docs-links shadow shadow_would_arm") {
		t.Fatalf("%q", g.metrics.recorded)
	}
}

// D1's breaker over both views: a class's merges are deduplicated by pull request, a revert
// read from either side counts, and the window is the newest b.Window merges.
func TestDemotedUnitesTheTaskAndGitHubViews(t *testing.T) {
	b := config.Breaker{Window: 2, MaxReverts: 1}
	at := func(n, h int, reverted bool) Merge {
		return Merge{Number: n, At: now.Add(time.Duration(h) * time.Hour), Reverted: reverted}
	}
	tasks := []Merge{at(9, 0, false), at(10, 1, false)}
	gh := []Merge{at(9, 0, true)}
	if d, n := Demoted(uniteMerges(tasks, gh), b); !d || n != 1 {
		t.Fatalf("the revert GitHub knows of counts: %v %d", d, n)
	}
	if d, _ := Demoted(uniteMerges(append(tasks, at(11, 2, false)), gh), b); d {
		t.Fatal("two clean merges after it push it out of the window")
	}
}

// Human path AM7: with recoverAfter, a tripped class resumes once its recoverAfter newest merges
// are all newer than the newest bad one, clean and mature; immature ones count neither way, and a
// new bad merge trips it again.
func TestATrippedClassRecoversOnCleanMatureMerges(t *testing.T) {
	b := config.Breaker{Window: 10, MaxReverts: 1, RecoverAfter: 3}
	at := func(i int, reverted, mature bool) Merge {
		return Merge{Number: i + 1, At: now.Add(time.Duration(i) * time.Hour), Reverted: reverted, Mature: mature}
	}
	bad := []Merge{at(0, true, true)}
	if d, _ := Demoted(bad, b); !d {
		t.Fatal("one revert trips")
	}
	two := append(slices.Clone(bad), at(1, false, true), at(2, false, true))
	if d, _ := Demoted(two, b); !d {
		t.Fatal("two clean merges are not three")
	}
	immature := append(slices.Clone(two), at(3, false, false))
	if d, _ := Demoted(immature, b); !d {
		t.Fatal("an immature merge does not count")
	}
	threeImmature := append(slices.Clone(bad), at(1, false, false), at(2, false, false), at(3, false, false))
	if d, _ := Demoted(threeImmature, b); !d {
		t.Fatal("three clean immature merges do not recover")
	}
	three := append(slices.Clone(two), at(3, false, true))
	if d, _ := Demoted(three, b); d {
		t.Fatal("three clean mature merges after the bad one recover")
	}
	if d, _ := Demoted(append(slices.Clone(three), at(4, false, false)), b); d {
		t.Fatal("a newer immature merge is skipped, not blocking (R-I8)")
	}
	again := append(slices.Clone(three), at(4, true, true))
	if d, _ := Demoted(again, b); !d {
		t.Fatal("a new bad merge trips again")
	}
	if d, _ := Demoted(append(slices.Clone(three), at(4, true, false)), b); !d {
		t.Fatal("a new bad merge trips again, mature or not")
	}
	followUp := append(slices.Clone(two), Merge{Number: 4, At: now.Add(3 * time.Hour), FollowUp: true, Mature: true})
	if d, _ := Demoted(followUp, b); !d {
		t.Fatal("a follow-up is a bad merge")
	}
	if d, _ := Demoted(three, config.Breaker{Window: 10, MaxReverts: 1}); !d {
		t.Fatal("recoverAfter 0 keeps today's rule")
	}
}

// SEC-M5: githubLedger fails closed with errLedgerTruncated when AutoMergedLabel fills a full page
// inside the breaker window or today, even when ext == false (no monitor, maxFollowUps == 0).
func TestGithubLedgerTruncatedFailsClosedWithoutExt(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	rc := g.r.Cfg.Current().Repositories[0]
	rc.Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1}
	for i := 1; i <= ledgerPage; i++ {
		g.f.SetPR(forge.PR{
			Number:   100 + i,
			State:    "MERGED",
			MergedAt: now.Add(-time.Duration(i) * time.Minute),
			Labels:   []string{AutoMergedLabel("docs-links")},
		})
	}
	if _, err := g.r.githubLedger(t.Context(), &rc); !errors.Is(err, errLedgerTruncated) {
		t.Fatalf("githubLedger err = %v, want errLedgerTruncated", err)
	}
}

// SEC-M6: factory/drill on a revert PR requires CanWrite in addition to IsMaintainer (when
// CanWrite is configured); merger login is exempt.
func TestDrillRequiresCanWriteInAdditionToMaintainer(t *testing.T) {
	for name, tc := range map[string]struct {
		actor    string
		canWrite func(context.Context, string, string) (bool, error)
		want     bool
		wantErr  bool
	}{
		"maintainer with write": {
			actor:    "Smana",
			canWrite: func(context.Context, string, string) (bool, error) { return true, nil },
			want:     true,
		},
		"maintainer without write": {
			actor:    "Smana",
			canWrite: func(context.Context, string, string) (bool, error) { return false, nil },
			want:     false,
		},
		"maintainer CanWrite error fails closed": {
			actor:    "Smana",
			canWrite: func(context.Context, string, string) (bool, error) { return false, errors.New("github down") },
			wantErr:  true,
		},
		"merger login does not need CanWrite": {
			actor:    "ogenki-agent-merger[bot]",
			canWrite: func(context.Context, string, string) (bool, error) { return false, nil },
			want:     true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.CanWrite = tc.canWrite
			g.f.SetEvents(901, forge.LabelEvent{Actor: tc.actor, Label: DrillLabel, At: now})
			rc := &g.r.Cfg.Current().Repositories[0]
			got, err := g.r.drill(t.Context(), rc, forge.LabelledPull{Number: 901, Labels: []string{DrillLabel}})
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("drill = (%v, %v), want (%v, nil)", got, err, tc.want)
			}
		})
	}
}

type blockingLedgerMerger struct {
	forge.Merger
	started chan struct{}
	release chan struct{}
}

func (m *blockingLedgerMerger) PullsWithLabel(ctx context.Context, label string) ([]forge.LabelledPull, error) {
	if m.started != nil {
		select {
		case <-m.started:
		default:
			close(m.started)
		}
		<-m.release
	}
	return m.Merger.PullsWithLabel(ctx, label)
}

// PERF-M11: githubLedger tracks loaded classes per repo (so newly added classes are fetched without
// re-reading existing ones) and does not hold r.ledger.mu across GitHub calls.
func TestGithubLedgerLoadsNewDynamicClassWithoutHoldingLock(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	rc := g.r.Cfg.Current().Repositories[0]
	rc.Classes = map[string]config.Class{"docs-links": {Live: true}}
	g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: now.Add(-time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	g.f.SetPR(forge.PR{Number: 102, State: "MERGED", MergedAt: now.Add(-time.Hour), Labels: []string{AutoMergedLabel("new-class")}})

	got, err := g.r.githubLedger(t.Context(), &rc)
	if err != nil || len(got["docs-links"]) != 1 {
		t.Fatalf("initial load: %+v %v", got, err)
	}
	// Add a new dynamic class and verify it is loaded without re-reading docs-links.
	rc.Classes["new-class"] = config.Class{Live: true}
	bm := &blockingLedgerMerger{Merger: g.f, started: make(chan struct{}), release: make(chan struct{})}
	g.r.Merger = bm
	done := make(chan error, 1)
	go func() {
		_, err := g.r.githubLedger(t.Context(), &rc)
		done <- err
	}()
	<-bm.started
	// While GitHub call is in flight for new-class, r.ledger.mu must NOT be held: reading an
	// already-loaded subset (docs-links only) must return immediately without blocking.
	rcOld := rc
	rcOld.Classes = map[string]config.Class{"docs-links": {Live: true}}
	cached, err := g.r.githubLedger(t.Context(), &rcOld)
	if err != nil || len(cached["docs-links"]) != 1 {
		close(bm.release)
		t.Fatalf("concurrent cached read blocked or failed: %+v %v", cached, err)
	}
	close(bm.release)
	if err := <-done; err != nil {
		t.Fatalf("dynamic class load failed: %v", err)
	}
	got, err = g.r.githubLedger(t.Context(), &rc)
	if err != nil || len(got["new-class"]) != 1 || got["new-class"][0].Number != 102 {
		t.Fatalf("dynamic class missing: %+v %v", got, err)
	}
}

func TestLedgerLabelsNeedATrustedLabeller(t *testing.T) {
	for name, tc := range map[string]struct {
		actors []string
		want   bool
	}{
		"the merger":                 {[]string{"ogenki-agent-merger[bot]"}, true},
		"a maintainer":               {[]string{"Smana"}, true},
		"the agents App":             {[]string{"ogenki-agents[bot]"}, false},
		"an untrusted latest re-add": {[]string{"Smana", "ogenki-agents[bot]"}, true},
		"no label event":             {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			label := AutoMergedLabel("docs-links")
			var events []forge.LabelEvent
			for _, actor := range tc.actors {
				events = append(events, forge.LabelEvent{Actor: actor, Label: label, At: now})
			}
			g.f.SetEvents(91, events...)
			p := forge.LabelledPull{Number: 91, Labels: []string{label}}
			rc := &g.r.Cfg.Current().Repositories[0]
			got, err := g.r.trustedLabel(t.Context(), rc, p, label)
			if err != nil || got != tc.want {
				t.Fatalf("trusted = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// Reverts the breaker cannot read in full hand the task to a person, instead of trying again forever.
func TestRevertsPastTheirBoundHandTheTaskOff(t *testing.T) {
	for _, err := range []error{forge.ErrRecordsTruncated, forge.ErrLabelsTruncated} {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.f.SetChecks(12, green("SUCCESS"))
		g.f.SetRevertsError(err)
		if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "ledger_truncated" {
			t.Errorf("%v: %s %s", err, got.Status.Phase, got.Status.Reason)
		}
	}
}

// A deleted account has no login, and neither has a merger that is not configured: they are not one.
func TestADeletedAccountIsNotAnUnsetMerger(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	rc := g.r.Cfg.Current().Repositories[0]
	rc.Merge.MergerLogin = ""
	if ok, err := evidence.Trusted(t.Context(), &rc, "", g.r.CanWrite); ok || err != nil {
		t.Fatalf("trusted %v %v", ok, err)
	}
}
