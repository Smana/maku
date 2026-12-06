// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"slices"
	"testing"
)

func TestVisible(t *testing.T) {
	card := Card{Key: "lessons_class:chart", Rule: RuleLessonsClass, Lessons: []Lesson{{Number: 3}, {Number: 7}, {Number: 9}}}
	grown := card
	grown.Lessons = append(slices.Clone(card.Lessons), Lesson{Number: 11})
	for name, c := range map[string]struct {
		cards []Card
		ds    []Dismissal
		want  int
	}{
		"no dismissal shows it":                       {cards: []Card{card}, want: 1},
		"a dismissal with the same evidence hides it": {cards: []Card{card}, ds: []Dismissal{{Key: card.Key, Evidence: card.Evidence()}}, want: 0},
		"new evidence shows it again":                 {cards: []Card{grown}, ds: []Dismissal{{Key: card.Key, Evidence: card.Evidence()}}, want: 1},
		"less evidence stays hidden":                  {cards: []Card{card}, ds: []Dismissal{{Key: card.Key, Evidence: grown.Evidence()}}, want: 0},
		"another key's dismissal does nothing":        {cards: []Card{card}, ds: []Dismissal{{Key: "lessons_class:other", Evidence: card.Evidence()}}, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := len(Visible(c.cards, c.ds)); got != c.want {
				t.Fatalf("visible %d, want %d", got, c.want)
			}
		})
	}
}

// A dismissal stores at most 64 ids (skill_rec_dismissals): a group card's whole group is kept
// first, then as many shown lessons as fit.
func TestEvidenceIsAtMost64GroupFirst(t *testing.T) {
	c := Card{Key: "lessons_class:chart", Rule: RuleLessonsClass}
	for n := 61; n <= 120; n++ {
		c.Group = append(c.Group, n)
	}
	for n := 1; n <= 8; n++ {
		c.Lessons = append(c.Lessons, Lesson{Number: n})
	}
	got := c.Evidence()
	if len(got) != maxEvidence || !slices.IsSorted(got) {
		t.Fatalf("%d ids, sorted %v; want %d", len(got), slices.IsSorted(got), maxEvidence)
	}
	for _, n := range c.Group {
		if !slices.Contains(got, fmt.Sprintf("L-%d", n)) {
			t.Fatalf("L-%d of the group was cut: %v", n, got)
		}
	}
}
