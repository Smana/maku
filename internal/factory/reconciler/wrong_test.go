// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

const merger = "ogenki-agent-merger[bot]"

// CS6: a wrong call counts against maxFollowUps for every policy, when a maintainer or the merger
// said it.
func TestAWrongCallPausesAPolicy(t *testing.T) {
	for _, c := range []struct {
		name, actor string
		max         int
		paused      bool
	}{
		{"a maintainer's", "Smana", 1, true},
		{"the merger's", merger, 1, true},
		{"a stranger's", "mallory", 1, false},
		{"below maxFollowUps", "Smana", 2, false},
		{"maxFollowUps 0 counts none on a checked policy", "Smana", 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.Breaker.MaxFollowUps = c.max
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links"), WrongLabel}})
			g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
				forge.LabelEvent{Actor: c.actor, Label: WrongLabel, At: now.Add(-time.Hour)})
			if tk := g.reconcile(t, "3buqdlot", 1); (tk.Status.Reason == "class_paused") != c.paused {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// CS6: the label is untrusted input. Without write access, taken off again, or on a pull request
// outside the policy's merges, it pauses nothing.
func TestAWrongLabelThatDoesNotCount(t *testing.T) {
	merged := []string{AutoMergedLabel("docs-links")}
	for _, c := range []struct {
		name          string
		labels, other []string // of the merge, #9, and of #10, which Maku did not merge
		writes        bool
	}{
		{"a maintainer without write access", append(slices.Clone(merged), WrongLabel), nil, false},
		{"removed again", merged, nil, true},
		{"on a pull request Maku did not merge", merged, []string{WrongLabel}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.Breaker.MaxFollowUps = 1
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { return c.writes, nil }
			g.f.SetChecks(12, green("SUCCESS"))
			for n, labels := range map[int][]string{9: c.labels, 10: c.other} {
				g.f.SetPR(forge.PR{Number: n, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: labels})
				g.f.SetEvents(n, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
					forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-time.Hour)})
			}
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason == "class_paused" {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// wrongRig is a docs-links ledger read from GitHub: #9, merged `age` days ago and labelled
// factory/wrong `report` ago, and one clean merge per entry of clean, in days.
func wrongRig(t *testing.T, window int, age int, report time.Duration, clean ...int) *rig {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.Breaker = config.Breaker{Window: window, MaxReverts: 1, MaxFollowUps: 1, RecoverAfter: min(3, window-1)}
	add := func(n, days int, labels ...string) {
		at := now.Add(-time.Duration(days) * 24 * time.Hour)
		g.f.SetPR(forge.PR{Number: n, State: "MERGED", MergedAt: at, Labels: labels})
	}
	add(9, age, AutoMergedLabel("docs-links"), WrongLabel)
	g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-time.Duration(age) * 24 * time.Hour)},
		forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-report)})
	for i, days := range clean {
		add(20+i, days, AutoMergedLabel("docs-links"))
	}
	return g
}

func pausedNow(t *testing.T, g *rig) (bool, error) {
	cfg := g.r.Cfg.Current()
	return g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links")
}

// CS6: a wrong call counts while its merge is in the window or for 30 days after the report, and
// only clean merges made after the report recover from it.
func TestAWrongCallCountsFromItsReport(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		name        string
		window, age int
		report      time.Duration
		clean       []int
		paused      bool
	}{
		{"clean merges made before the report recover nothing", 10, 20, time.Hour, []int{10, 9, 8}, true},
		{"clean merges made after the report recover", 10, 40, 20 * day, []int{10, 9, 8}, false},
		{"outside the window, reported lately", 2, 40, time.Hour, []int{10, 9}, true},
		{"outside the window, reported 31 days ago", 2, 40, 31 * day, []int{35, 33}, false},
		{"in the window, reported 31 days ago", 10, 40, 31 * day, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := pausedNow(t, wrongRig(t, c.window, c.age, c.report, c.clean...))
			if err != nil || got != c.paused {
				t.Fatal(got, err)
			}
		})
	}
}

// CS6: label events alone decide: the newest addition by a maintainer with write access or the
// merger, unless one of them or the factory removed it since.
func TestOnlyLabelEventsDecide(t *testing.T) {
	ev := func(actor string, ago time.Duration, removed bool) forge.LabelEvent {
		return forge.LabelEvent{Actor: actor, Label: "Factory/Wrong", At: now.Add(-ago), Removed: removed}
	}
	const factory = "ogenki-agent-factory[bot]"
	said := forge.Comment{Author: factory, At: now.Add(-50 * time.Minute), Body: narrate.Marker("pr-9", "wrong-9")}
	for _, c := range []struct {
		name   string
		writes bool
		events []forge.LabelEvent
		paused bool
	}{
		{"announced, access lost since", false, []forge.LabelEvent{ev("Smana", time.Hour, false)}, false},
		{"a stranger's before and after", true, []forge.LabelEvent{ev("mallory", 2*time.Hour, false), ev("Smana", time.Hour, false), ev("mallory", 2*time.Minute, true), ev("mallory", time.Minute, false)}, true},
		{"taken back, then a stranger's", true, []forge.LabelEvent{ev("Smana", time.Hour, false), ev("Smana", 2*time.Minute, true), ev("mallory", time.Minute, false)}, false},
		{"removed by Maku, then a stranger's", true, []forge.LabelEvent{ev("Smana", time.Hour, false), ev(factory, 2*time.Minute, true), ev("mallory", time.Minute, false)}, false},
		{"taken back by a maintainer who lost access since, then a stranger's", true, []forge.LabelEvent{ev("Smana", 10*time.Hour, false), ev("bob", 5*time.Hour, true), ev("mallory", 2*time.Hour, false)}, false},
		{"a stranger's removal that stood three hours", true, []forge.LabelEvent{ev("Smana", 10*time.Hour, false), ev("mallory", 5*time.Hour, true), ev("mallory", 2*time.Hour, false)}, false},
		{"put back by Maku", true, []forge.LabelEvent{ev("Smana", time.Hour, false), ev("mallory", 2*time.Minute, true), ev(factory, time.Minute, false)}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := wrongRig(t, 10, 2, time.Hour)
			rc := &g.r.Cfg.Current().Repositories[0]
			rc.Maintainers = append(rc.Maintainers, "bob")
			g.r.CanWrite = func(_ context.Context, _, who string) (bool, error) { return c.writes && who != "bob", nil }
			g.f.SetEvents(9, append([]forge.LabelEvent{{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)}}, c.events...)...)
			g.f.SetComments(9, said)
			if got, err := pausedNow(t, g); err != nil || got != c.paused {
				t.Fatal(got, err)
			}
		})
	}
}

type brokenHistory struct{ TaskForge }

func (brokenHistory) LabelHistory(context.Context, int, string) ([]forge.LabelEvent, error) {
	return nil, errors.New("502")
}

// CS6: unreadable is never "not wrong", and never hands the task off for good: the pass retries.
func TestAnUnreadableWrongCallIsRetried(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(*rig)
		says   string
	}{
		"truncated events": {func(g *rig) { g.f.SetEventsTruncated(9) }, "#9"},
		"an empty history": {func(g *rig) { g.f.SetEvents(9) }, "#9"},
		"too many pages":   {func(g *rig) { g.f.FailLabelReadsFor(WrongLabel, forge.ErrPagesTruncated) }, "pages"},
		"a refused read":   {func(g *rig) { g.r.Forge = brokenHistory{g.r.Forge} }, "502"},
		"a refused write check": {func(g *rig) {
			g.r.CanWrite = func(_ context.Context, _, _ string) (bool, error) { return false, errors.New("502") }
		}, "502"},
	} {
		t.Run(name, func(t *testing.T) {
			g := wrongRig(t, 10, 2, time.Hour)
			// The ledger is cached before the read breaks: what fails is the wrong calls'.
			cfg := g.r.Cfg.Current()
			if _, err := g.r.githubLedger(t.Context(), &cfg.Repositories[0]); err != nil {
				t.Fatal(err)
			}
			c.break_(g)
			_, err := pausedNow(t, g)
			if err == nil || errors.Is(err, errLedgerTruncated) || !strings.Contains(err.Error(), c.says) {
				t.Fatal(err)
			}
		})
	}
}

// CS6: the listing is filtered on the label, so truncated labels hide nothing.
func TestTruncatedLabelsStillCount(t *testing.T) {
	g := wrongRig(t, 10, 2, time.Hour)
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), LabelsTruncated: true, Labels: []string{AutoMergedLabel("docs-links"), WrongLabel}})
	g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
		forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-time.Hour)})
	if got, err := pausedNow(t, g); err != nil || !got {
		t.Fatal(got, err)
	}
}

// CS6: a merge outside the window whose pull request nobody touched for 30 days cannot hold a
// report that counts, so its history is not read.
func TestAnOldCallIsNotRead(t *testing.T) {
	for name, c := range map[string]struct {
		window, days int
		read         bool
	}{
		"outside the window, untouched": {2, 31, false},
		"outside the window, touched":   {2, 1, true},
		"in the window, untouched":      {10, 31, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := wrongRig(t, c.window, 40, 31*24*time.Hour, 10, 9)
			g.f.SetUpdatedAt(9, now.Add(-time.Duration(c.days)*24*time.Hour))
			cfg := g.r.Cfg.Current()
			if _, err := g.r.githubLedger(t.Context(), &cfg.Repositories[0]); err != nil {
				t.Fatal(err)
			}
			g.f.SetEventsTruncated(9) // any read of the history fails
			if _, err := pausedNow(t, g); (err != nil) != c.read {
				t.Fatal(err)
			}
		})
	}
}

type countedHistory struct {
	TaskForge
	n *int
}

func (f countedHistory) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	if label == WrongLabel { // the ledger reads the other labels' histories too
		*f.n++
	}
	return f.TaskForge.LabelHistory(ctx, n, label)
}

// CS6: GitHub is read once a minute per repository, write access on every read, and a history that
// ends with a removal is never kept.
func TestTheWrongCallsAreReadOnceAMinute(t *testing.T) {
	for name, removed := range map[string]bool{"standing": false, "a history ending with a removal": true} {
		t.Run(name, func(t *testing.T) {
			g := wrongRig(t, 10, 2, time.Hour)
			if removed {
				g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
					forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now.Add(-time.Hour)},
					forge.LabelEvent{Actor: "mallory", Label: WrongLabel, At: now.Add(-time.Minute), Removed: true})
			}
			histories, checks := 0, 0
			g.r.Forge = countedHistory{g.r.Forge, &histories}
			g.r.CanWrite = func(context.Context, string, string) (bool, error) { checks++; return true, nil }
			lists := func() (n int) {
				for _, l := range g.f.LabelReads() {
					if l == WrongLabel {
						n++
					}
				}
				return n
			}
			for i := range 20 { // twenty waiting pull requests
				g.r.Now = func() time.Time { return now.Add(time.Duration(i) * 2 * time.Second) }
				if got, err := pausedNow(t, g); err != nil || !got {
					t.Fatal(got, err)
				}
			}
			want := 1
			if removed {
				want = 20
			}
			if lists() != 1 || histories != want || checks < 20 {
				t.Fatalf("%d lists, %d histories, %d write checks", lists(), histories, checks)
			}
			g.r.Now = func() time.Time { return now.Add(2 * time.Minute) }
			if _, err := pausedNow(t, g); err != nil || lists() != 2 {
				t.Fatal(lists(), err)
			}
		})
	}
}

// CS6: the wrong calls are read fresh just before a merge is armed.
func TestAReportMadeDuringTheDecisionStopsTheMerge(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.Breaker.MaxFollowUps = 1
	g.f.SetChecks(12, green("SUCCESS"))
	merged := forge.PR{Number: 9, State: "MERGED", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}}
	g.f.SetPR(merged)
	g.r.Forge = &pullRequestRace{TaskForge: g.f, store: g.f.SetPR, mutate: func(*forge.PR) {
		merged.Labels = append(merged.Labels, WrongLabel)
		g.f.SetPR(merged)
		g.f.SetEvents(9, forge.LabelEvent{Actor: merger, Label: AutoMergedLabel("docs-links"), At: now.Add(-48 * time.Hour)},
			forge.LabelEvent{Actor: "Smana", Label: WrongLabel, At: now})
	}}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "class_paused" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s armed=%v", tk.Status.Phase, tk.Status.Reason, g.f.Armed())
	}
}
