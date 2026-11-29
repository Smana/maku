// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestServiceLifecycleAndEvidenceLinks(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	clock := func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }

	reflectSvc := NewService(fs.As(store.RoleLearningReflect), store.RoleLearningReflect, clock)
	promoteSvc := NewService(fs.As(store.RoleLearningPromote), store.RoleLearningPromote, clock)

	// 1. Create quarantined claim with one writer episode and one non-writer context episode (A5).
	created, err := reflectSvc.CreateQuarantined(t.Context(), baseDraft(), []EvidenceLink{
		{EpisodeID: "ep_writer_1", CorrectiveAllowed: true},
		{EpisodeID: "ep_nonwriter_2", CorrectiveAllowed: false},
	}, "distilled_from_review")
	if err != nil {
		t.Fatalf("CreateQuarantined: %v", err)
	}
	if created.Status != StatusQuarantined || created.Version != 1 {
		t.Fatalf("created = %+v", created)
	}

	// Verify edges: non-writer episode gets derived_from only, NEVER supports.
	edges, err := fs.As(store.RoleLearningReflect).ListEdges(t.Context(), created.Repository, created.ID)
	if err != nil {
		t.Fatalf("ListEdges: %v", err)
	}
	var supportsWriter, supportsNonWriter bool
	for _, e := range edges {
		if e.Relation == EdgeSupports && e.FromID == "ep_writer_1" {
			supportsWriter = true
		}
		if e.Relation == EdgeSupports && e.FromID == "ep_nonwriter_2" {
			supportsNonWriter = true
		}
	}
	if !supportsWriter || supportsNonWriter {
		t.Fatalf("supportsWriter=%v supportsNonWriter=%v edges=%+v", supportsWriter, supportsNonWriter, edges)
	}

	// Direct LinkEvidence with supports for a non-writer episode is refused.
	err = reflectSvc.LinkEvidence(t.Context(), created.Repository, store.LearningEdge{
		ID: "edg_bad_sup", Repository: created.Repository,
		FromType: "episode", FromID: "ep_nonwriter_2",
		ToType: "claim", ToID: created.ID, Relation: EdgeSupports,
	}, false)
	if !errors.Is(err, ErrNonWriterSupportEdge) {
		t.Fatalf("want ErrNonWriterSupportEdge, got %v", err)
	}

	// 2. Reflection cannot jump straight to active.
	if _, err := reflectSvc.Transition(t.Context(), created.Repository, created.ID, 1, StatusActive, "eval_1", "bypass"); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("direct activation must fail, got %v", err)
	}

	// 3. quarantined -> evaluating -> active (with evaluation id) -> codified.
	evaluating, err := reflectSvc.Transition(t.Context(), created.Repository, created.ID, 1, StatusEvaluating, "", "scheduled_eval")
	if err != nil {
		t.Fatalf("to evaluating: %v", err)
	}
	// Stale version fails with ErrVersionConflict.
	if _, err := promoteSvc.Transition(t.Context(), created.Repository, created.ID, 1, StatusActive, "eval_1", "stale"); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("want ErrVersionConflict, got %v", err)
	}
	active, err := promoteSvc.Transition(t.Context(), created.Repository, created.ID, evaluating.Version, StatusActive, "eval_1", "eval_passed")
	if err != nil {
		t.Fatalf("to active: %v", err)
	}
	codified, err := promoteSvc.Codify(t.Context(), created.Repository, created.ID, active.Version, "pr#901:chart-check", "eval_1")
	if err != nil {
		t.Fatalf("Codify: %v", err)
	}
	if codified.Status != StatusCodified {
		t.Fatalf("codified.Status = %q", codified.Status)
	}
	hist, err := promoteSvc.History(t.Context(), created.Repository, created.ID)
	if err != nil || len(hist) != 4 {
		t.Fatalf("history len=%d err=%v (want 4 append-only rows)", len(hist), err)
	}
}
