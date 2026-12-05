// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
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
