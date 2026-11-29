// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/coordinationwire"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

// The broker client moved to internal/chat (Phase 2 T1). These aliases keep the adapter's names
// until T7 rewires it onto chat directly.
type (
	// Tokens is chat.Tokens.
	Tokens = chat.Tokens
	// Refused is chat.Refused.
	Refused = chat.Refused
	// RunCreate is chat.RunCreate.
	RunCreate = chat.RunCreate
	// FiledIssue is chat.FiledIssue.
	FiledIssue = chat.FiledIssue
	// RunResult is chat.RunResult.
	RunResult = chat.RunResult
	// HandoffRequest is chat.HandoffRequest.
	HandoffRequest = chat.HandoffRequest
	// HandoffQuestion is chat.HandoffQuestion.
	HandoffQuestion = chat.HandoffQuestion
	// HandoffResult is chat.HandoffResult.
	HandoffResult = chat.HandoffResult
	// HandoffChecked is chat.HandoffChecked.
	HandoffChecked = chat.HandoffChecked
	// IntentRequest is chat.IntentRequest.
	IntentRequest = chat.IntentRequest
	// IntentResult is chat.IntentResult.
	IntentResult = chat.IntentResult
	// RoutineDigest is chat.RoutineDigest.
	RoutineDigest = chat.RoutineDigest
	// RoutineDigestRepo is chat.RoutineDigestRepo.
	RoutineDigestRepo = chat.RoutineDigestRepo
	// RoutineDigestEntry is chat.RoutineDigestEntry.
	RoutineDigestEntry = chat.RoutineDigestEntry
	// pinOption is one workflow the proposal's select offers.
	pinOption = chat.WorkflowChoice
)

// ErrUnknownTool is the broker without the tool asked: the self-serve link is off there.
var ErrUnknownTool = chat.ErrUnknownTool

// linkCodeRE is a handoff id's and a link code's shape.
var linkCodeRE = regexp.MustCompile(chat.HandoffIDPattern)

// Broker is chat.Broker plus the Slack-only reads: task (rendered through roomview) and the two
// coordination tools, whose plans the App reads through coordinationwire.
type Broker struct {
	chat.Broker
}

// TaskQuestion is task/v1's open question from the scoper's handoff.
type TaskQuestion struct {
	Text        string `json:"text"`
	Recommended string `json:"recommended,omitempty"`
}

// TaskResult is task/v1 as a thread reads it (UX4): the task's room, its page, its status (the
// summary's, with the spend and the gate's decision), its runs, what it needs, its coordination view
// when it is a parent, and the milestones since the cursor.
type TaskResult struct {
	Room string `json:"room"`
	URL  string `json:"url"`
	// Restricted is Lock 3's stub (v5 §2.2 item 5): an internal room read by a chat principal is its
	// id and its URL only.
	Restricted   bool                 `json:"restricted,omitempty"`
	Text         string               `json:"text"`
	Cursor       string               `json:"cursor"`
	Runs         []envelope.RunFact   `json:"runs"`
	NeedsYou     []summary.Need       `json:"needsYou"`
	Question     *TaskQuestion        `json:"question,omitempty"`
	Coordination json.RawMessage      `json:"coordination"`
	Items        []roomview.Milestone `json:"items"`
	More         int                  `json:"more"`
	// Status is summary/v1's status object, decoded into a summary so the thread's answers read the
	// same fields the room page renders.
	Status json.RawMessage `json:"status"`
}

// Summary is the task as summary/v1: the room, its page, its status, its runs, its needs and its
// coordination view — the fields a thread's answers, coordination updates and the end line read.
// A status that does not decode is left empty.
func (t TaskResult) Summary() summary.Summary {
	var s summary.Summary
	s.Room, s.URL, s.Runs, s.NeedsYou, s.Coordination = t.Room, t.URL, t.Runs, t.NeedsYou, t.Coordination
	if len(t.Status) > 0 {
		_ = json.Unmarshal(t.Status, &s.Status)
	}
	if t.Question != nil && s.Status.Question == "" {
		s.Status.Question = t.Question.Text
	}
	return s
}

// Changes is the task's milestones as the changes view's set.
func (t TaskResult) Changes() roomview.ChangeSet {
	return roomview.ChangeSet{Items: t.Items, More: t.More, Cursor: t.Cursor}
}

// Task is task: one read of where the task stands, what it needs and what changed (UX4). The room is
// the id the thread's Filed line named; the App never asks for a room it guessed.
func (b Broker) Task(ctx context.Context, room string) (TaskResult, error) {
	sc, err := b.Call(ctx, mcpwire.Task, map[string]any{"task": room})
	if err != nil {
		return TaskResult{}, err
	}
	var out TaskResult
	if err := json.Unmarshal(sc, &out); err != nil {
		return TaskResult{}, fmt.Errorf("slackapp: task result: %w", err)
	}
	return out, nil
}

// CoordinationPlanRequest is coordination_plan's arguments: the mention's words, the user's primary
// first, the two candidates, the user it plans for and, to replan, the draft's id and next version.
type CoordinationPlanRequest struct {
	Text, Context, Primary string
	Candidates             []string
	OnBehalfOf             string
	ID                     string `json:"id,omitempty"`
	Version                int32  `json:"version,omitempty"`
}

// CoordinationPlanResult is coordination_plan's answer, kept as the broker served it: the plan and its
// planning record pass back to coordination_draft byte for byte, and the App reads the plan through its
// own read model (PlanView), never the Task CRD's types.
type CoordinationPlanResult struct {
	Plan     json.RawMessage `json:"plan"`
	Hash     string          `json:"hash"`
	Planning json.RawMessage `json:"planning"`
}

// PlanView is the plan as the App reads it: its id, version, primary and children.
func (r CoordinationPlanResult) PlanView() (coordinationwire.Plan, error) {
	var p coordinationwire.Plan
	if err := json.Unmarshal(r.Plan, &p); err != nil {
		return coordinationwire.Plan{}, fmt.Errorf("slackapp: coordination_plan plan: %w", err)
	}
	return p, nil
}

// CoordinationPlan is coordination_plan, the broker's governed multi-repository planner: it files
// nothing.
func (b Broker) CoordinationPlan(ctx context.Context, in CoordinationPlanRequest) (CoordinationPlanResult, error) {
	args := map[string]any{"text": in.Text, "primary": in.Primary, "candidates": in.Candidates, "on_behalf_of": in.OnBehalfOf}
	if in.Context != "" {
		args["context"] = in.Context
	}
	if in.ID != "" {
		args["id"], args["version"] = in.ID, in.Version
	}
	sc, err := b.Call(ctx, mcpwire.CoordinationPlan, args)
	if err != nil {
		return CoordinationPlanResult{}, err
	}
	var out CoordinationPlanResult
	if err := json.Unmarshal(sc, &out); err != nil {
		return CoordinationPlanResult{}, fmt.Errorf("slackapp: coordination_plan result: %w", err)
	}
	return out, nil
}

// CoordinationDraft is coordination_draft: the planner's plan and planning record, as it served them,
// stored as the parent's draft for the user. It confirms nothing; the parent is confirmed on its room
// page.
func (b Broker) CoordinationDraft(ctx context.Context, parent string, res CoordinationPlanResult, onBehalfOf string) error {
	plan, err := res.PlanView()
	if err != nil {
		return err
	}
	if parent != plan.ID {
		return fmt.Errorf("slackapp: coordination_draft: %q is not the plan's parent", parent)
	}
	_, err = b.Call(ctx, mcpwire.CoordinationDraft, map[string]any{"plan": res.Plan, "planHash": res.Hash, "planning": res.Planning,
		"on_behalf_of": onBehalfOf})
	return err
}
