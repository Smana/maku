// SPDX-License-Identifier: Apache-2.0

package store

import (
	"encoding/json"
	"errors"
	"time"
)

// Sentinel errors returned by LearningStore operations.
var (
	ErrLearningNotFound  = errors.New("learning record not found")
	ErrVersionConflict   = errors.New("learning optimistic version conflict")
	ErrBaseMismatch      = errors.New("learning variant base hash mismatch")
	ErrBudgetExceeded    = errors.New("learning daily budget exceeded")
	ErrHoldoutExhausted  = errors.New("learning holdout corpus use budget exhausted")
	ErrRepositoryScope   = errors.New("learning repository scope is required")
)

// LearningEpisode is one sanitized developer-journey event row in learning.episodes.
type LearningEpisode struct {
	ID               string          `json:"id"`
	Repository       string          `json:"repository"`
	DataClass        string          `json:"dataClass"`
	Stage            string          `json:"stage"`
	EventType        string          `json:"eventType"`
	ActorStanding    string          `json:"actorStanding"`
	TaskID           string          `json:"taskID,omitempty"`
	RoomID           string          `json:"roomID,omitempty"`
	RunID            string          `json:"runID,omitempty"`
	SourceRef        string          `json:"sourceRef"`
	SourceHash       string          `json:"sourceHash"`
	DuplicateCluster string          `json:"duplicateCluster,omitempty"`
	FailureKind      string          `json:"failureKind,omitempty"`
	IsHoldout        bool            `json:"isHoldout,omitempty"`
	Attestation      json.RawMessage `json:"attestation"`
	CreatedAt        time.Time       `json:"createdAt"`
	ExpiresAt        *time.Time      `json:"expiresAt,omitempty"`
	TombstonedAt     *time.Time      `json:"tombstonedAt,omitempty"`
}

// LearningClaim is one versioned lesson row in learning.claims.
type LearningClaim struct {
	ID               string     `json:"id"`
	Repository       string     `json:"repository"`
	ScopeType        string     `json:"scopeType"`
	OwnerSubject     string     `json:"ownerSubject,omitempty"`
	DataClass        string     `json:"dataClass"`
	Stage            string     `json:"stage"`
	Role             string     `json:"role"`
	Kind             string     `json:"kind"`
	Paths            []string   `json:"paths,omitempty"`
	Symbols          []string   `json:"symbols,omitempty"`
	TaskClass        string     `json:"taskClass,omitempty"`
	Friction         string     `json:"friction"`
	Lesson           string     `json:"lesson"`
	Verification     string     `json:"verification,omitempty"`
	ContentSHA       string     `json:"contentSHA"`
	Status           string     `json:"status"`
	Version          int        `json:"version"`
	ValidityEpoch    string     `json:"validityEpoch,omitempty"`
	LastEvaluationID string     `json:"lastEvaluationID,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	LastConfirmedAt  *time.Time `json:"lastConfirmedAt,omitempty"`
	LastUsedAt       *time.Time `json:"lastUsedAt,omitempty"`
	ExpiresAt        *time.Time `json:"expiresAt,omitempty"`
	TombstonedAt     *time.Time `json:"tombstonedAt,omitempty"`
}

// LearningClaimHistory is one append-only snapshot in learning.claim_history.
type LearningClaimHistory struct {
	Seq          int64     `json:"seq"`
	ClaimID      string    `json:"claimID"`
	Repository   string    `json:"repository"`
	Version      int       `json:"version"`
	Status       string    `json:"status"`
	ContentSHA   string    `json:"contentSHA"`
	Lesson       string    `json:"lesson"`
	Verification string    `json:"verification,omitempty"`
	ActorRole    string    `json:"actorRole"`
	EvaluationID string    `json:"evaluationID,omitempty"`
	ReasonCode   string    `json:"reasonCode,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// LearningEdge is one typed evidence graph edge in learning.edges.
type LearningEdge struct {
	ID           string    `json:"id"`
	Repository   string    `json:"repository"`
	FromType     string    `json:"fromType"`
	FromID       string    `json:"fromID"`
	ToType       string    `json:"toType"`
	ToID         string    `json:"toID"`
	Relation     string    `json:"relation"`
	ActorRole    string    `json:"actorRole"`
	EvaluationID string    `json:"evaluationID,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// LearningRetrieval records one bounded recall event in learning.retrievals (no lesson text).
type LearningRetrieval struct {
	ID               string          `json:"id"`
	Repository       string          `json:"repository"`
	RunID            string          `json:"runID"`
	TaskID           string          `json:"taskID,omitempty"`
	Stage            string          `json:"stage"`
	ManifestSHA      string          `json:"manifestSHA"`
	VariantSHA       string          `json:"variantSHA,omitempty"`
	PolicyHash       string          `json:"policyHash,omitempty"`
	Outcome          string          `json:"outcome"`
	AbstentionReason string          `json:"abstentionReason,omitempty"`
	CandidateCount   int             `json:"candidateCount"`
	SelectedIDs      []string        `json:"selectedIDs,omitempty"`
	Scores           json.RawMessage `json:"scores,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	ExpiresAt        *time.Time      `json:"expiresAt,omitempty"`
	TombstonedAt     *time.Time      `json:"tombstonedAt,omitempty"`
}

// LearningAdaptation is one immutable adaptation artifact record in learning.adaptations.
type LearningAdaptation struct {
	ID                   string          `json:"id"`
	Repository           string          `json:"repository"`
	Kind                 string          `json:"kind"`
	DataClass            string          `json:"dataClass"`
	BaseCommit           string          `json:"baseCommit"`
	CommitSHA            string          `json:"commitSHA"`
	ContentSHA           string          `json:"contentSHA"`
	ImageDigest          string          `json:"imageDigest,omitempty"`
	ExperimentPolicyHash string          `json:"experimentPolicyHash"`
	ValidityEpoch        string          `json:"validityEpoch,omitempty"`
	Status               string          `json:"status"`
	Metadata             json.RawMessage `json:"metadata,omitempty"`
	CreatedAt            time.Time       `json:"createdAt"`
	UpdatedAt            time.Time       `json:"updatedAt"`
}

// LearningEvaluation is one append-only evaluation record authored by learning_evaluate.
type LearningEvaluation struct {
	ID                   string          `json:"id"`
	Repository           string          `json:"repository"`
	CandidateType        string          `json:"candidateType"`
	CandidateID          string          `json:"candidateID"`
	Phase                string          `json:"phase"`
	DataClass            string          `json:"dataClass"`
	BaselineSHA          string          `json:"baselineSHA"`
	CorpusVersion        string          `json:"corpusVersion"`
	ExperimentPolicyHash string          `json:"experimentPolicyHash"`
	ManifestSHA          string          `json:"manifestSHA"`
	Manifest             json.RawMessage `json:"manifest"`
	PrimaryEndpoint      string          `json:"primaryEndpoint"`
	SamplesCandidate     int             `json:"samplesCandidate"`
	SamplesControl       int             `json:"samplesControl"`
	EffectEstimate       float64         `json:"effectEstimate"`
	CILow                float64         `json:"ciLow"`
	CIHigh               float64         `json:"ciHigh"`
	GuardrailsPassed     bool            `json:"guardrailsPassed"`
	AdversarialPassed    bool            `json:"adversarialPassed"`
	Decision             string          `json:"decision"`
	ReasonCode           string          `json:"reasonCode,omitempty"`
	EvaluatorRole        string          `json:"evaluatorRole"`
	EvaluatorModelFamily string          `json:"evaluatorModelFamily,omitempty"`
	CreatedAt            time.Time       `json:"createdAt"`
}

// LearningVariant is one atomic current/canary/previous pointer row in learning.variants.
type LearningVariant struct {
	ScopeKey             string    `json:"scopeKey"`
	Repository           string    `json:"repository"`
	TaskClass            string    `json:"taskClass,omitempty"`
	Role                 string    `json:"role,omitempty"`
	CurrentSHA           string    `json:"currentSHA"`
	PreviousSHA          string    `json:"previousSHA,omitempty"`
	CanarySHA            string    `json:"canarySHA,omitempty"`
	CanaryEvaluationID   string    `json:"canaryEvaluationID,omitempty"`
	CurrentEvaluationID  string    `json:"currentEvaluationID,omitempty"`
	ExperimentPolicyHash string    `json:"experimentPolicyHash,omitempty"`
	ValidityEpoch        string    `json:"validityEpoch,omitempty"`
	Version              int       `json:"version"`
	UpdatedAt            time.Time `json:"updatedAt"`
	UpdatedByRole        string    `json:"updatedByRole"`
}

// LearningPromotion is one append-only promotion or rollback log row in learning.promotions.
type LearningPromotion struct {
	Seq                  int64     `json:"seq"`
	Repository           string    `json:"repository"`
	ScopeKey             string    `json:"scopeKey"`
	Action               string    `json:"action"`
	FromSHA              string    `json:"fromSHA"`
	ToSHA                string    `json:"toSHA"`
	EvaluationID         string    `json:"evaluationID,omitempty"`
	DisputeID            string    `json:"disputeID,omitempty"`
	ExperimentPolicyHash string    `json:"experimentPolicyHash,omitempty"`
	TriggeredBy          string    `json:"triggeredBy"`
	ActorRole            string    `json:"actorRole"`
	ReasonCode           string    `json:"reasonCode,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

// LearningDispute is one append-only human dispute/control record in learning.disputes.
type LearningDispute struct {
	ID                 string    `json:"id"`
	Repository         string    `json:"repository"`
	Scope              string    `json:"scope"`
	TargetID           string    `json:"targetID"`
	Action             string    `json:"action"`
	ActorSubject       string    `json:"actorSubject"`
	ReasonCode         string    `json:"reasonCode,omitempty"`
	SanitizedReason    string    `json:"sanitizedReason,omitempty"`
	ContainmentApplied string    `json:"containmentApplied,omitempty"`
	UndoneDisputeID    string    `json:"undoneDisputeID,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
}

// LearningBudgetDay tracks UTC daily reservations and settled spend in learning.budget_days.
type LearningBudgetDay struct {
	UTCDay           string    `json:"utcDay"`
	Repository       string    `json:"repository"`
	Worker           string    `json:"worker"`
	ReservedMicroUSD int64     `json:"reservedMicroUSD"`
	SpentMicroUSD    int64     `json:"spentMicroUSD"`
	SettledMicroUSD  int64     `json:"settledMicroUSD"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// LearningHoldoutTask is one versioned holdout task in learning.holdout_tasks.
type LearningHoldoutTask struct {
	ID               string          `json:"id"`
	Repository       string          `json:"repository"`
	CorpusVersion    string          `json:"corpusVersion"`
	DataClass        string          `json:"dataClass"`
	TaskID           string          `json:"taskID"`
	DuplicateCluster string          `json:"duplicateCluster"`
	FailureKind      string          `json:"failureKind"`
	BaseCommit       string          `json:"baseCommit,omitempty"`
	Payload          json.RawMessage `json:"payload"`
	UseCount         int             `json:"useCount"`
	MaxUses          int             `json:"maxUses"`
	CreatedAt        time.Time       `json:"createdAt"`
	RetiredAt        *time.Time      `json:"retiredAt,omitempty"`
}

// LearningBreaker tracks one scope's learning breaker state in learning.breakers.
type LearningBreaker struct {
	ScopeKey       string     `json:"scopeKey"`
	Repository     string     `json:"repository"`
	TaskClass      string     `json:"taskClass,omitempty"`
	Role           string     `json:"role,omitempty"`
	State          string     `json:"state"`
	ReasonCode     string     `json:"reasonCode,omitempty"`
	RejectedStreak int        `json:"rejectedStreak"`
	RollbackRate   float64    `json:"rollbackRate"`
	DisputeRate    float64    `json:"disputeRate"`
	ValidityEpoch  string     `json:"validityEpoch,omitempty"`
	TrippedAt      *time.Time `json:"trippedAt,omitempty"`
	RecoveredAt    *time.Time `json:"recoveredAt,omitempty"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// PruneLearningResult reports rows deleted by learning_retention under RLS.
type PruneLearningResult struct {
	EpisodesDeleted   int64
	ClaimsDeleted     int64
	RetrievalsDeleted int64
}
