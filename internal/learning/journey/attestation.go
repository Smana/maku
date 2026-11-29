// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/redact"
	"context"
)

// Attestation bounds (Task 2).
const (
	MaxSummaryBytes = 512
	MaxScopedPaths  = 16
)

// Closed correction types carried by minimal sanitized attestations.
const (
	CorrectionChartReview         = "chart_review_correction"
	CorrectionReviewerRejected    = "reviewer_finding_rejected"
	CorrectionMaintainerRevision  = "maintainer_revision"
	CorrectionCheckAndFix         = "failed_check_accepted_fix"
	CorrectionHumanSteering       = "human_steering"
	CorrectionInfraFault          = "infrastructure_failure"
	CorrectionWorkflowFriction    = "workflow_friction"
	CorrectionHandoffGap          = "handoff_gap"
)

// Attestation is the minimal, purpose-limited, redacted fact summary attached to a journey
// episode. Full transcripts, raw diffs, and raw secrets never appear here.
type Attestation struct {
	CorrectionType   string   `json:"correctionType"`
	RemediationType  string   `json:"remediationType,omitempty"`
	ScopedPaths      []string `json:"scopedPaths,omitempty"`
	CheckName        string   `json:"checkName,omitempty"`
	SourcePR         string   `json:"sourcePR,omitempty"`
	SourceCheckID    string   `json:"sourceCheckID,omitempty"`
	ContentHash      string   `json:"contentHash"`
	DataClass        string   `json:"dataClass"`
	ActorStanding    string   `json:"actorStanding"`
	Outcome          string   `json:"outcome"`
	Summary          string   `json:"summary"`
	InfraFault       bool     `json:"infraFault,omitempty"`
	ReviewerRejected bool     `json:"reviewerRejected,omitempty"`
	SourceExpired    bool     `json:"sourceExpired,omitempty"`
}

// AttestationInput supplies source metadata to BuildAttestedEvent.
type AttestationInput struct {
	ID               string
	Repository       string
	DataClass        string
	Stage            string
	EventType        string
	ActorStanding    string
	TaskID           string
	RoomID           string
	RunID            string
	SourceRef        string
	DuplicateCluster string
	FailureKind      string
	IsHoldout        bool
	OccurredAt       time.Time
	Attestation      Attestation
}

// EligibleLessonKind returns the intended lesson kind for an attested episode, or ("", false)
// when the episode is not eligible to produce a repository lesson (e.g. infra failure).
func EligibleLessonKind(eventType string, att Attestation) (string, bool) {
	if att.InfraFault || att.CorrectionType == CorrectionInfraFault {
		return "", false
	}
	if att.ReviewerRejected || att.CorrectionType == CorrectionReviewerRejected {
		return "reviewer_precision", true
	}
	switch att.CorrectionType {
	case CorrectionChartReview, CorrectionMaintainerRevision:
		return "implementer_prevention", true
	case CorrectionCheckAndFix:
		return "verification_gap", true
	case CorrectionHumanSteering:
		return "intake_gap", true
	case CorrectionHandoffGap:
		return "handoff_gap", true
	case CorrectionWorkflowFriction:
		return "workflow_friction", true
	}
	switch eventType {
	case EventCheckFailed, EventCIFix:
		return "verification_gap", true
	case EventScopeBounce, EventIssueRevision:
		return "intake_gap", true
	case EventRoomSteer, EventReviewChanges, EventHumanReview, EventHumanCommit, EventAcceptedRemediation:
		return "implementer_prevention", true
	default:
		return "", false
	}
}

// ValidCorrectionTypes returns the closed correction type vocabulary.
func ValidCorrectionTypes() []string {
	return []string{
		CorrectionChartReview,
		CorrectionReviewerRejected,
		CorrectionMaintainerRevision,
		CorrectionCheckAndFix,
		CorrectionHumanSteering,
		CorrectionInfraFault,
		CorrectionWorkflowFriction,
		CorrectionHandoffGap,
	}
}

// BuildAttestedEvent sanitizes, redacts, hashes, and validates a journey Event carrying a minimal
// Attestation ready for persistence or reflection (A4, A5, Task 2).
func BuildAttestedEvent(ctx context.Context, red *redact.Redactor, in AttestationInput) (Event, error) {
	if !slices.Contains(ValidCorrectionTypes(), in.Attestation.CorrectionType) {
		return Event{}, fmt.Errorf("journey: unknown correction type %q", in.Attestation.CorrectionType)
	}
	att := in.Attestation
	att.DataClass = in.DataClass
	att.ActorStanding = in.ActorStanding
	clean, err := SanitizeAttestation(ctx, red, att)
	if err != nil {
		return Event{}, err
	}
	if clean.ContentHash == "" {
		clean.ContentHash = SourceDigest(in.Repository, in.SourceRef, clean.CorrectionType, clean.Summary)
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return Event{}, errors.New("journey: marshal_attestation_failed")
	}
	if len(raw) > MaxAttestationBytes {
		return Event{}, ErrAttestationTooBig
	}
	ev := Event{
		ID:               in.ID,
		Repository:       in.Repository,
		DataClass:        in.DataClass,
		Stage:            in.Stage,
		EventType:        in.EventType,
		ActorStanding:    in.ActorStanding,
		TaskID:           in.TaskID,
		RoomID:           in.RoomID,
		RunID:            in.RunID,
		SourceRef:        in.SourceRef,
		SourceHash:       SourceDigest(in.Repository, in.EventType, in.SourceRef, clean.ContentHash),
		DuplicateCluster: strings.TrimSpace(in.DuplicateCluster),
		FailureKind:      strings.TrimSpace(in.FailureKind),
		IsHoldout:        in.IsHoldout,
		Attestation:      raw,
		OccurredAt:       in.OccurredAt,
	}
	if err := ev.Validate(); err != nil {
		return Event{}, err
	}
	return ev, nil
}
