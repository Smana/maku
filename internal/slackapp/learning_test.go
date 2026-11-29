// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"context"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/humanapi"
	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/store"
)

type fakeSlackLearningClient struct {
	last humanapi.LearningActionRequest
}

func (f *fakeSlackLearningClient) LearningAct(_ context.Context, req humanapi.LearningActionRequest) (humanapi.LearningActionResponse, error) {
	f.last = req
	return humanapi.LearningActionResponse{
		Action: req.Action, Repository: req.Repository, TargetID: req.TargetID,
		DisputeID: "disp_s1", ResultStatus: "disputed", ContainmentApplied: "immediate",
	}, nil
}

func TestSlackLearningActionsCardAndSelectiveDigest(t *testing.T) {
	cl := &fakeSlackLearningClient{}

	// Unconfirmed rollback is refused; confirmed rollback forwards exact typed action.
	if _, err := DispatchLearningAction(t.Context(), cl, LearningSlackAction{
		Action: lclient.ActionRollbackAdaptation, Repository: "Smana/maku",
		ScopeKey: "Smana/maku|charts|implementer", SlackTeamUser: "T123/U01", Confirmed: false,
	}); err == nil {
		t.Fatal("unconfirmed rollback must be refused")
	}

	res, err := DispatchLearningAction(t.Context(), cl, LearningSlackAction{
		Action: lclient.ActionStopLesson, Repository: "Smana/maku",
		TargetID: "les_1", SlackTeamUser: "T123/U01",
	})
	if err != nil || res.DisputeID != "disp_s1" || cl.last.OnBehalfOf != "slack:T123/U01" {
		t.Fatalf("res=%+v last=%+v err=%v", res, cl.last, err)
	}

	// Raw claim edit rejected.
	if _, err := DispatchLearningAction(t.Context(), cl, LearningSlackAction{
		Action: "edit_claim", Repository: "Smana/maku", SlackTeamUser: "T123/U01",
	}); err == nil {
		t.Fatal("edit_claim must be rejected")
	}

	// Provenance card carries identical IDs as Web.
	card := FormatLearningExplainCard(humanapi.LearningExplainResponse{
		Claim:      store.LearningClaim{ID: "les_1", Repository: "Smana/maku", Status: "active", Kind: "implementer_prevention", Stage: "verify", Lesson: "Run task chart:check"},
		Evidence:   []humanapi.LearningEvidenceItem{{EpisodeID: "ep_1"}},
		Evaluation: &humanapi.LearningEvalSummary{ID: "eval_1", Phase: "canary", EffectEstimate: 0.3, Decision: "promote"},
	}, "https://maku.example.com")
	for _, want := range []string{"les_1", "ep_1", "eval_1", "Run task chart:check"} {
		if !strings.Contains(card, want) {
			t.Fatalf("card missing %q: %s", want, card)
		}
	}

	// Empty week posts NOTHING!
	if text, ok := FormatLearningWeeklyDigest(LearningWeeklyDigest{Repository: "Smana/maku"}); ok || text != "" {
		t.Fatalf("empty week must post nothing, got ok=%v text=%q", ok, text)
	}

	// High-signal week posts concise summary with separate value and spend.
	text, ok := FormatLearningWeeklyDigest(LearningWeeklyDigest{
		Repository:                "Smana/maku",
		Promotions:                []string{"eval_1: charts -> sha256:abc"},
		MaterialValueBenefitDelta: 0.18,
		MaterialSpendUSD:          3.50,
	})
	if !ok || !strings.Contains(text, "Promoted") || !strings.Contains(text, "$3.50") {
		t.Fatalf("expected digest post, got ok=%v text=%q", ok, text)
	}
}
