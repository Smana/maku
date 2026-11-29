// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"testing"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

type fakeLiveRevoker struct {
	calls int
}

func (f *fakeLiveRevoker) RevokeRunsForVariant(_ context.Context, _, _, _ string) (int, error) {
	f.calls++
	return 2, nil
}

func TestRollbackRestoresPreviousSHAAndGatesLiveRevocation(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningPromote)
	scope := "Smana/maku|charts|implementer"
	promView := fs.As(store.RoleLearningPromote)
	if _, err := promView.PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: scope, CurrentSHA: "sha256:v1", CurrentEvaluationID: "eval_1",
	}, "", "system:learning-promote", "init"); err != nil {
		t.Fatal(err)
	}
	if _, err := promView.PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: scope, CurrentSHA: "sha256:v2", CurrentEvaluationID: "eval_2",
	}, "sha256:v1", "system:learning-promote", "advance"); err != nil {
		t.Fatal(err)
	}

	revoker := &fakeLiveRevoker{}
	// Normal rollback via learning_api restores sha256:v1 and NEVER revokes live runs.
	apiRollback := &RollbackService{Store: fs.As(store.RoleLearningAPI), Revoker: revoker}
	res, err := apiRollback.Rollback(t.Context(), RollbackRequest{
		Repository: "Smana/maku", ScopeKey: scope, DisputeID: "disp_rb1",
		ActorSubject: "oidc:alice", ReasonCode: "human_rollback",
	})
	if err != nil || res.Variant.CurrentSHA != "sha256:v1" || res.RevokedLiveRuns != 0 || revoker.calls != 0 {
		t.Fatalf("normal rollback = %+v revokerCalls=%d err=%v", res, revoker.calls, err)
	}

	// Security containment rollback invokes the frozen revoker path.
	_, _ = promView.PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: scope, CurrentSHA: "sha256:v3", CurrentEvaluationID: "eval_3",
	}, "sha256:v1", "system:learning-promote", "advance2")
	secRollback := &RollbackService{Store: promView, Revoker: revoker}
	secRes, err := secRollback.Rollback(t.Context(), RollbackRequest{
		Repository: "Smana/maku", ScopeKey: scope, DisputeID: "disp_rb2",
		ActorSubject: "system:security", ReasonCode: "security_containment", SecurityContainment: true,
	})
	if err != nil || secRes.Variant.CurrentSHA != "sha256:v1" || secRes.RevokedLiveRuns != 2 {
		t.Fatalf("security containment rollback = %+v err=%v", secRes, err)
	}
}
