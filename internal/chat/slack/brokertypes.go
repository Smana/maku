// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

// The broker client is internal/chat's; these aliases are the names the adapter's flows read it by.
type (
	// Tokens is chat.Tokens.
	Tokens = chat.Tokens
	// Refused is chat.Refused.
	Refused = chat.Refused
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

// Broker is chat.Broker plus the Slack-only read: task (rendered through roomview).
type Broker struct {
	chat.Broker
}

// TaskQuestion is task/v1's open question from the scoper's handoff.
type TaskQuestion struct {
	Text        string `json:"text"`
	Recommended string `json:"recommended,omitempty"`
}

// TaskResult is task/v1 as a thread reads it (UX4): the task's room, its page, its status (the
// summary's, with the spend and the gate's decision), its runs, what it needs, and the milestones
// since the cursor.
type TaskResult struct {
	Room string `json:"room"`
	URL  string `json:"url"`
	// Restricted is Lock 3's stub (v5 §2.2 item 5): an internal room read by a chat principal is its
	// id and its URL only.
	Restricted bool                 `json:"restricted,omitempty"`
	Text       string               `json:"text"`
	Cursor     string               `json:"cursor"`
	Runs       []envelope.RunFact   `json:"runs"`
	NeedsYou   []summary.Need       `json:"needsYou"`
	Question   *TaskQuestion        `json:"question,omitempty"`
	Queued     []summary.QueuedNote `json:"queued,omitempty"`
	Items      []roomview.Milestone `json:"items"`
	More       int                  `json:"more"`
	// Status is summary/v1's status object, decoded into a summary so the thread's answers read the
	// same fields the room page renders.
	Status json.RawMessage `json:"status"`
}

// Summary is the task as summary/v1: the room, its page, its status, its runs and its needs — the
// fields a thread's answers and the end line read. A status that does not decode is left empty.
func (t TaskResult) Summary() summary.Summary {
	var s summary.Summary
	s.Room, s.URL, s.Runs, s.NeedsYou = t.Room, t.URL, t.Runs, t.NeedsYou
	if len(t.Queued) > 0 {
		s.Queued.Untrusted = true
		s.Queued.Items = t.Queued
	}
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
