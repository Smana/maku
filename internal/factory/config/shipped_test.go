// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// metered is a factory that may split and may put a role on gemini-standard: priced runs, each with
// a gateway identity.
var metered = strings.Replace(priced, "  prices: {", "  prices: {gemini-standard: {input: 1.50, cacheRead: 0.15, output: 7.50}, ", 1) + gatewayIdentity

// WS1: a key an entry for a shipped workflow leaves out comes from the shipped one (fault F1).
func TestAnEntryChangesOnlyTheKeysItWrites(t *testing.T) {
	for name, tc := range map[string]struct {
		entry  string
		change func(*HarnessProfile)
	}{
		"no key":      {"careful: {}", func(*HarnessProfile) {}},
		"models":      {"careful: {models: {reviewer: gemini-standard}}", func(p *HarnessProfile) { p.Models = map[string]ModelAlias{"reviewer": "gemini-standard"} }},
		"effort":      {"careful: {effort: {scoper: low}}", func(p *HarnessProfile) { p.Effort = map[string]Effort{"scoper": "low"} }},
		"budget":      {"careful: {budget: standard}", func(p *HarnessProfile) { p.Budget = "standard" }},
		"description": {"careful: {description: Ours.}", func(p *HarnessProfile) { p.Description = "Ours." }},
		"stepUp":      {"quick: {stepUp: careful}", func(p *HarnessProfile) { p.StepUp = WorkflowCareful }},
		"stepUp none": {"standard: {stepUp: none}", func(p *HarnessProfile) { p.StepUp = "" }},
		"escalation, in the step-up's place": {"standard: {escalation: {notConverged: careful}}", func(p *HarnessProfile) {
			p.StepUp, p.Escalation = "", &Escalation{NotConverged: WorkflowCareful}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			workflow, _, _ := strings.Cut(tc.entry, ":")
			want := mustParse(t, metered).HarnessProfiles[workflow]
			tc.change(&want)
			if got := mustParse(t, metered+"workflows: {"+tc.entry+"}\n").HarnessProfiles[workflow]; !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
	if _, err := Parse([]byte(metered + "workflows: {standard: {stepUp: none, escalation: {notConverged: careful}}}\n")); err == nil || !strings.Contains(err.Error(), "workflows.standard: set stepUp or escalation, not both") {
		t.Fatalf("stepUp none beside escalation: got %v", err)
	}
}

// A platform's own careful row still puts the older form in the shipped workflow's place: the entry's keys
// go over that.
func TestAnEntryBesideALoopsRow(t *testing.T) {
	p := mustParse(t, metered+"workflows: {careful: {models: {reviewer: gemini-standard}}}\nloops: {careful: {scope: scoper}}\n").HarnessProfiles[WorkflowCareful]
	if p.Template != "pair" || p.Tier != "frontier" || p.Loop != WorkflowCareful || p.Models["reviewer"] != "gemini-standard" {
		t.Fatalf("got %+v", p)
	}
}

// models and effort merge role by role, and the shipped maps and escalation are not written to or wiped.
func TestMergeWorkflowMergesRoleByRole(t *testing.T) {
	shipped := HarnessProfile{
		Escalation: &Escalation{NotConverged: WorkflowCareful},
		Models:     map[string]ModelAlias{"scoper": "tier-light", "reviewer": "tier-light"},
		Effort:     map[string]Effort{"scoper": "low"},
	}
	got := MergeWorkflow(shipped, HarnessProfile{Models: map[string]ModelAlias{"reviewer": "tier-frontier"}, Effort: map[string]Effort{"reviewer": "medium"}})
	want := HarnessProfile{
		Escalation: shipped.Escalation,
		Models:     map[string]ModelAlias{"scoper": "tier-light", "reviewer": "tier-frontier"},
		Effort:     map[string]Effort{"scoper": "low", "reviewer": "medium"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if shipped.Models["reviewer"] != "tier-light" || len(shipped.Effort) != 1 {
		t.Fatalf("the shipped workflow was changed: %+v", shipped)
	}
}

// The reference platform's 19 lines and the six that change the same settings give the same workflows.
func TestSixLinesCompileToWhatNineteenDo(t *testing.T) {
	whole, err := os.ReadFile("testdata/platform-workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	long, short := mustParse(t, metered+string(whole)), mustParse(t, metered+`workflows:
  standard:
    models: {reviewer: gemini-standard}
    effort: {reviewer: medium}
  careful:
    models: {scoper: gemini-standard, reviewer: gemini-standard}
    effort: {scoper: low, reviewer: medium}
`)
	for _, name := range shippedNames() {
		a, b := long.HarnessProfiles[name], short.HarnessProfiles[name]
		aStages, aTemplate, aErr := long.compile(name, a)
		bStages, bTemplate, bErr := short.compile(name, b)
		if aErr != nil || bErr != nil || !reflect.DeepEqual(aStages, bStages) || !reflect.DeepEqual(aTemplate, bTemplate) {
			t.Errorf("%s: %+v %+v (%v)\n%+v %+v (%v)", name, aStages, aTemplate, aErr, bStages, bTemplate, bErr)
		}
		a.Stages, b.Stages = nil, nil // compared compiled: checks true and unset are the same
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %+v\n%+v", name, a, b)
		}
	}
}

// A budget that makes the shipped step-up impossible is refused with the fix; a step-up the
// platform wrote keeps the plain refusal.
func TestABudgetThatBreaksTheShippedStepUpSaysTheFix(t *testing.T) {
	const fix = "quick steps up to standard, whose budget is now lower: set workflows.quick.budget to light, or workflows.quick.stepUp to none"
	for name, tc := range map[string]struct{ workflows, want string }{
		"the shipped step-up":      {"standard: {budget: light}", fix},
		"beside another key":       {"standard: {budget: light}, quick: {description: Ours.}", fix},
		"the fix, by the budget":   {"standard: {budget: light}, quick: {budget: light}", ""},
		"the fix, by the step-up":  {"standard: {budget: light}, quick: {stepUp: none}", ""},
		"a step-up platform wrote": {"standard: {budget: light}, quick: {stepUp: standard}", "workflows.quick.stepUp: standard has a lower ceiling than quick"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(metered + "workflows: {" + tc.workflows + "}\n"))
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v\nwant %s", err, tc.want)
			}
		})
	}
}

// maku workflow dry-run --file reads a definition as the factory would: a few keys of a shipped
// workflow are enough, and another workflow still needs its stages.
func TestACandidateStartsFromTheShippedWorkflow(t *testing.T) {
	c := mustParse(t, metered)
	for name, def := range map[string]string{
		"the entry alone": "models: {reviewer: gemini-standard}",
		"a document":      "workflows: {careful: {models: {reviewer: gemini-standard}}}",
	} {
		t.Run(name, func(t *testing.T) {
			p, st, err := c.CompileCandidate(WorkflowCareful, []byte(def))
			if err != nil || !st.Plan || !st.Search || st.Judge != DefaultJudge || p.Models["reviewer"] != "gemini-standard" {
				t.Fatalf("got %+v %+v %v", p, st, err)
			}
		})
	}
	if _, _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
		t.Fatalf("got %v", err)
	}
}
