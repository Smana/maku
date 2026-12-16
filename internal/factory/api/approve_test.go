// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const approvedHead = "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"

func reviewingTask(name string) *factoryv1.Task {
	tk := cancelTask(name)
	tk.Status.Phase = factoryv1.PhaseReviewing
	tk.Status.PullRequest = &factoryv1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", HeadSHA: approvedHead}
	return tk
}

// D16: maku approve's route is a maintainer's with write, names a full head, and only annotates the
// task so it is read at once.
func TestTheApprovalsRouteAnnotatesTheTask(t *testing.T) {
	env := cancelEnv(t, reviewingTask("3buqdlot"))
	body := `{"head":"` + approvedHead + `"}`
	if got := actResult(t, postAct(t, env.srv, "requester", "/v1/tasks/3buqdlot/approvals", body)); got != "not_maintainer" {
		t.Fatalf("the requester, no maintainer: %q", got)
	}
	if rec := postAct(t, env.srv, "maint", "/v1/tasks/3buqdlot/approvals", `{"head":"abc"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short head: %d", rec.Code)
	}
	if got := actResult(t, postAct(t, env.srv, "maint", "/v1/tasks/3buqdlot/approvals", body)); got != "approve_noted" {
		t.Fatalf("a maintainer: %q", got)
	}
	tk := getActTask(t, env.client, "3buqdlot")
	if v := tk.Annotations[factoryv1.AnnotationApprovedHead]; v != approvedHead {
		t.Fatalf("annotation %q", v)
	}
	firstAt := tk.Annotations[factoryv1.AnnotationApprovedAt]
	if firstAt == "" {
		t.Fatal("approved-at annotation missing")
	}
	firstRV := tk.ResourceVersion

	// Re-approving the same head updates AnnotationApprovedAt and bumps ResourceVersion so the
	// Task watch triggers an immediate reconcile even when AnnotationApprovedHead is unchanged.
	later := env.srv.Now().Add(time.Second)
	env.srv.Now = func() time.Time { return later }
	if got := actResult(t, postAct(t, env.srv, "maint", "/v1/tasks/3buqdlot/approvals", body)); got != "approve_noted" {
		t.Fatalf("re-approve same head: %q", got)
	}
	tk2 := getActTask(t, env.client, "3buqdlot")
	secondAt := tk2.Annotations[factoryv1.AnnotationApprovedAt]
	if secondAt == "" || secondAt == firstAt {
		t.Fatalf("approved-at did not advance: first=%q second=%q", firstAt, secondAt)
	}
	if tk2.ResourceVersion == firstRV {
		t.Fatalf("ResourceVersion did not bump on re-approve: %q", tk2.ResourceVersion)
	}

	rec := postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/approvals", body)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "human_only") {
		t.Fatalf("a sponsored principal: %d %s", rec.Code, rec.Body.String())
	}
}
