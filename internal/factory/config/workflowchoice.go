// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

// WorkflowChoice is a repository's own say in its workflow: the workflow block of the .github/maku.yaml on
// its default branch. It picks among what the platform defines, and what it leaves out stays as the
// platform's Repository sets it.
type WorkflowChoice struct {
	// Default is the workflow a task runs when nothing else names one.
	Default string `json:"default,omitempty"`
	// TestFirst is whether a tester writes the failing tests before the code.
	TestFirst *bool `json:"testFirst,omitempty"`
	// PlanGate is whether a plan waits for approval (ask) or not (auto).
	PlanGate string `json:"planGate,omitempty"`
	// File is the path the block was read from.
	File string `json:"-"`
}

// platformOnly are the keys of a Repository's workflow that its own file may not set: they move what a
// task may spend, or how the platform runs its queue.
var platformOnly = []string{"addStages", "budget", "planGateHours", "small", "stepUp"}

// ReadWorkflowChoice reads the workflow block of a repository's file: nothing for a file that has none.
func ReadWorkflowChoice(file []byte) (WorkflowChoice, error) {
	j, err := yaml.YAMLToJSONStrict(file)
	if err != nil {
		return WorkflowChoice{}, fmt.Errorf("workflow: the file is not YAML: %w", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(j, &root); err != nil {
		return WorkflowChoice{}, errors.New("workflow: the file is not a mapping")
	}
	block, ok := root["workflow"]
	if !ok {
		return WorkflowChoice{}, nil
	}
	return ParseWorkflowChoice(block)
}

// ParseWorkflowChoice reads the block strictly. It checks the shape: whether this factory offers what the
// block asks for is WithWorkflowChoice's.
func ParseWorkflowChoice(block []byte) (WorkflowChoice, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(block, &keys); err != nil || keys == nil {
		return WorkflowChoice{}, errors.New("workflow: expected a mapping")
	}
	known := []string{"default", "testFirst", "planGate"}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		switch {
		case slices.Contains(platformOnly, k):
			return WorkflowChoice{}, fmt.Errorf("workflow.%s is the platform's: set it in the Repository, at spec.workflow.%s", k, k)
		case !slices.Contains(known, k):
			return WorkflowChoice{}, fmt.Errorf("workflow.%s is not one of %s", k, strings.Join(known, ", "))
		case bytes.Equal(bytes.TrimSpace(keys[k]), []byte("null")):
			return WorkflowChoice{}, fmt.Errorf("workflow.%s must not be null", k)
		}
	}
	var w WorkflowChoice
	if err := json.Unmarshal(block, &w); err != nil {
		return WorkflowChoice{}, fmt.Errorf("workflow: %w", err)
	}
	if _, has := keys["default"]; has && (w.Default == "" || len(w.Default) > 253) {
		return WorkflowChoice{}, errors.New("workflow.default must be 1 to 253 characters")
	}
	if _, has := keys["planGate"]; has && w.PlanGate != "ask" && w.PlanGate != "auto" {
		return WorkflowChoice{}, fmt.Errorf("workflow.planGate %q is not one of ask, auto", w.PlanGate)
	}
	return w, nil
}

// WithWorkflowChoice is repository's entry as the platform sets it, with w over it. An error says what w
// asks for that this factory does not offer.
func (c *Config) WithWorkflowChoice(repository string, w WorkflowChoice) (Repository, error) {
	i := slices.IndexFunc(c.Repositories, func(r Repository) bool { return strings.EqualFold(r.Name, repository) })
	if i < 0 {
		return Repository{}, fmt.Errorf("%s is not served by this factory", repository)
	}
	return c.choose(c.Repositories[i], w)
}

func (c *Config) choose(r Repository, w WorkflowChoice) (Repository, error) {
	if w.Default != "" {
		if !c.IsWorkflow(w.Default) {
			names := slices.DeleteFunc(slices.Sorted(maps.Keys(c.HarnessProfiles)), func(n string) bool { return !c.IsWorkflow(n) })
			return Repository{}, fmt.Errorf("workflow.default %q is not one of this factory's workflows: %s", w.Default, strings.Join(names, ", "))
		}
		r.Workflow.Default, r.Workflow.DefaultFrom = w.Default, w.File
	}
	if w.TestFirst != nil {
		r.Workflow.TestFirst = *w.TestFirst
	}
	if w.PlanGate != "" {
		r.Workflow.PlanGate = w.PlanGate
	}
	if r.Workflow.TestFirst && r.Merge.ContractCheck == "" {
		return Repository{}, errors.New("workflow.testFirst needs merge.contractCheck, which only the platform sets, in the Repository (spec.merge.contractCheck)")
	}
	if names := c.testerNeedsCheck(&r); len(names) > 0 {
		return Repository{}, errors.New(noContractCheck(names[0]))
	}
	return r, nil
}

// SetWorkflowSource makes source each repository's own choice of workflow (WS3): Repos and RepositoryFor return
// it over the platform's settings, so every reader reads one answer. The binary sets it on every config before it
// is published, as it does SetClassSource.
func (c *Config) SetWorkflowSource(source func(repository string) (WorkflowChoice, bool)) {
	c.workflowSource = source
}

// withChoices is rs with each repository's own choice taken, on a copy. A choice this config does not offer, as
// after a publish that removes a workflow, leaves the platform's settings whole.
func (c *Config) withChoices(rs []Repository) []Repository {
	if c.workflowSource == nil {
		return rs
	}
	out, copied := rs, false
	for i := range rs {
		w, ok := c.workflowSource(rs[i].Name)
		if !ok {
			continue
		}
		r, err := c.choose(rs[i], w)
		if err != nil {
			continue
		}
		if !copied {
			out, copied = slices.Clone(rs), true
		}
		out[i] = r
	}
	return out
}
