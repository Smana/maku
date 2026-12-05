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
	recalled := Lesson{Number: 4, RecallCount: 10, Text: "Run `task crd:gen` after changing api types.\nThe CRD check fails otherwise."}
	chart := func(n int, text string) Lesson { return Lesson{Number: n, Class: "chart", RecallCount: n, Text: text} }
	paths := func(n int, text string) Lesson { return Lesson{Number: n, Paths: []string{"charts/maku/"}, Text: text} }
	old := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	now := old.Add(61 * 24 * time.Hour)
	for name, c := range map[string]struct {
		cards              []Card
		suggestion, detail string
	}{
		"a recalled lesson is its own first line": {cards: LessonCards([]Lesson{recalled}),
			suggestion: "Run `task crd:gen` after changing api types.", detail: "Lesson L-4 · recalled in 10 runs · make it a skill"},
		"an internal recalled lesson is not quoted": {cards: LessonCards([]Lesson{{Number: 4, RecallCount: 10, Internal: true, Text: "secret plan"}}),
			suggestion: "Lesson L-4 (internal: text not quoted)", detail: "Lesson L-4 · recalled in 10 runs · make it a skill"},
		"a class names the most recalled lessons": {cards: LessonCards([]Lesson{chart(1, "Bump the chart version"), chart(2, "Keep values.yaml sorted"),
			chart(3, "Pin images by digest"), chart(4, "Render the chart in tests")}),
			suggestion: "4 lessons on class `chart`: Render the chart in tests, Pin images by digest, Keep values.yaml sorted",
			detail:     "4 lessons · recalled in 10 runs · make them a skill"},
		"each lesson in a group title is cut": {cards: LessonCards([]Lesson{chart(1, strings.Repeat("a", 60)), chart(2, "b"), chart(3, "c")}),
			suggestion: "3 lessons on class `chart`: c, b, " + strings.Repeat("a", 40) + "…", detail: "3 lessons · recalled in 6 runs · make them a skill"},
		"a path group names its path": {cards: LessonCards([]Lesson{paths(5, "one"), paths(6, "two"), paths(7, "three")}),
			suggestion: "3 lessons on `charts/maku`: one, two, three", detail: "3 lessons · make them a skill"},
		"a check with a summary": {cards: CICards([]CIFailure{{Check: "tflint", Count: 3, Rooms: []string{"a", "b", "c"},
			Runs: []CIRun{{Room: "a", Summary: "3 issues"}, {Room: "b", Summary: "unused variable"}, {Room: "c", Summary: "unused variable"}}}}),
			suggestion: "`tflint` keeps failing: unused variable", detail: "3 tasks · see evidence"},
		"a check without a summary": {cards: CICards([]CIFailure{{Check: "tflint", Count: 3, Rooms: []string{"a"}, Runs: []CIRun{{Room: "a"}}}}),
			suggestion: "`tflint` failed in 3 tasks", detail: "3 tasks · see evidence"},
		"a check name cannot close its code span": {cards: CICards([]CIFailure{{Check: "x` [a](https://evil)", Count: 3}}),
			suggestion: "`x [a](https://evil)` failed in 3 tasks", detail: "3 tasks · see evidence"},
		"an unloaded skill": {cards: RemovalCards([]SkillState{{Name: "idle", OnBranch: true, Offers: 20, FirstOffer: &old}}, now),
			suggestion: "Remove `idle`: offered 20 times in 60 days, never loaded", detail: "Offered in 20 runs · loaded in none"},
		"a worse skill": {cards: RemovalCards([]SkillState{{Name: "slow", OnBranch: true, Offers: 30, Loads: 5, FirstOffer: &old,
			Outcome: Outcome{Loaded: Group{Tasks: 5, Merged: 3, Clean: 1}, NotLoaded: Group{Tasks: 6, Merged: 6, Clean: 5}}}}, now),
			suggestion: "Remove `slow`: runs with it merge without a revision less often",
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
	long := strings.Repeat("é", 100) // 200 bytes
	cs := LessonCards([]Lesson{{Number: 9, RecallCount: 10, Text: long}})
	if s := cs[0].Suggestion; len(s) > 120+len("…") || !utf8.ValidString(s) || !strings.HasSuffix(s, "…") {
		t.Fatalf("recalled title %q (%d bytes)", s, len(s))
	}
	// A title is plain text (the page escapes it): Markdown and HTML stay as written, hidden and
	// control characters go.
	hostile := "<img src=x onerror=alert(1)> [click](https://evil.example) @team #12 `code`"
	cs = LessonCards([]Lesson{{Number: 9, RecallCount: 10, Text: "\u202e" + hostile + "\u200b\x07"}})
	if cs[0].Suggestion != hostile {
		t.Fatalf("title %q, want %q", cs[0].Suggestion, hostile)
	}
	var group []Lesson
	for n := 1; n <= 5; n++ {
		group = append(group, Lesson{Number: n, Class: "chart", Text: strings.Repeat("ü", 60)})
	}
	if s := LessonCards(group)[0].Suggestion; len(s) > 160+len("…") || !utf8.ValidString(s) {
		t.Fatalf("group title %q (%d bytes)", s, len(s))
	}
	cs = CICards([]CIFailure{{Check: "lint", Count: 3, Runs: []CIRun{{Summary: strings.Repeat("ß", 200)}}}})
	if s := cs[0].Suggestion; len(s) > 200 || !utf8.ValidString(s) {
		t.Fatalf("check title %q (%d bytes)", s, len(s))
	}
}

// A title never changes a card's key or evidence: a dismissal still matches.
func TestTitlesDoNotChangeKeysOrEvidence(t *testing.T) {
	a := LessonCards([]Lesson{{Number: 4, RecallCount: 10, Text: "one"}})[0]
	b := LessonCards([]Lesson{{Number: 4, RecallCount: 10, Text: "two"}})[0]
	if a.Key != b.Key || strings.Join(a.Evidence(), ",") != strings.Join(b.Evidence(), ",") {
		t.Fatalf("%q %v / %q %v", a.Key, a.Evidence(), b.Key, b.Evidence())
	}
	x := CICards([]CIFailure{{Check: "lint", Count: 3, Rooms: []string{"r1"}, Runs: []CIRun{{Room: "r1", Summary: "one"}}}})[0]
	y := CICards([]CIFailure{{Check: "lint", Count: 3, Rooms: []string{"r1"}}})[0]
	if x.Key != y.Key || strings.Join(x.Evidence(), ",") != strings.Join(y.Evidence(), ",") {
		t.Fatalf("%q %v / %q %v", x.Key, x.Evidence(), y.Key, y.Evidence())
	}
}
