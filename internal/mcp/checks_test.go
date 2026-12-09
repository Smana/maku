// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

func postWithHarness(t *testing.T, s *Server, harness bool, body []byte) response {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", bytes.NewReader(body))
	r.Header.Set(KeyHeader, "k")
	r.Header.Set(IdentityHeader, sub)
	if harness {
		r.Header.Set(HarnessHeader, "1")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return response{status: rec.Code, body: rec.Body.Bytes(), out: out}
}

func checksServer(t *testing.T, role string, log Log) *Server {
	t.Helper()
	return &Server{
		Key:         func() string { return "k" },
		Runs:        watcher(t, role),
		SubPatterns: []*regexp.Regexp{subPattern},
		Now:         func() time.Time { return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) },
		Tools:       RoomTools(log, fakeRedactor{}, func() time.Time { return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) }),
	}
}

func listedNames(t *testing.T, resp response) []string {
	t.Helper()
	res, ok := resp.out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %s", resp.body)
	}
	raw, _ := res["tools"].([]any)
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		m, _ := item.(map[string]any)
		if name, _ := m["name"].(string); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func TestRoomChecksHarnessOnlyAndRoleGated(t *testing.T) {
	listReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	sha := strings.Repeat("a", 40)
	callReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{
			"name": "room_checks",
			"arguments": map[string]any{
				"text":    "Harness (implementer): checks on aaaa: skipped (deadline).",
				"head":    sha,
				"round":   1,
				"seconds": 0,
				"skipped": "deadline",
			},
		},
	})

	t.Run("implementer without harness header neither lists nor calls room_checks", func(t *testing.T) {
		s := checksServer(t, "implementer", &memLog{})
		for _, n := range listedNames(t, postWithHarness(t, s, false, listReq)) {
			if n == "room_checks" {
				t.Fatalf("room_checks must not appear without %s", HarnessHeader)
			}
		}
		resp := postWithHarness(t, s, false, callReq)
		if !strings.Contains(string(resp.body), "not_permitted") {
			t.Fatalf("expected not_permitted, got %s", resp.body)
		}
	})

	t.Run("implementer with harness header lists room_checks", func(t *testing.T) {
		s := checksServer(t, "implementer", &memLog{})
		found := false
		for _, n := range listedNames(t, postWithHarness(t, s, true, listReq)) {
			if n == "room_checks" {
				found = true
			}
		}
		if !found {
			t.Fatalf("room_checks missing from implementer harness tools/list")
		}
	})

	t.Run("reviewer with harness header does not list room_checks", func(t *testing.T) {
		s := checksServer(t, "reviewer", &memLog{})
		for _, n := range listedNames(t, postWithHarness(t, s, true, listReq)) {
			if n == "room_checks" {
				t.Fatalf("room_checks must not appear for reviewer")
			}
		}
	})
}

func TestRoomChecksAppendsAndRedacts(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tree := strings.Repeat("b", 40)
	decl := strings.Repeat("c", 40)
	log := &memLog{}
	args, _ := json.Marshal(map[string]any{
		"text":        "Harness (implementer): checks on aaaaaaaaaaaa: 1 pass, 1 fail, 1 skip in 12.5s.",
		"head":        sha,
		"tree":        tree,
		"declaration": decl,
		"round":       1,
		"seconds":     12.5,
		"steps": []map[string]any{
			{"name": "kustomize", "ci": "validate / kustomize", "result": "pass", "seconds": 10.2},
			{"name": "docs", "ci": "docs / links", "result": "skip", "seconds": 0, "reason": "not selected"},
			{"name": "vmrules", "ci": "validate / vmrules", "result": "fail", "seconds": 2.3, "tail": []string{"token=SECRET"}},
		},
	})
	if _, err := tool(tools(log), "room_checks").Call(t.Context(), impl, args); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if len(log.drafts) != 1 {
		t.Fatalf("drafts = %d, want 1", len(log.drafts))
	}
	d := log.drafts[0]
	if err := d.Validate(); err != nil {
		t.Fatalf("draft invalid: %v", err)
	}
	var p envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &p); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if p.Kind != envelope.KindChecksResult || p.Delivery != envelope.DeliveryNone || p.ChecksResult == nil {
		t.Fatalf("payload = %+v", p)
	}
	if got := p.ChecksResult.Steps[2].Tail[0]; got != "token=[REDACTED:github-pat]" {
		t.Fatalf("tail not redacted: %q", got)
	}
}

func TestRoomChecksSkippedRun(t *testing.T) {
	sha := strings.Repeat("a", 40)
	log := &memLog{}
	args, _ := json.Marshal(map[string]any{
		"text":    "Harness (implementer): checks on aaaaaaaaaaaa: skipped (deadline).",
		"head":    sha,
		"round":   1,
		"seconds": 0,
		"skipped": "deadline",
	})
	if _, err := tool(tools(log), "room_checks").Call(t.Context(), impl, args); err != nil {
		t.Fatalf("Call: %v", err)
	}
	var p envelope.MessagePayload
	_ = json.Unmarshal(log.drafts[0].Payload, &p)
	if p.Kind != envelope.KindChecksResult || p.ChecksResult == nil || p.ChecksResult.Skipped != "deadline" {
		t.Fatalf("payload = %+v", p)
	}
}

func TestRoomChecksValidationErrors(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tree := strings.Repeat("b", 40)
	decl := strings.Repeat("c", 40)
	validBase := func() map[string]any {
		return map[string]any{
			"text":        "Harness (implementer): checks on aaaaaaaaaaaa: 1 pass in 1.0s.",
			"head":        sha,
			"tree":        tree,
			"declaration": decl,
			"round":       1,
			"seconds":     1.0,
			"steps": []map[string]any{
				{"name": "lint", "ci": "lint", "result": "pass", "seconds": 1.0},
			},
		}
	}
	cases := map[string]func(map[string]any){
		"unknown top-level field": func(m map[string]any) { m["extra"] = 1 },
		"unknown step field": func(m map[string]any) {
			m["steps"].([]map[string]any)[0]["extra"] = 1
		},
		"empty text":     func(m map[string]any) { m["text"] = "" },
		"multiline text": func(m map[string]any) { m["text"] = "line1\nline2" },
		"text > 280":     func(m map[string]any) { m["text"] = strings.Repeat("a", 281) },
		"invalid result": func(m map[string]any) {
			m["steps"].([]map[string]any)[0]["result"] = "unknown"
		},
		"tail on pass": func(m map[string]any) {
			m["steps"].([]map[string]any)[0]["tail"] = []string{"line"}
		},
		"tail over 8000 chars": func(m map[string]any) {
			m["steps"] = []map[string]any{
				{"name": "lint", "ci": "lint", "result": "fail", "seconds": 1.0, "tail": []string{strings.Repeat("x", 8001)}},
			}
		},
		"tail over 60 lines": func(m map[string]any) {
			lines := make([]string, 61)
			for i := range lines {
				lines[i] = "x"
			}
			m["steps"] = []map[string]any{
				{"name": "lint", "ci": "lint", "result": "fail", "seconds": 1.0, "tail": lines},
			}
		},
		"too many steps": func(m map[string]any) {
			steps := make([]map[string]any, 33)
			for i := range steps {
				steps[i] = map[string]any{"name": "s", "ci": "c", "result": "pass", "seconds": 0}
			}
			m["steps"] = steps
		},
		"bad head sha": func(m map[string]any) { m["head"] = "not-a-sha" },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			m := validBase()
			mut(m)
			raw, _ := json.Marshal(m)
			log := &memLog{}
			if _, err := tool(tools(log), "room_checks").Call(t.Context(), impl, raw); err == nil {
				t.Fatalf("expected error, got nil")
			}
			if len(log.drafts) != 0 {
				t.Fatalf("expected no draft appended on error")
			}
		})
	}
}
