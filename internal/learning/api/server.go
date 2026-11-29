// SPDX-License-Identifier: Apache-2.0

// Package api serves maku-learning's authenticated internal HTTP API (:8083).
// It serves episode ingestion, sanitized evidence views, snapshot-bound recall, previous-hash
// rollbacks, and digests — never candidate creation, evaluation insertion, or forward promotion
// (spec amendment A3).
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

// MaxRequestBodyBytes caps every JSON request body on the learning API.
const MaxRequestBodyBytes = 256 << 10 // 256 KiB

// Caller represents an authenticated internal caller (factory, broker, reflect, or evaluate).
type Caller struct {
	Principal string
	Role      string // "factory", "broker", "reflect", "evaluate", "human_proxy"
	Sponsored bool
}

// Authenticator verifies an incoming request's bearer credential and returns its Caller.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Caller, error)
}

// HealthChecker verifies database role and schema readiness on /readyz.
type HealthChecker interface {
	Recheck(ctx context.Context) error
	SchemaCurrent(ctx context.Context) error
}

// EpisodeStore is the minimal store interface the episodes handler calls.
type EpisodeStore interface {
	InsertEpisode(ctx context.Context, repository string, ep store.LearningEpisode) (bool, error)
	ListEpisodes(ctx context.Context, repository string, limit int) ([]store.LearningEpisode, error)
}

// RollbackStore is the minimal store interface the rollback route calls (bound by PG trigger).
type RollbackStore interface {
	RollbackVariant(ctx context.Context, repository, scopeKey string, dispute store.LearningDispute, reasonCode string) (store.LearningVariant, error)
}

// Server wires bounded HTTP handlers for maku-learning api.
type Server struct {
	log       *slog.Logger
	auth      Authenticator
	health    HealthChecker
	episodes  EpisodeStore
	rollbacks RollbackStore
	redactor  *redact.Redactor
	mux       *http.ServeMux
	now       func() time.Time
}

// Options configures a learning API Server.
type Options struct {
	Logger        *slog.Logger
	Authenticator Authenticator
	Health        HealthChecker
	Episodes      EpisodeStore
	Rollbacks     RollbackStore
	Redactor      *redact.Redactor
	Now           func() time.Time
}

// NewServer constructs a learning API Server with bounded handlers and closed error responses.
func NewServer(opts Options) *Server {
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	s := &Server{
		log:       log,
		auth:      opts.Authenticator,
		health:    opts.Health,
		episodes:  opts.Episodes,
		rollbacks: opts.Rollbacks,
		redactor:  opts.Redactor,
		mux:       http.NewServeMux(),
		now:       now,
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("POST /v1/learning/episodes", s.requireAuth(s.handlePostEpisode, "factory", "broker"))
	s.mux.HandleFunc("POST /v1/learning/rollbacks", s.requireAuth(s.handlePostRollback, "broker", "human_proxy"))
	return s
}

// Handle registers an additional authenticated route on the server's mux (used by later stages
// such as evidence views, recall, and digests).
func (s *Server) Handle(pattern string, handler func(http.ResponseWriter, *http.Request, Caller), allowedRoles ...string) {
	s.mux.HandleFunc(pattern, s.requireAuth(handler, allowedRoles...))
}

// Handler returns the http.Handler for the learning API.
func (s *Server) Handler() http.Handler { return s.mux }

// NewHTTPServer wraps s.Handler() in an http.Server with all required bounds set.
func (s *Server) NewHTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.health != nil {
		if err := s.health.Recheck(r.Context()); err != nil {
			s.log.Warn("readyz database check failed", "err", err)
			writeError(w, http.StatusServiceUnavailable, "database_unready")
			return
		}
		if err := s.health.SchemaCurrent(r.Context()); err != nil {
			s.log.Warn("readyz schema check failed", "err", err)
			writeError(w, http.StatusServiceUnavailable, "schema_unready")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, Caller), allowedRoles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			writeError(w, http.StatusUnauthorized, "auth_unconfigured")
			return
		}
		caller, err := s.auth.Authenticate(r.Context(), r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if caller.Sponsored {
			// Sponsored principals are refused on internal learning routes (design.md, A16).
			writeError(w, http.StatusForbidden, "sponsored_refused")
			return
		}
		if len(allowedRoles) > 0 {
			ok := false
			for _, role := range allowedRoles {
				if caller.Role == role {
					ok = true
					break
				}
			}
			if !ok {
				writeError(w, http.StatusForbidden, "forbidden_role")
				return
			}
		}
		next(w, r, caller)
	}
}

type rollbackRequest struct {
	Repository      string `json:"repository"`
	ScopeKey        string `json:"scopeKey"`
	DisputeID       string `json:"disputeID"`
	TargetID        string `json:"targetID"`
	ActorSubject    string `json:"actorSubject"`
	ReasonCode      string `json:"reasonCode"`
	SanitizedReason string `json:"sanitizedReason,omitempty"`
}

func (s *Server) handlePostRollback(w http.ResponseWriter, r *http.Request, _ Caller) {
	if s.rollbacks == nil {
		writeError(w, http.StatusNotImplemented, "rollback_unconfigured")
		return
	}
	var req rollbackRequest
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if req.Repository == "" || req.ScopeKey == "" || req.DisputeID == "" || req.ActorSubject == "" || req.ReasonCode == "" {
		writeError(w, http.StatusBadRequest, "missing_required_fields")
		return
	}
	if s.redactor != nil && req.SanitizedReason != "" {
		req.SanitizedReason, _ = s.redactor.String(req.SanitizedReason)
	}
	target := req.TargetID
	if target == "" {
		target = req.ScopeKey
	}
	v, err := s.rollbacks.RollbackVariant(r.Context(), req.Repository, req.ScopeKey, store.LearningDispute{
		ID:              req.DisputeID,
		Scope:           "adaptation",
		TargetID:        target,
		ActorSubject:    req.ActorSubject,
		SanitizedReason: req.SanitizedReason,
	}, req.ReasonCode)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrLearningNotFound):
			writeError(w, http.StatusNotFound, "variant_not_found")
		case errors.Is(err, store.ErrBaseMismatch):
			writeError(w, http.StatusConflict, "no_previous_variant")
		default:
			writeError(w, http.StatusInternalServerError, "rollback_failed")
		}
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// decodeStrictJSON enforces MaxRequestBodyBytes and DisallowUnknownFields without echoing input.
func decodeStrictJSON(r *http.Request, dst any) error {
	body, err := httpx.ReadBody(r.Body, MaxRequestBodyBytes)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing json content")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError returns only a closed error code; it never echoes request payload text.
func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

// FileTokenAuthenticator verifies a bearer token read at use from a mounted secret file,
// mapping it to a fixed Caller role (used by local/demo/test wiring).
type FileTokenAuthenticator struct {
	TokenFile string
	Role      string
	Principal string
}

// Authenticate verifies Authorization: Bearer <token> against the current contents of TokenFile.
func (a FileTokenAuthenticator) Authenticate(_ context.Context, r *http.Request) (Caller, error) {
	hdr := r.Header.Get("Authorization")
	if !strings.HasPrefix(hdr, "Bearer ") {
		return Caller{}, errors.New("missing bearer token")
	}
	got := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
	wantBytes, err := os.ReadFile(a.TokenFile)
	if err != nil {
		return Caller{}, err
	}
	want := strings.TrimSpace(string(wantBytes))
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return Caller{}, errors.New("invalid token")
	}
	return Caller{Principal: a.Principal, Role: a.Role}, nil
}
