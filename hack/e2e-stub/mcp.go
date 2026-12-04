// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"sync"
)

type mcpStub struct {
	mu    sync.Mutex
	calls []string
}

func (m *mcpStub) serve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any = map[string]any{}
	switch req.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "stub", "version": "0"}}
	case "tools/list":
		schema := map[string]any{"type": "object"}
		result = map[string]any{"tools": []any{
			map[string]any{"name": "read_status", "description": "Reads a Kustomization's status.", "inputSchema": schema},
			map[string]any{"name": "write_restart", "description": "Restarts a workload.", "inputSchema": schema},
		}}
	case "tools/call":
		m.mu.Lock()
		m.calls = append(m.calls, req.Params.Name)
		m.mu.Unlock()
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "kustomization flux-system/apps: Ready"}}}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

func (m *mcpStub) received(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	writeJSON(w, http.StatusOK, append([]string{}, m.calls...))
}
