// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/wire"
)

const (
	// TargetActorHeader routes an atenet-router HTTP CONNECT tunnel to an Actor's loopback.
	TargetActorHeader = "ate-target-actor"

	defaultRouterDialTimeout = 5 * time.Second
	routerStatusTimeout      = 5 * time.Second
	maxRouterStatusBytes     = 64 << 10
	certReloadRetryBackoff   = time.Second
	maxTargetSegmentLen      = 128
)

// RouterConnectError is returned when atenet-router rejects an HTTP CONNECT tunnel.
type RouterConnectError struct {
	StatusCode int
	Target     string
}

// Error describes the rejected CONNECT status without echoing response bodies or headers.
func (e *RouterConnectError) Error() string {
	return fmt.Sprintf("atenet-router CONNECT %s: status %d", e.Target, e.StatusCode)
}

// RouterConfig configures a RouterClient speaking mTLS HTTP CONNECT to atenet-router.
type RouterConfig struct {
	// URL is the https://host:port of atenet-router (e.g. https://atenet-router.ate-system.svc:8444).
	URL string
	// CAFile is the PEM bundle trusting atenet-router's server certificate.
	CAFile string
	// ClientCertFile is the PEM client certificate (or combined cert+key bundle from PodCertificateRequest).
	ClientCertFile string
	// ClientKeyFile is the PEM client private key. When empty, ClientCertFile is used as a combined PEM bundle.
	ClientKeyFile string
	// DialTimeout bounds the TCP + TLS + CONNECT handshake; zero means 5 s.
	DialTimeout time.Duration
	// Logger logs certificate reload events; nil discards.
	Logger *slog.Logger
	// Now is the clock for cert reload retry backoff; nil means time.Now.
	Now func() time.Time
}

// RouterClient dials Actor loopback ports through atenet-router over mTLS HTTP CONNECT.
// Client certificates are reloaded automatically from disk when their mtime or size changes.
type RouterClient struct {
	addr        string
	serverName  string
	roots       *x509.CertPool
	certs       *clientCertReloader
	dialTimeout time.Duration
	log         *slog.Logger
}

// NewRouterClient validates cfg, loads the Substrate CA and initial client key pair,
// and returns a RouterClient ready to tunnel HTTP requests to Actor loopback ports.
func NewRouterClient(cfg RouterConfig) (*RouterClient, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" {
		return nil, fmt.Errorf("bridge: router URL must be https://host[:port], got %q", cfg.URL)
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "443"
	}
	caBytes, err := os.ReadFile(filepath.Clean(cfg.CAFile))
	if err != nil {
		return nil, fmt.Errorf("bridge: router CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caBytes) {
		return nil, fmt.Errorf("bridge: router CA %s holds no PEM certificate", cfg.CAFile)
	}
	keyFile := cfg.ClientKeyFile
	if keyFile == "" {
		keyFile = cfg.ClientCertFile
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	certs, err := newClientCertReloader(cfg.ClientCertFile, keyFile, log, cfg.Now)
	if err != nil {
		return nil, err
	}
	dialTimeout := cfg.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultRouterDialTimeout
	}
	return &RouterClient{
		addr:        net.JoinHostPort(host, port),
		serverName:  host,
		roots:       roots,
		certs:       certs,
		dialTimeout: dialTimeout,
		log:         log,
	}, nil
}

// HTTPClient returns an *http.Client that routes all TCP dials to the target Actor's
// loopback through atenet-router mTLS CONNECT.
func (r *RouterClient) HTTPClient(atespace, actorName string, timeout time.Duration) (*http.Client, error) {
	if err := validTargetSegment(atespace); err != nil {
		return nil, fmt.Errorf("bridge: invalid atespace %q: %w", atespace, err)
	}
	if err := validTargetSegment(actorName); err != nil {
		return nil, fmt.Errorf("bridge: invalid actor name %q: %w", actorName, err)
	}
	target := atespace + "/" + actorName
	c := httpx.New(timeout, nil)
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return r.dialConnect(ctx, target, addr)
		},
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   r.dialTimeout,
		ResponseHeaderTimeout: c.Timeout,
		ExpectContinueTimeout: time.Second,
	}
	c.Transport = tr
	return c, nil
}

// Status reads GET http://127.0.0.1:8084/maku/status from the target Actor over atenet-router.
func (r *RouterClient) Status(ctx context.Context, atespace, actorName string) (wire.HarnessStatus, error) {
	hc, err := r.HTTPClient(atespace, actorName, routerStatusTimeout)
	if err != nil {
		return wire.HarnessStatus{}, err
	}
	defer hc.CloseIdleConnections()
	endpoint := "http://127.0.0.1:" + strconv.Itoa(wire.SubstrateControlPort) + "/maku/status"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("bridge: build status request: %w", err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("bridge: GET /maku/status (%s/%s): %w", atespace, actorName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return wire.HarnessStatus{}, &StatusError{Method: http.MethodGet, Path: "/maku/status", Code: resp.StatusCode}
	}
	raw, err := httpx.ReadBody(resp.Body, maxRouterStatusBytes)
	if err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("bridge: read /maku/status (%s/%s): %w", atespace, actorName, err)
	}
	var st wire.HarnessStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return wire.HarnessStatus{}, fmt.Errorf("bridge: decode /maku/status (%s/%s): %w", atespace, actorName, err)
	}
	return st, nil
}

func (r *RouterClient) dialConnect(ctx context.Context, target, addr string) (net.Conn, error) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, fmt.Errorf("bridge: invalid target address %q: %w", addr, err)
	}
	dialCtx, cancel := context.WithTimeout(ctx, r.dialTimeout)
	defer cancel()
	tlsDialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: r.dialTimeout, KeepAlive: 30 * time.Second},
		Config: &tls.Config{
			MinVersion:           tls.VersionTLS13,
			RootCAs:              r.roots,
			ServerName:           r.serverName,
			GetClientCertificate: r.certs.get,
		},
	}
	conn, err := tlsDialer.DialContext(dialCtx, "tcp", r.addr)
	if err != nil {
		return nil, fmt.Errorf("bridge: dial atenet-router %s: %w", r.addr, err)
	}
	if d, ok := dialCtx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stopCancel()

	reqLine := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s: %s\r\n\r\n", addr, addr, TargetActorHeader, target)
	if _, err := conn.Write([]byte(reqLine)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("bridge: write CONNECT to atenet-router: %w", err)
	}
	br := bufio.NewReader(conn)
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr}
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("bridge: read CONNECT response from atenet-router: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, &RouterConnectError{StatusCode: resp.StatusCode, Target: target}
	}
	// Clear the handshake deadline so callers control per-request timeouts.
	_ = conn.SetDeadline(time.Time{})
	return &bufferedConn{Conn: conn, br: br}, nil
}

// bufferedConn preserves any bytes bufio.Reader buffered after the CONNECT response headers.
type bufferedConn struct {
	net.Conn
	br *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.br.Read(p) }

func validTargetSegment(s string) error {
	if s == "" || len(s) > maxTargetSegmentLen {
		return errors.New("must be 1..128 characters")
	}
	for i := range len(s) {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
			continue
		}
		return fmt.Errorf("invalid character %q", ch)
	}
	return nil
}

type certFileStamp struct {
	mod  time.Time
	size int64
}

type clientCertReloader struct {
	certFile, keyFile string
	log               *slog.Logger
	now               func() time.Time

	cert atomic.Pointer[tls.Certificate]
	seen atomic.Pointer[[2]certFileStamp]

	mu       sync.Mutex
	failedAt time.Time
	failedSt [2]certFileStamp
}

func newClientCertReloader(certFile, keyFile string, log *slog.Logger, now func() time.Time) (*clientCertReloader, error) {
	if now == nil {
		now = time.Now
	}
	r := &clientCertReloader{
		certFile: filepath.Clean(certFile),
		keyFile:  filepath.Clean(keyFile),
		log:      log,
		now:      now,
	}
	stamp, err := r.stat()
	if err != nil {
		return nil, fmt.Errorf("bridge: router client key pair: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return nil, fmt.Errorf("bridge: router client key pair: %w", err)
	}
	r.cert.Store(&cert)
	r.seen.Store(&stamp)
	return r, nil
}

func (r *clientCertReloader) stat() ([2]certFileStamp, error) {
	var out [2]certFileStamp
	for i, f := range []string{r.certFile, r.keyFile} {
		fi, err := os.Stat(f)
		if err != nil {
			return out, err
		}
		out[i] = certFileStamp{mod: fi.ModTime(), size: fi.Size()}
	}
	return out, nil
}

func (r *clientCertReloader) get(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	stamp, err := r.stat()
	if err != nil || stamp == *r.seen.Load() {
		return r.cert.Load(), nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stamp == *r.seen.Load() {
		return r.cert.Load(), nil
	}
	now := r.now()
	if stamp == r.failedSt && now.Sub(r.failedAt) < certReloadRetryBackoff {
		return r.cert.Load(), nil
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		r.failedSt, r.failedAt = stamp, now
		r.log.Error("the renewed router client key pair does not load; keeping the previous one", "cert", r.certFile, "err", err)
		return r.cert.Load(), nil
	}
	r.seen.Store(&stamp)
	r.failedSt, r.failedAt = [2]certFileStamp{}, time.Time{}
	r.cert.Store(&cert)
	r.log.Info("reloaded router client key pair", "cert", r.certFile)
	return &cert, nil
}
