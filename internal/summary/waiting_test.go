// SPDX-License-Identifier: Apache-2.0

package summary_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/summary"
)

const (
	issueURL = "https://github.com/Smana/cloud-native-ref/issues/2266"
	prURL    = "https://github.com/Smana/cloud-native-ref/pull/2267"
)

// taskView is a room whose last facts are f, as sub sees it. The GitHub standing is the caller's policy
// standing where the action happens: a caller who may close the room is taken to be able to write its
// repository, which is what a merge need asks (CD26).
func taskView(f envelope.TaskFacts, sub policy.Subject) summary.Summary {
	factory := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
	st := summary.Fold([]envelope.Event{ev(1, envelope.StateChanged, factory, envelope.TaskStatePayload(f))})
	return summary.View(st, "r", "https://rooms.example/r/r", sub,
		summary.GitHubStanding{MayWrite: policy.Allowed(sub, policy.Close)}, 0, time.Now())
}

// #59: a generated command run from another checkout would act on that checkout's repository.
func TestEveryGeneratedGhCommandNamesItsRepository(t *testing.T) {
	s := taskView(envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 2266, URL: issueURL}}, owner())
	var seen int
	for _, a := range s.Actions {
		if strings.Contains(a.CLI, "gh ") {
			seen++
			if !strings.Contains(a.CLI, "--repo Smana/cloud-native-ref") {
				t.Fatalf("no --repo: %q", a.CLI)
			}
		}
	}
	if seen == 0 {
		t.Fatal("the owner is offered no gh command to check")
	}
}

// #59: every phase the task waits in says why and what comes next.
func TestEveryWaitingPhaseHasAReasonAndANextStep(t *testing.T) {
	waits := []envelope.TaskFacts{
		{Phase: "Queued"}, {Phase: "Queued", Reason: "waiting_run_slot"}, {Phase: "Queued", Reason: "waiting_daily_budget"},
		{Phase: "Queued", Reason: "waiting_human_priority"}, {Phase: "Queued", Reason: "waiting_upkeep_review_wip"},
		{Phase: "Queued", Reason: "waiting_human_driver"}, {Phase: "AwaitingCI"}, {Phase: "AwaitingCI", Reason: "ci_pending"}, {Phase: "AwaitingCI", Reason: "holdout_pending"},
		{Phase: "AwaitingHuman"}, {Phase: "AwaitingHuman", Reason: "policy_pending"}, {Phase: "AwaitingHuman", Reason: "not_mergeable"},
		{Phase: "Escalated", Reason: "stuck"}, {Phase: "Escalated", Reason: "ci_red"}, {Phase: "Escalated", Reason: "budget-upkeep"}, {Phase: "Escalated", Reason: "never_heard_of_it"},
	}
	for _, f := range waits {
		s := taskView(f, watcher())
		if s.Status.Reason == "" || s.Status.Next == "" {
			t.Errorf("%s/%s: reason %q, next %q", f.Phase, f.Reason, s.Status.Reason, s.Status.Next)
		}
	}
	for _, reason := range []string{"waiting_human_priority", "waiting_upkeep_review_wip", "budget-upkeep"} {
		why, next := summary.Waiting(&envelope.TaskFacts{Phase: "Queued", Reason: reason})
		if why == "" || why == reason || next == "" {
			t.Errorf("summary.Waiting(%q) = (%q, %q), want non-raw prose and next step", reason, why, next)
		}
	}
	if s := taskView(envelope.TaskFacts{Phase: "AwaitingCI", Reason: "holdout_pending"}, watcher()); !strings.Contains(s.Status.Next, "holdout checks report") {
		t.Errorf("holdout_pending has its own next step: %q", s.Status.Next)
	}
	if s := taskView(envelope.TaskFacts{Phase: "AwaitingCI", Reason: "proof_pending"}, watcher()); !strings.Contains(s.Status.Next, "renders the manifests reports") {
		t.Errorf("proof_pending has its own next step: %q", s.Status.Next)
	}
	if s := taskView(envelope.TaskFacts{Phase: "AwaitingCI", Reason: "holdout_pending"}, watcher()); !strings.Contains(s.Status.Next, "until merge.awaitingCIFor (24h unless set), or 30 minutes when the policy is in shadow") {
		t.Errorf("holdout_pending says the bound ends the wait: %q", s.Status.Next)
	}
	if s := taskView(envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "ci_wait_expired"}, watcher()); !strings.Contains(s.Status.Next, "a maintainer takes it from here") {
		t.Errorf("ci_wait_expired hands the task to a human: %q", s.Status.Next)
	}
	if s := taskView(envelope.TaskFacts{Phase: "Implementing"}, watcher()); s.Status.Reason != "" || s.Status.Next != "" {
		t.Errorf("a running task is not waiting: %+v", s.Status)
	}
	long := taskView(envelope.TaskFacts{Phase: "Escalated", Reason: strings.Repeat("x", 5000)}, watcher())
	if len([]rune(long.Status.Reason)) > 300 {
		t.Errorf("the reason is unbounded: %d runes", len([]rune(long.Status.Reason)))
	}
}

// #51: a PR waiting on the maintainer's merge is a need, with how to merge under the ruleset.
func TestAwaitingHumanOnAMergeNeedsTheMaintainerAndSaysHow(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", Issue: &envelope.IssueFact{Number: 2266, URL: issueURL},
		PR: &envelope.PRFact{Number: 2267, URL: prURL}}
	got := taskView(f, owner()).NeedsYou
	if len(got) != 1 || got[0].Kind != "merge" || got[0].URL != prURL ||
		!strings.Contains(got[0].What, "#2267") || !strings.Contains(got[0].What, "bypass") ||
		!strings.Contains(got[0].What, "gh pr merge 2267 --squash --admin --repo Smana/cloud-native-ref") {
		t.Fatalf("needs you: %+v", got)
	}
	if got := taskView(f, watcher()).NeedsYou; len(got) != 0 {
		t.Fatalf("a watcher cannot merge: %+v", got)
	}
	f.PR = nil
	if got := taskView(f, owner()).NeedsYou; len(got) != 0 {
		t.Fatalf("no PR, nothing to merge: %+v", got)
	}
	f.PR = &envelope.PRFact{Number: 2267, URL: prURL}
	f.Phase = "Reviewing"
	if got := taskView(f, owner()).NeedsYou; len(got) != 0 {
		t.Fatalf("not waiting yet: %+v", got)
	}
}

// Only a repository admin can bypass the ruleset: the text says who, not "you".
func TestTheMergeNeedNamesWhoCanBypass(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", PR: &envelope.PRFact{Number: 2267, URL: prURL}}
	got := taskView(f, owner()).NeedsYou
	if len(got) != 1 || !strings.Contains(got[0].What, "a maintainer with admin on Smana/cloud-native-ref merges PR #2267") {
		t.Fatalf("%+v", got)
	}
}

// No repository to name: no gh command at all, rather than one that acts on the wrong checkout.
func TestNoRepositoryNoGhCommand(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", Issue: &envelope.IssueFact{Number: 2266}, PR: &envelope.PRFact{Number: 2267}}
	s := taskView(f, owner())
	for _, a := range s.Actions {
		if a.Kind == "stop" || strings.Contains(a.CLI, "gh ") {
			t.Fatalf("a gh command with no repository: %+v", a)
		}
	}
	if len(s.NeedsYou) != 1 || strings.Contains(s.NeedsYou[0].What, "gh ") || !strings.Contains(s.NeedsYou[0].What, "bypass") {
		t.Fatalf("%+v", s.NeedsYou)
	}
}

// CD22: a first run yielding to a revision says so in words of its own, and what comes next.
func TestTheRevisionFirstReasonHasProseAndAStep(t *testing.T) {
	why, next := summary.Waiting(&envelope.TaskFacts{Phase: "Queued", Reason: "waiting_revision_first"})
	if why == "" || why == "waiting_revision_first" || next == "" {
		t.Fatalf("%q %q", why, next)
	}
	if !strings.Contains(why, "revision") || !strings.Contains(next, "revision") {
		t.Fatalf("the words name what it waits for: %q %q", why, next)
	}
}

func TestTheIssueTitleIsCarried(t *testing.T) {
	s := taskView(envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 1, URL: issueURL, Title: "docs: fix it"}}, watcher())
	if s.Status.Issue.Title != "docs: fix it" {
		t.Fatalf("%+v", s.Status.Issue)
	}
}

// With approveToMerge, an agent pull request's one action is a maintainer's approval of the head
// they read (AM3, #301): the need says so, with the commit_id form, and no bypass or --admin.
func TestAMergeNeedAnApprovalReturnsSaysApprove(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", MergeByApproval: true, PR: &envelope.PRFact{Number: 2267, URL: prURL}}
	got := taskView(f, owner()).NeedsYou
	if len(got) != 1 || got[0].Kind != "merge" || !got[0].Approve {
		t.Fatalf("%+v", got)
	}
	w := got[0].What
	for _, s := range []string{"a maintainer approves PR #2267", "commit_id=<sha>", "gh api repos/Smana/cloud-native-ref/pulls/2267/reviews"} {
		if !strings.Contains(w, s) {
			t.Fatalf("want %q in %q", s, w)
		}
	}
	if strings.Contains(w, "bypass") || strings.Contains(w, "--admin") {
		t.Fatalf("the bypass text on an approve-to-merge PR: %q", w)
	}

	head := "3f9c1e2a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e"
	f.PR.Head = head
	got = taskView(f, owner()).NeedsYou
	if len(got) != 1 || got[0].Head != head || !strings.Contains(got[0].What, "commit_id="+head) || strings.Contains(got[0].What, "<sha>") {
		t.Fatalf("want real head %q in need, got %+v", head, got)
	}

	if bad := summary.ApproveHow("Smana/cloud-native-ref", 2267, "`evil`"); !strings.Contains(bad, "commit_id=<sha>") {
		t.Fatalf("invalid head must fall back to <sha>: %q", bad)
	}
}

// Under approveToMerge the NEXT box says what the "Needs you" line says: review, then approve the
// current commit or close the pull request, and the merger App merges that commit. Without the
// switch, the class_unarmed text stays the merge by hand.
func TestTheNextStepUnderApproveToMergeSaysApprove(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "class_unarmed", MergeByApproval: true, PR: &envelope.PRFact{Number: 2267, URL: prURL}}
	st := taskView(f, owner()).Status
	for _, s := range []string{st.Reason, st.Next} {
		if !strings.Contains(s, "approve") || strings.Contains(s, "reviews and merges") {
			t.Fatalf("reason %q next %q", st.Reason, st.Next)
		}
	}
	if !strings.Contains(st.Next, "approves the current commit or closes the pull request") || !strings.Contains(st.Next, "the merger App merges that commit") {
		t.Fatalf("next %q", st.Next)
	}
	f.MergeByApproval = false
	st = taskView(f, owner()).Status
	if st.Reason != "the factory does not merge under this policy: a maintainer reviews and merges it" ||
		st.Next != "a maintainer reviews and merges or closes the pull request on GitHub" {
		t.Fatalf("without approveToMerge: reason %q next %q", st.Reason, st.Next)
	}
}

// Final review I1: under approveToMerge an approval arms a head with an unreadable file on GitHub's
// list of its files, so diff_unreadable's NEXT box asks for the inspection and the approval, not a
// merge by hand; without the switch it keeps the merge by hand.
func TestTheUnreadableFileStepUnderApproveToMergeSaysApprove(t *testing.T) {
	f := envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "diff_unreadable", MergeByApproval: true, PR: &envelope.PRFact{Number: 2267, URL: prURL}}
	st := taskView(f, owner()).Status
	for _, s := range []string{st.Reason, st.Next} {
		if !strings.Contains(s, "inspects") || !strings.Contains(s, "approves the current commit") || strings.Contains(s, "by hand") {
			t.Fatalf("reason %q next %q", st.Reason, st.Next)
		}
	}
	f.MergeByApproval = false
	if st = taskView(f, owner()).Status; !strings.Contains(st.Next, "merges by hand") {
		t.Fatalf("without approveToMerge: next %q", st.Next)
	}
}

// A pull request holding a commit no run of the task reported waits on the one path that takes it: a
// repository admin's bypass, and both the NEXT box and the step say so in one sentence, with the
// reason. Waiting is the door the factory's issue comment reads, so the two surfaces cannot diverge.
func TestTheHumanCommitStepSaysWhy(t *testing.T) {
	f := &envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "human_commit_in_pr",
		PR: &envelope.PRFact{Number: 42, URL: "https://github.com/o/r/pull/42"}}
	_, next := summary.Waiting(f)
	for _, want := range []string{"a person pushed a commit the factory cannot vouch for", "only a repository admin can merge it", "bypass rules", "--admin"} {
		if !strings.Contains(next, want) {
			t.Fatalf("next %q lacks %q", next, want)
		}
	}
	step := summary.StepFor(summary.StepIn{Phase: "AwaitingHuman", Reason: "human_commit_in_pr", PR: 42,
		PRURL: "https://github.com/o/r/pull/42", CanClose: true})
	if step == nil || step.Kind != summary.StepPR || step.Approve ||
		!strings.Contains(step.Label, "a repository admin merges PR #42") ||
		!strings.Contains(step.Label, "a person pushed a commit the factory cannot vouch for") {
		t.Fatalf("step: %+v", step)
	}
	// The room says it too: the next step is the facts', not the renderer's.
	if s := taskView(*f, owner()); s.Status.Next != next {
		t.Fatalf("the room's next %q, the door's %q", s.Status.Next, next)
	}
	// It stays a step for the caller who may close the room, and is none for anyone else.
	if got := taskView(*f, watcher()).Step; got != nil {
		t.Fatalf("a watcher's step: %+v", got)
	}
}

// A maintainer's approval the factory shows with merge.approveToMerge off prefixes the reason's own
// next step with who approved which commit, apart from the agent reviewer's verdict; an older
// commit's says new commits landed since. The reason's own words and next step stand.
func TestAShownApprovalNamesWhoAndWhichCommit(t *testing.T) {
	pr := func(by, commit, stale string) *envelope.PRFact {
		return &envelope.PRFact{Number: 2267, URL: prURL, ApprovedBy: by, ApprovedCommit: commit, ApprovalStale: stale}
	}
	sha := "0123456789abcdef0123456789abcdef01234567"
	const merges = "a maintainer reviews and merges or closes the pull request on GitHub"
	for name, tc := range map[string]struct {
		f         envelope.TaskFacts
		why, next string
	}{
		"approved": {envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "shadow_would_arm", PR: pr("smana", sha, "")},
			"it would auto-merge, and the merge gate is in shadow", "approved by @smana at commit `0123456`; " + merges},
		"stale": {envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "shadow_would_arm", PR: pr("smana", sha, "older_commit")},
			"it would auto-merge, and the merge gate is in shadow", "@smana's approval is of commit `0123456`, an older commit: new commits since; " + merges},
		"before the runs ended": {envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "shadow_would_arm", PR: pr("smana", sha, "before_runs_ended")},
			"it would auto-merge, and the merge gate is in shadow", "@smana approved commit `0123456` before the factory's last push ended: approve it again; " + merges},
		"by hand": {envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "human_commit_in_pr", PR: pr("smana", sha, "")},
			"it holds a commit no run of the task reported", "approved by @smana at commit `0123456`; a person pushed a commit"},
		"no approver": {envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "maintainer_approved", PR: pr("", "", "")},
			"a maintainer approved it", merges},
	} {
		why, next := summary.Waiting(&tc.f)
		if why != tc.why || !strings.HasPrefix(next, tc.next) {
			t.Errorf("%s: %q → %q", name, why, next)
		}
	}
}

func TestChangesRequestedUnderApprovalSaysApproveAgain(t *testing.T) {
	_, next := summary.Waiting(&envelope.TaskFacts{
		Phase: "AwaitingHuman", Reason: "changes_requested", MergeByApproval: true,
		PR: &envelope.PRFact{Number: 12},
	})
	if !strings.Contains(next, "approves the current head again") || strings.Contains(next, "--admin") {
		t.Fatalf("unexpected next step: %q", next)
	}
}

// A retry of an unanswered question runs on its assumption, but a plan-first task shows a plan for approval first.
func TestWhatARetryOfAQuestionDoes(t *testing.T) {
	for outcome, want := range map[string]string{
		"":           "to proceed on ",
		"change":     "to proceed on ",
		"plan-first": "to see a plan for approval",
	} {
		f := envelope.TaskFacts{Phase: "Escalated", Reason: "needs_author", Outcome: outcome, Issue: &envelope.IssueFact{Number: 2266, URL: issueURL}}
		n, ok := summary.QuestionNeed(&f)
		_, next := summary.Waiting(&f)
		for from, got := range map[string]string{"need": n.What, "next": next} {
			if !ok || !strings.Contains(got, "`/factory retry` "+want) {
				t.Errorf("outcome %q, %s: %q, want %q", outcome, from, got, want)
			}
		}
	}
}
