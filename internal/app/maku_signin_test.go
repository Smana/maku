// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/maku"
)

// maku mcp signs the developer in from a tool call: with no token file, a call shows the issuer's
// link through the client's URL prompt, the token is saved where maku login saves it, and the call
// runs. The issuer's interval is one second, the shortest the grant polls at.
func TestMakuMCPSignsInFromAToolCall(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/maku":
			_, _ = w.Write([]byte(`{"url":"` + srv.URL + `","issuer":"` + srv.URL + `","clientID":"cli","projectID":"29184"}`))
		case "/oauth/v2/device_authorization":
			_, _ = w.Write([]byte(`{"device_code":"dc","user_code":"ABCD-EFGH","verification_uri":"` + srv.URL + `/device",` +
				`"verification_uri_complete":"` + srv.URL + `/device?user_code=ABCD-EFGH","expires_in":300,"interval":1}`))
		case "/oauth/v2/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-dev","token_type":"Bearer","expires_in":3600,"refresh_token":"rt"}`))
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer tok-dev" {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			var m struct {
				ID json.RawMessage `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&m)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(m.ID) + `,"result":{"content":[{"type":"text","text":"nothing is waiting"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := Maku{Dir: t.TempDir(), HC: srv.Client(), Stream: srv.Client(), Out: &strings.Builder{}, Err: &strings.Builder{}}
	if err := r.Run(t.Context(), []string{"configure", "--url", srv.URL}); err != nil {
		t.Fatal(err)
	}
	r.In, r.Out = inR, outW
	done := make(chan error, 1)
	go func() { done <- r.Run(t.Context(), []string{"mcp"}) }()
	lines := bufio.NewScanner(outR)
	next := func() map[string]any {
		t.Helper()
		if !lines.Scan() {
			t.Fatalf("maku mcp wrote nothing more: %v", lines.Err())
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	send := func(line string) {
		t.Helper()
		if _, err := inW.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{"elicitation":{"form":{},"url":{}}},"clientInfo":{"name":"test"}}}`)
	if hello := next(); hello["result"] == nil {
		t.Fatalf("the handshake failed while signed out: %v", hello)
	}
	send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"inbox","arguments":{}}}`)
	prompt := next()
	params, _ := prompt["params"].(map[string]any)
	if prompt["method"] != "elicitation/create" || params["mode"] != "url" || params["url"] != srv.URL+"/device?user_code=ABCD-EFGH" {
		t.Fatalf("want the sign-in prompt: %v", prompt)
	}
	for {
		m := next()
		if m["id"] != 2.0 {
			continue // notifications/tools/list_changed
		}
		if result, _ := m["result"].(map[string]any); result == nil || result["isError"] == true {
			t.Fatalf("the call did not run after the sign-in: %v", m)
		}
		break
	}
	var saved maku.StoredToken
	if err := maku.LoadJSON(filepath.Join(r.Dir, "token.json"), &saved); err != nil || saved.AccessToken != "tok-dev" {
		t.Fatalf("the token file: %+v, %v", saved, err)
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
