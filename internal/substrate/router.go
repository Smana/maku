// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/wire"
)

const (
	// TargetActorHeader routes an atenet-router CONNECT tunnel to "<atespace>/<actorName>".
	TargetActorHeader = "ate-target-actor"

	defaultRouterTimeout  = 15 * time.Second
	maxRouterResponseSize = 64 << 10
)

// RouterConfig configures an mTLS HTTP CONNECT client for atenet-router.
type RouterConfig struct {
	// RouterURL is the HTTPS base URL of atenet-router (e.g. "https://atenet-router.ate-system.svc:8444").
	RouterURL string
	// CAFile is the PEM root CA bundle verifying atenet-router.
	CAFile string
	// ClientCertFile is the PEM client certificate (or combined cert+key bundle).
	ClientCertFile string
	// ClientKeyFile is the PEM client private key; defaults to ClientCertFile when empty.
	ClientKeyFile string
	// Timeout bounds each router exchange. Defaults to 15s.
	Timeout time.Duration
	// Log receives certificate-reload diagnostics. A nil logger discards.
	Log *slog.Logger
	// Now overrides time.Now for reload retry backoff in tests.
	Now func() time.Time
}

// Router reaches an Actor's loopback harness control server (:8084) over atenet-router
// mTLS HTTP CONNECT tunnels.
type Router struct {
	addr    string
	tlsCfg  *tls.Config
	timeout time.Duration
}

// NewRouter validates cfg and builds a TLS 1.3 mTLS Router client.
func NewRouter(cfg RouterConfig) (*Router, error) {
	u, err := url.Parse(cfg.RouterURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("substrate router: invalid routerURL %q: want https://<host>:<port>", cfg.RouterURL)
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "443"
	}
	tlsCfg, err := buildClientTLS(cfg.CAFile, cfg.ClientCertFile, cfg.ClientKeyFile, host, cfg.Log, cfg.Now)
	if err != nil {
		return nil, fmt.Errorf("substrate router: %w", err)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRouterTimeout
	}
	return &Router{
		addr:    net.JoinHostPort(host, port),
		tlsCfg:  tlsCfg,
		timeout: timeout,
	}, nil
}

// CheckConnectivity performs a TLS 1.3 mTLS handshake against atenet-router and closes the
// connection immediately. Used by preflight readiness checks.
func (r *Router) CheckConnectivity(ctx context.Context) error {
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config:    r.tlsCfg.Clone(),
	}
	conn, err := dialer.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return fmt.Errorf("substrate router handshake %s: %w", r.addr, err)
	}
	_ = conn.Close()
	return nil
}

// DialActor opens an mTLS HTTP CONNECT tunnel through atenet-router to targetAddr
// (e.g. "127.0.0.1:8084") inside the named Actor.
func (r *Router) DialActor(ctx context.Context, atespace, actorName, targetAddr string) (net.Conn, error) {
	if atespace == "" || actorName == "" {
		return nil, errors.New("substrate router: atespace and actorName are required")
	}
	if strings.ContainsAny(atespace+actorName+targetAddr, "\r\n") {
		return nil, errors.New("substrate router: invalid header characters in target")
	}
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config:    r.tlsCfg.Clone(),
	}
	conn, err := dialer.DialContext(ctx, "tcp", r.addr)
	if err != nil {
		return nil, fmt.Errorf("substrate router dial %s: %w", r.addr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(r.timeout))
	}
	connectReq := fmt.Sprintf(
		"CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s: %s/%s\r\n\r\n",
		targetAddr, targetAddr, TargetActorHeader, atespace, actorName,
	)
	if _, err := io.WriteString(conn, connectReq); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("substrate router write CONNECT: %w", err)
	}
	br := bufio.NewReader(conn)
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: targetAddr}}
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("substrate router read CONNECT response: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("substrate router CONNECT %s/%s: status %d", atespace, actorName, resp.StatusCode)
	}
	_ = conn.SetDeadline(time.Time{})
	return &bufferedConn{Conn: conn, br: br}, nil
}

// clientForActor returns an httpx-bounded *http.Client whose transport dials through
// atenet-router CONNECT to the named Actor.
func (r *Router) clientForActor(atespace, actorName string) *http.Client {
	c := httpx.New(r.timeout, nil)
	tr := c.Transport.(*http.Transport).Clone()
	tr.ForceAttemptHTTP2 = false
	tr.DisableKeepAlives = true
	tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return r.DialActor(ctx, atespace, actorName, addr)
	}
	c.Transport = tr
	return c
}

func controlURL(path string) string {
	return "http://127.0.0.1:" + strconv.Itoa(wire.SubstrateControlPort) + path
}

// Start posts req to POST /maku/start inside the Actor. It returns nil on 200 OK
// (including idempotent retries for the same runID) and ErrAlreadyStarted on 409 Conflict.
func (r *Router) Start(ctx context.Context, atespace, actorName string, req wire.BootstrapRequest) error {
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("substrate router start: marshal request: %w", err)
	}
	if len(body) > wire.MaxSubstrateStartBytes {
		return fmt.Errorf("substrate router start: request %d bytes exceeds limit %d", len(body), wire.MaxSubstrateStartBytes)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL("/maku/start"), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("substrate router start: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := r.clientForActor(atespace, actorName).Do(httpReq)
	if err != nil {
		return fmt.Errorf("substrate router start %s/%s: %w", atespace, actorName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, readErr := httpx.ReadBody(resp.Body, maxRouterResponseSize)
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("substrate router start %s/%s: %w", atespace, actorName, ErrAlreadyStarted)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("substrate router start %s/%s: status %d: %s", atespace, actorName, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if readErr != nil {
		return fmt.Errorf("substrate router start %s/%s: %w", atespace, actorName, readErr)
	}
	return nil
}

// Status fetches GET /maku/status from the Actor's harness control server.
func (r *Router) Status(ctx context.Context, atespace, actorName string) (wire.HarnessStatus, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, controlURL("/maku/status"), nil)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status: build request: %w", err)
	}
	resp, err := r.clientForActor(atespace, actorName).Do(httpReq)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status %s/%s: %w", atespace, actorName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := httpx.ReadBody(resp.Body, maxRouterResponseSize)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status %s/%s: %w", atespace, actorName, err)
	}
	if resp.StatusCode != http.StatusOK {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status %s/%s: status %d: %s", atespace, actorName, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var st wire.HarnessStatus
	if err := json.Unmarshal(respBody, &st); err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("substrate router status %s/%s: decode: %w", atespace, actorName, err)
	}
	return st, nil
}

// BeginAgent posts to POST /maku/begin-agent, unblocking the harness after install egress closes.
func (r *Router) BeginAgent(ctx context.Context, atespace, actorName string) error {
	return r.postEmpty(ctx, atespace, actorName, "/maku/begin-agent", "begin-agent")
}

// Stop posts to POST /maku/stop, triggering the harness's SIGTERM checkpoint-push.
func (r *Router) Stop(ctx context.Context, atespace, actorName string) error {
	return r.postEmpty(ctx, atespace, actorName, "/maku/stop", "stop")
}

func (r *Router) postEmpty(ctx context.Context, atespace, actorName, path, op string) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL(path), nil)
	if err != nil {
		return fmt.Errorf("substrate router %s: build request: %w", op, err)
	}
	resp, err := r.clientForActor(atespace, actorName).Do(httpReq)
	if err != nil {
		return fmt.Errorf("substrate router %s %s/%s: %w", op, atespace, actorName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, readErr := httpx.ReadBody(resp.Body, maxRouterResponseSize)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("substrate router %s %s/%s: status %d: %s", op, atespace, actorName, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if readErr != nil {
		return fmt.Errorf("substrate router %s %s/%s: %w", op, atespace, actorName, readErr)
	}
	return nil
}

type bufferedConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.br.Read(p)
}
