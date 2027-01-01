// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/stages"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// fakeWorkflows is a factory that serves one workflow and tries a change to it, or err; tokens are the ones it was asked
// with, and tried is what was.
type fakeWorkflows struct {
	StagesSource
	err    error
	tokens []string
	tried  stages.DryRunRequest
}

func (f *fakeWorkflows) Workflows(_ context.Context, token string) (catalogue.WorkflowList, error) {
	f.tokens = append(f.tokens, token)
	return catalogue.WorkflowList{Workflows: []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, Results: &offer.Results{Figures: offer.Figures{Tasks: 3, Merged: 1}},
		From: map[string]string{"budget": "yours"}}}, Choices: &catalogue.Choices{Models: []string{"tier-light"}, Judges: []string{}}}, f.err
}

func (f *fakeWorkflows) WorkflowDryRun(_ context.Context, token string, in stages.DryRunRequest) (stages.DryRunResult, error) {
	f.tokens, f.tried = append(f.tokens, token), in
	return stages.DryRunResult{Workflow: in.Workflow, Entry: "workflows: {}\n"}, f.err
}

// The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
// broker alone has none: the broker asks with its own (D33), and never for anyone else.
func TestWorkflowsRoute(t *testing.T) {
	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"results":{"tasks":3,"merged":1},"from":{"budget":"yours"}}],"choices":{"models":["tier-light"],"judges":[]}}`
	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
	for name, tc := range map[string]struct {
		who   http.Header
		local string // the broker's own token, under human.mode local
		err   error
		code  int
		want  string
		asked string // the token the factory was asked with, "" when it was not
	}{
		"a person":                              {withToken(as("bob", false), "bobs"), "", nil, 200, served, "bobs"},
		"a person, on a local broker":           {withToken(as("bob", false), "bobs"), "sys", nil, 200, served, "bobs"},
		"the local operator":                    {as("local", true), "sys", nil, 200, served, "sys"},
		"the local operator, no token":          {as("local", true), "none", nil, 503, `"stages_unavailable"`, ""},
		"the local operator, not admitted":      {as("local", true), "sys", refused(403, "human_only"), 503, `"stages_unavailable"`, "sys"},
		"a program":                             {header("bob", "X-Test-Kind", "system", "X-Test-Token", "bobs"), "sys", nil, 403, `"human_only"`, ""},
		"a person with no token":                {as("bob", false), "sys", nil, 403, `"human_only"`, ""},
		"nobody":                                {http.Header{}, "sys", nil, 401, "", ""},
		"a person who reads no repository":      {withToken(as("bob", false), "bobs"), "", refused(404, "not_found"), 404, `"not_found"`, "bobs"},
		"a factory with no such route yet":      {withToken(as("bob", false), "bobs"), "", refused(404, "refused"), 503, `"stages_unavailable"`, "bobs"},
		"a factory that does not answer":        {withToken(as("bob", false), "bobs"), "", errors.New("dial tcp"), 503, `"stages_unavailable"`, "bobs"},
		"the local operator, no repository yet": {as("local", true), "sys", refused(404, "not_found"), 404, `"not_found"`, "sys"},
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeWorkflows{err: tc.err}
			e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Humans, s.Stages = headerAuth{}, src
				switch tc.local {
				case "":
				case "none":
					s.LocalSkills = &LocalSkillReads{TokenFile: filepath.Join(t.TempDir(), "none")}
				default:
					s.LocalSkills = &LocalSkillReads{TokenFile: tokenFile(t, tc.local)}
				}
			})
			code, body := sendJSON(t, e, http.MethodGet, "/api/workflows", tc.who, "")
			if code != tc.code || !strings.Contains(body, tc.want) || strings.Join(src.tokens, ",") != tc.asked {
				t.Fatalf("%d %s, asked with %q; want %d %s, asked with %q", code, body, src.tokens, tc.code, tc.want, tc.asked)
			}
		})
	}
}

// The people who read the workflows try a change, with the token they read them with. What the factory refuses in a
// definition keeps its words up to the page.
func TestWorkflowDryRunRoute(t *testing.T) {
	const change = `{"workflow":"careful","changes":{"reviewer":{"maxRounds":1,"model":"tier-light"}}}`
	const tried = `"entry":"workflows: {}\n"`
	invalid := runrequest.ErrRefused{Status: http.StatusBadRequest, Reason: "invalid_definition", Detail: "workflows.careful: stages is empty"}
	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
	bob, local := withToken(as("bob", false), "bobs"), as("local", true)
	for name, tc := range map[string]struct {
		who   http.Header
		body  string
		err   error
		code  int
		want  string
		asked string // the token the factory was asked with, "" when it was not
	}{
		"a person":                         {bob, change, nil, 200, tried, "bobs"},
		"the local operator":               {local, change, nil, 200, tried, "sys"},
		"a program":                        {header("bob", "X-Test-Kind", "system", "X-Test-Token", "bobs"), change, nil, 403, `"human_only"`, ""},
		"a person with no token":           {as("bob", false), change, nil, 403, `"human_only"`, ""},
		"nobody":                           {http.Header{}, change, nil, 401, "", ""},
		"a setting nobody knows":           {bob, `{"workflow":"careful","changes":{"reviewer":{"tone":"kind"}}}`, nil, 400, `"bad_json"`, ""},
		"no workflow":                      {bob, `{}`, nil, 400, `"workflow_required"`, ""},
		"a definition refused":             {bob, change, invalid, 400, `{"detail":"workflows.careful: stages is empty","error":"invalid_definition"}`, "bobs"},
		"a definition refused, locally":    {local, change, invalid, 400, `{"detail":"workflows.careful: stages is empty","error":"invalid_definition"}`, "sys"},
		"no workflow of that name":         {local, change, refused(404, "unknown_workflow"), 404, `{"error":"unknown_workflow"}`, "sys"},
		"the local operator, not admitted": {local, change, refused(403, "human_only"), 503, `"dry_run_unavailable"`, "sys"},
		"a factory that does not answer":   {bob, change, errors.New("dial tcp"), 503, `"dry_run_unavailable"`, "bobs"},
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeWorkflows{err: tc.err}
			e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Humans, s.Stages, s.LocalSkills = headerAuth{}, src, &LocalSkillReads{TokenFile: tokenFile(t, "sys")}
			})
			code, body := sendJSON(t, e, http.MethodPost, "/api/workflows/dry-run", tc.who, tc.body)
			if code != tc.code || !strings.Contains(body, tc.want) || strings.Join(src.tokens, ",") != tc.asked {
				t.Fatalf("%d %s, asked with %q; want %d %s, asked with %q", code, body, src.tokens, tc.code, tc.want, tc.asked)
			}
			if got, _ := json.Marshal(src.tried); tc.asked != "" && string(got) != change {
				t.Fatalf("the factory was asked %s, want %s", got, change)
			}
		})
	}
}

// Without a factory there is no Workflows page, and no answer for it.
func TestTheWorkflowsPageComesWithAFactory(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.UI = policyIndex
			if on {
				s.Stages = &fakeWorkflows{}
			}
		})
		page, _ := getPolicy(t, e, "/workflows", header("anyone"))
		api, _ := getPolicy(t, e, "/api/workflows", header("anyone", "X-Test-Token", "tok"))
		if want := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[on]; page != want || api != want {
			t.Fatalf("a factory %v: page %d, api %d", on, page, api)
		}
	}
}
