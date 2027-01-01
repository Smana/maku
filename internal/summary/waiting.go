// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/Smana/maku/internal/envelope"
	reasonwords "github.com/Smana/maku/internal/factory/reasons"
	"github.com/Smana/maku/internal/policy/matrix"
)

// maxReason bounds a reason shown as the factory wrote it, in runes.
const maxReason = 200

// repoRE reads owner/name out of a validated github.com issue or pull request URL
// (envelope.TaskFacts.Validate).
var repoRE = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/(?:issues|pull)/[0-9]+$`)

// Repo is the owner/name the task facts' PR or issue URL names, or "": the
// repository the stop and merge commands pass as --repo.
func Repo(f *envelope.TaskFacts) string { return repoOf(f) }

// repoOf is the repository a task's issue or pull request lives in, "" when the facts name neither.
// Every generated gh command passes it as --repo: run from another checkout, the command would
// otherwise act on that checkout's issue of the same number (#59).
func repoOf(f *envelope.TaskFacts) string {
	if f == nil {
		return ""
	}
	for _, u := range []string{urlOf(f.PR), urlOfIssue(f.Issue)} {
		if m := repoRE.FindStringSubmatch(u); m != nil {
			return m[1]
		}
	}
	return ""
}

func urlOf(p *envelope.PRFact) string {
	if p == nil {
		return ""
	}
	return p.URL
}

func urlOfIssue(i *envelope.IssueFact) string {
	if i == nil {
		return ""
	}
	return i.URL
}

// MergeHow is how pull request n is merged under the repository ruleset (agent-branches
// restricts updates on every branch but agent/**, so an approval alone leaves "Merging is
// blocked"): only a repository admin can bypass it, so the text names who (#51). Without a
// repository it gives the bypass box alone rather than a gh command that would act on whichever
// checkout it runs from (#59). byApproval selects the approval's sentence instead (ApproveHow): the
// gate merges the head a maintainer approved, so no renderer can print the bypass for it (AM3,
// fast-follow 1). The bypass sentence is the by-hand hand-offs' alone — human_commit_in_pr above all,
// where the push check reads the same head the same way after any approval, so only an admin's merge
// takes it — and nextStep says that reason in so many words.
func MergeHow(repo string, n int, byApproval bool, head ...string) string {
	if byApproval {
		return ApproveHow(repo, n, head...)
	}
	if repo == "" {
		return fmt.Sprintf("a maintainer with admin on the repository merges PR #%d: the ruleset blocks a plain merge, so tick \"bypass rules\" on the PR page", n)
	}
	return fmt.Sprintf("a maintainer with admin on %s merges PR #%d: the ruleset blocks a plain merge, so tick \"bypass rules\" on the PR page, or run `gh pr merge %d --squash --admin --repo %s`",
		repo, n, n, repo)
}

// MergeHowAfter is MergeHow for a hand-off with reason: a hold that protects something is cleared
// before the merge, so the sentence never sends an admin past it. The hand-off comment and the merge
// need both read it.
func MergeHowAfter(reason, repo string, n int, byApproval bool, head ...string) string {
	first := ""
	switch reason {
	case "closes_parent":
		first = "first remove the parent issue's closing word from the pull request, or the merge closes the parent; then "
	case "held":
		first = "first a maintainer removes the `factory/hold` label, and the gate decides again; if it still waits after that, "
	case "labels_truncated":
		first = "first check that the pull request does not carry the `factory/hold` label; then "
	case "contract_check_unset":
		first = "first check that the task's contract tests pass on this head and that the pull request does not change them; then "
	case "ci_cancelled":
		first = "first re-run the cancelled check and see it pass; then "
	}
	return first + MergeHow(repo, n, byApproval, head...)
}

// ApproveHow is how pull request n is merged when a maintainer's approval returns it to the gate
// (human path AM3): approve the head read, by its commit, since an approval sent without one binds
// to whatever the head is when it arrives (#301). The merger merges that head.
func ApproveHow(repo string, n int, head ...string) string {
	if repo == "" {
		return fmt.Sprintf("a maintainer approves PR #%d: approve the head you read on the PR page; the merger merges that head", n)
	}
	sha := "<sha>"
	if len(head) > 0 && head[0] != "" && envelope.ValidCommit(head[0]) {
		sha = head[0]
	}
	return fmt.Sprintf("a maintainer approves PR #%d: approve the head you read on the PR page, or run `gh api repos/%s/pulls/%d/reviews -f commit_id=%s -f event=APPROVE`; the merger merges that head",
		n, repo, n, sha)
}

// MergeNeed is the merge need's prose alone: the standing is the derivation's (CD26), the sentence is the
// gate's. When the facts say an approval returns the hand-off, the sentence is ApproveHow's and
// Need.Approve is set, so no renderer can print the bypass for it (AM3, fast-follow 1).
func MergeNeed(f *envelope.TaskFacts) (Need, bool) {
	if f == nil || f.Phase != "AwaitingHuman" || f.PR == nil || f.PR.Number <= 0 {
		return Need{}, false
	}
	n := Need{Kind: NeedMerge, Type: TypeReview, ID: fmt.Sprint(f.PR.Number), URL: f.PR.URL,
		Head: f.PR.Head,
		What: MergeHowAfter(f.Reason, repoOf(f), f.PR.Number, f.MergeByApproval, f.PR.Head)}
	if f.MergeByApproval {
		n.Approve = true
	}
	return n, true
}

// QuestionNeed is the needs_author prose alone (SC8): the issue's author answers by editing the issue.
func QuestionNeed(f *envelope.TaskFacts) (Need, bool) {
	if f == nil || f.Phase != "Escalated" || f.Reason != "needs_author" || f.Issue == nil || f.Issue.Number <= 0 {
		return Need{}, false
	}
	who := "the issue's author"
	if f.Issue.Author != "" {
		who = "@" + f.Issue.Author
	}
	n := Need{Kind: NeedQuestion, Type: TypeQuestion, Act: "answer", ID: fmt.Sprint(f.Issue.Number), URL: f.Issue.URL, Author: f.Issue.Author,
		PlanFirst: planFirst(f)}
	n.What = fmt.Sprintf("%s answers the scoper's question by editing issue #%d, then a maintainer re-applies `factory/ready`; or a maintainer comments `/factory retry` %s", who, f.Issue.Number, n.UnansweredRetry())
	return n, true
}

// planFirst: the task's plan waits for approval before any code.
func planFirst(f *envelope.TaskFacts) bool { return f.Outcome == "plan-first" }

// UnansweredRetry is what a retry does with a question need nobody answered, as every view says it.
func (n Need) UnansweredRetry() string {
	if n.PlanFirst {
		return retryShowsPlan
	}
	return "to proceed on its assumption"
}

// retryShowsPlan is what a plan-first task's retry is for, after a question.
const retryShowsPlan = "to see a plan for approval"

// Merge is the need of a task that waits for a maintainer's merge, for a caller who may close the room:
// the standing-checked wrapper a room row and the summary's neighbours use. needs/v1 decides a merge on
// the caller's GitHub standing instead (CD26); MergeNeed is the prose both read.
func Merge(f *envelope.TaskFacts, sub matrix.Subject) (Need, bool) {
	if !matrix.Allowed(sub, matrix.Close) {
		return Need{}, false
	}
	return MergeNeed(f)
}

// Answer is the need of a task the scoper bounced (scoper design SC8), for a caller who may close the
// room. A public issue's author cannot reach the rooms, so the need is the room owner's, as a merge is,
// and it names the author. QuestionNeed is its prose.
func Answer(f *envelope.TaskFacts, sub matrix.Subject) (Need, bool) {
	if !matrix.Allowed(sub, matrix.Close) {
		return Need{}, false
	}
	return QuestionNeed(f)
}

// reasons projects this summary's wait-reason subset of the shared table.
func reasons() map[string]string { return reasonwords.Longs(summaryReasonCodes...) }

var summaryReasonCodes = []string{
	"waiting_run_slot",
	"waiting_revision_first",
	"waiting_active_tasks",
	"waiting_review_wip",
	"waiting_upkeep_review_wip",
	"waiting_human_priority",
	"waiting_daily_budget",
	"waiting_project_paused",
	"waiting_project_amount",
	"waiting_task_limit",
	"waiting_room_log",
	"waiting_broker_permission",
	"budget-upkeep",
	"ci_pending",
	"changes_requested",
	"fork_pull_request",
	"push_unrecorded",
	"approval_settling",
	"adopted_head_moved",
	"adopt_ref_invalid",
	"adoption_unread",
	"not_adopted_author",
	"branch_not_allowed",
	"label_missing",
	"label_not_adopted",
	"release_age_pending",
	"release_age_red",
	"holdout_pending",
	"proof_pending",
	"proof_red",
	"proof_unreadable",
	"proof_unseen",
	"proof_fields",
	"holdout_red",
	"ci_wait_expired",
	"merge_gate_off",
	"policy_pending",
	"policy_absent",
	"maintainer_approved",
	"approval_stale",
	"reentered_approved",
	"reentered_audit_answered",
	"reentered_day_turned",
	"reentered_ready",
	"reentered_unpaused",
	"draft_pr",
	"draft_mode_mismatch",
	"not_mergeable",
	"gate_path",
	"class_unarmed",
	"no_policy_matched",
	"reviewer_verdict_missing",
	"policy_unavailable",
	"policy_invalid",
	"approval_required",
	"steering_path",
	"upkeep_path",
	"skill_path",
	"unchecked_change",
	"verdict_stale",
	"human_commit_in_pr",
	"head_unreported",
	"closes_parent",
	"shadow_would_arm",
	"audit_pending",
	"audit_sample",
	"auto_merge_cap",
	"held",
	"ledger_truncated",
	"stuck",
	"ci_red",
	"ci_cancelled",
	"secret_scan_red",
	"review_rounds_exhausted",
	"no_verdict",
	"budget-task",
	"resume_budget",
	"run_unschedulable",
	"pod_lost",
	"deadline",
	"agent_error",
	"model_unavailable_billing",
	"model_unavailable_auth",
	"model_unavailable_quota",
	"scoper_failed",
	"agent_stuck",
	"judge_impossible",
	"stalled",
	"not_met",
	"needs_author",
	"contract_invalid",
	"contract_disputed",
	"contract_too_large",
	"contract_check_unset",
	"contract_modified",
	"contract_unread",
	"contract_push_unrecorded",
	"split_proposed",
	"plan_review",
	"plan_missing",
	"plan_revision_limit",
	"budget-family",
	"children_merged",
	"child_dropped",
	"dependency_dropped",
	"issue_edited",
	"family_dropped",
	"parent_not_split",
	"parent_missing",
	"no_pr",
	"no_change",
	"committed_no_pr",
	"uncommitted_no_pr",
	"pushed_no_pr",
	"push_refused",
	"push_awaiting_approval",
	"scope_changed",
	"loop_unsupported",
}

// approvalReasons is the prose of the reasons whose words differ when a maintainer's approval
// returns the hand-off (TaskFacts.MergeByApproval): no one merges by hand, the merger App does.
func approvalReasons() map[string]string {
	return map[string]string{
		"class_unarmed":            "the factory does not merge under this policy on its own: it merges once a maintainer approves the current commit",
		"no_policy_matched":        "no merge policy of the repository holds on this diff: it merges once a maintainer approves the current commit",
		"reviewer_verdict_missing": "no reviewer read this change, and the checks of its policy do not judge it",
		"diff_unreadable":          "a changed file could not be read, so the gate cannot prove the diff: it merges once a maintainer inspects that file and approves the current commit",
	}
}

// ApprovalReason is r's prose when an approval returns the hand-off, "" when r reads the same
// either way. The factory's WaitingForApproval reads it, so the issue comment and the room agree.
func ApprovalReason(r string) string { return approvalReasons()[r] }

// Reasons lists the wait reasons the summary has prose for, so the factory's narration can be
// held to them (a test in internal/factory/narrate).
func Reasons() []string {
	var out []string
	for r := range reasons() {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

const escalatedNext = "a maintainer comments `/factory retry` on the issue to run it again, or pushes to the branch"

// escalatedNoIssueNext is an Escalated task's next step when it has no GitHub issue (e.g. a routine
// or API task): commenting on an issue does not apply.
const escalatedNoIssueNext = "a maintainer runs `maku retry` (or retries from the room) to run it again, or discards it"

// capHeldNext is an Escalated task's next step when its task cap holds (TaskFacts.RetryHeld).
const capHeldNext = "a maintainer comments `/factory retry deeper` when a deeper workflow is offered, or opens a new task with a higher cap: a plain retry would stop at the same cap"

// capHeldNoIssueNext is capHeldNext when the task has no GitHub issue.
const capHeldNoIssueNext = "a maintainer runs `maku retry --deeper` when a deeper workflow is offered, or discards it: a plain retry would stop at the same cap"

// approveNext is an AwaitingHuman pull request's next step when a maintainer's approval returns it.
const approveNext = "a maintainer reviews, then approves the current commit or closes the pull request on GitHub; the merger App merges that commit"

// humanCommitNext is an AwaitingHuman pull request holding a commit no run of the task reported. The
// factory neither fixes nor merges on top of it (human_commit_in_pr, a by-hand reason no approval
// returns), so a repository admin's bypass is the one path left, and the sentence says why before how:
// the bypass never stands alone for this hand-off (fast-follow 1).
const humanCommitNext = "a person pushed a commit the factory cannot vouch for, so only a repository admin can merge it: read that commit, then tick \"bypass rules\" on the PR page, or run `gh pr merge --admin`"

// headUnreportedNext is head_unreported's next step (gmmrmund): the gate refuses every approval of a
// head no implementer run reported (R02), so the sentence says an approval does not merge it, what does,
// and the admin's bypass, the one path a maintainer has meanwhile.
const headUnreportedNext = "an approval does not merge it until the room reports this head: the task goes back to the merge gate when a run of the task reports it, and an approval of it then merges it; meanwhile a maintainer with admin can read the diff, then tick \"bypass rules\" on the PR page, or run `gh pr merge --admin`"

// nextStep is the next step f's reason has of its own; "" leaves it to the phase's default. byApproval
// is TaskFacts.MergeByApproval: a step that would merge by hand says approve instead.
func nextStep(f *envelope.TaskFacts) string {
	reason, byApproval := f.Reason, f.MergeByApproval
	switch reason {
	case "waiting_daily_budget":
		return "nothing to do: it resumes after 00:00 UTC"
	case "waiting_revision_first":
		return "nothing to do: it starts once no revision waits for the slot"
	case "secret_scan_red":
		return "a maintainer revokes the leaked key and closes the pull request; the factory does not retry"
	case "ci_pending":
		return "nothing to do: the task goes on when CI finishes"
	case "push_unrecorded":
		return "nothing to do: the task goes on when GitHub records the push, or hands off after 10 minutes"
	case "approval_settling": // the comment's own words
		return reasonwords.For(reason).Next
	case "release_age_pending":
		return "nothing to do: the task goes on when the release age check passes"
	case "holdout_pending":
		return "nothing to do: the task goes on when the class's holdout checks report; a check that never reports keeps it waiting until merge.awaitingCIFor (24h unless set), or 30 minutes when the policy is in shadow"
	case "proof_pending":
		return "nothing to do: the task goes on when the check that renders the manifests reports; one that never reports keeps it waiting until merge.awaitingCIFor (24h unless set), or 30 minutes when the policy is in shadow"
	case "ci_wait_expired":
		if byApproval {
			return "a maintainer takes it from here: check the workflow of the checks named in the pull request comment, then approve the current commit or re-run them"
		}
		return "a maintainer takes it from here: check the workflow of the checks named in the pull request comment, then merge it or re-run them"
	case "verdict_stale":
		return "a maintainer reviews the current head, or the factory asks for a new review"
	case "scope_changed":
		if byApproval {
			return "a maintainer reads the revision's comment on the pull request and confirms the scope change by approving the current commit, or requests changes again"
		}
		return "a maintainer reads the revision's comment on the pull request and confirms the scope change by merging it, or requests changes again"
	case "human_commit_in_pr":
		return humanCommitNext
	case "head_unreported":
		return headUnreportedNext
	case "diff_unreadable":
		if byApproval { // the approval arms on GitHub's list of the files (final review I1)
			return "a maintainer inspects the unreadable file, then approves the current commit or closes the pull request on GitHub; the merger App merges that commit"
		}
	case "changes_requested":
		if byApproval {
			return "the agent revises it; to merge it as it stands, the reviewer approves the current head again: the merger merges it"
		}
	case "policy_absent", "policy_invalid", "closes_parent": // an approval alone merges none of them
		return reasonwords.For(reason).Next
	case "file_protected":
		if !byApproval { // with policy-bot, an approval merges it
			return reasonwords.For(reason).Next
		}
	case "gate_path": // the comment's own words: the ruleset bypass, and no approval
		return reasonwords.For(reason).Next
	case "contract_unread", "contract_push_unrecorded":
		return "nothing to do: the task goes on when GitHub answers"
	case "contract_modified":
		return "a maintainer reads the change to the contract's tests, then merges it or sends the task back"
	case "contract_invalid", "contract_disputed", "contract_too_large", "contract_check_unset":
		return "a maintainer reads the room, then decides whether to retry (`/factory retry`) or close it"
	case "split_proposed":
		return "a maintainer comments `/factory split` to approve the parts, or `/factory retry` to run the task whole"
	case "budget-family":
		return "the parts that merged stay merged: open the rest of the work as a new issue, or close this one"
	case "model_unavailable_billing", "model_unavailable_auth", "model_unavailable_quota":
		return "nothing to do while it is held: the task runs again by itself; if it escalates, fix the model provider (recharge the account, rotate the key, or wait out the quota), then a maintainer comments `/factory retry`"
	case "scoper_failed":
		return "a maintainer reads the room, then comments `/factory retry` to run the scoper again, or closes the issue"
	case "needs_author":
		retry := "to proceed on the scoper's assumption"
		if planFirst(f) {
			retry = retryShowsPlan
		}
		return "the issue's author edits the issue to answer and a maintainer re-applies `factory/ready`, or a maintainer comments `/factory retry` " + retry
	}
	next, _ := reasonwords.Next(reason)
	return next
}

// ApprovalLine is the maintainer's approval the factory shows with merge.approveToMerge off
// (PRFact.ApprovedBy), in words: who approved which commit — a human's approval, not the agent
// reviewer's verdict — or why it is stale: of an older commit, or before the factory's last push
// ended. "" when the facts name no approver.
func ApprovalLine(f *envelope.TaskFacts) string {
	if f == nil || f.Phase != "AwaitingHuman" || f.PR == nil || !envelope.ValidLogin(f.PR.ApprovedBy) {
		return ""
	}
	commit := f.PR.ApprovedCommit[:min(len(f.PR.ApprovedCommit), shortCommit)]
	switch f.PR.ApprovalStale {
	case "":
		return fmt.Sprintf("approved by @%s at commit `%s`", f.PR.ApprovedBy, commit)
	case envelope.ApprovalBeforeRunsEnded: // the head's commit, approved before the push of it was the factory's last
		return fmt.Sprintf("@%s approved commit `%s` before the factory's last push ended: approve it again", f.PR.ApprovedBy, commit)
	}
	of := "an older commit"
	if commit != "" {
		of = fmt.Sprintf("commit `%s`, an older commit", commit)
	}
	return fmt.Sprintf("@%s's approval is of %s: new commits since", f.PR.ApprovedBy, of)
}

// shortCommit is how many characters of a commit id a sentence shows, as GitHub does.
const shortCommit = 7

// Waiting is the reason and next step of a task that waits on something other than its own run;
// both are "" while it works or once it ended in a way that needs no one. A reason the map does
// not know is shown as written, bounded: it is the factory's own string, never an agent's.
//
// It is exported because the factory's hand-off comment reads the same sentence the room's NEXT box
// does (narrate reads it): a maintainer who reads GitHub and the room about one hand-off must not be
// told two things (CD21, fast-follow 1).
func Waiting(f *envelope.TaskFacts) (reason, next string) {
	return waiting(f, false)
}

// WaitingWithPolicyBot is Waiting with legacy policy-bot wording enabled.
func WaitingWithPolicyBot(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
	return waiting(f, policyBot)
}

// waitsFor is why a task waits for another issue, or for its release, and what ends the wait.
func waitsFor(w envelope.WaitsForFact) (reason, next string) {
	const anyway = ". To start it anyway, a maintainer comments `/factory retry`"
	name, is, again := AwaitedWords(w), "it is still open", ""
	switch w.Why {
	case envelope.WaitCircle:
		return name + " comes first, and it waits for this one too", "remove one of the links between them on GitHub" + anyway
	case envelope.WaitHidden:
		return name + " comes first", "remove that link on GitHub once its work is done" + anyway
	case envelope.WaitRelease: // a person makes it
		return name + " comes first, and it is not out yet",
			"the project's page says what that release still needs: this task starts by itself once its checks have passed" + anyway
	case envelope.WaitReverted:
		is, again = "its change was reverted", " again"
	}
	reason = name + " comes first, and " + is
	if w.Elsewhere {
		name = "that issue"
	}
	return reason, fmt.Sprintf("nothing to do: it starts once %s is merged%s, or closed as completed%s", name, again, again) + anyway
}

// AwaitedWords names the issue w is about, or its release. A room does not name one of another repository, which its
// readers may not be able to read.
func AwaitedWords(w envelope.WaitsForFact) string {
	switch {
	case w.Why == envelope.WaitHidden:
		return "an issue Maku can't see"
	case w.Why == envelope.WaitRelease:
		return "a release of another repository"
	case w.Elsewhere:
		return "an issue in another repository"
	}
	return fmt.Sprintf("#%d", w.Issue)
}

// AnywayWords is what a task no longer waits for once it starts anyway: every issue, w's by its number where a room
// names it.
func AnywayWords(w envelope.WaitsForFact) string {
	if w.Why == envelope.WaitHidden || w.Elsewhere {
		return "any other issue"
	}
	return AwaitedWords(w) + " or any other issue"
}

// BehindWords says how many tasks wait behind the one that asks about w, "" for none.
func BehindWords(w *envelope.WaitsForFact) string {
	switch {
	case w == nil || w.Behind == 0:
		return ""
	case w.Behind == 1:
		return ", and 1 more waits behind this one"
	}
	return fmt.Sprintf(", and %d more wait behind this one", w.Behind)
}

// DropWords is what a discard drops while a task asks about w: the task, and what waits behind it.
func DropWords(w *envelope.WaitsForFact) string {
	if w == nil || w.Behind == 0 {
		return "the task"
	}
	return fmt.Sprintf("all %d", 1+w.Behind)
}

// AskWords are what the task that asks about w lost with it, and what a maintainer's retry does then: a
// split asks about a part of its own (reason child_dropped), any other task about an issue it waited for.
func AskWords(reason string, w *envelope.WaitsForFact) (lost, retry string) {
	if reason == "child_dropped" {
		return "it was a part of this task" + BehindWords(w), "go on without it"
	}
	return "this task was waiting for it" + BehindWords(w), "start it anyway"
}

// LostWords is what became of the issue a task asks about, "" for one that is open.
func LostWords(w *envelope.WaitsForFact) string {
	switch {
	case w == nil:
	case w.Why == envelope.WaitReverted:
		return AwaitedWords(*w) + " was reverted"
	case w.Why == envelope.WaitDropped:
		return AwaitedWords(*w) + " was dropped"
	case w.Why == envelope.WaitMissing:
		return fmt.Sprintf("Maku can't find %s any more", AwaitedWords(*w))
	}
	return ""
}

func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
	if f == nil {
		return "", ""
	}
	why, known := reasonwords.Longs(f.Reason)[f.Reason]
	if known {
		why = reasonwords.For(f.Reason, policyBot).Long
	}
	if s := ApprovalReason(f.Reason); s != "" && f.MergeByApproval {
		why = s
	}
	if why == "" {
		why = holds()[f.Reason]
	}
	if why == "" && f.Reason != "" {
		why = f.Reason
		if r := []rune(why); len(r) > maxReason {
			why = string(r[:maxReason]) + "…"
		}
	}
	next = nextStep(f)
	switch f.Phase {
	case "Triaged": // on its way to a run, unless something comes first
		switch {
		case f.WaitsFor != nil:
			return waitsFor(*f.WaitsFor)
		case f.Reason == "":
			return "", ""
		}
	case "Queued":
		if why == "" {
			why = "queued for a run"
		}
		if next == "" {
			next = "nothing to do: the next run starts once the room and the factory are free"
			if _, ok := holds()[f.Reason]; ok {
				next = "hand the driver back or end the other run: the task's next run then starts"
			}
		}
	case "AwaitingCI":
		if why == "" {
			why = reasons()["ci_pending"]
		}
		if next == "" {
			next = "nothing to do: the task goes on when CI finishes"
		}
	case "AwaitingHuman":
		if why == "" {
			why = "the pull request is ready for a maintainer"
		}
		if next == "" {
			next = "a maintainer reviews and merges or closes the pull request on GitHub"
			if f.MergeByApproval {
				next = approveNext
			}
			if f.PR == nil {
				next = "a maintainer looks at the task's issue"
			}
		}
	case "Escalated":
		if w := LostWords(f.WaitsFor); w != "" {
			lost, retry := AskWords(f.Reason, f.WaitsFor)
			return w + "; " + lost, "a maintainer comments `/factory retry` to " + retry + ", or drops " + DropWords(f.WaitsFor) + " from its room"
		}
		if why == "" {
			why = "the factory could not finish the task"
		}
		if next == "" {
			hasIssue := f.Issue != nil && f.Issue.Number > 0
			switch {
			case f.RetryHeld && hasIssue: // F-4: a plain retry would stop at the same cap
				next = capHeldNext
			case f.RetryHeld:
				next = capHeldNoIssueNext
			case hasIssue:
				next = escalatedNext
			default:
				next = escalatedNoIssueNext
			}
		}
	default:
		return "", ""
	}
	if line := ApprovalLine(f); line != "" { // the reason's own next step stands, after who approved what
		next = line + "; " + next
	}
	return why, next
}
