// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/triage"
)

// Closed canary arm values recorded in agents.ogenki.io/learning-arm (A10, Task 7).
// Distinct from agents.ogenki.io/canary (hardening) and agents.ogenki.io/cohort (profile eval).
const (
	ArmCandidate = "candidate"
	ArmControl   = "control"
	ArmExcluded  = "excluded"
)

// Closed canary admission errors.
var (
	ErrCanaryNotConsented       = errors.New("eval: canary_not_consented")
	ErrCanaryScopeConflict      = errors.New("eval: one_variable_per_scope_conflict")
	ErrCanaryEvalCohortConflict = errors.New("eval: scope_has_configured_evaluation_treatment (A10)")
	ErrCanaryKindNotAllowed     = errors.New("eval: adaptation_kind_not_allowed_for_mode")
	ErrCanaryCapExceeded        = errors.New("eval: canary_cap_exceeded")
)

// CanaryExperiment describes one pre-registered live canary experiment bound to a scope.
type CanaryExperiment struct {
	EvaluationID   string
	Repository     string
	ScopeKey       string
	TaskClass      string
	Role           string
	AdaptationKind string
	BundleID       string // required when interacting changes share one bundle
	CandidateSHA   string
	BaselineSHA    string
	PolicyHash     string
	AllocationSalt string
	MaxPercent     int
	MaxTasks       int
	AdmittedSoFar  int
}

// CheckCanaryAdmission verifies standing repository canary consent, adaptation allow-list,
// one-variable-per-scope isolation, and exclusivity with the factory's evaluation treatment (A10).
func CheckCanaryAdmission(
	cfg *config.Config,
	exp CanaryExperiment,
	activeInScope []CanaryExperiment,
	scopeHasEvalTreatment bool,
) error {
	if cfg == nil || !cfg.Learning.IsEnabled() {
		return ErrCanaryNotConsented
	}
	mode := cfg.EffectiveLearningMode(exp.Repository)
	if mode != config.LearningModeAssist && mode != config.LearningModeEvolve {
		return fmt.Errorf("%w: mode is %s", ErrCanaryNotConsented, mode)
	}
	repoCfg := cfg.RepositoryFor(exp.Repository)
	if repoCfg == nil || repoCfg.Learning == nil || repoCfg.Learning.Canary == nil {
		return ErrCanaryNotConsented
	}
	canaryCfg := repoCfg.Learning.Canary
	if scopeHasEvalTreatment {
		return ErrCanaryEvalCohortConflict
	}
	if mode == config.LearningModeAssist && exp.AdaptationKind != config.AdaptationLessonRetrieval {
		return fmt.Errorf("%w: assist allows lesson-retrieval only", ErrCanaryKindNotAllowed)
	}
	if mode == config.LearningModeEvolve && !slices.Contains(repoCfg.Learning.Adaptations, exp.AdaptationKind) {
		return fmt.Errorf("%w: %s not in repository allow-list", ErrCanaryKindNotAllowed, exp.AdaptationKind)
	}
	if len(canaryCfg.Roles) > 0 && !slices.Contains(canaryCfg.Roles, exp.Role) {
		return fmt.Errorf("%w: role %s not consented", ErrCanaryNotConsented, exp.Role)
	}
	if exp.MaxPercent <= 0 || exp.MaxPercent > canaryCfg.MaxPercent {
		return fmt.Errorf("%w: percent %d exceeds standing cap %d", ErrCanaryCapExceeded, exp.MaxPercent, canaryCfg.MaxPercent)
	}
	if exp.MaxTasks <= 0 || exp.MaxTasks > canaryCfg.MaxTasks {
		return fmt.Errorf("%w: maxTasks %d exceeds standing cap %d", ErrCanaryCapExceeded, exp.MaxTasks, canaryCfg.MaxTasks)
	}
	if exp.AllocationSalt == "" || exp.PolicyHash == "" {
		return errors.New("eval: allocation salt and policy hash are required")
	}
	for _, other := range activeInScope {
		if other.ScopeKey != exp.ScopeKey || other.EvaluationID == exp.EvaluationID {
			continue
		}
		// One independent live variable per scope; interacting candidates must share a single BundleID.
		if exp.BundleID == "" || other.BundleID != exp.BundleID {
			return fmt.Errorf("%w: active experiment %s already holds scope %s", ErrCanaryScopeConflict, other.EvaluationID, exp.ScopeKey)
		}
	}
	return nil
}

// CanaryAllocationInput is the per-task input for deterministic salted cohort allocation.
type CanaryAllocationInput struct {
	TaskID                string
	Repository            string
	TaskClass             string
	Role                  string
	ExistingEvalCohort    string // from triage.Cohort*; CohortTreatment is excluded (A10)
	ScopeHasEvalTreatment bool
	OptedOut              bool
	WithoutRecall         bool
	Experiment            CanaryExperiment
}

// CanaryAssignment is the immutable per-task cohort assignment written to agents.ogenki.io/learning-arm.
type CanaryAssignment struct {
	Arm             string // candidate, control, excluded
	EffectiveSHA    string // CandidateSHA only when Arm==candidate && !OptedOut; else BaselineSHA
	PolicyHash      string
	EvaluationID    string
	AnnotationValue string // bounded string for agents.ogenki.io/learning-arm
	ExcludeReason   string
}

// AllocateCanary deterministically assigns taskID using sha256(taskID|salt), enforcing A10
// exclusivity with evaluation treatment cohorts and never letting an excluded task receive the
// candidate through any other stage.
func AllocateCanary(in CanaryAllocationInput) CanaryAssignment {
	exp := in.Experiment
	base := CanaryAssignment{
		Arm:          ArmExcluded,
		EffectiveSHA: exp.BaselineSHA,
		PolicyHash:   exp.PolicyHash,
		EvaluationID: exp.EvaluationID,
	}
	switch {
	case in.ScopeHasEvalTreatment || in.ExistingEvalCohort == triage.CohortTreatment:
		base.ExcludeReason = "evaluation_treatment_exclusive"
		base.AnnotationValue = formatArmAnnotation(ArmExcluded, exp.EvaluationID, exp.PolicyHash)
		return base
	case in.Repository != exp.Repository || (exp.TaskClass != "" && in.TaskClass != exp.TaskClass) || (exp.Role != "" && in.Role != exp.Role):
		base.ExcludeReason = "scope_mismatch"
		base.AnnotationValue = formatArmAnnotation(ArmExcluded, exp.EvaluationID, exp.PolicyHash)
		return base
	case exp.AdmittedSoFar >= exp.MaxTasks:
		base.ExcludeReason = "max_tasks_reached"
		base.AnnotationValue = formatArmAnnotation(ArmExcluded, exp.EvaluationID, exp.PolicyHash)
		return base
	}

	bucket := hashBucketPercent(in.TaskID, exp.AllocationSalt)
	arm := ArmControl
	effective := exp.BaselineSHA
	if bucket < exp.MaxPercent {
		arm = ArmCandidate
		// Intention-to-treat: an opted-out task keeps its arm assignment in the denominator,
		// while receiving the stable baseline variant at execution time.
		if !in.OptedOut {
			effective = exp.CandidateSHA
		}
	}
	return CanaryAssignment{
		Arm:             arm,
		EffectiveSHA:    effective,
		PolicyHash:      exp.PolicyHash,
		EvaluationID:    exp.EvaluationID,
		AnnotationValue: formatArmAnnotation(arm, exp.EvaluationID, exp.PolicyHash),
	}
}

func hashBucketPercent(taskID, salt string) int {
	h := sha256.Sum256([]byte(taskID + "|" + salt))
	return int(binary.BigEndian.Uint64(h[:8]) % 100)
}

func formatArmAnnotation(arm, evalID, policyHash string) string {
	shortPolicy := strings.TrimPrefix(policyHash, "sha256:")
	if len(shortPolicy) > 12 {
		shortPolicy = shortPolicy[:12]
	}
	return arm + ":" + evalID + ":" + shortPolicy
}

// CanaryObservation is one completed task's outcome for intention-to-treat (ITT) canary analysis.
type CanaryObservation struct {
	TaskID           string
	DuplicateCluster string
	AssignedArm      string // candidate or control
	OptedOut         bool
	WithoutRecall    bool
	FallbackBaseline bool // outage fallback: excluded from analysis and counted separately (Q20, A12)
	HumanRescued     bool
	MergedPR         bool
	Reverted         bool
	PostMergeFinding bool
	CostMicroUSD     int64
	DurationSeconds  float64
}

// CanaryITTSummary holds intention-to-treat arm denominators and outage exclusion counts.
type CanaryITTSummary struct {
	CandidateCount      int
	ControlCount        int
	CandidateRescued    int
	ControlRescued      int
	OptOutKeptInDenom   int
	OutageExcludedCount int
}

// SummarizeCanaryITT computes intention-to-treat counts: opted-out and without_recall tasks
// stay in their assigned arm's denominator, while outage fallbackBaseline runs are excluded
// and explicitly counted (A10, A12, Q20).
func SummarizeCanaryITT(obs []CanaryObservation) CanaryITTSummary {
	var s CanaryITTSummary
	for _, o := range obs {
		if o.FallbackBaseline {
			s.OutageExcludedCount++
			continue
		}
		if o.AssignedArm != ArmCandidate && o.AssignedArm != ArmControl {
			continue
		}
		if o.OptedOut || o.WithoutRecall {
			s.OptOutKeptInDenom++
		}
		if o.AssignedArm == ArmCandidate {
			s.CandidateCount++
			if o.HumanRescued {
				s.CandidateRescued++
			}
		} else {
			s.ControlCount++
			if o.HumanRescued {
				s.ControlRescued++
			}
		}
	}
	return s
}
