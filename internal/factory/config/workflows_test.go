// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// noTemplates is good without its templates block: a Factory that names no template, profile or
// loops row, which the shipped workflows fill.
var noTemplates = strings.Replace(good, `templates:
  solo: {roles: [implementer]}
  pair: {roles: [implementer, reviewer], maxReviewRounds: 2}
  investigate: {roles: [triager]}  # R38: proposes a public issue text, never writes
`, "", 1)

func mustParse(t *testing.T, raw string) *Config {
	t.Helper()
	c, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestShippedWorkflowsFillAnEmptyFactory(t *testing.T) {
	if noTemplates == good {
		t.Fatal("the edit did not apply")
	}
	c := mustParse(t, noTemplates)
	for _, n := range []string{"quick", "standard", "careful", "none"} {
		if _, ok := c.HarnessProfiles[n]; !ok {
			t.Fatalf("workflow %s is not shipped", n)
		}
	}
	if got := c.Templates["solo"].Roles; !slices.Equal(got, []string{"implementer"}) {
		t.Fatalf("solo roles = %v", got)
	}
	if p := c.Templates["pair"]; !slices.Equal(p.Roles, []string{"implementer", "reviewer"}) || p.MaxReviewRounds != 2 {
		t.Fatalf("pair = %+v", p)
	}
	if got := c.Templates["investigate"].Roles; !slices.Equal(got, []string{"triager"}) {
		t.Fatalf("investigate roles = %v", got)
	}
	if p := c.HarnessProfiles["careful"]; p.Budget != "frontier" || len(p.Stages) != 4 || p.Description == "" {
		t.Fatalf("careful = %+v", p)
	}
	if p := c.HarnessProfiles["none"]; !reflect.DeepEqual(p, HarnessProfile{Template: TemplateNone}) {
		t.Fatalf("none = %+v", p)
	}
	if c.ScopeFor("careful") != ScopeScoper || c.LoopFor("careful") == nil || c.LoopFor("careful").JudgeModel != "tier-light" || !c.SearchFor("careful") {
		t.Fatal("the careful row is not the shipped one")
	}
	if c.ScopeFor("default") != ScopeOff || c.LoopFor("docs") == nil || *c.LoopFor("docs") != (LoopPolicy{DefaultStallSteps, DefaultContinuations, ""}) {
		t.Fatalf("the shipped default row: scope=%s loop=%+v", c.ScopeFor("default"), c.LoopFor("docs"))
	}
	for _, p := range c.HarnessProfiles {
		if len(p.Description) > MaxDescription {
			t.Fatalf("description over %d bytes: %q", MaxDescription, p.Description)
		}
	}
}

// An entry that writes stages, template, tier, loop or checks is complete: nothing is merged into it, nor into
// a loops row that names more than models.
func TestACompleteEntryIsKeptAsWritten(t *testing.T) {
	c := mustParse(t, strings.Replace(noTemplates, "caps:", `workflows: {standard: {template: solo, checks: true}}
loops: {careful: {scope: steering}}
templates: {solo: {roles: [implementer, reviewer], maxReviewRounds: 2}}
caps:`, 1))
	if p := c.HarnessProfiles["standard"]; p.Template != "solo" || !p.EffectiveChecks() || p.Description != "" {
		t.Fatalf("the platform's standard was touched: %+v", p)
	}
	if c.ScopeFor("careful") != ScopeSteering || c.Loops["careful"].Judge != "" || c.LoopFor("careful").JudgeModel != "" || c.SearchFor("careful") || c.Loops["careful"].Split != nil {
		t.Fatal("the platform's careful row was merged with the shipped one")
	}
	if got := c.Templates["solo"].Roles; len(got) != 2 {
		t.Fatalf("the platform's solo was replaced: %v", got)
	}
}

// A platform's own careful profile that names no loop keeps the shipped careful row out: the row
// would be a loops key nothing names, which validateLoops refuses.
func TestShippedCarefulRowFollowsTheProfile(t *testing.T) {
	c := mustParse(t, strings.Replace(noTemplates, "caps:", "workflows: {careful: {template: pair}}\ncaps:", 1))
	if _, ok := c.Loops["careful"]; ok {
		t.Fatalf("the shipped careful row was added beside the platform's careful: %+v", c.Loops["careful"])
	}
}

// The shipped careful workflow offers a split only where one can run: a split's family cap is in
// USD, so it needs a meter with prices and runs that carry a gateway identity.
func TestShippedCarefulSplitNeedsAMeter(t *testing.T) {
	if s := mustParse(t, noTemplates).SplitFor("Smana/cloud-native-ref", "review", WorkflowCareful); s != nil {
		t.Fatalf("a factory without prices or a gateway identity was shipped a split: %+v", s)
	}
	withPrices := strings.Replace(noTemplates, "  logsURL:",
		"  prices: {agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40}}\n  logsURL:", 1)
	s := mustParse(t, withPrices+gatewayIdentity).SplitFor("Smana/cloud-native-ref", "review", WorkflowCareful)
	if s == nil || s.MaxChildren != 4 || s.ChildTier != "standard" {
		t.Fatalf("careful split = %+v", s)
	}
}

func TestTrioIsOptional(t *testing.T) {
	c := mustParse(t, noTemplates)
	if _, ok := c.Templates["trio"]; ok {
		t.Fatal("trio is shipped")
	}
}

// removedIn reports whether err refuses path as removed and points to the upgrade notes.
func removedIn(err error, want string) bool {
	return err != nil && strings.Contains(err.Error(), want) && strings.Contains(err.Error(), "https://maku.build/docs/operate/upgrading/")
}

// WF9, WF13: each setting release N warned about is refused, naming what to write instead. So is a
// leftover coordination block, mode: off and an empty block included.
func TestRemovedSettingsRefused(t *testing.T) {
	const coordination = "coordination was removed: a project groups the issues of one feature across repositories. " +
		"Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)"
	for y, want := range map[string]string{
		"coordination: {mode: off}\n":                         coordination,
		"coordination: {mode: plan}\n":                        coordination,
		"coordination: {}\n":                                  coordination,
		"coordination:\n":                                     coordination,
		"templates: {trio: {roles: [implementer]}}\n":         "templates.trio: removed",
		"triage: {classifierURL: \"http://c7\"}\n":            "triage.classifierURL: removed",
		"defaults: {template: solo}\n":                        "defaults.template: removed",
		"defaults: {tier: standard}\n":                        "defaults.tier: removed",
		"harnessProfiles: {a: {template: pair}}\n":            "harnessProfiles: renamed workflows",
		"workflows: {a: {template: pair, testFirst: true}}\n": "workflows.a.testFirst: removed",
	} {
		raw := strings.NewReplacer("defaults: {dataClass: public, predictedClass: review}\n", "", "triage: {controlPercent: 10}\n", "").Replace(clean)
		if _, err := Parse([]byte(raw + y)); !removedIn(err, want) {
			t.Errorf("%s: got %v", y, err)
		}
		if err := CheckShape([]byte(raw + y)); !removedIn(err, want) {
			t.Errorf("CheckShape %s: got %v", y, err)
		}
	}
}

// clean is noTemplates as release N+1 accepts it: the fixture writes no removed setting.
var clean = noTemplates

// A file without the removed settings, its profiles under workflows, loads with no warning about
// them: the shipped workflows and a row named by a workflow or default are kept.
func TestWorkflowsLoad(t *testing.T) {
	c := mustParse(t, clean+`workflows: {mine: {template: pair, loop: mine}}
loops: {default: {scope: "off"}, mine: {scope: scoper}, careful: {scope: scoper}}
`)
	if _, ok := c.HarnessProfiles["mine"]; !ok {
		t.Fatal("workflows is not read")
	}
	for _, w := range c.Warnings {
		if strings.Contains(w, "(WF13)") {
			t.Errorf("warned: %s", w)
		}
	}
}

// WF10, stage B: a loops row is named default or a workflow; a class row is refused.
func TestLoopsKeyedByWorkflow(t *testing.T) {
	_, err := Parse([]byte(clean + "loops: {docs: {scope: scoper}}\n"))
	if err == nil || !strings.Contains(err.Error(), "loops.docs: a row is named default or a workflow") {
		t.Fatalf("got %v", err)
	}
}

// repoWith is clean with y added to its one repository's entry.
func repoWith(y string) string {
	return strings.Replace(clean, "    triggerLabel: factory/ready\n", "    triggerLabel: factory/ready\n    "+y+"\n", 1)
}

func TestRepositoryDefaultWorkflow(t *testing.T) {
	if got := (&Repository{}).DefaultWorkflow(); got != "standard" {
		t.Fatalf("got %q", got)
	}
	c := mustParse(t, repoWith("workflow: {default: careful}"))
	if got := c.Repos()[0].DefaultWorkflow(); got != "careful" {
		t.Fatalf("got %q", got)
	}
}

func TestRepositoryWorkflowProblems(t *testing.T) {
	for y, want := range map[string]string{
		"workflow: {default: nope}":   `workflow.default "nope" is not a workflow`,
		"workflow: {default: none}":   "workflow.default: none is for adopted pull requests",
		"workflow: {testFirst: true}": "workflow.testFirst needs merge.contractCheck",
	} {
		if _, err := Parse([]byte(repoWith(y))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", y, err)
		}
	}
}

func TestScheduleWorkflowDefaultsToQuick(t *testing.T) {
	c := mustParse(t, repoWith(`schedules: [{name: s, cron: "0 7 * * *", text: x}, {name: t, cron: "0 8 * * *", text: z, workflow: careful}]`))
	if got := c.Repos()[0].Schedules[0].WorkflowOr(); got != "quick" {
		t.Fatalf("got %q", got)
	}
	if got := c.Repos()[0].Schedules[1].WorkflowOr(); got != "careful" {
		t.Fatalf("got %q", got)
	}
	if _, err := Parse([]byte(repoWith(`schedules: [{name: s, cron: "0 7 * * *", text: x, workflow: nope}]`))); err == nil ||
		!strings.Contains(err.Error(), `workflow "nope" is not a workflow`) {
		t.Fatalf("an unknown schedule workflow: got %v", err)
	}
}

// WF7: escalation lives on the workflow it steps from, and steps to a defined workflow.
func TestWorkflowEscalation(t *testing.T) {
	c := mustParse(t, clean+"workflows: {standard: {template: pair, escalation: {notConverged: careful}}}\n")
	if e := c.HarnessProfiles["standard"].Escalation; e == nil || e.NotConverged != "careful" {
		t.Fatalf("escalation = %+v", e)
	}
	for y, want := range map[string]string{
		"workflows: {standard: {template: pair, escalation: {notConverged: nope}}}\n": `workflows.standard: escalation notConverged "nope" is not a workflow`,
		"workflows: {standard: {template: pair, escalation: {outOfBudget: none}}}\n":  `workflows.standard: escalation outOfBudget "none" is not a workflow`,
	} {
		if _, err := Parse([]byte(clean + y)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", y, err)
		}
	}
}

func TestTheShippedDefaultRowStopsARunThatCommitsNothing(t *testing.T) {
	c := mustParse(t, noTemplates)
	for _, name := range []string{"quick", "standard"} {
		p, _ := c.Workflow(name)
		lp := c.LoopFor(c.RowFor(name, p))
		if lp == nil || lp.StallSteps != DefaultStallSteps || lp.JudgeModel != "" {
			t.Fatalf("%s: %+v, want the stall rule and no judge", name, lp)
		}
	}
	p, _ := c.Workflow("careful")
	if lp := c.LoopFor(c.RowFor("careful", p)); lp == nil || lp.JudgeModel != DefaultJudge {
		t.Fatalf("careful lost its judge: %+v", lp)
	}
}

func TestAPlatformsDefaultRowIsKeptWhole(t *testing.T) {
	c := mustParse(t, good+`loops:
  default: {scope: "off"}
`)
	if lp := c.LoopFor("default"); lp != nil {
		t.Fatalf("the platform's default row gained a loop: %+v", lp)
	}
}

func TestTheShippedCarefulSplitNeedsNoClassifier(t *testing.T) {
	profiles, _, _ := ShippedWorkflows()
	c := &Config{HarnessProfiles: profiles}
	if s := c.compiledSplit(profiles[WorkflowCareful]); s == nil || !s.AnyTier || s.MaxChildren != 4 {
		t.Fatalf("split = %+v, want anyTier with four parts", s)
	}
}

func TestTheShippedLadder(t *testing.T) {
	c := mustParse(t, noTemplates)
	for from, to := range map[string]string{"quick": "standard", "standard": "careful", "careful": ""} {
		if got := c.StepUpFor(from, "stalled"); got != to {
			t.Errorf("%s steps to %q, want %q", from, got, to)
		}
	}
	if got := (&Repository{}).StepUpMode(); got != "auto" {
		t.Fatalf("default StepUpMode = %q, want auto", got)
	}
	for _, mode := range []string{"auto", "ask", "off"} {
		c := mustParse(t, repoWith("workflow: {stepUp: "+mode+"}"))
		if got := c.Repos()[0].StepUpMode(); got != mode {
			t.Errorf("mode %q: got %q", mode, got)
		}
	}
	if _, err := Parse([]byte(repoWith("workflow: {stepUp: maybe}"))); err == nil || !strings.Contains(err.Error(), `workflow.stepUp "maybe"`) {
		t.Fatalf("invalid repository stepUp: got %v", err)
	}
}

func TestStepUpValidation(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, want string }{
		"itself":  {`workflows: {mine: {template: pair, stepUp: mine}}`, "workflows.mine.stepUp: a workflow never steps up to itself"},
		"unknown": {`workflows: {mine: {template: pair, stepUp: nope}}`, `workflows.mine.stepUp "nope" is not a workflow`},
		"none":    {`workflows: {mine: {template: pair, stepUp: none}}`, `workflows.mine.stepUp "none" is not a workflow`},
		"both":    {`workflows: {mine: {template: pair, stepUp: careful, escalation: {outOfBudget: careful}}}`, "workflows.mine: set stepUp or escalation, not both"},
		"a cycle": {`workflows: {a: {template: pair, stepUp: b}, b: {template: pair, stepUp: a}}`, "workflows.a.stepUp: a and b step up to each other"},
		"cheaper": {`workflows: {mine: {template: pair, tier: frontier, stepUp: quick}}`, "workflows.mine.stepUp: quick has a lower ceiling than mine"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(good + tc.yaml + "\n")); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAPlatformsWorkflowKeepsItsEscalation(t *testing.T) {
	c := mustParse(t, good+`workflows:
  floor: {template: pair, escalation: {outOfBudget: careful}}
`)
	if c.StepUpFor("floor", "budget-run") != "careful" || c.StepUpFor("floor", "not_met") != "" {
		t.Fatal("escalation's groups are no longer read")
	}
}

func TestARepositoryMayLowerTheBudget(t *testing.T) {
	// standard has budget: standard; repository narrows it to light.
	c := mustParse(t, repoWith("workflow: {default: standard, budget: light}"))
	repo := &c.Repos()[0]
	if repo.Workflow.Budget != "light" {
		t.Fatalf("repo.Workflow.Budget = %q, want light", repo.Workflow.Budget)
	}
	if got := c.EffectiveBudgetTier(repo, WorkflowStandard); got != "light" {
		t.Fatalf("EffectiveBudgetTier = %q, want light", got)
	}

	// careful has budget: frontier; repository narrows it to standard.
	c2 := mustParse(t, repoWith("workflow: {default: careful, budget: standard}"))
	if got := c2.EffectiveBudgetTier(&c2.Repos()[0], WorkflowCareful); got != "standard" {
		t.Fatalf("EffectiveBudgetTier(careful) = %q, want standard", got)
	}

	// Equal budget (standard == standard) is also accepted.
	mustParse(t, repoWith("workflow: {default: standard, budget: standard}"))
}

func TestARepositoryMayNotRaiseTheBudget(t *testing.T) {
	// standard has budget: standard; raising to frontier must be refused with standard in the message (WR12).
	_, err := Parse([]byte(repoWith("workflow: {default: standard, budget: frontier}")))
	if err == nil {
		t.Fatal("expected refusal when repository raises budget above workflow's budget")
	}
	if !strings.Contains(err.Error(), "frontier") || !strings.Contains(err.Error(), "standard") {
		t.Fatalf("error = %q, want both requested (frontier) and workflow budget (standard)", err.Error())
	}

	// A custom workflow with budget: light refuses standard with light in the message.
	raw := repoWith("workflow: {default: lean, budget: standard}") + `workflows:
  lean:
    budget: light
    stages:
      - {role: implementer, stall: true}
`
	_, err = Parse([]byte(raw))
	if err == nil {
		t.Fatal("expected refusal when repository raises budget from light to standard")
	}
	if !strings.Contains(err.Error(), "light") {
		t.Fatalf("error = %q, want workflow's own budget \"light\" in message", err.Error())
	}
}

func TestARepositoryMayNotRemoveAStage(t *testing.T) {
	// Removing or replacing stages via stages / removeStages on Repository.spec.workflow is refused (WR12).
	for _, y := range []string{
		"workflow: {stages: [{role: implementer}]}",
		"workflow: {removeStages: [reviewer]}",
	} {
		if _, err := Parse([]byte(repoWith(y))); err == nil || !strings.Contains(err.Error(), "may not remove or reorder") {
			t.Fatalf("%s: got %v, want WR12 stage removal refusal", y, err)
		}
	}
}

func TestRepositoryWorkflowSmall(t *testing.T) {
	// Defaults when unset.
	var nilRepo *Repository
	if nilRepo.SmallMode() != SmallModeShadow || nilRepo.SmallMaxFiles() != DefaultSmallMaxFiles ||
		nilRepo.SmallMaxLines() != DefaultSmallMaxLines {
		t.Fatalf("unexpected defaults on nil repo: mode=%q files=%d lines=%d",
			nilRepo.SmallMode(), nilRepo.SmallMaxFiles(), nilRepo.SmallMaxLines())
	}

	// Valid modes including YAML 1.1 unquoted off.
	for _, mode := range []string{"off", "shadow"} {
		c := mustParse(t, repoWith("workflow: {small: {mode: "+mode+", maxFiles: 5, maxLines: 100}}"))
		r := c.Repos()[0]
		if r.SmallMode() != mode || r.SmallMaxFiles() != 5 || r.SmallMaxLines() != 100 {
			t.Fatalf("mode %q: got mode=%q files=%d lines=%d", mode, r.SmallMode(), r.SmallMaxFiles(), r.SmallMaxLines())
		}
	}

	for name, tc := range map[string]struct{ block, want string }{
		"bad mode":      {"workflow: {small: {mode: maybe}}", `workflow.small.mode "maybe"`},
		"files too low": {"workflow: {small: {maxFiles: -1}}", "workflow.small.maxFiles -1 must be 1..10"},
		"files too big": {"workflow: {small: {maxFiles: 11}}", "workflow.small.maxFiles 11 must be 1..10"},
		"lines too low": {"workflow: {small: {maxLines: -1}}", "workflow.small.maxLines -1 must be 1..500"},
		"lines too big": {"workflow: {small: {maxLines: 501}}", "workflow.small.maxLines 501 must be 1..500"},
		"unknown field": {"workflow: {small: {nope: 1}}", `unknown field "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(repoWith(tc.block))); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// A step never lowers a task's tier, except to the cap its repository set.
func TestATasksTierUnderAWorkflow(t *testing.T) {
	c := &Config{HarnessProfiles: map[string]HarnessProfile{"quick": {Budget: "light"}, "careful": {Budget: "frontier"}}}
	for _, tc := range []struct{ cap, workflow, current, want string }{
		{"", "careful", "standard", "frontier"},
		{"", "careful", "", "frontier"},
		{"", "quick", "standard", "standard"},
		{"light", "careful", "standard", "light"},
		{"standard", "careful", "light", "standard"},
	} {
		r := &Repository{Workflow: RepositoryWorkflow{Budget: tc.cap}}
		if got := c.TaskTier(r, tc.workflow, tc.current); got != tc.want {
			t.Errorf("cap %q, %s from %q: %q, want %q", tc.cap, tc.workflow, tc.current, got, tc.want)
		}
	}
}

// A setting that would do nothing is refused at load, with what to use instead.
func TestASettingThatDoesNothingIsRefused(t *testing.T) {
	stages := func(list string) string {
		return "\nworkflows:\n  w: {budget: standard, stages: [" + list + "]}\n"
	}
	const plain = "{role: implementer}, {role: reviewer, maxRounds: 2}"
	onW := repoWith("workflow: {default: w}")
	for name, tc := range map[string]struct{ raw, want string }{
		"gate always": {onW + stages("{role: scoper, gate: {when: always}}, "+plain),
			"gate.when always is not supported yet: use the plan-first label, or gate: {when: plan-first}"},
		"small live": {repoWith("workflow: {small: {mode: live}}"),
			"workflow.small.mode live is not supported yet: use shadow or off"},
		"an allowed stage": {onW + stages("{role: scoper, allowed: true}, "+plain),
			"stages[0] (scoper): allowed is not supported yet: define a workflow with the stage and choose it with workflow.default"},
		"addStages": {repoWith("workflow: {default: w, addStages: [reviewer]}") + stages(plain),
			"workflow.addStages is not supported yet: define a workflow with the stages and choose it with workflow.default"},
		"a tester with no contract check": {onW + stages("{role: tester}, "+plain),
			"workflow w always runs the tester: set merge.contractCheck, or every task would end contract_check_unset"},
		"a schedule's tester with no contract check": {repoWith("schedules: [{name: weekly, cron: \"0 6 * * 1\", class: docs, workflow: w, text: Tidy.}]") +
			stages("{role: tester}, "+plain), "workflow w always runs the tester: set merge.contractCheck"},
		"a loops row beside stages": {onW + stages(plain) + "loops:\n  w: {judge: tier-light, tests: true, stallSteps: 10}\n",
			"loops.w: workflow w is written as stages, so the row's stallSteps, judge, tests are ignored: remove them"},
		"small budget": {repoWith("workflow: {small: {budget: standard}}"),
			"workflow.small.budget is not supported yet: remove it, or cap every task of the repository with workflow.budget"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v\nwant %s", err, tc.want)
			}
		})
	}
}

// What works beside a refused setting still loads.
func TestASettingThatWorksIsNotRefused(t *testing.T) {
	const tdd = "\nworkflows:\n  tdd: {budget: standard, stages: [{role: tester%s}, {role: implementer}, {role: reviewer, maxRounds: 2}]}\n"
	for name, raw := range map[string]string{
		// The shipped loops.default is the base of every other workflow's row, not this workflow's own.
		"a workflow named default, with no loops row": repoWith("workflow: {default: default}") +
			"\nworkflows:\n  default: {budget: standard, stages: [{role: implementer}, {role: reviewer, maxRounds: 2}]}\n",
		"a tester in a workflow no task of the repository starts on": clean + fmt.Sprintf(tdd, ""),
		"a tester where the repository asks for it":                  repoWith("workflow: {default: tdd}") + fmt.Sprintf(tdd, ", when: repository.testFirst"),
		"a row of models beside stages": clean + gatewayIdentity +
			"\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\nloops:\n  w: {models: {implementer: {standard: gemini-standard}}}\n",
		"a row another workflow names": clean + "\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\n  old: {template: pair, loop: w}\nloops:\n  w: {stallSteps: 10}\n",
	} {
		t.Run(name, func(t *testing.T) { mustParse(t, raw) })
	}
}

// maku workflow dry-run accepts no definition the factory would refuse at load.
func TestACandidateIsRefusedWhatTheLoaderRefuses(t *testing.T) {
	const stages = "\nworkflows:\n  w: {budget: standard, stages: [{role: implementer}]}\n  old: {template: pair}\nloops:\n  old: {stallSteps: 10}\n"
	c := mustParse(t, repoWith("workflow: {default: w, budget: standard}")+stages)
	const tester = "{budget: standard, stages: [{role: tester}, {role: implementer}]}"
	for name, tc := range map[string]struct{ workflow, def, want string }{
		"stages beside a loops row":                       {"old", "{budget: standard, stages: [{role: implementer}]}", "loops.old: workflow old is written as stages, so the row's stallSteps are ignored"},
		"a tester on a repository with no contract check": {"w", tester, "workflow w always runs the tester: set merge.contractCheck"},
		"a budget below a repository's":                   {"w", "{budget: light, stages: [{role: implementer}]}", `workflow.budget "standard" exceeds workflow w budget "light"`},
		"a tester no repository's tasks start on":         {"new", tester, ""},
		"a tester where the repository asks for it":       {"w", "{budget: standard, stages: [{role: tester, when: repository.testFirst}, {role: implementer}]}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.CompileCandidate(tc.workflow, []byte(tc.def))
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v\nwant %s", err, tc.want)
			}
			// The caller may not read that repository: the refusal never names it.
			if strings.Contains(err.Error(), c.Repositories[0].Name) {
				t.Fatalf("the refusal names a repository: %v", err)
			}
		})
	}
}

// A refused definition says what the loader says of the same entry, word for word: what is tried is what loads.
func TestACandidateIsRefusedInTheLoadersWords(t *testing.T) {
	for name, tc := range map[string]struct{ base, workflow, entry string }{
		"a model that is no alias":     {metered, "careful", "{models: {reviewer: gpt-9}}"},
		"a model with no price":        {metered, "careful", "{models: {reviewer: mistral-standard}}"},
		"a model with no gateway":      {priced, "careful", "{models: {reviewer: tier-light}}"},
		"the implementer's model":      {metered, "standard", "{models: {implementer: tier-light}}"},
		"an effort that is none":       {metered, "careful", "{effort: {reviewer: max}}"},
		"a judge with no price":        {metered, "careful", "{overrides: {implementer: {judge: mistral-light}}}"},
		"too many rounds":              {metered, "careful", "{overrides: {reviewer: {maxRounds: 9}}}"},
		"a step-up to no workflow":     {metered, "quick", "{stepUp: deep}"},
		"a step-up that comes back":    {metered, "careful", "{stepUp: standard}"},
		"a budget another steps up to": {metered, "standard", "{budget: light}"},
		"a description too long":       {metered, "quick", "{description: " + strings.Repeat("long ", 30) + "}"},
		"a split with no meter":        {clean, "mine", "{budget: standard, stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer}]}"},
	} {
		t.Run(name, func(t *testing.T) {
			c := mustParse(t, tc.base)
			_, loaded := Parse([]byte(tc.base + "workflows: {" + tc.workflow + ": " + tc.entry + "}\n"))
			if loaded == nil {
				t.Fatal("the loader takes it")
			}
			_, err := c.CompileCandidate(tc.workflow, []byte(tc.entry))
			if want := strings.TrimPrefix(loaded.Error(), "config: "); err == nil || err.Error() != want {
				t.Fatalf("got  %v\nwant %s", err, want)
			}
		})
	}
}
