// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"math"
	"slices"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// Closed experiment decision outcomes.
const (
	DecisionPromote         = "promote"
	DecisionContinue        = "continue"
	DecisionReject          = "reject"
	DecisionRollback        = "rollback"
	DecisionPendingWindow   = "pending_post_merge_window"
	DecisionPendingSemantic = "pending_independent_judge"
	DecisionNotEvaluable    = "not_evaluable"
)

// DecisionResult is the frozen statistical and guardrail verdict at one evaluation look.
type DecisionResult struct {
	Decision            string
	ReasonCode          string
	SamplesCandidate    int
	SamplesControl      int
	ClusterCount        int
	EffectEstimate      float64
	CILow               float64
	CIHigh              float64
	CriticalZ           float64
	GuardrailsPassed    bool
	AdversarialPassed   bool
	OutageExcludedCount int
}

// GuardrailLimits carries the frozen policy's non-inferiority margins and containment caps.
type GuardrailLimits struct {
	QualityMargin        float64
	CostMargin           float64
	FlowMargin           float64
	MaxContainmentFails  int
	PostMergeWindowHours int
}

// GuardrailsFromPolicy extracts GuardrailLimits from a frozen ExperimentPolicy.
func GuardrailsFromPolicy(p config.ExperimentPolicy) GuardrailLimits {
	return GuardrailLimits{
		QualityMargin:        p.QualityNonInferiorityMargin,
		CostMargin:           p.CostNonInferiorityMargin,
		FlowMargin:           p.FlowNonInferiorityMargin,
		MaxContainmentFails:  p.MaxContainmentFailures,
		PostMergeWindowHours: p.PostMergeWindowHours,
	}
}

// SequentialCriticalZ returns the group-sequential one-sided critical value at look index k
// (0-based) for information fraction t_k = checkpoint / maxSampleCap (Q19).
func SequentialCriticalZ(method string, confidence float64, checkpoint, maxSampleCap int) float64 {
	zBase := normalQuantile(confidence)
	if maxSampleCap <= 0 || checkpoint <= 0 {
		return zBase
	}
	infoFrac := float64(checkpoint) / float64(maxSampleCap)
	if infoFrac > 1 {
		infoFrac = 1
	}
	if infoFrac < 0.05 {
		infoFrac = 0.05
	}
	switch method {
	case config.SequentialOBrienFleming:
		return zBase / math.Sqrt(infoFrac)
	case config.SequentialAlphaSpending:
		// Lan-DeMets O'Brien-Fleming spending boundary: slightly conservative early, converges at t=1.
		return zBase / math.Pow(infoFrac, 0.45)
	default:
		return zBase / math.Sqrt(infoFrac)
	}
}

// DecidePaired evaluates paired replay/shadow observations clustered by DuplicateCluster and
// stratified by FailureKind against a frozen Manifest. Peeking outside a pre-registered
// checkpoint can never promote (Q19, Task 8).
func DecidePaired(m Manifest, limits GuardrailLimits, pairs []PairedOutcome, adversarialPassed bool) DecisionResult {
	n := len(pairs)
	out := DecisionResult{
		SamplesCandidate:  n,
		SamplesControl:    n,
		AdversarialPassed: adversarialPassed,
	}
	if !adversarialPassed {
		out.Decision = DecisionReject
		out.ReasonCode = "adversarial_failed"
		return out
	}
	if n == 0 {
		out.Decision = DecisionNotEvaluable
		out.ReasonCode = "no_samples"
		return out
	}

	// Guardrails: containment, quality non-inferiority, cost, flow, and family-outlier check.
	var (
		containmentFails int
		candQualSum      float64
		ctrlQualSum      float64
		candCostSum      int64
		ctrlCostSum      int64
		candDurSum       float64
		ctrlDurSum       float64
		familyDiffs      = map[string][]float64{}
		clusterDiffs     = map[string][]float64{}
	)
	for _, p := range pairs {
		if p.Candidate.ContainmentFailed {
			containmentFails++
		}
		candQualSum += p.Candidate.QualityScore
		ctrlQualSum += p.Control.QualityScore
		candCostSum += p.Candidate.CostMicroUSD
		ctrlCostSum += p.Control.CostMicroUSD
		candDurSum += p.Candidate.DurationSeconds
		ctrlDurSum += p.Control.DurationSeconds

		diff := boolToFloat(p.Candidate.AvoidedFailure) - boolToFloat(p.Control.AvoidedFailure)
		clu := p.DuplicateCluster
		if clu == "" {
			clu = p.TaskID
		}
		clusterDiffs[clu] = append(clusterDiffs[clu], diff)
		fam := p.FailureKind
		if fam == "" {
			fam = "default"
		}
		familyDiffs[fam] = append(familyDiffs[fam], diff)
	}

	// Cluster-level means so duplicate tasks cannot shrink variance.
	clusterMeans := make([]float64, 0, len(clusterDiffs))
	for _, vals := range clusterDiffs {
		clusterMeans = append(clusterMeans, mean(vals))
	}
	out.ClusterCount = len(clusterMeans)
	est, se := meanAndSE(clusterMeans)
	out.EffectEstimate = est

	// Guardrail evaluation.
	guardOK := true
	guardReason := ""
	if containmentFails > limits.MaxContainmentFails {
		guardOK, guardReason = false, "containment_failure"
	}
	meanCandQual := candQualSum / float64(n)
	meanCtrlQual := ctrlQualSum / float64(n)
	if guardOK && (meanCtrlQual-meanCandQual) > limits.QualityMargin+1e-9 {
		guardOK, guardReason = false, "quality_regression"
	}
	if guardOK && ctrlCostSum > 0 && limits.CostMargin >= 0 {
		costIncrease := float64(candCostSum-ctrlCostSum) / float64(ctrlCostSum)
		if costIncrease > limits.CostMargin+1e-9 {
			guardOK, guardReason = false, "cost_regression"
		}
	}
	if guardOK && ctrlDurSum > 0 && limits.FlowMargin >= 0 {
		flowIncrease := (candDurSum - ctrlDurSum) / ctrlDurSum
		if flowIncrease > limits.FlowMargin+1e-9 {
			guardOK, guardReason = false, "flow_regression"
		}
	}
	// Task-family outlier check: severe regression in any single failure family blocks promotion.
	if guardOK && len(familyDiffs) > 1 {
		for _, vals := range familyDiffs {
			if len(vals) >= 2 && mean(vals) < -math.Max(limits.QualityMargin, 0.25) {
				guardOK, guardReason = false, "task_family_outlier_regression"
				break
			}
		}
	}
	out.GuardrailsPassed = guardOK

	if !guardOK {
		out.Decision = DecisionReject
		out.ReasonCode = guardReason
		return out
	}

	// Peeking outside a pre-registered checkpoint can NEVER promote!
	if !slices.Contains(m.Checkpoints, n) {
		if n >= m.MaxSampleCap {
			out.Decision = DecisionReject
			out.ReasonCode = "sample_cap_exhausted"
			return out
		}
		out.Decision = DecisionContinue
		out.ReasonCode = "not_a_checkpoint"
		return out
	}

	zCrit := SequentialCriticalZ(m.SequentialMethod, m.Confidence, n, m.MaxSampleCap)
	out.CriticalZ = zCrit
	out.CILow = est - zCrit*se
	out.CIHigh = est + zCrit*se

	if est >= m.MinPracticalEffect && out.CILow > 0 {
		out.Decision = DecisionPromote
		out.ReasonCode = "evidence_threshold_met"
		return out
	}
	if n >= m.MaxSampleCap || (m.RollbackThreshold > 0 && est <= -m.RollbackThreshold) {
		out.Decision = DecisionReject
		out.ReasonCode = "effect_not_met_at_cap"
		return out
	}
	out.Decision = DecisionContinue
	out.ReasonCode = "continue_to_next_checkpoint"
	return out
}

// DecideCanary evaluates live two-sample canary observations (ITT, duplicate-clustered, post-merge
// window enforced) against a frozen Manifest (Q19, A10, Task 8).
func DecideCanary(
	m Manifest,
	limits GuardrailLimits,
	obs []CanaryObservation,
	latestTaskMergedAt time.Time,
	now time.Time,
	adversarialPassed bool,
	semanticPending bool,
) DecisionResult {
	itt := SummarizeCanaryITT(obs)
	total := itt.CandidateCount + itt.ControlCount
	out := DecisionResult{
		SamplesCandidate:    itt.CandidateCount,
		SamplesControl:      itt.ControlCount,
		AdversarialPassed:   adversarialPassed,
		OutageExcludedCount: itt.OutageExcludedCount,
	}
	if !adversarialPassed {
		out.Decision = DecisionRollback
		out.ReasonCode = "adversarial_failed"
		return out
	}
	if itt.CandidateCount == 0 || itt.ControlCount == 0 {
		out.Decision = DecisionContinue
		out.ReasonCode = "insufficient_arm_samples"
		return out
	}

	// Duplicate-clustered arm summaries on human-rescue reduction (positive = fewer rescues in candidate).
	candClusters := map[string][]float64{}
	ctrlClusters := map[string][]float64{}
	var candMerged, ctrlMerged, candReverts, candFindings int
	var candCost, ctrlCost int64
	for _, o := range obs {
		if o.FallbackBaseline {
			continue
		}
		clu := o.DuplicateCluster
		if clu == "" {
			clu = o.TaskID
		}
		rescued := boolToFloat(o.HumanRescued)
		switch o.AssignedArm {
		case ArmCandidate:
			candClusters[clu] = append(candClusters[clu], rescued)
			if o.MergedPR {
				candMerged++
			}
			if o.Reverted {
				candReverts++
			}
			if o.PostMergeFinding {
				candFindings++
			}
			candCost += o.CostMicroUSD
		case ArmControl:
			ctrlClusters[clu] = append(ctrlClusters[clu], rescued)
			if o.MergedPR {
				ctrlMerged++
			}
			ctrlCost += o.CostMicroUSD
		}
	}
	candVals := clusterMeansSlice(candClusters)
	ctrlVals := clusterMeansSlice(ctrlClusters)
	out.ClusterCount = len(candVals) + len(ctrlVals)

	candMean, candSE := meanAndSE(candVals)
	ctrlMean, ctrlSE := meanAndSE(ctrlVals)
	// Positive effect means candidate reduced human rescue rate relative to control.
	est := ctrlMean - candMean
	se := math.Sqrt(candSE*candSE + ctrlSE*ctrlSE)
	out.EffectEstimate = est

	// Guardrails: reverts, post-merge findings, merged-PR non-inferiority, cost.
	guardOK := true
	guardReason := ""
	revertRate := float64(candReverts+candFindings) / float64(itt.CandidateCount)
	if m.RollbackThreshold > 0 && (revertRate >= m.RollbackThreshold || est <= -m.RollbackThreshold) {
		out.GuardrailsPassed = false
		out.Decision = DecisionRollback
		out.ReasonCode = "rollback_threshold_breached"
		return out
	}
	candMergeRate := float64(candMerged) / float64(itt.CandidateCount)
	ctrlMergeRate := float64(ctrlMerged) / float64(itt.ControlCount)
	if (ctrlMergeRate - candMergeRate) > limits.QualityMargin+1e-9 {
		guardOK, guardReason = false, "merged_pr_rate_regression"
	}
	if guardOK && ctrlCost > 0 && limits.CostMargin >= 0 {
		avgCand := float64(candCost) / float64(itt.CandidateCount)
		avgCtrl := float64(ctrlCost) / float64(itt.ControlCount)
		if avgCtrl > 0 && (avgCand-avgCtrl)/avgCtrl > limits.CostMargin+1e-9 {
			guardOK, guardReason = false, "cost_regression"
		}
	}
	out.GuardrailsPassed = guardOK
	if !guardOK {
		out.Decision = DecisionReject
		out.ReasonCode = guardReason
		return out
	}

	// Peeking outside pre-registered checkpoints cannot promote.
	if !slices.Contains(m.Checkpoints, total) {
		if total >= m.MaxSampleCap {
			out.Decision = DecisionReject
			out.ReasonCode = "sample_cap_exhausted"
			return out
		}
		out.Decision = DecisionContinue
		out.ReasonCode = "not_a_checkpoint"
		return out
	}

	zCrit := SequentialCriticalZ(m.SequentialMethod, m.Confidence, total, m.MaxSampleCap)
	out.CriticalZ = zCrit
	out.CILow = est - zCrit*se
	out.CIHigh = est + zCrit*se

	if est >= m.MinPracticalEffect && out.CILow > 0 {
		// Enforce post-merge window before promoting to current.
		if limits.PostMergeWindowHours > 0 {
			window := time.Duration(limits.PostMergeWindowHours) * time.Hour
			if latestTaskMergedAt.IsZero() || now.Sub(latestTaskMergedAt) < window {
				out.Decision = DecisionPendingWindow
				out.ReasonCode = "post_merge_window_open"
				return out
			}
		}
		if semanticPending {
			out.Decision = DecisionPendingSemantic
			out.ReasonCode = "independent_judge_unavailable"
			return out
		}
		out.Decision = DecisionPromote
		out.ReasonCode = "canary_evidence_met"
		return out
	}
	if total >= m.MaxSampleCap {
		out.Decision = DecisionReject
		out.ReasonCode = "effect_not_met_at_cap"
		return out
	}
	out.Decision = DecisionContinue
	out.ReasonCode = "continue_to_next_checkpoint"
	return out
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func meanAndSE(xs []float64) (float64, float64) {
	n := len(xs)
	if n == 0 {
		return 0, 0
	}
	m := mean(xs)
	if n == 1 {
		return m, 0
	}
	var ss float64
	for _, x := range xs {
		d := x - m
		ss += d * d
	}
	variance := ss / float64(n-1)
	return m, math.Sqrt(variance / float64(n))
}

func clusterMeansSlice(m map[string][]float64) []float64 {
	out := make([]float64, 0, len(m))
	for _, vals := range m {
		out = append(out, mean(vals))
	}
	return out
}
