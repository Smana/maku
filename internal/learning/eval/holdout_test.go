// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestHoldoutIsolationAndUseBudget(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningAPI)
	fixtures := loadReplayFixtures(t)

	// Publish via learning_api (write-only on holdout_tasks).
	pubSvc := &HoldoutService{Store: fs.As(store.RoleLearningAPI)}
	for _, f := range fixtures {
		if err := pubSvc.Publish(t.Context(), "corpus_v1", 2, f); err != nil {
			t.Fatalf("Publish %s: %v", f.ID, err)
		}
	}

	// Non-evaluate roles (reflect, api, promote) MUST fail to read holdout tasks.
	for _, role := range []store.Role{store.RoleLearningReflect, store.RoleLearningAPI, store.RoleLearningPromote} {
		svc := &HoldoutService{Store: fs.As(role)}
		if _, err := svc.DrawAuthorizedSlice(t.Context(), "Smana/maku", "corpus_v1", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 0); !errors.Is(err, learningtest.ErrForbiddenRole) {
			t.Fatalf("role %s must not read holdout tasks, got %v", role, err)
		}
	}

	// learning_evaluate draws twice (maxUses=2); 3rd draw is refused with ErrHoldoutExhausted (A8).
	evalSvc := &HoldoutService{Store: fs.As(store.RoleLearningEvaluate)}
	cutoff := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	s1, err := evalSvc.DrawAuthorizedSlice(t.Context(), "Smana/maku", "corpus_v1", cutoff, 2)
	if err != nil {
		t.Fatalf("1st draw: %v", err)
	}
	if len(s1.Tasks) != 4 || s1.CorpusHash == "" {
		t.Fatalf("s1 = %+v", s1)
	}
	if _, err := evalSvc.DrawAuthorizedSlice(t.Context(), "Smana/maku", "corpus_v1", cutoff, 2); err != nil {
		t.Fatalf("2nd draw: %v", err)
	}
	if _, err := evalSvc.DrawAuthorizedSlice(t.Context(), "Smana/maku", "corpus_v1", cutoff, 2); !errors.Is(err, store.ErrHoldoutExhausted) {
		t.Fatalf("3rd draw must fail with ErrHoldoutExhausted, got %v", err)
	}
}
