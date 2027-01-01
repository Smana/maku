// SPDX-License-Identifier: Apache-2.0

// Package offer is the catalogue's shape: what a repository offers at intake, as the factory serves
// it and every reader decodes it, the workflows as their page shows them, and the merge outcome a
// class's mode gives. catalogue builds it from the factory config and re-exports every name here;
// readers such as intake and roomview import this leaf so they pull in no factory config, and with
// it no Kubernetes package.
package offer

import (
	"maps"
	"slices"
)

// The modes a class is in, as the gate reads it. A class the gate does not arm at all (the gate is
// off for the whole factory) is Unarmed; Off is a class a maintainer merges while the gate is on.
const (
	ModeLive    = "live"
	ModeShadow  = "shadow"
	ModeOff     = "off"
	ModeUnarmed = "unarmed"
)

// The merge outcomes Outcome returns.
const (
	OutcomeAuto       = "auto"
	OutcomeShadow     = "shadow"
	OutcomeApproval   = "approval"
	OutcomeMaintainer = "maintainer"
)

// NoTemplate is Profile.NotOffered for a profile that sets no template (P15).
const NoTemplate = "no_template"

// FromPlatform is a Catalogue's DefaultFrom when the platform chose the default workflow.
const FromPlatform = "platform"

// A Catalogue's Releases, for a repository that publishes versions: the factory sees them, or it has no merger App
// to read their checks with.
const (
	ReleasesSeen   = "seen"
	ReleasesUnseen = "unseen"
)

// Catalogue is one repository's offer, as one caller sees it. Since the workflow left the class
// (WF4), every class offers the same workflows: Profiles, DefaultWorkflow first.
type Catalogue struct {
	Repository     string      `json:"repository"`
	Generations    Generations `json:"generations"`
	Evaluation     Evaluation  `json:"evaluation"`
	ApproveToMerge bool        `json:"approveToMerge"`
	Maintainer     bool        `json:"maintainer"`
	// Starter is whether the caller may start a task here: a maintainer, or anyone with write
	// access where access.start: write is in effect (developer review gap 1). The factory sets it.
	Starter bool `json:"starter,omitempty"`
	// Starters are the repository's maintainers, for a person who may not start a task here: whom to ask.
	Starters []string `json:"starters,omitempty"`
	// Releases says that another repository's issue waits for a version of this one and not for a merge, and how the
	// factory learns of it: ReleasesSeen or ReleasesUnseen. Empty where a merge is enough.
	Releases string  `json:"releases,omitempty"`
	Classes  []Class `json:"classes"`
	// DefaultWorkflow is the workflow a task runs when no label names one: the repository's
	// workflow.default (WF3).
	DefaultWorkflow string `json:"defaultWorkflow"`
	// DefaultFrom is where DefaultWorkflow comes from (WS3): the repository's own file that chose it, or
	// FromPlatform. A factory that reads no choice from that file does not send it.
	DefaultFrom string `json:"defaultFrom,omitempty"`
	// Profiles are the factory's workflows by name, none excepted (WF1).
	Profiles map[string]Profile `json:"profiles"`
	// Outcomes are the task outcomes this factory offers (phase F): change by default.
	Outcomes []string `json:"outcomes,omitempty"`
	// Principal is a sponsored caller's own caps (api.sponsored), set only when one asks: the
	// broker reads them here and holds none of its own (v5 §2.3).
	Principal *PrincipalCaps `json:"principal,omitempty"`
}

// PrincipalCaps are a sponsored principal's per-request ceiling and daily breaker, in USD.
type PrincipalCaps struct {
	MaxCostUSD float64 `json:"maxCostUSD"`
	DailyUSD   float64 `json:"dailyUSD"`
}

// Generations are the object generations the catalogue was built from: the Factory's, the
// Repository's, and each bound class's own MergePolicy's (B19). Zero means the file served it.
type Generations struct {
	Factory       int64            `json:"factory"`
	Repository    int64            `json:"repository"`
	MergePolicies map[string]int64 `json:"mergePolicies,omitempty"`
}

// Evaluation is the factory's team evaluation: whether the scoper's recommendation is used, the
// control cohort's share, and the workflow the treatment cohort runs ("" for the floor, WF8).
type Evaluation struct {
	Mode           string `json:"mode"`
	ControlPercent int    `json:"controlPercent"`
	Treatment      string `json:"treatment,omitempty"`
}

// Class is one class a repository offers at intake: how its tasks merge, and what one may spend at
// the default workflow's tier. It names no workflow (WF7).
type Class struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Mode        string  `json:"mode"` // live | shadow | off | unarmed
	CeilingUSD  float64 `json:"ceilingUSD"`
	TypicalUSD  float64 `json:"typicalUSD,omitempty"`
	TypicalOf   int     `json:"typicalOf,omitempty"`
}

// Escalation is where a workflow's failed run steps to, by signal group; "" goes to a maintainer.
type Escalation struct {
	OutOfBudget  string `json:"outOfBudget"`
	NotConverged string `json:"notConverged"`
}

// Profile is one workflow, with the roles its template runs.
type Profile struct {
	Template    string   `json:"template"`
	Roles       []string `json:"roles"`
	Tier        string   `json:"tier"`
	Checks      bool     `json:"checks"`
	TestFirst   bool     `json:"testFirst"`
	Loop        string   `json:"loop"`
	Description string   `json:"description"`
	// Escalation is where a failed run steps to; nil goes to a maintainer.
	Escalation *Escalation `json:"escalation,omitempty"`
	// Offered is whether intake may suggest or pin the profile: only one that sets a template, so
	// the roles shown are exact (P15). NotOffered says why not.
	Offered    bool   `json:"offered"`
	NotOffered string `json:"notOffered,omitempty"`
	// CeilingUSD is the task ceiling of the tier the workflow resolves to (WR3).
	CeilingUSD float64 `json:"ceilingUSD"`
	// StepUp and StepUpCeilingUSD name the workflow and ceiling this workflow steps up to (phase C); none where the
	// repository's workflow.stepUp is off. StepUpAsks is whether it is ask: a maintainer takes the step.
	StepUp           string  `json:"stepUp,omitempty"`
	StepUpCeilingUSD float64 `json:"stepUpCeilingUSD,omitempty"`
	StepUpAsks       bool    `json:"stepUpAsks,omitempty"`
	// Path is the roles in run order, custom read roles included, with CI and merge gate appended
	// for PR workflows (WR3). Roles stays the template's, for pin and suggestion checks.
	Path []string `json:"path,omitempty"`
	// Stages are the stages the repository's tasks run, in run order, each with its settings; none when triage
	// chooses them.
	Stages []Stage `json:"stages,omitempty"`
}

// Stage is one stage of a workflow, with the settings a person chooses a workflow by.
type Stage struct {
	Role string `json:"role"`
	// When is repository.testFirst for a tester that runs only where the repository asks for its tests first.
	When string `json:"when,omitempty"`
	// Model and Effort are the workflow's own for the role: with none, its tier's model and the harness's effort.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// MaxParts is how many parts the planner may split a task in; 0 is never.
	MaxParts int32 `json:"maxParts,omitempty"`
	// Approval is whether the plan of a plan-first task waits for a person.
	Approval bool `json:"approval,omitempty"`
	// Search is whether the implementer has the code search tool.
	Search bool `json:"search,omitempty"`
	// Judge checks the implementer's work before anyone reviews it: evidence, a model alias, or "" for none.
	Judge string `json:"judge,omitempty"`
	// Rounds is how many times the judge, a reviewer or a read role may send the work back.
	Rounds int32 `json:"rounds,omitempty"`
}

// Outcome is how a task of a class in mode merges: auto (live), shadow (a maintainer merges and the
// factory records whether it would have), approval (a maintainer's approval merges it) or
// maintainer. It is the broker's to compute, never the model's (P3).
func Outcome(mode string, approveToMerge bool) string {
	switch {
	case mode == ModeLive:
		return OutcomeAuto
	case mode == ModeShadow:
		return OutcomeShadow
	case mode == ModeOff && approveToMerge:
		return OutcomeApproval
	}
	return OutcomeMaintainer
}

// Class is the offered class called name.
func (c Catalogue) Class(name string) (Class, bool) {
	i := slices.IndexFunc(c.Classes, func(cl Class) bool { return cl.Name == name })
	if i < 0 {
		return Class{}, false
	}
	return c.Classes[i], true
}

// OfferedProfiles are the workflows intake may suggest or pin for a task of class: every offered
// workflow, the default first then by name (Workflows), since the workflow left the class (WF4);
// none for a class the catalogue does not offer.
func (c Catalogue) OfferedProfiles(class string) []string {
	if _, ok := c.Class(class); !ok {
		return nil
	}
	return c.Workflows()
}

// Workflows are the workflows a maintainer may pin, each only when offered (P15): the default
// first, then the others by name.
func (c Catalogue) Workflows() []string {
	var out []string
	if p, ok := c.Profiles[c.DefaultWorkflow]; ok && p.Offered {
		out = append(out, c.DefaultWorkflow)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Profiles)) {
		if name != c.DefaultWorkflow && c.Profiles[name].Offered {
			out = append(out, name)
		}
	}
	return out
}
