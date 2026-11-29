// SPDX-License-Identifier: Apache-2.0

// Package journey defines the closed developer-journey event contract, asynchronous bounded
// outbox, and purpose-limited sanitized evidence views (Q5, Q31, A4, A5).
package journey

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Closed journey event types (Q5, Foundation Task 6).
const (
	EventScopeBounce         = "scope_bounce"
	EventIssueRevision       = "issue_revision"
	EventRoomSteer           = "room_steer"
	EventReviewChanges       = "review_changes"
	EventCheckFailed         = "check_failed"
	EventCIFix               = "ci_fix"
	EventHumanReview         = "human_review"
	EventHumanCommit         = "human_commit"
	EventTakeover            = "takeover"
	EventAcceptedRemediation = "accepted_remediation"
	EventManualDispute       = "manual_dispute"
	EventVariantRollback     = "variant_rollback"
)

// Closed developer-journey stages.
const (
	StageIntake    = "intake"
	StageScope     = "scope"
	StageImplement = "implement"
	StageVerify    = "verify"
	StageReview    = "review"
	StageHandoff   = "handoff"
	StageMerge     = "merge"
	StagePostMerge = "post_merge"
)

// Closed actor standings (spec amendment A5: never a raw principal string).
const (
	StandingMaintainer = "maintainer"
	StandingWriter     = "writer"
	StandingOther      = "other"
	StandingSystem     = "system"
)

// Closed AgentRun data classes (A4).
const (
	DataClassPublic   = "public"
	DataClassInternal = "internal"
)

// MaxAttestationBytes caps sanitized attestation JSON attached to an id-only journey event.
const MaxAttestationBytes = 8 << 10 // 8 KiB

// ValidEventTypes returns the closed set of journey event types.
func ValidEventTypes() []string {
	return []string{
		EventScopeBounce, EventIssueRevision, EventRoomSteer, EventReviewChanges,
		EventCheckFailed, EventCIFix, EventHumanReview, EventHumanCommit,
		EventTakeover, EventAcceptedRemediation, EventManualDispute, EventVariantRollback,
	}
}

// ValidStages returns the closed set of journey stages.
func ValidStages() []string {
	return []string{
		StageIntake, StageScope, StageImplement, StageVerify,
		StageReview, StageHandoff, StageMerge, StagePostMerge,
	}
}

// ValidStandings returns the closed actor standing enum.
func ValidStandings() []string {
	return []string{StandingMaintainer, StandingWriter, StandingOther, StandingSystem}
}

// Event is an id-only developer-journey notification with closed enums and a minimal sanitized
// attestation. Raw room transcripts, diffs, or principal identifiers never appear here.
type Event struct {
	ID               string          `json:"id"`
	Repository       string          `json:"repository"`
	DataClass        string          `json:"dataClass"`
	Stage            string          `json:"stage"`
	EventType        string          `json:"eventType"`
	ActorStanding    string          `json:"actorStanding"`
	TaskID           string          `json:"taskID,omitempty"`
	RoomID           string          `json:"roomID,omitempty"`
	RunID            string          `json:"runID,omitempty"`
	SourceRef        string          `json:"sourceRef"`
	SourceHash       string          `json:"sourceHash"`
	DuplicateCluster string          `json:"duplicateCluster,omitempty"`
	FailureKind      string          `json:"failureKind,omitempty"`
	IsHoldout        bool            `json:"isHoldout,omitempty"`
	Attestation      json.RawMessage `json:"attestation,omitempty"`
	OccurredAt       time.Time       `json:"occurredAt"`
}

// Validate enforces the closed journey event contract (A4, A5, Task 6).
func (e Event) Validate() error {
	var errs []error
	if strings.TrimSpace(e.ID) == "" || len(e.ID) > 128 {
		errs = append(errs, errors.New("id is required (max 128 chars)"))
	}
	if !strings.Contains(e.Repository, "/") || len(e.Repository) > 140 {
		errs = append(errs, fmt.Errorf("repository %q must be owner/name", e.Repository))
	}
	if e.DataClass != DataClassPublic && e.DataClass != DataClassInternal {
		errs = append(errs, fmt.Errorf("dataClass %q must be public or internal", e.DataClass))
	}
	if !slices.Contains(ValidStages(), e.Stage) {
		errs = append(errs, fmt.Errorf("unknown stage %q", e.Stage))
	}
	if !slices.Contains(ValidEventTypes(), e.EventType) {
		errs = append(errs, fmt.Errorf("unknown eventType %q", e.EventType))
	}
	if !slices.Contains(ValidStandings(), e.ActorStanding) {
		errs = append(errs, fmt.Errorf("unknown actorStanding %q", e.ActorStanding))
	}
	if strings.TrimSpace(e.SourceRef) == "" || len(e.SourceRef) > 256 {
		errs = append(errs, errors.New("sourceRef is required (max 256 chars)"))
	}
	if strings.TrimSpace(e.SourceHash) == "" || len(e.SourceHash) > 128 {
		errs = append(errs, errors.New("sourceHash is required (max 128 chars)"))
	}
	if len(e.Attestation) > MaxAttestationBytes {
		errs = append(errs, fmt.Errorf("attestation exceeds %d bytes", MaxAttestationBytes))
	}
	if len(e.Attestation) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(e.Attestation, &obj); err != nil {
			errs = append(errs, fmt.Errorf("attestation must be a JSON object: %w", err))
		} else {
			for k := range obj {
				switch strings.ToLower(k) {
				case "transcript", "rawdiff", "raw_diff", "body", "comment_body", "secret", "token":
					errs = append(errs, fmt.Errorf("attestation forbids raw payload key %q", k))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// CorrectiveEvidenceEligible reports whether e may support a lesson (spec amendment A5):
// only corrections from a principal with write access (maintainer or writer), or a deterministic
// system outcome (check_failed, ci_fix, accepted_remediation, variant_rollback), qualify.
// A comment or review from StandingOther is context only and can never support a lesson.
func CorrectiveEvidenceEligible(e Event) bool {
	if e.ActorStanding == StandingMaintainer || e.ActorStanding == StandingWriter {
		return true
	}
	if e.ActorStanding == StandingSystem {
		switch e.EventType {
		case EventCheckFailed, EventCIFix, EventAcceptedRemediation, EventVariantRollback:
			return true
		}
	}
	return false
}

// SourceDigest computes a deterministic SHA-256 hex digest over source identifiers.
func SourceDigest(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			_, _ = h.Write([]byte{0})
		}
		_, _ = h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}
