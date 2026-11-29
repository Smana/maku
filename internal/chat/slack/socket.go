// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/Smana/maku/internal/httpx"
)

const (
	// socketMinBackoff and socketMaxBackoff bound the reconnect wait: the step doubles per failed
	// attempt from the minimum up to the cap, and the wait is a random point in its upper half.
	socketMinBackoff = time.Second
	socketMaxBackoff = 30 * time.Second
	// maxSocketFrame bounds one Socket Mode message in memory; Slack's envelopes are far smaller.
	maxSocketFrame = 1 << 20
	// socketOpenTimeout bounds apps.connections.open and the WebSocket handshake each.
	socketOpenTimeout = 10 * time.Second
	// socketWriteTimeout bounds one ACK frame.
	socketWriteTimeout = 5 * time.Second
	// socketMinLifetime is how long a connection must have lived for a disconnect to reconnect
	// at once: a shorter one, or one that never got hello, backs off like a failure, so a peer
	// answering every connection with a disconnect cannot spin apps.connections.open.
	socketMinLifetime = 5 * time.Second
	// socketCloseGrace is how long a shutdown waits on the close handshake before it drops the
	// socket: a peer that never answers must not hold the drain for the library's own 5 s.
	socketCloseGrace = time.Second
)

// ErrSocketConfig reports a SocketRunner missing a field Run needs.
var ErrSocketConfig = errors.New("slack socket: incomplete runner")

// errSocketRefresh ends a connection Slack asked us to replace.
var errSocketRefresh = errors.New("slack socket: refresh requested")

// SocketRunner keeps one Slack Socket Mode connection open: it opens a fresh WebSocket URL with
// apps.connections.open and hands each events_api or interactive envelope's inner payload to
// OnEvent or OnInteractive through Dispatch, ACKing it as soon as Dispatch takes it (a refused one
// is left un-ACKed for Slack to redeliver). Other envelope types, slash_commands included, are
// ACKed and ignored. A disconnect envelope reconnects at once when its connection lived
// socketMinLifetime; a shorter one, a read error or a failed open waits a capped, jittered
// exponential backoff first, at least a 429's Retry-After.
//
// Socket payloads carry no signature: the WebSocket itself, opened with the app-level token, is
// what authenticates Slack. The runner logs envelope types and reasons, never a payload, the URL
// (its ticket) or the token.
type SocketRunner struct {
	// BaseURL is Slack's Web API root, https://slack.com/api/ when empty.
	BaseURL string
	// AppTokenFile holds the app-level token (xapp-…), read at every open so a rotation applies.
	AppTokenFile string
	// HC carries both apps.connections.open and the WebSocket handshake. httpx.New for the open
	// and httpx.NewStreaming for the socket when nil.
	HC *http.Client

	// OnEvent receives an events_api envelope's payload: the Events API callback body.
	OnEvent func(ctx context.Context, payload []byte)
	// OnInteractive receives an interactive envelope's payload: the interaction body.
	OnInteractive func(ctx context.Context, payload []byte)
	// Dispatch runs a handler call on the caller's bounded pool and reports whether it was taken.
	// A taken envelope is ACKed as soon as Dispatch returns, never after its handler; a refused
	// one is not ACKed, so Slack redelivers it, as the HTTP path's 503 makes it retry.
	Dispatch func(func()) bool
	// OnDrop is told the envelope type Dispatch refused. Optional.
	OnDrop func(typ string)

	// State reports the connection: true once Slack's hello arrives, false at start and whenever
	// a connection that was up ends. Optional.
	State func(up bool)
	// Logger is discarded when nil.
	Logger *slog.Logger
	// After is the backoff timer, time.After when nil.
	After func(time.Duration) <-chan time.Time
	// Jitter returns a value in [0, n), math/rand/v2's Int64N when nil.
	Jitter func(n int64) int64
	// Now measures a connection's lifetime, time.Now when nil.
	Now func() time.Time

	hcOnce           sync.Once
	openHC, streamHC *http.Client
}

type socketEnvelope struct {
	Type       string          `json:"type"`
	EnvelopeID string          `json:"envelope_id"`
	Reason     string          `json:"reason"`
	Payload    json.RawMessage `json:"payload"`
}

// Run holds the connection until ctx ends, then closes it with a close frame and returns nil once
// its own goroutines have exited. Handlers already handed to Dispatch belong to its pool.
func (r *SocketRunner) Run(ctx context.Context) error {
	if r.AppTokenFile == "" || r.Dispatch == nil || r.OnEvent == nil || r.OnInteractive == nil {
		return ErrSocketConfig
	}
	r.setState(false)
	attempt := 0
	for {
		start := r.now()
		up, err := r.session(ctx)
		if up {
			r.setState(false)
		}
		if ctx.Err() != nil {
			return nil
		}
		if up && r.now().Sub(start) >= socketMinLifetime {
			attempt = 0
			if errors.Is(err, errSocketRefresh) {
				continue
			}
		}
		wait := socketBackoff(attempt, r.jitter())
		if ra := (*retryAfterError)(nil); errors.As(err, &ra) {
			wait = max(wait, min(ra.wait, socketMaxBackoff))
		}
		attempt++
		r.log().WarnContext(ctx, "slack socket reconnecting", "err", err, "wait", wait)
		select {
		case <-ctx.Done():
			return nil
		case <-r.after(wait):
		}
	}
}

// socketBackoff is attempt's wait: the step min·2^attempt capped at the maximum, and a point in
// its upper half picked by jitter.
func socketBackoff(attempt int, jitter func(int64) int64) time.Duration {
	step := socketMaxBackoff
	if attempt < 30 {
		step = min(socketMaxBackoff, socketMinBackoff<<attempt)
	}
	half := step / 2
	return half + time.Duration(jitter(int64(step-half)))
}

// session runs one connection: open, dial, read until it ends. up reports whether Slack's hello
// arrived on it.
func (r *SocketRunner) session(ctx context.Context) (up bool, err error) {
	u, err := r.open(ctx)
	if err != nil {
		return false, err
	}
	dctx, cancel := context.WithTimeout(ctx, socketOpenTimeout)
	c, _, err := websocket.Dial(dctx, u, &websocket.DialOptions{HTTPClient: r.stream()}) //nolint:bodyclose // the library owns the handshake response
	cancel()
	if err != nil {
		// A *url.Error would carry the URL, whose ticket authenticates the connection.
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}
		return false, fmt.Errorf("slack socket: dial: %w", err)
	}
	c.SetReadLimit(maxSocketFrame)

	// Reads run under a context ctx's cancellation does not reach: cancelling a read drops the
	// socket without a close frame. On ctx's end the watcher sends the close frame instead, and
	// drops the socket only if the handshake outlasts the grace.
	readCtx, cancelRead := context.WithCancel(context.WithoutCancel(ctx))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		select {
		case <-stop:
			return
		case <-ctx.Done():
		}
		force := time.AfterFunc(socketCloseGrace, cancelRead)
		defer force.Stop()
		_ = c.Close(websocket.StatusNormalClosure, "shutdown")
	})
	defer func() {
		close(stop)
		wg.Wait()
		cancelRead()
		_ = c.CloseNow()
	}()

	for {
		_, raw, err := c.Read(readCtx)
		if err != nil {
			if ctx.Err() != nil {
				return up, nil
			}
			return up, fmt.Errorf("slack socket: read: %w", err)
		}
		var env socketEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			r.log().WarnContext(ctx, "slack socket: undecodable frame dropped", "bytes", len(raw))
			continue
		}
		var h func(context.Context, []byte)
		switch env.Type {
		case "events_api":
			h = r.OnEvent
		case "interactive":
			h = r.OnInteractive
		}
		if h != nil {
			if err := r.dispatch(ctx, c, env, h); err != nil {
				return up, err
			}
			continue
		}
		if env.EnvelopeID != "" {
			if err := r.ack(ctx, c, env.EnvelopeID); err != nil {
				return up, err
			}
		}
		switch env.Type {
		case "hello":
			if !up {
				up = true
				r.setState(true)
			}
		case "disconnect":
			r.log().InfoContext(ctx, "slack socket disconnect", "reason", env.Reason)
			// Slack drops the socket itself after a disconnect; a close handshake would only let a
			// peer that ignores it hold the reconnect for the library's 5 s.
			_ = c.CloseNow()
			if env.Reason == "link_disabled" {
				return up, errors.New("slack socket: Socket Mode disabled for the app")
			}
			return up, errSocketRefresh
		default:
			r.log().DebugContext(ctx, "slack socket envelope ignored", "type", env.Type)
		}
	}
}

// ack answers an envelope with exactly {"envelope_id": id}, before its handler runs.
func (r *SocketRunner) ack(ctx context.Context, c *websocket.Conn, id string) error {
	raw, err := json.Marshal(struct {
		EnvelopeID string `json:"envelope_id"`
	}{id})
	if err != nil {
		return fmt.Errorf("slack socket: ack: %w", err)
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), socketWriteTimeout)
	defer cancel()
	if err := c.Write(wctx, websocket.MessageText, raw); err != nil {
		return fmt.Errorf("slack socket: ack: %w", err)
	}
	return nil
}

// dispatch hands env's payload to h through Dispatch, then ACKs it; a refused envelope is not
// ACKed, so Slack redelivers it. A worker that picks the call up after Dispatch has returned waits
// for the ACK before running h; a Dispatch that runs f itself (tests) is not held, so it cannot
// deadlock on an ACK that only follows its return.
func (r *SocketRunner) dispatch(ctx context.Context, c *websocket.Conn, env socketEnvelope, h func(context.Context, []byte)) error {
	hctx := context.WithoutCancel(ctx) // the pool's handlers bound their own time
	payload := env.Payload
	var returned atomic.Bool
	acked := make(chan struct{})
	taken := r.Dispatch(func() {
		if returned.Load() {
			<-acked
		}
		h(hctx, payload)
	})
	returned.Store(true)
	if !taken {
		r.log().WarnContext(ctx, "slack socket envelope refused: event queue full", "type", env.Type)
		if r.OnDrop != nil {
			r.OnDrop(env.Type)
		}
		return nil
	}
	defer close(acked)
	if env.EnvelopeID == "" {
		return nil
	}
	return r.ack(ctx, c, env.EnvelopeID)
}

// retryAfterError is a 429 from apps.connections.open: the next open waits at least wait.
type retryAfterError struct{ wait time.Duration }

func (e *retryAfterError) Error() string {
	return fmt.Sprintf("slack socket: open rate limited, retry after %v", e.wait)
}

// open is apps.connections.open: a fresh wss URL for one connection.
func (r *SocketRunner) open(ctx context.Context) (string, error) {
	tok, err := os.ReadFile(r.AppTokenFile)
	if err != nil {
		return "", fmt.Errorf("slack socket: app token: %w", err)
	}
	token := strings.TrimSpace(string(tok))
	if token == "" {
		return "", errors.New("slack socket: app token file is empty")
	}
	base := r.BaseURL
	if base == "" {
		base = slackAPI
	}
	octx, cancel := context.WithTimeout(ctx, socketOpenTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(octx, http.MethodPost, strings.TrimSuffix(base, "/")+"/apps.connections.open", nil)
	if err != nil {
		return "", fmt.Errorf("slack socket: open: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// The target is BaseURL plus a constant method; nothing from a request reaches it.
	resp, err := r.client().Do(req) //nolint:gosec // G704: see above
	if err != nil {
		return "", fmt.Errorf("slack socket: open: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests {
		secs, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		return "", &retryAfterError{wait: time.Duration(max(secs, 0)) * time.Second}
	}
	raw, err := httpx.ReadBody(resp.Body, maxSlackReply)
	if err != nil {
		return "", fmt.Errorf("slack socket: open reply: %w", err)
	}
	var a struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		URL   string `json:"url"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", fmt.Errorf("slack socket: open answered %d: %w", resp.StatusCode, err)
	}
	if !a.OK {
		return "", fmt.Errorf("slack socket: open: %s", a.Error)
	}
	pu, err := url.Parse(a.URL)
	if err != nil || pu.Scheme != "wss" || pu.Host == "" {
		return "", errors.New("slack socket: open: Slack did not answer a wss URL")
	}
	return a.URL, nil
}

func (r *SocketRunner) client() *http.Client {
	if r.HC != nil {
		return r.HC
	}
	r.hcOnce.Do(r.defaultClients)
	return r.openHC
}

func (r *SocketRunner) stream() *http.Client {
	if r.HC != nil {
		return r.HC
	}
	r.hcOnce.Do(r.defaultClients)
	return r.streamHC
}

func (r *SocketRunner) defaultClients() {
	r.openHC = httpx.New(socketOpenTimeout, nil)
	r.streamHC = httpx.NewStreaming(socketOpenTimeout, nil)
}

func (r *SocketRunner) setState(up bool) {
	if r.State != nil {
		r.State(up)
	}
}

func (r *SocketRunner) after(d time.Duration) <-chan time.Time {
	if r.After != nil {
		return r.After(d)
	}
	return time.After(d)
}

func (r *SocketRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *SocketRunner) jitter() func(int64) int64 {
	if r.Jitter != nil {
		return r.Jitter
	}
	return rand.Int64N //nolint:gosec // G404: backoff jitter, not a secret
}

func (r *SocketRunner) log() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.New(slog.DiscardHandler)
}
