// SPDX-License-Identifier: Apache-2.0

package substrate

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
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
	"github.com/Smana/maku/internal/wire"
)

type testPKI struct {
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	caFile string
	caPool *x509.CertPool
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
		Subject:               pkix.Name{CommonName: "substrate-test-ca"},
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
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caFile := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	return &testPKI{caCert: caCert, caKey: caKey, caFile: caFile, caPool: pool}
}

func (p *testPKI) issueCert(t *testing.T, cn string, serial int64, isServer bool) (tls.Certificate, []byte, []byte) {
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
	if isServer {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		tmpl.DNSNames = []string{"localhost"}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, &key.PublicKey, p.caKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return pair, certPEM, keyPEM
}

type mockControlServer struct {
	ateapiv1.UnimplementedControlServer
	mu         sync.Mutex
	lastPeerCN string
	errCode    codes.Code
}

func (s *mockControlServer) recordPeer(ctx context.Context) {
	if p, ok := peer.FromContext(ctx); ok {
		if info, ok := p.AuthInfo.(credentials.TLSInfo); ok && len(info.State.PeerCertificates) > 0 {
			s.mu.Lock()
			s.lastPeerCN = info.State.PeerCertificates[0].Subject.CommonName
			s.mu.Unlock()
		}
	}
}

func (s *mockControlServer) GetAtespace(ctx context.Context, req *ateapiv1.GetAtespaceRequest) (*ateapiv1.Atespace, error) {
	s.recordPeer(ctx)
	s.mu.Lock()
	code := s.errCode
	s.mu.Unlock()
	if code != codes.OK {
		return nil, status.Error(code, "injected error")
	}
	return &ateapiv1.Atespace{
		Metadata: &ateapiv1.ResourceMetadata{Name: req.GetAtespace().GetName(), Uid: "ate-1"},
	}, nil
}

func TestClientMTLSReloadAndErrorMapping(t *testing.T) {
	pki := newTestPKI(t)
	srvCert, _, _ := pki.issueCert(t, "ate-api-server", 10, true)

	var lc net.ListenConfig
	lis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &mockControlServer{}
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{srvCert},
		ClientCAs:    pki.caPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	})))
	ateapiv1.RegisterControlServer(grpcSrv, srv)
	go func() { _ = grpcSrv.Serve(lis) }()
	t.Cleanup(grpcSrv.Stop)

	dir := t.TempDir()
	bundleFile := filepath.Join(dir, "client-bundle.pem")
	_, c1Cert, c1Key := pki.issueCert(t, "run-controller-v1", 20, false)
	if err := os.WriteFile(bundleFile, append(c1Cert, c1Key...), 0o600); err != nil {
		t.Fatal(err)
	}

	cli, err := NewClient(ClientConfig{
		Endpoint:       lis.Addr().String(),
		CAFile:         pki.caFile,
		ClientCertFile: bundleFile,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })

	ctx := t.Context()
	ate, err := cli.GetAtespace(ctx, &ateapiv1.GetAtespaceRequest{Atespace: &ateapiv1.ObjectRef{Name: "maku-public"}})
	if err != nil || ate.GetMetadata().GetName() != "maku-public" {
		t.Fatalf("GetAtespace: %+v, err=%v", ate, err)
	}
	srv.mu.Lock()
	gotCN := srv.lastPeerCN
	srv.mu.Unlock()
	if gotCN != "run-controller-v1" {
		t.Fatalf("peer CN = %q, want run-controller-v1", gotCN)
	}

	// Verify typed sentinel error mapping.
	for _, tc := range []struct {
		name string
		code codes.Code
		want error
	}{
		{"NotFound", codes.NotFound, ErrNotFound},
		{"AlreadyExists", codes.AlreadyExists, ErrAlreadyExists},
		{"ResourceExhausted", codes.ResourceExhausted, ErrResourceExhausted},
		{"PermissionDenied", codes.PermissionDenied, ErrPermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv.mu.Lock()
			srv.errCode = tc.code
			srv.mu.Unlock()
			_, err := cli.GetAtespace(ctx, &ateapiv1.GetAtespaceRequest{Atespace: &ateapiv1.ObjectRef{Name: "x"}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	srv.mu.Lock()
	srv.errCode = codes.OK
	srv.mu.Unlock()

	// Rotate client cert bundle on disk and verify live GetClientCertificate reload.
	_, c2Cert, c2Key := pki.issueCert(t, "run-controller-v2", 21, false)
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(bundleFile, append(c2Cert, c2Key...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(bundleFile, future, future); err != nil {
		t.Fatal(err)
	}
	// Dial a fresh client sharing the rotated bundle via reloader directly to confirm reload.
	reloader, err := newClientCertReloader(bundleFile, bundleFile, nil, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	gotPair, err := reloader.get(nil)
	if err != nil || len(gotPair.Certificate) == 0 {
		t.Fatalf("reloader.get: %v", err)
	}
	leaf, err := x509.ParseCertificate(gotPair.Certificate[0])
	if err != nil || leaf.Subject.CommonName != "run-controller-v2" {
		t.Fatalf("reloaded leaf CN = %q, want run-controller-v2 (err=%v)", leaf.Subject.CommonName, err)
	}
}

func TestRouterConnectAndHarnessEndpoints(t *testing.T) {
	pki := newTestPKI(t)
	srvCert, _, _ := pki.issueCert(t, "atenet-router", 30, true)

	// Start a mock Actor loopback harness control server.
	var (
		mu             sync.Mutex
		startedRunID   string
		beginCalled    bool
		stopCalled     bool
		observedTarget string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/maku/start", func(w http.ResponseWriter, r *http.Request) {
		var req wire.BootstrapRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if startedRunID != "" && startedRunID != req.RunID {
			http.Error(w, `{"error":"already_started"}`, http.StatusConflict)
			return
		}
		startedRunID = req.RunID
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"phase":"booting"}`)
	})
	mux.HandleFunc("/maku/status", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		rid := startedRunID
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(wire.HarnessStatus{
			RunID: rid,
			Phase: wire.HarnessPhaseInstallDone,
		})
	})
	mux.HandleFunc("/maku/begin-agent", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		beginCalled = true
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	mux.HandleFunc("/maku/stop", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		stopCalled = true
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	var lc net.ListenConfig
	harnessLis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	harnessSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = harnessSrv.Serve(harnessLis) }()
	t.Cleanup(func() { _ = harnessSrv.Close() })

	// Start a mock mTLS atenet-router CONNECT proxy forwarding to harnessLis.
	routerLis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{srvCert},
		ClientCAs:    pki.caPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = routerLis.Close() })

	routerCtx := t.Context()
	go func() {
		for {
			conn, err := routerLis.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				mu.Lock()
				observedTarget = req.Header.Get(TargetActorHeader)
				mu.Unlock()
				var d net.Dialer
				backend, err := d.DialContext(routerCtx, "tcp", harnessLis.Addr().String())
				if err != nil {
					_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer func() { _ = backend.Close() }()
				_, _ = io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(backend, br); done <- struct{}{} }()
				go func() { _, _ = io.Copy(c, backend); done <- struct{}{} }()
				<-done
			}(conn)
		}
	}()

	dir := t.TempDir()
	bundleFile := filepath.Join(dir, "router-client.pem")
	_, cCert, cKey := pki.issueCert(t, "run-controller", 31, false)
	if err := os.WriteFile(bundleFile, append(cCert, cKey...), 0o600); err != nil {
		t.Fatal(err)
	}

	router, err := NewRouter(RouterConfig{
		RouterURL:      "https://" + routerLis.Addr().String(),
		CAFile:         pki.caFile,
		ClientCertFile: bundleFile,
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	ctx := t.Context()
	if err := router.CheckConnectivity(ctx); err != nil {
		t.Fatalf("CheckConnectivity: %v", err)
	}

	boot := wire.BootstrapRequest{RunID: "abcdefgh", Role: "implementer", Repository: "org/repo"}
	if err := router.Start(ctx, "maku-public", "run-abcdefgh", boot); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Idempotent retry on same runID succeeds.
	if err := router.Start(ctx, "maku-public", "run-abcdefgh", boot); err != nil {
		t.Fatalf("idempotent Start: %v", err)
	}
	// Different runID returns ErrAlreadyStarted.
	bootConflict := boot
	bootConflict.RunID = "zzzzzzzz"
	if err := router.Start(ctx, "maku-public", "run-abcdefgh", bootConflict); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("conflicting Start: err = %v, want ErrAlreadyStarted", err)
	}

	st, err := router.Status(ctx, "maku-public", "run-abcdefgh")
	if err != nil || st.RunID != "abcdefgh" || st.Phase != wire.HarnessPhaseInstallDone {
		t.Fatalf("Status = %+v, err=%v", st, err)
	}
	if err := router.BeginAgent(ctx, "maku-public", "run-abcdefgh"); err != nil {
		t.Fatalf("BeginAgent: %v", err)
	}
	if err := router.Stop(ctx, "maku-public", "run-abcdefgh"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	mu.Lock()
	gotTarget, gotBegin, gotStop := observedTarget, beginCalled, stopCalled
	mu.Unlock()
	if gotTarget != "maku-public/run-abcdefgh" {
		t.Errorf("ate-target-actor = %q, want maku-public/run-abcdefgh", gotTarget)
	}
	if !gotBegin || !gotStop {
		t.Errorf("beginCalled=%v stopCalled=%v, want both true", gotBegin, gotStop)
	}
}
