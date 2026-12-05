// SPDX-License-Identifier: Apache-2.0

package skillrec

import "testing"

func TestOutcomeLine(t *testing.T) {
	o := Outcome{Loaded: Group{Tasks: 3, Merged: 2, Clean: 1, Reviewed: 2, Approved: 1},
		NotLoaded: Group{Tasks: 2, Merged: 2, Clean: 2, Reviewed: 1, Approved: 1}}
	if o.Ended() != 5 || !o.Enough() {
		t.Fatalf("ended %d, enough %v", o.Ended(), o.Enough())
	}
	for _, c := range []struct {
		name   string
		o      Outcome
		window string
		want   string
	}{
		{name: "the outcome window", o: o, window: "30", want: "30 days: loaded in 3 tasks: 2 merged, 1 without a revision, first review approve in 1 of 2 · " +
			"offered, not loaded, in 2: 2 merged, 2 without a revision, first review approve in 1 of 1"},
		{name: "a removal card names its 60 days", o: o, window: "60", want: "60 days: loaded in 3 tasks: 2 merged, 1 without a revision, first review approve in 1 of 2 · " +
			"offered, not loaded, in 2: 2 merged, 2 without a revision, first review approve in 1 of 1"},
		{name: "under five tasks", o: Outcome{Loaded: Group{Tasks: 2}}, window: "30", want: "30 days: not enough runs yet (2)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := OutcomeWindow
			if c.window == "60" {
				w = RemovalWindow
			}
			if got := c.o.Line(w); got != c.want {
				t.Fatalf("line\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}
