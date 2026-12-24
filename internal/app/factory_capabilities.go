// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/capability"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/tlsreload"
)

// factoryCapabilityListener serves POST /v1/capabilities/{redeem,renew} over TLS 1.3 mTLS on
// every factory replica when config.CapabilityServer.Listen is configured.
type factoryCapabilityListener struct {
	addr         string
	tlsCert      string
	tlsKey       string
	clientCAFile string
	handler      http.Handler
	log          *slog.Logger
}

// NeedLeaderElection returns false so every replica serves online provider redemptions.
func (*factoryCapabilityListener) NeedLeaderElection() bool { return false }

// Start runs the bounded mTLS server until ctx is cancelled, then drains gracefully.
func (l *factoryCapabilityListener) Start(ctx context.Context) error {
	tlsCfg, err := tlsreload.Config(l.tlsCert, l.tlsKey, l.log)
	if err != nil {
		return fmt.Errorf("factory capability server tls: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Clean(l.clientCAFile))
	if err != nil {
		return fmt.Errorf("factory capability server clientCA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return fmt.Errorf("factory capability server clientCA %s holds no certificates", l.clientCAFile)
	}
	tlsCfg.ClientCAs = pool
	tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert

	srv := &http.Server{
		Addr:              l.addr,
		Handler:           l.handler,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", l.addr)
	if err != nil {
		return fmt.Errorf("factory capability listen %s: %w", l.addr, err)
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(tls.NewListener(ln, tlsCfg))
	}()

	select {
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(drain)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// providerPool lazily builds and caches mTLS clients per provider ID from the active config.
type providerPool struct {
	cur     func() *config.Config
	mu      sync.Mutex
	clients map[string]*capability.Client
	origins map[string]string
}

func newProviderPool(cur func() *config.Config) *providerPool {
	return &providerPool{
		cur:     cur,
		clients: map[string]*capability.Client{},
		origins: map[string]string{},
	}
}

func (p *providerPool) For(providerID string) (capability.Provider, bool) {
	cfg := p.cur()
	if cfg == nil {
		return nil, false
	}
	var target config.CapabilityTarget
	var found bool
	for _, t := range cfg.CapabilityTargets {
		if t.Provider == providerID {
			target, found = t, true
			break
		}
	}
	if !found {
		return nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	key := target.Origin + "|" + target.PeerIdentity
	if c, ok := p.clients[providerID]; ok && p.origins[providerID] == key {
		return c, true
	}
	var roots *x509.CertPool
	if cfg.CapabilityServer.ProviderCAFile != "" {
		pemBytes, err := os.ReadFile(filepath.Clean(cfg.CapabilityServer.ProviderCAFile))
		if err != nil {
			return nil, false
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pemBytes) {
			return nil, false
		}
	}
	var getCert func(*tls.CertificateRequestInfo) (*tls.Certificate, error)
	if cfg.CapabilityServer.ClientCertFile != "" && cfg.CapabilityServer.ClientKeyFile != "" {
		certFile, keyFile := cfg.CapabilityServer.ClientCertFile, cfg.CapabilityServer.ClientKeyFile
		getCert = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			c, err := tls.LoadX509KeyPair(filepath.Clean(certFile), filepath.Clean(keyFile))
			if err != nil {
				return nil, err
			}
			return &c, nil
		}
	}
	c, err := capability.NewClient(capability.ClientOptions{
		Origin:       target.Origin,
		PeerIdentity: target.PeerIdentity,
		Roots:        roots,
		ClientCert:   getCert,
		Timeout:      6 * time.Minute,
	})
	if err != nil {
		return nil, false
	}
	p.clients[providerID] = c
	p.origins[providerID] = key
	return c, true
}

// enrollConfiguredCapabilities registers every configured binding's ScopeDigest tombstone with
// the broker ledger on startup/publish.
func enrollConfiguredCapabilities(ctx context.Context, cfg *config.Config, enroll func(ctx context.Context, id, digest string) error, log *slog.Logger) {
	if cfg == nil || enroll == nil || len(cfg.Capabilities) == 0 {
		return
	}
	for id := range cfg.Capabilities {
		b, ok := cfg.Capability(id)
		if !ok {
			continue
		}
		if err := enroll(ctx, b.ID, capwire.ScopeDigest(b)); err != nil && log != nil {
			log.Warn("enroll capability binding failed", "binding", b.ID, "err", err)
		}
	}
}

// buildCapabilityListener returns nil when capabilityServer.listen is unset so unconfigured
// clusters open no extra port.
func buildCapabilityListener(cfg *config.Config, coord *capability.Coordinator, log *slog.Logger) *factoryCapabilityListener {
	if cfg == nil || coord == nil || cfg.CapabilityServer.Listen == "" || cfg.CapabilityServer.TLS == nil {
		return nil
	}
	return &factoryCapabilityListener{
		addr:         cfg.CapabilityServer.Listen,
		tlsCert:      cfg.CapabilityServer.TLS.CertFile,
		tlsKey:       cfg.CapabilityServer.TLS.KeyFile,
		clientCAFile: cfg.CapabilityServer.ClientCAFile,
		handler:      coord.Handler(),
		log:          log,
	}
}

type factoryCapabilityRechecker struct {
	cur     func() *config.Config
	stopped func(context.Context) bool
	proof   func(ctx context.Context, repo string, maintainers []string) (capwire.Proof, error)
	reader  client.Reader
	ns      string
}

func (r *factoryCapabilityRechecker) Recheck(ctx context.Context, g capwire.Grant) (capwire.Binding, error) {
	if r.stopped != nil && r.stopped(ctx) {
		return capwire.Binding{}, capability.ErrUnavailable
	}
	cfg := r.cur()
	if cfg == nil {
		return capwire.Binding{}, capability.ErrDenied
	}
	b, ok := cfg.Capability(g.Scope.BindingID)
	if !ok {
		return capwire.Binding{}, capability.ErrDenied
	}
	rc := cfg.RepositoryFor(g.Scope.Repository)
	if rc == nil {
		return capwire.Binding{}, capability.ErrDenied
	}
	proof, err := r.proof(ctx, g.Scope.Repository, rc.Maintainers)
	if err != nil || proof.Factory != cfg.Factory || !slices.Contains(proof.IDs, b.ID) {
		return capwire.Binding{}, capability.ErrDenied
	}
	if r.reader != nil {
		var task factoryv1.Task
		if err := r.reader.Get(ctx, types.NamespacedName{Namespace: r.ns, Name: g.Scope.Task}, &task); err != nil {
			return capwire.Binding{}, capability.ErrDenied
		}
		if factoryv1.TerminalPhase(task.Status.Phase) || (g.Scope.TaskUID != "" && string(task.UID) != g.Scope.TaskUID) {
			return capwire.Binding{}, capability.ErrDenied
		}
	}
	return b, nil
}

// capabilityRecoverer runs Coordinator.Recover periodically on the elected leader to expire
// past-deadline grants and reconcile uncertain provider operations.
type capabilityRecoverer struct {
	coord *capability.Coordinator
	every time.Duration
	log   *slog.Logger
}

// NeedLeaderElection returns true so only one replica runs the recovery sweep.
func (*capabilityRecoverer) NeedLeaderElection() bool { return true }

// Start runs the recovery sweep on a ticker until ctx is cancelled.
func (r *capabilityRecoverer) Start(ctx context.Context) error {
	every := r.every
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := r.coord.Recover(ctx); err != nil && r.log != nil {
				r.log.Warn("capability recovery sweep failed", "err", err)
			}
		}
	}
}

// wireFactoryCapabilities attaches the capability coordinator, API backend, leader recovery sweep,
// live-publish re-enrollment, and optional mTLS listener when capability bindings or a
// capabilityServer are configured.
func wireFactoryCapabilities(
	ctx context.Context,
	cfg *config.Config,
	live config.Source,
	broker *rooms.Client,
	conns *repoConns,
	reader client.Reader,
	ns string,
	stopped func(context.Context) bool,
	access api.WriteChecker,
	groups policy.Groups,
	apiSrv *api.Server,
	log *slog.Logger,
) []manager.Runnable {
	if cfg == nil || broker == nil || (len(cfg.Capabilities) == 0 && cfg.CapabilityServer.Listen == "") {
		return nil
	}
	pool := newProviderPool(live.Current)
	rechecker := &factoryCapabilityRechecker{
		cur:     live.Current,
		stopped: stopped,
		proof:   conns.ReviewedCapabilities,
		reader:  reader,
		ns:      ns,
	}
	coord := &capability.Coordinator{
		Ledger:      broker,
		Rechecker:   rechecker,
		ProviderFor: pool.For,
		Now:         time.Now,
		Logger:      log,
	}
	enrollConfiguredCapabilities(ctx, cfg, broker.EnrollCapability, log)
	if sub, ok := live.(interface{ Subscribe(func(*config.Config)) }); ok {
		sub.Subscribe(func(next *config.Config) {
			enrollConfiguredCapabilities(ctx, next, broker.EnrollCapability, log)
		})
	}
	var previewKey func() ([]byte, error)
	if cfg.CapabilityServer.PreviewKeyFile != "" {
		previewKey = api.FilePreviewKey(cfg.CapabilityServer.PreviewKeyFile)
	}
	var repoReadable func(ctx context.Context, p authn.Principal, repository string) (bool, error)
	if ga, ok := access.(api.GitHubAccess); ok && ga.Identity != nil && ga.Perms != nil {
		if rc, hasRead := ga.Perms.(interface {
			CanRead(ctx context.Context, repository, login string) (bool, error)
		}); hasRead {
			repoReadable = func(ctx context.Context, p authn.Principal, repository string) (bool, error) {
				if groups.IsAdmin(p) {
					return true, nil
				}
				login, err := ga.Identity.Login(ctx, p.Sub, repository)
				if err != nil {
					return false, err
				}
				if login == "" {
					return false, nil
				}
				return rc.CanRead(ctx, repository, login)
			}
		}
	}
	apiSrv.Capabilities = &api.CapabilityBackend{
		Ledger:        broker,
		Coordinator:   coord,
		ReviewedProof: conns.ReviewedCapabilities,
		RoomOpen: func(ctx context.Context, roomID string) (string, bool, error) {
			var room v1alpha1.Room
			if err := reader.Get(ctx, types.NamespacedName{Namespace: ns, Name: roomID}, &room); err != nil {
				return "", false, err
			}
			open := room.Status.Phase != "Closed" && room.Status.Phase != "Sealed"
			return string(room.UID), open, nil
		},
		RepoReadable: repoReadable,
		PreviewKey:   previewKey,
		Issuer:       func() string { return live.Current().API.HumanIssuer },
	}
	var out []manager.Runnable
	out = append(out, &capabilityRecoverer{coord: coord, every: 30 * time.Second, log: log})
	if ln := buildCapabilityListener(cfg, coord, log); ln != nil {
		out = append(out, ln)
	}
	return out
}
