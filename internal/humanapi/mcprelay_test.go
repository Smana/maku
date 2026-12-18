// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/maku"
)

// bearerAuth is headerAuth for maku's bearer: "Bearer <user>" is <user> through maku's client.
type bearerAuth struct{}

func (bearerAuth) Authenticate(r *http.Request) (authn.Principal, error) {
	who, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	c := r.Clone(r.Context())
	c.Header = header(who, "X-Test-Client", "maku")
	return headerAuth{}.Authenticate(c)
}

// The offline proof of the thin relay: an agent on maku mcp reaches the broker's own tools, in the
// broker's order, and the relay adds only its local ones.
func TestMakuMCPAgainstTheBroker(t *testing.T) {
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = bearerAuth{} })
	relay := &maku.Relay{URL: e.ts.URL, HC: e.ts.Client(), Advanced: true,
		Token: func(context.Context) (string, error) { return "dev", nil }}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- relay.Serve(t.Context(), inR, outW); _ = outW.Close() }()
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	ask := func(id int, method string, params any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := inW.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		if !sc.Scan() {
			t.Fatalf("no answer to %s: %v", method, sc.Err())
		}
		var out map[string]any
		_ = json.Unmarshal(sc.Bytes(), &out)
		return out
	}
	names := func(out map[string]any) []string {
		var got []string
		for _, raw := range out["result"].(map[string]any)["tools"].([]any) {
			got = append(got, fmt.Sprint(raw.(map[string]any)["name"]))
		}
		return got
	}

	ask(1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}})
	_, direct := rpc(t, e, bearer("dev"), "tools/list", nil)
	viaRelay := names(ask(2, "tools/list", map[string]any{}))
	want := append(names(direct), "room_checkout", "room_resume", "coordination_checkout", "coordination_open")
	if !slices.Equal(viaRelay, want) {
		t.Fatalf("via the relay %v\nwant the broker's list, then the local tools: %v", viaRelay, want)
	}
	for _, tool := range []string{"start", "wait", "answer", "cancel"} {
		if !slices.Contains(viaRelay, tool) {
			t.Errorf("%s is not the broker's to serve: slice 4 is missing", tool)
		}
	}
	// A broker tool answers through the relay as it does directly.
	out := ask(3, "tools/call", map[string]any{"name": "inbox", "arguments": map[string]any{}})
	if out["error"] != nil || out["result"] == nil {
		t.Fatalf("inbox through the relay: %v", out)
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
