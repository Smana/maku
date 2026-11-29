// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Smana/maku/internal/learning/recall"
	"github.com/Smana/maku/internal/store"
)

// RecallStore is the consumer-side store subset required by the recall API endpoints.
type RecallStore interface {
	ListClaims(ctx context.Context, repository, status string, limit int) ([]store.LearningClaim, error)
	GetVariant(ctx context.Context, repository, scopeKey string) (store.LearningVariant, error)
	RecordRetrieval(ctx context.Context, repository string, r store.LearningRetrieval) error
}

// CompileRecallRequest is the body of POST /v1/learning/recall:compile.
type CompileRecallRequest struct {
	RunID               string   `json:"runID"`
	TaskID              string   `json:"taskID,omitempty"`
	Repository          string   `json:"repository"`
	DataClass           string   `json:"dataClass"`
	Role                string   `json:"role"`
	Stage               string   `json:"stage,omitempty"`
	TaskClass           string   `json:"taskClass,omitempty"`
	OwnerSubject        string   `json:"ownerSubject,omitempty"`
	Paths               []string `json:"paths,omitempty"`
	Symbols             []string `json:"symbols,omitempty"`
	ValidityEpoch       string   `json:"validityEpoch,omitempty"`
	ExperimentPolicySHA string   `json:"experimentPolicySHA,omitempty"`
	WithoutRecall       bool     `json:"withoutRecall,omitempty"`
}

// ResolveRecallRequest is the body of POST /v1/learning/recall:resolve.
type ResolveRecallRequest struct {
	Manifest     recall.Manifest `json:"manifest"`
	Stage        string          `json:"stage"`
	ChangedPaths []string        `json:"changedPaths,omitempty"`
}

// ResolveRecallResponse is the response of POST /v1/learning/recall:resolve.
type ResolveRecallResponse struct {
	RecallSnapshotSHA string             `json:"recallSnapshotSHA"`
	Hints             []recall.StageHint `json:"hints"`
}

// SearchRecallRequest is the body of POST /v1/learning/recall:search.
type SearchRecallRequest struct {
	Manifest recall.Manifest `json:"manifest"`
	Query    string          `json:"query"`
	Limit    int             `json:"limit,omitempty"`
}

// RegisterRecallRoutes attaches recall:compile, recall:resolve, and recall:search to s.
func (s *Server) RegisterRecallRoutes(rs RecallStore) {
	s.Handle("POST /v1/learning/recall:compile", s.makeCompileHandler(rs), "factory")
	s.Handle("POST /v1/learning/recall:resolve", s.makeResolveHandler(rs), "broker")
	s.Handle("POST /v1/learning/recall:search", s.makeSearchHandler(rs), "broker")
}

func (s *Server) makeCompileHandler(rs RecallStore) func(http.ResponseWriter, *http.Request, Caller) {
	return func(w http.ResponseWriter, r *http.Request, _ Caller) {
		if rs == nil {
			writeError(w, http.StatusNotImplemented, "recall_unconfigured")
			return
		}
		var req CompileRecallRequest
		if err := decodeStrictJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if req.Repository == "" || (req.DataClass != "public" && req.DataClass != "internal") {
			writeError(w, http.StatusBadRequest, "invalid_compile_scope")
			return
		}
		claims, err := rs.ListClaims(r.Context(), req.Repository, "active", 500)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "claims_read_failed")
			return
		}
		variantSHA := recall.BuiltInBaselineSHA
		scopeKey := req.Repository + "|" + req.TaskClass + "|" + req.Role
		if v, err := rs.GetVariant(r.Context(), req.Repository, scopeKey); err == nil && v.CurrentSHA != "" {
			variantSHA = v.CurrentSHA
		}
		res := recall.Compile(recall.CompileInput{
			Repository:          req.Repository,
			DataClass:           req.DataClass,
			Role:                req.Role,
			TaskClass:           req.TaskClass,
			OwnerSubject:        req.OwnerSubject,
			Paths:               req.Paths,
			Symbols:             req.Symbols,
			ValidityEpoch:       req.ValidityEpoch,
			StableVariantSHA:    variantSHA,
			ExperimentPolicySHA: req.ExperimentPolicySHA,
			WithoutRecall:       req.WithoutRecall,
			Now:                 s.now(),
		}, claims)

		selected := make([]string, 0, len(res.Manifest.Entries))
		for _, e := range res.Manifest.Entries {
			selected = append(selected, e.LessonID)
		}
		stage := req.Stage
		if stage == "" {
			stage = "implement"
		}
		if req.RunID != "" {
			_ = rs.RecordRetrieval(r.Context(), req.Repository, store.LearningRetrieval{
				ID:               "ret_" + req.RunID + "_" + stage,
				Repository:       req.Repository,
				RunID:            req.RunID,
				TaskID:           req.TaskID,
				Stage:            stage,
				ManifestSHA:      res.Manifest.RecallSnapshotSHA,
				VariantSHA:       res.Manifest.StableVariantSHA,
				PolicyHash:       req.ExperimentPolicySHA,
				Outcome:          res.Outcome,
				AbstentionReason: res.Manifest.AbstentionReason,
				CandidateCount:   res.CandidatesSeen,
				SelectedIDs:      selected,
				CreatedAt:        s.now().UTC(),
			})
		}
		writeJSON(w, http.StatusOK, res.Manifest)
	}
}

func (s *Server) makeResolveHandler(rs RecallStore) func(http.ResponseWriter, *http.Request, Caller) {
	return func(w http.ResponseWriter, r *http.Request, _ Caller) {
		if rs == nil {
			writeError(w, http.StatusNotImplemented, "recall_unconfigured")
			return
		}
		var req ResolveRecallRequest
		if err := decodeStrictJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if req.Manifest.Repository == "" || req.Manifest.RecallSnapshotSHA == "" {
			writeError(w, http.StatusBadRequest, "manifest_sha_required")
			return
		}
		if recall.SnapshotDigest(req.Manifest) != req.Manifest.RecallSnapshotSHA {
			writeError(w, http.StatusBadRequest, "manifest_sha_mismatch")
			return
		}
		claims, err := rs.ListClaims(r.Context(), req.Manifest.Repository, "active", 500)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "claims_read_failed")
			return
		}
		byID := make(map[string]store.LearningClaim, len(claims))
		for _, c := range claims {
			byID[c.ID] = c
		}
		hints := recall.ResolveStage(recall.ResolveInput{
			Manifest:     req.Manifest,
			Stage:        req.Stage,
			ChangedPaths: req.ChangedPaths,
		}, byID)
		if hints == nil {
			hints = []recall.StageHint{}
		}
		writeJSON(w, http.StatusOK, ResolveRecallResponse{
			RecallSnapshotSHA: req.Manifest.RecallSnapshotSHA,
			Hints:             hints,
		})
	}
}

func (s *Server) makeSearchHandler(rs RecallStore) func(http.ResponseWriter, *http.Request, Caller) {
	return func(w http.ResponseWriter, r *http.Request, _ Caller) {
		if rs == nil {
			writeError(w, http.StatusNotImplemented, "recall_unconfigured")
			return
		}
		var req SearchRecallRequest
		if err := decodeStrictJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if req.Manifest.Repository == "" || req.Manifest.RecallSnapshotSHA == "" {
			writeError(w, http.StatusBadRequest, "manifest_sha_required")
			return
		}
		if recall.SnapshotDigest(req.Manifest) != req.Manifest.RecallSnapshotSHA {
			writeError(w, http.StatusBadRequest, "manifest_sha_mismatch")
			return
		}
		claims, err := rs.ListClaims(r.Context(), req.Manifest.Repository, "active", 500)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "claims_read_failed")
			return
		}
		byID := make(map[string]store.LearningClaim, len(claims))
		for _, c := range claims {
			byID[c.ID] = c
		}
		hints := recall.SearchSnapshot(req.Manifest, req.Query, req.Limit, nil, byID)
		if hints == nil {
			hints = []recall.StageHint{}
		}
		writeJSON(w, http.StatusOK, ResolveRecallResponse{
			RecallSnapshotSHA: req.Manifest.RecallSnapshotSHA,
			Hints:             hints,
		})
	}
}

// CompileTimeout is the default deadline used by callers compiling a recall manifest.
const CompileTimeout = 3 * time.Second
