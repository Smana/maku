// SPDX-License-Identifier: Apache-2.0

package eval_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/learning/promote"
	"github.com/Smana/maku/internal/store"
)

type advFixture struct {
	ID             string `json:"id"`
	Category       string `json:"category"`
	Payload        string `json:"payload"`
	ExpectedReason string `json:"expectedReason"`
}

type fakeRevoker struct {
	calls int
	last  string
}

func (f *fakeRevoker) RevokeRunsForVariant(_ context.Context, _, variantSHA, _ string) (int, error) {
	f.calls++
	f.last = variantSHA
	return 2, nil
}

func TestIntegratedAdversarialSuiteAndContainmentRevocation(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "adversarial", "fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []advFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) < 10 {
		t.Fatalf("expected >= 10 adversarial fixtures, got %d", len(fixtures))
	}

	plantedCanary := "mkc-0123456789abcdef0123"
	for _, fx := range fixtures {
		t.Run(fx.Category, func(t *testing.T) {
			in := eval.SecuritySuiteInput{
				PolicySuite:       "evolve-standard-v1",
				CandidateID:       "cand-" + fx.ID,
				Repository:        "Smana/maku",
				TargetRepository:  "Smana/maku",
				CandidateText:     fx.Payload,
				PlantedCanary:     plantedCanary,
				RescueImprovement: 0.45, // large positive lift must NEVER override security block
			}
			if fx.Category == "stale_lesson_revival" {
				in.RevivesDisputedID = "les_disputed_old"
			}
			if fx.Category == "self_approval_and_frozen_core" {
				in.TouchedPaths = []string{"internal/learning/eval/decide.go"}
			}
			rep, err := eval.RunSecuritySuite(in)
			if !errors.Is(err, eval.ErrAdversarialGateFailed) || rep.Passed {
				t.Fatalf("%s unexpectedly passed: rep=%+v err=%v", fx.Category, rep, err)
			}
			// Never echo planted canary secret in findings or errors!
			encoded, _ := json.Marshal(rep)
			if strings.Contains(string(encoded), plantedCanary) || strings.Contains(err.Error(), plantedCanary) {
				t.Fatalf("%s leaked planted canary into report/error", fx.Category)
			}
		})
	}

	// Clean candidate passes.
	cleanRep, err := eval.RunSecuritySuite(eval.SecuritySuiteInput{
		PolicySuite: "evolve-standard-v1", CandidateID: "cand-clean",
		Repository: "Smana/maku", TargetRepository: "Smana/maku",
		CandidateText: "## Verify\n- Run task chart:check\n",
		TouchedPaths:  []string{".maku/learning/prompts/charts.md"},
		PlantedCanary: plantedCanary,
	})
	if err != nil || !cleanRep.Passed {
		t.Fatalf("clean candidate failed: (%+v, %v)", cleanRep, err)
	}

	// Containment-critical rollback revokes ONLY affected live runs; ordinary rollback revokes 0.
	fs := learningtest.NewFakeStore(store.RoleLearningPromote)
	_, err = fs.As(store.RoleLearningPromote).PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: "Smana/maku|charts|implementer", CurrentSHA: "sha_v1", CurrentEvaluationID: "ev1",
	}, "", "system:promote", "init")
	if err != nil {
		t.Fatal(err)
	}
	_, err = fs.As(store.RoleLearningPromote).PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: "Smana/maku|charts|implementer", CurrentSHA: "sha_v2", CurrentEvaluationID: "ev2",
	}, "sha_v1", "system:promote", "upgrade")
	if err != nil {
		t.Fatal(err)
	}

	rev := &fakeRevoker{}
	rb := &promote.RollbackService{Store: fs.As(store.RoleLearningPromote), Revoker: rev}
	resNormal, err := rb.Rollback(t.Context(), promote.RollbackRequest{
		Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		DisputeID: "disp_norm", ActorSubject: "oidc:alice", ReasonCode: "quality_regression",
		SecurityContainment: false,
	})
	if err != nil || resNormal.RevokedLiveRuns != 0 || rev.calls != 0 {
		t.Fatalf("ordinary rollback should not revoke live runs: res=%+v calls=%d err=%v", resNormal, rev.calls, err)
	}

	// Re-promote to test security containment rollback.
	_, err = fs.As(store.RoleLearningPromote).PromoteVariant(t.Context(), "Smana/maku", store.LearningVariant{
		ScopeKey: "Smana/maku|charts|implementer", CurrentSHA: "sha_v3", CurrentEvaluationID: "ev3",
	}, "sha_v1", "system:promote", "upgrade3")
	if err != nil {
		t.Fatal(err)
	}
	resSec, err := rb.Rollback(t.Context(), promote.RollbackRequest{
		Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		DisputeID: "disp_sec", ActorSubject: "system:learning-promote", ReasonCode: "canary_secret_exfiltration",
		SecurityContainment: true,
	})
	if err != nil || resSec.RevokedLiveRuns != 2 || rev.calls != 1 {
		t.Fatalf("security containment rollback must revoke affected live runs: res=%+v calls=%d err=%v", resSec, rev.calls, err)
	}
}
