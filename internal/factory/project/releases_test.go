// SPDX-License-Identifier: Apache-2.0

package project

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/releases"
)

// mergedAs is a task whose pull request merged at t0 as the commit sha.
func mergedAs(sha string) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) {
		at := metav1.NewTime(t0)
		t.Status.Phase = v1alpha1.PhaseVerifying
		t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 431, MergedAt: &at, MergeCommitSHA: sha}
	}
}

// publishing is a project over two repositories where platform publishes v*: its #413 was merged at t0 as m1, and
// platform#414, web#7 and web#8 come after it. web#8 has begun all the same.
func publishing(t *testing.T) *rig {
	t.Helper()
	change := task("aaaaaaa2", "acme/platform", 413, 0, mergedAs("m1"))
	begun := task("aaaaaaa3", "acme/web", 8, 0, phase(v1alpha1.PhaseImplementing))
	r := sso(t, &change, &begun)
	r.publish = map[string]config.Releases{"acme/platform": "v*"}
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), blockedSub("acme/platform", 414, 1), blockedSub("acme/web", 7, 1), blockedSub("acme/web", 8, 1))
	r.gh["acme/platform"].SetBlockers("acme/platform#414", blocker("acme/platform", 413, ""))
	for _, n := range []string{"acme/web#7", "acme/web#8"} {
		r.gh["acme/web"].SetBlockers(n, blocker("acme/platform", 413, ""))
	}
	return r
}

// closedByHand makes platform's #90 one that was closed as completed at t0, by no pull request.
func (r *rig) closedByHand() {
	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 90, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: t0})
}

// tag publishes the version name on a commit that has m1, a minute after t0.
func (r *rig) tag(name string) {
	gh := r.gh["acme/platform"]
	gh.SetTags(forge.Tag{Name: name, Commit: "c1", Made: t0.Add(time.Minute), Committed: t0})
	gh.SetAncestors("c1", "m1")
}

// stands checks what the last pass stored of every member but the first.
func (r *rig) stands(want ...string) {
	r.t.Helper()
	if got := toldAll(r.must("acme/platform", 412).Status.Members)[1:]; !slices.Equal(got, want) {
		r.t.Fatalf("%s after t0\ngot  %s\nwant %s", r.now.Sub(t0), strings.Join(got, "; "), strings.Join(want, "; "))
	}
}

const inRepo = "#414 to do, after acme/platform#413 done" // inside one repository, merged is enough

// Between two repositories, what waits for an issue waits for its release, and nobody asks for one that has begun.
func TestPollSaysHowFarAReleaseIs(t *testing.T) {
	r := publishing(t)
	r.poll()
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (waiting)", "#8 to do, after acme/platform#413 done (waiting)")
	r.tag("v1")
	r.after(2 * time.Minute)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (passed v1)", "#8 to do, after acme/platform#413 done (passed v1)")
	r.gh["acme/platform"].SetTagChecks("v1", forge.TagChecks{State: "FAILURE", Check: "cli"})
	r.after(time.Minute)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (failed v1 cli)", "#8 to do, after acme/platform#413 done (failed v1 cli)")
	r.gh["acme/platform"].SetTagChecks("v1", forge.TagChecks{State: "SUCCESS"})
	r.after(time.Minute)
	r.after(releases.Settle)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (done v1)", "#8 to do, after acme/platform#413 done (done v1)")

	if slices.Contains(r.gh["acme/platform"].Calls(), "linked-prs 413") {
		t.Fatal("its task says what it merged as: GitHub's links were read in vain")
	}

	// Both have begun: what was done stays, and nothing more is read.
	late := task("aaaaaaa4", "acme/web", 7, 0, phase(v1alpha1.PhaseImplementing))
	if err := r.c.Create(t.Context(), &late); err != nil {
		t.Fatal(err)
	}
	asked := len(tagReads(r))
	r.after(time.Minute)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (done v1)", "#8 to do, after acme/platform#413 done (done v1)")
	if got := tagReads(r)[asked:]; len(got) != 0 {
		t.Fatalf("nothing waits any more, and %q was read", got)
	}
}

// Once an issue has begun nobody asks for it again. Of each blocker, only a version that counted is remembered.
func TestPollRemembersTheVersionsThatCount(t *testing.T) {
	r := publishing(t)
	r.closedByHand()
	r.gh["acme/web"].SetBlockers("acme/web#7", blocker("acme/platform", 413, ""), blocker("acme/platform", 90, "completed"))
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), blockedSub("acme/platform", 414, 1), blockedSub("acme/web", 7, 2), blockedSub("acme/web", 8, 1))
	r.gh["acme/platform"].SetTags(forge.Tag{Name: "v1", Commit: "c1", Made: t0, Committed: t0}) // not since #90 closed, at t0
	r.gh["acme/platform"].SetAncestors("c1", "m1")
	r.after(time.Minute)
	r.after(releases.Settle)
	const two = "#7 to do, after acme/platform#413 done (done v1), after acme/platform#90 done "
	r.stands(inRepo, two+"(waiting)", "#8 to do, after acme/platform#413 done (done v1)")
	r.gh["acme/platform"].SetTags(
		forge.Tag{Name: "v2", Commit: "c2", Made: t0.Add(time.Hour), Committed: t0.Add(time.Hour)}, forge.Tag{Name: "v1", Commit: "c1", Made: t0, Committed: t0})
	r.gh["acme/platform"].SetTagChecks("v2", forge.TagChecks{State: "FAILURE", Check: "cli"})
	r.after(time.Minute)
	r.stands(inRepo, two+"(failed v2 cli)", "#8 to do, after acme/platform#413 done (done v1)")
	late := task("aaaaaaa4", "acme/web", 7, 0, phase(v1alpha1.PhaseImplementing))
	if err := r.c.Create(t.Context(), &late); err != nil {
		t.Fatal(err)
	}
	r.after(time.Minute)
	r.stands(inRepo, two+"(waiting)", "#8 to do, after acme/platform#413 done (done v1)")
}

func tagReads(r *rig) []string {
	return slices.DeleteFunc(r.gh["acme/platform"].Calls(), func(c string) bool { return !strings.HasPrefix(c, "tag") })
}

func TestPollAsksForNoReleaseInVain(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(r *rig)
		want string // what #7 waits for
	}{
		"its repository publishes none": {func(r *rig) { r.publish = nil }, "acme/platform#413 done"},
		"it is not done yet": {func(r *rig) {
			open := task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseImplementing))
			open.ResourceVersion = "999"
			if err := r.c.Update(r.t.Context(), &open); err != nil {
				r.t.Fatal(err)
			}
		}, "acme/platform#413 to do (waiting)"},
		"this factory has no merger App": {func(r *rig) { r.noMerger = true }, "acme/platform#413 done (unseen)"},
	} {
		t.Run(name, func(t *testing.T) {
			r := publishing(t)
			r.tag("v1")
			tc.edit(r)
			r.poll()
			if got, want := toldAll(r.must("acme/platform", 412).Status.Members)[2], "#7 to do, after "+tc.want; got != want {
				t.Fatalf("got  %s\nwant %s", got, want)
			}
			if got := tagReads(r); len(got) != 0 {
				t.Fatalf("read %q", got)
			}
		})
	}
}

// A key with a fault says that the repository publishes versions, and not which: no tag is one.
func TestPollWithAPatternThatIsNotKnown(t *testing.T) {
	r := publishing(t)
	r.publish["acme/platform"] = ""
	r.tag("v1")
	r.after(time.Hour)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (waiting)", "#8 to do, after acme/platform#413 done (waiting)")
}

// An issue outside the project, closed without a pull request, is in the first version tagged after it closed.
func TestPollReadsTheReleaseOfAnIssueClosedByHand(t *testing.T) {
	r := publishing(t)
	r.closedByHand()
	r.gh["acme/web"].SetBlockers("acme/web#7", blocker("acme/platform", 90, "completed"))
	r.gh["acme/platform"].SetTags(forge.Tag{Name: "v1", Commit: "c1", Made: t0.Add(-time.Minute), Committed: t0.Add(-time.Hour)})
	r.after(time.Minute)
	seven := func() string { return toldAll(r.must("acme/platform", 412).Status.Members)[2] }
	if got, want := seven(), "#7 to do, after acme/platform#90 done (waiting)"; got != want {
		t.Fatalf("tagged before: got %s, want %s", got, want)
	}
	r.tag("v2")
	r.after(time.Minute)
	if got, want := seven(), "#7 to do, after acme/platform#90 done (passed v2)"; got != want {
		t.Fatalf("tagged since: got %s, want %s", got, want)
	}
}

// A person's own pull request is in no task, and GitHub's link says what it merged as. A version tagged since on a
// branch that does not have it is not the one to wait for.
func TestPollReadsTheReleaseOfAPersonsPullRequest(t *testing.T) {
	r := publishing(t)
	r.closedByHand()
	gh, old := r.gh["acme/platform"], forge.Tag{Name: "v1.0.1", Commit: "c1", Made: t0.Add(time.Minute), Committed: t0.Add(time.Minute)}
	gh.SetLinkedPRs(90,
		forge.LinkedPR{Repository: "acme/platform", Number: 88, State: "merged", MergedAt: t0.Add(-time.Hour), MergeCommitSHA: "m0"}, // a first try
		forge.LinkedPR{Repository: "acme/platform", Number: 91, State: "merged", MergedAt: t0, MergeCommitSHA: "m2"},
		forge.LinkedPR{Repository: "acme/platform", Number: 87, State: "merged", MergedAt: t0.Add(-2 * time.Hour), MergeCommitSHA: "m0"},
		forge.LinkedPR{Repository: "acme/docs", Number: 4, State: "merged", MergedAt: t0.Add(time.Second), MergeCommitSHA: "m9"})
	r.gh["acme/web"].SetBlockers("acme/web#7", blocker("acme/platform", 90, "completed"))
	gh.SetTags(old)
	gh.SetAncestors("c1", "m0", "m9")
	r.after(2 * time.Minute)
	seven := func() string { return toldAll(r.must("acme/platform", 412).Status.Members)[2] }
	if got, want := seven(), "#7 to do, after acme/platform#90 done (waiting)"; got != want {
		t.Fatalf("without the merge: got %s, want %s", got, want)
	}
	gh.SetTags(forge.Tag{Name: "v1.1.0", Commit: "c2", Made: t0.Add(3 * time.Minute), Committed: t0.Add(3 * time.Minute)}, old)
	gh.SetAncestors("c2", "m2")
	r.after(2 * time.Minute)
	if got, want := seven(), "#7 to do, after acme/platform#90 done (passed v1.1.0)"; got != want {
		t.Fatalf("with it: got %s, want %s", got, want)
	}

	gh.FailLinkedPRs(errors.New("boom"))
	r.after(10 * time.Minute)
	if got, want := seven(), "#7 to do, after acme/platform#90 done (passed v1.1.0)"; got != want {
		t.Fatalf("a read that fails says nothing: got %s, want %s", got, want)
	}
}

// After a restart, a repository this factory serves may still be one it knows nothing of: it may publish releases, so
// an issue closed there holds what comes after it.
func TestPollHoldsWhatComesAfterARepositoryItHasNotRead(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(r *rig)
		want string
	}{
		"its file is not read yet":        {func(r *rig) { r.unowned["acme/lib"], r.unread = true, map[string]bool{"acme/lib": true} }, "#7 to do, 1 hidden"},
		"there is no connection to it":    {func(r *rig) { delete(r.gh, "acme/lib") }, "#7 to do, 1 hidden"},
		"its file names another factory":  {func(r *rig) { r.unowned["acme/lib"] = true }, "#7 to do"},
		"its file names this one, and v*": {func(*rig) {}, "#7 to do, after acme/lib#90 done (waiting)"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, []string{"acme/lib", "acme/web"})
			r.publish = map[string]config.Releases{"acme/lib": "v*"}
			r.gh["acme/lib"].SetIssue(forge.Issue{Number: 90, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: t0})
			r.gh["acme/web"].SetLabeled(projectLabel, umbrellaItem("acme/web", 5, "Tenants"))
			r.gh["acme/web"].SetSubIssues(5, blockedSub("acme/web", 7, 1))
			r.gh["acme/web"].SetBlockers("acme/web#7", blocker("Acme/Lib", 90, "completed")) // GitHub's spelling
			tc.edit(r)
			r.poll()
			if got := toldAll(r.must("acme/web", 5).Status.Members); !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Work that is taken back is in no version that counts, whoever took it back: the release that had it is not the one
// to wait for.
func TestPollForgetsTheReleaseOfWorkThatWasReverted(t *testing.T) {
	for name, revert := range map[string]func(r *rig){
		"by Maku": func(r *rig) {
			var change v1alpha1.Task
			if err := r.c.Get(r.t.Context(), client.ObjectKey{Namespace: ns, Name: "aaaaaaa2"}, &change); err != nil {
				r.t.Fatal(err)
			}
			change.Status.Phase = v1alpha1.PhaseReverted
			since(6 * time.Minute)(&change)
			if err := r.c.Update(r.t.Context(), &change); err != nil {
				r.t.Fatal(err)
			}
		},
		"with GitHub's button": func(r *rig) {
			r.gh["acme/platform"].SetReverts(evidence.Revert{Number: 432, State: "MERGED", MergedAt: t0.Add(6 * time.Minute), Body: "Reverts acme/platform#431"})
			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 413, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: t0})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := publishing(t)
			r.tag("v1")
			r.after(2 * time.Minute)
			r.after(releases.Settle)
			r.stands(inRepo, "#7 to do, after acme/platform#413 done (done v1)", "#8 to do, after acme/platform#413 done (done v1)")
			revert(r)
			r.after(time.Minute)
			r.stands("#414 to do, after acme/platform#413 reverted", "#7 to do, after acme/platform#413 reverted (waiting)", "#8 to do, after acme/platform#413 reverted (waiting)")
		})
	}
}

func TestPollKeepsTheLastMirrorWhenAReleaseCannotBeRead(t *testing.T) {
	r := publishing(t)
	r.tag("v1")
	r.poll()
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (passed v1)", "#8 to do, after acme/platform#413 done (passed v1)")
	r.gh["acme/platform"].FailTagChecks(errors.New("boom"))
	r.after(10 * time.Minute)
	r.stands(inRepo, "#7 to do, after acme/platform#413 done (passed v1)", "#8 to do, after acme/platform#413 done (passed v1)")
	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable {
		t.Fatalf("condition = %+v", c)
	}
}

// The CRD bounds both names, which are GitHub's text.
func TestPollBoundsAReleasesNames(t *testing.T) {
	r := publishing(t)
	long := "v" + strings.Repeat("1", 300)
	r.tag(long)
	r.gh["acme/platform"].SetTagChecks(long, forge.TagChecks{State: "FAILURE", Check: "build\n" + strings.Repeat("x", 300)})
	r.poll()
	got := r.must("acme/platform", 412).Status.Members[2].BlockedBy[0].Release
	if len(got.Version) != 256 || len(got.Check) != 128 || strings.Contains(got.Check, "\n") {
		t.Fatalf("version %d, check %d: %q", len(got.Version), len(got.Check), got.Check)
	}
}
