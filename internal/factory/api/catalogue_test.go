// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
)

type forbiddenAuth struct{}

func (forbiddenAuth) Authenticate(*http.Request) (authn.Principal, error) {
	return authn.Principal{}, authn.ErrForbidden
}

// flakyLogins fails the way ZITADEL does when it cannot answer.
type flakyLogins struct{}

func (flakyLogins) Login(context.Context, string, string) (string, error) {
	return "", errors.New("zitadel down")
}

func catalogueServer(promotion bool) *Server {
	s, _ := evidenceServer(promotion)
	s.Auth = byToken{
		"human":           coordHuman,
		"nonmaint":        authn.Principal{Kind: envelope.ActorHuman, ID: "human:5", Sub: "5"},
		"reader":          coordReader,
		"slack":           coordSlack,
		"noapp":           authn.Principal{Kind: envelope.ActorSystem, ID: "system:other", Sponsored: true},
		"internal":        authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, Internal: true},
		"machine":         authn.Principal{Kind: envelope.ActorSystem, ID: "system:x"},
		"system-with-sub": authn.Principal{Kind: envelope.ActorSystem, ID: "system:broker", Sub: "system:serviceaccount:agent-system:broker"},
	}
	s.Logins = coordLogins{"291": "Smana", "5": "someone"}
	s.Cfg = &config.Config{
		PolicyManagement: managed(promotion),
		Tiers:            map[string]config.Tier{"standard": {TaskUSD: 4}},
		Templates:        map[string]config.Template{"pair": {Roles: []string{"implementer", "reviewer"}}},
		HarnessProfiles:  map[string]config.HarnessProfile{"floor": {Template: "pair"}},
		Repositories: []config.Repository{
			{Name: coordPrimary, Maintainers: []string{"smana"}, Workflow: config.RepositoryWorkflow{Default: "floor"},
				Classes: map[string]config.Class{"review": {Description: "Anything else"}}},
			{Name: coordOther},
		},
		API: config.API{Sponsored: []config.Sponsored{{Name: "slack-app", Sponsor: "Smana", Repositories: []string{coordPrimary},
			MaxCostUSD: 2, DailyUSD: 20,
			OnBehalfOf: config.OnBehalfOf{Slack: map[string]string{"T01ABC/U02DEF": "Smana", "T01ABC/U03GHI": "someone"}}}}},
	}
	return s
}

func TestCatalogueRoute(t *testing.T) {
	path := "/v1/catalogue/" + coordPrimary
	for name, tc := range map[string]struct {
		promotion    bool
		token, path  string
		code         int
		maintainer   bool
		reason       string
		wantSpelling bool
	}{
		"a reader who maintains":              {true, "human", path, http.StatusOK, true, "", true},
		"a reader who does not maintain":      {true, "nonmaint", path, http.StatusOK, false, "", true},
		"mixed case path, configured spell":   {true, "human", "/v1/catalogue/smana/PUBLIC-contracts", http.StatusOK, true, "", true},
		"promotion off, still served":         {false, "human", path, http.StatusOK, true, "", true},
		"unserved repository names nothing":   {true, "human", "/v1/catalogue/Smana/elsewhere", http.StatusNotFound, false, "not_found", false},
		"served but not readable by caller":   {true, "reader", path, http.StatusNotFound, false, "not_found", false},
		"unauthenticated":                     {true, "", path, http.StatusUnauthorized, false, "unauthenticated", false},
		"sponsored without onBehalfOf":        {true, "slack", path, http.StatusForbidden, false, "human_only", false},
		"sponsored for a linked maintainer":   {true, "slack", path + "?onBehalfOf=slack:T01ABC/U02DEF", http.StatusOK, true, "", true},
		"sponsored for a non-maintainer":      {true, "slack", path + "?onBehalfOf=slack:T01ABC/U03GHI", http.StatusOK, false, "", true},
		"sponsored for an unlinked user":      {true, "slack", path + "?onBehalfOf=slack:T01ABC/UNONE", http.StatusForbidden, false, "not_linked", false},
		"sponsored, not a slack link":         {true, "slack", path + "?onBehalfOf=github:smana", http.StatusForbidden, false, "not_linked", false},
		"sponsored outside its repositories":  {true, "slack", "/v1/catalogue/" + coordOther + "?onBehalfOf=slack:T01ABC/U02DEF", http.StatusNotFound, false, "not_found", false},
		"sponsored case-insensitive repo":     {true, "slack", "/v1/catalogue/smana/PUBLIC-contracts?onBehalfOf=slack:T01ABC/U02DEF", http.StatusOK, true, "", true},
		"an internal principal":               {true, "internal", path + "?onBehalfOf=slack:T01ABC/U02DEF", http.StatusForbidden, false, "human_only", false},
		"a sponsored principal not in config": {true, "noapp", path + "?onBehalfOf=slack:T01ABC/U02DEF", http.StatusForbidden, false, "human_only", false},
		"a machine without a sub":             {true, "machine", path, http.StatusForbidden, false, "human_only", false},
		"a system principal with sub":         {true, "system-with-sub", path, http.StatusForbidden, false, "human_only", false},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(catalogueServer(tc.promotion).Handler(), tc.token, tc.path)
			if w.Code != tc.code {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if tc.code != http.StatusOK {
				if tc.reason != "" && !strings.Contains(w.Body.String(), `"`+tc.reason+`"`) {
					t.Fatalf("body %s: want reason %s", w.Body, tc.reason)
				}
				return
			}
			var c catalogue.Catalogue
			if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
				t.Fatal(err)
			}
			if c.Repository != coordPrimary || c.Maintainer != tc.maintainer {
				t.Fatalf("repository %q maintainer %t: %s", c.Repository, c.Maintainer, w.Body)
			}
			if _, ok := c.Class("review"); !ok || c.Profiles["floor"].Roles == nil {
				t.Fatalf("the Task 1.1 body is missing: %s", w.Body)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
			// A sponsored caller reads its own caps here: the broker holds none (v5 §2.3).
			if sponsored := tc.token == "slack"; sponsored != (c.Principal != nil) ||
				(sponsored && (c.Principal.MaxCostUSD != 2 || c.Principal.DailyUSD != 20)) {
				t.Fatalf("principal caps = %+v for %s", c.Principal, tc.token)
			}
		})
	}
}

func TestCatalogueRouteAuthFailures(t *testing.T) {
	s := catalogueServer(true)
	s.Auth = forbiddenAuth{}
	if w := getAs(s.Handler(), "x", "/v1/catalogue/"+coordPrimary); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "not_permitted") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	s = catalogueServer(true)
	s.Logins = flakyLogins{}
	if w := getAs(s.Handler(), "human", "/v1/catalogue/"+coordPrimary); w.Code != http.StatusServiceUnavailable ||
		!strings.Contains(w.Body.String(), reasonLinkUnverified) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	s = catalogueServer(true)
	s.Logins = nil // no resolver: nobody is a maintainer, the catalogue still reads
	if w := getAs(s.Handler(), "human", "/v1/catalogue/"+coordPrimary); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"maintainer":true`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestCatalogueRepositoriesRoute(t *testing.T) {
	s := catalogueServer(false)
	s.PrivateRefused = func(repo string) bool { return strings.EqualFold(repo, "Smana/unacked") }
	cfg := s.Cfg.(*config.Config)
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "Smana/unacked"})

	for name, tc := range map[string]struct {
		token  string
		code   int
		reason string
		want   []string
	}{
		"member human sees only readable":   {"human", http.StatusOK, "", []string{coordPrimary}},
		"non-maintainer sees only readable": {"nonmaint", http.StatusOK, "", []string{coordPrimary}},
		"member without read access":        {"reader", http.StatusOK, "", []string{}},
		"declared sponsored principal":      {"slack", http.StatusOK, "", []string{coordPrimary}},
		"unauthenticated":                   {"", http.StatusUnauthorized, "unauthenticated", nil},
		"internal principal":                {"internal", http.StatusForbidden, "human_only", nil},
		"sponsored principal not in config": {"noapp", http.StatusForbidden, "human_only", nil},
		"machine without a sub":             {"machine", http.StatusForbidden, "human_only", nil},
		"system:broker, no fence":           {"system-with-sub", http.StatusOK, "", []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(s.Handler(), tc.token, "/v1/catalogue")
			if w.Code != tc.code {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if tc.code != http.StatusOK {
				if !strings.Contains(w.Body.String(), `"`+tc.reason+`"`) {
					t.Fatalf("body %s: want reason %s", w.Body, tc.reason)
				}
				return
			}
			var out struct {
				Repositories []string `json:"repositories"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.Repositories, tc.want) {
				t.Fatalf("repositories = %v, want %v", out.Repositories, tc.want)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}

	s.Auth = forbiddenAuth{}
	if w := getAs(s.Handler(), "x", "/v1/catalogue"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not_permitted") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// Developer review gap 1: the catalogue tells the broker who may start a task: a maintainer, or a
// writer where access.start: write is in effect, so the web Start is offered to them.
func TestTheCatalogueSaysWhoStarts(t *testing.T) {
	path := "/v1/catalogue/" + coordPrimary
	starter := func(s *Server, token string) bool {
		w := getAs(s.Handler(), token, path)
		var c catalogue.Catalogue
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return c.Starter
	}
	s := catalogueServer(true)
	if !starter(s, "human") || starter(s, "nonmaint") {
		t.Fatal("maintainers only by default")
	}
	s.Cfg.Current().Repositories[0].Access = config.RepositoryAccess{Start: config.AccessWrite}
	if starter(s, "nonmaint") {
		t.Fatal("write without enforced per-person caps starts nothing")
	}
	s.Cfg.Current().Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 20}}
	if !starter(s, "nonmaint") {
		t.Fatal("a writer where write is in effect")
	}
}

// A plan over several repositories shows who can start the part that its author may not, and where a release comes
// before the next repository: both are the catalogue's to say.
func TestTheCatalogueSaysWhoElseStartsAndWhatIsReleased(t *testing.T) {
	path := "/v1/catalogue/" + coordPrimary
	s := catalogueServer(true)
	s.Releases = func(repository string) string {
		if repository != coordPrimary {
			t.Errorf("asked of %s", repository)
		}
		return catalogue.ReleasesSeen
	}
	for token, want := range map[string][]string{"human": nil, "nonmaint": {"smana"}, "slack": nil} {
		at := path
		if token == "slack" {
			at += "?onBehalfOf=slack:T01ABC/U03GHI" // a colleague who may not start: a chat is not told who may
		}
		w := getAs(s.Handler(), token, at)
		var c catalogue.Catalogue
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &c) != nil {
			t.Fatalf("%s: %d %s", token, w.Code, w.Body)
		}
		if !slices.Equal(c.Starters, want) || c.Releases != catalogue.ReleasesSeen {
			t.Errorf("%s: starters %q, releases %q, want %q", token, c.Starters, c.Releases, want)
		}
	}
}

// D33, extended: the broker lists the served repositories with its own system token for a
// local-mode human. It sees every repository this factory serves and owns, without the per-human
// GitHub read check (the broker has none to make for a local human), and never an unacknowledged
// private one. Only system:broker is admitted, and only on this route, the workflows and the skills
// routes.
func TestCatalogueRepositoriesAdmitTheBroker(t *testing.T) {
	s := catalogueServer(true) // promotion on: the unrelated policy route is mounted
	s.PrivateRefused = func(repo string) bool { return strings.EqualFold(repo, "Smana/unacked") }
	cfg := s.Cfg.(*config.Config)
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "Smana/unacked"}, config.Repository{Name: "Smana/fenced"})
	auth := s.Auth.(byToken)
	auth["sponsored-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Sponsored: true}
	auth["internal-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Internal: true}

	for name, tc := range map[string]struct {
		token, path string
		owned       func(string) bool
		code        int
		want        string
	}{
		"the broker lists every owned served repository": {"system-with-sub", "/v1/catalogue", func(r string) bool { return r != "Smana/fenced" }, http.StatusOK,
			`{"repositories":["` + coordOther + `","` + coordPrimary + `"]}`},
		"a human caller keeps owned readable repositories": {"human", "/v1/catalogue", func(r string) bool { return r != "Smana/fenced" }, http.StatusOK,
			`{"repositories":["` + coordPrimary + `"]}`},
		"a human caller omits fenced readable repositories": {"human", "/v1/catalogue", func(r string) bool { return r != coordPrimary }, http.StatusOK,
			`{"repositories":[]}`},
		"no fence, the broker lists none":                {"system-with-sub", "/v1/catalogue", nil, http.StatusOK, `{"repositories":[]}`},
		"another system principal":                       {"machine", "/v1/catalogue", nil, http.StatusForbidden, `"human_only"`},
		"a sponsored system:broker":                      {"sponsored-broker", "/v1/catalogue", nil, http.StatusForbidden, `"human_only"`},
		"an internal system:broker":                      {"internal-broker", "/v1/catalogue", nil, http.StatusForbidden, `"human_only"`},
		"the broker on one repository's catalogue":       {"system-with-sub", "/v1/catalogue/" + coordPrimary, func(string) bool { return true }, http.StatusForbidden, `"human_only"`},
		"the broker on an unrelated route stays refused": {"system-with-sub", "/v1/policy/repositories", func(string) bool { return true }, http.StatusForbidden, `"human_only"`},
	} {
		t.Run(name, func(t *testing.T) {
			s.Owned = tc.owned
			w := getAs(s.Handler(), tc.token, tc.path)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s, want %d with %s", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}
}
