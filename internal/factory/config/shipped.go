// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// shippedNames are the shipped workflows a task may run, from the lightest to the deepest.
func shippedNames() []string { return []string{WorkflowQuick, WorkflowStandard, WorkflowCareful} }

// startsFromShipped is whether e, the entry called name, changes the shipped workflow of that name (WS1) rather
// than being a workflow of its own: it writes none of the keys that make an entry complete.
func startsFromShipped(name string, e HarnessProfile) bool {
	return slices.Contains(shippedNames(), name) &&
		len(e.Stages) == 0 && e.Template == "" && e.Tier == "" && e.Loop == "" && e.Checks == nil
}

// MergeWorkflow is e laid over shipped, the shipped workflow of its name (WS1): each key e writes wins, models and
// effort role by role and overrides setting by setting, and the others are the shipped one's. stepUp none removes the
// shipped step-up, and so does escalation, which is set in its place. Neither argument is changed.
func MergeWorkflow(shipped, e HarnessProfile) HarnessProfile {
	out := shipped
	if e.Description != "" {
		out.Description = e.Description
	}
	if e.Budget != "" {
		out.Budget, out.Tier = e.Budget, ""
	}
	switch {
	case e.StepUp == TemplateNone:
		out.StepUp = ""
	case e.StepUp != "":
		out.StepUp = e.StepUp
	case e.Escalation != nil:
		out.StepUp = ""
	}
	if e.Escalation != nil {
		out.Escalation = e.Escalation
	}
	out.Effort = overlay(shipped.Effort, e.Effort)
	out.Models = overlay(shipped.Models, e.Models)
	out.Stages = slices.Clone(shipped.Stages)
	for i, s := range out.Stages {
		out.Stages[i] = e.Overrides[s.Role].over(s)
	}
	return out
}

// overlay is base with top's keys laid over it, in a map of its own when top has any.
func overlay[V any](base, top map[string]V) map[string]V {
	if len(top) == 0 {
		return base
	}
	out := maps.Clone(base)
	if out == nil {
		out = make(map[string]V)
	}
	maps.Copy(out, top)
	return out
}

// over is s with the settings o changes: judge none removes the judge, and split.maxParts 1 the split.
func (o StageOverride) over(s StageDef) StageDef {
	if o.Checks != nil {
		s.Checks = o.Checks
	}
	if o.Search != nil {
		s.Search = *o.Search
	}
	if o.Stall != nil {
		s.Stall = *o.Stall
	}
	if o.Judge != nil {
		s.Judge = *o.Judge
		if s.Judge == NoJudge {
			s.Judge = ""
		}
	}
	if o.MaxRounds != nil {
		s.MaxRounds = *o.MaxRounds
	}
	if o.Split != nil {
		s.Split = nil
		if o.Split.MaxParts > 1 {
			s.Split = &SplitDef{MaxParts: o.Split.MaxParts}
		}
	}
	return s
}

// keys are the settings o changes, as the config spells them.
func (o StageOverride) keys() []string {
	var out []string
	for _, k := range []struct {
		key string
		set bool
	}{
		{"checks", o.Checks != nil}, {"search", o.Search != nil}, {"stall", o.Stall != nil},
		{"judge", o.Judge != nil}, {"maxRounds", o.MaxRounds != nil}, {"split", o.Split != nil},
	} {
		if k.set {
			out = append(out, k.key)
		}
	}
	return out
}

// shippedBase is the shipped workflow name as a config with these loops rows starts from it.
func (c *Config) shippedBase(name string, loops map[string]Loop) HarnessProfile {
	shipped, _, _ := ShippedWorkflows()
	return shippedBases(shipped, loops, c.canSplit())[name]
}

// overrideProblems is why the overrides of e, the entry called name as the platform wrote it, are refused; none when
// it has none.
func (c *Config) overrideProblems(name string, e HarnessProfile) []string {
	if len(e.Overrides) == 0 {
		return nil
	}
	at, base := "workflows."+name, c.shippedBase(name, c.written.loops)
	switch {
	case !slices.Contains(shippedNames(), name):
		return []string{at + ".overrides: only quick, standard and careful take it: set the stage's keys in stages"}
	case len(e.Stages) > 0:
		return []string{at + ": set overrides or stages, not both"}
	case !startsFromShipped(name, e):
		return []string{at + ": set overrides or the legacy keys (template, tier, loop, checks), not both"}
	case len(base.Stages) == 0:
		return []string{fmt.Sprintf("%s.overrides: loops.%s replaces the shipped workflow: move the row's keys here and remove it",
			at, replacedBy(c.written.loops, name))}
	}
	var out []string
	for _, role := range slices.Sorted(maps.Keys(e.Overrides)) {
		s, ok := stageByRole(base, role)
		if !ok {
			out = append(out, fmt.Sprintf("%s.overrides.%s: %s has no %s: to add one, write stages", at, role, name, role))
			continue
		}
		for _, problem := range e.Overrides[role].problems(s) {
			out = append(out, fmt.Sprintf("%s.overrides.%s.%s", at, role, problem))
		}
	}
	return out
}

// problems is why o cannot change s, a stage of a shipped workflow: a setting s does not take, a value out of range,
// or one that would change nothing.
func (o StageOverride) problems(s StageDef) []string {
	takes := map[string][]string{
		"scoper": {"split"}, "implementer": {"checks", "search", "stall", "judge", "maxRounds"}, "reviewer": {"maxRounds"},
	}[s.Role]
	var out []string
	bad := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	for _, k := range o.keys() {
		switch {
		case len(takes) == 0:
			bad("%s: the %s takes no override", k, s.Role)
		case !slices.Contains(takes, k):
			bad("%s: the %s takes %s only", k, s.Role, strings.Join(takes, ", "))
		}
	}
	if len(out) > 0 {
		return out
	}
	judged := o.over(s).Judge != ""
	if j := o.Judge; j != nil && *j != NoJudge && *j != JudgeEvidence && !slices.Contains(judges(), *j) {
		bad("judge %q is none, evidence or one of %v", *j, judges())
	}
	if n := o.MaxRounds; n != nil {
		switch {
		case s.Role == "reviewer" && (*n < 0 || *n > MaxStageReviewRounds):
			bad("maxRounds must be 0..%d, got %d", MaxStageReviewRounds, *n)
		case s.Role == "implementer" && (*n < 1 || *n > MaxContinuations): // a stage's 0 is unset: the default, 2
			bad("maxRounds must be 1..%d, got %d", MaxContinuations, *n)
		case s.Role == "implementer" && !judged:
			bad("maxRounds: only a judge starts another round: set judge too")
		}
	}
	if o.Stall != nil && !*o.Stall && judged {
		bad("stall: a run with a judge always has the stall rule: set judge to none too")
	}
	if p := o.Split; p != nil && (p.MaxParts < 1 || p.MaxParts > 5) {
		bad("split.maxParts must be 1..5, got %d", p.MaxParts)
	}
	return out
}

// replacedBy is the loops row that puts the older form in the shipped workflow name's place, "" for none: its own
// row, else default's, when it writes a key a stage sets. models alone does not, nor default's stallSteps, which
// every workflow that stops on a stall reads.
func replacedBy(loops map[string]Loop, name string) string {
	if len(loops[name].stageKeys()) > 0 {
		return name
	}
	if slices.ContainsFunc(loops["default"].stageKeys(), func(k string) bool { return k != "stallSteps" }) {
		return "default"
	}
	return ""
}

// replacedWarnings are the ReplacedWarning of each shipped workflow that has one.
func (c *Config) replacedWarnings() []string {
	var out []string
	for _, name := range shippedNames() {
		if w := c.ReplacedWarning(name); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// ReplacedWarning says what the shipped workflow name loses to a loops row that still replaces it, and what to write
// instead; "" when none does. A platform that wrote the workflow itself lost nothing.
func (c *Config) ReplacedWarning(name string) string {
	row := replacedBy(c.written.loops, name)
	if e, ok := c.written.workflows[name]; row == "" || !slices.Contains(shippedNames(), name) || ok && !startsFromShipped(name, e) {
		return ""
	}
	var lost string
	if keys := c.lostKeys(name); len(keys) > 0 {
		lost = ", which loses " + strings.Join(keys, ", ")
	}
	return fmt.Sprintf("loops.%s replaces the shipped %s workflow%s: write workflows.%s.overrides instead, or its stages to add or remove one; "+
		"refused in the release that refuses templates (WS1)", row, name, lost, name)
}

// lostKeys are the switches the shipped workflow name has on and this config's version of it off, as a loops row
// spells them.
func (c *Config) lostKeys(name string) []string {
	was, _, _ := c.compile(name, c.shippedBase(name, nil))
	now := c.StagesFor(nil, name, "")
	now.Tests = c.rowOf(c.RowFor(name, c.HarnessProfiles[name])).Tests // no repository: StagesFor reads it off
	kept := now.Names()
	lost := slices.DeleteFunc(was.Names(), func(k string) bool { return slices.Contains(kept, k) })
	if was.Stall && !now.Stall {
		lost = append(lost, "stallSteps")
	}
	return lost
}

// inheritsStepUp is whether workflow name's step-up is the shipped one: the file writes none.
func (c *Config) inheritsStepUp(name string) bool {
	e, ok := c.written.workflows[name]
	return !ok || startsFromShipped(name, e) && e.StepUp == ""
}
