// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"testing"

	"github.com/Smana/maku/internal/envelope"
)

func TestFoldTask(t *testing.T) {
	impl := envelope.RunFact{ID: "aaaaaaa1", Role: "implementer", Trigger: "initial"}
	rev := func(v string) envelope.RunFact { return envelope.RunFact{ID: "aaaaaaa2", Role: "reviewer", Verdict: v} }
	for name, c := range map[string]struct {
		f    envelope.TaskFacts
		want TaskOutcome
	}{
		"merged by a human, first review approve": {f: envelope.TaskFacts{Phase: "Done", Reason: "merged", Runs: []envelope.RunFact{impl, rev("approve")}},
			want: TaskOutcome{Ended: true, Merged: true, Clean: true, FirstReview: "approve"}},
		"auto-merged and verifying": {f: envelope.TaskFacts{Phase: "Verifying", Runs: []envelope.RunFact{impl}},
			want: TaskOutcome{Ended: true, Merged: true, Clean: true}},
		"merged after a review round": {f: envelope.TaskFacts{Phase: "Done", Reason: "merged_verified", Runs: []envelope.RunFact{impl, rev("changes"),
			{ID: "aaaaaaa3", Role: "implementer", Trigger: "review"}, rev("approve")}},
			want: TaskOutcome{Ended: true, Merged: true, FirstReview: "changes"}},
		"merged after a CI fix": {f: envelope.TaskFacts{Phase: "Done", Reason: "merged", Runs: []envelope.RunFact{impl, {ID: "aaaaaaa3", Role: "implementer", Trigger: "ci"}}},
			want: TaskOutcome{Ended: true, Merged: true}},
		"escalated":              {f: envelope.TaskFacts{Phase: "Escalated", Reason: "ci_red"}, want: TaskOutcome{Ended: true}},
		"still implementing":     {f: envelope.TaskFacts{Phase: "Implementing"}, want: TaskOutcome{}},
		"done without merging":   {f: envelope.TaskFacts{Phase: "Done", Reason: "proposal_ready"}, want: TaskOutcome{Ended: true}},
		"reverted is not merged": {f: envelope.TaskFacts{Phase: "Reverted"}, want: TaskOutcome{Ended: true}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := FoldTask(c.f); got != c.want {
				t.Fatalf("FoldTask = %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestOutcomeLine(t *testing.T) {
	ended := func(merged, clean bool, review string) TaskOutcome {
		return TaskOutcome{Ended: true, Merged: merged, Clean: clean, FirstReview: review}
	}
	uses := []RoomUse{
		{Room: "r1", Loaded: true, Task: ended(true, true, "approve")},
		{Room: "r2", Loaded: true, Task: ended(true, false, "changes")},
		{Room: "r3", Loaded: true, Task: ended(false, false, "")},
		{Room: "r4", Loaded: false, Task: ended(true, true, "approve")},
		{Room: "r5", Loaded: false, Task: ended(true, true, "")},
		{Room: "r6", Loaded: false, Task: TaskOutcome{}}, // still running: not counted
	}
	o := OutcomeOf(uses)
	if o.Ended() != 5 || !o.Enough() {
		t.Fatalf("ended %d, enough %v", o.Ended(), o.Enough())
	}
	want := "30 days: loaded in 3 tasks: 2 merged, 1 without a revision, first review approve in 1 of 2 · " +
		"offered, not loaded, in 2: 2 merged, 2 without a revision, first review approve in 1 of 1"
	if got := o.Line(); got != want {
		t.Fatalf("line\n%q\nwant\n%q", got, want)
	}
	if got := OutcomeOf(uses[:2]).Line(); got != "30 days: not enough runs yet (2)" {
		t.Fatalf("short line %q", got)
	}
}
