// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
)

// chatScopeOn configures system:slack-app as the Slack provider's adapter for T01ABC, beside a
// link page that also serves a Teams workspace: the principal's own scope is Slack's T01ABC only.
func chatScopeOn(links *memLinks) option {
	link := chatLinkOn(links)
	return func(s *Server, h *fanout.Hub, v *hubView) {
		link(s, h, v)
		s.ChatProof = &ChatProof{Providers: []ProviderConfig{{Name: "slack", Principal: "system:slack-app",
			WorkspaceID: "T01ABC", Transport: config.ChatTransportSocket}}, Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}}}
	}
}

// TestChat_RefusesForeignProviderOrWorkspace: one principal, one provider, one workspace (v5
// §1.2). The Slack adapter's bearer never speaks for a Teams tenant or a second Slack workspace,
// on /mcp or on /api/chat/*, and is refused not_permitted before any read. Under events the
// envelope's top-level workspace is ignored rather than refused (§3.3): the verified team is what
// TestChatProof_EventsModeParsesVerifiedBytesOnly pins.
func TestChat_RefusesForeignProviderOrWorkspace(t *testing.T) {
	links := newMemLinks()
	e := setup(t, mcpOn, withSponsored(sponsoredP, otherBot), chatScopeOn(links))

	t.Run("mcp", func(t *testing.T) {
		for name, tc := range map[string]struct {
			tool string
			args map[string]any
		}{
			"another provider's link code":    {"chat_link_code", map[string]any{"provider": "teams", "workspace": "tenant-1", "user": "oid-2"}},
			"another provider's unlink":       {"chat_unlink", map[string]any{"provider": "teams", "workspace": "tenant-1", "user": "oid-2"}},
			"another Slack workspace":         {"chat_link_code", map[string]any{"provider": "slack", "workspace": "T09OTHER", "user": "U02DEF"}},
			"another team on the slack alias": {"slack_link_code", map[string]any{"team": "T09OTHER", "user": "U02DEF"}},
			"on behalf of a Teams user":       {"run_create", scopeRunCreate("chat:teams:tenant-1/oid-2")},
			"on behalf of another workspace":  {"run_create", scopeRunCreate("slack:T09OTHER/U02DEF")},
			"a handoff for another workspace": {"handoff", scopeHandoff("chat:slack:T09OTHER/U02DEF")},
		} {
			t.Run(name, func(t *testing.T) {
				got := call(t, e, bearer("slack-app"), tc.tool, tc.args)
				if !got.isError || !strings.HasPrefix(got.text, "not_permitted") {
					t.Fatalf("%s: %+v, want a not_permitted refusal", tc.tool, got)
				}
			})
		}
		// Its own provider and workspace are served.
		if got := call(t, e, bearer("slack-app"), "chat_link_code", map[string]any{"provider": "slack", "workspace": "T01ABC", "user": "U02DEF"}); got.isError {
			t.Fatalf("own workspace: %+v", got)
		}
		// Its own workspace's users, in either form, pass the scope: whatever the tool answers next,
		// it is not not_permitted.
		for _, who := range []string{"slack:T01ABC/U02DEF", "chat:slack:T01ABC/U02DEF"} {
			for tool, args := range map[string]map[string]any{"run_create": scopeRunCreate(who), "handoff": scopeHandoff(who)} {
				if got := call(t, e, bearer("slack-app"), tool, args); strings.HasPrefix(got.text, "not_permitted") || strings.HasPrefix(got.text, "invalid_arguments") {
					t.Fatalf("%s for own %s: %+v, want past the scope and the schema", tool, who, got)
				}
			}
		}
	})

	t.Run("api/chat", func(t *testing.T) {
		for name, tc := range map[string]struct {
			transport string
			req       ChatActionRequest
		}{
			"another provider": {config.ChatTransportSocket, ChatActionRequest{Provider: "teams", Transport: config.ChatTransportSocket,
				Room: "r-abc", Action: "confirm:stop", Workspace: "tenant-1", User: "oid-2"}},
			"another workspace": {config.ChatTransportSocket, ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket,
				Room: "r-abc", Action: "confirm:stop", Workspace: "T09OTHER", User: "U02DEF"}},
		} {
			t.Run(name, func(t *testing.T) {
				// The action routes' common first step, as every /api/chat/* action runs it.
				rig := newChatRig(t, tc.transport, false)
				srv := &Server{Sponsored: sponsoredTokens{"slack-app": sponsoredP}, ChatProof: rig.proof}
				h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if _, _, ok := srv.chatAction(w, r, ChatStop); ok {
						w.WriteHeader(http.StatusNoContent)
					}
				})
				body, _ := json.Marshal(tc.req)
				r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/chat/stops", bytes.NewReader(body))
				r.Header.Set("Authorization", "Bearer slack-app")
				r.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				if rec.Code != http.StatusForbidden || strings.TrimSpace(rec.Body.String()) != `{"result":"not_permitted"}` {
					t.Fatalf("%d %s, want 403 not_permitted", rec.Code, rec.Body)
				}
				if rig.replay.recorded() != 0 {
					t.Fatal("refused before any read: no fence row")
				}
			})
		}
	})
}

// scopeRunCreate is a run_create call valid in every field but on_behalf_of's scope.
func scopeRunCreate(onBehalfOf string) map[string]any {
	return map[string]any{"repo": "Smana/ai-native-ref", "text": "Fix the typo in the README", "dataClass": "public",
		"max_cost": 1, "on_behalf_of": onBehalfOf}
}

// scopeHandoff is a handoff call valid in every field but on_behalf_of's scope.
func scopeHandoff(onBehalfOf string) map[string]any {
	return map[string]any{"text": "The README has a typo in its first heading.", "on_behalf_of": onBehalfOf}
}
