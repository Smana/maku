// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/runs"
)

// Better defaults B4, row by row, for the three shipped workflows.
func TestDeclaredChecksRunInEveryWorkflow(t *testing.T) {
	on, off := new(true), new(false)
	for _, workflow := range []string{config.WorkflowQuick, config.WorkflowStandard, config.WorkflowCareful} {
		for _, tc := range []struct {
			set      *bool
			declared bool
			class    string
			want     bool
		}{
			{nil, true, "public", true}, {nil, false, "public", false}, {on, true, "public", true}, {on, false, "public", false},
			{off, true, "public", false}, {off, false, "public", false}, {nil, true, "internal", false},
		} {
			tk := issueTask("3buqdlot", 7, "fix")
			tk.Spec.DataClass = tc.class
			g := newRig(t, tk)
			cfg := g.r.Cfg.Current()
			profiles, _, _ := config.ShippedWorkflows()
			p := profiles[workflow]
			for i := range p.Stages {
				if p.Stages[i].Role == "implementer" {
					p.Stages[i].Checks = tc.set
				}
			}
			cfg.HarnessProfiles = map[string]config.HarnessProfile{workflow: p}
			cfg.Repositories[0].Workflow.Default = workflow
			if tc.declared {
				declares(g, tk.Spec.Repository)
			}
			s := runs.Spec{Role: "implementer"}
			g.r.withChecks(cfg, &s, tk)
			if s.Checks != tc.want || !tc.want && s.EgressProfiles != nil {
				t.Errorf("%s, checks %v, declared %v, %s: on %v, egress %v", workflow, tc.set, tc.declared, tc.class, s.Checks, s.EgressProfiles)
			}
		}
	}
}

// Deleting .github/agent-checks.yaml clears Tracker.LastValid and turns runsChecks off.
func TestDeletedChecksFileTurnsRunsChecksOff(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix")
	g := newRig(t, tk)
	declares(g, tk.Spec.Repository)
	s := runs.Spec{Role: "implementer"}
	g.r.withChecks(g.r.Cfg.Current(), &s, tk)
	if !s.Checks {
		t.Fatal("expected checks on while declared")
	}
	g.r.ConfigFiles.RecordAbsent(t.Context(), tk.Spec.Repository, repofiles.FileChecks, repofiles.ChecksPath)
	s = runs.Spec{Role: "implementer"}
	g.r.withChecks(g.r.Cfg.Current(), &s, tk)
	if s.Checks || s.EgressProfiles != nil {
		t.Fatalf("expected checks and egress off after RecordAbsent, got on=%v egress=%v", s.Checks, s.EgressProfiles)
	}
}
