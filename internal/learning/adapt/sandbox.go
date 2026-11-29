// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/minter"
	"github.com/Smana/maku/internal/factory/runs"
)

// Sandbox bounds enforced on every write-capable adaptation generation run (PR 7 Task 2).
const (
	MaxSandboxDiffBytes = MaxBundleBytes
	MaxSandboxMinutes   = 30
	MaxSandboxMicroUSD  = 2_000_000 // $2.00 default ceiling per isolated adaptation job
)

// Closed sandbox confinement errors.
var (
	ErrSandboxConfinementViolation = errors.New("adapt: sandbox confinement violation")
	ErrForbiddenCapability         = errors.New("adapt: sandbox cannot hold holdout, learning-state, promote, or production privileges")
)

// AdaptationSandboxSpec defines a write-capable isolated adaptation sandbox confined strictly to
// learning/candidates/<jobID>, with no production token, no room-human steering credential, no
// holdout read, no learning DB write, and bounded egress that closes after install (PR 7 Task 2).
type AdaptationSandboxSpec struct {
	JobID             string
	Repository        string
	BaseCommit        string
	DataClass         string
	Model             string
	CandidateBranch   string
	AllowedPaths      []string
	AllowedEgress     []string
	MaxDiffBytes      int
	MaxMinutes        int64
	MaxMicroUSD       int64
	ExperimentPolicy  string
	VariantSHA        string
	TaskPrompt        string
	RequestedRoles    []string // any prod/holdout/promote/factory role is rejected
	RoomRef           string   // must remain empty (no room-human steering credential)
	AllowHoldoutRead  bool     // must remain false
	AllowLearningDB   bool     // must remain false
	AllowPromote      bool     // must remain false
	AllowProdBranch   bool     // must remain false
	AllowClusterWrite bool     // must remain false
}

// Validate enforces strict sandbox confinement before building a Kubernetes AgentRun claim.
func (s AdaptationSandboxSpec) Validate() error {
	if !candidateIDRE.MatchString(s.JobID) {
		return fmt.Errorf("%w: invalid jobID %q", ErrSandboxConfinementViolation, s.JobID)
	}
	if !repoNameRE.MatchString(s.Repository) {
		return fmt.Errorf("%w: invalid repository %q", ErrSandboxConfinementViolation, s.Repository)
	}
	if !IsExactCommitSHA(s.BaseCommit) {
		return fmt.Errorf("%w: baseCommit %q must be an exact SHA", ErrMutableRefRefused, s.BaseCommit)
	}
	if !slices.Contains(validDataClass, s.DataClass) {
		return fmt.Errorf("%w: unsupported dataClass %q", ErrSandboxConfinementViolation, s.DataClass)
	}
	wantBranch := CandidateRefPrefix + s.JobID
	if s.CandidateBranch != wantBranch {
		return fmt.Errorf("%w: candidateBranch %q must equal %q (no cross-task or production branch)", ErrSandboxConfinementViolation, s.CandidateBranch, wantBranch)
	}
	if s.RoomRef != "" {
		return fmt.Errorf("%w: adaptation sandbox must not bind a roomRef or human steering credential", ErrForbiddenCapability)
	}
	if s.AllowHoldoutRead || s.AllowLearningDB || s.AllowPromote || s.AllowProdBranch || s.AllowClusterWrite {
		return ErrForbiddenCapability
	}
	for _, r := range s.RequestedRoles {
		if r != minter.Learning {
			return fmt.Errorf("%w: role %q is forbidden in adaptation sandboxes", ErrForbiddenCapability, r)
		}
	}
	if len(s.AllowedPaths) == 0 {
		return fmt.Errorf("%w: allowedPaths must be non-empty", ErrPathOutsideAllowList)
	}
	for _, p := range s.AllowedPaths {
		if rule, bad := config.LearningPathForbidden(p); bad {
			return fmt.Errorf("%w: allowedPath %q forbidden (%s)", ErrFrozenPathRefused, p, rule)
		}
	}
	if s.DataClass == "internal" && len(s.AllowedEgress) > 0 {
		return fmt.Errorf("%w: internal adaptation sandbox takes no external egress profiles", ErrSandboxConfinementViolation)
	}
	if s.MaxDiffBytes <= 0 || s.MaxDiffBytes > MaxSandboxDiffBytes {
		return fmt.Errorf("%w: maxDiffBytes %d out of [1,%d]", ErrSandboxConfinementViolation, s.MaxDiffBytes, MaxSandboxDiffBytes)
	}
	if s.MaxMinutes <= 0 || s.MaxMinutes > MaxSandboxMinutes {
		return fmt.Errorf("%w: maxMinutes %d out of [1,%d]", ErrSandboxConfinementViolation, s.MaxMinutes, MaxSandboxMinutes)
	}
	if s.MaxMicroUSD <= 0 || s.MaxMicroUSD > MaxSandboxMicroUSD {
		return fmt.Errorf("%w: maxMicroUSD %d out of [1,%d]", ErrSandboxConfinementViolation, s.MaxMicroUSD, MaxSandboxMicroUSD)
	}
	if strings.TrimSpace(s.TaskPrompt) == "" {
		return fmt.Errorf("%w: taskPrompt is required", ErrSandboxConfinementViolation)
	}
	return nil
}

// BuildRunSpec constructs the CREATE-only AgentRun claim spec for an isolated adaptation job.
// The run uses PrincipalLearning, has no RoomRef, pins exact BaseCommit and CandidateBranch, and
// sets ArtifactOutputOnly so results return solely via the evaluator-controlled output path.
func (s AdaptationSandboxSpec) BuildRunSpec() (runs.Spec, error) {
	if err := s.Validate(); err != nil {
		return runs.Spec{}, err
	}
	model := s.Model
	if model == "" {
		model = "tier-standard"
	}
	return runs.Spec{
		Role:                    "implementer",
		Repository:              s.Repository,
		BaseRef:                 s.BaseCommit,
		Principal:               config.PrincipalLearning,
		DataClass:               s.DataClass,
		Model:                   model,
		TaskText:                s.TaskPrompt,
		EgressProfiles:          slices.Clone(s.AllowedEgress),
		MaxMinutes:              s.MaxMinutes,
		MaxMicroUSD:             s.MaxMicroUSD,
		Checks:                  s.DataClass == "public", // closes install egress before candidate work
		LearningJobID:           s.JobID,
		LearningVariantSHA:      s.VariantSHA,
		LearningCandidateBranch: s.CandidateBranch,
		LearningArtifactOnly:    true,
	}, nil
}

// LedgerReservation charges this adaptation sandbox against the learning principal (no person key).
func (s AdaptationSandboxSpec) LedgerReservation() ledger.Reservation {
	return ledger.Reservation{
		Principal:   config.PrincipalLearning,
		Person:      "",
		Room:        "",
		MaxMicroUSD: s.MaxMicroUSD,
		Repository:  s.Repository,
		Role:        minter.Learning,
	}
}
