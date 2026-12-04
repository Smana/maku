// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mcpCall(t *testing.T, srv *httptest.Server, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestStubMCPServesAReadAndAWriteTool(t *testing.T) {
	srv := httptest.NewServer(New().Handler())
	defer srv.Close()
	list := mcpCall(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	raw, _ := json.Marshal(list["result"])
	for _, name := range []string{`"name":"read_status"`, `"name":"write_restart"`} {
		if !strings.Contains(string(raw), name) {
			t.Fatalf("tools/list %s lacks %s", raw, name)
		}
	}
	got := mcpCall(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_status","arguments":{}}}`)
	raw, _ = json.Marshal(got["result"])
	if !strings.Contains(string(raw), "kustomization flux-system/apps: Ready") {
		t.Fatalf("read_status answered %s", raw)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/__mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var calls []string
	if err := json.NewDecoder(resp.Body).Decode(&calls); err != nil || len(calls) != 1 || calls[0] != "read_status" {
		t.Fatalf("recorded calls %v (%v), want [read_status]", calls, err)
	}
}
