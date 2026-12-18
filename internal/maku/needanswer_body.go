// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"strings"

	"github.com/Smana/maku/internal/factory/issuebody"
)

const (
	// scoperAcceptanceLead prefixes the scoper's own proposal when an issue states no acceptance.
	scoperAcceptanceLead = "No acceptance stated; proceed on the scoper's own: "
)

// IsAcceptanceQuestion reports whether the scoper asked for the acceptance check, whose answer
// belongs in the "## Acceptance check" section rather than only in a Decision record.
func IsAcceptanceQuestion(question string) bool {
	q := strings.ToLower(question)
	return strings.Contains(q, "acceptance") || strings.Contains(q, "proves it is done")
}

// AcceptanceFromRecommendation turns the scoper's recommendation into the text it would write: the
// "No acceptance stated; proceed on the scoper's own: " lead is dropped, and the rest is one line.
func AcceptanceFromRecommendation(recommended string) string {
	return strings.TrimSpace(OneLine(strings.TrimPrefix(strings.TrimSpace(recommended), scoperAcceptanceLead)))
}

// AnswerBody applies one confirmed answer: an acceptance answer goes into the Acceptance check section
// first, then every answer is recorded as the next issue-local Decision.
func AnswerBody(body, answer string, acceptance bool) (string, error) {
	if !acceptance {
		return AppendDecision(body, answer)
	}
	placed, err := issuebody.PlaceAcceptance(body, answer)
	if err != nil {
		return "", err
	}
	return AppendDecision(placed, "Acceptance check: "+strings.TrimSpace(answer))
}
