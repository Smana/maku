// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/Smana/maku/internal/substrateproto/ateapiv1"
)

const (
	defaultCallTimeout = 30 * time.Second
	certRetryBackoff   = time.Second
)

// ClientConfig configures an mTLS gRPC Client for ate-api-server.
type ClientConfig struct {
	// Endpoint is the gRPC target (e.g. "dns:///api.ate-system.svc:443").
	Endpoint string
	// CAFile is the PEM root CA bundle verifying ate-api-server.
	CAFile string
	// ClientCertFile is the PEM client certificate (or combined cert+key bundle from PodCertificateRequest).
	ClientCertFile string
	// ClientKeyFile is the PEM client private key; when empty, ClientCertFile is read as a combined bundle.
	ClientKeyFile string
	// ServerName optionally overrides the TLS server name for verification.
	ServerName string
	// CallTimeout bounds individual RPCs when the caller's context has no deadline. Defaults to 30s.
	CallTimeout time.Duration
	// Log receives certificate-reload diagnostics. A nil logger discards.
	Log *slog.Logger
	// Now overrides time.Now for reload retry backoff in tests.
	Now func() time.Time
	// DialOptions appends extra gRPC dial options (e.g. custom dialers in tests).
	DialOptions []grpc.DialOption
}

// Client is an mTLS gRPC wrapper around ateapiv1.ControlClient with live client-certificate
// reload and typed sentinel error mapping.
type Client struct {
	conn        *grpc.ClientConn
	ctl         ateapiv1.ControlClient
	callTimeout time.Duration
}

// NewClient validates cfg, loads the Substrate CA and initial client certificate, and
// constructs a TLS 1.3 mTLS gRPC client.
func NewClient(cfg ClientConfig) (*Client, error) {
	if cfg.Endpoint == "" {
		return nil, errors.New("substrate client: endpoint is required")
	}
	tlsCfg, err := buildClientTLS(cfg.CAFile, cfg.ClientCertFile, cfg.ClientKeyFile, cfg.ServerName, cfg.Log, cfg.Now)
	if err != nil {
		return nil, fmt.Errorf("substrate client: %w", err)
	}
	opts := make([]grpc.DialOption, 0, len(cfg.DialOptions)+1)
	opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	opts = append(opts, cfg.DialOptions...)
	conn, err := grpc.NewClient(cfg.Endpoint, opts...)
	if err != nil {
		return nil, fmt.Errorf("substrate client: dial %q: %w", cfg.Endpoint, err)
	}
	timeout := cfg.CallTimeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	return &Client{
		conn:        conn,
		ctl:         ateapiv1.NewControlClient(conn),
		callTimeout: timeout,
	}, nil
}

// Close closes the underlying gRPC connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *Client) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.callTimeout)
}

// GetAtespace retrieves a Substrate Atespace by name.
func (c *Client) GetAtespace(ctx context.Context, req *ateapiv1.GetAtespaceRequest) (*ateapiv1.Atespace, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.GetAtespace(ctx, req)
	return resp, mapGRPCError("GetAtespace", err)
}

// ListWorkers lists registered Substrate workers.
func (c *Client) ListWorkers(ctx context.Context, req *ateapiv1.ListWorkersRequest) (*ateapiv1.ListWorkersResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.ListWorkers(ctx, req)
	return resp, mapGRPCError("ListWorkers", err)
}

// CreateActorTemplate creates an immutable ActorTemplate in an Atespace.
func (c *Client) CreateActorTemplate(ctx context.Context, req *ateapiv1.CreateActorTemplateRequest) (*ateapiv1.ActorTemplate, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.CreateActorTemplate(ctx, req)
	return resp, mapGRPCError("CreateActorTemplate", err)
}

// GetActorTemplate retrieves an ActorTemplate by Atespace and name.
func (c *Client) GetActorTemplate(ctx context.Context, req *ateapiv1.GetActorTemplateRequest) (*ateapiv1.ActorTemplate, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.GetActorTemplate(ctx, req)
	return resp, mapGRPCError("GetActorTemplate", err)
}

// ListActorTemplates lists ActorTemplates in an Atespace (or all Atespaces when empty).
func (c *Client) ListActorTemplates(ctx context.Context, req *ateapiv1.ListActorTemplatesRequest) (*ateapiv1.ListActorTemplatesResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.ListActorTemplates(ctx, req)
	return resp, mapGRPCError("ListActorTemplates", err)
}

// CreateActor creates a new Actor from an ActorTemplate (and optional sourceTag).
func (c *Client) CreateActor(ctx context.Context, req *ateapiv1.CreateActorRequest) (*ateapiv1.Actor, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.CreateActor(ctx, req)
	return resp, mapGRPCError("CreateActor", err)
}

// GetActor retrieves an Actor by Atespace and name.
func (c *Client) GetActor(ctx context.Context, req *ateapiv1.GetActorRequest) (*ateapiv1.Actor, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.GetActor(ctx, req)
	return resp, mapGRPCError("GetActor", err)
}

// ListActors lists Actors in an Atespace (or all Atespaces when empty).
func (c *Client) ListActors(ctx context.Context, req *ateapiv1.ListActorsRequest) (*ateapiv1.ListActorsResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.ListActors(ctx, req)
	return resp, mapGRPCError("ListActors", err)
}

// ResumeActor activates a suspended Actor on an eligible worker.
func (c *Client) ResumeActor(ctx context.Context, req *ateapiv1.ResumeActorRequest) (*ateapiv1.ResumeActorResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.ResumeActor(ctx, req)
	return resp, mapGRPCError("ResumeActor", err)
}

// SuspendActor checkpoints a running Actor to a snapshot and releases its worker.
func (c *Client) SuspendActor(ctx context.Context, req *ateapiv1.SuspendActorRequest) (*ateapiv1.SuspendActorResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.SuspendActor(ctx, req)
	return resp, mapGRPCError("SuspendActor", err)
}

// DeleteActor terminates and deletes an Actor.
func (c *Client) DeleteActor(ctx context.Context, req *ateapiv1.DeleteActorRequest) (*ateapiv1.Actor, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.DeleteActor(ctx, req)
	return resp, mapGRPCError("DeleteActor", err)
}

// GetActorEgressPolicy retrieves an Actor's singleton EgressPolicy.
func (c *Client) GetActorEgressPolicy(ctx context.Context, req *ateapiv1.GetActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.GetActorEgressPolicy(ctx, req)
	return resp, mapGRPCError("GetActorEgressPolicy", err)
}

// CreateActorEgressPolicy creates an Actor's singleton EgressPolicy.
func (c *Client) CreateActorEgressPolicy(ctx context.Context, req *ateapiv1.CreateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.CreateActorEgressPolicy(ctx, req)
	return resp, mapGRPCError("CreateActorEgressPolicy", err)
}

// UpdateActorEgressPolicy replaces an Actor's singleton EgressPolicy.
func (c *Client) UpdateActorEgressPolicy(ctx context.Context, req *ateapiv1.UpdateActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.UpdateActorEgressPolicy(ctx, req)
	return resp, mapGRPCError("UpdateActorEgressPolicy", err)
}

// DeleteActorEgressPolicy deletes an Actor's singleton EgressPolicy.
func (c *Client) DeleteActorEgressPolicy(ctx context.Context, req *ateapiv1.DeleteActorEgressPolicyRequest) (*ateapiv1.EgressPolicy, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.DeleteActorEgressPolicy(ctx, req)
	return resp, mapGRPCError("DeleteActorEgressPolicy", err)
}

// CreateTag creates a snapshot Tag copying a suspended Actor's external snapshot.
func (c *Client) CreateTag(ctx context.Context, req *ateapiv1.CreateTagRequest) (*ateapiv1.Tag, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.CreateTag(ctx, req)
	return resp, mapGRPCError("CreateTag", err)
}

// GetTag retrieves a Tag by Atespace and name.
func (c *Client) GetTag(ctx context.Context, req *ateapiv1.GetTagRequest) (*ateapiv1.Tag, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.GetTag(ctx, req)
	return resp, mapGRPCError("GetTag", err)
}

// ListTags lists Tags in an Atespace (or all Atespaces when empty).
func (c *Client) ListTags(ctx context.Context, req *ateapiv1.ListTagsRequest) (*ateapiv1.ListTagsResponse, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.ListTags(ctx, req)
	return resp, mapGRPCError("ListTags", err)
}

// DeleteTag deletes a Tag and its owned external snapshot.
func (c *Client) DeleteTag(ctx context.Context, req *ateapiv1.DeleteTagRequest) (*ateapiv1.Tag, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	resp, err := c.ctl.DeleteTag(ctx, req)
	return resp, mapGRPCError("DeleteTag", err)
}

// buildClientTLS constructs a TLS 1.3 client config backed by caFile and a live-reloading
// client key pair (supporting both split cert/key files and combined PEM bundles).
func buildClientTLS(caFile, certFile, keyFile, serverName string, log *slog.Logger, now func() time.Time) (*tls.Config, error) {
	if caFile == "" {
		return nil, errors.New("caFile is required")
	}
	if certFile == "" {
		return nil, errors.New("clientCertFile is required")
	}
	caPEM, err := os.ReadFile(filepath.Clean(caFile))
	if err != nil {
		return nil, fmt.Errorf("read CA %q: %w", caFile, err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("CA %q contains no valid PEM certificates", caFile)
	}
	if keyFile == "" {
		keyFile = certFile
	}
	reloader, err := newClientCertReloader(certFile, keyFile, log, now)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:           tls.VersionTLS13,
		RootCAs:              roots,
		ServerName:           serverName,
		GetClientCertificate: reloader.get,
	}, nil
}

type certStamp struct {
	mod  time.Time
	size int64
}

type clientCertReloader struct {
	certFile, keyFile string
	log               *slog.Logger
	now               func() time.Time

	cert atomic.Pointer[tls.Certificate]
	seen atomic.Pointer[[2]certStamp]

	mu       sync.Mutex
	failedAt time.Time
	failedSt [2]certStamp
}

func newClientCertReloader(certFile, keyFile string, log *slog.Logger, now func() time.Time) (*clientCertReloader, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if now == nil {
		now = time.Now
	}
	r := &clientCertReloader{
		certFile: filepath.Clean(certFile),
		keyFile:  filepath.Clean(keyFile),
		log:      log,
		now:      now,
	}
	stamp, err := r.stat()
	if err != nil {
		return nil, fmt.Errorf("stat client cert: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return nil, fmt.Errorf("load client cert: %w", err)
	}
	r.cert.Store(&cert)
	r.seen.Store(&stamp)
	return r, nil
}

func (r *clientCertReloader) stat() ([2]certStamp, error) {
	var out [2]certStamp
	for i, f := range []string{r.certFile, r.keyFile} {
		fi, err := os.Stat(f)
		if err != nil {
			return out, err
		}
		out[i] = certStamp{mod: fi.ModTime(), size: fi.Size()}
	}
	return out, nil
}

func (r *clientCertReloader) get(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	stamp, err := r.stat()
	if err != nil || stamp == *r.seen.Load() {
		return r.cert.Load(), nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stamp == *r.seen.Load() {
		return r.cert.Load(), nil
	}
	now := r.now()
	if stamp == r.failedSt && now.Sub(r.failedAt) < certRetryBackoff {
		return r.cert.Load(), nil
	}
	cert, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		r.failedSt, r.failedAt = stamp, now
		r.log.Error("renewed substrate client cert failed to load; keeping previous", "cert", r.certFile, "err", err)
		return r.cert.Load(), nil
	}
	r.seen.Store(&stamp)
	r.failedSt, r.failedAt = [2]certStamp{}, time.Time{}
	r.cert.Store(&cert)
	r.log.Info("reloaded substrate client cert", "cert", r.certFile)
	return &cert, nil
}
