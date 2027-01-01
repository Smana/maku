// SPDX-License-Identifier: Apache-2.0

package stages

import (
	"cmp"
	"math"
	"slices"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// Price is what tokens cost, in micro-USD, on the model that alias names for code of dataClass; false when it has no
// price.
type Price func(alias, dataClass string, tokens v1alpha1.TokenKinds) (int64, bool)

// Estimate is what a change to a workflow does to the cost of a task, if it uses as many tokens as the last ones did.
type Estimate struct {
	// Tasks is how many ended tasks the tokens are from.
	Tasks int `json:"tasks"`
	// USDPerTask is what a task costs more, or less below 0, on the models that changed. It is absent when none did, or
	// none that can be priced.
	USDPerTask *float64 `json:"usdPerTask,omitempty"`
	// Unknown are the changes that past tokens do not price.
	Unknown []StageSetting `json:"unknown,omitempty"`
}

// StageSetting is a setting of a stage, by its name in a stage's from; "stages" is the stage itself, new or gone.
type StageSetting struct {
	Stage string `json:"stage"`
	Name  string `json:"name"`
	// Unpriced is the model that has no price, and CountedWith the judge or the search whose tokens are counted with the
	// stage's own, when that is why an estimate leaves it out.
	Unpriced    string `json:"unpriced,omitempty"`
	CountedWith string `json:"countedWith,omitempty"`
}

// EstimateOf prices a workflow's change from before to after on the tokens of the newest tasks that ended in it, at
// most last. It is nil for a workflow whose stages triage chooses for each task.
func EstimateOf(cfg *config.Config, before, after offer.Workflow, tasks []v1alpha1.Task, last int, price Price) *Estimate {
	if len(before.Stages) == 0 || len(after.Stages) == 0 {
		return nil
	}
	changed := changesOf(before, after)
	ended := lastIn(cfg, before.Name, tasks, last, func(r v1alpha1.RunRecord) bool {
		return ownTokens(r) || !slices.Contains(changed, StageSetting{Stage: roleOf(r), Name: "model"})
	})
	e, micro := &Estimate{Tasks: len(ended)}, int64(0)
	for _, s := range changed {
		if s.Name == "model" && s.CountedWith == "" {
			was, _ := stageIn(before, s.Stage)
			now, _ := stageIn(after, s.Stage)
			more, unpriced, ok := repriced(was, now, ended, price)
			if ok {
				micro += more
				e.USDPerTask = new(math.Round(float64(micro)/float64(len(ended))/100) / 1e4)
				continue
			}
			s.Unpriced = unpriced
		}
		e.Unknown = append(e.Unknown, s)
	}
	return e
}

// countedWith is what works on a model of its own inside the runs of stage s of w, so that nobody tells its tokens from
// theirs: an implementer's judge, or its code search.
func countedWith(w offer.Workflow, s offer.WorkflowStage) string {
	_, judged := stageIn(w, "judge")
	switch {
	case s.Role != "implementer":
	case judged:
		return "judge"
	case s.Search:
		return "search"
	}
	return ""
}

// ownTokens is whether the tokens of run r are known by kind, and are all its stage's own: one model served them, and no
// judge. A run on private code may have a summary of its conversation made on a light model.
func ownTokens(r v1alpha1.RunRecord) bool {
	return r.JudgeMicroUSD == 0 && len(r.Provenance.ServedModels) < 2 && (r.Tokens == 0 || r.TokensByKind != v1alpha1.TokenKinds{})
}

// changesOf are the settings that differ between two versions of a workflow, a stage at a time.
func changesOf(before, after offer.Workflow) []StageSetting {
	var out []StageSetting
	for i, s := range slices.Concat(after.Stages, before.Stages) {
		was, had := stageIn(before, s.Role)
		now, has := stageIn(after, s.Role)
		model, whole := "model", "stages"
		if s.Role == "judge" { // it is a setting of the implementer's
			model, whole = s.Role, s.Role
		}
		switch {
		case i >= len(after.Stages) && has: // compared already
			continue
		case had != has:
			out = append(out, StageSetting{Stage: s.Role, Name: whole})
			continue
		}
		for _, setting := range []struct {
			name    string
			changed bool
		}{
			{model, was.Model != now.Model || was.PrivateModel != now.PrivateModel}, {"effort", was.Effort != now.Effort},
			{"split", was.MaxParts != now.MaxParts}, {"when", was.When != now.When}, {"checks", was.Checks != now.Checks},
			{"search", was.Search != now.Search}, {"stall", was.StallSteps != now.StallSteps}, {"maxRounds", was.Rounds != now.Rounds},
		} {
			if setting.changed {
				c := StageSetting{Stage: s.Role, Name: setting.name}
				if c.Name == "model" {
					c.CountedWith = countedWith(before, was)
				}
				out = append(out, c)
			}
		}
	}
	return out
}

// stageIn is the stage of w that role runs, false when it has none.
func stageIn(w offer.Workflow, role string) (offer.WorkflowStage, bool) {
	i := slices.IndexFunc(w.Stages, func(s offer.WorkflowStage) bool { return s.Role == role })
	if i < 0 {
		return offer.WorkflowStage{}, false
	}
	return w.Stages[i], true
}

// taskRuns is a task that ended in a workflow, with the runs it had there and those of its parts.
type taskRuns struct {
	dataClass string
	runs      []v1alpha1.RunRecord
}

// lastIn are the newest tasks that ended in workflow name, at most last, each with every run told: not a review or a
// report, which its stages do not run.
func lastIn(cfg *config.Config, name string, tasks []v1alpha1.Task, last int, told func(v1alpha1.RunRecord) bool) []taskRuns {
	in := func(t *v1alpha1.Task) []v1alpha1.RunRecord {
		if p := t.Status.Profile; p == nil || p.Name != name {
			return nil
		}
		return t.Status.Runs[min(int(t.Status.RunsBeforeStep), len(t.Status.Runs)):]
	}
	parts := map[string][]v1alpha1.RunRecord{} // a part runs its parent's workflow, and names none
	for i := range tasks {
		if p := tasks[i].Spec.Parent; p != nil {
			parts[p.Task] = append(parts[p.Task], tasks[i].Status.Runs...)
		}
	}
	var out []taskRuns
	for _, t := range newestEnded(tasks) {
		runs := in(&t)
		switch {
		case len(out) == last:
			return out
		case len(runs) == 0, t.Spec.Parent != nil, cfg.Investigates(t.Spec.Template), cfg.ReviewsOnly(t.Spec.Template):
			continue
		}
		runs = slices.Concat(runs, parts[t.Name])
		if !slices.ContainsFunc(runs, func(r v1alpha1.RunRecord) bool { return !told(r) }) {
			out = append(out, taskRuns{t.Spec.DataClass, runs})
		}
	}
	return out
}

// roleOf is the role that a run has in its workflow.
func roleOf(r v1alpha1.RunRecord) string { return cmp.Or(r.Persona, r.Role) }

// repriced is what the runs of stage was, in tasks, cost more on now's model than on its own, in micro-USD. It is false
// when the stage never ran, or when one of the models has no price: unpriced is its name.
func repriced(was, now offer.WorkflowStage, tasks []taskRuns, price Price) (micro int64, unpriced string, ok bool) {
	on := func(s offer.WorkflowStage, dataClass string) string {
		if dataClass == "public" {
			return s.Model
		}
		return cmp.Or(s.PrivateModel, s.Model)
	}
	for _, t := range tasks {
		from, to := on(was, t.dataClass), on(now, t.dataClass)
		for _, r := range t.runs {
			if roleOf(r) != was.Role {
				continue
			}
			ok = true
			if from == to {
				continue
			}
			more, priced := price(to, t.dataClass, r.TokensByKind)
			if !priced {
				return 0, to, false
			}
			less, priced := price(from, t.dataClass, r.TokensByKind)
			if !priced {
				return 0, from, false
			}
			micro += more - less
		}
	}
	return micro, "", ok
}
