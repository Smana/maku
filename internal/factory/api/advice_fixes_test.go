// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rulebook"
)

type fakePriorityRules struct {
	fakeRules
	opts []rulebook.ProposeOptions
}

func (f *fakePriorityRules) ProposeWith(ctx context.Context, repository string, rule rulebook.Rule, opts rulebook.ProposeOptions) (rulebook.Result, error) {
	f.opts = append(f.opts, opts)
	return f.Propose(ctx, repository, rule)
}

type fakeFixIssueFiler struct {
	title  string
	body   string
	labels []string
	err    error
}

func (f *fakeFixIssueFiler) CreateIssue(_ context.Context, title, body string, labels []string) (forge.Issue, error) {
	f.title, f.body, f.labels = title, body, slices.Clone(labels)
	if f.err != nil {
		return forge.Issue{}, f.err
	}
	return forge.Issue{Number: 91, URL: "https://github.com/Smana/cloud-native-ref/issues/91"}, nil
}

func postAdviceFix(t *testing.T, rules RuleService, filer IssueFiler, token, body string, configure ...func(*Server)) *httptest.ResponseRecorder {
	t.Helper()
	s, _ := evidenceServer(false)
	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
	s.Cfg.(*config.Config).RoomsURL = "https://rooms.example.com"
	s.Owned = func(string) bool { return true }
	s.Rules = rules
	if filer != nil {
		s.Forges = func(string) IssueFiler { return filer }
	}
	for _, fn := range configure {
		fn(s)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/advice/fixes", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestAdviceFixRuleOpensAnonymousPRWithReplacePriority(t *testing.T) {
	rules := &fakePriorityRules{}
	body := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"],"replaceFirst":["Old unhelpful rule."],"extraField":1}`
	// Unknown field is rejected.
	if w := postAdviceFix(t, rules, nil, "onlyreader", body); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}

	valid := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"],"replaceFirst":["Old unhelpful rule."]}`
	w := postAdviceFix(t, rules, nil, "onlyreader", valid)
	if w.Code != http.StatusOK {
		t.Fatalf("rule fix = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"kind":"rule"`) || !strings.Contains(w.Body.String(), `"url":"https://github.com/o/r/pull/57"`) {
		t.Fatalf("unexpected response: %s", w.Body)
	}
	if len(rules.rules) != 1 || len(rules.opts) != 1 {
		t.Fatalf("rules=%+v opts=%+v", rules.rules, rules.opts)
	}
	if !slices.Equal(rules.opts[0].ReplaceFirst, []string{"Old unhelpful rule."}) {
		t.Fatalf("ReplaceFirst = %v", rules.opts[0].ReplaceFirst)
	}
	gotRule := rules.rules[0]
	fix, _ := advice.FixByID("agents-scope")
	if gotRule.Text != fix.RuleText || gotRule.Source != "" {
		t.Fatalf("rule = %+v", gotRule)
	}
	for _, want := range []string{
		"3 tasks in the last 30 days went off course.",
		"https://rooms.example.com/r/aaaaaaaa",
		"https://rooms.example.com/r/bbbbbbbb",
		"https://rooms.example.com/r/cccccccc",
	} {
		if !strings.Contains(gotRule.Evidence, want) {
			t.Errorf("evidence missing %q:\n%s", want, gotRule.Evidence)
		}
	}
	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
		if strings.Contains(gotRule.Evidence, forbidden) {
			t.Errorf("evidence leaked %q:\n%s", forbidden, gotRule.Evidence)
		}
	}
}

func TestAdviceFixIssueOpensAnonymousIssueWithoutReadyLabel(t *testing.T) {
	filer := &fakeFixIssueFiler{}
	valid := `{"repository":"` + coordPrimary + `","fixId":"declared-checks","taskCount":4,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`
	w := postAdviceFix(t, nil, filer, "onlyreader", valid)
	if w.Code != http.StatusOK {
		t.Fatalf("issue fix = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"kind":"issue"`) || !strings.Contains(w.Body.String(), `issues/91`) {
		t.Fatalf("unexpected response: %s", w.Body)
	}
	if len(filer.labels) != 0 {
		t.Fatalf("anonymous fix issue must carry NO labels (never factory/ready), got %v", filer.labels)
	}
	for _, want := range []string{
		"4 tasks in this repository were not really done over the last 30 days.",
		"https://rooms.example.com/r/aaaaaaaa",
	} {
		if !strings.Contains(filer.body, want) {
			t.Errorf("issue body missing %q:\n%s", want, filer.body)
		}
	}
	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
		if strings.Contains(filer.body, forbidden) {
			t.Errorf("issue body leaked %q:\n%s", forbidden, filer.body)
		}
	}
}

func TestAdviceFixValidationAndAuth(t *testing.T) {
	valid := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`
	for name, tc := range map[string]struct {
		token string
		body  string
		want  int
	}{
		"unauthenticated":     {"", valid, http.StatusUnauthorized},
		"non-reader":          {"reader", valid, http.StatusNotFound},
		"internal human":      {"internal", valid, http.StatusForbidden},
		"below threshold":     {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":2,"roomIds":["aaaaaaaa","bbbbbbbb"]}`, http.StatusBadRequest},
		"duplicate rooms < 3": {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","aaaaaaaa","bbbbbbbb"]}`, http.StatusBadRequest},
		"bad room id":         {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","../evil"]}`, http.StatusBadRequest},
		"unknown fix id":      {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"bogus-fix","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			rules := &fakePriorityRules{}
			w := postAdviceFix(t, rules, &fakeFixIssueFiler{}, tc.token, tc.body)
			if w.Code != tc.want {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.want)
			}
			if len(rules.rules) != 0 {
				t.Fatalf("unexpected rule proposed: %+v", rules.rules)
			}
		})
	}
}
