// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// DefaultPlanGateHours is the default wait before an unanswered plan gate marks itself parked (phase F3).
const (
	DefaultPlanGateHours = 72
	minPlanGateHours     = 1
	maxPlanGateHours     = 720

	// SmallModeOff and SmallModeShadow are the values workflow.small.mode takes (D6). SmallModeLive is refused:
	// the CRD keeps it, so an object already stored still reads.
	SmallModeOff    = "off"
	SmallModeShadow = "shadow"
	SmallModeLive   = "live"

	// DefaultSmallMaxFiles and DefaultSmallMaxLines are the defaults for workflow.small (D4, A1).
	DefaultSmallMaxFiles = 3
	minSmallMaxFiles     = 1
	maxSmallMaxFiles     = 10

	DefaultSmallMaxLines = 50
	minSmallMaxLines     = 1
	maxSmallMaxLines     = 500
)

// The shipped workflows' names (workflows WF2): a Factory that names none of them still offers all
// three, and none for an adopted pull request.
const (
	WorkflowQuick    = "quick"
	WorkflowStandard = "standard"
	WorkflowCareful  = "careful"
)

// ShippedWorkflows are the three workflows, quick, standard and careful, in the list form (WR11),
// with none for adopted pull requests, plus the built-in templates and default loop row for legacy
// workflows. Each call returns fresh maps.
func ShippedWorkflows() (profiles map[string]HarnessProfile, templates map[string]Template, loops map[string]Loop) {
	profiles = map[string]HarnessProfile{
		WorkflowQuick: {
			Description: "One implementer. For changes a check can verify.",
			Budget:      "standard",
			StepUp:      WorkflowStandard,
			Stages: []StageDef{
				{Role: "implementer", Stall: true},
			},
		},
		WorkflowStandard: {
			Description: "An implementer and a reviewer. The default.",
			Budget:      "standard",
			StepUp:      WorkflowCareful,
			Stages: []StageDef{
				{Role: "implementer", Stall: true},
				{Role: "reviewer", MaxRounds: 2},
			},
		},
		WorkflowCareful: {
			Description: "Planned first, judged before review. For wide or unclear tasks.",
			Budget:      "frontier",
			Stages: []StageDef{
				{Role: "scoper", Split: &SplitDef{MaxParts: 4}, Gate: &GateDef{When: GateWhenPlanFirst}},
				{Role: "tester", When: TestWhenRepositoryTestFirst},
				{Role: "implementer", Search: true, Stall: true, Judge: JudgeEvidence},
				{Role: "reviewer", MaxRounds: 2},
			},
		},
		TemplateNone: {Template: TemplateNone},
	}
	templates = map[string]Template{
		"solo":        {Roles: []string{"implementer"}},
		"pair":        {Roles: []string{"implementer", "reviewer"}, MaxReviewRounds: 2},
		"investigate": {Roles: []string{"triager"}},
		"review":      {Roles: []string{"reviewer"}},
	}
	stall := int32(DefaultStallSteps)
	askOn, reviewOn := true, true
	loops = map[string]Loop{
		"default": {Ask: &askOn, Review: &reviewOn, StallSteps: &stall, Judge: NoJudge},
	}
	return profiles, templates, loops
}

// legacyShippedProfile returns the pre-WR11 form of p, the shipped workflow name, when a platform
// customizes it through its legacy loops table without redefining workflows.<name>.
func legacyShippedProfile(name string, p HarnessProfile, hasOwnLoop bool) HarnessProfile {
	out := HarnessProfile{Template: "pair", StepUp: p.StepUp, Description: p.Description}
	switch name {
	case WorkflowQuick:
		out.Template = "solo"
	case WorkflowCareful:
		out.Tier = "frontier"
		if hasOwnLoop {
			out.Loop = WorkflowCareful
		}
	}
	return out
}

// shippedBases are the workflows, of shipped, that a config with these loops rows starts from. careful carries
// split only when split says the factory can run one. A platform that customizes a shipped workflow through a
// loops row (replacedBy) keeps the legacy binding so its rows still govern.
func shippedBases(shipped map[string]HarnessProfile, loops map[string]Loop, split bool) map[string]HarnessProfile {
	sp := maps.Clone(shipped)
	if !split {
		c := sp[WorkflowCareful]
		stages := slices.Clone(c.Stages)
		for i := range stages {
			if stages[i].Role == "scoper" {
				stages[i].Split = nil
			}
		}
		c.Stages = stages
		sp[WorkflowCareful] = c
	}
	for _, name := range shippedNames() {
		if replacedBy(loops, name) != "" {
			_, hasLoop := loops[name]
			sp[name] = legacyShippedProfile(name, sp[name], hasLoop)
		}
	}
	return sp
}

// FillShippedWorkflows adds each shipped entry whose key the maps lack. An entry for quick, standard or
// careful that writes only some keys takes the others from the shipped workflow (WS1, MergeWorkflow); any
// other entry they hold is kept whole: a platform's own standard, or its own careful row (WF2, WR11).
func FillShippedWorkflows(profiles map[string]HarnessProfile, templates map[string]Template,
	loops map[string]Loop, split bool) (map[string]HarnessProfile, map[string]Template, map[string]Loop) {
	sp, st, sl := ShippedWorkflows()
	profiles = overShipped(profiles, shippedBases(sp, loops, split))
	templates = fill(templates, st)
	loops = fill(loops, sl)
	return profiles, templates, loops
}

// overShipped is a config's workflows and, for each name of base it lacks, base's: an entry that starts from a
// shipped workflow is laid over it.
func overShipped(workflows, base map[string]HarnessProfile) map[string]HarnessProfile {
	out := maps.Clone(base)
	for name, e := range workflows {
		if startsFromShipped(name, e) {
			e = MergeWorkflow(base[name], e)
		}
		out[name] = e
	}
	return out
}

func fill[V any](dst, shipped map[string]V) map[string]V {
	if dst == nil {
		dst = map[string]V{}
	}
	for k, v := range shipped {
		if _, ok := dst[k]; !ok {
			dst[k] = v
		}
	}
	return dst
}

// applyShippedWorkflows fills c with the shipped workflows (FillShippedWorkflows).
func (c *Config) applyShippedWorkflows() {
	c.HarnessProfiles, c.Templates, c.Loops = FillShippedWorkflows(c.HarnessProfiles, c.Templates, c.Loops, c.canSplit())
}

// keepCarefulTester keeps the tester of a platform's own careful row that sets no tests key, in the release that adds
// the key (WF13), and reports whether it did; the next minor reads tests by key only.
func (c *Config) keepCarefulTester() bool {
	row, ok := c.Loops[WorkflowCareful]
	if !ok || row.testsSet || row.Tests || len(c.HarnessProfiles[WorkflowCareful].Stages) > 0 {
		return false
	}
	row.Tests = true
	c.Loops[WorkflowCareful] = row
	return true
}

// canSplit is whether the shipped careful workflow splits here: it needs what validateLoops asks of any
// split, a metered, priced runtime whose runs carry a gateway identity.
func (c *Config) canSplit() bool {
	return c.Meter.URL != "" && c.Meter.Query != "" && len(c.Meter.Prices) > 0 && c.Runs.GatewayIdentity
}

// IsWorkflow is whether name is a workflow a task may run: one of HarnessProfiles, never none,
// which runs nothing and is an adopted pull request's alone.
func (c *Config) IsWorkflow(name string) bool {
	_, ok := c.HarnessProfiles[name]
	return ok && name != TemplateNone
}

// RepositoryWorkflow is a repository's say in the workflow (WF3, WF7): the one its tasks run when
// no label and no source names one, and whether tasks whose workflow's row sets tests start with
// the tester.
// +kubebuilder:object:generate=true
type RepositoryWorkflow struct {
	// Default is the workflow a task runs when nothing else names one; unset is standard.
	// +kubebuilder:validation:MaxLength=253
	Default string `json:"default,omitempty"`
	// DefaultFrom is the repository's own file when that file chose Default, never a key of the config.
	DefaultFrom string `json:"-"`
	// TestFirst starts every public task whose workflow's row sets tests with a tester run that
	// writes the failing tests first (v3 feature 4, TF1); needs merge.contractCheck.
	TestFirst bool `json:"testFirst,omitempty"`
	// StepUp is whether a task of the repository steps up without asking: auto (the default), ask
	// (the task waits with a "run again deeper" offer) or off.
	// +kubebuilder:validation:Enum=auto;ask;off
	StepUp string `json:"stepUp,omitempty"`
	// PlanGate controls whether plan-first tasks wait for approval after scoping: ask (default)
	// or auto (approves at once and says so in the room).
	// +kubebuilder:validation:Enum=ask;auto
	PlanGate string `json:"planGate,omitempty"`
	// PlanGateHours is how long an unanswered plan waits before its status comment says it is
	// parked (default 72, 1 to 720). It never expires into a run or a stop on its own.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=720
	PlanGateHours int `json:"planGateHours,omitempty"`
	// Budget narrows the repository's default workflow budget to a tier at or below the workflow's
	// own budget (WR12): light, standard or frontier. Raising it is refused at admission.
	// +kubebuilder:validation:Enum=light;standard;frontier
	// +kubebuilder:validation:MaxLength=8
	Budget string `json:"budget,omitempty"`
	// AddStages would enable optional stages marked allowed on the repository's default workflow (WR12). Not
	// supported yet: any entry is refused at load.
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:MaxLength=63
	AddStages []string `json:"addStages,omitempty"`
	// Small configures the size-aware small lane (D4, D5, D6): mode (off or shadow; default shadow),
	// maxFiles (1..10; default 3) and maxLines (1..500; default 50).
	// +optional
	Small *RepositoryWorkflowSmall `json:"small,omitempty"`
}

// RepositoryWorkflowSmall configures the size-aware small lane for a repository (D4, D5, D6).
// +kubebuilder:object:generate=true
type RepositoryWorkflowSmall struct {
	// Mode controls whether the size rule is off or shadow (default). live is not supported yet: it is refused at load.
	// +kubebuilder:validation:Enum=off;shadow;live
	// +kubebuilder:validation:MaxLength=6
	Mode string `json:"mode,omitempty"`
	// MaxFiles is the maximum number of paths in ## Files for the size rule to hold (default 3, 1..10).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=10
	MaxFiles int `json:"maxFiles,omitempty"`
	// MaxLines is the maximum changed lines at the first diff before adding a reviewer (default 50, 1..500).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=500
	MaxLines int `json:"maxLines,omitempty"`
	// Budget would narrow quick's tier for small-lane tasks. Not supported yet: any value is refused at load.
	// +kubebuilder:validation:Enum=light;standard
	// +kubebuilder:validation:MaxLength=8
	Budget string `json:"budget,omitempty"`
}

// UnmarshalJSON decodes RepositoryWorkflowSmall strictly, reading YAML 1.1's unquoted mode: off
// (boolean false) as "off".
func (s *RepositoryWorkflowSmall) UnmarshalJSON(b []byte) error {
	var raw struct {
		Mode     json.RawMessage `json:"mode,omitempty"`
		MaxFiles int             `json:"maxFiles,omitempty"`
		MaxLines int             `json:"maxLines,omitempty"`
		Budget   string          `json:"budget,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	*s = RepositoryWorkflowSmall{
		MaxFiles: raw.MaxFiles,
		MaxLines: raw.MaxLines,
		Budget:   raw.Budget,
	}
	switch m := string(raw.Mode); m {
	case "", "null":
	case "false":
		s.Mode = SmallModeOff
	default:
		var v string
		if err := json.Unmarshal(raw.Mode, &v); err != nil {
			return fmt.Errorf("workflow.small.mode is off or shadow: %s", m)
		}
		s.Mode = v
	}
	return nil
}

// SmallMode is the repository's small-lane mode: off or shadow (the default).
func (r *Repository) SmallMode() string {
	if r != nil && r.Workflow.Small != nil && r.Workflow.Small.Mode != "" {
		return r.Workflow.Small.Mode
	}
	return SmallModeShadow
}

// SmallMaxFiles returns the small-lane maxFiles threshold, defaulting to DefaultSmallMaxFiles.
func (r *Repository) SmallMaxFiles() int {
	if r != nil && r.Workflow.Small != nil && r.Workflow.Small.MaxFiles > 0 {
		return r.Workflow.Small.MaxFiles
	}
	return DefaultSmallMaxFiles
}

// SmallMaxLines returns the small-lane maxLines threshold, defaulting to DefaultSmallMaxLines.
func (r *Repository) SmallMaxLines() int {
	if r != nil && r.Workflow.Small != nil && r.Workflow.Small.MaxLines > 0 {
		return r.Workflow.Small.MaxLines
	}
	return DefaultSmallMaxLines
}

// StepUpMode is the repository's step-up policy: auto (default), ask, or off.
func (r *Repository) StepUpMode() string {
	if r != nil && r.Workflow.StepUp != "" {
		return r.Workflow.StepUp
	}
	return "auto"
}

// DefaultCeilingUSD is what a task of r may spend when nothing names its workflow: the task cap of the budget its
// default workflow runs at.
func (c *Config) DefaultCeilingUSD(r *Repository) float64 {
	return c.Tiers[c.TaskTier(r, r.DefaultWorkflow(), "standard")].TaskUSD
}

// PlanGateMode is the repository's plan-gate policy: ask (default) or auto.
func (r *Repository) PlanGateMode() string {
	if r != nil && r.Workflow.PlanGate == "auto" {
		return "auto"
	}
	return "ask"
}

// PlanGateHoursOr returns the configured plan-gate wait in hours, defaulting to DefaultPlanGateHours.
func (r *Repository) PlanGateHoursOr() int {
	if r != nil && r.Workflow.PlanGateHours > 0 {
		return r.Workflow.PlanGateHours
	}
	return DefaultPlanGateHours
}

// PlanGateWait returns the configured plan-gate wait duration.
func (r *Repository) PlanGateWait() time.Duration {
	return time.Duration(r.PlanGateHoursOr()) * time.Hour
}

// UnmarshalJSON decodes RepositoryWorkflow strictly, reading YAML 1.1's unquoted stepUp: off
// (boolean false) as "off", and refusing stage-replacement or removal keys with a clear WR12 error.
func (w *RepositoryWorkflow) UnmarshalJSON(b []byte) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err == nil {
		for _, forbidden := range []string{"stages", "removeStages", "skipStages", "dropStages"} {
			if _, ok := keys[forbidden]; ok {
				return fmt.Errorf("workflow.%s: a repository may not remove or reorder workflow stages: define a workflow and choose it with workflow.default (WR12)", forbidden)
			}
		}
	}
	var raw struct {
		Default       string                   `json:"default,omitempty"`
		TestFirst     bool                     `json:"testFirst,omitempty"`
		StepUp        json.RawMessage          `json:"stepUp,omitempty"`
		PlanGate      string                   `json:"planGate,omitempty"`
		PlanGateHours int                      `json:"planGateHours,omitempty"`
		Budget        string                   `json:"budget,omitempty"`
		AddStages     []string                 `json:"addStages,omitempty"`
		Small         *RepositoryWorkflowSmall `json:"small,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	*w = RepositoryWorkflow{
		Default:       raw.Default,
		TestFirst:     raw.TestFirst,
		PlanGate:      raw.PlanGate,
		PlanGateHours: raw.PlanGateHours,
		Budget:        raw.Budget,
		AddStages:     raw.AddStages,
		Small:         raw.Small,
	}
	switch s := string(raw.StepUp); s {
	case "", "null":
	case "false":
		w.StepUp = "off"
	default:
		var v string
		if err := json.Unmarshal(raw.StepUp, &v); err != nil {
			return fmt.Errorf("workflow.stepUp is auto, ask or off: %s", s)
		}
		w.StepUp = v
	}
	return nil
}

// StepUpFor is the workflow a task running workflow steps up to for reason, or "" when it does not
// step up. A workflow's stepUp applies to verified failure triggers (budget-run, stalled, not_met,
// review_rounds_exhausted, ci_red, budget-task); legacy escalation maps its two signal groups.
func (c *Config) StepUpFor(workflow, reason string) string {
	p, ok := c.Workflow(workflow)
	if !ok {
		return ""
	}
	if p.StepUp != "" {
		switch reason {
		case "budget-run", "stalled", "not_met", "review_rounds_exhausted", "ci_red", "budget-task":
			return p.StepUp
		}
		return ""
	}
	if p.Escalation == nil {
		return ""
	}
	switch reason {
	case "budget-run", "stalled":
		return p.Escalation.OutOfBudget
	case "not_met", "review_rounds_exhausted":
		return p.Escalation.NotConverged
	}
	return ""
}

func (c *Config) stepUpHasCycle(start string) bool {
	seen := map[string]bool{start: true}
	cur := c.HarnessProfiles[start].StepUp
	for cur != "" {
		if seen[cur] {
			return true
		}
		seen[cur] = true
		p, ok := c.HarnessProfiles[cur]
		if !ok {
			return false
		}
		cur = p.StepUp
	}
	return false
}

func (c *Config) workflowTierIndex(p HarnessProfile) int {
	t := p.EffectiveTier()
	if t == "" {
		t = "standard"
	}
	return slices.Index(tiers(), t)
}

func (c *Config) workflowCeilingLower(from, to HarnessProfile) bool {
	fromTier, toTier := from.EffectiveTier(), to.EffectiveTier()
	if fromTier == "" {
		fromTier = "standard"
	}
	if toTier == "" {
		toTier = "standard"
	}
	fromUSD, toUSD := c.Tiers[fromTier].TaskUSD, c.Tiers[toTier].TaskUSD
	if fromUSD > 0 && toUSD > 0 {
		return toUSD < fromUSD
	}
	return c.workflowTierIndex(to) < c.workflowTierIndex(from)
}

// DefaultWorkflow is the workflow a task of the repository runs when nothing else names one (WF3):
// workflow.default, else standard, which a repository the config does not serve (nil) runs too.
func (r *Repository) DefaultWorkflow() string {
	if r != nil && r.Workflow.Default != "" {
		return r.Workflow.Default
	}
	return WorkflowStandard
}

// TestFirstIn is whether a public task of r running workflow starts with the tester: the
// repository opts in (or the workflow declares an unconditional tester stage), and the workflow
// includes a tester stage or its row sets tests. A repository not served (nil) runs none.
func (c *Config) TestFirstIn(r *Repository, workflow string) bool {
	if r == nil {
		return false
	}
	p, ok := c.Workflow(workflow)
	if !ok {
		return false
	}
	if len(p.Stages) > 0 {
		ts, has := stageByRole(p, "tester")
		if !has {
			return false
		}
		if ts.When == TestWhenRepositoryTestFirst {
			return r.Workflow.TestFirst
		}
		return true
	}
	if !r.Workflow.TestFirst {
		return false
	}
	return c.rowOf(c.RowFor(workflow, p)).Tests
}

// WorkflowOr is the workflow the schedule's tasks run: its own, else quick (WF3).
func (s Schedule) WorkflowOr() string {
	if s.Workflow != "" {
		return s.Workflow
	}
	return WorkflowQuick
}

// alwaysTests: workflow's stages run the tester on every public task, whatever the repository sets.
func (c *Config) alwaysTests(workflow string) bool {
	p, ok := c.Workflow(workflow)
	if !ok {
		return false
	}
	s, has := stageByRole(p, "tester")
	return has && s.When == ""
}

// noContractCheck refuses workflow, which always runs the tester, where merge.contractCheck is not set.
func noContractCheck(workflow string) string {
	return fmt.Sprintf("workflow %s always runs the tester: set merge.contractCheck, or every task would end contract_check_unset; or give the tester when: %s",
		workflow, TestWhenRepositoryTestFirst)
}

// RoutineProblem is why routine rr's tasks could not end on r: its workflow always runs the tester, and r names no
// merge.contractCheck. "" when they can: a proposal writes nothing, and a dead link's fix runs quick.
func (c *Config) RoutineProblem(r *Repository, rr ResolvedRoutine) string {
	if r == nil || c == nil || r.Merge.ContractCheck != "" || rr.DataClass != "public" || rr.Mode == RoutineModePropose ||
		rr.Probe.Kind == ProbeDeadLinks || !c.alwaysTests(rr.Workflow) {
		return ""
	}
	return noContractCheck(rr.Workflow)
}

// testerNeedsCheck names the workflows of r's own tasks that always run the tester while r names no
// merge.contractCheck: its default's, and its schedules'. Only a public task runs a tester.
func (c *Config) testerNeedsCheck(r *Repository) []string {
	if r.Merge.ContractCheck != "" {
		return nil
	}
	var out []string
	add := func(workflow, dataClass string) {
		if dataClass == "public" && c.alwaysTests(workflow) && !slices.Contains(out, workflow) {
			out = append(out, workflow)
		}
	}
	add(r.DefaultWorkflow(), c.Defaults.DataClass)
	for _, s := range r.Schedules {
		add(s.WorkflowOr(), cmp.Or(s.DataClass, c.Defaults.DataClass))
	}
	return out
}

// validateWorkflow is a repository's workflow block and its schedules' workflows (WF3, WF7).
func (c *Config) validateWorkflow(r *Repository, bad func(string, ...any)) {
	switch d := r.Workflow.Default; {
	case d == TemplateNone:
		bad("workflow.default: none is for adopted pull requests: name a workflow that runs")
	case d != "" && !c.IsWorkflow(d):
		bad("workflow.default %q is not a workflow", d)
	}
	if r.Workflow.TestFirst && r.Merge.ContractCheck == "" {
		bad("workflow.testFirst needs merge.contractCheck: the tester's red check proves the contract (TF7)")
	}
	if m := r.Workflow.StepUp; m != "" && m != "auto" && m != "ask" && m != "off" {
		bad("workflow.stepUp %q is not one of auto, ask, off", m)
	}
	if pg := r.Workflow.PlanGate; pg != "" && pg != "ask" && pg != "auto" {
		bad("workflow.planGate %q is not one of ask, auto", pg)
	}
	if h := r.Workflow.PlanGateHours; h != 0 && (h < minPlanGateHours || h > maxPlanGateHours) {
		bad("workflow.planGateHours %d must be %d..%d", h, minPlanGateHours, maxPlanGateHours)
	}
	if sm := r.Workflow.Small; sm != nil {
		switch sm.Mode {
		case "", SmallModeOff, SmallModeShadow:
		case SmallModeLive:
			bad("workflow.small.mode live is not supported yet: use shadow or off")
		default:
			bad("workflow.small.mode %q is not one of off, shadow", sm.Mode)
		}
		if sm.MaxFiles != 0 && (sm.MaxFiles < minSmallMaxFiles || sm.MaxFiles > maxSmallMaxFiles) {
			bad("workflow.small.maxFiles %d must be %d..%d", sm.MaxFiles, minSmallMaxFiles, maxSmallMaxFiles)
		}
		if sm.MaxLines != 0 && (sm.MaxLines < minSmallMaxLines || sm.MaxLines > maxSmallMaxLines) {
			bad("workflow.small.maxLines %d must be %d..%d", sm.MaxLines, minSmallMaxLines, maxSmallMaxLines)
		}
		if sm.Budget != "" {
			bad("workflow.small.budget is not supported yet: remove it, or cap every task of the repository with workflow.budget")
		}
	}
	wfName := r.DefaultWorkflow()
	if wf, ok := c.Workflow(wfName); ok {
		if b := r.Workflow.Budget; b != "" {
			wfBudget := wf.EffectiveTier()
			if wfBudget == "" {
				wfBudget = "standard"
			}
			if !slices.Contains(tiers(), b) {
				bad("workflow.budget %q is not one of %v", b, tiers())
			} else if slices.Index(tiers(), b) > slices.Index(tiers(), wfBudget) {
				bad("workflow.budget %q exceeds workflow %s budget %q: a repository may only lower the budget (WR12)", b, wfName, wfBudget)
			}
		}
	}
	if len(r.Workflow.AddStages) > 0 {
		bad("workflow.addStages is not supported yet: define a workflow with the stages and choose it with workflow.default")
	}
	for _, name := range c.testerNeedsCheck(r) {
		bad("%s", noContractCheck(name))
	}
	for _, s := range r.Schedules {
		if s.Workflow != "" && !c.IsWorkflow(s.Workflow) {
			bad("schedule %s: workflow %q is not a workflow", s.Name, s.Workflow)
		}
	}
}

// validateWorkflowTuning checks the per-role effort and model overrides (CP9, CP10). A provider
// alias under an internal default is refused at load; under a public default, ModelFor still keeps
// it off an internal run.
func (c *Config) validateWorkflowTuning(bad func(string, ...any), name string, p HarnessProfile) {
	allRoles := c.roles()
	for _, role := range slices.Sorted(maps.Keys(p.Effort)) {
		key := "workflows." + name + ".effort." + role
		switch effort := string(p.Effort[role]); {
		case !slices.Contains(allRoles, role):
			bad("workflows.%s.effort: unknown role %q", name, role)
		case role == "implementer":
			bad("%s: the implementer's effort is not settable", key)
		case !slices.Contains([]string{"low", "medium", "high"}, effort):
			bad("%s %q is low, medium or high", key, effort)
		}
	}
	for _, role := range slices.Sorted(maps.Keys(p.Models)) {
		alias, key := string(p.Models[role]), "workflows."+name+".models."+role
		_, provider := providerModels()[alias]
		switch {
		case !slices.Contains(allRoles, role):
			bad("workflows.%s.models: unknown role %q", name, role)
			continue
		case role == "implementer":
			bad("%s: the implementer's model is not settable", key)
		case !slices.Contains(models(), alias) && !provider:
			bad("%s: %q is not a model alias", key, alias)
		case c.Defaults.DataClass == "internal" && !slices.Contains([]string{"tier-light", "tier-standard", "tier-frontier"}, alias):
			bad("%s %s: an internal task takes tier-light, tier-standard or tier-frontier", key, alias)
		case provider:
			c.needsPrice(bad, key, alias)
		}
	}
	if len(p.Models) > 0 && !c.Runs.GatewayIdentity {
		bad("workflows.%s.models needs runs.gatewayIdentity (a model gateway): the portable runtime ignores a run's model alias", name)
	}
}

// upgradeNotes is where every refusal of a removed setting points (WF13).
const upgradeNotes = "https://maku.build/docs/operate/upgrading/#workflows-name-what-runs"

// ErrCoordinationRemoved is returned when the factory's or the broker's file carries a coordination
// block, mode: off included.
var ErrCoordinationRemoved = errors.New("coordination was removed: a project groups the issues of one feature across repositories. " +
	"Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)")

// refuseRemoved names each setting of the workflows design that release N warned about and release
// N+1 refuses (WF9, WF13), with what to write instead, and a leftover coordination block, so the file
// fails on what it means rather than on an unknown field.
func refuseRemoved(top map[string]json.RawMessage) []error {
	var errs []error
	if _, ok := top["coordination"]; ok {
		errs = append(errs, ErrCoordinationRemoved)
	}
	removed := func(path, instead string) {
		errs = append(errs, fmt.Errorf("%s: %s (%s)", path, instead, upgradeNotes))
	}
	if _, ok := top["harnessProfiles"]; ok {
		removed("harnessProfiles", "renamed workflows: move the map under workflows")
	}
	var block map[string]json.RawMessage
	if json.Unmarshal(top["templates"], &block) == nil {
		if _, ok := block["trio"]; ok {
			removed("templates.trio", "removed, trio had pair's roles since the tester left it: name pair")
		}
	}
	block = nil
	if json.Unmarshal(top["triage"], &block) == nil {
		if _, ok := block["classifierURL"]; ok {
			removed("triage.classifierURL", "removed, the task classifier was never deployed and the scoper replaced it: remove the key")
		}
	}
	block = nil
	if json.Unmarshal(top["defaults"], &block) == nil {
		for _, k := range []string{"template", "tier"} {
			if _, ok := block[k]; ok {
				removed("defaults."+k, "removed, a workflow names its "+k+": remove the key")
			}
		}
	}
	var workflows map[string]map[string]json.RawMessage
	if json.Unmarshal(top["workflows"], &workflows) == nil {
		for _, name := range slices.Sorted(maps.Keys(workflows)) {
			if _, ok := workflows[name]["testFirst"]; ok {
				removed("workflows."+name+".testFirst", "removed, the tester is the repository's opt-in: set the Repository's workflow.testFirst")
			}
		}
	}
	errs = append(errs, refuseRemovedMergePolicies(top)...)
	return errs
}

// DefaultTemplate is the template of r's default workflow (WF3), pair when it names none or r is
// not served: what a task runs when nothing else names its roles.
func (c *Config) DefaultTemplate(r *Repository) string {
	if tmpl := c.TemplateFor(r.DefaultWorkflow()); tmpl != "" {
		return tmpl
	}
	return "pair"
}
