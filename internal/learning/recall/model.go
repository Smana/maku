// SPDX-License-Identifier: Apache-2.0

// Package recall compiles bounded, immutable recall manifests at run creation and resolves
// stage-specific hints strictly within a pinned snapshot (Q10, Q24, A4, A11, A12).
package recall

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Manifest schema version and hard bounds (design.md, Foundation Task 8).
const (
	SchemaVersion      = 1
	MaxManifestEntries = 20
	MaxManifestBytes   = 64 << 10 // 64 KiB
	MaxStageHints      = 5
	MaxStageBlockBytes = 4 << 10 // 4 KiB
	BuiltInBaselineSHA = "builtin-baseline-v1"
)

// Closed abstention reason codes recorded in learning.retrievals.
const (
	AbstainNone              = ""
	AbstainDisabled          = "learning_disabled"
	AbstainObserveOnly       = "mode_observe"
	AbstainWithoutRecall     = "without_recall"
	AbstainNoEligibleClaims  = "no_eligible_claims"
	AbstainServiceUnavail    = "learning_unavailable"
	AbstainEpochIncompatible = "validity_epoch_incompatible"
)

// ManifestEntry pins one active lesson version inside a run's immutable recall snapshot.
// ContentSHA pins the exact lesson text version served (A11).
type ManifestEntry struct {
	LessonID       string   `json:"lessonID"`
	Version        int      `json:"version"`
	ScopeType      string   `json:"scopeType"` // "repository", "federated", "personal"
	Kind           string   `json:"kind"`
	Role           string   `json:"role"`
	Stages         []string `json:"stages"`
	Paths          []string `json:"paths,omitempty"`
	Symbols        []string `json:"symbols,omitempty"`
	TaskClass      string   `json:"taskClass,omitempty"`
	ContentSHA     string   `json:"contentSHA"`
	AttestationSHA string   `json:"attestationSHA,omitempty"`
	Score          float64  `json:"score"`
}

// Manifest is the immutable document pinned onto an AgentRun before pod creation.
type Manifest struct {
	SchemaVersion       int             `json:"schemaVersion"`
	Repository          string          `json:"repository"`
	DataClass           string          `json:"dataClass"`
	StableVariantSHA    string          `json:"stableVariantSHA"`
	RecallSnapshotSHA   string          `json:"recallSnapshotSHA"`
	ExperimentPolicySHA string          `json:"experimentPolicySHA,omitempty"`
	ValidityEpoch       string          `json:"validityEpoch,omitempty"`
	WithoutRecall       bool            `json:"withoutRecall"`
	FallbackBaseline    bool            `json:"fallbackBaseline,omitempty"`
	AbstentionReason    string          `json:"abstentionReason,omitempty"`
	Entries             []ManifestEntry `json:"entries"`
}

// CompileInput supplies the run context and candidate claims to Compile.
type CompileInput struct {
	Repository          string
	DataClass           string
	Role                string
	TaskClass           string
	OwnerSubject        string // optional OIDC subject for opt-in personal preferences only
	Paths               []string
	Symbols             []string
	ValidityEpoch       string
	StableVariantSHA    string
	ExperimentPolicySHA string
	WithoutRecall       bool
	Now                 time.Time
}

// CompileResult holds the compiled manifest plus bounded audit counts.
type CompileResult struct {
	Manifest        Manifest
	CandidatesSeen  int
	SuppressedCount int
	Outcome         string // "applied", "abstained", "without_recall"
}

// StageHint is one resolved, sanitized lesson hint for a single run stage.
type StageHint struct {
	LessonID     string `json:"lessonID"`
	Version      int    `json:"version"`
	ScopeType    string `json:"scopeType"`
	Kind         string `json:"kind"`
	ContentSHA   string `json:"contentSHA"`
	Lesson       string `json:"lesson"`
	Verification string `json:"verification,omitempty"`
}

// SnapshotDigest returns the canonical SHA-256 hex digest of m (ignoring RecallSnapshotSHA itself).
func SnapshotDigest(m Manifest) string {
	clone := m
	clone.RecallSnapshotSHA = ""
	b, err := json.Marshal(clone)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
