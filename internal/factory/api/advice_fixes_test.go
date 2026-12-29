// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

func fixServer(rules RuleService, filer IssueFiler) http.Handler {
	s, _ := evidenceServer(false)
	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
	s.Auth.(byToken)["runlore"] = authn.Principal{Kind: envelope.ActorSystem, ID: "system:runlore", Sponsored: true, Internal: true}
	s.Auth.(byToken)["internal-slack"] = authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, Internal: true}
	s.Auth.(byToken)["sponsored-human"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:5", Sub: "5", Sponsored: true}
	s.Auth.(byToken)["sponsored-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Sponsored: true}
	cfg := s.Cfg.(*config.Config)
	cfg.API.Sponsored = []config.Sponsored{{Name: "slack-app", Repositories: []string{coordPrimary}}}
	cfg.API.SystemRepositories = map[string][]string{BrokerPrincipal: {coordPrimary}}
	cfg.RoomsURL, cfg.FactoryLogin = "https://rooms.example.com", "ogenki-agent-factory[bot]"
	s.Owned = func(string) bool { return true }
	s.Now = time.Now
	s.Rules = rules
	if filer != nil {
		s.Forges = func(string) IssueFiler { return filer }
	}
	return s.Handler()
}

func postAdviceFix(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/advice/fixes", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// fixBody asks for a fix backed by n tasks.
func fixBody(id string, n int) string {
	rooms := make([]string, n)
	for i := range rooms {
		rooms[i] = fmt.Sprintf(`"aaaaaa%c%c"`, 'a'+i/26, 'a'+i%26)
	}
	return fmt.Sprintf(`{"repository":%q,"fixId":%q,"taskCount":%d,"roomIds":[%s]}`, coordPrimary, id, n, strings.Join(rooms, ","))
}

func TestAdviceFixRuleOpensAnonymousPR(t *testing.T) {
	rules := &fakeRules{}
	h := fixServer(rules, nil)
	if w := postAdviceFix(t, h, "onlyreader", strings.Replace(fixBody("agents-scope", 3), "{", `{"replaceFirst":["Old rule."],`, 1)); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
	}
	w := postAdviceFix(t, h, "onlyreader", fixBody("agents-scope", 3))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"kind":"rule"`) || !strings.Contains(w.Body.String(), `"url":"https://github.com/o/r/pull/57"`) {
		t.Fatalf("rule fix = %d %s", w.Code, w.Body)
	}
	fix, _ := advice.FixByID("agents-scope")
	if len(rules.rules) != 1 || rules.rules[0].Text != fix.RuleText || rules.rules[0].Source != "" {
		t.Fatalf("rules = %+v", rules.rules)
	}
	evidence := rules.rules[0].Evidence
	for _, want := range []string{"3 tasks in the last 30 days went off course.", "https://rooms.example.com/r/aaaaaaaa", "https://rooms.example.com/r/aaaaaaac"} {
		if !strings.Contains(evidence, want) {
			t.Errorf("evidence missing %q:\n%s", want, evidence)
		}
	}
	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
		if strings.Contains(evidence, forbidden) {
			t.Errorf("evidence leaked %q:\n%s", forbidden, evidence)
		}
	}
}

func TestAdviceFixIssueIsAnonymousAndFiledOnce(t *testing.T) {
	gh := forgetest.NewFake()
	h := fixServer(nil, gh)
	for press := range 2 { // the broker lost the first answer: the second press finds the same issue
		if w := postAdviceFix(t, h, "onlyreader", fixBody("declared-checks", 4)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"number":501`) {
			t.Fatalf("press %d = %d %s", press+1, w.Code, w.Body)
		}
	}
	created := gh.Created()
	if len(created) != 1 {
		t.Fatalf("%d issues filed, want 1", len(created))
	}
	if !strings.HasSuffix(created[0], "\nlabels: ") {
		t.Fatalf("a fix's issue carries no label, never factory/ready:\n%s", created[0])
	}
	for _, want := range []string{"4 tasks in this repository were not really done over the last 30 days.", "https://rooms.example.com/r/aaaaaaaa"} {
		if !strings.Contains(created[0], want) {
			t.Errorf("issue missing %q:\n%s", want, created[0])
		}
	}
	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
		if strings.Contains(created[0], forbidden) {
			t.Errorf("issue leaked %q:\n%s", forbidden, created[0])
		}
	}
}

func TestAnotherPersonsIssueIsNeverTakenForAFix(t *testing.T) {
	gh := forgetest.NewFake()
	gh.SetIssue(forge.Issue{Number: 7, State: "OPEN", Author: "mallory", Body: advice.FixMarker("declared-checks"), CreatedAt: time.Now()})
	if w := postAdviceFix(t, fixServer(nil, gh), "onlyreader", fixBody("declared-checks", 3)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"number":501`) {
		t.Fatalf("got %d %s, want a new issue", w.Code, w.Body)
	}
	gh.FailLists(errors.New("GitHub is down"))
	if w := postAdviceFix(t, fixServer(nil, gh), "onlyreader", fixBody("budget-scoping", 3)); w.Code != http.StatusServiceUnavailable || len(gh.Created()) != 1 {
		t.Fatalf("a failed lookup files nothing: %d, %d filed", w.Code, len(gh.Created()))
	}
	gh.FailLists(forge.ErrIssuesTruncated)
	if w := postAdviceFix(t, fixServer(nil, gh), "onlyreader", fixBody("budget-scoping", 3)); w.Code != http.StatusServiceUnavailable || len(gh.Created()) != 1 {
		t.Fatalf("a truncated lookup files nothing: %d, %d filed", w.Code, len(gh.Created()))
	}
}

func TestAdviceFixState(t *testing.T) {
	at := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	gh := forgetest.NewFake()
	for n, state := range map[int]string{1: "OPEN", 2: "MERGED", 3: "CLOSED"} {
		gh.SetPR(forge.PR{Number: n, State: state, MergedAt: at, ClosedAt: at})
	}
	gh.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
	gh.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "completed", ClosedAt: at})
	gh.SetIssue(forge.Issue{Number: 13, State: "CLOSED", StateReason: "not_planned", ClosedAt: at})
	h := fixServer(nil, gh)
	for query, want := range map[string]string{
		"kind=rule&number=1":   `{"state":"open"}`,
		"kind=rule&number=2":   `{"state":"done","at":"2027-01-05T10:00:00Z"}`,
		"kind=rule&number=3":   `{"state":"closed","at":"2027-01-05T10:00:00Z"}`,
		"kind=issue&number=11": `{"state":"open"}`,
		"kind=issue&number=12": `{"state":"done","at":"2027-01-05T10:00:00Z"}`,
		"kind=issue&number=13": `{"state":"closed","at":"2027-01-05T10:00:00Z"}`,
	} {
		if w := getAs(h, "onlyreader", "/v1/advice/fixes/state?repository="+coordPrimary+"&"+query); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s: %d %s, want %s", query, w.Code, w.Body, want)
		}
	}
	for name, tc := range map[string]struct {
		token, query string
		want         int
	}{
		"not a reader":               {"reader", "kind=rule&number=1", http.StatusNotFound},
		"no token":                   {"", "kind=rule&number=1", http.StatusUnauthorized},
		"no such kind":               {"onlyreader", "kind=pull&number=1", http.StatusBadRequest},
		"no number":                  {"onlyreader", "kind=rule", http.StatusBadRequest},
		"GitHub has no such":         {"onlyreader", "kind=rule&number=99", http.StatusServiceUnavailable},
		"the Slack App":              {"slack", "kind=rule&number=1", http.StatusOK},
		"the broker itself":          {"system", "kind=rule&number=1", http.StatusOK},
		"RunLore":                    {"runlore", "kind=rule&number=1", http.StatusForbidden},
		"internal sponsored caller":  {"internal-slack", "kind=rule&number=1", http.StatusForbidden},
		"sponsored human principal":  {"sponsored-human", "kind=rule&number=1", http.StatusForbidden},
		"sponsored broker principal": {"sponsored-broker", "kind=rule&number=1", http.StatusForbidden},
	} {
		if w := getAs(h, tc.token, "/v1/advice/fixes/state?repository="+coordPrimary+"&"+tc.query); w.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.want)
		}
	}
}

// The Slack App reads what became of a fix on the repositories it serves; it sends none.
func TestTheSlackAppOnlyReadsAFix(t *testing.T) {
	gh := forgetest.NewFake()
	gh.SetPR(forge.PR{Number: 1, State: "OPEN"})
	if w := postAdviceFix(t, fixServer(&fakeRules{}, gh), "slack", fixBody("agents-scope", 3)); w.Code != http.StatusForbidden {
		t.Errorf("it sends a fix: %d %s", w.Code, w.Body)
	}
	for _, who := range []string{"slack", "system"} {
		if w := getAs(fixServer(nil, gh), who, "/v1/advice/fixes/state?repository="+coordOther+"&kind=rule&number=1"); w.Code != http.StatusForbidden {
			t.Errorf("%s reads a repository it is not listed for: %d %s", who, w.Code, w.Body)
		}
	}
}

func TestAdviceFixValidationAndAuth(t *testing.T) {
	valid := fixBody("agents-scope", 3)
	rooms := func(ids string) string {
		return `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":[` + ids + `]}`
	}
	for name, tc := range map[string]struct {
		token string
		body  string
		want  int
	}{
		"unauthenticated":        {"", valid, http.StatusUnauthorized},
		"non-reader":             {"reader", valid, http.StatusNotFound},
		"internal human":         {"internal", valid, http.StatusForbidden},
		"below threshold":        {"onlyreader", fixBody("agents-scope", 2), http.StatusBadRequest},
		"twenty tasks":           {"onlyreader", fixBody("agents-scope", 20), http.StatusOK},
		"more than twenty":       {"onlyreader", fixBody("agents-scope", 21), http.StatusBadRequest},
		"task count below rooms": {"onlyreader", rooms(`"aaaaaaaa","bbbbbbbb","cccccccc","dddddddd"`), http.StatusBadRequest},
		"duplicate rooms < 3":    {"onlyreader", rooms(`"aaaaaaaa","aaaaaaaa","bbbbbbbb"`), http.StatusBadRequest},
		"bad room id":            {"onlyreader", rooms(`"aaaaaaaa","bbbbbbbb","../evil"`), http.StatusBadRequest},
		"unknown fix id":         {"onlyreader", fixBody("bogus-fix", 3), http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			rules := &fakeRules{}
			w := postAdviceFix(t, fixServer(rules, forgetest.NewFake()), tc.token, tc.body)
			if w.Code != tc.want {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.want)
			}
			if sent := len(rules.rules) == 1; sent != (tc.want == http.StatusOK) {
				t.Fatalf("rules proposed: %+v", rules.rules)
			}
		})
	}
}
