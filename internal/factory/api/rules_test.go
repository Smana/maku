// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/rulebook"
)

type fakeRules struct {
	repo  string
	rules []rulebook.Rule
	err   error
}

func (f *fakeRules) Propose(_ context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error) {
	f.repo, f.rules = repository, append(f.rules, rule)
	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: rule.Text, Number: 57, URL: "https://github.com/o/r/pull/57"}, f.err
}

func postRule(t *testing.T, svc RuleService, token, body string, configure ...func(*Server)) *httptest.ResponseRecorder {
	t.Helper()
	s, _ := evidenceServer(false)
	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
	s.Auth.(byToken)["sponsored-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Sponsored: true}
	s.Auth.(byToken)["internal-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Internal: true}
	s.Cfg.(*config.Config).RoomsURL = "https://rooms.example.com"
	s.Owned = func(string) bool { return true }
	s.Rules = svc
	for _, fn := range configure {
		fn(s)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rules", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestRuleNeedsWriteAccess(t *testing.T) {
	body := `{"repository":"` + coordPrimary + `","text":"Run it."}`
	for token, want := range map[string]int{
		"onlyreader": http.StatusForbidden, "reader": http.StatusNotFound,
		"system": http.StatusForbidden, "slack": http.StatusForbidden, "internal": http.StatusForbidden,
		"sponsored-broker": http.StatusForbidden, "internal-broker": http.StatusForbidden,
	} {
		f := &fakeRules{}
		if w := postRule(t, f, token, body); w.Code != want || len(f.rules) != 0 {
			t.Errorf("%s: %d %s, %d rules", token, w.Code, w.Body, len(f.rules))
		}
	}
}

// Under human.mode local, the broker calls POST /v1/rules with system:broker (D33), admitted only
// when api.systemRepositories lists that repository for system:broker and this factory owns it.
func TestRuleLocalBrokerSystemPrincipal(t *testing.T) {
	allow := func(s *Server) {
		s.Cfg.(*config.Config).API.SystemRepositories = map[string][]string{BrokerPrincipal: {coordPrimary}}
	}
	for name, tc := range map[string]struct {
		repo  string
		owned bool
		code  int
		sent  int
	}{
		"allowed repository":      {coordPrimary, true, http.StatusOK, 1},
		"unlisted repository":     {coordOther, true, http.StatusForbidden, 0},
		"another factory's repo":  {coordPrimary, false, http.StatusNotFound, 0},
		"unconfigured repository": {"Smana/elsewhere", true, http.StatusNotFound, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRules{}
			w := postRule(t, f, "system", `{"repository":"`+tc.repo+`","text":"Run it."}`, allow, func(s *Server) {
				s.Owned = func(string) bool { return tc.owned }
			})
			if w.Code != tc.code || len(f.rules) != tc.sent {
				t.Fatalf("%d %s, %d rules (want %d, %d)", w.Code, w.Body, len(f.rules), tc.code, tc.sent)
			}
		})
	}
}

func TestRuleLinksItsRoom(t *testing.T) {
	f := &fakeRules{}
	w := postRule(t, f, "human", `{"repository":"`+coordPrimary+`","text":"Run it.","roomID":"3buqdlot","seq":12,"ref":7}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"proposed"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want := rulebook.Rule{Text: "Run it.", Source: "https://rooms.example.com/r/3buqdlot#12", Ref: 7}
	if f.repo != coordPrimary || len(f.rules) != 1 || f.rules[0] != want {
		t.Fatalf("repo %q, rules %+v", f.repo, f.rules)
	}
}

func TestRuleRefusals(t *testing.T) {
	ok := `{"repository":"` + coordPrimary + `","text":"Run it."}`
	for name, tc := range map[string]struct {
		body string
		err  error
		code int
		want string
	}{
		"a caller's own link":   {`{"repository":"` + coordPrimary + `","text":"x","source":"https://evil.example"}`, nil, 400, "bad_json"},
		"a room id with a path": {`{"repository":"` + coordPrimary + `","text":"x","roomID":"../x"}`, nil, 400, "bad_json"},
		"no repository":         {`{"text":"x"}`, nil, 400, "repository_required"},
		"a secret":              {ok, &rulebook.RefusedError{Code: rulebook.TextHasSecret}, 422, "looks like it contains a secret"},
		"links only":            {ok, rulebook.ErrLinked, 422, "guidance_linked"},
		"a file too large":      {ok, &rulebook.FileTooLargeError{File: "AGENTS.md", Size: 32800}, 422, "AGENTS.md would be 32800 bytes"},
		"busy":                  {ok, rulebook.ErrBusy, 503, "Try again in a moment"},
		"GitHub is down":        {ok, errors.New("boom"), 503, "rules_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			w := postRule(t, &fakeRules{err: tc.err}, "human", tc.body)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "boom") {
				t.Fatalf("%d %s, want %d %q", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}
}
