// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/sponsored"
)

// One principal, one provider, one workspace (v5 §1.2): a chat provider's sponsored principal
// speaks only for the users of its own provider's configured workspace. A call naming another
// provider or another workspace is refused not_permitted before any read, on /mcp and on every
// /api/chat/* route, so the Slack adapter's bearer never speaks for a Teams tenant or a second
// Slack workspace.

// chatNotPermitted is the refusal's code, on both surfaces.
const chatNotPermitted = "not_permitted"

// errChatNotPermitted is the /api/chat/* refusal: a request naming a provider or a workspace that is
// not the caller's own.
var errChatNotPermitted = &chatProofError{Status: http.StatusForbidden, Code: chatNotPermitted, result: chatNotPermitted}

// inChatScope reports whether a provider and workspace a request names are cfg's: an empty value
// names nothing and is left to the route's own checks.
func inChatScope(cfg ProviderConfig, provider, workspace string) bool {
	return (provider == "" || provider == cfg.Name) && (workspace == "" || workspace == cfg.WorkspaceID)
}

// chatScopeArgs are the arguments of an /mcp tool that name a chat user's provider or workspace:
// on_behalf_of (run_create, handoff, coordination_draft), provider and workspace (chat_link_code,
// chat_unlink), and team, Slack's workspace (slack_link_code, slack_unlink, intent_classify).
type chatScopeArgs struct {
	OnBehalfOf string `json:"on_behalf_of"`
	Provider   string `json:"provider"`
	Workspace  string `json:"workspace"`
	Team       string `json:"team"`
}

// mcpChatScoped is the /mcp half: "" when p is no chat provider's principal, or when every
// provider and workspace its arguments name is its own; else the refusal's text. An argument that
// does not parse is left to the tool, which refuses it as invalid_arguments.
func (s *Server) mcpChatScoped(p authn.Principal, args json.RawMessage) string {
	if s.ChatProof == nil || !p.Sponsored {
		return ""
	}
	cfg, _, ok := s.ChatProof.provider(p.ID)
	if !ok {
		return ""
	}
	var a chatScopeArgs
	if len(args) == 0 || json.Unmarshal(args, &a) != nil {
		return ""
	}
	in := inChatScope(cfg, a.Provider, a.Workspace)
	if a.Team != "" {
		in = in && inChatScope(cfg, "slack", a.Team)
	}
	if a.OnBehalfOf != "" {
		if id, err := sponsored.ParseChatIdentity(a.OnBehalfOf); err == nil {
			in = in && id.Provider == cfg.Name && id.Workspace == cfg.WorkspaceID
		}
	}
	if in {
		return ""
	}
	return chatNotPermitted + ": this principal speaks only for its own provider's workspace"
}
