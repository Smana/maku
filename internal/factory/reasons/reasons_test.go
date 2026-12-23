// SPDX-License-Identifier: Apache-2.0

package reasons

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEveryReasonHasShortLongAndNextWords(t *testing.T) {
	if len(Codes()) < 100 {
		t.Fatalf("only %d reasons migrated", len(Codes()))
	}
	for _, code := range Codes() {
		w := For(code)
		if w.Short == "" || w.Long == "" || w.Next == "" {
			t.Errorf("%s: %+v", code, w)
		}
		if !utf8.ValidString(w.Short) || utf8.RuneCountInString(w.Short) > 40 {
			t.Errorf("%s: short label %q is invalid or too long", code, w.Short)
		}
		if !strings.Contains(w.Long, "policy-bot") {
			continue
		}
		t.Errorf("%s mentions policy-bot with policy-bot off: %q", code, w.Long)
	}
}

// A reason the table does not hold is printed as its code, so a missing one shows only here.
func TestTheProofReasonsHaveTheirOwnWords(t *testing.T) {
	for _, code := range []string{"proof_fields", "proof_unseen", "proof_red", "proof_unreadable", "proof_pending"} {
		if w := For(code); w.Short == code || w.Long == code {
			t.Errorf("%s has no words: %+v", code, w)
		}
	}
}

// An update comes back only on a new head or by a hand merge, so no words may offer a re-run of the
// job as a way back.
func TestTheProofReasonsSayWhatAPersonCanDo(t *testing.T) {
	for code, ways := range map[string][]string{
		"proof_fields":     {"merges it by hand"},
		"proof_unseen":     {"merges it by hand"},
		"proof_red":        {"merges it by hand", "new commit", "re-running the job on this commit is not enough"},
		"proof_unreadable": {"merges it by hand", "new commit", "re-running the job on this commit is not enough"},
		"proof_pending":    {"nothing to do"},
	} {
		next, ok := Next(code)
		if !ok {
			t.Errorf("%s has no next step of its own", code)
		}
		for _, way := range ways {
			if !strings.Contains(next, way) {
				t.Errorf("%s: next step %q does not say %q", code, next, way)
			}
		}
	}
}

// proof_red covers every way the run is not the policy's: its conclusion, its workflow file, what
// started it, its branch and a pull request that rewrites it. A return is capped.
func TestTheRedProofNamesEveryCause(t *testing.T) {
	for _, cause := range []string{"did not succeed", "workflow", "pull_request event", "branch", "changes that workflow"} {
		if w := For("proof_red"); !strings.Contains(w.Long, cause) {
			t.Errorf("proof_red does not say %q: %q", cause, w.Long)
		}
	}
	for _, code := range []string{"proof_red", "proof_unreadable"} {
		if next := For(code).Next; !strings.Contains(next, "3 times at most") {
			t.Errorf("%s does not say the returns are capped: %q", code, next)
		}
	}
}

func TestPolicyBotWordsRequireTheSwitch(t *testing.T) {
	if got := For("policy_absent").Long; strings.Contains(got, "policy-bot") {
		t.Fatalf("default wording names policy-bot: %q", got)
	}
	if got := For("policy_absent", true).Long; !strings.Contains(got, "policy-bot") {
		t.Fatalf("legacy policy-bot wording lost its name: %q", got)
	}
}

func TestMarkdownComesFromTheTable(t *testing.T) {
	got := Markdown("no_policy_matched")
	for _, want := range []string{"| Reason | Means | Next step |", "`no_policy_matched`", For("no_policy_matched").Next} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// Developer review gap 8: the reasons a developer meets most each name one thing a developer or a
// maintainer does next, without kubectl. Taken from the reasons the review names; with no live
// metrics to rank them, the plan records the choice.
func TestTheCommonReasonsNameANextStep(t *testing.T) {
	for _, code := range DeveloperReasons {
		w := For(code)
		if w.Next == "" || w.Next == "a maintainer reviews the task and chooses the next step" || strings.Contains(w.Next, "kubectl") {
			t.Errorf("%s: %q", code, w.Next)
		}
	}
	if len(DeveloperReasons) != 20 {
		t.Errorf("%d reasons", len(DeveloperReasons))
	}
}

func TestSkillSecurityIncludesOverrideReason(t *testing.T) {
	w := For("skill_security")
	const want = "/factory skill-override <head> <reason>"
	if !strings.Contains(w.Long, want) || !strings.Contains(w.Next, want) {
		t.Fatalf("skill_security = %+v, want %q in Long and Next", w, want)
	}
}

// The reference lists the merge-policy reasons with what to do next: the default sentence, which only
// says that a maintainer chooses, is no answer there.
func TestPolicyReasonsNameTheirOwnNextStep(t *testing.T) {
	for _, code := range PolicyReasons {
		next := For(code).Next
		if next == For("no such reason").Next {
			t.Errorf("%s has the default next step", code)
		}
		if len(next) > 160 || strings.Contains(next, "class") || strings.Contains(next, "Settings") {
			t.Errorf("%s: %q is long, or names what a reader cannot find", code, next)
		}
	}
	// An approval merges an agent's pull request with approveToMerge alone: a step that names one says so.
	for _, code := range PolicyReasons {
		next := For(code).Next
		if code == "approval_stale" || code == "changes_requested" { // the first exists with approveToMerge alone; the second lifts a request
			continue
		}
		if strings.Contains(next, "approv") && !strings.Contains(next, "where `approveToMerge` is on") && !strings.Contains(next, "an approval does not merge it") &&
			!strings.Contains(next, "files that need approval and merges it by hand") {
			t.Errorf("%s: an approval merges nothing without approveToMerge: %q", code, next)
		}
	}
	// The gate refuses these whatever a maintainer approves: the step must not be an approval.
	for _, code := range []string{"file_protected", "policy_absent", "gate_path", "skill_path", "head_unreported", "label_missing", "label_not_adopted"} {
		if next := For(code).Next; !strings.Contains(next, "by hand") {
			t.Errorf("%s: an approval does not merge it: %q", code, next)
		}
	}
	// A live hand-off keeps the step summary.Waiting words for its pull request.
	for code := range policySteps {
		if _, own := Next(code); own {
			t.Errorf("%s: the table's own step replaces the pull request's", code)
		}
	}
}
