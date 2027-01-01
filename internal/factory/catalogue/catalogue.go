// SPDX-License-Identifier: Apache-2.0

// Package catalogue is what a repository offers at intake, built from the accepted config snapshot:
// its classes and how each merges, and the workflows any task may run, with the roles each runs and
// the repository's default. Workflows is every workflow with each setting's origin, whatever the
// repository, for the Workflows page. It never reads GitHub.
// Its shape, the types and Outcome, lives in catalogue/offer and is re-exported here.
package catalogue

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// The modes a class is in, as the gate reads it. A class the gate does not arm at all (the gate is
// off for the whole factory) is Unarmed; Off is a class a maintainer merges while the gate is on.
const (
	ModeLive    = offer.ModeLive
	ModeShadow  = offer.ModeShadow
	ModeOff     = offer.ModeOff
	ModeUnarmed = offer.ModeUnarmed
)

// The merge outcomes Outcome returns.
const (
	OutcomeAuto       = offer.OutcomeAuto
	OutcomeShadow     = offer.OutcomeShadow
	OutcomeApproval   = offer.OutcomeApproval
	OutcomeMaintainer = offer.OutcomeMaintainer
)

// NoTemplate is Profile.NotOffered for a profile that sets no template (P15).
const NoTemplate = offer.NoTemplate

// A Catalogue's Releases.
const (
	ReleasesSeen   = offer.ReleasesSeen
	ReleasesUnseen = offer.ReleasesUnseen
)

// Catalogue is one repository's offer, as one caller sees it.
type Catalogue = offer.Catalogue

// PrincipalCaps are a sponsored principal's per-request ceiling and daily breaker, in USD.
type PrincipalCaps = offer.PrincipalCaps

// Generations are the object generations the catalogue was built from.
type Generations = offer.Generations

// Evaluation is the factory's team evaluation.
type Evaluation = offer.Evaluation

// Class is one class a repository offers at intake.
type Class = offer.Class

// Escalation is where a workflow's failed run steps to, by signal group; "" goes to a maintainer.
type Escalation = offer.Escalation

// Profile is one workflow, with the roles its template runs.
type Profile = offer.Profile

// Stage is one stage of a workflow, with its settings.
type Stage = offer.Stage

// Outcome is how a task of a class in mode merges: auto, shadow, approval or maintainer.
func Outcome(mode string, approveToMerge bool) string { return offer.Outcome(mode, approveToMerge) }

// reviewClass is the class every repository offers: the work no other class claims.
const reviewClass = "review"

// generations are the repository's, with each bound class's own policy generation (B19).
func generations(cfg *config.Config, repository string, factory, repo int64) Generations {
	g := Generations{Factory: factory, Repository: repo}
	for class, cg := range cfg.Generations.Repos[strings.ToLower(repository)].Classes {
		if g.MergePolicies == nil {
			g.MergePolicies = map[string]int64{}
		}
		g.MergePolicies[class] = cg.Policy
	}
	return g
}

// Repositories returns the served repositories — public ones and private ones whose acknowledgement
// is set — sorted (WF12).
func Repositories(cfg *config.Config) []string {
	if cfg == nil {
		return []string{}
	}
	out := make([]string, 0, len(cfg.Repos()))
	for _, r := range cfg.Repos() {
		if cfg.PrivateRefused(r.Name) {
			continue
		}
		out = append(out, r.Name)
	}
	slices.Sort(out)
	return out
}

// Build is repository's catalogue for a caller who is, or is not, one of its maintainers; false
// when the config does not serve repository. Repository carries the config's spelling.
func Build(cfg *config.Config, repository string, maintainer bool) (Catalogue, bool) {
	rc := cfg.RepositoryFor(repository)
	if rc == nil {
		return Catalogue{}, false
	}
	gateOn := cfg.NeedsMerger()
	factory, repo := cfg.GenerationsFor(rc.Name)
	mode := cfg.Evaluation.Mode
	if mode == "" {
		mode = config.EvaluationObserve
	}
	c := Catalogue{
		Repository:      rc.Name,
		Generations:     generations(cfg, rc.Name, factory, repo),
		Evaluation:      Evaluation{Mode: mode, ControlPercent: cfg.Evaluation.ControlPercent, Treatment: cfg.Evaluation.Treatment},
		ApproveToMerge:  gateOn && rc.Merge.ApproveToMerge,
		Maintainer:      maintainer,
		Classes:         []Class{},
		DefaultWorkflow: rc.DefaultWorkflow(),
		DefaultFrom:     cmp.Or(rc.Workflow.DefaultFrom, offer.FromPlatform),
		Profiles:        map[string]Profile{},
		Outcomes:        cfg.OutcomesOr(),
	}
	for name, p := range cfg.HarnessProfiles {
		if cfg.IsWorkflow(name) {
			c.Profiles[name] = profileOf(cfg, rc, name, p)
		}
	}
	classes := maps.Clone(rc.Classes)
	if _, ok := classes[reviewClass]; !ok {
		if classes == nil {
			classes = map[string]config.Class{}
		}
		classes[reviewClass] = config.Class{Description: "Anything else: a maintainer merges"}
	}
	for _, name := range slices.Sorted(maps.Keys(classes)) {
		cl := classes[name]
		if !offered(name, cl) {
			continue
		}
		c.Classes = append(c.Classes, Class{Name: name, Description: cl.Description, Mode: ModeOf(cl, gateOn), CeilingUSD: cfg.DefaultCeilingUSD(rc)})
	}
	return c, true
}

// offered is whether a class may be chosen at intake: not the factory's own revert, not another
// author's adopted pull requests, not a detector's findings.
func offered(name string, cl config.Class) bool {
	return name != "revert" && !cl.Adopted() && cl.Oracle == nil
}

func profileOf(cfg *config.Config, rc *config.Repository, name string, p config.HarnessProfile) Profile {
	tier := cfg.TaskTier(rc, name, "standard")
	tmplName := cfg.TemplateForProfile(name, p)
	out := Profile{Template: tmplName, Tier: p.EffectiveTier(), Checks: p.EffectiveChecks(), TestFirst: cfg.TestFirstIn(rc, name) && testable(cfg),
		Loop: string(p.Loop), Description: p.Description, CeilingUSD: cfg.Tiers[tier].TaskUSD}
	if mode := rc.StepUpMode(); mode != "off" {
		out.StepUp = p.StepUp
		out.StepUpAsks = mode == "ask" && (p.StepUp != "" || p.Escalation != nil)
		if cfg.IsWorkflow(p.StepUp) {
			out.StepUpCeilingUSD = cfg.Tiers[cfg.TaskTier(rc, p.StepUp, tier)].TaskUSD
		}
		if e := p.Escalation; e != nil {
			out.Escalation = &Escalation{OutOfBudget: e.OutOfBudget, NotConverged: e.NotConverged}
		}
	}
	if t, ok := cfg.Templates[tmplName]; ok && tmplName != "" {
		out.Roles = slices.Clone(t.Roles)
		out.Offered = true
		st := cfg.StagesFor(rc, name, "")
		var path []string
		if st.Plan {
			path = append(path, "scoper")
		}
		if st.Tests && testable(cfg) {
			path = append(path, "tester")
		}
		for _, role := range append(slices.Clone(t.Roles), st.ExtraRoles...) {
			if !slices.Contains(path, role) {
				path = append(path, role)
			}
		}
		if len(path) > 0 && !cfg.Investigates(tmplName) {
			path = append(path, "CI", "merge gate")
		}
		out.Path = path
		out.Stages = stagesOf(cfg, rc, name, p)
	} else {
		out.NotOffered = NoTemplate
	}
	return out
}

// testable: a tester writes tests for public tasks only, and an issue's task takes the factory's own data class.
func testable(cfg *config.Config) bool { return cfg.Defaults.DataClass == "public" }

// stagesOf is what workflow p, called name, runs on rc. A tester that does not run there is left out.
func stagesOf(cfg *config.Config, rc *config.Repository, name string, p config.HarnessProfile) []Stage {
	var out []Stage
	for _, s := range cfg.CompiledStagesForProfile(name, p) {
		st := Stage{Role: s.Role, When: s.When, Search: s.Search, Judge: s.Judge, Rounds: s.MaxRounds, Effort: cfg.EffortFor(name, s.Role)}
		st.Model = cfg.ModelFor(name, cfg.Defaults.DataClass, s.Role, "") // no tier: the workflow's own choice, or none
		switch s.Role {
		case "scoper":
			if s.Split != nil {
				st.MaxParts = s.Split.MaxParts
			}
			st.Approval = rc.PlanGateMode() == "ask" // of any plan-first task, whatever the stage's own gate says
		case "tester":
			if !cfg.TestFirstIn(rc, name) || !testable(cfg) {
				continue
			}
		case "implementer":
			st.Rounds = 0
			if s.Judge != "" { // only its judge sends the work back
				if lp := cfg.LoopFor(cfg.RowFor(name, p)); lp != nil {
					st.Rounds = lp.Continuations
				}
			}
		}
		out = append(out, st)
	}
	return out
}

// ModeOf is the gate's outcome for a class: live arms, shadow decides and never arms, neither is a
// maintainer's merge (R32). With the gate off for the whole factory nothing is armed: unarmed.
func ModeOf(c config.Class, gateOn bool) string {
	switch {
	case !gateOn:
		return ModeUnarmed
	case c.Live:
		return ModeLive
	case c.Shadow:
		return ModeShadow
	}
	return ModeOff
}
