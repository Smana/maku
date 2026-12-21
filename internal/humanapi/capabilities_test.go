// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/summary"
)

type fakeCapabilities struct {
	view      capwire.View
	pending   []capwire.PendingReview
	err       error
	lastToken string
	lastTask  string
	lastAct   capwire.Action
	calls     int
}

func (f *fakeCapabilities) Capability(_ context.Context, accessToken, task string, a capwire.Action) (capwire.View, error) {
	f.calls++
	f.lastToken = accessToken
	f.lastTask = task
	f.lastAct = a
	if f.err != nil {
		return capwire.View{}, f.err
	}
	return f.view, nil
}

func (f *fakeCapabilities) PendingCapabilities(_ context.Context, _ string) ([]capwire.PendingReview, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.pending, nil
}

func capsOn(fc *fakeCapabilities) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.PublicURL = "https://rooms.example"
		s.Humans = tokenAuth{}
		s.Capabilities = fc
		s.Needs = true
		s.MCPDirect = true
		s.MCPClient = func() string { return "mcp-cli" }
	}
}

func TestRoomCapabilitiesRouteGuardsAndForwarding(t *testing.T) {
	fc := &fakeCapabilities{
		view: capwire.View{
			Actions: []capwire.ActionItem{{
				BindingID:   "prod-rds-health",
				Operation:   "database.health",
				Target:      "prod-orders-db",
				Environment: "prod",
				ActionLabel: "Check database health",
			}},
		},
	}
	e := setup(t, capsOn(fc))

	webHeaders := http.Header{
		"X-Test-User":   {"alice"},
		"X-Test-Admin":  {"1"},
		"X-Test-Client": {"web"},
		"Origin":        {"https://rooms.example"},
		"Content-Type":  {"application/json"},
	}

	// Happy path: web human, same-origin, overwrites forged client room with server room ID.
	code, body := sendJSON(t, e, http.MethodPost, "/api/rooms/"+roomID+"/capabilities", webHeaders, capwire.Action{
		Kind: capwire.ActionList,
		Room: "forged-room",
	})
	if code != http.StatusOK {
		t.Fatalf("web happy path = %d %s", code, body)
	}
	if fc.calls != 1 || fc.lastTask != roomID || fc.lastAct.Room != roomID || fc.lastToken != "tok-alice" {
		t.Fatalf("unexpected forwarded call: calls=%d task=%q room=%q tok=%q", fc.calls, fc.lastTask, fc.lastAct.Room, fc.lastToken)
	}

	// Cross-origin refused.
	badOrigin := webHeaders.Clone()
	badOrigin.Set("Origin", "https://evil.example")
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/rooms/"+roomID+"/capabilities", badOrigin, capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("cross-origin = %d, want 403", code)
	}

	// Non-web CLI client refused.
	cliHeaders := webHeaders.Clone()
	cliHeaders.Set("X-Test-Client", "maku-cli")
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/rooms/"+roomID+"/capabilities", cliHeaders, capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("cli client = %d, want 403", code)
	}

	// Direct MCP client refused by noMCPApproval.
	mcpHeaders := webHeaders.Clone()
	mcpHeaders.Set("X-Test-Client", "mcp-cli")
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/rooms/"+roomID+"/capabilities", mcpHeaders, capwire.Action{Kind: capwire.ActionList}); code != http.StatusForbidden {
		t.Fatalf("mcp client = %d, want 403", code)
	}

	// Unreadable / nonexistent room returns 404 without calling factory.
	prevCalls := fc.calls
	if code, _ := sendJSON(t, e, http.MethodPost, "/api/rooms/unknown99/capabilities", webHeaders, capwire.Action{Kind: capwire.ActionList}); code != http.StatusNotFound {
		t.Fatalf("unknown room = %d, want 404", code)
	}
	if fc.calls != prevCalls {
		t.Fatalf("factory should not be called for unreadable room")
	}

	// Factory 409 propagates cleanly.
	fc.err = &runrequest.CapabilityAPIError{Status: http.StatusConflict, Reason: "stale_preview"}
	if code, body := sendJSON(t, e, http.MethodPost, "/api/rooms/"+roomID+"/capabilities", webHeaders, capwire.Action{Kind: capwire.ActionRequest}); code != http.StatusConflict || body == "" {
		t.Fatalf("factory 409 = %d %s, want 409", code, body)
	}
}

func TestCapabilityPendingReviewSurfacesInNeedsYouAndSummary(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	fc := &fakeCapabilities{
		pending: []capwire.PendingReview{{
			GrantID:     "cap_rev_1",
			Room:        roomID,
			Repository:  "Smana/a",
			BindingID:   "prod-rds-health",
			Operation:   "database.health",
			Target:      "prod-orders-db",
			Environment: "prod",
			What:        "Approve check database health on prod-orders-db (prod)",
			Why:         "Requested by alice in room " + roomID,
			RequestedBy: "alice",
			ExpiresAt:   now.Add(10 * time.Minute),
			CreatedAt:   now.Add(-time.Minute),
		}},
	}
	e := setup(t, needsOn, capsOn(fc))

	h := http.Header{"X-Test-User": {"carol"}, "X-Test-Admin": {"1"}, "X-Test-Client": {"web"}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+"/api/needs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/needs = %d", resp.StatusCode)
	}
	var env needsBody
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	var found *summary.Need
	for i := range env.Items {
		if env.Items[i].Kind == summary.NeedCapabilityApproval {
			found = &env.Items[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected capability_approval item in /api/needs, got %+v", env.Items)
	}
	wantURL := "https://rooms.example/r/" + roomID + "#capability-cap_rev_1"
	if found.ID != "cap_rev_1" || found.URL != wantURL || found.Type != summary.TypeBlocked {
		t.Fatalf("unexpected capability need: %+v", found)
	}

	// Room summary also surfaces the pending capability approval.
	sreq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+"/api/rooms/"+roomID+"/summary", nil)
	if err != nil {
		t.Fatal(err)
	}
	sreq.Header = h
	sresp, err := e.ts.Client().Do(sreq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sresp.Body.Close() }()
	var sum summary.Summary
	if err := json.NewDecoder(sresp.Body).Decode(&sum); err != nil {
		t.Fatal(err)
	}
	hasCapNeed := false
	for _, n := range sum.NeedsYou {
		if n.Kind == summary.NeedCapabilityApproval && n.ID == "cap_rev_1" {
			hasCapNeed = true
		}
	}
	if !hasCapNeed {
		t.Fatalf("expected capability_approval in room summary.NeedsYou, got %+v", sum.NeedsYou)
	}

	// Once approved (no longer pending), it disappears from /api/needs.
	fc.pending = nil
	req2, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+"/api/needs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Header = h
	resp2, err := e.ts.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp2.Body.Close() }()
	var env2 needsBody
	if err := json.NewDecoder(resp2.Body).Decode(&env2); err != nil {
		t.Fatal(err)
	}
	for _, n := range env2.Items {
		if n.Kind == summary.NeedCapabilityApproval {
			t.Fatalf("expected approved capability review to disappear, got %+v", n)
		}
	}
}
