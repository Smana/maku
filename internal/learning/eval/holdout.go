// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/store"
)

// HoldoutStore is the consumer-side store subset for holdout publication and evaluation reads.
type HoldoutStore interface {
	InsertHoldoutTask(ctx context.Context, repository string, h store.LearningHoldoutTask) error
	ListHoldoutTasks(ctx context.Context, repository, corpusVersion string) ([]store.LearningHoldoutTask, error)
	IncrementHoldoutUse(ctx context.Context, repository, id string) error
}

// HoldoutSlice is an authorized, version-hashed slice drawn for one pre-registered evaluation.
type HoldoutSlice struct {
	Repository    string
	CorpusVersion string
	CorpusHash    string
	Tasks         []HoldoutTaskBundle
}

// HoldoutService manages append-only holdout publication and use-budgeted evaluator draws (A8).
type HoldoutService struct {
	Store HoldoutStore
	Now   func() time.Time
}

// Publish appends a real or separately-labelled holdout task bundle into learning.holdout_tasks.
// Holdout membership is fixed at ingestion; publication is append-only.
func (h *HoldoutService) Publish(ctx context.Context, corpusVersion string, maxUses int, b HoldoutTaskBundle) error {
	if h.Store == nil {
		return errors.New("eval: holdout store is nil")
	}
	if b.ID == "" || b.Repository == "" || b.TaskID == "" || b.DuplicateCluster == "" || b.FailureKind == "" {
		return errors.New("eval: holdout bundle missing required identifiers")
	}
	if b.DataClass != "public" && b.DataClass != "internal" {
		return fmt.Errorf("eval: invalid holdout dataClass %q", b.DataClass)
	}
	if maxUses <= 0 {
		maxUses = 10
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("marshal holdout bundle: %w", err)
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	return h.Store.InsertHoldoutTask(ctx, b.Repository, store.LearningHoldoutTask{
		ID:               b.ID,
		Repository:       b.Repository,
		CorpusVersion:    corpusVersion,
		DataClass:        b.DataClass,
		TaskID:           b.TaskID,
		DuplicateCluster: b.DuplicateCluster,
		FailureKind:      b.FailureKind,
		BaseCommit:       b.BaseCommit,
		Payload:          raw,
		MaxUses:          maxUses,
		CreatedAt:        now().UTC(),
	})
}

// DrawAuthorizedSlice reads the holdout corpus for repository+corpusVersion, enforces forward-only
// time filtering, checks real-task non-emptiness, consumes one corpus use per drawn task (refusing
// past the policy's use budget per A8), and returns the immutable CorpusHash.
func (h *HoldoutService) DrawAuthorizedSlice(
	ctx context.Context,
	repository, corpusVersion string,
	candidateNewestEvidence time.Time,
	maxUsesOverride int,
) (HoldoutSlice, error) {
	if h.Store == nil {
		return HoldoutSlice{}, errors.New("eval: holdout store is nil")
	}
	rows, err := h.Store.ListHoldoutTasks(ctx, repository, corpusVersion)
	if err != nil {
		return HoldoutSlice{}, fmt.Errorf("list holdout tasks: %w", err)
	}
	var all []HoldoutTaskBundle
	rowByID := make(map[string]store.LearningHoldoutTask, len(rows))
	for _, r := range rows {
		if maxUsesOverride > 0 && r.UseCount >= maxUsesOverride {
			return HoldoutSlice{}, store.ErrHoldoutExhausted
		}
		var b HoldoutTaskBundle
		if err := json.Unmarshal(r.Payload, &b); err != nil {
			return HoldoutSlice{}, fmt.Errorf("decode holdout bundle %s: %w", r.ID, err)
		}
		all = append(all, b)
		rowByID[b.ID] = r
	}
	eligible := FilterForwardOnly(all, candidateNewestEvidence)
	if err := ValidatePromotionCorpus(eligible); err != nil {
		return HoldoutSlice{}, err
	}
	for _, b := range eligible {
		if err := h.Store.IncrementHoldoutUse(ctx, repository, b.ID); err != nil {
			return HoldoutSlice{}, err
		}
	}
	return HoldoutSlice{
		Repository:    repository,
		CorpusVersion: corpusVersion,
		CorpusHash:    CorpusVersionHash(repository, eligible),
		Tasks:         eligible,
	}, nil
}
