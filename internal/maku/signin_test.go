// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/mcpwire"
)

// deviceIssuer is an issuer's device and token endpoints over TLS. Until allow, its token endpoint
// answers authorization_pending, as an issuer does while the developer has not signed in.
type deviceIssuer struct {
	srv       *httptest.Server
	mu        sync.Mutex
	devices   int  // device authorizations started
	granted   bool // the developer signed in
	denied    bool // the developer refused
	plainLink bool // the issuer gives no verification_uri_complete
	httpLink  bool // the issuer's complete link is not https
}

func newDeviceIssuer(t *testing.T) *deviceIssuer {
	t.Helper()
	i := &deviceIssuer{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /device/code", func(w http.ResponseWriter, _ *http.Request) {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.devices++
		resp := map[string]any{"device_code": "dc-secret", "user_code": "WXYZ-1234",
			"verification_uri": i.srv.URL + "/device", "expires_in": 300, "interval": 1}
		switch {
		case i.httpLink:
			resp["verification_uri_complete"] = "http://idp.example/device?user_code=WXYZ-1234"
		case !i.plainLink:
			resp["verification_uri_complete"] = i.srv.URL + "/device?user_code=WXYZ-1234"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		i.mu.Lock()
		defer i.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case i.denied:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"access_denied"}`))
		case !i.granted:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at-secret", "token_type": "Bearer",
				"expires_in": 3600, "refresh_token": "rt-secret"})
		}
	})
	i.srv = httptest.NewTLSServer(mux)
	t.Cleanup(i.srv.Close)
	return i
}

func (i *deviceIssuer) set(f func(*deviceIssuer)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	f(i)
}

func (i *deviceIssuer) started() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.devices
}

// config is a maku configuration for this issuer, its endpoints cached as configure caches them.
func (i *deviceIssuer) config() Config {
	return Config{URL: "https://rooms.example", Issuer: i.srv.URL, ClientID: "maku-cli", Preset: PresetGeneric,
		TokenUse: TokenUseAccess, DeviceAuthURL: i.srv.URL + "/device/code", TokenURL: i.srv.URL + "/token"}
}

// lockedLog collects the relay's log lines from every goroutine that writes one.
type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// never is a clock whose wait never ends: the 45 s do not pass. atOnce is one whose wait is over.
func never(time.Duration) <-chan time.Time { return make(chan time.Time) }

func atOnce(time.Duration) <-chan time.Time {
	c := make(chan time.Time, 1)
	c <- time.Now()
	return c
}

// signedOut serves a relay to b for a developer with no token file, who can sign in at iss. The
// broker takes the token iss grants. It returns the session, the token file and the relay's log.
func signedOut(t *testing.T, b *mcpBroker, iss *deviceIssuer, after func(time.Duration) <-chan time.Time,
	opts ...func(*Relay)) (session, string, *lockedLog) {
	t.Helper()
	b.mu.Lock()
	b.bearer = "at-secret"
	b.mu.Unlock()
	path := filepath.Join(t.TempDir(), "token.json")
	logs := &lockedLog{}
	cfg := iss.config()
	s := relayTo(t, b, SharedToken(iss.srv.Client(), cfg, path), append([]func(*Relay){func(r *Relay) {
		r.Login = &DeviceLogin{HC: iss.srv.Client(), Config: cfg, TokenPath: path}
		r.After = after
		r.Log = slog.New(slog.NewTextHandler(logs, nil))
	}}, opts...)...)
	return s, path, logs
}

// hello is a client's initialize, declaring the elicitation modes it has. It asks for 2025-06-18:
// the sign-in prompt is gated on the declared capability, never on the revision.
func hello(t *testing.T, s session, elicitation map[string]any) {
	t.Helper()
	res := s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18",
		"capabilities": map[string]any{"elicitation": elicitation}})
	if res["result"] == nil {
		t.Fatalf("the handshake failed: %v", res)
	}
}

var urlClient = map[string]any{"form": map[string]any{}, "url": map[string]any{}}

func callTool(t *testing.T, s session, id int, name string) {
	t.Helper()
	s.send(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": map[string]any{}}})
}

// until reads the relay's messages up to the answer to request id, and returns it with the messages
// that came before it: the relay's own requests and notifications.
func (s session) until(t *testing.T, id float64) (answer map[string]any, before []map[string]any) {
	t.Helper()
	for {
		m := s.next(t)
		if m["id"] == id && m["method"] == nil {
			return m, before
		}
		before = append(before, m)
	}
}

func prompts(ms []map[string]any) int {
	n := 0
	for _, m := range ms {
		if m["method"] == "elicitation/create" {
			n++
		}
	}
	return n
}

func codeOf(res map[string]any) string {
	result, _ := res["result"].(map[string]any)
	sc, _ := result["structuredContent"].(map[string]any)
	return fmt.Sprint(sc["code"])
}

// A tool call made while signed out shows the sign-in link through the client's URL prompt, once,
// and returns the call's own result once the developer has signed in. No secret of the grant
// reaches a result or a log line.
func TestASignedOutCallSignsInAndRuns(t *testing.T) {
	b, iss := newMCPBroker(t), newDeviceIssuer(t)
	s, path, logs := signedOut(t, b, iss, never)
	hello(t, s, urlClient)
	callTool(t, s, 2, "rooms_list")
	prompt := s.next(t)
	params, _ := prompt["params"].(map[string]any)
	if prompt["method"] != "elicitation/create" || params["mode"] != "url" || params["elicitationId"] != prompt["id"] ||
		params["url"] != iss.srv.URL+"/device?user_code=WXYZ-1234" ||
		params["message"] != "Sign in to Maku. Your code is WXYZ-1234: check that the page shows the same one." {
		t.Fatalf("the prompt: %v", prompt)
	}
	iss.set(func(i *deviceIssuer) { i.granted = true })
	res, before := s.until(t, 2)
	if result, _ := res["result"].(map[string]any); result == nil || result["isError"] == true {
		t.Fatalf("the call did not run: %v", res)
	}
	if prompts(before) != 0 || iss.started() != 1 {
		t.Fatalf("%d more prompts, %d device authorizations", prompts(before), iss.started())
	}
	var saved StoredToken
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 || LoadJSON(path, &saved) != nil || saved.AccessToken != "at-secret" {
		t.Fatalf("the token file: %v %v %+v", fi, err, saved)
	}
	said := fmt.Sprint(prompt["params"], res, before)
	for _, secret := range []string{"dc-secret", "at-secret", "rt-secret"} {
		if strings.Contains(said, secret) || strings.Contains(logs.String(), secret) {
			t.Errorf("%s reached the client or the log", secret)
		}
	}
	for _, want := range []string{`msg="signin started"`, `msg="signin done"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("no %s in the log:\n%s", want, logs)
		}
	}
	if strings.Contains(logs.String(), "WXYZ-1234") || strings.Contains(logs.String(), "/device") {
		t.Errorf("the code or the link is logged:\n%s", logs)
	}
}

// One device authorization at a time: two calls made together share one prompt, and both run.
func TestTwoSignedOutCallsShareOnePrompt(t *testing.T) {
	b, iss := newMCPBroker(t), newDeviceIssuer(t)
	s, _, _ := signedOut(t, b, iss, never)
	hello(t, s, urlClient)
	callTool(t, s, 2, "rooms_list")
	callTool(t, s, 3, "rooms_list")
	if first := s.next(t); first["method"] != "elicitation/create" {
		t.Fatalf("want the prompt first: %v", first)
	}
	iss.set(func(i *deviceIssuer) { i.granted = true })
	ran := map[any]bool{}
	for len(ran) < 2 {
		m := s.next(t)
		switch m["method"] {
		case "elicitation/create":
			t.Fatalf("a second prompt: %v", m)
		case nil:
			ran[m["id"]] = m["result"] != nil
		}
	}
	if !ran[2.0] || !ran[3.0] || iss.started() != 1 {
		t.Fatalf("ran %v, %d device authorizations", ran, iss.started())
	}
}

// Past the wait the call answers that the sign-in is still open; a second call sends no second
// prompt; once the developer has signed in, the next call runs with no prompt at all.
func TestAnOpenSignInAnswersPendingThenTheNextCallRuns(t *testing.T) {
	b, iss := newMCPBroker(t), newDeviceIssuer(t)
	s, path, _ := signedOut(t, b, iss, atOnce)
	hello(t, s, urlClient)
	callTool(t, s, 2, "rooms_list")
	if prompt := s.next(t); prompt["method"] != "elicitation/create" {
		t.Fatalf("want the prompt: %v", prompt)
	}
	res := s.next(t)
	if codeOf(res) != "signin_pending" || !strings.Contains(texts(t, res)[0], "**Waiting for you to sign in to Maku.**") {
		t.Fatalf("%v", res)
	}
	callTool(t, s, 3, "rooms_list")
	if again := s.next(t); codeOf(again) != "signin_pending" || iss.started() != 1 {
		t.Fatalf("a second call while one is open: %v, %d device authorizations", again, iss.started())
	}
	iss.set(func(i *deviceIssuer) { i.granted = true })
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background sign-in saved no token")
		}
		time.Sleep(20 * time.Millisecond)
	}
	callTool(t, s, 4, "rooms_list")
	done, before := s.until(t, 4)
	if result, _ := done["result"].(map[string]any); result == nil || result["isError"] == true || prompts(before) != 0 {
		t.Fatalf("%v after %v", done, before)
	}
}

// A client that declared no URL prompt is told to use a terminal, and no device authorization starts.
func TestAClientWithoutURLPromptsIsSentToATerminal(t *testing.T) {
	b, iss := newMCPBroker(t), newDeviceIssuer(t)
	s, _, _ := signedOut(t, b, iss, never)
	hello(t, s, map[string]any{}) // form mode only
	callTool(t, s, 2, "rooms_list")
	res := s.next(t)
	if codeOf(res) != "signed_out_terminal" || !strings.Contains(texts(t, res)[0], "Run `maku login` in a terminal, then ask again. No restart is needed.") {
		t.Fatalf("%v", res)
	}
	if iss.started() != 0 {
		t.Fatalf("%d device authorizations", iss.started())
	}
}

// What the issuer answers decides the prompt: a link that is not https is never shown, a link
// without the code asks for it, and a refused sign-in says so and lets the next call start again.
func TestTheIssuerDecidesThePrompt(t *testing.T) {
	t.Run("a link that is not https is refused", func(t *testing.T) {
		b, iss := newMCPBroker(t), newDeviceIssuer(t)
		iss.httpLink = true
		s, _, logs := signedOut(t, b, iss, never)
		hello(t, s, urlClient)
		callTool(t, s, 2, "rooms_list")
		res := s.next(t)
		if codeOf(res) != "signin_failed" || !strings.Contains(texts(t, res)[0], "**Sign-in to Maku did not complete.** Ask again to get a new link.") {
			t.Fatalf("%v", res)
		}
		if !strings.Contains(logs.String(), "reason=insecure_link") || strings.Contains(logs.String(), "idp.example") {
			t.Fatalf("the log:\n%s", logs)
		}
	})
	t.Run("a link without the code asks for it", func(t *testing.T) {
		b, iss := newMCPBroker(t), newDeviceIssuer(t)
		iss.plainLink = true
		s, _, _ := signedOut(t, b, iss, never)
		hello(t, s, urlClient)
		callTool(t, s, 2, "rooms_list")
		params, _ := s.next(t)["params"].(map[string]any)
		if params["url"] != iss.srv.URL+"/device" || params["message"] != "Sign in to Maku. Enter the code WXYZ-1234 on the page that opens." {
			t.Fatalf("the prompt: %v", params)
		}
	})
	t.Run("a refused sign-in fails, and the next call gets a new link", func(t *testing.T) {
		b, iss := newMCPBroker(t), newDeviceIssuer(t)
		iss.denied = true
		s, _, logs := signedOut(t, b, iss, never)
		hello(t, s, urlClient)
		callTool(t, s, 2, "rooms_list")
		res, before := s.until(t, 2)
		if codeOf(res) != "signin_failed" || prompts(before) != 1 {
			t.Fatalf("%v after %v", res, before)
		}
		if !strings.Contains(logs.String(), "reason=access_denied") {
			t.Fatalf("the log:\n%s", logs)
		}
		callTool(t, s, 3, "rooms_list")
		if again := s.next(t); again["method"] != "elicitation/create" || iss.started() != 2 {
			t.Fatalf("no new link: %v, %d device authorizations", again, iss.started())
		}
	})
}

// A tool the relay serves itself needs a token for its own calls: signed out, it signs in first,
// or answers the terminal line without running.
func TestALocalToolSignsInFirst(t *testing.T) {
	ranTool := func(ran *bool) func(*Relay) {
		return func(r *Relay) {
			r.handlers = map[string]localTool{mcpwire.Wait: func(context.Context, *Relay, localCall) any {
				*ran = true
				return map[string]any{"content": []map[string]string{{"type": "text", "text": "ran"}}}
			}}
		}
	}
	t.Run("with a URL prompt", func(t *testing.T) {
		b, iss := newMCPBroker(t), newDeviceIssuer(t)
		ran := false
		s, _, _ := signedOut(t, b, iss, never, ranTool(&ran))
		hello(t, s, urlClient)
		callTool(t, s, 2, mcpwire.Wait)
		if prompt := s.next(t); prompt["method"] != "elicitation/create" {
			t.Fatalf("want the prompt: %v", prompt)
		}
		iss.set(func(i *deviceIssuer) { i.granted = true })
		if res, _ := s.until(t, 2); texts(t, res)[0] != "ran" {
			t.Fatalf("%v", res)
		}
	})
	t.Run("without one", func(t *testing.T) {
		b, iss := newMCPBroker(t), newDeviceIssuer(t)
		ran := false
		s, _, _ := signedOut(t, b, iss, never, ranTool(&ran))
		hello(t, s, map[string]any{})
		callTool(t, s, 2, mcpwire.Wait)
		if res := s.next(t); codeOf(res) != "signed_out_terminal" || ran {
			t.Fatalf("ran %v: %v", ran, res)
		}
	})
}
