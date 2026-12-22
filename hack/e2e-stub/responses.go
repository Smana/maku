// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// endlessMarker, in a request's input, makes the stub ask for one more command for ever: the USD
// proof reads that the factory's meter ends the run at its dollar cap.
const endlessMarker = "e2e-stub: never finish"

// cachedTokens is the share of stubPromptTokens a Responses answer reports as read from the cache, so
// the proof sees input and cacheRead priced apart.
const cachedTokens = 200

type responsesRequest struct {
	Input json.RawMessage `json:"input"`
}

// answered reports whether the input already carries a command's output.
func (r responsesRequest) answered() bool {
	var items []struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(r.Input, &items) // a string input has no output
	for _, item := range items {
		if item.Type == "function_call_output" {
			return true
		}
	}
	return false
}

// responses is OpenAI's Responses API as the Codex CLI reads it, streamed: response.created, one
// output item, response.completed with the usage. It asks for one command, then says it is done.
func (s *Stub) responses(w http.ResponseWriter, r *http.Request) {
	raw, ok := readBody(w, r)
	if !ok {
		return
	}
	var request responsesRequest
	if err := json.Unmarshal(raw, &request); err != nil || len(request.Input) == 0 {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	n := s.modelCalls.Add(1)
	s.record(otherRole, r, raw)
	id := fmt.Sprintf("resp_%d", n)
	item := map[string]any{"type": "message", "role": "assistant", "id": "msg_" + id,
		"content": []any{map[string]any{"type": "output_text", "text": "e2e-stub: done", "annotations": []any{}}}}
	command := ""
	switch {
	case strings.Contains(string(request.Input), endlessMarker):
		command = "sleep 1"
	case !request.answered():
		command = "true"
	}
	if command != "" {
		arguments, err := json.Marshal(map[string]any{"cmd": command})
		if err != nil {
			panic("e2e-stub: marshal fixed command: " + err.Error())
		}
		item = map[string]any{"type": "function_call", "id": "fc_" + id, "call_id": "call_" + id,
			"name": "exec_command", "arguments": string(arguments)}
	}
	usage := map[string]any{
		"input_tokens": stubPromptTokens, "input_tokens_details": map[string]any{"cached_tokens": cachedTokens},
		"output_tokens": stubCompletionTokens, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
		"total_tokens": stubPromptTokens + stubCompletionTokens,
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for i, event := range []map[string]any{
		{"type": "response.created", "response": map[string]any{"id": id, "object": "response", "status": "in_progress", "model": "e2e-stub", "output": []any{}}},
		{"type": "response.output_item.done", "output_index": 0, "item": item},
		{"type": "response.completed", "response": map[string]any{"id": id, "object": "response", "status": "completed", "model": "e2e-stub", "output": []any{item}, "usage": usage}},
	} {
		event["sequence_number"] = i
		data, err := json.Marshal(event)
		if err != nil {
			panic("e2e-stub: marshal fixed stream: " + err.Error())
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}
