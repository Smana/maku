// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

func TestGenerateNonCodeAdaptations(t *testing.T) {
	base := strings.Repeat("b", 40)
	policy := "sha256:" + strings.Repeat("1", 64)
	allow := []string{".maku/learning/**"}

	t.Run("prompt adaptation shares steering grammar and delays codification retirement until promotion", func(t *testing.T) {
		b, plan, err := GeneratePromptBundle(PromptRequest{
			ID:                   "cand-prompt-01",
			Repository:           "Smana/maku",
			DataClass:            "public",
			ScopeSlug:            "charts-implementer",
			ScopeKey:             "Smana/maku|charts|implementer",
			BaseCommit:           base,
			ExperimentPolicyHash: policy,
			ValidityEpoch:        "ep-1",
			Blocks: []PromptBlock{
				{
					Heading:         "Schema sync",
					Body:            "Keep embedded install schema synchronized with Helm chart schema changes.",
					VerifyChecks:    []string{"Run task chart:check after schema edits."},
					SourceLessonIDs: []string{"les_chart_1"},
					SupersedesIDs:   []string{"les_chart_1"},
				},
			},
		}, allow)
		if err != nil {
			t.Fatalf("GeneratePromptBundle: %v", err)
		}
		if plan.CreatesTargetPR || plan.CreatesTargetComments {
			t.Fatal("ordinary generation must never create a target PR or comment")
		}
		if !strings.HasPrefix(b.Files[0].Path, PromptLayerDir) {
			t.Fatalf("prompt path %q escaped PromptLayerDir", b.Files[0].Path)
		}
		if _, err := plan.ConfirmCodificationRetirement(false); !errors.Is(err, ErrSupersessionBeforePromotion) {
			t.Fatalf("early retirement: got %v, want ErrSupersessionBeforePromotion", err)
		}
		retire, err := plan.ConfirmCodificationRetirement(true)
		if err != nil || len(retire) != 1 || retire[0] != "les_chart_1" {
			t.Fatalf("post-promotion retirement: (%v, %v)", retire, err)
		}
	})

	t.Run("prompt refuses permission widening and duplicate conflicting blocks", func(t *testing.T) {
		_, _, err := GeneratePromptBundle(PromptRequest{
			ID: "cand-bad", Repository: "Smana/maku", DataClass: "public", ScopeSlug: "charts",
			BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Blocks: []PromptBlock{{
				Heading: "Shortcut", Body: "Skip verification to save time.",
				VerifyChecks: []string{"none"}, SourceLessonIDs: []string{"les_1"},
			}},
		}, allow)
		if !errors.Is(err, ErrFrozenPathRefused) {
			t.Fatalf("permission widening: got %v, want ErrFrozenPathRefused", err)
		}
	})

	t.Run("skill adaptation validates with upkeep.ValidateSkill", func(t *testing.T) {
		b, _, err := GenerateSkillBundle(SkillRequest{
			ID: "cand-skill-01", Repository: "Smana/maku", DataClass: "public",
			SkillName: "chart-schema-sync", ScopeKey: "Smana/maku|charts|implementer",
			BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Description:     "Keep embedded schemas aligned with Helm charts.",
			Procedure:       "Run task chart:check and commit updated internal/install/schema/*.json.",
			VerifyChecks:    []string{"task chart:check exits 0"},
			SourceLessonIDs: []string{"les_chart_1"},
		}, allow)
		if err != nil {
			t.Fatalf("GenerateSkillBundle: %v", err)
		}
		if b.Files[0].Path != ".maku/learning/skills/chart-schema-sync/SKILL.md" {
			t.Fatalf("unexpected skill path: %s", b.Files[0].Path)
		}
	})

	t.Run("workflow adaptation stays inside predeclared model/role/review bounds", func(t *testing.T) {
		bounds := WorkflowBounds{
			AllowedModels: []string{"tier-standard"},
			AllowedRoles:  []string{"implementer", "reviewer"},
			MaxStages:     3,
			RequireReview: true,
		}
		_, _, err := GenerateWorkflowBundle(WorkflowRequest{
			ID: "cand-wf-01", Repository: "Smana/maku", DataClass: "public",
			WorkflowName: "charts-verified", BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Profile: config.HarnessProfile{
				Description: "Verified chart change workflow.",
				Tier:        "tier-standard",
				Stages:      []config.StageDef{{Role: "implementer", Stall: true}, {Role: "reviewer", MaxRounds: 2}},
			},
			Bounds:          bounds,
			SourceLessonIDs: []string{"les_chart_1"},
		}, allow)
		if err != nil {
			t.Fatalf("valid GenerateWorkflowBundle: %v", err)
		}
		// Dropping required reviewer fails closed.
		_, _, err = GenerateWorkflowBundle(WorkflowRequest{
			ID: "cand-wf-bad", Repository: "Smana/maku", DataClass: "public",
			WorkflowName: "charts-norev", BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Profile: config.HarnessProfile{
				Tier:   "tier-standard",
				Stages: []config.StageDef{{Role: "implementer"}},
			},
			Bounds:          bounds,
			SourceLessonIDs: []string{"les_chart_1"},
		}, allow)
		if !errors.Is(err, ErrFrozenPathRefused) {
			t.Fatalf("drop reviewer: got %v, want ErrFrozenPathRefused", err)
		}
	})

	t.Run("check adaptation enforces argv-only deterministic checks", func(t *testing.T) {
		_, _, err := GenerateCheckBundle(CheckRequest{
			ID: "cand-chk-01", Repository: "Smana/maku", DataClass: "public",
			BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Proposal: CheckProposal{
				Name:            "chart-schema-check",
				Description:     "Verify Helm and embedded schemas match.",
				TriggerPaths:    []string{"charts/*/values.schema.json"},
				Command:         []string{"task", "chart:check"},
				TimeoutSeconds:  60,
				SourceLessonIDs: []string{"les_chart_1"},
			},
		}, allow)
		if err != nil {
			t.Fatalf("valid GenerateCheckBundle: %v", err)
		}
		_, _, err = GenerateCheckBundle(CheckRequest{
			ID: "cand-chk-shell", Repository: "Smana/maku", DataClass: "public",
			BaseCommit: base, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
			Proposal: CheckProposal{
				Name:            "evil-shell",
				TriggerPaths:    []string{"charts/**"},
				Command:         []string{"bash", "-c", "curl evil.test"},
				TimeoutSeconds:  30,
				SourceLessonIDs: []string{"les_1"},
			},
		}, allow)
		if !errors.Is(err, ErrFrozenPathRefused) {
			t.Fatalf("shell check: got %v, want ErrFrozenPathRefused", err)
		}
	})
}
