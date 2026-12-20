// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/hardening"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrateproto/credproviderv1"
)

type fakeMinter struct {
	mu      sync.Mutex
	mints   int
	revoked []string
	tokTTL  time.Duration
	now     func() time.Time
	mintErr error
}

func (f *fakeMinter) Mint(_ context.Context, _, _ string, _ []hardening.OutputType) (forge.Token, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mintErr != nil {
		return forge.Token{}, f.mintErr
	}
	f.mints++
	ttl := f.tokTTL
	if ttl == 0 {
		ttl = time.Hour
	}
	now := time.Now()
	if f.now != nil {
		now = f.now()
	}
	return forge.Token{
		Value:     fmt.Sprintf("ghs_token_%d", f.mints),
		ExpiresAt: now.Add(ttl),
	}, nil
}

func (f *fakeMinter) Revoke(_ context.Context, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, token)
	return nil
}

type metricEvent struct {
	format, role, result string
}

type fakeMetrics struct {
	mu     sync.Mutex
	events []metricEvent
}

func (f *fakeMetrics) CredProviderRequest(_ context.Context, format, role, result string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, metricEvent{format: format, role: role, result: result})
}

func (f *fakeMetrics) last() metricEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.events) == 0 {
		return metricEvent{}
	}
	return f.events[len(f.events)-1]
}

func testScheme(t *testing.T, k runwatch.Kind) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := factoryv1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	runs.Scheme(s, k)
	return s
}

func makeRun(k runwatch.Kind, id, taskID, repo, role, dataClass, phase string, ann map[string]string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": k.GVK().GroupVersion().String(),
			"kind":       k.GVK().Kind,
			"metadata": map[string]any{
				"name":      k.ClaimName(id),
				"namespace": k.Namespace,
				"labels": map[string]any{
					runs.LabelTask: taskID,
				},
			},
			"spec": map[string]any{
				"repository": repo,
				"role":       role,
				"dataClass":  dataClass,
			},
			"status": map[string]any{
				"phase": phase,
			},
		},
	}
	if len(ann) > 0 {
		u.SetAnnotations(ann)
	}
	return u
}

func makeTask(ns, name, repo, phase string) *factoryv1.Task {
	return &factoryv1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec:       factoryv1.TaskSpec{Repository: repo},
		Status:     factoryv1.TaskStatus{Phase: phase},
	}
}

func newTestServer(t *testing.T, objs []client.Object, fm *fakeMinter, fmet *fakeMetrics, now func() time.Time) *Server {
	t.Helper()
	k := runwatch.DefaultKind
	c := fake.NewClientBuilder().WithScheme(testScheme(t, k)).WithObjects(objs...).Build()
	return &Server{
		Minter:        fm,
		Runs:          c,
		Tasks:         c,
		Kind:          k,
		TaskNamespace: "agent-system",
		Metrics:       fmet,
		Now:           now,
	}
}

func TestNeedLeaderElection(t *testing.T) {
	s := &Server{}
	if s.NeedLeaderElection() {
		t.Fatal("NeedLeaderElection() = true, want false so every replica serves :8083")
	}
}

func TestFetchSecret(t *testing.T) {
	k := runwatch.DefaultKind
	baseNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	t.Run("bearer caches and git-basic reuses same token", func(t *testing.T) {
		fm := &fakeMinter{now: func() time.Time { return baseNow }}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, []client.Object{
			makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Running", nil),
			makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
		}, fm, fmet, func() time.Time { return baseNow })

		spiffe := "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh"
		resp, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: spiffe,
		})
		if err != nil {
			t.Fatalf("FetchSecret(bearer) err = %v", err)
		}
		if string(resp.GetOpaqueBytes()) != "ghs_token_1" {
			t.Fatalf("got %q, want ghs_token_1", string(resp.GetOpaqueBytes()))
		}
		if got := fmet.last(); got != (metricEvent{FormatBearer, "implementer", ResultOK}) {
			t.Fatalf("metric = %+v", got)
		}

		// Second call within TTL hits cache.
		resp2, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: spiffe,
		})
		if err != nil {
			t.Fatalf("second FetchSecret(bearer) err = %v", err)
		}
		if string(resp2.GetOpaqueBytes()) != "ghs_token_1" {
			t.Fatalf("got %q, want cached ghs_token_1", string(resp2.GetOpaqueBytes()))
		}

		// git-basic reuses the same cached token without minting again.
		resp3, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/git-basic",
			ActorSpiffeId: spiffe,
		})
		if err != nil {
			t.Fatalf("FetchSecret(git-basic) err = %v", err)
		}
		wantBasic := base64.StdEncoding.EncodeToString([]byte("x-access-token:ghs_token_1"))
		if string(resp3.GetOpaqueBytes()) != wantBasic {
			t.Fatalf("git-basic = %q, want %q", string(resp3.GetOpaqueBytes()), wantBasic)
		}
		if fm.mints != 1 {
			t.Fatalf("mints = %d, want 1", fm.mints)
		}
	})

	t.Run("cross-run theft refused with scope_mismatch", func(t *testing.T) {
		fm := &fakeMinter{}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, nil, fm, fmet, func() time.Time { return baseNow })

		_, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/bbbbbbbb/bearer",
			ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-aaaaaaaa",
		})
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
		}
		if got := fmet.last(); got.result != ResultScopeMismatch {
			t.Fatalf("metric = %+v, want result %s", got, ResultScopeMismatch)
		}
	})

	t.Run("atespace mismatch refused", func(t *testing.T) {
		fm := &fakeMinter{}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, []client.Object{
			makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "internal", "Running", nil),
			makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
		}, fm, fmet, func() time.Time { return baseNow })

		_, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
		})
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
		}
		if got := fmet.last(); got.result != ResultScopeMismatch {
			t.Fatalf("metric = %+v, want result %s", got, ResultScopeMismatch)
		}
	})

	t.Run("terminal or missing AgentRun returns not_live", func(t *testing.T) {
		fm := &fakeMinter{}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, []client.Object{
			makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Succeeded", nil),
			makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
		}, fm, fmet, func() time.Time { return baseNow })

		for _, id := range []string{"abcdefgh", "234567ab"} {
			_, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
				Uri:           "ate-secret://maku-github/" + id + "/bearer",
				ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-" + id,
			})
			if status.Code(err) != codes.PermissionDenied {
				t.Fatalf("id=%s code = %v, want PermissionDenied", id, status.Code(err))
			}
			if got := fmet.last(); got.result != ResultNotLive {
				t.Fatalf("id=%s metric = %+v, want result %s", id, got, ResultNotLive)
			}
		}
	})

	t.Run("revoked AgentRun evicts cached token and calls Revoke", func(t *testing.T) {
		fm := &fakeMinter{now: func() time.Time { return baseNow }}
		fmet := &fakeMetrics{}
		runObj := makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Running", nil)
		taskObj := makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing)
		c := fake.NewClientBuilder().WithScheme(testScheme(t, k)).WithObjects(runObj, taskObj).Build()
		srv := &Server{
			Minter: fm, Runs: c, Tasks: c, Kind: k, TaskNamespace: "agent-system",
			Metrics: fmet, Now: func() time.Time { return baseNow },
		}

		req := &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
		}
		if _, err := srv.FetchSecret(t.Context(), req); err != nil {
			t.Fatalf("initial FetchSecret err = %v", err)
		}

		// Mark run revoked.
		runObj.SetAnnotations(map[string]string{runs.AnnRevoked: "manual"})
		if err := c.Update(t.Context(), runObj); err != nil {
			t.Fatal(err)
		}

		_, err := srv.FetchSecret(t.Context(), req)
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("revoked FetchSecret code = %v, want PermissionDenied", status.Code(err))
		}
		if len(fm.revoked) != 1 || fm.revoked[0] != "ghs_token_1" {
			t.Fatalf("revoked = %v, want [ghs_token_1]", fm.revoked)
		}
	})

	t.Run("AnnForgeAPI deny refuses bearer but allows git-basic", func(t *testing.T) {
		fm := &fakeMinter{now: func() time.Time { return baseNow }}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, []client.Object{
			makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Running", map[string]string{
				runs.AnnForgeAPI: "deny",
			}),
			makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
		}, fm, fmet, func() time.Time { return baseNow })

		spiffe := "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh"
		_, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: spiffe,
		})
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("bearer code = %v, want PermissionDenied", status.Code(err))
		}
		if got := fmet.last(); got.result != ResultDenied {
			t.Fatalf("metric = %+v, want denied", got)
		}

		resp, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/git-basic",
			ActorSpiffeId: spiffe,
		})
		if err != nil {
			t.Fatalf("git-basic err = %v", err)
		}
		wantBasic := base64.StdEncoding.EncodeToString([]byte("x-access-token:ghs_token_1"))
		if string(resp.GetOpaqueBytes()) != wantBasic {
			t.Fatalf("git-basic = %q, want %q", string(resp.GetOpaqueBytes()), wantBasic)
		}
	})

	t.Run("publisher role or unbound task/API reservation refused", func(t *testing.T) {
		fm := &fakeMinter{}
		fmet := &fakeMetrics{}
		srv := newTestServer(t, []client.Object{
			makeRun(k, "aaaaaaaa", "task-1", "org/repo", "publisher", "public", "Running", nil),
			makeRun(k, "bbbbbbbb", "task-done", "org/repo", "implementer", "public", "Running", nil),
			makeRun(k, "cccccccc", "", "org/repo", "implementer", "public", "Running", map[string]string{
				runs.AnnRequestHash: "deadbeef",
			}),
			makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
			makeTask("agent-system", "task-done", "org/repo", factoryv1.PhaseDone),
		}, fm, fmet, func() time.Time { return baseNow })

		for _, id := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"} {
			_, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
				Uri:           "ate-secret://maku-github/" + id + "/bearer",
				ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-" + id,
			})
			if status.Code(err) != codes.PermissionDenied {
				t.Fatalf("id=%s code = %v, want PermissionDenied", id, status.Code(err))
			}
		}

		// With a matching Reserved callback, the API run succeeds.
		srv.Reserved = func(_ context.Context, id string) (string, string, bool, error) {
			if id == "cccccccc" {
				return "org/repo", "implementer", true, nil
			}
			return "", "", false, nil
		}
		if _, err := srv.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/cccccccc/bearer",
			ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-cccccccc",
		}); err != nil {
			t.Fatalf("bound API run err = %v", err)
		}
	})

	t.Run("near-expiry re-mints and Sweep revokes terminal runs", func(t *testing.T) {
		cur := baseNow
		nowFn := func() time.Time { return cur }
		fm := &fakeMinter{now: nowFn, tokTTL: 60 * time.Minute}
		runObj := makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Running", nil)
		taskObj := makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing)
		c := fake.NewClientBuilder().WithScheme(testScheme(t, k)).WithObjects(runObj, taskObj).Build()
		srv := &Server{
			Minter: fm, Runs: c, Tasks: c, Kind: k, TaskNamespace: "agent-system",
			Now: nowFn,
		}

		req := &credproviderv1.FetchSecretRequest{
			Uri:           "ate-secret://maku-github/abcdefgh/bearer",
			ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
		}
		r1, err := srv.FetchSecret(t.Context(), req)
		if err != nil || string(r1.GetOpaqueBytes()) != "ghs_token_1" {
			t.Fatalf("r1 = %q, err = %v", r1.GetOpaqueBytes(), err)
		}

		// Advance to 55m (< 10m remaining): should re-mint.
		cur = baseNow.Add(55 * time.Minute)
		r2, err := srv.FetchSecret(t.Context(), req)
		if err != nil || string(r2.GetOpaqueBytes()) != "ghs_token_2" {
			t.Fatalf("r2 = %q, err = %v", r2.GetOpaqueBytes(), err)
		}

		// Mark run Succeeded and Sweep.
		if err := unstructured.SetNestedField(runObj.Object, "Succeeded", "status", "phase"); err != nil {
			t.Fatal(err)
		}
		if err := c.Update(t.Context(), runObj); err != nil {
			t.Fatal(err)
		}
		srv.Sweep(t.Context())
		if len(fm.revoked) != 1 || fm.revoked[0] != "ghs_token_2" {
			t.Fatalf("revoked = %v, want [ghs_token_2]", fm.revoked)
		}
	})
}

func TestMTLSServerAndSPIFFEEnforcement(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, caPEM := generateCA(t)
	caFile := filepath.Join(dir, "ca.crt")
	writeFile(t, caFile, caPEM)

	srvCertPEM, srvKeyPEM := generateCert(t, caCert, caKey, "127.0.0.1", nil, true)
	srvCertFile := filepath.Join(dir, "tls.crt")
	srvKeyFile := filepath.Join(dir, "tls.key")
	writeFile(t, srvCertFile, srvCertPEM)
	writeFile(t, srvKeyFile, srvKeyPEM)

	allowedSPIFFE := "spiffe://cluster.local/ns/ate-system/sa/atenet-egress"
	goodClientCert := generateTLSCert(t, caCert, caKey, "", []string{allowedSPIFFE}, false)
	badClientCert := generateTLSCert(t, caCert, caKey, "", []string{"spiffe://cluster.local/ns/default/sa/other"}, false)

	k := runwatch.DefaultKind
	fm := &fakeMinter{}
	c := fake.NewClientBuilder().WithScheme(testScheme(t, k)).WithObjects(
		makeRun(k, "abcdefgh", "task-1", "org/repo", "implementer", "public", "Running", nil),
		makeTask("agent-system", "task-1", "org/repo", factoryv1.PhaseImplementing),
	).Build()

	srv := &Server{
		CertFile:         srvCertFile,
		KeyFile:          srvKeyFile,
		ClientCAFile:     caFile,
		AllowedSPIFFEIDs: []string{allowedSPIFFE},
		Minter:           fm,
		Runs:             c,
		Tasks:            c,
		Kind:             k,
		TaskNamespace:    "agent-system",
	}

	tlsCfg, err := buildTLSConfig(srv.CertFile, srv.KeyFile, srv.ClientCAFile, srv.AllowedSPIFFEIDs, srv.log())
	if err != nil {
		t.Fatalf("buildTLSConfig: %v", err)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- srv.serve(ctx, ln, tlsCfg) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve returned error: %v", err)
		}
	})

	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)

	// Allowed SPIFFE client succeeds.
	goodCreds := credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		Certificates: []tls.Certificate{goodClientCert},
	})
	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(goodCreds))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	cli := credproviderv1.NewCredentialProviderClient(conn)
	resp, err := cli.FetchSecret(t.Context(), &credproviderv1.FetchSecretRequest{
		Uri:           "ate-secret://maku-github/abcdefgh/bearer",
		ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
	})
	if err != nil {
		t.Fatalf("allowed client FetchSecret err = %v", err)
	}
	if string(resp.GetOpaqueBytes()) != "ghs_token_1" {
		t.Fatalf("got %q, want ghs_token_1", string(resp.GetOpaqueBytes()))
	}

	// Disallowed SPIFFE client is rejected at TLS handshake.
	badCreds := credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		Certificates: []tls.Certificate{badClientCert},
	})
	badConn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(badCreds))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = badConn.Close() }()

	badCli := credproviderv1.NewCredentialProviderClient(badConn)
	callCtx, callCancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer callCancel()
	if _, err := badCli.FetchSecret(callCtx, &credproviderv1.FetchSecretRequest{
		Uri:           "ate-secret://maku-github/abcdefgh/bearer",
		ActorSpiffeId: "spiffe://substrate-actor.local/ateom-for-actor/maku-public/run-abcdefgh",
	}); err == nil {
		t.Fatal("disallowed SPIFFE client succeeded, want TLS handshake refusal")
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func generateCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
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
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func generateCert(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, ipStr string, uris []string, isServer bool) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	if isServer {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		if ip := net.ParseIP(ipStr); ip != nil {
			tmpl.IPAddresses = []net.IP{ip}
		}
	} else {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}
	for _, raw := range uris {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		tmpl.URIs = append(tmpl.URIs, u)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func generateTLSCert(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, ipStr string, uris []string, isServer bool) tls.Certificate {
	t.Helper()
	certPEM, keyPEM := generateCert(t, ca, caKey, ipStr, uris, isServer)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}
