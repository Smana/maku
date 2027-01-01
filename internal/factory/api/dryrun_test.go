// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/stages"
	"github.com/Smana/maku/internal/policy"
)

func postJSONAs(t *testing.T, h http.Handler, tok, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// TestADryRunStoresNothing proves that POST /v1/workflows/dry-run with a candidate YAML definition
// validates, compiles, and simulates in memory without storing the workflow or mutating config.
func TestADryRunStoresNothing(t *testing.T) {
	now := metav1.NewTime(time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC))
	tk := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot", Namespace: "agent-system"},
		Spec:       v1alpha1.TaskSpec{Repository: coordPrimary, PredictedClass: "docs", DataClass: "public"},
		Status: v1alpha1.TaskStatus{
			Phase:   v1alpha1.PhaseDone,
			EndedAt: &now,
			Outcome: "accepted",
			Profile: &v1alpha1.ProfileStatus{Name: "standard"},
			Usage:   v1alpha1.Usage{CostMicroUSD: 540_000},
			Stages: []v1alpha1.StageRecord{
				{Stage: "implement", Runs: 1, MicroUSD: 400_000},
				{Stage: "review", Runs: 1, MicroUSD: 140_000},
			},
		},
	}
	s := catalogueServer(false)
	s.Groups = policy.Groups{Member: "agents-member", Admin: "agents-admin"}
	member := coordHuman
	member.Groups = []string{"agents-member"}
	s.Auth = byToken{"member": member}
	sch := runtime.NewScheme()
	_ = v1alpha1.AddToScheme(sch)
	s.Rooms = fake.NewClientBuilder().WithScheme(sch).WithObjects(tk).Build()
	s.Namespace = "agent-system"

	beforeWorkflows := len(s.Cfg.Current().HarnessProfiles)
	beforeRoles := len(s.Cfg.Current().Roles)
	h := s.Handler()

	candidateYAML := `roles:
  security-reviewer:
    capability: read
    brief: roles/security-reviewer.md
workflows:
  thorough:
    budget: frontier
    stages:
      - {role: implementer, stall: true}
      - {role: reviewer, maxRounds: 2}
      - {role: security-reviewer}
`
	w := postJSONAs(t, h, "member", "/v1/workflows/dry-run", stages.DryRunRequest{
		Workflow:   "thorough",
		Definition: candidateYAML,
		Repository: coordPrimary,
		Last:       20,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("dry-run status = %d body=%s", w.Code, w.Body.String())
	}
	var res stages.DryRunResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Workflow != "thorough" || res.Tasks != 1 || len(res.Rows) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if !res.Rows[0].Unknown {
		t.Fatalf("expected unknown estimate with 0 security-reviewer samples, got %+v", res.Rows[0])
	}

	// Config must be completely untouched: neither "thorough" nor "security-reviewer" was stored.
	if got := len(s.Cfg.Current().HarnessProfiles); got != beforeWorkflows {
		t.Fatalf("HarnessProfiles grew from %d to %d", beforeWorkflows, got)
	}
	if _, ok := s.Cfg.Current().Workflow("thorough"); ok {
		t.Fatal("candidate workflow thorough was stored in config")
	}
	if got := len(s.Cfg.Current().Roles); got != beforeRoles {
		t.Fatalf("Roles grew from %d to %d", beforeRoles, got)
	}

	// Calling dry-run again for "thorough" without a definition must return 404 unknown_workflow.
	w2 := postJSONAs(t, h, "member", "/v1/workflows/dry-run", stages.DryRunRequest{
		Workflow:   "thorough",
		Repository: coordPrimary,
	})
	if w2.Code != http.StatusNotFound {
		t.Fatalf("after dry-run without definition: status = %d, want 404 (body=%s)", w2.Code, w2.Body.String())
	}

	// Invalid candidate YAML is refused with 400 invalid_definition.
	w3 := postJSONAs(t, h, "member", "/v1/workflows/dry-run", stages.DryRunRequest{
		Workflow:   "broken",
		Definition: "stages: [{role: reviewer}, {role: implementer}]\n",
	})
	if w3.Code != http.StatusBadRequest {
		t.Fatalf("invalid definition: status = %d, want 400 (body=%s)", w3.Code, w3.Body.String())
	}
}

// acmeServer serves ../catalogue/testdata/workflows.yaml over tasks. The person human reads acme/docs and acme/web, and
// nonmaint acme/web alone.
func acmeServer(t *testing.T, tasks ...v1alpha1.Task) *Server {
	t.Helper()
	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := catalogueServer(false)
	s.Cfg, s.Namespace = cfg, "agents"
	s.Owned = func(string) bool { return true }
	s.Auth.(byToken)["flaky"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:9", Sub: "9"}
	s.Access = routineReadWriteAccess{
		reads:  map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true},
		errFor: map[string]bool{"human:9": true},
	}
	sch := runtime.NewScheme()
	_ = v1alpha1.AddToScheme(sch)
	s.Rooms = fake.NewClientBuilder().WithScheme(sch).WithLists(&v1alpha1.TaskList{Items: tasks}).Build()
	return s
}

// ranIn is a public task of repository that ended in workflow: its implementer read a million tokens, and its reviewer
// this many.
func ranIn(workflow, name, repository string, millions int64) v1alpha1.Task {
	ended := metav1.NewTime(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	run := func(id, role, trigger string, millions int64) v1alpha1.RunRecord {
		return v1alpha1.RunRecord{ID: id, Role: role, Trigger: trigger, Tokens: millions * 1e6, TokensByKind: v1alpha1.TokenKinds{Input: millions * 1e6}}
	}
	return v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "agents"},
		Spec:       v1alpha1.TaskSpec{Repository: repository, Template: "pair", DataClass: "public"},
		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseDone, EndedAt: &ended, Profile: &v1alpha1.ProfileStatus{Name: workflow},
			Runs: []v1alpha1.RunRecord{run("aaaaaaaa", "implementer", "initial", 1), run("aaaaaaab", "reviewer", "review", millions)}},
	}
}

// WP3: a change tried on the page answers with the entry to copy, the workflow it makes and what it does to a task's
// cost, from the tasks the person can read. It changes nothing.
func TestATriedChange(t *testing.T) {
	s := acmeServer(t, ranIn("standard", "aaaaaaa2", "acme/docs", 1), ranIn("standard", "aaaaaaa3", "acme/web", 2),
		ranIn("standard", "aaaaaaa4", "acme/api", 90), ranIn("quick", "aaaaaaa5", "acme/web", 0))
	was, err := json.Marshal(s.Cfg)
	if err != nil {
		t.Fatal(err)
	}
	try := func(t *testing.T, token, body string) (*httptest.ResponseRecorder, stages.DryRunResult) {
		t.Helper()
		w := postJSONAs(t, s.Handler(), token, "/v1/workflows/dry-run", json.RawMessage(body))
		var out stages.DryRunResult
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return w, out
	}

	t.Run("a stage's settings", func(t *testing.T) {
		w, got := try(t, "human", `{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light", "effort": "", "maxRounds": 1}}}`)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if want := "workflows:\n  standard:\n    models: {reviewer: tier-light}\n    overrides:\n      reviewer: {maxRounds: 1}\n"; got.Entry != want {
			t.Errorf("entry\n%swant\n%s", got.Entry, want)
		}
		after, err := json.Marshal(got.After)
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"role":"reviewer","model":"tier-light","effort":"high","rounds":1,"tier":"frontier","from":{"effort":"agent","maxRounds":"yours","model":"yours"}}`; !strings.Contains(string(after), want) {
			t.Errorf("after %s\nwant %s in it", after, want)
		}
		if got.After == nil || !slices.Equal(got.After.DefaultIn, []string{"acme/docs", "acme/web"}) {
			t.Errorf("after %s, want the repositories the person reads in it", after)
		}
		// Three million tokens in two tasks, at $0.10 a million and not $1.50.
		estimate, _ := json.Marshal(got.Estimate)
		if want := `{"tasks":2,"usdPerTask":-2.1,"unknown":[{"stage":"reviewer","name":"effort"},{"stage":"reviewer","name":"maxRounds"}]}`; string(estimate) != want {
			t.Errorf("estimate %s\nwant     %s", estimate, want)
		}
	})
	t.Run("a stage back to the shipped one", func(t *testing.T) {
		w, got := try(t, "human", `{"workflow": "standard", "changes": {"reviewer": {"shipped": true}}}`)
		if want := "workflows:\n  standard: {}\n"; w.Code != http.StatusOK || got.Entry != want {
			t.Errorf("%d, entry %q, want %q", w.Code, got.Entry, want)
		}
	})
	t.Run("a definition of a workflow it has", func(t *testing.T) {
		// A frontier budget puts its implementer on kimi-frontier, at $3.00 a million tokens and not $1.40.
		w, got := try(t, "human", `{"workflow": "quick", "definition": "{budget: frontier, stepUp: none}"}`)
		estimate, _ := json.Marshal(got.Estimate)
		if want := `{"tasks":1,"usdPerTask":1.6}`; w.Code != http.StatusOK || got.Entry != "" || got.After == nil || string(estimate) != want {
			t.Errorf("%d %s\nwant the estimate %s", w.Code, w.Body, want)
		}
	})
	t.Run("a definition of a new one", func(t *testing.T) {
		w, got := try(t, "human", `{"workflow": "mine", "definition": "stages: [{role: implementer}]"}`)
		if w.Code != http.StatusOK || got.After == nil || got.Estimate != nil {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	})
	t.Run("GitHub does not answer for one of their repositories", func(t *testing.T) {
		defer func(a WriteChecker) { s.Access = a }(s.Access)
		s.Access = partlyAnswered{s.Access.(routineReadWriteAccess), "acme/web"}
		for _, body := range []string{`{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light"}}}`, `{"workflow": "quick", "definition": "{budget: frontier, stepUp: none}"}`} {
			if w, got := try(t, "human", body); w.Code != http.StatusOK || got.After == nil || got.Estimate != nil { // part of their tasks would read as all
				t.Errorf("%d %s\nwant it tried, with no estimate", w.Code, w.Body)
			}
		}
		if w, got := try(t, "human", `{"workflow": "standard", "repository": "acme/docs", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 1 {
			t.Errorf("%d %s\nwant an estimate: the one it names did answer", w.Code, w.Body)
		}
	})
	t.Run("one repository", func(t *testing.T) {
		if w, got := try(t, "human", `{"workflow": "standard", "repository": "acme/Docs", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 1 {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	})

	for name, tc := range map[string]struct {
		token, body string
		code        int
		want        string
	}{
		"a model that is none": {"human", `{"workflow": "careful", "changes": {"reviewer": {"model": "gpt-9"}}}`, http.StatusBadRequest,
			`{"detail":"workflows.careful.models.reviewer: \"gpt-9\" is not a model alias","error":"invalid_definition"}`},
		"a stage it does not have": {"human", `{"workflow": "quick", "changes": {"reviewer": {"maxRounds": 1}}}`, http.StatusBadRequest,
			`{"detail":"workflows.quick: it has no reviewer","error":"invalid_definition"}`},
		"a change to a definition": {"human", `{"workflow": "quick", "definition": "{}", "changes": {"implementer": {"search": true}}}`, http.StatusBadRequest,
			`{"error":"changes_or_definition"}`},
		"no workflow of that name":          {"human", `{"workflow": "deep", "changes": {"reviewer": {"maxRounds": 1}}}`, http.StatusNotFound, `{"error":"unknown_workflow"}`},
		"a repository they do not read":     {"human", `{"workflow": "quick", "repository": "acme/api"}`, http.StatusNotFound, `{"error":"not_found"}`},
		"someone who reads none":            {"reader", `{"workflow": "quick"}`, http.StatusNotFound, `{"error":"not_found"}`},
		"GitHub does not say what they can": {"flaky", `{"workflow": "quick"}`, http.StatusServiceUnavailable, `{"error":"link_unverified"}`},
		"nobody":                            {"", `{"workflow": "quick"}`, http.StatusUnauthorized, `{"error":"unauthenticated"}`},
		"a program":                         {"machine", `{"workflow": "quick"}`, http.StatusForbidden, `{"error":"human_only"}`},
		"a program with a sponsor":          {"slack", `{"workflow": "quick"}`, http.StatusForbidden, `{"error":"human_only"}`},
	} {
		t.Run(name, func(t *testing.T) {
			if w, _ := try(t, tc.token, tc.body); w.Code != tc.code || strings.TrimSpace(w.Body.String()) != tc.want {
				t.Fatalf("%d %s\nwant %d %s", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}
	t.Run("the broker, for a person signed in to it", func(t *testing.T) {
		if w, got := try(t, "system-with-sub", `{"workflow": "standard", "changes": {"reviewer": {"model": "tier-light"}}}`); got.Estimate == nil || got.Estimate.Tasks != 3 {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	})
	if now, err := json.Marshal(s.Cfg); err != nil || !bytes.Equal(now, was) {
		t.Errorf("the config changed: %v\n%s\nwas\n%s", err, now, was)
	}
}

// A model's price is the one the meter would use: of the model that serves it. Nobody has written down which one serves
// a name of the gateway's own, so the last implementer that asked for it tells.
func TestThePriceOfAModel(t *testing.T) {
	asked := func(hour int, alias, dataClass string, run v1alpha1.RunRecord) v1alpha1.Task {
		at := metav1.NewTime(time.Date(2027, 1, 1, hour, 0, 0, 0, time.UTC))
		run.Started = &at
		return v1alpha1.Task{Spec: v1alpha1.TaskSpec{DataClass: dataClass, Budget: v1alpha1.Budget{Model: alias}}, Status: v1alpha1.TaskStatus{Runs: []v1alpha1.RunRecord{run}}}
	}
	run := func(role, source string, served ...string) v1alpha1.RunRecord {
		return v1alpha1.RunRecord{Role: role, Provenance: v1alpha1.RunProvenance{ModelSource: source, ServedModels: served}}
	}
	stepped := asked(9, "tier-light", "public", run("implementer", "tier", "glm-5.3"))
	stepped.Status.RunsBeforeStep = 1 // on the model of the workflow it left
	tasks := []v1alpha1.Task{
		asked(3, "agent-default", "public", run("implementer", "tier", "glm-5.3")),
		asked(1, "agent-default", "public", run("implementer", "tier", "k3.1-pro")),
		asked(4, "agent-default", "public", run("implementer", "tier", "k3.1-pro", "mistral-small-2603")), // its judge's too
		asked(5, "agent-default", "public", run("implementer", "label", "k3.1-pro")),
		asked(6, "agent-default", "public", run("reviewer", "tier", "k3.1-pro")),
		asked(7, "agent-default", "internal", run("implementer", "tier", "glm-5.3-private")),
		stepped,
	}
	prices := map[string]config.Price{"glm-5.3": {Input: 2}, "k3.1-pro": {Input: 3}, "gemini-4-neon": {Input: 4}, "tier-frontier": {Input: 9}}
	price := priceOf(&config.Config{Meter: config.Meter{Prices: prices}}, tasks)
	for name, tc := range map[string]struct {
		alias, dataClass string
		want             int64 // for a token, 0 when nobody knows
	}{
		"a provider's":                          {"gemini-standard", "public", 4},
		"a provider's that has no price":        {"mistral-light", "public", 0},
		"the gateway's, from the last run":      {"agent-default", "public", 2},
		"the gateway's, for private code":       {"agent-default", "internal", 0},
		"the gateway's that nothing has run on": {"tier-light", "public", 0},
		"one priced by its own name":            {"tier-frontier", "public", 9},
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := price(tc.alias, tc.dataClass, v1alpha1.TokenKinds{Input: 1}); got != tc.want || ok != (tc.want != 0) {
				t.Fatalf("got %d %v, want %d", got, ok, tc.want)
			}
		})
	}
}
