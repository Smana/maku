// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// Closed evaluation phases.
const (
	PhaseReplay = "replay"
	PhaseShadow = "shadow"
	PhaseCanary = "canary"
)

// Closed manifest registration errors.
var (
	ErrOfflineEndpointInvalid = errors.New("eval: offline evaluation permits deterministic_proxy endpoint only (A7)")
	ErrUnderpowered           = errors.New("eval: not_evaluable_underpowered (A9)")
	ErrInvalidManifest        = errors.New("eval: invalid_evaluation_manifest")
)

// Manifest is the pre-registered, immutable evaluation contract hashed before any outcome is read.
// Changing any field alters ManifestSHA and starts a new evaluation rather than mutating results.
type Manifest struct {
	EvaluationID         string    `json:"evaluationID"`
	Repository           string    `json:"repository"`
	ScopeKey             string    `json:"scopeKey"`
	Phase                string    `json:"phase"` // replay, shadow, canary
	CandidateType        string    `json:"candidateType"`
	CandidateID          string    `json:"candidateID"`
	CandidateArtifactSHA string    `json:"candidateArtifactSHA"`
	BaselineSHA          string    `json:"baselineSHA"`
	CorpusVersion        string    `json:"corpusVersion"`
	CorpusHash           string    `json:"corpusHash"`
	ExperimentPolicyHash string    `json:"experimentPolicyHash"`
	PrimaryEndpoint      string    `json:"primaryEndpoint"`
	SequentialMethod     string    `json:"sequentialMethod"`
	Checkpoints          []int     `json:"checkpoints"`
	MaxSampleCap         int       `json:"maxSampleCap"`
	Confidence           float64   `json:"confidence"`
	MinPracticalEffect   float64   `json:"minPracticalEffect"`
	ComputedMDE          float64   `json:"computedMDE"`
	RollbackThreshold    float64   `json:"rollbackThreshold"`
	AllocationSalt       string    `json:"allocationSalt"`
	ValidityEpoch        string    `json:"validityEpoch,omitempty"`
	RegisteredAt         time.Time `json:"registeredAt"`
	ManifestSHA          string    `json:"manifestSHA,omitempty"`
}

// BaselineStats supplies observed scope baseline mean and standard deviation for A9 power checks.
type BaselineStats struct {
	Mean   float64
	StdDev float64
}

// RegisterInput supplies everything needed to pre-register an evaluation manifest before any run.
type RegisterInput struct {
	EvaluationID         string
	Repository           string
	ScopeKey             string
	Phase                string
	CandidateType        string
	CandidateID          string
	CandidateArtifactSHA string
	BaselineSHA          string
	CorpusVersion        string
	CorpusHash           string
	Policy               config.ExperimentPolicy
	AllocationSalt       string
	ValidityEpoch        string
	Baseline             BaselineStats
	Now                  time.Time
}

// ComputeMDE computes the one-sided minimum detectable effect at 80% power for confidence level
// alpha = 1 - confidence given baselineStdDev and sampleCap (A9).
// For paired offline replay/shadow, variance per pair is stdDev^2 / n; for two-sample canary,
// 2 * stdDev^2 / (n/2) = 4 * stdDev^2 / n.
func ComputeMDE(phase string, baselineStdDev float64, sampleCap int, confidence float64) float64 {
	if sampleCap <= 1 || baselineStdDev <= 0 {
		return 0
	}
	zAlpha := normalQuantile(confidence)
	zBeta := 0.8416212335729143 // 80% statistical power
	factor := 1.0
	if phase == PhaseCanary {
		factor = 2.0 // sqrt(4) for balanced two-sample arm split
	}
	return (zAlpha + zBeta) * factor * baselineStdDev / math.Sqrt(float64(sampleCap))
}

// Register validates all pre-registration invariants (A7 offline endpoint, A9 power check, closed
// checkpoints, frozen policy hash) and stamps the immutable ManifestSHA before any result is read.
func Register(in RegisterInput) (Manifest, error) {
	if in.EvaluationID == "" || in.Repository == "" || in.ScopeKey == "" || in.CandidateID == "" ||
		in.CandidateArtifactSHA == "" || in.BaselineSHA == "" || in.AllocationSalt == "" {
		return Manifest{}, fmt.Errorf("%w: missing required manifest fields", ErrInvalidManifest)
	}
	if !slices.Contains([]string{PhaseReplay, PhaseShadow, PhaseCanary}, in.Phase) {
		return Manifest{}, fmt.Errorf("%w: unknown phase %q", ErrInvalidManifest, in.Phase)
	}
	if in.Phase == PhaseReplay || in.Phase == PhaseShadow {
		if in.Policy.PrimaryEndpoint != config.EndpointDeterministicProxy {
			return Manifest{}, ErrOfflineEndpointInvalid
		}
		if in.CorpusVersion == "" || in.CorpusHash == "" {
			return Manifest{}, fmt.Errorf("%w: offline phase requires corpusVersion and corpusHash", ErrInvalidManifest)
		}
	}
	sampleCap := in.Policy.OfflineSampleCap
	if in.Phase == PhaseCanary {
		sampleCap = in.Policy.MaxLiveTasks
	}
	if sampleCap <= 0 {
		return Manifest{}, fmt.Errorf("%w: sample cap must be positive", ErrInvalidManifest)
	}
	if len(in.Policy.Checkpoints) == 0 {
		return Manifest{}, fmt.Errorf("%w: checkpoints required", ErrInvalidManifest)
	}
	for i, cp := range in.Policy.Checkpoints {
		if cp <= 0 || cp > sampleCap || (i > 0 && cp <= in.Policy.Checkpoints[i-1]) {
			return Manifest{}, fmt.Errorf("%w: invalid checkpoint sequence %v for cap %d", ErrInvalidManifest, in.Policy.Checkpoints, sampleCap)
		}
	}

	mde := ComputeMDE(in.Phase, in.Baseline.StdDev, sampleCap, in.Policy.Confidence)
	if in.Baseline.StdDev > 0 && in.Policy.MinPracticalEffect > 0 && mde > in.Policy.MinPracticalEffect {
		return Manifest{}, fmt.Errorf("%w: computed MDE %.4f exceeds minPracticalEffect %.4f at n=%d",
			ErrUnderpowered, mde, in.Policy.MinPracticalEffect, sampleCap)
	}

	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	m := Manifest{
		EvaluationID:         in.EvaluationID,
		Repository:           in.Repository,
		ScopeKey:             in.ScopeKey,
		Phase:                in.Phase,
		CandidateType:        in.CandidateType,
		CandidateID:          in.CandidateID,
		CandidateArtifactSHA: in.CandidateArtifactSHA,
		BaselineSHA:          in.BaselineSHA,
		CorpusVersion:        in.CorpusVersion,
		CorpusHash:           in.CorpusHash,
		ExperimentPolicyHash: config.PolicyHash(in.Policy),
		PrimaryEndpoint:      in.Policy.PrimaryEndpoint,
		SequentialMethod:     in.Policy.SequentialMethod,
		Checkpoints:          slices.Clone(in.Policy.Checkpoints),
		MaxSampleCap:         sampleCap,
		Confidence:           in.Policy.Confidence,
		MinPracticalEffect:   in.Policy.MinPracticalEffect,
		ComputedMDE:          math.Round(mde*1e6) / 1e6,
		RollbackThreshold:    in.Policy.RollbackThreshold,
		AllocationSalt:       in.AllocationSalt,
		ValidityEpoch:        in.ValidityEpoch,
		RegisteredAt:         now.UTC(),
	}
	m.ManifestSHA = ManifestDigest(m)
	return m, nil
}

// ManifestDigest returns the canonical SHA-256 hex digest of m (ignoring ManifestSHA itself).
func ManifestDigest(m Manifest) string {
	clone := m
	clone.ManifestSHA = ""
	b, err := json.Marshal(clone)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// normalQuantile approximates Phi^-1(p) for p in (0.5, 0.9999) via Acklam's rational approximation.
func normalQuantile(p float64) float64 {
	if p <= 0.5 {
		return 0
	}
	if p >= 0.9999 {
		return 3.71901648545568
	}
	const (
		a1 = -3.969683028665376e+01
		a2 = 2.209460984245205e+02
		a3 = -2.759285104469687e+02
		a4 = 1.383577518672690e+02
		a5 = -3.066479806614716e+01
		a6 = 2.506628277459239e+00
		b1 = -5.447609879822406e+01
		b2 = 1.615858368580409e+02
		b3 = -1.556989798598866e+02
		b4 = 6.680131188771972e+01
		b5 = -1.328068155288572e+01
		c1 = -7.784894002430293e-03
		c2 = -3.223964580411365e-01
		c3 = -2.400758277161838e+00
		c4 = -2.549732539343734e+00
		c5 = 4.374664141464968e+00
		c6 = 2.938163982698783e+00
		d1 = 7.784695709041462e-03
		d2 = 3.224671290700398e-01
		d3 = 2.445134137142996e+00
		d4 = 3.754408661907416e+00
	)
	const pHigh = 1 - 0.02425
	if p <= pHigh {
		q := p - 0.5
		r := q * q
		return (((((a1*r+a2)*r+a3)*r+a4)*r+a5)*r + a6) * q /
			(((((b1*r+b2)*r+b3)*r+b4)*r+b5)*r + 1)
	}
	q := math.Sqrt(-2 * math.Log(1-p))
	return -(((((c1*q+c2)*q+c3)*q+c4)*q+c5)*q + c6) /
		((((d1*q+d2)*q+d3)*q+d4)*q + 1)
}
