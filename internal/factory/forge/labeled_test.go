// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type staticTokenSource string

func (s staticTokenSource) Token(context.Context) (string, error) { return string(s), nil }

func TestLabeledConditionalCaching(t *testing.T) {
	var (
		mu         sync.Mutex
		mode       = "v1"
		seenINM    []string
		seenStates []string
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/Smana/demo/issues" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		cur := mode
		seenINM = append(seenINM, r.Header.Get("If-None-Match"))
		seenStates = append(seenStates, r.URL.Query().Get("state"))
		mu.Unlock()

		label := r.URL.Query().Get("labels")
		if label == "factory/revert" {
			if r.Header.Get("If-None-Match") == `"rev1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"rev1"`)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"number":20,"pull_request":{"url":"https://api.github.com/repos/Smana/demo/pulls/20"}}]`))
			return
		}

		switch cur {
		case "v1":
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"number":7},{"number":8,"pull_request":{"url":"https://api.github.com/repos/Smana/demo/pulls/8"}}]`))
		case "v2":
			if r.Header.Get("If-None-Match") == `"v2"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"v2"`)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"number":9}]`))
		case "err":
			w.WriteHeader(http.StatusInternalServerError)
		case "v3":
			w.Header().Set("ETag", `"v3"`)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"number":10}]`))
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	clock := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	g, err := ConnectTokens(t.Context(), Options{
		Repository: "Smana/demo",
		APIURL:     srv.URL + "/",
		UserAgent:  "maku-test",
		HTTP:       srv.Client(),
		Now:        clock,
	}, staticTokenSource("tok"))
	if err != nil {
		t.Fatalf("ConnectTokens: %v", err)
	}

	// 1. First call: 200 with ETag "v1".
	got, err := g.Labeled(t.Context(), "factory/ready")
	if err != nil {
		t.Fatalf("first Labeled: %v", err)
	}
	wantV1 := []Item{{Number: 7}, {Number: 8, PullRequest: true}}
	if !reflect.DeepEqual(got, wantV1) {
		t.Fatalf("first Labeled = %+v, want %+v", got, wantV1)
	}
	// Mutate caller's slice to verify defensive copy on cache hit.
	got[0].Number = 999

	// 2. Advance past freshFor and hit 304: must return unmutated cached items and mark healthy.
	advance(freshFor + time.Minute)
	if g.Healthy(clock()) {
		t.Fatal("expected unhealthy before 304 refresh")
	}
	got, err = g.Labeled(t.Context(), "factory/ready")
	if err != nil {
		t.Fatalf("304 Labeled: %v", err)
	}
	if !reflect.DeepEqual(got, wantV1) {
		t.Fatalf("304 Labeled = %+v, want %+v", got, wantV1)
	}
	if !g.Healthy(clock()) {
		t.Fatal("304 must call mark(nil) so /readyz stays healthy")
	}

	// 3. Independent label key (factory/revert uses state=all).
	rev, err := g.Labeled(t.Context(), "factory/revert")
	if err != nil {
		t.Fatalf("revert Labeled: %v", err)
	}
	wantRev := []Item{{Number: 20, PullRequest: true}}
	if !reflect.DeepEqual(rev, wantRev) {
		t.Fatalf("revert Labeled = %+v, want %+v", rev, wantRev)
	}
	rev, err = g.Labeled(t.Context(), "factory/revert")
	if err != nil || !reflect.DeepEqual(rev, wantRev) {
		t.Fatalf("revert 304 Labeled = %+v, %v", rev, err)
	}

	// 4. Cache update: server changes to v2 -> 200 replaces entry, next call hits 304 with "v2".
	mu.Lock()
	mode = "v2"
	mu.Unlock()
	got, err = g.Labeled(t.Context(), "factory/ready")
	if err != nil {
		t.Fatalf("v2 Labeled: %v", err)
	}
	wantV2 := []Item{{Number: 9}}
	if !reflect.DeepEqual(got, wantV2) {
		t.Fatalf("v2 Labeled = %+v, want %+v", got, wantV2)
	}
	got, err = g.Labeled(t.Context(), "factory/ready")
	if err != nil || !reflect.DeepEqual(got, wantV2) {
		t.Fatalf("v2 304 Labeled = %+v, %v", got, err)
	}

	// 5. Error drops cached ETag so the next call sends no If-None-Match.
	mu.Lock()
	mode = "err"
	mu.Unlock()
	if _, err := g.Labeled(t.Context(), "factory/ready"); err == nil {
		t.Fatal("expected error on 500")
	}

	mu.Lock()
	mode = "v3"
	mu.Unlock()
	got, err = g.Labeled(t.Context(), "factory/ready")
	if err != nil {
		t.Fatalf("v3 Labeled: %v", err)
	}
	if !reflect.DeepEqual(got, []Item{{Number: 10}}) {
		t.Fatalf("v3 Labeled = %+v, want [{10 false}]", got)
	}

	mu.Lock()
	defer mu.Unlock()
	wantINM := []string{"", `"v1"`, "", `"rev1"`, `"v1"`, `"v2"`, `"v2"`, ""}
	if !reflect.DeepEqual(seenINM, wantINM) {
		t.Fatalf("If-None-Match sequence = %v, want %v", seenINM, wantINM)
	}
	wantStates := []string{"open", "open", "all", "all", "open", "open", "open", "open"}
	if !reflect.DeepEqual(seenStates, wantStates) {
		t.Fatalf("state sequence = %v, want %v", seenStates, wantStates)
	}
}

func TestLabeledConcurrent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get("If-None-Match") == `"etag-1"` && n%3 != 0 {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if n%7 == 0 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("ETag", `"etag-1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"number":42}]`))
	}))
	defer srv.Close()

	g, err := ConnectTokens(t.Context(), Options{
		Repository: "Smana/demo",
		APIURL:     srv.URL + "/",
		UserAgent:  "maku-test",
		HTTP:       srv.Client(),
		Now:        time.Now,
	}, staticTokenSource("tok"))
	if err != nil {
		t.Fatalf("ConnectTokens: %v", err)
	}

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				items, err := g.Labeled(t.Context(), "factory/ready")
				if err != nil {
					continue
				}
				if len(items) != 1 || items[0].Number != 42 {
					t.Errorf("unexpected items: %+v", items)
					return
				}
				items[0].Number = -1 // mutate returned slice under concurrency
			}
		}()
	}
	wg.Wait()
}
