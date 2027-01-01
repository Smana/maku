// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"slices"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/projectview"
	"github.com/Smana/maku/internal/projectwire"
)

// handoffChange is what a check changes of a stored plan: one of its issues, or every one when Issue is 0.
type handoffChange struct {
	Issue    int     `json:"issue,omitempty"`
	Workflow *string `json:"workflow,omitempty"`
	Outcome  *string `json:"outcome,omitempty"`
}

// edit is plan with set done to each issue that c changes.
func (c handoffChange) edit(plan intake.Plan, set func(*intake.Issue)) *intake.Plan {
	out := clonePlanForEdit(plan)
	for i := range out.Issues {
		if c.Issue == 0 || c.Issue == i+1 {
			set(&out.Issues[i])
		}
	}
	return &out
}

// inProject reports whether plan is started as a project is (startInProject): its issues have an amount each, and the
// factory counts them. A factory with no model prices counts none: there, a plan of one repository into a project
// that exists starts as it does outside one, and its issues are linked as they are filed.
func inProject(project *handoffProject, plan intake.Plan) bool {
	return makesProject(plan) || len(plan.Repositories()) > 1 ||
		project != nil && slices.ContainsFunc(plan.Issues, func(is intake.Issue) bool { return is.CeilingUSD > 0 })
}

// planPage is where a person reads a plan that is started as a project is, and starts it.
func (s *Server) planPage(id string) string {
	return stringsTrimRightSlash(s.PublicURL) + "/plans/" + id
}

func stringsTrimRightSlash(u string) string {
	for len(u) > 0 && u[len(u)-1] == '/' {
		u = u[:len(u)-1]
	}
	return u
}

// priced is plan with the amount of each issue: the most that one may cost with its workflow, as the factory counts
// it. A plan that only runs as a project is refused where the factory has no model prices.
func (s *Server) priced(ctx context.Context, p authn.Principal, plan intake.Plan) (intake.Plan, error) {
	if s.Catalogue == nil {
		return plan, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
	}
	usd := make([]float64, len(plan.Issues))
	for i, is := range plan.Issues {
		cat, err := s.Catalogue.Get(ctx, p, plan.Home(is), "")
		if err != nil {
			return plan, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
		}
		usd[i] = cat.Profiles[workflowOf(is, cat)].CeilingUSD
	}
	switch {
	case !slices.Contains(usd, 0):
		return intake.Priced(plan, usd), nil
	case inProject(nil, plan):
		return plan, errMeterUnpriced
	}
	return plan, nil
}

// workflowOf is the workflow that is runs in the repository of cat: its own, or that repository's default.
func workflowOf(is intake.Issue, cat catalogue.Catalogue) string {
	return cmp.Or(is.Profile, cat.DefaultWorkflow)
}

// approval is plan as the person approves it: the page of its project, before that runs. why is what keeps them from
// starting any of it, empty when they may start some.
func (s *Server) approval(ctx context.Context, p authn.Principal, plan intake.Plan, project *handoffProject, filed []handoffFiled) (out projectwire.Plan, why string, err error) {
	if s.Catalogue == nil {
		return out, "", (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
	}
	cats, may := map[string]catalogue.Catalogue{}, map[string]bool{}
	for _, name := range plan.Repositories() {
		cat, err := s.Catalogue.Get(ctx, p, name, "")
		if err != nil {
			return out, "", (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
		}
		cats[name] = cat
		r := projectwire.PlanRepository{Repository: cat.Repository}
		switch ok, no := s.canStart(ctx, p, name); {
		case ok && (cat.Maintainer || cat.Starter):
			r.CanStart, may[name] = true, true
		case no == startNotOffered: // keep startNotOffered distinct from NotMaintainer
			r.CanStartWhy, why = startNotOffered, cmp.Or(why, startNotOffered)
		case ok: // someone else starts it
			r.CanStartWhy, r.Starters, why = projectwire.NotMaintainer, cat.Starters, cmp.Or(why, startNotMaintainer)
		default: // what a Start leaves out must be known
			return out, "", intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
		}
		if cat.Maintainer {
			r.Workflows = planWorkflows(cat)
		}
		out.Repositories = append(out.Repositories, r)
	}
	if len(may) > 0 {
		why = ""
	}

	on := map[int]handoffFiled{}
	for _, f := range filed {
		on[f.Index] = f
	}
	issues := make([]projectview.Planned, len(plan.Issues))
	left := len(filed) < len(plan.Issues) || (makesProject(plan) && project == nil)
	for i, is := range plan.Issues {
		cat := cats[plan.Home(is)]
		row := projectwire.PlanIssue{Index: i + 1, Repository: cat.Repository, Title: is.Title, Workflow: workflowOf(is, cat), MicroUSD: config.MicroUSD(is.CeilingUSD)}
		if o := intake.NormalizeOutcome(is.Outcome); o != intake.OutcomeChange {
			row.Outcome = o
		}
		f, done := on[i+1]
		if done {
			row.Filed = &projectwire.PlanFiled{Issue: f.Issue, URL: f.URL}
		}
		issues[i] = projectview.Planned{PlanIssue: row, After: is.DependsOn, ToStart: !done || f.ToStart}
		left = left || f.ToStart && may[plan.Home(is)]
	}

	own := cats[plan.Repository].Repository
	if project != nil {
		out.Project = projectwire.PlanProject{ID: project.ID, Title: project.Title, Repository: project.Repository, URL: project.URL, Issue: project.Issue}
	}
	if makesProject(plan) {
		out.Project.Title, out.Project.Body, out.Project.Repository = plan.NewProject.Title, plan.NewProject.Body, own
	}
	if out.Started = !left; out.Started && project != nil && project.ID == "" { // its Start made it, under the name that the factory gives an umbrella issue's
		project.ID = taskid.Name(taskid.ProjectKey(own, project.Issue))
		out.Project.ID = project.ID
	}
	return projectview.PlanOf(out, issues, func(repository string) string {
		for _, cat := range cats {
			if cat.Repository == repository {
				return map[string]string{catalogue.ReleasesSeen: factoryv1.ReleaseWaiting, catalogue.ReleasesUnseen: factoryv1.ReleaseUnseen}[cat.Releases]
			}
		}
		return ""
	}), why, nil
}

// planWorkflows are the workflows that an issue may be given in the repository of cat, its default first.
func planWorkflows(cat catalogue.Catalogue) []projectwire.PlanWorkflow {
	names := cat.Workflows()
	if !slices.Contains(names, cat.DefaultWorkflow) {
		names = append([]string{cat.DefaultWorkflow}, names...)
	}
	out := make([]projectwire.PlanWorkflow, len(names))
	for i, name := range names {
		pr := cat.Profiles[name]
		out[i] = projectwire.PlanWorkflow{Name: name, Description: pr.Description, MicroUSD: config.MicroUSD(pr.CeilingUSD)}
	}
	return out
}
