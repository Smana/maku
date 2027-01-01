// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
)

// fakeWorkflows is a factory that serves one workflow, or err; tokens are the ones it was asked with.
type fakeWorkflows struct {
	StagesSource
	err    error
	tokens []string
}

func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.Workflow, error) {
	f.tokens = append(f.tokens, token)
	return []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, Results: &offer.Results{Figures: offer.Figures{Tasks: 3, Merged: 1}},
		From: map[string]string{"budget": "yours"}}}, f.err
}

// The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
// broker alone has none: the broker asks with its own (D33), and never for anyone else.
func TestWorkflowsRoute(t *testing.T) {
	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"results":{"tasks":3,"merged":1},"from":{"budget":"yours"}}]}`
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
