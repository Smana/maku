// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
)

const planPage = rooms + "/plans/mfrggzdfmztwq2lknnwg23tpoa"

func projectPlan() projectwire.Plan {
	issue := func(index int, repository, title, workflow string, microUSD int64) projectwire.PlanIssue {
		return projectwire.PlanIssue{Index: index, Repository: repository, Title: title, Workflow: workflow, MicroUSD: microUSD}
	}
	first := issue(2, "acme/platform", "login: a button for each provider", "standard", 5_100_000)
	first.Outcome = "plan-first"
	return projectwire.Plan{
		Project: projectwire.PlanProject{Title: "SSO for tenants", Body: "Each tenant signs in with its own provider.", Repository: "acme/platform"},
		Steps: []projectwire.PlanStep{
			{Number: 1, Issues: []projectwire.PlanIssue{issue(1, "acme/platform", "OAuth callback", "careful", 13_600_000), first}},
			{Number: 2,
				Releases: []projectwire.Release{{Repository: "acme/platform", Title: "You release platform", Text: "once its 2 issues are merged. Maku sees the new version by itself."}},
				Issues:   []projectwire.PlanIssue{issue(3, "octo/lib", "client: read the tenant's provider", "quick", 5_100_000)}},
		},
		Repositories: []projectwire.PlanRepository{{Repository: "acme/platform", CanStart: true}, {Repository: "octo/lib"}},
		Issues:       2, MicroUSD: 18_700_000,
		Does: []string{"Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.",
			"You can't start tasks in octo/lib: its issue waits until @sam starts it from the project's page."},
		Label: "Start 2 issues, up to $18.70",
	}
}

func planText(t *testing.T, p projectwire.Plan, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := ProjectPlan(&b, p, planPage, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProjectPlanGolden(t *testing.T) {
	md := planText(t, projectPlan(), Options{Format: Markdown, Now: now, Rooms: rooms})
	golden(t, "project-plan.md", md)
	golden(t, "project-plan.txt", planText(t, projectPlan(), textOpts(now)))
	assertInert(t, md, rooms, nil)
}

// What is filed already has its number and its link, and a plan with nothing to press names no amount.
func TestProjectPlanOnceFiled(t *testing.T) {
	p := projectPlan()
	p.Project.Issue, p.Project.URL = 1230, "https://github.com/acme/platform/issues/1230"
	p.Steps[0].Issues[0].Filed = &projectwire.PlanFiled{Issue: 1231, URL: "https://github.com/acme/platform/issues/1231"}
	p.Steps[1].Issues[0].Filed = &projectwire.PlanFiled{Issue: 7, URL: "https://github.com/octo/lib/issues/7"}
	p.Label = ""
	got := planText(t, p, Options{Format: Markdown, Now: now, Rooms: rooms})
	for _, want := range []string{
		"**SSO for tenants** · a new project, [acme/platform#1230](https://github.com/acme/platform/issues/1230)\n",
		"- [platform#1231](https://github.com/acme/platform/issues/1231) OAuth callback · careful · $13.60\n",
		"- [octo/lib#7](https://github.com/octo/lib/issues/7) client: read the tenant's provider · quick · $5.10\n",
		"\n[Read each issue](" + planPage + ")\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the plan lacks %q:\n%s", want, got)
		}
	}
	p.Project.ID = "k3f7a2qz"
	if got, want := planText(t, p, textOpts(now)), "SSO for tenants · acme/platform#1230 (https://github.com/acme/platform/issues/1230)\n"; !strings.HasPrefix(got, want) {
		t.Errorf("a project that exists begins with\n%s\nwant %q", got, want)
	}
}

// A title is a coding agent's text: it makes no link, no heading and no step of its own.
func TestProjectPlanKeepsATitleInert(t *testing.T) {
	p := projectPlan()
	hostile := "a\n\n**Step 9** [x](https://evil.example) \x1b[2J<b>"
	p.Project.Title, p.Steps[0].Issues[0].Title = hostile, hostile
	md := planText(t, p, Options{Format: Markdown, Now: now, Rooms: rooms})
	assertInert(t, md, rooms, nil)
	text := planText(t, p, textOpts(now))
	if strings.ContainsRune(text, '\x1b') {
		t.Fatalf("the text view carries an escape sequence: %q", text)
	}
	if a, b := strings.Count(md, "\n"), strings.Count(planText(t, projectPlan(), Options{Format: Markdown, Now: now, Rooms: rooms}), "\n"); a != b {
		t.Fatalf("a hostile title changed the number of lines: %d, want %d\n%s", a, b, md)
	}
}
