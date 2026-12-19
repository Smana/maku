// SPDX-License-Identifier: Apache-2.0

// Package mcpwire is the wire both of the broker's MCP servers share: the agents' room tools on
// :8090 and the humans' /mcp on :8080. One JSON-RPC 2.0 message in, one answer out: no batch,
// nothing after the message. It knows no method's handler and no caller; each server keeps its own.
// Its vocabulary is the tool names both sides must agree on and a request's envelope: its generation,
// its `_meta` and the headers that mirror it.
package mcpwire

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
)

// The tools the broker's /mcp and maku mcp share by name: maku mcp serves Start, Wait, Answer and
// RoomCheckout itself, and the broker's instructions and prompts name them (one spelling, so the
// two cannot drift).
const (
	// Handoff, Start, Inbox, Task, Wait and Answer are the six primary tools (UX1).
	Handoff = "handoff"
	Start   = "start"
	Inbox   = "inbox"
	Task    = "task"
	Wait    = "wait"
	Answer  = "answer"
	// Cancel is maku mcp's cancel or discard of a task, after its form (#644), listed after the six.
	Cancel = "cancel"
	// Project lists open projects or reads one project's consolidated view (multiplayer D14).
	Project = "project"
	// Notes lists, edits, or withdraws queued notes for a room's next run (Steer D8).
	Notes = "notes"
	// Steer drafts a room-page link with a steering note filled in for the developer to send (Steer D5, P18).
	Steer = "steer"

	RoomCheckout = "room_checkout"
	// RoomResume is maku mcp's local takeover tool (Steer D16): checks out the room's branch,
	// writes the fenced brief pack under .git/maku/resume/<room>/, records the takeover, and
	// returns the pack path. Local, like RoomCheckout; it never launches an agent.
	RoomResume = "room_resume"
	// CoordinationCheckout is maku mcp's parent checkout (v4 MR14): every child of a family at its
	// exact commit. Local, like RoomCheckout; it confirms, files, merges and recovers nothing.
	CoordinationCheckout = "coordination_checkout"
	// CoordinationOpen is maku mcp's draft opener (v4): a coordination_plan result stored as its
	// parent's draft, as the developer. It confirms nothing.
	CoordinationOpen = "coordination_open"
	// IntentClassify is the Slack App's read-only classification of a thread reply (natural-language
	// intents, SI3): a label and a span, never an action.
	IntentClassify = "intent_classify"
	// CoordinationPlan is the multi-repository planner on the same route (v4 MR4): side-effect free.
	CoordinationPlan = "coordination_plan"
	// CoordinationDraft stores a coordination_plan result as its parent's draft, for a sponsored
	// principal's user (v4): a draft only, never a confirmation.
	CoordinationDraft = "coordination_draft"
)

// ToolOrder is the order tools/list gives the default tool surface in, on every protocol
// generation: a fixed order lets a client cache the list and keeps a model's prompt cache warm.
var ToolOrder = []string{Start, Wait, Answer, Cancel, Task, Inbox, Handoff, Project}

// Ordered is items with the ToolOrder tools first, in that order, then every other item in the
// order given. items is not changed.
func Ordered[T any](items []T, name func(T) string) []T {
	rank := func(v T) int {
		if i := slices.Index(ToolOrder, name(v)); i >= 0 {
			return i
		}
		return len(ToolOrder)
	}
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

// The JSON-RPC 2.0 error codes the servers answer with.
const (
	ParseError     = -32700
	InvalidRequest = -32600
	MethodNotFound = -32601
	InvalidParams  = -32602
	InternalError  = -32603
)

// Request is one JSON-RPC 2.0 request, or a notification when ID is empty.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Error is a JSON-RPC error object. Data is left out when nil.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Decode reads exactly one JSON-RPC 2.0 message: no batch, nothing after it. A refusal comes with
// the HTTP status to send it under: 413 past the reader's MaxBytesReader, else 200.
func Decode(body io.Reader) (Request, int, *Error) {
	var req Request
	dec := json.NewDecoder(body)
	err := dec.Decode(&req)
	if err == nil {
		if _, trailing := dec.Token(); !errors.Is(trailing, io.EOF) {
			err = errors.New("trailing data")
		}
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return req, http.StatusRequestEntityTooLarge, &Error{Code: InvalidRequest, Message: "request too large"}
	case err != nil:
		return req, http.StatusOK, &Error{Code: ParseError, Message: "parse error"}
	case req.JSONRPC != "2.0" || req.Method == "":
		return req, http.StatusOK, &Error{Code: InvalidRequest, Message: "not a JSON-RPC 2.0 request"}
	}
	return req, http.StatusOK, nil
}

// Response is the answer to id: result, or e when it is not nil. A nil id encodes as null.
func Response(id json.RawMessage, result any, e *Error) map[string]any {
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if e != nil {
		out["error"] = e
	} else {
		out["result"] = result
	}
	return out
}

// Write sends Response(id, result, e) as the JSON body. The caller writes any status first. A
// result written through a ModernWriter carries resultType.
func Write(w http.ResponseWriter, id json.RawMessage, result any, e *Error) {
	if e == nil && IsModern(w) {
		result = complete(result)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Response(id, result, e))
}

// ToolResult is a tools/call result carrying out twice: as structuredContent, and as the model's
// text copy, HTML left unescaped so it reads what was written.
func ToolResult(out any) (map[string]any, error) {
	var text bytes.Buffer
	enc := json.NewEncoder(&text)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return map[string]any{"content": []map[string]string{{"type": "text", "text": string(bytes.TrimSuffix(text.Bytes(), []byte("\n")))}},
		"structuredContent": out}, nil
}

// Content is a tools/call result a tool builds itself, sent as is: an image part, which ToolResult's
// JSON text cannot carry.
type Content map[string]any

// ImageResult is a tools/call result of one text part and one image part (MCP image content).
func ImageResult(text, mimeType string, data []byte) Content {
	return Content{"content": []map[string]string{
		{"type": "text", "text": text},
		{"type": "image", "mimeType": mimeType, "data": base64.StdEncoding.EncodeToString(data)},
	}}
}

// ToolResultText is a tools/call result whose text is a view for the human to read, and whose
// structuredContent is out, the data it was rendered from.
func ToolResultText(text string, out any) (map[string]any, error) {
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "structuredContent": out}, nil
}

// DecodeArgs reads a tool's arguments, one JSON object, into dst: an unknown field or anything
// after the object is refused. No arguments, or null, is the empty object.
func DecodeArgs(args json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(args)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}

// ToolError is a tools/call result the model reads as a refusal: isError, and msg as its text.
func ToolError(msg string) map[string]any {
	return map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": msg}}}
}
