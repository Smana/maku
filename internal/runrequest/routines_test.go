// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoutinesClientForwardsAndValidates(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		query  string
		auth   string
		ct     string
		idem   string
		body   string
	}
	var seen []recordedReq
	var nextStatus int
	var nextBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, recordedReq{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			auth:   r.Header.Get("Authorization"),
			ct:     r.Header.Get("Content-Type"),
			idem:   r.Header.Get("Idempotency-Key"),
			body:   string(raw),
		})
		if nextStatus != 0 {
			w.WriteHeader(nextStatus)
		}
		_, _ = w.Write([]byte(nextBody))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}

	// Empty token fails before hitting HTTP.
	if _, err := f.ListRoutines(t.Context(), "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("empty token: got %v, want ErrForbidden", err)
	}
	// Invalid repo / routine fails before hitting HTTP.
	if _, err := f.ListRoutines(t.Context(), "tok", "../evil"); err == nil {
		t.Fatal("expected error for invalid repo filter")
	}
	if _, err := f.GetRoutine(t.Context(), "tok", "..", "maku", "dead-links"); err == nil {
		t.Fatal("expected error for invalid owner")
	}
	if _, _, err := f.RunRoutine(t.Context(), "tok", "Smana", "maku", "BAD_NAME", "k1", nil); err == nil {
		t.Fatal("expected error for invalid routine name")
	}
	if len(seen) != 0 {
		t.Fatalf("invalid inputs hit HTTP: %+v", seen)
	}

	// ListRoutines without filter.
	nextStatus = http.StatusOK
	nextBody = `{"routines":[]}`
	got, err := f.ListRoutines(t.Context(), "tok-1", "")
	if err != nil || string(got) != `{"routines":[]}` {
		t.Fatalf("ListRoutines = %s, err=%v", got, err)
	}
	if seen[0].method != http.MethodGet || seen[0].path != "/v1/routines" || seen[0].query != "" || seen[0].auth != "Bearer tok-1" {
		t.Fatalf("ListRoutines req = %+v", seen[0])
	}

	// ListRoutines with repo filter + >64 KiB response (e.g. 128 KiB).
	bigPad := strings.Repeat("a", 128<<10)
	nextBody = `{"routines":[{"routine":"` + bigPad + `"}]}`
	got, err = f.ListRoutines(t.Context(), "tok-1", "Smana/maku")
	if err != nil || len(got) < 128<<10 {
		t.Fatalf("large ListRoutines len=%d err=%v", len(got), err)
	}
	if seen[1].query != "repository=Smana%2Fmaku" {
		t.Fatalf("ListRoutines query = %q", seen[1].query)
	}

	// GetRoutine.
	nextBody = `{"routine":"dead-links"}`
	got, err = f.GetRoutine(t.Context(), "tok-2", "Smana", "maku", "dead-links")
	if err != nil || string(got) != `{"routine":"dead-links"}` {
		t.Fatalf("GetRoutine = %s err=%v", got, err)
	}
	if seen[2].path != "/v1/routines/Smana/maku/dead-links" {
		t.Fatalf("GetRoutine path = %q", seen[2].path)
	}

	// RunRoutine preserves 201 Created and forwards Idempotency-Key + body.
	nextStatus = http.StatusCreated
	nextBody = `{"task":"t1"}`
	status, got, err := f.RunRoutine(t.Context(), "tok-3", "Smana", "maku", "dead-links", "idem-1", json.RawMessage(`{"mode":"pr"}`))
	if err != nil || status != http.StatusCreated || string(got) != `{"task":"t1"}` {
		t.Fatalf("RunRoutine status=%d body=%s err=%v", status, got, err)
	}
	if seen[3].method != http.MethodPost || seen[3].path != "/v1/routines/Smana/maku/dead-links/runs" ||
		seen[3].idem != "idem-1" || seen[3].ct != "application/json" || seen[3].body != `{"mode":"pr"}` {
		t.Fatalf("RunRoutine req = %+v", seen[3])
	}

	// Error code with digit (mode_requires_phase2) is preserved, not clipped to "refused".
	nextStatus = http.StatusBadRequest
	nextBody = `{"error":"mode_requires_phase2"}`
	var ref ErrRefused
	if _, _, err := f.RunRoutine(t.Context(), "tok-3", "Smana", "maku", "dead-links", "idem-2", nil); !errors.As(err, &ref) || ref.Status != http.StatusBadRequest || ref.Reason != "mode_requires_phase2" {
		t.Fatalf("mode_requires_phase2 err = %v", err)
	}

	// Free-text error is clipped to "refused".
	nextStatus = http.StatusConflict
	nextBody = `{"error":"https://evil.example/leak"}`
	if _, _, err := f.RunRoutine(t.Context(), "tok-3", "Smana", "maku", "dead-links", "idem-3", nil); !errors.As(err, &ref) || ref.Reason != "refused" {
		t.Fatalf("free text err = %v", err)
	}

	// Invalid JSON on 200 is rejected.
	nextStatus = http.StatusOK
	nextBody = `{not-json`
	if _, err := f.GetRoutine(t.Context(), "tok-2", "Smana", "maku", "dead-links"); err == nil {
		t.Fatal("expected invalid json error")
	}

	// Pause & Resume (including 204 No Content handling).
	nextStatus = http.StatusOK
	nextBody = `{"paused":true}`
	if got, err := f.PauseRoutine(t.Context(), "tok-4", "Smana", "maku", "dead-links", json.RawMessage(`{"reason":"hold"}`)); err != nil || string(got) != `{"paused":true}` {
		t.Fatalf("PauseRoutine = %s err=%v", got, err)
	}
	nextStatus = http.StatusNoContent
	nextBody = ""
	if got, err := f.ResumeRoutine(t.Context(), "tok-4", "Smana", "maku", "dead-links", nil); err != nil || got != nil {
		t.Fatalf("ResumeRoutine 204 = %s err=%v", got, err)
	}
}

func TestRoutineDigestClient(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		query  string
		auth   string
	}
	var seen []recordedReq
	nextStatus := http.StatusOK
	nextBody := `{"window":"7d","repositories":[]}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, recordedReq{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			auth:   r.Header.Get("Authorization"),
		})
		w.WriteHeader(nextStatus)
		_, _ = w.Write([]byte(nextBody))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.RoutineDigest(t.Context(), "", nil, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("empty token: got %v, want ErrForbidden", err)
	}
	if _, err := f.RoutineDigest(t.Context(), "tok", []string{"../evil"}, "7d"); err == nil {
		t.Fatal("expected error for invalid repo")
	}
	if _, err := f.RoutineDigest(t.Context(), "tok", nil, "31d"); err == nil {
		t.Fatal("expected error for invalid window")
	}
	if len(seen) != 0 {
		t.Fatalf("invalid inputs hit HTTP: %+v", seen)
	}

	got, err := f.RoutineDigest(t.Context(), "tok-d", []string{"Smana/maku", "acme/api"}, "14d")
	if err != nil || string(got) != nextBody {
		t.Fatalf("RoutineDigest = %s err=%v", got, err)
	}
	if seen[0].method != http.MethodGet || seen[0].path != "/v1/routines/digest" || seen[0].auth != "Bearer tok-d" {
		t.Fatalf("req = %+v", seen[0])
	}
	if !strings.Contains(seen[0].query, "window=14d") || !strings.Contains(seen[0].query, "repositories=Smana%2Fmaku%2Cacme%2Fapi") {
		t.Fatalf("query = %q", seen[0].query)
	}

	nextStatus = http.StatusBadRequest
	nextBody = `{"error":"bad_window"}`
	var ref ErrRefused
	if _, err := f.RoutineDigest(t.Context(), "tok-d", nil, ""); !errors.As(err, &ref) || ref.Status != http.StatusBadRequest || ref.Reason != "bad_window" {
		t.Fatalf("ErrRefused = %v", err)
	}
}

func TestRoutineCatalogPreviewPutClient(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		auth   string
		ct     string
		body   string
	}
	var seen []recordedReq
	nextStatus := http.StatusOK
	nextBody := `{"ok":true}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, recordedReq{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			ct:     r.Header.Get("Content-Type"),
			body:   string(raw),
		})
		w.WriteHeader(nextStatus)
		_, _ = w.Write([]byte(nextBody))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.CatalogRoutines(t.Context(), ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CatalogRoutines empty token = %v", err)
	}
	if _, err := f.PreviewRoutine(t.Context(), "tok", "..", "maku", json.RawMessage(`{}`)); err == nil {
		t.Fatal("PreviewRoutine bad owner must fail")
	}
	if _, err := f.PutRoutine(t.Context(), "tok", "Smana", "maku", "BAD_NAME", json.RawMessage(`{}`)); err == nil {
		t.Fatal("PutRoutine bad routine must fail")
	}
	if len(seen) != 0 {
		t.Fatalf("invalid inputs hit HTTP: %+v", seen)
	}

	got, err := f.CatalogRoutines(t.Context(), "tok-1")
	if err != nil || string(got) != nextBody {
		t.Fatalf("CatalogRoutines = %s err=%v", got, err)
	}
	if seen[0].method != http.MethodGet || seen[0].path != "/v1/routines/catalog" || seen[0].auth != "Bearer tok-1" {
		t.Fatalf("CatalogRoutines req = %+v", seen[0])
	}

	got, err = f.PreviewRoutine(t.Context(), "tok-2", "Smana", "maku", json.RawMessage(`{"binding":{"name":"doc-drift"}}`))
	if err != nil || string(got) != nextBody {
		t.Fatalf("PreviewRoutine = %s err=%v", got, err)
	}
	if seen[1].method != http.MethodPost || seen[1].path != "/v1/routines/Smana/maku/preview" || seen[1].ct != "application/json" {
		t.Fatalf("PreviewRoutine req = %+v", seen[1])
	}

	got, err = f.PutRoutine(t.Context(), "tok-3", "Smana", "maku", "doc-drift", json.RawMessage(`{"mode":"propose"}`))
	if err != nil || string(got) != nextBody {
		t.Fatalf("PutRoutine = %s err=%v", got, err)
	}
	if seen[2].method != http.MethodPut || seen[2].path != "/v1/routines/Smana/maku/doc-drift" || seen[2].ct != "application/json" {
		t.Fatalf("PutRoutine req = %+v", seen[2])
	}
}

func TestRoutineSuggestionsClient(t *testing.T) {
	type recordedReq struct {
		method string
		path   string
		query  string
		auth   string
	}
	var seen []recordedReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, recordedReq{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			auth:   r.Header.Get("Authorization"),
		})
		_, _ = w.Write([]byte(`{"suggestions":[]}`))
	}))
	defer srv.Close()

	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.RoutineSuggestions(t.Context(), "", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("empty token: got %v, want ErrForbidden", err)
	}
	if _, err := f.RoutineSuggestions(t.Context(), "tok", "../evil"); err == nil {
		t.Fatal("expected error for invalid repository")
	}
	if len(seen) != 0 {
		t.Fatalf("invalid inputs hit HTTP: %+v", seen)
	}

	if got, err := f.RoutineSuggestions(t.Context(), "tok-1", ""); err != nil || string(got) != `{"suggestions":[]}` {
		t.Fatalf("RoutineSuggestions all = %s err=%v", got, err)
	}
	if seen[0].method != http.MethodGet || seen[0].path != "/v1/routines/suggestions" || seen[0].query != "" || seen[0].auth != "Bearer tok-1" {
		t.Fatalf("RoutineSuggestions all req = %+v", seen[0])
	}

	if got, err := f.RoutineSuggestions(t.Context(), "tok-2", "Smana/maku"); err != nil || string(got) != `{"suggestions":[]}` {
		t.Fatalf("RoutineSuggestions repo = %s err=%v", got, err)
	}
	if seen[1].method != http.MethodGet || seen[1].path != "/v1/routines/suggestions" || seen[1].query != "repository=Smana%2Fmaku" || seen[1].auth != "Bearer tok-2" {
		t.Fatalf("RoutineSuggestions repo req = %+v", seen[1])
	}
}
