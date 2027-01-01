// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/semver"
	"sigs.k8s.io/yaml"
)

// settingLines are workflow name's settings as lines "key value origin".
func settingLines(c *Config, name string) []string {
	var out []string
	for _, s := range c.WorkflowSettings(name) {
		origin := "yours"
		if s.Shipped {
			origin = "shipped"
		}
		out = append(out, fmt.Sprintf("%s %s %s", s.Key, s.Value, origin))
	}
	return out
}

// WS2: every setting of a workflow is listed with where it comes from, the platform's file or the shipped workflow.
func TestWorkflowSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		file, workflow, want string
	}{
		"some keys, an override and a row of models": {`workflows:
  careful:
    models: {scoper: gemini-standard}
    effort: {scoper: low}
    overrides: {implementer: {judge: none}}
loops:
  default: {stallSteps: 90}
  careful: {models: {reviewer: {standard: gemini-standard}, scoper: {standard: gemini-standard}}}
`, WorkflowCareful, `
description Planned first, judged before review. For wide or unclear tasks. shipped
budget frontier shipped
stepUp none shipped
models.scoper gemini-standard yours
effort.scoper low yours
stages scoper, tester, implementer, reviewer shipped
scoper.split.maxParts 4 shipped
scoper.gate.when plan-first shipped
tester.when repository.testFirst shipped
implementer.checks true shipped
implementer.search true shipped
implementer.stall true shipped
implementer.judge none yours
reviewer.maxRounds 2 shipped
loops.default.stallSteps 90 yours
loops.careful.models.reviewer.standard gemini-standard yours`},
		"nothing written": {"", WorkflowQuick, `
description One implementer. For changes a check can verify. shipped
budget standard shipped
stepUp standard shipped
stages implementer shipped
implementer.checks true shipped
implementer.search false shipped
implementer.stall true shipped
implementer.judge none shipped
loops.default.stallSteps 80 shipped`},
		"a workflow of the platform's own": {`workflows:
  mine:
    description: Ours.
    budget: light
    escalation: {outOfBudget: careful}
    stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer, judge: evidence, maxRounds: 3}]
`, "mine", `
description Ours. yours
budget light yours
escalation.outOfBudget careful yours
escalation.notConverged none yours
stages scoper, implementer yours
scoper.split.maxParts 2 yours
scoper.gate.when none yours
implementer.checks true yours
implementer.search false yours
implementer.stall true yours
implementer.judge evidence yours
implementer.maxRounds 3 yours
loops.default.stallSteps 80 shipped`},
		"a row in the shipped workflow's place": {`loops: {careful: {judge: tier-standard, continuations: 0, stallSteps: 60}}
`, WorkflowCareful, `
description Planned first, judged before review. For wide or unclear tasks. shipped
budget frontier shipped
stepUp none shipped
stages tester, implementer, reviewer yours
tester.when repository.testFirst yours
implementer.checks true yours
implementer.search false yours
implementer.stall true yours
implementer.judge tier-standard yours
implementer.maxRounds 0 yours
reviewer.maxRounds 2 yours
loops.careful.stallSteps 60 yours`},
	} {
		t.Run(name, func(t *testing.T) {
			got := settingLines(mustParse(t, metered+tc.file), tc.workflow)
			if want := strings.Split(strings.TrimSpace(tc.want), "\n"); !slices.Equal(got, want) {
				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
	c := mustParse(t, metered+"workflows: {mine: {stages: [{role: implementer}]}, adopted: {template: none}}\n")
	if got := c.WorkflowSettings("nope"); got != nil {
		t.Errorf("an unknown workflow has settings: %v", got)
	}
	if got := c.WorkflowNames(); !slices.Equal(got, []string{"quick", "standard", "careful", "mine"}) {
		t.Errorf("the workflows are %v", got)
	}
}

// A page shows each setting in its stage: a setting says which one, and what it sets there, so no reader takes its key
// apart. The judge is a stage of its own, unless there is none: then that is the implementer's setting. The scoper runs
// as a triager, so a triager's settings are its own.
func TestASettingSaysWhichStageItChanges(t *testing.T) {
	c := mustParse(t, metered+`workflows:
  careful:
    models: {scoper: gemini-standard}
    effort: {reviewer: low, triager: medium}
  standard: {escalation: {outOfBudget: careful}}
  mine: {stages: [{role: scoper}, {role: implementer}]}
loops:
  careful: {models: {reviewer: {standard: gemini-standard}}}
  default: {models: {triager: {standard: gemini-standard}}}
`)
	for name, want := range map[string]string{
		WorkflowCareful: `
description: description
budget: budget
stepUp: stepUp
models.scoper: scoper model
effort.reviewer: reviewer effort
effort.triager: scoper effort
stages: stages
scoper.split.maxParts: scoper split
scoper.gate.when: scoper gate
tester.when: tester when
implementer.checks: implementer checks
implementer.search: implementer search
implementer.stall: implementer stall
implementer.judge: judge judge
implementer.maxRounds: judge maxRounds
reviewer.maxRounds: reviewer maxRounds
loops.default.stallSteps: implementer stallSteps
loops.careful.models.reviewer.standard: reviewer model standard`,
		WorkflowStandard: `
description: description
budget: budget
escalation.outOfBudget: escalation.outOfBudget
escalation.notConverged: escalation.notConverged
stages: stages
implementer.checks: implementer checks
implementer.search: implementer search
implementer.stall: implementer stall
implementer.judge: implementer judge
reviewer.maxRounds: reviewer maxRounds
loops.default.stallSteps: implementer stallSteps`,
		"mine": `
description: description
budget: budget
stepUp: stepUp
stages: stages
scoper.split.maxParts: scoper split
scoper.gate.when: scoper gate
implementer.checks: implementer checks
implementer.search: implementer search
implementer.stall: implementer stall
implementer.judge: implementer judge
loops.default.models.triager.standard: scoper model standard`,
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, s := range c.WorkflowSettings(name) {
				got = append(got, s.Key+": "+strings.Join(strings.Fields(s.Stage+" "+s.Name+" "+s.Tier), " "))
			}
			if want := strings.Split(strings.TrimSpace(want), "\n"); !slices.Equal(got, want) {
				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// The tier each stage's run gets, which names its model when nothing else does.
func TestStageTier(t *testing.T) {
	const own = `roles: {security-reviewer: {capability: read, brief: roles/security-reviewer.md}}
workflows:
  careful: {overrides: {scoper: {split: {maxParts: 1}}}}
  mine: {budget: frontier, stages: [{role: scoper, split: {maxParts: 2}}, {role: tester}, {role: implementer}, {role: security-reviewer}, {role: reviewer}]}
  small: {budget: light, stages: [{role: implementer}, {role: reviewer}]}
`
	for name, tc := range map[string]struct {
		file, workflow string
		want           map[string]string
	}{
		"the reviewer runs where the implementer did not": {"", WorkflowStandard, map[string]string{"implementer": "standard", "reviewer": "frontier"}},
		"and so does a role of the platform's own": {own, "mine", map[string]string{
			"scoper": "frontier", "tester": "frontier", "implementer": "frontier", "security-reviewer": "standard", "reviewer": "standard"}},
		"a scoper that never splits runs at planTier": {own, WorkflowCareful, map[string]string{"scoper": "light", "implementer": "frontier"}},
		"or at the one the factory sets":              {own + "scoper: {planTier: standard}\n", WorkflowCareful, map[string]string{"scoper": "standard"}},
		"a planTier above the task's wins": {`scoper: {planTier: frontier}
workflows: {mine: {stages: [{role: scoper, split: {maxParts: 2}}, {role: implementer}]}}
`, "mine", map[string]string{"scoper": "frontier", "implementer": "standard"}},
		"a task never starts below standard": {own, "small", map[string]string{"implementer": "standard", "reviewer": "frontier"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := mustParse(t, metered+tc.file)
			for role, want := range tc.want {
				if got := c.StageTier(tc.workflow, role); got != want {
					t.Errorf("%s runs at %q, want %q", role, got, want)
				}
			}
		})
	}
}

// The newest entry of shipped_releases.yaml is what this release ships. When it is not, --since would hide the
// change: this says what to add.
func TestTheNewestShippedEntryIsWhatIsShipped(t *testing.T) {
	releases, err := shippedReleases()
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(releases); i++ {
		if a, b := releases[i-1].Version, releases[i].Version; semver.Compare(a, b) >= 0 {
			t.Errorf("%s comes after %s: the oldest comes first", b, a)
		}
	}
	workflows, _, loops := ShippedWorkflows()
	if last := releases[len(releases)-1]; !reflect.DeepEqual(last.Workflows, workflows) || !reflect.DeepEqual(last.Loops, loops) {
		now, err := yaml.Marshal([]shippedRelease{{Version: "vX.Y.Z", Workflows: workflows, Loops: loops}})
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf(`ShippedWorkflows() differs from the entry for %s in shipped_releases.yaml.
If that release is tagged, add this entry at the end, vX.Y.Z being the next release. If it is not tagged yet,
change its entry instead.

%s`, last.Version, now)
	}
}

// WS2: --since names each setting taken from a shipped workflow that a later release changed, and no other.
func TestChangesSinceARelease(t *testing.T) {
	now, _, loops := ShippedWorkflows()
	// was is the shipped set with one workflow changed.
	was := func(name string, change func(*HarnessProfile)) map[string]HarnessProfile {
		out := maps.Clone(now)
		p := out[name]
		p.Stages = slices.Clone(p.Stages)
		change(&p)
		out[name] = p
		return out
	}
	steps := int32(60)
	releases := []shippedRelease{
		{Version: "v0.67.0", Workflows: was(WorkflowCareful, func(p *HarnessProfile) { stage(p, "implementer").Judge = ""; p.Budget = "standard" }),
			Loops: map[string]Loop{"default": {StallSteps: &steps}}},
		{Version: "v0.68.0", Workflows: was(WorkflowCareful, func(p *HarnessProfile) { stage(p, "implementer").Judge = "tier-standard" }), Loops: loops},
		{Version: "v0.70.0", Workflows: now, Loops: loops},
	}
	const judge = "careful implementer.judge none -> evidence v0.70.0"
	for name, tc := range map[string]struct {
		since, file string
		want        []string
	}{
		"nothing written": {"v0.67.0", "", []string{
			"quick loops.default.stallSteps 60 -> 80 v0.68.0",
			"standard loops.default.stallSteps 60 -> 80 v0.68.0",
			"careful budget standard -> frontier v0.68.0",
			judge,
			"careful implementer.maxRounds none -> 2 v0.68.0",
			"careful loops.default.stallSteps 60 -> 80 v0.68.0",
		}},
		"a pre-release of the oldest": {"0.67.0-rc.2", "loops: {default: {stallSteps: 80}}\n", []string{
			"careful budget standard -> frontier v0.68.0",
			judge,
			"careful implementer.maxRounds none -> 2 v0.68.0",
		}},
		"a release between two": {"v0.69.3", "", []string{"careful implementer.judge tier-standard -> evidence v0.70.0"}},
		"a pre-release":         {"v0.70.0-rc.1", "", []string{"careful implementer.judge tier-standard -> evidence v0.70.0"}},
		"the newest":            {"v0.70.0", "", nil},
		"what the platform wrote is its own": {"v0.67.0", `workflows: {careful: {budget: frontier, overrides: {implementer: {judge: evidence, maxRounds: 2}}}}
loops: {default: {stallSteps: 80}}
`, nil},
		"a workflow written whole": {"v0.69.0", "workflows: {careful: {budget: frontier, stages: [{role: implementer}]}}\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			changes, err := mustParse(t, metered+tc.file).changesSince(releases, tc.since)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, ch := range changes {
				got = append(got, fmt.Sprintf("%s %s %s -> %s %s", ch.Workflow, ch.Key, ch.From, ch.To, ch.Release))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
	for since, want := range map[string]string{
		"v0.66.0": "the shipped workflows are recorded from v0.67.0 on, and v0.66.0 is older: use --since v0.67.0",
		"latest":  `"latest" is not a release such as v0.67.0`,
	} {
		if _, err := mustParse(t, metered).changesSince(releases, since); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", since, err, want)
		}
	}
}

// Until v0.67 an entry for a shipped workflow, and any loops row, took the whole workflow's place. --since says what such
// a config gets back at this upgrade, and only the new description to one that changed nothing or wrote a workflow whole.
func TestWhatThisReleaseChanged(t *testing.T) {
	releases, err := shippedReleases()
	if err != nil {
		t.Fatal(err)
	}
	newest := releases[len(releases)-1].Version

	const (
		described = "careful description Scoped first, judged before review. For wide or unclear tasks. -> Planned first, judged before review. For wide or unclear tasks."
		planned   = `careful stages implementer, reviewer -> scoper, tester, implementer, reviewer
careful scoper.split.maxParts none -> 4
careful scoper.gate.when none -> plan-first
careful tester.when none -> repository.testFirst
careful implementer.search false -> true
careful implementer.judge none -> evidence
careful implementer.maxRounds none -> 2`
	)
	for name, tc := range map[string]struct{ file, want string }{
		"nothing written": {"", described},
		"only a model of careful": {"workflows: {careful: {models: {reviewer: tier-frontier}}}\n", `careful description none -> Planned first, judged before review. For wide or unclear tasks.
careful budget standard -> frontier
` + planned},
		"only an effort of standard": {"workflows: {standard: {effort: {reviewer: medium}}}\n", `standard description none -> An implementer and a reviewer. The default.
standard stepUp none -> careful
` + described},
		"a loops row with only models": {"loops: {careful: {models: {reviewer: {standard: gemini-standard}}}}\n", described + `
careful stages tester, implementer, reviewer -> scoper, tester, implementer, reviewer
careful scoper.split.maxParts none -> 4
careful scoper.gate.when none -> plan-first
careful implementer.search false -> true
careful implementer.judge none -> evidence
careful implementer.maxRounds none -> 2`},
		"default's loops row with only models": {"loops: {default: {models: {reviewer: {standard: gemini-standard}}}}\n", `quick implementer.stall false -> true
quick loops.default.stallSteps none -> 80
standard implementer.stall false -> true
standard loops.default.stallSteps none -> 80
` + described + `
careful stages implementer, reviewer -> scoper, tester, implementer, reviewer
careful scoper.split.maxParts none -> 4
careful scoper.gate.when none -> plan-first
careful tester.when none -> repository.testFirst
careful implementer.search false -> true
careful implementer.stall false -> true
careful implementer.judge none -> evidence
careful implementer.maxRounds none -> 2
careful loops.default.stallSteps none -> 80`},
		"an override, which v0.67 refuses": {"workflows: {careful: {overrides: {reviewer: {maxRounds: 1}}}}\n", described},
		"a workflow written whole":         {"workflows: {careful: {budget: frontier, description: Mine, stages: [{role: implementer}]}}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			changes, err := mustParse(t, metered+tc.file).ShippedChanges("v0.67.0")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, ch := range changes {
				got = append(got, fmt.Sprintf("%s %s %s -> %s", ch.Workflow, ch.Key, ch.From, ch.To))
				if ch.Release != newest {
					t.Errorf("%s %s changed in %q, want %q", ch.Workflow, ch.Key, ch.Release, newest)
				}
			}
			if s := strings.Join(got, "\n"); s != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", s, tc.want)
			}
		})
	}
}

// WP2: an upgrade changed a workflow when what the platform writes, over an earlier release, gives the version it had.
func TestUpgradeChanged(t *testing.T) {
	now, _, loops := ShippedWorkflows()
	was := maps.Clone(now)
	p := was[WorkflowCareful]
	p.Budget = "standard"
	was[WorkflowCareful] = p
	releases := []shippedRelease{{Version: "v0.67.0", Workflows: was, Loops: loops}, {Version: "v0.68.0", Workflows: now, Loops: loops}}

	plain := mustParse(t, metered)
	own := "workflows: {careful: {effort: {reviewer: low}}}\n"
	for name, tc := range map[string]struct {
		file, was string
		want      bool
	}{
		"the release did":                    {"", plain.under(releases[0]).WorkflowHash(WorkflowCareful), true},
		"the release did, over their keys":   {own, mustParse(t, metered+own).under(releases[0]).WorkflowHash(WorkflowCareful), true},
		"the platform did":                   {own, plain.WorkflowHash(WorkflowCareful), false},
		"both did":                           {own, plain.under(releases[0]).WorkflowHash(WorkflowCareful), false},
		"a version nobody can explain":       {"", "0123456789ab", false},
		"another workflow changed, not this": {"", plain.under(releases[0]).WorkflowHash(WorkflowQuick), false},
	} {
		if got := mustParse(t, metered+tc.file).upgradeChanged(releases, WorkflowCareful, tc.was); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
