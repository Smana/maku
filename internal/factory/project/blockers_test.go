// SPDX-License-Identifier: Apache-2.0

package project

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// told is what a pass stored of a member's place: "#7 to do, after acme/platform#413 done (failed v1 cli), 1 hidden".
func told(m v1alpha1.ProjectMember) string {
	out := fmt.Sprintf("#%d %s", m.Issue, cmp.Or(m.Work, "to do"))
	for _, b := range m.BlockedBy {
		out += fmt.Sprintf(", after %s#%d %s", b.Repository, b.Issue, cmp.Or(b.Work, "to do"))
		if r := b.Release; r != nil {
			out += " (" + strings.TrimRight(r.State+" "+r.Version+" "+r.Check, " ") + ")"
		}
	}
	if m.HiddenBlockers > 0 {
		out += fmt.Sprintf(", %d hidden", m.HiddenBlockers)
	}
	return out
}

func toldAll(members []v1alpha1.ProjectMember) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, told(m))
	}
	return out
}

// ended is an issue closed at t0 for reason, as GitHub lists it.
func ended(s forge.SubIssue, reason string) forge.SubIssue {
	s.State, s.StateReason, s.ClosedAt = "closed", reason, t0
	return s
}

// blockedSub is an issue that n others block, as GitHub counts them.
func blockedSub(repo string, number, n int) forge.SubIssue {
	s := sub(repo, number, 0)
	s.Blockers = n
	return s
}

// blocker is an issue a "blocked by" link names: open with no reason, else closed at t0 for it.
func blocker(repo string, n int, reason string) forge.Blocker {
	if reason == "" {
		return forge.Blocker{Repository: repo, Number: n, State: "open"}
	}
	return forge.Blocker{Repository: repo, Number: n, State: "closed", StateReason: reason, ClosedAt: t0}
}

func since(age time.Duration) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) { at := metav1.NewTime(t0.Add(age)); t.Status.PhaseSince = &at }
}

func comesAfter(issues ...int32) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) { t.Spec.DependsOn = issues }
}

func TestSettle(t *testing.T) {
	for name, tc := range map[string]struct {
		subs  []forge.SubIssue
		by    map[string][]forge.Blocker // by node id
		tasks []v1alpha1.Task
		want  []string
	}{
		"nothing blocks anything": {
			subs: []forge.SubIssue{sub("acme/platform", 413, 0), ended(sub("acme/web", 7, 0), "completed")},
			want: []string{"#413 to do", "#7 done"},
		},
		"a link to another member, whose data it takes": {
			subs: []forge.SubIssue{ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/web", 7, 1)},
			by:   map[string][]forge.Blocker{"acme/web#7": {blocker("Acme/Platform", 413, "")}}, // read a moment before it closed
			want: []string{"#413 done", "#7 to do, after acme/platform#413 done"},
		},
		"a blocker outside the project, in a served repository": {
			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 4)},
			by: map[string][]forge.Blocker{"acme/platform#413": {
				blocker("acme/web", 90, ""), blocker("acme/web", 91, "completed"), blocker("acme/web", 92, "not_planned"), blocker("acme/web", 93, ""),
			}},
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/web", 93, 0, phase(v1alpha1.PhaseVerifying), pull(431))},
			want:  []string{"#413 to do, after acme/web#90 to do, after acme/web#91 done, after acme/web#92 dropped, after acme/web#93 done"},
		},
		"one in a repository this factory does not serve is named nowhere, and holds unless it was completed": {
			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 3)},
			by: map[string][]forge.Blocker{"acme/platform#413": {
				blocker("acme/secret", 1, ""), blocker("acme/secret", 2, "completed"), blocker("acme/secret", 3, "not_planned"),
			}},
			want: []string{"#413 to do, 2 hidden"},
		},
		"GitHub counts more than it lists": {
			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 3), blockedSub("acme/platform", 414, 1)},
			by:   map[string][]forge.Blocker{"acme/platform#413": {blocker("acme/web", 7, "completed")}},
			want: []string{"#413 to do, after acme/web#7 done, 2 hidden", "#414 to do, 1 hidden"},
		},
		"GitHub lists more than it counted: a link made between the two answers": {
			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 1)},
			by:   map[string][]forge.Blocker{"acme/platform#413": {blocker("acme/web", 7, "completed"), blocker("acme/secret", 1, "")}},
			want: []string{"#413 to do, after acme/web#7 done, 1 hidden"},
		},
		"the order a handoff wrote, once with GitHub's": {
			subs: []forge.SubIssue{sub("acme/platform", 413, 0), sub("acme/platform", 414, 0), blockedSub("acme/platform", 415, 1)},
			by:   map[string][]forge.Blocker{"acme/platform#415": {blocker("acme/platform", 414, "")}},
			tasks: []v1alpha1.Task{
				task("aaaaaaa2", "acme/platform", 414, 0, comesAfter(413, 999)), // #999 is not in the project
				task("aaaaaaa3", "acme/platform", 415, 0, comesAfter(414, 413)),
			},
			want: []string{"#413 to do", "#414 to do, after acme/platform#413 to do", "#415 to do, after acme/platform#414 to do, after acme/platform#413 to do"},
		},
		"a change that Maku reverted, its issue still closed": {
			subs:  []forge.SubIssue{ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/platform", 414, 1)},
			by:    map[string][]forge.Blocker{"acme/platform#414": {blocker("acme/platform", 413, "completed")}},
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseReverted), pull(431), since(time.Hour))},
			want:  []string{"#413 reverted", "#414 to do, after acme/platform#413 reverted"},
		},
		"merged, then reopened with a task of its own again": {
			subs: []forge.SubIssue{sub("acme/platform", 413, 0), blockedSub("acme/platform", 414, 1)},
			by:   map[string][]forge.Blocker{"acme/platform#414": {blocker("acme/platform", 413, "")}},
			tasks: []v1alpha1.Task{
				task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), pull(431), since(time.Second)),
				task("aaaaaaa3", "acme/platform", 413, 5),
			},
			want: []string{"#413 to do", "#414 to do, after acme/platform#413 to do"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newForest()
			f.add("acme/platform", 412, tc.subs...)
			got, err := f.walker("acme/platform", "acme/web").walk(t.Context(), "acme/platform", 412)
			if err != nil {
				t.Fatal(err)
			}
			settle(got, tc.by, &pass{now: t0, live: byIssue(tc.tasks), served: map[string]string{"acme/platform": "acme/platform", "acme/web": "acme/web"}})
			if told := toldAll(got.members); !slices.Equal(told, tc.want) {
				t.Errorf("got  %s\nwant %s", strings.Join(told, "; "), strings.Join(tc.want, "; "))
			}
		})
	}
}

// blockerReads are the reads of what blocks the members, one for each repository that has a blocked one.
func blockerReads(r *rig) []string {
	var out []string
	for _, repo := range []string{"acme/platform", "acme/web"} {
		for _, c := range r.gh[repo].Calls() {
			if strings.HasPrefix(c, "blockers ") {
				out = append(out, repo+": "+c)
			}
		}
	}
	return out
}

func TestPollKeepsWhatBlocksAMember(t *testing.T) {
	r := sso(t)
	r.poll()
	if got := blockerReads(r); len(got) != 0 {
		t.Fatalf("a project with no link costs no read: %q", got)
	}

	platform, web := r.gh["acme/platform"], r.gh["acme/web"]
	platform.SetSubIssues(412, sub("acme/platform", 413, 0), blockedSub("acme/web", 7, 1), blockedSub("acme/platform", 414, 2), blockedSub("acme/platform", 415, 1))
	web.SetBlockers("acme/web#7", blocker("acme/platform", 413, ""))
	platform.SetBlockers("acme/platform#414", blocker("acme/platform", 413, ""), blocker("acme/web", 7, ""))
	r.after(time.Minute)
	members := func() string { return strings.Join(toldAll(r.must("acme/platform", 412).Status.Members), "; ") }
	want := "#413 to do; #7 to do, after acme/platform#413 to do; #414 to do, after acme/platform#413 to do, after acme/web#7 to do; #415 to do, 1 hidden"
	if members() != want {
		t.Fatalf("got  %s\nwant %s", members(), want)
	}
	if got, want := blockerReads(r), []string{"acme/platform: blockers acme/platform#414 acme/platform#415", "acme/web: blockers acme/web#7"}; !slices.Equal(got, want) {
		t.Fatalf("one read for each repository with a blocked member: %q, want %q", got, want)
	}

	written := r.must("acme/platform", 412).ResourceVersion
	platform.SetSubIssues(412, ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/web", 7, 1), blockedSub("acme/platform", 414, 2), blockedSub("acme/platform", 415, 1))
	platform.SetIssue(forge.Issue{Number: 413, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: t0})
	r.after(time.Second)
	if got := r.must("acme/platform", 412); got.ResourceVersion == written || !strings.HasPrefix(members(), "#413 done; #7 to do, after acme/platform#413 done; ") {
		t.Fatalf("a blocker that is done is written at once: %s", members())
	}

	platform.FailBlockers(errors.New("boom"))
	last := members()
	platform.SetSubIssues(412, blockedSub("acme/platform", 414, 2))
	r.after(time.Minute)
	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable || members() != last {
		t.Fatalf("a failed read keeps the last mirror: %+v, %s", c, members())
	}
}

// An issue may wait for one of another repository, and the check before its start reads the Project, not GitHub
// again. So the poller looks there for what no task records: a revert made with GitHub's button.
func TestPollLooksForARevertInAnotherRepository(t *testing.T) {
	merged := func(t *v1alpha1.Task) {
		at := metav1.NewTime(t0.Add(-2 * time.Hour))
		t.Status.Phase, t.Status.PullRequest = v1alpha1.PhaseDone, &v1alpha1.PullRequestRef{Number: 31, MergedAt: &at, MergeCommitSHA: "abc"}
	}
	web7 := task("aaaaaaa2", "acme/web", 7, 90, merged)
	r := sso(t, &web7)
	platform, web := r.gh["acme/platform"], r.gh["acme/web"]
	platform.SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/web", 7, 0), blockedSub("acme/platform", 414, 1))
	platform.SetBlockers("acme/platform#414", blocker("acme/web", 7, "completed"))
	members := func() string { return strings.Join(toldAll(r.must("acme/platform", 412).Status.Members), "; ") }
	r.poll()
	if want := "#413 to do; #7 done; #414 to do, after acme/web#7 done"; members() != want {
		t.Fatalf("got  %s\nwant %s", members(), want)
	}
	if !web.RevertsSince().Equal(t0.Add(-2*time.Hour)) || !platform.RevertsSince().IsZero() {
		t.Fatalf("reverts read since %s in acme/web, %s in acme/platform: want those since the merge, and none where no other repository waits",
			web.RevertsSince(), platform.RevertsSince())
	}

	web.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: t0.Add(-time.Hour), Body: "Reverts acme/web#31"})
	r.after(time.Minute)
	if want := "#413 to do; #7 reverted; #414 to do, after acme/web#7 reverted"; members() != want {
		t.Fatalf("got  %s\nwant %s", members(), want)
	}

	web.SetRevertsError(errors.New("boom"))
	r.after(time.Minute)
	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionFalse {
		t.Fatalf("a search that failed found no revert: %+v", c)
	}
	// Once the issue has begun, nobody asks any more.
	begun := task("aaaaaaa3", "acme/platform", 414, 1)
	if err := r.c.Create(t.Context(), &begun); err != nil {
		t.Fatal(err)
	}
	r.after(time.Minute)
	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionTrue {
		t.Fatalf("reverts were read for an issue that runs: %+v", c)
	}
}
