// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
	summ "github.com/Smana/maku/internal/summary"
)

// waitReasons are the reasons a task waits or hands off with (merge gate, run end, queue holds):
// the summary shows each as prose, never the raw key.
var waitReasons = []string{
	"ci_pending", "merge_gate_off", "policy_pending", "policy_absent", "not_mergeable", "gate_path", "steering_path", "upkeep_path", "verdict_stale",
	"human_commit_in_pr", "shadow_would_arm", "auto_merge_cap", "stuck", "ci_red", "secret_scan_red", "review_rounds_exhausted",
	"no_verdict", "budget-task", "resume_budget", "run_unschedulable", "pod_lost", "deadline", "agent_error", "agent_stuck",
	"no_pr", "committed_no_pr", "uncommitted_no_pr", "pushed_no_pr", "scope_changed", "waiting_human_driver", "waiting_room_busy", "waiting_run_slot", "waiting_active_tasks", "waiting_review_wip", "waiting_revision_first",
	"release_age_pending", "release_age_red", "push_unrecorded", "changes_requested", "fork_pull_request",
	"not_adopted_author", "branch_not_allowed", "adoption_unread", "ci_cancelled", "adopted_head_moved", "adopt_ref_invalid",
	"approval_stale", "contract_invalid", "contract_too_large", "contract_check_unset", "contract_disputed", "contract_modified", "contract_unread", "contract_push_unrecorded",
	"label_missing", "label_not_adopted", "held", "waiting_daily_budget", "waiting_room_log", "waiting_broker_permission", "holdout_pending", "split_proposed", "budget-family",
	"budget-upkeep", "waiting_human_priority", "waiting_upkeep_review_wip", "draft_pr", "draft_mode_mismatch", "reentered_ready",
}

// The summary repeats the narration's prose (it may not import the factory): a reason added to
// one must reach the other.
func TestSummaryReasonsTrackNarrate(t *testing.T) {
	have := map[string]bool{}
	for _, r := range summ.Reasons() {
		have[r] = true
		if _, ok := reasons()[r]; !ok {
			t.Errorf("summary has prose for %q, which narrate does not know: renamed or removed?", r)
		}
	}
	for _, r := range waitReasons {
		if _, ok := reasons()[r]; !ok {
			t.Errorf("narrate does not know the wait reason %q", r)
		}
		// waiting_* holds are summary.holds(), not Reasons().
		if !have[r] && !strings.HasPrefix(r, "waiting_") {
			t.Errorf("the summary has no prose for the wait reason %q", r)
		}
	}
}

// #51: the comment that hands a PR to the maintainer says how to merge under the ruleset.
func TestWaitingForHumanSaysHowToMerge(t *testing.T) {
	tk := task()
	tk.Spec.Repository = "Smana/cloud-native-ref"
	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 2267, URL: "https://github.com/Smana/cloud-native-ref/pull/2267"}
	body := WaitingForHuman(tk, "policy_pending").Body
	if !strings.Contains(body, "gh pr merge 2267 --squash --admin --repo Smana/cloud-native-ref") || !strings.Contains(body, "bypass") {
		t.Fatalf("no merge instruction: %s", body)
	}
	tk.Status.PullRequest = nil
	if body := WaitingForHuman(tk, "policy_pending").Body; strings.Contains(body, "gh pr merge") {
		t.Fatalf("no PR, no merge instruction: %s", body)
	}
}

// WouldArmAdopted names a fence, sizes and a release age only when the class declares them.
func TestWouldArmAdoptedNamesWhatIsDeclared(t *testing.T) {
	tk := &v1alpha1.Task{}
	bare := WouldArmAdopted(tk, config.Class{}, meaning.Sentence{}, "deps-patch", "h", false, false).Body
	full := WouldArmAdopted(tk, config.Class{AllowedFiles: []string{"x"}, ReleaseAgeCheck: "age"}, meaning.Sentence{}, "deps-patch", "h", false, false).Body
	if strings.Contains(bare, "files and sizes") || strings.Contains(bare, "release-age") ||
		!strings.Contains(full, "files and sizes") || !strings.Contains(full, "release-age check") {
		t.Fatalf("bare %q full %q", bare, full)
	}
}

// The shadow comment names what the class's shape checked: a semver bump keeps its words, an added
// entry does not claim to be one.
func TestWouldArmAdoptedNamesTheShape(t *testing.T) {
	tk := &v1alpha1.Task{}
	for shape, c := range map[string]struct{ has, hasNot string }{
		"semver-patch": {"the diff a semver bump", "added entry"},
		"semver-minor": {"the diff a semver bump", "added entry"},
		"added-entry":  {"the diff one added entry with only appended lines in the class's companion files, its required label applied by a login the class adopts", "semver"},
	} {
		body := WouldArmAdopted(tk, config.Class{DiffShape: shape, AllowedFiles: []string{"x"}, RequiredLabel: "ready-to-merge"}, meaning.Sentence{}, "c", "h", false, false).Body
		if !strings.Contains(body, c.has) || strings.Contains(body, c.hasNot) {
			t.Errorf("%s: %q", shape, body)
		}
	}
}

// A hold protects something: the comment says to clear it before it says how to merge past the ruleset.
func TestTheHandOffCommentClearsTheHoldFirst(t *testing.T) {
	const merge = "a maintainer with admin on Smana/maku merges PR #12: the ruleset blocks a plain merge, so tick \"bypass rules\" on the PR page, or run `gh pr merge 12 --squash --admin --repo Smana/maku`"
	tk := task()
	tk.Spec.Repository = "Smana/maku"
	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/maku/pull/12"}
	for reason, want := range map[string]string{
		"closes_parent":        "first remove the parent issue's closing word from the pull request, or the merge closes the parent; then " + merge,
		"held":                 "first a maintainer removes the `factory/hold` label, and the gate decides again; if it still waits after that, " + merge,
		"labels_truncated":     "first check that the pull request does not carry the `factory/hold` label; then " + merge,
		"contract_check_unset": "first check that the task's contract tests pass on this head and that the pull request does not change them; then " + merge,
		"ci_cancelled":         "first re-run the cancelled check and see it pass; then " + merge,
		"policy_absent":        merge, "policy_invalid": merge, "merge_gate_off": merge, "ledger_truncated": merge, "file_protected": merge,
	} {
		_, got, _ := strings.Cut(WaitingForHuman(tk, reason).Body, "\n\nTo merge: ")
		if got != want+". Without maintainer activity, it stays parked and closes after 14 days, unless Maku asked you about it." {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
	}
}
