// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
)

// Anyone who reads one of the factory's repositories reads its workflows, and only the repositories they read are
// named as running one. The broker reads them all, for a person signed in to it alone (D33). Sponsored principals
// are refused with human_only (matches the broker's /api/workflows and Phase 2/3).
func TestWorkflowsRoute(t *testing.T) {
	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cfg.API.Sponsored = []config.Sponsored{{Name: "slack-app", Repositories: []string{"acme/docs"}}}
	s := catalogueServer(false)
	s.Cfg = cfg
	auth := s.Auth.(byToken)
	auth["flaky"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:9", Sub: "9"}
	s.Access = routineReadWriteAccess{
		reads:  map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true, "human:8|acme/fenced": true},
		errFor: map[string]bool{"human:9": true},
	}
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: "acme/fenced"})
	s.Owned = func(repo string) bool { return repo != "acme/fenced" }

	for name, tc := range map[string]struct {
		token  string
		code   int
		reason string
		want   []string // the repositories named as running standard by default
	}{
		"a reader of two repositories":             {"human", http.StatusOK, "", []string{"acme/docs", "acme/web"}},
		"a reader of one":                          {"nonmaint", http.StatusOK, "", []string{"acme/web"}},
		"a reader of another factory's alone":      {"reader", http.StatusNotFound, "not_found", nil},
		"GitHub does not say what they read":       {"flaky", http.StatusServiceUnavailable, reasonLinkUnverified, nil},
		"nobody":                                   {"", http.StatusUnauthorized, "unauthenticated", nil},
		"another program":                          {"machine", http.StatusForbidden, "human_only", nil},
		"a sponsored program":                      {"slack", http.StatusForbidden, "human_only", nil},
		"the broker, for a person signed in to it": {"system-with-sub", http.StatusOK, "", []string{"acme/docs", "acme/web"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(s.Handler(), tc.token, "/v1/workflows")
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.reason) {
				t.Fatalf("%d %s, want %d %s", w.Code, w.Body, tc.code, tc.reason)
			}
			if tc.code != http.StatusOK {
				return
			}
			var out struct {
				Workflows []catalogue.Workflow `json:"workflows"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if len(out.Workflows) != 4 || !slices.Equal(out.Workflows[1].DefaultIn, tc.want) {
				t.Fatalf("workflows %+v", out.Workflows)
			}
			if got := strings.Contains(w.Body.String(), "acme/api"); got != (tc.token == "system-with-sub") {
				t.Fatalf("acme/api, which no person here reads, is named: %v", got)
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}
}
