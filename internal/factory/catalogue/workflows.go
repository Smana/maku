// SPDX-License-Identifier: Apache-2.0

package catalogue

import (
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// Workflow is one of the factory's workflows, as the Workflows page shows it.
type Workflow = offer.Workflow

// WorkflowStage is a stage of a Workflow, with where each setting comes from.
type WorkflowStage = offer.WorkflowStage

// WorkflowList is every Workflow, with the Choices that a change to one has.
type WorkflowList = offer.WorkflowList

// Choices are the models that a change to a stage may name.
type Choices = offer.Choices

// Workflows are the factory's workflows, from the lightest, then the platform's own by name, as a person who reads the
// readable repositories sees them: no other one is named.
func Workflows(cfg *config.Config, readable []string) []Workflow {
	out := []Workflow{}
	for _, name := range cfg.WorkflowNames() {
		if w, ok := WorkflowOf(cfg, readable, name); ok {
			out = append(out, w)
		}
	}
	return out
}

// WorkflowOf is the one of Workflows called name, false when cfg has none.
func WorkflowOf(cfg *config.Config, readable []string, name string) (Workflow, bool) {
	p, ok := cfg.Workflow(name)
	if !ok {
		return Workflow{}, false
	}
	settings := cfg.WorkflowSettings(name)
	o := profileOf(cfg, nil, name, p) // for no repository: the workflow as it is written
	w := Workflow{Name: name, Description: o.Description, CeilingUSD: o.CeilingUSD, StepUp: o.StepUp,
		StepUpCeilingUSD: o.StepUpCeilingUSD, Escalation: o.Escalation, From: origins(settings, "", "")}
	if o.Offered { // else triage chooses them
		for _, s := range cfg.CompiledStages(name) {
			w.Stages = append(w.Stages, stageOf(cfg, name, o.Template, s, settings))
			if s.Judge != "" {
				w.Stages = append(w.Stages, judgeOf(cfg, name, p, settings))
			}
		}
	}
	for _, repo := range readable {
		if rc := cfg.RepositoryFor(repo); rc != nil && rc.DefaultWorkflow() == name {
			w.DefaultIn = append(w.DefaultIn, rc.Name)
		}
	}
	return w, true
}

// origins is where each setting of stage comes from, for its runs at tier; stage "" is the workflow itself.
func origins(settings []config.WorkflowSetting, stage, tier string) map[string]string {
	out := map[string]string{}
	for _, s := range settings {
		switch _, set := out[s.Name]; {
		case s.Stage != stage, s.Tier != "" && s.Tier != tier:
		case set: // the first one wins, as for a run
		case s.Name == "gate": // it changes nothing: the repository's planGate decides
		case s.Shipped:
			out[s.Name] = offer.FromShipped
		default:
			out[s.Name] = offer.FromYours
		}
	}
	return out
}

// stageOf is stage s of workflow name, whose template is template, with what its runs get.
func stageOf(cfg *config.Config, name, template string, s config.StageDef, settings []config.WorkflowSetting) WorkflowStage {
	st := WorkflowStage{Stage: Stage{Role: s.Role, When: s.When, Search: s.Search, Rounds: s.MaxRounds}, Tier: cfg.StageTier(name, s.Role)}
	st.From = origins(settings, s.Role, st.Tier)
	if s.Split != nil {
		st.MaxParts = s.Split.MaxParts
	}
	if s.Role == "implementer" {
		p, _ := cfg.Workflow(name)
		st.Rounds, st.Checks = 0, p.EffectiveChecks() // its judge has the rounds
		if loop := cfg.LoopFor(cfg.RowFor(name, p)); loop != nil {
			st.StallSteps = loop.StallSteps
		}
	}

	model, from := modelOf(cfg, name, template, s.Role, st.Tier, "public")
	if private, _ := modelOf(cfg, name, template, s.Role, st.Tier, "internal"); private != model {
		st.PrivateModel = private
	}
	st.Model = model
	if from != "" {
		st.From["model"] = from
	}
	st.Effort, from = effortOf(cfg, name, s.Role, settings)
	if from != "" {
		st.From["effort"] = from
	}
	return st
}

// judgeOf is the judge of workflow p, called name: it reads the implementer's evidence within its run, before anyone
// reviews the work.
func judgeOf(cfg *config.Config, name string, p config.HarnessProfile, settings []config.WorkflowSetting) WorkflowStage {
	loop := cfg.LoopFor(cfg.RowFor(name, p))
	st := WorkflowStage{Stage: Stage{Role: "judge", Model: loop.JudgeModel, Rounds: loop.Continuations}, From: origins(settings, "judge", "")}
	if config.PublicOnly(loop.JudgeModel) {
		st.PrivateModel = config.DefaultJudge
	}
	return st
}

// modelOf is the model of role's runs in workflow name, at tier, on code of dataClass, as the reconciler gives it to
// them. from is where it comes from, or "" for a setting of the stage's own, whose origin From has.
func modelOf(cfg *config.Config, name, template, role, tier, dataClass string) (model, from string) {
	model = cfg.ModelFor(name, dataClass, role, tier)
	if model == "" && role == "scoper" { // it runs as a triager
		model = cfg.ModelFor(name, dataClass, "triager", tier)
	}
	if model != "" {
		return model, ""
	}
	if own := cfg.Roles[role].Model; own != "" && (dataClass == "public" || !config.PublicOnly(own)) {
		return own, offer.FromYours
	}
	if m := cfg.Templates[template].ReviewerModel; m != "" && role == "reviewer" {
		return m, offer.FromYours
	}
	return cfg.Tiers[tier].Model, offer.FromBudget
}

// effortOf is the effort of role's runs in workflow name, and where it comes from, as for modelOf.
func effortOf(cfg *config.Config, name, role string, settings []config.WorkflowSetting) (effort, from string) {
	if effort = cfg.EffortFor(name, role); effort != "" {
		return effort, ""
	}
	if effort = cfg.Roles[role].Effort; effort != "" {
		return effort, offer.FromYours
	}
	switch {
	case role == "scoper": // it runs as a triager
		effort = cfg.EffortFor(name, "triager")
	case cfg.IsCustomReadRole(role): // and a role of the platform's own as a reviewer
		effort, from = cfg.EffortFor(name, "reviewer"), origins(settings, "reviewer", "")["effort"]
	}
	if effort == "" {
		return "high", offer.FromAgent
	}
	return effort, from
}
