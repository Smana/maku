// SPDX-License-Identifier: Apache-2.0

package meaning_test

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meaning"
)

func TestProgress(t *testing.T) {
	links := meaning.Build(meaning.Input{Name: "docs-links", Mode: "live"})
	prose := meaning.Build(meaning.Input{Name: "docs", Mode: "live", Class: config.Class{AllowedFiles: []string{`^.+\.md$`}}})
	for _, c := range []struct{ got, want string }{
		{meaning.Progress("shadow", prose, meaning.Counts{Agreed: 7, Minimum: 20, Changed: 1, Drill: "none"}),
			"7 of 20 agreed: you merged or approved 7 unchanged, changed 1. 0 wrong calls. Rollback drill: not done."},
		{meaning.Progress("shadow", prose, meaning.Counts{Agreed: 2, Minimum: 5, RestartedBy: 412, Merged: 14, Changed: 1, Closed: 2, WrongCalls: 1, Drill: "passed"}),
			"2 of 5 agreed since the wrong call on #412: in all, you merged or approved 14 unchanged, changed 1, closed 2. 1 wrong call. Rollback drill: done."},
		{meaning.Progress("live", links, meaning.Counts{Merges: 34, AloneKnown: true, Alone: 34, Quiet: 34}),
			"Live. 34 merged alone, all signal-checked by `links-only`. 34 quiet. 0 wrong calls."},
		{meaning.Progress("live", prose, meaning.Counts{Merges: 16, AloneKnown: true, Alone: 16, Audited: 4, Quiet: 19, WrongCalls: 1}),
			"Live. 16 merged alone, unchecked. 4 audited and agreed. 19 quiet. 1 wrong call."},
		{meaning.Progress("live", prose, meaning.Counts{Merges: 3, AloneKnown: true, Alone: 3, Quiet: 3}),
			"Live. 3 merged alone, unchecked. 3 quiet. 0 wrong calls."},
		{meaning.Progress("live", prose, meaning.Counts{Merges: 3, Alone: 3, Quiet: 3}),
			"Live. 3 merged, unchecked. 3 quiet. 0 wrong calls."},
	} {
		if c.got != c.want {
			t.Errorf("\n got %s\nwant %s", c.got, c.want)
		}
	}
}

// RP12: without the evidence a blocker that counts is said with no count, a made-up one being
// wrong; its next step is Blocker's own, and a code the words do not know is said unknown.
func TestUncountedBlocker(t *testing.T) {
	for _, tc := range []struct {
		code, says string
		known      bool
	}{
		{"below_minimum", "Needs more decisions you agree with.", true},
		{"bad_outcome", "Wrong calls among its recent merges.", true},
		{"no_drill", "No rollback drill on this repository yet.", true},
		{"history_unread", "Maku cannot read who changed a pull request, or what it said when it merged: it may hide a wrong call.", true},
		{"Unchecked", "Nothing checks what these changes mean, so this policy cannot merge alone.", true},
		{"x_y", "x y.", false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			says, next, known := meaning.UncountedBlocker(tc.code, meaning.InForce)
			_, wantNext := meaning.Blocker(tc.code, meaning.Counts{Agreed: 1, Minimum: 5}, meaning.InForce)
			if says != tc.says || next != wantNext || known != tc.known {
				t.Errorf("got %q %q %v, want %q %q %v", says, next, known, tc.says, wantNext, tc.known)
			}
		})
	}
}

func TestBlocker(t *testing.T) {
	c := meaning.Counts{Agreed: 7, Minimum: 20, WrongCalls: 1}
	for code, want := range map[string]string{
		"below_minimum": "Needs 13 more decisions you agree with.",
		"bad_outcome":   "1 wrong call among its recent merges.",
		"no_drill":      "No rollback drill on this repository yet.",
		"Unchecked":     "Unchecked.", // no word promises a rule that is not in force
		"x_y":           "x y.",
	} {
		if says, _ := meaning.Blocker(code, c, meaning.Rules{}); says != want {
			t.Errorf("%s: %q, want %q", code, says, want)
		}
	}
	if says, next := meaning.Blocker("history_unread", meaning.Counts{Unread: []int{9, 12}}, meaning.Rules{}); !strings.HasSuffix(next, "If Maku's question on it is gone, it blocks until 180 days after its merge, unless you label it `factory/wrong`.") ||
		says != "Maku cannot read who changed #9, #12, or what it said when it merged: it may hide a wrong call." {
		t.Errorf("%q %q", says, next)
	}
	if says, _ := meaning.Blocker("below_minimum", meaning.Counts{Agreed: 2, Minimum: 5, RestartedBy: 412}, meaning.Rules{}); says != "Needs 3 more decisions you agree with: 2 of 5 agreed since the wrong call on #412." {
		t.Error(says)
	}
	if says, next := meaning.Blocker("Unchecked", c, meaning.Rules{UncheckedStaysShadow: true}); says != "Nothing checks what these changes mean, so this policy cannot merge alone." || next == "" {
		t.Errorf("%q %q", says, next)
	}
}

// A binding the factory would refuse live says config's own reason, which names what to change.
func TestABlockerSaysWhyTheBindingIsRefusedLive(t *testing.T) {
	const why = "class deps-patch: add proof to MergePolicy deps-patch, or set mode: shadow"
	if says, _ := meaning.Blocker("live_refused", meaning.Counts{Refusal: why}, meaning.InForce); says != "The factory would refuse it live: "+why+"." {
		t.Errorf("%q", says)
	}
	says, next, known := meaning.UncountedBlocker("live_refused", meaning.InForce)
	if !known || says != "The factory would refuse it live." || next != "Read why with `maku policy explain`." {
		t.Errorf("%v %q %q", known, says, next)
	}
}

// An adopted pull request runs neither a plan nor tests: only a shape is a signal for it.
func TestAnAdoptedPolicyIsNotToldToRequireAPlan(t *testing.T) {
	_, next := meaning.Blocker("Unchecked", meaning.Counts{Adopted: true}, meaning.Rules{UncheckedStaysShadow: true})
	if next != "Add a shape." {
		t.Fatalf("%q", next)
	}
}
