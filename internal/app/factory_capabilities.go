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
	"sync"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/factory/capability"
	"github.com/Smana/maku/internal/factory/config"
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
