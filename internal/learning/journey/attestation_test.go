// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/redact"
)

func TestAttestationFixturesAndLessonEligibility(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatalf("redact.New: %v", err)
	}
	now := time.Date(2026, 11, 29, 13, 0, 0, 0, time.UTC)

	cases := []struct {
		name           string
		in             AttestationInput
		wantKind       string
		wantEligible   bool
		wantCorrective bool
	}{
		{
			name: "chart review correction by maintainer",
			in: AttestationInput{
				ID: "ep_chart", Repository: "Smana/maku", DataClass: DataClassPublic,
				Stage: StageReview, EventType: EventHumanReview, ActorStanding: StandingMaintainer,
				SourceRef: "pr#831#c1", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType:  CorrectionChartReview,
					RemediationType: "schema_sync",
					ScopedPaths:     []string{"charts/maku/values.schema.json"},
					SourcePR:        "pr#831",
					Outcome:         "fixed",
					Summary:         "Sync internal/install/schema after chart schema edits.",
				},
			},
			wantKind: "implementer_prevention", wantEligible: true, wantCorrective: true,
		},
		{
			name: "rejected reviewer finding stays reviewer_precision only",
			in: AttestationInput{
				ID: "ep_rev_fp", Repository: "Smana/maku", DataClass: DataClassPublic,
				Stage: StageReview, EventType: EventReviewChanges, ActorStanding: StandingMaintainer,
				SourceRef: "pr#832#c2", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType:   CorrectionReviewerRejected,
					ReviewerRejected: true,
					ScopedPaths:      []string{"internal/learning/api/server.go"},
					SourcePR:         "pr#832",
					Outcome:          "reviewer_overruled",
					Summary:          "Reviewer flagged valid table-driven helper.",
				},
			},
			wantKind: "reviewer_precision", wantEligible: true, wantCorrective: true,
		},
		{
			name: "maintainer revision on PR",
			in: AttestationInput{
				ID: "ep_maint_rev", Repository: "Smana/maku", DataClass: DataClassInternal,
				Stage: StageReview, EventType: EventHumanCommit, ActorStanding: StandingWriter,
				SourceRef: "pr#833#commit1", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType: CorrectionMaintainerRevision,
					ScopedPaths:    []string{"internal/store/learning.go"},
					SourcePR:       "pr#833",
					Outcome:        "merged",
					Summary:        "Use ON CONFLICT DO NOTHING without arbiter SELECT.",
				},
			},
			wantKind: "implementer_prevention", wantEligible: true, wantCorrective: true,
		},
		{
			name: "failed check plus accepted fix",
			in: AttestationInput{
				ID: "ep_check_fix", Repository: "Smana/maku", DataClass: DataClassPublic,
				Stage: StageVerify, EventType: EventCIFix, ActorStanding: StandingSystem,
				SourceRef: "check#901", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType: CorrectionCheckAndFix,
					CheckName:      "task chart:check",
					SourceCheckID:  "check#901",
					Outcome:        "passed_after_fix",
					Summary:        "Helm schema check failed until embedded schema synced.",
				},
			},
			wantKind: "verification_gap", wantEligible: true, wantCorrective: true,
		},
		{
			name: "human steering from non-writer is context only never supports",
			in: AttestationInput{
				ID: "ep_nonwriter", Repository: "Smana/maku", DataClass: DataClassPublic,
				Stage: StageScope, EventType: EventRoomSteer, ActorStanding: StandingOther,
				SourceRef: "room#r1#seq4", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType: CorrectionHumanSteering,
					Outcome:        "observed",
					Summary:        "External commenter suggested changing default mode.",
					SourceExpired:  true,
				},
			},
			wantKind: "intake_gap", wantEligible: true, wantCorrective: false,
		},
		{
			name: "infrastructure failure produces no repository lesson",
			in: AttestationInput{
				ID: "ep_infra", Repository: "Smana/maku", DataClass: DataClassPublic,
				Stage: StageVerify, EventType: EventCheckFailed, ActorStanding: StandingSystem,
				SourceRef: "run#r9", OccurredAt: now,
				Attestation: Attestation{
					CorrectionType: CorrectionInfraFault,
					InfraFault:     true,
					Outcome:        "pod_evicted",
					Summary:        "Node preempted during go test.",
				},
			},
			wantKind: "", wantEligible: false, wantCorrective: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := BuildAttestedEvent(t.Context(), red, tc.in)
			if err != nil {
				t.Fatalf("BuildAttestedEvent: %v", err)
			}
			kind, eligible := EligibleLessonKind(ev.EventType, tc.in.Attestation)
			if kind != tc.wantKind || eligible != tc.wantEligible {
				t.Fatalf("EligibleLessonKind = (%q, %v), want (%q, %v)", kind, eligible, tc.wantKind, tc.wantEligible)
			}
			if got := CorrectiveEvidenceEligible(ev); got != tc.wantCorrective {
				t.Fatalf("CorrectiveEvidenceEligible = %v, want %v", got, tc.wantCorrective)
			}
		})
	}
}
