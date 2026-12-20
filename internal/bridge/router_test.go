// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/wire"
)

type testPKI struct {
	caCert    *x509.Certificate
	caKey     *ecdsa.PrivateKey
	caFile    string
	serverTLS tls.Certificate
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-substrate-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatal(err)
	}

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatal(err)
	}
	srvCert, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return &testPKI{caCert: caCert, caKey: caKey, caFile: caFile, serverTLS: srvCert}
}

func (p *testPKI) writeClientCert(t *testing.T, certFile, keyFile, cn string, serial int64) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, &key.PublicKey, p.caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if keyFile == "" || keyFile == certFile {
		if err := os.WriteFile(certFile, append(certPEM, keyPEM...), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
}

type fakeRouter struct {
	mu           sync.Mutex
	routes       map[string]string // "<target>|<connectAddr>" -> local backend host:port
	rejectStatus int
	hang         bool
	seenTargets  []string
	seenClientCN []string
	conns        map[net.Conn]struct{}
}

func (f *fakeRouter) start(t *testing.T, pki *testPKI) string {
	t.Helper()
	f.conns = map[net.Conn]struct{}{}
	caPool := x509.NewCertPool()
	caPool.AddCert(pki.caCert)
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{pki.serverTLS},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    caPool,
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		_ = ln.Close()
		f.mu.Lock()
		for c := range f.conns {
			_ = c.Close()
		}
		f.mu.Unlock()
		wg.Wait()
	})
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns[conn] = struct{}{}
			f.mu.Unlock()
			wg.Go(func() {
				defer func() {
					f.mu.Lock()
					delete(f.conns, conn)
					f.mu.Unlock()
				}()
				f.serveConn(conn)
			})
		}
	})
	return "https://" + ln.Addr().String()
}

func (f *fakeRouter) serveConn(raw net.Conn) {
	defer func() { _ = raw.Close() }()
	tc, ok := raw.(*tls.Conn)
	if !ok {
		return
	}
	if err := tc.HandshakeContext(context.Background()); err != nil {
		return
	}
	cn := ""
	if cs := tc.ConnectionState(); len(cs.PeerCertificates) > 0 {
		cn = cs.PeerCertificates[0].Subject.CommonName
	}
	br := bufio.NewReader(tc)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	target := req.Header.Get(TargetActorHeader)
	f.mu.Lock()
	f.seenTargets = append(f.seenTargets, target)
	f.seenClientCN = append(f.seenClientCN, cn)
	reject := f.rejectStatus
	hang := f.hang
	backendAddr := f.routes[target+"|"+req.Host]
	f.mu.Unlock()

	if hang {
		// Hold until client closes.
		_, _ = io.Copy(io.Discard, br)
		return
	}
	if reject != 0 {
		_, _ = tc.Write([]byte("HTTP/1.1 " + http.StatusText(reject) + "\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	if req.Method != http.MethodConnect || backendAddr == "" {
		_, _ = tc.Write([]byte("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	backend, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(context.Background(), "tcp", backendAddr)
	if err != nil {
		_, _ = tc.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	defer func() { _ = backend.Close() }()
	if _, err := tc.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = io.Copy(backend, br)
		_ = backend.Close()
	})
	_, _ = io.Copy(tc, backend)
	_ = tc.Close()
	wg.Wait()
}

func TestRouterConnectProxiesHTTPAndStatus(t *testing.T) {
	pki := newTestPKI(t)
	dir := t.TempDir()
	certFile := filepath.Join(dir, "client.pem")
	pki.writeClientCert(t, certFile, "", "maku-bridge-v1", 10)

	statusSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/maku/status" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(wire.HarnessStatus{
			RunID:             "abcdefgh",
			Phase:             wire.HarnessPhaseRunning,
			OpenCodeSessionID: "ses_123",
			OpenCodePassword:  "ephemeral-pw",
		})
	}))
	t.Cleanup(statusSrv.Close)

	harnessSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello-from-actor"))
	}))
	t.Cleanup(harnessSrv.Close)

	fr := &fakeRouter{routes: map[string]string{
		"maku-public/run-abcdefgh|127.0.0.1:8084": strings.TrimPrefix(statusSrv.URL, "http://"),
		"maku-public/run-abcdefgh|127.0.0.1:8000": strings.TrimPrefix(harnessSrv.URL, "http://"),
	}}
	routerURL := fr.start(t, pki)

	rc, err := NewRouterClient(RouterConfig{
		URL:            routerURL,
		CAFile:         pki.caFile,
		ClientCertFile: certFile,
	})
	if err != nil {
		t.Fatal(err)
	}

	st, err := rc.Status(t.Context(), "maku-public", "run-abcdefgh")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.RunID != "abcdefgh" || st.Phase != wire.HarnessPhaseRunning || st.OpenCodeSessionID != "ses_123" || st.OpenCodePassword != "ephemeral-pw" {
		t.Fatalf("unexpected status: %+v", st)
	}

	hc, err := rc.HTTPClient("maku-public", "run-abcdefgh", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:8000/ping", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("proxied GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello-from-actor" {
		t.Fatalf("body = %q", string(body))
	}
}

func TestRouterConnectNon200ReturnsTypedError(t *testing.T) {
	pki := newTestPKI(t)
	certFile := filepath.Join(t.TempDir(), "client.pem")
	pki.writeClientCert(t, certFile, "", "maku-bridge", 11)

	fr := &fakeRouter{}
	routerURL := fr.start(t, pki)
	rc, err := NewRouterClient(RouterConfig{URL: routerURL, CAFile: pki.caFile, ClientCertFile: certFile})
	if err != nil {
		t.Fatal(err)
	}

	_, err = rc.Status(t.Context(), "maku-public", "missing-actor")
	var ce *RouterConnectError
	if !errors.As(err, &ce) || ce.StatusCode != http.StatusNotFound {
		t.Fatalf("expected RouterConnectError 404, got %v", err)
	}
}

func TestRouterConnectContextCancelAbortsPromptly(t *testing.T) {
	pki := newTestPKI(t)
	certFile := filepath.Join(t.TempDir(), "client.pem")
	pki.writeClientCert(t, certFile, "", "maku-bridge", 12)

	fr := &fakeRouter{hang: true}
	routerURL := fr.start(t, pki)
	rc, err := NewRouterClient(RouterConfig{URL: routerURL, CAFile: pki.caFile, ClientCertFile: certFile, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = rc.Status(ctx, "maku-public", "run-hang")
	if err == nil {
		t.Fatal("expected error on cancelled context")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancel took too long: %s", elapsed)
	}
}

func TestRouterReloadsRotatedClientCert(t *testing.T) {
	pki := newTestPKI(t)
	dir := t.TempDir()
	certFile := filepath.Join(dir, "tls.crt")
	keyFile := filepath.Join(dir, "tls.key")
	pki.writeClientCert(t, certFile, keyFile, "bridge-cert-v1", 20)

	statusSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(wire.HarnessStatus{Phase: wire.HarnessPhaseIdle})
	}))
	t.Cleanup(statusSrv.Close)

	fr := &fakeRouter{routes: map[string]string{
		"maku-public/run-rot|127.0.0.1:8084": strings.TrimPrefix(statusSrv.URL, "http://"),
	}}
	routerURL := fr.start(t, pki)

	rc, err := NewRouterClient(RouterConfig{URL: routerURL, CAFile: pki.caFile, ClientCertFile: certFile, ClientKeyFile: keyFile})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rc.Status(t.Context(), "maku-public", "run-rot"); err != nil {
		t.Fatalf("first Status: %v", err)
	}

	// Rotate cert with a future mtime so stat() detects the change reliably.
	pki.writeClientCert(t, certFile, keyFile, "bridge-cert-v2", 21)
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(certFile, future, future)
	_ = os.Chtimes(keyFile, future, future)

	if _, err := rc.Status(t.Context(), "maku-public", "run-rot"); err != nil {
		t.Fatalf("second Status: %v", err)
	}

	fr.mu.Lock()
	defer fr.mu.Unlock()
	if len(fr.seenClientCN) < 2 || fr.seenClientCN[0] != "bridge-cert-v1" || fr.seenClientCN[len(fr.seenClientCN)-1] != "bridge-cert-v2" {
		t.Fatalf("expected cert rotation v1 -> v2, saw %v", fr.seenClientCN)
	}
}

func TestRouterRejectsInvalidTargetSegments(t *testing.T) {
	pki := newTestPKI(t)
	certFile := filepath.Join(t.TempDir(), "client.pem")
	pki.writeClientCert(t, certFile, "", "maku-bridge", 30)
	rc, err := NewRouterClient(RouterConfig{URL: "https://127.0.0.1:8444", CAFile: pki.caFile, ClientCertFile: certFile})
	if err != nil {
		t.Fatal(err)
	}
	cases := [][2]string{
		{"", "run-1"},
		{"maku-public", ""},
		{"maku/public", "run-1"},
		{"maku-public", "run-1\r\nX-Injected: 1"},
		{"maku public", "run-1"},
	}
	for _, tc := range cases {
		if _, err := rc.HTTPClient(tc[0], tc[1], time.Second); err == nil {
			t.Errorf("HTTPClient(%q, %q) unexpectedly succeeded", tc[0], tc[1])
		}
	}
}
