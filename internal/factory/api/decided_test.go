// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"net/http"
	"strings"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/api"
)

func planReviewTask(name string) *factoryv1.Task {
	tk := makeActTask(name, factoryv1.PhaseAwaitingHuman, "plan_review")
	tk.Status.Plan = &factoryv1.PlanGateStatus{State: "proposed"}
	return tk
}

func splitProposedTask(name string) *factoryv1.Task {
	tk := makeActTask(name, factoryv1.PhaseEscalated, "split_proposed")
	tk.Status.Split = &factoryv1.SplitStatus{State: "proposed", Seq: 4, Of: 2}
	return tk
}

// A sponsored plan or split decision carries the chat proof word, recorded like stop's (R3); a
// human caller or a word outside signed|unsigned is refused before anything is written.
func TestPlanAndSplitRecordTheChatProof(t *testing.T) {
	env := newActEnv(t, planReviewTask("3buqdlot"), splitProposedTask("4buqdlot"), planReviewTask("5buqdlot"))
	for _, c := range []struct {
		name, token, path, body string
		code                    int
		result, act             string
	}{
		{"a signed plan approval", "slack", "/v1/tasks/3buqdlot/plans", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"approve","proof":"signed"}`, 200, api.ActPlanApproved, "plan:signed"},
		{"an unsigned split acceptance", "slack", "/v1/tasks/4buqdlot/splits", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"accept","proof":"unsigned"}`, 200, api.ActSplitAccepted, "split:unsigned"},
		{"a proof outside the vocabulary", "slack", "/v1/tasks/5buqdlot/plans", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"approve","proof":"trusted"}`, 400, "", ""},
		{"a human caller's proof", "human", "/v1/tasks/5buqdlot/plans", `{"decision":"approve","proof":"signed"}`, 400, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := postAct(t, env.srv, c.token, c.path, c.body)
			if rec.Code != c.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.code, rec.Body.String())
			}
			if c.code != http.StatusOK {
				return
			}
			if got := actResult(t, rec); got != c.result {
				t.Fatalf("result %q, want %q", got, c.result)
			}
			task := strings.Split(c.path, "/")[3]
			if got := getActTask(t, env.client, task).Annotations[factoryv1.AnnotationChatAct]; got != c.act {
				t.Fatalf("chat act %q, want %q", got, c.act)
			}
		})
	}
	if a := getActTask(t, env.client, "5buqdlot").Annotations; a[factoryv1.AnnotationPlanDecision] != "" || a[factoryv1.AnnotationChatAct] != "" {
		t.Fatalf("a refused decision wrote %v", a)
	}
}

// A plan round or a split seq takes one decision (R3): a second, from anyone over any transport,
// is answered already_decided and leaves the first in place. A new round takes a new decision.
func TestASecondDecisionForTheSameRoundIsAlreadyDecided(t *testing.T) {
	env := newActEnv(t, planReviewTask("3buqdlot"), splitProposedTask("4buqdlot"))

	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/plans", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"approve","proof":"signed"}`)); got != api.ActPlanApproved {
		t.Fatalf("first plan decision: %q", got)
	}
	first := getActTask(t, env.client, "3buqdlot").Annotations[factoryv1.AnnotationPlanDecision]
	for _, c := range []struct{ token, body string }{
		{"slack", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"approve","proof":"signed"}`},
		{"human", `{"decision":"revise","note":"keep the cache"}`},
	} {
		if got := actResult(t, postAct(t, env.srv, c.token, "/v1/tasks/3buqdlot/plans", c.body)); got != api.ActAlreadyDecided {
			t.Fatalf("second plan decision %s: %q, want %q", c.body, got, api.ActAlreadyDecided)
		}
	}
	tk := getActTask(t, env.client, "3buqdlot")
	if got := tk.Annotations[factoryv1.AnnotationPlanDecision]; got != first {
		t.Fatalf("the first decision was overwritten: %q", got)
	}
	tk.Status.Plan.Revisions = 1
	if err := env.client.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	if got := actResult(t, postAct(t, env.srv, "human", "/v1/tasks/3buqdlot/plans", `{"decision":"approve"}`)); got != api.ActPlanApproved {
		t.Fatalf("a new round's decision: %q", got)
	}

	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/4buqdlot/splits", `{"onBehalfOf":"slack:T01ABC/UMAINT","decision":"accept"}`)); got != api.ActSplitAccepted {
		t.Fatalf("first split decision: %q", got)
	}
	if got := actResult(t, postAct(t, env.srv, "human", "/v1/tasks/4buqdlot/splits", `{"decision":"decline"}`)); got != api.ActAlreadyDecided {
		t.Fatalf("second split decision: %q, want %q", got, api.ActAlreadyDecided)
	}
	if got := getActTask(t, env.client, "4buqdlot").Annotations[factoryv1.AnnotationSplitDecision]; !strings.Contains(got, `"decision":"accept"`) {
		t.Fatalf("the first split decision was overwritten: %q", got)
	}
}
