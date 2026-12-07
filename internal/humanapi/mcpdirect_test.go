// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
)

const publicMCP = "https://rooms.example.test"

func mcpDirectOn(s *Server, h *fanout.Hub, v *hubView) {
	mcpOn(s, h, v)
	s.MCPDirect, s.MCPClient = true, func() string { return "maku-mcp" }
	s.PublicURL, s.Issuer = publicMCP, "https://auth.example.test"
}

func viaMCP(user string, kv ...string) http.Header {
	return header(user, append([]string{"X-Test-Client", "maku-mcp"}, kv...)...)
}

func TestMCPTakesTheDirectClientToo(t *testing.T) {
	e := setup(t, mcpDirectOn)
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"the direct client":      {viaMCP("dev"), http.StatusOK},
		"maku, as before":        {viaRoomctl("dev"), http.StatusOK},
		"a web session":          {header("dev"), http.StatusForbidden},
		"another client":         {header("dev", "X-Test-Client", "other"), http.StatusForbidden},
		"not in an agents group": {viaMCP("stranger"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _ := rpc(t, e, c.h, "ping", nil); code != c.want {
				t.Fatalf("%d, want %d", code, c.want)
			}
		})
	}
	if !strings.Contains(scrape(t, e), `rooms_rejected_actions_total{reason="mcp_needs_maku"} 2`) {
		t.Fatal("refusals uncounted")
	}
	off := setup(t, mcpOn)
	if code, _ := rpc(t, off, viaMCP("dev"), "ping", nil); code != http.StatusForbidden {
		t.Fatalf("off: %d", code)
	}
	asWeb := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.WebClient = func() string { return "maku-mcp" } })
	if code, _ := rpc(t, asWeb, viaMCP("dev"), "ping", nil); code != http.StatusForbidden {
		t.Fatalf("direct client equal to web client: %d", code)
	}
}

func getPath(t *testing.T, e env, path string, h http.Header) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	r, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, r.Header, string(b)
}

func TestMCPProtectedResourceMetadata(t *testing.T) {
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Scopes, s.ProjectID = []string{"groups"}, func() string { return "29184" }
	})
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		t.Run(path, func(t *testing.T) {
			code, hdr, body := getPath(t, e, path, http.Header{})
			var m struct {
				Resource             string   `json:"resource"`
				AuthorizationServers []string `json:"authorization_servers"`
				ScopesSupported      []string `json:"scopes_supported"`
				BearerMethods        []string `json:"bearer_methods_supported"`
			}
			if code != http.StatusOK || json.Unmarshal([]byte(body), &m) != nil || hdr.Get("Content-Type") != "application/json" {
				t.Fatalf("%d %s %q", code, hdr.Get("Content-Type"), body)
			}
			if m.Resource != publicMCP+"/mcp" || !slices.Equal(m.AuthorizationServers, []string{"https://auth.example.test"}) ||
				!slices.Equal(m.BearerMethods, []string{"header"}) ||
				!slices.Equal(m.ScopesSupported, []string{"openid", "profile", "email", "offline_access", "groups", "urn:zitadel:iam:org:project:id:29184:aud"}) {
				t.Fatalf("%+v", m)
			}
			if hdr.Get("Cache-Control") != "public, max-age=300" {
				t.Fatalf("Cache-Control %q", hdr.Get("Cache-Control"))
			}
		})
	}
	generic := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Preset = "generic" })
	if _, _, body := getPath(t, generic, "/.well-known/oauth-protected-resource", http.Header{}); strings.Contains(body, "urn:zitadel") {
		t.Fatalf("generic issuer: %s", body)
	}
	for name, off := range map[string]env{"direct off": setup(t, mcpOn), "/mcp off": setup(t)} {
		for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
			if code, _, _ := getPath(t, off, path, http.Header{}); code != http.StatusNotFound {
				t.Fatalf("%s: %s answers %d, want 404", name, path, code)
			}
		}
	}
}

func TestMCPChallenge(t *testing.T) {
	const want = `Bearer resource_metadata="https://rooms.example.test/.well-known/oauth-protected-resource/mcp", scope="openid profile email offline_access"`
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Preset = "generic" })
	for name, h := range map[string]http.Header{"no token": header(""), "an expired token": viaMCP("dev", "X-Test-TTL", "-1m")} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			req.Header = h.Clone()
			r, err := e.ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if r.StatusCode != http.StatusUnauthorized || r.Header.Get("WWW-Authenticate") != want {
				t.Fatalf("%d %q", r.StatusCode, r.Header.Get("WWW-Authenticate"))
			}
		})
	}
	for name, c := range map[string]struct {
		e env
		h http.Header
	}{
		"a refusal that is not about the token": {e, header("dev")},
		"a good call":                           {e, viaMCP("dev")},
		"direct off":                            {setup(t, mcpOn), header("")},
	} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, c.e.ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			req.Header = c.h.Clone()
			r, err := c.e.ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if got := r.Header.Get("WWW-Authenticate"); got != "" {
				t.Fatalf("%d carries a challenge: %q", r.StatusCode, got)
			}
		})
	}
}

type seenHeaders struct {
	mu   sync.Mutex
	last http.Header
}

func (a *seenHeaders) Authenticate(r *http.Request) (authn.Principal, error) {
	a.mu.Lock()
	a.last = r.Header.Clone()
	a.mu.Unlock()
	return headerAuth{}.Authenticate(r)
}

func TestMCPDirectReadsNoForwardedIdentityHeader(t *testing.T) {
	auth := &seenHeaders{}
	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans = auth })
	_, plain := rpc(t, e, viaMCP("dev"), "tools/list", nil)
	want, _ := json.Marshal(plain["result"])
	for _, name := range mcpForwardedHeaders {
		t.Run(name, func(t *testing.T) {
			code, out := rpc(t, e, viaMCP("dev", name, "agents-admin"), "tools/list", nil)
			got, _ := json.Marshal(out["result"])
			auth.mu.Lock()
			reached := auth.last.Get(name)
			auth.mu.Unlock()
			if code != http.StatusOK || string(got) != string(want) || reached != "" {
				t.Fatalf("%d, reached %q, result changed: %v", code, reached, string(got) != string(want))
			}
		})
	}
	if len(mcpForwardedHeaders) != 10 {
		t.Fatalf("%d headers", len(mcpForwardedHeaders))
	}
}
