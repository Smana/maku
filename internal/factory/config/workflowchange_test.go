// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// settingValues are workflow name's settings, by key.
func settingValues(c *Config, name string) map[string]string {
	out := map[string]string{}
	for _, s := range c.WorkflowSettings(name) {
		out[s.Key] = s.Value
	}
	return out
}

func changesOf(t *testing.T, raw string) map[string]StageChange {
	t.Helper()
	var out map[string]StageChange
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// WP3: what the page gives to copy is the workflow's entry with only what is not shipped, it loads, and it changes what
// was asked and nothing else.
func TestAChangedWorkflowIsAnEntryToCopy(t *testing.T) {
	whole, err := os.ReadFile("testdata/platform-workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const (
		short = `workflows:
  careful:
    models: {scoper: gemini-standard, reviewer: gemini-standard}
    effort: {scoper: low, reviewer: medium}
`
		// The same with the reviewer on tier-light, as the page's design shows it.
		moved = `workflows:
  careful:
    models: {scoper: gemini-standard, reviewer: tier-light}
    effort: {scoper: low, reviewer: medium}
`
		mine = `workflows:
  mine:
    budget: light
    stages: [{role: implementer, stall: true}, {role: reviewer, maxRounds: 2}]
`
	)
	for name, tc := range map[string]struct {
		written, workflow, changes, want string
		settings                         map[string]string // what differs from before; "" for a setting that is gone
	}{
		"a model, where nothing is written": {"", "careful", `{"reviewer": {"model": "tier-light"}}`, `workflows:
  careful:
    models: {reviewer: tier-light}
`, map[string]string{"models.reviewer": "tier-light"}},
		"a model, beside what is written": {short, "careful", `{"reviewer": {"model": "tier-light"}}`, moved,
			map[string]string{"models.reviewer": "tier-light"}},
		"a model, in a workflow written whole": {string(whole), "careful", `{"reviewer": {"model": "tier-light"}}`, moved,
			map[string]string{"models.reviewer": "tier-light"}},
		"a model removed": {short, "careful", `{"scoper": {"model": ""}}`, `workflows:
  careful:
    models: {reviewer: gemini-standard}
    effort: {scoper: low, reviewer: medium}
`, map[string]string{"models.scoper": ""}},
		"the planner's model under its older name": {"workflows: {careful: {models: {triager: gemini-standard}}}\n", "careful", `{"scoper": {"model": "tier-light"}}`, `workflows:
  careful:
    models: {scoper: tier-light}
`, map[string]string{"models.triager": "", "models.scoper": "tier-light"}},
		"settings of several stages": {"", "careful", `{"scoper": {"split": {"maxParts": 1}}, "implementer": {"search": false}, "judge": {"maxRounds": 3}, "reviewer": {"maxRounds": 1}}`, `workflows:
  careful:
    overrides:
      scoper:
        split: {maxParts: 1}
      implementer: {search: false, maxRounds: 3}
      reviewer: {maxRounds: 1}
`, map[string]string{"scoper.split.maxParts": "1", "implementer.search": "false", "implementer.maxRounds": "3", "reviewer.maxRounds": "1"}},
		"a shipped value": {"workflows: {careful: {overrides: {reviewer: {maxRounds: 3}, implementer: {judge: tier-standard, maxRounds: 3}}}}\n", "careful",
			`{"reviewer": {"maxRounds": 2}, "judge": {"judge": "tier-light", "maxRounds": 2}}`, "workflows:\n  careful: {}\n",
			map[string]string{"reviewer.maxRounds": "2", "implementer.judge": "evidence", "implementer.maxRounds": "2"}},
		"no judge, and so no rounds": {"workflows: {careful: {overrides: {implementer: {judge: tier-light, maxRounds: 3}}}}\n", "careful", `{"judge": {"judge": "none"}}`, `workflows:
  careful:
    overrides:
      implementer: {judge: none}
`, map[string]string{"implementer.judge": "none", "implementer.maxRounds": ""}},
		"a stage back to shipped": {string(whole), "careful", `{"reviewer": {"shipped": true}}`, `workflows:
  careful:
    models: {scoper: gemini-standard}
    effort: {scoper: low}
`, map[string]string{"models.reviewer": "", "effort.reviewer": ""}},
		"the judge back to shipped, and not its implementer": {"workflows: {careful: {overrides: {implementer: {search: false, judge: tier-light, maxRounds: 3}}}}\n", "careful", `{"judge": {"shipped": true}}`, `workflows:
  careful:
    overrides:
      implementer: {search: false}
`, map[string]string{"implementer.judge": "evidence", "implementer.maxRounds": "2"}},
		"the implementer back to shipped, and not its judge": {"workflows: {careful: {overrides: {implementer: {search: false, judge: tier-standard}}}}\n", "careful", `{"implementer": {"shipped": true}}`, `workflows:
  careful:
    overrides:
      implementer: {judge: tier-standard}
`, map[string]string{"implementer.search": "true"}},
		"the judge a platform removed, back with its implementer": {"workflows: {careful: {overrides: {implementer: {judge: none}}}}\n", "careful", `{"implementer": {"shipped": true}}`, "workflows:\n  careful: {}\n",
			map[string]string{"implementer.judge": "evidence", "implementer.maxRounds": "2"}},
		"the other keys a platform wrote": {"workflows: {standard: {description: \"Ours: first\", budget: frontier, stepUp: none}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
  standard:
    description: 'Ours: first'
    budget: frontier
    stepUp: none
    effort: {reviewer: low}
`, map[string]string{"effort.reviewer": "low"}},
		"a description that YAML reads as a switch": {"workflows: {standard: {description: \"Off\"}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
  standard:
    description: "Off"
    effort: {reviewer: low}
`, map[string]string{"effort.reviewer": "low"}},
		"an escalation in the step-up's place": {"workflows: {standard: {escalation: {notConverged: careful}}}\n", "standard", `{"reviewer": {"effort": "low"}}`, `workflows:
  standard:
    escalation: {notConverged: careful}
    effort: {reviewer: low}
`, map[string]string{"effort.reviewer": "low"}},
		"a workflow of the platform's own": {mine, "mine", `{"reviewer": {"model": "tier-light", "maxRounds": 1}}`, `workflows:
  mine:
    budget: light
    stages:
      - {role: implementer, stall: true}
      - {role: reviewer, maxRounds: 1}
    models: {reviewer: tier-light}
`, map[string]string{"reviewer.maxRounds": "1", "models.reviewer": "tier-light"}},
		"a shipped name with other stages": {"workflows: {quick: {budget: light, stages: [{role: implementer}, {role: reviewer, maxRounds: 1}]}}\n", "quick", `{"reviewer": {"maxRounds": 2}}`, `workflows:
  quick:
    budget: light
    stages:
      - {role: implementer}
      - {role: reviewer, maxRounds: 2}
`, map[string]string{"reviewer.maxRounds": "2"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := mustParse(t, metered+tc.written)
			got, err := c.ChangedWorkflow(tc.workflow, changesOf(t, tc.changes))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got\n%swant\n%s", got, tc.want)
			}
			want := settingValues(c, tc.workflow)
			for key, value := range tc.settings {
				if want[key] = value; value == "" {
					delete(want, key)
				}
			}
			if loaded := settingValues(mustParse(t, metered+got), tc.workflow); !maps.Equal(loaded, want) {
				t.Errorf("it loads as %v\nwant %v", loaded, want)
			}
			tried, err := c.CompileCandidate(tc.workflow, []byte(got))
			if err != nil {
				t.Fatal(err)
			}
			if v := settingValues(tried, tc.workflow); !maps.Equal(v, want) {
				t.Errorf("it is tried as %v\nwant %v", v, want)
			}
		})
	}
}

// A change that no entry can say is refused with what to do.
func TestAChangeThatNoEntrySays(t *testing.T) {
	const written = `workflows:
  mine: {budget: light, stages: [{role: implementer}]}
  old: {template: pair}
  quick: {budget: light, stages: [{role: implementer}, {role: reviewer, maxRounds: 1}]}
`
	for name, tc := range map[string]struct{ workflow, changes, want string }{
		"a stage it does not have":     {"mine", `{"reviewer": {"maxRounds": 1}}`, "workflows.mine: it has no reviewer"},
		"the judge of none":            {"none", `{"judge": {"judge": "none"}}`, `"none" is not a workflow`},
		"back, in a workflow of yours": {"mine", `{"implementer": {"shipped": true}}`, "workflows.mine: it has no shipped implementer to go back to"},
		"back, for a stage of yours":   {"quick", `{"reviewer": {"shipped": true}}`, "workflows.quick: it has no shipped reviewer to go back to"},
		"a setting beside a template":  {"old", `{"reviewer": {"maxRounds": 1}}`, "workflows.old: it is in the older form, a template or a loops row: write its stages to change more than a model or an effort"},
		"a judge with no stall rule":   {"careful", `{"implementer": {"stall": false}}`, "workflows.careful: implementer.stall: a run with a judge always has the stall rule: set judge to none too"},
		"rounds with no judge": {"standard", `{"implementer": {"maxRounds": 3}, "reviewer": {"maxRounds": 9}}`,
			"workflows.standard: implementer.maxRounds: only a judge starts another round: set judge too\nworkflows.standard: reviewer.maxRounds must be 0..5, got 9"},
	} {
		t.Run(name, func(t *testing.T) {
			c := mustParse(t, metered+written)
			if got, err := c.ChangedWorkflow(tc.workflow, changesOf(t, tc.changes)); err == nil || err.Error() != tc.want {
				t.Fatalf("got %q, %v\nwant %s", got, err, tc.want)
			}
		})
	}
}

// The page offers the models and the judges that the loader takes, no more and no less.
func TestTheChoicesAreWhatTheLoaderTakes(t *testing.T) {
	own := []string{"agent-default", "tier-light", "tier-standard", "tier-frontier"}
	for name, tc := range map[string]struct {
		base           string
		models, judges []string
	}{
		"one provider has a price": {metered, append(own[:4:4], "gemini-standard"), own},
		"its price is of a light one": {strings.Replace(metered, "gemini-standard: {", "mistral-light: {", 1), append(own[:4:4], "mistral-light"),
			append(own[:4:4], "mistral-light")},
		"private code by default": {strings.Replace(metered, "dataClass: public", "dataClass: internal", 1), own[1:], own},
		"no model gateway":        {priced, []string{}, own},
	} {
		t.Run(name, func(t *testing.T) {
			c := mustParse(t, tc.base)
			if got := c.ModelChoices(); got == nil || !slices.Equal(got, tc.models) {
				t.Errorf("models %q, want %q", got, tc.models)
			}
			if got := c.JudgeChoices(); !slices.Equal(got, tc.judges) {
				t.Errorf("judges %q, want %q", got, tc.judges)
			}
			for _, alias := range append(models(), slices.Sorted(maps.Keys(providerModels()))...) {
				_, err := c.CompileCandidate("careful", []byte("{models: {reviewer: "+alias+"}}"))
				if offered := slices.Contains(c.ModelChoices(), alias); offered != (err == nil) {
					t.Errorf("a reviewer on %s: offered %v, and the loader says %v", alias, offered, err)
				}
				_, err = c.CompileCandidate("careful", []byte("{overrides: {implementer: {judge: "+alias+"}}}"))
				if offered := slices.Contains(c.JudgeChoices(), alias); offered != (err == nil) {
					t.Errorf("a judge on %s: offered %v, and the loader says %v", alias, offered, err)
				}
			}
		})
	}
}

func TestWorkflowModelLabels(t *testing.T) {
	c := mustParse(t, metered)
	for name, tc := range map[string]struct {
		aliases []string
		want    map[string]string
	}{
		"none":    {nil, nil},
		"unknown": {[]string{"", "no-such-model"}, nil},
		"built-in": {[]string{"agent-default", "tier-light", "tier-standard", "tier-frontier"}, map[string]string{
			"agent-default": "coding agent's default",
			"tier-light":    "light tier (fastest)",
			"tier-standard": "standard tier (balanced)",
			"tier-frontier": "frontier tier (most capable)",
		}},
		"provider aliases": {[]string{"gemini-standard", "mistral-light", "kimi-frontier"}, map[string]string{
			"gemini-standard": "gemini-4-neon (public code)",
			"mistral-light":   "mistral-small-2603 (public code)",
			"kimi-frontier":   "k3.1-pro (public code)",
		}},
		"mixed and unknown": {[]string{"agent-default", "gemini-standard", "unknown", "tier-light", "agent-default"}, map[string]string{
			"agent-default":   "coding agent's default",
			"gemini-standard": "gemini-4-neon (public code)",
			"tier-light":      "light tier (fastest)",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			got := c.ModelLabels(tc.aliases...)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("ModelLabels(%q) = %v, want nil", tc.aliases, got)
				}
				return
			}
			if !maps.Equal(got, tc.want) {
				t.Fatalf("ModelLabels(%q) = %v, want %v", tc.aliases, got, tc.want)
			}
		})
	}
}
