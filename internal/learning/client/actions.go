// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"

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
