// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/triage"
)

func sampleCanaryConfig(mode string) *config.Config {
	en := true
	return &config.Config{
		Learning: config.FactoryLearning{Enabled: &en},
		Repositories: []config.Repository{
			{
				Name: "Smana/maku",
				Learning: &config.RepositoryLearning{
					Mode:        mode,
					Adaptations: []string{config.AdaptationLessonRetrieval, config.AdaptationPrompt},
					Canary: &config.LearningCanary{
						MaxPercent: 20,
						MaxTasks:   50,
						Roles:      []string{"implementer"},
					},
				},
			},
		},
	}
}

func TestCanaryAdmissionExclusivityAndOneVariablePerScope(t *testing.T) {
	cfg := sampleCanaryConfig(config.LearningModeAssist)
	exp := CanaryExperiment{
		EvaluationID: "eval_c1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		TaskClass: "charts", Role: "implementer", AdaptationKind: config.AdaptationLessonRetrieval,
		CandidateSHA: "sha256:cand", BaselineSHA: "sha256:base",
		PolicyHash: "sha256:abcdef1234567890", AllocationSalt: "salt-exp1",
		MaxPercent: 10, MaxTasks: 30,
	}

	if err := CheckCanaryAdmission(cfg, exp, nil, false); err != nil {
		t.Fatalf("valid assist lesson-retrieval canary failed: %v", err)
	}
	// Assist refuses prompt adaptation.
	promptExp := exp
	promptExp.AdaptationKind = config.AdaptationPrompt
	if err := CheckCanaryAdmission(cfg, promptExp, nil, false); !errors.Is(err, ErrCanaryKindNotAllowed) {
		t.Fatalf("want ErrCanaryKindNotAllowed in assist mode, got %v", err)
	}
	// Exclusivity with configured evaluation treatment cohort (A10).
	if err := CheckCanaryAdmission(cfg, exp, nil, true); !errors.Is(err, ErrCanaryEvalCohortConflict) {
		t.Fatalf("want ErrCanaryEvalCohortConflict, got %v", err)
	}
	// One variable per scope without shared bundle id.
	other := exp
	other.EvaluationID = "eval_c2"
	if err := CheckCanaryAdmission(cfg, exp, []CanaryExperiment{other}, false); !errors.Is(err, ErrCanaryScopeConflict) {
		t.Fatalf("want ErrCanaryScopeConflict, got %v", err)
	}
	// Shared bundle ID is allowed.
	exp.BundleID = "bundle_1"
	other.BundleID = "bundle_1"
	if err := CheckCanaryAdmission(cfg, exp, []CanaryExperiment{other}, false); err != nil {
		t.Fatalf("shared bundle id should be permitted: %v", err)
	}
}

func TestCanaryAllocationSaltedDeterministicAndITT(t *testing.T) {
	exp := CanaryExperiment{
		EvaluationID: "eval_c1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		TaskClass: "charts", Role: "implementer", AdaptationKind: config.AdaptationLessonRetrieval,
		CandidateSHA: "sha256:cand", BaselineSHA: "sha256:base",
		PolicyHash: "sha256:abcdef1234567890", AllocationSalt: "salt-exp1",
		MaxPercent: 50, MaxTasks: 50,
	}

	// Deterministic for same taskID + salt.
	a1 := AllocateCanary(CanaryAllocationInput{
		TaskID: "abc23456", Repository: "Smana/maku", TaskClass: "charts", Role: "implementer",
		ExistingEvalCohort: triage.CohortControl, Experiment: exp,
	})
	a2 := AllocateCanary(CanaryAllocationInput{
		TaskID: "abc23456", Repository: "Smana/maku", TaskClass: "charts", Role: "implementer",
		ExistingEvalCohort: triage.CohortControl, Experiment: exp,
	})
	if a1 != a2 || !strings.HasPrefix(a1.AnnotationValue, a1.Arm+":eval_c1:abcdef123456") {
		t.Fatalf("allocation not deterministic or annotation wrong: %+v vs %+v", a1, a2)
	}

	// Task in evaluation treatment cohort is excluded (A10).
	excl := AllocateCanary(CanaryAllocationInput{
		TaskID: "abc23456", Repository: "Smana/maku", TaskClass: "charts", Role: "implementer",
		ExistingEvalCohort: triage.CohortTreatment, Experiment: exp,
	})
	if excl.Arm != ArmExcluded || excl.EffectiveSHA != exp.BaselineSHA {
		t.Fatalf("treatment task must be excluded from learning canary: %+v", excl)
	}

	// ITT analysis: opted-out & without_recall stay in denominator; outage fallbackBaseline is excluded & counted.
	itt := SummarizeCanaryITT([]CanaryObservation{
		{TaskID: "t1", AssignedArm: ArmCandidate, HumanRescued: false},
		{TaskID: "t2", AssignedArm: ArmCandidate, WithoutRecall: true, HumanRescued: true},
		{TaskID: "t3", AssignedArm: ArmCandidate, FallbackBaseline: true, HumanRescued: true},
		{TaskID: "t4", AssignedArm: ArmControl, OptedOut: true, HumanRescued: true},
	})
	if itt.CandidateCount != 2 || itt.ControlCount != 1 || itt.OptOutKeptInDenom != 2 || itt.OutageExcludedCount != 1 {
		t.Fatalf("ITT summary wrong: %+v", itt)
	}
}
