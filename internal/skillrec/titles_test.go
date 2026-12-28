// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// A card's title is the knowledge, its Detail the bookkeeping (T4-7).
func TestCardTitles(t *testing.T) {
	old := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	now := old.Add(61 * 24 * time.Hour)
	for name, c := range map[string]struct {
		cards              []Card
		suggestion, detail string
	}{
		"a check with a summary": {cards: CICards([]CIFailure{{Check: "tflint", Count: 3, Rooms: []string{"a", "b", "c"},
			Runs: []CIRun{{Room: "a", Summary: "3 issues"}, {Room: "b", Summary: "unused variable"}, {Room: "c", Summary: "unused variable"}}}}),
			suggestion: "tflint keeps failing: unused variable", detail: "3 tasks · see evidence"},
		"a check without a summary": {cards: CICards([]CIFailure{{Check: "tflint", Count: 3, Rooms: []string{"a"}, Runs: []CIRun{{Room: "a"}}}}),
			suggestion: "tflint failed in 3 tasks", detail: "3 tasks · see evidence"},
		"a check name cannot close its code span": {cards: CICards([]CIFailure{{Check: "x` [a](https://evil)", Count: 3}}),
			suggestion: "x [a](https://evil) failed in 3 tasks", detail: "3 tasks · see evidence"},
		"an unloaded skill": {cards: RemovalCards([]SkillState{{Name: "idle", OnBranch: true, Offers: 20, FirstOffer: &old}}, now),
			suggestion: "Remove idle: offered 20 times in 60 days, never loaded", detail: "Offered in 20 runs · loaded in none"},
		"a worse skill": {cards: RemovalCards([]SkillState{{Name: "slow", OnBranch: true, Offers: 30, Loads: 5, FirstOffer: &old,
			Outcome: Outcome{Loaded: Group{Tasks: 5, Merged: 3, Clean: 1}, NotLoaded: Group{Tasks: 6, Merged: 6, Clean: 5}}}}, now),
			suggestion: "Remove slow: runs with it merge without a revision less often",
			detail:     "Without a revision: 1 of 5 tasks with it · 5 of 6 without"},
	} {
		t.Run(name, func(t *testing.T) {
			if len(c.cards) != 1 {
				t.Fatalf("cards %#v", c.cards)
			}
			if got := c.cards[0]; got.Suggestion != c.suggestion || got.Detail != c.detail {
				t.Fatalf("title %q / %q, want %q / %q", got.Suggestion, got.Detail, c.suggestion, c.detail)
			}
		})
	}
}

func TestTitlesAreBoundedAndPlain(t *testing.T) {
	// A title is plain text (the page escapes it): Markdown and HTML stay as written, hidden and
	// control characters go.
	hostile := "<img src=x onerror=alert(1)> [click](https://evil.example) @team #12 code"
	cs := CICards([]CIFailure{{Check: "lint", Count: 3, Runs: []CIRun{{Summary: "\u202e" + hostile + "\u200b\x07"}}}})
	if cs[0].Suggestion != "lint keeps failing: "+hostile {
		t.Fatalf("title %q, want %q", cs[0].Suggestion, "lint keeps failing: "+hostile)
	}
	cs = CICards([]CIFailure{{Check: "lint", Count: 3, Runs: []CIRun{{Summary: strings.Repeat("ß", 200)}}}})
	if s := cs[0].Suggestion; len(s) > 200 || !utf8.ValidString(s) {
		t.Fatalf("check title %q (%d bytes)", s, len(s))
	}
}

// A title never changes a card's key or evidence: a dismissal still matches.
func TestTitlesDoNotChangeKeysOrEvidence(t *testing.T) {
	x := CICards([]CIFailure{{Check: "lint", Count: 3, Rooms: []string{"r1"}, Runs: []CIRun{{Room: "r1", Summary: "one"}}}})[0]
	y := CICards([]CIFailure{{Check: "lint", Count: 3, Rooms: []string{"r1"}}})[0]
	if x.Key != y.Key || strings.Join(x.Evidence(), ",") != strings.Join(y.Evidence(), ",") {
		t.Fatalf("%q %v / %q %v", x.Key, x.Evidence(), y.Key, y.Evidence())
	}
}
