// SPDX-License-Identifier: Apache-2.0

package client

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/journey"
)

func TestClientTLSAndTokenRotation(t *testing.T) {
	if _, err := New(Options{BaseURL: "http://learning.svc:8083"}); err == nil {
		t.Fatal("expected refusal for plaintext http URL without AllowPlaintext")
	}

	tokPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokPath, []byte("tok-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotAuth string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"e1","inserted":true}`))
	}))
	defer ts.Close()

	cl, err := New(Options{
		BaseURL:    ts.URL,
		TokenFile:  tokPath,
		HTTPClient: ts.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := journey.Event{
		ID: "e1", Repository: "acme/app", DataClass: journey.DataClassPublic,
		Stage: journey.StageVerify, EventType: journey.EventCheckFailed, ActorStanding: journey.StandingSystem,
		SourceRef: "pr:1", SourceHash: "h1", OccurredAt: time.Now().UTC(),
	}
	if err := cl.SendEpisode(t.Context(), ev); err != nil {
		t.Fatalf("SendEpisode v1: %v", err)
	}
	if gotAuth != "Bearer tok-v1" {
		t.Fatalf("Authorization = %q, want Bearer tok-v1", gotAuth)
	}

	// Token rotation on disk takes effect immediately without recreating Client.
	if err := os.WriteFile(tokPath, []byte("tok-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cl.SendEpisode(t.Context(), ev); err != nil {
		t.Fatalf("SendEpisode v2: %v", err)
	}
	if gotAuth != "Bearer tok-v2" {
		t.Fatalf("Authorization after rotation = %q, want Bearer tok-v2", gotAuth)
	}
}
