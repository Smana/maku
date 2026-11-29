// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const socketTestToken = "xapp-test-token"

// socketServer is Slack in one TLS server: apps.connections.open answers a wss URL to its own
// /link, and each accepted connection runs the next script. A script's result is the close
// status it saw when the client went away.
type socketServer struct {
	t       *testing.T
	srv     *httptest.Server
	opens   atomic.Int32
	failFor int32 // apps.connections.open answers ok:false this many times first
	limited int32 // then answers 429 with Retry-After: 7 this many times
	scripts []func(ctx context.Context, c *websocket.Conn)
	next    atomic.Int32
	done    sync.WaitGroup
	closes  chan websocket.StatusCode
	// ran is told each script that returned: a test that stops the client before the script has read
	// its last ACK would see the close frame instead (a dispatched handler may run before the ACK is
	// written, so the handler's own signal does not say the ACK is on the wire).
	ran chan int
}

func newSocketServer(t *testing.T, scripts ...func(ctx context.Context, c *websocket.Conn)) *socketServer {
	t.Helper()
	s := &socketServer{t: t, scripts: scripts, closes: make(chan websocket.StatusCode, len(scripts)), ran: make(chan int, len(scripts))}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/apps.connections.open", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+socketTestToken {
			t.Errorf("apps.connections.open Authorization = %q", got)
		}
		n := s.opens.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= s.failFor {
			_, _ = w.Write([]byte(`{"ok":false,"error":"ratelimited"}`))
			return
		}
		if n <= s.failFor+s.limited {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		u := "wss://" + r.Host + "/link"
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "url": u})
	})
	mux.HandleFunc("GET /link", func(w http.ResponseWriter, r *http.Request) {
		i := int(s.next.Add(1)) - 1
		if i >= len(s.scripts) {
			http.Error(w, "no script", http.StatusServiceUnavailable)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		s.done.Add(1)
		defer s.done.Done()
		defer func() { _ = c.CloseNow() }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.scripts[i](ctx, c)
		s.ran <- i
		// Read until the client goes away, recording how it did.
		for {
			if _, _, err := c.Read(ctx); err != nil {
				s.closes <- websocket.CloseStatus(err)
				return
			}
		}
	})
	s.srv = httptest.NewTLSServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

// scriptsRan waits until n scripts have returned, every ACK they expect read.
func (s *socketServer) scriptsRan(t *testing.T, n int) {
	t.Helper()
	for range n {
		recv(t, s.ran, "a server script to finish")
	}
}

// waitScripts fails the test unless every accepted connection was closed by the client in time.
func (s *socketServer) waitScripts(t *testing.T) {
	t.Helper()
	ch := make(chan struct{})
	go func() { s.done.Wait(); close(ch) }()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("server connections still open: the client leaked a connection")
	}
}

func sendJSON(ctx context.Context, t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Errorf("marshal: %v", err)
		return
	}
	if err := c.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Errorf("server write: %v", err)
	}
}

// expectAck reads the next frame and checks it is exactly the ACK of id.
func expectAck(ctx context.Context, t *testing.T, c *websocket.Conn, id string) {
	t.Helper()
	_, raw, err := c.Read(ctx)
	if err != nil {
		t.Errorf("read ack %s: %v", id, err)
		return
	}
	var ack map[string]any
	if err := json.Unmarshal(raw, &ack); err != nil {
		t.Errorf("ack %s not JSON: %q", id, raw)
		return
	}
	if len(ack) != 1 || ack["envelope_id"] != id {
		t.Errorf("ack = %s, want {\"envelope_id\":%q}", raw, id)
	}
}

type fakeSocketState struct {
	mu  sync.Mutex
	seq []bool
}

func (f *fakeSocketState) set(up bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq = append(f.seq, up)
}

func (f *fakeSocketState) get() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.seq...)
}

type socketHarness struct {
	runner  *SocketRunner
	workers sync.WaitGroup // the test's stand-in for App.enqueue's pool
	drops   chan string
	state   *fakeSocketState
	events  chan string
	clicks  chan string
	waits   chan time.Duration
}

func newSocketHarness(t *testing.T, s *socketServer) *socketHarness {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "app-token")
	if err := os.WriteFile(tokenFile, []byte(socketTestToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &socketHarness{
		state:  &fakeSocketState{},
		events: make(chan string, 8),
		clicks: make(chan string, 8),
		waits:  make(chan time.Duration, 8),
		drops:  make(chan string, 8),
	}
	var clock atomic.Int64 // every reading is 10 s later: each connection outlives socketMinLifetime
	h.runner = &SocketRunner{
		BaseURL:      s.srv.URL + "/api/",
		AppTokenFile: tokenFile,
		HC:           s.srv.Client(),
		OnEvent: func(_ context.Context, payload []byte) {
			var p struct {
				Event struct {
					Text string `json:"text"`
				} `json:"event"`
			}
			_ = json.Unmarshal(payload, &p)
			h.events <- p.Event.Text
		},
		OnInteractive: func(_ context.Context, payload []byte) {
			var p struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(payload, &p)
			h.clicks <- p.Type
		},
		Dispatch: func(f func()) bool { h.workers.Go(f); return true },
		OnDrop:   func(typ string) { h.drops <- typ },
		Now:      func() time.Time { return time.Unix(clock.Add(10), 0) },
		State:    h.state.set,
		After: func(d time.Duration) <-chan time.Time {
			h.waits <- d
			ch := make(chan time.Time, 1)
			ch <- time.Time{}
			return ch
		},
		Jitter: func(int64) int64 { return 0 },
	}
	return h
}

// run starts the runner and returns a stop that cancels it and waits for Run to return.
func (h *socketHarness) run(t *testing.T) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	var runErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		runErr = h.runner.Run(ctx)
	}()
	return func() error {
		cancel()
		ch := make(chan struct{})
		go func() { wg.Wait(); close(ch) }()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal("Run did not return within 3s of cancel")
		}
		h.workers.Wait()
		return runErr
	}
}

func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	var zero T
	return zero
}

func eventsAPI(id, text string) map[string]any {
	return map[string]any{
		"envelope_id": id, "type": "events_api", "accepts_response_payload": false,
		"payload": map[string]any{
			"type":  "event_callback",
			"event": map[string]any{"type": "message", "channel_type": "im", "channel": "D1", "user": "U1", "text": text, "ts": "1.1"},
		},
	}
}

func TestSocketMode_ConnectsAcksAndDispatchesEvents(t *testing.T) {
	acked := make(chan struct{})
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello", "num_connections": 1})
		sendJSON(ctx, t, c, eventsAPI("env-1", "hi maku"))
		expectAck(ctx, t, c, "env-1")
		sendJSON(ctx, t, c, map[string]any{
			"envelope_id": "env-2", "type": "interactive",
			"payload": map[string]any{"type": "block_actions", "actions": []any{map[string]any{"action_id": "confirm:task"}}},
		})
		expectAck(ctx, t, c, "env-2")
		sendJSON(ctx, t, c, map[string]any{"envelope_id": "env-3", "type": "slash_commands", "payload": map[string]any{"command": "/maku"}})
		expectAck(ctx, t, c, "env-3")
		close(acked)
	})
	h := newSocketHarness(t, s)
	stop := h.run(t)

	if got := recv(t, h.events, "events_api dispatch"); got != "hi maku" {
		t.Errorf("event text = %q", got)
	}
	if got := recv(t, h.clicks, "interactive dispatch"); got != "block_actions" {
		t.Errorf("interactive type = %q", got)
	}
	recv(t, acked, "slash command ack")
	if err := stop(); err != nil {
		t.Errorf("Run = %v, want nil after cancel", err)
	}
	s.waitScripts(t)

	seq := h.state.get()
	if len(seq) < 2 || seq[0] || !seq[1] {
		t.Errorf("socket state = %v, want it to start false then go true", seq)
	}
	if seq[len(seq)-1] {
		t.Errorf("socket state after shutdown = %v, want last false", seq)
	}
	if got := s.opens.Load(); got != 1 {
		t.Errorf("apps.connections.open calls = %d, want 1", got)
	}
	select {
	case e := <-h.events:
		t.Errorf("slash command dispatched as an event: %q", e)
	default:
	}
}

func TestSocketMode_ReconnectsOnDisconnectFrame(t *testing.T) {
	s := newSocketServer(t,
		func(ctx context.Context, c *websocket.Conn) {
			sendJSON(ctx, t, c, map[string]any{"type": "hello"})
			sendJSON(ctx, t, c, map[string]any{"type": "disconnect", "reason": "refresh_requested"})
		},
		func(ctx context.Context, c *websocket.Conn) {
			sendJSON(ctx, t, c, map[string]any{"type": "hello"})
			sendJSON(ctx, t, c, eventsAPI("env-9", "after refresh"))
			expectAck(ctx, t, c, "env-9")
		},
	)
	h := newSocketHarness(t, s)
	stop := h.run(t)

	if got := recv(t, h.events, "event on the second connection"); got != "after refresh" {
		t.Errorf("event text = %q", got)
	}
	// The client dropped the first connection (CloseNow: Slack drops it anyway) before the second.
	recv(t, s.closes, "first connection close")
	s.scriptsRan(t, 2)
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
	if got := s.opens.Load(); got != 2 {
		t.Errorf("apps.connections.open calls = %d, want a fresh one per connection (2)", got)
	}
	select {
	case d := <-h.waits:
		t.Errorf("refresh_requested waited %v before reconnecting, want an immediate reconnect", d)
	default:
	}
	want := []bool{false, true, false, true, false}
	if got := h.state.get(); !slices.Equal(got, want) {
		t.Errorf("socket state = %v, want %v", got, want)
	}
}

func TestSocketMode_DrainsCleanlyOnContextCancel(t *testing.T) {
	acked := make(chan struct{})
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		sendJSON(ctx, t, c, eventsAPI("env-1", "drain me"))
		expectAck(ctx, t, c, "env-1")
		close(acked)
	})
	h := newSocketHarness(t, s)
	stop := h.run(t)
	recv(t, acked, "ack")
	recv(t, h.events, "event")

	start := time.Now()
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("drain took %v, want well under the library's 5s close wait", d)
	}
	if got := recv(t, s.closes, "close status"); got != websocket.StatusNormalClosure {
		t.Errorf("server saw %v, want a normal closure frame, not a dropped socket", got)
	}
	s.waitScripts(t)
}

func TestSocketMode_BacksOffWhenOpenFails(t *testing.T) {
	connected := make(chan struct{})
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		close(connected)
	})
	s.failFor = 3
	h := newSocketHarness(t, s)
	stop := h.run(t)

	var got []time.Duration
	for range 3 {
		got = append(got, recv(t, h.waits, "backoff wait"))
	}
	recv(t, connected, "connection after backoff")
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
	// Jitter returns 0, so each wait is half its exponential step.
	want := []time.Duration{socketMinBackoff / 2, socketMinBackoff, 2 * socketMinBackoff}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("wait %d = %v, want %v (all %v)", i, got[i], want[i], got)
		}
	}
	if n := s.opens.Load(); n != 4 {
		t.Errorf("apps.connections.open calls = %d, want 4", n)
	}
}

func TestSocketMode_BackoffIsCappedAndJittered(t *testing.T) {
	maxJitter := func(n int64) int64 { return n - 1 }
	for _, tc := range []struct {
		name    string
		attempt int
		jitter  func(int64) int64
		want    time.Duration
	}{
		{"first attempt without jitter is half the base", 0, func(int64) int64 { return 0 }, socketMinBackoff / 2},
		{"jitter spreads up to the full step", 0, maxJitter, socketMinBackoff - 1},
		{"a large attempt is capped", 60, maxJitter, socketMaxBackoff - 1},
		{"a capped attempt without jitter is half the cap", 60, func(int64) int64 { return 0 }, socketMaxBackoff / 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := socketBackoff(tc.attempt, tc.jitter); got != tc.want {
				t.Errorf("socketBackoff(%d) = %v, want %v", tc.attempt, got, tc.want)
			}
		})
	}
}

func TestSocketMode_RefusesPlainWebSocketURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/apps.connections.open", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"url":"ws://` + r.Host + `/link"}`))
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	h := newSocketHarness(t, &socketServer{srv: srv})
	_, err := h.runner.open(t.Context())
	if err == nil || !strings.Contains(err.Error(), "wss") {
		t.Errorf("open = %v, want a refusal of a non-wss URL", err)
	}
}

func TestSocketMode_RefusedDispatchIsNotAcked(t *testing.T) {
	acked := make(chan struct{})
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		sendJSON(ctx, t, c, eventsAPI("env-1", "refused"))
		sendJSON(ctx, t, c, map[string]any{"envelope_id": "env-2", "type": "slash_commands", "payload": map[string]any{}})
		// No ACK for env-1: Slack must redeliver it, so the next frame is env-2's ACK.
		expectAck(ctx, t, c, "env-2")
		close(acked)
	})
	h := newSocketHarness(t, s)
	h.runner.Dispatch = func(func()) bool { return false }
	stop := h.run(t)
	if got := recv(t, h.drops, "OnDrop"); got != "events_api" {
		t.Errorf("OnDrop type = %q, want events_api", got)
	}
	recv(t, acked, "env-2 ack")
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
	select {
	case e := <-h.events:
		t.Errorf("handler ran for a refused dispatch: %q", e)
	default:
	}
}

func TestSocketMode_InlineDispatchDoesNotDeadlock(t *testing.T) {
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		sendJSON(ctx, t, c, eventsAPI("env-1", "inline"))
		expectAck(ctx, t, c, "env-1")
	})
	h := newSocketHarness(t, s)
	h.runner.Dispatch = func(f func()) bool { f(); return true } // App.Async in the App's tests
	stop := h.run(t)
	if got := recv(t, h.events, "inline event"); got != "inline" {
		t.Errorf("event text = %q", got)
	}
	s.scriptsRan(t, 1) // the handler ran inline, before its ACK: wait for the ACK, not the handler
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
}

func TestSocketMode_ImmediateDisconnectsBackOff(t *testing.T) {
	storm := func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		sendJSON(ctx, t, c, map[string]any{"type": "disconnect", "reason": "refresh_requested"})
	}
	s := newSocketServer(t, storm, storm, storm, storm)
	h := newSocketHarness(t, s)
	h.runner.Now = func() time.Time { return time.Unix(0, 0) } // every connection lives 0 s
	stop := h.run(t)
	var got []time.Duration
	for range 3 {
		got = append(got, recv(t, h.waits, "backoff after a short-lived connection"))
	}
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
	want := []time.Duration{socketMinBackoff / 2, socketMinBackoff, 2 * socketMinBackoff}
	if !slices.Equal(got, want) {
		t.Errorf("waits = %v, want %v: a disconnect within socketMinLifetime must back off", got, want)
	}
}

func TestSocketMode_HonoursRetryAfterOnOpen(t *testing.T) {
	connected := make(chan struct{})
	s := newSocketServer(t, func(ctx context.Context, c *websocket.Conn) {
		sendJSON(ctx, t, c, map[string]any{"type": "hello"})
		close(connected)
	})
	s.limited = 1
	h := newSocketHarness(t, s)
	stop := h.run(t)
	if got := recv(t, h.waits, "wait after 429"); got != 7*time.Second {
		t.Errorf("wait after a 429 = %v, want Retry-After's 7s", got)
	}
	recv(t, connected, "connection after the 429")
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
	s.waitScripts(t)
}

func TestSocketMode_RunRefusesIncompleteRunner(t *testing.T) {
	err := (&SocketRunner{}).Run(t.Context())
	if !errors.Is(err, ErrSocketConfig) {
		t.Errorf("Run = %v, want ErrSocketConfig", err)
	}
}
