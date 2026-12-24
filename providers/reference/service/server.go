// SPDX-License-Identifier: Apache-2.0

package service

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/providers/reference/config"
	"github.com/Smana/maku/providers/reference/diagnostics"
)

// Executor runs one redeemed database.health operation within its lease-bounded context.
type Executor interface {
	RunHealth(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error)
}

// LogsExecutor runs one redeemed logs.read operation within its lease-bounded context.
type LogsExecutor interface {
	RunLogs(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error)
}

// ValidationExecutor runs one redeemed isolated infra.plan or integration.test job.
type ValidationExecutor interface {
	RunValidation(ctx context.Context, d capwire.Dispatch) (diagnostics.ExecuteResult, error)
}

// Server serves the provider mTLS HTTP contract: POST /v1/operations, GET /v1/operations/{id},
// and POST /v1/grants/{grantID}/cancel.
type Server struct {
	Config        *config.Config
	Redeemer      Redeemer
	Executor      Executor
	Logs          LogsExecutor
	Validation    ValidationExecutor
	Journal       *Journal
	Evidence      *EvidenceStore
	Now           func() time.Time
	RenewInterval time.Duration
	Logger        *slog.Logger

	mu     sync.Mutex
	active map[string][]context.CancelFunc // grantID -> active operation cancels
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// CertMatchesPeer reports whether cert carries want as an exact URI SAN, DNS SAN, or Subject CN.
func CertMatchesPeer(cert *x509.Certificate, want string) bool {
	if cert == nil || want == "" {
		return false
	}
	for _, u := range cert.URIs {
		if u.String() == want {
			return true
		}
	}
	if slices.Contains(cert.DNSNames, want) {
		return true
	}
	return cert.Subject.CommonName == want
}

// Handler returns the HTTP handler for the provider mTLS listener.
func (s *Server) Handler() http.Handler {
	if s.Journal == nil {
		s.Journal = NewJournal()
	}
	if s.Evidence == nil {
		s.Evidence = NewEvidenceStore(s.now)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/operations", s.handleExecute)
	mux.HandleFunc("GET /v1/operations/{id}", s.handleObserve)
	mux.HandleFunc("POST /v1/grants/{grantID}/cancel", s.handleCancel)
	wantPeer := ""
	if s.Config != nil {
		wantPeer = strings.TrimSpace(s.Config.FactoryPeer)
	}
	if wantPeer == "" {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || !CertMatchesPeer(r.TLS.PeerCertificates[0], wantPeer) {
			http.Error(w, "peer not permitted", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerActive(grantID string, cancel context.CancelFunc) func() {
	s.mu.Lock()
	if s.active == nil {
		s.active = map[string][]context.CancelFunc{}
	}
	s.active[grantID] = append(s.active[grantID], cancel)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.active, grantID)
		s.mu.Unlock()
	}
}

func (s *Server) cancelActive(grantID string) {
	s.mu.Lock()
	cancels := s.active[grantID]
	delete(s.active, grantID)
	s.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, capwire.MaxProviderBodyBytes+1))
	if err != nil || len(raw) > capwire.MaxProviderBodyBytes {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d capwire.Dispatch
	if err := dec.Decode(&d); err != nil {
		http.Error(w, "invalid dispatch", http.StatusBadRequest)
		return
	}
	if d.GrantID == "" || d.OperationID == "" || d.Scope.Target == "" {
		http.Error(w, "missing required dispatch fields", http.StatusBadRequest)
		return
	}
	// Verify local target isolation BEFORE calling the factory or cloud.
	target, err := s.Config.Lookup(d.Scope.Target, d.Scope.Environment, d.MappingDigest)
	if err != nil {
		http.Error(w, "target not permitted", http.StatusForbidden)
		return
	}

	reqDigest := d.ScopeDigest + ":" + d.InputDigest + ":" + d.MappingDigest
	existing, created, err := s.Journal.ReserveOrGet(d.GrantID, d.OperationID, reqDigest)
	if errors.Is(err, ErrDigestMismatch) {
		http.Error(w, "conflicting duplicate operation", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "journal error", http.StatusInternalServerError)
		return
	}
	if !created {
		writeJSON(w, http.StatusOK, existing)
		return
	}

	permit, err := s.Redeemer.Redeem(r.Context(), d)
	if err != nil {
		failed := capwire.Result{OperationID: d.OperationID, State: capwire.OpFailed, Reason: "redeem_denied"}
		s.Journal.SetResult(d.OperationID, failed)
		http.Error(w, "redemption denied", http.StatusForbidden)
		return
	}

	opCtx, opCancel := context.WithCancel(r.Context())
	defer opCancel()
	cleanup := s.registerActive(d.GrantID, opCancel)
	defer cleanup()

	res, runErr := superviseLease(opCtx, s.Redeemer, d.GrantID, d.OperationID, permit, s.RenewInterval, s.now,
		func(ctx context.Context) (capwire.Result, error) {
			if s.Journal.IsGrantCancelled(d.GrantID) || ctx.Err() != nil {
				return capwire.Result{OperationID: d.OperationID, State: capwire.OpCancelled, Reason: "cancelled"}, nil
			}
			var execRes diagnostics.ExecuteResult
			var err error
			switch d.Scope.Operation {
			case capwire.OpDatabaseHealth:
				if s.Executor == nil {
					err = errors.New("database.health executor not configured")
				} else {
					execRes, err = s.Executor.RunHealth(ctx, d)
				}
			case capwire.OpLogsRead:
				if s.Logs == nil {
					err = errors.New("logs.read executor not configured")
				} else {
					execRes, err = s.Logs.RunLogs(ctx, d)
				}
			case capwire.OpInfraPlan, capwire.OpIntegrationTest:
				if s.Validation == nil {
					err = errors.New("validation executor not configured")
				} else {
					execRes, err = s.Validation.RunValidation(ctx, d)
				}
			default:
				err = errors.New("unsupported operation")
			}
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
					return capwire.Result{OperationID: d.OperationID, State: capwire.OpCancelled, Reason: "lease_expired"}, nil
				}
				s.log().Warn("capability diagnostic failed", "op", d.OperationID, "target", d.Scope.Target)
				return capwire.Result{OperationID: d.OperationID, State: capwire.OpFailed, Reason: "provider_error"}, nil
			}
			var evidencePayload any = execRes.RawEvidence
			if len(execRes.RawBlob) > 0 {
				evidencePayload = execRes.RawBlob
			}
			s.Evidence.Put(d.OperationID, evidencePayload, target.EvidenceTTL())
			return capwire.Result{
				OperationID:   d.OperationID,
				State:         capwire.OpCompleted,
				CorrelationID: execRes.CorrelationID,
				Schema:        execRes.Finding.Schema,
				FindingBytes:  execRes.Finding.RawBytes,
				FindingDigest: execRes.Finding.Digest,
			}, nil
		})
	if runErr != nil {
		res = capwire.Result{OperationID: d.OperationID, State: capwire.OpFailed, Reason: "execution_error"}
	}
	s.Journal.SetResult(d.OperationID, res)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleObserve(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, ok := s.Journal.Get(id)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	grantID := r.PathValue("grantID")
	if grantID == "" {
		http.Error(w, "missing grantID", http.StatusBadRequest)
		return
	}
	s.Journal.CancelGrant(grantID)
	s.cancelActive(grantID)
	writeJSON(w, http.StatusOK, map[string]bool{"cancelled": true})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
