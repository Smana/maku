// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
)

type fakeReadinessStore struct {
	mu        sync.Mutex
	dismissed map[string]map[string]bool // principal -> lower(repo) -> true
	finished  map[string]int             // lower(repo) -> count
	err       error
}

func newFakeReadinessStore(finished map[string]int) *fakeReadinessStore {
	return &fakeReadinessStore{
		dismissed: map[string]map[string]bool{},
		finished:  finished,
	}
}

func (f *fakeReadinessStore) AdviceReadinessDismissals(_ context.Context, principal string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]bool{}
	for k, v := range f.dismissed[principal] {
		out[k] = v
	}
	return out, nil
}

func (f *fakeReadinessStore) DismissAdviceReadiness(_ context.Context, principal, repository string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if f.dismissed[principal] == nil {
		f.dismissed[principal] = map[string]bool{}
	}
	f.dismissed[principal][strings.ToLower(repository)] = true
	return nil
}

func (f *fakeReadinessStore) FinishedTaskCounts(_ context.Context, repositories []string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]int{}
	for _, r := range repositories {
		k := strings.ToLower(r)
		if n := f.finished[k]; n > 0 {
			out[k] = n
		}
	}
	return out, nil
}

type fakeReadinessInspector struct {
	mu      sync.Mutex
	byRepo  map[string]advice.ReadinessInput
	errRepo map[string]error
	called  []string
}

func (f *fakeReadinessInspector) InspectReadiness(_ context.Context, repository string) (advice.ReadinessInput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = append(f.called, repository)
	if err := f.errRepo[strings.ToLower(repository)]; err != nil {
		return advice.ReadinessInput{}, err
	}
	return f.byRepo[strings.ToLower(repository)], nil
}

func readinessEnv(t *testing.T, rs *fakeReadinessStore, insp *fakeReadinessInspector, repos []string) env {
	t.Helper()
	entries := mustCatalogue(t)
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{
			"acme/fresh":  {"alice", "bob"},
			"acme/done":   {"alice", "bob"},
			"acme/ready":  {"alice", "bob"},
			"acme/broken": {"alice", "bob"},
		})
		// bob is a maintainer (write); alice only has read access.
		w.writes = map[string][]string{
			"acme/fresh":  {"bob"},
			"acme/done":   {"bob"},
			"acme/ready":  {"bob"},
			"acme/broken": {"bob"},
		}
		w.gate(s)
		s.Advice = newFakeAdvice()
		s.AdviceEntries = entries
		s.Readiness = rs
		s.ReadinessCheck = insp
		s.Catalogue = NewCatalogueCache(factoryServing(repos...), nil, nil)
	})
}

type readinessStaticAuth struct{ p authn.Principal }

func (a readinessStaticAuth) Authenticate(*http.Request) (authn.Principal, error) {
	return a.p, nil
}

func TestAdviceReadinessMaintainerFlow(t *testing.T) {
	rs := newFakeReadinessStore(map[string]int{
		"acme/done": 2,
	})
	insp := &fakeReadinessInspector{
		byRepo: map[string]advice.ReadinessInput{
			"acme/fresh": {HasAgentsMD: true, HasDeclaredChecks: false, HasAcceptanceIssueTemplate: false},
			"acme/ready": {HasAgentsMD: true, HasDeclaredChecks: true, HasAcceptanceIssueTemplate: true},
			"acme/done":  {},
		},
		errRepo: map[string]error{
			"acme/broken": errors.New("github timeout"),
		},
	}
	e := readinessEnv(t, rs, insp, []string{"acme/fresh", "acme/done", "acme/ready", "acme/broken"})

	// Maintainer (bob) sees only acme/fresh (0 finished tasks, missing 2 files); acme/done is skipped
	// before GitHub inspection, acme/ready has no findings, acme/broken is skipped on error.
	code, body := doReq(t, e, http.MethodGet, "/api/advice/readiness", "", as("bob", false))
	if code != http.StatusOK {
		t.Fatalf("GET readiness as maintainer: %d %s", code, body)
	}
	var resp struct {
		Items []readinessItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if len(resp.Items) != 1 || resp.Items[0].Repository != "acme/fresh" {
		t.Fatalf("items = %+v, want single acme/fresh", resp.Items)
	}
	var ids []string
	for _, f := range resp.Items[0].Findings {
		ids = append(ids, f.ID)
	}
	if !slices.Equal(ids, []string{advice.ReadinessNoDeclaredChecks, advice.ReadinessNoAcceptanceTemplate}) {
		t.Fatalf("finding ids = %v, want [no_declared_checks no_acceptance_template]", ids)
	}
	if slices.Contains(insp.called, "acme/done") {
		t.Fatalf("inspector was called for repo with finished tasks: %v", insp.called)
	}

	// Non-maintainer (alice) gets an empty list and cannot dismiss.
	if code, body := doReq(t, e, http.MethodGet, "/api/advice/readiness", "", as("alice", false)); code != http.StatusOK || strings.TrimSpace(body) != `{"items":[]}` {
		t.Fatalf("GET readiness as non-maintainer: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/readiness/dismiss", `{"repository":"acme/fresh"}`, as("alice", false)); code != http.StatusForbidden {
		t.Fatalf("POST dismiss as non-maintainer: %d, want 403", code)
	}

	// Maintainer dismisses acme/fresh -> 204; subsequent GET returns empty list.
	if code, body := doReq(t, e, http.MethodPost, "/api/advice/readiness/dismiss", `{"repository":"acme/fresh"}`, as("bob", false)); code != http.StatusNoContent {
		t.Fatalf("POST dismiss as maintainer: %d %s", code, body)
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/advice/readiness", "", as("bob", false)); code != http.StatusOK || strings.TrimSpace(body) != `{"items":[]}` {
		t.Fatalf("GET readiness after dismiss: %d %s", code, body)
	}
}

func TestAdviceReadinessRefusalsAndDisabled(t *testing.T) {
	// Recommendations disabled -> 404 on both routes.
	off := endedRoom(t, nil, closedUnmerged())
	if code, _ := doReq(t, off, http.MethodGet, "/api/advice/readiness", "", header("dev1")); code != http.StatusNotFound {
		t.Errorf("GET readiness when disabled: %d, want 404", code)
	}
	if code, _ := doReq(t, off, http.MethodPost, "/api/advice/readiness/dismiss", `{"repository":"acme/fresh"}`, header("dev1")); code != http.StatusNotFound {
		t.Errorf("POST dismiss when disabled: %d, want 404", code)
	}

	// Bad payloads on dismiss -> 400.
	rs := newFakeReadinessStore(nil)
	e := readinessEnv(t, rs, &fakeReadinessInspector{}, []string{"acme/fresh"})
	for _, bad := range []string{`{}`, `{"repository":"not-a-repo"}`, `{"repository":"acme/fresh","extra":1}`} {
		if code, _ := doReq(t, e, http.MethodPost, "/api/advice/readiness/dismiss", bad, as("bob", false)); code != http.StatusBadRequest {
			t.Errorf("POST dismiss %s: %d, want 400", bad, code)
		}
	}

	// Sponsored caller -> 403 on both routes.
	sponsoredEnv := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Humans = readinessStaticAuth{p: authn.Principal{
			ID:        "system:slack",
			Kind:      envelope.ActorSystem,
			Sponsored: true,
			Groups:    []string{"agents-members"},
			Expiry:    time.Now().Add(time.Hour),
		}}
		s.Advice = newFakeAdvice()
		s.Readiness = rs
		s.ReadinessCheck = &fakeReadinessInspector{}
	})
	if code, _ := doReq(t, sponsoredEnv, http.MethodGet, "/api/advice/readiness", "", http.Header{}); code != http.StatusForbidden {
		t.Errorf("GET readiness as sponsored: %d, want 403", code)
	}
	if code, _ := doReq(t, sponsoredEnv, http.MethodPost, "/api/advice/readiness/dismiss", `{"repository":"acme/fresh"}`, http.Header{}); code != http.StatusForbidden {
		t.Errorf("POST dismiss as sponsored: %d, want 403", code)
	}
}
