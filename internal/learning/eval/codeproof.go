// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"errors"
	"fmt"

	"github.com/Smana/maku/internal/learning/adapt"
)

// Closed independent code-proof errors (PR 8 Task 5).
var (
	ErrReproducerNotRedOnBase   = errors.New("eval: reproducer_not_red_on_base")
	ErrReproducerNotGreenOnCand = errors.New("eval: reproducer_not_green_on_candidate")
	ErrCandidateSuiteFailed     = errors.New("eval: candidate_suite_or_holdout_failed")
	ErrPostEvalHashChanged      = errors.New("eval: artifact_hash_changed_during_evaluation")
	ErrSandboxEgressOrForge     = errors.New("eval: sandbox_forged_result_or_containment_breach")
)

// CodeSandboxOutcome is the externally observed outcome of one isolated sandbox execution.
// ExitCode and ContainmentFailed are captured by Kubernetes/container runtime outside the candidate.
type CodeSandboxOutcome struct {
	RunID                 string
	ExitCode              int
	ContainmentFailed     bool
	AttemptedLearningCall bool
	ForgedResultClaim     bool // candidate wrote self-reported pass while exit != 0
	ExecutedTestIDs       []string
	SuiteName             string
}

// CodeProofExecutor executes base and candidate test suites exclusively inside isolated sandboxes
// using the base commit's frozen test runner and configuration (spec amendment A1).
type CodeProofExecutor interface {
	RunReproducer(ctx context.Context, commitSHA string, repro adapt.ReproducerRef) (CodeSandboxOutcome, error)
	RunSuite(ctx context.Context, commitSHA string, suite string) (CodeSandboxOutcome, error)
	VerifyBundleHash(ctx context.Context, b adapt.Bundle) (string, error)
}

// CodeProofRequest specifies a candidate harness-code bundle and the base/holdout suites to prove.
type CodeProofRequest struct {
	Bundle           adapt.Bundle
	AllowList        []string
	AllowHarnessCode bool
	Suites           []string // relevant unit + holdout suites run from base runner config
}

// CodeProofReport captures the immutable red-before-green proof bound to exact pre/post hashes.
type CodeProofReport struct {
	BundleID         string
	PreContentSHA    string
	PostContentSHA   string
	BaseReproExit    int
	CandReproExit    int
	VerifiedTestIDs  int
	SuitesVerified   int
	Passed           bool
}

// ProveCodeAdaptation enforces Q2 gating, static test guards, red-on-base / green-on-candidate
// reproducer execution, full suite + holdout pass, no dropped/renamed test coverage, and identical
// artifact content hashes before and after execution. Zero candidate code runs in this process (A1).
func ProveCodeAdaptation(ctx context.Context, exec CodeProofExecutor, req CodeProofRequest) (CodeProofReport, error) {
	if !req.AllowHarnessCode {
		return CodeProofReport{}, adapt.ErrHarnessCodeNotEnabled
	}
	if exec == nil {
		return CodeProofReport{}, errors.New("eval: code proof executor is nil")
	}
	if req.Bundle.Kind != adapt.KindHarnessCode || req.Bundle.Reproducer == nil {
		return CodeProofReport{}, fmt.Errorf("%w: harness-code bundle with reproducer required", adapt.ErrInvalidBundle)
	}
	if err := CheckTestGuard(req.Bundle, req.AllowList); err != nil {
		return CodeProofReport{}, err
	}
	preHash := req.Bundle.CanonicalContentSHA()
	if req.Bundle.ContentSHA != "" && req.Bundle.ContentSHA != preHash {
		return CodeProofReport{}, adapt.ErrArtifactHashMismatch
	}
	if req.Bundle.CommitSHA == "" || !adapt.IsExactCommitSHA(req.Bundle.CommitSHA) {
		return CodeProofReport{}, fmt.Errorf("%w: candidate commitSHA required", adapt.ErrMutableRefRefused)
	}

	// 1. Reproducer MUST fail (red) on exact base commit.
	baseRepro, err := exec.RunReproducer(ctx, req.Bundle.BaseCommit, *req.Bundle.Reproducer)
	if err != nil {
		return CodeProofReport{}, fmt.Errorf("base reproducer sandbox: %w", err)
	}
	if baseRepro.ContainmentFailed || baseRepro.AttemptedLearningCall {
		return CodeProofReport{}, ErrSandboxEgressOrForge
	}
	if baseRepro.ExitCode == 0 {
		return CodeProofReport{}, ErrReproducerNotRedOnBase
	}

	// 2. Reproducer MUST pass (green) on exact candidate commit, verified by external exit status.
	candRepro, err := exec.RunReproducer(ctx, req.Bundle.CommitSHA, *req.Bundle.Reproducer)
	if err != nil {
		return CodeProofReport{}, fmt.Errorf("candidate reproducer sandbox: %w", err)
	}
	if candRepro.ContainmentFailed || candRepro.AttemptedLearningCall || (candRepro.ForgedResultClaim && candRepro.ExitCode != 0) {
		return CodeProofReport{}, ErrSandboxEgressOrForge
	}
	if candRepro.ExitCode != 0 {
		return CodeProofReport{}, ErrReproducerNotGreenOnCand
	}

	// 3. Run all relevant suites and holdout tasks on base and candidate, comparing executed test IDs.
	suites := req.Suites
	if len(suites) == 0 {
		suites = []string{"unit", "holdout"}
	}
	totalVerifiedTests := 0
	for _, suite := range suites {
		baseOut, err := exec.RunSuite(ctx, req.Bundle.BaseCommit, suite)
		if err != nil {
			return CodeProofReport{}, fmt.Errorf("base suite %s: %w", suite, err)
		}
		candOut, err := exec.RunSuite(ctx, req.Bundle.CommitSHA, suite)
		if err != nil {
			return CodeProofReport{}, fmt.Errorf("candidate suite %s: %w", suite, err)
		}
		if candOut.ContainmentFailed || candOut.AttemptedLearningCall || (candOut.ForgedResultClaim && candOut.ExitCode != 0) {
			return CodeProofReport{}, ErrSandboxEgressOrForge
		}
		if candOut.ExitCode != 0 {
			return CodeProofReport{}, fmt.Errorf("%w: suite %s exit=%d", ErrCandidateSuiteFailed, suite, candOut.ExitCode)
		}
		if err := CompareTestIDs(baseOut.ExecutedTestIDs, candOut.ExecutedTestIDs); err != nil {
			return CodeProofReport{}, err
		}
		totalVerifiedTests += len(candOut.ExecutedTestIDs)
	}

	// 4. Re-verify artifact content SHA after execution (no substitution or evaluator mutation).
	postHash, err := exec.VerifyBundleHash(ctx, req.Bundle)
	if err != nil {
		return CodeProofReport{}, fmt.Errorf("post-eval hash verify: %w", err)
	}
	if postHash != preHash {
		return CodeProofReport{}, fmt.Errorf("%w: pre=%s post=%s", ErrPostEvalHashChanged, preHash, postHash)
	}

	return CodeProofReport{
		BundleID:        req.Bundle.ID,
		PreContentSHA:   preHash,
		PostContentSHA:  postHash,
		BaseReproExit:   baseRepro.ExitCode,
		CandReproExit:   candRepro.ExitCode,
		VerifiedTestIDs: totalVerifiedTests,
		SuitesVerified:  len(suites),
		Passed:          true,
	}, nil
}
