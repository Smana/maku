// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"time"

	"github.com/Smana/maku/internal/store"
)

// Closed typed human learning action names shared across Web, Slack, CLI, and MCP (Task 10, A16).
const (
	ActionNotRelevantHere    = "not_relevant_here"
	ActionStopLesson         = "stop_lesson"
	ActionRollbackAdaptation = "rollback_adaptation"
	ActionUndoDispute        = "undo_dispute"
	ActionPauseLearning      = "pause_learning"
	ActionResumeLearning     = "resume_learning"
	ActionSetMode            = "set_mode"
	ActionFederationPublish  = "federation_publish"
)

// RollbackRequest is the typed request sent to POST /v1/learning/rollbacks.
type RollbackRequest struct {
	Repository      string `json:"repository"`
	ScopeKey        string `json:"scopeKey"`
	DisputeID       string `json:"disputeID"`
	TargetID        string `json:"targetID,omitempty"`
	ActorSubject    string `json:"actorSubject"`
	ReasonCode      string `json:"reasonCode"`
	SanitizedReason string `json:"sanitizedReason,omitempty"`
}

// RollbackVariant invokes POST /v1/learning/rollbacks on maku-learning api over TLS.
func (c *Client) RollbackVariant(ctx context.Context, req RollbackRequest) (store.LearningVariant, error) {
	var out store.LearningVariant
	if err := c.postJSON(ctx, "/v1/learning/rollbacks", req, &out); err != nil {
		return store.LearningVariant{}, err
	}
	return out, nil
}

// ValueReport separates rescue and flow benefit from total learning spend (Task 11/13).
type ValueReport struct {
	WindowDays           int     `json:"windowDays"`
	HumanRescueDelta     float64 `json:"humanRescueDelta"`
	FlowDurationDeltaSec float64 `json:"flowDurationDeltaSec"`
	LearningSpendUSD     float64 `json:"learningSpendUSD"`
	DailyBudgetUSD       float64 `json:"dailyBudgetUSD"`
	MonthlyBudgetUSD     float64 `json:"monthlyBudgetUSD"`
	CohortBiasDisclosure string  `json:"cohortBiasDisclosure"`
	BaselineLabel        string  `json:"baselineLabel"`
}

// EvalSummary is the bounded, holdout-safe summary of one evaluation (zero holdout text).
type EvalSummary struct {
	ID                   string    `json:"id"`
	CandidateID          string    `json:"candidateID"`
	Phase                string    `json:"phase"`
	BaselineSHA          string    `json:"baselineSHA"`
	CorpusVersion        string    `json:"corpusVersion"`
	ExperimentPolicyHash string    `json:"experimentPolicyHash"`
	PrimaryEndpoint      string    `json:"primaryEndpoint"`
	SamplesCandidate     int       `json:"samplesCandidate"`
	SamplesControl       int       `json:"samplesControl"`
	EffectEstimate       float64   `json:"effectEstimate"`
	CILow                float64   `json:"ciLow"`
	CIHigh               float64   `json:"ciHigh"`
	GuardrailsPassed     bool      `json:"guardrailsPassed"`
	AdversarialPassed    bool      `json:"adversarialPassed"`
	Decision             string    `json:"decision"`
	ReasonCode           string    `json:"reasonCode,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

// EvidenceItem is one sanitized evidence citation rendered in the Evidence view.
type EvidenceItem struct {
	EpisodeID         string   `json:"episodeID"`
	Relation          string   `json:"relation"`
	Stage             string   `json:"stage"`
	EventType         string   `json:"eventType"`
	ActorStanding     string   `json:"actorStanding"`
	CorrectiveAllowed bool     `json:"correctiveAllowed"`
	SourceRef         string   `json:"sourceRef"`
	Summary           string   `json:"summary"`
	ScopedPaths       []string `json:"scopedPaths,omitempty"`
}

// VariantDiff describes what changed between the previous and current variant pointers.
type VariantDiff struct {
	ScopeKey    string `json:"scopeKey"`
	PreviousSHA string `json:"previousSHA"`
	CurrentSHA  string `json:"currentSHA"`
	Summary     string `json:"summary"`
}

// HomeResponse is the structured payload returned by GET /api/learning.
type HomeResponse struct {
	Repository  string                  `json:"repository"`
	Mode        string                  `json:"mode"`
	EvolveReady bool                    `json:"evolveReady"`
	Claims      []store.LearningClaim   `json:"claims"`
	Variants    []store.LearningVariant `json:"variants"`
	Evaluations []EvalSummary           `json:"evaluations"`
	Breakers    []store.LearningBreaker `json:"breakers"`
	Disputes    []store.LearningDispute `json:"disputes"`
	Value       ValueReport             `json:"value"`
}

// ExplainResponse feeds the 5 compact explanation views (Lesson, Evidence, Evaluation, Diff, History).
type ExplainResponse struct {
	Claim      store.LearningClaim          `json:"claim"`
	Evidence   []EvidenceItem               `json:"evidence"`
	Evaluation *EvalSummary                 `json:"evaluation,omitempty"`
	Diff       *VariantDiff                 `json:"diff,omitempty"`
	History    []store.LearningClaimHistory `json:"history"`
	Disputes   []store.LearningDispute      `json:"disputes"`
}

// RoomProvenance powers the quiet inline "N prior lessons" and "factory variant" links.
type RoomProvenance struct {
	RoomID           string                `json:"roomID"`
	Repository       string                `json:"repository"`
	Mode             string                `json:"mode"`
	VariantID        string                `json:"variantID"`
	VariantSHA       string                `json:"variantSHA"`
	VariantLabel     string                `json:"variantLabel"`
	ManifestSHA      string                `json:"manifestSHA,omitempty"`
	WithoutRecall    bool                  `json:"withoutRecall"`
	FallbackBaseline bool                  `json:"fallbackBaseline"`
	PriorLessons     []store.LearningClaim `json:"priorLessons"`
}

// HumanActionRequest is the closed schema for POST /api/learning/actions across Web, Slack, CLI, and MCP.
type HumanActionRequest struct {
	Action              string `json:"action"`
	Repository          string `json:"repository"`
	TargetID            string `json:"targetID,omitempty"`
	ScopeKey            string `json:"scopeKey,omitempty"`
	Scope               string `json:"scope,omitempty"`
	Severity            string `json:"severity,omitempty"`
	OriginalDisputeID   string `json:"originalDisputeID,omitempty"`
	OriginalDisputer    string `json:"originalDisputer,omitempty"`
	Mode                string `json:"mode,omitempty"`
	Confirmed           bool   `json:"confirmed,omitempty"`
	OptionalReason      string `json:"optionalReason,omitempty"`
	OnBehalfOf          string `json:"onBehalfOf,omitempty"`
	BrokerVerifiedProof bool   `json:"brokerVerifiedProof,omitempty"`
	ActorSubject        string `json:"-"`
}

// HumanActionResponse reports the immediate containment applied and consistent evidence IDs.
type HumanActionResponse struct {
	Action             string     `json:"action"`
	Repository         string     `json:"repository"`
	TargetID           string     `json:"targetID"`
	DisputeID          string     `json:"disputeID,omitempty"`
	ResultStatus       string     `json:"resultStatus"`
	ContainmentApplied string     `json:"containmentApplied"`
	UndoWindowUntil    *time.Time `json:"undoWindowUntil,omitempty"`
}
