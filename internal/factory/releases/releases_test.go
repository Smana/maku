// SPDX-License-Identifier: Apache-2.0

package releases

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

var noon = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

// release is an answer: its state, then the version and the check it is about, when there is one.
func release(state string, about ...string) v1alpha1.ProjectRelease {
	about = append(about, "", "")
	return v1alpha1.ProjectRelease{State: state, Version: about[0], Check: about[1]}
}

const (
	waiting = v1alpha1.ReleaseWaiting
	running = v1alpha1.ReleaseRunning
	failed  = v1alpha1.ReleaseFailed
	passed  = v1alpha1.ReleasePassed
	done    = v1alpha1.ReleaseDone
)

func TestTheVersionsThatHaveTheWork(t *testing.T) {
	success := func(name string, ago time.Duration) version {
		return version{name: name, checks: forge.TagChecks{State: "SUCCESS"}, passed: noon.Add(-ago)}
	}
	ended := func(name, state, check string) version {
		return version{name: name, checks: forge.TagChecks{State: state, Check: check}}
	}
	for name, tc := range map[string]struct {
		has  []version // the oldest first
		want v1alpha1.ProjectRelease
	}{
		"none":                                 {nil, release(waiting)},
		"one that passed":                      {[]version{success("v1", Settle)}, release(done, "v1")},
		"one that passed a moment ago":         {[]version{success("v1", Settle-time.Second)}, release(passed, "v1")},
		"one that runs":                        {[]version{ended("v1", "PENDING", "")}, release(running, "v1")},
		"one that failed":                      {[]version{ended("v1", "FAILURE", "cli")}, release(failed, "v1", "cli")},
		"one that was cancelled":               {[]version{ended("v1", "CANCELLED", "cli")}, release(failed, "v1", "cli")},
		"two that passed: the first has it":    {[]version{success("v1", time.Hour), success("v2", Settle)}, release(done, "v1")},
		"one failed and a newer one passed":    {[]version{ended("v1", "FAILURE", "cli"), success("v2", Settle)}, release(done, "v2")},
		"one failed and a newer one runs":      {[]version{ended("v1", "FAILURE", "cli"), ended("v2", "PENDING", "")}, release(running, "v2")},
		"one runs and a newer one failed":      {[]version{ended("v1", "PENDING", ""), ended("v2", "FAILURE", "cli")}, release(running, "v1")},
		"both failed: the newer is the news":   {[]version{ended("v1", "FAILURE", "cli"), ended("v2", "FAILURE", "sign")}, release(failed, "v2", "sign")},
		"one passed and a newer one failed":    {[]version{success("v1", time.Hour), ended("v2", "FAILURE", "cli")}, release(done, "v1")},
		"one just passed and a newer one runs": {[]version{success("v1", time.Minute), ended("v2", "PENDING", "")}, release(passed, "v1")},
		"two run: the newer is on the screen":  {[]version{ended("v1", "PENDING", ""), ended("v2", "PENDING", "")}, release(running, "v2")},
	} {
		t.Run(name, func(t *testing.T) {
			got := release(waiting)
			for _, v := range tc.has {
				got = newer(got, v, noon)
			}
			if got != tc.want {
				t.Fatalf("%+v, want %+v", got, tc.want)
			}
		})
	}
}

// publisher is a repository that publishes v*, read by one process at a time of the test's choosing.
type publisher struct {
	*forgetest.Fake
	reader  *Reader
	now     time.Time
	compare []string // each "ancestor sha" asked of GitHub
}

func newPublisher() *publisher {
	p := &publisher{Fake: forgetest.NewFake(), now: noon}
	p.restart()
	return p
}

func (p *publisher) restart() { p.reader = &Reader{} }

func (p *publisher) IsAncestor(ctx context.Context, ancestor, sha string) (bool, error) {
	p.compare = append(p.compare, ancestor+" "+sha)
	return p.Fake.IsAncestor(ctx, ancestor, sha)
}

func (p *publisher) read(t *testing.T, w Work) (v1alpha1.ProjectRelease, error) {
	t.Helper()
	vs, err := p.reader.Versions(t.Context(), p, "Smana/maku", "v*", p.now)
	if err != nil {
		return v1alpha1.ProjectRelease{}, err
	}
	return vs.Release(t.Context(), w)
}

// after moves the clock to d after noon, reads, and checks what the read says.
func (p *publisher) after(t *testing.T, d time.Duration, w Work, want v1alpha1.ProjectRelease) {
	t.Helper()
	p.now = noon.Add(d)
	got, err := p.read(t, w)
	if err != nil || got != want {
		t.Fatalf("%v after noon: %+v, %v, want %+v", d, got, err, want)
	}
}

// merged is a pull request merged at noon as the commit m1.
var merged = Work{Commit: "m1", At: noon}

func (p *publisher) tag(name, commit string) {
	p.SetTags(forge.Tag{Name: name, Commit: commit, Made: noon.Add(time.Minute), Committed: noon})
	p.SetAncestors(commit, "m1")
}

// A tag is on a commit of the default branch, whose own checks have passed: the release's appear seconds later. So
// the first read that sees every check passed proves nothing, and neither does one just after a check that ended.
func TestTheBranchsChecksAreNotTheReleases(t *testing.T) {
	p := newPublisher()
	p.after(t, 0, merged, release(waiting))
	p.tag("v1", "c1")
	p.after(t, 1*time.Minute, merged, release(passed, "v1")) // the branch's
	p.SetTagChecks("v1", forge.TagChecks{State: "PENDING"})
	p.after(t, 2*time.Minute, merged, release(running, "v1"))
	p.after(t, 7*time.Minute, merged, release(running, "v1"))
	p.SetTagChecks("v1", forge.TagChecks{State: "SUCCESS"})
	p.after(t, 30*time.Minute, merged, release(passed, "v1"))
	p.after(t, 34*time.Minute, merged, release(passed, "v1"))
	p.after(t, 35*time.Minute, merged, release(done, "v1"))

	// It has counted: a check that fails on the same commit since is none of the release's, and is not read.
	p.SetTagChecks("v1", forge.TagChecks{State: "FAILURE", Check: "links"})
	before := len(p.Calls())
	p.after(t, 24*time.Hour, merged, release(done, "v1"))
	if calls := p.Calls()[before:]; !slices.Equal(calls, []string{"tags"}) {
		t.Fatalf("reads %q, want the tags alone", calls)
	}
}

func TestARepositoryWithTagsAndNoCheck(t *testing.T) {
	p := newPublisher()
	p.tag("v1", "c1")
	p.after(t, time.Minute, merged, release(passed, "v1"))
	p.after(t, 6*time.Minute, merged, release(done, "v1"))
}

func TestARestartWaitsAgain(t *testing.T) {
	p := newPublisher()
	p.tag("v1", "c1")
	p.after(t, 1*time.Minute, merged, release(passed, "v1"))
	p.restart()
	p.after(t, 7*time.Minute, merged, release(passed, "v1"))
	p.after(t, 12*time.Minute, merged, release(done, "v1"))
}

func TestATagThatMovesOrGoes(t *testing.T) {
	p := newPublisher()
	p.tag("v1", "c1")
	p.after(t, 1*time.Minute, merged, release(passed, "v1"))
	p.tag("v1", "c2") // the same name, and another release
	p.after(t, 5*time.Minute, merged, release(passed, "v1"))
	p.after(t, 9*time.Minute, merged, release(passed, "v1"))
	p.after(t, 10*time.Minute, merged, release(done, "v1"))
	p.SetTags()
	p.after(t, 11*time.Minute, merged, release(waiting))
	p.tag("v1", "c2") // pushed again: a release of its own
	p.after(t, 12*time.Minute, merged, release(passed, "v1"))
	p.SetTags(forge.Tag{Name: "nightly", Commit: "c2", Committed: noon}) // no version of this repository's
	p.after(t, 13*time.Minute, merged, release(waiting))
}

// A read that fails says nothing, and forgets nothing.
func TestAReadThatFails(t *testing.T) {
	down := errors.New("github is down")
	p := newPublisher()
	p.tag("v1", "c1")
	p.after(t, 1*time.Minute, merged, release(passed, "v1"))
	p.FailTags(down)
	if _, err := p.read(t, merged); !errors.Is(err, down) {
		t.Fatalf("err = %v", err)
	}
	p.FailTags(nil)
	p.FailTagChecks(down)
	if _, err := p.read(t, merged); !errors.Is(err, down) {
		t.Fatalf("err = %v", err)
	}
	if _, err := p.read(t, Work{Commit: "m2", At: noon}); err != nil {
		t.Fatalf("a version without the work has no check to read: %v", err)
	}
	p.FailTagChecks(nil)
	p.after(t, 6*time.Minute, merged, release(done, "v1"))
}

// GitHub is asked once whether a version has a commit, and never about one tagged before it.
func TestWhichVersionsHaveACommit(t *testing.T) {
	p := newPublisher()
	p.SetTags(
		forge.Tag{Name: "v3", Commit: "c3", Committed: noon.Add(3 * time.Hour)},
		forge.Tag{Name: "backport", Commit: "c4", Committed: noon.Add(3 * time.Hour)},
		forge.Tag{Name: "v1.9", Commit: "c19", Committed: noon.Add(2 * time.Hour)}, // of an older branch
		forge.Tag{Name: "v2", Commit: "m1", Committed: noon.Add(-time.Second)},     // the merge itself, a second before GitHub says it merged
		forge.Tag{Name: "v1", Commit: "c1", Committed: noon.Add(-48 * time.Hour)},
	)
	p.SetAncestors("c3", "m1")
	p.SetTagChecks("v2", forge.TagChecks{State: "FAILURE", Check: "cli"})
	p.after(t, 4*time.Hour, merged, release(passed, "v3"))
	p.after(t, 5*time.Hour, merged, release(done, "v3"))
	if want := []string{"m1 m1", "m1 c19", "m1 c3"}; !slices.Equal(p.compare, want) {
		t.Fatalf("asked %q, want %q", p.compare, want)
	}
}

// A release candidate that becomes the version has its commit: the work is released in the candidate, tagged first.
func TestTwoVersionsOfOneCommit(t *testing.T) {
	p := newPublisher()
	final := forge.Tag{Name: "v1", Commit: "m1", Made: noon.Add(time.Hour), Committed: noon}
	candidate := forge.Tag{Name: "v1-rc.1", Commit: "m1", Made: noon.Add(time.Minute), Committed: noon}
	p.SetTags(candidate, final)
	p.after(t, 2*time.Hour, merged, release(passed, "v1"))
	p.after(t, 3*time.Hour, merged, release(done, "v1-rc.1"))
}

// An issue closed without a pull request is in the first version tagged after it closed. A lightweight tag has no
// date: a commit or a check of its own made since tells, or a read since that did not find it. Nothing else does:
// one pushed a moment before the close, and seen a moment after, is no proof.
func TestAnIssueClosedWithoutAPullRequest(t *testing.T) {
	closed := Work{At: noon}
	before, after := noon.Add(-time.Hour), noon.Add(time.Hour)
	for name, tc := range map[string]struct {
		tag    forge.Tag
		checks forge.TagChecks
		missed time.Time // when a read last did not find it, zero for never
		has    bool
	}{
		"annotated since":                        {forge.Tag{Made: after, Committed: before}, forge.TagChecks{}, time.Time{}, true},
		"annotated before":                       {forge.Tag{Made: before, Committed: before}, forge.TagChecks{}, after, false},
		"a commit made since":                    {forge.Tag{Committed: after}, forge.TagChecks{}, time.Time{}, true},
		"lightweight, its first check since":     {forge.Tag{Committed: before}, forge.TagChecks{Queued: after}, time.Time{}, true},
		"lightweight, its first check before":    {forge.Tag{Committed: before}, forge.TagChecks{Queued: before}, time.Time{}, false},
		"lightweight, not there since the close": {forge.Tag{Committed: before}, forge.TagChecks{}, after, true},
		"lightweight, not there before it":       {forge.Tag{Committed: before}, forge.TagChecks{}, noon.Add(-time.Second), false},
		"lightweight, there at the first read":   {forge.Tag{Committed: before}, forge.TagChecks{}, time.Time{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p, read := newPublisher(), 2*time.Hour
			if !tc.missed.IsZero() {
				p.after(t, tc.missed.Sub(noon), closed, release(waiting))
				read = tc.missed.Add(time.Minute).Sub(noon)
			}
			tc.tag.Name, tc.tag.Commit = "v1", "c1"
			p.SetTags(tc.tag)
			p.SetTagChecks("v1", tc.checks)
			want := release(waiting)
			if tc.has {
				want = release(passed, "v1")
			}
			p.after(t, read, closed, want)
		})
	}
}

// An older commit tagged after an issue closed is not skipped behind a newer commit with an older tag, and when
// multiple tags follow the close, the earliest effective tag time wins.
func TestOlderCommitTaggedAfterClose(t *testing.T) {
	closed := Work{At: noon}
	p := newPublisher()
	p.SetTags(
		forge.Tag{Name: "v1.0", Commit: "c2", Made: noon.Add(-10 * time.Minute), Committed: noon.Add(-20 * time.Minute)},
		forge.Tag{Name: "v1.1", Commit: "c1", Made: noon.Add(time.Hour), Committed: noon.Add(-2 * time.Hour)},
	)
	p.after(t, 2*time.Hour, closed, release(passed, "v1.1"))
	p.after(t, 2*time.Hour+Settle, closed, release(done, "v1.1"))

	// When two tags both come after the close on commits in reverse commit-date order, the first tagged wins.
	p2 := newPublisher()
	p2.SetTags(
		forge.Tag{Name: "v2.0", Commit: "c2", Made: noon.Add(time.Hour), Committed: noon.Add(-10 * time.Minute)},
		forge.Tag{Name: "v2.1", Commit: "c1", Made: noon.Add(2 * time.Hour), Committed: noon.Add(-2 * time.Hour)},
	)
	p2.after(t, 3*time.Hour, closed, release(passed, "v2.1"))
	p2.after(t, 3*time.Hour+Settle, closed, release(done, "v2.0"))
}

// However many issues wait, one read asks for the tags once and for a version's checks once.
func TestOneReadServesEveryIssueThatWaits(t *testing.T) {
	p := newPublisher()
	p.tag("v1", "c1")
	p.SetAncestors("c1", "m1", "m2")
	vs, err := p.reader.Versions(t.Context(), p, "Smana/maku", "v*", p.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []Work{merged, {Commit: "m2", At: noon}} {
		if got, err := vs.Release(t.Context(), w); err != nil || got.State != passed {
			t.Fatalf("%+v: %+v, %v", w, got, err)
		}
	}
	if want := []string{"tags", "tag-checks v1 c1"}; !slices.Equal(p.Calls(), want) {
		t.Fatalf("asked %q, want %q", p.Calls(), want)
	}
}

// Two repositories with a tag of the same name have a memory each.
func TestEachRepositoryHasItsOwnVersions(t *testing.T) {
	p := newPublisher()
	p.tag("v1", "c1")
	for i, repo := range []string{"Smana/maku", "smana/MAKU", "Smana/other"} {
		p.now = noon.Add(time.Duration(i) * 5 * time.Minute)
		vs, err := p.reader.Versions(t.Context(), p, repo, config.Releases("v*"), p.now)
		if err != nil {
			t.Fatal(err)
		}
		got, err := vs.Release(t.Context(), merged)
		if want := []string{passed, done, passed}[i]; err != nil || got.State != want {
			t.Fatalf("%s: %+v, %v, want %s", repo, got, err, want)
		}
	}
}
