// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/learning/value"
)

func TestFormatExceptionalLearningDigest(t *testing.T) {
	quiet := value.NetValueReport{
		WindowDays:           30,
		BaselineLabel:        "current stable variant",
		CohortBiasDisclosure: value.CohortBiasDisclosureText,
		HumanRescueDeltaAvg:  0.02,
		TotalSpendUSD:        1.0,
		Spend:                value.LearningSpend{MonthlyCapUSD: 30},
		Recommendation:       value.RecommendKeep,
	}
	if _, ok := FormatExceptionalLearningDigest(quiet, 0); ok {
		t.Fatal("quiet window with no material benefit/spend/breaker must stay silent")
	}

	material := quiet
	material.HumanRescueDeltaAvg = 0.25
	material.TotalSpendUSD = 6.5
	material.Spend.ReplayUSD = 4.0
	material.Spend.ShadowUSD = 2.5
	msg, ok := FormatExceptionalLearningDigest(material, 1)
	if !ok {
		t.Fatal("material learning window must produce digest")
	}
	for _, want := range []string{"Benefit axis", "Spend axis", "$6.50", "Breakers tripped: 1", "see their experiment arm"} {
		if !strings.Contains(msg, want) {
			t.Errorf("digest missing %q:\n%s", want, msg)
		}
	}
}
