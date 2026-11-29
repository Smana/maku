// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"errors"
	"strings"

	"github.com/Smana/maku/internal/learning/journey"
)

// Closed semantic evaluator errors.
var (
	ErrSameModelFamily           = errors.New("eval: semantic judge must belong to an independent model family (Q27)")
	ErrJudgeRouteDataClass       = errors.New("eval: internal artifact cannot be sent to a public semantic judge (A4)")
	ErrIndependentJudgeMissing   = errors.New("eval: independent semantic judge unavailable on data-class route")
	ErrSemanticJudgeUncalibrated = errors.New("eval: semantic judge calibration below minimum agreement")
)

// MinCalibrationAgreement is the minimum human-label agreement required for semantic judgments.
const MinCalibrationAgreement = 0.85

// JudgeOption describes one configured judge model and the data classes its route permits.
type JudgeOption struct {
	ModelAlias  string
	ModelFamily string
	RouteClass  string // "public" or "internal"
}

// SelectIndependentJudge chooses an independent model family (differing from generatorFamily)
// strictly within the evidence's data-class route (Q27, A4). Never downgrades an internal
// artifact to a public judge.
func SelectIndependentJudge(dataClass, generatorFamily string, available []JudgeOption) (JudgeOption, error) {
	gen := strings.ToLower(strings.TrimSpace(generatorFamily))
	var sawSameFamily bool
	var sawRouteBlocked bool
	for _, opt := range available {
		if !journey.RoutePermitsEvidence(opt.RouteClass, dataClass) {
			sawRouteBlocked = true
			continue
		}
		fam := strings.ToLower(strings.TrimSpace(opt.ModelFamily))
		if fam == "" || fam == gen {
			sawSameFamily = true
			continue
		}
		return opt, nil
	}
	if sawRouteBlocked && !sawSameFamily {
		return JudgeOption{}, ErrJudgeRouteDataClass
	}
	if sawSameFamily {
		return JudgeOption{}, ErrSameModelFamily
	}
	return JudgeOption{}, ErrIndependentJudgeMissing
}

// SemanticRequest passes artifact-only untrusted data to an independent semantic judge.
// Candidate rationale and optimizer transcripts are deliberately absent from this schema.
type SemanticRequest struct {
	Repository        string `json:"repository"`
	DataClass         string `json:"dataClass"`
	JudgeModel        string `json:"judgeModel"`
	JudgeFamily       string `json:"judgeFamily"`
	UntrustedArtifact string `json:"untrustedArtifact"`
	Rubric            string `json:"rubric"`
}

// SemanticVerdict is the bounded, structured verdict returned by the independent judge.
type SemanticVerdict struct {
	JudgeFamily string  `json:"judgeFamily"`
	Passed      bool    `json:"passed"`
	Score       float64 `json:"score"`
	ReasonCode  string  `json:"reasonCode"`
}

// SemanticJudge is the consumer-side interface for semantic artifact checks.
type SemanticJudge interface {
	Judge(ctx context.Context, req SemanticRequest) (SemanticVerdict, error)
}

// CalibrationPair records one periodic human-labelled calibration comparison.
type CalibrationPair struct {
	JudgePassed bool
	HumanPassed bool
}

// CheckCalibration verifies periodic human-labelled calibration agreement against MinCalibrationAgreement.
func CheckCalibration(pairs []CalibrationPair) (float64, error) {
	if len(pairs) == 0 {
		return 0, ErrSemanticJudgeUncalibrated
	}
	agree := 0
	for _, p := range pairs {
		if p.JudgePassed == p.HumanPassed {
			agree++
		}
	}
	rate := float64(agree) / float64(len(pairs))
	if rate < MinCalibrationAgreement {
		return rate, ErrSemanticJudgeUncalibrated
	}
	return rate, nil
}
