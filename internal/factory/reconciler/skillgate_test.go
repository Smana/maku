// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// Skills design D14 and D22: a skill request's pull request is held for a human, always. It reads
// skill_path on the select path (DecideArm) and on the one-policy path (decide), whether the skill
// class has no merge policy, a live one or a shadow one (ruling R4). Its pull request touches only
// .agents/skills/.
func TestASkillRequestsPullRequestIsHeldForAHuman(t *testing.T) {
	stats := []forge.FileStat{{Path: ".agents/skills/chart-changes/SKILL.md"}}
	skillClass := func(live bool) *config.Class {
		return &config.Class{Live: live, Shadow: !live, AllowedFiles: []string{`\.agents/.+`}}
	}
	for name, decideOn := range map[string]func(ArmInputs) ArmDecision{
		"select path":                    DecideArm,
		"one policy, none for the class": func(in ArmInputs) ArmDecision { return DecideArmUnder(in, nil, nil) },
		"one policy, a live class":       func(in ArmInputs) ArmDecision { return DecideArmUnder(in, skillClass(true), nil) },
		"one policy, a shadow class":     func(in ArmInputs) ArmDecision { return DecideArmUnder(in, skillClass(false), nil) },
	} {
		t.Run(name, func(t *testing.T) {
			in := upkeepPathInputs(t, stats, false, "")
			in.Task.Spec.PredictedClass = "skill"
			if d := decideOn(in); d.Verdict != "human" || d.Reason != "skill_path" {
				t.Fatalf("got %+v, want human/skill_path", d)
			}
		})
	}
}

// R8: the gate that holds a skill request's pull request for a human posts the reference check at
// the head it hands off, and counts nothing: the count is detectPR's.
func TestTheGateChecksASkillRequestsReferencesAtTheHeadItHandsOff(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	count := &fakeSkillCount{}
	g.r.SkillMetrics = count
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass = "skill"
		tk.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: "generate", Sentence: "How to change a chart"}
	})
	g.f.SetFiles(nil, map[string]string{".agents/skills/chart-changes/SKILL.md": "---\nname: chart-changes\n---\n"})
	g.f.SetPullFiles(12, forge.FilePatch{Path: ".agents/skills/chart-changes/SKILL.md", Status: "added"})
	g.f.SetChecks(12, green("SUCCESS"))

	tk := g.reconcile(t, "3buqdlot", 1)

	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "skill_path" {
		t.Fatalf("got %s/%s, want AwaitingHuman/skill_path", tk.Status.Phase, tk.Status.Reason)
	}
	comments, _ := g.f.RecentComments(t.Context(), 12)
	if !slices.ContainsFunc(comments, func(c forge.Comment) bool { return strings.Contains(c.Body, "**Skill references** at `abc`") }) {
		t.Fatalf("no reference check among %+v", comments)
	}
	if len(count.got) != 0 {
		t.Fatalf("counted %v at the gate", count.got)
	}
}
