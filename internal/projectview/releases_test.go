// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

const lib = "acme/lib"

func pressedStart(amount int64, issues ...int32) v1alpha1.ProjectStart {
	at := metav1.NewTime(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))
	s := v1alpha1.ProjectStart{By: "sam", At: at, AmountMicroUSD: amount}
	for _, n := range issues {
		s.Issues = append(s.Issues, v1alpha1.ProjectStartIssue{Repository: web, Issue: n})
	}
	return s
}

// released is a blocker whose repository has to release what it brings. It is done unless how far says "to do".
func released(repo string, issue int32, howFar string) v1alpha1.ProjectBlocker {
	b := on(repo, issue, v1alpha1.WorkDone)
	f := strings.Split(howFar+"::", ":")
	if f[0] == "to do" {
		b.Work, f[0] = "", v1alpha1.ReleaseWaiting
	}
	b.Release = &v1alpha1.ProjectRelease{State: f[0], Version: f[1], Check: f[2]}
	return b
}

// waitsFor is an issue that somebody started, and whose task waits in its room for by.
func waitsFor(repo string, issue int32, by ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
	return after(mem(repo, issue, "open", v1alpha1.ProjectTask{Name: "h2k9x4mb", Waiting: true}), by...)
}

// What stands before a step, in the words of someone who may push a tag to platform and to nothing else.
func TestWhatIsReleasedBeforeAStep(t *testing.T) {
	waits := func(issue int32, by ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
		return waitsFor(web, issue, by...)
	}
	failed := released(platform, 12, "failed:v1.4.0-rc.1:cli")
	const sees = " Maku sees the new version by itself."
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		pressed bool   // a Start covers web#7
		unread  string // a repository the viewer may not read
		hidden  int32  // an issue they may not
		want    string // the step, the release's state, its sentence, how many wait for it and what it asks
	}{
		"nothing has merged": {members: []v1alpha1.ProjectMember{waits(7, released(platform, 12, "to do"), released(platform, 13, "to do")), waits(8, released(platform, 12, "to do"))},
			want: "1 waiting: You release platform once #12 and #13 are merged." + sees + " 2"},
		"one is left to merge": {members: one(waits(7, released(platform, 12, "waiting"), released(platform, 13, "to do"))),
			want: "1 waiting: You release platform once #13 is merged." + sees + " 1"},
		"all have merged": {members: one(waits(7, released(platform, 12, "waiting"), released(platform, 13, "waiting"))),
			want: "1 waiting: You release platform now that #12 and #13 are merged." + sees + " 1 [Release platform]"},
		"a version already has one of the two": {members: one(waits(7, released(platform, 12, "done:v1"), released(platform, 13, "waiting"))),
			want: "1 waiting: You release platform now that #13 is merged." + sees + " 1 [Release platform]"},
		"they gather five": {members: one(waits(7, released(platform, 1, "waiting"), released(platform, 2, "waiting"), released(platform, 3, "waiting"), released(platform, 4, "waiting"), released(platform, 5, "waiting"))),
			want: "1 waiting: You release platform now that #1, #2, #3 and 2 more are merged." + sees + " 1 [Release platform]"},
		"one of them is hidden from the viewer": {members: one(waits(7, released(platform, 12, "waiting"), released(platform, 13, "waiting"))), hidden: 13,
			want: "1 waiting: You release platform now that #12 and an issue you can't see are merged." + sees + " 1 [Release platform]"},
		"someone else releases it": {members: one(waitsFor(platform, 7, released(lib, 2, "waiting"))),
			want: "1 waiting: lib needs a release now that #2 is merged." + sees + " 1"},
		"someone else will": {members: one(waitsFor(platform, 7, released("octo/lib", 2, "to do"))),
			want: "1 waiting: octo/lib needs a release once #2 is merged." + sees + " 1"},
		"Maku cannot read its checks": {members: one(waits(7, released(platform, 12, "unseen"))),
			want: "1 unseen: You release platform now that #12 is merged. Maku can't see the new version without a merger App: start what waits for it from its room. 1 [Release platform, then start what waits for it]"},
		"its checks run": {members: one(waits(7, released(platform, 12, "running:v1.4.0-rc.1"))),
			want: "1 running: platform v1.4.0-rc.1 is tagged, and its checks are running. 1"},
		"its checks have passed": {members: one(waits(7, released(platform, 12, "passed:v1.4.0-rc.1"))),
			want: "1 passed: platform v1.4.0-rc.1 passed its checks. Maku waits a few minutes in case more start. 1"},
		"a check failed": {members: one(waits(7, failed)),
			want: "1 failed: platform v1.4.0-rc.1: cli failed. Rerun it, push another tag, or start anyway from the waiting issue's room. 1 [platform v1.4.0-rc.1: cli failed]"},
		"a check failed, and the room is still to come": {members: one(after(mem(web, 7, "open"), failed)), pressed: true,
			want: "1 failed: platform v1.4.0-rc.1: cli failed. Rerun it, or push another tag. 1 [platform v1.4.0-rc.1: cli failed]"},
		"a check failed, and the room is not the viewer's to open": {members: []v1alpha1.ProjectMember{waits(7, failed), mem(platform, 3, "open")}, unread: web,
			want: "2 failed: platform v1.4.0-rc.1: cli failed. Rerun it, or push another tag. 0 [platform v1.4.0-rc.1: cli failed]"},
		"a check failed, and nobody has started what comes after it": {members: one(after(mem(web, 7, "open"), failed)),
			want: "1 failed: platform v1.4.0-rc.1: cli failed. Rerun it, or push another tag. 0"},
		"all have merged, and nobody has started what comes after them": {members: one(after(mem(web, 7, "open"), released(platform, 12, "waiting"))),
			want: "1 waiting: You release platform now that #12 is merged." + sees + " 0"},
		"all have merged, and the room is still to come": {members: one(after(mem(web, 7, "open"), released(platform, 12, "waiting"))), pressed: true,
			want: "1 waiting: You release platform now that #12 is merged." + sees + " 1 [Release platform]"},
		"a check failed where someone else releases": {members: one(waitsFor(platform, 7, released(lib, 2, "failed:v2:cli"))),
			want: "1 failed: lib v2: cli failed. It needs a rerun or another tag. 1"},
		"it is out":         {members: one(waits(7, released(platform, 12, "done:v1.4.0-rc.1"), released(platform, 13, "done:v1.4.0-rc.1"))), want: "1 done: platform v1.4.0-rc.1 is out"},
		"it took two":       {members: one(waits(7, released(platform, 12, "done:v1"), released(platform, 13, "done:v2"))), want: "1 done: platform v1 and v2 are out"},
		"the last one says": {members: one(waits(7, released(platform, 12, "passed:v1"), released(platform, 13, "running:v2"))), want: "1 running: platform v2 is tagged, and its checks are running. 1"},
		"its repository is not the viewer's to read": {members: one(waitsFor(platform, 7, released(lib, 2, "waiting"))), unread: lib},
		"who waits for it is not the viewer's to read": {members: []v1alpha1.ProjectMember{waits(7, released(platform, 12, "waiting")), mem(platform, 3, "open")}, unread: web,
			want: "2 waiting: You release platform now that #12 is merged." + sees + " 0 [Release platform]"},
		"what waited for it was started anyway": {members: one(after(mem(web, 7, "open", task("h2k9x4mb", 0)), released(platform, 12, "waiting")))},
		"what waited for it is done":            {members: one(became(waits(7, released(platform, 12, "waiting")), v1alpha1.WorkDone, "completed"))},
		"two to make: how Maku sees them is said once": {members: []v1alpha1.ProjectMember{mem(platform, 12, "open"), waits(7, released(platform, 12, "to do")), waitsFor(platform, 9, released(web, 7, "to do"))},
			want: "2 waiting: You release platform once #12 is merged." + sees + " 1\n3 waiting: web needs a release once #7 is merged. 1"},
	} {
		t.Run(name, func(t *testing.T) {
			p := feature()
			p.Status.Members = tc.members
			if tc.pressed {
				p.Status.Record = &v1alpha1.ProjectRecord{Starts: []v1alpha1.ProjectStart{pressedStart(40*usd1, 7)}}
			}
			view, _ := Filter(p, Viewer{CanRead: func(repo string) bool { return repo != tc.unread }, CanRelease: func(repo string) bool { return repo == platform },
				Hides: func(_ string, issue int32) bool { return tc.hidden != 0 && issue == tc.hidden }}, nil)
			var got []string
			asks := 0
			for _, s := range view.Steps {
				for _, r := range s.Releases {
					line := fmt.Sprintf("%d %s: %s %s", s.Number, r.State, r.Title, r.Text)
					if r.State != v1alpha1.ReleaseDone {
						line += fmt.Sprintf(" %d", r.WaitedBy)
					}
					if r.Need != "" {
						line, asks = line+" ["+r.Need+"]", asks+1
					}
					got = append(got, strings.TrimSpace(line))
				}
			}
			if strings.Join(got, "\n") != tc.want {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), tc.want)
			}
			if view.NeedsYou != asks {
				t.Errorf("%d need the viewer, want %d", view.NeedsYou, asks)
			}
		})
	}
}

// When Maku cannot tell who may push a tag, it asks nobody: a reader of the project, and an admin, get a fact.
func TestAReleaseIsAskedOfNobodyInParticular(t *testing.T) {
	p := feature()
	p.Status.Members = one(waitsFor(web, 7, released(platform, 12, "waiting")))
	for name, v := range map[string]Viewer{"a reader": {CanRead: func(string) bool { return true }}, "an admin": {Admin: true}} {
		view, _ := Filter(p, v, nil)
		if r := view.Steps[0].Releases[0]; view.NeedsYou != 0 || r.Need != "" || !strings.HasPrefix(r.Title, "platform needs a release") {
			t.Errorf("%s: %d need them, %+v", name, view.NeedsYou, r)
		}
	}
}

// The card of an issue that waits for a release.
func TestWaitingForAReleaseInWords(t *testing.T) {
	it := func(by ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember { return waitsFor(web, 12, by...) }
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		unread  string
		want    string // its reason and its words
	}{
		"of what has not merged":   {members: one(it(released(platform, 1, "to do"))), want: "release Waits for a platform release"},
		"of what has merged":       {members: one(it(released(platform, 1, "waiting"))), want: "release Waits for a platform release"},
		"that Maku cannot see":     {members: one(it(released(platform, 1, "unseen"))), want: "release Waits for a platform release"},
		"of a name that starts so": {members: one(it(released("acme/api", 1, "waiting"))), want: "release Waits for an api release"},
		"of another owner's":       {members: one(it(released("octo/lib", 1, "waiting"))), want: "release Waits for an octo/lib release"},
		"that gathers more than it needs": {members: []v1alpha1.ProjectMember{it(released(platform, 1, "waiting"), released(platform, 2, "to do")), after(mem(web, 13, "open"), released(platform, 3, "waiting"))},
			want: "release Waits for a platform release with #1 and #2"},
		"with more than three": {members: []v1alpha1.ProjectMember{it(released(platform, 1, "waiting"), released(platform, 2, "waiting"), released(platform, 3, "waiting"), released(platform, 4, "waiting")), after(mem(web, 13, "open"), released(platform, 5, "waiting"))},
			want: "release Waits for a platform release with #1, #2, #3 and 1 more"},
		"whose checks run":            {members: one(it(released(platform, 1, "running:v1"))), want: "release Waits for platform v1: its checks are running"},
		"whose checks have passed":    {members: one(it(released(platform, 1, "passed:v1"))), want: "release Waits for platform v1: its checks have just passed"},
		"whose check failed":          {members: one(it(released(platform, 1, "failed:v1:cli"))), want: "release Waits for platform v1: cli failed"},
		"of two, one of them not out": {members: one(it(released(platform, 1, "done:v1"), released(platform, 2, "running:v2"))), want: "release Waits for platform v2: its checks are running"},
		"of two, one of them merged":  {members: one(it(released(platform, 1, "failed:v1:cli"), released(platform, 2, "waiting"))), want: "release Waits for a platform release"},
		"of two repositories":         {members: one(it(released(platform, 1, "running:v1"), released(lib, 2, "waiting"))), want: "release Waits for platform v1 and a lib release"},
		"and for an issue":            {members: one(it(released(platform, 1, "running:v1"), on(web, 8, ""))), want: "blocked Waits for #8 and platform v1"},
		"of a repository the viewer may not read": {members: one(it(released(lib, 1, "running:v1"))), unread: lib,
			want: "blocked Waits for an issue you can't see"},
		"of work that was reverted": {members: one(it(v1alpha1.ProjectBlocker{Repository: platform, Issue: 1, Work: v1alpha1.WorkReverted, Release: &v1alpha1.ProjectRelease{State: v1alpha1.ReleaseWaiting}})),
			want: "blocked Waits for platform#1: its change was reverted"},
		"of work that was reverted, and another release": {members: one(it(v1alpha1.ProjectBlocker{Repository: platform, Issue: 1, Work: v1alpha1.WorkReverted, Release: &v1alpha1.ProjectRelease{State: v1alpha1.ReleaseWaiting}}, released(lib, 2, "running:v1"))),
			want: "blocked Waits for platform#1 and lib v1: the change of platform#1 was reverted"},
		"that is out": {members: one(after(mem(web, 12, "open"), released(platform, 1, "done:v1"))), want: "not_started Not started"},
	} {
		t.Run(name, func(t *testing.T) {
			p := feature()
			p.Status.Members = tc.members
			view, _ := Filter(p, Viewer{CanRead: func(repo string) bool { return repo != tc.unread }}, nil)
			for _, s := range view.Steps {
				if i := slices.IndexFunc(s.Members, func(m projectwire.Member) bool { return m.Issue == 12 }); i >= 0 {
					if got := s.Members[i].Reason + " " + s.Members[i].Status.Text; got != tc.want {
						t.Errorf("got %q, want %q", got, tc.want)
					}
					return
				}
			}
			t.Error("the issue is in no step")
		})
	}
}
