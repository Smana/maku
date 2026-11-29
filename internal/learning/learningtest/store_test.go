// SPDX-License-Identifier: Apache-2.0

package learningtest

import (
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/store"
)

func TestFakeStoreMatchesAuthorityContract(t *testing.T) {
	root := NewFakeStore("")
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	root.SetClock(func() time.Time { return now })

	api := root.As(store.RoleLearningAPI)
	reflect := root.As(store.RoleLearningReflect)
	evaluate := root.As(store.RoleLearningEvaluate)
	promote := root.As(store.RoleLearningPromote)
	retention := root.As(store.RoleLearningRetention)

	ep := ChartVerificationEpisode()
	if ok, err := api.InsertEpisode(t.Context(), FixtureRepo, ep); err != nil || !ok {
		t.Fatalf("InsertEpisode: ok=%v err=%v", ok, err)
	}
	if ok, err := api.InsertEpisode(t.Context(), FixtureRepo, ep); err != nil || ok {
		t.Fatalf("duplicate InsertEpisode: ok=%v err=%v", ok, err)
	}

	q := QuarantinedLesson()
	if _, err := api.CreateClaim(t.Context(), FixtureRepo, q, "forged"); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("api CreateClaim = %v, want ErrForbiddenRole", err)
	}
	created, err := reflect.CreateClaim(t.Context(), FixtureRepo, q, "reflection")
	if err != nil {
		t.Fatalf("reflect CreateClaim: %v", err)
	}
	if _, err := reflect.TransitionClaimStatus(t.Context(), FixtureRepo, created.ID, 1, "active", "ev", "self"); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("reflect activate = %v, want ErrForbiddenRole", err)
	}

	_, canaryEv := IndependentEvaluations()
	canaryEv.CandidateID = created.ID
	if err := promote.InsertEvaluation(t.Context(), FixtureRepo, canaryEv); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("promote InsertEvaluation = %v, want ErrForbiddenRole", err)
	}
	if err := evaluate.InsertEvaluation(t.Context(), FixtureRepo, canaryEv); err != nil {
		t.Fatalf("evaluate InsertEvaluation: %v", err)
	}

	active, err := promote.TransitionClaimStatus(t.Context(), FixtureRepo, created.ID, 1, "active", canaryEv.ID, "promoted")
	if err != nil || active.Status != "active" || active.Version != 2 {
		t.Fatalf("promote activate = (%+v, %v)", active, err)
	}

	prevV, curV := VariantHistory()
	if _, err := promote.PromoteVariant(t.Context(), FixtureRepo, prevV, "", "system:promote", "v1"); err != nil {
		t.Fatalf("promote v1: %v", err)
	}
	if _, err := promote.PromoteVariant(t.Context(), FixtureRepo, curV, "variant_sha_v1", "system:promote", "v2"); err != nil {
		t.Fatalf("promote v2: %v", err)
	}
	rolled, err := api.RollbackVariant(t.Context(), FixtureRepo, curV.ScopeKey, store.LearningDispute{
		ID: "disp_1", Scope: "adaptation", TargetID: curV.ScopeKey, ActorSubject: "oidc:alice",
	}, "human_rollback")
	if err != nil || rolled.CurrentSHA != "variant_sha_v1" {
		t.Fatalf("api RollbackVariant = (%+v, %v)", rolled, err)
	}

	if _, err := reflect.PruneExpiredLearning(t.Context()); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("reflect PruneExpiredLearning = %v, want ErrForbiddenRole", err)
	}
	if _, err := retention.PruneExpiredLearning(t.Context()); err != nil {
		t.Fatalf("retention PruneExpiredLearning: %v", err)
	}
}
