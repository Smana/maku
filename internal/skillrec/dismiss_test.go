// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"slices"
	"testing"
)

func TestVisible(t *testing.T) {
	card := Card{Key: "ci_check:0123456789ab", Rule: RuleCICheck, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}
	grown := card
	grown.Rooms = append(slices.Clone(card.Rooms), "k2m4p6qd")
	for name, c := range map[string]struct {
		cards []Card
		ds    []Dismissal
		want  int
	}{
		"no dismissal shows it":                       {cards: []Card{card}, want: 1},
		"a dismissal with the same evidence hides it": {cards: []Card{card}, ds: []Dismissal{{Key: card.Key, Evidence: card.Evidence()}}, want: 0},
		"new evidence shows it again":                 {cards: []Card{grown}, ds: []Dismissal{{Key: card.Key, Evidence: card.Evidence()}}, want: 1},
		"less evidence stays hidden":                  {cards: []Card{card}, ds: []Dismissal{{Key: card.Key, Evidence: grown.Evidence()}}, want: 0},
		"another key's dismissal does nothing":        {cards: []Card{card}, ds: []Dismissal{{Key: "ci_check:fedcba987654", Evidence: card.Evidence()}}, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := len(Visible(c.cards, c.ds)); got != c.want {
				t.Fatalf("visible %d, want %d", got, c.want)
			}
		})
	}
}

// A dismissal stores at most 64 ids (skill_rec_dismissals).
func TestEvidenceIsAtMost64Rooms(t *testing.T) {
	c := Card{Key: "pass:7:1", Rule: RuleModel, Pass: 7, Ordinal: 1}
	for n := 1; n <= 80; n++ {
		c.Rooms = append(c.Rooms, fmt.Sprintf("r%07d", n))
	}
	got := c.Evidence()
	if len(got) != maxEvidence || !slices.IsSorted(got) {
		t.Fatalf("%d ids, sorted %v; want %d", len(got), slices.IsSorted(got), maxEvidence)
	}
}
