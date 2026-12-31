// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func askWith(t *testing.T, client *http.Client, method, url, body string, hdrs map[string]string) (int, string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestBaselineRecorder(t *testing.T) {
	r, base := newRecorder(t)
	ask := func(url, body string) string {
		_, out := askWith(t, r.client, http.MethodPost, url, body, nil)
		return out
	}
	const (
		initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"extensions":{"io.modelcontextprotocol/skills":{}}},"clientInfo":{"name":"x","version":"1"}}}`
		discover   = `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
		list       = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
		skills     = `{"jsonrpc":"2.0","id":3,"method":"skills/list"}`
		readSkill  = `{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"skill://maku-handoff/SKILL.md"}}`
		readOther  = `{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"file:///tmp/x"}}`
		call       = `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"handoff","arguments":{"text":"fix it"}}}`
	)
	full, mcp := r.open("a", setupFull), r.open("b", setupMCP)
	a, b := base+"/run/a/mcp", base+"/run/b/mcp"
	if code, _ := askWith(t, r.client, http.MethodPost, base+"/run/missing/mcp", list, nil); code != http.StatusNotFound {
		t.Fatalf("missing run: %d, want 404", code)
	}
	if code, _ := askWith(t, r.client, http.MethodGet, a, "", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp: %d, want 405", code)
	}
	if got := ask(a, initialize); !strings.Contains(got, "Maku tools answer with a block") || !strings.Contains(got, skillsExtension) {
		t.Fatalf("full initialize is not the broker's: %s", got)
	}
	if got := ask(b, initialize); !strings.Contains(got, "Maku tools answer with a block") || strings.Contains(got, skillsExtension) || strings.Contains(got, `"resources"`) {
		t.Fatalf("MCP-only initialize offers skills/resources: %s", got)
	}
	// Modern 2026-07-28 server/discover: full advertises skills, setupMCP strips both skills and resources.
	modernHdr := map[string]string{"MCP-Protocol-Version": "2026-07-28"}
	discoverHdr := map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "server/discover"}
	if _, got := askWith(t, r.client, http.MethodPost, a, discover, discoverHdr); !strings.Contains(got, skillsExtension) {
		t.Fatalf("full server/discover missing skills: %s", got)
	}
	if _, got := askWith(t, r.client, http.MethodPost, b, discover, discoverHdr); strings.Contains(got, skillsExtension) || strings.Contains(got, hiddenExtension) || strings.Contains(got, `"resources"`) {
		t.Fatalf("MCP-only server/discover leaked skills/resources: %s", got)
	}
	for _, u := range []string{a, b} {
		if got := ask(u, list); !strings.Contains(got, `"name":"handoff"`) || !strings.Contains(got, `"name":"inbox"`) {
			t.Fatalf("tools/list is not the broker's: %.200s", got)
		}
	}
	if got := ask(a, skills); !strings.Contains(got, "maku-handoff") {
		t.Fatalf("full skills/list: %s", got)
	}
	if code, got := askWith(t, r.client, http.MethodPost, b, skills, nil); code != http.StatusOK || !strings.Contains(got, "-32601") {
		t.Fatalf("legacy MCP-only skills/list: %d %s", code, got)
	}
	if code, got := askWith(t, r.client, http.MethodPost, b, skills, modernHdr); code != http.StatusNotFound || !strings.Contains(got, "-32601") {
		t.Fatalf("2026-07-28 MCP-only skills/list: %d %s", code, got)
	}
	ask(a, readOther)
	if _, _, skillRead := r.snapshot("a"); skillRead {
		t.Fatal("non-skill resources/read marked skillRead")
	}
	ask(a, readSkill)
	ask(b, readSkill)
	for range 40 { // twice /mcp's burst: the limit never reaches an agent
		if got := ask(a, list); !strings.Contains(got, `"name":"handoff"`) {
			t.Fatalf("refused: %.200s", got)
		}
	}
	// Concurrent tools/call under -race: both recorded, first closed once, modern response has resultType.
	var wg sync.WaitGroup
	var gotModern string
	wg.Go(func() {
		_, gotModern = askWith(t, r.client, http.MethodPost, a, call, modernHdr)
	})
	wg.Go(func() {
		_ = ask(a, call)
	})
	wg.Wait()
	if !strings.Contains(gotModern, `"resultType":"complete"`) || !strings.Contains(gotModern, "Recorded.") {
		t.Fatalf("2026-07-28 tools/call: %s", gotModern)
	}
	select {
	case <-full.first:
	default:
		t.Fatal("the first call did not signal")
	}
	select {
	case <-mcp.first:
		t.Fatal("another run's call signalled")
	default:
	}
	calls, connected, skillRead := r.snapshot("a")
	if len(calls) != 2 || calls[0].Tool != "handoff" || string(calls[0].Args) != `{"text":"fix it"}` || !connected || !skillRead {
		t.Fatalf("recorded %+v, connected %v, skill read %v", calls, connected, skillRead)
	}
	if calls, _, skillRead := r.snapshot("b"); len(calls) != 0 || skillRead {
		t.Fatalf("MCP-only recorded %+v, skill read %v", calls, skillRead)
	}
	if calls, conn, read := r.snapshot("missing"); calls != nil || conn || read {
		t.Fatalf("missing snapshot: %v %v %v", calls, conn, read)
	}
}
