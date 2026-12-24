// SPDX-License-Identifier: Apache-2.0

// Package app wires the reference capability provider binary over TLS 1.3 mTLS.
package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/tlsreload"
	"github.com/Smana/maku/providers/reference/config"
	"github.com/Smana/maku/providers/reference/diagnostics"
	"github.com/Smana/maku/providers/reference/executor"
	"github.com/Smana/maku/providers/reference/service"
)

// FactoryRedeemer speaks mTLS to the factory's /v1/capabilities/{redeem,renew} endpoints.
type FactoryRedeemer struct {
	Origin string
	Client *http.Client
}

// Redeem reserves one operation online with the factory before invoking cloud APIs.
func (f *FactoryRedeemer) Redeem(ctx context.Context, d capwire.Dispatch) (capwire.Permit, error) {
	return f.callPermit(ctx, "/v1/capabilities/redeem", d)
}

// Renew refreshes an active operation's 30-second lease without extending grant deadline.
func (f *FactoryRedeemer) Renew(ctx context.Context, grantID, operationID string) (capwire.Permit, error) {
	return f.callPermit(ctx, "/v1/capabilities/renew", capwire.RenewRequest{GrantID: grantID, OperationID: operationID})
}

func (f *FactoryRedeemer) callPermit(ctx context.Context, path string, in any) (capwire.Permit, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return capwire.Permit{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(f.Origin, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return capwire.Permit{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.Client.Do(req)
	if err != nil {
		return capwire.Permit{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := httpx.ReadBody(resp.Body, capwire.MaxProviderBodyBytes)
	if err != nil {
		return capwire.Permit{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return capwire.Permit{}, fmt.Errorf("factory returned HTTP %d", resp.StatusCode)
	}
	var out capwire.Permit
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return capwire.Permit{}, err
	}
	return out, nil
}

// Run starts the reference diagnostic provider using PROVIDER_CONFIG (or args[0]).
func Run(ctx context.Context, args []string, out io.Writer) error {
	cfgPath := os.Getenv("PROVIDER_CONFIG")
	if len(args) > 0 && args[0] != "" {
		cfgPath = args[0]
	}
	if cfgPath == "" {
		return errors.New("provider: PROVIDER_CONFIG is required")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8443"
	}
	log := slog.New(slog.NewJSONHandler(out, nil))

	serverTLS, err := tlsreload.Config(cfg.CertFile, cfg.KeyFile, log)
	if err != nil {
		return fmt.Errorf("provider: server tls: %w", err)
	}
	clientCA, err := loadCertPool(cfg.ClientCAFile)
	if err != nil {
		return fmt.Errorf("provider: client ca: %w", err)
	}
	serverTLS.ClientCAs = clientCA
	serverTLS.ClientAuth = tls.RequireAndVerifyClientCert
	if wantPeer := strings.TrimSpace(cfg.FactoryPeer); wantPeer != "" {
		serverTLS.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 || !service.CertMatchesPeer(cs.PeerCertificates[0], wantPeer) {
				return fmt.Errorf("provider: client peer lacks %q", wantPeer)
			}
			return nil
		}
	}

	factoryCA, err := loadCertPool(cfg.FactoryCAFile)
	if err != nil {
		return fmt.Errorf("provider: factory ca: %w", err)
	}
	hc := httpx.New(15*time.Second, factoryCA)
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		return errors.New("provider: unexpected http transport")
	}
	cloned := tr.Clone()
	cloned.TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS13,
		RootCAs:    factoryCA,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			cert, err := tls.LoadX509KeyPair(filepath.Clean(cfg.CertFile), filepath.Clean(cfg.KeyFile))
			if err != nil {
				return nil, err
			}
			return &cert, nil
		},
	}
	hc.Transport = cloned

	awsBackend := &diagnostics.AWSLiveBackend{HTTPClient: httpx.New(15*time.Second, nil)}
	gcpBackend := &diagnostics.GCPLiveBackend{HTTP: httpx.New(15*time.Second, nil)}

	var validationExec service.ValidationExecutor
	if cfg.Validation.Namespace != "" && cfg.Validation.RunnerImage != "" {
		rc, err := rest.InClusterConfig()
		if err != nil {
			return fmt.Errorf("provider: validation k8s in-cluster config: %w", err)
		}
		cs, err := kubernetes.NewForConfig(rc)
		if err != nil {
			return fmt.Errorf("provider: validation k8s client: %w", err)
		}
		validationExec = &executor.Executor{
			Config: cfg,
			Runner: &executor.K8sJobRunner{
				Client:      cs,
				Namespace:   cfg.Validation.Namespace,
				RunnerImage: cfg.Validation.RunnerImage,
			},
			Now: time.Now,
		}
	}

	srv := &service.Server{
		Config:   cfg,
		Redeemer: &FactoryRedeemer{Origin: cfg.FactoryOrigin, Client: hc},
		Executor: &diagnostics.HealthExecutor{
			Targets: cfg,
			AWS:     awsBackend,
			GCP:     gcpBackend,
			Now:     time.Now,
		},
		Logs: &diagnostics.LogsEvaluator{
			Config:  cfg,
			Counter: diagnostics.MultiCloudLogCounter{AWS: awsBackend, GCP: gcpBackend},
			Now:     time.Now,
		},
		Validation: validationExec,
		Logger:     log,
	}

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		TLSConfig:         serverTLS,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      6 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("provider: listen %s: %w", cfg.Listen, err)
	}
	log.Info("capability provider listening", "addr", cfg.Listen, "provider", cfg.ProviderID, "environment", cfg.Environment, "targets", len(cfg.Targets))
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Serve(tls.NewListener(ln, serverTLS))
	}()

	select {
	case <-ctx.Done():
		drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(drainCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func loadCertPool(path string) (*x509.CertPool, error) {
	pemBytes, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("no certificates found in %s", path)
	}
	return pool, nil
}
