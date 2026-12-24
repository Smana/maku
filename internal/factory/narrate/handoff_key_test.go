// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/decision"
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
// marker, and hides no other head's: that one is written over it, and both records stay.
func TestAHandOffPostedUnderTheOldKeyIsNotPostedAgain(t *testing.T) {
	record := func(head string) string {
		return "<!-- agent-factory-decision head=" + head + " class=deps-patch decision=human:proof_red reviewer=- -->"
	}
	tk := handOffTask("adopt", headOne)
	old := "waits\n\n" + record(headOne) + "\n\n" + Marker(tk.Name, "human-proof_red-0")
	f := forgetest.NewFake()
	if err := f.Comment(t.Context(), 12, old); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		head string
		want []string // the records, in order
	}{{headOne, []string{headOne}}, {headTwo, []string{headOne, headTwo}}, {headOne, []string{headOne, headTwo}}, {headTwo, []string{headOne, headTwo}}} {
		e := WaitingForHuman(tk, "proof_red").AtHead(tk, tc.head)
		e.Body += "\n\n" + record(tc.head)
		if err := (Narrator{Forge: f, Login: "ogenki-agent-factory[bot]"}).PostOnce(t.Context(), 12, tk.Name, e); err != nil {
			t.Fatal(err)
		}
		got := f.Comments(12)
		var heads []string
		for _, d := range decision.Entries(got[0]) {
			head, _, _ := recordOf(d.Records[0])
			heads = append(heads, head)
		}
		if len(got) != 1 || !slices.Equal(heads, tc.want) {
			t.Errorf("head %s: %d comments, records of %v", tc.head[:4], len(got), heads)
		}
	}
}

// Only the factory's own pull requests are closed for age (remind): an adopted one is its author's.
func TestAnAdoptedHandOffPromisesNoClose(t *testing.T) {
	for source, closes := range map[string]bool{"adopt": false, "issue": true} {
		for how, e := range map[string]Event{"by hand": WaitingForHuman(handOffTask(source, headOne), "proof_red"), "by approval": WaitingForApproval(handOffTask(source, headOne), "auto_merge_cap")} {
			if got := strings.Contains(e.Body, "closes after 14 days"); got != closes {
				t.Errorf("%s, %s: %q", source, how, e.Body)
			}
		}
	}
}
