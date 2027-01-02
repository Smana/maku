// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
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
			var out catalogue.WorkflowList
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			// What a change to a stage may name: what this config accepts.
			if c := out.Choices; c == nil || !slices.Contains(c.Models, "gemini-standard") || slices.Contains(c.Models, "deepseek-light") ||
				!slices.Contains(c.Judges, "mistral-light") || slices.Contains(c.Judges, "gemini-standard") {
				t.Fatalf("choices %+v", c)
			}
			wantLabels := map[string]string{
				"agent-default":   "coding agent's default",
				"tier-light":      "light tier (fastest)",
				"tier-standard":   "standard tier (balanced)",
				"tier-frontier":   "frontier tier (most capable)",
				"gemini-standard": "gemini-4-neon (public code)",
				"kimi-frontier":   "k3.1-pro (public code)",
				"mistral-light":   "mistral-small-2603 (public code)",
			}
			if !maps.Equal(out.Choices.ModelLabels, wantLabels) {
				t.Fatalf("modelLabels = %v, want %v", out.Choices.ModelLabels, wantLabels)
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

// partlyAnswered is a GitHub that does not answer for one repository.
type partlyAnswered struct {
	routineReadWriteAccess
	silent string
}

func (a partlyAnswered) CanRead(ctx context.Context, p authn.Principal, repository string) (bool, error) {
	if repository == a.silent {
		return false, errors.New("github unavailable")
	}
	return a.routineReadWriteAccess.CanRead(ctx, p, repository)
}

// WP2: the figures cover the repositories the person can read, and nothing tells them of a task elsewhere. They are
// left out when the factory cannot know them all: a part of them would read as all.
func TestAWorkflowsResultsAreTheReadersOwn(t *testing.T) {
	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	sch := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(sch); err != nil {
		t.Fatal(err)
	}
	var tasks []client.Object
	for i, of := range []struct {
		repository, phase, version string
	}{
		{"acme/docs", v1alpha1.PhaseDone, ""}, {"Acme/Docs", v1alpha1.PhaseDone, ""}, {"acme/web", v1alpha1.PhaseClosed, ""},
		{"acme/api", v1alpha1.PhaseDone, "0123456789ab"}, {"acme/api", v1alpha1.PhaseDone, cfg.WorkflowHash("standard")},
		{"acme/gone", v1alpha1.PhaseDone, "0123456789ab"}, // the factory no longer serves it
	} {
		at := metav1.NewTime(time.Date(2027, 1, 4, i, 0, 0, 0, time.UTC))
		tasks = append(tasks, &v1alpha1.Task{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("aaaaaaa%d", i), Namespace: "agent-system", CreationTimestamp: at},
			Spec:       v1alpha1.TaskSpec{Repository: of.repository, Template: "pair"},
			Status: v1alpha1.TaskStatus{Phase: of.phase, Runs: []v1alpha1.RunRecord{{Started: &at}},
				Profile: &v1alpha1.ProfileStatus{Name: "standard", Hash: of.version}},
		})
	}
	s := catalogueServer(false)
	s.Cfg, s.Namespace, s.Owned = cfg, "agent-system", func(string) bool { return true }
	readers := routineReadWriteAccess{reads: map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true}}
	held := fake.NewClientBuilder().WithScheme(sch).WithObjects(tasks...).Build()
	broken := interceptor.NewClient(held, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
		return errors.New("the cache is not ready")
	}})

	for name, tc := range map[string]struct {
		token  string
		access WriteChecker
		rooms  client.Client
		want   string // standard's results
	}{
		"a reader of two repositories":           {"human", readers, held, `{"tasks":3,"merged":2}`},
		"a reader of one":                        {"nonmaint", readers, held, `{"tasks":1,"merged":0}`},
		"the broker, for the one person it has":  {"system-with-sub", readers, held, `{"tasks":5,"merged":4,"lastChange":{"from":"yours","firstUsed":"2027-01-04T04:00:00Z","before":{"tasks":4,"merged":3},"since":{"tasks":1,"merged":1}}}`},
		"GitHub does not answer for one of them": {"human", partlyAnswered{readers, "acme/web"}, held, ""},
		"the tasks cannot be read":               {"human", readers, broken, ""},
		"there is no reader of tasks":            {"human", readers, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s.Access, s.Rooms = tc.access, tc.rooms
			w := getAs(s.Handler(), tc.token, "/v1/workflows")
			var out struct {
				Workflows []struct {
					Name    string          `json:"name"`
					Results json.RawMessage `json:"results"`
				} `json:"workflows"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out.Workflows) != 4 {
				t.Fatalf("%d %s (%v), want the four workflows", w.Code, w.Body, err)
			}
			for _, wf := range out.Workflows {
				want := tc.want
				if want != "" && wf.Name != "standard" {
					want = `{"tasks":0,"merged":0}`
				}
				if string(wf.Results) != want {
					t.Errorf("%s: %s, want %s", wf.Name, wf.Results, want)
				}
			}
		})
	}
}
