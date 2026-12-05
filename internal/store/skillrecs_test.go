// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
)

func TestRecDismissalsAreAppendOnlyAndNewestWins(t *testing.T) {
	ctx := t.Context()
	s, broker, _, _ := open(t)
	d := RecDismissal{Repository: "Smana/Maku", Key: "lessons_class:0123456789ab", Actor: "smana", Evidence: []string{"L-3", "L-7"}}
	if err := s.DismissRecommendation(ctx, d); err != nil {
		t.Fatal(err)
	}
	d.Evidence = []string{"L-3", "L-7", "L-9"}
	if err := s.DismissRecommendation(ctx, d); err != nil {
		t.Fatal(err)
	}
	got, err := s.RecDismissals(ctx, "smana/maku")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Evidence) != 3 {
		t.Fatalf("dismissals %#v, want the newest only", got)
	}
	for _, bad := range []RecDismissal{
		{Repository: "smana/maku", Key: "", Actor: "a", Evidence: []string{"L-1"}},
		{Repository: "smana/maku", Key: "lessons_class:x", Actor: "a", Evidence: []string{"IGNORE"}},
	} {
		if err := s.DismissRecommendation(ctx, bad); err == nil {
			t.Fatalf("stored %#v", bad)
		}
	}
	// rooms_broker holds SELECT, INSERT only: no UPDATE, no DELETE. open's second value is its DSN;
	// run is testdb_test.go's one-statement helper.
	if err := run(ctx, broker, `DELETE FROM skill_rec_dismissals`); err == nil {
		t.Fatal("the broker deleted a dismissal")
	}
}
