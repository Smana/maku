// SPDX-License-Identifier: Apache-2.0

package value

import (
	"errors"
	"strings"
	"testing"
)

func TestNetValueReportSeparateAxesStratificationAndRecommendations(t *testing.T) {
	t.Run("normal comparison uses current stable, keeps axes separate, and discloses cohort bias", func(t *testing.T) {
		rep, err := BuildReport(ReportInput{
			WindowDays: 30,
			Families: []FamilyMetrics{
				{
					Repository: "Smana/maku", TaskFamily: "charts", AdmittedTasks: 20, MergedTasks: 18,
					RescuePerTask: 0.15, BaselineRescuePerTask: 0.45,
					ReviewRoundsAvg: 1.2, BaselineReviewRoundsAvg: 2.1,
					CIRoundsAvg: 1.1, BaselineCIRoundsAvg: 1.9,
					WorkingSecondsAvg: 240, BaselineWorkingSecAvg: 320,
					WaitingSecondsAvg: 600, BaselineWaitingSecAvg: 900,
				},
				{
					Repository: "Smana/runlore", TaskFamily: "go-cli", AdmittedTasks: 15, MergedTasks: 14,
					RescuePerTask: 0.20, BaselineRescuePerTask: 0.40,
					ReviewRoundsAvg: 1.3, BaselineReviewRoundsAvg: 1.8,
					CIRoundsAvg: 1.0, BaselineCIRoundsAvg: 1.5,
					WorkingSecondsAvg: 200, BaselineWorkingSecAvg: 250,
					WaitingSecondsAvg: 400, BaselineWaitingSecAvg: 550,
				},
			},
			Spend: LearningSpend{ReflectionUSD: 1.2, ReplayUSD: 2.1, ShadowUSD: 1.5, CanaryUSD: 0.7, DailyCapUSD: 2.0, MonthlyCapUSD: 30.0},
		})
		if err != nil {
			t.Fatalf("BuildReport: %v", err)
		}
		if rep.BaselineKind != BaselineCurrentStable {
			t.Fatalf("BaselineKind = %q, want current_stable", rep.BaselineKind)
		}
		if !strings.Contains(rep.CohortBiasDisclosure, "see their experiment arm") {
			t.Fatalf("missing cohort bias disclosure: %q", rep.CohortBiasDisclosure)
		}
		if rep.TotalSpendUSD < 5.49 || rep.TotalSpendUSD > 5.51 {
			t.Fatalf("TotalSpendUSD = %v, want 5.5", rep.TotalSpendUSD)
		}
		if rep.Recommendation != RecommendKeep || rep.ConfinedToSingleRepo {
			t.Fatalf("unexpected recommendation: %+v", rep)
		}
	})

	t.Run("benefit confined to one lucky repository is surfaced explicitly", func(t *testing.T) {
		rep, err := BuildReport(ReportInput{
			WindowDays: 30,
			Families: []FamilyMetrics{
				{
					Repository: "Smana/lucky", TaskFamily: "charts", AdmittedTasks: 20, MergedTasks: 19,
					RescuePerTask: 0.1, BaselineRescuePerTask: 0.6,
					ReviewRoundsAvg: 1.0, BaselineReviewRoundsAvg: 2.0,
				},
				{
					Repository: "Smana/flat", TaskFamily: "go", AdmittedTasks: 20, MergedTasks: 18,
					RescuePerTask: 0.4, BaselineRescuePerTask: 0.4,
					ReviewRoundsAvg: 2.0, BaselineReviewRoundsAvg: 2.0,
				},
			},
			Spend: LearningSpend{ReflectionUSD: 3.0},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !rep.ConfinedToSingleRepo || rep.Recommendation != RecommendObserve {
			t.Fatalf("single-repo benefit must be flagged: confined=%t rec=%s", rep.ConfinedToSingleRepo, rep.Recommendation)
		}
	})

	t.Run("sustained negative benefit recommends off and feature-level ROI requires declared pre-learning baseline", func(t *testing.T) {
		if _, err := BuildReport(ReportInput{FeatureLevelROI: true}); !errors.Is(err, ErrPreLearningBaselineNotDeclared) {
			t.Fatalf("missing baseline: got %v, want ErrPreLearningBaselineNotDeclared", err)
		}
		rep, err := BuildReport(ReportInput{
			WindowDays:                  30,
			FeatureLevelROI:             true,
			DeclaredPreLearningBaseline: "v0.9-pre-learning",
			Families: []FamilyMetrics{
				{
					Repository: "Smana/maku", TaskFamily: "docs", AdmittedTasks: 20, MergedTasks: 15,
					RescuePerTask: 0.55, BaselineRescuePerTask: 0.30, Rollbacks: 3,
				},
			},
			Spend: LearningSpend{ReplayUSD: 8.0},
		})
		if err != nil {
			t.Fatal(err)
		}
		if rep.BaselineKind != BaselinePreLearning || rep.Recommendation != RecommendOff {
			t.Fatalf("unexpected negative ROI report: baseline=%s rec=%s", rep.BaselineKind, rep.Recommendation)
		}
	})
}
