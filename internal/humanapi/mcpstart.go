// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

const startDescription = "File a checked handoff after the developer confirms in a form."

var startSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id","repository"],"properties":{"id":{"type":"string","minLength":1,"maxLength":128},"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},"workflow":{"type":"string","maxLength":63}}}`)

type startToolArgs struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Workflow   string `json:"workflow"`
}

func (s *Server) startToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Start, call: s.startTool, description: startDescription, schema: startSchema}
}
func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a startToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || strings.TrimSpace(a.ID) == "" || len(a.ID) > 128 || !repositoryRE.MatchString(a.Repository) {
		return nil, toolError("invalid_arguments: id and repository (owner/name) are required")
	}
	var wf *string
	if w := strings.TrimSpace(a.Workflow); w != "" {
		wf = &w
	}
	// Check first without mutating: for a plan in a project, workflow is not read here (the developer
	// changes each issue's workflow on the plan's page).
	checked, draft, err := s.handoffCheckFor(ctx, p, a.ID, handoffChange{}, "")
	if err != nil {
		return nil, err
	}
	if wf != nil && draft.Approval == nil {
		checked, draft, err = s.handoffCheckFor(ctx, p, a.ID, handoffChange{Workflow: wf}, "")
		if err != nil {
			return nil, err
		}
	}
	if !strings.EqualFold(draft.Repository, a.Repository) {
		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository)
	}
	begun, left := startBegun(draft, checked.Plan)
	switch plan := draft.Approval; {
	case len(draft.Filed) > 0 && !left && plan != nil:
		return s.planStarted(draft, filedResponse(draft), true)
	case len(draft.Filed) > 0 && !left:
		return s.startedResult(ctx, p, draft, filedResponse(draft), roomview.BlockIn{
			Lines: []string{"This plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."},
		}), nil
	case begun: // the developer confirmed it once, and the plan cannot change: the rest needs no second form
		return s.startConfirmed(ctx, p, a.ID, draft, handoffStartIn{})
	case plan != nil && plan.Label == "": // there is nothing to confirm
		return nil, toolError(cmp.Or(checked.CanStartWhy, startNotMaintainer) + ": " + strings.Join(plan.Does, " "))
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			cmd := "maku start --plan " + a.ID
			block := roomview.Block(roomview.BlockIn{
				State:   roomview.BlockUnchanged,
				Outcome: "not_started",
				Title:   draft.Title,
				Lines:   []string{"This agent cannot show Maku's confirmation, so nothing was filed. The plan is kept."},
				Next:    "run this in a terminal to confirm and start it:",
				Command: cmd,
			})
			return blockResult{
				state: roomview.BlockUnchanged,
				block: block,
				data:  map[string]any{"state": string(roomview.BlockUnchanged), "code": "needs_confirmation", "filed": false, "command": cmd},
			}, nil
		}
		if draft.Approval != nil {
			return s.planForm(a.ID, checked.Hash, startTipLine(s.startTip(ctx, p, draft.Repository)), *draft.Approval)
		}
		return s.startForm(ctx, p, checked, draft)
	}
	s.settleForm(key)
	if start, _ := formBool(ans.Content["start"]); ans.Action != "accept" || !start {
		why, line := "the developer did not confirm ("+formAction(ans.Action)+")", "Nothing was filed. The plan is kept."
		if len(draft.Filed) > 0 {
			line = "Nothing more was filed. The plan is kept."
		}
		block := roomview.Block(roomview.BlockIn{
			State:   roomview.BlockUnchanged,
			Outcome: "not_started",
			Title:   draft.Title,
			Lines:   []string{line},
		})
		return blockResult{
			state: roomview.BlockUnchanged,
			block: block,
			data:  map[string]any{"state": string(roomview.BlockUnchanged), "filed": false, "why": why},
		}, nil
	}
	if draft.Approval != nil {
		return s.startConfirmed(ctx, p, a.ID, draft, handoffStartIn{Hash: cmp.Or(c.state, checked.Hash)})
	}
	in := handoffStartIn{Hash: checked.Hash, Workflow: wf}
	if chosen := formString(ans.Content["workflow"]); chosen != "" {
		in.Workflow, in.Hash = &chosen, ""
	}
	if pf, ok := formBool(ans.Content["plan_first"]); ok {
		was := len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst
		if pf != was {
			outcome := "change"
			if pf {
				outcome = intake.OutcomePlanFirst
			}
			in.Outcome, in.Hash = &outcome, ""
		}
	}
	return s.startConfirmed(ctx, p, a.ID, draft, in)
}

// startBegun is how far an earlier start of a plan went. left is whether a start has something to do, and begun
// whether it goes on with one in a project: the App filed its umbrella issue, or an issue of it.
func startBegun(draft handoffDraft, plan intake.Plan) (begun, left bool) {
	if draft.Approval == nil {
		return false, len(draft.Filed) < len(slicesToFile(draft, plan))
	}
	left = !draft.Approval.Started
	return left && (makesProject(plan) && draft.Project != nil ||
		slices.ContainsFunc(draft.Filed, func(f handoffFiled) bool { return f.ToStart })), left
}

// startConfirmed starts the plan that the developer confirmed. One call may not have time for a plan in a
// project: the answer then tells the agent to call again.
func (s *Server) startConfirmed(ctx context.Context, p authn.Principal, id string, draft handoffDraft, in handoffStartIn) (any, error) {
	resp, no := s.startHandoff(ctx, p, id, in)
	switch {
	case no != nil && no.err != nil:
		return nil, no.err
	case no != nil:
		return nil, toolError(no.code + ": " + no.message)
	case resp.More:
		return startGoesOn(draft, resp), nil
	case draft.Approval != nil:
		return s.planStarted(draft, resp, false)
	}
	return s.startedResult(ctx, p, draft, resp, roomview.BlockIn{
		Status:  "Planning",
		Elapsed: time.Second,
		Next:    "Maku plans, writes and reviews it. You are asked only if it needs you.",
	}), nil
}

// startGoesOn is start's answer while there is more to file, link or start.
func startGoesOn(draft handoffDraft, resp handoffStartResponse) blockResult {
	filed := make([]handoffFiled, len(resp.Issues))
	for i, is := range resp.Issues {
		filed[i] = handoffFiled{Repository: is.Repository, Issue: is.Issue}
	}
	said := "The project's umbrella issue is filed."
	if len(filed) > 0 {
		said = filedCount(filed, len(draft.Issues))
	}
	title := draft.Title
	if draft.Approval != nil {
		title = draft.Approval.Project.Title
	}
	return blockResult{
		state: roomview.BlockStarted,
		block: roomview.Block(roomview.BlockIn{State: roomview.BlockStarted, Status: "Filing the plan", Title: title, Lines: []string{said}}),
		agent: "This start is not over: call start again now, with the same id and repository. The developer is not asked again.",
		data: map[string]any{"state": string(roomview.BlockStarted), "filed": false, "started": false, "more": true,
			"repository": resp.Repository, "issues": resp.Issues, "project": resp.Project},
	}
}

// filedResponse is a start's answer for a plan whose every issue is filed already.
func filedResponse(draft handoffDraft) handoffStartResponse {
	resp := handoffStartResponse{Repository: draft.Repository, Issue: draft.Filed[0].Issue, URL: draft.Filed[0].URL, Project: draft.Project}
	for _, f := range draft.Filed {
		resp.Issues = append(resp.Issues, handoffStartIssue{Index: f.Index, Repository: f.Repository, Issue: f.Issue, URL: f.URL, Labels: []string{}})
	}
	return resp
}

// startedResult is start's answer once the plan is filed: block says what is new, and the plan's first
// issue heads it.
func (s *Server) startedResult(ctx context.Context, p authn.Principal, draft handoffDraft, resp handoffStartResponse, block roomview.BlockIn) blockResult {
	const followHint = "Follow this task with wait if your client can run it in the background; otherwise stop here."
	out := map[string]any{
		"state":      string(roomview.BlockStarted),
		"filed":      true,
		"started":    true,
		"url":        resp.URL,
		"issue":      resp.Issue,
		"repository": resp.Repository,
		"next":       followHint,
	}
	if len(resp.Issues) > 1 {
		out["issues"] = resp.Issues
	}
	if resp.Link != "" {
		out["link"] = resp.Link
	}
	if resp.Project != nil {
		out["project"] = resp.Project
	}
	block.State, block.Title, block.Issue, block.PageURL = roomview.BlockStarted, draft.Title, resp.Issue, resp.URL
	block.Waiting = s.otherWaitingCount(ctx, p, "")
	return blockResult{state: roomview.BlockStarted, block: roomview.Block(block), agent: followHint, data: out}
}

func (s *Server) startForm(ctx context.Context, p authn.Principal, checked planChecked, draft handoffDraft) (any, error) {
	text, _, err := s.planText(ctx, p, "", checked.Plan, false)
	if err != nil {
		return nil, err
	}
	if len(draft.Filed) > 0 { // what is filed settles the workflow and the outcome: only the rest is asked about
		question := filedCount(draft.Filed, len(slicesToFile(draft, checked.Plan))) + " File the rest on " + draft.Repository + "?\n\n" + text
		rest := map[string]any{"start": map[string]any{"type": "boolean", "title": "File the rest", "default": false}}
		return inputRequired{requests: map[string]any{formConfirm: formRequest(question, []string{"start"}, rest)}}, nil
	}
	props := map[string]any{"start": map[string]any{"type": "boolean", "title": "File and start", "default": false}, "plan_first": map[string]any{"type": "boolean", "title": "Plan first", "default": len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst}}
	if len(draft.WorkflowChoices) > 1 {
		names, costs := make([]string, 0, len(draft.WorkflowChoices)), make([]string, 0, len(draft.WorkflowChoices))
		for _, wc := range draft.WorkflowChoices {
			names = append(names, wc.Name)
			if cost := costLine(s.planCost(checked.Plan, wc)); cost != "" {
				costs = append(costs, wc.Name+" "+cost)
			}
		}
		props["workflow"] = map[string]any{"type": "string", "title": "Workflow", "description": strings.Join(costs, "; "), "enum": names}
	}
	tip := startTipLine(s.startTip(ctx, p, draft.Repository))
	return inputRequired{requests: map[string]any{formConfirm: formRequest("File and start this plan on "+draft.Repository+"?\n\n"+text+tip, []string{"start"}, props)}}, nil
}
