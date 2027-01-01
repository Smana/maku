// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"reflect"
	"slices"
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

// stage is p's stage for role, for a test to change.
func stage(p *HarnessProfile, role string) *StageDef {
	return &p.Stages[slices.IndexFunc(p.Stages, func(s StageDef) bool { return s.Role == role })]
}

// WS1: an override changes one setting of one stage of a shipped workflow, and keeps every other.
func TestAnOverrideChangesOneSetting(t *testing.T) {
	for name, tc := range map[string]struct {
		workflow, overrides string
		change              func(*HarnessProfile)
	}{
		"no judge":         {"careful", "{implementer: {judge: none}}", func(p *HarnessProfile) { stage(p, "implementer").Judge = "" }},
		"another judge":    {"careful", "{implementer: {judge: tier-standard}}", func(p *HarnessProfile) { stage(p, "implementer").Judge = "tier-standard" }},
		"a judge's rounds": {"careful", "{implementer: {maxRounds: 1}}", func(p *HarnessProfile) { stage(p, "implementer").MaxRounds = 1 }},
		"no checks":        {"careful", "{implementer: {checks: false}}", func(p *HarnessProfile) { stage(p, "implementer").Checks = new(bool) }},
		"no search":        {"careful", "{implementer: {search: false}}", func(p *HarnessProfile) { stage(p, "implementer").Search = false }},
		"no stall rule":    {"quick", "{implementer: {stall: false}}", func(p *HarnessProfile) { stage(p, "implementer").Stall = false }},
		"review rounds":    {"standard", "{reviewer: {maxRounds: 3}}", func(p *HarnessProfile) { stage(p, "reviewer").MaxRounds = 3 }},
		"no second round":  {"standard", "{reviewer: {maxRounds: 0}}", func(p *HarnessProfile) { stage(p, "reviewer").MaxRounds = 0 }},
		"fewer parts":      {"careful", "{scoper: {split: {maxParts: 2}}}", func(p *HarnessProfile) { stage(p, "scoper").Split = &SplitDef{MaxParts: 2} }},
		"never split":      {"careful", "{scoper: {split: {maxParts: 1}}}", func(p *HarnessProfile) { stage(p, "scoper").Split = nil }},
		"three stages": {"careful", "{implementer: {judge: none}, reviewer: {maxRounds: 3}, scoper: {split: {maxParts: 1}}}", func(p *HarnessProfile) {
			stage(p, "implementer").Judge, stage(p, "reviewer").MaxRounds, stage(p, "scoper").Split = "", 3, nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			want := mustParse(t, metered).HarnessProfiles[tc.workflow]
			tc.change(&want)
			if got := mustParse(t, metered+"workflows: {"+tc.workflow+": {overrides: "+tc.overrides+"}}\n").HarnessProfiles[tc.workflow]; !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// An override that names no stage of the workflow, or would change nothing, is refused at load, once, with
// what to write.
func TestAnOverrideIsRefused(t *testing.T) {
	for name, tc := range map[string]struct{ entry, want string }{
		"beside stages":             {"careful: {stages: [{role: implementer}], overrides: {implementer: {judge: none}}}", "workflows.careful: set overrides or stages, not both"},
		"beside a legacy key":       {"careful: {template: pair, overrides: {implementer: {judge: none}}}", "workflows.careful: set overrides or the legacy keys (template, tier, loop, checks), not both"},
		"a platform's workflow":     {"mine: {stages: [{role: implementer}], overrides: {implementer: {judge: none}}}", "workflows.mine.overrides: only quick, standard and careful take it: set the stage's keys in stages"},
		"a stage it lacks":          {"quick: {overrides: {reviewer: {maxRounds: 3}}}", "workflows.quick.overrides.reviewer: quick has no reviewer: to add one, write stages"},
		"another stage's setting":   {"careful: {overrides: {reviewer: {judge: none}}}", "workflows.careful.overrides.reviewer.judge: the reviewer takes maxRounds only"},
		"the scoper's own":          {"careful: {overrides: {scoper: {checks: false}}}", "workflows.careful.overrides.scoper.checks: the scoper takes split only"},
		"the tester":                {"careful: {overrides: {tester: {checks: false}}}", "workflows.careful.overrides.tester.checks: the tester takes no override"},
		"not a judge":               {"careful: {overrides: {implementer: {judge: gpt}}}", `workflows.careful.overrides.implementer.judge "gpt" is none, evidence or one of`},
		"too many parts":            {"careful: {overrides: {scoper: {split: {maxParts: 6}}}}", "workflows.careful.overrides.scoper.split.maxParts must be 1..5, got 6"},
		"no part":                   {"careful: {overrides: {scoper: {split: {maxParts: 0}}}}", "workflows.careful.overrides.scoper.split.maxParts must be 1..5, got 0"},
		"too many review rounds":    {"careful: {overrides: {reviewer: {maxRounds: 6}}}", "workflows.careful.overrides.reviewer.maxRounds must be 0..5, got 6"},
		"no round of the judge":     {"careful: {overrides: {implementer: {maxRounds: 0}}}", "workflows.careful.overrides.implementer.maxRounds must be 1..5, got 0"},
		"rounds without a judge":    {"quick: {overrides: {implementer: {maxRounds: 3}}}", "workflows.quick.overrides.implementer.maxRounds: only a judge starts another round: set judge too"},
		"no stall rule but a judge": {"careful: {overrides: {implementer: {stall: false}}}", "workflows.careful.overrides.implementer.stall: a run with a judge always has the stall rule: set judge to none too"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(metered + "workflows: {" + tc.entry + "}\n"))
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "stages[") {
				t.Fatalf("got %v\nwant %s", err, tc.want)
			}
		})
	}
	// A loops row that replaces the shipped workflow leaves no stage to override.
	_, err := Parse([]byte(metered + "workflows: {careful: {overrides: {implementer: {judge: none}}}}\nloops: {careful: {scope: scoper}}\n"))
	if want := "workflows.careful.overrides: loops.careful replaces the shipped workflow: move the row's keys here and remove it"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v\nwant %s", err, want)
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
		"an override":     "{models: {reviewer: gemini-standard}, overrides: {reviewer: {maxRounds: 1}}}",
	} {
		t.Run(name, func(t *testing.T) {
			p, st, err := c.CompileCandidate(WorkflowCareful, []byte(def))
			if err != nil || !st.Plan || !st.Search || st.Judge != DefaultJudge || p.Models["reviewer"] != "gemini-standard" {
				t.Fatalf("got %+v %+v %v", p, st, err)
			}
		})
	}
	if _, _, err := c.CompileCandidate(WorkflowQuick, []byte("overrides: {reviewer: {maxRounds: 1}}")); err == nil || !strings.Contains(err.Error(), "workflows.quick.overrides.reviewer: quick has no reviewer") {
		t.Fatalf("got %v", err)
	}
	if _, _, err := c.CompileCandidate("mine", []byte("models: {reviewer: gemini-standard}")); err == nil || !strings.Contains(err.Error(), "workflows.mine: stages is empty") {
		t.Fatalf("got %v", err)
	}
}
