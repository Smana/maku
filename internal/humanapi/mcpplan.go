// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"cmp"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
)

// What a coding agent shows of a plan that is started as a project is (inProject). Its page shows the same steps and
// the same amount.

// agentText is what write writes, for a coding agent to show.
func (s *Server) agentText(write func(*strings.Builder, roomview.Options) error) (string, error) {
	var b strings.Builder
	err := write(&b, roomview.Options{Format: roomview.Markdown, Now: s.handoffNow(), Rooms: s.PublicURL})
	return strings.TrimRight(b.String(), "\n"), err
}

// planAnswer is handoff's answer for such a plan, once it is ready.
func (s *Server) planAnswer(res handoffResult, draft handoffDraft) (any, error) {
	text, err := s.planSteps(res.ID, *draft.Approval)
	if err != nil {
		return nil, err
	}
	next, agent := "confirm the plan to start it.", "Call start with the id "+res.ID+" now."
	if draft.Approval.Label == "" {
		next, agent = "ask someone who may start its tasks.", "Show this block and stop: the developer may start none of these tasks."
	}
	res.Project = draft.Project
	res.Text = roomview.Block(roomview.BlockIn{State: roomview.BlockPlanReady, Next: next}) + "\n\n" + text
	return blockResult{state: roomview.BlockPlanReady, block: res.Text, agent: agent, data: res}, nil
}

// planSteps is the plan by step, what its Start does, and its page.
func (s *Server) planSteps(id string, plan projectwire.Plan) (string, error) {
	return s.agentText(func(b *strings.Builder, o roomview.Options) error {
		return roomview.ProjectPlan(b, plan, s.planPage(id), o)
	})
}

// planForm asks the developer to start such a plan. It asks for nothing else: a workflow chosen here would change the
// amount that the form shows. The answer comes back with hash, so it starts that plan or none.
func (s *Server) planForm(id, hash, tip string, plan projectwire.Plan) (any, error) {
	text, err := s.planSteps(id, plan)
	if err != nil {
		return nil, err
	}
	start := map[string]any{"start": map[string]any{"type": "boolean", "title": plan.Label, "default": false}}
	return inputRequired{requests: map[string]any{formConfirm: formRequest(text+tip, []string{"start"}, start)}, state: hash}, nil
}

// planStarted is start's answer once such a plan is started. again: an earlier call did it.
func (s *Server) planStarted(draft handoffDraft, resp handoffStartResponse, again bool) (any, error) {
	var projectID, projectURL string
	if resp.Project != nil {
		projectID, projectURL = resp.Project.ID, resp.Project.URL
	}
	if projectID == "" && draft.Approval != nil {
		projectID = draft.Approval.Project.ID
	}
	page := strings.TrimRight(s.PublicURL, "/") + "/projects"
	if projectID != "" {
		page += "/" + projectID
	}
	text, err := s.agentText(func(b *strings.Builder, o roomview.Options) error {
		return roomview.ProjectStarted(b, *draft.Approval, page, o)
	})
	if err != nil {
		return nil, err
	}
	if again {
		text += "\nThis plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."
	}
	agent := "Show this block and stop."
	if projectID != "" {
		agent = "Show this block and stop. Call project with " + projectID + " when the developer asks where it stands."
	}
	return blockResult{state: roomview.BlockStarted, block: text,
		agent: agent,
		data: map[string]any{"state": string(roomview.BlockStarted), "filed": true, "started": true, "repository": resp.Repository,
			"issues": resp.Issues, "project": resp.Project, "url": cmp.Or(projectURL, resp.URL)}}, nil
}
