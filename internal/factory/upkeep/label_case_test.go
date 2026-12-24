// SPDX-License-Identifier: Apache-2.0

package upkeep

import (
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

// GitHub keeps the spelling a label was first created with, and compares it without case.
func TestAProposalsLabelsAreReadWithoutCase(t *testing.T) {
	for label, want := range map[string]string{"Factory/Publish": OutcomeProposalAccepted, "FACTORY/stale": OutcomeStale, "factory/other": OutcomeProposalRejected} {
		if got, ok := classifyProposalIssueOutcome(nil, forge.Issue{Number: 1, State: "CLOSED", Labels: []string{label}}); !ok || got != want {
			t.Errorf("%s: %s %v, want %s", label, got, ok, want)
		}
	}
}
