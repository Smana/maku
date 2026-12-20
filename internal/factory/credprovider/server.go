// SPDX-License-Identifier: Apache-2.0

package credprovider

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/minter"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/hardening"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/substrateproto/credproviderv1"
)

// Metric result label values (closed set).
const (
	ResultOK            = "ok"
	ResultDenied        = "denied"
	ResultNotLive       = "not_live"
	ResultScopeMismatch = "scope_mismatch"
	ResultError         = "error"
)

const (
	defaultSweepEvery   = 30 * time.Second
	gracefulStopTimeout = 5 * time.Second
)

// TokenMinter is the minimal subset of *minter.Minter required by Server.
type TokenMinter interface {
	Mint(ctx context.Context, repository, role string, enforced []hardening.OutputType) (forge.Token, error)
	Revoke(ctx context.Context, token string) error
}

var _ TokenMinter = (*minter.Minter)(nil)

// Metrics is the minimal metrics hook required by Server.
type Metrics interface {
	CredProviderRequest(ctx context.Context, format, role, result string)
}

// Server serves substrate.credprovider.v1.CredentialProvider over mTLS gRPC
// on every maku-factory replica.
type Server struct {
	credproviderv1.UnimplementedCredentialProviderServer

	Listen           string
	CertFile         string
	KeyFile          string
	ClientCAFile     string
	AllowedSPIFFEIDs []string
	ProviderName     string
	ActorTrustDomain string

	Minter        TokenMinter
	Runs          client.Reader
	Tasks         client.Reader
	Kind          runwatch.Kind
	TaskNamespace string
	Reserved      func(ctx context.Context, id string) (repository, role string, ok bool, err error)
	Enforced      func(repository string) []hardening.OutputType
	// AtespaceFor maps an AgentRun's spec.dataClass to its expected Substrate Atespace.
	// When nil, defaults to "public" -> "maku-public" and "internal" -> "maku-internal".
	AtespaceFor func(dataClass string) (string, bool)
	Table       minter.Table // defaults to minter.Roles
	Metrics     Metrics      // nil counts nothing
	Log         *slog.Logger // nil logs nothing
	Now         func() time.Time
	SweepEvery  time.Duration // defaults to 30s

	cache tokenCache
}

// NeedLeaderElection returns false so every maku-factory replica serves :8083.
func (s *Server) NeedLeaderElection() bool { return false }

func (s *Server) log() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return s.Log
}

func (s *Server) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Server) table() minter.Table {
	if s.Table != nil {
		return s.Table
	}
	if m, ok := s.Minter.(*minter.Minter); ok && m.Table != nil {
		return m.Table
	}
	return minter.Roles
}

func (s *Server) atespaceFor(dataClass string) (string, bool) {
	if s.AtespaceFor != nil {
		return s.AtespaceFor(dataClass)
	}
	switch dataClass {
	case "public":
		return "maku-public", true
	case "internal":
		return "maku-internal", true
	default:
		return "", false
	}
}

func (s *Server) record(ctx context.Context, format, role, result string) {
	if s.Metrics != nil {
		s.Metrics.CredProviderRequest(ctx, format, role, result)
	}
}

// FetchSecret validates the request, checks the AgentRun's liveness, Atespace,
// binding, and AnnForgeAPI, and returns a cached or freshly minted GitHub token.
func (s *Server) FetchSecret(ctx context.Context, req *credproviderv1.FetchSecretRequest) (*credproviderv1.FetchSecretResponse, error) {
	parsed, err := parseRequest(req.GetUri(), req.GetActorSpiffeId(), s.ProviderName, s.ActorTrustDomain, s.Kind.NamePrefix)
	if err != nil {
		fmtLabel := formatFromURI(req.GetUri(), s.ProviderName)
		if errors.Is(err, ErrRunMismatch) {
			s.record(ctx, fmtLabel, "unknown", ResultScopeMismatch)
			return nil, status.Error(codes.PermissionDenied, "actor SPIFFE ID does not match credential URI")
		}
		s.record(ctx, fmtLabel, "unknown", ResultDenied)
		return nil, status.Error(codes.PermissionDenied, "invalid credential request")
	}

	claim, err := s.getClaim(ctx, parsed.RunID)
	if err != nil {
		if apierrors.IsNotFound(err) {
			s.cache.revokeRun(ctx, parsed.RunID, s.Minter)
			s.record(ctx, parsed.Format, "unknown", ResultNotLive)
			return nil, status.Error(codes.PermissionDenied, "run not found")
		}
		s.record(ctx, parsed.Format, "unknown", ResultError)
		s.log().Warn("credprovider: get AgentRun failed", "runID", parsed.RunID, "error", err.Error())
		return nil, status.Error(codes.Internal, "run lookup failed")
	}

	run, ok := runs.FromUnstructured(s.Kind, claim)
	if !ok {
		s.record(ctx, parsed.Format, "unknown", ResultNotLive)
		return nil, status.Error(codes.PermissionDenied, "invalid run")
	}

	if run.Revoked != "" {
		s.cache.revokeRun(ctx, parsed.RunID, s.Minter)
		s.record(ctx, parsed.Format, run.Role, ResultDenied)
		return nil, status.Error(codes.PermissionDenied, "run revoked")
	}
	if runs.Terminal(run.Phase) || run.Deleting {
		s.cache.revokeRun(ctx, parsed.RunID, s.Minter)
		s.record(ctx, parsed.Format, run.Role, ResultNotLive)
		return nil, status.Error(codes.PermissionDenied, "run not live")
	}

	dataClass, _, _ := unstructured.NestedString(claim.Object, "spec", "dataClass")
	wantAtespace, ok := s.atespaceFor(dataClass)
	if !ok || wantAtespace != parsed.Atespace {
		s.record(ctx, parsed.Format, run.Role, ResultScopeMismatch)
		return nil, status.Error(codes.PermissionDenied, "atespace does not match run dataClass")
	}

	if parsed.Format == FormatBearer && claim.GetAnnotations()[runs.AnnForgeAPI] == "deny" {
		s.record(ctx, parsed.Format, run.Role, ResultDenied)
		return nil, status.Error(codes.PermissionDenied, "forge API denied for run")
	}

	if !s.bound(ctx, run) {
		s.record(ctx, parsed.Format, run.Role, ResultDenied)
		return nil, status.Error(codes.PermissionDenied, "run not bound")
	}

	if s.Minter == nil {
		s.record(ctx, parsed.Format, run.Role, ResultError)
		return nil, status.Error(codes.Internal, "minter not configured")
	}

	enforced := s.enforced(claim, run.Repository)
	tok, err := s.cache.getOrMint(ctx, parsed.RunID, s.now(), func(ctx context.Context) (forge.Token, error) {
		return s.Minter.Mint(ctx, run.Repository, run.Role, enforced)
	})
	if err != nil {
		s.record(ctx, parsed.Format, run.Role, ResultError)
		s.log().Warn("credprovider: mint failed", "runID", parsed.RunID, "role", run.Role, "result", minter.Result(err))
		return nil, status.Error(codes.Internal, "token mint failed")
	}

	var opaque []byte
	switch parsed.Format {
	case FormatBearer:
		opaque = []byte(tok)
	case FormatGitBasic:
		opaque = []byte(base64.StdEncoding.EncodeToString([]byte("x-access-token:" + tok)))
	default:
		s.record(ctx, parsed.Format, run.Role, ResultDenied)
		return nil, status.Error(codes.PermissionDenied, "unsupported format")
	}

	s.record(ctx, parsed.Format, run.Role, ResultOK)
	return &credproviderv1.FetchSecretResponse{OpaqueBytes: opaque}, nil
}

// Sweep evicts and revokes cached tokens whose AgentRun is missing, terminal,
// deleting, or revoked.
func (s *Server) Sweep(ctx context.Context) {
	for _, runID := range s.cache.runIDs() {
		claim, err := s.getClaim(ctx, runID)
		if err != nil {
			if apierrors.IsNotFound(err) {
				s.cache.revokeRun(ctx, runID, s.Minter)
			}
			continue
		}
		run, ok := runs.FromUnstructured(s.Kind, claim)
		if !ok || runs.Terminal(run.Phase) || run.Deleting || run.Revoked != "" {
			s.cache.revokeRun(ctx, runID, s.Minter)
		}
	}
}

// Start runs the mTLS gRPC server and background revocation sweep until ctx ends.
func (s *Server) Start(ctx context.Context) error {
	tlsCfg, err := buildTLSConfig(s.CertFile, s.KeyFile, s.ClientCAFile, s.AllowedSPIFFEIDs, s.log())
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.Listen)
	if err != nil {
		return fmt.Errorf("credprovider: listen %s: %w", s.Listen, err)
	}
	return s.serve(ctx, ln, tlsCfg)
}

func (s *Server) serve(ctx context.Context, ln net.Listener, tlsCfg *tls.Config) error {
	gs := grpc.NewServer(grpc.Creds(credentials.NewTLS(tlsCfg)))
	credproviderv1.RegisterCredentialProviderServer(gs, s)

	every := s.SweepEvery
	if every <= 0 {
		every = defaultSweepEvery
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tk := time.NewTicker(every)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				s.Sweep(ctx)
			}
		}
	}()

	serveErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		serveErr <- gs.Serve(ln)
	}()

	s.log().Info("credprovider: listening", "addr", ln.Addr().String())

	var outErr error
	select {
	case err := <-serveErr:
		outErr = err
	case <-ctx.Done():
		stopped := make(chan struct{})
		go func() {
			gs.GracefulStop()
			close(stopped)
		}()
		timer := time.NewTimer(gracefulStopTimeout)
		select {
		case <-stopped:
			timer.Stop()
		case <-timer.C:
			gs.Stop()
			<-stopped
		}
		<-serveErr
	}

	wg.Wait()
	return outErr
}

func (s *Server) getClaim(ctx context.Context, runID string) (*unstructured.Unstructured, error) {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(s.Kind.GVK())
	err := s.Runs.Get(ctx, types.NamespacedName{Namespace: s.Kind.Namespace, Name: s.Kind.ClaimName(runID)}, u)
	return u, err
}

func (s *Server) bound(ctx context.Context, run runs.Run) bool {
	if _, err := s.table().For(run.Role, nil); err != nil || run.Role == minter.Publisher {
		return false
	}
	if run.TaskID != "" {
		if s.Tasks == nil {
			return false
		}
		task := &factoryv1.Task{}
		if err := s.Tasks.Get(ctx, types.NamespacedName{Namespace: s.TaskNamespace, Name: run.TaskID}, task); err != nil ||
			factoryv1.TerminalPhase(task.Status.Phase) {
			return false
		}
		return strings.EqualFold(task.Spec.Repository, run.Repository)
	}
	if run.RequestHash == "" || s.Reserved == nil {
		return false
	}
	repo, role, ok, err := s.Reserved(ctx, run.ID)
	if err != nil || !ok || repo == "" || role == "" {
		return false
	}
	return strings.EqualFold(repo, run.Repository) && role == run.Role
}

func (s *Server) enforced(claim *unstructured.Unstructured, repo string) []hardening.OutputType {
	ann, ok := claim.GetAnnotations()[runwatch.SafeOutputsAnnotation]
	if !ok && s.Enforced != nil {
		return s.Enforced(repo)
	}
	var out []hardening.OutputType
	for _, v := range strings.Split(ann, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, hardening.OutputType(v))
		}
	}
	return out
}
