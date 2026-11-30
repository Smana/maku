// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// The conversational loop's broker routes (chat v5 Phase 3), each as the App's sponsored principal
// and each taking the one ActionRequest envelope: a plan decision (plan:approve, plan:revise with
// the note as Text, plan:split), a split decision (split:accept, split:decline), a steer
// (confirm:steer, the text queued for the next run) and an amendment (confirm:amend). The broker
// answers {"result": code} whatever the status, and an amendment also {"mirror": outcome}.
const (
	plansPath  = "/api/chat/plans"
	splitsPath = "/api/chat/splits"
	steersPath = "/api/chat/steers"
	amendsPath = "/api/chat/amends"
)

// What became of an amendment's issue comment (AmendResult.Mirror) when its result is "amended":
// the amendment is in the room's log whichever it is, and a signed click is never asked for again.
const (
	MirrorPosted     = "posted"      // the comment is on the issue
	MirrorDuplicate  = "duplicate"   // this amendment was mirrored before
	MirrorPending    = "pending"     // the comment could not be posted: the amendment is recorded only
	MirrorNoIssue    = "no_issue"    // the task has no issue to post on
	MirrorNotAllowed = "not_allowed" // standing changed after the check: recorded, never posted
)

// AmendResult is POST /api/chat/amends's answer: the closed code and its status, and Mirror when the
// code is "amended".
type AmendResult struct {
	ActionResult
	Mirror string `json:"mirror,omitempty"`
}

// Plan records one plan:approve, plan:revise or plan:split click (POST /api/chat/plans). A revise's
// note is Text, one line within intent.MaxPlanNote; the other two carry none.
func (b Broker) Plan(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, plansPath, r)
}

// Split records one split:accept or split:decline click (POST /api/chat/splits).
func (b Broker) Split(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, splitsPath, r)
}

// Steer queues one confirm:steer click's text for the task's next run (POST /api/chat/steers):
// never a live turn to a running agent.
func (b Broker) Steer(ctx context.Context, r ActionRequest) (ActionResult, error) {
	return b.action(ctx, steersPath, r)
}

// Amend records one confirm:amend click's text as the task's amendment and mirrors it onto the
// issue (POST /api/chat/amends). The broker may take up to the factory's mirror retries to answer.
func (b Broker) Amend(ctx context.Context, r ActionRequest) (AmendResult, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return AmendResult{}, err
	}
	if b.AmendHC != nil {
		b.HC = b.AmendHC // this call only: b is a copy
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: amendsPath, body: body, json: true})
	if err != nil {
		return AmendResult{}, err
	}
	var out AmendResult
	if err := json.Unmarshal(raw, &out); err != nil || out.Result == "" {
		return AmendResult{}, fmt.Errorf("chat: %s answered %d with no result", amendsPath, status)
	}
	out.Status = status
	return out, nil
}
