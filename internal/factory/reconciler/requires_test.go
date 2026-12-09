// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

func TestARequiredTesterWithoutTestsPathsHandsOff(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "# Update deploy\n\n## Acceptance check\n`task check` passes.")
	tk.Spec.Intake = &v1alpha1.TaskIntake{Class: "infra", Login: "Smana"}
	g := shippedRig(t, tk)
	g.r.Cfg.Current().Defaults.PredictedClass = "infra"
	rc := &g.r.Cfg.Current().Repositories[0]
	rc.Classes["infra"] = config.Class{
		Live:         true,
		AllowedFiles: []string{`^infrastructure/.*$`},
		Requires:     []string{"tests", "review"},
	}
	// No merge.contractCheck and no tests.paths in repository.
	tk = g.reconcile(t, "3buqdlot", 2) // Received -> Triaged -> Queued
	if tk.Status.Profile == nil || tk.Status.Profile.Requires == nil || !slices.Contains(tk.Status.Profile.Requires.Unmet, "tests") {
		t.Fatalf("expected unmet tests requirement on profile: %+v", tk.Status.Profile)
	}
	if tk.Spec.Template != "pair" {
		t.Fatalf("review requirement should still apply: template=%q", tk.Spec.Template)
	}
	comments := eventCommentBodies(g.f, 7)
	if !slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "required_stage_missing") }) {
		t.Fatalf("expected unmet requirement narration, got %q", comments)
	}

	// Merge gate hands off to a maintainer with required_stage_missing.
	head := strings.Repeat("a", 40)
	tk.Status.Verdict = "approve"
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: rid(0), Role: "implementer"}, {ID: rid(1), Role: "reviewer", Verdict: "approve", HeadSHA: head}}
	d := DecideArm(ArmInputs{
		Cfg:          g.r.Cfg.Current(),
		Task:         tk,
		ReportedHead: head,
		Verifiers:    tk.Status.Runs[1:],
		DiffRead:     true,
		Stats:        []forge.FileStat{{Path: "infrastructure/app.yaml", Additions: 2}},
		PR: forge.PR{
			Number: 12, BaseRef: "main", HeadSHA: head, Author: g.r.Cfg.Current().AgentsLogin,
			HeadMessage: "update\n\nAgent-Run: " + rid(0),
		},
		Checks: forge.Checks{
			Runs: []forge.Check{
				{Name: "Pre-commit checks", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
				{Name: "Kubernetes validation", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
			},
			Statuses: []forge.Status{{Context: "policy-bot: main", State: "SUCCESS", Creator: "ogenki-merge-gate[bot]"}},
		},
	})
	if d.Verdict != "human" || d.Reason != reasonRequiredStageMissing {
		t.Fatalf("gate decision = %+v, want human/%s", d, reasonRequiredStageMissing)
	}
}

func TestARequirementFoundFromTheDiffRunsTheStageOnce(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "# Quick tweak\n\n## Acceptance check\n`task check` passes.")
	g := shippedRig(t, tk)
	rc := &g.r.Cfg.Current().Repositories[0]
	rc.Workflow.Default = config.WorkflowQuick
	rc.Classes["infra"] = config.Class{
		Shadow:       true,
		AllowedFiles: []string{`^infrastructure/.*$`},
		Requires:     []string{"review"},
	}

	// Triage predicted review (not infra), so quick starts solo with no reviewer.
	tk = g.reconcile(t, "3buqdlot", 3) // Received -> Triaged -> Queued -> Implementing
	if tk.Spec.Template != "solo" {
		t.Fatalf("expected solo initially for quick, got %q", tk.Spec.Template)
	}
	head := strings.Repeat("b", 40)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", State: "OPEN", HeadSHA: head})
	g.f.SetFileStats(forge.FileStat{Path: "infrastructure/deploy.yaml", Additions: 3})
	g.runs.set(rid(0), "Succeeded")
	g.log.end(rid(0), "Succeeded", "agent_finished")

	// First push touched infrastructure/: late evaluation upgrades template to pair and queues reviewer.
	tk = g.reconcile(t, "3buqdlot", 2) // Implementing -> Queued (reviewer) -> Reviewing
	if tk.Spec.Template != "pair" || tk.Status.Phase != v1alpha1.PhaseReviewing || g.runs.specs[rid(1)].Role != "reviewer" {
		t.Fatalf("expected late review stage on diff match: template=%q phase=%s runs=%+v",
			tk.Spec.Template, tk.Status.Phase, g.runs.specs)
	}
	if tk.Status.Profile == nil || tk.Status.Profile.Requires == nil || !tk.Status.Profile.Requires.DiffChecked || tk.Status.Profile.Requires.By != "infra" {
		t.Fatalf("expected DiffChecked and By=infra: %+v", tk.Status.Profile)
	}
	foundNote := false
	for _, s := range g.log.states {
		if strings.Contains(s, "class `infra` requires review") {
			foundNote = true
			break
		}
	}
	if !foundNote {
		t.Fatalf("expected room narration explaining late stage, got %v", g.log.states)
	}
}

// A class bound from a MergePolicy, served the way the factory serves it: the merger App reaches
// the reconciler through Clients, per repository, never through r.Merger. Mirrors gcp-0's
// alert-rules (requires plan, shadow, file scope on the binding only) and task xfav2em3.
func TestABoundPolicyRequiringAPlanOnTheDiffRecordsUnmetWithoutRequeue(t *testing.T) {
	tk := issueTask("xfav2em3", 7, "# Name the threshold\n\nIn `observability/base/loggen/demo-vmrule.yaml`, name the threshold.\n\n## Acceptance\n- Only the summary changes.")
	g := shippedRig(t, tk)
	rc := &g.r.Cfg.Current().Repositories[0]
	rc.Workflow.Default = config.WorkflowStandard
	var p config.PolicySpec
	if err := json.Unmarshal([]byte(`{"evidence":"standard","monitor":{"followUpWindow":"2h","verification":{"within":"2h"}},"requires":["plan"]}`), &p); err != nil {
		t.Fatal(err)
	}
	cl, refusal := config.Resolve("alert-rules", p, config.Binding{
		Name: "alert-rules", Mode: config.ModeShadow,
		AllowedFiles:   []string{`^observability/.+\.ya?ml$`},
		ProtectedFiles: []string{`^docs/platform-constitution\.md$`},
	}, config.PolicyContext{}, rc.Merge)
	if refusal != nil {
		t.Fatalf("binding refused: %+v", refusal)
	}
	rc.Classes["alert-rules"] = cl
	g.r.Merger, g.r.Forge = nil, nil
	g.r.Clients = func(string) (TaskForge, forge.Merger, bool) { return g.f, g.f, true }

	tk = g.reconcile(t, "xfav2em3", 3) // Received -> Triaged -> Queued -> Implementing
	if tk.Spec.ScopeMode == string(config.ScopeScoper) || current(tk).Role != "implementer" {
		t.Fatalf("triage predicted another class, so no plan yet: scopeMode=%q role=%q", tk.Spec.ScopeMode, current(tk).Role)
	}
	head := strings.Repeat("c", 40)
	g.f.SetBranch("agent/xfav2em3", 12)
	g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", State: "OPEN", HeadSHA: head})
	g.f.SetFileStats(forge.FileStat{Path: "observability/base/loggen/demo-vmrule.yaml", Additions: 1, Deletions: 1})
	g.runs.set(runID("xfav2em3", 0), "Succeeded")
	g.log.end(runID("xfav2em3", 0), "Succeeded", "agent_finished")

	tk = g.reconcile(t, "xfav2em3", 2) // Implementing -> Queued (reviewer) -> Reviewing
	if tk.Status.Profile == nil || tk.Status.Profile.Requires == nil || !tk.Status.Profile.Requires.DiffChecked {
		t.Fatalf("the first diff was never checked against the class: %+v", tk.Status.Profile)
	}
	if !slices.Contains(tk.Status.Profile.Requires.Unmet, "plan") {
		t.Fatalf("expected unmet plan on profile: %+v", tk.Status.Profile.Requires)
	}
	if tk.Spec.ScopeMode == string(config.ScopeScoper) {
		t.Fatalf("late plan must not requeue or set ScopeMode=scoper: %q", tk.Spec.ScopeMode)
	}
	if tk.Status.Phase != v1alpha1.PhaseReviewing {
		t.Fatalf("phase = %s, want Reviewing", tk.Status.Phase)
	}
	if next := g.runs.specs[runID("xfav2em3", 1)]; next.Role != "reviewer" {
		t.Fatalf("the run after the implementer is %q, want reviewer", next.Role)
	}
	if slices.ContainsFunc(tk.Status.Runs, func(rr v1alpha1.RunRecord) bool { return rr.Role == "triager" }) {
		t.Fatalf("scoper must not run retroactively: %+v", tk.Status.Runs)
	}
	comments := eventCommentBodies(g.f, 7)
	if !slices.ContainsFunc(comments, func(c string) bool {
		return strings.Contains(c, reasonRequiredStageMissing) && strings.Contains(c, "alert-rules")
	}) {
		t.Fatalf("expected issue narration with required_stage_missing, got %q", comments)
	}
	foundNote := false
	for _, s := range g.log.states {
		foundNote = foundNote || (strings.Contains(s, "alert-rules") && strings.Contains(s, "plan"))
	}
	if !foundNote {
		t.Fatalf("expected room narration of the unmet late plan, got %v", g.log.states)
	}

	// Merge gate hands off with required_stage_missing even if Status.Scope is non-nil.
	tk.Status.Scope = &v1alpha1.ScopeStatus{}
	tk.Status.Verdict = "approve"
	tk.Status.Runs = []v1alpha1.RunRecord{
		{ID: runID("xfav2em3", 0), Role: "implementer"},
		{ID: runID("xfav2em3", 1), Role: "reviewer", Verdict: "approve", HeadSHA: head},
	}
	clLive := rc.Classes["alert-rules"]
	clLive.Live, clLive.Shadow = true, false
	rc.Classes["alert-rules"] = clLive
	d := DecideArm(ArmInputs{
		Cfg:          g.r.Cfg.Current(),
		Task:         tk,
		ReportedHead: head,
		Verifiers:    tk.Status.Runs[1:],
		DiffRead:     true,
		Stats:        []forge.FileStat{{Path: "observability/base/loggen/demo-vmrule.yaml", Additions: 1, Deletions: 1}},
		PR: forge.PR{
			Number: 12, BaseRef: "main", HeadSHA: head, Author: g.r.Cfg.Current().AgentsLogin,
			HeadMessage: "update\n\nAgent-Run: " + runID("xfav2em3", 0),
		},
		Checks: forge.Checks{
			Runs: []forge.Check{
				{Name: "Pre-commit checks", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
				{Name: "Kubernetes validation", App: forge.ActionsApp, State: "SUCCESS", Conclusion: "SUCCESS"},
			},
			Statuses: []forge.Status{{Context: "policy-bot: main", State: "SUCCESS", Creator: "ogenki-merge-gate[bot]"}},
		},
	})
	if d.Verdict != "human" || d.Reason != reasonRequiredStageMissing {
		t.Fatalf("gate decision = %+v, want human/%s", d, reasonRequiredStageMissing)
	}
}

func TestLateDiffRequiresByPosition(t *testing.T) {
	cases := []struct {
		name         string
		requires     []string
		workflow     string
		withTests    bool
		wantUnmet    []string
		wantTemplate string
		wantJudge    bool
		wantNextRole string
		wantNarrate  string
	}{
		{
			name:         "late plan records unmet without requeue and reviewer runs",
			requires:     []string{"plan"},
			workflow:     config.WorkflowStandard,
			wantUnmet:    []string{"plan"},
			wantTemplate: "pair",
			wantNextRole: "reviewer",
			wantNarrate:  "required_stage_missing",
		},
		{
			name:         "late tests records unmet even when tests.paths and contractCheck are configured",
			requires:     []string{"tests"},
			workflow:     config.WorkflowStandard,
			withTests:    true,
			wantUnmet:    []string{"tests"},
			wantTemplate: "pair",
			wantNextRole: "reviewer",
			wantNarrate:  "required_stage_missing",
		},
		{
			name:         "late review and judge are still added in place",
			requires:     []string{"review", "judge"},
			workflow:     config.WorkflowQuick,
			wantUnmet:    nil,
			wantTemplate: "pair",
			wantJudge:    true,
			wantNextRole: "reviewer",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, "# Change infra\n\n## Acceptance check\n`task check` passes.")
			g := shippedRig(t, tk)
			rc := &g.r.Cfg.Current().Repositories[0]
			rc.Workflow.Default = tc.workflow
			rc.Classes["infra"] = config.Class{
				Shadow:       true,
				AllowedFiles: []string{`^infrastructure/.*$`},
				Requires:     tc.requires,
			}
			if tc.withTests {
				rc.Merge.ContractCheck = "Test contract 🧪"
				g.f.SetFile(".github/agent-checks.yaml", "tests:\n  paths: [tests/]\n")
			}

			g.reconcile(t, "3buqdlot", 3) // Received -> Triaged -> Queued -> Implementing
			head := strings.Repeat("d", 40)
			g.f.SetBranch("agent/3buqdlot", 12)
			g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", State: "OPEN", HeadSHA: head})
			g.f.SetFileStats(forge.FileStat{Path: "infrastructure/app.yaml", Additions: 2})
			g.runs.set(rid(0), "Succeeded")
			g.log.end(rid(0), "Succeeded", "agent_finished")

			tk = g.reconcile(t, "3buqdlot", 2) // Implementing -> Queued (reviewer) -> Reviewing
			if tk.Status.Profile == nil || tk.Status.Profile.Requires == nil || !tk.Status.Profile.Requires.DiffChecked {
				t.Fatalf("expected DiffChecked=true: %+v", tk.Status.Profile)
			}
			if !slices.Equal(tk.Status.Profile.Requires.Unmet, tc.wantUnmet) {
				t.Errorf("Requires.Unmet = %v, want %v", tk.Status.Profile.Requires.Unmet, tc.wantUnmet)
			}
			if tk.Status.Profile.TestFirst {
				t.Errorf("TestFirst = true, want false on late diff")
			}
			if tk.Spec.Template != tc.wantTemplate {
				t.Errorf("Template = %q, want %q", tk.Spec.Template, tc.wantTemplate)
			}
			if tc.wantJudge && (tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "") {
				t.Errorf("expected JudgeModel set, got %+v", tk.Spec.Loop)
			}
			if g.runs.specs[rid(1)].Role != tc.wantNextRole {
				t.Errorf("next run role = %q, want %q", g.runs.specs[rid(1)].Role, tc.wantNextRole)
			}
			if tc.wantNarrate != "" {
				comments := eventCommentBodies(g.f, 7)
				if !slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, tc.wantNarrate) }) {
					t.Errorf("expected issue comment with %q, got %q", tc.wantNarrate, comments)
				}
				foundRoomNote := false
				for _, s := range g.log.states {
					if strings.Contains(s, tc.wantNarrate) {
						foundRoomNote = true
						break
					}
				}
				if !foundRoomNote {
					t.Errorf("expected room note with %q, got %v", tc.wantNarrate, g.log.states)
				}
			}

			// Second reconcile after DiffChecked == true adds nothing and posts no duplicate narration.
			commentsBefore := len(eventCommentBodies(g.f, 7))
			statesBefore := len(g.log.states)
			g.reconcile(t, "3buqdlot", 1)
			if len(eventCommentBodies(g.f, 7)) != commentsBefore {
				t.Errorf("duplicate issue narration after DiffChecked")
			}
			if len(g.log.states) != statesBefore {
				t.Errorf("duplicate room note after DiffChecked")
			}
		})
	}
}

func TestTriageAppliesRequiresFromIssueFiles(t *testing.T) {
	alertRulesClass := config.Class{
		Shadow:         true,
		AllowedFiles:   []string{`^observability/.+\.ya?ml$`},
		NarrowedFiles:  []string{`^observability/base/.*$`},
		ProtectedFiles: []string{`^observability/base/protected\.yaml$`},
		Requires:       []string{"plan"},
	}
	infraClass := config.Class{
		Shadow:       true,
		AllowedFiles: []string{`^infrastructure/.+\.ya?ml$`},
		Requires:     []string{"judge"},
	}
	adoptedClass := config.Class{
		Shadow:       true,
		AllowedFiles: []string{`^adopted/.+$`},
		Author:       &config.Author{Adopt: &config.Adopt{Logins: []string{"bot"}, Branches: []string{"bot/*"}}},
		Requires:     []string{"plan"},
	}
	oracleClass := config.Class{
		Shadow:       true,
		AllowedFiles: []string{`^oracle/.+$`},
		Oracle:       &config.Oracle{Probe: "probe", MaxFindings: 1},
		Requires:     []string{"plan"},
	}

	cases := []struct {
		name           string
		text           string
		predictedClass string
		predictedReqs  []string
		wantScopeMode  string
		wantOutcome    string
		wantJudge      bool
		wantTemplate   string
		wantBy         string
		wantStages     []string
		wantNarrate    []string
		wantNoNarrate  bool
	}{
		{
			name:          "Files matches plan class other than predicted",
			text:          "# Tune rule\n\n## Files\n- `observability/base/loggen/demo-vmrule.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantScopeMode: string(config.ScopeScoper),
			wantOutcome:   config.OutcomePlanFirst,
			wantBy:        "alert-rules",
			wantStages:    []string{"plan"},
			wantNarrate:   []string{"alert-rules", "observability/base/loggen/demo-vmrule.yaml", "plan"},
		},
		{
			name:          "two classes match Files in name order",
			text:          "# Update both\n\n## Files\n- `infrastructure/app.yaml`\n- `observability/base/loggen/demo-vmrule.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantScopeMode: string(config.ScopeScoper),
			wantOutcome:   config.OutcomePlanFirst,
			wantJudge:     true,
			wantBy:        "alert-rules",
			wantStages:    []string{"plan", "judge"},
			wantNarrate:   []string{"alert-rules", "observability/base/loggen/demo-vmrule.yaml", "infra", "infrastructure/app.yaml"},
		},
		{
			name:           "predicted class keeps Requires.By and unions with Files class",
			text:           "# Tune rule\n\n## Files\n- `observability/base/loggen/demo-vmrule.yaml`\n\n## Acceptance check\n`task check` passes.",
			predictedClass: "review",
			predictedReqs:  []string{"review"},
			wantScopeMode:  string(config.ScopeScoper),
			wantOutcome:    config.OutcomePlanFirst,
			wantTemplate:   "pair",
			wantBy:         "review",
			wantStages:     []string{"review", "plan"},
			wantNarrate:    []string{"alert-rules", "observability/base/loggen/demo-vmrule.yaml"},
		},
		{
			name:          "no Files section adds nothing",
			text:          "# Tune rule\n\nEdit `observability/base/loggen/demo-vmrule.yaml`.\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
		{
			name:          "unreadable Files section adds nothing",
			text:          "# Tune rule\n\n## Files\n- observability/base/loggen/demo-vmrule.yaml (missing backticks)\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
		{
			name:          "adopted class in Files adds nothing",
			text:          "# Adopt\n\n## Files\n- `adopted/item.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
		{
			name:          "oracle class in Files adds nothing",
			text:          "# Oracle\n\n## Files\n- `oracle/item.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
		{
			name:          "protected path in Files adds nothing",
			text:          "# Protected\n\n## Files\n- `observability/base/protected.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
		{
			name:          "un-narrowed path in Files adds nothing",
			text:          "# Un-narrowed\n\n## Files\n- `observability/other/rule.yaml`\n\n## Acceptance check\n`task check` passes.",
			wantNoNarrate: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, tc.text)
			g := shippedRig(t, tk)
			rc := &g.r.Cfg.Current().Repositories[0]
			rc.Workflow.Default = config.WorkflowQuick
			rc.Classes["alert-rules"] = alertRulesClass
			rc.Classes["infra"] = infraClass
			rc.Classes["adopted"] = adoptedClass
			rc.Classes["oracle"] = oracleClass
			if tc.predictedClass != "" {
				g.r.Cfg.Current().Defaults.PredictedClass = tc.predictedClass
				cl := rc.Classes[tc.predictedClass]
				cl.Requires = tc.predictedReqs
				rc.Classes[tc.predictedClass] = cl
			}

			tk = g.reconcile(t, "3buqdlot", 2) // Received -> Triaged -> Queued

			if tc.wantScopeMode != "" && tk.Spec.ScopeMode != tc.wantScopeMode {
				t.Errorf("ScopeMode = %q, want %q", tk.Spec.ScopeMode, tc.wantScopeMode)
			}
			if tc.wantScopeMode == "" && tk.Spec.ScopeMode == string(config.ScopeScoper) {
				t.Errorf("ScopeMode = %q, want non-scoper", tk.Spec.ScopeMode)
			}
			if tc.wantOutcome != "" && tk.Spec.Outcome != tc.wantOutcome {
				t.Errorf("Outcome = %q, want %q", tk.Spec.Outcome, tc.wantOutcome)
			}
			if tc.wantJudge && (tk.Spec.Loop == nil || tk.Spec.Loop.JudgeModel == "") {
				t.Errorf("expected JudgeModel to be set, got Loop=%+v", tk.Spec.Loop)
			}
			if tc.wantTemplate != "" && tk.Spec.Template != tc.wantTemplate {
				t.Errorf("Template = %q, want %q", tk.Spec.Template, tc.wantTemplate)
			}
			if tc.wantBy != "" {
				if tk.Status.Profile == nil || tk.Status.Profile.Requires == nil {
					t.Fatalf("expected Profile.Requires to be set: %+v", tk.Status.Profile)
				}
				if tk.Status.Profile.Requires.By != tc.wantBy {
					t.Errorf("Requires.By = %q, want %q", tk.Status.Profile.Requires.By, tc.wantBy)
				}
				for _, st := range tc.wantStages {
					if !slices.Contains(tk.Status.Profile.Requires.Stages, st) {
						t.Errorf("Requires.Stages = %v, missing %q", tk.Status.Profile.Requires.Stages, st)
					}
				}
			} else if tk.Status.Profile != nil && tk.Status.Profile.Requires != nil && len(tk.Status.Profile.Requires.Stages) > 0 {
				t.Errorf("expected no required stages, got %+v", tk.Status.Profile.Requires)
			}

			comments := eventCommentBodies(g.f, 7)
			if len(tc.wantNarrate) > 0 {
				joined := strings.Join(comments, "\n")
				for _, sub := range tc.wantNarrate {
					if !strings.Contains(joined, sub) {
						t.Errorf("expected narration containing %q, got %q", sub, comments)
					}
				}
			}
			if tc.wantNoNarrate {
				for _, c := range comments {
					if strings.Contains(c, "Files") && strings.Contains(c, "requires") {
						t.Errorf("unexpected files-requires narration: %q", c)
					}
				}
			}
		})
	}

	t.Run("ReviewsOnly task with matching Files leaves ScopeMode and Outcome unchanged", func(t *testing.T) {
		pr := foreignPR()
		g, tk := reviewOutcomeRig(t, pr)
		tk.Spec.Text = "# Review PR\n\n## Files\n- `observability/base/loggen/demo-vmrule.yaml`\n"
		if err := g.c.Update(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
		rc := &g.r.Cfg.Current().Repositories[0]
		rc.Classes["alert-rules"] = alertRulesClass

		tk = g.reconcile(t, tk.Name, 2) // Received -> Triaged -> Queued
		if tk.Spec.ScopeMode == string(config.ScopeScoper) {
			t.Errorf("ScopeMode = %q, want not scoper", tk.Spec.ScopeMode)
		}
		if tk.Spec.Outcome != config.OutcomeReview {
			t.Errorf("Outcome = %q, want %q", tk.Spec.Outcome, config.OutcomeReview)
		}
	})
}

func TestRequiresAgreement(t *testing.T) {
	cases := []struct {
		name         string
		triageStages []string
		diffStages   []string
		wantResult   string
		wantOK       bool
	}{
		{name: "both empty", wantResult: "", wantOK: false},
		{name: "single stage agrees", triageStages: []string{"plan"}, diffStages: []string{"plan"}, wantResult: "agree", wantOK: true},
		{name: "multiple stages agree in any order", triageStages: []string{"plan", "review"}, diffStages: []string{"review", "plan"}, wantResult: "agree", wantOK: true},
		{name: "triage empty and diff requires plan", triageStages: nil, diffStages: []string{"plan"}, wantResult: "diff_only", wantOK: true},
		{name: "diff adds stage beyond triage", triageStages: []string{"plan"}, diffStages: []string{"plan", "review"}, wantResult: "diff_only", wantOK: true},
		{name: "triage required stage and diff matched none", triageStages: []string{"plan"}, diffStages: nil, wantResult: "text_only", wantOK: true},
		{name: "triage required superset of diff", triageStages: []string{"plan", "review"}, diffStages: []string{"plan"}, wantResult: "text_only", wantOK: true},
		{name: "non-subset overlap favours diff_only", triageStages: []string{"plan"}, diffStages: []string{"tests"}, wantResult: "diff_only", wantOK: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := requiresAgreement(tc.triageStages, tc.diffStages)
			if got != tc.wantResult || ok != tc.wantOK {
				t.Errorf("requiresAgreement(%v, %v) = (%q, %v), want (%q, %v)",
					tc.triageStages, tc.diffStages, got, ok, tc.wantResult, tc.wantOK)
			}
		})
	}
}

func TestLateDiffRecordsRequiresAgreementCounter(t *testing.T) {
	cases := []struct {
		name       string
		text       string
		diffPath   string
		withScoper bool
		wantMetric string
	}{
		{
			name:       "agree when Files and diff match plan class",
			text:       "# Rule\n\n## Files\n- `observability/x.yaml`\n\n## Acceptance check\n`task check` passes.",
			diffPath:   "observability/x.yaml",
			withScoper: true,
			wantMetric: "requires_agreement agree",
		},
		{
			name:       "diff_only when no Files and diff matches plan class",
			text:       "# Rule\n\n## Acceptance check\n`task check` passes.",
			diffPath:   "observability/x.yaml",
			wantMetric: "requires_agreement diff_only",
		},
		{
			name:       "text_only when Files matches plan class and diff matches none",
			text:       "# Rule\n\n## Files\n- `observability/x.yaml`\n\n## Acceptance check\n`task check` passes.",
			diffPath:   "docs/readme.md",
			withScoper: true,
			wantMetric: "requires_agreement text_only",
		},
		{
			name:       "neither side required a stage records nothing",
			text:       "# Docs\n\n## Acceptance check\n`task check` passes.",
			diffPath:   "docs/readme.md",
			wantMetric: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := issueTask("3buqdlot", 7, tc.text)
			g := shippedRig(t, tk)
			rc := &g.r.Cfg.Current().Repositories[0]
			rc.Workflow.Default = config.WorkflowStandard
			rc.Workflow.PlanGate = "auto"
			rc.Classes["alert-rules"] = config.Class{
				Shadow:       true,
				AllowedFiles: []string{`^observability/.+\.ya?ml$`},
				Requires:     []string{"plan"},
			}

			tk = g.reconcile(t, "3buqdlot", 3) // Received -> Triaged -> Queued -> Scoper or Implementing
			implIdx := 0
			if tc.withScoper {
				endScoperReady(g, t, tk, rid(0), nil)
				g.reconcile(t, "3buqdlot", 1) // Queued -> Implementing
				implIdx = 1
			}
			head := strings.Repeat("e", 40)
			g.f.SetBranch("agent/3buqdlot", 12)
			g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", State: "OPEN", HeadSHA: head})
			g.f.SetFileStats(forge.FileStat{Path: tc.diffPath, Additions: 1})
			g.runs.set(rid(implIdx), "Succeeded")
			g.log.end(rid(implIdx), "Succeeded", "agent_finished")

			g.reconcile(t, "3buqdlot", 2)

			agreementMetrics := func() []string {
				var out []string
				for _, m := range g.metrics.recorded {
					if strings.HasPrefix(m, "requires_agreement ") {
						out = append(out, m)
					}
				}
				return out
			}
			got := agreementMetrics()
			if tc.wantMetric == "" {
				if len(got) != 0 {
					t.Fatalf("expected no requires_agreement metric, got %v", got)
				}
			} else if !slices.Equal(got, []string{tc.wantMetric}) {
				t.Fatalf("requires_agreement metrics = %v, want [%q]", got, tc.wantMetric)
			}

			// Second reconcile after DiffChecked does not increment again.
			_ = g.reconcile(t, "3buqdlot", 1)
			if after := agreementMetrics(); !slices.Equal(after, got) {
				t.Fatalf("requires_agreement incremented on second reconcile: before=%v after=%v", got, after)
			}
		})
	}
}
