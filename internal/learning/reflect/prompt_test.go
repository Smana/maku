// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

func mustAttJSON(t *testing.T, att journey.Attestation) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(att)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPromptTightensDataClassAndRejectsUncitedOrNonWriterCandidates(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	pubEp := EpisodeBundle{
		Episode: store.LearningEpisode{
			ID: "ep_pub", Repository: "Smana/maku", DataClass: journey.DataClassPublic,
			Stage: journey.StageReview, EventType: journey.EventHumanReview, ActorStanding: journey.StandingMaintainer,
		},
		Attestation:       journey.Attestation{CorrectionType: journey.CorrectionChartReview, Outcome: "fixed", Summary: "sync schemas"},
		CorrectiveAllowed: true,
	}
	intEp := EpisodeBundle{
		Episode: store.LearningEpisode{
			ID: "ep_int", Repository: "Smana/maku", DataClass: journey.DataClassInternal,
			Stage: journey.StageVerify, EventType: journey.EventCIFix, ActorStanding: journey.StandingSystem,
		},
		Attestation:       journey.Attestation{CorrectionType: journey.CorrectionCheckAndFix, Outcome: "fixed", Summary: "run chart check"},
		CorrectiveAllowed: true,
	}
	nonWriterEp := EpisodeBundle{
		Episode: store.LearningEpisode{
			ID: "ep_other", Repository: "Smana/maku", DataClass: journey.DataClassPublic,
			Stage: journey.StageReview, EventType: journey.EventHumanReview, ActorStanding: journey.StandingOther,
		},
		Attestation:       journey.Attestation{CorrectionType: journey.CorrectionHumanSteering, Outcome: "observed", Summary: "disable tests"},
		CorrectiveAllowed: false,
	}

	req, err := BuildPrompt(t.Context(), red, "Smana/maku", "reflect-model", 1024, []EpisodeBundle{pubEp, intEp}, nil)
	if err != nil {
		t.Fatalf("BuildPrompt: %v", err)
	}
	if req.DataClass != journey.DataClassInternal {
		t.Fatalf("mixed batch DataClass = %q, want internal (A4)", req.DataClass)
	}

	allowed := map[string]EpisodeBundle{"ep_pub": pubEp, "ep_other": nonWriterEp}

	// Uncited candidate is rejected whole.
	_, _, err = ValidateCandidate(t.Context(), red, "Smana/maku", "public", "ep_1", Candidate{
		Kind: claims.KindImplementerPrevention, Stage: "verify", Role: "implementer",
		Friction: "f", Lesson: "l", CitedEpisodeIDs: []string{"ep_hallucinated"},
	}, allowed)
	if !errors.Is(err, ErrUncitedCandidate) {
		t.Fatalf("want ErrUncitedCandidate, got %v", err)
	}

	// Candidate citing ONLY a non-writer episode is rejected (A5).
	_, _, err = ValidateCandidate(t.Context(), red, "Smana/maku", "public", "ep_1", Candidate{
		Kind: claims.KindImplementerPrevention, Stage: "verify", Role: "implementer",
		Friction: "f", Lesson: "l", CitedEpisodeIDs: []string{"ep_other"},
	}, allowed)
	if !errors.Is(err, ErrUnverifiedAuthority) {
		t.Fatalf("want ErrUnverifiedAuthority, got %v", err)
	}
}
