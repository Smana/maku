// SPDX-License-Identifier: Apache-2.0

// Package value computes sustained-window net DevEx benefit and full learning cost reports on
// strictly separate axes (Q16, PR 9 Task 12). It never invents a developer hourly rate or a
// learning-volume KPI, stratifies by task family and repository, and defaults normal adaptation
// comparisons to current stable while reserving declared pre-learning baselines for the explicitly
// labelled feature-level ROI view.
package value

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Explicit comparison baseline labels (PR 9 Task 12 step 2).
const (
	BaselineCurrentStable = "current_stable"
	BaselinePreLearning   = "declared_pre_learning_baseline"

	CohortBiasDisclosureText = "Canary developers could see their experiment arm in provenance; observed canary lift carries visible-cohort bias."
)

// Closed autonomy recommendations emitted after a sustained evaluation window.
const (
	RecommendKeep    = "keep"
	RecommendObserve = "observe"
	RecommendOff     = "off"
)

// ErrPreLearningBaselineNotDeclared is returned when a feature-level ROI report requests
// pre-learning comparison without a declared baseline snapshot.
var ErrPreLearningBaselineNotDeclared = errors.New("value: pre_learning_baseline_not_declared")

// FamilyMetrics captures observed human-facing DevEx outcomes for one (repository, taskFamily)
// slice compared against its baseline.
type FamilyMetrics struct {
	Repository               string  `json:"repository"`
	TaskFamily               string  `json:"taskFamily"`
	AdmittedTasks            int     `json:"admittedTasks"`
	MergedTasks              int     `json:"mergedTasks"`
	RescuePerTask            float64 `json:"rescuePerTask"`
	BaselineRescuePerTask    float64 `json:"baselineRescuePerTask"`
	ReviewRoundsAvg          float64 `json:"reviewRoundsAvg"`
	BaselineReviewRoundsAvg  float64 `json:"baselineReviewRoundsAvg"`
	CIRoundsAvg              float64 `json:"ciRoundsAvg"`
	BaselineCIRoundsAvg      float64 `json:"baselineCIRoundsAvg"`
	WorkingSecondsAvg        float64 `json:"workingSecondsAvg"`
	BaselineWorkingSecAvg    float64 `json:"baselineWorkingSecAvg"`
	WaitingSecondsAvg        float64 `json:"waitingSecondsAvg"`
	BaselineWaitingSecAvg    float64 `json:"baselineWaitingSecAvg"`
	Disputes                 int     `json:"disputes"`
	Rollbacks                int     `json:"rollbacks"`
}

// LearningSpend aggregates full machine USD spend across all four learning stages (separate axis
// from human benefit; never converted into a synthetic dollar-per-developer-hour rate).
type LearningSpend struct {
	ReflectionUSD  float64 `json:"reflectionUSD"`
	ReplayUSD      float64 `json:"replayUSD"`
	ShadowUSD      float64 `json:"shadowUSD"`
	CanaryUSD      float64 `json:"canaryUSD"`
	DailyCapUSD    float64 `json:"dailyCapUSD"`
	MonthlyCapUSD  float64 `json:"monthlyCapUSD"`
}

// TotalUSD returns the sum of all learning spend components.
func (s LearningSpend) TotalUSD() float64 {
	return s.ReflectionUSD + s.ReplayUSD + s.ShadowUSD + s.CanaryUSD
}

// FamilyReport is one stratified row in a NetValueReport, preventing benefit confined to a single
// repository or task family from masking regressions elsewhere.
type FamilyReport struct {
	Repository           string  `json:"repository"`
	TaskFamily           string  `json:"taskFamily"`
	AdmittedTasks        int     `json:"admittedTasks"`
	MergedRate           float64 `json:"mergedRate"`
	RescueDeltaPerTask   float64 `json:"rescueDeltaPerTask"`   // positive = fewer human rescues
	ReviewRoundsDelta    float64 `json:"reviewRoundsDelta"`    // positive = fewer review rounds
	CIRoundsDelta        float64 `json:"ciRoundsDelta"`        // positive = fewer CI rounds
	WorkingSecondsDelta  float64 `json:"workingSecondsDelta"`  // positive = faster working time
	WaitingSecondsDelta  float64 `json:"waitingSecondsDelta"`  // positive = less waiting time
	Disputes             int     `json:"disputes"`
	Rollbacks            int     `json:"rollbacks"`
	PositiveBenefit      bool    `json:"positiveBenefit"`
}

// NetValueReport presents sustained DevEx benefit (human axis) beside full learning spend (machine
// USD axis), stratified by repository and task family, with explicit baseline and cohort bias notes.
type NetValueReport struct {
	WindowDays           int            `json:"windowDays"`
	BaselineKind         string         `json:"baselineKind"`  // current_stable or declared_pre_learning_baseline
	BaselineLabel        string         `json:"baselineLabel"` // human-readable label
	FeatureLevelROI      bool           `json:"featureLevelROI"`
	CohortBiasDisclosure string         `json:"cohortBiasDisclosure"`
	Families             []FamilyReport `json:"families"`
	RepositoriesWithLift int            `json:"repositoriesWithLift"`
	RepositoriesTotal    int            `json:"repositoriesTotal"`
	ConfinedToSingleRepo bool           `json:"confinedToSingleRepo"`
	HumanRescueDeltaAvg  float64        `json:"humanRescueDeltaAvg"`
	FlowDurationDeltaSec float64        `json:"flowDurationDeltaSec"`
	TotalDisputes        int            `json:"totalDisputes"`
	TotalRollbacks       int            `json:"totalRollbacks"`
	Spend                LearningSpend  `json:"spend"`
	TotalSpendUSD        float64        `json:"totalSpendUSD"`
	Recommendation       string         `json:"recommendation"` // keep, observe, off
	RecommendationReason string         `json:"recommendationReason"`
}

// ReportInput carries the stratified task-family observations and full learning spend for one window.
type ReportInput struct {
	WindowDays                  int
	FeatureLevelROI             bool // false => normal current_stable comparison; true => declared pre-learning ROI
	DeclaredPreLearningBaseline string
	Families                    []FamilyMetrics
	Spend                       LearningSpend
}

// BuildReport folds stratified family observations and full learning spend into a NetValueReport
// on separate benefit vs USD axes, emitting downgrade recommendations (observe/off) when sustained
// benefit is absent or negative (PR 9 Task 12).
func BuildReport(in ReportInput) (NetValueReport, error) {
	windowDays := in.WindowDays
	if windowDays <= 0 {
		windowDays = 30
	}
	baselineKind := BaselineCurrentStable
	baselineLabel := "current stable variant"
	if in.FeatureLevelROI {
		if strings.TrimSpace(in.DeclaredPreLearningBaseline) == "" {
			return NetValueReport{}, ErrPreLearningBaselineNotDeclared
		}
		baselineKind = BaselinePreLearning
		baselineLabel = fmt.Sprintf("declared pre-learning baseline (%s) — feature-level ROI only", strings.TrimSpace(in.DeclaredPreLearningBaseline))
	}

	rep := NetValueReport{
		WindowDays:           windowDays,
		BaselineKind:         baselineKind,
		BaselineLabel:        baselineLabel,
		FeatureLevelROI:      in.FeatureLevelROI,
		CohortBiasDisclosure: CohortBiasDisclosureText,
		Spend:                in.Spend,
		TotalSpendUSD:        in.Spend.TotalUSD(),
	}

	repoLift := map[string]bool{}
	repoSeen := map[string]bool{}
	totalAdmitted := 0
	weightedRescueDelta := 0.0
	weightedFlowDelta := 0.0

	sorted := slices.Clone(in.Families)
	slices.SortFunc(sorted, func(a, b FamilyMetrics) int {
		if c := strings.Compare(a.Repository, b.Repository); c != 0 {
			return c
		}
		return strings.Compare(a.TaskFamily, b.TaskFamily)
	})

	for _, fm := range sorted {
		if fm.AdmittedTasks <= 0 {
			continue
		}
		mergedRate := float64(fm.MergedTasks) / float64(fm.AdmittedTasks)
		rescueDelta := fm.BaselineRescuePerTask - fm.RescuePerTask
		reviewDelta := fm.BaselineReviewRoundsAvg - fm.ReviewRoundsAvg
		ciDelta := fm.BaselineCIRoundsAvg - fm.CIRoundsAvg
		workDelta := fm.BaselineWorkingSecAvg - fm.WorkingSecondsAvg
		waitDelta := fm.BaselineWaitingSecAvg - fm.WaitingSecondsAvg
		positive := rescueDelta > 0.02 && fm.Rollbacks == 0 && (reviewDelta >= 0 || ciDelta >= 0)

		rep.Families = append(rep.Families, FamilyReport{
			Repository:          fm.Repository,
			TaskFamily:          fm.TaskFamily,
			AdmittedTasks:       fm.AdmittedTasks,
			MergedRate:          mergedRate,
			RescueDeltaPerTask:  rescueDelta,
			ReviewRoundsDelta:   reviewDelta,
			CIRoundsDelta:       ciDelta,
			WorkingSecondsDelta: workDelta,
			WaitingSecondsDelta: waitDelta,
			Disputes:            fm.Disputes,
			Rollbacks:           fm.Rollbacks,
			PositiveBenefit:     positive,
		})
		repoSeen[fm.Repository] = true
		if positive {
			repoLift[fm.Repository] = true
		}
		totalAdmitted += fm.AdmittedTasks
		weightedRescueDelta += rescueDelta * float64(fm.AdmittedTasks)
		weightedFlowDelta += (workDelta + waitDelta) * float64(fm.AdmittedTasks)
		rep.TotalDisputes += fm.Disputes
		rep.TotalRollbacks += fm.Rollbacks
	}

	rep.RepositoriesTotal = len(repoSeen)
	rep.RepositoriesWithLift = len(repoLift)
	if rep.RepositoriesTotal > 1 && rep.RepositoriesWithLift == 1 {
		rep.ConfinedToSingleRepo = true
	}
	if totalAdmitted > 0 {
		rep.HumanRescueDeltaAvg = weightedRescueDelta / float64(totalAdmitted)
		rep.FlowDurationDeltaSec = weightedFlowDelta / float64(totalAdmitted)
	}

	// No-value / negative-value recommendation without inventing a $/dev-hour conversion.
	switch {
	case totalAdmitted == 0:
		rep.Recommendation = RecommendObserve
		rep.RecommendationReason = "insufficient_admitted_tasks_in_window"
	case rep.HumanRescueDeltaAvg < -0.02 || rep.TotalRollbacks >= 3:
		rep.Recommendation = RecommendOff
		rep.RecommendationReason = "sustained_negative_rescue_or_excess_rollbacks"
	case rep.HumanRescueDeltaAvg <= 0.01 && rep.TotalSpendUSD > 0:
		rep.Recommendation = RecommendObserve
		rep.RecommendationReason = "no_material_human_benefit_over_sustained_window"
	case rep.ConfinedToSingleRepo:
		rep.Recommendation = RecommendObserve
		rep.RecommendationReason = "benefit_confined_to_single_repository"
	default:
		rep.Recommendation = RecommendKeep
		rep.RecommendationReason = "sustained_human_benefit_observed"
	}

	return rep, nil
}
