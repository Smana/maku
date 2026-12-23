// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"context"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// A label GitHub spells otherwise is the same label: its question is asked, and what it says of a merge
// counts, under the repository's own policy.
func TestALabelsSpellingChangesNothing(t *testing.T) {
	rc := &config.Repository{Name: "o/r", Maintainers: []string{"ann"}, Merge: config.Merge{MergerLogin: "merger[bot]"}, Classes: map[string]config.Class{"docs": {}}}
	write := func(context.Context, string, string) (bool, error) { return true, nil }
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, l := range []string{"factory/audit:docs", "factory/audit:Docs", "Factory/audit:docs"} {
		for _, by := range []string{"merger[bot]", "ann"} {
			p := PR{Labels: []Label{{Name: l}}, LabelEvents: []LabelEvent{{Actor: by, Label: "factory/audit:docs", At: at}}}
			for range 2 { // the event's spelling, then the label's
				class, asked, _, err := AskedAudit(t.Context(), rc, p, write)
				if err != nil || class != "docs" || !asked.Equal(at) {
					t.Errorf("%s by %s: %q %v %v", l, by, class, asked, err)
				}
				p.LabelEvents[0].Label = l
			}
		}
	}
	for l, want := range map[string]string{"factory/auto-merged:Docs": "factory/auto-merged:docs", "Factory/merged:docs": "factory/merged:docs",
		"Factory/Drill": "factory/drill", "Factory/monitor:Regression": "factory/monitor:regression", "Factory/Revert-Of:#4": "factory/revert-of:#4"} {
		for _, event := range []string{l, want} { // the label's own spelling, or the one it was added by
			p, err := Settle(t.Context(), rc, PR{Labels: []Label{{Name: l}}, LabelEvents: []LabelEvent{{Actor: "merger[bot]", Label: event, At: at}}}, write, "factory[bot]", at)
			if err != nil || len(p.Labels) != 1 || p.Labels[0].Name != want {
				t.Errorf("%s added as %s: %+v %v", l, event, p.Labels, err)
			}
		}
	}
}

// With a cut history, a label only an old event names is not one that is on.
func TestAWrongCallHidesNoOffLabel(t *testing.T) {
	rc := &config.Repository{Name: "o/r", Merge: config.Merge{MergerLogin: "merger[bot]"}}
	p, err := Settle(t.Context(), rc, PR{EventsCut: true, Labels: []Label{{Name: "factory/wrong"}},
		LabelEvents: []LabelEvent{{Actor: "mallory", Label: "factory/monitor:regression", Removed: true}}}, nil, "factory[bot]", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p.labelled(labelRegression) {
		t.Fatalf("%+v", p.Labels)
	}
}
