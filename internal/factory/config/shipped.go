// SPDX-License-Identifier: Apache-2.0

package config

import (
	"maps"
	"slices"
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
// effort role by role, and the others are the shipped one's. stepUp none removes the shipped step-up, and so does
// escalation, which is set in its place. Neither argument is changed.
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
	return out
}

// overlay is base with top's keys laid over it, in a map of its own when top has any.
func overlay[V any](base, top map[string]V) map[string]V {
	if len(top) == 0 {
		return base
	}
	out := make(map[string]V, len(base)+len(top))
	maps.Copy(out, base)
	maps.Copy(out, top)
	return out
}

// inheritsStepUp is whether workflow name's step-up is the shipped one: the file writes none.
func (c *Config) inheritsStepUp(name string) bool {
	e, ok := c.written.workflows[name]
	return !ok || startsFromShipped(name, e) && e.StepUp == ""
}
