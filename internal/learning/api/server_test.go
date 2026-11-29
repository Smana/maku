// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

type stubAuth struct {
	caller Caller
	err    error
}

func (a stubAuth) Authenticate(_ context.Context, _ *http.Request) (Caller, error) {
	return a.caller, a.err
}

func TestEpisodesAndEvidenceViewAPI(t *testing.T) {
	root := learningtest.NewFakeStore("")
	apiView := root.As(store.RoleLearningAPI)
	promoteView := root.As(store.RoleLearningPromote)
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}

	auth := &stubAuth{caller: Caller{Principal: "system:factory", Role: "factory"}}
	srv := NewServer(Options{
		Authenticator: auth,
		Episodes:      apiView,
		Rollbacks:     apiView,
		Redactor:      red,
	})
	srv.RegisterEvidenceRoutes()

	t.Run("sponsored caller refused on internal routes", func(t *testing.T) {
		auth.caller = Caller{Principal: "chat:slack:W1/U1", Role: "factory", Sponsored: true}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/episodes", strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("episodes idempotent ingest redacts secrets before storage", func(t *testing.T) {
		auth.caller = Caller{Principal: "system:factory", Role: "factory"}
		secret := "ghp_1234567890abcdef1234567890abcdef1234" // pragma: allowlist secret
		ev := journey.Event{
			ID: "ep_sec_1", Repository: "acme/app", DataClass: journey.DataClassInternal,
			Stage: journey.StageVerify, EventType: journey.EventCheckFailed, ActorStanding: journey.StandingMaintainer,
			SourceRef: "pr:1", SourceHash: "h1",
			Attestation: json.RawMessage(`{"note":"leaked ` + secret + `"}`),
			OccurredAt:  time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		}
		raw, _ := json.Marshal(ev)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/episodes", bytes.NewReader(raw))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("first ingest status = %d body=%s, want 201", rec.Code, rec.Body.String())
		}
		// Second identical post returns 200 inserted=false.
		req2 := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/episodes", bytes.NewReader(raw))
		rec2 := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusOK {
			t.Fatalf("duplicate ingest status = %d, want 200", rec2.Code)
		}
		stored, err := apiView.ListEpisodes(t.Context(), "acme/app", 10)
		if err != nil || len(stored) != 1 {
			t.Fatalf("ListEpisodes = (%d, %v)", len(stored), err)
		}
		if strings.Contains(string(stored[0].Attestation), secret) {
			t.Fatal("secret survived into stored attestation")
		}
	})

	t.Run("evidence view refuses public model route reading internal episode (A4)", func(t *testing.T) {
		auth.caller = Caller{Principal: "system:learning-reflect", Role: "reflect"}
		body := `{"repository":"acme/app","episodeIDs":["ep_sec_1"],"purpose":"structured_metadata","modelRouteClass":"public"}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/evidence:view", strings.NewReader(body))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "data_class_route_mismatch") {
			t.Fatalf("status=%d body=%s, want 403 data_class_route_mismatch", rec.Code, rec.Body.String())
		}

		// Internal route succeeds cleanly.
		bodyInt := `{"repository":"acme/app","episodeIDs":["ep_sec_1"],"purpose":"structured_metadata","modelRouteClass":"internal"}`
		reqInt := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/evidence:view", strings.NewReader(bodyInt))
		recInt := httptest.NewRecorder()
		srv.Handler().ServeHTTP(recInt, reqInt)
		if recInt.Code != http.StatusOK {
			t.Fatalf("internal route status=%d body=%s, want 200", recInt.Code, recInt.Body.String())
		}
	})

	t.Run("rollback route restores previous pointer", func(t *testing.T) {
		prevV, curV := learningtest.VariantHistory()
		_, _ = promoteView.PromoteVariant(t.Context(), learningtest.FixtureRepo, prevV, "", "system:promote", "v1")
		_, _ = promoteView.PromoteVariant(t.Context(), learningtest.FixtureRepo, curV, prevV.CurrentSHA, "system:promote", "v2")

		auth.caller = Caller{Principal: "system:broker", Role: "broker"}
		rb := `{"repository":"` + learningtest.FixtureRepo + `","scopeKey":"` + curV.ScopeKey + `","disputeID":"disp_api_1","actorSubject":"oidc:alice","reasonCode":"human_rollback"}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/rollbacks", strings.NewReader(rb))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("rollback status=%d body=%s, want 200", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), prevV.CurrentSHA) {
			t.Fatalf("rollback response missing previous SHA: %s", rec.Body.String())
		}
	})

	t.Run("unauthenticated caller returns 401 without echoing body", func(t *testing.T) {
		auth.err = errors.New("bad jwt")
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/episodes", strings.NewReader(`{"secret":"do-not-echo"}`))
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "do-not-echo") {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	})
}
