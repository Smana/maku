// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
)

const formConfirm = "confirm"
const cancelDescription = "Stop one of your tasks after the developer confirms in a form."

var cancelSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],"properties":{"task":{"type":"string","pattern":"^[a-z2-7]{8}$"},"discard":{"type":"boolean"}}}`)

type cancelToolArgs struct {
	Task    string `json:"task"`
	Discard bool   `json:"discard"`
}

func (s *Server) cancelToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Cancel, call: s.cancelTool, description: cancelDescription, schema: cancelSchema}
}

func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a cancelToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || !envelope.ValidID(a.Task) {
		return nil, toolError("invalid_arguments: task is a task id; discard is true or false")
	}
	if _, _, _, err := s.readRoom(ctx, a.Task, p); err != nil {
		return nil, err
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Cancel, a.Task)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			return nil, toolError("needs_confirmation: the developer cancels on the room page, " + s.PublicURL + "/r/" + a.Task)
		}
		what := "Cancel task " + a.Task + "? Its runs stop now and its room ends."
		if a.Discard {
			what = "Discard task " + a.Task + "? Its runs, pull request, branch and issue are closed."
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest(what, []string{"confirm"}, map[string]any{
			"confirm": map[string]any{"type": "boolean", "title": "Yes, stop this task", "default": false},
			"discard": map[string]any{"type": "boolean", "title": "Also discard its pull request, branch and issue", "default": a.Discard}})}}, nil
	}
	s.settleForm(key)
	if confirm, _ := formBool(ans.Content["confirm"]); ans.Action != "accept" || !confirm {
		return map[string]any{"task": a.Task, "result": "not_cancelled", "why": "the developer did not confirm (" + formAction(ans.Action) + ")"}, nil
	}
	discard, chosen := formBool(ans.Content["discard"])
	if !chosen {
		discard = a.Discard
	}
	if _, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "cancel", Discard: discard}); err != nil {
		return nil, err
	}
	out := map[string]any{"task": a.Task, "result": "cancelled"}
	if discard {
		out["result"] = "discarded"
	}
	return out, nil
}
