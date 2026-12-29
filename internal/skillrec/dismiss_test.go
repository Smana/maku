// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"slices"
	"testing"
)

func TestVisible(t *testing.T) {
	a, b := Card{Key: "ci_check:0123456789ab"}, Card{Key: "remove_unloaded:charts"}
	for name, c := range map[string]struct {
		dismissed []string
		want      []Card
	}{
		"no dismissal shows both":              {want: []Card{a, b}},
		"a dismissal hides its own card":       {dismissed: []string{a.Key}, want: []Card{b}},
		"a dismissal of no card hides nothing": {dismissed: []string{"ci_check:fedcba987654"}, want: []Card{a, b}},
	} {
		t.Run(name, func(t *testing.T) {
			got := Visible([]Card{a, b}, c.dismissed)
			if !slices.EqualFunc(got, c.want, func(x, y Card) bool { return x.Key == y.Key }) {
				t.Fatalf("visible %v, want %v", got, c.want)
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
