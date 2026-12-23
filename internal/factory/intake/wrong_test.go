// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/killswitch"
	"github.com/Smana/maku/internal/factory/narrate"
)

// CS6: factory/wrong on a merge, a maintainer's or the merger's, is said once on the pull request and
// once on the control issue, and stays. A stranger's, and one on a pull request that neither merged
// nor was audited, comes off.
func TestAWrongCallIsSaidOnce(t *testing.T) {
	const merger, control = "ogenki-agent-merger[bot]", 3
	for name, tc := range map[string]struct {
		actor, state string
		labels       []string
		says         string // on the pull request, "" for nothing
		control      bool   // said on the control issue too
		off          bool
	}{
		"a maintainer's":              {"Smana", "MERGED", []string{"factory/auto-merged:docs"}, "Wrong call on `docs`: #12, reported by a maintainer 12 days after the merge.", true, false},
		"on a merge of no policy":     {"Smana", "MERGED", nil, "No current policy made this merge, so nothing is counted", false, false},
		"the merger's, for an audit":  {merger, "CLOSED", []string{"factory/audit:docs"}, "Wrong call on `docs`: #12. Maku asked a maintainer about it", true, false},
		"a stranger's":                {"mallory", "MERGED", []string{"factory/auto-merged:docs"}, "", false, true},
		"on an open pull request":     {"Smana", "OPEN", []string{"factory/audit:docs"}, "once it has merged", false, true},
		"closed without having asked": {"Smana", "CLOSED", nil, "", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetPR(forge.PR{Number: 12, State: tc.state, MergedAt: t0.AddDate(0, 0, -12), Labels: append(tc.labels, LabelWrong)})
			f.SetEvents(12, append(policyEvents(tc.labels), forge.LabelEvent{Actor: tc.actor, Label: LabelWrong, At: t0})...)
			f.SetIssue(forge.Issue{Number: control, Title: "Control"})
			p, _ := poller(t, f)
			cfg := docsPolicy(p, 1)
			cfg.Control = config.Control{Repository: "Smana/cloud-native-ref", Issue: control}
			for range 2 {
				f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
				if err := p.Poll(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if off := slices.Contains(f.Removed(12), LabelWrong); off != tc.off {
				t.Fatalf("removed %v", f.Removed(12))
			}
			want := map[int]string{12: tc.says, control: ""}
			if tc.control {
				want[control] = tc.says
			}
			for n, says := range want {
				got := f.Comments(n)
				if says == "" && len(got) != 0 || says != "" && (len(got) != 1 || !strings.Contains(got[0], says)) {
					t.Fatalf("#%d says %q, want %q", n, got, says)
				}
			}
		})
	}
}

// CS6: a maintainer without write access has the label taken off, and a label taken off again is
// not listed: neither says anything.
func TestAWrongLabelThatDoesNotCountSaysNothing(t *testing.T) {
	for name, listed := range map[string]bool{"a maintainer without write access": true, "removed again": false} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: t0, Labels: []string{"factory/auto-merged:docs"}})
			f.SetIssue(forge.Issue{Number: wrongControl, Title: "Control"})
			f.SetEvents(12, forge.LabelEvent{Actor: "Smana", Label: LabelWrong, At: t0})
			if listed {
				f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
			}
			p, _ := poller(t, f)
			docsPolicy(p, 1)
			p.CanWrite = func(context.Context, string) (bool, error) { return false, nil }
			if err := p.Poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := f.Comments(12); len(got) != 0 {
				t.Fatalf("says %q", got)
			}
			if off := slices.Contains(f.Removed(12), LabelWrong); off != listed {
				t.Fatalf("removed %v", f.Removed(12))
			}
		})
	}
}

const (
	wrongMerger  = "ogenki-agent-merger[bot]"
	wrongControl = 3
)

func docsPolicy(p *IssuePoller, maxFollowUps int) *config.Config {
	cfg := p.Cfg.Current()
	cfg.Repositories[0].Classes = map[string]config.Class{"docs": {Live: true}}
	cfg.Repositories[0].Merge.MergerLogin = wrongMerger
	cfg.Repositories[0].Merge.Breaker = config.Breaker{Window: 10, MaxReverts: 1, MaxFollowUps: maxFollowUps}
	cfg.Control = config.Control{Repository: "Smana/cloud-native-ref", Issue: wrongControl}
	return cfg
}

func policyEvents(labels []string) (evs []forge.LabelEvent) {
	for _, l := range labels {
		evs = append(evs, forge.LabelEvent{Actor: wrongMerger, Label: l, At: t0.AddDate(0, 0, -12)})
	}
	return evs
}

// wrongCalled is #12, a docs merge a maintainer labelled, and a poller that has not polled.
func wrongCalled(t *testing.T) (*forgetest.Fake, *IssuePoller) {
	f := forgetest.NewFake()
	now := t0
	f.Now = func() time.Time { now = now.Add(time.Minute); return now }
	f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: t0.AddDate(0, 0, -12), Labels: []string{"factory/auto-merged:docs", LabelWrong}})
	f.SetIssue(forge.Issue{Number: wrongControl, Title: "Control"})
	f.SetEvents(12, append(policyEvents([]string{"factory/auto-merged:docs"}), wrongEvent("Smana", 0, false))...)
	f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
	p, _ := poller(t, f)
	docsPolicy(p, 1)
	return f, p
}

func wrongEvent(actor string, minutes int, removed bool) forge.LabelEvent {
	return forge.LabelEvent{Actor: actor, Label: LabelWrong, At: t0.Add(time.Duration(minutes) * time.Minute), Removed: removed}
}

func restarted(t *testing.T, f *forgetest.Fake) *IssuePoller {
	p, _ := poller(t, f)
	docsPolicy(p, 1)
	return p
}

func polls(t *testing.T, p *IssuePoller, n int) {
	t.Helper()
	for range n {
		if err := p.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func says(t *testing.T, f *forgetest.Fake, n, want int) {
	t.Helper()
	if got := f.Comments(n); len(got) != want {
		t.Fatalf("#%d says %q, want %d", n, got, want)
	}
}

// history appends events to #12's and lists or unlists the label.
func history(f *forgetest.Fake, listed bool, evs ...forge.LabelEvent) {
	f.SetEvents(12, append(append(policyEvents([]string{"factory/auto-merged:docs"}), wrongEvent("Smana", 0, false)), evs...)...)
	if listed {
		f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
	} else {
		f.SetLabeled(LabelWrong)
	}
}

// CS6: a maintainer takes a call back by removing the label, and a second report is said again.
func TestATakenBackCallIsAnnouncedAgain(t *testing.T) {
	f, p := wrongCalled(t)
	polls(t, p, 1)
	history(f, false, wrongEvent("Smana", 30, true))
	polls(t, p, 1)
	if len(f.Added(12)) != 0 {
		t.Fatalf("put back: %v", f.Added(12))
	}
	f.Now = func() time.Time { return t0.Add(time.Hour) }
	history(f, true, wrongEvent("Smana", 30, true), wrongEvent("Smana", 45, false))
	polls(t, p, 2)
	says(t, f, 12, 2)
	says(t, f, wrongControl, 2)
}

// CS6: anybody else's removal of an announced call is undone within the hour, at most once an hour,
// and said once per call.
func TestAStrangersRemovalIsUndone(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	f, p := wrongCalled(t)
	at := func(minutes int) { p.Now = func() time.Time { return t0.Add(time.Duration(minutes) * time.Minute) } }
	polls(t, p, 1)
	first := []forge.LabelEvent{wrongEvent("mallory", 30, true)}
	history(f, false, first...)
	at(40)
	polls(t, p, 1)
	second := append(slices.Clone(first), wrongEvent(factory, 40, false), wrongEvent("mallory", 50, true))
	history(f, false, second...)
	at(55)
	polls(t, p, 1)
	if len(f.Added(12)) != 1 {
		t.Fatalf("twice within the hour: %v", f.Added(12))
	}
	at(101)
	polls(t, p, 1)
	if len(f.Added(12)) != 2 {
		t.Fatalf("added %v", f.Added(12))
	}
	says(t, f, 12, 2)
	if got := f.Comments(12)[1]; !strings.Contains(got, "removed by someone who may not take it back") {
		t.Fatal(got)
	}
}

// CS6: a removal older than an hour, of a call nobody announced, or of one that no longer stands,
// is left as it is.
func TestARemovalThatStands(t *testing.T) {
	for name, breaks := range map[string]func(*forgetest.Fake, *IssuePoller){
		"two hours old": func(_ *forgetest.Fake, p *IssuePoller) { p.Now = func() time.Time { return t0.Add(151 * time.Minute) } },
		"an edited announcement": func(f *forgetest.Fake, _ *IssuePoller) {
			f.SetComments(12, forge.Comment{Author: "ogenki-agent-factory[bot]", Body: narrate.Marker("pr-12", "wrong-12"), Edited: true})
		},
		"its author lost write access": func(_ *forgetest.Fake, p *IssuePoller) {
			p.CanWrite = func(context.Context, string) (bool, error) { return false, nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := wrongCalled(t)
			polls(t, p, 1)
			history(f, false, wrongEvent("mallory", 30, true))
			p.Now = func() time.Time { return t0.Add(40 * time.Minute) }
			breaks(f, p)
			polls(t, p, 2)
			if len(f.Added(12)) != 0 {
				t.Fatalf("added %v", f.Added(12))
			}
		})
	}
}

// CS6: a call that does not stand comes off, an edited announcement or not; so does the label a
// stranger puts after Maku removed a maintainer's from the open pull request.
func TestACallThatDoesNotStandComesOff(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	for name, tc := range map[string]struct {
		events  []forge.LabelEvent
		writes  bool
		comment []forge.Comment
	}{
		"access lost, never announced": {[]forge.LabelEvent{wrongEvent("Smana", 0, false)}, false, nil},
		"access lost, announcement edited": {[]forge.LabelEvent{wrongEvent("Smana", 0, false)}, false,
			[]forge.Comment{{Author: factory, Body: narrate.Marker("pr-12", "wrong-12"), Edited: true}}},
		"removed by Maku while open": {[]forge.LabelEvent{wrongEvent("Smana", 0, false), wrongEvent(factory, 1, true), wrongEvent("mallory", 9, false)}, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := wrongCalled(t)
			p.CanWrite = func(context.Context, string) (bool, error) { return tc.writes, nil }
			f.SetEvents(12, tc.events...)
			f.SetComments(12, tc.comment...)
			polls(t, p, 1)
			if !slices.Contains(f.Removed(12), LabelWrong) {
				t.Fatal("the label stays")
			}
		})
	}
}

// CS6: an acknowledged call is never taken off, and a restart repeats nothing; a half-done post is
// completed without a second control comment.
func TestAWrongCallSurvivesARestart(t *testing.T) {
	f, p := wrongCalled(t)
	polls(t, p, 1)
	p = restarted(t, f)
	p.CanWrite = func(context.Context, string) (bool, error) { return false, nil }
	polls(t, p, 1)
	history(f, true, wrongEvent("mallory", 30, false))
	polls(t, restarted(t, f), 1)
	if len(f.Removed(12)) != 0 {
		t.Fatalf("removed %v", f.Removed(12))
	}
	says(t, f, 12, 1)
	says(t, f, wrongControl, 1)
	f.SetComments(12)
	polls(t, restarted(t, f), 1)
	says(t, f, 12, 1)
	says(t, f, wrongControl, 1)
}

type brokenHistory struct{ *forgetest.Fake }

func (brokenHistory) LabelHistory(context.Context, int, string) ([]forge.LabelEvent, error) {
	return nil, errors.New("502")
}

type tooManyPages struct{ *forgetest.Fake }

func (f tooManyPages) Labeled(ctx context.Context, label string) ([]forge.Item, error) {
	if label == LabelWrong {
		return nil, forge.ErrPagesTruncated
	}
	return f.Fake.Labeled(ctx, label)
}

func (brokenHistory) LabelEvents(context.Context, int, string) ([]forge.LabelEvent, error) {
	return nil, errors.New("502")
}

// CS6: a refused or cut read is a failed poll, and takes nothing off.
func TestAWrongCallThatCannotBeReadFailsThePoll(t *testing.T) {
	for name, breaks := range map[string]func(*forgetest.Fake, *IssuePoller){
		"502":   func(f *forgetest.Fake, p *IssuePoller) { p.Forge = brokenHistory{f} },
		"cap":   func(f *forgetest.Fake, _ *IssuePoller) { f.SetEventsTruncated(12) },
		"pages": func(f *forgetest.Fake, p *IssuePoller) { p.Forge = tooManyPages{f} },
		"write check": func(_ *forgetest.Fake, p *IssuePoller) {
			p.CanWrite = func(context.Context, string) (bool, error) { return false, errors.New("write check 502") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := wrongCalled(t)
			breaks(f, p)
			if err := p.Poll(t.Context()); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatal(err)
			}
			says(t, f, 12, 0)
			if len(f.Removed(12)) != 0 {
				t.Fatalf("removed %v", f.Removed(12))
			}
		})
	}
}

// CS4: the merger's label events say a closed pull request was an audit. A stranger who takes the label
// off, or puts it back, does not have the wrong call taken off with it; nor does one who puts it on a
// pull request nobody was asked about make a call count.
func TestAnAuditIsKnownByItsEvents(t *testing.T) {
	const audit = "factory/audit:docs"
	ev := func(by string, day int, removed bool) forge.LabelEvent {
		return forge.LabelEvent{Actor: by, Label: audit, At: t0.AddDate(0, 0, day), Removed: removed}
	}
	for name, tc := range map[string]struct {
		labels  []string
		events  []forge.LabelEvent
		audited bool
	}{
		"its label taken off by a stranger":      {nil, []forge.LabelEvent{ev(wrongMerger, -3, false), ev("mallory", -1, true)}, true},
		"its label put back by a stranger":       {[]string{audit}, []forge.LabelEvent{ev(wrongMerger, -3, false), ev("mallory", -2, true), ev("mallory", -1, false)}, true},
		"a maintainer's":                         {[]string{audit}, []forge.LabelEvent{ev("Smana", -3, false)}, true},
		"a maintainer's, put back by a stranger": {[]string{audit}, []forge.LabelEvent{ev("Smana", -3, false), ev("mallory", -2, true), ev("mallory", -1, false)}, true},
		"a stranger's":                           {[]string{audit}, []forge.LabelEvent{ev("mallory", -3, false)}, false},
		"of a policy the repository has not":     {nil, []forge.LabelEvent{{Actor: wrongMerger, Label: "factory/audit:gone", At: t0}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := wrongCalled(t)
			docsPolicy(p, 0)
			f.SetPR(forge.PR{Number: 12, State: "CLOSED", Labels: append(tc.labels, LabelWrong)})
			f.SetEvents(12, append(tc.events, wrongEvent("Smana", 0, false))...)
			polls(t, p, 1)
			if off := slices.Contains(f.Removed(12), LabelWrong); off == tc.audited {
				t.Fatalf("label taken off: %v", off)
			}
			if got := f.Comments(12); tc.audited != (len(got) == 1 && strings.Contains(got[0], "Wrong call on `docs`: #12. Maku asked a maintainer about it")) {
				t.Fatalf("says %q", got)
			}
		})
	}
}

// CS6: a policy is named only from the repository's own classes, under a label a maintainer or the
// merger put, and the words match what is counted.
func TestAWrongCallsWords(t *testing.T) {
	for name, tc := range map[string]struct {
		label, by    string
		maxFollowUps int
		want, not    string
	}{
		"a forged policy":     {"factory/audit:x` @acme/admins", "Smana", 1, "No current policy made this merge", "acme"},
		"a removed policy":    {"factory/auto-merged:gone", wrongMerger, 1, "No current policy made this merge", "`gone`"},
		"a stranger's policy": {"factory/auto-merged:docs", "mallory", 1, "No current policy made this merge", "`docs`"},
		"counted":             {"factory/auto-merged:docs", wrongMerger, 1, "counts toward its pause", "not counted"},
		"an audited policy's": {"factory/audit:docs", wrongMerger, 0, "counts toward its pause", "not counted"},
		"maxFollowUps 0":      {"factory/auto-merged:links", wrongMerger, 0, "`breaker.maxFollowUps` is 0: recorded, but not counted toward a pause.", "counts toward its pause"},
	} {
		t.Run(name, func(t *testing.T) {
			f, p := wrongCalled(t)
			docsPolicy(p, tc.maxFollowUps).Repositories[0].Classes["links"] = config.Class{Live: true, DiffShape: "links-only"}
			f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: t0.AddDate(0, 0, -12), Labels: []string{tc.label, LabelWrong}})
			f.SetEvents(12, forge.LabelEvent{Actor: tc.by, Label: tc.label, At: t0}, wrongEvent("Smana", 0, false))
			polls(t, p, 1)
			says(t, f, 12, 1)
			if got := f.Comments(12)[0]; !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
				t.Fatal(got)
			}
		})
	}
}

type historyReads struct {
	*forgetest.Fake
	n *int
}

func (f historyReads) LabelHistory(ctx context.Context, n int, label string) ([]forge.LabelEvent, error) {
	*f.n++
	return f.Fake.LabelHistory(ctx, n, label)
}

// CS6: a removal made just after a restore is still undone about an hour later, not forgotten.
func TestARemovalRightAfterARestoreIsUndone(t *testing.T) {
	f, p := wrongCalled(t)
	polls(t, p, 1)
	removal := wrongEvent("mallory", 40, true)
	removal.At = removal.At.Add(2 * time.Second)
	history(f, false, wrongEvent("mallory", 30, true), wrongEvent("ogenki-agent-factory[bot]", 40, false), removal)
	for _, minute := range []int{41, 70, 102} {
		p.Now = func() time.Time { return t0.Add(time.Duration(minute) * time.Minute) }
		polls(t, p, 1)
	}
	if len(f.Added(12)) != 1 {
		t.Fatalf("added %v", f.Added(12))
	}
}

// CS6: a stranger's label on a call a maintainer took back comes off.
func TestAStrangersLabelOnATakenBackCallComesOff(t *testing.T) {
	f, p := wrongCalled(t)
	p.Now = func() time.Time { return t0.Add(40 * time.Minute) }
	polls(t, p, 1)
	history(f, false, wrongEvent("Smana", 30, true))
	polls(t, p, 1)
	history(f, true, wrongEvent("Smana", 30, true), wrongEvent("mallory", 35, false))
	polls(t, p, 1)
	if !slices.Contains(f.Removed(12), LabelWrong) {
		t.Fatal("the label stays")
	}
}

// CS6: a call that leaves the list with no removal is logged once and watched for two hours.
func TestAnUnlistedCallWithNoRemovalIsDroppedAtTheLimit(t *testing.T) {
	f, p := wrongCalled(t)
	reads := 0
	var log bytes.Buffer
	p.Forge, p.Log = historyReads{f, &reads}, slog.New(slog.NewTextHandler(&log, nil))
	polls(t, p, 1)
	history(f, false)
	for _, minute := range []int{10, 60, 131, 140, 150} {
		p.Now = func() time.Time { return t0.Add(time.Duration(minute) * time.Minute) }
		polls(t, p, 1)
	}
	if reads != 4 || strings.Count(log.String(), "unlisted with no removal") != 1 {
		t.Fatalf("%d reads, log %q", reads, log.String())
	}
}

// A maintainer's wrong call on an audit stands however GitHub spells the audit's label.
func TestAnAuditsLabelIsReadWhateverItsCase(t *testing.T) {
	for _, l := range []string{"factory/audit:docs", "factory/audit:Docs", "Factory/audit:docs"} {
		t.Run(l, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetPR(forge.PR{Number: 12, State: "CLOSED", Labels: []string{l, LabelWrong}})
			f.SetEvents(12, forge.LabelEvent{Actor: wrongMerger, Label: l, At: t0.AddDate(0, 0, -1)}, forge.LabelEvent{Actor: wrongMerger, Label: LabelWrong, At: t0})
			f.SetIssue(forge.Issue{Number: wrongControl, Title: "Control"})
			f.SetLabeled(LabelWrong, forge.Item{Number: 12, PullRequest: true})
			p, _ := poller(t, f)
			docsPolicy(p, 0)
			if err := p.Poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			said := strings.Join(f.Comments(12), "\n")
			if slices.Contains(f.Removed(12), LabelWrong) || !strings.Contains(said, "Wrong call on `docs`") || !strings.Contains(said, "counts toward its pause") {
				t.Fatalf("removed %v, said %q", f.Removed(12), said)
			}
		})
	}
}

// The stop label holds however GitHub spells it.
func TestTheStopLabelIsReadWhateverItsCase(t *testing.T) {
	f := forgetest.NewFake()
	f.SetIssue(forge.Issue{Number: wrongControl, Title: "Control", Labels: []string{"Factory/Stop"}})
	p, _ := poller(t, f)
	docsPolicy(p, 0)
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if on, err := killswitch.Engaged(t.Context(), p.Client, "agent-system"); err != nil || !on {
		t.Fatalf("not stopped: %v", err)
	}
}
