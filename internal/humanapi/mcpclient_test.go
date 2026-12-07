// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
)

var (
	formCaps = map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}}
	taskCaps = map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}, "extensions": map[string]any{extTasks: map[string]any{}}}
	noCaps   = map[string]any{}
)

func rpc28(t *testing.T, e env, h http.Header, method string, params map[string]any, caps map[string]any) (int, map[string]any) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{metaProtocolVersion: mcpStateless, metaClientCapabilities: caps,
		"io.modelcontextprotocol/clientInfo": map[string]string{"name": "claude-code", "version": "test"}}
	h = h.Clone()
	h.Set("MCP-Protocol-Version", mcpStateless)
	h.Set("Mcp-Method", method)
	for _, k := range []string{"name", "taskId"} {
		if v, ok := params[k].(string); ok {
			h.Set("Mcp-Name", v)
		}
	}
	return rpc(t, e, h, method, params)
}

func result28(out map[string]any) (map[string]any, map[string]any, string) {
	res, _ := out["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	text := ""
	if c, ok := res["content"].([]any); ok && len(c) > 0 {
		text, _ = c[0].(map[string]any)["text"].(string)
	}
	return res, sc, text
}

func TestMCPClientOfARequest(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	meta := func(caps any) map[string]any {
		return map[string]any{"_meta": map[string]any{metaProtocolVersion: mcpStateless, metaClientCapabilities: caps}}
	}
	for name, tc := range map[string]struct {
		params any
		want   mcpClient
	}{
		"legacy": {map[string]any{}, mcpClient{}},
		"modern": {meta(map[string]any{}), mcpClient{stateless: true}},
		"forms":  {meta(formCaps), mcpClient{stateless: true, forms: true, urls: true}},
		"tasks":  {meta(taskCaps), mcpClient{stateless: true, forms: true, urls: true, tasks: true}},
	} {
		t.Run(name, func(t *testing.T) {
			got := readMCPClient(raw(tc.params))
			if got.stateless != tc.want.stateless || got.forms != tc.want.forms || got.urls != tc.want.urls || got.tasks != tc.want.tasks {
				t.Fatalf("%+v", got)
			}
		})
	}
	retry := readMCPClient(raw(map[string]any{"_meta": map[string]any{metaProtocolVersion: mcpStateless}, "inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true}}}, "requestState": "abc"}))
	ans, ok := retry.form("confirm")
	if yes, _ := formBool(ans.Content["confirm"]); !ok || ans.Action != "accept" || !yes || retry.state != "abc" {
		t.Fatalf("%+v", retry)
	}
	if c := mcpClientFrom(withMCPClient(context.Background(), mcpClient{tasks: true})); !c.tasks {
		t.Fatal("context")
	}
}

func TestFormLedger(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := &Server{Now: func() time.Time { return now }}
	forms := mcpClient{stateless: true, forms: true}
	key := formKey(authn.Principal{ID: "human:dev"}, "answer", roomID)
	step := func(after time.Duration, wantShow, wantAbandoned bool) {
		now = now.Add(after)
		show, abandoned := s.offerForm(forms, key)
		if show != wantShow || abandoned != wantAbandoned {
			t.Fatalf("%v %v", show, abandoned)
		}
	}
	step(0, true, false)
	step(30*time.Second, true, false)
	step(30*time.Second, false, true)
	step(time.Second, false, false)
	s.settleForm(key)
	step(0, true, false)
}
