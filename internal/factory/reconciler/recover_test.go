// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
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
		"GitHub gave up on a check":         {"STALE", nil, "inconclusive"},
	} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			g.f.SetCommitChecks(mSHA)
			if c.main != "" {
				runs := green("SUCCESS").Runs
				runs[0].State, runs[0].Conclusion = c.main, c.main
				if c.main == "STALE" {
					runs[0].State = "FAILURE" // what the forge makes of it
				}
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

// A Task whose watch can still post keeps its merge: its comment is queued, or its watch is due
// and at most three days late. Anything else would leave the merge without a verdict for ever.
func TestRecoveryDefersOnlyToAWatchThatCanStillPost(t *testing.T) {
	queued := []v1alpha1.Narration{{Key: "monitor-12 verdict=healthy", Number: 12}}
	for name, c := range map[string]struct {
		posted bool
		outbox []v1alpha1.Narration
		late   time.Duration
		defers bool
	}{
		"still watching":                  {defers: true},
		"its comment queued":              {posted: true, outbox: queued, late: 30 * 24 * time.Hour, defers: true},
		"its comment dropped":             {posted: true},
		"watching for more than 3 days":   {late: time.Hour},
		"only the control copy is queued": {posted: true, outbox: []v1alpha1.Narration{{Key: "monitor-12 control verdict=regression", Number: 3}}},
	} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Status.Monitor = &v1alpha1.MonitorStatus{Since: metav1.NewTime(merges[0].MergedAt), Posted: c.posted}
				tk.Status.Outbox = c.outbox
			})
			g.r.Now = func() time.Time { return now.Add(c.late) }
			if got := g.recover(t, merges); contains(got, "event=monitor-12") == c.defers {
				t.Fatalf("deferred %v, want %v: %q", !c.defers, c.defers, got)
			}
		})
	}
}

func TestADeferredMergeIsLoggedOnce(t *testing.T) {
	g, merges := recoverRig(t)
	var log bytes.Buffer
	g.r.Log = slog.New(slog.NewTextHandler(&log, nil))
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Status.Outbox = []v1alpha1.Narration{{Key: "monitor-12 verdict=healthy", Number: 12}}
	})
	for day := range 3 {
		g.r.Now = func() time.Time { return now.Add(time.Duration(day) * 25 * time.Hour) }
		g.recover(t, merges)
	}
	if n := strings.Count(log.String(), "left to its task"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, log.String())
	}
}

// ledgered labels PR 12 as the class's merge and lets the breaker trust the merger's labels on it.
func (g *rig) ledgered(t *testing.T) *config.Repository {
	t.Helper()
	rc := g.r.Cfg.Current().RepositoryFor("Smana/cloud-native-ref")
	if err := g.f.AddLabels(t.Context(), 12, MergedLabel("dead-links")); err != nil {
		t.Fatal(err)
	}
	g.f.SetEvents(12, forge.LabelEvent{Label: MergedLabel("dead-links"), Actor: rc.Merge.MergerLogin})
	return rc
}

func (g *rig) paused(t *testing.T, rc *config.Repository) bool {
	t.Helper()
	p, err := g.r.paused(t.Context(), g.r.Cfg.Current(), rc, "dead-links")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The ledger is read once per process, and a recovered merge has no Task that tells the breaker.
func TestARecoveredRegressionReachesTheBreakerAtOnce(t *testing.T) {
	g, merges := recoverRig(t)
	rc := g.ledgered(t)
	if g.paused(t, rc) {
		t.Fatal("paused before any bad outcome")
	}
	g.f.SetCommitChecks(mSHA, forge.Check{Name: green("SUCCESS").Runs[0].Name, State: "FAILURE", Conclusion: "FAILURE"})
	got := g.recover(t, merges)
	g.f.SetEvents(12, forge.LabelEvent{Label: MergedLabel("dead-links"), Actor: rc.Merge.MergerLogin}, // as GitHub records the label it added
		forge.LabelEvent{Label: RegressionLabel, Actor: rc.Merge.MergerLogin})
	if !contains(got, "It counts toward the breaker while this merge is among the policy's last 10; nothing is reverted.") {
		t.Fatalf("%q", got)
	}
	if !g.paused(t, rc) {
		t.Fatal("the breaker did not read the ledger again")
	}
}

// droppedOnce drops the ledger while a read of it is under way.
type droppedOnce struct {
	forge.Merger
	drop func()
	done *bool
}

func (d droppedOnce) PullsWithLabel(ctx context.Context, label string) ([]forge.LabelledPull, error) {
	out, err := d.Merger.PullsWithLabel(ctx, label)
	if !*d.done {
		*d.done = true
		d.drop()
	}
	return out, err
}

func TestALedgerReadOverlappingADropIsNotKept(t *testing.T) {
	g := monitorRig(t)
	rc := g.ledgered(t)
	g.r.Merger = droppedOnce{g.r.Merger, func() { g.r.ledger.drop(rc.Name) }, new(bool)}
	g.paused(t, rc)
	n := 0
	for _, l := range g.f.LabelReads() {
		if l == RegressionLabel {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%d reads of the regression label, want the stale one and another", n)
	}
}

// A recovered verdict is history: it has its own counter, on its repository, and leaves the live
// verdict counter, which alerts, and the follow_up outcome alone.
func TestARecoveredVerdictIsCountedApart(t *testing.T) {
	g, merges := recoverRig(t)
	p := later(20, "Smana", "fix")
	p.MergedAt = now.Add(-8 * 24 * time.Hour)
	g.f.SetMerged(p)
	g.f.SetPullFiles(20, overlapping)
	g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
	got := g.recover(t, merges)
	if !contains(got, "A later pull request changed the same lines") || contains(got, "follow-up fixes") {
		t.Fatalf("%q", got)
	}
	if !g.metrics.has("recovered dead-links healthy Smana/cloud-native-ref") || g.metrics.has("monitor dead-links healthy") ||
		g.metrics.has("pr dead-links follow_up") {
		t.Fatalf("%v", g.metrics.recorded)
	}
}

// A merge counted a wrong call is never headed "quiet", whether this read found the later pull
// request or only the evidence knows its label (one merged after the window).
func TestARecoveredVerdictSaysWhenTheMergeWasChangedAgain(t *testing.T) {
	const rest = " If a policy merged it alone, Maku counts a wrong call against that policy. Nobody judged whether the later change was a fix. Nothing is reverted."
	found := "A later pull request changed the same lines, or is labelled a follow-up of this one: #20."
	for name, c := range map[string]struct {
		main              string
		later, followed   bool
		unread            bool
		headline, has     string
		verdict, followUp string
	}{
		"found, green":       {main: "SUCCESS", later: true, headline: "changed again later", has: found + rest, verdict: "healthy", followUp: "follow_ups=1"},
		"found, unread":      {main: "SUCCESS", later: true, unread: true, headline: "changed again later", has: found + rest, verdict: "inconclusive", followUp: "follow_ups=1"},
		"labelled elsewhere": {main: "SUCCESS", followed: true, headline: "changed again later", has: "A later pull request is labelled a follow-up of this one." + rest, verdict: "healthy"},
		"found, red":         {main: "FAILURE", later: true, headline: "regression", has: "It counts toward the breaker", verdict: "regression", followUp: "follow_ups=1"},
		"nothing later":      {main: "SUCCESS", headline: "quiet", verdict: "healthy", followUp: "follow_ups=0"},
	} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			runs := green("SUCCESS").Runs
			runs[0].State, runs[0].Conclusion = c.main, c.main
			g.f.SetCommitChecks(mSHA, runs...)
			var pulls []forge.MergedPull
			if c.later {
				p := later(20, "Smana", "fix")
				p.MergedAt = now.Add(-8 * 24 * time.Hour)
				pulls = append(pulls, p)
				g.f.SetPullFiles(20, overlapping)
				g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
			}
			if c.unread {
				p := later(21, "Smana", "fix")
				p.MergedAt = now.Add(-8 * 24 * time.Hour)
				pulls = append(pulls, p)
				g.f.FailPullFiles(21, errors.New("502"))
			}
			g.f.SetMerged(pulls...)
			merges[0].Followed = c.followed
			got := g.recover(t, merges)
			if len(got) != 1 {
				t.Fatalf("%q", got)
			}
			body := got[0]
			for _, want := range []string{"**" + c.headline + "**", c.has, c.followUp, "event=monitor-12 verdict=" + c.verdict + " recovered"} {
				if !strings.Contains(body, want) {
					t.Errorf("want %q in %q", want, body)
				}
			}
			if strings.Contains(body, "not part of this verdict") != (c.headline == "regression") || (c.followed && strings.Contains(body, "follow_ups=0")) {
				t.Errorf("%q", body)
			}
		})
	}
}

// halfLabelled writes the follow-up's label and refuses the merge's own.
type halfLabelled struct{ forge.Merger }

func (h halfLabelled) AddLabels(ctx context.Context, n int, labels ...string) error {
	if n == 12 {
		return errors.New("502")
	}
	return h.Merger.AddLabels(ctx, n, labels...)
}

func TestAHalfWrittenLabellingStillReachesTheBreaker(t *testing.T) {
	g, merges := recoverRig(t)
	rc := g.ledgered(t)
	g.paused(t, rc)
	g.f.SetCommitChecks(mSHA, forge.Check{Name: green("SUCCESS").Runs[0].Name, State: "FAILURE", Conclusion: "FAILURE"})
	p := later(20, "Smana", "fix")
	p.MergedAt = now.Add(-8 * 24 * time.Hour)
	g.f.SetMerged(p)
	g.f.SetPullFiles(20, overlapping)
	g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
	g.r.Merger = halfLabelled{g.r.Merger}
	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err == nil {
		t.Fatal("a failed label write was swallowed")
	}
	if g.r.ledger.byRepo[rc.Name] != nil {
		t.Fatal("the breaker still holds the ledger read before the follow-up's label")
	}
}

// writes notes whether a label or a comment was written under a deadline of Recover's own.
type writes struct {
	forge.Merger
	TaskForge
	limited *[]string
}

func (w writes) AddLabels(ctx context.Context, n int, labels ...string) error {
	if _, ok := ctx.Deadline(); ok && n == 12 {
		*w.limited = append(*w.limited, "label")
	}
	return w.Merger.AddLabels(ctx, n, labels...)
}

func (w writes) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	return w.Merger.LabelHistory(ctx, n, label)
}

func (w writes) PullFiles(ctx context.Context, n int) ([]forge.FilePatch, error) {
	return w.Merger.PullFiles(ctx, n)
}

func (w writes) RemoveLabel(ctx context.Context, n int, label string) error {
	return w.Merger.RemoveLabel(ctx, n, label)
}

func (w writes) Comment(ctx context.Context, n int, body string) error {
	if _, ok := ctx.Deadline(); ok {
		*w.limited = append(*w.limited, "comment")
	}
	return w.TaskForge.Comment(ctx, n, body)
}

// The limit is on the reads: a slow one must not leave a labelled merge without its comment.
func TestTheTimeLimitDoesNotCoverTheWrites(t *testing.T) {
	g, merges := recoverRig(t)
	g.f.SetCommitChecks(mSHA, forge.Check{Name: green("SUCCESS").Runs[0].Name, State: "FAILURE", Conclusion: "FAILURE"})
	var limited []string
	w := writes{g.r.Merger, g.r.Forge, &limited}
	g.r.Merger, g.r.Forge = w, w
	g.recover(t, merges)
	if len(limited) != 0 {
		t.Fatalf("written under the reads' deadline: %v", limited)
	}
}

func TestARecoveredCommentSaysWhoDecidedTheMerge(t *testing.T) {
	for name, c := range map[string]struct {
		approved bool
		want     string
	}{
		"a maintainer's approval": {true, "#12 (merged on a maintainer's approval, counted under `dead-links`):"},
		"a policy":                {false, "#12 (`dead-links`):"},
	} {
		t.Run(name, func(t *testing.T) {
			g, merges := recoverRig(t)
			merges[0].Approved = c.approved
			if got := g.recover(t, merges); !contains(got, c.want) {
				t.Fatalf("want %q in %q", c.want, got)
			}
		})
	}
}

// labels counts every label write.
type labels struct {
	forge.Merger
	n *int
}

func (l labels) AddLabels(ctx context.Context, n int, ls ...string) error {
	*l.n++
	return l.Merger.AddLabels(ctx, n, ls...)
}

// The evidence can stay stale for days: a merge already given its verdict is not read again, so it is
// counted once and a label a maintainer removed stays removed.
func TestAStaleListDoesNotRecoverAMergeTwice(t *testing.T) {
	g, merges := recoverRig(t)
	g.f.SetCommitChecks(mSHA, forge.Check{Name: green("SUCCESS").Runs[0].Name, State: "FAILURE", Conclusion: "FAILURE"})
	writes := 0
	g.r.Merger = labels{g.r.Merger, &writes}
	for day := range 10 {
		g.r.Now = func() time.Time { return now.Add(time.Duration(day) * 25 * time.Hour) }
		g.recover(t, merges)
	}
	counted := 0
	for _, m := range g.metrics.recorded {
		if strings.HasPrefix(m, "recovered ") {
			counted++
		}
	}
	if writes != 1 || counted != 1 {
		t.Fatalf("%d label writes and %d counts, want 1 and 1", writes, counted)
	}
}

// uncommented refuses every comment.
type uncommented struct{ TaskForge }

func (uncommented) Comment(context.Context, int, string) error { return errors.New("502") }

// The labels are written before the comment, so the merge is then known bad, and still owed it. The
// next pass posts once, and says regression even if main's checks now read green.
func TestAFailedCommentIsPostedByTheNextPass(t *testing.T) {
	g, merges := recoverRig(t)
	runs := green("SUCCESS").Runs
	g.f.SetCommitChecks(mSHA, forge.Check{Name: runs[0].Name, State: "FAILURE", Conclusion: "FAILURE"})
	forgeWas := g.r.Forge
	g.r.Forge = uncommented{forgeWas}
	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err == nil {
		t.Fatal("a failed comment was swallowed")
	}
	g.r.Forge = forgeWas
	g.f.SetCommitChecks(mSHA, runs...)
	merges[0].Regressed = slices.Contains(g.f.Added(12), RegressionLabel) // what the evidence now reads
	for day := 1; day < 3; day++ {
		g.r.Now = func() time.Time { return now.Add(time.Duration(day) * 25 * time.Hour) }
		g.recover(t, merges)
	}
	got := g.f.Comments(12)
	if len(got) != 1 || !strings.Contains(got[0], "verdict=regression recovered") || !strings.Contains(got[0], "labelled "+RegressionLabel) {
		t.Fatalf("%q", got)
	}
}

// deadlined notes whether a read had a deadline.
type deadlined struct {
	forge.Merger
	had *bool
}

func (d deadlined) CommitChecks(ctx context.Context, sha string) ([]forge.Check, error) {
	_, *d.had = ctx.Deadline()
	return d.Merger.CommitChecks(ctx, sha)
}

// A slow GitHub must not delay the other repositories' evidence, and nothing read for an old merge
// outlives the longest window.
func TestARecoveryIsBoundedInTimeAndCache(t *testing.T) {
	g, merges := recoverRig(t)
	had := false
	g.r.Merger = deadlined{g.r.Merger, &had}
	p := later(20, "Smana", "fix")
	p.MergedAt = now.Add(-8 * 24 * time.Hour)
	g.f.SetMerged(p)
	g.f.SetPullFiles(20, overlapping)
	g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
	g.recover(t, merges)
	if !had {
		t.Fatal("no deadline")
	}
	if len(g.r.mon.files) != 0 || len(g.r.mon.blame) != 0 {
		t.Fatalf("kept %d files and %d blames of pull requests older than the window", len(g.r.mon.files), len(g.r.mon.blame))
	}
}

// What was tried for a merge no longer handed over is forgotten.
func TestForgottenRecoveries(t *testing.T) {
	var c monitorCache
	age := 192 * time.Hour
	old := []evidence.SilentMerge{{Number: 1, MergeCommitOid: "a", MergedAt: now.Add(-20 * 24 * time.Hour)}}
	c.claimRecovery("o/r", old, now, age)
	c.claimRecovery("o/r", nil, now.Add(8*24*time.Hour), age)
	if len(c.recovered) != 0 {
		t.Fatalf("%+v", c.recovered)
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

// A follow-up found makes the merge a wrong call whatever else was unread, so its verdict is posted
// at once.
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
