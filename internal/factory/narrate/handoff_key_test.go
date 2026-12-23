// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

const (
	headOne = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headTwo = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
)

func handOffTask(source, head string) *v1alpha1.Task {
	tk := task()
	tk.Spec.Source.Kind = source
	tk.Status.Runs = nil
	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, HeadSHA: head}
	return tk
}

// An adopted task has no runs, so its hand-off's key names the head; every other task keeps the
// key it had.
func TestAnAdoptedHandOffIsKeyedByItsHead(t *testing.T) {
	if got := WaitingForHuman(handOffTask("adopt", headOne), "proof_red").Key; got != "human-proof_red-0 head="+headOne {
		t.Errorf("adopted: %q", got)
	}
	for _, source := range []string{"issue", ""} {
		tk := handOffTask(source, headOne)
		for _, got := range []string{WaitingForHuman(tk, "proof_red").Key, WaitingForHuman(tk, "proof_red").AtHead(tk, headTwo).Key,
			WaitingForApproval(tk, "proof_red").Key} {
			if got != "human-proof_red-0" {
				t.Errorf("%q: %q", source, got)
			}
		}
	}
	// The record's head wins over the task's, and only a hand-off takes one.
	tk := handOffTask("adopt", headOne)
	if got := WaitingForHuman(tk, "ci_red").AtHead(tk, headTwo).Key; got != "human-ci_red-0 head="+headTwo {
		t.Errorf("at head: %q", got)
	}
	if got := (Event{Key: "armed-0"}).AtHead(tk, headTwo).Key; got != "armed-0" {
		t.Errorf("another event: %q", got)
	}
}

// A hand-off posted under the old key is found again on its own head, by the record beside the old
// marker, and hides no other head's.
func TestAHandOffPostedUnderTheOldKeyIsNotPostedAgain(t *testing.T) {
	record := func(head string) string {
		return "\n\n<!-- agent-factory-decision head=" + head + " class=deps-patch decision=human:proof_red reviewer=- -->"
	}
	tk := handOffTask("adopt", headOne)
	old := "waits" + record(headOne) + "\n\n" + Marker(tk.Name, "human-proof_red-0")
	for head, posted := range map[string]bool{headOne: false, headTwo: true} {
		f := forgetest.NewFake()
		if err := f.Comment(t.Context(), 12, old); err != nil {
			t.Fatal(err)
		}
		e := WaitingForHuman(tk, "proof_red").AtHead(tk, head)
		e.Body += record(head)
		if err := (Narrator{Forge: f, Login: "ogenki-agent-factory[bot]"}).PostOnce(t.Context(), 12, tk.Name, e); err != nil {
			t.Fatal(err)
		}
		if got := len(f.Comments(12)) > 1; got != posted {
			t.Errorf("head %s: posted %v, want %v", head[:4], got, posted)
		}
		if posted && !strings.Contains(strings.Join(f.Comments(12)[1:], ""), record(head)) {
			t.Errorf("no record of the new head: %q", f.Comments(12))
		}
	}
}
