// SPDX-License-Identifier: Apache-2.0

package runctl

import (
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
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/substrate"
	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
)

// RouterConnectivityChecker checks mTLS connectivity to atenet-router.
// Implemented by *substrate.Router.
type RouterConnectivityChecker interface {
	CheckConnectivity(ctx context.Context) error
}

// SubstrateWarning is a non-fatal readiness warning emitted by SubstratePreflight.
type SubstrateWarning struct {
	Code    string
	Message string
}

// SubstratePreflight validates live Agent Substrate cluster readiness at startup and every
// Every interval. It implements manager.Runnable and exposes Result() for SubstrateReconciler
// and /preflight.
type SubstratePreflight struct {
	Control     SubstrateControl
	Router      RouterConnectivityChecker
	Cfg         Config
	Every       time.Duration
	Log         *slog.Logger
	Passed      func(check string, ok bool)
	Now         func() time.Time
	HTTPClient  *http.Client // optional override for JWKS checks in tests
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)

	mu       sync.Mutex
	res      Result
	warnings []SubstrateWarning
}

// NeedLeaderElection returns true so only the leader runs periodic Substrate preflight checks.
func (p *SubstratePreflight) NeedLeaderElection() bool { return true }

// Result returns the latest preflight outcome (PreflightUnknown before the first tick completes).
func (p *SubstratePreflight) Result() Result {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.res.State == "" {
		return Result{State: PreflightUnknown}
	}
	return p.res
}

// Warnings returns any non-fatal warnings observed on the last tick (e.g. S3 shared snapshot role).
func (p *SubstratePreflight) Warnings() []SubstrateWarning {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]SubstrateWarning, len(p.warnings))
	copy(out, p.warnings)
	return out
}

// Start runs Tick immediately and then every Every interval until ctx is cancelled.
func (p *SubstratePreflight) Start(ctx context.Context) error {
	every := p.Every
	if every <= 0 {
		every = DefaultPreflightEvery
	}
	undecided := 0
	for {
		wait := every
		if p.Tick(ctx) {
			undecided++
			wait = undecidedRetry(undecided, every)
		} else {
			undecided = 0
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
}

// Tick executes all Substrate preflight checks once and updates Result and Warnings.
// It returns true when a check was undecided or should be retried soon.
func (p *SubstratePreflight) Tick(ctx context.Context) (retrySoon bool) {
	now := p.now()
	next := Result{State: PreflightPassed, At: now}

	checks := []check{
		{name: "substrate-atespaces", run: p.checkAtespaces},
		{name: "substrate-workers", run: p.checkWorkers},
		{name: "substrate-idp-jwks", run: p.checkIDPJWKS},
		{name: "substrate-router", run: p.checkRouter},
	}
	if p.Cfg.Substrate.CredProviderEndpoint != "" {
		checks = append(checks, check{name: "substrate-cred-provider", run: p.checkCredProvider})
	}

	for _, c := range checks {
		v, err := c.run(ctx)
		if err != nil {
			p.log().Warn("substrate preflight check undecided", "check", c.name, "err", err)
			p.mu.Lock()
			if p.res.State == "" || p.res.State == PreflightUnknown {
				p.res = Result{State: PreflightUnknown, Check: c.name, Message: err.Error(), At: now}
			}
			p.mu.Unlock()
			return true
		}
		if p.Passed != nil {
			p.Passed(c.name, v.refusal == "")
		}
		if v.refusal != "" {
			next = Result{State: PreflightFailed, Check: c.name, Message: v.refusal, At: now}
			retrySoon = v.soon
			break
		}
	}

	var warns []SubstrateWarning
	if p.Cfg.Substrate.S3SharedSnapshotRole() {
		warns = append(warns, SubstrateWarning{
			Code: UnsafeSubstrateS3SharedSnapshotRole,
			Message: fmt.Sprintf(
				"storageBackend %q uses atelet's shared pod role for snapshot uploads (upstream envelope-encryption issue #3998)",
				p.Cfg.Substrate.StorageBackend,
			),
		})
	}

	p.mu.Lock()
	prev := p.res
	p.res = next
	p.warnings = warns
	p.mu.Unlock()

	if prev.State != next.State || prev.Check != next.Check || prev.Message != next.Message {
		if next.State == PreflightPassed {
			p.log().Info("substrate preflight passed", "warnings", len(warns))
		} else {
			p.log().Error("substrate preflight failed", "check", next.Check, "detail", next.Message)
		}
	}
	return retrySoon
}

func (p *SubstratePreflight) checkAtespaces(ctx context.Context) (verdict, error) {
	for _, at := range []struct {
		class, name string
	}{
		{"public", p.Cfg.Substrate.Atespaces.Public.Name},
		{"internal", p.Cfg.Substrate.Atespaces.Internal.Name},
	} {
		_, err := p.Control.GetAtespace(ctx, &ateapiv1.GetAtespaceRequest{
			Atespace: &ateapiv1.ObjectRef{Name: at.name},
		})
		switch {
		case err == nil:
		case errors.Is(err, substrate.ErrNotFound):
			return verdict{refusal: fmt.Sprintf("Atespace %q (%s) not found in Agent Substrate", at.name, at.class)}, nil
		case errors.Is(err, substrate.ErrPermissionDenied):
			return verdict{refusal: fmt.Sprintf("OpenFGA permission denied for Atespace %q (%s): %v", at.name, at.class, err), soon: true}, nil
		default:
			return verdict{}, err
		}
	}
	return verdict{}, nil
}

func (p *SubstratePreflight) checkWorkers(ctx context.Context) (verdict, error) {
	resp, err := p.Control.ListWorkers(ctx, &ateapiv1.ListWorkersRequest{})
	if err != nil {
		if errors.Is(err, substrate.ErrPermissionDenied) {
			return verdict{refusal: fmt.Sprintf("OpenFGA permission denied listing workers: %v", err), soon: true}, nil
		}
		return verdict{}, err
	}
	workers := resp.GetWorkers()
	for _, at := range []struct {
		class string
		cfg   SubstrateAtespaceConfig
	}{
		{"public", p.Cfg.Substrate.Atespaces.Public},
		{"internal", p.Cfg.Substrate.Atespaces.Internal},
	} {
		matched := false
		hasMicroVM := false
		for _, w := range workers {
			if w.GetStatus().GetState() != ateapiv1.WorkerState_WORKER_STATE_ACTIVE {
				continue
			}
			if !workerMatches(w.GetLabels(), at.cfg.WorkerSelector) {
				continue
			}
			matched = true
			for _, sc := range w.GetStatus().GetSandboxClasses() {
				if sc.GetSandboxClass() == "microvm" {
					hasMicroVM = true
				}
			}
		}
		if !matched {
			return verdict{refusal: fmt.Sprintf("no active Substrate worker matches %s selector %v", at.class, at.cfg.WorkerSelector), soon: true}, nil
		}
		if at.cfg.IsRequireMicroVM() && !hasMicroVM {
			return verdict{refusal: fmt.Sprintf("%s worker pool %v has no microvm-capable worker (requireMicroVM is true)", at.class, at.cfg.WorkerSelector)}, nil
		}
	}
	return verdict{}, nil
}

func (p *SubstratePreflight) checkIDPJWKS(ctx context.Context) (verdict, error) {
	hc, err := p.jwksHTTPClient()
	if err != nil {
		return verdict{refusal: fmt.Sprintf("build ate-idp-server TLS client: %v", err)}, nil
	}

	jwksURL := p.Cfg.Substrate.IDPJWKSURL
	if jwksURL == "" {
		discURL := strings.TrimRight(p.Cfg.Substrate.IDPIssuer, "/") + "/.well-known/openid-configuration"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
		if err != nil {
			return verdict{refusal: fmt.Sprintf("invalid ate-idp-server discovery URL %q: %v", discURL, err)}, nil
		}
		resp, err := hc.Do(req)
		if err != nil {
			return verdict{refusal: fmt.Sprintf("ate-idp-server discovery %s unreachable: %v", discURL, err), soon: true}, nil
		}
		body, readErr := httpx.ReadBody(resp.Body, 64<<10)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || readErr != nil {
			return verdict{refusal: fmt.Sprintf("ate-idp-server discovery %s returned HTTP %d", discURL, resp.StatusCode), soon: true}, nil
		}
		var doc struct {
			JWKSURI string `json:"jwks_uri"`
		}
		if err := json.Unmarshal(body, &doc); err != nil || doc.JWKSURI == "" {
			return verdict{refusal: fmt.Sprintf("ate-idp-server discovery %s missing jwks_uri", discURL)}, nil
		}
		jwksURL = doc.JWKSURI
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return verdict{refusal: fmt.Sprintf("invalid ate-idp-server JWKS URL %q: %v", jwksURL, err)}, nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		return verdict{refusal: fmt.Sprintf("ate-idp-server JWKS %s unreachable: %v", jwksURL, err), soon: true}, nil
	}
	body, readErr := httpx.ReadBody(resp.Body, 256<<10)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || readErr != nil {
		return verdict{refusal: fmt.Sprintf("ate-idp-server JWKS %s returned HTTP %d", jwksURL, resp.StatusCode), soon: true}, nil
	}
	var jwks struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil || len(jwks.Keys) == 0 {
		return verdict{refusal: fmt.Sprintf("ate-idp-server JWKS %s served no signing keys", jwksURL)}, nil
	}
	return verdict{}, nil
}

func (p *SubstratePreflight) jwksHTTPClient() (*http.Client, error) {
	if p.HTTPClient != nil {
		return p.HTTPClient, nil
	}
	caPEM, err := os.ReadFile(filepath.Clean(p.Cfg.Substrate.CAFile))
	if err != nil {
		return nil, fmt.Errorf("read caFile %q: %w", p.Cfg.Substrate.CAFile, err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("caFile %q contains no valid PEM certificates", p.Cfg.Substrate.CAFile)
	}
	c := httpx.New(10*time.Second, nil)
	tr := c.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    roots,
	}
	c.Transport = tr
	return c, nil
}

func (p *SubstratePreflight) checkRouter(ctx context.Context) (verdict, error) {
	if p.Router == nil {
		return verdict{refusal: "atenet-router client is not configured"}, nil
	}
	if err := p.Router.CheckConnectivity(ctx); err != nil {
		return verdict{refusal: fmt.Sprintf("atenet-router mTLS handshake failed: %v", err), soon: true}, nil
	}
	return verdict{}, nil
}

func (p *SubstratePreflight) checkCredProvider(ctx context.Context) (verdict, error) {
	addr := p.Cfg.Substrate.CredProviderEndpoint
	if strings.Contains(addr, "://") {
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" {
			return verdict{refusal: fmt.Sprintf("invalid credProviderEndpoint %q", addr)}, nil
		}
		addr = u.Host
	}
	dial := p.DialContext
	if dial == nil {
		d := &net.Dialer{Timeout: 5 * time.Second}
		dial = d.DialContext
	}
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return verdict{refusal: fmt.Sprintf("maku-factory CredentialProvider %s unreachable: %v", addr, err), soon: true}, nil
	}
	_ = conn.Close()
	return verdict{}, nil
}

func (p *SubstratePreflight) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *SubstratePreflight) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}
