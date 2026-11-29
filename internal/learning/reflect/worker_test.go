// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

func TestWorkerSalienceDedupAndQuarantinedWrites(t *testing.T) {
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	clock := func() time.Time { return time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC) }
	claimSvc := claims.NewService(fs.As(store.RoleLearningReflect), store.RoleLearningReflect, clock)

	modelCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelCalls++
		var req ModelRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"modelVersion": "reflect-v1",
			"tokensUsed": 210,
			"summary": "Distilled 1 chart verification lesson; rejected uncited noise.",
			"candidates": [
				{
					"kind": "implementer_prevention",
					"stage": "verify",
					"role": "implementer",
					"paths": ["charts/maku/values.schema.json"],
					"friction": "Schema edit missed embedded install schema copy",
					"lesson": "Run task install:schemas and task chart:check after schema edits.",
					"verification": "task chart:check",
					"citedEpisodeIDs": ["ep_chart_1"]
				},
				{
					"kind": "implementer_prevention",
					"stage": "verify",
					"role": "implementer",
					"friction": "hallucinated",
					"lesson": "Uncited claim",
					"citedEpisodeIDs": ["ep_missing"]
				}
			]
		}`))
	}))
	defer srv.Close()

	mc := &HTTPModelClient{
		PublicRoute: &RouteEndpoint{URL: srv.URL, DataClass: journey.DataClassPublic},
		Client:      srv.Client(),
	}
	w := NewWorker(claimSvc, mc, red, nil, clock)

	// 1. Routine pass and infra fault do NOT call the model and create 0 claims.
	routineEp := store.LearningEpisode{
		ID: "ep_routine", Repository: "Smana/maku", DataClass: journey.DataClassPublic,
		Stage: journey.StageMerge, EventType: journey.EventAcceptedRemediation, ActorStanding: journey.StandingSystem,
		Attestation: mustAttJSON(t, journey.Attestation{CorrectionType: journey.CorrectionCheckAndFix, Outcome: "routine_pass", Summary: "all green"}),
	}
	infraEp := store.LearningEpisode{
		ID: "ep_infra", Repository: "Smana/maku", DataClass: journey.DataClassPublic,
		Stage: journey.StageVerify, EventType: journey.EventCheckFailed, ActorStanding: journey.StandingSystem,
		Attestation: mustAttJSON(t, journey.Attestation{CorrectionType: journey.CorrectionInfraFault, InfraFault: true, Outcome: "evicted", Summary: "node preempted"}),
	}
	rec, err := w.ReflectBatch(t.Context(), BatchRequest{
		Repository: "Smana/maku", Model: "reflect-v1", Episodes: []store.LearningEpisode{routineEp, infraEp},
	})
	if err != nil {
		t.Fatalf("ReflectBatch routine/infra: %v", err)
	}
	if !rec.SkippedModel || modelCalls != 0 || len(rec.CreatedClaims) != 0 {
		t.Fatalf("routine/infra should skip model, got calls=%d rec=%+v", modelCalls, rec)
	}

	// 2. Salient correction creates strictly quarantined claim and rejects uncited candidate.
	chartEp := store.LearningEpisode{
		ID: "ep_chart_1", Repository: "Smana/maku", DataClass: journey.DataClassPublic,
		Stage: journey.StageReview, EventType: journey.EventHumanReview, ActorStanding: journey.StandingMaintainer,
		Attestation: mustAttJSON(t, journey.Attestation{
			CorrectionType: journey.CorrectionChartReview,
			ScopedPaths:    []string{"charts/maku/values.schema.json"},
			Outcome:        "fixed",
			Summary:        "Sync embedded install schema after chart schema edits.",
		}),
	}
	rec2, err := w.ReflectBatch(t.Context(), BatchRequest{
		Repository: "Smana/maku", Model: "reflect-v1", HarnessVersion: "v0.9.0", ValidityEpoch: "ep_2026_11",
		Episodes:       []store.LearningEpisode{chartEp},
		PriorRejection: &RejectionFeedback{CandidateID: "les_old", ReasonCode: "effect_below_threshold"},
	})
	if err != nil {
		t.Fatalf("ReflectBatch salient: %v", err)
	}
	if modelCalls != 1 || len(rec2.CreatedClaims) != 1 || rec2.RejectedCount != 1 {
		t.Fatalf("calls=%d created=%d rejected=%d", modelCalls, len(rec2.CreatedClaims), rec2.RejectedCount)
	}
	if rec2.CreatedClaims[0].Status != claims.StatusQuarantined {
		t.Fatalf("created claim must be quarantined, got %q", rec2.CreatedClaims[0].Status)
	}

	// 3. Retry with identical episode IDs dedupes without calling the model again.
	rec3, err := w.ReflectBatch(t.Context(), BatchRequest{
		Repository: "Smana/maku", Model: "reflect-v1", Episodes: []store.LearningEpisode{chartEp},
	})
	if err != nil {
		t.Fatalf("ReflectBatch retry: %v", err)
	}
	if !rec3.SkippedModel || modelCalls != 1 {
		t.Fatalf("retry should dedupe, got calls=%d rec=%+v", modelCalls, rec3)
	}
}
