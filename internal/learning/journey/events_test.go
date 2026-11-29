// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEventValidationAndStanding(t *testing.T) {
	valid := Event{
		ID:            "ev_1",
		Repository:    "acme/app",
		DataClass:     DataClassPublic,
		Stage:         StageVerify,
		EventType:     EventCheckFailed,
		ActorStanding: StandingMaintainer,
		SourceRef:     "pr:12/check:render",
		SourceHash:    SourceDigest("pr:12", "render"),
		Attestation:   json.RawMessage(`{"check":"render","paths":["charts/**"]}`),
		OccurredAt:    time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
	}

	cases := []struct {
		name    string
		mutate  func(*Event)
		wantErr string
	}{
		{name: "valid event", mutate: func(*Event) {}},
		{name: "unknown event type", mutate: func(e *Event) { e.EventType = "freeform" }, wantErr: "unknown eventType"},
		{name: "unknown stage", mutate: func(e *Event) { e.Stage = "deploy" }, wantErr: "unknown stage"},
		{name: "raw principal standing refused", mutate: func(e *Event) { e.ActorStanding = "github:alice" }, wantErr: "unknown actorStanding"},
		{name: "bad data class refused", mutate: func(e *Event) { e.DataClass = "secret" }, wantErr: "must be public or internal"},
		{name: "raw transcript in attestation refused", mutate: func(e *Event) { e.Attestation = json.RawMessage(`{"transcript":"full log"}`) }, wantErr: "forbids raw payload key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := valid
			tc.mutate(&ev)
			err := ev.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	t.Run("corrective evidence requires write access or deterministic outcome (A5)", func(t *testing.T) {
		outsideComment := valid
		outsideComment.EventType = EventHumanReview
		outsideComment.ActorStanding = StandingOther
		if CorrectiveEvidenceEligible(outsideComment) {
			t.Fatal("non-writer review must not be eligible as corrective evidence")
		}
		writerReview := outsideComment
		writerReview.ActorStanding = StandingWriter
		if !CorrectiveEvidenceEligible(writerReview) {
			t.Fatal("writer review should be eligible")
		}
		sysCheck := valid
		sysCheck.ActorStanding = StandingSystem
		sysCheck.EventType = EventCheckFailed
		if !CorrectiveEvidenceEligible(sysCheck) {
			t.Fatal("deterministic system check_failed should be eligible")
		}
	})
}
