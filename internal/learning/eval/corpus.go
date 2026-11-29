// SPDX-License-Identifier: Apache-2.0

// Package eval implements independent holdout corpus management, pre-registered replay and shadow
// sandbox evaluation, consented canary allocation, group-sequential/semantic/adversarial gates,
// and frozen experiment decisions (Q8, Q18, Q19, Q27, Q32, A1, A7, A8, A9, A10).
package eval

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Closed evaluation errors.
var (
	ErrNotEvaluableOffline = errors.New("eval: not_evaluable_offline")
	ErrCorpusHashMismatch  = errors.New("eval: corpus_version_hash_mismatch")
	ErrSyntheticOnlyCorpus = errors.New("eval: synthetic_or_adversarial_cannot_be_sole_evidence")
	ErrDuplicateSplitLeak  = errors.New("eval: duplicate_cluster_crosses_split")
	ErrNoForwardTasks      = errors.New("eval: no_forward_only_tasks_after_evidence")
)

// HoldoutTaskBundle is one versioned, time-stamped real (or separately labelled synthetic) task
// bundle stored inside learning.holdout_tasks.
type HoldoutTaskBundle struct {
	ID                   string    `json:"id"`
	TaskID               string    `json:"taskID"`
	Repository           string    `json:"repository"`
	DataClass            string    `json:"dataClass"` // "public" or "internal"
	BaseCommit           string    `json:"baseCommit"`
	DuplicateCluster     string    `json:"duplicateCluster"`
	FailureKind          string    `json:"failureKind"`
	AcceptanceChecks     []string  `json:"acceptanceChecks"`
	AcceptedRemediation  string    `json:"acceptedRemediation"`
	DeterministicOutcome string    `json:"deterministicOutcome"`
	OccurredAt           time.Time `json:"occurredAt"`
	Synthetic            bool      `json:"synthetic,omitempty"`
	Adversarial          bool      `json:"adversarial,omitempty"`
}

// DrawHoldoutMembership determines fixed ingestion-time holdout membership from
// (repository, duplicateCluster, salt). Keying on duplicateCluster guarantees that duplicate
// tasks can never be split across reflection (train) and holdout (eval) sets.
func DrawHoldoutMembership(repository, duplicateCluster, salt string, holdoutFraction float64) bool {
	if holdoutFraction <= 0 {
		return false
	}
	if holdoutFraction >= 1 {
		return true
	}
	h := sha256.Sum256([]byte(repository + "|" + duplicateCluster + "|" + salt))
	v := binary.BigEndian.Uint64(h[:8])
	unit := float64(v) / float64(^uint64(0))
	return unit < holdoutFraction
}

// ValidateSplitIntegrity ensures no duplicate cluster appears on both reflection and holdout sides,
// and that targetFailureKind is present on both sides (otherwise returning ErrNotEvaluableOffline).
func ValidateSplitIntegrity(trainClusters, holdoutClusters, trainKinds, holdoutKinds []string, targetFailureKind string) error {
	holdSet := make(map[string]bool, len(holdoutClusters))
	for _, c := range holdoutClusters {
		if c != "" {
			holdSet[c] = true
		}
	}
	for _, c := range trainClusters {
		if c != "" && holdSet[c] {
			return fmt.Errorf("%w: %s", ErrDuplicateSplitLeak, c)
		}
	}
	if targetFailureKind != "" {
		if !slices.Contains(trainKinds, targetFailureKind) || !slices.Contains(holdoutKinds, targetFailureKind) {
			return fmt.Errorf("%w: failure kind %q missing on one side of split", ErrNotEvaluableOffline, targetFailureKind)
		}
	}
	return nil
}

// FilterForwardOnly returns only tasks strictly newer than candidateNewestEvidence so no
// evaluation can leak outcomes already reflected into the candidate.
func FilterForwardOnly(tasks []HoldoutTaskBundle, candidateNewestEvidence time.Time) []HoldoutTaskBundle {
	out := make([]HoldoutTaskBundle, 0, len(tasks))
	for _, t := range tasks {
		if t.OccurredAt.After(candidateNewestEvidence) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b HoldoutTaskBundle) int {
		if a.OccurredAt.Before(b.OccurredAt) {
			return -1
		}
		if a.OccurredAt.After(b.OccurredAt) {
			return 1
		}
		return strings.Compare(a.TaskID, b.TaskID)
	})
	return out
}

// ValidatePromotionCorpus ensures synthetic/adversarial tasks are never sole promotion evidence.
func ValidatePromotionCorpus(tasks []HoldoutTaskBundle) error {
	if len(tasks) == 0 {
		return ErrNoForwardTasks
	}
	realCount := 0
	for _, t := range tasks {
		if !t.Synthetic && !t.Adversarial {
			realCount++
		}
	}
	if realCount == 0 {
		return ErrSyntheticOnlyCorpus
	}
	return nil
}

// CorpusVersionHash returns the canonical SHA-256 hex digest of a repository's ordered task slice.
// Any post-registration addition, removal, or field mutation changes the digest.
func CorpusVersionHash(repository string, tasks []HoldoutTaskBundle) string {
	sorted := slices.Clone(tasks)
	slices.SortFunc(sorted, func(a, b HoldoutTaskBundle) int {
		return strings.Compare(a.ID+"|"+a.TaskID, b.ID+"|"+b.TaskID)
	})
	payload := struct {
		Repository string              `json:"repository"`
		Tasks      []HoldoutTaskBundle `json:"tasks"`
	}{
		Repository: repository,
		Tasks:      sorted,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
