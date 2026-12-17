// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

const approveHead = "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"

func approveSummary(phase, reasonCode, runRole, runOutcome string) string {
	return `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"` + phase + `","task":"26zfnuxm","repository":"acme/api","reasonCode":"` + reasonCode + `",` +
		`"reason":"words for ` + reasonCode + `","next":"the next step",` +
		`"run":{"id":"r2","role":"` + runRole + `","outcome":"` + runOutcome + `"},` +
		`"pr":{"number":12,"url":"https://github.com/acme/api/pull/12","head":"` + approveHead + `"}},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
}

// D10, D16, D17: maku approve shows the head and the evidence, asks, posts the approval of that
// exact head through gh, asks the factory to read it now, and follows the task until merged.
func TestApproveShowsAsksPostsAndFollowsToMerged(t *testing.T) {
	r, out := makuRig(t)
	defer func(e, f time.Duration) { approveEvery, approveFollowFor = e, f }(approveEvery, approveFollowFor)
	approveEvery, approveFollowFor = time.Millisecond, 5*time.Second
	summaries := []string{approveSummary("Reviewing", "", "reviewer", ""), approveSummary("AwaitingCI", "maintainer_approved", "reviewer", "revoked"),
		approveSummary("Done", "merged", "reviewer", "revoked")}
	r.broker.summary = summaries[0]
	var asked string
	r.Ask = func(q string) (bool, error) { asked = q; return true, nil }
	var posted string
	r.Approve = func(_ context.Context, repo string, _ int, head string) error {
		posted = repo + "#" + head
		r.broker.mu.Lock()
		r.broker.summary = summaries[1]
		r.broker.mu.Unlock()
		go func() {
			time.Sleep(20 * time.Millisecond)
			r.broker.mu.Lock()
			r.broker.summary = summaries[2]
			r.broker.mu.Unlock()
		}()
		return nil
	}
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"PR #12 https://github.com/acme/api/pull/12", "head " + approveHead, "reviewer still running", "merged"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(asked, approveHead[:12]) || posted != "acme/api#"+approveHead {
		t.Fatalf("asked %q posted %q", asked, posted)
	}
	if len(r.broker.acts) != 1 || r.broker.acts[0]["kind"] != "approve" || r.broker.acts[0]["head"] != approveHead {
		t.Fatalf("acts %v", r.broker.acts)
	}
}

// D17: no approval while the implementer still runs; a refusal at the prompt posts nothing.
func TestApproveRefusesEarlyAndOnNo(t *testing.T) {
	r, _ := makuRig(t)
	r.broker.summary = approveSummary("Implementing", "", "implementer", "")
	r.Approve = func(context.Context, string, int, string) error { t.Fatal("posted"); return nil }
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err == nil || !strings.Contains(err.Error(), "implementer") {
		t.Fatalf("while the implementer runs: %v", err)
	}
	r.broker.summary = approveSummary("AwaitingHuman", "class_unarmed", "reviewer", "succeeded")
	r.Ask = func(string) (bool, error) { return false, nil }
	if err := r.Run(t.Context(), []string{"approve", "26zfnuxm"}); err == nil || len(r.broker.acts) != 0 {
		t.Fatalf("a no: %v %v", err, r.broker.acts)
	}
}

// D16: a task the gate keeps with a person after the approval ends the command with the exact reason.
func TestApproveSaysWhyItCannotMerge(t *testing.T) {
	r, out := makuRig(t)
	defer func(e, f, s time.Duration) { approveEvery, approveFollowFor, approveStuckAfter = e, f, s }(approveEvery, approveFollowFor, approveStuckAfter)
	approveEvery, approveFollowFor, approveStuckAfter = time.Millisecond, 5*time.Second, 10*time.Millisecond
	r.broker.summary = approveSummary("AwaitingHuman", "gate_path", "reviewer", "succeeded")
	r.Ask = func(string) (bool, error) { return true, nil }
	r.Approve = func(context.Context, string, int, string) error { return nil }
	err := r.Run(t.Context(), []string{"approve", "26zfnuxm"})
	if err == nil || !strings.Contains(err.Error(), "gate_path") || !strings.Contains(out.String(), "the next step") {
		t.Fatalf("%v\n%s", err, out.String())
	}
}
