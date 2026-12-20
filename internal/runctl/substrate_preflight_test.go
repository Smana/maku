// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/substrate/substratetest"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
)

type fakeRouterCheck struct {
	err error
}

func (f fakeRouterCheck) CheckConnectivity(context.Context) error { return f.err }

func startTestIDP(t *testing.T, keys []map[string]string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{"jwks_uri": srv.URL + "/keys"})
		case "/keys":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSubstratePreflightChecks(t *testing.T) {
	idp := startTestIDP(t, []map[string]string{{"kty": "EC", "kid": "k1"}})
	var lc net.ListenConfig
	credLn, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = credLn.Close() })
	go func() {
		for {
			c, err := credLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	baseCfg := substrateTestConfig(t)
	baseCfg.Substrate.IDPIssuer = idp.URL
	baseCfg.Substrate.CredProviderEndpoint = credLn.Addr().String()

	t.Run("all checks pass on gcs with zero warnings", func(t *testing.T) {
		sf := substratetest.NewFake()
		pf := &SubstratePreflight{
			Control:    sf,
			Router:     fakeRouterCheck{},
			Cfg:        baseCfg,
			HTTPClient: idp.Client(),
			Now:        func() time.Time { return now },
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightPassed {
			t.Fatalf("Result = %+v, want Passed", res)
		}
		if ws := pf.Warnings(); len(ws) != 0 {
			t.Fatalf("unexpected warnings on gcs: %+v", ws)
		}
	})

	t.Run("s3 and rustfs emit substrate_s3_shared_snapshot_role warning without failing", func(t *testing.T) {
		for _, backend := range []string{StorageBackendS3, StorageBackendRustFS} {
			cfg := baseCfg
			cfg.Substrate.StorageBackend = backend
			pf := &SubstratePreflight{
				Control:    substratetest.NewFake(),
				Router:     fakeRouterCheck{},
				Cfg:        cfg,
				HTTPClient: idp.Client(),
			}
			pf.Tick(t.Context())
			if pf.Result().State != PreflightPassed {
				t.Fatalf("%s: Result = %+v, want Passed", backend, pf.Result())
			}
			ws := pf.Warnings()
			if len(ws) != 1 || ws[0].Code != UnsafeSubstrateS3SharedSnapshotRole {
				t.Fatalf("%s: warnings = %+v, want %s", backend, ws, UnsafeSubstrateS3SharedSnapshotRole)
			}
		}
	})

	t.Run("missing atespace fails clearly", func(t *testing.T) {
		sf := substratetest.NewFake()
		sf.RemoveAtespace("maku-internal")
		pf := &SubstratePreflight{
			Control:    sf,
			Router:     fakeRouterCheck{},
			Cfg:        baseCfg,
			HTTPClient: idp.Client(),
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightFailed || res.Check != "substrate-atespaces" || !strings.Contains(res.Message, "maku-internal") {
			t.Fatalf("Result = %+v", res)
		}
	})

	t.Run("internal pool without microvm fails when requireMicroVM is true", func(t *testing.T) {
		sf := substratetest.NewFake()
		sf.SetWorkers([]*ateapiv1.Worker{
			{
				Metadata: &ateapiv1.ResourceMetadata{Name: "w-pub"},
				Labels:   map[string]string{"maku.ogenki.io/pool": "public-gvisor"},
				Status: &ateapiv1.WorkerStatus{
					State:          ateapiv1.WorkerState_WORKER_STATE_ACTIVE,
					SandboxClasses: []*ateapiv1.WorkerSandboxClass{{SandboxClass: "gvisor"}},
				},
			},
			{
				Metadata: &ateapiv1.ResourceMetadata{Name: "w-int"},
				Labels:   map[string]string{"maku.ogenki.io/pool": "internal-microvm"},
				Status: &ateapiv1.WorkerStatus{
					State:          ateapiv1.WorkerState_WORKER_STATE_ACTIVE,
					SandboxClasses: []*ateapiv1.WorkerSandboxClass{{SandboxClass: "gvisor"}},
				},
			},
		})
		pf := &SubstratePreflight{
			Control:    sf,
			Router:     fakeRouterCheck{},
			Cfg:        baseCfg,
			HTTPClient: idp.Client(),
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightFailed || res.Check != "substrate-workers" || !strings.Contains(res.Message, "microvm") {
			t.Fatalf("Result = %+v", res)
		}
	})

	t.Run("empty JWKS fails idp check", func(t *testing.T) {
		emptyIDP := startTestIDP(t, nil)
		cfg := baseCfg
		cfg.Substrate.IDPIssuer = emptyIDP.URL
		pf := &SubstratePreflight{
			Control:    substratetest.NewFake(),
			Router:     fakeRouterCheck{},
			Cfg:        cfg,
			HTTPClient: emptyIDP.Client(),
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightFailed || res.Check != "substrate-idp-jwks" {
			t.Fatalf("Result = %+v", res)
		}
	})

	t.Run("router mTLS failure fails router check", func(t *testing.T) {
		pf := &SubstratePreflight{
			Control:    substratetest.NewFake(),
			Router:     fakeRouterCheck{err: errors.New("tls: bad certificate")},
			Cfg:        baseCfg,
			HTTPClient: idp.Client(),
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightFailed || res.Check != "substrate-router" {
			t.Fatalf("Result = %+v", res)
		}
	})

	t.Run("unreachable credProviderEndpoint fails cred-provider check", func(t *testing.T) {
		cfg := baseCfg
		cfg.Substrate.CredProviderEndpoint = "127.0.0.1:1"
		pf := &SubstratePreflight{
			Control:    substratetest.NewFake(),
			Router:     fakeRouterCheck{},
			Cfg:        cfg,
			HTTPClient: idp.Client(),
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("connection refused")
			},
		}
		pf.Tick(t.Context())
		res := pf.Result()
		if res.State != PreflightFailed || res.Check != "substrate-cred-provider" {
			t.Fatalf("Result = %+v", res)
		}
	})
}
