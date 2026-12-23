// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// Chat v5 §2.4: a linked human's chat task stopped at a day names the key whose cap it was: the
// human's own when the person cap fired, the chat principal's when its aggregate cap fired.
func TestEndedFor_NamesTheCapThatFired(t *testing.T) {
	tk := task()
	tk.Spec.Source = v1alpha1.Source{Kind: "api", RequestedBy: "system:slack-intake", Sponsor: "github:alice", OnBehalfOf: "slack:T01ABC/U02DEF"}
	for name, c := range map[string]struct {
		payer, want, not string
	}{
		"the person's cap":    {"github:alice", "the person its next run is charged to", "the principal"},
		"the principal's cap": {"system:slack-intake", "the principal its next run is charged to", "the person"},
	} {
		t.Run(name, func(t *testing.T) {
			b := EndedFor(tk, v1alpha1.PhaseEscalated, "budget-person", c.payer, false).Body
			if !strings.Contains(b, c.want) || strings.Contains(b, c.not) || !strings.Contains(b, "`"+c.payer+"`; it resets at 00:00 UTC") {
				t.Fatal(b)
			}
		})
	}
}
