// SPDX-License-Identifier: Apache-2.0

package config

import (
	"cmp"
	_ "embed" // shipped_releases.yaml
	"fmt"
	"maps"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
	"sigs.k8s.io/yaml"
)

// WorkflowSetting is one setting of a workflow, as this config runs it. Shipped is whether it comes from Maku
// rather than from the platform's own config.
type WorkflowSetting struct {
	Key, Value string
	Shipped    bool
	// Stage is the role whose stage it changes, or "" for a setting of the whole workflow. An implementer's judge is a
	// stage of its own. Name is what it changes there, in the same word for every workflow.
	Stage, Name string
	// Tier is the tier of the runs that a model named in loops is for, "" for any.
	Tier string
}

// WorkflowNames are the workflows with a stage to run: the shipped ones, from the lightest, then the platform's own.
func (c *Config) WorkflowNames() []string {
	own := slices.DeleteFunc(slices.Sorted(maps.Keys(c.HarnessProfiles)), func(name string) bool {
		return c.HarnessProfiles[name].Template == TemplateNone || slices.Contains(shippedNames(), name)
	})
	return append(shippedNames(), own...)
}

// WorkflowSettings lists each setting of workflow name with where it comes from (WS2): the workflow's own keys, then
// its stages' in run order, then what it reads from loops. It is nil for a name that is no workflow.
func (c *Config) WorkflowSettings(name string) []WorkflowSetting {
	p, ok := c.Workflow(name)
	if !ok {
		return nil
	}
	e, wrote := c.written.workflows[name]
	based := !wrote || startsFromShipped(name, e)              // it starts from the shipped workflow
	staged := based && replacedBy(c.written.loops, name) == "" // and has its stages
	var out []WorkflowSetting
	put := func(s WorkflowSetting) {
		s.Name, s.Value = cmp.Or(s.Name, s.Key), cmp.Or(s.Value, "none")
		out = append(out, s)
	}
	add := func(key, value string, shipped bool) { put(WorkflowSetting{Key: key, Value: value, Shipped: shipped}) }
	row, stages := c.RowFor(name, p), c.CompiledStagesForProfile(name, p)
	var roles []string
	for _, s := range stages {
		roles = append(roles, s.Role)
	}
	changes := func(role string) string { // the stage that a key for role changes
		if role == "triager" && slices.Contains(roles, "scoper") { // it runs as one
			return "scoper"
		}
		return role
	}

	add("description", p.Description, based && e.Description == "")
	add("budget", cmp.Or(p.EffectiveTier(), "standard"), based && e.Budget == "")
	if x := p.Escalation; x != nil {
		add("escalation.outOfBudget", x.OutOfBudget, false)
		add("escalation.notConverged", x.NotConverged, false)
	} else {
		add("stepUp", p.StepUp, based && e.StepUp == "")
	}
	for _, role := range slices.Sorted(maps.Keys(p.Models)) {
		put(WorkflowSetting{Stage: changes(role), Name: "model", Key: "models." + role, Value: string(p.Models[role]), Shipped: based && e.Models[role] == ""})
	}
	for _, role := range slices.Sorted(maps.Keys(p.Effort)) {
		put(WorkflowSetting{Stage: changes(role), Name: "effort", Key: "effort." + role, Value: string(p.Effort[role]), Shipped: based && e.Effort[role] == ""})
	}

	loop := c.LoopFor(row)
	add("stages", strings.Join(roles, ", "), staged)
	for _, s := range stages {
		o, stage := e.Overrides[s.Role], s.Role
		set := func(key string, value any, overridden bool) {
			name, _, _ := strings.Cut(key, ".")
			put(WorkflowSetting{Stage: stage, Name: name, Key: s.Role + "." + key, Value: fmt.Sprint(value), Shipped: staged && !overridden})
		}
		switch s.Role {
		case "scoper":
			split, gate := SplitDef{MaxParts: 1}, GateDef{} // 1: never split
			if s.Split != nil {
				split = *s.Split
			}
			if s.Gate != nil {
				gate = *s.Gate
			}
			set("split.maxParts", split.MaxParts, o.Split != nil)
			set("gate.when", gate.When, false)
		case "tester":
			set("when", cmp.Or(s.When, "always"), false)
		case "implementer":
			set("checks", on(s.Checks), o.Checks != nil)
			set("search", s.Search, o.Search != nil)
			set("stall", loop != nil, o.Stall != nil)
			if s.Judge != "" {
				stage = "judge"
			}
			set("judge", s.Judge, o.Judge != nil)
			if s.Judge != "" {
				set("maxRounds", loop.Continuations, o.MaxRounds != nil)
			}
		case "triager": // it only proposes: nothing to set
		default: // the reviewer, or a read role of the platform's own
			set("maxRounds", s.MaxRounds, o.MaxRounds != nil)
		}
	}

	// from is the loops row that sets a key the workflow reads: its own, else default's.
	from := func(set func(Loop) bool) string {
		if set(c.Loops[row]) {
			return row
		}
		return "default"
	}
	if loop != nil {
		steps := func(l Loop) bool { return l.StallSteps != nil }
		at := "default" // the one row a workflow written as stages reads them from
		if len(p.Stages) == 0 {
			at = from(steps)
		}
		put(WorkflowSetting{Stage: "implementer", Name: "stallSteps", Key: "loops." + at + ".stallSteps",
			Value: fmt.Sprint(loop.StallSteps), Shipped: !steps(c.written.loops[at])})
	}
	models := c.rowOf(row).Models
	for _, role := range slices.Sorted(maps.Keys(models)) {
		stage := changes(role)
		if p.Models[role] != "" || p.Models[stage] != "" || !slices.Contains(roles, stage) { // the workflow's own model wins (ModelFor)
			continue
		}
		for _, tier := range slices.Sorted(maps.Keys(models[role])) {
			named := func(l Loop) bool { return l.Models[role][tier] != "" }
			at := from(named)
			put(WorkflowSetting{Stage: stage, Name: "model", Tier: tier, Key: fmt.Sprintf("loops.%s.models.%s.%s", at, role, tier),
				Value: string(models[role][tier]), Shipped: !named(c.written.loops[at])})
		}
	}
	return out
}

// OtherTier is where a reviewer runs, on the budget tier the implementer did not (§3).
func OtherTier(tier string) string {
	if tier == "frontier" {
		return "standard"
	}
	return "frontier"
}

// StageTier is the tier that role's run gets in workflow name, for a task with the workflow's own budget. Its model is
// the run's when nothing names another.
func (c *Config) StageTier(name, role string) string {
	tier := c.TaskTier(nil, name, "standard")
	switch {
	case role == "scoper":
		// One that may split plans every part too: it runs at the higher of the task's tier and planTier.
		splits := slices.ContainsFunc(c.CompiledStages(name), func(s StageDef) bool { return s.Role == role && s.Split != nil })
		plan := c.Scoper.PlanTierOr()
		if !splits || c.Scoper.PlanTier != "" && slices.Index(tiers(), plan) > slices.Index(tiers(), tier) {
			return plan
		}
	case role == "reviewer" || c.IsCustomReadRole(role):
		return OtherTier(tier)
	}
	return tier
}

//go:embed shipped_releases.yaml
var shippedReleasesYAML []byte

// shippedRelease is the shipped workflows as a release that changed one had them, with the shipped loops row.
type shippedRelease struct {
	Version string `json:"version"`
	// Replaced is the rule until v0.67 (WS1): what a config wrote for a shipped workflow took the whole one's place.
	Replaced  bool                      `json:"replaced,omitempty"`
	Workflows map[string]HarnessProfile `json:"workflows"`
	Loops     map[string]Loop           `json:"loops"`
}

// shippedReleases are the entries of shipped_releases.yaml, the oldest first.
func shippedReleases() ([]shippedRelease, error) {
	var out []shippedRelease
	if err := yaml.UnmarshalStrict(shippedReleasesYAML, &out); err != nil {
		return nil, fmt.Errorf("shipped_releases.yaml: %w", err)
	}
	return out, nil
}

// ShippedChange is a setting that a workflow of this config takes from Maku, and that an upgrade changes.
type ShippedChange struct {
	Workflow, Key, From, To string
	// Release is the one that gave the setting its new value.
	Release string
}

// ShippedChanges are the settings this config takes from Maku that are no longer what they were in release since, such
// as v0.67.0 (WS2): one that a release changed, or one that its own entry left out until v0.67. What the platform writes
// itself is never one.
func (c *Config) ShippedChanges(since string) ([]ShippedChange, error) {
	releases, err := shippedReleases()
	if err != nil {
		return nil, err
	}
	return c.changesSince(releases, since)
}

func (c *Config) changesSince(releases []shippedRelease, since string) ([]ShippedChange, error) {
	v := "v" + strings.TrimPrefix(since, "v")
	if !semver.IsValid(v) {
		return nil, fmt.Errorf("%q is not a release such as %s", since, releases[0].Version)
	}
	for len(releases) > 1 && semver.Compare(releases[1].Version, v) <= 0 {
		releases = releases[1:] // the first one left is what since shipped
	}
	if base, _, _ := strings.Cut(v, "-"); semver.Compare(releases[0].Version, base) > 0 { // its pre-releases shipped the oldest entry too
		return nil, fmt.Errorf("the shipped workflows are recorded from %s on, and %s is older: use --since %[1]s", releases[0].Version, since)
	}
	var out []ShippedChange
	for _, name := range c.WorkflowNames() {
		var keys []string // as the newest release lists them, then the ones that are gone
		taken := make([]map[string]string, len(releases))
		for i := len(releases) - 1; i >= 0; i-- {
			taken[i] = map[string]string{}
			for _, s := range c.under(releases[i]).WorkflowSettings(name) {
				if releases[i].Replaced { // whoever wrote it then: what counts is that Maku gives it now
					s.Shipped = slices.Contains(keys, s.Key)
				}
				if !s.Shipped {
					continue
				}
				taken[i][s.Key] = s.Value
				if !slices.Contains(keys, s.Key) {
					keys = append(keys, s.Key)
				}
			}
		}
		for _, key := range keys {
			ch := ShippedChange{Workflow: name, Key: key, From: cmp.Or(taken[0][key], "none"), To: cmp.Or(taken[len(taken)-1][key], "none")}
			if ch.From == ch.To {
				continue
			}
			for i := 1; i < len(taken); i++ {
				if taken[i][key] != taken[i-1][key] {
					ch.Release = releases[i].Version
				}
			}
			out = append(out, ch)
		}
	}
	return out, nil
}

// UpgradeChanged is whether an upgrade took workflow name from version was to the one it has: what the platform writes
// today, over the shipped workflows of an earlier release, is version was (WP2). If not, the platform changed it.
func (c *Config) UpgradeChanged(name, was string) bool {
	releases, err := shippedReleases()
	return err == nil && c.upgradeChanged(releases, name, was)
}

func (c *Config) upgradeChanged(releases []shippedRelease, name, was string) bool {
	return slices.ContainsFunc(releases, func(r shippedRelease) bool { return c.under(r).WorkflowHash(name) == was })
}

// under is c with the shipped workflows of release r in place of this one's.
func (c *Config) under(r shippedRelease) *Config {
	past := *c
	past.Loops = maps.Clone(c.Loops)
	if _, ok := c.written.loops["default"]; !ok {
		past.Loops["default"] = r.Loops["default"]
	}
	if !r.Replaced {
		past.defaultStallSteps = r.Loops["default"].StallSteps
	}
	past.HarnessProfiles = overShipped(c.written.workflows, shippedBases(r.Workflows, c.written.loops, c.canSplit()))
	if r.Replaced {
		past.replaceShipped(r.Workflows)
	}
	return &past
}

// replaceShipped makes c run each shipped workflow it changes as the releases until v0.67 did: its entry alone, or the
// older form of one that a loops row touches. An entry with overrides, which those releases refuse, stays as it is.
func (c *Config) replaceShipped(shipped map[string]HarnessProfile) {
	_, all := c.written.loops["default"]
	for _, name := range shippedNames() {
		e, wrote := c.written.workflows[name]
		_, own := c.written.loops[name]
		switch {
		case len(e.Overrides) > 0:
		case wrote:
			c.HarnessProfiles[name] = e
		case own || all:
			c.HarnessProfiles[name] = legacyShippedProfile(name, shipped[name], own)
		}
	}
	c.keepCarefulTester()
}
