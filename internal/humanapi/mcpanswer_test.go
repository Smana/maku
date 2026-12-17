// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

type fakeAnswers struct {
	texts  []string
	result string
}

func (f *fakeAnswers) AnswerTaskHuman(_ context.Context, _, text, _ string) (string, error) {
	f.texts = append(f.texts, text)
	return f.result, nil
}

func answerRig(fa *fakeAnswers, l *actLog) option {
	return func(s *Server, h *fanout.Hub, v *hubView) {
		actorOn(l)(s, h, v)
		s.Actor.Answers, s.Actor.RoomActs = fa, []string{"answer"}
		handoffScope(&envelope.Scope{State: envelope.ScopeQuestion, Question: "Which API version?", Assumptions: []string{"v2"}})(s, h, v)
	}
}
func newAnswerLog() *actLog {
	return &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}}
}
func lastSource(l *actLog) string {
	var p struct{ Kind, Source string }
	if d := l.last(); json.Unmarshal(d.Payload, &p) == nil && p.Kind == "answer" {
		return p.Source
	}
	return ""
}

func TestMCPAnswer(t *testing.T) {
	own := viaMCP("own", "X-Test-Token", "tok-own")
	args := map[string]any{"task": roomID}
	fa, l := &fakeAnswers{result: "answered_restarted"}, newAnswerLog()
	e := setup(t, mcpDirectOn, answerRig(fa, l))
	_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args}, formCaps)
	res, _, _ := result28(out)
	if res["resultType"] != "input_required" || len(fa.texts) != 0 {
		t.Fatalf("%v", out)
	}
	_, out = rpc28(t, e, own, "tools/call", map[string]any{"name": "answer", "arguments": args, "inputResponses": map[string]any{"answer": map[string]any{"action": "accept", "content": map[string]any{"answer": " v3 ", "send": true}}}}, formCaps)
	_, sc, _ := result28(out)
	if sc["answered"] != true || sc["restarted"] != true || len(fa.texts) != 1 || fa.texts[0] != "v3" || lastSource(l) != "form" {
		t.Fatalf("%v %v %q", out, fa.texts, lastSource(l))
	}
	fa, l = &fakeAnswers{result: "answered"}, newAnswerLog()
	plain := setup(t, mcpDirectOn, answerRig(fa, l))
	asked := call(t, plain, own, "answer", args)
	if asked.isError || len(fa.texts) != 0 {
		t.Fatalf("%+v", asked)
	}
	got := call(t, plain, own, "answer", map[string]any{"task": roomID, "text": "v3"})
	if got.isError || fa.texts[0] != "v3" || lastSource(l) != "relayed" {
		t.Fatalf("%+v", got)
	}
}
