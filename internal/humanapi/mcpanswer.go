// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
)

const formAnswerKey = "answer"
const answerDescription = "Answer a task's question in a developer form, or return the question as text."
const maxAnswerArg = 16384

var answerSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["task"],"properties":{"task":{"type":"string","pattern":"^[a-z2-7]{8}$"},"text":{"type":"string","maxLength":16384}}}`)

type answerToolArgs struct {
	Task string `json:"task"`
	Text string `json:"text"`
}

func (s *Server) answerToolEntry() mcpTool {
	return mcpTool{name: mcpwire.Answer, call: s.answerTool, description: answerDescription, schema: answerSchema}
}

func (s *Server) answerTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
	var a answerToolArgs
	if mcpwire.DecodeArgs(args, &a) != nil || !envelope.ValidID(a.Task) || len(a.Text) > maxAnswerArg {
		return nil, toolError("invalid_arguments: task is a task id, and text is at most 16384 bytes")
	}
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
			return map[string]any{"task": a.Task, "answered": false, "restarted": false}, nil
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
	out := map[string]any{"task": task, "answered": true, "restarted": res.Result == "answered_restarted"}
	out["next"] = "call wait to follow the task"
	return out, nil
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
			return nil, toolError("needs_confirmation: a developer must confirm the note")
		}
		return inputRequired{requests: map[string]any{formConfirm: formRequest("Leave this note for the next run?\n\n"+note, []string{"send"}, map[string]any{"send": map[string]any{"type": "boolean", "default": false}})}}, nil
	}
	s.settleForm(key)
	if send, _ := formBool(ans.Content["send"]); ans.Action != "accept" || !send {
		return map[string]any{"task": a.Task, "queued": false}, nil
	}
	ack, err := s.mcpAct(ctx, p, a.Task, Action{Kind: "message", Delivery: "queued", Text: note})
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": a.Task, "queued": ack.Seq}, nil
}

func (s *Server) countQuestion(ctx context.Context, mode, outcome string) {
	if s.Metrics != nil {
		s.Metrics.MCPQuestion(ctx, mode, outcome)
	}
}
