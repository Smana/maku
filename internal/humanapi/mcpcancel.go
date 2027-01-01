// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

const formConfirm = "confirm"
const cancelDescription = "Stop one of your tasks after the developer confirms in a form."

var cancelSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],"properties":{"task":{"type":"string","minLength":1,"description":"the room's id, #<issue>, PR #<n>, a bare number or a fragment of its title"},"discard":{"type":"boolean"}}}`)

type cancelToolArgs struct {
	Task    string `json:"task"`
	Discard bool   `json:"discard"`
}

func (s *Server) cancelToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Cancel, call: s.cancelTool, description: cancelDescription, schema: cancelSchema}
}

func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a cancelToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil {
		return nil, toolError("invalid_arguments: task is a task id; discard is true or false")
	}
	id, err := s.resolveTaskRef(ctx, p, a.Task)
	if err != nil {
		return nil, err
	}
	if !envelope.ValidID(id) {
		return nil, toolError("invalid_arguments: task is a task id; discard is true or false")
	}
	a.Task = id
	room, _, _, err := s.readRoom(ctx, a.Task, p)
	if err != nil {
		return nil, err
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Cancel, a.Task)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			cmd := "maku cancel " + a.Task
			if a.Discard {
				cmd += " --discard"
			}
			block := roomview.Block(roomview.BlockIn{
				State:   roomview.BlockUnchanged,
				Outcome: "not_cancelled",
				Lines:   []string{"This agent cannot show Maku's confirmation, so nothing was stopped."},
				Next:    "run this in a terminal to stop it:",
				Command: cmd,
				PageURL: s.PublicURL + "/r/" + a.Task,
			})
			return blockResult{
				state: roomview.BlockUnchanged,
				block: block,
				data:  map[string]any{"state": string(roomview.BlockUnchanged), "code": "needs_confirmation", "task": a.Task, "result": "not_cancelled", "command": cmd},
			}, nil
		}
		behind := "" // what a discard drops with a task that asks about a dropped issue
		if t := room.Status.Task; t != nil {
			if w := waitsFor(t.Phase, s.taskFacts(ctx, room)); w != nil && w.Behind > 0 {
				behind = fmt.Sprintf(", and the tasks that wait behind it (%d)", w.Behind)
			}
		}
		what := "Cancel task " + a.Task + "? Its runs stop now and its room ends."
		if a.Discard {
			what = "Discard task " + a.Task + behind + "? Its runs, pull request, branch and issue are closed."
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest(what, []string{"confirm"}, map[string]any{
			"confirm": map[string]any{"type": "boolean", "title": "Yes, stop this task", "default": false},
			"discard": map[string]any{"type": "boolean", "title": "Also discard its pull request, branch and issue" + behind, "default": a.Discard}})}}, nil
	}
	s.settleForm(key)
	if confirm, _ := formBool(ans.Content["confirm"]); ans.Action != "accept" || !confirm {
		why := "the developer did not confirm (" + formAction(ans.Action) + ")"
		block := roomview.Block(roomview.BlockIn{
			State:   roomview.BlockUnchanged,
			Outcome: "not_cancelled",
			Lines:   []string{"Nothing was changed."},
			PageURL: s.PublicURL + "/r/" + a.Task,
		})
		return blockResult{
			state: roomview.BlockUnchanged,
			block: block,
			data:  map[string]any{"state": string(roomview.BlockUnchanged), "task": a.Task, "result": "not_cancelled", "why": why},
		}, nil
	}
	discard, chosen := formBool(ans.Content["discard"])
	if !chosen {
		discard = a.Discard
	}
	if _, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "cancel", Discard: discard}); err != nil {
		return nil, err
	}
	result := "cancelled"
	status := "Stopped"
	if discard {
		result = "discarded"
		status = "Discarded"
	}
	block := roomview.Block(roomview.BlockIn{
		State:   roomview.BlockFinished,
		Outcome: "stopped",
		Status:  status,
		PageURL: s.PublicURL + "/r/" + a.Task,
		Waiting: s.otherWaitingCount(ctx, p, a.Task),
	})
	return blockResult{
		state: roomview.BlockFinished,
		block: block,
		data:  map[string]any{"state": string(roomview.BlockFinished), "task": a.Task, "result": result},
	}, nil
}
