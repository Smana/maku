// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/fanout"
)

func (f *fakeRoutinesGateway) RoutineSuggestions(_ context.Context, token string) (json.RawMessage, error) {
	f.tokens = append(f.tokens, token)
	return json.RawMessage(`{"suggestions":[{"routine":"renovate-red","count":3}]}`), f.err
}

func (f *fakeRoutinesGateway) DismissRoutineSuggestion(_ context.Context, token, owner, name, routine string) (json.RawMessage, error) {
	f.tokens = append(f.tokens, token)
	f.targets = append(f.targets, owner+"/"+name+"/"+routine)
	return json.RawMessage(`{}`), f.err
}

func TestRoutineSuggestionsFollowTheRecommendationsSwitch(t *testing.T) {
	gw := &fakeRoutinesGateway{}
	on := setup(t, func(s *Server, h *fanout.Hub, v *hubView) { routinesOn(gw)(s, h, v); s.Advice = newFakeAdvice() })
	if code, body := sendJSON(t, on, http.MethodGet, "/api/routines/suggestions", header("maint"), ""); code != http.StatusOK || !strings.Contains(body, `"count":3`) {
		t.Fatalf("on: %d %s", code, body)
	}
	dismiss := "/api/routines/Smana/maku/renovate-red/suggestion/dismiss"
	if code, _ := sendJSON(t, on, http.MethodPost, dismiss, web("maint"), "{}"); code != http.StatusOK || !slices.Contains(gw.targets, "Smana/maku/renovate-red") {
		t.Fatalf("dismiss: %d %v", code, gw.targets)
	}
	noOrigin := header("maint", "Content-Type", "application/json")
	if code, _ := sendJSON(t, on, http.MethodPost, dismiss, noOrigin, "{}"); code != http.StatusForbidden {
		t.Fatalf("a dismiss with no origin: %d", code)
	}
	off := setup(t, routinesOn(gw))
	if code, _ := sendJSON(t, off, http.MethodGet, "/api/routines/suggestions", header("maint"), ""); code != http.StatusNotFound {
		t.Fatalf("off: %d, want 404", code)
	}
}
