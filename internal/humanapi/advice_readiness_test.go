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
	dismissed map[string]time.Time // lower(repo) -> the last dismissal
	finished  map[string]int       // lower(repo) -> count
}

func newFakeReadinessStore(finished map[string]int) *fakeReadinessStore {
	return &fakeReadinessStore{dismissed: map[string]time.Time{}, finished: finished}
}

func (f *fakeReadinessStore) AdviceReadinessDismissed(_ context.Context, repository string, since time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dismissed[strings.ToLower(repository)].After(since), nil
}

func (f *fakeReadinessStore) DismissAdviceReadiness(_ context.Context, _, repository string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dismissed[strings.ToLower(repository)] = now
	return nil
}

func (f *fakeReadinessStore) FinishedTaskCounts(_ context.Context, repositories []string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]int{}
	for _, r := range repositories {
		out[strings.ToLower(r)] = f.finished[strings.ToLower(r)]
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

// readinessEnv is acme/fresh with two maintainers, bob and carol, and a reader, alice; mallory reads nothing.
func readinessEnv(t *testing.T, rs *fakeReadinessStore, insp *fakeReadinessInspector) env {
	t.Helper()
	entries := mustCatalogue(t)
	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		read, write := map[string][]string{}, map[string][]string{}
		for _, repo := range []string{"acme/fresh", "acme/done", "acme/broken"} {
			read[repo], write[repo] = []string{"alice", "bob", "carol"}, []string{"bob", "carol"}
		}
		w := world(read)
		w.writes = write
		w.gate(s)
		s.Advice = newFakeAdvice()
		s.AdviceEntries = entries
		s.Readiness = rs
		s.ReadinessCheck = insp
	})
}

type readinessStaticAuth struct{ p authn.Principal }

func (a readinessStaticAuth) Authenticate(*http.Request) (authn.Principal, error) {
	return a.p, nil
}

func TestAdviceReadinessIsPerRepository(t *testing.T) {
	rs := newFakeReadinessStore(map[string]int{"acme/done": 2})
	insp := &fakeReadinessInspector{
		byRepo:  map[string]advice.ReadinessInput{"acme/fresh": {HasAgentsMD: true}},
		errRepo: map[string]error{"acme/broken": errors.New("github timeout")},
	}
	e := readinessEnv(t, rs, insp)
	read := func(who, repo string) (int, []string) {
		t.Helper()
		code, body := doReq(t, e, http.MethodGet, "/api/advice/readiness?repository="+repo, "", as(who, false))
		var got struct {
			Findings []advice.ReadinessFinding `json:"findings"`
		}
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("decode %s: %v", body, err)
			}
		}
		ids := []string{}
		for _, f := range got.Findings {
			ids = append(ids, f.ID)
		}
		return code, ids
	}
	missing := []string{advice.ReadinessNoDeclaredChecks, advice.ReadinessNoAcceptanceTemplate}

	if code, ids := read("bob", "acme/fresh"); code != http.StatusOK || !slices.Equal(ids, missing) {
		t.Fatalf("a maintainer reads %d %v, want %v", code, ids, missing)
	}
	if code, ids := read("alice", "acme/fresh"); code != http.StatusOK || len(ids) != 0 {
		t.Fatalf("a reader reads %d %v, want no finding", code, ids)
	}
	if code, ids := read("bob", "acme/done"); code != http.StatusOK || len(ids) != 0 || slices.Contains(insp.called, "acme/done") {
		t.Fatalf("a repository with finished tasks reads %d %v, inspected %v", code, ids, insp.called)
	}
	for who, want := range map[string]int{"bob acme/broken": http.StatusServiceUnavailable, "mallory acme/fresh": http.StatusForbidden, "bob nonsense": http.StatusBadRequest} {
		name, repo, _ := strings.Cut(who, " ")
		if code, _ := read(name, repo); code != want {
			t.Errorf("%s: %d, want %d", who, code, want)
		}
	}

	dismiss := func(who string) int {
		code, _ := doReq(t, e, http.MethodPost, "/api/advice/readiness/dismiss", `{"repository":"acme/fresh"}`, as(who, false))
		return code
	}
	if code := dismiss("alice"); code != http.StatusForbidden {
		t.Fatalf("a reader dismisses: %d, want 403", code)
	}
	if code := dismiss("bob"); code != http.StatusNoContent {
		t.Fatalf("a maintainer dismisses: %d, want 204", code)
	}
	if _, ids := read("carol", "acme/fresh"); len(ids) != 0 {
		t.Fatalf("the other maintainer still reads %v", ids)
	}
	rs.dismissed["acme/fresh"] = time.Now().Add(-91 * 24 * time.Hour)
	if _, ids := read("carol", "acme/fresh"); !slices.Equal(ids, missing) {
		t.Fatalf("after 90 days it reads %v, want %v", ids, missing)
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
	e := readinessEnv(t, rs, &fakeReadinessInspector{})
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
