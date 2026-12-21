// SPDX-License-Identifier: Apache-2.0

package capability

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
)

type testPKI struct {
	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
	roots  *x509.CertPool
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(caCert)
	return &testPKI{caCert: caCert, caKey: caKey, roots: roots}
}

func (p *testPKI) issue(t *testing.T, spiffeURI string, ips []net.IP) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(spiffeURI)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: spiffeURI},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{u},
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, &key.PublicKey, p.caKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestProviderTransport(t *testing.T) {
	pki := newTestPKI(t)
	goodPeer := "spiffe://cluster.local/ns/maku-system/sa/cap-aws-prod"
	otherPeer := "spiffe://cluster.local/ns/maku-system/sa/cap-aws-staging"

	serverCert := pki.issue(t, goodPeer, []net.IP{net.ParseIP("127.0.0.1")})
	clientCert := pki.issue(t, "spiffe://cluster.local/ns/maku-system/sa/maku-factory", nil)

	var dispatches atomic.Int32
	mode := "ok"
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "redirect":
			http.Redirect(w, r, "https://evil.example.test/", http.StatusFound)
			return
		case "oversize":
			_, _ = w.Write([]byte(`{"operationID":"` + strings.Repeat("a", 33<<10) + `"}`))
			return
		}
		dispatches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(capwire.Result{
			OperationID: "op_12345678",
			State:       capwire.OpCompleted,
		})
	}))
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{serverCert},
		ClientCAs:    pki.roots,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	getClientCert := func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &clientCert, nil }

	// Wrong peer identity fails TLS handshake before any dispatch.
	wrongClient, err := NewClient(ClientOptions{
		Origin: srv.URL, PeerIdentity: otherPeer, Roots: pki.roots, ClientCert: getClientCert,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongClient.Execute(t.Context(), capwire.Dispatch{GrantID: "g1", OperationID: "op_12345678"}); !errors.Is(err, ErrPeerMismatch) {
		t.Fatalf("wrong peer err = %v, want ErrPeerMismatch", err)
	}
	if dispatches.Load() != 0 {
		t.Fatalf("dispatches = %d, want 0", dispatches.Load())
	}

	// Matching peer succeeds.
	goodClient, err := NewClient(ClientOptions{
		Origin: srv.URL, PeerIdentity: goodPeer, Roots: pki.roots, ClientCert: getClientCert,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := goodClient.Execute(t.Context(), capwire.Dispatch{GrantID: "g1", OperationID: "op_12345678"})
	if err != nil || res.OperationID != "op_12345678" {
		t.Fatalf("good execute = (%+v, %v)", res, err)
	}

	// Redirect is refused.
	mode = "redirect"
	if _, err := goodClient.Execute(t.Context(), capwire.Dispatch{GrantID: "g1", OperationID: "op_12345678"}); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("redirect err = %v, want ErrRedirectRefused", err)
	}

	// Oversized reply (>32 KiB) is refused.
	mode = "oversize"
	if _, err := goodClient.Execute(t.Context(), capwire.Dispatch{GrantID: "g1", OperationID: "op_12345678"}); err == nil {
		t.Fatal("oversize reply succeeded, want error")
	}
}

func TestRedeemOnce(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	ledger := newFakeLedger(now)
	binding := sampleFacts(now).Binding
	grant, err := Resolve(sampleFacts(now), now)
	if err != nil {
		t.Fatal(err)
	}
	grantID := ledger.putGrant(grant, capwire.GrantActive)

	coord := &Coordinator{
		Ledger:    ledger,
		Rechecker: staticRechecker{binding: binding},
		Now:       func() time.Time { return now },
	}

	d := capwire.Dispatch{
		GrantID:       grantID,
		OperationID:   "op_race_00001",
		Scope:         grant.Scope,
		InputDigest:   grant.InputDigest,
		ScopeDigest:   grant.ScopeDigest,
		MappingDigest: binding.TargetSpec.MappingDigest,
		Deadline:      grant.ExpiresAt,
	}

	// Wrong peer fails before reservation.
	if _, err := coord.Redeem(t.Context(), "spiffe://wrong", d); !errors.Is(err, ErrPeerMismatch) {
		t.Fatalf("wrong peer err = %v, want ErrPeerMismatch", err)
	}

	// Two concurrent workers racing on the same operation ID get at most one permit.
	var permits atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			p, rerr := coord.Redeem(t.Context(), binding.TargetSpec.PeerIdentity, d)
			if rerr == nil && p.OperationID == d.OperationID {
				permits.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if permits.Load() != 1 {
		t.Fatalf("permits = %d, want 1", permits.Load())
	}
}
