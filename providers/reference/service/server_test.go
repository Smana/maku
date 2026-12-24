// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
	"github.com/Smana/maku/providers/reference/diagnostics"
)

type fakeRedeemer struct {
	permitFn func(d capwire.Dispatch) (capwire.Permit, error)
	renewFn  func(grantID, opID string) (capwire.Permit, error)
}

func (f fakeRedeemer) Redeem(_ context.Context, d capwire.Dispatch) (capwire.Permit, error) {
	return f.permitFn(d)
}

func (f fakeRedeemer) Renew(_ context.Context, g, op string) (capwire.Permit, error) {
	return f.renewFn(g, op)
}

type fakeExecutor struct {
	runFn func(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error)
}

func (f fakeExecutor) RunHealth(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error) {
	return f.runFn(ctx, d)
}

func testProviderCfg(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Parse([]byte(`
providerID: aws-prod
environment: production
targets:
  payments-prod:
    cloud: aws
    environment: production
    accountOrProject: "123456789012"
    resource: payments-db-prod
    region: eu-west-1
    threshold: 80
    evidenceTTLSeconds: 60
    roleOrServiceAccount: arn:aws:iam::123456789012:role/maku-ro
`))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestPrivateLeaseAndEvidenceExpiry(t *testing.T) {
	cfg := testProviderCfg(t)
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	t.Run("disconnected worker cancels on lease expiry and stops follow-up calls", func(t *testing.T) {
		var followUpCalls atomic.Int32
		stopped := make(chan bool, 1)
		srv := &Server{
			Config:        cfg,
			Now:           clock,
			RenewInterval: 10 * time.Millisecond,
			Redeemer: fakeRedeemer{
				permitFn: func(d capwire.Dispatch) (capwire.Permit, error) {
					return capwire.Permit{
						OperationID:    d.OperationID,
						LeaseUntil:     now.Add(40 * time.Millisecond),
						Deadline:       now.Add(5 * time.Minute),
						MaxResultBytes: 256,
					}, nil
				},
				renewFn: func(string, string) (capwire.Permit, error) {
					return capwire.Permit{}, errors.New("factory unreachable")
				},
			},
			Executor: fakeExecutor{
				runFn: func(ctx context.Context, _ capwire.Dispatch) (diagnostics.ExecuteResult, error) {
					<-ctx.Done()
					stopped <- true
					return diagnostics.ExecuteResult{}, ctx.Err()
				},
			},
		}

		dispatch := capwire.Dispatch{
			GrantID: "cap-1", OperationID: "op_lease_001",
			Scope:         capwire.Scope{Target: "payments-prod", Environment: capwire.EnvProduction, Operation: capwire.OpDatabaseHealth},
			ScopeDigest:   "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			InputDigest:   "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			MappingDigest: cfg.Targets["payments-prod"].MappingDigest("payments-prod"),
		}
		body, _ := json.Marshal(dispatch)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/operations", bytes.NewReader(body))
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d %s", w.Code, w.Body)
		}
		var res capwire.Result
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if res.State != capwire.OpCancelled || followUpCalls.Load() != 0 {
			t.Fatalf("res = %+v followUp=%d", res, followUpCalls.Load())
		}
		select {
		case <-stopped:
		default:
			t.Fatal("worker context was not cancelled on lease expiry")
		}
	})

	t.Run("duplicate operation returns recorded status without restarting and evidence expires", func(t *testing.T) {
		var runs atomic.Int32
		curNow := now
		evStore := NewEvidenceStore(func() time.Time { return curNow })
		srv := &Server{
			Config:   cfg,
			Now:      func() time.Time { return curNow },
			Evidence: evStore,
			Redeemer: fakeRedeemer{
				permitFn: func(d capwire.Dispatch) (capwire.Permit, error) {
					return capwire.Permit{OperationID: d.OperationID, LeaseUntil: curNow.Add(30 * time.Second), Deadline: curNow.Add(5 * time.Minute), MaxResultBytes: 256}, nil
				},
				renewFn: func(_ string, op string) (capwire.Permit, error) {
					return capwire.Permit{OperationID: op, LeaseUntil: curNow.Add(30 * time.Second)}, nil
				},
			},
			Executor: fakeExecutor{
				runFn: func(context.Context, capwire.Dispatch) (diagnostics.ExecuteResult, error) {
					runs.Add(1)
					f, _ := capwire.DecodeFinding(capwire.SchemaHealthStatusV1, []byte(`{"status":"above_threshold"}`), 256)
					return diagnostics.ExecuteResult{
						Finding:       f,
						CorrelationID: "req-42",
						RawEvidence:   diagnostics.Sample{Resource: "payments-db-prod", Maximum: 99, Complete: true},
					}, nil
				},
			},
		}
		h := srv.Handler()
		dispatch := capwire.Dispatch{
			GrantID: "cap-2", OperationID: "op_dup_0001",
			Scope:         capwire.Scope{Target: "payments-prod", Environment: capwire.EnvProduction, Operation: capwire.OpDatabaseHealth},
			ScopeDigest:   "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			InputDigest:   "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			MappingDigest: cfg.Targets["payments-prod"].MappingDigest("payments-prod"),
		}
		body, _ := json.Marshal(dispatch)
		for i := 0; i < 2; i++ {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/operations", bytes.NewReader(body))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("attempt %d: %d %s", i, w.Code, w.Body)
			}
			// Raw resource name must never appear in wire response.
			if bytes.Contains(w.Body.Bytes(), []byte("payments-db-prod")) {
				t.Fatalf("raw evidence leaked in response: %s", w.Body)
			}
		}
		if runs.Load() != 1 {
			t.Fatalf("runs = %d, want 1", runs.Load())
		}
		// Evidence present before TTL, purged after TTL.
		if _, ok := evStore.Get("op_dup_0001"); !ok {
			t.Fatal("evidence missing before TTL")
		}
		curNow = curNow.Add(61 * time.Second)
		if _, ok := evStore.Get("op_dup_0001"); ok {
			t.Fatal("evidence survived past TTL")
		}
	})
}

func TestFactoryPeerEnforcement(t *testing.T) {
	const wantPeer = "spiffe://cluster.local/ns/agent-system/sa/agent-factory"
	cfg := testProviderCfg(t)
	cfg.FactoryPeer = wantPeer
	srv := &Server{Config: cfg}
	h := srv.Handler()

	uriCert := func(raw string) *x509.Certificate {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &x509.Certificate{URIs: []*url.URL{u}}
	}

	cases := []struct {
		name     string
		tlsState *tls.ConnectionState
		wantCode int
	}{
		{name: "missing TLS", tlsState: nil, wantCode: http.StatusForbidden},
		{name: "no peer cert", tlsState: &tls.ConnectionState{}, wantCode: http.StatusForbidden},
		{name: "wrong URI SAN", tlsState: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{uriCert("spiffe://cluster.local/ns/other/sa/intruder")}}, wantCode: http.StatusForbidden},
		{name: "matching URI SAN", tlsState: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{uriCert(wantPeer)}}, wantCode: http.StatusOK},
		{name: "matching DNS SAN", tlsState: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{DNSNames: []string{wantPeer}}}}, wantCode: http.StatusOK},
		{name: "matching CN", tlsState: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: wantPeer}}}}, wantCode: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/grants/cap-1/cancel", nil)
			req.TLS = tc.tlsState
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.wantCode {
				t.Fatalf("status = %d (%s), want %d", w.Code, w.Body.String(), tc.wantCode)
			}
		})
	}
}
