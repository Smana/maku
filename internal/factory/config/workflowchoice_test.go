// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestReadWorkflowChoice(t *testing.T) {
	for name, tc := range map[string]struct {
		file string
		want WorkflowChoice
		err  string
	}{
		"no block":      {"factory: aws-0\n", WorkflowChoice{}, ""},
		"an empty one":  {"factory: aws-0\nworkflow: {}\n", WorkflowChoice{}, ""},
		"a choice":      {"factory: aws-0\nworkflow:\n  default: careful\n  planGate: ask\n", WorkflowChoice{Default: "careful", PlanGate: "ask"}, ""},
		"nothing there": {"factory: aws-0\nworkflow:\n", WorkflowChoice{}, "workflow: expected a mapping"},
		"a fault":       {"factory: aws-0\nworkflow: {tier: deep}\n", WorkflowChoice{}, "workflow.tier is not one of default, testFirst, planGate"},
		"said twice":    {"factory: aws-0\nworkflow: {default: quick, default: careful}\n", WorkflowChoice{}, "workflow: "},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ReadWorkflowChoice([]byte(tc.file))
			if got != tc.want || (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("read %+v, %v, want %+v and %q", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestParseWorkflowChoice(t *testing.T) {
	w, err := ParseWorkflowChoice([]byte(`{"default": "careful", "testFirst": false, "planGate": "ask"}`))
	if err != nil {
		t.Fatal(err)
	}
	if w.Default != "careful" || w.TestFirst == nil || *w.TestFirst || w.PlanGate != "ask" {
		t.Fatalf("read %+v", w)
	}
	if w, err := ParseWorkflowChoice([]byte(`{}`)); err != nil || w != (WorkflowChoice{}) {
		t.Fatalf("an empty block: %+v, %v", w, err)
	}
	for name, tc := range map[string]struct{ block, want string }{
		"no mapping":         {`"careful"`, "workflow: expected a mapping"},
		"null":               {`null`, "workflow: expected a mapping"},
		"an unknown key":     {`{"defaults": "careful"}`, "workflow.defaults is not one of default, testFirst, planGate"},
		"a wrong case":       {`{"testfirst": true}`, "workflow.testfirst is not one of default, testFirst, planGate"},
		"a word for a flag":  {`{"testFirst": "yes"}`, "testFirst"},
		"default null":       {`{"default": null}`, "workflow.default must not be null"},
		"default empty":      {`{"default": ""}`, "workflow.default"},
		"default too long":   {`{"default": "` + strings.Repeat("a", 254) + `"}`, "workflow.default"},
		"testFirst null":     {`{"testFirst": null}`, "workflow.testFirst must not be null"},
		"testFirst empty":    {`{"testFirst": ""}`, "testFirst"},
		"planGate null":      {`{"planGate": null}`, "workflow.planGate must not be null"},
		"planGate empty":     {`{"planGate": ""}`, `workflow.planGate "" is not one of ask, auto`},
		"a bad gate":         {`{"planGate": "never"}`, `workflow.planGate "never" is not one of ask, auto`},
		"the budget":         {`{"budget": "light"}`, "workflow.budget is the platform's: set it in the Repository, at spec.workflow.budget"},
		"the step-up":        {`{"default": "careful", "stepUp": "off"}`, "workflow.stepUp is the platform's"},
		"the plan's wait":    {`{"planGateHours": 4}`, "workflow.planGateHours is the platform's"},
		"the small lane":     {`{"small": {"mode": "off"}}`, "workflow.small is the platform's"},
		"stages of its own":  {`{"addStages": ["x"]}`, "workflow.addStages is the platform's"},
		"stages, spelled so": {`{"stages": []}`, "workflow.stages is not one of"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseWorkflowChoice([]byte(tc.block)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// chooser serves two more repositories: Smana/plain, and Smana/tests with a contract check, a budget and
// tests first.
func chooser(t *testing.T) *Config {
	t.Helper()
	tests := strings.Replace(entry("Smana/tests", "Smana"), "    triggerLabel: factory/ready\n", `    triggerLabel: factory/ready
    workflow: {testFirst: true, budget: standard, planGate: auto}
`, 1)
	tests = strings.Replace(tests, "merge: {", "merge: {contractCheck: Test contract, ", 1)
	return mustParse(t, strings.Replace(noTemplates, "repositories:\n", `workflows: {tdd: {budget: standard, stages: [{role: tester}, {role: implementer}]}}
repositories:
`, 1)+entry("Smana/plain", "Smana")+tests)
}

func TestARepositoryChoosesAmongThePlatformsWorkflows(t *testing.T) {
	c := chooser(t)
	for name, tc := range map[string]struct {
		repository string
		choice     WorkflowChoice
		want       string // the effective default, or what the refusal says
		refused    bool
	}{
		"nothing":                        {"Smana/plain", WorkflowChoice{}, "standard", false},
		"a shipped workflow":             {"Smana/plain", WorkflowChoice{Default: "careful"}, "careful", false},
		"one of the platform's own":      {"smana/TESTS", WorkflowChoice{Default: "tdd"}, "tdd", false},
		"one below the budget":           {"Smana/tests", WorkflowChoice{Default: "quick"}, "quick", false},
		"an unknown one":                 {"Smana/plain", WorkflowChoice{Default: "thorough"}, `workflow.default "thorough" is not one of this factory's workflows: careful, quick, standard, tdd`, true},
		"none":                           {"Smana/plain", WorkflowChoice{Default: "none"}, `workflow.default "none" is not one of`, true},
		"tests first without their job":  {"Smana/plain", WorkflowChoice{TestFirst: new(true)}, "workflow.testFirst needs merge.contractCheck, which only the platform sets, in the Repository (spec.merge.contractCheck)", true},
		"a tester without the job":       {"Smana/plain", WorkflowChoice{Default: "tdd"}, "workflow tdd always runs the tester: set merge.contractCheck", true},
		"a repository that is not here":  {"Smana/other", WorkflowChoice{Default: "careful"}, "Smana/other is not served by this factory", true},
		"tests first, turned off by it":  {"Smana/tests", WorkflowChoice{TestFirst: new(false)}, "standard", false},
		"tests first where the job runs": {"Smana/tests", WorkflowChoice{TestFirst: new(true)}, "standard", false},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := c.WithWorkflowChoice(tc.repository, tc.choice)
			switch {
			case tc.refused && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("err = %v, want one naming %q", err, tc.want)
			case !tc.refused && (err != nil || r.DefaultWorkflow() != tc.want):
				t.Fatalf("runs %q (%v), want %q", r.DefaultWorkflow(), err, tc.want)
			}
		})
	}
}

// What the file leaves out is the platform's, and the money always is.
func TestAChoiceKeepsWhatItLeavesOut(t *testing.T) {
	c := chooser(t)
	r, err := c.WithWorkflowChoice("Smana/tests", WorkflowChoice{Default: "careful"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Workflow.TestFirst || r.Workflow.PlanGate != "auto" || r.Workflow.Budget != "standard" {
		t.Fatalf("the platform's settings are gone: %+v", r.Workflow)
	}
	if tier := c.TaskTier(&r, r.DefaultWorkflow(), "standard"); tier != "standard" {
		t.Fatalf("careful runs at the %s budget, want the platform's standard", tier)
	}
	r, err = c.WithWorkflowChoice("Smana/tests", WorkflowChoice{TestFirst: new(false), PlanGate: "ask"})
	if err != nil || r.Workflow.TestFirst || r.Workflow.PlanGate != "ask" || r.DefaultWorkflow() != "standard" {
		t.Fatalf("the choice is not taken: %+v, %v", r.Workflow, err)
	}
	if p := c.RepositoryFor("Smana/tests"); !p.Workflow.TestFirst || p.Workflow.PlanGate != "auto" {
		t.Fatalf("the config itself was written: %+v", p.Workflow)
	}
}

// A repository's own choice is what its tasks run, until the platform stops offering it.
func TestTasksRunTheRepositorysChoice(t *testing.T) {
	c := chooser(t)
	choices := map[string]WorkflowChoice{}
	c.SetWorkflowSource(func(repository string) (WorkflowChoice, bool) {
		w, ok := choices[repository]
		return w, ok
	})
	for _, step := range []struct {
		what   string
		choice WorkflowChoice
		runs   string
		from   string
		tier   string // what one task may spend
	}{
		{"nothing chosen", WorkflowChoice{}, "standard", "", "standard"},
		{"careful", WorkflowChoice{Default: "careful", File: ".github/maku.yaml"}, "careful", ".github/maku.yaml", "frontier"},
		{"only its plans", WorkflowChoice{PlanGate: "auto", File: ".github/maku.yaml"}, "standard", "", "standard"},
		{"a workflow that is gone", WorkflowChoice{Default: "thorough", PlanGate: "auto", File: ".github/maku.yaml"}, "standard", "", "standard"},
	} {
		choices["Smana/plain"] = step.choice
		r := c.RepositoryFor("smana/PLAIN")
		tier := c.TaskTier(r, r.DefaultWorkflow(), "standard")
		if r.DefaultWorkflow() != step.runs || r.Workflow.DefaultFrom != step.from || tier != step.tier {
			t.Fatalf("%s: runs %s from %q at the %s budget, want %s from %q at %s",
				step.what, r.DefaultWorkflow(), r.Workflow.DefaultFrom, tier, step.runs, step.from, step.tier)
		}
		if gate := r.Workflow.PlanGate; (gate == "auto") != (step.what == "only its plans") {
			t.Fatalf("%s: plans are %q", step.what, gate)
		}
		if other := c.RepositoryFor("Smana/tests"); other.DefaultWorkflow() != "standard" || other.Workflow.DefaultFrom != "" {
			t.Fatalf("%s: another repository runs %s", step.what, other.DefaultWorkflow())
		}
	}
	for _, r := range c.Repositories {
		if r.Workflow.Default != "" || r.Workflow.DefaultFrom != "" {
			t.Fatalf("the config itself was written: %+v", r.Workflow)
		}
	}
}
