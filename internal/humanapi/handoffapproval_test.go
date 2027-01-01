// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/store"
)

// acmeWith is acme's factory with its answers changed.
func acmeWith(change func(*catalogue.Catalogue)) option {
	return withCatalogue(acmeCatalogue{change: change})
}

// stepRows is a plan's steps as a test reads them: what is released before each, then its issues with their workflow,
// their amount and what they wait for.
func stepRows(a *projectwire.Plan) []string {
	var out []string
	for _, step := range a.Steps {
		for _, r := range step.Releases {
			out = append(out, fmt.Sprintf("%d %s %s", step.Number, r.Title, r.Text))
		}
		for _, is := range step.Issues {
			row := fmt.Sprintf("%d %s %s: %s, $%.2f", step.Number, is.Repository, is.Title, is.Workflow, float64(is.MicroUSD)/1e6)
			for _, more := range []string{is.Outcome, is.Waits} {
				if more != "" {
					row += ", " + more
				}
			}
			out = append(out, row)
		}
	}
	return out
}

func TestACheckShowsThePlanAsItsProjectWill(t *testing.T) {
	r := newProjectRig(t, outcomePlan(), acmeWith(func(c *catalogue.Catalogue) {
		if c.Repository == "Acme/app" {
			c.Releases = catalogue.ReleasesSeen
		}
	}))
	var got handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &got)
	a := got.Approval
	if a == nil || !got.CanStart {
		t.Fatalf("the check = %+v", got)
	}
	want := []string{
		"1 Acme/app importer: read a file: standard, $5.10, plan-first",
		"2 You release app once its issue is merged. Maku sees the new version by itself.",
		"2 acme/web pages: a page to import: standard, $5.10, Waits for an app release",
		"3 acme/docs docs: a guide to import: careful, $13.60, Waits for “pages: a page to import” and an app release",
	}
	if rows := stepRows(a); !slices.Equal(rows, want) {
		t.Errorf("the steps are\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	if want := "Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes."; !slices.Equal(a.Does, []string{want}) {
		t.Errorf("Start does %q, want %q", a.Does, want)
	}
	if a.Label != "Start 3 issues, up to $23.80" || a.Issues != 3 || a.MicroUSD != 23_800_000 || got.Plan.Budget.CeilingUSD != 23.8 {
		t.Errorf("the button says %q for %d issues and %d, and the plan %+v", a.Label, a.Issues, a.MicroUSD, got.Plan.Budget)
	}
	if want := (projectwire.PlanProject{Title: "Ship the importer", Body: "One importer, its page and its guide.", Repository: "Acme/app"}); a.Project != want {
		t.Errorf("project = %+v, want %+v", a.Project, want)
	}
	var names []string
	for _, w := range a.Repositories[2].Workflows {
		names = append(names, fmt.Sprintf("%s $%.2f", w.Name, float64(w.MicroUSD)/1e6))
	}
	if want := []string{"careful $13.60", "quick $5.10", "standard $5.10"}; a.Repositories[2].Repository != "acme/docs" || !a.Repositories[2].CanStart || !slices.Equal(names, want) {
		t.Errorf("acme/docs = %+v, want the workflows %q, its own first", a.Repositories[2], want)
	}
}

// A workflow is one issue's: its amount and the total follow, and nothing else. An empty one is the repository's own.
func TestACheckChangesOneIssue(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	for _, step := range []struct{ body, rows, label string }{
		{`{"issue":2,"workflow":"careful"}`, "standard careful careful", "Start 3 issues, up to $32.30"},
		{`{"issue":3,"workflow":"quick"}`, "standard careful quick", "Start 3 issues, up to $23.80"},
		{`{"issue":2,"workflow":""}`, "standard standard quick", "Start 3 issues, up to $15.30"},
		{`{"issue":3,"outcome":"plan-first"}`, "standard standard quick plan-first", "Start 3 issues, up to $15.30"},
		{`{"workflow":"careful"}`, "careful careful careful plan-first", "Start 3 issues, up to $40.80"},
		{`{}`, "careful careful careful plan-first", "Start 3 issues, up to $40.80"},
	} {
		var got handoffCheckResponse
		r.post(t, "/check?projects=1", step.body, http.StatusOK, &got)
		var rows []string
		for _, s := range got.Approval.Steps {
			for _, is := range s.Issues {
				rows = append(rows, strings.TrimSpace(is.Workflow+" "+is.Outcome))
			}
		}
		if strings.Join(rows, " ") != step.rows || got.Approval.Label != step.label {
			t.Fatalf("after %s the workflows are %q and the button says %q, want %q and %q", step.body, rows, got.Approval.Label, step.rows, step.label)
		}
	}
	for _, body := range []string{`{"issue":4,"workflow":"quick"}`, `{"issue":-1,"workflow":"quick"}`} {
		var no refusalBody
		r.post(t, "/check?projects=1", body, http.StatusBadRequest, &no)
		if no.Error != "invalid_arguments" || no.Message != "invalid_arguments: issue is one of the plan's 3, in a project" {
			t.Errorf("%s: %+v", body, no)
		}
	}
}

// Changing all issues when issue 1 already matches still updates issues 2..N (both workflow and outcome).
func TestACheckChangesAllIssuesWhenFirstMatches(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	var got handoffCheckResponse
	r.post(t, "/check?projects=1", `{"issue":1,"workflow":"careful"}`, http.StatusOK, &got)
	r.post(t, "/check?projects=1", `{"issue":1,"outcome":"plan-first"}`, http.StatusOK, &got)
	// Issue 1 already has workflow "careful" and outcome "plan-first"; issue 2 still has standard / change.
	r.post(t, "/check?projects=1", `{"workflow":"careful","outcome":"plan-first"}`, http.StatusOK, &got)
	for _, s := range got.Approval.Steps {
		for _, is := range s.Issues {
			if is.Workflow != "careful" || is.Outcome != "plan-first" {
				t.Errorf("issue %d: workflow=%q outcome=%q, want careful and plan-first", is.Index, is.Workflow, is.Outcome)
			}
		}
	}
	if got.Approval.Label != "Start 3 issues, up to $40.80" {
		t.Fatalf("label = %q, want Start 3 issues, up to $40.80", got.Approval.Label)
	}
}

// Filing slices 1..N before the umbrella exists does not mark the plan started or panic on a nil project.
func TestApprovalNotStartedWhenSlicesFiledBeforeUmbrella(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	for _, slice := range []int{1, 2, 3} {
		var told handoffCheckResponse
		r.post(t, "/filed", fmt.Sprintf(`{"slice":%d,"issue":%d}`, slice, 40+slice), http.StatusOK, &told)
	}
	var got handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &got)
	if got.Approval == nil {
		t.Fatal("expected approval")
	}
	if got.Approval.Started {
		t.Fatalf("approval.Started = true when umbrella is not filed yet: %+v", got.Approval)
	}
	if got.CanStart {
		t.Fatalf("canStart = true when Approval.Label is empty and not started: %+v", got)
	}
}

// Filing only the umbrella freezes edits and keeps approved prices unchanged.
func TestUmbrellaFiledFreezesEditsAndPrices(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	if err := r.starts.RecordHandoffSlice(t.Context(), r.id, store.FiledSlice{Slice: store.UmbrellaSlice, Issue: 101}, r.now); err != nil {
		t.Fatal(err)
	}
	// Change catalogue price after umbrella was filed: check must keep the approved price.
	acmeWith(func(c *catalogue.Catalogue) {
		c.Profiles["careful"] = catalogue.Profile{Offered: true, CeilingUSD: 20}
	})(r.srv, nil, nil)
	var checked handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
	if checked.Approval.Label != "Start 3 issues, up to $23.80" {
		t.Fatalf("price changed after umbrella was filed: %q", checked.Approval.Label)
	}
	var no refusalBody
	r.post(t, "/check?projects=1", `{"workflow":"quick"}`, http.StatusConflict, &no)
	if no.Error != "plan_filed" {
		t.Fatalf("workflow edit after umbrella filed = %+v, want plan_filed", no)
	}
	r.post(t, "/check?projects=1", `{"outcome":"plan-first"}`, http.StatusConflict, &no)
	if no.Error != "plan_filed" {
		t.Fatalf("outcome edit after umbrella filed = %+v, want plan_filed", no)
	}
}

// PJ13: a repository where someone else starts the tasks is filed and linked with the rest. It waits, out of the
// amount, and the page says who can start it.
func TestAStartCoversTheRepositoriesWhereThePersonMayStart(t *testing.T) {
	r := newProjectRig(t, outcomePlan(), acmeWith(func(c *catalogue.Catalogue) {
		if c.Repository == "acme/docs" {
			c.Maintainer, c.Starters = false, []string{"sam", "kim"}
		}
	}))
	var checked handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
	a := checked.Approval
	if want := "You can't start tasks in docs: its issue waits until @sam or @kim starts it from the project's page."; !checked.CanStart || a.Label != "Start 2 issues, up to $10.20" || len(a.Does) != 2 || a.Does[1] != want {
		t.Fatalf("the check: can start %v, %q, %q", checked.CanStart, a.Label, a.Does)
	}
	if docs := a.Repositories[2]; docs.CanStart || docs.CanStartWhy != projectwire.NotMaintainer || docs.Workflows != nil {
		t.Fatalf("acme/docs = %+v", docs)
	}
	want := slices.Clone(wholeStart)
	want[5] = "start acme/app#101: [acme/app#102 acme/web#1], up to $10.20, as tok-dev"
	for range 2 { // the second press finds its part done
		var got handoffStartResponse
		r.post(t, "/start", `{}`, http.StatusCreated, &got)
		if !slices.Equal(r.github.took, want) || len(got.Issues) != 3 {
			t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
		}
	}
	var after handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &after)
	if a := after.Approval; !a.Started || a.Label != "" || a.Project.ID != taskid.Name(taskid.ProjectKey("Acme/app", 101)) || a.Steps[0].Issues[0].Filed == nil {
		t.Fatalf("once started, the plan is %+v", a)
	}
}

func TestAPlanWithNothingOfThePersonsToStart(t *testing.T) {
	ask := "You can't start tasks in app: ask @sam. You can't start tasks in web: ask @sam. You can't start tasks in docs: ask @sam."
	for _, tc := range []struct {
		name      string
		notHere   bool // the operator offers no Start from a handoff
		why, says string
		repoWhy   string
		does      string
	}{
		{"someone else starts every task", false, startNotMaintainer, ask, projectwire.NotMaintainer, ask},
		{"no handoff starts tasks here", true, startNotOffered, "Starting tasks from here is not offered on this repository.", startNotOffered,
			"Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newProjectRig(t, acrossPlan(), acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} }))
			r.srv.StartDefault = !tc.notHere
			var checked handoffCheckResponse
			r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
			if a := checked.Approval; checked.CanStart || checked.CanStartWhy != tc.why || a.Label != "" || a.Issues != 0 || strings.Join(a.Does, " ") != tc.does {
				t.Fatalf("the check: can start %v, %s, %+v", checked.CanStart, checked.CanStartWhy, a)
			}
			for _, repo := range checked.Approval.Repositories {
				if repo.CanStartWhy != tc.repoWhy {
					t.Errorf("repo %s CanStartWhy = %q, want %q", repo.Repository, repo.CanStartWhy, tc.repoWhy)
				}
			}
			var no refusalBody
			r.post(t, "/start", `{}`, http.StatusForbidden, &no)
			if no.Error != tc.why || no.Message != tc.says || len(r.github.took) != 0 {
				t.Fatalf("the start: %+v, GitHub took %q", no, r.github.took)
			}
		})
	}
}

// What is recorded is what the person saw: a price that changed since they read the plan stops the press, and the new
// one is theirs to approve.
func TestAnAmountThatChangedIsApprovedAgain(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	var read, again handoffCheckResponse
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &read)
	acmeWith(func(c *catalogue.Catalogue) {
		c.Profiles["careful"] = catalogue.Profile{Offered: true, CeilingUSD: 20}
	})(r.srv, nil, nil)
	var no refusalBody
	r.post(t, "/start", `{"hash":"`+read.Hash+`"}`, http.StatusConflict, &no)
	if no.Error != "plan_changed" || len(r.github.took) != 0 {
		t.Fatalf("a press on the old amount: %+v, GitHub took %q", no, r.github.took)
	}
	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &again)
	if want := "Start 3 issues, up to $30.20"; again.Approval.Label != want {
		t.Fatalf("the button says %q, want %q", again.Approval.Label, want)
	}
	var got handoffStartResponse
	r.post(t, "/start", `{"hash":"`+again.Hash+`"}`, http.StatusCreated, &got)
	if last := r.github.took[len(r.github.took)-1]; !strings.Contains(last, "up to $30.20") {
		t.Fatalf("the factory was asked to %s", last)
	}
}

func TestAPausedProjectTakesNoPlan(t *testing.T) {
	plan := acrossPlan()
	delete(plan, "newProject")
	plan["project"] = projectSSO
	sso := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Acme/app", 412, factoryv1.ProjectOpen)}}
	r := newProjectRig(t, plan, projectsOn(sso))
	sso.items[0].Status.Record = &factoryv1.ProjectRecord{Paused: &factoryv1.ProjectAct{By: "sam", At: metav1.Now()}}
	for _, route := range []string{"/check?projects=1", "/start"} {
		var no refusalBody
		r.post(t, route, `{}`, http.StatusConflict, &no)
		if no.Error != "project_paused" || len(r.github.took) != 0 {
			t.Errorf("%s: %+v, GitHub took %q", route, no, r.github.took)
		}
	}
}

// An older maku reads one repository for the whole plan, and would file every issue there with the developer's gh.
func TestAnOlderMakuIsRefusedAProjectsPlan(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	want := "update_maku: this plan makes a project or spans repositories, and this maku is too old to start it: update maku, or start it on " + r.srv.PublicURL + "/plans/" + r.id
	var no refusalBody
	r.post(t, "/check", `{}`, http.StatusConflict, &no)
	if no.Error != "update_maku" || no.Message != want {
		t.Errorf("the terminal's check: %+v, want %q", no, want)
	}
	if got := call(t, r.env, asUser("dev"), "handoff_check", map[string]any{"id": r.id}); !got.isError || got.code != "update_maku" {
		t.Errorf("the relay's check: %+v", got)
	}

	// Into a project that exists, a plan of one repository starts with an older maku as it did.
	args := acrossPlan()
	args["issues"] = args["issues"].([]map[string]any)[:1]
	delete(args, "newProject")
	args["project"] = projectSSO
	var checked handoffCheckResponse
	newProjectRig(t, args).post(t, "/check", `{}`, http.StatusOK, &checked)
	if checked.Approval == nil || checked.Approval.Label != "Start 1 issue, up to $5.10" {
		t.Errorf("one repository into a project: %+v", checked.Approval)
	}
}
