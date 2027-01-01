// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/roomview"
)

func TestStartWhyNamesTheFix(t *testing.T) {
	for why, want := range map[string]string{
		"repository_not_offered": "human.intake.plan.repositories",
		"access_unwired":         "human.githubLink",
		"sponsored":              "sponsored",
		"unknown_code":           "unknown_code",
	} {
		if got := StartWhy(why); !strings.Contains(got, want) {
			t.Errorf("StartWhy(%q) = %q, want %q", why, got, want)
		}
	}
}

// What maku start asks about is what the New task page shows: the ceiling of the workflow the plan runs, for each issue
// it files. The plan's own budget is its issues' sum on the default workflow, $5.10 each.
func TestTheCardPricesTheWorkflowThePlanRuns(t *testing.T) {
	standard := &HandoffWorkflowChoice{Name: "standard", CeilingUSD: 5.1, StepUpCeilingUSD: 13.6}
	careful := &HandoffWorkflowChoice{Name: "careful", CeilingUSD: 13.6}
	quick := &HandoffWorkflowChoice{Name: "quick", CeilingUSD: 1.02, StepUpCeilingUSD: 5.1}
	for _, tc := range []struct {
		name   string
		picked *HandoffWorkflowChoice
		issues int
		whole  bool
		want   string
	}{
		{"one issue", nil, 1, true, "up to $5.10 · up to $13.60 if it steps up"},
		{"three issues", nil, 3, true, "up to $15.30 · up to $40.80 if it steps up"},
		{"one issue on careful", careful, 1, true, "up to $13.60"},
		{"three issues on careful", careful, 3, true, "up to $40.80"},
		{"three issues on quick", quick, 3, true, "up to $3.06 · up to $15.30 if it steps up"},
		{"three issues, of which the first is filed", careful, 3, false, "up to $13.60"},
	} {
		profile, active := "", standard
		if tc.picked != nil {
			profile, active = tc.picked.Name, tc.picked
		}
		issues := strings.TrimSuffix(strings.Repeat(fmt.Sprintf(`{"profile":%q},`, profile), tc.issues), ",")
		card, _ := HandoffCard(HandoffCheckResponse{Workflow: "standard", WholePlans: tc.whole, DefaultChoice: standard, ActiveChoice: active,
			Plan: json.RawMessage(fmt.Sprintf(`{"budget":{"ceilingUSD":%v},"issues":[%s]}`, 5.1*float64(tc.issues), issues))})
		if got := roomview.CostLine(card); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
