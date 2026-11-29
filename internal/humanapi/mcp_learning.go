// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/authn"
	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/mcpwire"
)

// learningMCPTools exposes structured read/explain/dispute/rollback learning tools to humans on
// POST /mcp when s.Learning is wired. Calls reuse the exact same authorization and Learning.Act
// path as Web, CLI, and Slack so every surface returns identical IDs and state (PR 6 Task 12).
func (s *Server) learningMCPTools() []mcpTool {
	return []mcpTool{
		{
			name:        "learning_list",
			description: "List bounded repository learning lessons, variants, breakers, and value/spend summaries (untrusted advisory text, no chain-of-thought).",
			schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["repo"],"properties":{"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"status":{"type":"string","maxLength":32},"stage":{"type":"string","maxLength":32}}}`),
			call: func(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
				var a struct {
					Repo   string `json:"repo"`
					Status string `json:"status"`
					Stage  string `json:"stage"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || a.Repo == "" {
					return nil, toolError("invalid_arguments: repo is required")
				}
				if !s.canReadLearningRepo(ctx, p, a.Repo) {
					return nil, toolError("repository_access_denied")
				}
				res, err := s.Learning.List(ctx, LearningListFilter{
					Repository: a.Repo, Status: a.Status, Stage: a.Stage, ScopeType: "repository", OwnerSubject: p.ID,
				})
				if err != nil {
					return nil, toolError("learning_unavailable")
				}
				return res, nil
			},
		},
		{
			name:        "learning_explain",
			description: "Explain one lesson's provenance: Lesson, Evidence, Evaluation, Diff, and History (same IDs as Web and CLI).",
			schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["repo","lesson_id"],"properties":{"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"lesson_id":{"type":"string","minLength":1,"maxLength":128}}}`),
			call: func(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
				var a struct {
					Repo     string `json:"repo"`
					LessonID string `json:"lesson_id"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || a.Repo == "" || a.LessonID == "" {
					return nil, toolError("invalid_arguments: repo and lesson_id are required")
				}
				if !s.canReadLearningRepo(ctx, p, a.Repo) {
					return nil, toolError("repository_access_denied")
				}
				res, err := s.Learning.Explain(ctx, a.Repo, a.LessonID)
				if err != nil {
					return nil, toolError("lesson_not_found")
				}
				if res.Claim.ScopeType == "personal" && res.Claim.OwnerSubject != p.ID {
					return nil, toolError("personal_memory_owner_only")
				}
				return res, nil
			},
		},
		{
			name:        "learning_dispute",
			description: "Apply an immediate scoped stop_lesson or not_relevant_here containment action (never edits claim text directly).",
			schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["repo","lesson_id","action"],"properties":{"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"lesson_id":{"type":"string","minLength":1,"maxLength":128},"action":{"type":"string","enum":["not_relevant_here","stop_lesson"]},"scope":{"type":"string","enum":["run","path","lesson"]}}}`),
			call: func(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
				var a struct {
					Repo     string `json:"repo"`
					LessonID string `json:"lesson_id"`
					Action   string `json:"action"`
					Scope    string `json:"scope"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || a.Repo == "" || a.LessonID == "" || a.Action == "" {
					return nil, toolError("invalid_arguments: repo, lesson_id, and action are required")
				}
				req := LearningActionRequest{
					Action:     a.Action,
					Repository: a.Repo,
					TargetID:   a.LessonID,
					Scope:      a.Scope,
					Severity:   "ambiguous",
				}
				_, code, actor := s.authorizeLearningAction(ctx, p, req)
				if code != "" {
					return nil, toolError(code)
				}
				req.ActorSubject = actor
				res, err := s.Learning.Act(ctx, req)
				if err != nil {
					return nil, toolError("learning_action_failed")
				}
				return res, nil
			},
		},
		{
			name:        "learning_rollback",
			description: "Roll back a repository variant scope to its exact previous SHA (requires confirmed: true and maintainer standing).",
			schema:      json.RawMessage(`{"type":"object","additionalProperties":false,"required":["repo","scope_key","confirmed"],"properties":{"repo":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"scope_key":{"type":"string","minLength":1,"maxLength":160},"confirmed":{"type":"boolean"}}}`),
			call: func(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
				var a struct {
					Repo      string `json:"repo"`
					ScopeKey  string `json:"scope_key"`
					Confirmed bool   `json:"confirmed"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || a.Repo == "" || strings.TrimSpace(a.ScopeKey) == "" {
					return nil, toolError("invalid_arguments: repo, scope_key, and confirmed are required")
				}
				if !a.Confirmed {
					return nil, toolError("confirmation_required: set confirmed=true after confirming with the human")
				}
				req := LearningActionRequest{
					Action:     lclient.ActionRollbackAdaptation,
					Repository: a.Repo,
					TargetID:   a.ScopeKey,
					ScopeKey:   a.ScopeKey,
					Confirmed:  true,
				}
				_, code, actor := s.authorizeLearningAction(ctx, p, req)
				if code != "" {
					return nil, toolError(fmt.Sprintf("%s", code))
				}
				req.ActorSubject = actor
				res, err := s.Learning.Act(ctx, req)
				if err != nil {
					return nil, toolError("learning_action_failed")
				}
				return res, nil
			},
		},
	}
}
