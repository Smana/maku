// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

type fakeEvidence struct {
	got []store.TaskEvidenceInput
	err error
}

func (f *fakeEvidence) RecordTaskEvidence(_ context.Context, in store.TaskEvidenceInput) (int, error) {
	f.got = append(f.got, in)
	return len(in.Items), f.err
}

type flagToken struct{}

// Payload flags any payload holding "ghp_", standing in for gitleaks.
func (flagToken) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	if strings.Contains(string(raw), "ghp_") {
		return raw, []string{"github-pat"}, nil
	}
	return raw, nil, nil
}

func TestTaskEvidenceRoute(t *testing.T) {
	ok := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": []string{"lint"}}
	tooMany := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": make([]string, store.MaxEvidenceItems+1)}
	for name, c := range map[string]struct {
		body   any
		token  string
		code   int
		reason string
	}{
		"the factory posts":         {body: ok, token: "sys:" + factory, code: http.StatusOK},
		"another system is refused": {body: ok, token: "sys:system:triage", code: http.StatusForbidden, reason: wire.ReasonNotPermitted},
		"a run is refused":          {body: ok, token: "run:" + runA, code: http.StatusUnauthorized, reason: wire.ReasonUnauthenticated},
		"an unknown kind":           {body: map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "transcript", "items": []string{"x"}}, token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"a bad room":                {body: map[string]any{"roomID": "nope", "repository": "Smana/maku", "kind": "ci_failure", "items": []string{"x"}}, token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"a bad repository":          {body: map[string]any{"roomID": room, "repository": "no good", "kind": "ci_failure", "items": []string{"x"}}, token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"more items than the bound": {body: tooMany, token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"no items":                  {body: map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": []string{}}, token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"a secret-shaped item is dropped": {body: map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure",
			"items": []string{"lint", "ghp_0123456789abcdef0123456789abcdef0123"}}, token: "sys:" + factory, code: http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newServer(t)
			s.OutputClient = factory
			f := &fakeEvidence{}
			s.TaskEvidence = f
			s.RoomRepository = roomRepos(map[string]string{room: "Smana/maku"})
			s.Redactor = flagToken{}
			rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", c.token, c.body)
			if rec.Code != c.code {
				t.Fatalf("code %d: %s", rec.Code, rec.Body)
			}
			if c.code != http.StatusOK {
				if got := reason(t, rec); got != c.reason {
					t.Fatalf("reason %q, want %q", got, c.reason)
				}
				if len(f.got) != 0 {
					t.Fatal("a refused post reached the store")
				}
				return
			}
			if len(f.got) != 1 || f.got[0].Kind != "ci_failure" || len(f.got[0].Items) != 1 || f.got[0].Items[0] != "lint" {
				t.Fatalf("stored %#v", f.got)
			}
			if !strings.Contains(rec.Body.String(), `"stored":1`) {
				t.Fatalf("body %s", rec.Body)
			}
		})
	}
}

func TestTaskEvidenceStoreErrors(t *testing.T) {
	body := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": []string{"lint"}}
	for name, c := range map[string]struct {
		err  error
		code int
	}{
		"an unknown room is the caller's":  {&pgconn.PgError{Code: "23503", Message: "secret-ish detail"}, http.StatusBadRequest},
		"a refused value is the caller's":  {&pgconn.PgError{Code: "23514", Message: "secret-ish detail"}, http.StatusBadRequest},
		"any other failure is unavailable": {errors.New("boom secret-ish detail"), http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newServer(t)
			s.OutputClient = factory
			s.TaskEvidence = &fakeEvidence{err: c.err}
			s.RoomRepository = roomRepos(map[string]string{room: "Smana/maku"})
			rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, body)
			if rec.Code != c.code {
				t.Fatalf("code %d: %s", rec.Code, rec.Body)
			}
			if strings.Contains(rec.Body.String(), "secret-ish") {
				t.Fatalf("the error text leaked: %s", rec.Body)
			}
		})
	}
}

// roomRepos answers each room's repository from m; a room missing from it is not found.
func roomRepos(m map[string]string) func(context.Context, string) (string, error) {
	return func(_ context.Context, id string) (string, error) { return m[id], nil }
}

// The repository is the room's: a post naming another, or a room with none, is refused; the store
// gets the room's spelling.
func TestTaskEvidenceTakesTheRoomsRepository(t *testing.T) {
	post := func(repo string) map[string]any {
		return map[string]any{"roomID": room, "repository": repo, "kind": "ci_failure", "items": []string{"lint"}}
	}
	for _, c := range []struct {
		name  string
		repos func(context.Context, string) (string, error)
		body  map[string]any
		code  int
	}{
		{name: "the room's repository, another case", repos: roomRepos(map[string]string{room: "Smana/maku"}), body: post("smana/MAKU"), code: http.StatusOK},
		{name: "another repository is refused", repos: roomRepos(map[string]string{room: "Smana/maku"}), body: post("Smana/other"), code: http.StatusBadRequest},
		{name: "a room naming none is refused", repos: roomRepos(map[string]string{room: ""}), body: post("Smana/maku"), code: http.StatusBadRequest},
		{name: "an unknown room is refused", repos: roomRepos(nil), body: post("Smana/maku"), code: http.StatusBadRequest},
		{name: "an unreadable room is unavailable", repos: func(context.Context, string) (string, error) { return "", errors.New("down") },
			body: post("Smana/maku"), code: http.StatusServiceUnavailable},
		{name: "no room reader refuses, as an unwired route", body: post("Smana/maku"), code: http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := newServer(t)
			s.OutputClient = factory
			f := &fakeEvidence{}
			s.TaskEvidence, s.RoomRepository = f, c.repos
			rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, c.body)
			if rec.Code != c.code {
				t.Fatalf("code %d: %s", rec.Code, rec.Body)
			}
			if c.code != http.StatusOK {
				if len(f.got) != 0 {
					t.Fatal("a refused post reached the store")
				}
				return
			}
			if len(f.got) != 1 || f.got[0].Repository != "Smana/maku" {
				t.Fatalf("stored %#v, want the room's repository", f.got)
			}
		})
	}
}

// A failing check's summary and the pull request reach the store; a summary the redactor flags is
// dropped, its check kept; a summary for an item not posted is ignored.
func TestTaskEvidenceCarriesSummariesAndThePullRequest(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	f := &fakeEvidence{}
	s.TaskEvidence = f
	s.RoomRepository = roomRepos(map[string]string{room: "Smana/maku"})
	s.Redactor = flagToken{}
	body := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "pr": 41, "items": []string{"tflint", "test"},
		"details": map[string]string{"tflint": "3 issues found", "test": "token ghp_0123456789abcdef0123456789abcdef0123 leaked", "other": "x"}}
	rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d: %s", rec.Code, rec.Body)
	}
	if len(f.got) != 1 || f.got[0].PR != 41 || len(f.got[0].Items) != 2 {
		t.Fatalf("stored %#v", f.got)
	}
	if d := f.got[0].Details; len(d) != 1 || d["tflint"] != "3 issues found" {
		t.Fatalf("details %#v, want tflint's alone", d)
	}
	neg := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "pr": -1, "items": []string{"lint"}}
	if rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, neg); rec.Code != http.StatusBadRequest {
		t.Fatalf("a negative pull request: code %d", rec.Code)
	}
}

// countingRedactor counts the payloads it scans.
type countingRedactor struct{ n *int }

func (c countingRedactor) Payload(ctx context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	*c.n++
	return flagToken{}.Payload(ctx, raw)
}

// M2, M3: a detail the store would refuse is dropped before the redactor runs on it, and a pull
// request number past the column's int32 is the caller's 400, not a 500.
func TestTaskEvidenceBoundsDetailsAndPullRequests(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	f := &fakeEvidence{}
	s.TaskEvidence = f
	s.RoomRepository = roomRepos(map[string]string{room: "Smana/maku"})
	scans := 0
	s.Redactor = countingRedactor{&scans}
	body := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": []string{"lint"},
		"details": map[string]string{"lint": strings.Repeat("x", 201)}}
	if rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, body); rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	if scans != 1 || len(f.got) != 1 || len(f.got[0].Details) != 0 {
		t.Fatalf("scans %d (the item alone), stored %#v", scans, f.got)
	}
	big := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "pr": int64(1) << 31, "items": []string{"lint"}}
	if rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, big); rec.Code != http.StatusBadRequest {
		t.Fatalf("a pull request past int32: code %d", rec.Code)
	}
}

func TestTaskEvidenceFailsClosedWithoutRedactor(t *testing.T) {
	s, _, _ := newServer(t)
	s.OutputClient = factory
	f := &fakeEvidence{}
	s.TaskEvidence = f
	s.RoomRepository = roomRepos(map[string]string{room: "Smana/maku"})
	s.Redactor = nil
	body := map[string]any{"roomID": room, "repository": "Smana/maku", "kind": "ci_failure", "items": []string{"lint"}}
	rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/evidence", "sys:"+factory, body)
	if rec.Code != http.StatusServiceUnavailable || reason(t, rec) != wire.ReasonLogUnavailable || len(f.got) != 0 {
		t.Fatalf("code %d %s, stored %#v", rec.Code, rec.Body, f.got)
	}
}
