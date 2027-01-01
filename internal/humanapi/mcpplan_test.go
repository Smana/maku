// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/projectwire"
)

// importerSteps is acrossPlan as a coding agent shows it, after its first line and before its last.
const importerSteps = `
**Step 1**
- importer: read a file · app · standard · $5.10

**Step 2**
- pages: a page to import · web · standard · $5.10

**Step 3**
- docs: a guide to import · docs · careful · $13.60

Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes.

`

func TestAnAgentHearsAPlanByStep(t *testing.T) {
	for _, tc := range []struct {
		name string
		into string // the project, or none for a new one
		opts []option
		want func(page string) string
		next string // what the agent does
	}{
		{"a new project", "", nil, func(page string) string {
			return "**Plan ready**\nNext: confirm the plan to start it.\n\n**Ship the importer** · a new project in Acme/app\n" + importerSteps +
				"**Start 3 issues, up to $23.80** · [Read each issue, or change its workflow](" + page + ")"
		}, "Call start with the id %s now."},
		{"a project that exists", projectSSO, nil, func(page string) string {
			return "**Plan ready**\nNext: confirm the plan to start it.\n\n**Project 412** · [Acme/app#412](https://github.com/Acme/app/issues/412)\n" +
				strings.Replace(importerSteps, "an umbrella issue and 3 issues in 3 repositories, links them in this order", "3 issues in 3 repositories under this project, links them in this order, adds $23.80 to the project's amount", 1) +
				"**Start 3 issues, up to $23.80** · [Read each issue, or change its workflow](" + page + ")"
		}, "Call start with the id %s now."},
		{"nothing of it is the developer's to start", "", []option{acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} })}, func(page string) string {
			return "**Plan ready**\nNext: ask someone who may start its tasks.\n\n**Ship the importer** · a new project in Acme/app\n" +
				strings.Replace(importerSteps, "Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes.",
					"You can't start tasks in app: ask @sam.\nYou can't start tasks in web: ask @sam.\nYou can't start tasks in docs: ask @sam.", 1) +
				"[Read each issue](" + page + ")"
		}, "Show this block and stop: the developer may start none of these tasks."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := acrossEnv(t, tc.opts...)
			args := acrossPlan()
			if tc.into != "" {
				delete(args, "newProject")
				args["project"] = tc.into
			}
			got := call(t, e, asUser("dev"), "handoff", args)
			var out handoffResult
			if got.isError || json.Unmarshal(got.structured, &out) != nil || !out.Ready || out.Budget != 23.8 {
				t.Fatalf("handoff: %+v", got)
			}
			if want := tc.want(e.srv.PublicURL + "/plans/" + out.ID); strings.TrimSpace(got.text) != want || got.agent != strings.Replace(tc.next, "%s", out.ID, 1) {
				t.Errorf("the developer reads\n%s\nwant\n%s\nand the agent %q", got.text, want, got.agent)
			}
			if (out.Project != nil) != (tc.into != "") {
				t.Errorf("project = %+v", out.Project)
			}
		})
	}
}

// The form shows the plan that it starts, and its answer starts that one: after a price that changed, nothing.
func TestAnAgentStartsThePlanThatItsFormShowed(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	res, _, _ := r.agent(t, false)
	raw, _ := json.Marshal(res["inputRequests"])
	form := string(raw)
	for _, want := range []string{`**Step 3**\n- docs: a guide to import · docs · careful · $13.60`, `"start":{"default":false,"title":"Start 3 issues, up to $23.80","type":"boolean"}`, "/plans/" + r.id} {
		if !strings.Contains(form, want) {
			t.Errorf("the form lacks %s:\n%s", want, form)
		}
	}
	for _, not := range []string{"plan_first", `"workflow"`} {
		if strings.Contains(form, not) {
			t.Errorf("the form asks for %s, which would change the amount unseen", not)
		}
	}
	acmeWith(func(c *catalogue.Catalogue) {
		c.Profiles["careful"] = catalogue.Profile{Offered: true, CeilingUSD: 20}
	})(r.srv, nil, nil)
	if _, data, text := r.agent(t, true); data["code"] != "plan_changed" || len(r.github.took) != 0 {
		t.Fatalf("an answer about the old amount = %v\n%s\nGitHub took %q", data, text, r.github.took)
	}
	r.agent(t, false)
	_, data, text := r.agent(t, true)
	page := r.srv.PublicURL + "/projects/" + projectNew
	if want := "**Started: Ship the importer**\n3 issues, up to $30.20. Each one starts when its turn comes: [follow the project](" + page + ")."; data["started"] != true || text != want {
		t.Fatalf("once confirmed = %v\n%q\nwant\n%q", data, text, want)
	}
	if _, _, text = r.agent(t, false); !strings.Contains(text, "This plan is filed already: #102, web#1 and docs#1. Nothing was filed again.") || !strings.Contains(text, page[:len(page)-len(projectNew)]) {
		t.Fatalf("on a started plan: %s", text)
	}
}

// Passing workflow to start on a project plan does not silently mutate every issue's workflow (aligned with cli.md).
func TestStartToolIgnoresWorkflowOnProjectPlan(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	params := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "acme/app", "workflow": "careful"}}
	_, out := rpc28(t, r.env, viaMCP("dev", "X-Test-Token", "tok-dev"), "tools/call", params, formCaps)
	res, _, _ := result28(out)
	raw, _ := json.Marshal(res["inputRequests"])
	form := string(raw)
	if !strings.Contains(form, "Start 3 issues, up to $23.80") || !strings.Contains(form, "importer: read a file · app · standard · $5.10") {
		t.Fatalf("workflow parameter mutated project plan:\n%s", form)
	}
}

// planStarted handles a nil Project without panicking.
func TestPlanStartedHandlesNilProject(t *testing.T) {
	r := newProjectRig(t, acrossPlan())
	draft := handoffDraft{
		Repository: "acme/app",
		Approval: &projectwire.Plan{
			Project:  projectwire.PlanProject{Title: "Ship the importer", Repository: "acme/app"},
			Issues:   3,
			MicroUSD: 23_800_000,
		},
	}
	got, err := r.srv.planStarted(draft, handoffStartResponse{Repository: "acme/app", URL: "https://github.com/acme/app/issues/102"}, false)
	if err != nil {
		t.Fatalf("planStarted with nil project: %v", err)
	}
	br, ok := got.(blockResult)
	if !ok || !strings.Contains(br.block, "Started: Ship the importer") {
		t.Fatalf("unexpected result: %+v", got)
	}
}

// Nothing of the plan is the developer's to start: no form asks them to, and nothing is filed.
func TestAnAgentOffersNoStartThatIsNotTheDevelopers(t *testing.T) {
	r := newProjectRig(t, acrossPlan(), acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} }))
	res, data, text := r.agent(t, false)
	if res["resultType"] == "input_required" || data["code"] != "not_maintainer" || len(r.github.took) != 0 {
		t.Fatalf("start = %v\n%s\nGitHub took %q", res, text, r.github.took)
	}
}
