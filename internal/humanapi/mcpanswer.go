// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/roomview"
)

const formAnswerKey = "answer"
const answerDescription = "Answer a task's question in a developer form, or return the question as text."
const maxAnswerArg = 16384

var answerSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],"properties":{"task":{"type":"string","minLength":1,"description":"the room's id, #<issue>, PR #<n>, a bare number or a fragment of its title"},"text":{"type":"string","maxLength":16384}}}`)

type answerToolArgs struct {
	Task string `json:"task"`
	Text string `json:"text"`
}

func (s *Server) answerToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Answer, call: s.answerTool, description: answerDescription, schema: answerSchema}
}

func (s *Server) answerTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a answerToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || len(a.Text) > maxAnswerArg {
		return nil, toolError("invalid_arguments: task is a task id, and text is at most 16384 bytes")
	}
	id, err := s.resolveTaskRef(ctx, p, a.Task)
	if err != nil {
		return nil, err
	}
	if !envelope.ValidID(id) {
		return nil, toolError("invalid_arguments: task is a task id, and text is at most 16384 bytes")
	}
	a.Task = id
	since, _ := parseBriefSince("", s.now())
	env, err := s.readTask(ctx, a.Task, p, since)
	if _, restricted := errors.AsType[restrictedRoom](err); restricted {
		return nil, toolError("not_permitted: answer on the room page")
	}
	if err != nil {
		return nil, err
	}
	if q := env.Question; q != nil && strings.TrimSpace(q.Text) != "" {
		return s.answerQuestion(ctx, p, a, *q)
	}
	return s.answerNote(ctx, p, a)
}

func (s *Server) answerQuestion(ctx context.Context, p authn.Principal, a answerToolArgs, q briefQuestion) (any, error) {
	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Answer, a.Task)
	recommended := strings.TrimSpace(q.Recommended)
	if ans, ok := c.form(formAnswerKey); ok {
		s.settleForm(key)
		if send, _ := formBool(ans.Content["send"]); ans.Action != "accept" || !send {
			block := roomview.Block(roomview.BlockIn{
				State:   roomview.BlockUnchanged,
				Outcome: "not_answered",
				Lines:   []string{"Nothing was written."},
				PageURL: s.PublicURL + "/r/" + a.Task,
			})
			return blockResult{
				state: roomview.BlockUnchanged,
				block: block,
				data:  map[string]any{"state": string(roomview.BlockUnchanged), "task": a.Task, "answered": false, "restarted": false},
			}, nil
		}
		text := formString(ans.Content["answer"])
		if text == "" {
			text = recommended
		}
		return s.sendAnswer(ctx, p, a.Task, text, ViaMCPForm, "form")
	}
	show, abandoned := s.offerForm(c, key)
	if abandoned {
		s.countQuestion(ctx, "form", "abandoned")
	}
	if show {
		msg := "Task " + a.Task + " asks:\n\n" + q.Text + "\n\nRecommendation:\n" + q.Recommended
		return inputRequired{requests: map[string]any{formAnswerKey: formRequest(msg, []string{"answer", "send"}, map[string]any{
			"answer": map[string]any{"type": "string", "title": "Your one-line answer (blank accepts the recommendation)"},
			"send":   map[string]any{"type": "boolean", "title": "Send this answer", "default": false}})}}, nil
	}
	if strings.TrimSpace(a.Text) != "" {
		return s.sendAnswer(ctx, p, a.Task, a.Text, ViaMCP, "text")
	}
	text := "Task " + a.Task + " asks its developer a question. Ask them, as it is:\n\n" + taskQuote(q.Text)
	if recommended != "" {
		text += "\n\nRecommendation: " + taskQuote(recommended)
	}
	return viewResult{text: text, data: map[string]any{"task": a.Task, "answered": false, "untrusted": true, "question": q, "next": "ask the developer, then call answer with their one-line text"}}, nil
}

func (s *Server) sendAnswer(ctx context.Context, p authn.Principal, task, text, via, mode string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsAny(text, "\r\n") {
		return nil, toolError("invalid_answer: an answer is one non-blank line")
	}
	ack, err := s.mcpActVia(ctx, p, task, Action{Kind: "answer", Text: text}, via)
	if err != nil {
		return nil, err
	}
	s.countQuestion(ctx, mode, "answered")
	var res struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(ack.Result, &res)
	const followHint = "Follow this task with wait if your client can run it in the background; otherwise stop here."
	out := map[string]any{
		"state":     string(roomview.BlockRunning),
		"task":      task,
		"answered":  true,
		"restarted": res.Result == "answered_restarted",
		"next":      followHint,
	}
	block := roomview.Block(roomview.BlockIn{
		State:   roomview.BlockRunning,
		Status:  "Your answer was recorded.",
		PageURL: s.PublicURL + "/r/" + task,
		Waiting: s.otherWaitingCount(ctx, p, task),
	})
	return blockResult{state: roomview.BlockRunning, block: block, agent: followHint, data: out}, nil
}

func (s *Server) answerNote(ctx context.Context, p authn.Principal, a answerToolArgs) (any, error) {
	note := strings.TrimSpace(a.Text)
	if note == "" {
		return nil, toolError("no_question: pass text to leave a note")
	}
	c, key := mcpClientFrom(ctx), formKey(p, "note", a.Task)
	ans, answered := c.form(formConfirm)
	if !answered {
		if show, _ := s.offerForm(c, key); !show {
			cmd := fmt.Sprintf("maku answer %s %q", a.Task, note)
			block := roomview.Block(roomview.BlockIn{
				State:   roomview.BlockUnchanged,
				Outcome: "not_answered",
				Lines:   []string{"This agent cannot show Maku's confirmation, so nothing was written."},
				Next:    "run this in a terminal to send it:",
				Command: cmd,
				PageURL: s.PublicURL + "/r/" + a.Task,
			})
			return blockResult{
				state: roomview.BlockUnchanged,
				block: block,
				data:  map[string]any{"state": string(roomview.BlockUnchanged), "code": "needs_confirmation", "task": a.Task, "queued": false, "command": cmd},
			}, nil
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest("Leave this note for the next run?\n\n"+note, []string{"send"}, map[string]any{"send": map[string]any{"type": "boolean", "default": false}})}}, nil
	}
	s.settleForm(key)
	if send, _ := formBool(ans.Content["send"]); ans.Action != "accept" || !send {
		block := roomview.Block(roomview.BlockIn{
			State:   roomview.BlockUnchanged,
			Outcome: "not_answered",
			Lines:   []string{"Nothing was written."},
			PageURL: s.PublicURL + "/r/" + a.Task,
		})
		return blockResult{
			state: roomview.BlockUnchanged,
			block: block,
			data:  map[string]any{"state": string(roomview.BlockUnchanged), "task": a.Task, "queued": false},
		}, nil
	}
	ack, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "message", Delivery: "queued", Text: note})
	if err != nil {
		return nil, err
	}
	block := roomview.Block(roomview.BlockIn{
		State:   roomview.BlockRunning,
		Status:  "Your note was recorded.",
		PageURL: s.PublicURL + "/r/" + a.Task,
		Waiting: s.otherWaitingCount(ctx, p, a.Task),
	})
	return blockResult{
		state: roomview.BlockRunning,
		block: block,
		data:  map[string]any{"state": string(roomview.BlockRunning), "task": a.Task, "queued": ack.Seq},
	}, nil
}

func (s *Server) countQuestion(ctx context.Context, mode, outcome string) {
	if s.Metrics != nil {
		s.Metrics.MCPQuestion(ctx, mode, outcome)
	}
}
