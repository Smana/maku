// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
)

// Better defaults B1: every implementer brief asks for the smallest change; a skill request does not.
func TestImplementerBriefsAskForTheSmallestChange(t *testing.T) {
	const rest = "No other refactor, rename, reformat or fix: list it under \"What was left out\".\n"
	tk := issueTask("3buqdlot", 7, "# Fix the link")
	if b := FirstBrief(tk, "n0nce234"); !strings.Contains(b, "Make the smallest change that passes the acceptance checks. "+rest) {
		t.Errorf("first brief:\n%s", b)
	}
	if b := smallestChange("that answers the messages below"); b != "Make the smallest change that answers the messages below. "+rest {
		t.Errorf("revision: %q", b)
	}
	skill := firstBriefWithRoutine(tk, "n0nce234", nil, RoutinePrompt{}, nil, &SkillRequestContext{})
	if strings.Contains(skill, "smallest change") {
		t.Errorf("a skill request asks for the smallest change:\n%s", skill)
	}
	// Exact byte math: a 14,336-byte issue on the standard test repo/login stays inline (15,977 B
	// fresh, 16,375 B with the 398 B disruption ResumeNotice <= 16,384 B).
	big := issueTask("3buqdlot", 7, strings.Repeat("x", 14336))
	if b := FirstBrief(big, "n0nce234"); !strings.Contains(b, "TASK-DATA-n0nce234") || len(b)+len(ResumeNotice(big)) > taskTextCap {
		t.Errorf("standard 14 KiB brief should stay inline and fit resumed: len=%d notice=%d", len(b), len(ResumeNotice(big)))
	}
	// A longer repository path / login pushes n+len(ResumeNotice) over taskTextCap, so fit() falls
	// back to snapshotPointer to keep a later resumeBrief() within 16,384 bytes.
	long := issueTask("3buqdlot", 7, strings.Repeat("x", 14336))
	long.Spec.Repository = "example-org/" + strings.Repeat("r", 40)
	if b := FirstBrief(long, "n0nce234"); !strings.Contains(b, "did not fit in this brief") || len(b)+len(ResumeNotice(long)) > taskTextCap {
		t.Errorf("long-repo 14 KiB brief should use room pointer and fit resumed: len=%d notice=%d", len(b), len(ResumeNotice(long)))
	}
}

// Better defaults B2: both lines are asked for, and unasked work is no reason for changes.
func TestTheReviewerIsAskedWhereToLook(t *testing.T) {
	for _, want := range []string{"\"Look first:\"", "\"Not asked for:\"", "never answer changes for them"} {
		if !strings.Contains(reviewerRules, want) {
			t.Errorf("missing %q in:\n%s", want, reviewerRules)
		}
	}
	if strings.Contains(reviewerRules, "an approval with no comment is a complete") {
		t.Error("an approval without a comment is still called complete")
	}
}
