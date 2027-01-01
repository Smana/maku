// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/runrequest"
)

// acmeCatalogue is a factory that serves four repositories of acme, with the workflows that Maku ships and the
// amount of each, and one of another owner. acme/docs has chosen careful for its own. change is what a test makes of
// an answer.
type acmeCatalogue struct{ change func(*catalogue.Catalogue) }

func (f acmeCatalogue) Catalogue(_ context.Context, _, repository, _ string) (catalogue.Catalogue, error) {
	cat := aiNativeRef(true)
	cat.Repository = strings.Replace(repository, "acme/app", "Acme/app", 1) // as the factory spells it
	cat.Profiles = map[string]catalogue.Profile{
		"quick":    {Offered: true, CeilingUSD: 5.1, Description: "One implementer. For changes a check can verify."},
		"standard": {Offered: true, CeilingUSD: 5.1, Description: "An implementer and a reviewer. The default."},
		"careful":  {Offered: true, CeilingUSD: 13.6, Description: "Planned first, judged before review. For wide or unclear tasks."},
	}
	cat.DefaultWorkflow = map[bool]string{true: "careful", false: "standard"}[repository == "acme/docs"]
	for i := range cat.Classes {
		cat.Classes[i].CeilingUSD = map[string]float64{"acme/app": 8, "acme/web": 5, "acme/docs": 2}[repository]
	}
	if f.change != nil {
		f.change(&cat)
	}
	return cat, nil
}

func (acmeCatalogue) Repositories(context.Context, string) ([]string, error) {
	return []string{"Acme/app", "acme/web", "acme/docs", "acme/read", "other/x"}, nil
}

// acrossEnv is a broker for acme: dev writes its repositories but acme/read, and sees the open project
// of Acme/app#412. Its factory has projects on.
func acrossEnv(t *testing.T, opts ...option) (env, *memHandoffStore) {
	t.Helper()
	st := newMemHandoffStore()
	dev := []string{"dev"}
	w := world(map[string][]string{"Acme/app": dev})
	w.set(func() {
		w.writes = map[string][]string{"acme/app": dev, "Acme/app": dev, "acme/web": dev, "acme/docs": dev, "other/x": dev}
	})
	base := []option{mcpDirectOn, actorOn(&actLog{}), withCatalogue(acmeCatalogue{}), withHandoffs(st), w.option(),
		projectsOn(&fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Acme/app", 412, factoryv1.ProjectOpen)}}),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.StartDefault, s.ProjectLinks = true, &fakeProjectLinker{}
			s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) {
				return runrequest.InstallInfo{ProjectsLabel: "maku:project"}, nil
			}
		}}
	return setup(t, append(base, opts...)...), st
}

// acrossPlan is a handoff of acme/app that makes a project over three repositories.
func acrossPlan() map[string]any {
	return map[string]any{
		"repository": "acme/app",
		"newProject": map[string]any{"title": "Ship the importer", "body": "One importer, its page and its guide."},
		"issues": []map[string]any{
			{"title": "importer: read a file", "body": featureDraftBody, "repository": "Acme/App"},
			{"title": "pages: a page to import", "body": featureDraftBody, "repository": "Acme/web", "dependsOn": []int{1}},
			{"title": "docs: a guide to import", "body": featureDraftBody, "repository": "acme/docs", "dependsOn": []int{1, 2}},
		},
	}
}

func TestAHandoffTakesIssuesOfSeveralRepositories(t *testing.T) {
	e, _ := acrossEnv(t)
	got := call(t, e, asUser("dev"), "handoff", acrossPlan())
	var out handoffResult
	if got.isError || json.Unmarshal(got.structured, &out) != nil || !out.Ready {
		t.Fatalf("handoff: %+v", got)
	}
	if out.Budget != 23.8 {
		t.Fatalf("budget = %v, want what each issue may cost with its repository's own workflow", out.Budget)
	}
	for _, want := range []string{"New project `Ship the importer`, an umbrella issue in acme/app", "One importer, its page and its guide.",
		"2. `pages: a page to import` · in acme/web · waits for #1"} {
		if !strings.Contains(got.text, want) {
			t.Errorf("the plan does not say %q:\n%s", want, got.text)
		}
	}

	code, body := sendJSON(t, e, http.MethodPost, "/api/handoffs/"+out.ID+"/check?projects=1", header("dev", "X-Test-Token", "tok-dev"), `{}`)
	var checked handoffCheckResponse
	if code != http.StatusOK || json.Unmarshal([]byte(body), &checked) != nil || !checked.CanStart {
		t.Fatalf("check = %d %s", code, body)
	}
	if got := checked.Plan.Repositories(); !slices.Equal(got, []string{"acme/app", "acme/web", "acme/docs"}) {
		t.Fatalf("the plan files in %q", got)
	}
	if got := []string{checked.Issues[0].Repository, checked.Issues[1].Repository, checked.Issues[2].Repository}; !slices.Equal(got, []string{"", "acme/web", "acme/docs"}) {
		t.Fatalf("the view's repositories = %q, want the plan's own left out", got)
	}
	if want := (intake.NewProject{Title: "Ship the importer", Body: "One importer, its page and its guide."}); checked.Plan.NewProject != want || checked.Project != nil {
		t.Fatalf("new project = %+v, project = %+v", checked.Plan.NewProject, checked.Project)
	}
}

// What a handoff of today sends gives the plan it gave: its repository, said again on an issue, adds nothing.
func TestAPlanOfOneRepositoryKeepsItsHash(t *testing.T) {
	e, st := acrossEnv(t)
	hashes := map[string]bool{}
	for _, again := range []string{"", "acme/app", "ACME/app"} {
		issue := map[string]any{"title": "importer: read a file", "body": featureDraftBody}
		if again != "" {
			issue["repository"] = again
		}
		if got := call(t, e, asUser("dev"), "handoff", map[string]any{"repository": "acme/app", "issues": []any{issue}}); got.isError {
			t.Fatalf("handoff: %+v", got)
		}
	}
	for _, row := range st.all() {
		hashes[row.Hash] = true
	}
	if len(hashes) != 1 {
		t.Fatalf("three spellings of one plan have %d hashes", len(hashes))
	}
}

func TestAHandoffOverSeveralRepositoriesSaysWhatToChange(t *testing.T) {
	issue := func(args map[string]any, i int) map[string]any { return args["issues"].([]map[string]any)[i] }
	noLabel := func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) { return runrequest.InstallInfo{}, nil }
	}
	for _, tc := range []struct {
		name   string
		change func(args map[string]any)
		opt    option
		h      http.Header
		code   string
		detail string // what the coding agent is told
	}{
		{name: "no project", change: func(a map[string]any) { delete(a, "newProject") }, code: "invalid_arguments",
			detail: "issues in several repositories are one project's: pass project, or newProject {title, body}"},
		{name: "a project twice", change: func(a map[string]any) { a["project"] = projectSSO }, code: "invalid_arguments",
			detail: "pass project or newProject, not both"},
		{name: "a new project for a request in words", change: func(a map[string]any) { delete(a, "issues"); a["text"] = "the link is dead" }, code: "invalid_arguments",
			detail: "newProject goes with issues"},
		{name: "a new project that says nothing", change: func(a map[string]any) { a["newProject"] = map[string]any{"title": "Importer", "body": " "} }, code: "plan_invalid",
			detail: "newProject needs a title of one line, at most 256 characters, and a body that says what it is for, at most 14 KiB with the title"},
		{name: "a name that is no repository", change: func(a map[string]any) { issue(a, 1)["repository"] = "web" }, code: "invalid_arguments",
			detail: "issue 2: repository is owner/name"},
		{name: "another owner", change: func(a map[string]any) { issue(a, 1)["repository"] = "other/x" }, code: "invalid_arguments",
			detail: "issue 2: a project's issues share one GitHub owner, and other/x is not acme's: hand its issues off on their own"},
		{name: "a repository Maku does not serve", change: func(a map[string]any) { issue(a, 2)["repository"] = "acme/none" }, code: "repository_not_allowed",
			detail: "issue 3: Maku does not work on acme/none"},
		{name: "a repository the person cannot write", change: func(a map[string]any) { issue(a, 2)["repository"] = "acme/read" }, code: "no_write",
			detail: "issue 3: you cannot write to acme/read"},
		{name: "a dependency on a later issue", change: func(a map[string]any) { issue(a, 1)["dependsOn"] = []int{3} }, code: "plan_invalid",
			detail: "issue 2: dependsOn 3 must name an earlier issue"},
		{name: "projects are off at the factory", opt: noLabel, code: "projects_off"},
		{name: "projects are off at the broker", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = nil }, code: "projects_off"},
		{name: "one issue a plan", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.WholePlans = new(bool) }, code: "projects_off"},
		{name: "a factory without model prices", opt: acmeWith(func(c *catalogue.Catalogue) { c.Profiles = nil }), code: "meter_unpriced"},
		{name: "the factory does not answer", opt: func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) {
				return runrequest.InstallInfo{}, errors.New("down")
			}
		}, code: "project_unavailable"},
		{name: "a caller with no token of their own", h: viaRoomctl("dev"), code: "project_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := []option{}
			if tc.opt != nil {
				opts = append(opts, tc.opt)
			}
			e, st := acrossEnv(t, opts...)
			args := acrossPlan()
			if tc.change != nil {
				tc.change(args)
			}
			h := tc.h
			if h == nil {
				h = asUser("dev")
			}
			got := call(t, e, h, "handoff", args)
			if !got.isError || got.code != tc.code || !strings.Contains(got.agent, tc.detail) {
				t.Fatalf("got %s %q, want %s %q", got.code, got.agent, tc.code, tc.detail)
			}
			if rows := st.all(); len(rows) != 0 {
				t.Fatalf("a refused handoff is stored: %d", len(rows))
			}
		})
	}
}

// A plan holds 20 issues of 14 KiB, through both doors. Outside a project the order is a marker that
// names at most 4 issues; in one it is GitHub's own links.
func TestAPlanHoldsTwentyIssues(t *testing.T) {
	plan := func(n int, project bool) map[string]any {
		body := featureDraftBody + "\n" + strings.Repeat("A \"long\" line of text.\n", 590)
		issues := make([]map[string]any, n)
		for i := range issues {
			issues[i] = map[string]any{"title": "importer: step " + strconv.Itoa(i+1), "body": body}
		}
		issues[5]["dependsOn"] = []int{1, 2, 3, 4, 5}
		args := map[string]any{"repository": "acme/app", "issues": issues}
		if project {
			args["project"] = projectSSO
		}
		return args
	}
	e, _ := acrossEnv(t)
	if got := call(t, e, asUser("dev"), "handoff", plan(20, true)); got.isError {
		t.Fatalf("20 issues: %+v", got)
	}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/handoffs", header("dev", "X-Test-Token", "tok-dev"), plan(20, true)); code != http.StatusOK {
		t.Fatalf("20 issues on the page's route = %d %s", code, body)
	}
	if got := call(t, e, asUser("dev"), "handoff", plan(21, true)); got.code != "invalid_arguments" || !strings.Contains(got.agent, "issues accepts 1 to 20 slices") {
		t.Fatalf("21 issues: %+v", got)
	}
	if got := call(t, e, asUser("dev"), "handoff", plan(20, false)); got.code != "plan_invalid" || !strings.Contains(got.agent, "issue 6: dependsOn holds at most 4 entries") {
		t.Fatalf("five dependencies outside a project: %+v", got)
	}
}
