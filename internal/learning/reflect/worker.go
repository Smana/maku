// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/store"
)

// BatchRequest invokes salience-filtered reflection on a bounded batch of episodes for one repo.
type BatchRequest struct {
	Repository     string
	Model          string
	HarnessVersion string
	ValidityEpoch  string
	Episodes       []store.LearningEpisode
	PriorRejection *RejectionFeedback
}

// ReflectionRecord is the structured, bounded audit record emitted by a reflection pass.
// Never contains private chain-of-thought or raw transcripts.
type ReflectionRecord struct {
	Repository      string
	DataClass       string
	ModelVersion    string
	HarnessVersion  string
	TokensUsed      int64
	Summary         string
	SalientCount    int
	SkippedReasons  map[string]int
	CreatedClaims   []store.LearningClaim
	CandidateHashes []string
	RejectedCount   int
	SkippedModel    bool
}

// Worker distills quarantined lessons from salient episodes. It holds no promotion method, no
// holdout client, no production Git credential, and no experiment-policy write capability.
type Worker struct {
	Claims   *claims.Service
	Model    ModelClient
	Redactor *redact.Redactor
	Log      *slog.Logger
	Now      func() time.Time

	mu        sync.Mutex
	seenBatch map[string]bool
}

// NewWorker constructs a bounded reflection Worker.
func NewWorker(claimSvc *claims.Service, model ModelClient, red *redact.Redactor, log *slog.Logger, now func() time.Time) *Worker {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if now == nil {
		now = time.Now
	}
	return &Worker{
		Claims:    claimSvc,
		Model:     model,
		Redactor:  red,
		Log:       log,
		Now:       now,
		seenBatch: map[string]bool{},
	}
}

// ReflectBatch filters episodes for salience, deduplicates retries on identical episode sets,
// invokes the data-class-compatible model route, validates every candidate whole, and writes
// strictly quarantined claims.
func (w *Worker) ReflectBatch(ctx context.Context, req BatchRequest) (ReflectionRecord, error) {
	rec := ReflectionRecord{
		Repository:     req.Repository,
		HarnessVersion: req.HarnessVersion,
		SkippedReasons: map[string]int{},
	}
	if w.Claims == nil || w.Model == nil {
		return rec, errors.New("reflect: worker missing claims service or model client")
	}

	var salient []EpisodeBundle
	allowed := make(map[string]EpisodeBundle, len(req.Episodes))
	hasCorrective := false
	seenEp := map[string]bool{}
	var salientIDs []string

	for _, ep := range req.Episodes {
		if seenEp[ep.ID] {
			continue
		}
		seenEp[ep.ID] = true
		b, err := ParseEpisodeBundle(ep)
		if err != nil {
			rec.SkippedReasons["bad_attestation"]++
			continue
		}
		ok, reason := IsSalient(b)
		if !ok {
			rec.SkippedReasons[reason]++
			continue
		}
		salient = append(salient, b)
		allowed[ep.ID] = b
		salientIDs = append(salientIDs, ep.ID)
		if b.CorrectiveAllowed {
			hasCorrective = true
		}
	}
	rec.SalientCount = len(salient)
	if len(salient) == 0 || !hasCorrective {
		if len(salient) > 0 && !hasCorrective {
			rec.SkippedReasons["no_writer_evidence"]++
		}
		rec.SkippedModel = true
		return rec, nil
	}

	// Idempotent deduplication across retries for identical episode ID sets.
	slices.Sort(salientIDs)
	batchKey := req.Repository + "|" + strings.Join(salientIDs, ",")
	w.mu.Lock()
	if w.seenBatch[batchKey] {
		w.mu.Unlock()
		rec.SkippedReasons["duplicate_batch"]++
		rec.SkippedModel = true
		return rec, nil
	}
	w.mu.Unlock()

	promptReq, err := BuildPrompt(ctx, w.Redactor, req.Repository, req.Model, 1024, salient, req.PriorRejection)
	if err != nil {
		return rec, err
	}
	rec.DataClass = promptReq.DataClass

	resp, err := w.Model.Distill(ctx, promptReq)
	if err != nil {
		return rec, err
	}
	rec.ModelVersion = resp.ModelVersion
	rec.TokensUsed = resp.TokensUsed
	rec.Summary = resp.Summary

	for _, cand := range resp.Candidates {
		draft, links, err := ValidateCandidate(ctx, w.Redactor, req.Repository, promptReq.DataClass, req.ValidityEpoch, cand, allowed)
		if err != nil {
			rec.RejectedCount++
			w.Log.WarnContext(ctx, "reflect candidate rejected", "repository", req.Repository, "reason", err.Error())
			continue
		}
		created, err := w.Claims.CreateQuarantined(ctx, draft, links, "salient_reflection")
		if err != nil {
			rec.RejectedCount++
			continue
		}
		rec.CreatedClaims = append(rec.CreatedClaims, created)
		rec.CandidateHashes = append(rec.CandidateHashes, created.ContentSHA)
	}

	w.mu.Lock()
	w.seenBatch[batchKey] = true
	w.mu.Unlock()
	return rec, nil
}
