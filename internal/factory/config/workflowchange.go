// SPDX-License-Identifier: Apache-2.0

package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	yamlv3 "go.yaml.in/yaml/v3"
)

// StageChange is what a person tries on one stage of a workflow (WP3): the settings of an override, and its runs' model
// and effort. One it leaves out stays as it is.
type StageChange struct {
	StageOverride
	// Model and Effort are the stage's in models and effort; "" removes them from there.
	Model  *string `json:"model,omitempty"`
	Effort *string `json:"effort,omitempty"`
	// Shipped puts the stage back to Maku's own, before the other settings are laid over it.
	Shipped bool `json:"shipped,omitempty"`
}

// ModelChoices are the models that a stage of a workflow may name in this config: none without a model gateway.
func (c *Config) ModelChoices() []string {
	return accepted(append(models(), slices.Sorted(maps.Keys(providerModels()))...), func(bad func(string, ...any), alias string) {
		c.validateWorkflowTuning(bad, "", HarnessProfile{Models: map[string]ModelAlias{"reviewer": ModelAlias(alias)}})
	})
}

// JudgeChoices are the models that an implementer's judge may name in this config.
func (c *Config) JudgeChoices() []string {
	return accepted(judges(), func(bad func(string, ...any), alias string) {
		if PublicOnly(alias) {
			c.needsPrice(bad, "", alias)
		}
	})
}

// ModelLabels builds a short human-readable description for each known model alias in aliases,
// covering tier meaning or the underlying served model and public-code scope. Aliases with no
// description are omitted; returns nil when no alias has a description.
func (c *Config) ModelLabels(aliases ...string) map[string]string {
	var labels map[string]string
	set := func(alias, desc string) {
		if labels == nil {
			labels = make(map[string]string, len(aliases))
		}
		labels[alias] = desc
	}
	for _, alias := range aliases {
		switch alias {
		case "agent-default":
			set(alias, "coding agent's default")
		case "tier-light":
			set(alias, "light tier (fastest)")
		case "tier-standard":
			set(alias, "standard tier (balanced)")
		case "tier-frontier":
			set(alias, "frontier tier (most capable)")
		default:
			if served := ServedModel(alias); served != "" {
				if PublicOnly(alias) {
					set(alias, served+" (public code)")
				} else {
					set(alias, served)
				}
			}
		}
	}
	return labels
}

// accepted are the names that check finds nothing against.
func accepted(names []string, check func(bad func(string, ...any), name string)) []string {
	return slices.DeleteFunc(names, func(name string) bool {
		refused := false
		check(func(string, ...any) { refused = true }, name)
		return refused
	})
}

// ChangedWorkflow is the entry to write for workflow name with changes made to its stages: a document that
// CompileCandidate reads. It holds only what differs from the shipped workflow of that name, or all of a workflow that
// cannot be written so. changes are by role, and judge is the implementer's judge and its rounds.
func (c *Config) ChangedWorkflow(name string, changes map[string]StageChange) (string, error) {
	p, ok := c.Workflow(name)
	if !ok {
		return "", fmt.Errorf("%q is not a workflow", name)
	}
	p.Stages, p.Models, p.Effort = slices.Clone(p.Stages), maps.Clone(p.Models), maps.Clone(p.Effort)
	var problems []string
	for _, stage := range slices.Sorted(maps.Keys(changes)) {
		for _, problem := range c.changeStage(name, &p, stage, changes[stage]) {
			problems = append(problems, "workflows."+name+": "+problem)
		}
	}
	if len(problems) > 0 {
		return "", errors.New(strings.Join(problems, "\n"))
	}
	return entryYAML(name, c.shortForm(name, p))
}

// changeStage makes change ch to a stage of p, the workflow called name, which shares nothing with c. It returns why the
// stage cannot take it.
func (c *Config) changeStage(name string, p *HarnessProfile, stage string, ch StageChange) []string {
	role := stage
	if stage == "judge" {
		role = "implementer"
	}
	is := func(s StageDef) bool { return s.Role == role }
	shipped := c.shippedBase(name, c.written.loops)
	base, ships := stageByRole(shipped, role)
	switch {
	case !slices.ContainsFunc(c.CompiledStages(name), is):
		return []string{"it has no " + stage}
	case len(p.Stages) == 0 && (ch.Shipped || len(ch.keys()) > 0):
		return []string{"it is in the older form, a template or a loops row: write its stages to change more than a model or an effort"}
	case ch.Shipped && !ships:
		return []string{"it has no shipped " + stage + " to go back to"}
	}

	if ch.Shipped {
		ch.Model = cmp.Or(ch.Model, new(string(shipped.Models[role])))
		ch.Effort = cmp.Or(ch.Effort, new(string(shipped.Effort[role])))
	}
	p.Models = named(p.Models, stage, ch.Model)
	p.Effort = named(p.Effort, stage, ch.Effort)
	if len(p.Stages) == 0 {
		return nil
	}

	s := &p.Stages[slices.IndexFunc(p.Stages, is)]
	switch was := *s; {
	case !ch.Shipped:
	case stage == "judge":
		s.Judge, s.MaxRounds = base.Judge, base.MaxRounds
	default:
		if *s = base; was.Judge != "" { // a stage of its own: it stays
			s.Judge, s.MaxRounds = was.Judge, was.MaxRounds
		}
	}
	if !c.IsCustomReadRole(role) { // a role of the platform's own takes no override
		var out []string
		for _, problem := range ch.problems(*s) {
			out = append(out, stage+"."+problem)
		}
		if len(out) > 0 {
			return out
		}
	}
	*s = ch.over(*s)
	switch {
	case ch.Judge == nil:
	case s.Judge == DefaultJudge && base.Judge == JudgeEvidence:
		s.Judge = base.Judge // the shipped one, by its other name
	case s.Judge == "" && ch.MaxRounds == nil:
		s.MaxRounds = 0 // only a judge starts another round
	}
	return nil
}

// named is m with value as stage's own, "" for none; nil leaves m as it is. A scoper's may be written as the
// triager's, which it runs as.
func named[V ~string](m map[string]V, stage string, value *string) map[string]V {
	if value == nil {
		return m
	}
	delete(m, stage)
	if stage == "scoper" {
		delete(m, "triager")
	}
	if *value == "" {
		return m
	}
	return overlay(m, map[string]V{stage: V(*value)})
}

// shortForm is what the platform writes for p, the workflow called name: the keys that are not the shipped one's, and
// its stages as overrides. It is p itself where that is not the same workflow.
func (c *Config) shortForm(name string, p HarnessProfile) HarnessProfile {
	if !slices.Contains(shippedNames(), name) {
		return p
	}
	shipped := c.shippedBase(name, c.written.loops)
	e := HarnessProfile{Escalation: p.Escalation, Effort: besides(shipped.Effort, p.Effort), Models: besides(shipped.Models, p.Models)}
	if p.Description != shipped.Description {
		e.Description = p.Description
	}
	if tier := cmp.Or(p.EffectiveTier(), "standard"); tier != shipped.EffectiveTier() {
		e.Budget = tier
	}
	if p.StepUp != shipped.StepUp && p.Escalation == nil {
		e.StepUp = cmp.Or(p.StepUp, TemplateNone)
	}
	for _, s := range p.Stages {
		base, _ := stageByRole(shipped, s.Role)
		if o := overrideOf(base, s); len(o.keys()) > 0 {
			e.Overrides = overlay(e.Overrides, map[string]StageOverride{s.Role: o})
		}
	}
	// The same version is the same workflow: not one with a stage more, less or elsewhere, or a setting no override has.
	if c.with(name, e).WorkflowHash(name) != c.with(name, p).WorkflowHash(name) {
		return p
	}
	return e
}

// besides is top without the values base has too.
func besides[V comparable](base, top map[string]V) map[string]V {
	out := maps.Clone(top)
	maps.DeleteFunc(out, func(k string, v V) bool { return base[k] == v })
	return out
}

// overrideOf is the override that makes base, a stage of a shipped workflow, do what s does.
func overrideOf(base, s StageDef) StageOverride {
	var o StageOverride
	if on(s.Checks) != on(base.Checks) {
		o.Checks = new(on(s.Checks))
	}
	if s.Search != base.Search {
		o.Search = new(s.Search)
	}
	stalls := func(s StageDef) bool { return s.Stall || s.Judge != "" }
	if v := stalls(s); v != stalls(base) {
		o.Stall = new(v)
	}
	if s.Judge != base.Judge {
		o.Judge = new(cmp.Or(s.Judge, NoJudge))
	}
	rounds := func(s StageDef) int32 {
		if s.Judge != "" {
			return cmp.Or(s.MaxRounds, DefaultContinuations)
		}
		return s.MaxRounds
	}
	if n := rounds(s); n != rounds(base) && (s.Judge != "" || s.Role != "implementer") {
		o.MaxRounds = new(n)
	}
	parts := func(s StageDef) int32 {
		if s.Split == nil {
			return 1
		}
		return s.Split.MaxParts
	}
	if n := parts(s); n != parts(base) {
		o.Split = &SplitOverride{MaxParts: n}
	}
	return o
}

// entryYAML is the document that has e as workflow name, laid out as the docs write one.
func entryYAML(name string, e HarnessProfile) (string, error) {
	raw, err := json.Marshal(map[string]map[string]HarnessProfile{"workflows": {name: e}})
	if err != nil {
		return "", fmt.Errorf("workflow %s: %w", name, err)
	}
	var doc yamlv3.Node // JSON is YAML too
	if err := yamlv3.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("workflow %s: %w", name, err)
	}
	if err := layOut(&doc); err != nil {
		return "", fmt.Errorf("workflow %s: %w", name, err)
	}
	var b strings.Builder
	enc := yamlv3.NewEncoder(&b)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(&doc), enc.Close()); err != nil {
		return "", fmt.Errorf("workflow %s: %w", name, err)
	}
	return b.String(), nil
}

// layOut puts an entry's keys in the order of the docs and its stages as they run, each map that holds plain values only
// on one line, and every other on a line per key. A text keeps its quotes only where YAML reads something else without
// them.
func layOut(n *yamlv3.Node) error {
	order := []string{"description", "budget", "stepUp", "escalation", "stages", "models", "effort", "overrides",
		"scoper", "triager", "tester", "implementer", "reviewer"}
	if n.Kind == yamlv3.ScalarNode {
		if n.Tag == "!!str" {
			return n.Encode(n.Value)
		}
		return nil
	}
	n.Style = 0
	plain := n.Kind == yamlv3.MappingNode
	if plain {
		pos := func(k string) int {
			if i := slices.Index(order, k); i >= 0 {
				return i
			}
			return len(order) // unlisted keys sort after ordered keys, not before index 0
		}
		pairs := slices.Collect(slices.Chunk(n.Content, 2)) // a key and its value
		slices.SortStableFunc(pairs, func(a, b []*yamlv3.Node) int {
			return cmp.Compare(pos(a[0].Value), pos(b[0].Value))
		})
		n.Content = slices.Concat(pairs...)
	}
	for _, child := range n.Content {
		if err := layOut(child); err != nil {
			return err
		}
		plain = plain && child.Kind == yamlv3.ScalarNode
	}
	if plain {
		n.Style = yamlv3.FlowStyle
	}
	return nil
}
