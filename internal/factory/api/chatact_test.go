// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"net/http"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// A sponsored stop, retry or answer carries the chat proof word, and the task records it beside
// the act (v5 §3.1, I7); a word outside signed|unsigned is refused before anything is written, and
// a request without one records nothing (the legacy Slack routes, R3).
func TestChatActProofIsRecordedOnTheTask(t *testing.T) {
	running := makeActTask("3buqdlot", factoryv1.PhaseImplementing, "")
	escalated := makeActTask("4buqdlot", factoryv1.PhaseEscalated, "agent_error")
	legacy := makeActTask("5buqdlot", factoryv1.PhaseImplementing, "")
	env := newActEnv(t, running, escalated, legacy)

	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/stops", `{"onBehalfOf":"slack:T01ABC/UMAINT","proof":"signed"}`)); got != "stopped" {
		t.Fatalf("stop: %q", got)
	}
	if got := getActTask(t, env.client, "3buqdlot").Annotations[factoryv1.AnnotationChatAct]; got != "stop:signed" {
		t.Fatalf("stop recorded %q", got)
	}
	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/4buqdlot/retries", `{"onBehalfOf":"slack:T01ABC/UMAINT","proof":"unsigned"}`)); got != "retried" {
		t.Fatalf("retry: %q", got)
	}
	if got := getActTask(t, env.client, "4buqdlot").Annotations[factoryv1.AnnotationChatAct]; got != "retry:unsigned" {
		t.Fatalf("retry recorded %q", got)
	}
	if rec := postAct(t, env.srv, "slack", "/v1/tasks/5buqdlot/stops", `{"onBehalfOf":"slack:T01ABC/UMAINT","proof":"trusted"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a proof outside the vocabulary: %d", rec.Code)
	}
	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/5buqdlot/stops", `{"onBehalfOf":"slack:T01ABC/UMAINT"}`)); got != "stopped" {
		t.Fatalf("legacy stop: %q", got)
	}
	if a := getActTask(t, env.client, "5buqdlot").Annotations; a[factoryv1.AnnotationChatAct] != "" {
		t.Fatalf("a legacy stop recorded a chat act: %v", a)
	}
}

func TestChatAnswerProofIsRecordedOnTheTask(t *testing.T) {
	tk := makeActTask("4buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Spec.IssueAuthor = "contributor"
	env := newActEnv(t, tk)
	env.forge.SetIssue(makeQuestionIssue("contributor"))
	rec := postAct(t, env.srv, "slack", "/v1/tasks/4buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UCONTRIB","text":"use task check","proof":"signed"}`)
	if got := actResult(t, rec); got != "answered" {
		t.Fatalf("answer: %q", got)
	}
	if got := getActTask(t, env.client, "4buqdlot").Annotations[factoryv1.AnnotationChatAct]; got != "answer:signed" {
		t.Fatalf("answer recorded %q", got)
	}
}
