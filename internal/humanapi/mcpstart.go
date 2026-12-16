// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/mcpwire"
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
	checked, draft, err := s.handoffCheckFor(ctx, p, a.ID, wf, nil, "")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(draft.Repository, a.Repository) {
		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository)
	}
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			return nil, toolError("needs_confirmation: the developer can file this plan with:\n" + startCommand(draft))
		}
		return s.startForm(ctx, p, checked, draft)
	}
	s.settleForm(key)
	if start, _ := formBool(ans.Content["start"]); ans.Action != "accept" || !start {
		return map[string]any{"filed": false, "why": "the developer did not confirm (" + formAction(ans.Action) + ")"}, nil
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
	resp, no := s.startHandoff(ctx, p, a.ID, in)
	switch {
	case no != nil && no.err != nil:
		return nil, no.err
	case no != nil:
		return nil, toolError(no.code + ": " + no.message)
	}
	out := map[string]any{"filed": true, "started": true, "url": resp.URL, "issue": resp.Issue, "repository": resp.Repository, "next": "call wait with no task to follow this work"}
	if len(resp.Issues) > 1 {
		out["issues"] = resp.Issues
	}
	return out, nil
}
func (s *Server) startForm(ctx context.Context, p authn.Principal, checked planChecked, draft handoffDraft) (any, error) {
	text, err := renderHandoffPlan(checked.Plan, s.handoffWorkflowName(ctx, p, "", checked.Plan), false, s.handoffNow())
	if err != nil {
		return nil, err
	}
	props := map[string]any{"start": map[string]any{"type": "boolean", "title": "File and start", "default": false}, "plan_first": map[string]any{"type": "boolean", "title": "Plan first", "default": len(checked.Plan.Issues) > 0 && checked.Plan.Issues[0].Outcome == intake.OutcomePlanFirst}}
	if len(draft.WorkflowChoices) > 1 {
		names := make([]string, 0, len(draft.WorkflowChoices))
		for _, wc := range draft.WorkflowChoices {
			names = append(names, wc.Name)
		}
		props["workflow"] = map[string]any{"type": "string", "title": "Workflow", "enum": names}
	}
	return inputRequired{requests: map[string]any{formConfirm: formRequest("File and start this plan on "+draft.Repository+"?\n\n"+text, []string{"start"}, props)}}, nil
}
func startCommand(d handoffDraft) string {
	eof := "BODY_EOF"
	for i := 1; strings.Contains("\n"+d.Body+"\n", "\n"+eof+"\n"); i++ {
		eof = fmt.Sprintf("BODY_EOF_%d", i)
	}
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
	return fmt.Sprintf("gh issue create --repo=%s --title=%s --body-file=- <<'%s'\n%s\n%s\n", d.Repository, quote(d.Title), eof, strings.TrimRight(d.Body, "\n"), eof)
}
