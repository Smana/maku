// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/learning/journey"
)

func TestHTTPModelClientDataClassRoutingAndStrictJSON(t *testing.T) {
	t.Run("internal evidence is refused when only public route exists (A4)", func(t *testing.T) {
		pubCalled := false
		pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			pubCalled = true
			w.WriteHeader(http.StatusOK)
		}))
		defer pub.Close()

		cl := &HTTPModelClient{
			PublicRoute: &RouteEndpoint{URL: pub.URL, DataClass: journey.DataClassPublic},
			Client:      pub.Client(),
		}
		_, err := cl.Distill(t.Context(), ModelRequest{
			Repository: "Smana/maku",
			DataClass:  journey.DataClassInternal,
			Model:      "local-reflect",
		})
		if !errors.Is(err, ErrRouteDataClassRefused) {
			t.Fatalf("want ErrRouteDataClassRefused, got %v", err)
		}
		if pubCalled {
			t.Fatal("internal evidence must never hit public route")
		}
	})

	t.Run("rejects unknown chain-of-thought fields in model response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"modelVersion":"v1","tokensUsed":50,"summary":"ok","chainOfThought":"secret thoughts","candidates":[]}`))
		}))
		defer srv.Close()

		cl := &HTTPModelClient{
			PublicRoute: &RouteEndpoint{URL: srv.URL, DataClass: journey.DataClassPublic},
			Client:      srv.Client(),
		}
		if _, err := cl.Distill(t.Context(), ModelRequest{Repository: "Smana/maku", DataClass: journey.DataClassPublic}); !errors.Is(err, ErrModelResponseInvalid) {
			t.Fatalf("want ErrModelResponseInvalid for unknown CoT field, got %v", err)
		}
	})

	t.Run("routes public evidence to public endpoint and parses strict response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"modelVersion":"m-2026","tokensUsed":120,"summary":"1 chart lesson","candidates":[{"kind":"implementer_prevention","stage":"verify","role":"implementer","friction":"missing schema sync","lesson":"Run task install:schemas","citedEpisodeIDs":["ep_1"]}]}`))
		}))
		defer srv.Close()

		cl := &HTTPModelClient{
			PublicRoute: &RouteEndpoint{URL: srv.URL, DataClass: journey.DataClassPublic},
			Client:      srv.Client(),
		}
		resp, err := cl.Distill(t.Context(), ModelRequest{Repository: "Smana/maku", DataClass: journey.DataClassPublic})
		if err != nil {
			t.Fatalf("Distill: %v", err)
		}
		if resp.ModelVersion != "m-2026" || len(resp.Candidates) != 1 {
			t.Fatalf("resp = %+v", resp)
		}
	})
}
