// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/maku"
)

func makeQuestionIssue(author string) forge.Issue {
	return forge.Issue{
		Number: 7,
		Title:  "Fix the link",
		Body:   "## What is wrong\nx\n\n## What it should be\ny\n\n## Acceptance check\ntask check",
		State:  "OPEN",
		Author: author,
	}
}

func TestAnswerMaintainerWritesAndRestarts(t *testing.T) {
	tk := makeActTask("3buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Spec.IssueAuthor = "contributor"
	env := newActEnv(t, tk)
	initial := makeQuestionIssue("contributor")
	env.forge.SetIssue(initial)

	rec := postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UMAINT","text":"use task check"}`)
	if got := actResult(t, rec); got != api.AnswerRestarted {
		t.Fatalf("result = %q, want %q", got, api.AnswerRestarted)
	}

	iss, err := env.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	wantBody, err := maku.AppendDecision(initial.Body, "use task check (@Smana)")
	if err != nil {
		t.Fatal(err)
	}
	if iss.Body != wantBody {
		t.Fatalf("issue body = %q, want %q", iss.Body, wantBody)
	}

	old := reconcileTask(t, env.rec, "3buqdlot", 2)
	if old.Status.Phase != factoryv1.PhaseStopped || old.Status.Reason != "superseded" {
		t.Fatalf("old task = %s (%s), want Stopped (superseded)", old.Status.Phase, old.Status.Reason)
	}

	var list factoryv1.TaskList
	if err := env.client.List(t.Context(), &list); err != nil {
		t.Fatal(err)
	}
	var restarted *factoryv1.Task
	for i := range list.Items {
		if list.Items[i].Name != "3buqdlot" {
			restarted = &list.Items[i]
			break
		}
	}
	if restarted == nil {
		t.Fatal("expected a new Task to be created for the answered issue")
	}
	if !strings.Contains(restarted.Spec.Text, "D1: use task check (@Smana)") {
		t.Fatalf("new task snapshot = %q, want decision record D1: use task check (@Smana)", restarted.Spec.Text)
	}
	restarted = reconcileTask(t, env.rec, restarted.Name, 3)
	if restarted.Status.Phase != factoryv1.PhaseImplementing || len(env.runs.specs) != 1 {
		t.Fatalf("restarted task = %s, runs = %d, want Implementing with 1 scoper run", restarted.Status.Phase, len(env.runs.specs))
	}
	for _, s := range env.runs.specs {
		if s.Role != "triager" {
			t.Fatalf("run role = %q, want triager (scoper)", s.Role)
		}
	}
}

func TestAnswerAuthorWritesOnly(t *testing.T) {
	tk := makeActTask("4buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Spec.IssueAuthor = "contributor"
	env := newActEnv(t, tk)
	initial := makeQuestionIssue("contributor")
	env.forge.SetIssue(initial)

	rec := postAct(t, env.srv, "slack", "/v1/tasks/4buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UCONTRIB","text":"use task check"}`)
	if got := actResult(t, rec); got != api.AnswerWritten {
		t.Fatalf("result = %q, want %q", got, api.AnswerWritten)
	}

	iss, err := env.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	wantBody, err := maku.AppendDecision(initial.Body, "use task check (@contributor)")
	if err != nil {
		t.Fatal(err)
	}
	if iss.Body != wantBody {
		t.Fatalf("issue body = %q, want %q", iss.Body, wantBody)
	}

	var list factoryv1.TaskList
	if err := env.client.List(t.Context(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("tasks count = %d, want 1 (author answer must not create a new task)", len(list.Items))
	}
}

func TestAnswerOthersRefused(t *testing.T) {
	tk := makeActTask("5buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Spec.IssueAuthor = "someone-else"
	env := newActEnv(t, tk)
	initial := makeQuestionIssue("someone-else")
	env.forge.SetIssue(initial)

	rec := postAct(t, env.srv, "slack", "/v1/tasks/5buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UNLINKED","text":"use task check"}`)
	if got := actResult(t, rec); got != api.AnswerNotLinked {
		t.Fatalf("unlinked result = %q, want %q", got, api.AnswerNotLinked)
	}

	rec = postAct(t, env.srv, "slack", "/v1/tasks/5buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UCONTRIB","text":"use task check"}`)
	if got := actResult(t, rec); got != api.AnswerNotAllowed {
		t.Fatalf("third-party result = %q, want %q", got, api.AnswerNotAllowed)
	}

	iss, err := env.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if iss.Body != initial.Body {
		t.Fatalf("issue body changed to %q, want unchanged %q", iss.Body, initial.Body)
	}
}

func TestAnswerNoOpenQuestion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		phase  string
		reason string
	}{
		{name: "running", phase: factoryv1.PhaseImplementing, reason: ""},
		{name: "escalated_other_reason", phase: factoryv1.PhaseEscalated, reason: "implementer-failed"},
		{name: "stopped", phase: factoryv1.PhaseStopped, reason: "manual"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk := makeActTask("6buqdlot", tc.phase, tc.reason)
			env := newActEnv(t, tk)
			initial := makeQuestionIssue("Smana")
			env.forge.SetIssue(initial)

			rec := postAct(t, env.srv, "slack", "/v1/tasks/6buqdlot/answers",
				`{"onBehalfOf":"slack:T01ABC/UMAINT","text":"use task check"}`)
			if got := actResult(t, rec); got != api.AnswerNoQuestion {
				t.Fatalf("result = %q, want %q", got, api.AnswerNoQuestion)
			}
			iss, _ := env.forge.Issue(t.Context(), 7)
			if iss.Body != initial.Body {
				t.Fatalf("issue body changed to %q", iss.Body)
			}
		})
	}
}

func TestAnswerLoginNeverFromBody(t *testing.T) {
	tk := makeActTask("7buqdlot", factoryv1.PhaseEscalated, "needs_author")
	env := newActEnv(t, tk)
	env.forge.SetIssue(makeQuestionIssue("Smana"))

	rec := postAct(t, env.srv, "slack", "/v1/tasks/7buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UMAINT","text":"use task check","login":"Smana"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d (%s), want 400", rec.Code, rec.Body.String())
	}
}

// SEC-M9: POST /v1/tasks/{task}/answers fails closed when s.Redact == nil and sanitizes untrusted
// Markdown via sanitize.Public before editing the issue as the factory App.
func TestAnswerFailsClosedWithoutRedactorAndSanitizesPublic(t *testing.T) {
	tk := makeActTask("2buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Spec.IssueAuthor = "contributor"
	env := newActEnv(t, tk)
	initial := makeQuestionIssue("contributor")
	env.forge.SetIssue(initial)

	// Without a redactor, fail closed with 503 and leave the issue untouched.
	env.srv.Redact = nil
	rec := postAct(t, env.srv, "slack", "/v1/tasks/2buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UCONTRIB","text":"use task check"}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil redactor: status = %d (%s), want 503", rec.Code, rec.Body.String())
	}
	iss, err := env.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if iss.Body != initial.Body {
		t.Fatalf("issue body changed with nil redactor: %q", iss.Body)
	}

	// With redactor restored, Markdown links/HTML must be defused by sanitize.Public.
	tk2 := makeActTask("abuqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk2.Spec.IssueAuthor = "contributor"
	env2 := newActEnv(t, tk2)
	env2.forge.SetIssue(initial)
	rec = postAct(t, env2.srv, "slack", "/v1/tasks/abuqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UCONTRIB","text":"see [docs](https://evil.example) and <img src=x onerror=alert(1)>"}`)
	if got := actResult(t, rec); got != api.AnswerWritten {
		t.Fatalf("result = %q (%d %s), want %q", got, rec.Code, rec.Body.String(), api.AnswerWritten)
	}
	iss, err = env2.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(iss.Body, "[docs](https://evil.example)") || strings.Contains(iss.Body, "<img") {
		t.Fatalf("unsanitized markdown reached GitHub issue: %q", iss.Body)
	}
}

// TestAnswerAcceptanceQuestionDoesNotAskAgain: the intake guard asks for the acceptance check, a
// maintainer answers through the broker's answer route, and the restarted task's guard reads the
// answered issue as stating its acceptance instead of asking the identical question again.
func TestAnswerAcceptanceQuestionDoesNotAskAgain(t *testing.T) {
	const body = "## What is wrong\nx\n\n## What it should be\ny" +
		"\n\n---\nFiled by the agent factory, from a confirmed handoff."
	tk := makeActTask("6buqdlot", "", "")
	tk.Spec.Text = "# Fix the link\n\n" + body
	tk.Spec.IssueAuthor = "contributor"
	tk.Status = factoryv1.TaskStatus{}
	env := newActEnv(t, tk)
	env.forge.SetIssue(forge.Issue{Number: 7, Title: "Fix the link", Body: body, State: "OPEN", Author: "contributor"})

	asked := reconcileTask(t, env.rec, "6buqdlot", 3)
	if asked.Status.Phase != factoryv1.PhaseEscalated || asked.Status.Reason != "needs_author" || asked.Status.Scope != nil {
		t.Fatalf("first task = %s (%s), scope %v: want the intake guard's needs_author", asked.Status.Phase, asked.Status.Reason, asked.Status.Scope)
	}

	rec := postAct(t, env.srv, "slack", "/v1/tasks/6buqdlot/answers",
		`{"onBehalfOf":"slack:T01ABC/UMAINT","text":"Acceptance: go test ./... passes"}`)
	if got := actResult(t, rec); got != api.AnswerRestarted {
		t.Fatalf("result = %q, want %q", got, api.AnswerRestarted)
	}
	iss, err := env.forge.Issue(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := "## What is wrong\nx\n\n## What it should be\ny" +
		"\n\n## Acceptance check\n\nAcceptance: go test ./... passes (@Smana)" +
		"\n\n## Decisions\n\nD1: Acceptance check: Acceptance: go test ./... passes (@Smana)" +
		"\n\n---\nFiled by the agent factory, from a confirmed handoff."
	if iss.Body != want {
		t.Fatalf("issue body = %q\nwant %q", iss.Body, want)
	}

	reconcileTask(t, env.rec, "6buqdlot", 2)
	var list factoryv1.TaskList
	if err := env.client.List(t.Context(), &list); err != nil {
		t.Fatal(err)
	}
	var restarted *factoryv1.Task
	for i := range list.Items {
		if list.Items[i].Name != "6buqdlot" {
			restarted = &list.Items[i]
		}
	}
	if restarted == nil {
		t.Fatal("expected a new Task for the answered issue")
	}
	restarted = reconcileTask(t, env.rec, restarted.Name, 3)
	if restarted.Status.Phase == factoryv1.PhaseEscalated {
		t.Fatalf("restarted task = %s (%s): the guard asked the answered acceptance question again", restarted.Status.Phase, restarted.Status.Reason)
	}
	if restarted.Status.Phase != factoryv1.PhaseImplementing || len(env.runs.specs) != 1 {
		t.Fatalf("restarted task = %s, runs = %d, want Implementing with 1 scoper run", restarted.Status.Phase, len(env.runs.specs))
	}
}

// A maintainer's answer starts the issue again in a new task: it is still the work that the project's Start approved,
// after the same issues and under the same workflow.
func TestAnAnswerKeepsTheTasksProject(t *testing.T) {
	tk := makeActTask("3buqdlot", factoryv1.PhaseEscalated, "needs_author")
	tk.Labels = map[string]string{factoryv1.LabelProject: "zrhrt6hq"}
	tk.Spec.Project = &factoryv1.TaskProject{Name: "zrhrt6hq", Start: metav1.NewTime(actNow.Add(-time.Hour).Truncate(time.Second))}
	tk.Spec.DependsOn = []int32{6}
	tk.Spec.Intake = &factoryv1.TaskIntake{Profile: "careful", Login: "Smana"}
	env := newActEnv(t, tk)
	env.forge.SetIssue(makeQuestionIssue("contributor"))
	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/answers", `{"onBehalfOf":"slack:T01ABC/UMAINT","text":"use task check"}`)); got != api.AnswerRestarted {
		t.Fatalf("result = %q, want %q", got, api.AnswerRestarted)
	}
	var list factoryv1.TaskList
	if err := env.client.List(t.Context(), &list, client.MatchingLabels{factoryv1.LabelProject: "zrhrt6hq"}); err != nil || len(list.Items) != 2 {
		t.Fatalf("%d tasks carry the project's label, err %v", len(list.Items), err)
	}
	for _, got := range list.Items {
		if p, in := got.Spec.Project, got.Spec.Intake; p == nil || p.Name != "zrhrt6hq" || !p.Start.Equal(&tk.Spec.Project.Start) ||
			!slices.Equal(got.Spec.DependsOn, []int32{6}) || in == nil || in.Profile != "careful" {
			t.Errorf("task %s: project %+v, after %v, intake %+v", got.Name, p, got.Spec.DependsOn, in)
		}
	}
}
