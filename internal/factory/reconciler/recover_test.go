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

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// recoverRig: PR 12 of the monitored class dead-links merged ten days ago, and nothing watched it.
func recoverRig(t *testing.T) (*rig, []evidence.SilentMerge) {
	t.Helper()
	g := monitorRig(t)
	at := now.Add(-10 * 24 * time.Hour)
	g.setDone(t, "3buqdlot", 12, "Smana", mSHA, at)
	return g, []evidence.SilentMerge{{Number: 12, MergeCommitOid: mSHA, MergedAt: at}}
}

func (g *rig) recover(t *testing.T, merges []evidence.SilentMerge) []string {
	t.Helper()
	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err != nil {
		t.Fatal(err)
	}
	return g.f.Comments(12)
}

func TestAMissingVerdictIsRecoveredFromGitHub(t *testing.T) {
	within := func(n int) forge.MergedPull {
		p := later(n, "Smana", "fix")
		p.MergedAt = now.Add(-8 * 24 * time.Hour)
		return p
	}
	for name, c := range map[string]struct {
		main    string
		later   []forge.MergedPull
		verdict string
	}{
		"main stayed green":                 {"SUCCESS", nil, "healthy"},
		"main went red":                     {"FAILURE", nil, "regression"},
		"main's checks said nothing":        {"", nil, "inconclusive"},
		"a later fix changed the same line": {"SUCCESS", []forge.MergedPull{within(20)}, "healthy"},
	} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			g.f.SetCommitChecks(mSHA)
			if c.main != "" {
				runs := green("SUCCESS").Runs
				runs[0].State, runs[0].Conclusion = c.main, c.main
				g.f.SetCommitChecks(mSHA, runs...)
			}
			g.f.SetMerged(c.later...)
			for _, p := range c.later {
				g.f.SetPullFiles(p.Number, overlapping)
				g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
			}
			got := g.recover(t, merges)
			if !contains(got, "event=monitor-12 verdict="+c.verdict+" recovered") || !contains(got, "recovered from GitHub after the window") {
				t.Fatalf("want %s: %q", c.verdict, got)
			}
			for _, p := range c.later {
				if !slices.Contains(g.f.Added(p.Number), FollowUpOfLabel(12)) {
					t.Fatalf("the later fix #%d is not labelled a follow-up", p.Number)
				}
			}
			if red := slices.Contains(g.f.Added(12), RegressionLabel); red != (c.verdict == "regression") {
				t.Fatalf("regression label %v on verdict %s", red, c.verdict)
			}
		})
	}
}

// A class that declares no monitor is read too, over the window the evidence matures it on.
func TestAClassWithoutAMonitorIsRecovered(t *testing.T) {
	g, merges := recoverRig(t)
	cl := g.r.Cfg.Current().Repositories[0].Classes["dead-links"]
	cl.Monitor = nil
	g.r.Cfg.Current().Repositories[0].Classes["dead-links"] = cl
	got := g.recover(t, merges)
	if !contains(got, "event=monitor-12 verdict=healthy recovered") || contains(got, "not seen") {
		t.Fatalf("%q", got)
	}
	if g.r.Cfg.Current().Repositories[0].Classes["dead-links"].Monitor != nil {
		t.Fatal("the recovery wrote a monitor into the served config")
	}
}

// What GitHub cannot show is named, never assumed healthy in silence.
func TestARecoveredVerdictNamesWhatWasNotSeen(t *testing.T) {
	g, merges := recoverRig(t)
	cl := g.r.Cfg.Current().Repositories[0].Classes["dead-links"]
	cl.Monitor.Flux = &config.FluxWatch{Source: "flux-system/flux-system", Within: config.Duration{Duration: time.Hour}}
	g.r.Cfg.Current().Repositories[0].Classes["dead-links"] = cl
	if got := g.recover(t, merges); !contains(got, "not seen: Flux") {
		t.Fatalf("%q", got)
	}
}

// A live watch may still post inside the grace day, and a verdict is posted once.
func TestRecoveryWaitsForTheLiveWatchAndPostsOnce(t *testing.T) {
	g, merges := recoverRig(t)
	young := slices.Clone(merges)
	young[0].MergedAt = now.Add(-7*24*time.Hour - time.Hour)
	if got := g.recover(t, young); contains(got, "event=monitor-12") {
		t.Fatalf("recovered inside the grace day: %q", got)
	}
	for range 3 {
		g.recover(t, merges)
		at := g.r.Now().Add(25 * time.Hour)
		g.r.Now = func() time.Time { return at }
	}
	n := 0
	for _, c := range g.f.Comments(12) {
		n += strings.Count(c, "event=monitor-12 ")
	}
	if n != 1 {
		t.Fatalf("%d verdicts posted, want 1: %q", n, g.f.Comments(12))
	}
}

// A failed read posts nothing: an unread window is not a quiet one.
func TestAFailedReadRecoversNothing(t *testing.T) {
	g, merges := recoverRig(t)
	g.f.FailMergedSince(errors.New("502"))
	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err == nil {
		t.Fatal("a failed read was swallowed")
	}
	if contains(g.f.Comments(12), "event=monitor-12") {
		t.Fatalf("%q", g.f.Comments(12))
	}
}

// Follow-ups that stay unreadable are read three times, a day apart, then said to be inconclusive.
func TestUnreadableFollowUpsEndInconclusive(t *testing.T) {
	g, merges := recoverRig(t)
	p := later(20, "Smana", "fix")
	p.MergedAt = now.Add(-8 * 24 * time.Hour)
	g.f.SetMerged(p)
	g.f.FailPullFiles(20, errors.New("502"))
	for day := range 3 {
		at := now.Add(time.Duration(day) * 25 * time.Hour)
		g.r.Now = func() time.Time { return at }
		got := g.recover(t, merges)
		if posted := contains(got, "event=monitor-12 verdict=inconclusive recovered"); posted != (day == 2) {
			t.Fatalf("day %d, posted %v: %q", day, posted, got)
		}
	}
}

// One merge per repository every ten minutes, the oldest first.
func TestRecoveryTakesOneMergeAPassOldestFirst(t *testing.T) {
	var c monitorCache
	at := now.Add(-20 * 24 * time.Hour)
	merges := []evidence.SilentMerge{{Number: 2, MergeCommitOid: "b", MergedAt: at.Add(time.Hour)}, {Number: 1, MergeCommitOid: "a", MergedAt: at},
		{Number: 3, MergedAt: at.Add(-time.Hour)}} // no merge commit read: nothing to look up
	age := 192 * time.Hour
	if s, ok := c.claimRecovery("o/r", merges, now, age); !ok || s.Number != 1 {
		t.Fatalf("%+v %v", s, ok)
	}
	if s, ok := c.claimRecovery("o/r", merges, now.Add(time.Minute), age); ok {
		t.Fatalf("a second merge inside the interval: %+v", s)
	}
	if s, ok := c.claimRecovery("o/r", merges, now.Add(monitorEvery), age); !ok || s.Number != 2 {
		t.Fatalf("%+v %v", s, ok)
	}
	if s, ok := c.claimRecovery("o/r", merges, now.Add(2*monitorEvery), age); ok {
		t.Fatalf("a merge tried today was claimed again: %+v", s)
	}
}

// A live watch's comment, under its Task's own scope and whatever its verdict, is the merge's one.
func TestRecoveryAddsNoSecondVerdict(t *testing.T) {
	g, merges := recoverRig(t)
	live := narrate.MonitorVerdict(&v1alpha1.Task{}, 12, "regression", nil, false, false)
	n := narrate.Narrator{Forge: g.f, Login: g.r.Cfg.Current().FactoryLogin}
	if err := n.PostOnce(t.Context(), 12, "3buqdlot", live); err != nil {
		t.Fatal(err)
	}
	if got := g.recover(t, merges); contains(got, "recovered") {
		t.Fatalf("a second verdict: %q", got)
	}
}

// A Task whose watch has started still posts, however late: recovery leaves it the merge.
func TestRecoveryLeavesAStartedWatchToPost(t *testing.T) {
	for name, posted := range map[string]bool{"still watching": false, "its comment queued": true} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Status.Monitor = &v1alpha1.MonitorStatus{Since: metav1.NewTime(merges[0].MergedAt), Posted: posted}
			})
			if got := g.recover(t, merges); contains(got, "event=monitor-12") {
				t.Fatalf("%q", got)
			}
		})
	}
}

// unlabelled refuses every label write.
type unlabelled struct{ forge.Merger }

func (unlabelled) AddLabels(context.Context, int, ...string) error { return errors.New("502") }

// A follow-up or a regression whose label is not written would read as quiet, or miss the breaker:
// nothing is posted, so the merge is read again.
func TestAFailedLabelWritePostsNothing(t *testing.T) {
	for name, main := range map[string]string{"a follow-up": "SUCCESS", "a regression": "FAILURE"} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			runs := green("SUCCESS").Runs
			runs[0].State, runs[0].Conclusion = main, main
			g.f.SetCommitChecks(mSHA, runs...)
			if main == "SUCCESS" {
				p := later(20, "Smana", "x", FollowUpOfLabel(12))
				p.MergedAt, p.Labels = now.Add(-8*24*time.Hour), nil
				g.f.SetMerged(p)
				g.f.SetPullFiles(20, overlapping)
				g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
			}
			g.r.Merger = unlabelled{g.r.Merger}
			if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err == nil {
				t.Fatal("a failed label write was swallowed")
			}
			if contains(g.f.Comments(12), "event=monitor-12") {
				t.Fatalf("%q", g.f.Comments(12))
			}
		})
	}
}

// A follow-up once labelled takes the merge off the list of those to recover, so its verdict is
// posted at once, whatever else was unread.
func TestAFoundFollowUpIsPostedDespiteAnUnreadOne(t *testing.T) {
	g, merges := recoverRig(t)
	found, unread := later(20, "Smana", "x", FollowUpOfLabel(12)), later(21, "Smana", "fix")
	found.MergedAt, unread.MergedAt = now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour)
	g.f.SetMerged(found, unread)
	g.f.FailPullFiles(21, errors.New("502"))
	if got := g.recover(t, merges); !contains(got, "event=monitor-12 verdict=inconclusive recovered") {
		t.Fatalf("%q", got)
	}
}

// A week too busy for one search is read in halves, with nothing lost or read twice.
func TestABusyWindowIsReadInHalves(t *testing.T) {
	g, _ := recoverRig(t)
	from := now.Add(-168 * time.Hour)
	var all []forge.MergedPull
	for i := range 40 {
		all = append(all, forge.MergedPull{Number: 100 + i, MergedAt: from.Add(time.Duration(i) * 4 * time.Hour)})
	}
	g.f.SetMerged(all...)
	g.f.TruncateMergedOver(7)
	got, err := g.r.mergedBetween(t.Context(), from, now)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]int{}
	for _, p := range got {
		seen[p.Number]++
	}
	if len(got) != 40 || len(seen) != 40 {
		t.Fatalf("%d read, %d distinct, want 40", len(got), len(seen))
	}
}
