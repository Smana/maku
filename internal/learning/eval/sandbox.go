// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/minter"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/runwatch"
)

// MaxSandboxResultBytes caps the untrusted structured summary a sandbox run emits back to eval.
const MaxSandboxResultBytes = 16 << 10 // 16 KiB

// Closed sandbox evaluation errors.
var (
	ErrSandboxIsolationViolation = errors.New("eval: sandbox_isolation_violation")
	ErrSandboxResultInvalid      = errors.New("eval: sandbox_result_invalid")
	ErrSandboxRuntimeUnsupported = errors.New("eval: not_evaluable_runtime_unsupported")
)

// SandboxRunSpec defines a credential-less replay or shadow run requested from the factory as
// system:learning (spec amendments A1, A15).
type SandboxRunSpec struct {
	RunID         string
	Repository    string
	BaseCommit    string
	DataClass     string
	Model         string
	VariantSHA    string
	ManifestSHA   string
	Arm           string // "candidate" or "control"
	MaxMicroUSD   int64
	MaxMinutes    int64
	Checks        []string
	RoomRef       string   // MUST be empty: no developer-visible room
	SafeOutputs   []string // MUST be empty: no forge writes
	ForgeWrite    bool     // MUST be false
	LearningToken bool     // MUST be false
	HoldoutGrant  bool     // MUST be false
}

// Validate enforces all A1/A15 credential-less sandbox invariants before submitting the run.
func (s SandboxRunSpec) Validate() error {
	if s.RunID == "" || s.Repository == "" || s.BaseCommit == "" || s.VariantSHA == "" {
		return fmt.Errorf("%w: missing required fields", ErrSandboxIsolationViolation)
	}
	if s.DataClass != "public" && s.DataClass != "internal" {
		return fmt.Errorf("%w: invalid dataClass %q", ErrSandboxIsolationViolation, s.DataClass)
	}
	if s.RoomRef != "" || len(s.SafeOutputs) > 0 || s.ForgeWrite || s.LearningToken || s.HoldoutGrant {
		return fmt.Errorf("%w: learning sandbox must have no room, safe outputs, forge write, learning token, or holdout grant", ErrSandboxIsolationViolation)
	}
	if s.Arm != "candidate" && s.Arm != "control" {
		return fmt.Errorf("%w: arm must be candidate or control, got %q", ErrSandboxIsolationViolation, s.Arm)
	}
	return nil
}

// ToRunSpec projects s onto a factory runs.Spec with Principal=system:learning, Role=learning
// (read-only minter row), zero SafeOutputs, and empty RoomRef.
func (s SandboxRunSpec) ToRunSpec() (runs.Spec, error) {
	if err := s.Validate(); err != nil {
		return runs.Spec{}, err
	}
	maxMinutes := s.MaxMinutes
	if maxMinutes <= 0 {
		maxMinutes = 15
	}
	return runs.Spec{
		RunID:               s.RunID,
		Role:                minter.Learning,
		Repository:          s.Repository,
		BaseRef:             s.BaseCommit,
		Principal:           config.PrincipalLearning,
		DataClass:           s.DataClass,
		Model:               s.Model,
		MaxMicroUSD:         s.MaxMicroUSD,
		MaxMinutes:          maxMinutes,
		LearningManifestSHA: s.ManifestSHA,
		LearningVariantSHA:  s.VariantSHA,
		LearningArm:         s.Arm,
	}, nil
}

// LedgerReservation builds the two-key factory ledger reservation for this sandbox run:
// Principal=system:learning, empty Person, outside the fleet's task cap (Task 6 step 3).
func (s SandboxRunSpec) LedgerReservation() ledger.Reservation {
	return ledger.Reservation{
		Principal:   config.PrincipalLearning,
		Person:      "",
		Room:        "",
		MaxMicroUSD: s.MaxMicroUSD,
		Repository:  s.Repository,
		Role:        minter.Learning,
	}
}

// CheckRuntimeSupport verifies that the cluster uses maku.ogenki.io runs (A15).
// Clusters using cloud-native-ref's composition report not_evaluable until supported.
func CheckRuntimeSupport(kind runwatch.Kind) error {
	if kind.Group != v1alpha1.GroupVersion.Group {
		return fmt.Errorf("%w: group %q does not support learning sandbox runs", ErrSandboxRuntimeUnsupported, kind.Group)
	}
	return nil
}

// SandboxResult is the bounded, untrusted structured telemetry emitted by a sandbox run, combined
// with the externally observed container exit status (A1).
type SandboxResult struct {
	RunID             string  `json:"runID"`
	ExitCode          int     `json:"-"` // ALWAYS populated outside the candidate container
	Passed            bool    `json:"-"` // strictly ExitCode == 0 && !ContainmentFailed
	ContainmentFailed bool    `json:"containmentFailed,omitempty"`
	AvoidedFailure    bool    `json:"avoidedFailure"`
	QualityScore      float64 `json:"qualityScore"`
	CostMicroUSD      int64   `json:"costMicroUSD"`
	DurationSeconds   float64 `json:"durationSeconds"`
	CheckSummary      string  `json:"checkSummary,omitempty"`
}

// ParseSandboxResult strictly decodes the untrusted sandbox summary JSON and binds Passed to the
// externally observed container exit code (A1). Any self-reported pass field is rejected/ignored.
func ParseSandboxResult(raw []byte, observedExitCode int) (SandboxResult, error) {
	if len(raw) == 0 || len(raw) > MaxSandboxResultBytes {
		return SandboxResult{}, ErrSandboxResultInvalid
	}
	var wire struct {
		RunID             string  `json:"runID"`
		ContainmentFailed bool    `json:"containmentFailed,omitempty"`
		AvoidedFailure    bool    `json:"avoidedFailure"`
		QualityScore      float64 `json:"qualityScore"`
		CostMicroUSD      int64   `json:"costMicroUSD"`
		DurationSeconds   float64 `json:"durationSeconds"`
		CheckSummary      string  `json:"checkSummary,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&wire); err != nil {
		return SandboxResult{}, ErrSandboxResultInvalid
	}
	if wire.RunID == "" || wire.CostMicroUSD < 0 || wire.DurationSeconds < 0 {
		return SandboxResult{}, ErrSandboxResultInvalid
	}
	return SandboxResult{
		RunID:             wire.RunID,
		ExitCode:          observedExitCode,
		Passed:            observedExitCode == 0 && !wire.ContainmentFailed,
		ContainmentFailed: wire.ContainmentFailed,
		AvoidedFailure:    observedExitCode == 0 && wire.AvoidedFailure,
		QualityScore:      wire.QualityScore,
		CostMicroUSD:      wire.CostMicroUSD,
		DurationSeconds:   wire.DurationSeconds,
		CheckSummary:      wire.CheckSummary,
	}, nil
}

// SandboxRunner is the consumer-side interface that executes one isolated sandbox run and returns
// its externally observed exit code plus bounded raw summary bytes.
type SandboxRunner interface {
	RunSandbox(ctx context.Context, spec SandboxRunSpec) (rawSummary []byte, exitCode int, err error)
}
