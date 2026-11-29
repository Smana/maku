// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/learning/value"
)

// FormatExceptionalLearningDigest renders a concise Slack digest ONLY when material benefit,
// material spend (>=$5 or >=75% monthly cap), a breaker trip, or a no-value downgrade recommendation
// occurred (PR 9 Task 12). When nothing material occurred, ok is false so Slack stays quiet.
func FormatExceptionalLearningDigest(rep value.NetValueReport, trippedBreakers int) (text string, ok bool) {
	materialBenefit := rep.HumanRescueDeltaAvg >= 0.10 || rep.HumanRescueDeltaAvg <= -0.05
	materialSpend := rep.TotalSpendUSD >= 5.0 || (rep.Spend.MonthlyCapUSD > 0 && rep.TotalSpendUSD >= 0.75*rep.Spend.MonthlyCapUSD)
	downgrade := rep.Recommendation == value.RecommendObserve || rep.Recommendation == value.RecommendOff
	if !materialBenefit && !materialSpend && trippedBreakers == 0 && !downgrade {
		return "", false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Learning digest (%dd · %s)*\n", rep.WindowDays, rep.BaselineLabel)
	fmt.Fprintf(&b, "• Benefit axis: human rescue delta %+.1f%% · flow delta %+.0fs · disputes %d · rollbacks %d\n",
		rep.HumanRescueDeltaAvg*100, rep.FlowDurationDeltaSec, rep.TotalDisputes, rep.TotalRollbacks)
	fmt.Fprintf(&b, "• Spend axis (separate budget): $%.2f total (reflect $%.2f · replay $%.2f · shadow $%.2f · canary $%.2f)\n",
		rep.TotalSpendUSD, rep.Spend.ReflectionUSD, rep.Spend.ReplayUSD, rep.Spend.ShadowUSD, rep.Spend.CanaryUSD)
	if trippedBreakers > 0 {
		fmt.Fprintf(&b, "• Breakers tripped: %d (autonomy reduced to observe)\n", trippedBreakers)
	}
	if downgrade {
		fmt.Fprintf(&b, "• Recommendation: switch to `%s` (%s)\n", rep.Recommendation, rep.RecommendationReason)
	}
	fmt.Fprintf(&b, "_%s_", rep.CohortBiasDisclosure)
	return b.String(), true
}
