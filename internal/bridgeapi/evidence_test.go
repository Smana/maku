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
