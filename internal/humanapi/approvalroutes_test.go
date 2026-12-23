// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/wire"
)

func everyApprovalRoute(s *Server, _ *fanout.Hub, _ *hubView) {
	s.Grants, s.Policy = &memGrants{}, &Policy{}
	s.CoordinationViews, s.CoordinationWrites = &fakeCoordinations{}, &fakeGateway{}
	s.SlackDecide, s.ChatDecide = &SlackDecider{}, &SlackDecider{}
	s.ChatProof, s.ChatLinks = &ChatProof{}, chatLinkTable{}
	s.GitHubApprove = &GitHubApprover{}
}

func TestApprovalRoutesRefuseTheMCPClient(t *testing.T) {
	calls := []struct{ method, path string }{
		{http.MethodPost, "/api/approval-memory/grants"},
		{http.MethodPost, "/api/approval-memory/grants/g1/suspend"},
		{http.MethodPost, "/api/policy/promotions"},
		{http.MethodPost, "/api/policy/promotions/p1"},
		{http.MethodPost, "/api/policy/exceptions"},
		{http.MethodPost, "/api/policy/exceptions/x1"},
		{http.MethodPost, "/api/policy/repositories/Smana/maku/wrong"},
		{http.MethodPost, "/api/coordinations/" + roomID + "/confirmations"},
		{http.MethodPost, slackDecidePath},
		{http.MethodPost, chatDecidePath},
		{http.MethodPost, GitHubApproveStartPath},
	}
	e := setup(t, mcpDirectOn, everyApprovalRoute)
	for _, c := range calls {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			h := viaMCP("dev", "Content-Type", "application/json", "Origin", publicMCP)
			if code, body := sendJSON(t, e, c.method, c.path, h, map[string]any{}); code != http.StatusForbidden || strings.TrimSpace(body) != reasonMCPNoApproval {
				t.Fatalf("%d %q, want 403 %s", code, body, reasonMCPNoApproval)
			}
		})
	}
	if want := `rooms_rejected_actions_total{reason="mcp_no_approval"} 11`; !strings.Contains(scrape(t, e), want) {
		t.Fatalf("refusals uncounted, want %s", want)
	}
}

func TestRoomDecideRefusesTheMCPClient(t *testing.T) {
	e := setup(t, mcpDirectOn)
	v := &viewer{s: e.srv, life: context.Background(), p: authn.Principal{ID: "human:own", ClientID: "maku-mcp"}, id: roomID}
	ack := v.act(wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 3, Action: []byte(`{"kind":"decide","approvalId":"ap1","decision":"approved"}`)})
	if ack.Rejected != reasonMCPNoApproval {
		t.Fatalf("ack %+v", ack)
	}
	other := v.act(wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 4, Action: []byte(`{"kind":"message","text":"x","delivery":"none"}`)})
	if other.Rejected == reasonMCPNoApproval {
		t.Fatalf("only decide is an approval: %+v", other)
	}
}
