// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// D35: a skill-request task's implementer claim keeps .agents/skills/ in its checkout; its other
// roles' claims, and every claim of an ordinary task, keep D29's checkout.
func TestOnlyASkillRequestImplementerKeepsTheSkillsCheckout(t *testing.T) {
	for name, c := range map[string]struct {
		request *v1alpha1.TaskSkillRequest
		role    string
		want    bool
	}{
		"a skill request's implementer keeps .agents/skills/": {&v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestGenerate, Sentence: "How to change a chart"}, "implementer", true},
		"a skill request's reviewer leaves it out":            {&v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestGenerate, Sentence: "How to change a chart"}, "reviewer", false},
		"an ordinary task's implementer leaves it out":        {nil, "implementer", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t)
			tk := issueTask("3buqdlot", 7, "x")
			tk.Status.RoomRef = "room-3buqdlot"
			tk.Spec.SkillRequest = c.request
			s := g.r.implementerSpec(g.r.Cfg.Current(), tk, "x")
			s.Role = c.role
			if err := g.r.startRun(t.Context(), g.r.Cfg.Current(), tk, s, "first"); err != nil {
				t.Fatal(err)
			}
			if got := g.runs.specs[runID(tk.Name, len(tk.Status.Runs)-1)]; got.SkillsCheckout != c.want {
				t.Fatalf("%s claim SkillsCheckout = %v, want %v", c.role, got.SkillsCheckout, c.want)
			}
		})
	}
}

// D35: a custom verifier role whose capability is write runs as an implementer, with write
// access already, so on a skill request its claim keeps .agents/skills/ too; a read one does not.
func TestACustomWriteVerifierOnASkillRequestKeepsTheSkillsCheckout(t *testing.T) {
	for name, c := range map[string]struct {
		capability string
		want       bool
	}{
		"write": {config.CapabilityWrite, true},
		"read":  {config.CapabilityRead, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t)
			cfg := g.r.Cfg.Current()
			cfg.Roles = map[string]config.RoleDef{"skill-fixer": {Capability: c.capability, Brief: "roles/skill-fixer.md"}}
			cfg.SetRoleBrief("skill-fixer", "Fix the skill.")
			tk := issueTask("3buqdlot", 7, "x")
			tk.Status.RoomRef = "room-3buqdlot"
			tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12"}
			tk.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestGenerate, Sentence: "How to change a chart"}
			s := g.r.verifierSpec(cfg, tk, "skill-fixer")
			if err := g.r.startRun(t.Context(), cfg, tk, s, "review"); err != nil {
				t.Fatal(err)
			}
			if got := g.runs.specs[runID(tk.Name, len(tk.Status.Runs)-1)]; got.SkillsCheckout != c.want {
				t.Fatalf("%s role (run role %s) SkillsCheckout = %v, want %v", c.capability, got.Role, got.SkillsCheckout, c.want)
			}
		})
	}
}
