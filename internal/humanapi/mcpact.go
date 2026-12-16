// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/wire"
)

// The write tools' arguments.
type (
	queueArgs struct {
		Room string `json:"room"`
		Text string `json:"text"`
	}
	forkArgs struct {
		Room   string   `json:"room"`
		At     int64    `json:"at"`
		Role   string   `json:"role"`
		PRURL  string   `json:"prUrl"`
		Egress []string `json:"egress"`
		Note   string   `json:"note"`
	}
	notesArgs struct {
		Room   string `json:"room"`
		Action string `json:"action"`
		Ref    int64  `json:"ref"`
		Text   string `json:"text"`
	}
)

func (s *Server) notesToolEntry() mcpTool {
	return mcpTool{
		name: mcpwire.Notes,
		call: s.roomNotes,
		description: "List, edit or withdraw queued notes waiting for the room's next run (action: list, edit, withdraw). " +
			"Only a note's author may edit it; the author or the driver may withdraw it. " +
			"Notes' text is returned under untrusted: true.",
		schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["room","action"],"properties":{"room":{"type":"string","pattern":"^[a-z2-7]{8}$"},"action":{"type":"string","enum":["list","edit","withdraw"]},"ref":{"type":"integer","minimum":1},"text":{"type":"string","minLength":1,"maxLength":16384}}}`),
	}
}

// roomNotes serves the MCP notes tool: list, edit or withdraw queued notes for a room's next run.
func (s *Server) roomNotes(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a notesArgs
	if mcpwire.DecodeArgs(args, &a) != nil || a.Room == "" {
		return nil, toolError("invalid_arguments: room is a room id; action is list, edit or withdraw")
	}
	switch a.Action {
	case "list":
		if a.Ref != 0 || a.Text != "" {
			return nil, toolError("invalid_arguments: list takes only room and action")
		}
		room, _, _, err := s.readRoom(ctx, a.Room, p)
		if err != nil {
			return nil, err
		}
		rows, err := s.Log.Queue(ctx, room.Name)
		if err != nil {
			return nil, err
		}
		items := make([]summary.QueuedNote, 0, len(rows))
		for _, r := range rows {
			items = append(items, summary.QueuedNote{Ref: r.Ref, Author: r.Author, Text: r.Text})
		}
		return map[string]any{"room": a.Room, "untrusted": true, "notes": items}, nil
	case "edit":
		if a.Ref < 1 || strings.TrimSpace(a.Text) == "" {
			return nil, toolError("invalid_arguments: edit requires ref (>= 1) and non-empty text")
		}
		ack, err := s.mcpAct(ctx, p, a.Room, Action{Kind: "replace_queued", Ref: a.Ref, Text: a.Text})
		if err != nil {
			return nil, err
		}
		return map[string]any{"room": a.Room, "replaced": a.Ref, "ref": ack.Seq}, nil
	case "withdraw":
		if a.Ref < 1 || a.Text != "" {
			return nil, toolError("invalid_arguments: withdraw requires ref (>= 1) and no text")
		}
		if _, err := s.mcpAct(ctx, p, a.Room, Action{Kind: "remove_queued", Ref: a.Ref}); err != nil {
			return nil, err
		}
		return map[string]any{"room": a.Room, "withdrawn": a.Ref}, nil
	default:
		return nil, toolError("invalid_arguments: action must be list, edit or withdraw")
	}
}

// room_queue queues text for the room's next run, as maku post --queue does: an act through
// the MCP client, so the text is stored wrapped (F8) and the standing is maku's (P18).
func (s *Server) roomQueue(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a queueArgs
	if mcpwire.DecodeArgs(args, &a) != nil || a.Room == "" || a.Text == "" {
		return nil, toolError("invalid_arguments: room is a room id; text is the note, at most 16 KiB")
	}
	ack, err := s.mcpAct(ctx, p, a.Room, Action{Kind: "message", Delivery: "queued", Text: a.Text})
	if err != nil {
		return nil, err
	}
	return map[string]any{"room": a.Room, "queued": ack.Seq}, nil
}

// cancelArgs are task_cancel's arguments.
type cancelArgs struct {
	Room    string `json:"room"`
	Discard bool   `json:"discard"`
}

// task_cancel cancels, or discards, the room's task, as maku cancel does: the act the room page's
// Cancel and Discard send, unlisted, since maku mcp's cancel asks the developer first (#644).
func (s *Server) taskCancel(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a cancelArgs
	if mcpwire.DecodeArgs(args, &a) != nil || a.Room == "" {
		return nil, toolError("invalid_arguments: room is a room id; discard is true or false")
	}
	if _, err := s.mcpAct(ctx, p, a.Room, Action{Kind: "cancel", Discard: a.Discard}); err != nil {
		return nil, err
	}
	result := "cancelled"
	if a.Discard {
		result = "discarded"
	}
	return map[string]any{"task": a.Room, "result": result}, nil
}

// room_fork forks the room at a seq into one the caller owns, with an optional first run, as
// maku fork does.
func (s *Server) roomFork(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a forkArgs
	if mcpwire.DecodeArgs(args, &a) != nil || a.Room == "" || a.At < 1 {
		return nil, toolError("invalid_arguments: room is a room id; at is the last seq to copy, 1 or more; " +
			"role is implementer, reviewer or triager; egress names pypi, npm, golang or crates")
	}
	ack, err := s.mcpAct(ctx, p, a.Room, Action{Kind: "fork", Seq: a.At, Role: a.Role, PRURL: a.PRURL, EgressProfiles: a.Egress, Note: a.Note})
	if err != nil {
		return nil, err
	}
	var res struct {
		RoomID   string          `json:"roomId"`
		Run      json.RawMessage `json:"run"`
		RunError string          `json:"runError"`
	}
	if err := json.Unmarshal(ack.Result, &res); err != nil {
		return nil, err
	}
	out := map[string]any{"room": res.RoomID, "url": s.PublicURL + "/r/" + res.RoomID}
	if len(res.Run) > 0 && string(res.Run) != "null" {
		out["run"] = res.Run
	}
	if res.RunError != "" {
		out["runError"] = res.RunError
	}
	return out, nil
}

// mcpAct sends one act to room as p through the MCP client, after the room read's checks, and
// returns its ack; a refused act is a toolError naming the ack's reason (docs/reference/api.md, Actions).
// Each call is its own session: MCP carries no retry key, so a retried call acts twice.
func (s *Server) mcpAct(ctx context.Context, p authn.Principal, id string, act Action) (wire.ServerFrame, error) {
	return s.mcpActVia(ctx, p, id, act, ViaMCP)
}

func (s *Server) mcpActVia(ctx context.Context, p authn.Principal, id string, act Action, via string) (wire.ServerFrame, error) {
	room, _, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		return wire.ServerFrame{}, err
	}
	if s.Actor == nil {
		return wire.ServerFrame{}, errors.New("humanapi: no actor")
	}
	raw, err := json.Marshal(act)
	if err != nil {
		return wire.ServerFrame{}, err
	}
	ack := s.Actor.HandleVia(ctx, p, via, "mcp-"+runrequest.NewID(), room, wire.ClientFrame{Type: wire.FrameAct, ClientSeq: 1, Action: raw})
	if ack.Rejected != "" {
		return ack, toolError("rejected: " + ack.Rejected)
	}
	return ack, nil
}
