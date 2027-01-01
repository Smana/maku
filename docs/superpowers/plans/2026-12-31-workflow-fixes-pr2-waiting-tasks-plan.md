# A Task That Waits Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A task that waits says what for, starts when that work is done, and asks a maintainer when it will not be done.

**Architecture:** One file, `internal/factory/reconciler/depends.go`, decides what became of an issue: done, open, reverted, dropped or missing. The task keeps the answer in `status.waitsFor`, and the room's facts carry it to the pages, the terminal and Slack. A split reads its parts with the same code, so both follow one table.

**Tech Stack:** Go, controller-runtime with a CRD, GitHub's REST and GraphQL APIs as a GitHub App, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 2, faults F3 to F7, decisions WS4, WS5, WS6, WS10 and WS12. This is pull request 2 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plan 1 of this series applied, in this order. They show one line around each change, to keep this file small. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- A read that fails is no answer: the task keeps waiting, or keeps asking, and the next pass reads again.
- Nothing is closed, stopped or started on a guess: only a maintainer's answer, or what GitHub says, moves a task that asks.
- Logs, metrics and comments hold ids and closed words, never an issue's text.
- Upgrade the CRDs, then the broker, then the factory: an old CRD drops the new status fields, and an old broker refuses the new fact.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Web commands need `web/node_modules`: run `npm ci --no-audit --no-fund` in `web/` once.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "Waits for #12", "Waits for #12: its change was reverted"
  - "#12 was closed as completed by @sam."
  - "#12 was dropped", "Maku can't find #12 any more", and for a part "#501 was reverted"
  - "This task was waiting for it, and 2 more wait behind this one."
  - The buttons "Start anyway", "Drop this task" and "Drop all 3"
  - "It starts now, without waiting for #12 or any other issue."
  - "Maku can't wait for `acme/lib#12` yet. Start this issue once that work is done, without that line."

## What became of #12

```mermaid
flowchart TD
  look["Look at #12"] --> merged{"Merged, and not reverted since?"}
  merged -->|yes| starts["The task starts"]
  merged -->|no| found{"Can Maku find the issue?"}
  found -->|no| asks["The task asks: start anyway, or drop"]
  found -->|yes| closed{"Closed, after any revert?"}
  closed -->|as completed| starts
  closed -->|as not planned or duplicate| asks
  closed -->|no| waits["The task waits"]
  waits -->|next look| look
  asks -->|reopened, or completed after all| look
```

A split asks about its parts the same way. The one difference: a part that was reverted asks too, since the parts after it build on it.

## File map

| File | Responsible for |
|---|---|
| `internal/factory/reconciler/depends.go` | What became of an issue; the wait, the question, and what waits behind |
| `internal/factory/reconciler/split.go`, `outcome.go` | A split reads its parts with the same code, and asks about one it lost |
| `internal/factory/reconciler/reconciler.go`, `watch.go`, `held.go`, `stepup.go` | The room comes first; a retry and a stop of a task that waits or asks |
| `internal/factory/reconciler/facts.go`, `status_comment.go` | The same fact in the room and in the issue's status comment |
| `internal/factory/forge/github.go`, `subissues.go`, `forgetest/fake.go` | How an issue ended, whether it moved, which pull requests closed it |
| `internal/factory/intake/issues.go` | The hidden line that names the issues a task waits for |
| `internal/factory/narrate/narrate.go`, `status.go` | The comments: the question, the retry, the refusal |
| `internal/factory/api/acts.go` | `maku retry` on a task that waits |
| `api/factory/v1alpha1/task_types.go` | `status.waitsFor`, `status.startAnyway`, and a part's `without` |
| `internal/envelope/payloads.go` | `waitsFor` in the room's log |
| `internal/summary/` | The words: the status line, the wait, the question |
| `internal/factory/reasons/reasons.go` | The words of the reason codes |
| `internal/humanapi/` | The rooms list, the project page, the agent's block, the cancel form |
| `internal/roomview/card.go`, `internal/chat/slack/` | The question in a terminal and in Slack |
| `internal/webhook/events.go` | "Started" goes out when the task starts, not while it waits |
| `web/src/` | The status line with its link, the question's card, **Start anyway** beside **Stop** |

## Task 1: What became of an issue decides the wait

Today any closed issue without a merge reads as dropped (F3), and a merge that was reverted reads as merged (F5). The new code reads Maku's own tasks first, then the issue, and checks a revert before anything else: Maku's own revert leaves the issue closed as completed.

A revert made with GitHub's button is on no task. Finding one costs a search on GitHub, so it runs only when every issue reads as done, just before the task would start. In this task a dropped or a missing issue still ends the task `NoOp`, as today. Task 3 replaces that.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/factory/forge/github.go`, `internal/factory/forge/subissues.go`, `internal/factory/forge/forgetest/fake.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/reconciler.go`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`
- Pages: `website/content/docs/concepts/glossary.md`, `website/content/docs/reference/task-crd.md`, `website/content/docs/use/workflow/plans-and-splits.md`, `website/content/docs/use/workflow/writing-a-good-task.md`
- Test: `internal/factory/forge/subissues_test.go`, `internal/factory/reconciler/depends_test.go`

**Interfaces:**
- Consumes:
  - `(*forge.GitHub).IssueState(ctx context.Context, number int) (forge.IssueStatus, error)`
  - `MergedReverts(ctx context.Context, since time.Time) ([]evidence.Revert, error)`, on the reconciler's `TaskForge`
  - `evidence.Reverted(reverts []evidence.Revert, repo string) map[int]time.Time`: pull request number to the time it was reverted
- Produces:
  - `TaskStatus.WaitsFor *WaitsFor`, with `type WaitsFor struct{ Issue int32; Why string }` and the constants `WaitOpen`, `WaitReverted`, `WaitDropped`, `WaitMissing`
  - `forge.IssueStatus.Moved bool`, `forge.LinkedPR.MergedAt time.Time`; `IssueStatus.Reason` of a closed pull request is `completed` once merged, else `not_planned`
  - `TaskForge` gains `LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)`
  - `type dependency struct`, whose `why` is `""` once the work is done
  - `(r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error)`: true while the task waits
  - `(r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.WaitsFor, error)`
  - `(r *Reconciler) dependencies(ctx context.Context, repository string, issues []int) ([]dependency, error)`, made of `readDependencies` (same signature) and `readReverts(ctx context.Context, repository string, deps []dependency) error`
  - `lost(why string) bool`: dropped or missing

- [ ] **Step 1: Write the failing tests**

`TestWhatBecameOfADependency` has one case for each row of the spec's table, and the order of events that decides between them. `dependentRig` gives issue 12 with its task, and issue 13 with a task that waits for it.

````diff
--- a/internal/factory/forge/subissues_test.go
+++ b/internal/factory/forge/subissues_test.go
@@ -136,5 +136,5 @@ func TestLinkedPullRequests(t *testing.T) {
 		body = string(b)
-		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{"issue": map[string]any{
+		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{"issueOrPullRequest": map[string]any{
 			"closedByPullRequestsReferences": map[string]any{"nodes": []map[string]any{
-				{"number": 431, "state": "MERGED", "url": "https://github.com/owner/repo/pull/431", "repository": map[string]any{"nameWithOwner": "owner/repo"}},
+				{"number": 431, "state": "MERGED", "url": "https://github.com/owner/repo/pull/431", "mergedAt": "2026-12-02T10:00:00Z", "repository": map[string]any{"nameWithOwner": "owner/repo"}},
 				{"number": 12, "state": "OPEN", "url": "https://github.com/owner/web/pull/12", "repository": map[string]any{"nameWithOwner": "owner/web"}},
@@ -148,3 +148,3 @@ func TestLinkedPullRequests(t *testing.T) {
 	want := []LinkedPR{
-		{Repository: "owner/repo", Number: 431, State: "merged", URL: "https://github.com/owner/repo/pull/431"},
+		{Repository: "owner/repo", Number: 431, State: "merged", URL: "https://github.com/owner/repo/pull/431", MergedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
 		{Repository: "owner/web", Number: 12, State: "open", URL: "https://github.com/owner/web/pull/12"},
@@ -162,2 +162,30 @@ func TestLinkedPullRequests(t *testing.T) {
 
+// A moved issue answers with another number once GitHub's 301 is followed, and a pull request has no
+// state_reason: its merge says how it ended.
+func TestIssueStateOfAMovedIssueAndOfAPullRequest(t *testing.T) {
+	mux := http.NewServeMux()
+	mux.HandleFunc("GET /repos/owner/repo/issues/12", func(w http.ResponseWriter, r *http.Request) {
+		http.Redirect(w, r, "/repos/owner/other/issues/3", http.StatusMovedPermanently)
+	})
+	for path, body := range map[string]string{
+		"/repos/owner/other/issues/3": `{"number": 3, "state": "open"}`,
+		"/repos/owner/repo/issues/13": `{"number": 13, "state": "closed", "state_reason": null, "closed_at": "2026-12-03T09:00:00Z", "pull_request": {"merged_at": "2026-12-03T09:00:00Z"}}`,
+		"/repos/owner/repo/issues/14": `{"number": 14, "state": "closed", "pull_request": {"merged_at": null}}`,
+		"/repos/owner/repo/issues/15": `{"number": 15, "state": "open", "pull_request": {"merged_at": null}}`,
+	} {
+		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
+	}
+	g := connectToMux(t, mux)
+	for n, want := range map[int]IssueStatus{
+		12: {Moved: true},
+		13: {Closed: true, Reason: "completed", ClosedAt: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)},
+		14: {Closed: true, Reason: "not_planned"},
+		15: {},
+	} {
+		if got, err := g.IssueState(t.Context(), n); err != nil || got != want {
+			t.Errorf("#%d: got %+v, %v, want %+v", n, got, err, want)
+		}
+	}
+}
+
 // The labelled list carries each item's title and URL, and IssueState its closing time: the
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -5,2 +5,4 @@ package reconciler
 import (
+	"errors"
+	"strconv"
 	"testing"
@@ -9,4 +11,6 @@ import (
 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	ctrl "sigs.k8s.io/controller-runtime"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -14,2 +18,190 @@ import (
 
+// dependentRig is a rig with the open issue 12, its task dep11111, and task chld2222 on issue 13, which waits for 12.
+func dependentRig(t *testing.T) *rig {
+	t.Helper()
+	child := issueTask("chld2222", 13, "# Dependent change\n\n## Acceptance check\n- tests pass")
+	child.Spec.DependsOn = []int32{12}
+	g := newRig(t, issueTask("dep11111", 12, "# Base change\n\n## Acceptance check\n- tests pass"), child)
+	g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
+	g.f.SetIssue(forge.Issue{Number: 13, State: "OPEN"})
+	return g
+}
+
+// depended writes the status of issue 12's task: its phase since at, and its pull request 101.
+func depended(t *testing.T, g *rig, phase string, at time.Time, mergedAt *time.Time, narrated ...string) {
+	t.Helper()
+	var tk v1alpha1.Task
+	if err := g.c.Get(t.Context(), taskKey("dep11111"), &tk); err != nil {
+		t.Fatal(err)
+	}
+	since := metav1.NewTime(at)
+	tk.Status.Phase, tk.Status.PhaseSince, tk.Status.Narrated = phase, &since, narrated
+	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/Smana/cloud-native-ref/pull/101"}
+	if mergedAt != nil {
+		m := metav1.NewTime(*mergedAt)
+		tk.Status.PullRequest.MergedAt = &m
+	}
+	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
+		t.Fatal(err)
+	}
+}
+
+// What became of #12 decides what the task that waits for it does. A revert is read first: Maku's own
+// leaves the issue closed as completed.
+func TestWhatBecameOfADependency(t *testing.T) {
+	const repo = "Smana/cloud-native-ref"
+	merged, reverted, since := now.Add(-3*time.Hour), now.Add(-2*time.Hour), now.Add(-time.Hour)
+	closed := func(g *rig, reason string, at time.Time) {
+		g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: reason, ClosedAt: at})
+	}
+	revertOf := func(n, of int, at time.Time, labels ...evidence.Label) evidence.Revert {
+		return evidence.Revert{Number: n, State: "MERGED", MergedAt: at, Labels: labels, Body: "Reverts " + repo + "#" + strconv.Itoa(of)}
+	}
+	for name, tc := range map[string]struct {
+		given func(t *testing.T, g *rig)
+		why   string // why the task still waits, "" when it starts
+	}{
+		"open": {func(*testing.T, *rig) {}, v1alpha1.WaitOpen},
+		"reopened": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN", StateReason: "REOPENED"})
+		}, v1alpha1.WaitOpen},
+		"closed as completed, by anyone": {func(_ *testing.T, g *rig) { closed(g, "COMPLETED", merged) }, ""},
+		"closed with no reason given":    {func(_ *testing.T, g *rig) { closed(g, "", merged) }, ""},
+		"closed as not planned":          {func(_ *testing.T, g *rig) { closed(g, "NOT_PLANNED", merged) }, v1alpha1.WaitDropped},
+		"closed as a duplicate":          {func(_ *testing.T, g *rig) { closed(g, "DUPLICATE", merged) }, v1alpha1.WaitDropped},
+		"deleted":                        {func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, v1alpha1.WaitMissing},
+		"moved to another repository":    {func(_ *testing.T, g *rig) { g.f.MoveIssue(12) }, v1alpha1.WaitMissing},
+		"its task's pull request merged": {func(t *testing.T, g *rig) { depended(t, g, v1alpha1.PhaseDone, merged, &merged) }, ""},
+		"merged by a person after its task ended": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseClosed, merged, nil)
+			g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: merged})
+		}, ""},
+		"reverted by Maku": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
+			g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: merged})
+			closed(g, "COMPLETED", merged)
+		}, v1alpha1.WaitReverted},
+		"reverted by Maku, closed as completed since": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
+			closed(g, "COMPLETED", since)
+		}, ""},
+		"reverted by Maku, closed as not planned since": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
+			closed(g, "NOT_PLANNED", since)
+		}, v1alpha1.WaitDropped},
+		"Maku's revert was closed, so the change stays": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged, "revert-end-closed")
+			closed(g, "COMPLETED", merged)
+		}, ""},
+		"reverted with GitHub's button": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+			closed(g, "COMPLETED", merged)
+			g.f.SetReverts(revertOf(102, 101, reverted))
+		}, v1alpha1.WaitReverted},
+		"a person's pull request, reverted with GitHub's button": {func(_ *testing.T, g *rig) {
+			closed(g, "COMPLETED", merged)
+			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: repo, Number: 90, State: "merged", MergedAt: merged})
+			g.f.SetReverts(revertOf(91, 90, reverted))
+		}, v1alpha1.WaitReverted},
+		"a person's pull request, reverted, then merged again as another": {func(_ *testing.T, g *rig) {
+			closed(g, "COMPLETED", merged)
+			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: repo, Number: 90, State: "merged", MergedAt: merged},
+				forge.LinkedPR{Repository: repo, Number: 95, State: "merged", MergedAt: since})
+			g.f.SetReverts(revertOf(91, 90, reverted))
+		}, ""},
+		"its revert was reverted too": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+			g.f.SetReverts(revertOf(102, 101, reverted), revertOf(103, 102, since))
+		}, ""},
+		"another change was reverted": {func(_ *testing.T, g *rig) {
+			closed(g, "COMPLETED", merged)
+			g.f.SetReverts(revertOf(81, 80, reverted))
+		}, ""},
+		"a rollback drill": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+			g.f.SetReverts(revertOf(102, 101, reverted, evidence.Label{Name: "factory/drill"}))
+		}, ""},
+		"a pull request, merged": {func(_ *testing.T, g *rig) {
+			g.f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: merged})
+		}, ""},
+		"a pull request, merged then reverted": {func(_ *testing.T, g *rig) {
+			g.f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: merged})
+			g.f.SetReverts(revertOf(14, 12, reverted))
+		}, v1alpha1.WaitReverted},
+		"a pull request, closed without merging": {func(_ *testing.T, g *rig) {
+			g.f.SetPR(forge.PR{Number: 12, State: "CLOSED"})
+		}, v1alpha1.WaitDropped},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := dependentRig(t)
+			tc.given(t, g)
+			got := g.reconcile(t, "chld2222", 3)
+			switch w := got.Status.WaitsFor; {
+			case tc.why == "":
+				if w != nil || got.Status.Phase != v1alpha1.PhaseImplementing {
+					t.Fatalf("%s %s, waits for %+v: want it started", got.Status.Phase, got.Status.Reason, w)
+				}
+			case w == nil || w.Issue != 12 || w.Why != tc.why:
+				t.Fatalf("%s %s, waits for %+v: want #12 %s", got.Status.Phase, got.Status.Reason, w, tc.why)
+			case tc.why == v1alpha1.WaitDropped || tc.why == v1alpha1.WaitMissing:
+				if got.Status.Phase != v1alpha1.PhaseNoOp || got.Status.Reason != ReasonDependencyDropped {
+					t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+				}
+			default:
+				if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency || len(g.runs.specs) != 0 {
+					t.Fatalf("%s %s, %d runs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
+				}
+			}
+		})
+	}
+}
+
+// A dropped dependency is named before one still open: it is what the task cannot get past.
+func TestTheMostPressingDependencyIsNamed(t *testing.T) {
+	g := dependentRig(t)
+	var child v1alpha1.Task
+	if err := g.c.Get(t.Context(), taskKey("chld2222"), &child); err != nil {
+		t.Fatal(err)
+	}
+	child.Spec.DependsOn = []int32{12, 11}
+	if err := g.c.Update(t.Context(), &child); err != nil {
+		t.Fatal(err)
+	}
+	g.f.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
+	if w := g.reconcile(t, "chld2222", 2).Status.WaitsFor; w == nil || w.Issue != 12 || w.Why != v1alpha1.WaitOpen {
+		t.Fatalf("two open: %+v, want the first", w)
+	}
+	g.f.SetIssue(forge.Issue{Number: 11, State: "CLOSED", StateReason: "NOT_PLANNED"})
+	if w := g.reconcile(t, "chld2222", 1).Status.WaitsFor; w == nil || w.Issue != 11 || w.Why != v1alpha1.WaitDropped {
+		t.Fatalf("one dropped: %+v", w)
+	}
+}
+
+// Reverts are looked for only when the task is about to start, and a read that fails waits: the next
+// pass asks again.
+func TestAFailedDependencyReadWaits(t *testing.T) {
+	g := dependentRig(t)
+	g.reconcile(t, "chld2222", 3)
+	if at := g.f.RevertsSince(); !at.IsZero() {
+		t.Fatalf("reverts were read since %s for a task that cannot start", at)
+	}
+	closedAt := now.Add(-3 * time.Hour)
+	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: closedAt})
+	g.f.SetRevertsError(errors.New("502 Bad Gateway"))
+	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: taskKey("chld2222")}); err == nil {
+		t.Fatal("the failed read must be returned, so that it is tried again")
+	}
+	if at := g.f.RevertsSince(); !at.Equal(closedAt) {
+		t.Fatalf("reverts read since %s, want since #12 closed", at)
+	}
+	got := g.reconcile(t, "chld2222", 0)
+	if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency || got.Status.WaitsFor == nil {
+		t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.WaitsFor)
+	}
+	g.f.SetRevertsError(nil)
+	if got = g.reconcile(t, "chld2222", 2); got.Status.Phase != v1alpha1.PhaseImplementing {
+		t.Fatalf("after the read: %s %s", got.Status.Phase, got.Status.Reason)
+	}
+}
+
 // Phase H2: a task whose dependency issue has no merged pull request waits in Triaged with reason
@@ -77,4 +269,4 @@ func TestADependentTaskWaitsWithNoRun(t *testing.T) {
 
-// Phase H2: a dependency issue closed without a merged pull request ends its dependents
-// NoOp dependency_dropped with no run started.
+// Phase H2: a dependency issue closed as not planned ends its dependents NoOp dependency_dropped with no
+// run started.
 func TestADroppedDependencyEndsItsDependents(t *testing.T) {
@@ -97,4 +289,4 @@ func TestADroppedDependencyEndsItsDependents(t *testing.T) {
 
-	// #12 is closed without a merged pull request.
-	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED"})
+	// #12 is closed as not planned.
+	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED"})
 	g.r.Now = func() time.Time { return now.Add(time.Minute) }
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge ./internal/factory/reconciler -run 'Depend|IssueState|LinkedPullRequests' -count=1
```

Expected: both builds fail, with `unknown field Moved in struct literal of type IssueStatus` and `undefined: v1alpha1.WaitOpen`. Once the fields of steps 3 and 4 exist, the same tests show the faults:

```text
TestWhatBecameOfADependency/closed_as_completed,_by_anyone: NoOp dependency_dropped, waits for <nil>: want it started
TestWhatBecameOfADependency/reverted_by_Maku: Implementing , waits for <nil>: want #12 reverted
TestWhatBecameOfADependency/reverted_with_GitHub's_button: Implementing , waits for <nil>: want #12 reverted
```

- [ ] **Step 3: Read from GitHub how an issue ended**

GitHub answers a transferred issue with its new number. A dependency may be a pull request's own number, so the linked pull requests are asked for with `issueOrPullRequest`: `issue` alone is an error there.

````diff
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -135,2 +135,3 @@ type Fake struct {
 	deleted          map[int]bool    // issues DeleteIssue removed: IssueGone, and writes refused 404
+	moved            map[int]bool    // issues MoveIssue transferred to another repository
 }
@@ -788,2 +789,12 @@ func (f *Fake) DeleteIssue(n int) {
 
+// MoveIssue transfers issue n to another repository: IssueState then answers Moved.
+func (f *Fake) MoveIssue(n int) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	if f.moved == nil {
+		f.moved = map[int]bool{}
+	}
+	f.moved[n] = true
+}
+
 // SetClosedBy sets who closed issue or pull request n, as IssueState reports it.
@@ -798,4 +809,4 @@ func (f *Fake) SetClosedBy(n int, login string) {
 
-// IssueState implements the forge's IssueState: Gone for an issue DeleteIssue removed, Closed for
-// an issue whose State is CLOSED and for a pull request that ended.
+// IssueState implements the forge's IssueState: Gone for an issue DeleteIssue removed, Moved for one
+// MoveIssue transferred, Closed for an issue whose State is CLOSED and for a pull request that ended.
 func (f *Fake) IssueState(_ context.Context, n int) (forge.IssueStatus, error) {
@@ -806,2 +817,5 @@ func (f *Fake) IssueState(_ context.Context, n int) (forge.IssueStatus, error) {
 	}
+	if f.moved[n] {
+		return forge.IssueStatus{Moved: true}, nil
+	}
 	if i, ok := f.issues[n]; ok && strings.EqualFold(i.State, "closed") {
@@ -810,3 +824,7 @@ func (f *Fake) IssueState(_ context.Context, n int) (forge.IssueStatus, error) {
 	if p, ok := f.prs[n]; ok && p.State != "" && p.State != "OPEN" {
-		return forge.IssueStatus{Closed: true, ClosedAt: p.ClosedAt, ClosedBy: f.closedBy[n]}, nil
+		st := forge.IssueStatus{Closed: true, Reason: "not_planned", ClosedAt: p.ClosedAt, ClosedBy: f.closedBy[n]}
+		if p.State == "MERGED" {
+			st.Reason, st.ClosedAt = "completed", cmp.Or(p.ClosedAt, p.MergedAt)
+		}
+		return st, nil
 	}
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -745,5 +745,8 @@ func (g *GitHub) CloseIssueNotPlanned(ctx context.Context, number int) error {
 type IssueStatus struct {
-	Gone   bool   // GitHub answered 404 or 410 (deleted or no longer visible)
-	Closed bool   // issue state is "closed"
-	Reason string // GitHub state_reason (e.g. "completed", "not_planned"), lowercased
+	Gone   bool // GitHub answered 404 or 410 (deleted or no longer visible)
+	Moved  bool // GitHub answered with another number or repository: the issue was transferred to another repository
+	Closed bool // issue state is "closed"
+	// Reason is GitHub's state_reason (e.g. "completed", "not_planned"), lowercased. A pull request
+	// has none: it reads "completed" once merged, and "not_planned" when closed without merging.
+	Reason string
 	// ClosedAt is GitHub's closed_at; zero while open or when GitHub gave none.
@@ -766,3 +769,4 @@ func (g *GitHub) IssueState(ctx context.Context, number int) (IssueStatus, error
 	}
-	return IssueStatus{
+	// Detect both different-number and same-number cross-repo transfers (GitHub's 301, followed):
+	// compare repository from iss.GetRepositoryURL() (or resp.Request.URL) case-insensitively against g.owner+"/"+g.name.
+	wantRepo := g.owner + "/" + g.name
+	moved := iss.GetNumber() != 0 && iss.GetNumber() != number
+	if !moved {
+		if repoURL := iss.GetRepositoryURL(); repoURL != "" {
+			if i := strings.Index(repoURL, "/repos/"); i >= 0 {
+				moved = !strings.EqualFold(strings.TrimSuffix(repoURL[i+len("/repos/"):], "/"), wantRepo)
+			}
+		} else if resp != nil && resp.Request != nil && resp.Request.URL != nil {
+			if rest, ok := strings.CutPrefix(resp.Request.URL.Path, "/repos/"); ok {
+				if parts := strings.Split(rest, "/"); len(parts) >= 2 {
+					moved = !strings.EqualFold(parts[0]+"/"+parts[1], wantRepo)
+				}
+			}
+		}
+	}
+	st := IssueStatus{
+		Moved:    moved,
 		Closed:   strings.EqualFold(iss.GetState(), "closed"),
@@ -771,3 +775,10 @@ func (g *GitHub) IssueState(ctx context.Context, number int) (IssueStatus, error
 		ClosedBy: iss.GetClosedBy().GetLogin(),
-	}, nil
+	}
+	if pr := iss.PullRequestLinks; pr != nil && st.Closed {
+		st.Reason = "not_planned"
+		if pr.MergedAt != nil {
+			st.Reason = "completed"
+		}
+	}
+	return st, nil
 }
--- a/internal/factory/forge/subissues.go
+++ b/internal/factory/forge/subissues.go
@@ -13,2 +13,3 @@ import (
 	"github.com/google/go-github/v92/github"
+	"github.com/shurcooL/githubv4"
 )
@@ -42,2 +43,3 @@ type LinkedPR struct {
 	URL        string
+	MergedAt   time.Time // zero while it has not merged
 }
@@ -147,3 +149,3 @@ func repositoryOf(repositoryURL, fallback string) string {
 // LinkedPullRequests are the pull requests GitHub links to issue number as closing it, merged and
-// closed ones included: the first five.
+// closed ones included: the first five. A pull request's number has none.
 func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR, error) {
@@ -151,14 +153,17 @@ func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR
 		Repository struct {
-			Issue struct {
-				Linked struct {
-					Nodes []struct {
-						Number     int
-						State      string
-						URL        string `graphql:"url"`
-						Repository struct {
-							NameWithOwner string `graphql:"nameWithOwner"`
+			Item struct {
+				Issue struct {
+					Linked struct {
+						Nodes []struct {
+							Number     int
+							State      string
+							URL        string `graphql:"url"`
+							MergedAt   *githubv4.DateTime
+							Repository struct {
+								NameWithOwner string `graphql:"nameWithOwner"`
+							}
 						}
-					}
-				} `graphql:"closedByPullRequestsReferences(first: 5, includeClosedPrs: true)"`
-			} `graphql:"issue(number: $number)"`
+					} `graphql:"closedByPullRequestsReferences(first: 5, includeClosedPrs: true)"`
+				} `graphql:"... on Issue"`
+			} `graphql:"issueOrPullRequest(number: $number)"`
 		} `graphql:"repository(owner: $owner, name: $name)"`
@@ -174,7 +179,10 @@ func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR
 	}
-	nodes := q.Repository.Issue.Linked.Nodes
+	nodes := q.Repository.Item.Issue.Linked.Nodes
 	out := make([]LinkedPR, 0, len(nodes))
 	for _, n := range nodes {
-		out = append(out, LinkedPR{Repository: n.Repository.NameWithOwner, Number: n.Number,
-			State: strings.ToLower(n.State), URL: n.URL})
+		l := LinkedPR{Repository: n.Repository.NameWithOwner, Number: n.Number, State: strings.ToLower(n.State), URL: n.URL}
+		if n.MergedAt != nil {
+			l.MergedAt = n.MergedAt.Time
+		}
+		out = append(out, l)
 	}
````

- [ ] **Step 4: Add the status field, and generate from it**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -107,4 +107,4 @@ type TaskSpec struct {
 	Issue int `json:"issue,omitempty"`
-	// DependsOn lists earlier GitHub issue numbers in the same repository that must merge before
-	// this task starts (phase H2). Empty for an independent task.
+	// DependsOn lists earlier GitHub issue numbers in the same repository whose work must be done before
+	// this task starts (phase H2): merged, or closed as completed. Empty for an independent task.
 	// +kubebuilder:validation:MaxItems=4
@@ -676,2 +676,6 @@ type TaskStatus struct {
 	PhaseSince *metav1.Time `json:"phaseSince,omitempty"`
+	// The issue the task waits for before it starts (spec.dependsOn), the most pressing of them. Unset
+	// once nothing holds the task back.
+	// +optional
+	WaitsFor *WaitsFor `json:"waitsFor,omitempty"`
 	// The scoper's outcome (scoper design SC8): set when the scoper ends, cleared on a plan revision.
@@ -990,2 +994,19 @@ type PlanGateStatus struct {
 
+// What became of an issue a task waits for (WaitsFor.Why).
+const (
+	WaitOpen     = "open"     // its work is not done yet
+	WaitReverted = "reverted" // its work was done, then its change was reverted
+	WaitDropped  = "dropped"  // it was closed as not planned, or as a duplicate
+	WaitMissing  = "missing"  // it was deleted, or moved to another repository
+)
+
+// WaitsFor is an issue a task waits for, as the factory last read it.
+type WaitsFor struct {
+	// The issue's number, in the task's repository.
+	// +kubebuilder:validation:Minimum=1
+	Issue int32 `json:"issue"`
+	// +kubebuilder:validation:Enum=open;reverted;dropped;missing
+	Why string `json:"why"`
+}
+
 // SplitStatus is a split as its parent keeps it (SL14).
````

```bash
task crd:gen
```

- [ ] **Step 5: Write the table**

````diff
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -5,5 +5,10 @@ package reconciler
 import (
+	"cmp"
 	"context"
+	"fmt"
+	"slices"
 	"strings"
+	"time"
 
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
 	"sigs.k8s.io/controller-runtime/pkg/client"
@@ -11,2 +16,4 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/evidence"
 )
@@ -19,85 +26,217 @@ const (
 
-type depState int
+// revertEndClosed marks a task whose revert pull request was closed without merging (revertWatch).
+const revertEndClosed = "revert-end-closed"
 
-const (
-	depSatisfied depState = iota
-	depWaiting
-	depDropped
-)
+// dependency is one issue a task's work comes after, as this pass read it.
+type dependency struct {
+	issue    int
+	why      string    // v1alpha1.Wait*, "" once its work is done
+	done     time.Time // when its work was last done
+	merged   time.Time // when one of its pull requests last merged, zero for none known
+	reverted time.Time // when one of them was last reverted, zero for never
+	pulls    []int     // its pull requests, as far as they are known
+}
 
-// dependencyState evaluates t.Spec.DependsOn against factory Tasks and GitHub issues in the same
-// repository (phase H2):
-//   - depDropped when any dependency issue was closed without a merged pull request;
-//   - depWaiting when no dependency was dropped and at least one has no merged pull request yet;
-//   - depSatisfied when every dependency has a merged pull request.
-func (r *Reconciler) dependencyState(ctx context.Context, t *v1alpha1.Task) (depState, error) {
+// awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
+// no run and no slot until then. A read that fails leaves it waiting, and the retried pass asks again.
+func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
 	if len(t.Spec.DependsOn) == 0 {
-		return depSatisfied, nil
+		return false, nil
 	}
-	var list v1alpha1.TaskList
-	if err := r.Client.List(ctx, &list, client.InNamespace(r.Namespace)); err != nil {
-		return depWaiting, err
+	if t.Status.WaitsFor == nil {
+		t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: t.Spec.DependsOn[0], Why: v1alpha1.WaitOpen}
 	}
-	byIssue := make(map[int][]*v1alpha1.Task)
-	for i := range list.Items {
-		o := &list.Items[i]
-		if o.Spec.Issue > 0 && strings.EqualFold(o.Spec.Repository, t.Spec.Repository) {
-			byIssue[o.Spec.Issue] = append(byIssue[o.Spec.Issue], o)
-		}
+	t.Status.Reason = ReasonWaitingDependency
+	w, err := r.waitsFor(ctx, t)
+	if err != nil {
+		return true, err
 	}
-	waiting := false
-	for _, dep := range t.Spec.DependsOn {
-		st, err := r.oneDependencyState(ctx, int(dep), byIssue[int(dep)])
-		if err != nil {
-			return depWaiting, err
-		}
-		switch st {
-		case depDropped:
-			return depDropped, nil
-		case depWaiting:
-			waiting = true
+	t.Status.WaitsFor = w
+	if w != nil && lost(w.Why) {
+		return true, r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, ReasonDependencyDropped)
+	}
+	return w != nil, nil
+}
+
+// waitsFor is the dependency that holds t back (spec.dependsOn), nil when none does. A dropped or a
+// missing one comes before one still waited for, then the order the issue names them in.
+func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.WaitsFor, error) {
+	deps, err := r.dependencies(ctx, t.Spec.Repository, dependsOn(t))
+	if err != nil {
+		return nil, err
+	}
+	var w *v1alpha1.WaitsFor
+	for _, d := range deps {
+		if d.why != "" && (w == nil || lost(d.why) && !lost(w.Why)) {
+			w = &v1alpha1.WaitsFor{Issue: int32(d.issue), Why: d.why} //nolint:gosec // an int32 of spec.dependsOn
 		}
 	}
-	if waiting {
-		return depWaiting, nil
+	return w, nil
+}
+
+// dependsOn is the issues t's work comes after, in the order its issue names them.
+func dependsOn(t *v1alpha1.Task) []int {
+	out := make([]int, 0, len(t.Spec.DependsOn))
+	for _, n := range t.Spec.DependsOn {
+		out = append(out, int(n))
 	}
-	return depSatisfied, nil
+	return out
 }
 
-func (r *Reconciler) oneDependencyState(ctx context.Context, depIssue int, tasks []*v1alpha1.Task) (depState, error) {
-	for _, dt := range tasks {
-		if taskMergedPR(dt) {
-			return depSatisfied, nil
-		}
+// lost reports a dependency no wait brings back on its own: a person decides.
+func lost(why string) bool { return why == v1alpha1.WaitDropped || why == v1alpha1.WaitMissing }
+
+// dependencies are issues of repository, in their order. It looks for a revert on GitHub only when every
+// one of them reads as done, since only then is their task about to start.
+func (r *Reconciler) dependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
+	deps, err := r.readDependencies(ctx, repository, issues)
+	if err != nil || slices.ContainsFunc(deps, func(d dependency) bool { return d.why != "" }) {
+		return deps, err
+	}
+	return deps, r.readReverts(ctx, repository, deps)
+}
+
+// readDependencies is dependencies without the search for a person's revert.
+func (r *Reconciler) readDependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
+	var tasks v1alpha1.TaskList
+	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
+		return nil, fmt.Errorf("list the tasks a task waits for: %w", err)
 	}
-	for _, dt := range tasks {
-		if dt.Status.PullRequest != nil && dt.Status.PullRequest.Number > 0 {
-			pr, err := r.gh(ctx).PullRequest(ctx, dt.Status.PullRequest.Number)
-			if err == nil && pr.State == "MERGED" {
-				return depSatisfied, nil
+	deps := make([]dependency, 0, len(issues))
+	for _, n := range issues {
+		d := dependency{issue: n, pulls: []int{n}} // the number may be a pull request's own
+		for i := range tasks.Items {
+			if dt := &tasks.Items[i]; dt.Spec.Issue == n && strings.EqualFold(dt.Spec.Repository, repository) {
+				if err := r.readTask(ctx, dt, &d); err != nil {
+					return nil, err
+				}
 			}
 		}
+		if err := r.settleDependency(ctx, &d); err != nil {
+			return nil, err
+		}
+		deps = append(deps, d)
+	}
+	return deps, nil
+}
+
+// readTask adds to d what dt, a task on its issue, says: when its pull request merged and when Maku reverted it.
+func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *dependency) error {
+	ref, since := dt.Status.PullRequest, cmp.Or(dt.Status.PhaseSince, &metav1.Time{Time: r.Now()}).Time
+	if dt.Status.Phase == v1alpha1.PhaseReverted && !slices.Contains(dt.Status.Narrated, revertEndClosed) {
+		d.reverted = latest(d.reverted, since)
+	}
+	if ref != nil && ref.Number > 0 {
+		d.pulls = append(d.pulls, ref.Number)
+	}
+	switch {
+	case ref != nil && ref.MergedAt != nil:
+		d.merged = latest(d.merged, ref.MergedAt.Time)
+	case dt.Status.Phase == v1alpha1.PhaseMerged, dt.Status.Phase == v1alpha1.PhaseVerifying,
+		dt.Status.Phase == v1alpha1.PhaseDone && (ref != nil || dt.Status.Reason == ReasonChildrenMerged):
+		d.merged = latest(d.merged, since)
+	case ref != nil && ref.Number > 0: // a person may merge it after its task ended
+		pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
+		if err != nil {
+			return fmt.Errorf("read the pull request a task waits for: %w", err)
+		}
+		if pr.State == "MERGED" {
+			d.merged = latest(d.merged, pr.MergedAt)
+		}
+	}
+	return nil
+}
+
+// settleDependency says from what d holds, and from its issue unless a merge already settles it, whether
+// its work is done. A revert comes first: Maku's own leaves the issue closed as completed.
+func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
+	d.why, d.done = "", d.merged
+	if d.merged.After(d.reverted) {
+		return nil
 	}
-	iss, err := r.gh(ctx).Issue(ctx, depIssue)
+	st, err := r.gh(ctx).IssueState(ctx, d.issue)
 	if err != nil {
-		return depWaiting, err
+		return fmt.Errorf("read the issue a task waits for: %w", err)
 	}
-	if strings.EqualFold(iss.State, "CLOSED") {
-		return depDropped, nil
+	closed := st.Closed && (d.reverted.IsZero() || st.ClosedAt.After(d.reverted))
+	switch {
+	case st.Gone, st.Moved:
+		d.why = v1alpha1.WaitMissing
+	case closed && (st.Reason == "not_planned" || st.Reason == "duplicate"):
+		d.why = v1alpha1.WaitDropped
+	case closed:
+		d.done = st.ClosedAt
+	case !d.reverted.IsZero():
+		d.why = v1alpha1.WaitReverted
+	default:
+		d.why = v1alpha1.WaitOpen
 	}
-	return depWaiting, nil
+	return nil
 }
 
-func taskMergedPR(dt *v1alpha1.Task) bool {
-	if dt.Status.Phase == v1alpha1.PhaseReverted {
-		return false
+// readReverts settles again each of deps, all done, that a merged revert took back: one a person made
+// with GitHub's button too, which no task records. An issue's linked pull requests are read only when
+// some revert merged since the work was done.
+func (r *Reconciler) readReverts(ctx context.Context, repository string, deps []dependency) error {
+	since := r.Now()
+	for _, d := range deps {
+		if !d.done.IsZero() && d.done.Before(since) {
+			since = d.done
+		}
+	}
+	rs, err := r.gh(ctx).MergedReverts(ctx, since)
+	if err != nil {
+		return fmt.Errorf("look for a revert of what a task waits for: %w", err)
+	}
+	reverts := standingReverts(rs, repository)
+	if len(reverts) == 0 {
+		return nil
+	}
+	for i := range deps {
+		d := &deps[i]
+		if _, own := reverts[d.issue]; !own { // a pull request's number has no linked ones
+			linked, err := r.gh(ctx).LinkedPullRequests(ctx, d.issue)
+			if err != nil {
+				return fmt.Errorf("read the pull requests of an issue a task waits for: %w", err)
+			}
+			for _, l := range linked {
+				if l.State == "merged" && strings.EqualFold(l.Repository, repository) {
+					d.pulls, d.merged = append(d.pulls, l.Number), latest(d.merged, l.MergedAt)
+				}
+			}
+		}
+		for _, n := range d.pulls {
+			d.reverted = latest(d.reverted, reverts[n])
+		}
+		if !d.reverted.IsZero() {
+			if err := r.settleDependency(ctx, d); err != nil {
+				return err
+			}
+		}
 	}
-	if dt.Status.PullRequest != nil && dt.Status.PullRequest.MergedAt != nil {
-		return true
+	return nil
+}
+
+// standingReverts are the pull requests a merged revert took back, and when, by the merge gate's rule
+// (evidence.Reverted). A revert that was itself reverted since takes nothing back.
+func standingReverts(rs []evidence.Revert, repository string) map[int]time.Time {
+	slices.SortFunc(rs, func(a, b evidence.Revert) int { return b.MergedAt.Compare(a.MergedAt) }) // newest first
+	out := map[int]time.Time{}
+	for _, rv := range rs {
+		if _, undone := out[rv.Number]; undone {
+			continue
+		}
+		for n, at := range evidence.Reverted([]evidence.Revert{rv}, repository) {
+			out[n] = latest(out[n], at)
+		}
 	}
-	if dt.Status.Phase == v1alpha1.PhaseMerged || dt.Status.Phase == v1alpha1.PhaseVerifying {
-		return true
+	return out
+}
+
+// latest is the later of two times; the zero one is before every other.
+func latest(a, b time.Time) time.Time {
+	if b.After(a) {
+		return b
 	}
-	return dt.Status.Phase == v1alpha1.PhaseDone &&
-		(dt.Status.PullRequest != nil || dt.Status.Reason == ReasonChildrenMerged)
+	return a
 }
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -98,4 +98,7 @@ type TaskForge interface {
 	Issue(ctx context.Context, number int) (forge.Issue, error)
-	// IssueState says who closed a pull request a maintainer was asked about (CS4).
+	// IssueState says who closed a pull request a maintainer was asked about (CS4), and what became of an
+	// issue a task waits for.
 	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
+	// LinkedPullRequests are the pull requests that close an issue: a revert names one of them, never the issue.
+	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 	// LabelEvents verifies who added factory/drill to a revert PR (AM6), as intake verifies factory/revert.
@@ -1437,13 +1440,2 @@ func (r *Reconciler) received(ctx context.Context, cfg *config.Config, t *v1alph
 	}
-	if len(t.Spec.DependsOn) > 0 {
-		switch st, err := r.dependencyState(ctx, t); {
-		case err != nil:
-			return err
-		case st == depDropped:
-			return r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, ReasonDependencyDropped)
-		case st == depWaiting:
-			r.to(t, v1alpha1.PhaseTriaged, ReasonWaitingDependency)
-			return nil
-		}
-	}
 	r.to(t, v1alpha1.PhaseTriaged, "")
@@ -1599,12 +1591,4 @@ func (r *Reconciler) notePin(ctx context.Context, cfg *config.Config, t *v1alpha
 func (r *Reconciler) triaged(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
-	if len(t.Spec.DependsOn) > 0 {
-		switch st, err := r.dependencyState(ctx, t); {
-		case err != nil:
-			return err
-		case st == depDropped:
-			return r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, ReasonDependencyDropped)
-		case st == depWaiting:
-			t.Status.Reason = ReasonWaitingDependency
-			return nil
-		}
+	if waits, err := r.awaitDependencies(ctx, cfg, t); waits || err != nil {
+		return err
 	}
````

- [ ] **Step 6: See them pass**

```bash
go test ./internal/factory/forge ./internal/factory/reconciler -run 'Depend|IssueState|LinkedPullRequests' -count=1
```

- [ ] **Step 7: Correct the pages**

````diff
--- a/website/content/docs/concepts/glossary.md
+++ b/website/content/docs/concepts/glossary.md
@@ -51,3 +51,3 @@ Everything that happens in a room is an event in its log, assigned a gapless seq
 | <span id="plan-gate"></span>**Plan gate** | A `plan-first` task's stop after the scoper: it posts a plan and waits for **approve**, **revise** (once, with one comment) or **split** |
-| **Whole plan** | Every issue of a multi-issue hand-off filed at once, in dependency order. A task with `dependsOn` waits (`Waits for #N`) until each dependency's pull request merges |
+| **Whole plan** | Every issue of a multi-issue hand-off filed at once, in dependency order. A task with `dependsOn` waits (`Waits for #N`) until the work of each issue it names is done |
 | **Workflow card** | The room's, issue's and Slack's summary of a task before its first run: the workflow, **Will run** (the stages, those already run ticked), the cost ceiling, and how the workflow was chosen |
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -39,3 +39,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `spec.issue` | The issue the factory narrates on; 0 for none |
-| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose pull requests must merge before this task starts: it waits in `Queued` with reason `waiting_dependency` (the room says `Waits for #N`), and ends `dependency_dropped` when one closes unmerged. Written when a whole plan is filed |
+| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency`, and ends `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved. Written when a whole plan is filed |
 | `spec.outcome` | `change` (the default: a pull request), `plan-first` (a plan to approve before any code), `review` (a person's pull request reviewed) or `report` (findings posted on the issue) |
@@ -56,2 +56,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
+| `status.waitsFor` | The issue the task waits for: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). Unset once nothing holds the task back |
 | `status.classification` | The classifier's `tier`, `confidence`, `classifier`, `fallback` (`none`, `default`, `static`), `shadow` verdicts, `control` (forced to `frontier`) and `fit` (scored at the end) |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -30,4 +30,6 @@ slice names the slices it waits for (at most 4).
 Confirming files every slice in order (**Start all N** in the web UI) and starts them all. A slice
-that depends on another waits, reading `Waits for #N`, until that issue's pull request merges
-(`waiting_dependency`); if the dependency closes unmerged, it ends `dependency_dropped`.
+that depends on another waits (`waiting_dependency`) until that issue's work is done: its pull request
+merged, or somebody closed the issue as completed. A change that is reverted, by Maku or with GitHub's
+button, is waited for again. When the issue is closed as not planned or as a duplicate, deleted or
+moved to another repository, the slice ends `dependency_dropped`.
 
--- a/website/content/docs/use/workflow/writing-a-good-task.md
+++ b/website/content/docs/use/workflow/writing-a-good-task.md
@@ -132,3 +132,3 @@ If the guide already has a Flux section, the planner still proposes an issue cla
 
-For a plan of **2–5** slices, confirming files every slice in dependency order (**Start all N** in the web UI), and each slice waits, marked `Waits for #N`, until the pull request it depends on merges ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}})).
+For a plan of **2–5** slices, confirming files every slice in dependency order (**Start all N** in the web UI), and each slice waits, marked `Waits for #N`, until the work it depends on is done ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}})).
 
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 8: Commit**

```bash
git add api charts config internal/factory website/content/docs
git commit -m "fix(factory): read how an issue ended before starting what waits for it"
```

## Task 2: A waiting task has its room from the start

The factory looks at the dependencies before it makes the room, so the project page links to "No such room" (F7). The room now comes first, sits in the list's **Waiting** group and says "Waits for #12", with a link. `received` no longer looks: `triaged` is the only place that does.

`room.task_triaged`, which Slack shows as "Started", now goes out when nothing holds the task back any more. The first message of the room stays the issue's snapshot, because agents read it as the task: who closed #12 is said after it.

**Files:**
- Modify: `internal/envelope/payloads.go`, `api/factory/v1alpha1/task_types.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/facts.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/reasons/reasons.go`, `internal/summary/runstatus.go`, `internal/summary/summary.go`, `internal/summary/waiting.go`, `internal/humanapi/block.go`, `internal/humanapi/chatprojects.go`, `internal/humanapi/rooms.go`, `internal/webhook/events.go`, `web/src/app.css`, `web/src/run-status.ts`, `web/src/strip.ts`, `web/src/summary.ts`
- Generated: `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js` and `app.css`
- Pages: `api.md`, `event-envelope.md`, `narration.md` and `task-crd.md` in `website/content/docs/reference/`, `website/content/docs/use/workflow/plans-and-splits.md`
- Test: `internal/envelope/payloads_test.go`, `internal/summary/runstatus_test.go`, `internal/summary/runstatus_cases.json`, `internal/summary/summary_test.go`, `internal/webhook/events_test.go`, `internal/humanapi/block_test.go`, `internal/humanapi/chatprojects_test.go`, `internal/humanapi/projects_test.go`, `internal/humanapi/rooms_list_test.go`, `internal/factory/reconciler/depends_test.go`, `web/test/polish.test.ts`, `web/test/strip.test.ts`

**Interfaces:**
- Consumes: task 1's `WaitsFor`, `awaitDependencies`, `readDependencies` and `dependency`
- Produces:
  - `envelope.TaskFacts.WaitsFor *WaitsForFact`, in JSON `waitsFor`, with `type WaitsForFact struct{ Issue int; Why string }` and the constants `envelope.WaitOpen`, `WaitReverted`, `WaitDropped`, `WaitMissing`; the constants of `v1alpha1` are now these
  - `(w v1alpha1.WaitsFor) Fact() *envelope.WaitsForFact`
  - `dependency.closed string`: who closed the issue as completed, in words, when no merge that Maku knows did the work
  - `(r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) error`, silent from task 4 for a task that was started anyway
  - `summary.StatusIn.WaitsFor *envelope.WaitsForFact`; `summary.Status.WaitsFor *summary.WaitsFor`, the fact with the issue's `url`
  - `waitsFor(phase string, facts factsFn) *envelope.WaitsForFact` in `internal/humanapi`
  - In `web/src/summary.ts`, `status.waitsFor?: { issue: number; why: string; url?: string }`

- [ ] **Step 1: Write the failing tests**

`runstatus_cases.json` is read by the Go test and by `web/test/run-status.test.ts`, so the two sides say the same words. `TestAProjectMemberThatWaitsLinksToItsRoom` is the spec's "the project page links to the room".

````diff
--- a/internal/envelope/payloads_test.go
+++ b/internal/envelope/payloads_test.go
@@ -60,2 +60,4 @@ func TestTaskFactsValidate(t *testing.T) {
 		"21 runs":                  {TaskFacts{Phase: "Queued", Runs: runs(21)}, "at most 20"},
+		"waits for no issue":       {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Why: WaitOpen}}, "waitsFor"},
+		"waits, in other words":    {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: "soon"}}, "waitsFor"},
 		"over cap used":            {TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: MaxMicroUSD + 1}}, "usedMicroUSD"},
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -6,3 +6,6 @@ import (
 	"errors"
+	"maps"
+	"slices"
 	"strconv"
+	"strings"
 	"testing"
@@ -14,2 +17,3 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/evidence"
@@ -231,4 +235,10 @@ func TestADependentTaskWaitsWithNoRun(t *testing.T) {
 	}
-	if len(got.Status.Runs) != 0 || got.Status.RoomRef != "" {
-		t.Fatalf("dependent must hold no run and no room while waiting: runs=%d room=%q", len(got.Status.Runs), got.Status.RoomRef)
+	if len(got.Status.Runs) != 0 || got.Status.RoomRef != "chld2222" {
+		t.Fatalf("a waiting dependent has its room and no run: runs=%d room=%q", len(got.Status.Runs), got.Status.RoomRef)
+	}
+	if _, ok := g.room(t, "chld2222"); !ok {
+		t.Fatal("the room it names does not exist")
+	}
+	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}) || len(g.log.states) != 0 {
+		t.Fatalf("its room says what it waits for, and nothing else yet: %+v, %v", f, g.log.states)
 	}
@@ -267,2 +277,52 @@ func TestADependentTaskWaitsWithNoRun(t *testing.T) {
 	}
+	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor != nil {
+		t.Fatalf("it waits for nothing now: %+v", f.WaitsFor)
+	}
+	for _, said := range g.log.states {
+		if strings.Contains(said, "closed as completed") {
+			t.Fatalf("a merge of Maku's says it all: %q", said)
+		}
+	}
+}
+
+// No pull request of Maku's did the work, so the room says who did, after the snapshot: agents read the
+// first message as the task.
+func TestATaskThatStartsSaysWhoDidTheWork(t *testing.T) {
+	g := dependentRig(t)
+	g.reconcile(t, "chld2222", 2)
+	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now.Add(-time.Hour)})
+	g.f.SetClosedBy(12, "sam")
+	if got := g.reconcile(t, "chld2222", 3); got.Status.Phase != v1alpha1.PhaseImplementing {
+		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+	}
+	said := make([]string, 0, len(g.log.states))
+	for _, seq := range slices.Sorted(maps.Keys(g.log.states)) {
+		said = append(said, g.log.states[seq])
+	}
+	if len(said) != 2 || !strings.Contains(said[0], "Dependent change") || said[1] != "#12 was closed as completed by @sam." {
+		t.Fatalf("%q", said)
+	}
+}
+
+// Each look at a dependency a person reverted searches GitHub for reverts, so it comes every five minutes.
+func TestARevertedDependencyIsReadSlowly(t *testing.T) {
+	g := dependentRig(t)
+	g.reconcile(t, "chld2222", 2)
+	poll := func() time.Duration {
+		t.Helper()
+		res, err := g.r.Reconcile(t.Context(), reqFor("chld2222"))
+		if err != nil {
+			t.Fatal(err)
+		}
+		return res.RequeueAfter
+	}
+	if got := poll(); got != 30*time.Second {
+		t.Fatalf("open: read again in %s, want the task poll", got)
+	}
+	merged := now.Add(-3 * time.Hour)
+	depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+	g.f.SetReverts(evidence.Revert{Number: 102, State: "MERGED", MergedAt: now.Add(-time.Hour), Body: "Reverts Smana/cloud-native-ref#101"})
+	if got := poll(); got != escalatedPoll {
+		t.Fatalf("reverted: read again in %s, want %s", got, escalatedPoll)
+	}
 }
--- a/internal/humanapi/block_test.go
+++ b/internal/humanapi/block_test.go
@@ -9,2 +9,4 @@ import (
 	"time"
+
+	"github.com/Smana/maku/internal/fanout"
 )
@@ -60 +62,11 @@ func TestEverydayToolsReturnUserAudienceBlocks(t *testing.T) {
 }
+
+// Nobody works on a task that waits for another issue: its block says what comes first.
+func TestTheTaskBlockSaysWhatATaskWaitsFor(t *testing.T) {
+	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a")) })
+	_, out := rpc(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "task", "arguments": map[string]any{"task": roomID}})
+	b, _ := json.Marshal(out["result"])
+	if got := string(b); !strings.Contains(got, "Waits for #12") || !strings.Contains(got, "it starts once #12 is merged") || strings.Contains(got, "is working on it") {
+		t.Fatalf("%s", got)
+	}
+}
--- a/internal/humanapi/chatprojects_test.go
+++ b/internal/humanapi/chatprojects_test.go
@@ -329,2 +329,11 @@ func TestChatProjectGet(t *testing.T) {
 
+// The Slack project card says of a waiting member what the web page says.
+func TestTheChatProjectCardSaysWhatAMemberWaitsFor(t *testing.T) {
+	var room *v1alpha1.Room
+	e := setup(t, func(_ *Server, _ *fanout.Hub, v *hubView) { room = waitingRoom(v, roomID, "Smana/a") })
+	if live := e.srv.chatProjectRoomLive(t.Context(), room); live.Status == nil || live.Status.Text != "Waits for #12" {
+		t.Fatalf("%+v", live.Status)
+	}
+}
+
 func TestChatProjectCards(t *testing.T) {
--- a/internal/humanapi/projects_test.go
+++ b/internal/humanapi/projects_test.go
@@ -26,2 +26,3 @@ import (
 	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/summary"
 )
@@ -308,2 +309,20 @@ func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
 
+// F7: a member whose task waits links to its room, which exists from the start, and says what it waits for.
+func TestAProjectMemberThatWaitsLinksToItsRoom(t *testing.T) {
+	e, _ := ssoEnv(t, ssoProjects(), func(s *Server, _ *fanout.Hub, v *hubView) {
+		s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a"), repoRoom(roomB, "Smana/b"))
+	})
+	view, _, code := projectPage(t, e, projectSSO, admin("boss"))
+	if code != http.StatusOK {
+		t.Fatalf("%d", code)
+	}
+	m := view.Groups[0].Members[0]
+	if m.Room != roomID || m.Status == nil || m.Status.Text != "Waits for #12" || m.Status.Kind != summary.KindWaiting {
+		t.Fatalf("room %q, status %+v", m.Room, m.Status)
+	}
+	if code, body := get(t, e, "/api/rooms/"+m.Room+"/summary", admin("boss")); code != http.StatusOK || !strings.Contains(body, `"waitsFor":{"issue":12`) {
+		t.Fatalf("the room behind the link: %d %s", code, body)
+	}
+}
+
 func TestProjectPageFailsClosed(t *testing.T) {
--- a/internal/humanapi/rooms_list_test.go
+++ b/internal/humanapi/rooms_list_test.go
@@ -238,2 +238,24 @@ func TestRoomRowCountsTheAnswerNeed(t *testing.T) {
 
+// waitingRoom is a room whose task waits for issue 12, as its status and its log say it.
+func waitingRoom(v *hubView, id, repo string) *v1alpha1.Room {
+	r := repoRoom(id, repo)
+	r.Status.Task = &v1alpha1.TaskStatus{Phase: "Triaged", Issue: 413}
+	v.evs = append(v.evs, envelope.Event{V: 1, Seq: 11, RoomID: id, Type: envelope.StateChanged, TS: time.Now(),
+		Payload: envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_dependency",
+			Issue: &envelope.IssueFact{Number: 413, URL: "https://github.com/" + repo + "/issues/413"}, WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}})})
+	return r
+}
+
+// A task that waits for another issue has a row of its own, in the Waiting group, which says what for.
+func TestARoomRowSaysWhatItsTaskWaitsFor(t *testing.T) {
+	e := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a")) })
+	rows := rowsFor(t, e, "", admin("boss"))
+	if len(rows) != 1 || rows[0].Status == nil || *rows[0].Status != (rowStatus{Kind: summary.KindWaiting, Icon: "⏳", Text: "Waits for #12"}) {
+		t.Fatalf("%+v", rows)
+	}
+	if rows[0].State != summary.StateQueued || rows[0].Reason != "waiting_dependency" || rows[0].NeedsYou != 0 {
+		t.Fatalf("it is queued, says why, and needs nobody: %+v", rows[0])
+	}
+}
+
 // G4: the split proposal and a second maintainer's merge are in the row list, and appear in room_wait
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -11,2 +11,4 @@
   {"name": "queued", "in": {"state": "queued", "phase": "Queued"}, "want": {"kind": "queued", "icon": "○", "words": "Queued"}},
+  {"name": "a task that waits for another issue", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"issue": 12, "why": "open"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for #12"}},
+  {"name": "a task that waits for a reverted change", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"issue": 12, "why": "reverted"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for #12: its change was reverted"}},
   {"name": "one approval for the viewer", "in": {"state": "waiting_for_human", "phase": "AwaitingHuman", "mine": 1}, "want": {"kind": "waiting-you", "icon": "⏳", "words": "Waiting for you — approve a pending action"}},
--- a/internal/summary/runstatus_test.go
+++ b/internal/summary/runstatus_test.go
@@ -27,2 +27,3 @@ type statusCase struct {
 		Now          string
+		WaitsFor     *envelope.WaitsForFact `json:"waitsFor"`
 	} `json:"in"`
@@ -44,3 +45,3 @@ func TestStatusLineCases(t *testing.T) {
 			in := StatusIn{State: c.In.State, Phase: c.In.Phase, ReasonCode: c.In.ReasonCode, RunRole: c.In.RunRole,
-				RunPresent: c.In.RunPresent, PR: c.In.PR, Issue: c.In.Issue, Mine: c.In.Mine, Others: c.In.Others, Step: c.In.Step, MergedByHand: c.In.MergedByHand}
+				RunPresent: c.In.RunPresent, PR: c.In.PR, Issue: c.In.Issue, Mine: c.In.Mine, Others: c.In.Others, Step: c.In.Step, MergedByHand: c.In.MergedByHand, WaitsFor: c.In.WaitsFor}
 			in.RunStart, _ = time.Parse(time.RFC3339, c.In.RunStartedAt)
--- a/internal/summary/summary_test.go
+++ b/internal/summary/summary_test.go
@@ -415,2 +415,32 @@ func assertJSONEqual(t *testing.T, want json.RawMessage, got any) {
 
+// A task that waits for another issue says which, with its GitHub page, and what ends the wait. A sealed
+// room waits for nothing.
+func TestAWaitingTaskSaysWhatFor(t *testing.T) {
+	factory := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
+	facts := func(why string) envelope.Event {
+		return ev(1, envelope.StateChanged, factory, envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_dependency",
+			Issue: &envelope.IssueFact{Number: 13, URL: "https://github.com/Smana/a/issues/13"}, WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: why}}))
+	}
+	for why, want := range map[string][3]string{
+		envelope.WaitOpen: {"⏳ Waits for #12", "#12 comes first, and it is still open",
+			"nothing to do: it starts once #12 is merged, or closed as completed"},
+		envelope.WaitReverted: {"⏳ Waits for #12: its change was reverted", "#12 comes first, and its change was reverted",
+			"nothing to do: it starts once #12 is merged again, or closed as completed again"},
+	} {
+		s := view(summary.Fold([]envelope.Event{facts(why)}), "r", "u", owner(), 0, time.Now())
+		w := s.Status.WaitsFor
+		if w == nil || w.Issue != 12 || w.Why != why || w.URL != "https://github.com/Smana/a/issues/12" {
+			t.Fatalf("%s: %+v", why, w)
+		}
+		if got := [3]string{summary.StatusOf(s, time.Now()).String(), s.Status.Reason, s.Status.Next}; got != want {
+			t.Errorf("%s: %q, want %q", why, got, want)
+		}
+	}
+	closed := envelope.StatePayload("room_phase", map[string]any{"phase": "Closed", "reason": "owner"})
+	sealed := []envelope.Event{facts(envelope.WaitOpen), ev(2, envelope.StateChanged, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"}, closed)}
+	if s := view(summary.Fold(sealed), "r", "u", owner(), 0, time.Now()); s.Status.WaitsFor != nil {
+		t.Fatalf("a sealed room waits for %+v", s.Status.WaitsFor)
+	}
+}
+
 // A sealed room refuses new facts, so its last wait reason is history, not a status.
--- a/internal/webhook/events_test.go
+++ b/internal/webhook/events_test.go
@@ -123,2 +123,16 @@ func TestEvents(t *testing.T) {
 
+// A task that waits for another issue has not started: room.task_triaged, which Slack reads as "Started",
+// comes once nothing holds it back.
+func TestATaskThatWaitsHasNotStarted(t *testing.T) {
+	var tr Tracker
+	waits := envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_dependency", WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}}
+	if got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(1, waits)); len(got) != 0 {
+		t.Fatalf("while it waits: %+v", got)
+	}
+	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(2, envelope.TaskFacts{Phase: "Triaged"}))
+	if len(got) != 1 || got[0].Type != "room.task_triaged" {
+		t.Fatalf("once it waits for nothing: %+v", got)
+	}
+}
+
 // §4: the wait line for an approval carries room, repo, approval id, class, branch and deadline;
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -174,3 +174,3 @@ describe("text wrapping", () => {
   it("keeps short UI lines free of orphans", () => {
-    expect(decl(outside, ".waiting, .closed, .mark-text, .sys, .hint, .approval-meta")).toMatch(/text-wrap:\s*pretty/);
+    expect(decl(outside, ".waiting, .closed, .mark-text, .sys, .hint, .approval-meta, .run-status-words")).toMatch(/text-wrap:\s*pretty/);
   });
--- a/web/test/strip.test.ts
+++ b/web/test/strip.test.ts
@@ -38,2 +38,15 @@ describe("the run status line", () => {
   });
+  it("says what a waiting task waits for, and links that issue", () => {
+    const { h, strip } = mount();
+    const waits = (why: string) => summary({ state: "queued", phase: "Triaged", run: null, pr: null, reasonCode: "waiting_dependency",
+      reason: "#12 comes first, and it is still open", next: "nothing to do: it starts once #12 is merged, or closed as completed",
+      waitsFor: { issue: 12, why, url: "https://github.com/o/r/issues/12" } });
+    strip.update(input({ summary: waits("open") }));
+    const words = () => h.querySelector<HTMLAnchorElement>("a.run-status-words");
+    expect(words()?.textContent).toBe("Waits for #12 ↗");
+    expect(words()?.href).toBe("https://github.com/o/r/issues/12");
+    expect(h.querySelector(".next-what")?.textContent).toBe("Nothing to do: it starts once #12 is merged, or closed as completed");
+    strip.update(input({ summary: waits("reverted") }));
+    expect(words()?.textContent).toBe("Waits for #12: its change was reverted ↗");
+  });
   // The raw phase is the status line's tooltip; beside the line, it is in the tree as well.
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/envelope ./internal/summary ./internal/webhook ./internal/humanapi ./internal/factory/reconciler -run 'TaskFactsValidate|StatusLine|Wait|Depend|SaysWho' -count=1
```

Expected: the five builds fail, the first with `unknown field WaitsFor in struct literal of type TaskFacts`.

```bash
cd web && npx vitest run test/run-status.test.ts test/strip.test.ts test/polish.test.ts
```

Expected: 4 failed, 222 passed. Two say `Queued` where "Waits for #12" is wanted.

- [ ] **Step 3: Carry the fact in the room's log**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -7,2 +7,3 @@ import (
 
+	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/config"
@@ -994,8 +995,8 @@ type PlanGateStatus struct {
 
-// What became of an issue a task waits for (WaitsFor.Why).
+// What became of an issue a task waits for (WaitsFor.Why), in the words the task's room carries.
 const (
-	WaitOpen     = "open"     // its work is not done yet
-	WaitReverted = "reverted" // its work was done, then its change was reverted
-	WaitDropped  = "dropped"  // it was closed as not planned, or as a duplicate
-	WaitMissing  = "missing"  // it was deleted, or moved to another repository
+	WaitOpen     = envelope.WaitOpen
+	WaitReverted = envelope.WaitReverted
+	WaitDropped  = envelope.WaitDropped
+	WaitMissing  = envelope.WaitMissing
 )
@@ -1011,2 +1012,7 @@ type WaitsFor struct {
 
+// Fact is w as the task's room reads it.
+func (w WaitsFor) Fact() *envelope.WaitsForFact {
+	return &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why}
+}
+
 // SplitStatus is a split as its parent keeps it (SL14).
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -663,2 +663,22 @@ type TaskFacts struct {
 	Routine string `json:"routine,omitempty"`
+	// WaitsFor is the issue whose work comes before the task's, absent once nothing holds the task back.
+	WaitsFor *WaitsForFact `json:"waitsFor,omitempty"`
+}
+
+// WaitsForFact is an issue a task waits for, and what became of it: one of the Wait words.
+type WaitsForFact struct {
+	Issue int    `json:"issue"`
+	Why   string `json:"why"`
+}
+
+// What became of an issue a task waits for.
+const (
+	WaitOpen     = "open"     // its work is not done yet
+	WaitReverted = "reverted" // its work was done, then its change was reverted
+	WaitDropped  = "dropped"  // it was closed as not planned, or as a duplicate
+	WaitMissing  = "missing"  // it was deleted, or moved to another repository
+)
+
+func (w WaitsForFact) valid() bool {
+	return w.Issue > 0 && slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing}, w.Why)
 }
@@ -1057,2 +1077,4 @@ func (f TaskFacts) Validate() error {
 		return errors.New("task facts: routine requires source routine")
+	case f.WaitsFor != nil && !f.WaitsFor.valid():
+		return errors.New("task facts: waitsFor is an issue number and why: open, reverted, dropped or missing")
 	}
````

- [ ] **Step 4: Make the room first**

An open issue is read again every 30 seconds, with the task's poll. A reverted one costs a search each time, so it is read every five minutes.

````diff
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -9,2 +9,3 @@ import (
 	"slices"
+	"strconv"
 	"strings"
@@ -18,2 +19,3 @@ import (
 	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/narrate"
 )
@@ -37,2 +39,3 @@ type dependency struct {
 	pulls    []int     // its pull requests, as far as they are known
+	closed   string    // who closed it as completed, in words, when no merge Maku knows of did the work
 }
@@ -60,2 +63,24 @@ func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config,
 
+// sayWhoDidTheWork posts in t's room who closed the issues it waited for, once each: no merge of Maku's
+// tells a reader why the task starts. It comes after the snapshot, the room's first message.
+func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) error {
+	if len(t.Spec.DependsOn) == 0 {
+		return nil
+	}
+	deps, err := r.readDependencies(ctx, t.Spec.Repository, dependsOn(t))
+	if err != nil {
+		return err
+	}
+	for _, d := range deps {
+		if d.closed == "" {
+			continue
+		}
+		if err := narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.issue), d.closed+".",
+			func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
+			return err
+		}
+	}
+	return nil
+}
+
 // waitsFor is the dependency that holds t back (spec.dependsOn), nil when none does. A dropped or a
@@ -152,3 +177,3 @@ func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *depende
 func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
-	d.why, d.done = "", d.merged
+	d.why, d.closed, d.done = "", "", d.merged
 	if d.merged.After(d.reverted) {
@@ -167,3 +192,6 @@ func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error
 	case closed:
-		d.done = st.ClosedAt
+		d.done, d.closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", d.issue)
+		if st.ClosedBy != "" {
+			d.closed += " by @" + st.ClosedBy
+		}
 	case !d.reverted.IsZero():
--- a/internal/factory/reconciler/facts.go
+++ b/internal/factory/reconciler/facts.go
@@ -95,2 +95,5 @@ func factsOf(t *v1alpha1.Task) envelope.TaskFacts {
 	f.Parent = parentFact(t.Spec.Parent)
+	if w := t.Status.WaitsFor; w != nil && !v1alpha1.TerminalPhase(t.Status.Phase) { // an ended task waits for nothing
+		f.WaitsFor = w.Fact()
+	}
 	// Known limit: a task mixing priced and unpriced runs shows the priced dollars only, while its token cap binds.
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -587,2 +587,5 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 	}
+	if w := t.Status.WaitsFor; w != nil && w.Why == v1alpha1.WaitReverted {
+		return ctrl.Result{RequeueAfter: escalatedPoll}, nil // each look searches GitHub for reverts
+	}
 	return ctrl.Result{RequeueAfter: cfg.Poll.Tasks.Duration}, nil
@@ -1591,5 +1594,2 @@ func (r *Reconciler) notePin(ctx context.Context, cfg *config.Config, t *v1alpha
 func (r *Reconciler) triaged(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
-	if waits, err := r.awaitDependencies(ctx, cfg, t); waits || err != nil {
-		return err
-	}
 	if t.Spec.CoordinationParent != nil { // MR2: a Room for another repository is never adopted
@@ -1614,3 +1614,6 @@ func (r *Reconciler) triaged(ctx context.Context, cfg *config.Config, t *v1alpha
 	}
-	t.Status.RoomRef = t.Name
+	t.Status.RoomRef = t.Name // before the wait: the room says what the task waits for
+	if waits, err := r.awaitDependencies(ctx, cfg, t); waits || err != nil {
+		return err
+	}
 	if !scoperPlanned(t) {
@@ -1994,2 +1997,5 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 		}
+		if err := r.sayWhoDidTheWork(ctx, t); err != nil {
+			return err
+		}
 		if t.Spec.Routine != nil && (t.Spec.Routine.PromptSource == "repo" || t.Spec.Routine.Skill != "") {
````

- [ ] **Step 5: Say it wherever a task is shown**

````diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -257,3 +257,3 @@ var table = map[string]Words{
 	"waiting_daily_budget":          {Short: "waiting for tomorrow's budget", Long: "the factory's daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
-	"waiting_dependency":            {Short: "waiting for a dependency to merge", Long: "an issue this task depends on has no merged pull request yet", Next: "nothing to do: it starts once its dependencies merge"},
+	"waiting_dependency":            {Short: "waiting for another issue", Long: "another issue comes first, and its work is not done yet", Next: "nothing to do: it starts once that issue is merged, or closed as completed"},
 	"waiting_human_driver":          {Short: "a person drives its room; the hold ends…", Long: "a person drives its room; the hold ends when they hand the driver back or their lease lapses", Next: ""},
--- a/internal/humanapi/block.go
+++ b/internal/humanapi/block.go
@@ -121,2 +121,5 @@ func (s *Server) taskBlock(ctx context.Context, p authn.Principal, env taskEnvel
 		in.Next = "review the pull request when ready."
+	case env.sum.Status.WaitsFor != nil: // nobody works on it yet
+		in.State = roomview.BlockRunning
+		in.Status, in.Next = summary.StatusOf(env.sum, s.now()).Words, env.sum.Status.Next+"."
 	default:
--- a/internal/humanapi/chatprojects.go
+++ b/internal/humanapi/chatprojects.go
@@ -383,3 +383,3 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 					if i == 0 {
-						live[roomCR.Name] = s.chatProjectRoomLive(roomCR)
+						live[roomCR.Name] = s.chatProjectRoomLive(ctx, roomCR)
 					}
@@ -431,3 +431,3 @@ func (s *Server) sponsoredRepoAllowed(principalID, repo string) bool {
 
-func (s *Server) chatProjectRoomLive(roomCR *v1alpha1.Room) projectview.Live {
+func (s *Server) chatProjectRoomLive(ctx context.Context, roomCR *v1alpha1.Room) projectview.Live {
 	taskPhase, issue, pr := "", 0, 0
@@ -443,2 +443,4 @@ func (s *Server) chatProjectRoomLive(roomCR *v1alpha1.Room) projectview.Live {
 		Now:   s.now(),
+
+		WaitsFor: waitsFor(taskPhase, s.taskFacts(ctx, roomCR)),
 	}
--- a/internal/humanapi/rooms.go
+++ b/internal/humanapi/rooms.go
@@ -802,3 +802,5 @@ func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter)
 		}
-		ins = append(ins, s.statusIn(room, row, web, live, expired))
+		in := s.statusIn(room, row, web, live, expired)
+		in.WaitsFor = waitsFor(row.Task, facts)
+		ins = append(ins, in)
 		if row.State == summary.StateFailed || row.Task == "Escalated" { // an escalation names its reason too
@@ -869,3 +871,14 @@ func (s *Server) stampStatus(ctx context.Context, rows []roomRow, ins []summary.
 // waits are the task phases whose rows carry a reason, as the summary's status does.
-var waits = map[string]bool{"Queued": true, "AwaitingCI": true, "AwaitingHuman": true, "Escalated": true}
+var waits = map[string]bool{"Triaged": true, "Queued": true, "AwaitingCI": true, "AwaitingHuman": true, "Escalated": true}
+
+// waitsFor is the issue a task in phase waits for, from its room's last facts: read only while it may wait.
+func waitsFor(phase string, facts factsFn) *envelope.WaitsForFact {
+	if phase != "Triaged" {
+		return nil
+	}
+	if f := facts(); f != nil {
+		return f.WaitsFor
+	}
+	return nil
+}
 
--- a/internal/summary/runstatus.go
+++ b/internal/summary/runstatus.go
@@ -85,2 +85,4 @@ type StatusIn struct {
 	Now          time.Time
+	// WaitsFor is the issue the task waits for before it starts.
+	WaitsFor *envelope.WaitsForFact
 }
@@ -161,2 +163,6 @@ func StatusLine(in StatusIn) RunStatus {
 		return s(KindWaiting, "⏳", "Waiting — for the next message or run")
+	case in.Phase == "Triaged" && in.WaitsFor != nil && in.WaitsFor.Why == envelope.WaitReverted:
+		return s(KindWaiting, "⏳", fmt.Sprintf("Waits for #%d: its change was reverted", in.WaitsFor.Issue))
+	case in.Phase == "Triaged" && in.WaitsFor != nil:
+		return s(KindWaiting, "⏳", fmt.Sprintf("Waits for #%d", in.WaitsFor.Issue))
 	case in.State == StateQueued:
@@ -212,2 +218,5 @@ func StatusOf(s Summary, now time.Time) RunStatus {
 	}
+	if w := s.Status.WaitsFor; w != nil {
+		in.WaitsFor = &w.WaitsForFact
+	}
 	if a := s.Status.Approvals; a != nil {
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -123,2 +123,8 @@ type RunModel struct {
 
+// WaitsFor is an issue a task waits for, with its page on GitHub when the facts name the repository.
+type WaitsFor struct {
+	envelope.WaitsForFact
+	URL string `json:"url,omitempty"`
+}
+
 // Verdict is the latest reviewer verdict.
@@ -305,2 +311,4 @@ type Summary struct {
 		Next       string `json:"next,omitempty"` // what happens or who acts next
+		// WaitsFor is the issue the task waits for before it starts, absent when none holds it back.
+		WaitsFor *WaitsFor `json:"waitsFor,omitempty"`
 		// Approvals is the live approvals the caller may decide and those only others may, as the
@@ -674,2 +682,8 @@ func View(st State, room, url string, sub matrix.Subject, standing GitHubStandin
 	s.Status.Reason, s.Status.Next = Waiting(st.Facts)
+	if f := st.Facts; f != nil && f.WaitsFor != nil {
+		s.Status.WaitsFor = &WaitsFor{WaitsForFact: *f.WaitsFor}
+		if repo := repoOf(f); repo != "" {
+			s.Status.WaitsFor.URL = fmt.Sprintf("https://github.com/%s/issues/%d", repo, f.WaitsFor.Issue)
+		}
+	}
 	if st.Facts != nil && st.Facts.Phase == "Escalated" && st.Facts.Reason == "needs_author" && st.Scope != nil && st.Scope.State == envelope.ScopeQuestion {
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -466,2 +466,12 @@ func WaitingWithPolicyBot(f *envelope.TaskFacts, policyBot bool) (reason, next s
 
+// waitsFor is why a task waits for another issue, and what ends the wait.
+func waitsFor(w envelope.WaitsForFact) (reason, next string) {
+	is, again := "it is still open", ""
+	if w.Why == envelope.WaitReverted {
+		is, again = "its change was reverted", " again"
+	}
+	return fmt.Sprintf("#%d comes first, and %s", w.Issue, is),
+		fmt.Sprintf("nothing to do: it starts once #%d is merged%s, or closed as completed%s", w.Issue, again, again)
+}
+
 func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
@@ -488,2 +498,7 @@ func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
 	switch f.Phase {
+	case "Triaged": // on its way to a run, unless it waits for another issue
+		if f.WaitsFor == nil {
+			return "", ""
+		}
+		return waitsFor(*f.WaitsFor)
 	case "Queued":
--- a/internal/webhook/events.go
+++ b/internal/webhook/events.go
@@ -290,7 +290,11 @@ func (t *Tracker) task(room, repo string, f envelope.TaskFacts) []Event {
 	}
-	if f.Phase == t.phase {
+	phase := f.Phase
+	if phase == "Triaged" && f.WaitsFor != nil {
+		phase = "" // another issue comes first: it is triaged, to a subscriber, once nothing holds it back
+	}
+	if phase == t.phase {
 		return out // the factory rewrites a phase's facts (budget, run, PR): no new event
 	}
-	t.phase = f.Phase
-	switch f.Phase {
+	t.phase = phase
+	switch phase {
 	case "Received":
````

- [ ] **Step 6: See the Go tests pass**

```bash
go test ./internal/envelope ./internal/summary ./internal/webhook ./internal/humanapi ./internal/factory/reconciler -run 'TaskFacts|StatusLine|Wait|Depend|SaysWho|Triaged|Project|Block' -count=1
```

- [ ] **Step 7: Say it on the page, with the link**

On a phone, "Waits for #12: its change was reverted ↗" takes two lines: the style keeps its arrow from standing alone on the second.

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -252,3 +252,3 @@ summary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }
 }
-.waiting, .closed, .mark-text, .sys, .hint, .approval-meta { text-wrap: pretty; }
+.waiting, .closed, .mark-text, .sys, .hint, .approval-meta, .run-status-words { text-wrap: pretty; }
 
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -19,2 +19,3 @@ export interface StatusIn {
   mergedByHand?: boolean; // a person merged the pull request, not Maku and not another App
+  waitsFor?: { issue: number; why: string }; // the issue a Triaged task waits for, and what became of it
   mine?: number; others?: number; // live approvals the viewer may decide, and those only others may
@@ -65,2 +66,3 @@ export function statusLine(i: StatusIn): RunStatus {
   if (i.state === "waiting_for_human") return s("waiting", "⏳", "Waiting — for the next message or run");
+  if (i.phase === "Triaged" && i.waitsFor) return s("waiting", "⏳", `Waits for #${i.waitsFor.issue}${i.waitsFor.why === "reverted" ? ": its change was reverted" : ""}`);
   if (i.state === "queued") return s("queued", "○", "Queued");
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -172,3 +172,3 @@ function statusOf(i: StripInput, t: number, timed = true): RunStatus {
     mine: i.approvals?.mine ?? 0, others: Math.max(0, (i.approvals?.total ?? 0) - (i.approvals?.mine ?? 0)),
-    step: i.summary?.step, now: t,
+    waitsFor: st?.waitsFor, step: i.summary?.step, now: t,
   });
@@ -470,5 +470,7 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
       const own = ownStep(i.summary);
-      // A line that waits for an approval takes you to its card; one that waits for a PR links it.
+      // A line that waits for an approval takes you to its card; one that waits for a PR, or for another
+      // issue, links it.
       const toCard = status.kind === "waiting-you" || status.kind === "waiting-other";
-      const prUrl = status.kind === "waiting-pr" && isGitHubUrl(step?.url) ? step!.url! : "";
+      const waitsOn = status.kind === "waiting-pr" ? step?.url : status.kind === "waiting" ? st?.waitsFor?.url : undefined;
+      const wordsUrl = isGitHubUrl(waitsOn) ? waitsOn! : "";
       const said = status.kind ? statusOf(i, t, false).words : "";
@@ -478,3 +480,3 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
       const shownWords = status.words || phase || "";
-      const statusKey = JSON.stringify([status, shownWords, prUrl, phaseTitle(i)]);
+      const statusKey = JSON.stringify([status, shownWords, wordsUrl, phaseTitle(i)]);
       if (statusKey !== shown.status) {
@@ -493,4 +495,4 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
           words.onclick = (e) => { e.preventDefault(); onApprovals(); };
-        } else if (prUrl) {
-          words = outLink(status.words, prUrl, "run-status-words") as HTMLElement;
+        } else if (wordsUrl) {
+          words = outLink(status.words, wordsUrl, "run-status-words") as HTMLElement;
         } else words = el("span", { className: "run-status-words", textContent: shownWords });
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -134,2 +134,3 @@ export interface Summary {
     next?: string; // what happens or who acts next
+    waitsFor?: { issue: number; why: string; url?: string }; // the issue the task waits for before it starts
     // The scoper's ready plan while a plan-first task waits in plan review: agent-written, set as text.
````

- [ ] **Step 8: Generate the reasons, see the page's tests pass, and build the bundle**

```bash
go run hack/gen-reasons.go
cd web && npx tsc --noEmit && npx vitest run test/run-status.test.ts test/strip.test.ts test/polish.test.ts && npm run build
```

- [ ] **Step 9: Correct the pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -557,3 +557,3 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /`, `GET /r/{id}`, `GET /assets/{file...}` | The embedded UI, under a strict Content Security Policy. `/assets/` serves nested files (`/assets/svg/…`, `/assets/fonts/…`); a directory, `/assets` or `/assets/` is a `404`, never a listing. A room's page keeps its newest 5 000 events; older ones leave the page, never the log. A `401` from the API, or one behind a refused WebSocket upgrade, sends the page to `/oauth2/start?rd=<the page>` |
-| `GET /api/rooms` | One row per room the caller may read (room access, then their role): id, `url` (the room's page), phase, `state` (the [coarse state](#the-coarse-state)), owner, driver, data class, last `seq`, `lastEventAt` (when the log last moved; omitted when the room has no events or the time could not be read), `repository`, the task (`issue`, `title`, `task` phase, `pr`, `prURL?`: that pull request on GitHub; absent when the room has none), `author?` (GitHub login that started the room's task, or room owner's cached linked login), `following?` (`true` when the caller follows the room directly or through a followed project), `reason` (the task's wait code from its last facts, while its phase is `Queued`, `AwaitingCI`, `AwaitingHuman` or `Escalated`; absent otherwise or when it cannot be read), `needsYou` (how many things wait for the caller), `needsMe` (`needsYou` > 0: an approval is pending that the caller could decide in the web UI, or the factory's task is held on the room and the caller is its driver or owner — the summary's `kind: hold`, or a PR waits for the caller's merge — `kind: merge`, or an Escalated task waits for its issue's author and the caller owns the room — `kind: answer`; an approval past its deadline that the sweep has not decided yet counts for neither `needsYou` nor `need`, as the summary drops it), `need` (the first of those things, in the summary's order: the pending approval with the lowest id, then a hold, then a merge, then an answer; the same `kind`, `id`, `what`, `deadline?` and `url` as a `needsYou` item; absent when nothing waits for the caller), `status` (`{kind, icon, text}`: the room page's [status line]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}}) for the caller, from the same `summary.StatusLine` and the same cases as the room page and `maku status`, fed from the row's own data: the run from the broker's run watch, a failed row's reason code from one store read for every failed row listed, and the approvals the caller may decide (an approver who prompted the turn under four-eyes may not) against those only others may; fixed phrases and numbers, never agent text; `kind` is one of `running`, `queued`, `waiting-you`, `waiting-other`, `waiting-pr`, `waiting`, `finished`, `done`, `failed`, `stopped`; absent when the state is one this broker does not know), `project` (`{id, title}`: the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, while `human.projects.enabled` is on and the caller may see it; absent otherwise), and the caller's own role. A room whose access cannot be verified is left out, with no error. The `X-Rooms-Access` header says why a list may be short, about the caller only: `unlinked` (not an admin, and no [GitHub account link]({{< relref "/docs/install/github-link.md" >}})), `unverified` (a check failed past the cache, or none is configured), else `ok`. Filters, applied after the access and role checks so none reveals an unreadable room: `?repo=owner/name`; `?mine=1`, rooms whose task's issue the caller filed or labelled or whose PR they authored or review, matched on their linked GitHub login; `?needs_me=1`, rows with `needsMe`; `?following=1`, rooms the caller explicitly follows or that belong to a followed project (minus rooms explicitly muted); `?project=<id>` (or the project as `owner/name#N`, or its umbrella issue's URL), the rooms of that project's members the caller may see (a project that is unknown, or that the caller may not see, lists nothing, with no error). `?closed=1` lists the closed rooms instead, whose Room objects the factory deleted when their task ended: the rooms sealed in the last 30 days, the last closed first, at most 200, each one that `/r/<id>` would open for the caller (the same gate, so the same access and role checks), with `phase: Closed`, `closedAt`, the task from its last facts and a `status` that says how it ended (`Done — merged`; for a stop, who closed the room when the broker holds their GitHub login, and why: `Stopped by @ada, budget spent`); `?repo`, `?project` and `?following` apply, `mine` and `needs_me` do not. `?closed_count=1` on the default view adds the `X-Rooms-Closed` header: how many rooms `?closed=1` would list the caller under the same `?repo` and `?project` (only rooms the caller may open, so the count reveals no other room); the header is left out when the closed rooms cannot be read. The web UI asks for it on its first load and when the repository filter changes, not on each refresh, since each count runs the closed view's checks. `429 rate_limited` past the caller's read budget: 10/s, burst 20, per replica, shared with the summary and apart from acts |
+| `GET /api/rooms` | One row per room the caller may read (room access, then their role): id, `url` (the room's page), phase, `state` (the [coarse state](#the-coarse-state)), owner, driver, data class, last `seq`, `lastEventAt` (when the log last moved; omitted when the room has no events or the time could not be read), `repository`, the task (`issue`, `title`, `task` phase, `pr`, `prURL?`: that pull request on GitHub; absent when the room has none), `author?` (GitHub login that started the room's task, or room owner's cached linked login), `following?` (`true` when the caller follows the room directly or through a followed project), `reason` (the task's wait code from its last facts, while its phase is `Triaged`, `Queued`, `AwaitingCI`, `AwaitingHuman` or `Escalated`; absent otherwise or when it cannot be read), `needsYou` (how many things wait for the caller), `needsMe` (`needsYou` > 0: an approval is pending that the caller could decide in the web UI, or the factory's task is held on the room and the caller is its driver or owner — the summary's `kind: hold`, or a PR waits for the caller's merge — `kind: merge`, or an Escalated task waits for its issue's author and the caller owns the room — `kind: answer`; an approval past its deadline that the sweep has not decided yet counts for neither `needsYou` nor `need`, as the summary drops it), `need` (the first of those things, in the summary's order: the pending approval with the lowest id, then a hold, then a merge, then an answer; the same `kind`, `id`, `what`, `deadline?` and `url` as a `needsYou` item; absent when nothing waits for the caller), `status` (`{kind, icon, text}`: the room page's [status line]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}}) for the caller, from the same `summary.StatusLine` and the same cases as the room page and `maku status`, fed from the row's own data: the run from the broker's run watch, a failed row's reason code from one store read for every failed row listed, and the approvals the caller may decide (an approver who prompted the turn under four-eyes may not) against those only others may; fixed phrases and numbers, never agent text; `kind` is one of `running`, `queued`, `waiting-you`, `waiting-other`, `waiting-pr`, `waiting`, `finished`, `done`, `failed`, `stopped`; absent when the state is one this broker does not know), `project` (`{id, title}`: the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, while `human.projects.enabled` is on and the caller may see it; absent otherwise), and the caller's own role. A room whose access cannot be verified is left out, with no error. The `X-Rooms-Access` header says why a list may be short, about the caller only: `unlinked` (not an admin, and no [GitHub account link]({{< relref "/docs/install/github-link.md" >}})), `unverified` (a check failed past the cache, or none is configured), else `ok`. Filters, applied after the access and role checks so none reveals an unreadable room: `?repo=owner/name`; `?mine=1`, rooms whose task's issue the caller filed or labelled or whose PR they authored or review, matched on their linked GitHub login; `?needs_me=1`, rows with `needsMe`; `?following=1`, rooms the caller explicitly follows or that belong to a followed project (minus rooms explicitly muted); `?project=<id>` (or the project as `owner/name#N`, or its umbrella issue's URL), the rooms of that project's members the caller may see (a project that is unknown, or that the caller may not see, lists nothing, with no error). `?closed=1` lists the closed rooms instead, whose Room objects the factory deleted when their task ended: the rooms sealed in the last 30 days, the last closed first, at most 200, each one that `/r/<id>` would open for the caller (the same gate, so the same access and role checks), with `phase: Closed`, `closedAt`, the task from its last facts and a `status` that says how it ended (`Done — merged`; for a stop, who closed the room when the broker holds their GitHub login, and why: `Stopped by @ada, budget spent`); `?repo`, `?project` and `?following` apply, `mine` and `needs_me` do not. `?closed_count=1` on the default view adds the `X-Rooms-Closed` header: how many rooms `?closed=1` would list the caller under the same `?repo` and `?project` (only rooms the caller may open, so the count reveals no other room); the header is left out when the closed rooms cannot be read. The web UI asks for it on its first load and when the repository filter changes, not on each refresh, since each count runs the closed view's checks. `429 rate_limited` past the caller's read budget: 10/s, burst 20, per replica, shared with the summary and apart from acts |
 | `GET /api/rooms/{id}/summary` | The room's [`summary/v1`](#get-apiroomsidsummary): status, what needs the caller, what they can do, the agents' notes |
@@ -620,3 +620,3 @@ keeps only the notes after `seq` N; pass back the number of the previous answer'
 | `room`, `url` | The room id and its page |
-| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
+| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, and `why`: `open`, `reverted`, `dropped` or `missing`. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
 | `runs` | The task's run history, oldest first, at most 20, from the factory's latest facts: `id`, `role`, `trigger?`, `startedAt?`, `endedAt?`, `outcome?` (`succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`; absent while the run goes on), `verdict?` (at most 32 bytes), `microUSD?` (the run's dollars). Absent when the task has none. Kept in a sealed room, like `status.spend`: they are facts, not needs |
@@ -2234,3 +2234,3 @@ one approval that binds it.
 | `room.task_received` | The task enters `Received` | `repo` |
-| `room.task_triaged` | The task enters `Triaged` | `repo` |
+| `room.task_triaged` | The task is `Triaged` and waits for no other issue | `repo` |
 | `room.run_started` | A run enters `Running` | `run` |
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -150,3 +150,3 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 | `policy_decision`, `decision_applied` | `callId`, `class`, `decision` (`allow` or `deny`, the bridge's local verdict; a `human` class shows as `approval_requested` instead); or `ref`, `runId`: an approver's decision the bridge answered the harness with | Bridge |
-| `task` | `phase`, `reason?`, `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
+| `task` | `phase`, `reason?`, `waitsFor?{issue, why}` (the issue the task waits for, and what became of it: `open`, `reverted`, `dropped` or `missing`), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
 | `forked_from` | `room`, `seq`, `commit?` (the latest agent commit at or before `seq`: the fork's first `baseRef`, and its PRs' `Forked-from: agent/<room>@<commit>`), `note?` (redacted) | The forker, a human |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -71,3 +71,3 @@ None quotes the comment or the review. Each comment carries a hidden marker and
 
-The task's room gets the issue snapshot as its first `task_state` message, then the task's facts (phase, reason, current run, the run history with each run's outcome, end and dollars, token budget, dollar spend, issue and pull request), which the room page and `maku status` show. The history keeps the last 20 runs, oldest first. A run's outcome is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` (a disruption, a lost pod or a vanished claim) or `ended` (the task ended or escalated with the run unfinished); it is empty while the run goes on. A run's dollars and the task's spend are exact in the facts posted, but a tick of a running run never posts: the spend steps by 10% of its cap, or $0.10 without one. A run the meter could not price reads $0, so a task mixing priced and unpriced runs shows a partial dollar figure while its token cap binds: a known limit.
+The task's room gets the issue snapshot as its first `task_state` message, then, for each issue it waited for that somebody closed, who did the work ("#12 was closed as completed by @sam."). It also gets the task's facts (phase, reason, the issue it waits for, current run, the run history with each run's outcome, end and dollars, token budget, dollar spend, issue and pull request), which the room page and `maku status` show. The history keeps the last 20 runs, oldest first. A run's outcome is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` (a disruption, a lost pod or a vanished claim) or `ended` (the task ended or escalated with the run unfinished); it is empty while the run goes on. A run's dollars and the task's spend are exact in the facts posted, but a tick of a running run never posts: the spend steps by 10% of its cap, or $0.10 without one. A run the meter could not price reads $0, so a task mixing priced and unpriced runs shows a partial dollar figure while its token cap binds: a known limit.
 
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -39,3 +39,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `spec.issue` | The issue the factory narrates on; 0 for none |
-| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency`, and ends `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved. Written when a whole plan is filed |
+| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency` (its room says `Waits for #N`), and ends `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved. Written when a whole plan is filed |
 | `spec.outcome` | `change` (the default: a pull request), `plan-first` (a plan to approve before any code), `review` (a person's pull request reviewed) or `report` (findings posted on the issue) |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -30,6 +30,7 @@ slice names the slices it waits for (at most 4).
 Confirming files every slice in order (**Start all N** in the web UI) and starts them all. A slice
-that depends on another waits (`waiting_dependency`) until that issue's work is done: its pull request
-merged, or somebody closed the issue as completed. A change that is reverted, by Maku or with GitHub's
-button, is waited for again. When the issue is closed as not planned or as a duplicate, deleted or
-moved to another repository, the slice ends `dependency_dropped`.
+that depends on another has its room at once, in the list's **Waiting** group: it says "Waits for
+#101", with a link. It starts when that issue's work is done: its pull request merged, or somebody
+closed the issue as completed. A change that is reverted, by Maku or with GitHub's button, is waited
+for again. When the issue is closed as not planned or as a duplicate, deleted or moved to another
+repository, the slice ends `dependency_dropped`.
 
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 10: Commit**

```bash
git add api internal web/src web/test website/content/docs
git commit -m "fix(factory): give a waiting task its room from the start"
```

## Task 3: A dropped issue asks a maintainer

The task goes to `Escalated` with `dependency_dropped`, and asks: start it anyway, or drop it. **Start anyway** is today's retry and **Drop this task** is today's stop with discard, so a comment, `maku` and Slack answer it too. The answer is kept in `status.startAnyway`, and no later pass looks at the dependencies again.

The question goes away by itself. While a task asks, the factory reads the issue every five minutes: one that is open again sends the task back to waiting, one that is done after all starts it.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/watch.go`, `internal/factory/reconciler/stepup.go`, `internal/factory/reconciler/status_comment.go`, `internal/factory/narrate/narrate.go`, `internal/factory/narrate/status.go`, `internal/factory/reasons/reasons.go`, `internal/summary/needs.go`, `internal/summary/runstatus.go`, `internal/summary/summary.go`, `internal/summary/waiting.go`, `internal/humanapi/rooms.go`, `internal/roomview/card.go`, `internal/chat/slack/acts.go`, `internal/chat/slack/answer.go`, `internal/chat/slack/endline.go`, `web/DESIGN.md`, and `api.ts`, `needs.ts`, `outcome.ts`, `rooms-list.ts`, `rooms-table.ts`, `run-status.ts`, `summary.ts` in `web/src/`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Pages: `api.md`, `narration.md`, `slack.md` and `task-crd.md` in `website/content/docs/reference/`, `plans-and-splits.md` and `when-the-factory-needs-you.md` in `website/content/docs/use/workflow/`
- Test: `internal/factory/reconciler/depends_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/factory/narrate/status_test.go`, `internal/summary/needs_test.go`, `internal/summary/runstatus_cases.json`, `internal/roomview/card_test.go`, `internal/chat/slack/answer_test.go`, `internal/humanapi/rooms_list_test.go`, `web/test/needs.test.ts`, `web/test/outcome.test.ts`, `web/test/rooms-list.test.ts`

**Interfaces:**
- Consumes: task 1's `waitsFor` and `lost`; task 2's `envelope.WaitsForFact` and `Fact()`; `(r *Reconciler) to(t *v1alpha1.Task, phase, reason string)`, `narrateLater(t *v1alpha1.Task, e narrate.Event)`
- Produces:
  - `TaskStatus.StartAnyway bool`
  - `(r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) bool`: true when the question went away
  - `startAnyway(t *v1alpha1.Task, reason string)`: what a retry means to a task that asked for `reason`
  - `narrate.DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) narrate.Event`; `narrate.StatusFacts.WaitsFor`
  - `summary.LostWords(w *envelope.WaitsForFact) string`; `summary.Need.WaitsFor *envelope.WaitsForFact`, set on a `recovery` that asks this question
  - In `web/src/`, `lostWords(w?: { issue: number; why: string }): string` and `ackText(action: Record<string, unknown>, n?: NeedItem): string`

- [ ] **Step 1: Write the failing tests**

`TestHowAQuestionAboutADependencyEnds` has one case for each way out: every surface's answer, the issue reopened or completed, a failed read, and a week with no answer.

````diff
--- a/internal/chat/slack/answer_test.go
+++ b/internal/chat/slack/answer_test.go
@@ -11,2 +11,3 @@ import (
 	"github.com/Smana/maku/internal/chat"
+	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/summary"
@@ -54,2 +55,31 @@ func TestQuestionLineQuotesBrokerQuestion(t *testing.T) {
 
+// A dropped dependency is said in words, with today's retry as Start anyway. Slack discards nothing, so the
+// line sends the reader to the room page for that.
+func TestADroppedDependencyOffersStartAnyway(t *testing.T) {
+	for _, on := range [][]string{{"retry"}, nil} {
+		rig, ab := actsRig(t, on...)
+		ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "Escalated", "dependency_dropped"
+		ab.sum.Status.WaitsFor = &summary.WaitsFor{WaitsForFact: envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped}}
+		rig.webhook(`{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"dependency_dropped"}`)
+		p := rig.lastPost()
+		if want := "<@U02DEF> Needs you: #12 was dropped; this task was waiting for it. Start it anyway (`/factory retry` on the issue), or drop the task on the room page, https://rooms.example/r/" +
+			answerRoom + ". If nothing is done, it stops in 7 days."; p.text != want {
+			t.Fatalf("%q, want %q", p.text, want)
+		}
+		if len(on) == 0 {
+			if len(p.blocks) != 0 {
+				t.Fatalf("no button where retry is off: %s", p.blocks)
+			}
+			continue
+		}
+		if btns := blocksOf(t, p.blocks)[1].buttons(t); len(btns) != 1 || btns[0].Text.Text != "Start anyway" || btns[0].ActionID != actionActRetry || btns[0].Value != "v1|act|retry|"+answerRoom {
+			t.Fatalf("%+v", btns)
+		}
+		pressAct(t, rig, "U07GHI", p.ts, actionActRetry, "v1|act|retry|"+answerRoom, "1729.0601")
+		if c := rig.lastPost(); c.text != "<@U07GHI>: start task #42 without waiting for #12 or any other issue?" || !strings.Contains(string(c.blocks), `"text":"Start anyway"`) {
+			t.Fatalf("%q %s", c.text, c.blocks)
+		}
+	}
+}
+
 func TestAnswerConfirmShowsExactWords(t *testing.T) {
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -923,2 +923,3 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 	tk.Status.Split = &v1alpha1.SplitStatus{Of: 2}
+	tk.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: 12, Why: v1alpha1.WaitDropped}
 	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
@@ -941,2 +942,3 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"NeedsAuthor":              {NeedsAuthor(tk, "Which command?", "Use task check", []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
+		"DependencyLost":           {DependencyLost(tk, []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
 		"SplitProposed":            {SplitProposed(tk, "too wide", []string{"part 1", "part 2"}, []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
--- a/internal/factory/narrate/status_test.go
+++ b/internal/factory/narrate/status_test.go
@@ -15,2 +15,3 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -456 +457,12 @@ func (f *statusForge) count(call string) int {
 }
+
+// The issue's status comment says what the task waits for, as its room does: after a question that went away
+// by itself, it would otherwise read "waiting on: nobody".
+func TestStatusSaysWhatATaskWaitsFor(t *testing.T) {
+	tk := statusTask()
+	tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest = v1alpha1.PhaseTriaged, "waiting_dependency", nil
+	got := Status(tk, statusRoomsURL, StatusFacts{WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}})
+	if !strings.Contains(got, "waiting on: #12 comes first, and it is still open; next: nothing to do") {
+		t.Fatalf("%s", got)
+	}
+}
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -150,4 +150,4 @@ func TestWhatBecameOfADependency(t *testing.T) {
 			case tc.why == v1alpha1.WaitDropped || tc.why == v1alpha1.WaitMissing:
-				if got.Status.Phase != v1alpha1.PhaseNoOp || got.Status.Reason != ReasonDependencyDropped {
-					t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+				if got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Reason != ReasonDependencyDropped || len(g.runs.specs) != 0 {
+					t.Fatalf("%s %s, %d runs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
 				}
@@ -329,35 +329,94 @@ func TestARevertedDependencyIsReadSlowly(t *testing.T) {
 
-// Phase H2: a dependency issue closed as not planned ends its dependents NoOp dependency_dropped with no
-// run started.
-func TestADroppedDependencyEndsItsDependents(t *testing.T) {
-	dep := issueTask("dep11111", 12, "# Base change\n\n## Acceptance check\n- tests pass")
-	dep.Labels = map[string]string{v1alpha1.LabelIssue: "12"}
-
-	child := issueTask("chld2222", 13, "# Dependent change\n\n## Acceptance check\n- tests pass")
-	child.Labels = map[string]string{v1alpha1.LabelIssue: "13"}
-	child.Spec.DependsOn = []int32{12}
-
-	g := newRig(t, dep, child)
-	g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
-	g.f.SetIssue(forge.Issue{Number: 13, State: "OPEN"})
+// dropped is dependentRig once #12 is closed as not planned: chld2222 asks what becomes of it.
+func dropped(t *testing.T) *rig {
+	t.Helper()
+	g := dependentRig(t)
+	g.reconcile(t, "chld2222", 2)
+	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED", ClosedAt: now})
+	g.reconcile(t, "chld2222", 1)
+	return g
+}
 
-	// First waits in Triaged while #12 is open.
+// WS6: a dropped dependency ends nothing. Its task asks a maintainer, once, in its room and on its issue.
+func TestADroppedDependencyAsks(t *testing.T) {
+	g := dropped(t)
 	got := g.reconcile(t, "chld2222", 2)
-	if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency {
-		t.Fatalf("before close: phase=%q reason=%q", got.Status.Phase, got.Status.Reason)
+	if got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Reason != ReasonDependencyDropped || len(g.runs.specs) != 0 {
+		t.Fatalf("%s %s, %d runs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
 	}
+	if f := g.log.facts[got.Status.Facts.Seq]; f.Phase != v1alpha1.PhaseEscalated || f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped}) {
+		t.Fatalf("its room is told what about: %+v", f)
+	}
+	said := eventCommentBodies(g.f, 13)
+	if len(said) != 1 || !strings.Contains(said[0], "#12 was dropped") || !strings.Contains(said[0], "comments `/factory retry`") || !strings.Contains(said[0], "@Smana") {
+		t.Fatalf("%q", said)
+	}
+}
 
-	// #12 is closed as not planned.
-	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED"})
-	g.r.Now = func() time.Time { return now.Add(time.Minute) }
-
-	got = g.reconcile(t, "chld2222", 1)
-	if got.Status.Phase != v1alpha1.PhaseNoOp || got.Status.Reason != ReasonDependencyDropped {
-		t.Fatalf("after unmerged close: phase=%q reason=%q, want NoOp / %s", got.Status.Phase, got.Status.Reason, ReasonDependencyDropped)
+// A maintainer answers with today's retry or today's discard. The question goes away by itself when #12 is
+// reopened, or closed as completed after all; unanswered, it expires as any other does.
+func TestHowAQuestionAboutADependencyEnds(t *testing.T) {
+	annotate := func(t *testing.T, g *rig, key, value string) {
+		t.Helper()
+		tk := g.reconcile(t, "chld2222", 0)
+		tk.Annotations = map[string]string{key: value}
+		if err := g.c.Update(t.Context(), tk); err != nil {
+			t.Fatal(err)
+		}
 	}
-	if len(got.Status.Runs) != 0 || len(g.runs.specs) != 0 {
-		t.Fatalf("dropped dependent must start no run: runs=%d specs=%d", len(got.Status.Runs), len(g.runs.specs))
+	for name, tc := range map[string]struct {
+		then          func(t *testing.T, g *rig)
+		phase, reason string
+		why           string // why it waits then, "" for nothing
+	}{
+		"nobody has answered yet": {func(*testing.T, *rig) {}, v1alpha1.PhaseEscalated, ReasonDependencyDropped, v1alpha1.WaitDropped},
+		"#12 is reopened": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN", StateReason: "REOPENED"})
+		}, v1alpha1.PhaseTriaged, ReasonWaitingDependency, v1alpha1.WaitOpen},
+		"#12 is completed after all": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now})
+		}, v1alpha1.PhaseImplementing, "", ""},
+		"#12 is deleted then": {func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, v1alpha1.PhaseEscalated, ReasonDependencyDropped, v1alpha1.WaitMissing},
+		"/factory retry":      {func(_ *testing.T, g *rig) { g.f.SetComments(13, retryBy(77, "Smana", 0)) }, v1alpha1.PhaseImplementing, "", ""},
+		"maku retry":          {func(t *testing.T, g *rig) { annotate(t, g, v1alpha1.AnnotationRetry, "0:smana") }, v1alpha1.PhaseImplementing, "", ""},
+		"a retry while GitHub cannot say what became of #12": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now})
+			g.f.SetRevertsError(errors.New("502 Bad Gateway"))
+			g.f.SetComments(13, retryBy(77, "Smana", 0))
+		}, v1alpha1.PhaseImplementing, "", ""},
+		"maku cancel --discard": {func(t *testing.T, g *rig) { annotate(t, g, v1alpha1.AnnotationStop, "discard") }, v1alpha1.PhaseStopped, StopDiscarded, v1alpha1.WaitDropped},
+		"a week goes by": {func(_ *testing.T, g *rig) {
+			g.r.Cfg.Current().Caps.EscalatedHours = new(168)
+			g.r.Now = func() time.Time { return now.Add(168 * time.Hour) }
+		}, v1alpha1.PhaseStopped, "escalation_expired", v1alpha1.WaitDropped},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := dropped(t)
+			tc.then(t, g)
+			got := g.reconcile(t, "chld2222", 4)
+			w := got.Status.WaitsFor
+			if got.Status.Phase != tc.phase || got.Status.Reason != tc.reason || (w == nil) != (tc.why == "") || w != nil && w.Why != tc.why {
+				t.Fatalf("%s %s, waits for %+v: want %s %s %s", got.Status.Phase, got.Status.Reason, w, tc.phase, tc.reason, tc.why)
+			}
+			started := strings.HasPrefix(name, "/factory") || strings.HasPrefix(name, "maku retry") || strings.HasPrefix(name, "a retry")
+			if got.Status.StartAnyway != started {
+				t.Fatalf("startAnyway %v: only a retry says it waits for nothing any more", got.Status.StartAnyway)
+			}
+			if said := strings.Join(eventCommentBodies(g.f, 13), "\n"); strings.Contains(said, "starts without waiting for #12 or any other issue, as @") != started {
+				t.Fatalf("%s", said)
+			}
+		})
 	}
-	if g.r.noopRetryable(got) {
-		t.Fatal("dependency_dropped NoOp task must not be retryable")
+}
+
+// Dropped, reopened, then dropped again is a second question.
+func TestADependencyDroppedAgainAsksAgain(t *testing.T) {
+	g := dropped(t)
+	for i, issue := range []forge.Issue{{Number: 12, State: "OPEN", StateReason: "REOPENED"}, {Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED"}} {
+		g.r.Now = func() time.Time { return now.Add(time.Duration(i+1) * time.Hour) }
+		g.f.SetIssue(issue)
+		g.reconcile(t, "chld2222", 2)
+	}
+	if said := eventCommentBodies(g.f, 13); len(said) != 2 || g.reconcile(t, "chld2222", 0).Status.Phase != v1alpha1.PhaseEscalated {
+		t.Fatalf("%q", said)
 	}
--- a/internal/humanapi/rooms_list_test.go
+++ b/internal/humanapi/rooms_list_test.go
@@ -260,2 +260,21 @@ func TestARoomRowSaysWhatItsTaskWaitsFor(t *testing.T) {
 
+// askingRoom is a room whose task asks about w, the issue it waited for.
+func askingRoom(v *hubView, id, repo string, w envelope.WaitsForFact) *v1alpha1.Room {
+	r := waitingRoom(v, id, repo)
+	r.Status.Task.Phase = "Escalated"
+	v.evs[len(v.evs)-1].Payload = envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Escalated", Reason: "dependency_dropped", WaitsFor: &w})
+	return r
+}
+
+// Once that issue is dropped, the row says so and needs its owner.
+func TestARoomRowSaysItsDependencyWasDropped(t *testing.T) {
+	e := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) {
+		s.Rooms = roomClient(t, askingRoom(v, roomID, "Smana/a", envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped}))
+	})
+	rows := rowsFor(t, e, "", admin("boss"))
+	if len(rows) != 1 || rows[0].Status == nil || rows[0].Status.Text != "Escalated — #12 was dropped" || rows[0].NeedsYou != 1 || rows[0].Need == nil || rows[0].Need.WaitsFor == nil {
+		t.Fatalf("%+v", rows)
+	}
+}
+
 // G4: the split proposal and a second maintainer's merge are in the row list, and appear in room_wait
--- a/internal/roomview/card_test.go
+++ b/internal/roomview/card_test.go
@@ -881,2 +881,12 @@ func TestCardYouCanNamesCLICommands(t *testing.T) {
 
+// The two answers to a dropped dependency are today's retry and today's discard, named for what they do.
+func TestCardNamesTheAnswersToADroppedDependency(t *testing.T) {
+	w := &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped}
+	txt := card1(t, summary.Summary{Room: "3buqdlot", URL: rooms + "/r/3buqdlot",
+		NeedsYou: []summary.Need{{Kind: summary.NeedRecovery, ID: "dependency_dropped", WaitsFor: w}}}, textOpts(now))
+	if !strings.Contains(txt, "start it anyway with maku retry 3buqdlot · drop the task with maku cancel --discard 3buqdlot") {
+		t.Fatalf("%s", txt)
+	}
+}
+
 func TestCardRendersParentSplitParts(t *testing.T) {
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -490,2 +490,28 @@ func TestARecoveryOffersNoDeeperRunAboveTheConfirmedCost(t *testing.T) {
 
+// A task whose dependency was dropped asks one question: start it anyway, today's retry, or drop it. It never
+// failed, so the inbox does not say so.
+func TestADroppedDependencyIsAQuestionOfItsOwn(t *testing.T) {
+	in := summary.NeedsIn{Room: "chld2222", URL: "https://rooms.example/r/chld2222", Repository: "Smana/maku", FactsRead: true,
+		GitHub: summary.GitHubStanding{Login: "bob", MayWrite: true},
+		Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: "dependency_dropped", WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped},
+			Issue: &envelope.IssueFact{Number: 13, URL: "https://github.com/Smana/maku/issues/13"}}}
+	got := summary.Items(in)
+	if len(got) != 1 || got[0].Kind != summary.NeedRecovery || got[0].Type != summary.TypeBlocked || got[0].Act != "retry" || got[0].ID != "dependency_dropped" {
+		t.Fatalf("items %+v", got)
+	}
+	n := got[0]
+	if n.What != "#12 was dropped: a maintainer comments `/factory retry` on issue #13 to start it anyway, or drops the task from its room" ||
+		n.Why != "this task was waiting for it" || n.Action.Label != "start it anyway or drop the task" || n.WaitsFor == nil || *n.WaitsFor != *in.Facts.WaitsFor {
+		t.Fatalf("%+v", n)
+	}
+	why, next := summary.Waiting(in.Facts)
+	if why != "#12 was dropped; this task was waiting for it" || next != "a maintainer comments `/factory retry` to start it anyway, or drops the task from its room" {
+		t.Fatalf("%q, %q", why, next)
+	}
+	in.Facts.WaitsFor.Why = envelope.WaitMissing
+	if n := summary.Items(in)[0]; !strings.HasPrefix(n.What, "Maku can't find #12 any more: ") {
+		t.Fatalf("%q", n.What)
+	}
+}
+
 // F-4, gcp-0 drill (#519): at a held task cap the recovery offers no plain retry, and its next step
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -20,2 +20,4 @@
   {"name": "escalated with a failure reason says it", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "budget-task"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — too little task budget left for a run"}},
+  {"name": "a task whose dependency was dropped", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"issue": 12, "why": "dropped"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — #12 was dropped"}},
+  {"name": "a task whose dependency is gone", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"issue": 12, "why": "missing"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — Maku can't find #12 any more"}},
   {"name": "escalated for a maintainer", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "contract_disputed"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — a maintainer decides"}},
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -590,2 +590,27 @@ describe("a need's one action", () => {
   });
+  // WS6: today's retry and today's stop with discard, named for what they do here.
+  it("asks what becomes of a task whose dependency was dropped: start it anyway, or drop it", () => {
+    const { root, needs, sent } = mount(new RoomState());
+    const dropped = (why: string) => sum([{ kind: "recovery", type: "blocked", act: "retry", id: "dependency_dropped", url: "https://github.com/o/r/issues/13",
+      what: "#12 was dropped: a maintainer comments `/factory retry` on issue #13 to start it anyway, or drops the task from its room",
+      why: "this task was waiting for it", waitsFor: { issue: 12, why } }]);
+    needs.setSummary(dropped("dropped"));
+    const card = () => root.querySelector<HTMLElement>("li.need")!;
+    const press = (act: string) => { const b = card().querySelector<HTMLButtonElement>(`[data-act="${act}"]`)!; b.click(); b.click(); };
+    expect(card().querySelector(".need-title")?.textContent).toBe("#12 was dropped");
+    expect(card().querySelector(".need-why")?.textContent).toBe("This task was waiting for it.");
+    expect([...card().querySelectorAll(".need-act button")].map((b) => b.textContent)).toEqual(["Start anyway", "Drop this task"]);
+    expect([...card().querySelectorAll(".need-starts")].map((b) => b.textContent)).toEqual(
+      ["It starts now, without waiting for #12 or any other issue. Cost not known.", "It stops, and its issue closes as not planned."]);
+    press("need-retry");
+    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "retry" } });
+    needs.onAck({ type: "ack", clientSeq: sent.at(-1)!.clientSeq as number, rejected: "conflict" });
+    press("need-drop");
+    expect(sent.at(-1)).toMatchObject({ type: "act", action: { kind: "cancel", discard: true } });
+    needs.setSummary(dropped("missing"));
+    expect(card().querySelector(".need-title")?.textContent).toBe("Maku can't find #12 any more");
+    // Someone who may start it but not stop it sees one button.
+    const one = needCard({ kind: "recovery", id: "dependency_dropped", what: "w", why: "this task was waiting for it", waitsFor: { issue: 12, why: "dropped" } }, { hands: { retry() {} } });
+    expect([...one.querySelectorAll("button")].map((b) => b.textContent)).toEqual(["Start anyway"]);
+  });
   it("a recovery card offers only what the factory takes: no Retry at a held task cap, and no deeper promise without one", () => {
@@ -669,2 +694,5 @@ describe("a need's one action", () => {
     expect(left({})).toBeUndefined();
+    // No price for its runs is not zero dollars; no run at all is.
+    expect(left({ run: { id: "ikely2yk" }, spend: { usedMicroUSD: 0, limitMicroUSD: 5_100_000 } })).toBeUndefined();
+    expect(left({ run: null, spend: { usedMicroUSD: 0, limitMicroUSD: 5_100_000 } })).toBe(5_100_000);
   });
--- a/web/test/outcome.test.ts
+++ b/web/test/outcome.test.ts
@@ -105,2 +105,3 @@ describe("whether a room has ended", () => {
     ["escalated", { phase: "Escalated", state: "waiting_for_human" }, {}, true],
+    ["asking about an issue it needs", { phase: "Escalated", state: "waiting_for_human", waitsFor: { issue: 12, why: "dropped" } }, {}, false],
     ["stopped", { phase: "Stopped", state: "stopped" }, {}, true],
--- a/web/test/rooms-list.test.ts
+++ b/web/test/rooms-list.test.ts
@@ -35,2 +35,3 @@ describe("roomAct", () => {
     ["recovery", { retryHeld: true }, "Review", "needs-title"],
+    ["recovery", { waitsFor: { issue: 12, why: "dropped" } }, "Decide", "needs-title"],
     ["failed_check", {}, "Retry", "needs-title"],
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/humanapi ./internal/factory/narrate ./internal/factory/reconciler -run 'Dependency|WaitsFor|StatusLine|NarrationEvent' -count=1
```

Expected: `TestADroppedDependencyOffersStartAnyway` fails in Slack, and the other builds fail, among them with `got.Status.StartAnyway undefined` and `undefined: DependencyLost`.

```bash
cd web && npx vitest run test/needs.test.ts test/outcome.test.ts test/rooms-list.test.ts test/run-status.test.ts
```

Expected: 6 failed, 180 passed. One is `expected 'Run this task again?' to be '#12 was dropped'`.

- [ ] **Step 3: Remember the answer**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -681,2 +681,5 @@ type TaskStatus struct {
 	WaitsFor *WaitsFor `json:"waitsFor,omitempty"`
+	// A maintainer started the task anyway: spec.dependsOn holds it back no longer.
+	// +optional
+	StartAnyway bool `json:"startAnyway,omitempty"`
 	// The scoper's outcome (scoper design SC8): set when the scoper ends, cleared on a plan revision.
````

```bash
task crd:gen
```

- [ ] **Step 4: Ask, and take the answer**

````diff
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -420,2 +420,22 @@ func NeedsAuthor(t *v1alpha1.Task, question, assumption string, maintainers []st
 
+// DependencyLost asks the maintainers what becomes of a task whose dependency (status.waitsFor) was dropped
+// or cannot be found: start it anyway, or drop it. A second question about the same issue is posted again.
+func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Event {
+	w := t.Status.WaitsFor
+	var at int64
+	if t.Status.PhaseSince != nil {
+		at = t.Status.PhaseSince.Unix()
+	}
+	body := fmt.Sprintf("%s. Agent factory task `%s` was waiting for it.\n\n**To start it anyway**, a maintainer comments `/factory retry`. "+
+		"**To drop the task**, open [its room](%s/r/%s): this issue is then closed as not planned.", summ.LostWords(w.Fact()), t.Name, strings.TrimSuffix(roomsURL, "/"), t.Name)
+	if w.Why == v1alpha1.WaitDropped {
+		body += fmt.Sprintf(" If #%d is reopened, or closed as completed after all, the question goes away by itself.", w.Issue)
+	}
+	body += " Without an answer, the task stops when its escalation expires."
+	if len(maintainers) > 0 {
+		body += "\n\n@" + strings.Join(maintainers, " @") + ": this task waits on a maintainer."
+	}
+	return Event{Key: fmt.Sprintf("dependency-lost-%d-%d", w.Issue, at), Class: ClassNeedsYou, Body: body}
+}
+
 // SplitProposed is the split's one comment on the parent issue (splitter design SL4): the plan, and
@@ -755,3 +775,4 @@ func RemindedSince(t *v1alpha1.Task) (time.Time, bool) {
 // per retry. after is the reason it had escalated: a retry never gives review rounds back (T5),
-// so after the rounds ran out it says what the retry buys.
+// so after the rounds ran out it says what the retry buys. A task that asked about an issue
+// it waited for (status.waitsFor) starts without it.
 func Retrying(t *v1alpha1.Task, by, after string) Event {
@@ -762,2 +783,5 @@ func Retrying(t *v1alpha1.Task, by, after string) Event {
 	}
+	if w := t.Status.WaitsFor; w != nil && after == "dependency_dropped" {
+		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for #%d or any other issue, as @%s asked.", t.Name, w.Issue, by)
+	}
 	return Event{Key: fmt.Sprintf("retry-%d", t.Status.Retries), Class: ClassChanged, Body: body}
--- a/internal/factory/narrate/status.go
+++ b/internal/factory/narrate/status.go
@@ -27,2 +27,3 @@ type StatusFacts struct {
 	Split           *envelope.SplitFact
+	WaitsFor        *envelope.WaitsForFact
 }
@@ -63,3 +64,3 @@ func Status(t *v1alpha1.Task, roomsURL string, wf StatusFacts, mergeByApproval .
 	waiting := "nobody"
-	facts := &envelope.TaskFacts{Phase: t.Status.Phase, Reason: t.Status.Reason,
+	facts := &envelope.TaskFacts{Phase: t.Status.Phase, Reason: t.Status.Reason, WaitsFor: wf.WaitsFor,
 		MergeByApproval: len(mergeByApproval) > 0 && mergeByApproval[0]}
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -81,3 +81,3 @@ var table = map[string]Words{
 	"deleted":                     {Short: "the run's claim was deleted", Long: "the run's claim was deleted", Next: ""},
-	"dependency_dropped":          {Short: "a dependency was closed unmerged", Long: "an issue this task depends on was closed without a merged pull request", Next: ""},
+	"dependency_dropped":          {Short: "an issue it waited for was dropped", Long: "an issue this task waited for was closed as not planned, or Maku cannot find it any more", Next: "a maintainer starts the task anyway (`/factory retry`), or drops it from its room"},
 	"diff_unreadable":             {Short: "a changed file could not be read, so th…", Long: "a changed file could not be read, so the gate cannot prove the diff", Next: "a maintainer inspects the unreadable file and merges by hand"},
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -43,5 +43,6 @@ type dependency struct {
 // awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
-// no run and no slot until then. A read that fails leaves it waiting, and the retried pass asks again.
+// no run and no slot until then. One that is dropped or missing is asked about (WS6). A read that fails
+// leaves it waiting, and the retried pass asks again.
 func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
-	if len(t.Spec.DependsOn) == 0 {
+	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway {
 		return false, nil
@@ -58,3 +59,5 @@ func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config,
 	if w != nil && lost(w.Why) {
-		return true, r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, ReasonDependencyDropped)
+		r.to(t, v1alpha1.PhaseEscalated, ReasonDependencyDropped)
+		narrateLater(t, narrate.DependencyLost(t, r.repo(cfg, t).Maintainers, cfg.RoomsURL))
+		r.outcome(ctx, cfg, t)
 	}
@@ -63,2 +66,30 @@ func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config,
 
+// dependencyReturn sends t, which asks about a dependency, back to Triaged once that issue is open again or
+// done after all, and reports whether it did. A read that fails is no answer: the question stays.
+func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) bool {
+	if t.Status.Reason != ReasonDependencyDropped {
+		return false
+	}
+	w, err := r.waitsFor(ctx, t)
+	if err != nil {
+		r.log().Warn("dependency unreadable", "task.id", t.Name, "err", err)
+		return false
+	}
+	t.Status.WaitsFor = w
+	if w == nil {
+		r.to(t, v1alpha1.PhaseTriaged, "")
+	} else if !lost(w.Why) {
+		r.to(t, v1alpha1.PhaseTriaged, ReasonWaitingDependency)
+	}
+	return t.Status.Phase == v1alpha1.PhaseTriaged
+}
+
+// startAnyway is what a retry means to a task that asked about a dependency, its reason until then: it waits
+// for none of them any more.
+func startAnyway(t *v1alpha1.Task, reason string) {
+	if reason == ReasonDependencyDropped {
+		t.Status.StartAnyway, t.Status.WaitsFor = true, nil
+	}
+}
+
 // sayWhoDidTheWork posts in t's room who closed the issues it waited for, once each: no merge of Maku's
--- a/internal/factory/reconciler/status_comment.go
+++ b/internal/factory/reconciler/status_comment.go
@@ -33,3 +33,3 @@ func (r *Reconciler) statusFactsCtx(ctx context.Context, cfg *config.Config, t *
 	sf.Strip = summary.StripWithDurations(fl)
-	sf.Split = f.Split
+	sf.Split, sf.WaitsFor = f.Split, f.WaitsFor
 	if t.Status.Phase == v1alpha1.PhaseAwaitingHuman && t.Status.Reason == ReasonPlanReview &&
--- a/internal/factory/reconciler/stepup.go
+++ b/internal/factory/reconciler/stepup.go
@@ -248,2 +248,3 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 	p.Resolved = true // only now: a refused step leaves the choice to the next scoper
+	startAnyway(t, t.Status.Reason)
 	r.stepped(t, d)
--- a/internal/factory/reconciler/watch.go
+++ b/internal/factory/reconciler/watch.go
@@ -547,2 +547,5 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	}
+	if r.dependencyReturn(ctx, t) {
+		return nil
+	}
 	// #628: a return the factory cannot read is no return: it never blocks a retry or the expiry.
@@ -619,2 +622,3 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	narrateLater(t, narrate.Retrying(t, c.Author, after))
+	startAnyway(t, after)
 	return nil
````

- [ ] **Step 5: Word the question once, for every surface**

````diff
--- a/internal/humanapi/rooms.go
+++ b/internal/humanapi/rooms.go
@@ -873,5 +873,6 @@ var waits = map[string]bool{"Triaged": true, "Queued": true, "AwaitingCI": true,
 
-// waitsFor is the issue a task in phase waits for, from its room's last facts: read only while it may wait.
+// waitsFor is the issue a task in phase waits for or asks about, from its room's last facts: read only while
+// it may do either.
 func waitsFor(phase string, facts factsFn) *envelope.WaitsForFact {
-	if phase != "Triaged" {
+	if phase != "Triaged" && phase != "Escalated" {
 		return nil
--- a/internal/roomview/card.go
+++ b/internal/roomview/card.go
@@ -869,2 +869,7 @@ func (c *card) actions(s summary.Summary) {
 			case summary.NeedRecovery:
+				if n.WaitsFor != nil {
+					can = append(can, "start it anyway with "+c.command("maku retry "+s.Room),
+						"drop the task with "+c.command("maku cancel --discard "+s.Room))
+					break
+				}
 				if n.RetryHeld && n.Deeper == nil {
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -361,2 +361,8 @@ func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
 	n.Action = NeedAction{Kind: "retry", Label: "retry the task or close the room", URL: in.URL}
+	if w := LostWords(f.WaitsFor); w != "" { // nothing failed: the issue it waited for is not coming
+		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, "this task was waiting for it"
+		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to start it anyway, or drops the task from its room", w, n.Issue))
+		n.Action.Label = "start it anyway or drop the task"
+		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
+	}
 	if do := notRetried(f.Reason); do != "" {
--- a/internal/summary/runstatus.go
+++ b/internal/summary/runstatus.go
@@ -5,2 +5,3 @@ package summary
 import (
+	"cmp"
 	"fmt"
@@ -85,3 +86,3 @@ type StatusIn struct {
 	Now          time.Time
-	// WaitsFor is the issue the task waits for before it starts.
+	// WaitsFor is the issue the task waits for before it starts, or asks about.
 	WaitsFor *envelope.WaitsForFact
@@ -155,3 +156,3 @@ func StatusLine(in StatusIn) RunStatus {
 	case in.Phase == "Escalated":
-		if w := failureWords()[in.ReasonCode]; w != "" {
+		if w := cmp.Or(LostWords(in.WaitsFor), failureWords()[in.ReasonCode]); w != "" {
 			return s(KindWaiting, "⏳", "Escalated — "+w)
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -242,2 +242,5 @@ type Need struct {
 	RetryHeld bool `json:"retryHeld,omitempty"`
+	// WaitsFor marks a recovery need that asks what becomes of a task whose dependency was dropped or is
+	// missing: a retry starts it anyway, a stop with discard drops it. Absent for every other need.
+	WaitsFor *envelope.WaitsForFact `json:"waitsFor,omitempty"`
 	// Source is where the item was derived from: for the tests, never in the object a surface renders.
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -279,2 +279,3 @@ var summaryReasonCodes = []string{
 	"child_dropped",
+	"dependency_dropped",
 	"family_dropped",
@@ -476,2 +477,14 @@ func waitsFor(w envelope.WaitsForFact) (reason, next string) {
 
+// LostWords is what became of an issue no wait brings back, "" for one a task still waits for.
+func LostWords(w *envelope.WaitsForFact) string {
+	switch {
+	case w == nil:
+	case w.Why == envelope.WaitDropped:
+		return fmt.Sprintf("#%d was dropped", w.Issue)
+	case w.Why == envelope.WaitMissing:
+		return fmt.Sprintf("Maku can't find #%d any more", w.Issue)
+	}
+	return ""
+}
+
 func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
@@ -534,2 +547,5 @@ func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
 	case "Escalated":
+		if w := LostWords(f.WaitsFor); w != "" {
+			return w + "; this task was waiting for it", "a maintainer comments `/factory retry` to start it anyway, or drops the task from its room"
+		}
 		if why == "" {
````

- [ ] **Step 6: Ask it in Slack**

Slack has the first button only. The room link beside it leads to the second: Slack has no discard today, and this fix adds none.

````diff
--- a/internal/chat/slack/acts.go
+++ b/internal/chat/slack/acts.go
@@ -30,2 +30,3 @@ const (
 	actRetryPromptNoIssue = "<@%s>: retry this task? It runs again from where it stopped."
+	actStartAnywayPrompt  = "<@%s>: start task #%d without waiting for #%d or any other issue?"
 
@@ -38,2 +39,3 @@ const (
 	actLineRetryDeeperLabel    = "Run again deeper"
+	actStartAnywayLabel        = "Start anyway"
 
@@ -119,4 +121,4 @@ func parseActValue(v string) (action, room string, ok bool) {
 // actLineBlocks attaches modal and action buttons to thread lines: Answer (modal trigger, D10) on
-// needs_author waits when answer is enabled, Stop on waiting-for-human lines when stop is enabled,
-// and Retry on escalated end lines when retry is enabled, with Run again deeper where a step is offered.
+// needs_author waits when answer is enabled, Start anyway (a retry) on a dropped dependency's when retry is
+// enabled, Stop on waiting-for-human lines when stop is enabled, and Retry on escalated end lines when retry is enabled, with Run again deeper where a step is offered.
 func actLineBlocks(e webhook.Event, ch Channel, line string, sums ...summary.Summary) json.RawMessage {
@@ -142,2 +144,11 @@ func actLineBlocksWith(e webhook.Event, actsOn func(string) bool, line string, s
 		}
+		if webhook.Clip("reason", e.Reason) == reasonDependencyDropped && actsOn(actRetry) {
+			buttons = append(buttons, slackButton{
+				Type:     "button",
+				Text:     &slackBlockText{Type: "plain_text", Text: actStartAnywayLabel},
+				ActionID: actionActRetry,
+				Value:    actValue(actRetry, e.Room),
+				Style:    chat.StylePrimary,
+			})
+		}
 		if actsOn(actStop) {
@@ -240,5 +251,8 @@ func (a *App) actConfirm(ctx context.Context, th Thread, action, room, user stri
 		confirmLabel, style = actConfirmRetryLabel, "primary"
-		if issue > 0 {
+		switch w := sum.Status.WaitsFor; {
+		case w != nil && issue > 0:
+			confirmLabel, text = actStartAnywayLabel, fmt.Sprintf(actStartAnywayPrompt, user, issue, w.Issue)
+		case issue > 0:
 			text = fmt.Sprintf(actRetryPrompt, user, issue)
-		} else {
+		default:
 			text = fmt.Sprintf(actRetryPromptNoIssue, user)
--- a/internal/chat/slack/answer.go
+++ b/internal/chat/slack/answer.go
@@ -25,2 +25,5 @@ const (
 
+// reasonDependencyDropped is the wait of a task whose dependency was dropped: start it anyway, or drop it.
+const reasonDependencyDropped = "dependency_dropped"
+
 // waitingLine renders a room.waiting_for_human thread line under the needs_you class (G6):
@@ -37,2 +40,6 @@ func waitingLine(e webhook.Event, sum summary.Summary, th Thread, roomsURL, stop
 	url := strings.TrimSuffix(roomsURL, "/") + "/r/" + e.Room
+	if w := sum.Status.WaitsFor; w != nil && reason == reasonDependencyDropped {
+		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; this task was waiting for it. " +
+			"Start it anyway (`/factory retry` on the issue), or drop the task on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
+	}
 	head := "Needs you (" + webhook.Clip("reason", e.Reason) + ")"
--- a/internal/chat/slack/endline.go
+++ b/internal/chat/slack/endline.go
@@ -83,3 +83,3 @@ func needsYouDefault(e webhook.Event, sum summary.Summary, stop string) string {
 		return stop
-	case reason == "needs_author" || reason == "split_proposed" || hasOpenQuestion(sum):
+	case reason == "needs_author" || reason == "split_proposed" || reason == reasonDependencyDropped || hasOpenQuestion(sum):
 		return stop
````

- [ ] **Step 7: See the Go tests pass**

```bash
go test ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/humanapi ./internal/factory/narrate ./internal/factory/reconciler -run 'Dependency|Wait|StatusLine|Narration|Need|Card|Escalat|Retry|StepUp' -count=1
```

- [ ] **Step 8: Show the two buttons**

**Drop this task** is a stop with `discard`, and falls back to a cancel for whoever may only cancel. A person who may do neither sees the question without that button.

Two things around the card change with it. A room whose task asks has no outcome yet, so the **Outcome** card, "Stopped before any run started", no longer stands under the question. And a task that never ran has its whole limit left: **Start anyway** says how much, where it said "Cost not known."

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -322,4 +322,4 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
   that grows with its text never stretches it. Steer now, the secondary button beside it, matches.
-- **One question, one blue answer.** A card in Needs you is headed by the question it asks; one
-  answer is Primary, the others secondary. Under each answer that starts a run: what starts and its
+- **One question, one blue answer.** A card in Needs you is headed by the question it asks (a dropped
+  dependency's by what happened, "#12 was dropped"); one answer is Primary, the others secondary. Under each answer that starts a run: what starts and its
   ceiling, or "Cost not known." when the broker holds none.
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -90,2 +90,3 @@ export interface NeedItem {
   retryHeld?: boolean; // recovery: the factory refuses a plain retry (the task cap holds, F-4)
+  waitsFor?: { issue: number; why: string }; // recovery: the issue the task waited for was dropped, or is missing
   action?: { kind: string; label: string; url?: string };
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -20,2 +20,3 @@ import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, na
 import type { RoomState } from "./room-state";
+import { lostWords } from "./run-status";
 import { inlineCode, needsItems, spendWords, type ProposedPlan, type Summary } from "./summary";
@@ -37,4 +38,4 @@ export const settledFor = 60_000;
 
-// What a card says, in place of its buttons, once the broker took its act.
-export function ackText(action: Record<string, unknown>): string {
+// What a card says, in place of its buttons, once the broker took its act; n is the item it answered.
+export function ackText(action: Record<string, unknown>, n?: NeedItem): string {
   switch (action.kind) {
@@ -46,3 +47,5 @@ export function ackText(action: Record<string, unknown>): string {
     case "split": return action.decision === "accept" ? "✓ Split accepted — the parts open one at a time." : "✓ Running it whole — the implementer starts next.";
-    case "retry": return action.deeper ? "↻ Deeper run requested — it starts next." : "↻ Retry requested — a new run starts next.";
+    case "stop":
+    case "cancel": return "✓ Drop requested.";
+    case "retry": return n?.waitsFor ? "✓ Start requested — a run starts next." : action.deeper ? "↻ Deeper run requested — it starts next." : "↻ Retry requested — a new run starts next.";
     default: return "✓ Sent.";
@@ -126,2 +129,3 @@ export interface NeedHands {
   retry?(deeper: boolean): void;
+  drop?(): void; // stop the task and discard it
   answer?(text: string): void;
@@ -145,4 +149,5 @@ const NEED_TITLE: Record<string, string> = {
 // recoveryTitle names only what the card offers: Retry unless the task cap holds (F-4), and Run
-// again deeper only when a deeper workflow is offered.
+// again deeper only when a deeper workflow is offered. A dropped dependency's says what happened.
 export function recoveryTitle(n: NeedItem): string {
+  if (n.waitsFor) return lostWords(n.waitsFor);
   if (n.retryHeld) return n.deeper?.workflow ? "Run this task again, deeper?" : n.id === "budget-task" ? "Close this room?" : "The task cannot run again";
@@ -153,5 +158,6 @@ export function recoveryTitle(n: NeedItem): string {
 // can cost. undefined while the broker does not know it (no limit, no price, a figure that may move).
+// A task that never ran spent nothing.
 export function taskLeft(s: Summary): number | undefined {
   const { usedMicroUSD: used = 0, limitMicroUSD: limit = 0 } = s.status.spend ?? {};
-  if (used <= 0 || limit <= used || spendWords(s.status) === "spend settling") return undefined;
+  if ((used <= 0 && s.status.run) || limit <= used || spendWords(s.status) === "spend settling") return undefined;
   return limit - used;
@@ -245,3 +251,3 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
   let performed = false; // a button here does what the item's GitHub comment would
-  if (n.why) li.append(el("p", { className: "need-why", textContent: `Why: ${n.why}` }));
+  if (n.why) li.append(el("p", { className: "need-why", textContent: n.waitsFor ? `${cap(n.why)}.` : `Why: ${n.why}` }));
   if ((n.kind === "merge" || n.kind === "review") && ctx.lookFirst?.length) {
@@ -320,2 +326,10 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     );
+  } else if (n.kind === "recovery" && n.waitsFor) {
+    // Today's retry and today's stop with discard, named for what they do to a task that never ran.
+    const start = actEnabled("retry") && ctx.hands.retry, drop = ctx.hands.drop;
+    performed = !!(start || drop);
+    if (start) bar.append(choice(confirmButton("Start anyway", "need-retry", () => start(false), undefined, { tone: "primary" }),
+      `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
+    if (drop) bar.append(choice(confirmButton("Drop this task", "need-drop", drop, undefined, { tone: "destructive" }), "It stops, and its issue closes as not planned."));
+    if (!performed) bar.append(isGitHubUrl(n.url) ? goLink("Open the issue", n.url!) : where("Only a maintainer starts or drops this task."));
   } else if (n.kind === "recovery") {
@@ -476,3 +490,3 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     const sig = JSON.stringify(itemFor(kind) ?? null);
-    const entry = { phase: (seq ? "sending" : "refused") as ActState["phase"], text: seq ? "Sending…" : notSentText, seq, sig, ok: ackText(action),
+    const entry = { phase: (seq ? "sending" : "refused") as ActState["phase"], text: seq ? "Sending…" : notSentText, seq, sig, ok: ackText(action, itemFor(kind)),
       timer: undefined as ReturnType<typeof setTimeout> | undefined };
@@ -497,2 +511,7 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
       : undefined);
+    // Who may stop the task may drop it: the owner, and a collaborator where the stop act is on (mountStop).
+    const stops = enabledActs.has("stop");
+    const drop = opts.hands?.drop ?? (canAct && (stops || viewer?.role === "owner")
+      ? () => { track("retry", { kind: stops ? "stop" : "cancel", discard: true }); }
+      : undefined);
     const answer = opts.hands?.answer ?? (canAct && enabledActs.has("answer")
@@ -510,3 +529,3 @@ export function mountNeeds(root: HTMLElement, conn: Sender, state: RoomState, yo
     return {
-      hands: { ...(opts.hands ?? {}), retry, answer, split, plan },
+      hands: { ...(opts.hands ?? {}), retry, drop, answer, split, plan },
       release: viewer?.driver ? () => { act(conn, state, { kind: "driver_give", to: "system:factory" }); } : undefined,
--- a/web/src/outcome.ts
+++ b/web/src/outcome.ts
@@ -19,5 +19,7 @@ const nodesOf = (s: Summary): FlowNode[] => s.flow?.nodes ?? [];
 // isEnded: no run is on, and nothing more comes until a person acts. Between two runs, on CI or in
-// the queue the factory still works. A room that waits before its first run has no outcome yet.
+// the queue the factory still works. A room that waits before its first run has no outcome yet, and
+// neither has one whose task asks about an issue it needs.
 export function isEnded(s: Summary): boolean {
   const st = s.status;
+  if (st.waitsFor) return false;
   if ((st.run && !st.run.endedAt) || nodesOf(s).some(isLive)) return false;
--- a/web/src/rooms-list.ts
+++ b/web/src/rooms-list.ts
@@ -49,2 +49,3 @@ export function roomAct(row: RoomRow): { label: string; href: string } | undefin
   else if (n && (n.type || needType(n.kind)) === "question") label = "Answer";
+  else if (n?.waitsFor) label = "Decide";
   else if ((n?.kind === "recovery" || n?.kind === "failed_check") && !n.retryHeld) label = "Retry";
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -16,3 +16,3 @@ export interface RoomRow {
   following?: boolean; needsYou?: number;
-  need?: { kind: string; type?: string; id: string; what: string; url?: string; retryHeld?: boolean };
+  need?: { kind: string; type?: string; id: string; what: string; url?: string; retryHeld?: boolean; waitsFor?: { issue: number; why: string } };
   lastEventAt?: string;
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -19,3 +19,3 @@ export interface StatusIn {
   mergedByHand?: boolean; // a person merged the pull request, not Maku and not another App
-  waitsFor?: { issue: number; why: string }; // the issue a Triaged task waits for, and what became of it
+  waitsFor?: { issue: number; why: string }; // the issue the task waits for or asks about, and what became of it
   mine?: number; others?: number; // live approvals the viewer may decide, and those only others may
@@ -40,2 +40,8 @@ const ROLE = /^[a-z][a-z0-9-]{0,23}$/;
 
+// lostWords is what became of an issue no wait brings back, "" for one a task still waits for:
+// internal/summary/waiting.go's LostWords.
+export function lostWords(w?: { issue: number; why: string }): string {
+  return w?.why === "dropped" ? `#${w.issue} was dropped` : w?.why === "missing" ? `Maku can't find #${w.issue} any more` : "";
+}
+
 export function statusLine(i: StatusIn): RunStatus {
@@ -61,3 +67,3 @@ export function statusLine(i: StatusIn): RunStatus {
   if (i.phase === "Escalated") {
-    const w = i.reasonCode && Object.hasOwn(FAILURES, i.reasonCode) ? FAILURES[i.reasonCode] : "";
+    const w = lostWords(i.waitsFor) || (i.reasonCode && Object.hasOwn(FAILURES, i.reasonCode) ? FAILURES[i.reasonCode] : "");
     return s("waiting", "⏳", w ? `Escalated — ${w}` : "Escalated — a maintainer decides");
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -172,3 +172,3 @@ export interface Summary {
     id: string; what: string; head?: string; deadline?: string; url: string; author?: string; approve?: boolean;
-    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean }[];
+    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean; why?: string; waitsFor?: { issue: number; why: string } }[];
   // The one thing to do for the room and where: "pr" and "answer" are on GitHub, "approve" on this page.
@@ -327,2 +327,3 @@ export function needsItems(s: Summary): NeedItem[] {
       ...(n.retryHeld ? { retryHeld: true } : {}),
+      ...(n.waitsFor ? { waitsFor: n.waitsFor, why: n.why } : {}),
     };
````

- [ ] **Step 9: Generate the reasons, see the page's tests pass, and build the bundle**

```bash
go run hack/gen-reasons.go
cd web && npx tsc --noEmit && npx vitest run test/needs.test.ts test/outcome.test.ts test/rooms-list.test.ts test/run-status.test.ts && npm run build
```

- [ ] **Step 10: Correct the pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -863,3 +863,3 @@ off, it is a `404`, and `inbox` lists the caller's own tasks instead.
 | `scope?` | Effective scope (`mine` or `team`) |
-| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
+| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`; a retry starts it anyway, a stop with `discard` drops it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
 | `teamItems?` | Present when `scope=team` and non-empty: open actionable teammate needs the caller has standing to unblock (four-eyes approvals, requested PR reviews, proposed splits), each carrying `author?` |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -226,2 +226,3 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
 | `resumes_exhausted`, `resume_budget` | The sandbox was lost again, and no resume or no budget is left |
+| `dependency_dropped` | An issue the task waited for was closed as not planned or as a duplicate, deleted, or moved to another repository. Next step: `/factory retry` starts the task without it, and discarding the task from its room drops it. The question goes away by itself when that issue is reopened, or closed as completed after all |
 | `run_unschedulable` | The cluster did not admit the run within `caps.maxPendingMinutes` |
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -373,3 +373,3 @@ By default, the App posts five transitions (`room.task_triaged`, `room.waiting_f
 - `room.task_triaged` (`changed`): `Started #<issue>. Room: <url>` (after one `task` read for the issue number, or `Started. Room: <url>`), with no mention.
-- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
+- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; when an issue the task waited for was dropped (`dependency_dropped`), `<@filer> Needs you: #<issue> was dropped; this task was waiting for it.` with a `Start anyway` button (today's retry, behind the same confirmation) where `retry` is in `intentActions`, and the room link, where a task is dropped; otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
 - `room.pr_opened` (`changed`): `Pull request #<pr> opened: https://github.com/<repo>/pull/<pr>`, the repository from the event or the thread's binding, with no mention.
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -39,3 +39,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `spec.issue` | The issue the factory narrates on; 0 for none |
-| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency` (its room says `Waits for #N`), and ends `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved. Written when a whole plan is filed |
+| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency` (its room says `Waits for #N`), and escalates with `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved: a maintainer starts it anyway, or drops it. Written when a whole plan is filed |
 | `spec.outcome` | `change` (the default: a pull request), `plan-first` (a plan to approve before any code), `review` (a person's pull request reviewed) or `report` (findings posted on the issue) |
@@ -57,2 +57,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `status.waitsFor` | The issue the task waits for: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). Unset once nothing holds the task back |
+| `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
 | `status.classification` | The classifier's `tier`, `confidence`, `classifier`, `fallback` (`none`, `default`, `static`), `shadow` verdicts, `control` (forced to `frontier`) and `fit` (scored at the end) |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -34,3 +34,5 @@ closed the issue as completed. A change that is reverted, by Maku or with GitHub
 for again. When the issue is closed as not planned or as a duplicate, deleted or moved to another
-repository, the slice ends `dependency_dropped`.
+repository, the slice asks what to do
+([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#dropped-issue" >}})): start
+it anyway, or drop it.
 
--- a/website/content/docs/use/workflow/when-the-factory-needs-you.md
+++ b/website/content/docs/use/workflow/when-the-factory-needs-you.md
@@ -5,3 +5,3 @@ weight: 60
 diataxis: how-to
-description: "Every kind of need, what to do for each and where: an approval in the room or Slack, a merge or review on GitHub, a question, a plan or a split to decide, a failed check, a recovery, a hold, a coordination plan."
+description: "Every kind of need, what to do for each and where: an approval in the room or Slack, a merge or review on GitHub, a question, a plan or a split to decide, a dropped issue, a failed check, a recovery, a hold, a coordination plan."
 aliases:
@@ -21,2 +21,3 @@ By the end of this chapter you will know what to do each time a task stops and w
 | [Merge](#hand-off) or [review](#review) | GitHub: review or approve the current head, or `maku approve` | Link to GitHub |
+| [Dropped issue](#dropped-issue): the issue a task waits for will not be done | `/factory retry`, `maku retry`, `maku cancel --discard`, Slack, or the room | **Start anyway**, **Drop this task** |
 | [Failed check](#failed-check) or [recovery](#recovery) | GitHub re-run, `/factory retry [deeper]`, `maku retry`, Slack, or the room | **Retry**, **Run again deeper** |
@@ -76,3 +77,3 @@ assumption and pauses the task (`factory/needs-author`):
 
-<span id="failed-check"></span><span id="recovery"></span><span id="hold"></span><span id="coordination"></span>
+<span id="failed-check"></span><span id="recovery"></span><span id="hold"></span><span id="coordination"></span><span id="dropped-issue"></span>
 
@@ -82,2 +83,6 @@ assumption and pauses the task (`factory/needs-author`):
   retry` to run it as one task ([Splits]({{< relref "/docs/use/workflow/plans-and-splits.md#splits" >}})).
+- **Dropped issue (`dependency_dropped`):** the issue this task waits for was closed as not planned or
+  as a duplicate, deleted, or moved to another repository. **Start anyway** runs the task without it, and
+  without any other issue it waits for; **Drop this task** stops it and closes its issue as not planned. Reopen that other issue, or close it
+  as completed, and the question goes away by itself.
 - **Failed check or recovery** (`budget-task`, `stalled`, `not_met`, a reverted merge): re-run a
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 11: Commit**

```bash
git add api charts config internal web/src web/test web/DESIGN.md website/content/docs
git commit -m "fix(factory): ask when an issue a task waits for is dropped"
```

## Task 4: A maintainer starts a waiting task anyway

WS12: nothing stays stuck. A task that only waits takes the same retry, so `/factory retry`, `maku retry` and Slack work, and the room has **Start anyway** beside **Stop**. The retry is read before GitHub is asked about the dependency, so it also works while GitHub cannot answer.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/factory/api/acts.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/held.go`, `internal/factory/reconciler/watch.go`, `internal/summary/waiting.go`, `web/src/app.css`, `web/src/controls.ts`, `web/src/room.ts`, `web/src/strip.ts`, `web/preview/page.ts`, `web/DESIGN.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js` and `app.css`
- Pages: `website/content/docs/concepts/factory.md`, `api.md`, `cli.md` and `slack.md` in `website/content/docs/reference/`, `website/content/docs/use/cheat-sheet.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Test: `internal/factory/api/acts_test.go`, `internal/factory/reconciler/depends_test.go`, `internal/summary/summary_test.go`, `web/test/polish.test.ts`, `web/test/room.test.ts`

**Interfaces:**
- Consumes: task 3's `startAnyway` and `TaskStatus.StartAnyway`; `(r *Reconciler) command(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR, verb string) (forge.Comment, bool, error)`
- Produces:
  - `(t *v1alpha1.Task) Waits() bool`: triaged, and an issue holds it back
  - `(r *Reconciler) startedAnyway(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error)`: true once a maintainer's retry was taken
  - `(r *Reconciler) retried(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c forge.Comment, after string)`: what every plain retry writes, shared with `escalated`
  - In `web/src/controls.ts`, `mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomState, you: () => Snapshot["you"] | undefined, on: () => boolean)`, whose `offered(): boolean` is true while the button shows; `StripInput.startHere?: boolean` carries it to the line above

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/api/acts_test.go
+++ b/internal/factory/api/acts_test.go
@@ -462,2 +462,22 @@ func TestRetryOnlyEscalated(t *testing.T) {
 
+// WS12: a task that waits for another issue takes a retry too, which starts it anyway; a deeper one answers a
+// run, and it has none.
+func TestRetryOfAWaitingTask(t *testing.T) {
+	waiting := makeActTask("3buqdlot", factoryv1.PhaseTriaged, "waiting_dependency")
+	waiting.Status.WaitsFor = &factoryv1.WaitsFor{Issue: 12, Why: factoryv1.WaitOpen}
+	env := newActEnv(t, waiting, makeActTask("4buqdlot", factoryv1.PhaseTriaged, ""))
+	for _, tc := range []struct{ name, body, want string }{
+		{"4buqdlot", `{"onBehalfOf":"slack:T01ABC/UMAINT"}`, "not_escalated"},
+		{"3buqdlot", `{"onBehalfOf":"slack:T01ABC/UMAINT","deeper":true}`, "not_escalated"},
+		{"3buqdlot", `{"onBehalfOf":"slack:T01ABC/UMAINT"}`, "retried"},
+	} {
+		if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/"+tc.name+"/retries", tc.body)); got != tc.want {
+			t.Fatalf("retry %s %s: got %q, want %q", tc.name, tc.body, got, tc.want)
+		}
+	}
+	if tk := getActTask(t, env.client, "3buqdlot"); !strings.HasPrefix(tk.Annotations[factoryv1.AnnotationRetry], "0:") {
+		t.Fatalf("%v", tk.Annotations)
+	}
+}
+
 // F-4, gcp-0 drill (#519): the route refuses a plain retry the reconciler would refuse, instead
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -5,2 +5,3 @@ package reconciler
 import (
+	"context"
 	"errors"
@@ -20,2 +21,3 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/forge/forgetest"
 )
@@ -423 +425,69 @@ func TestADependencyDroppedAgainAsksAgain(t *testing.T) {
 }
+
+// WS12: the same retry starts a task that only waits, whatever GitHub says of the issue it waits for.
+func TestAWaitingTaskIsStartedAnyway(t *testing.T) {
+	comment := func(id int64, author, body string) func(*testing.T, *rig) {
+		return func(_ *testing.T, g *rig) {
+			c := retryBy(id, author, 0)
+			c.Body = body
+			g.f.SetComments(13, c)
+		}
+	}
+	for name, tc := range map[string]struct {
+		then    func(t *testing.T, g *rig)
+		started bool
+	}{
+		"/factory retry": {comment(77, "Smana", "/factory retry"), true},
+		"maku retry": {func(t *testing.T, g *rig) {
+			tk := g.reconcile(t, "chld2222", 0)
+			tk.Annotations = map[string]string{v1alpha1.AnnotationRetry: "0:smana"}
+			if err := g.c.Update(t.Context(), tk); err != nil {
+				t.Fatal(err)
+			}
+		}, true},
+		"while GitHub cannot say whether #12 was reverted": {func(t *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now})
+			g.f.SetRevertsError(errors.New("502 Bad Gateway"))
+			comment(77, "Smana", "/factory retry")(t, g)
+		}, true},
+		"while GitHub says nothing of #12": {func(t *testing.T, g *rig) {
+			g.r.Forge = issueFails{g.f, 12}
+			comment(77, "Smana", "/factory retry")(t, g)
+		}, true},
+		"not by someone who does not maintain the repository": {comment(77, "mallory", "/factory retry"), false},
+		"not by a deeper retry, which answers a run":          {comment(77, "Smana", "/factory retry deeper"), false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := dependentRig(t)
+			g.reconcile(t, "chld2222", 2)
+			tc.then(t, g)
+			got := g.reconcile(t, "chld2222", 2)
+			if !tc.started {
+				if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.WaitsFor == nil || got.Status.StartAnyway {
+					t.Fatalf("%s %s: it still waits", got.Status.Phase, got.Status.Reason)
+				}
+				return
+			}
+			if got.Status.Phase != v1alpha1.PhaseImplementing || !got.Status.StartAnyway || got.Status.WaitsFor != nil || got.Status.Retries != 1 || len(g.runs.specs) != 1 {
+				t.Fatalf("%s %s, %+v", got.Status.Phase, got.Status.Reason, got.Status.WaitsFor)
+			}
+			said := strings.ToLower(strings.Join(eventCommentBodies(g.f, 13), "\n"))
+			if strings.Count(said, "starts without waiting for #12 or any other issue, as @smana asked") != 1 || strings.Contains(said, "held `/factory retry`") {
+				t.Fatalf("%s", said)
+			}
+		})
+	}
+}
+
+// issueFails is GitHub not answering about one issue.
+type issueFails struct {
+	*forgetest.Fake
+	issue int
+}
+
+func (f issueFails) IssueState(ctx context.Context, n int) (forge.IssueStatus, error) {
+	if n == f.issue {
+		return forge.IssueStatus{}, errors.New("502 Bad Gateway")
+	}
+	return f.Fake.IssueState(ctx, n)
+}
--- a/internal/summary/summary_test.go
+++ b/internal/summary/summary_test.go
@@ -425,5 +425,5 @@ func TestAWaitingTaskSaysWhatFor(t *testing.T) {
 		envelope.WaitOpen: {"⏳ Waits for #12", "#12 comes first, and it is still open",
-			"nothing to do: it starts once #12 is merged, or closed as completed"},
+			"nothing to do: it starts once #12 is merged, or closed as completed. To start it anyway, a maintainer comments `/factory retry`"},
 		envelope.WaitReverted: {"⏳ Waits for #12: its change was reverted", "#12 comes first, and its change was reverted",
-			"nothing to do: it starts once #12 is merged again, or closed as completed again"},
+			"nothing to do: it starts once #12 is merged again, or closed as completed again. To start it anyway, a maintainer comments `/factory retry`"},
 	} {
--- a/web/test/polish.test.ts
+++ b/web/test/polish.test.ts
@@ -119,2 +119,5 @@ describe("hit areas", () => {
   });
+  it("gives each button beside Stop a full target", () => {
+    expect(decl(outside, ".page-header button.destructive, .band-stop button")).toMatch(/min-height:\s*var\(--hit\)/);
+  });
   it("grows the Now line on a phone, where its clamp would clip a pseudo-element", () => {
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -1495,2 +1495,37 @@ describe("the room page", () => {
 
+  // WS12: today's retry, offered beside Stop while the task only waits for another issue.
+  it("offers Start anyway beside Stop on a task that waits for another issue", async () => {
+    const app = document.createElement("div");
+    const sockets: FakeSocket[] = [];
+    const sum = {
+      apiVersion: "summary/v1", room: "3kq7x2ma", url: "https://rooms.example/r/3kq7x2ma",
+      status: { phase: "Triaged", waitsFor: { issue: 12, why: "open" }, next: "nothing to do: it starts once #12 is merged. To start it anyway, a maintainer comments `/factory retry`", run: null, budget: null, pr: null, issue: { number: 13, url: "https://github.com/o/r/issues/13" }, lastVerdict: null } as Record<string, unknown>,
+      needsYou: [], actions: [], notes: { untrusted: true, items: [] }, cursor: "seq:1",
+    };
+    const get = (async (url: string) => new Response(JSON.stringify(String(url).includes("/summary") ? sum : { apiVersion: "needs/v1", items: [] }), { status: 200 })) as unknown as typeof fetch;
+    mountRoom(app, "3kq7x2ma", theme, { socket: (url) => { const s = new FakeSocket(url); sockets.push(s); return s; }, random: () => 0, get, roomActs: ["retry"] });
+    const s = sockets[0];
+    s.open();
+    s.recv({ type: "state", throughSeq: 0, snapshot: snapshot({ role: "collaborator" }) });
+    s.recv({ type: "sync", fromSeq: 1, throughSeq: 0 });
+    await vi.advanceTimersByTimeAsync(0);
+    const slot = app.querySelector<HTMLElement>(".band-stop")!;
+    const start = slot.querySelector<HTMLButtonElement>('button[data-act="start_anyway"]')!;
+    expect([start.textContent, !!start.closest("[hidden]")]).toEqual(["Start anyway", false]);
+    expect(app.querySelector(".next-what")?.textContent).toBe("Nothing to do: it starts once #12 is merged"); // not the command the button does
+    start.click();
+    expect(slot.textContent).toContain("It starts now, without waiting for #12 or any other issue.");
+    start.click();
+    expect(s.sent.at(-1)).toMatchObject({ type: "act", action: { kind: "retry" } });
+    expect(start.disabled).toBe(true);
+    s.recv({ type: "ack", clientSeq: s.sent.at(-1)!.clientSeq as number, rejected: "not_maintainer" });
+    await vi.advanceTimersByTimeAsync(0);
+    expect([start.disabled, slot.textContent]).toEqual([false, expect.stringContaining("Only a maintainer of the repository, or whoever asked for the task")]);
+    // It has started: nothing is left to start.
+    sum.status = { ...sum.status, phase: "Queued", waitsFor: undefined };
+    s.recv(event(1, "state_changed", { kind: "task", phase: "Queued" }));
+    await vi.advanceTimersByTimeAsync(1000);
+    expect(!!start.closest("[hidden]")).toBe(true);
+  });
+
   it("offers Remember this once the broker says the viewer may teach, and posts the rule", async () => {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/summary ./internal/factory/api ./internal/factory/reconciler -run 'Waiting' -count=1
```

Expected: `TestRetryOfAWaitingTask` answers `not_escalated` where `retried` is wanted, and `TestAWaitingTaskIsStartedAnyway` stays `Triaged waiting_dependency`.

```bash
cd web && npx vitest run test/room.test.ts test/polish.test.ts
```

Expected: 2 failed, 175 passed: the button is not there, and no rule gives it a height.

- [ ] **Step 3: Take a retry from a task that waits**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -1015,2 +1015,5 @@ type WaitsFor struct {
 
+// Waits reports that t only waits for another issue before it starts: a retry starts it anyway.
+func (t *Task) Waits() bool { return t.Status.Phase == PhaseTriaged && t.Status.WaitsFor != nil }
+
 // Fact is w as the task's room reads it.
--- a/internal/factory/api/acts.go
+++ b/internal/factory/api/acts.go
@@ -603,3 +603,3 @@ func (s *Server) actTask(w http.ResponseWriter, r *http.Request, retry bool) {
 			} else {
-				if t.Status.Phase != factoryv1.PhaseEscalated {
+				if t.Status.Phase != factoryv1.PhaseEscalated && !t.Waits() {
 					reply(w, http.StatusOK, ActResult{Result: ActNotEscalated})
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -775,4 +775,4 @@ func RemindedSince(t *v1alpha1.Task) (time.Time, bool) {
 // per retry. after is the reason it had escalated: a retry never gives review rounds back (T5),
-// so after the rounds ran out it says what the retry buys. A task that asked about an issue
-// it waited for (status.waitsFor) starts without it.
+// so after the rounds ran out it says what the retry buys. A task that waited for an issue,
+// or asked about one (status.waitsFor), starts without it.
 func Retrying(t *v1alpha1.Task, by, after string) Event {
@@ -783,3 +783,3 @@ func Retrying(t *v1alpha1.Task, by, after string) Event {
 	}
-	if w := t.Status.WaitsFor; w != nil && after == "dependency_dropped" {
+	if w := t.Status.WaitsFor; w != nil && (after == "waiting_dependency" || after == "dependency_dropped") {
 		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for #%d or any other issue, as @%s asked.", t.Name, w.Issue, by)
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -19,2 +19,3 @@ import (
 	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/narrate"
@@ -43,4 +44,4 @@ type dependency struct {
 // awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
-// no run and no slot until then. One that is dropped or missing is asked about (WS6). A read that fails
-// leaves it waiting, and the retried pass asks again.
+// no run and no slot until then, or until a maintainer starts it anyway (WS12). One that is dropped or
+// missing is asked about (WS6). A read that fails leaves it waiting, and the retried pass asks again.
 func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
@@ -51,2 +52,4 @@ func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config,
 		t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: t.Spec.DependsOn[0], Why: v1alpha1.WaitOpen}
+	} else if started, err := r.startedAnyway(ctx, cfg, t); started || err != nil {
+		return !started, err
 	}
@@ -86,6 +89,20 @@ func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) boo
 
-// startAnyway is what a retry means to a task that asked about a dependency, its reason until then: it waits
-// for none of them any more.
+// startedAnyway applies a maintainer's plain retry of a task that waits. It is read before the issues the
+// task waits for, so one that GitHub cannot read never holds the task for good.
+func (r *Reconciler) startedAnyway(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	c, deeper, ok, err := r.retryAnnotation(ctx, cfg, t)
+	if err == nil && (!ok || deeper) {
+		c, ok, err = r.command(ctx, cfg, t, forge.PR{}, cmdRetry)
+	}
+	if err != nil || !ok {
+		return false, err
+	}
+	r.retried(ctx, cfg, t, c, t.Status.Reason)
+	return true, nil
+}
+
+// startAnyway is what a retry means to a task that waited for an issue or asked about one, its reason until
+// then: it waits for none of them any more.
 func startAnyway(t *v1alpha1.Task, reason string) {
-	if reason == ReasonDependencyDropped {
+	if reason == ReasonWaitingDependency || reason == ReasonDependencyDropped {
 		t.Status.StartAnyway, t.Status.WaitsFor = true, nil
@@ -97,3 +114,3 @@ func startAnyway(t *v1alpha1.Task, reason string) {
 func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) error {
-	if len(t.Spec.DependsOn) == 0 {
+	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway { // started anyway, it waited for nobody's work
 		return nil
--- a/internal/factory/reconciler/held.go
+++ b/internal/factory/reconciler/held.go
@@ -95,3 +95,3 @@ func (r *Reconciler) heldTarget(t *v1alpha1.Task, name string) bool {
 		}
-		return name == "retry-deeper" && r.noopRetryable(t)
+		return name == "retry" && t.Waits() || name == "retry-deeper" && r.noopRetryable(t)
 	case "split":
--- a/internal/factory/reconciler/watch.go
+++ b/internal/factory/reconciler/watch.go
@@ -612,6 +612,13 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	}
-	markHandled(t, c.ID)
 	r.leaveSplit(ctx, t, SplitDeclined) // SL4 (b): the task runs whole on its scope
 	r.unbounce(ctx, t)
-	after := t.Status.Reason
+	r.retried(ctx, cfg, t, c, t.Status.Reason)
+	r.to(t, retryPhase(t), "") // escalated before it had a room (foreign_room), or at intake: triage it again
+	return nil
+}
+
+// retried records on t that c, a maintainer's plain retry, sent it on again after it had stopped for reason
+// after, and says so on its issue.
+func (r *Reconciler) retried(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c forge.Comment, after string) {
+	markHandled(t, c.ID)
 	t.Status.Retries++
@@ -620,6 +627,4 @@ func (r *Reconciler) escalated(ctx context.Context, cfg *config.Config, t *v1alp
 	r.intervention(ctx, cfg, t, "retry")
-	r.to(t, retryPhase(t), "") // escalated before it had a room (foreign_room), or at intake: triage it again
 	narrateLater(t, narrate.Retrying(t, c.Author, after))
 	startAnyway(t, after)
-	return nil
 }
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -474,3 +474,3 @@ func waitsFor(w envelope.WaitsForFact) (reason, next string) {
 	return fmt.Sprintf("#%d comes first, and %s", w.Issue, is),
-		fmt.Sprintf("nothing to do: it starts once #%d is merged%s, or closed as completed%s", w.Issue, again, again)
+		fmt.Sprintf("nothing to do: it starts once #%d is merged%s, or closed as completed%s. To start it anyway, a maintainer comments `/factory retry`", w.Issue, again, again)
 }
````

- [ ] **Step 4: See the Go tests pass**

```bash
go test ./internal/summary ./internal/factory/api ./internal/factory/narrate ./internal/factory/reconciler -run 'Wait|Retry|Retried|Held|Dependency|Narration' -count=1
```

- [ ] **Step 5: Put the button beside Stop**

**Start anyway** is as tall as **Stop**: 40 px, and 44 px on a phone. Where it stands, the line above leaves out `/factory retry`, which does the same. Whoever has no button still reads the command.

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -496,3 +496,5 @@ change during a run or decide an intervention:
   a watcher who cannot act, and the room's Stop (its two-press confirm), always the row's end, at its right: the budget and the merge mode
-  wrap inside their own box first, and the row itself wraps only at 640 px and below.
+  wrap inside their own box first, and the row itself wraps only at 640 px and below. A task that only
+  waits for another issue has **Start anyway** before Stop, as tall; Next leaves out the command that
+  does the same.
 - **On a phone** the facts fold under **Details** (`.band-details`), which still names a budget close to
--- a/web/preview/page.ts
+++ b/web/preview/page.ts
@@ -10,3 +10,3 @@ import type { RoomEvent, Snapshot } from "../src/conn";
 import { focusRow, lastVisibleSeq, liveTail } from "../src/chat";
-import { mountComposer, mountControls, mountStop } from "../src/controls";
+import { mountComposer, mountControls, mountStartAnyway, mountStop } from "../src/controls";
 import type { Dashboard } from "../src/dashboards";
@@ -197,2 +197,3 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
   const stop = mountStop(strip.stopSlot, sender, state, () => snap.you);
+  const start = mountStartAnyway(strip.stopSlot, sender, state, () => snap.you, () => true);
 
@@ -208,3 +209,3 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
     strip.update({ roomId: summary.room, snap, phase: state.phase, driver: state.driver, sealedBy: state.closed, sealed: state.sealed,
-      summary, needs: needs.count(), now: latest, running: state.running(), ran: state.ran(), pulse: beat });
+      summary, needs: needs.count(), now: latest, running: state.running(), ran: state.ran(), startHere: start.offered(), pulse: beat });
     tail.update({ latest, running: state.running(), pulse: beat, now: t, lastSeq: () => lastVisibleSeq(main.querySelector<HTMLElement>(".view-chat")!) });
@@ -248,2 +249,3 @@ export function mountPreviewPage(app: HTMLElement, o: PreviewOptions): PreviewPa
       stop.setSummary(summary);
+      start.setSummary(summary);
       stop.refresh();
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1004,3 +1004,3 @@ label.field { display: grid; gap: 8px; }
 button.destructive { color: var(--destructive-text); border-color: color-mix(in srgb, var(--destructive) 45%, var(--border)); }
-.page-header button.destructive { min-height: var(--hit); }
+.page-header button.destructive, .band-stop button { min-height: var(--hit); }
 input, select, textarea {
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -2,2 +2,3 @@
 
+import { answers } from "./busy";
 import type { Frame, RoomEvent, Snapshot } from "./conn";
@@ -28,2 +29,3 @@ const actRejections: Record<string, string> = {
   "invite:not_linked": "That GitHub user has not linked their Maku account yet: ask them to sign in and link GitHub, or invite their human:<sub>.",
+  "retry:not_maintainer": "Only a maintainer of the repository, or whoever asked for the task, with write on it, starts it.",
   "invite:access_unverified": "Could not verify that GitHub account right now. Retry, or invite their human:<sub>.",
@@ -314,2 +316,39 @@ export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you
 
+// mountStartAnyway renders Start anyway before the room's Stop, while the task only waits for another issue: today's
+// retry, for whoever may act here where the broker takes that act (on). The factory still asks for a maintainer.
+export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomState, you: () => Snapshot["you"] | undefined, on: () => boolean) {
+  const acks = answers(stopStallAfter);
+  const status = el("span", { className: "stop-ack" });
+  status.setAttribute("role", "status");
+  let issue = 0; // the one it waits for, 0 for none
+  const start = confirmButton("Start anyway", "start_anyway", () => {
+    const b = start.querySelector("button")!;
+    const seq = act(conn, state, { kind: "retry" });
+    if (!seq) { status.textContent = "Not connected: the task was not started. Retry once the room is live."; return; }
+    b.disabled = true;
+    status.textContent = "Sending…";
+    void acks.wait(seq).then((f) => {
+      b.disabled = !!f && !f.rejected; // taken: the page's next summary says that the task has started
+      status.textContent = !f ? stopStalledText : f.rejected ? rejection(f.rejected, "retry") : "Start requested — a run starts next.";
+    });
+  }, undefined, { note: () => `It starts now, without waiting for #${issue} or any other issue.` });
+  const span = el("span", { className: "confirm", hidden: true });
+  span.append(start, status);
+  root.prepend(span);
+  const refresh = () => {
+    const role = you()?.role;
+    span.hidden = state.sealed || !issue || !on() || (role !== "owner" && role !== "collaborator");
+    if (span.hidden) { start.disarm(); start.querySelector("button")!.disabled = false; status.textContent = ""; }
+  };
+  return {
+    refresh,
+    offered: () => !span.hidden,
+    onAck: acks.onAck,
+    setSummary(s?: Summary) {
+      issue = s?.status.phase === "Triaged" ? s.status.waitsFor?.issue ?? 0 : 0;
+      refresh();
+    },
+  };
+}
+
 // mountControls renders what a collaborator and up can do, in named groups: Run (start a
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -14,3 +14,3 @@ import { focusRow, lastVisibleSeq, liveTail, rememberAction } from "./chat";
 import { RoomConnection, type Options, type RoomEvent, type Snapshot } from "./conn";
-import { hasControls, mountControls, mountGuideComposer, mountStop, drives, rejection, renderFetchError } from "./controls";
+import { hasControls, mountControls, mountGuideComposer, mountStartAnyway, mountStop, drives, rejection, renderFetchError } from "./controls";
 import { mountDock } from "./dock";
@@ -345,2 +345,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   const stopControl = mountStop(strip.stopSlot, sender, state, () => snap?.you, () => enabledActs.has("stop"));
+  const startControl = mountStartAnyway(strip.stopSlot, sender, state, () => snap?.you, () => enabledActs.has("retry"));
   mountSystemLink(headerActions, "/system", false);
@@ -352,2 +353,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
+      startControl.refresh();
     });
@@ -469,3 +471,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       sealedBy: state.closed, sealed: state.sealed, summary: sum, needs: needsPanelView.count(), approvals: needsPanelView.approvalCounts(),
-      now: latest, running: state.running(), ran: state.ran(), cardActs: ["plan"].filter((a) => needsPanelView.offers(a)), pulse: beat,
+      now: latest, running: state.running(), ran: state.ran(), cardActs: ["plan"].filter((a) => needsPanelView.offers(a)), startHere: startControl.offered(), pulse: beat,
       presence: state.presence() });
@@ -536,2 +538,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
         stopControl.setSummary(sum);
+        startControl.setSummary(sum);
         if (sum.status.following !== undefined) roomFollow.set(sum.status.following, { ifEpoch: followEpoch });
@@ -651,2 +654,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
+      startControl.refresh();
       showSession();
@@ -694,2 +698,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.refresh();
+      startControl.refresh();
       showSession();
@@ -716,2 +721,3 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       stopControl.onAck(f);
+      startControl.onAck(f);
       needsPanelView.onAck(f);
--- a/web/src/strip.ts
+++ b/web/src/strip.ts
@@ -46,2 +46,3 @@ export interface StripInput {
   cardActs?: string[];
+  startHere?: boolean; // Start anyway stands beside Stop: Next leaves out the command that does the same
   // Whether the page may move (liveness.ts pulse): the band's dot, sheen and quiet line follow it.
@@ -525,3 +526,3 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
       const heldByNeeds = i.needs > 0 || (i.approvals?.total ?? 0) > 0;
-      const tailKey = JSON.stringify([sealedBy, i.sealed, i.snap?.you.principal, st?.phase, i.phase, st?.reason, st?.next, own, st?.reasonCode, i.cardActs, heldByNeeds]);
+      const tailKey = JSON.stringify([sealedBy, i.sealed, i.snap?.you.principal, st?.phase, i.phase, st?.reason, st?.next, own, st?.reasonCode, i.cardActs, i.startHere, heldByNeeds]);
       if (tailKey !== shown.tail) {
@@ -537,3 +538,4 @@ export function mountStrip(header: HTMLElement, now: () => number = Date.now) {
             const what = el("span", { className: "next-what" });
-            what.append(...withCode(cap(carded ? onCard!.line : st.next || st.reason!)));
+            const todo = i.startHere ? st.next?.split(". ")[0] : st.next;
+            what.append(...withCode(cap(carded ? onCard!.line : todo || st.reason!)));
             line.append(what);
````

- [ ] **Step 6: See the page's tests pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/room.test.ts test/controls.test.ts test/strip.test.ts test/polish.test.ts && npm run build
```

- [ ] **Step 7: Correct the pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -37,3 +37,3 @@ Every label below is read once a minute (`poll.issues`). Labels applied by non-m
 | Comment `/factory split` alone on a line on a `split_proposed` issue | Approves the proposed [split](#splits) and charges every part to the commenter (read before `/factory retry`) | Maintainer with `write` |
-| Comment `/factory retry` alone on a line on an escalated issue or PR | Queues a fresh run ([Escalation](#escalation-reminders-and-stale-tasks)) | Maintainer with `write` |
+| Comment `/factory retry` alone on a line on an escalated issue or PR, or on the issue of a task that waits for another one | Queues a fresh run; a waiting task starts without that other issue ([Escalation](#escalation-reminders-and-stale-tasks)) | Maintainer with `write` |
 | Comment `/factory retry deeper` alone on a line on an escalated or no-op issue or PR, or run `maku retry <task> --deeper` | Steps the task up once to the next workflow on its ladder on the same room, branch and pull request. A deeper workflow costs its own `budget:` tier's ceiling; when that is more than the cost confirmed for the task, the retry is refused with `deeper_over_cap`. To confirm the higher cost, start the task again with that workflow (New task, or `maku start --workflow <name>`) | Maintainer with `write` |
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1892,3 +1892,4 @@ when already ended). Plain `/retries` applies `/factory retry` (`Escalated` →
 the scoper's first assumption when the escalation was a question, or showing a plan for approval on a
-`plan-first` task; a `Queued` task held by a model hold answers `not_escalated`). With `deeper: true`, `/retries` applies `/factory retry deeper` on
+`plan-first` task; a `Triaged` task that waits for another issue starts without it; a `Queued` task held by a
+model hold answers `not_escalated`). With `deeper: true`, `/retries` applies `/factory retry deeper` on
 `Escalated` or `NoOp`, stepping the task up once within its cap (`stepped_up` with `{workflow,
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -210,3 +210,3 @@ next, and prints the refusal's sentence on a refusal (such as `act_not_enabled`
 - `maku plan revise <task> "<one comment>"` — asks the planner to revise a proposed plan once with a single-line comment (issue author or maintainer with write).
-- `maku retry <task> [--deeper]` — queues a fresh run of an escalated task; with `--deeper`, steps an escalated or no-op task up once on its workflow ladder (within its cap) on the same room, branch and pull request (maintainers with write only).
+- `maku retry <task> [--deeper]` — queues a fresh run of an escalated task, or starts a task that waits for another issue without it; with `--deeper`, steps an escalated or no-op task up once on its workflow ladder (within its cap) on the same room, branch and pull request (maintainers with write only).
 - `maku cancel <task> [--discard]` — stops the task now; `--discard` also closes the pull request, deletes the `agent/<task>` branch and closes the issue as not planned.
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -231,3 +231,3 @@ Chat filings never trust a client-supplied `dataClass`: the broker and factory d
 | `stop`, `stop it`, `how do i stop it`, `cancel` | with `stop` in `intentActions`, a ten-minute confirmation (`@<user>: stop task #<issue>? Its run ends now and the pull request stays open.`) with `Stop the task` and `Cancel`; without it, ``I can't stop a run from here. Apply the `factory/stop` label on the issue, or use Stop on the room page: <link>`` and no broker call |
-| `retry`, `try again` | with `retry` in `intentActions`, a ten-minute confirmation (`@<user>: retry task #<issue>? It runs again from where it stopped.`) with `Retry the task` and `Cancel`; without it, ``I can't retry a task from here. Comment `/factory retry` on the issue, or open <link>`` and no broker call |
+| `retry`, `try again` | with `retry` in `intentActions`, a ten-minute confirmation (`@<user>: retry task #<issue>? It runs again from where it stopped.`, or, for a task that waits for another issue or asks about a dropped one, `start task #<issue> without waiting for #<other> or any other issue?`) with `Retry the task` (`Start anyway`) and `Cancel`; without it, ``I can't retry a task from here. Comment `/factory retry` on the issue, or open <link>`` and no broker call |
 | `run it again deeper`, `retry deeper`, `retry with careful` | with `retry` in `intentActions`, a ten-minute confirmation naming the target workflow and total ceiling (`@<user>: run task #<issue> again under <workflow>? It may spend up to $<ceiling> in all.`) with `Run again deeper` and `Cancel`; without it, same fallback as `retry` |
--- a/website/content/docs/use/cheat-sheet.md
+++ b/website/content/docs/use/cheat-sheet.md
@@ -41,3 +41,3 @@ Start an issue body with these lines and label it `factory/ready` (maintainers o
 |---|---|
-| `/factory retry` | Tries an escalated task again (continuing from its saved branch after a budget stop or a stall), or proceeds on the scoper's assumption; a `plan-first` task shows a plan for approval first |
+| `/factory retry` | Starts a task that waits for another issue without it, or tries an escalated task again (continuing from its saved branch after a budget stop or a stall), or proceeds on the scoper's assumption; a `plan-first` task shows a plan for approval first |
 | `/factory retry harness=openhands` | On an escalated OpenCode task, alone on a line: keeps the failed attempt counted, then reruns the task on OpenHands on the same branch |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -33,4 +33,7 @@ that depends on another has its room at once, in the list's **Waiting** group: i
 closed the issue as completed. A change that is reverted, by Maku or with GitHub's button, is waited
-for again. When the issue is closed as not planned or as a duplicate, deleted or moved to another
-repository, the slice asks what to do
+for again. A maintainer who does not want to wait presses **Start anyway**, beside **Stop** in the
+room, comments `/factory retry` or runs `maku retry <task>`. The task then waits for none of its issues.
+
+When the issue is closed as not planned or as a duplicate, deleted or moved to another repository, the
+slice asks what to do
 ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#dropped-issue" >}})): start
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 8: Commit**

```bash
git add api internal web/src web/test web/preview web/DESIGN.md website/content/docs
git commit -m "fix(factory): let a maintainer start a waiting task anyway"
```

## Task 5: Drop all of them

When #12 is dropped, what waits behind the task that asks has no work to wait for either. The question counts those tasks, and the discard takes them with it: each one of the same repository that never ran and waits for this task's issue, directly or through another.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/envelope/payloads.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/split.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/summary/needs.go`, `internal/summary/waiting.go`, `internal/roomview/card.go`, `internal/chat/slack/answer.go`, `internal/humanapi/mcpcancel.go`, and `api.ts`, `controls.ts`, `needs.ts`, `summary.ts` in `web/src/`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Pages: `api.md`, `cli.md`, `event-envelope.md`, `narration.md`, `slack.md` and `task-crd.md` in `website/content/docs/reference/`, `plans-and-splits.md` and `when-the-factory-needs-you.md` in `website/content/docs/use/workflow/`
- Test: `internal/envelope/payloads_test.go`, `internal/factory/reconciler/depends_test.go`, `internal/summary/needs_test.go`, `internal/roomview/card_test.go`, `internal/chat/slack/answer_test.go`, `internal/humanapi/mcpcancel_test.go`, `web/test/controls.test.ts`, `web/test/needs.test.ts`

**Interfaces:**
- Consumes: task 1's `dependsOn`; task 3's question
- Produces:
  - `v1alpha1.WaitsFor.Behind int32` and `envelope.WaitsForFact.Behind int`, in JSON `behind`, absent when none
  - `(r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.Task, error)`
  - `(r *Reconciler) dropBehind(ctx context.Context, t *v1alpha1.Task) error`
  - `(r *Reconciler) askStop(ctx context.Context, t *v1alpha1.Task, value string) error`: the stop annotation, shared with a split's parts
  - `summary.BehindWords(w *envelope.WaitsForFact) string` and `summary.DropWords(w *envelope.WaitsForFact) string`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/chat/slack/answer_test.go
+++ b/internal/chat/slack/answer_test.go
@@ -13,2 +13,3 @@ import (
 	"github.com/Smana/maku/internal/summary"
+	"github.com/Smana/maku/internal/webhook"
 )
@@ -74,2 +75,7 @@ func TestADroppedDependencyOffersStartAnyway(t *testing.T) {
 		}
+		ab.sum.Status.WaitsFor.Behind = 2
+		if l := waitingLine(webhook.Event{Room: answerRoom, Reason: "dependency_dropped"}, ab.sum, Thread{}, "https://rooms.example", ""); !strings.Contains(l,
+			"; this task was waiting for it, and 2 more wait behind this one. Start it anyway (`/factory retry` on the issue), or drop all 3 on the room page") {
+			t.Fatalf("%q", l)
+		}
 		if btns := blocksOf(t, p.blocks)[1].buttons(t); len(btns) != 1 || btns[0].Text.Text != "Start anyway" || btns[0].ActionID != actionActRetry || btns[0].Value != "v1|act|retry|"+answerRoom {
--- a/internal/envelope/payloads_test.go
+++ b/internal/envelope/payloads_test.go
@@ -61,2 +61,3 @@ func TestTaskFactsValidate(t *testing.T) {
 		"waits for no issue":       {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Why: WaitOpen}}, "waitsFor"},
+		"fewer than none behind":   {TaskFacts{Phase: "Escalated", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitDropped, Behind: -1}}, "waitsFor"},
 		"waits, in other words":    {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: "soon"}}, "waitsFor"},
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -493 +493,98 @@ func (f issueFails) IssueState(ctx context.Context, n int) (forge.IssueStatus, e
 }
+
+// waiting adds the task name on issue, which waits for the issues on, as edit leaves it.
+func (g *rig) waiting(t *testing.T, name string, issue int, on []int32, edit func(*v1alpha1.Task)) {
+	t.Helper()
+	tk := issueTask(name, issue, "# Later change\n\n## Acceptance check\n- tests pass")
+	tk.Spec.DependsOn = on
+	tk.Status.Phase = v1alpha1.PhaseTriaged
+	if edit != nil {
+		edit(tk)
+	}
+	st := tk.Status
+	if err := g.c.Create(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	tk.Status = st
+	if err := g.c.Status().Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	g.f.SetIssue(forge.Issue{Number: issue, State: "OPEN"})
+}
+
+// closesFail is GitHub refusing to close an issue.
+type closesFail struct{ *forgetest.Fake }
+
+func (closesFail) CloseIssueNotPlanned(context.Context, int) error {
+	return errors.New("502 Bad Gateway")
+}
+
+// WS6: Drop all stops the task that asks and what waits behind it, directly or through others, that never ran.
+func TestDropAllDropsWhatWaitsBehind(t *testing.T) {
+	g := dropped(t)
+	g.waiting(t, "next2222", 14, []int32{13}, nil)
+	g.waiting(t, "last2222", 15, []int32{14}, nil)
+	g.waiting(t, "asks2222", 16, []int32{12, 13}, func(tk *v1alpha1.Task) { tk.Status.Phase = v1alpha1.PhaseEscalated })
+	stay := []string{"side2222", "anyw2222", "over2222", "runs2222", "else2222"}
+	g.waiting(t, stay[0], 17, []int32{12}, nil)
+	g.waiting(t, stay[1], 18, []int32{13}, func(tk *v1alpha1.Task) { tk.Status.StartAnyway = true })
+	g.waiting(t, stay[2], 19, []int32{13}, func(tk *v1alpha1.Task) { tk.Status.Phase = v1alpha1.PhaseStopped })
+	g.waiting(t, stay[3], 20, []int32{13}, func(tk *v1alpha1.Task) { tk.Status.Runs = []v1alpha1.RunRecord{{ID: "pmsdkioj"}} })
+	g.waiting(t, stay[4], 21, []int32{13}, func(tk *v1alpha1.Task) { tk.Spec.Repository = "Smana/other" })
+
+	// The next read counts them: they came after the question.
+	got := g.reconcile(t, "chld2222", 1)
+	if w := got.Status.WaitsFor; w == nil || w.Behind != 3 {
+		t.Fatalf("%+v: want 3 behind", w)
+	}
+	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || f.WaitsFor.Behind != 3 {
+		t.Fatalf("the room reads %+v", f.WaitsFor)
+	}
+
+	// The three are told before #13 closes as not planned: each would ask about it otherwise.
+	got.Annotations = map[string]string{v1alpha1.AnnotationStop: "discard"}
+	if err := g.c.Update(t.Context(), got); err != nil {
+		t.Fatal(err)
+	}
+	g.r.Forge = closesFail{g.f}
+	if _, err := g.r.Reconcile(t.Context(), reqFor("chld2222")); err == nil {
+		t.Fatal("the failed close must be tried again")
+	}
+	for _, name := range []string{"next2222", "last2222", "asks2222"} {
+		if got := g.reconcile(t, name, 0); got.Annotations[v1alpha1.AnnotationStop] != "discard" {
+			t.Fatalf("%s is not told: %v", name, got.Annotations)
+		}
+	}
+	g.r.Forge = g.f
+	for i, name := range []string{"chld2222", "next2222", "last2222", "asks2222"} {
+		if got := g.reconcile(t, name, 1); got.Status.Phase != v1alpha1.PhaseStopped || got.Status.Reason != StopDiscarded {
+			t.Fatalf("%s: %s %s", name, got.Status.Phase, got.Status.Reason)
+		}
+		if call := "close-issue-not-planned " + strconv.Itoa(13+i); !slices.Contains(g.f.Calls(), call) {
+			t.Fatalf("no %q in %v", call, g.f.Calls())
+		}
+	}
+	for _, name := range stay {
+		if got := g.reconcile(t, name, 0); got.Annotations[v1alpha1.AnnotationStop] != "" {
+			t.Fatalf("%s is stopped too", name)
+		}
+	}
+}
+
+// A discard anywhere else drops one task, and what waits behind it asks (WS6).
+func TestADiscardedDependencyIsADroppedOne(t *testing.T) {
+	g := dependentRig(t)
+	g.waiting(t, "next2222", 14, []int32{13}, nil)
+	tk := g.reconcile(t, "chld2222", 2)
+	tk.Annotations = map[string]string{v1alpha1.AnnotationStop: "discard"}
+	if err := g.c.Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	if got := g.reconcile(t, "chld2222", 1); got.Status.Reason != StopDiscarded {
+		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+	}
+	got := g.reconcile(t, "next2222", 2)
+	if w := got.Status.WaitsFor; got.Status.Phase != v1alpha1.PhaseEscalated || got.Status.Reason != ReasonDependencyDropped || w == nil || w.Issue != 13 {
+		t.Fatalf("%s %s, %+v: want it to ask about #13", got.Status.Phase, got.Status.Reason, w)
+	}
+}
--- a/internal/humanapi/mcpcancel_test.go
+++ b/internal/humanapi/mcpcancel_test.go
@@ -5,2 +5,3 @@ package humanapi
 import (
+	"encoding/json"
 	"strings"
@@ -8,2 +9,3 @@ import (
 
+	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/fanout"
@@ -34,2 +36,10 @@ func TestMCPCancel(t *testing.T) {
 	}
+	// A discard of a task that asks about a dropped issue takes what waits behind it along: the form says so.
+	asks := setup(t, mcpDirectOn, cancelRig(&fakeCancels{}), func(s *Server, _ *fanout.Hub, v *hubView) {
+		s.Rooms = roomClient(t, askingRoom(v, roomID, "Smana/a", envelope.WaitsForFact{Issue: 12, Why: envelope.WaitDropped, Behind: 2}))
+	})
+	_, out = rpc28(t, asks, own, "tools/call", map[string]any{"name": "cancel", "arguments": args}, formCaps)
+	if raw, _ := json.Marshal(out); strings.Count(string(raw), ", and the tasks that wait behind it (2)") != 2 {
+		t.Fatalf("%s", raw)
+	}
 	noForms := setup(t, mcpDirectOn, cancelRig(&fakeCancels{}))
--- a/internal/roomview/card_test.go
+++ b/internal/roomview/card_test.go
@@ -889,2 +889,8 @@ func TestCardNamesTheAnswersToADroppedDependency(t *testing.T) {
 	}
+	w.Behind = 2
+	txt = card1(t, summary.Summary{Room: "3buqdlot", URL: rooms + "/r/3buqdlot",
+		NeedsYou: []summary.Need{{Kind: summary.NeedRecovery, ID: "dependency_dropped", WaitsFor: w}}}, textOpts(now))
+	if !strings.Contains(txt, "drop all 3 with maku cancel --discard 3buqdlot") {
+		t.Fatalf("%s", txt)
+	}
 }
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -510,2 +510,12 @@ func TestADroppedDependencyIsAQuestionOfItsOwn(t *testing.T) {
 	}
+	in.Facts.WaitsFor.Behind = 1 // one more waits behind it: a drop takes both
+	if n := summary.Items(in)[0]; !strings.HasSuffix(n.What, "to start it anyway, or drops all 2 from its room") ||
+		n.Why != "this task was waiting for it, and 1 more waits behind this one" || n.Action.Label != "start it anyway or drop all 2" {
+		t.Fatalf("%+v", n)
+	}
+	in.Facts.WaitsFor.Behind = 2
+	why, next = summary.Waiting(in.Facts)
+	if why != "#12 was dropped; this task was waiting for it, and 2 more wait behind this one" || !strings.HasSuffix(next, "or drops all 3 from its room") {
+		t.Fatalf("%q, %q", why, next)
+	}
 	in.Facts.WaitsFor.Why = envelope.WaitMissing
--- a/web/test/controls.test.ts
+++ b/web/test/controls.test.ts
@@ -622,2 +622,12 @@ describe("the control groups", () => {
 
+    // A task that asks about a dropped issue takes what waits behind it along: the box says so.
+    stop.setSummary({ status: { phase: "Escalated", issue: null, waitsFor: { issue: 12, why: "dropped", behind: 1 } } } as never);
+    expect(host.querySelector(".stop-discard")).toBeNull();
+    stop.onAck({ type: "ack", clientSeq: sent[1].clientSeq, rejected: "conflict" });
+    stopBtn()!.click();
+    expect(host.querySelector(".stop-discard")!.textContent).toBe(" Discard PR, branch and issue, and the tasks that wait behind it (1)");
+    stop.setSummary({ status: { phase: "Implementing", issue: null } } as never);
+    expect(host.querySelector(".stop-discard")!.textContent).toBe(" Discard PR, branch and issue");
+    [...host.querySelectorAll("button")].find((b) => b.textContent === "Cancel")!.click();
+
     // Collaborator sees Stop when stop roomAct is enabled, not when disabled; watcher never sees it.
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -611,2 +611,9 @@ describe("a need's one action", () => {
     expect(card().querySelector(".need-title")?.textContent).toBe("Maku can't find #12 any more");
+    // Others wait behind it: a drop takes them too, and says how many.
+    const more = dropped("dropped");
+    Object.assign(more.needsYou[0], { why: "this task was waiting for it, and 2 more wait behind this one", waitsFor: { issue: 12, why: "dropped", behind: 2 } });
+    needs.setSummary(more);
+    expect(card().querySelector(".need-why")?.textContent).toBe("This task was waiting for it, and 2 more wait behind this one.");
+    expect(card().querySelector('[data-act="need-drop"]')?.textContent).toBe("Drop all 3");
+    expect([...card().querySelectorAll(".need-starts")].at(-1)?.textContent).toBe("They stop, and their issues close as not planned.");
     // Someone who may start it but not stop it sees one button.
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/envelope ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/humanapi ./internal/factory/reconciler -run 'TaskFactsValidate|Dependency|MCPCancel|DropAll' -count=1
```

Expected: the six builds fail, the first with `unknown field Behind in struct literal of type WaitsForFact`.

```bash
cd web && npx vitest run test/needs.test.ts test/controls.test.ts
```

Expected: 2 failed, 126 passed. One is `expected 'Drop this task' to be 'Drop all 3'`.

- [ ] **Step 3: Count what waits behind**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -1013,2 +1013,6 @@ type WaitsFor struct {
 	Why string `json:"why"`
+	// How many tasks that never ran wait behind this one, directly or through one another, while it asks
+	// about a dropped or a missing issue: a discard drops them with it.
+	// +optional
+	Behind int32 `json:"behind,omitempty"`
 }
@@ -1020,3 +1024,3 @@ func (t *Task) Waits() bool { return t.Status.Phase == PhaseTriaged && t.Status.
 func (w WaitsFor) Fact() *envelope.WaitsForFact {
-	return &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why}
+	return &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why, Behind: int(w.Behind)}
 }
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -671,2 +671,5 @@ type WaitsForFact struct {
 	Why   string `json:"why"`
+	// Behind counts the tasks that wait behind the one that asks about a dropped or a missing issue, and
+	// never ran: a discard drops them with it.
+	Behind int `json:"behind,omitempty"`
 }
@@ -682,3 +685,3 @@ const (
 func (w WaitsForFact) valid() bool {
-	return w.Issue > 0 && slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing}, w.Why)
+	return w.Issue > 0 && w.Behind >= 0 && slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing}, w.Why)
 }
````

```bash
task crd:gen
```

- [ ] **Step 4: Drop it with the task**

````diff
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -146,2 +146,9 @@ func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.
 	}
+	if w != nil && lost(w.Why) {
+		behind, err := r.behind(ctx, t)
+		if err != nil {
+			return nil, err
+		}
+		w.Behind = int32(len(behind)) //nolint:gosec // tasks of one namespace
+	}
 	return w, nil
@@ -149,2 +156,49 @@ func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.
 
+// behind are the tasks that wait for t's issue, directly or through one another, and never ran.
+func (r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.Task, error) {
+	var tasks v1alpha1.TaskList
+	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
+		return nil, fmt.Errorf("list the tasks that wait behind one: %w", err)
+	}
+	var out []*v1alpha1.Task
+	for issues := []int{t.Spec.Issue}; len(issues) > 0; issues = issues[1:] {
+		for i := range tasks.Items {
+			b := &tasks.Items[i]
+			waits := len(b.Status.Runs) == 0 && !b.Status.StartAnyway && !v1alpha1.TerminalPhase(b.Status.Phase) && slices.Contains(dependsOn(b), issues[0])
+			if waits && b.Name != t.Name && strings.EqualFold(b.Spec.Repository, t.Spec.Repository) && !slices.Contains(out, b) {
+				out, issues = append(out, b), append(issues, b.Spec.Issue)
+			}
+		}
+	}
+	return out, nil
+}
+
+// dropBehind discards what waits behind t with it, while t asks about a dropped dependency (WS6): each is
+// told before t's own issue closes as not planned, or it would ask about that one in its turn.
+func (r *Reconciler) dropBehind(ctx context.Context, t *v1alpha1.Task) error {
+	if t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonDependencyDropped {
+		return nil
+	}
+	behind, err := r.behind(ctx, t)
+	if err != nil {
+		return err
+	}
+	for _, b := range behind {
+		if err := r.askStop(ctx, b, "discard"); err != nil {
+			return err
+		}
+	}
+	return nil
+}
+
+// askStop annotates the stop value on t, for its own next pass; a task gone meanwhile needs none.
+func (r *Reconciler) askStop(ctx context.Context, t *v1alpha1.Task, value string) error {
+	patch := client.MergeFrom(t.DeepCopy())
+	if t.Annotations == nil {
+		t.Annotations = map[string]string{}
+	}
+	t.Annotations[v1alpha1.AnnotationStop] = value
+	return client.IgnoreNotFound(r.Client.Patch(ctx, t, patch))
+}
+
 // dependsOn is the issues t's work comes after, in the order its issue names them.
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -922,2 +922,5 @@ func (r *Reconciler) stop(ctx context.Context, cfg *config.Config, t *v1alpha1.T
 	if why == StopDiscarded { // after the deletes: no run is left to push to the branch
+		if err := r.dropBehind(ctx, t); err != nil {
+			return err
+		}
 		if err := r.discard(ctx, t); err != nil {
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -730,9 +730,4 @@ func (r *Reconciler) stopOpenParts(ctx context.Context, sp *v1alpha1.SplitStatus
 		}
-		patch := client.MergeFrom(n.DeepCopy())
-		if n.Annotations == nil {
-			n.Annotations = map[string]string{}
-		}
-		n.Annotations[v1alpha1.AnnotationStop] = StopFamilyDropped
-		if err := r.Client.Patch(ctx, n, patch); err != nil {
-			return client.IgnoreNotFound(err)
+		if err := r.askStop(ctx, n, StopFamilyDropped); err != nil {
+			return err
 		}
````

- [ ] **Step 5: Say the count wherever a discard is offered**

````diff
--- a/internal/chat/slack/answer.go
+++ b/internal/chat/slack/answer.go
@@ -41,4 +41,4 @@ func waitingLine(e webhook.Event, sum summary.Summary, th Thread, roomsURL, stop
 	if w := sum.Status.WaitsFor; w != nil && reason == reasonDependencyDropped {
-		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; this task was waiting for it. " +
-			"Start it anyway (`/factory retry` on the issue), or drop the task on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
+		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; this task was waiting for it" + summary.BehindWords(&w.WaitsForFact) + ". " +
+			"Start it anyway (`/factory retry` on the issue), or drop " + summary.DropWords(&w.WaitsForFact) + " on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
 	}
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -428,4 +428,9 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 	}
-	body := fmt.Sprintf("%s. Agent factory task `%s` was waiting for it.\n\n**To start it anyway**, a maintainer comments `/factory retry`. "+
-		"**To drop the task**, open [its room](%s/r/%s): this issue is then closed as not planned.", summ.LostWords(w.Fact()), t.Name, strings.TrimSuffix(roomsURL, "/"), t.Name)
+	closed := "this issue is"
+	if w.Behind > 0 {
+		closed = "their issues are"
+	}
+	body := fmt.Sprintf("%s. Agent factory task `%s` was waiting for it%s.\n\n**To start it anyway**, a maintainer comments `/factory retry`. "+
+		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", summ.LostWords(w.Fact()), t.Name, summ.BehindWords(w.Fact()),
+		summ.DropWords(w.Fact()), strings.TrimSuffix(roomsURL, "/"), t.Name, closed)
 	if w.Why == v1alpha1.WaitDropped {
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -84,3 +84,3 @@ var table = map[string]Words{
 	"diff_unrecorded":             {Short: "the recorded diff is unavailable", Long: "the pull request's immutable diff or original oracle findings were not recorded, so a backtest cannot re-decide it", Next: "inspect the pull request directly; unknown is not unchanged"},
-	"discarded":                   {Short: "its owner or a maintainer discarded it …", Long: "its owner or a maintainer discarded it from its room: its pull request is closed, its branch deleted, and this issue closed as not planned (a GitHub App cannot delete an issue; a repository admin can)", Next: ""},
+	"discarded":                   {Short: "its owner or a maintainer discarded it …", Long: "its owner or a maintainer discarded it, or a task it waited behind, from its room: its pull request is closed, its branch deleted, and this issue closed as not planned (a GitHub App cannot delete an issue; a repository admin can)", Next: ""},
 	"draft_mode_mismatch":         {Short: "opened ready instead of as a draft", Long: "this draft-mode routine opened a ready pull request instead of a draft, so a maintainer reviews and merges it", Next: "a maintainer reviews the pull request and merges or closes it"},
--- a/internal/humanapi/mcpcancel.go
+++ b/internal/humanapi/mcpcancel.go
@@ -7,2 +7,3 @@ import (
 	"encoding/json"
+	"fmt"
 
@@ -41,3 +42,4 @@ func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.Ra
 	a.Task = id
-	if _, _, _, err := s.readRoom(ctx, a.Task, p); err != nil {
+	room, _, _, err := s.readRoom(ctx, a.Task, p)
+	if err != nil {
 		return nil, err
@@ -66,5 +68,11 @@ func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.Ra
 		}
+		behind := "" // what a discard drops with a task that asks about a dropped issue
+		if t := room.Status.Task; t != nil {
+			if w := waitsFor(t.Phase, s.taskFacts(ctx, room)); w != nil && w.Behind > 0 {
+				behind = fmt.Sprintf(", and the tasks that wait behind it (%d)", w.Behind)
+			}
+		}
 		what := "Cancel task " + a.Task + "? Its runs stop now and its room ends."
 		if a.Discard {
-			what = "Discard task " + a.Task + "? Its runs, pull request, branch and issue are closed."
+			what = "Discard task " + a.Task + behind + "? Its runs, pull request, branch and issue are closed."
 		}
@@ -72,3 +80,3 @@ func (s *Server) cancelTool(ctx context.Context, p authn.Principal, args json.Ra
 			"confirm": map[string]any{"type": "boolean", "title": "Yes, stop this task", "default": false},
-			"discard": map[string]any{"type": "boolean", "title": "Also discard its pull request, branch and issue", "default": a.Discard}})}}, nil
+			"discard": map[string]any{"type": "boolean", "title": "Also discard its pull request, branch and issue" + behind, "default": a.Discard}})}}, nil
 	}
--- a/internal/roomview/card.go
+++ b/internal/roomview/card.go
@@ -871,3 +871,3 @@ func (c *card) actions(s summary.Summary) {
 					can = append(can, "start it anyway with "+c.command("maku retry "+s.Room),
-						"drop the task with "+c.command("maku cancel --discard "+s.Room))
+						"drop "+summary.DropWords(n.WaitsFor)+" with "+c.command("maku cancel --discard "+s.Room))
 					break
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -362,5 +362,5 @@ func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
 	if w := LostWords(f.WaitsFor); w != "" { // nothing failed: the issue it waited for is not coming
-		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, "this task was waiting for it"
-		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to start it anyway, or drops the task from its room", w, n.Issue))
-		n.Action.Label = "start it anyway or drop the task"
+		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, "this task was waiting for it"+BehindWords(f.WaitsFor)
+		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to start it anyway, or drops %s from its room", w, n.Issue, DropWords(f.WaitsFor)))
+		n.Action.Label = "start it anyway or drop " + DropWords(f.WaitsFor)
 		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -477,2 +477,21 @@ func waitsFor(w envelope.WaitsForFact) (reason, next string) {
 
+// BehindWords says how many tasks wait behind the one that asks about w, "" for none.
+func BehindWords(w *envelope.WaitsForFact) string {
+	switch {
+	case w == nil || w.Behind == 0:
+		return ""
+	case w.Behind == 1:
+		return ", and 1 more waits behind this one"
+	}
+	return fmt.Sprintf(", and %d more wait behind this one", w.Behind)
+}
+
+// DropWords is what a discard drops while a task asks about w: the task, and what waits behind it.
+func DropWords(w *envelope.WaitsForFact) string {
+	if w == nil || w.Behind == 0 {
+		return "the task"
+	}
+	return fmt.Sprintf("all %d", 1+w.Behind)
+}
+
 // LostWords is what became of an issue no wait brings back, "" for one a task still waits for.
@@ -548,3 +567,4 @@ func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
 		if w := LostWords(f.WaitsFor); w != "" {
-			return w + "; this task was waiting for it", "a maintainer comments `/factory retry` to start it anyway, or drops the task from its room"
+			return w + "; this task was waiting for it" + BehindWords(f.WaitsFor),
+				"a maintainer comments `/factory retry` to start it anyway, or drops " + DropWords(f.WaitsFor) + " from its room"
 		}
````

- [ ] **Step 6: See the Go tests pass**

```bash
go test ./internal/envelope ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/humanapi ./internal/factory/narrate ./internal/factory/reconciler -run 'TaskFacts|Dependency|MCPCancel|Drop|Discard|Stop|Narration|Split' -count=1
```

- [ ] **Step 7: Say it on the page**

````diff
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -90,3 +90,3 @@ export interface NeedItem {
   retryHeld?: boolean; // recovery: the factory refuses a plain retry (the task cap holds, F-4)
-  waitsFor?: { issue: number; why: string }; // recovery: the issue the task waited for was dropped, or is missing
+  waitsFor?: { issue: number; why: string; behind?: number }; // recovery: the issue the task waited for was dropped, or is missing; the tasks a drop takes along
   action?: { kind: string; label: string; url?: string };
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -246,6 +246,11 @@ export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you
   span.setAttribute("aria-live", "polite");
-  const discard = named(el("input", { type: "checkbox", name: "stopDiscard" }),
-    "Discard PR, branch and issue (closes pull request, deletes agent branch and closes issue as not planned)");
+  const discard = el("input", { type: "checkbox", name: "stopDiscard" });
   const discardLabel = el("label", { className: "stop-discard" });
-  discardLabel.append(discard, " Discard PR, branch and issue");
+  // sayDiscard says what a discard takes: with a task that asks about a dropped issue, what waits behind it too.
+  const sayDiscard = (behind = 0) => {
+    const what = `Discard PR, branch and issue${behind ? `, and the tasks that wait behind it (${behind})` : ""}`;
+    named(discard, `${what} (closes pull request, deletes agent branch and closes issue as not planned)`);
+    discardLabel.replaceChildren(discard, ` ${what}`);
+  };
+  sayDiscard();
   const cancel = button("Cancel", "stop_task-cancel", () => { reset(); main.focus(); });
@@ -310,2 +315,3 @@ export function mountStop(root: HTMLElement, conn: Sender, state: RoomState, you
       taskLive = phase !== "" && !endedPhases.has(phase);
+      sayDiscard(sum?.status?.waitsFor?.behind);
       refresh();
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -332,3 +332,5 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
       `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
-    if (drop) bar.append(choice(confirmButton("Drop this task", "need-drop", drop, undefined, { tone: "destructive" }), "It stops, and its issue closes as not planned."));
+    const all = 1 + (n.waitsFor.behind ?? 0); // with what waits behind it
+    if (drop) bar.append(choice(confirmButton(all > 1 ? `Drop all ${all}` : "Drop this task", "need-drop", drop, undefined, { tone: "destructive" }),
+      all > 1 ? "They stop, and their issues close as not planned." : "It stops, and its issue closes as not planned."));
     if (!performed) bar.append(isGitHubUrl(n.url) ? goLink("Open the issue", n.url!) : where("Only a maintainer starts or drops this task."));
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -134,3 +134,3 @@ export interface Summary {
     next?: string; // what happens or who acts next
-    waitsFor?: { issue: number; why: string; url?: string }; // the issue the task waits for before it starts
+    waitsFor?: { issue: number; why: string; behind?: number; url?: string }; // the issue the task waits for before it starts
     // The scoper's ready plan while a plan-first task waits in plan review: agent-written, set as text.
@@ -172,3 +172,3 @@ export interface Summary {
     id: string; what: string; head?: string; deadline?: string; url: string; author?: string; approve?: boolean;
-    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean; why?: string; waitsFor?: { issue: number; why: string } }[];
+    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean; why?: string; waitsFor?: { issue: number; why: string; behind?: number } }[];
   // The one thing to do for the room and where: "pr" and "answer" are on GitHub, "approve" on this page.
````

- [ ] **Step 8: Generate the reasons, see the page's tests pass, and build the bundle**

```bash
go run hack/gen-reasons.go
cd web && npx tsc --noEmit && npx vitest run test/needs.test.ts test/controls.test.ts && npm run build
```

- [ ] **Step 9: Correct the pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -620,3 +620,3 @@ keeps only the notes after `seq` N; pass back the number of the previous answer'
 | `room`, `url` | The room id and its page |
-| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, and `why`: `open`, `reverted`, `dropped` or `missing`. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
+| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, `why`: `open`, `reverted`, `dropped` or `missing`, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
 | `runs` | The task's run history, oldest first, at most 20, from the factory's latest facts: `id`, `role`, `trigger?`, `startedAt?`, `endedAt?`, `outcome?` (`succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`; absent while the run goes on), `verdict?` (at most 32 bytes), `microUSD?` (the run's dollars). Absent when the task has none. Kept in a sealed room, like `status.spend`: they are facts, not needs |
@@ -863,3 +863,3 @@ off, it is a `404`, and `inbox` lists the caller's own tasks instead.
 | `scope?` | Effective scope (`mine` or `team`) |
-| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`; a retry starts it anyway, a stop with `discard` drops it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
+| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`; a retry starts it anyway, a stop with `discard` drops it and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
 | `teamItems?` | Present when `scope=team` and non-empty: open actionable teammate needs the caller has standing to unblock (four-eyes approvals, requested PR reviews, proposed splits), each carrying `author?` |
@@ -1956,3 +1956,4 @@ so a task whose issue was deleted still ends. A discard also comments on and clo
 request, deletes `agent/<task>` and closes the issue as not planned: a GitHub App cannot delete an
-issue. The ending's comment goes to the issue only while it exists. Answers `200 {"result"}` in
+issue. When the task asks about a dropped issue, a discard also discards the tasks that wait behind it
+(`waitsFor.behind`). The ending's comment goes to the issue only while it exists. Answers `200 {"result"}` in
 `{cancelled, discarded, not_linked, not_maintainer, not_running, unknown_task}`, `400 bad_json`,
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -211,3 +211,3 @@ next, and prints the refusal's sentence on a refusal (such as `act_not_enabled`
 - `maku retry <task> [--deeper]` — queues a fresh run of an escalated task, or starts a task that waits for another issue without it; with `--deeper`, steps an escalated or no-op task up once on its workflow ladder (within its cap) on the same room, branch and pull request (maintainers with write only).
-- `maku cancel <task> [--discard]` — stops the task now; `--discard` also closes the pull request, deletes the `agent/<task>` branch and closes the issue as not planned.
+- `maku cancel <task> [--discard]` — stops the task now; `--discard` also closes the pull request, deletes the `agent/<task>` branch and closes the issue as not planned. A discard of a task that asks about a dropped issue also discards the tasks that wait behind it.
 - `maku approve <room>` — approves the pull request's current head with your `gh` login and follows the task to its merge (maintainers with write only).
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -150,3 +150,3 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 | `policy_decision`, `decision_applied` | `callId`, `class`, `decision` (`allow` or `deny`, the bridge's local verdict; a `human` class shows as `approval_requested` instead); or `ref`, `runId`: an approver's decision the bridge answered the harness with | Bridge |
-| `task` | `phase`, `reason?`, `waitsFor?{issue, why}` (the issue the task waits for, and what became of it: `open`, `reverted`, `dropped` or `missing`), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
+| `task` | `phase`, `reason?`, `waitsFor?{issue, why, behind?}` (the issue the task waits for, and what became of it: `open`, `reverted`, `dropped` or `missing`; `behind` counts the tasks a discard drops with one that asks), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
 | `forked_from` | `room`, `seq`, `commit?` (the latest agent commit at or before `seq`: the fork's first `baseRef`, and its PRs' `Forked-from: agent/<room>@<commit>`), `note?` (redacted) | The forker, a human |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -226,3 +226,3 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
 | `resumes_exhausted`, `resume_budget` | The sandbox was lost again, and no resume or no budget is left |
-| `dependency_dropped` | An issue the task waited for was closed as not planned or as a duplicate, deleted, or moved to another repository. Next step: `/factory retry` starts the task without it, and discarding the task from its room drops it. The question goes away by itself when that issue is reopened, or closed as completed after all |
+| `dependency_dropped` | An issue the task waited for was closed as not planned or as a duplicate, deleted, or moved to another repository. Next step: `/factory retry` starts the task without it, and discarding the task from its room drops it, with the tasks that wait behind it and never ran. The question goes away by itself when that issue is reopened, or closed as completed after all |
 | `run_unschedulable` | The cluster did not admit the run within `caps.maxPendingMinutes` |
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -373,3 +373,3 @@ By default, the App posts five transitions (`room.task_triaged`, `room.waiting_f
 - `room.task_triaged` (`changed`): `Started #<issue>. Room: <url>` (after one `task` read for the issue number, or `Started. Room: <url>`), with no mention.
-- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; when an issue the task waited for was dropped (`dependency_dropped`), `<@filer> Needs you: #<issue> was dropped; this task was waiting for it.` with a `Start anyway` button (today's retry, behind the same confirmation) where `retry` is in `intentActions`, and the room link, where a task is dropped; otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
+- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; when an issue the task waited for was dropped (`dependency_dropped`), `<@filer> Needs you: #<issue> was dropped; this task was waiting for it.` with a `Start anyway` button (today's retry, behind the same confirmation) where `retry` is in `intentActions`, and the room link, where the task is dropped, with the tasks that wait behind it; otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
 - `room.pr_opened` (`changed`): `Pull request #<pr> opened: https://github.com/<repo>/pull/<pr>`, the repository from the event or the thread's binding, with no mention.
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -56,3 +56,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
-| `status.waitsFor` | The issue the task waits for: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). Unset once nothing holds the task back |
+| `status.waitsFor` | The issue the task waits for: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
 | `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -39,3 +39,3 @@ slice asks what to do
 ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#dropped-issue" >}})): start
-it anyway, or drop it.
+it anyway, or drop it with every slice that waits behind it.
 
--- a/website/content/docs/use/workflow/when-the-factory-needs-you.md
+++ b/website/content/docs/use/workflow/when-the-factory-needs-you.md
@@ -85,4 +85,5 @@ assumption and pauses the task (`factory/needs-author`):
   as a duplicate, deleted, or moved to another repository. **Start anyway** runs the task without it, and
-  without any other issue it waits for; **Drop this task** stops it and closes its issue as not planned. Reopen that other issue, or close it
-  as completed, and the question goes away by itself.
+  without any other issue it waits for; **Drop this task** stops it and closes its issue as not planned. When others wait behind it, directly
+  or through one another, the button counts them: **Drop all 3** drops each one that never ran. Reopen
+  that other issue, or close it as completed, and the question goes away by itself.
 - **Failed check or recovery** (`budget-task`, `stalled`, `not_met`, a reverted merge): re-run a
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 10: Commit**

```bash
git add api charts config internal web/src web/test website/content/docs
git commit -m "fix(factory): drop what waits behind a dropped task"
```

## Task 6: A split asks about a part it lost

Today a part that is closed without a merge, or reverted, ends the whole family (F4). It now follows the same table: a part a person finished counts as merged, and a part that is dropped, missing or reverted asks on the parent's issue. Nothing is closed until a person decides. The parts that are open go on meanwhile, and no other part opens.

**Start anyway** marks the part `without`, and the split goes on. A discard drops the parent with its open parts and what waits behind it. A parent whose question expires stops its open parts, as a stop does.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/envelope/payloads.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/outcome.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/split.go`, `internal/factory/reconciler/watch.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/summary/needs.go`, `internal/summary/summary.go`, `internal/summary/waiting.go`, `internal/roomview/card.go`, `internal/chat/slack/acts.go`, `internal/chat/slack/answer.go`, `internal/chat/slack/endline.go`, `web/src/needs.ts`, `web/src/run-status.ts`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Pages: `website/content/docs/concepts/factory.md`, `api.md`, `cli.md`, `event-envelope.md`, `metrics.md`, `narration.md`, `slack.md` and `task-crd.md` in `website/content/docs/reference/`, `plans-and-splits.md` and `when-the-factory-needs-you.md` in `website/content/docs/use/workflow/`
- Test: `internal/factory/reconciler/split_family_test.go`, `internal/factory/reconciler/split_fixes_test.go`, `internal/factory/reconciler/split_test.go`, `internal/factory/reconciler/outcome_test.go`, `internal/summary/needs_test.go`, `internal/summary/runstatus_cases.json`, `internal/roomview/card_test.go`, `internal/chat/slack/answer_test.go`, `web/test/needs.test.ts`

**Interfaces:**
- Consumes: task 1's `readDependencies`, `readReverts` and `dependency`; task 2's `dependency.closed`; task 3's `startAnyway` and `DependencyLost`; task 4's `startedAnyway`; task 5's `behind`, `dropBehind` and `askStop`
- Produces:
  - `SplitChild.Without bool`: a maintainer let the split go on without this part
  - `asksAboutPart(t *v1alpha1.Task) bool`: an approved split, `Escalated` with `child_dropped`
  - `(r *Reconciler) stopOpenParts(ctx context.Context, t *v1alpha1.Task, value string) error`, in place of its old signature: `value` is `family_dropped` or `discard`
  - `(r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency) error`, taken out of `sayWhoDidTheWork`
  - `summary.AskWords(reason string, w *envelope.WaitsForFact) (lost, retry string)`: the question's two sentences, for a dependency and for a part

- [ ] **Step 1: Write the failing tests**

`TestWhatBecameOfASplitPart` is the spec's table for a part. It replaces `TestADroppedOrRevertedPartEndsTheFamily`, which pinned F4.

````diff
--- a/internal/chat/slack/answer_test.go
+++ b/internal/chat/slack/answer_test.go
@@ -90,2 +90,21 @@ func TestADroppedDependencyOffersStartAnyway(t *testing.T) {
 
+// A split asks about a part in the same way: the button is the same retry, and the Confirm says what it does.
+func TestALostPartOffersToGoOnWithoutIt(t *testing.T) {
+	rig, ab := actsRig(t, "retry")
+	ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "Escalated", "child_dropped"
+	ab.sum.Status.WaitsFor = &summary.WaitsFor{WaitsForFact: envelope.WaitsForFact{Issue: 501, Why: envelope.WaitReverted}}
+	rig.webhook(`{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"child_dropped"}`)
+	p := rig.lastPost()
+	if want := "<@U02DEF> Needs you: #501 was reverted; it was a part of this task. Go on without it (`/factory retry` on the issue), or drop the task on the room page"; !strings.HasPrefix(p.text, want) {
+		t.Fatalf("%q, want %q", p.text, want)
+	}
+	if btns := blocksOf(t, p.blocks)[1].buttons(t); len(btns) != 1 || btns[0].Text.Text != "Start anyway" {
+		t.Fatalf("%+v", btns)
+	}
+	pressAct(t, rig, "U07GHI", p.ts, actionActRetry, "v1|act|retry|"+answerRoom, "1729.0601")
+	if c := rig.lastPost(); c.text != "<@U07GHI>: go on with task #42 without #501?" {
+		t.Fatalf("%q %s", c.text, c.blocks)
+	}
+}
+
 func TestAnswerConfirmShowsExactWords(t *testing.T) {
--- a/internal/factory/reconciler/outcome_test.go
+++ b/internal/factory/reconciler/outcome_test.go
@@ -303,3 +303,3 @@ func TestASplitFamilyIsCountedOnceOnTheParent(t *testing.T) {
 		human   bool
-		dropped bool
+		byHand  bool
 		stopped bool
@@ -309,5 +309,5 @@ func TestASplitFamilyIsCountedOnceOnTheParent(t *testing.T) {
 	}{
-		"every part by the bot":  {phase: v1alpha1.PhaseDone, reason: "children_merged", want: "accepted"},
-		"a part a human amended": {human: true, phase: v1alpha1.PhaseDone, reason: "children_merged", want: "merged_human"},
-		"a part dropped":         {dropped: true, phase: v1alpha1.PhaseClosed, reason: "child_dropped", want: "stopped"},
+		"every part by the bot":    {phase: v1alpha1.PhaseDone, reason: "children_merged", want: "accepted"},
+		"a part a human amended":   {human: true, phase: v1alpha1.PhaseDone, reason: "children_merged", want: "merged_human"},
+		"a part a person finished": {byHand: true, phase: v1alpha1.PhaseDone, reason: "children_merged", want: "merged_human"},
 		// The parent stopped with its third part never opened: every opened part landed, and the
@@ -335,3 +335,3 @@ func TestASplitFamilyIsCountedOnceOnTheParent(t *testing.T) {
 			phase := v1alpha1.PhaseDone
-			if c.dropped { // stopped, its issue closed by a maintainer: dropped (SL12)
+			if c.byHand { // stopped, its issue closed as completed by a maintainer
 				phase = v1alpha1.PhaseStopped
@@ -365,2 +365,25 @@ func TestASplitFamilyIsCountedOnceOnTheParent(t *testing.T) {
 
+// A part a person finished reads as merged by a person. One the family goes on without says nothing about
+// the family, unless its merge was reverted.
+func TestFamilyOutcomeOfAPartMakuDidNotLand(t *testing.T) {
+	for name, c := range map[string]struct {
+		part v1alpha1.SplitChild
+		want string
+	}{
+		"finished by a person":         {v1alpha1.SplitChild{Outcome: ChildLanded}, "merged_human"},
+		"dropped, the family goes on":  {v1alpha1.SplitChild{Outcome: ChildDropped, Without: true}, "accepted"},
+		"reverted, the family goes on": {v1alpha1.SplitChild{Outcome: ChildReverted, Without: true}, "reverted"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			c.part.Index = 1
+			p := &v1alpha1.Task{Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseDone, Reason: ReasonChildrenMerged,
+				Split: &v1alpha1.SplitStatus{State: SplitApproved, Of: 1, Children: []v1alpha1.SplitChild{c.part}}}}
+			newest := map[int32]*v1alpha1.Task{1: {Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseStopped}}}
+			if got := familyOutcome(p, newest); got != c.want {
+				t.Fatalf("%q, want %q", got, c.want)
+			}
+		})
+	}
+}
+
 // R32's order over every part of the approved split, opened or not: merged_human wins over every
--- a/internal/factory/reconciler/split_family_test.go
+++ b/internal/factory/reconciler/split_family_test.go
@@ -7,2 +7,3 @@ import (
 	"errors"
+	"fmt"
 	"slices"
@@ -21,2 +22,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -40,5 +42,8 @@ func childTask(t *testing.T, g *rig, k int) *v1alpha1.Task {
 // approved is a proposed split a maintainer approved, after the parent's pass that opens part 1.
-func approved(t *testing.T) *rig {
+func approved(t *testing.T) *rig { return approvedOf(t, 2) }
+
+// approvedOf is approved with a split of n parts.
+func approvedOf(t *testing.T, n int) *rig {
 	t.Helper()
-	g := proposed(t)
+	g := proposedOf(t, n)
 	g.r.Now = func() time.Time { return now.Add(time.Hour) }
@@ -177,2 +182,3 @@ func setPhase(t *testing.T, g *rig, name, phase, reason string) {
 	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 600 + len(name), URL: "https://github.com/Smana/cloud-native-ref/pull/" + strconv.Itoa(600+len(name))}
+	g.f.SetPR(forge.PR{Number: 600 + len(name), State: "OPEN"})
 	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
@@ -182,2 +188,16 @@ func setPhase(t *testing.T, g *rig, name, phase, reason string) {
 
+// setPart puts part k in phase since at. Its pull request, number 100+k, merged at mergedAt; nil is a part with none.
+func setPart(t *testing.T, g *rig, k int, phase string, at time.Time, mergedAt *time.Time) {
+	t.Helper()
+	tk, since := childTask(t, g, k), metav1.NewTime(at)
+	tk.Status.Phase, tk.Status.PhaseSince, tk.Status.PullRequest = phase, &since, nil
+	if mergedAt != nil {
+		m := metav1.NewTime(*mergedAt)
+		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 100 + k, URL: "https://github.com/Smana/cloud-native-ref/pull/" + strconv.Itoa(100+k), MergedAt: &m}
+	}
+	if err := g.c.Status().Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+}
+
 // SL7, SL12, offline proof 5: part 1 Done opens part 2 with min(5.10, left); part 2 Done closes the
@@ -206,3 +226,3 @@ func TestThePartsLandOneByOneAndCloseTheParent(t *testing.T) {
 	g.reconcile(t, "3buqdlot", 1)
-	if last := g.f.Comments(7)[len(g.f.Comments(7))-1]; !strings.Contains(last, "every part of the split merged") || !strings.Contains(last, "#501") {
+	if last := g.f.Comments(7)[len(g.f.Comments(7))-1]; !strings.Contains(last, "the split's parts merged") || !strings.Contains(last, "#501") {
 		t.Fatalf("the parent's end lists its parts: %q", last)
@@ -211,31 +231,258 @@ func TestThePartsLandOneByOneAndCloseTheParent(t *testing.T) {
 
-// SL12: a part's issue closed with no landed task, or a part reverted, ends the parent Closed,
-// child_dropped, and opens no further part.
-func TestADroppedOrRevertedPartEndsTheFamily(t *testing.T) {
+// lostPart is a split of n parts whose part 1 merged, as pull request 101, with part 2 open, then was reverted by
+// Maku: the parent asks about it.
+func lostPart(t *testing.T, n int) *rig {
+	t.Helper()
+	g := approvedOf(t, n)
+	at := g.r.Now()
+	setPart(t, g, 1, v1alpha1.PhaseDone, at, &at)
+	g.reconcile(t, "3buqdlot", 1) // part 2 opens
+	setPart(t, g, 1, v1alpha1.PhaseReverted, at.Add(time.Minute), &at)
+	g.f.SetIssue(forge.Issue{Number: 501, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: at})
+	g.r.Now = func() time.Time { return at.Add(time.Hour) }
+	g.reconcile(t, "3buqdlot", 1)
+	return g
+}
+
+// WS4 to WS6 for a split: what became of part 1 decides whether part 2 opens, the parent waits, or it asks.
+func TestWhatBecameOfASplitPart(t *testing.T) {
+	merged, reverted, since := now.Add(10*time.Minute), now.Add(20*time.Minute), now.Add(30*time.Minute)
+	issue := func(g *rig, state, reason string, at time.Time) {
+		g.f.SetIssue(forge.Issue{Number: 501, State: state, StateReason: reason, ClosedAt: at})
+	}
+	ended := func(t *testing.T, g *rig, phase string) { setPart(t, g, 1, phase, merged, nil) }
+	revertOf := func(of int) evidence.Revert {
+		return evidence.Revert{Number: 900, State: "MERGED", MergedAt: reverted, Body: "Reverts Smana/cloud-native-ref#" + strconv.Itoa(of)}
+	}
+	for name, tc := range map[string]struct {
+		given func(t *testing.T, g *rig)
+		opens bool   // part 2 opens
+		why   string // what the parent asks about, "" when it asks nothing
+	}{
+		"open": {func(*testing.T, *rig) {}, false, ""},
+		"stopped, its issue open": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			issue(g, "OPEN", "", time.Time{})
+		}, false, ""},
+		"merged": {func(t *testing.T, g *rig) { setPart(t, g, 1, v1alpha1.PhaseDone, merged, &merged) }, true, ""},
+		"closed as completed, by anyone": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			issue(g, "CLOSED", "COMPLETED", merged)
+		}, true, ""},
+		"closed as completed, its task escalated": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseEscalated)
+			issue(g, "CLOSED", "COMPLETED", merged)
+		}, true, ""},
+		"closed with no reason given": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			issue(g, "CLOSED", "", merged)
+		}, true, ""},
+		"closed as not planned": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			issue(g, "CLOSED", "NOT_PLANNED", merged)
+		}, false, v1alpha1.WaitDropped},
+		"closed as a duplicate": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			issue(g, "CLOSED", "DUPLICATE", merged)
+		}, false, v1alpha1.WaitDropped},
+		"deleted": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			g.f.DeleteIssue(501)
+		}, false, v1alpha1.WaitMissing},
+		"moved to another repository": {func(t *testing.T, g *rig) {
+			ended(t, g, v1alpha1.PhaseStopped)
+			g.f.MoveIssue(501)
+		}, false, v1alpha1.WaitMissing},
+		"reverted by Maku": {func(t *testing.T, g *rig) {
+			setPart(t, g, 1, v1alpha1.PhaseReverted, reverted, &merged)
+			issue(g, "CLOSED", "COMPLETED", merged)
+		}, false, v1alpha1.WaitReverted},
+		"reverted by Maku, then its issue reopened": {func(t *testing.T, g *rig) {
+			setPart(t, g, 1, v1alpha1.PhaseReverted, reverted, &merged)
+			issue(g, "OPEN", "REOPENED", time.Time{})
+		}, false, ""},
+		"reverted by Maku, then done again by hand": {func(t *testing.T, g *rig) {
+			setPart(t, g, 1, v1alpha1.PhaseReverted, reverted, &merged)
+			issue(g, "CLOSED", "COMPLETED", since)
+		}, true, ""},
+		"reverted with GitHub's button": {func(t *testing.T, g *rig) {
+			setPart(t, g, 1, v1alpha1.PhaseDone, merged, &merged)
+			issue(g, "CLOSED", "COMPLETED", merged)
+			g.f.SetReverts(revertOf(101))
+		}, false, v1alpha1.WaitReverted},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := approved(t)
+			tc.given(t, g)
+			p := g.reconcile(t, "3buqdlot", 1)
+			c, w := p.Status.Split.Children[0], p.Status.WaitsFor
+			if opened := len(p.Status.Split.Children) == 2; opened != tc.opens || opened != (c.Outcome == ChildLanded) {
+				t.Fatalf("part 2 opened: %v, part 1 %q; %s %s", opened, c.Outcome, p.Status.Phase, p.Status.Reason)
+			}
+			if tc.why == "" {
+				if p.Status.Phase != v1alpha1.PhaseSplit || w != nil {
+					t.Fatalf("%s %s, asks about %+v: want it in Split", p.Status.Phase, p.Status.Reason, w)
+				}
+				return
+			}
+			if p.Status.Phase != v1alpha1.PhaseEscalated || p.Status.Reason != ReasonChildDropped || w == nil || w.Issue != 501 || w.Why != tc.why {
+				t.Fatalf("%s %s, asks about %+v: want #501 %s", p.Status.Phase, p.Status.Reason, w, tc.why)
+			}
+			if slices.ContainsFunc(g.f.Calls(), func(c string) bool { return strings.HasPrefix(c, "close-issue") }) {
+				t.Fatalf("nothing is closed until a person decides: %v", g.f.Calls())
+			}
+		})
+	}
+}
+
+// The parent's room says who finished a part, once: no merge of Maku's tells a reader why the next one opens.
+func TestTheRoomSaysWhoFinishedAPart(t *testing.T) {
 	g := approved(t)
-	setPhase(t, g, child(1), v1alpha1.PhaseStopped, "stopped_by_label")
-	if p := g.reconcile(t, "3buqdlot", 1); p.Status.Phase != v1alpha1.PhaseSplit {
-		t.Fatalf("a stopped part with its issue open keeps the parent waiting (SL12): %s", p.Status.Phase)
+	setPart(t, g, 1, v1alpha1.PhaseStopped, now, nil)
+	g.f.SetIssue(forge.Issue{Number: 501, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now})
+	g.f.SetClosedBy(501, "sam")
+	g.reconcile(t, "3buqdlot", 2)
+	var said []string
+	for _, text := range g.log.states {
+		if strings.HasPrefix(text, "#501") {
+			said = append(said, text)
+		}
 	}
-	_ = g.f.CloseIssue(t.Context(), 501)
-	p := g.reconcile(t, "3buqdlot", 1)
-	if p.Status.Phase != v1alpha1.PhaseClosed || p.Status.Reason != "child_dropped" || p.Status.Split.Children[0].Outcome != "dropped" ||
-		len(g.f.Created()) != 1 || slices.Contains(g.f.Calls(), "close-issue 7") || !slices.Contains(g.metrics.recorded, "split_child review dropped") {
-		t.Fatalf("%s %s %+v %v", p.Status.Phase, p.Status.Reason, p.Status.Split, g.metrics.recorded)
+	if !slices.Equal(said, []string{"#501 was closed as completed by @sam."}) {
+		t.Fatalf("%q", said)
 	}
-	g = approved(t)
-	setPhase(t, g, child(1), v1alpha1.PhaseDone, "merged")
-	g.reconcile(t, "3buqdlot", 1) // part 2 opens
-	setPhase(t, g, child(1), v1alpha1.PhaseReverted, "main_red")
-	p = g.reconcile(t, "3buqdlot", 1)
-	if p.Status.Phase != v1alpha1.PhaseClosed || p.Status.Split.Children[0].Outcome != "reverted" {
-		t.Fatalf("%s %+v", p.Status.Phase, p.Status.Split)
+}
+
+// WS6: the parent asks once, on its own issue, and what runs goes on meanwhile.
+func TestALostPartAsksOnTheParent(t *testing.T) {
+	g := lostPart(t, 3)
+	p := g.reconcile(t, "3buqdlot", 2)
+	if len(p.Status.Split.Children) != 2 || p.Status.Split.Children[0].Outcome != ChildReverted || childTask(t, g, 2).Annotations[v1alpha1.AnnotationStop] != "" {
+		t.Fatalf("%+v, part 2 told %v", p.Status.Split.Children, childTask(t, g, 2).Annotations)
+	}
+	var asked []string
+	for _, c := range eventCommentBodies(g.f, 7) {
+		if strings.HasPrefix(c, "#501 was reverted. It was a part of agent factory task `3buqdlot`.") {
+			asked = append(asked, c)
+		}
+	}
+	if len(asked) != 1 || !strings.Contains(asked[0], "**To go on without it**, a maintainer comments `/factory retry`") || !strings.Contains(asked[0], "its open parts") {
+		t.Fatalf("%q", asked)
+	}
+	// Reopened and labelled again, part 1 is triaged as a part before its parent's next look, which waits for it.
+	g.f.SetIssue(forge.Issue{Number: 501, State: "OPEN", StateReason: "REOPENED"})
+	again := childTask(t, g, 1)
+	again.ObjectMeta = metav1.ObjectMeta{Name: "again222", Namespace: "agent-system", Labels: again.Labels, CreationTimestamp: metav1.NewTime(now.Add(2 * time.Hour))}
+	again.Spec.Scope, again.Spec.Template, again.Status = nil, "", v1alpha1.TaskStatus{}
+	if err := g.c.Create(t.Context(), again); err != nil {
+		t.Fatal(err)
+	}
+	if c := g.reconcile(t, "again222", 1); c.Status.Phase != v1alpha1.PhaseTriaged {
+		t.Fatalf("%s %s", c.Status.Phase, c.Status.Reason)
+	}
+	p = g.reconcile(t, "3buqdlot", 2)
+	if c := p.Status.Split.Children[0]; p.Status.Phase != v1alpha1.PhaseSplit || p.Status.WaitsFor != nil || c.Task != "again222" || c.Outcome != "" {
+		t.Fatalf("%s %s %+v", p.Status.Phase, p.Status.Reason, c)
 	}
-	// The running part 2 must not outlive the family: stopped, its outcome recorded and counted.
-	if len(p.Status.Split.Children) != 2 || p.Status.Split.Children[1].Outcome != "dropped" ||
-		childTask(t, g, 2).Annotations[v1alpha1.AnnotationStop] != StopFamilyDropped || !slices.Contains(g.metrics.recorded, "split_child review dropped") {
-		t.Fatalf("%+v %v", p.Status.Split, childTask(t, g, 2).Annotations)
+}
+
+// WS6: how that question ends.
+func TestHowAQuestionAboutAPartEnds(t *testing.T) {
+	annotate := func(key, value string) func(*testing.T, *rig) {
+		return func(t *testing.T, g *rig) {
+			p := g.get(t)
+			p.Annotations = map[string]string{key: value}
+			if err := g.c.Update(t.Context(), p); err != nil {
+				t.Fatal(err)
+			}
+		}
 	}
-	if c := g.reconcile(t, child(2), 1); c.Status.Phase != v1alpha1.PhaseStopped || c.Status.Reason != "family_dropped" {
-		t.Fatalf("part 2: %s %s", c.Status.Phase, c.Status.Reason)
+	for name, tc := range map[string]struct {
+		then          func(t *testing.T, g *rig)
+		phase, reason string
+		without       bool   // the family goes on without part 1
+		told          string // the stop that part 2, still open, is told
+	}{
+		"nobody has answered yet": {func(*testing.T, *rig) {}, v1alpha1.PhaseEscalated, ReasonChildDropped, false, ""},
+		"#501 is reopened": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 501, State: "OPEN", StateReason: "REOPENED"})
+		}, v1alpha1.PhaseSplit, "", false, ""},
+		"#501 is done again": {func(_ *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 501, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: g.r.Now()})
+		}, v1alpha1.PhaseSplit, "", false, ""},
+		"/factory retry": {func(_ *testing.T, g *rig) {
+			c := retryBy(97, "Smana", 0)
+			c.At = g.r.Now()
+			g.f.SetComments(7, c)
+		}, v1alpha1.PhaseSplit, "", true, ""},
+		"maku retry":            {annotate(v1alpha1.AnnotationRetry, "0:smana"), v1alpha1.PhaseSplit, "", true, ""},
+		"maku cancel":           {annotate(v1alpha1.AnnotationStop, "cancel"), v1alpha1.PhaseStopped, StopCancelled, false, StopFamilyDropped},
+		"maku cancel --discard": {annotate(v1alpha1.AnnotationStop, "discard"), v1alpha1.PhaseStopped, StopDiscarded, false, "discard"},
+		"a week goes by": {func(_ *testing.T, g *rig) {
+			g.r.Cfg.Current().Caps.EscalatedHours = new(168)
+			at := g.r.Now().Add(168 * time.Hour)
+			g.r.Now = func() time.Time { return at }
+		}, v1alpha1.PhaseStopped, "escalation_expired", false, StopFamilyDropped},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := lostPart(t, 3)
+			tc.then(t, g)
+			p := g.reconcile(t, "3buqdlot", 2)
+			if p.Status.Phase != tc.phase || p.Status.Reason != tc.reason || (p.Status.WaitsFor == nil) != (tc.phase == v1alpha1.PhaseSplit) {
+				t.Fatalf("%s %s, asks about %+v", p.Status.Phase, p.Status.Reason, p.Status.WaitsFor)
+			}
+			if c := p.Status.Split.Children[0]; c.Without != tc.without {
+				t.Fatalf("%+v", c)
+			}
+			if got := childTask(t, g, 2).Annotations[v1alpha1.AnnotationStop]; got != tc.told {
+				t.Fatalf("part 2 is told %q, want %q", got, tc.told)
+			}
+			if said := strings.ToLower(strings.Join(eventCommentBodies(g.f, 7), "\n")); strings.Contains(said, "goes on without #501, as @smana asked") != tc.without {
+				t.Fatalf("%s", said)
+			}
+		})
+	}
+}
+
+// A family that goes on without a part opens the next one, and closes its parent's issue once a part landed.
+func TestAFamilyGoesOnWithoutALostPart(t *testing.T) {
+	for name, tc := range map[string]struct {
+		part2         string // what becomes of part 2
+		phase, reason string
+	}{
+		"part 2 merges":         {ChildLanded, v1alpha1.PhaseDone, ReasonChildrenMerged},
+		"part 2 is dropped too": {ChildDropped, v1alpha1.PhaseClosed, ReasonChildDropped},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := approvedOf(t, 2)
+			at := g.r.Now()
+			goOnWithout := func(k int) *v1alpha1.Task { // part k is dropped, and a maintainer goes on without it
+				setPart(t, g, k, v1alpha1.PhaseStopped, at, nil)
+				g.f.SetIssue(forge.Issue{Number: 500 + k, State: "CLOSED", StateReason: "NOT_PLANNED", ClosedAt: at})
+				p := g.reconcile(t, "3buqdlot", 1)
+				p.Annotations = map[string]string{v1alpha1.AnnotationRetry: fmt.Sprintf("%d:smana", p.Status.Retries)}
+				if err := g.c.Update(t.Context(), p); err != nil {
+					t.Fatal(err)
+				}
+				return g.reconcile(t, "3buqdlot", 2)
+			}
+			p := goOnWithout(1)
+			if len(p.Status.Split.Children) != 2 {
+				t.Fatalf("%s %s %+v: want part 2 open", p.Status.Phase, p.Status.Reason, p.Status.Split.Children)
+			}
+			if tc.part2 == ChildLanded {
+				setPart(t, g, 2, v1alpha1.PhaseDone, at, &at)
+				p = g.reconcile(t, "3buqdlot", 1)
+			} else {
+				p = goOnWithout(2)
+			}
+			if p.Status.Phase != tc.phase || p.Status.Reason != tc.reason || slices.Contains(g.f.Calls(), "close-issue 7") != (tc.part2 == ChildLanded) {
+				t.Fatalf("%s %s %v", p.Status.Phase, p.Status.Reason, g.f.Calls())
+			}
+			g.r.Now = func() time.Time { return at.Add(g.r.settleWindow(g.r.Cfg.Current())) }
+			g.reconcile(t, "3buqdlot", 1)
+			if last := g.f.Comments(7)[len(g.f.Comments(7))-1]; !strings.Contains(last, "part 1, #501: dropped, the split went on without it") {
+				t.Fatalf("%q", last)
+			}
+		})
 	}
--- a/internal/factory/reconciler/split_fixes_test.go
+++ b/internal/factory/reconciler/split_fixes_test.go
@@ -108,4 +108,3 @@ func TestAStoppedFamilyLetsAMergedPartFinish(t *testing.T) {
 		_ = g.c.Get(t.Context(), taskKey("3buqdlot"), &p)
-		newest, _, _ := g.r.family(t.Context(), &p)
-		if err := g.r.stopOpenParts(t.Context(), p.Status.Split, newest); err != nil {
+		if err := g.r.stopOpenParts(t.Context(), &p, StopFamilyDropped); err != nil {
 			t.Fatal(err)
--- a/internal/factory/reconciler/split_test.go
+++ b/internal/factory/reconciler/split_test.go
@@ -202,2 +202,8 @@ func splitHandoffOf(g *rig, n int, sc envelope.Scope, sp envelope.Split) {
 func proposed(t *testing.T, objs ...client.Object) *rig {
+	t.Helper()
+	return proposedOf(t, 2, objs...)
+}
+
+// proposedOf is proposed with a split of n parts.
+func proposedOf(t *testing.T, n int, objs ...client.Object) *rig {
 	t.Helper()
@@ -205,3 +211,3 @@ func proposed(t *testing.T, objs ...client.Object) *rig {
 	g.reconcile(t, "3buqdlot", 3) // Received → Triaged → Queued → the scoper's run
-	splitHandoffOf(g, 0, readyScope(), parts(2))
+	splitHandoffOf(g, 0, readyScope(), parts(n))
 	endScoper(t, g, "Succeeded", "agent_finished")
--- a/internal/roomview/card_test.go
+++ b/internal/roomview/card_test.go
@@ -895,2 +895,7 @@ func TestCardNamesTheAnswersToADroppedDependency(t *testing.T) {
 	}
+	txt = card1(t, summary.Summary{Room: "3buqdlot", URL: rooms + "/r/3buqdlot",
+		NeedsYou: []summary.Need{{Kind: summary.NeedRecovery, ID: "child_dropped", WaitsFor: &envelope.WaitsForFact{Issue: 501, Why: envelope.WaitReverted}}}}, textOpts(now))
+	if !strings.Contains(txt, "go on without it with maku retry 3buqdlot · drop the task with maku cancel --discard 3buqdlot") {
+		t.Fatalf("%s", txt)
+	}
 }
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -526,2 +526,19 @@ func TestADroppedDependencyIsAQuestionOfItsOwn(t *testing.T) {
 
+// A split asks the same of a part that was dropped or reverted: a retry goes on without it.
+func TestALostPartIsTheSameQuestion(t *testing.T) {
+	in := summary.NeedsIn{Room: "3buqdlot", URL: "https://rooms.example/r/3buqdlot", Repository: "Smana/maku", FactsRead: true,
+		GitHub: summary.GitHubStanding{Login: "bob", MayWrite: true},
+		Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: "child_dropped", WaitsFor: &envelope.WaitsForFact{Issue: 501, Why: envelope.WaitReverted},
+			Issue: &envelope.IssueFact{Number: 7, URL: "https://github.com/Smana/maku/issues/7"}}}
+	n := summary.Items(in)[0]
+	if n.Act != "retry" || n.What != "#501 was reverted: a maintainer comments `/factory retry` on issue #7 to go on without it, or drops the task from its room" ||
+		n.Why != "it was a part of this task" || n.Action.Label != "go on without it or drop the task" {
+		t.Fatalf("%+v", n)
+	}
+	why, next := summary.Waiting(in.Facts)
+	if why != "#501 was reverted; it was a part of this task" || next != "a maintainer comments `/factory retry` to go on without it, or drops the task from its room" {
+		t.Fatalf("%q, %q", why, next)
+	}
+}
+
 // F-4, gcp-0 drill (#519): at a held task cap the recovery offers no plain retry, and its next step
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -22,2 +22,3 @@
   {"name": "a task whose dependency is gone", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"issue": 12, "why": "missing"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — Maku can't find #12 any more"}},
+  {"name": "a split whose part was reverted", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "child_dropped", "waitsFor": {"issue": 501, "why": "reverted"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — #501 was reverted"}},
   {"name": "escalated for a maintainer", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "contract_disputed"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — a maintainer decides"}},
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -7,3 +7,3 @@ import { RULES } from "../src/approval-help";
 import { approvalCard, rejection } from "../src/controls";
-import { mountNeeds, needCard, notSentText, settledFor, stallAfter, stalledText, taskLeft, unansweredText, type NeedHands } from "../src/needs";
+import { ackText, mountNeeds, needCard, notSentText, settledFor, stallAfter, stalledText, taskLeft, unansweredText, type NeedHands } from "../src/needs";
 import { NEED_FIXTURES } from "../preview/needs-fixtures";
@@ -622,2 +622,13 @@ describe("a need's one action", () => {
   });
+  // A split asks the same of a part that was dropped or reverted.
+  it("asks whether a split goes on without a part it lost", () => {
+    const card = needCard({ kind: "recovery", type: "blocked", id: "child_dropped", what: "w", why: "it was a part of this task", waitsFor: { issue: 501, why: "reverted" } },
+      { hands: { retry() {}, drop() {} } });
+    expect(card.querySelector(".need-title")?.textContent).toBe("#501 was reverted");
+    expect(card.querySelector(".need-why")?.textContent).toBe("It was a part of this task.");
+    expect([...card.querySelectorAll(".need-act button")].map((b) => b.textContent)).toEqual(["Start anyway", "Drop this task"]);
+    expect([...card.querySelectorAll(".need-starts")].map((b) => b.textContent)).toEqual(
+      ["The other parts go on without #501.", "It stops with its open parts, and their issues close as not planned. What merged stays merged."]);
+    expect(ackText({ kind: "retry" }, { kind: "recovery", id: "child_dropped", what: "w", waitsFor: { issue: 501, why: "reverted" } })).toBe("✓ Requested — the other parts go on.");
+  });
   it("a recovery card offers only what the factory takes: no Retry at a held task cap, and no deeper promise without one", () => {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/factory/reconciler -run 'StatusLine|Dependency|Part|Family|Split|Outcome' -count=1
```

Expected: the reconciler's build fails with `c.Without undefined`, and `TestALostPartIsTheSameQuestion`, `TestCardNamesTheAnswersToADroppedDependency` and `TestALostPartOffersToGoOnWithoutIt` fail.

```bash
cd web && npx vitest run test/needs.test.ts test/run-status.test.ts
```

Expected: 2 failed, 119 passed.

- [ ] **Step 3: Mark the part a split goes on without**

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -677,4 +677,4 @@ type TaskStatus struct {
 	PhaseSince *metav1.Time `json:"phaseSince,omitempty"`
-	// The issue the task waits for before it starts (spec.dependsOn), the most pressing of them. Unset
-	// once nothing holds the task back.
+	// The issue the task waits for before it starts (spec.dependsOn), the most pressing of them, or the
+	// lost part its split asks about. Unset once nothing holds the task back.
 	// +optional
@@ -1066,2 +1066,5 @@ type SplitChild struct {
 	Outcome string `json:"outcome,omitempty"`
+	// A maintainer let the split go on without this part, which was dropped or reverted.
+	// +optional
+	Without bool `json:"without,omitempty"`
 }
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -663,3 +663,4 @@ type TaskFacts struct {
 	Routine string `json:"routine,omitempty"`
-	// WaitsFor is the issue whose work comes before the task's, absent once nothing holds the task back.
+	// WaitsFor is the issue whose work comes before the task's, or the lost part its split asks about;
+	// absent once nothing holds the task back.
 	WaitsFor *WaitsForFact `json:"waitsFor,omitempty"`
````

```bash
task crd:gen
```

- [ ] **Step 4: Ask instead of closing**

A part that already merged is looked at again only before the next step it matters for: a new part, or the end of the family. `sayClosed` writes a copy of the task, because an update replaces what its caller still points into.

````diff
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -41,2 +41,3 @@ type dependency struct {
 	closed   string    // who closed it as completed, in words, when no merge Maku knows of did the work
+	open     bool      // its issue is open, as this pass read it
 }
@@ -89,4 +90,4 @@ func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) boo
 
-// startedAnyway applies a maintainer's plain retry of a task that waits. It is read before the issues the
-// task waits for, so one that GitHub cannot read never holds the task for good.
+// startedAnyway applies a maintainer's plain retry of a task that waits, or of a split that asks about a
+// part. It is read before the issues it waits for, so one that GitHub cannot read never holds it for good.
 func (r *Reconciler) startedAnyway(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
@@ -104,6 +105,12 @@ func (r *Reconciler) startedAnyway(ctx context.Context, cfg *config.Config, t *v
 // startAnyway is what a retry means to a task that waited for an issue or asked about one, its reason until
-// then: it waits for none of them any more.
+// then: it waits for none of them any more. A split goes on without the part it asked about.
 func startAnyway(t *v1alpha1.Task, reason string) {
-	if reason == ReasonWaitingDependency || reason == ReasonDependencyDropped {
+	switch reason {
+	case ReasonWaitingDependency, ReasonDependencyDropped:
 		t.Status.StartAnyway, t.Status.WaitsFor = true, nil
+	case ReasonChildDropped:
+		if c := askedPart(t); c != nil {
+			c.Without = true
+		}
+		t.Status.WaitsFor = nil
 	}
@@ -122,7 +129,3 @@ func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) err
 	for _, d := range deps {
-		if d.closed == "" {
-			continue
-		}
-		if err := narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.issue), d.closed+".",
-			func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
+		if err := r.sayClosed(ctx, t, d); err != nil {
 			return err
@@ -133,2 +136,16 @@ func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) err
 
+// sayClosed posts in t's room, once, who closed d's issue as completed, when nobody's merge says it. It
+// writes a copy of t, since an update replaces what its caller still points into.
+func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency) error {
+	if d.closed == "" {
+		return nil
+	}
+	return narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.issue), d.closed+".", func(ctx context.Context) error {
+		written := t.DeepCopy()
+		err := r.Client.Status().Update(ctx, written)
+		t.ResourceVersion = written.ResourceVersion
+		return err
+	})
+}
+
 // waitsFor is the dependency that holds t back (spec.dependsOn), nil when none does. A dropped or a
@@ -175,6 +192,6 @@ func (r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.
 
-// dropBehind discards what waits behind t with it, while t asks about a dropped dependency (WS6): each is
-// told before t's own issue closes as not planned, or it would ask about that one in its turn.
+// dropBehind discards what waits behind t with it, while t asks about a dropped dependency or a lost part
+// (WS6): each is told before t's own issue closes as not planned, or it would ask about that one in its turn.
 func (r *Reconciler) dropBehind(ctx context.Context, t *v1alpha1.Task) error {
-	if t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonDependencyDropped {
+	if t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonDependencyDropped && !asksAboutPart(t) {
 		return nil
@@ -279,3 +296,3 @@ func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *depende
 func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
-	d.why, d.closed, d.done = "", "", d.merged
+	d.why, d.closed, d.open, d.done = "", "", false, d.merged
 	if d.merged.After(d.reverted) {
@@ -287,2 +304,3 @@ func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error
 	}
+	d.open = !st.Closed && !st.Gone && !st.Moved
 	closed := st.Closed && (d.reverted.IsZero() || st.ClosedAt.After(d.reverted))
--- a/internal/factory/reconciler/outcome.go
+++ b/internal/factory/reconciler/outcome.go
@@ -458,5 +458,6 @@ func endedAt(t *v1alpha1.Task) *metav1.Time {
 // opened or not (R32): accepted when every part merged with no human commit; merged_human when any
-// did with one; otherwise the first other outcome by part index. A part reads as the parent's own
-// outcome when it was never opened or the family ended before its own end; as reverted when the
-// parent recorded it so, whatever its task first ended as; else as its task's first end.
+// did with one, or a person finished a part; otherwise the first other outcome by part index. A part
+// reads as the parent's own outcome when it was never opened, the family ended before its own end, or
+// went on without it; as reverted when the parent recorded it so, whatever its task first ended as;
+// else as its task's first end.
 func familyOutcome(p *v1alpha1.Task, newest map[int32]*v1alpha1.Task) string {
@@ -476,2 +477,3 @@ func familyOutcome(p *v1alpha1.Task, newest map[int32]*v1alpha1.Task) string {
 			o = "reverted"
+		case sp.Children[i].Without:
 		case n != nil && n.Status.Outcome != "":
@@ -481,2 +483,5 @@ func familyOutcome(p *v1alpha1.Task, newest map[int32]*v1alpha1.Task) string {
 		}
+		if o != "accepted" && i >= 0 && newest[k] != nil && sp.Children[i].Outcome == ChildLanded { // a person finished it
+			o = "merged_human"
+		}
 		switch {
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -943,10 +943,8 @@ func (r *Reconciler) stop(ctx context.Context, cfg *config.Config, t *v1alpha1.T
 	r.leaveSplit(ctx, t, splitExit)
-	if sp := t.Status.Split; t.Status.Phase == v1alpha1.PhaseSplit && sp != nil { // its open parts stop with it (SL12)
-		newest, _, err := r.family(ctx, t)
-		if err != nil {
-			return err
-		}
-		if err := r.stopOpenParts(ctx, sp, newest); err != nil {
-			return err
-		}
+	parts := StopFamilyDropped
+	if why == StopDiscarded && asksAboutPart(t) { // the drop its question offers takes them too
+		parts = "discard"
+	}
+	if err := r.stopOpenParts(ctx, t, parts); err != nil {
+		return err
 	}
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -67,3 +67,3 @@ const (
 	SplitIgnored    = "ignored"
-	// StopFamilyDropped is the stop annotation of a part stopped because its family ended Closed.
+	// StopFamilyDropped is the stop annotation of a part stopped because its family ended.
 	StopFamilyDropped = "family_dropped"
@@ -131,4 +131,5 @@ type SplitDecisionAnnotation struct {
 // proposed split waits for POST /v1/tasks/{task}/splits or /factory split, read before
-// /factory retry. An approved parent, escalated on its family's budget, never runs an implementer:
-// only its expiry ends it. done is false when escalated goes on as for any task.
+// /factory retry. An approved parent never runs an implementer: one that asks about a lost part waits
+// for its answer (partAnswer), and only the expiry ends one escalated on its family's budget. done is
+// false when escalated goes on as for any task.
 func (r *Reconciler) escalatedSplit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
@@ -138,2 +139,4 @@ func (r *Reconciler) escalatedSplit(ctx context.Context, cfg *config.Config, t *
 		return false, nil
+	case asksAboutPart(t):
+		return true, r.partAnswer(ctx, cfg, t)
 	case sp.State == SplitApproved:
@@ -159,2 +162,93 @@ func (r *Reconciler) escalatedSplit(ctx context.Context, cfg *config.Config, t *
 
+// asksAboutPart reports the parent of an approved split that waits for a person's word on a part it lost.
+func asksAboutPart(t *v1alpha1.Task) bool {
+	return splitApproved(t) && t.Status.Phase == v1alpha1.PhaseEscalated && t.Status.Reason == ReasonChildDropped
+}
+
+// askAboutPart asks the maintainers what becomes of t's split once part c is dropped, missing or reverted (WS4
+// to WS6): go on without it, or drop the task. Until then nothing is closed, no other part opens, and the
+// open ones go on.
+func (r *Reconciler) askAboutPart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c *v1alpha1.SplitChild, why string) error {
+	if err := r.losePart(ctx, t, c, why); err != nil {
+		return err
+	}
+	r.to(t, v1alpha1.PhaseEscalated, ReasonChildDropped)
+	narrateLater(t, narrate.DependencyLost(t, r.repo(cfg, t).Maintainers, cfg.RoomsURL))
+	r.outcome(ctx, cfg, t)
+	return nil
+}
+
+// losePart records why part c is lost, on it and as what t asks about.
+func (r *Reconciler) losePart(ctx context.Context, t *v1alpha1.Task, c *v1alpha1.SplitChild, why string) error {
+	behind, err := r.behind(ctx, t)
+	if err != nil {
+		return err
+	}
+	c.Outcome = ChildDropped
+	if why == v1alpha1.WaitReverted {
+		c.Outcome = ChildReverted
+	}
+	t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: int32(c.Issue), Why: why, Behind: int32(len(behind))} //nolint:gosec // an issue number, and tasks of one namespace
+	return nil
+}
+
+// partAnswer is the wait of a parent that asks about a part. A maintainer's retry goes on without it, read
+// before GitHub is; the question goes away once the part runs again, is open again or is done after all; else
+// the expiry ends the task.
+func (r *Reconciler) partAnswer(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
+	on, err := r.startedAnyway(ctx, cfg, t)
+	if err != nil {
+		return err
+	}
+	if !on {
+		if on, err = r.partReturn(ctx, t); err != nil { // no answer: the question stays, and its clock runs
+			r.log().Warn("lost part unreadable", "task.id", t.Name, "err", err)
+		}
+	}
+	if !on {
+		return r.expireEscalation(ctx, cfg, t)
+	}
+	t.Status.NextTrigger = "" // the parent runs nothing itself
+	r.to(t, v1alpha1.PhaseSplit, "")
+	return nil
+}
+
+// partReturn reads again the part t asks about, and reports whether the question went away by itself.
+func (r *Reconciler) partReturn(ctx context.Context, t *v1alpha1.Task) (bool, error) {
+	c := askedPart(t)
+	if c == nil {
+		return true, nil
+	}
+	newest, _, err := r.family(ctx, t)
+	if err != nil {
+		return false, err
+	}
+	if n := newest[c.Index]; n == nil || over(n) {
+		deps, err := r.dependencies(ctx, t.Spec.Repository, []int{c.Issue})
+		if err != nil {
+			return false, err
+		}
+		if d := deps[0]; d.why != "" && !d.open {
+			return false, r.losePart(ctx, t, c, d.why)
+		}
+	}
+	c.Outcome, t.Status.WaitsFor = "", nil
+	return true, nil
+}
+
+// askedPart is the part t asks about, nil for none.
+func askedPart(t *v1alpha1.Task) *v1alpha1.SplitChild {
+	for i := range t.Status.Split.Children {
+		if c := &t.Status.Split.Children[i]; t.Status.WaitsFor != nil && c.Issue == int(t.Status.WaitsFor.Issue) {
+			return c
+		}
+	}
+	return nil
+}
+
+// over reports a part's task that runs nothing more unless a person asks it to.
+func over(n *v1alpha1.Task) bool {
+	return v1alpha1.TerminalPhase(n.Status.Phase) || n.Status.Phase == v1alpha1.PhaseEscalated
+}
+
 func (r *Reconciler) splitDecisionAnnotation(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (string, forge.Comment, bool, error) {
@@ -513,3 +607,3 @@ func (r *Reconciler) inherit(ctx context.Context, cfg *config.Config, t *v1alpha
 	}
-	if p.Status.Phase != v1alpha1.PhaseSplit || p.Spec.Split == nil || p.Status.Split == nil {
+	if p.Status.Phase != v1alpha1.PhaseSplit && !asksAboutPart(&p) || p.Spec.Split == nil || p.Status.Split == nil {
 		return "parent_not_split", nil
@@ -547,6 +641,6 @@ func (r *Reconciler) inherit(ctx context.Context, cfg *config.Config, t *v1alpha
 // splitting is the parent's wait in Split (SL7, SL12, SR13, phase H3): it records each part's
-// outcome from its newest generation, ends the family on a revert or a drop, opens the next
-// eligible part(s) (at most 2 when parallel == 2, disjoint files, valid checks, and no dependency
-// between them; 1 otherwise or after outside_declared_files serialises the family), and closes the
-// parent when every part lands.
+// outcome from its newest generation and its issue, asks about one that was dropped or reverted,
+// opens the next eligible part(s) (at most 2 when parallel == 2, disjoint files, valid checks, and
+// no dependency between them; 1 otherwise or after outside_declared_files serialises the family),
+// and closes the parent when every part landed, or was left out.
 func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
@@ -570,8 +664,4 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 			c.Task = n.Name
-			if n.Status.Phase == v1alpha1.PhaseReverted {
-				c.Outcome = ChildReverted
-				return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseClosed, ReasonChildDropped)
-			}
 		}
-		if c.Outcome == ChildLanded {
+		if c.Without || c.Outcome == ChildLanded && (n == nil || n.Status.Phase != v1alpha1.PhaseReverted) {
 			landedByIdx[int(c.Index)] = true
@@ -587,3 +677,3 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonBudgetFamily)
-		case v1alpha1.TerminalPhase(n.Status.Phase) || n.Status.Phase == v1alpha1.PhaseEscalated:
+		case over(n):
 			if n.Status.Phase == v1alpha1.PhaseEscalated && n.Status.Reason == ReasonOutsideDeclaredFiles {
@@ -591,3 +681,3 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 			}
-			iss, err := r.gh(ctx).Issue(ctx, c.Issue)
+			deps, err := r.readDependencies(ctx, t.Spec.Repository, []int{c.Issue})
 			if err != nil {
@@ -595,5 +685,8 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 			}
-			if iss.State == "CLOSED" {
-				c.Outcome = ChildDropped
-				return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseClosed, ReasonChildDropped)
+			if err := r.settlePart(ctx, cfg, t, c, deps[0]); err != nil || asksAboutPart(t) {
+				return err
+			}
+			if c.Outcome == ChildLanded { // a person finished it
+				landedByIdx[int(c.Index)] = true
+				continue
 			}
@@ -608,2 +701,8 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 	if len(landedByIdx) == int(sp.Of) {
+		if back, err := r.takenBack(ctx, cfg, t); back || err != nil {
+			return err
+		}
+		if !slices.ContainsFunc(sp.Children, func(c v1alpha1.SplitChild) bool { return c.Outcome == ChildLanded }) {
+			return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseClosed, ReasonChildDropped) // it went on without every part
+		}
 		if err := r.gh(ctx).CloseIssue(ctx, t.Spec.Issue); err != nil {
@@ -639,3 +738,3 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 	runReserve := runMicroUSD(triage.BudgetFor(cfg, t.Spec.Split.ChildTier))
-	for len(openChildren) < limit {
+	for looked := false; len(openChildren) < limit; looked = true {
 		var nextIdx int32
@@ -683,2 +782,7 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 		}
+		if !looked {
+			if back, err := r.takenBack(ctx, cfg, t); back || err != nil {
+				return err
+			}
+		}
 		if err := r.openChild(ctx, cfg, t, nextIdx); err != nil {
@@ -692,14 +796,56 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 
-// endFamily ends the parent (SL12, SR14): one comment listing the parts and their pull requests,
-// each part counted once, the tier unscored.
-func (r *Reconciler) endFamily(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, newest map[int32]*v1alpha1.Task, phase, reason string) error {
-	sp := t.Status.Split
-	if phase == v1alpha1.PhaseClosed { // a part still running must not outlive its family (SL12)
-		if err := r.stopOpenParts(ctx, sp, newest); err != nil {
+// settlePart records what became of part c from its issue's work d: landed once that is done, whoever did it;
+// open again while its issue is; else t asks about it.
+func (r *Reconciler) settlePart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c *v1alpha1.SplitChild, d dependency) error {
+	switch {
+	case d.why == "":
+		if err := r.sayClosed(ctx, t, d); err != nil {
 			return err
 		}
+		c.Outcome = ChildLanded
+	case d.open:
+		c.Outcome = ""
+	default:
+		return r.askAboutPart(ctx, cfg, t, c, d.why)
+	}
+	return nil
+}
+
+// takenBack reports whether a landed part was reverted, so that t waits for it or asks about it. It is read
+// before the split takes its next step: no task records a revert that a person made with GitHub's button.
+func (r *Reconciler) takenBack(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	var landed []*v1alpha1.SplitChild
+	var issues []int
+	for i := range t.Status.Split.Children {
+		if c := &t.Status.Split.Children[i]; c.Outcome == ChildLanded {
+			landed, issues = append(landed, c), append(issues, c.Issue)
+		}
+	}
+	if len(issues) == 0 {
+		return false, nil
+	}
+	deps, err := r.readDependencies(ctx, t.Spec.Repository, issues)
+	if err == nil {
+		err = r.readReverts(ctx, t.Spec.Repository, deps)
+	}
+	if err != nil {
+		return false, err
+	}
+	for i, d := range deps {
+		if d.why == v1alpha1.WaitReverted {
+			return true, r.settlePart(ctx, cfg, t, landed[i], d)
+		}
 	}
+	return false, nil
+}
+
+// endFamily ends the parent (SL12, SR14): one comment listing the parts and their pull requests,
+// each part counted once, the tier unscored.
+func (r *Reconciler) endFamily(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, newest map[int32]*v1alpha1.Task, phase, reason string) error {
 	var parts []narrate.Part
-	for _, c := range sp.Children {
+	for _, c := range t.Status.Split.Children {
 		p := narrate.Part{Index: c.Index, Issue: c.Issue, Outcome: c.Outcome}
+		if c.Without {
+			p.Outcome += ", the split went on without it"
+		}
 		if n := newest[c.Index]; n != nil && n.Status.PullRequest != nil {
@@ -721,7 +867,15 @@ func merged(n *v1alpha1.Task) bool {
 
-// stopOpenParts annotates the stop on every part whose newest generation has not ended, so a
-// running part never merges on a tree without the part before it; each is recorded dropped.
-func (r *Reconciler) stopOpenParts(ctx context.Context, sp *v1alpha1.SplitStatus, newest map[int32]*v1alpha1.Task) error {
-	for i := range sp.Children {
-		c := &sp.Children[i]
+// stopOpenParts annotates the stop value on every part of t's split whose newest generation has not
+// ended, so none outlives its family (SL12); each is recorded dropped. It does so while t waits for
+// its parts, or asks about one.
+func (r *Reconciler) stopOpenParts(ctx context.Context, t *v1alpha1.Task, value string) error {
+	if t.Status.Split == nil || t.Status.Phase != v1alpha1.PhaseSplit && !asksAboutPart(t) {
+		return nil
+	}
+	newest, _, err := r.family(ctx, t)
+	if err != nil {
+		return err
+	}
+	for i := range t.Status.Split.Children {
+		c := &t.Status.Split.Children[i]
 		n := newest[c.Index]
@@ -730,3 +884,3 @@ func (r *Reconciler) stopOpenParts(ctx context.Context, sp *v1alpha1.SplitStatus
 		}
-		if err := r.askStop(ctx, n, StopFamilyDropped); err != nil {
+		if err := r.askStop(ctx, n, value); err != nil {
 			return err
@@ -754,4 +908,4 @@ func (r *Reconciler) countFamily(ctx context.Context, t *v1alpha1.Task) {
 // tellParent is SP6: a part reverted after its parent closed, or while it waits Escalated on its
-// family's budget, comments on the parent issue, once. While the parent is in Split, its own pass
-// ends the family on the revert (SL12). It is best effort: GitHub's revert is not idempotent, so a
+// family's budget or on another part, comments on the parent issue, once. While the parent is in
+// Split, its own pass asks about the revert. It is best effort: GitHub's revert is not idempotent, so a
 // failure here must never fail the revert that already opened its pull request.
@@ -771,3 +925,3 @@ func (r *Reconciler) tellParent(ctx context.Context, t *v1alpha1.Task, revert in
 		case p.Status.Phase == v1alpha1.PhaseEscalated && p.Status.Split != nil && p.Status.Split.State == SplitApproved:
-			// Waiting on budget-family: the part no longer stands, so the parent's expiry must not count it landed.
+			// The part no longer stands, so the parent's expiry must not count it landed.
 			for i := range p.Status.Split.Children {
--- a/internal/factory/reconciler/watch.go
+++ b/internal/factory/reconciler/watch.go
@@ -661,2 +661,5 @@ func (r *Reconciler) expireEscalation(ctx context.Context, cfg *config.Config, t
 	r.leaveSplit(ctx, t, SplitExpired)
+	if err := r.stopOpenParts(ctx, t, StopFamilyDropped); err != nil {
+		return err
+	}
 	return r.end(ctx, cfg, t, v1alpha1.PhaseStopped, "escalation_expired")
````

- [ ] **Step 5: Word it for a part**

````diff
--- a/internal/chat/slack/acts.go
+++ b/internal/chat/slack/acts.go
@@ -31,2 +31,3 @@ const (
 	actStartAnywayPrompt  = "<@%s>: start task #%d without waiting for #%d or any other issue?"
+	actGoOnWithoutPrompt  = "<@%s>: go on with task #%d without #%d?"
 
@@ -121,4 +122,5 @@ func parseActValue(v string) (action, room string, ok bool) {
 // actLineBlocks attaches modal and action buttons to thread lines: Answer (modal trigger, D10) on
-// needs_author waits when answer is enabled, Start anyway (a retry) on a dropped dependency's when retry is
-// enabled, Stop on waiting-for-human lines when stop is enabled, and Retry on escalated end lines when retry is enabled, with Run again deeper where a step is offered.
+// needs_author waits when answer is enabled, Start anyway (a retry) on waits about a lost issue when
+// retry is enabled, Stop on waiting-for-human lines when stop is enabled, and Retry on escalated end
+// lines when retry is enabled, with Run again deeper where a step is offered.
 func actLineBlocks(e webhook.Event, ch Channel, line string, sums ...summary.Summary) json.RawMessage {
@@ -144,3 +146,3 @@ func actLineBlocksWith(e webhook.Event, actsOn func(string) bool, line string, s
 		}
-		if webhook.Clip("reason", e.Reason) == reasonDependencyDropped && actsOn(actRetry) {
+		if asksAboutLost(webhook.Clip("reason", e.Reason)) && actsOn(actRetry) {
 			buttons = append(buttons, slackButton{
@@ -253,3 +255,7 @@ func (a *App) actConfirm(ctx context.Context, th Thread, action, room, user stri
 		case w != nil && issue > 0:
-			confirmLabel, text = actStartAnywayLabel, fmt.Sprintf(actStartAnywayPrompt, user, issue, w.Issue)
+			prompt := actStartAnywayPrompt
+			if sum.Status.ReasonCode == reasonChildDropped {
+				prompt = actGoOnWithoutPrompt
+			}
+			confirmLabel, text = actStartAnywayLabel, fmt.Sprintf(prompt, user, issue, w.Issue)
 		case issue > 0:
--- a/internal/chat/slack/answer.go
+++ b/internal/chat/slack/answer.go
@@ -25,4 +25,10 @@ const (
 
-// reasonDependencyDropped is the wait of a task whose dependency was dropped: start it anyway, or drop it.
-const reasonDependencyDropped = "dependency_dropped"
+// reasonChildDropped is the wait of a split about a part it lost.
+const reasonChildDropped = "child_dropped"
+
+// asksAboutLost reports a wait about a lost issue, one the task waited for or a part of its split: a retry goes
+// on without it, or the task is dropped.
+func asksAboutLost(reason string) bool {
+	return reason == "dependency_dropped" || reason == reasonChildDropped
+}
 
@@ -40,5 +46,6 @@ func waitingLine(e webhook.Event, sum summary.Summary, th Thread, roomsURL, stop
 	url := strings.TrimSuffix(roomsURL, "/") + "/r/" + e.Room
-	if w := sum.Status.WaitsFor; w != nil && reason == reasonDependencyDropped {
-		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; this task was waiting for it" + summary.BehindWords(&w.WaitsForFact) + ". " +
-			"Start it anyway (`/factory retry` on the issue), or drop " + summary.DropWords(&w.WaitsForFact) + " on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
+	if w := sum.Status.WaitsFor; w != nil && asksAboutLost(reason) {
+		lost, retry := summary.AskWords(reason, &w.WaitsForFact)
+		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; " + lost + ". " + strings.ToUpper(retry[:1]) + retry[1:] +
+			" (`/factory retry` on the issue), or drop " + summary.DropWords(&w.WaitsForFact) + " on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
 	}
--- a/internal/chat/slack/endline.go
+++ b/internal/chat/slack/endline.go
@@ -83,3 +83,3 @@ func needsYouDefault(e webhook.Event, sum summary.Summary, stop string) string {
 		return stop
-	case reason == "needs_author" || reason == "split_proposed" || reason == reasonDependencyDropped || hasOpenQuestion(sum):
+	case reason == "needs_author" || reason == "split_proposed" || asksAboutLost(reason) || hasOpenQuestion(sum):
 		return stop
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -421,3 +421,4 @@ func NeedsAuthor(t *v1alpha1.Task, question, assumption string, maintainers []st
 // DependencyLost asks the maintainers what becomes of a task whose dependency (status.waitsFor) was dropped
-// or cannot be found: start it anyway, or drop it. A second question about the same issue is posted again.
+// or cannot be found, or of a split that lost a part (reason child_dropped): go on without that issue, or drop
+// the task. A second question about the same issue is posted again.
 func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Event {
@@ -428,3 +429,3 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 	}
-	closed := "this issue is"
+	lost, closed := fmt.Sprintf("Agent factory task `%s` was waiting for it", t.Name), "this issue is"
 	if w.Behind > 0 {
@@ -432,6 +433,10 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 	}
-	body := fmt.Sprintf("%s. Agent factory task `%s` was waiting for it%s.\n\n**To start it anyway**, a maintainer comments `/factory retry`. "+
-		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", summ.LostWords(w.Fact()), t.Name, summ.BehindWords(w.Fact()),
-		summ.DropWords(w.Fact()), strings.TrimSuffix(roomsURL, "/"), t.Name, closed)
-	if w.Why == v1alpha1.WaitDropped {
+	if t.Status.Reason == "child_dropped" {
+		lost, closed = fmt.Sprintf("It was a part of agent factory task `%s`", t.Name), "its open parts stop too, and their issues and this one are"
+	}
+	_, retry := summ.AskWords(t.Status.Reason, w.Fact())
+	body := fmt.Sprintf("%s. %s%s.\n\n**To %s**, a maintainer comments `/factory retry`. "+
+		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", summ.LostWords(w.Fact()), lost, summ.BehindWords(w.Fact()),
+		retry, summ.DropWords(w.Fact()), strings.TrimSuffix(roomsURL, "/"), t.Name, closed)
+	if w.Why != v1alpha1.WaitMissing {
 		body += fmt.Sprintf(" If #%d is reopened, or closed as completed after all, the question goes away by itself.", w.Issue)
@@ -781,3 +786,4 @@ func RemindedSince(t *v1alpha1.Task) (time.Time, bool) {
 // so after the rounds ran out it says what the retry buys. A task that waited for an issue,
-// or asked about one (status.waitsFor), starts without it.
+// or asked about one (status.waitsFor), starts without it and every other issue it names, and a split goes on
+// without a lost part.
 func Retrying(t *v1alpha1.Task, by, after string) Event {
@@ -788,4 +794,8 @@ func Retrying(t *v1alpha1.Task, by, after string) Event {
 	}
-	if w := t.Status.WaitsFor; w != nil && (after == "waiting_dependency" || after == "dependency_dropped") {
+	switch w := t.Status.WaitsFor; {
+	case w == nil:
+	case after == "waiting_dependency", after == "dependency_dropped":
 		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for #%d or any other issue, as @%s asked.", t.Name, w.Issue, by)
+	case after == "child_dropped":
+		body = fmt.Sprintf("Agent factory task `%s` goes on without #%d, as @%s asked.", t.Name, w.Issue, by)
 	}
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -54,4 +54,4 @@ var table = map[string]Words{
 	"checks_truncated":            {Short: "the pull request's check rollup was tru…", Long: "the pull request's check rollup was truncated, so not every check could be read", Next: ""},
-	"child_dropped":               {Short: "a part was dropped", Long: "a part of the split was closed without merging, or its merge was reverted", Next: ""},
-	"children_merged":             {Short: "every part merged", Long: "every part of the split merged", Next: ""},
+	"child_dropped":               {Short: "a part was dropped", Long: "a part of the split was dropped, or its merge was reverted", Next: "a maintainer goes on without it (`/factory retry`), or drops the task from its room"},
+	"children_merged":             {Short: "its parts merged", Long: "the split's parts merged", Next: ""},
 	"ci_cancelled":                {Short: "a check was cancelled", Long: "a required check was cancelled and re-running it did not settle it", Next: "re-run the cancelled check on the pull request in GitHub"},
@@ -113,3 +113,3 @@ var table = map[string]Words{
 	"escalation_expired":            {Short: "it waited past the escalation time limi…", Long: "it waited past the escalation time limit for a maintainer", Next: ""},
-	"family_dropped":                {Short: "the split was dropped", Long: "the split's family was dropped because another part was dropped or reverted", Next: ""},
+	"family_dropped":                {Short: "its parent task stopped", Long: "the task it is a part of stopped, and its open parts with it", Next: ""},
 	"file_added_or_deleted":         {Short: "adds, deletes or renames a file", Long: "it changes a file in a way other than editing its content (an add, delete, rename, copy or mode change), which its policy does not allow", Next: ""},
--- a/internal/roomview/card.go
+++ b/internal/roomview/card.go
@@ -870,3 +870,4 @@ func (c *card) actions(s summary.Summary) {
 				if n.WaitsFor != nil {
-					can = append(can, "start it anyway with "+c.command("maku retry "+s.Room),
+					_, retry := summary.AskWords(n.ID, n.WaitsFor)
+					can = append(can, retry+" with "+c.command("maku retry "+s.Room),
 						"drop "+summary.DropWords(n.WaitsFor)+" with "+c.command("maku cancel --discard "+s.Room))
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -361,6 +361,7 @@ func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
 	n.Action = NeedAction{Kind: "retry", Label: "retry the task or close the room", URL: in.URL}
-	if w := LostWords(f.WaitsFor); w != "" { // nothing failed: the issue it waited for is not coming
-		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, "this task was waiting for it"+BehindWords(f.WaitsFor)
-		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to start it anyway, or drops %s from its room", w, n.Issue, DropWords(f.WaitsFor)))
-		n.Action.Label = "start it anyway or drop " + DropWords(f.WaitsFor)
+	if w := LostWords(f.WaitsFor); w != "" { // no run failed: an issue the task needs is lost
+		lost, retry := AskWords(f.Reason, f.WaitsFor)
+		n.WaitsFor, n.Type, n.Deeper, n.Why = f.WaitsFor, TypeBlocked, nil, lost
+		n.What = clipWhat(fmt.Sprintf("%s: a maintainer comments `/factory retry` on issue #%d to %s, or drops %s from its room", w, n.Issue, retry, DropWords(f.WaitsFor)))
+		n.Action.Label = retry + " or drop " + DropWords(f.WaitsFor)
 		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -243,3 +243,4 @@ type Need struct {
 	// WaitsFor marks a recovery need that asks what becomes of a task whose dependency was dropped or is
-	// missing: a retry starts it anyway, a stop with discard drops it. Absent for every other need.
+	// missing, or of a split that lost a part: a retry goes on without that issue, a stop with discard drops
+	// the task. Absent for every other need.
 	WaitsFor *envelope.WaitsForFact `json:"waitsFor,omitempty"`
@@ -314,3 +315,3 @@ type Summary struct {
 		Next       string `json:"next,omitempty"` // what happens or who acts next
-		// WaitsFor is the issue the task waits for before it starts, absent when none holds it back.
+		// WaitsFor is the issue the task waits for before it starts, or the lost part its split asks about.
 		WaitsFor *WaitsFor `json:"waitsFor,omitempty"`
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -496,3 +496,12 @@ func DropWords(w *envelope.WaitsForFact) string {
 
-// LostWords is what became of an issue no wait brings back, "" for one a task still waits for.
+// AskWords are what the task that asks about w lost with it, and what a maintainer's retry does then: a
+// split asks about a part of its own (reason child_dropped), any other task about an issue it waited for.
+func AskWords(reason string, w *envelope.WaitsForFact) (lost, retry string) {
+	if reason == "child_dropped" {
+		return "it was a part of this task" + BehindWords(w), "go on without it"
+	}
+	return "this task was waiting for it" + BehindWords(w), "start it anyway"
+}
+
+// LostWords is what became of the issue a task asks about, "" for one that is open.
 func LostWords(w *envelope.WaitsForFact) string {
@@ -500,2 +509,4 @@ func LostWords(w *envelope.WaitsForFact) string {
 	case w == nil:
+	case w.Why == envelope.WaitReverted:
+		return fmt.Sprintf("#%d was reverted", w.Issue)
 	case w.Why == envelope.WaitDropped:
@@ -567,4 +578,4 @@ func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
 		if w := LostWords(f.WaitsFor); w != "" {
-			return w + "; this task was waiting for it" + BehindWords(f.WaitsFor),
-				"a maintainer comments `/factory retry` to start it anyway, or drops " + DropWords(f.WaitsFor) + " from its room"
+			lost, retry := AskWords(f.Reason, f.WaitsFor)
+			return w + "; " + lost, "a maintainer comments `/factory retry` to " + retry + ", or drops " + DropWords(f.WaitsFor) + " from its room"
 		}
````

- [ ] **Step 6: See the Go tests pass**

```bash
go test ./internal/envelope ./internal/summary ./internal/roomview ./internal/chat/slack ./internal/factory/narrate ./internal/factory/reconciler -run 'StatusLine|Dependency|Part|Family|Split|Outcome|Stop|Escalat|Narration|Wait' -count=1
```

- [ ] **Step 7: Word it on the page**

````diff
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -49,3 +49,3 @@ export function ackText(action: Record<string, unknown>, n?: NeedItem): string {
     case "cancel": return "✓ Drop requested.";
-    case "retry": return n?.waitsFor ? "✓ Start requested — a run starts next." : action.deeper ? "↻ Deeper run requested — it starts next." : "↻ Retry requested — a new run starts next.";
+    case "retry": return n?.waitsFor ? (lostPart(n) ? "✓ Requested — the other parts go on." : "✓ Start requested — a run starts next.") : action.deeper ? "↻ Deeper run requested — it starts next." : "↻ Retry requested — a new run starts next.";
     default: return "✓ Sent.";
@@ -148,2 +148,5 @@ const NEED_TITLE: Record<string, string> = {
 
+// lostPart: a split asks about a part of its own, where any other task asks about an issue it waited for.
+const lostPart = (n: NeedItem) => n.id === "child_dropped";
+
 // recoveryTitle names only what the card offers: Retry unless the task cap holds (F-4), and Run
@@ -327,3 +330,3 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
   } else if (n.kind === "recovery" && n.waitsFor) {
-    // Today's retry and today's stop with discard, named for what they do to a task that never ran.
+    // Today's retry and today's stop with discard, named for what they do without the lost issue.
     const start = actEnabled("retry") && ctx.hands.retry, drop = ctx.hands.drop;
@@ -331,6 +334,7 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     if (start) bar.append(choice(confirmButton("Start anyway", "need-retry", () => start(false), undefined, { tone: "primary" }),
-      `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
+      lostPart(n) ? `The other parts go on without #${n.waitsFor.issue}.` : `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
     const all = 1 + (n.waitsFor.behind ?? 0); // with what waits behind it
     if (drop) bar.append(choice(confirmButton(all > 1 ? `Drop all ${all}` : "Drop this task", "need-drop", drop, undefined, { tone: "destructive" }),
-      all > 1 ? "They stop, and their issues close as not planned." : "It stops, and its issue closes as not planned."));
+      lostPart(n) ? "It stops with its open parts, and their issues close as not planned. What merged stays merged."
+        : all > 1 ? "They stop, and their issues close as not planned." : "It stops, and its issue closes as not planned."));
     if (!performed) bar.append(isGitHubUrl(n.url) ? goLink("Open the issue", n.url!) : where("Only a maintainer starts or drops this task."));
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -40,6 +40,6 @@ const ROLE = /^[a-z][a-z0-9-]{0,23}$/;
 
-// lostWords is what became of an issue no wait brings back, "" for one a task still waits for:
-// internal/summary/waiting.go's LostWords.
+// lostWords is what became of the issue a task asks about, "" for one that is open: internal/summary/waiting.go's LostWords.
 export function lostWords(w?: { issue: number; why: string }): string {
-  return w?.why === "dropped" ? `#${w.issue} was dropped` : w?.why === "missing" ? `Maku can't find #${w.issue} any more` : "";
+  if (w?.why === "missing") return `Maku can't find #${w.issue} any more`;
+  return w?.why === "dropped" || w?.why === "reverted" ? `#${w.issue} was ${w.why}` : "";
 }
````

- [ ] **Step 8: Generate the reasons, see the page's tests pass, and build the bundle**

```bash
go run hack/gen-reasons.go
cd web && npx tsc --noEmit && npx vitest run test/needs.test.ts test/run-status.test.ts && npm run build
```

- [ ] **Step 9: Look at it**

All the new screens exist now. This makes a throwaway page in `web/preview`, photographs it in light, in dark and 390 px wide, and removes it. It needs Chromium for Playwright 1.56.0: `uv run --no-project --with playwright==1.56.0 playwright install chromium` fetches it if it is missing.

```bash
seen="${TMPDIR:-/tmp}/maku-waits"; mkdir -p "$seen"
cat > web/preview/waits.ts <<'TS'
// Throwaway: ?page= waits, reverted, dropped, behind or part is a room, list is the rooms list.
import { applyTheme, initTheme } from "../src/theme";
import { listRooms } from "../src/view";
import { mountPreviewPage } from "./page";

const asked = new URLSearchParams(location.search), page = asked.get("page")!, app = document.getElementById("app")!, theme = initTheme();
applyTheme(asked.has("dark") ? "dark" : "light");
const on = (issue: number, why: string, behind?: number) => ({ issue, why, behind, url: `https://github.com/acme/api/issues/${issue}` });
const next = (again = "") => `nothing to do: it starts once #12 is merged${again}, or closed as completed${again}. To start it anyway, a maintainer comments \`/factory retry\``;
const rooms: Record<string, { waitsFor: object; reason: string; next?: string }> = {
  waits: { waitsFor: on(12, "open"), reason: "#12 comes first, and it is still open", next: next() },
  reverted: { waitsFor: on(12, "reverted"), reason: "#12 comes first, and its change was reverted", next: next(" again") },
  dropped: { waitsFor: on(12, "dropped"), reason: "this task was waiting for it" },
  behind: { waitsFor: on(12, "dropped", 2), reason: "this task was waiting for it, and 2 more wait behind this one" },
  part: { waitsFor: on(501, "reverted"), reason: "it was a part of this task" },
};
const issue = { number: 13, url: "https://github.com/acme/api/issues/13", title: "api: answer 429 with Retry-After when a tenant is over its limit" };
if (page === "list") {
  const row = (n: number, title: string, text: string, more = {}) => ({ id: `task${n}`, owner: "system:factory", driver: "system:factory", dataClass: "internal", phase: "Active",
    repository: "acme/api", issue: n, title, task: "Triaged", lastEventAt: new Date().toISOString(), status: { kind: "waiting", icon: "⏳", text }, ...more });
  const rows = [row(13, issue.title, "Waits for #12"), row(19, "web: show the limit on the usage page", "Waits for #18: its change was reverted"),
    row(23, "api: count requests per key", "Escalated — #22 was dropped", { task: "Escalated", needsYou: 1, need: { kind: "recovery", type: "blocked", waitsFor: on(22, "dropped") } })];
  void listRooms(app, (async (url: string) => url.startsWith("/api/rooms") ? new Response(JSON.stringify(rows)) : new Response("{}", { status: 404 })) as never, {}, theme);
} else {
  const r = rooms[page], asks = !r.next;
  const need = { kind: "recovery", type: "blocked", act: "retry", id: page === "part" ? "child_dropped" : "dependency_dropped", what: "a maintainer comments `/factory retry`", url: issue.url, why: r.reason, waitsFor: r.waitsFor };
  const status = { phase: asks ? "Escalated" : "Triaged", state: asks ? "waiting_for_human" : "queued", run: null, pr: null, lastVerdict: null, repository: "acme/api", issue, next: "a maintainer decides", ...r,
    budget: { usedTokens: 0, limitTokens: 3_000_000 }, spend: { usedMicroUSD: 0, limitMicroUSD: 5_100_000 } };
  const shown = mountPreviewPage(app, { theme, count: 0, sessionOpen: false, sessionLabel: "Session · the factory drives · no run", nothingSent: "Offline preview: nothing was sent.",
    summary: { room: "chld2222", status, needsYou: asks ? [need] : [], actions: [], notes: { items: [] }, flow: { plan: ["implementer"], nodes: [], ghosts: asks ? [] : ["implementer"] } },
    snap: { roomId: "chld2222", phase: "Active", driver: "system:factory", you: { principal: "human:1", role: "owner", approver: true, webUI: true }, queue: [], approvals: [] } } as never);
  shown.setStatus("connected");
  shown.settle();
}
TS
cat > "$seen/look.py" <<'PY'
import sys
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch()
    for name, width, height, target in [("light", 1280, 900, 40), ("dark", 1280, 900, 40), ("phone", 390, 844, 44)]:
        page = browser.new_page(viewport={"width": width, "height": height})
        for what, acts in {"waits": 2, "reverted": 2, "dropped": 3, "behind": 3, "part": 3, "list": 0}.items():
            page.goto(f"http://127.0.0.1:4198/preview/waits.html?page={what}" + ("&dark" if name == "dark" else ""))
            page.wait_for_timeout(500)
            assert not page.evaluate("document.documentElement.scrollWidth > innerWidth"), f"{what}, {name}: scrolls sideways"
            tall = [b.bounding_box()["height"] for b in page.locator("[data-act=start_anyway], [data-act=stop_task], [data-act=need-retry], [data-act=need-drop]").all() if b.is_visible()]
            assert len(tall) == acts and min(tall, default=target) >= target, f"{what}, {name}: the buttons are {tall} px tall"
            page.screenshot(path=f"{sys.argv[1]}/{what}-{name}.png")
    browser.close()
PY
(cd web
sed 's#preview/full.js#preview/waits.js#' preview/full.html > preview/waits.html
npx esbuild preview/waits.ts --bundle --format=esm --target=es2022 --outdir=preview --log-level=warning
PORT=4198 node preview/serve.mjs >/dev/null & trap "kill $!" EXIT
sleep 1
uv run --quiet --no-project --with playwright==1.56.0 python "$seen/look.py" "$seen") && rm web/preview/waits.*
```

Expected: no output. It fails when a page scrolls sideways, or when a button is too small for a thumb. Then open the images in the `maku-waits` folder of your temporary directory:

- `waits-phone.png`: "Waits for #12 ↗", then one bold sentence with no command in it, and **Start anyway** beside **Stop**, as tall
- `reverted-phone.png`: the arrow is on the line of its last word
- `dropped-light.png`: one blue button, and **Drop this task** in pink with no fill; "Up to $5.10, what this task has left."; no **Outcome** card below
- `behind-phone.png`: **Drop all 3**, and both buttons on the first screen
- `part-dark.png`: "#501 was reverted", "It was a part of this task."
- `list-phone.png`: #13 under **Waiting** with "Waits for #12", and #23 under **Needs you** with **Decide**

- [ ] **Step 10: Correct the pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -1082,4 +1082,4 @@ On workflows whose `loops` row configures `split` (and where `meter.prices` plus
 - **Approval and billing:** `/factory split` (or **Split** in the room or Slack, or `maku split accept`) from a maintainer with `write` approves the plan and charges every part to that approver (re-labelling a part later charges the re-labeller; `/factory retry` declines the split and runs the whole task at the parent's cap).
-- **One part at a time, or two:** the parent enters `Split` and opens `Part k of N of #p` (`factory/child-of:#p`, sub-issue, `pair` at `childTier` without a scoper) after part `k-1` reaches `Done`. With `split.parallel: 2` on the workflow's `loops` row, two parts run at once when their declared files do not overlap, each names at least one check, and neither depends on the other. A part that changes a file outside its declared files escalates `outside_declared_files`, and the family goes back to one part at a time (`status.split.serialised`).
+- **One part at a time, or two:** the parent enters `Split` and opens `Part k of N of #p` (`factory/child-of:#p`, sub-issue, `pair` at `childTier` without a scoper) once part `k-1` is done. With `split.parallel: 2` on the workflow's `loops` row, two parts run at once when their declared files do not overlap, each names at least one check, and neither depends on the other. A part that changes a file outside its declared files escalates `outside_declared_files`, and the family goes back to one part at a time (`status.split.serialised`).
 - **One tree on every surface:** the parent's parts show as lanes on the room's rail, a table in the issue's status comment, one line in Slack and the card `maku status` prints: each part's state, cost and what it waits on. Part PRs that write `Fixes/Closes/Resolves #<parent>` hand off to a human as `closes_parent`.
-- **Family budget and completion:** `spec.split.familyMicroUSD` bounds the parent plus all parts (`min(childTier.taskUSD, remaining)`); running out escalates `budget-family`. Merging the last part closes the parent `Done` (`children_merged`); closing a part unmerged or reverting a part ends the parent `Closed` (`child_dropped`) and stops remaining active parts (`family_dropped`). `factory/stop` on the parent stops the parent and all open parts.
+- **Family budget and completion:** `spec.split.familyMicroUSD` bounds the parent plus all parts (`min(childTier.taskUSD, remaining)`); running out escalates `budget-family`. A part is done once its pull request merged or a person closed its issue as completed; the last one closes the parent `Done` (`children_merged`). A part that is dropped, or whose merge is reverted, escalates the parent (`child_dropped`): a maintainer goes on without it (`/factory retry`) or drops the task, and nothing is closed until then. `factory/stop` on the parent stops the parent and all open parts, and so do its expiry and its discard (`family_dropped`, or `discarded` when it is dropped from that question).
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -620,3 +620,3 @@ keeps only the notes after `seq` N; pass back the number of the previous answer'
 | `room`, `url` | The room id and its page |
-| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, `why`: `open`, `reverted`, `dropped` or `missing`, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
+| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, or the lost part its split asks about, `why`: `open`, `reverted`, `dropped` or `missing`, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
 | `runs` | The task's run history, oldest first, at most 20, from the factory's latest facts: `id`, `role`, `trigger?`, `startedAt?`, `endedAt?`, `outcome?` (`succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`; absent while the run goes on), `verdict?` (at most 32 bytes), `microUSD?` (the run's dollars). Absent when the task has none. Kept in a sealed room, like `status.spend`: they are facts, not needs |
@@ -863,3 +863,3 @@ off, it is a `404`, and `inbox` lists the caller's own tasks instead.
 | `scope?` | Effective scope (`mine` or `team`) |
-| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`; a retry starts it anyway, a stop with `discard` drops it and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
+| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`, or about a split whose part was, or was `reverted`; a retry goes on without that issue, a stop with `discard` drops the task and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
 | `teamItems?` | Present when `scope=team` and non-empty: open actionable teammate needs the caller has standing to unblock (four-eyes approvals, requested PR reviews, proposed splits), each carrying `author?` |
@@ -1957,3 +1957,3 @@ request, deletes `agent/<task>` and closes the issue as not planned: a GitHub Ap
 issue. When the task asks about a dropped issue, a discard also discards the tasks that wait behind it
-(`waitsFor.behind`). The ending's comment goes to the issue only while it exists. Answers `200 {"result"}` in
+(`waitsFor.behind`), and the open parts of a split that lost one. The ending's comment goes to the issue only while it exists. Answers `200 {"result"}` in
 `{cancelled, discarded, not_linked, not_maintainer, not_running, unknown_task}`, `400 bad_json`,
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -211,3 +211,3 @@ next, and prints the refusal's sentence on a refusal (such as `act_not_enabled`
 - `maku retry <task> [--deeper]` — queues a fresh run of an escalated task, or starts a task that waits for another issue without it; with `--deeper`, steps an escalated or no-op task up once on its workflow ladder (within its cap) on the same room, branch and pull request (maintainers with write only).
-- `maku cancel <task> [--discard]` — stops the task now; `--discard` also closes the pull request, deletes the `agent/<task>` branch and closes the issue as not planned. A discard of a task that asks about a dropped issue also discards the tasks that wait behind it.
+- `maku cancel <task> [--discard]` — stops the task now; `--discard` also closes the pull request, deletes the `agent/<task>` branch and closes the issue as not planned. A discard of a task that asks about a dropped issue also discards the tasks that wait behind it, and the open parts of a split that lost one.
 - `maku approve <room>` — approves the pull request's current head with your `gh` login and follows the task to its merge (maintainers with write only).
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -150,3 +150,3 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 | `policy_decision`, `decision_applied` | `callId`, `class`, `decision` (`allow` or `deny`, the bridge's local verdict; a `human` class shows as `approval_requested` instead); or `ref`, `runId`: an approver's decision the bridge answered the harness with | Bridge |
-| `task` | `phase`, `reason?`, `waitsFor?{issue, why, behind?}` (the issue the task waits for, and what became of it: `open`, `reverted`, `dropped` or `missing`; `behind` counts the tasks a discard drops with one that asks), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
+| `task` | `phase`, `reason?`, `waitsFor?{issue, why, behind?}` (the issue the task waits for, or the lost part its split asks about, and what became of it: `open`, `reverted`, `dropped` or `missing`; `behind` counts the tasks a discard drops with one that asks), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
 | `forked_from` | `room`, `seq`, `commit?` (the latest agent commit at or before `seq`: the fork's first `baseRef`, and its PRs' `Forked-from: agent/<room>@<commit>`), `note?` (redacted) | The forker, a human |
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -208,3 +208,3 @@ Exported by `maku-slack` on its ops port (`:9090`). Labels are closed sets only;
 | `maku_factory_profile_recommendations_total` | counter | `class`, `cohort`, `recommended`, `applied` | Resolved tasks offered workflows: the scoper's recommendation (`none` without one, `other` for a name not offered) and whether it was applied (`true` only for the treatment cohort under `evaluation.mode: apply`) |
-| `maku_factory_task_outcomes_total` | counter | `class`, `cohort`, `profile`, `source`, `recommended`, `harness`, `outcome`, `repository` | Ended tasks with a workflow, once each, when their usage has settled: 2× the meter poll period + 30s after the first end (`status.endedAt`), on a requeue. `harness` is bounded to `openhands`, `opencode` or `codex`; an explicit `/factory retry harness=openhands` rescue records the failed OpenCode attempt under its original cohort before counting the rescue attempt under `cohort="rescue"` and `harness="openhands"`. The outcome is the first end's (`status.outcome`): a `Reverted` before the settle neither changes it nor restarts the window. `accepted` (merged, every commit of the pull request bound to a push of the factory's; a commit that cannot be proven the factory's reads as a human's), `merged_human`, `no_op`, `closed`, `stopped`, `rejected`, `reverted`, `failed`. The merged pull request's commits and branch record are read for this alone: a task with no profile and no `status.evaluated` mark (a part's triage writes it when the parent has a profile; the merge never reads the parent) completes as before the evaluation and reads neither. `recommended` is the scoper's recommendation as `profile_recommendations_total` labels it (an offered name, `none`, `other`), so a control task compares with the treatment tasks recommended the same profile. An approved split's family counts once, on the parent, under the parent's triage profile, over every part of the split, opened or not: `accepted` when every part merged with no human commit, `merged_human` when any part had one, else the first other outcome by part index; a part never opened, or not ended when the parent counts, reads as the parent's own outcome, a part the parent recorded reverted as `reverted`. The parent counts once every part's usage has settled too, waiting on the task poll past its own window and no longer than twice the window from its end, after which it counts what it has (a part deleted, or never ended). A read the count needs that fails (the family's) leaves the task unsettled and uncounted; the next pass retries. The parts carry no profile and count nothing of their own |
+| `maku_factory_task_outcomes_total` | counter | `class`, `cohort`, `profile`, `source`, `recommended`, `harness`, `outcome`, `repository` | Ended tasks with a workflow, once each, when their usage has settled: 2× the meter poll period + 30s after the first end (`status.endedAt`), on a requeue. `harness` is bounded to `openhands`, `opencode` or `codex`; an explicit `/factory retry harness=openhands` rescue records the failed OpenCode attempt under its original cohort before counting the rescue attempt under `cohort="rescue"` and `harness="openhands"`. The outcome is the first end's (`status.outcome`): a `Reverted` before the settle neither changes it nor restarts the window. `accepted` (merged, every commit of the pull request bound to a push of the factory's; a commit that cannot be proven the factory's reads as a human's), `merged_human`, `no_op`, `closed`, `stopped`, `rejected`, `reverted`, `failed`. The merged pull request's commits and branch record are read for this alone: a task with no profile and no `status.evaluated` mark (a part's triage writes it when the parent has a profile; the merge never reads the parent) completes as before the evaluation and reads neither. `recommended` is the scoper's recommendation as `profile_recommendations_total` labels it (an offered name, `none`, `other`), so a control task compares with the treatment tasks recommended the same profile. An approved split's family counts once, on the parent, under the parent's triage profile, over every part of the split, opened or not: `accepted` when every part merged with no human commit, `merged_human` when any part had one or was finished by a person, else the first other outcome by part index; a part never opened, not ended when the parent counts, or that the split went on without, reads as the parent's own outcome, a part the parent recorded reverted as `reverted`. The parent counts once every part's usage has settled too, waiting on the task poll past its own window and no longer than twice the window from its end, after which it counts what it has (a part deleted, or never ended). A read the count needs that fails (the family's) leaves the task unsettled and uncounted; the next pass retries. The parts carry no profile and count nothing of their own |
 | `maku_factory_task_usd_total` | counter | `class`, `cohort`, `profile`, `source`, `recommended`, `harness`, `outcome` | USD of those tasks, every attempt summed, counted with the outcome once the usage has settled, so a cost the meter prices after the end is in it; an approved split's family sums the parent's and every part's, every generation, each part's once settled (or as it stands at the bound). Rescued tasks count only their post-rescue spend under `cohort="rescue"` so spend is never double-counted. A task that never ran counts at its end: it has nothing to settle |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -227,2 +227,3 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
 | `dependency_dropped` | An issue the task waited for was closed as not planned or as a duplicate, deleted, or moved to another repository. Next step: `/factory retry` starts the task without it, and discarding the task from its room drops it, with the tasks that wait behind it and never ran. The question goes away by itself when that issue is reopened, or closed as completed after all |
+| `child_dropped` | A part of the split was dropped as above, or its merge was reverted. Next step: `/factory retry` goes on without that part, and discarding the task from its room drops it with its open parts and the tasks that wait behind it. The question goes away by itself when the part's issue is reopened, or closed as completed after all |
 | `run_unschedulable` | The cluster did not admit the run within `caps.maxPendingMinutes` |
@@ -255,7 +256,7 @@ A task ends with one of these:
 |---|---|
-| `Done` | `children_merged` (a split's last part merged), `merged` (by a maintainer), `merged_verified` (auto-merged, main green for `merge.verifyFor`), `merged_unverified` (auto-merged, main's CI gave no result within twice `merge.verifyFor`, a check cancelled or never finished; the comment names the merge commit, and `factory/revert` still reverts it within `merge.revertWindow`), `proposal_ready` (a triager's proposal: label its issue `factory/publish`, read the new issue the factory files, then label that one `factory/ready`), `skill_pr_opened` (the factory opened a `skill: import` or `skill: remove` pull request with no run and no model; a maintainer reviews and merges or closes it) |
+| `Done` | `children_merged` (the parts of a split merged; the comment names one it went on without), `merged` (by a maintainer), `merged_verified` (auto-merged, main green for `merge.verifyFor`), `merged_unverified` (auto-merged, main's CI gave no result within twice `merge.verifyFor`, a check cancelled or never finished; the comment names the merge commit, and `factory/revert` still reverts it within `merge.revertWindow`), `proposal_ready` (a triager's proposal: label its issue `factory/publish`, read the new issue the factory files, then label that one `factory/ready`), `skill_pr_opened` (the factory opened a `skill: import` or `skill: remove` pull request with no run and no model; a maintainer reviews and merges or closes it) |
 | `NoOp` | `no_pr` (the run changed nothing and opened no pull request), `no_action` (the triager found nothing to change). Add detail and re-apply `factory/ready` |
 | `Rejected` | `text_too_long` (over `caps.maxTextBytes`), `daily_task_cap` (`caps.tasksPerDay`), `overlap_active_duplicate` (an enforced exact or scoper-confirmed active outcome match; see [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}})), `skill_not_found` (a `skill: remove` request names a skill absent from the default branch), `skill_removal_branch_exists` (an earlier `maku/skill-remove-<name>` branch still exists; a maintainer deletes it and re-files), `skill_removal_unsupported` (the skill's directory is a symlink or file, holds a submodule or more than 500 files, or GitHub returned a truncated tree; remove it by hand), `skill_removal_off` (no App connection with `contents: write` is wired to open a removal pull request). Fix it and re-apply `factory/ready`; an overlap refusal's citations identify the existing work to reuse or coordinate with |
-| `Closed` | `pr_closed`, `stale`, `child_dropped` (a part's issue closed unmerged, or a part reverted) |
-| `Stopped` | `stopped_by_label`, `stopped_by_annotation`, `superseded`, `kill_switch`, `escalation_expired`, `family_dropped` (a part stopped because another part was dropped or reverted), `cancelled` (its owner or a maintainer cancelled it), `issue_deleted`, `issue_closed` (its issue was closed while it had no pull request) |
+| `Closed` | `pr_closed`, `stale`, `child_dropped` (a split went on without every one of its parts) |
+| `Stopped` | `stopped_by_label`, `stopped_by_annotation`, `superseded`, `kill_switch`, `escalation_expired`, `family_dropped` (a part stopped because its parent task did), `cancelled` (its owner or a maintainer cancelled it), `issue_deleted`, `issue_closed` (its issue was closed while it had no pull request) |
 | `Reverted` | `main_red`, `revert_requested` |
--- a/website/content/docs/reference/slack.md
+++ b/website/content/docs/reference/slack.md
@@ -231,3 +231,3 @@ Chat filings never trust a client-supplied `dataClass`: the broker and factory d
 | `stop`, `stop it`, `how do i stop it`, `cancel` | with `stop` in `intentActions`, a ten-minute confirmation (`@<user>: stop task #<issue>? Its run ends now and the pull request stays open.`) with `Stop the task` and `Cancel`; without it, ``I can't stop a run from here. Apply the `factory/stop` label on the issue, or use Stop on the room page: <link>`` and no broker call |
-| `retry`, `try again` | with `retry` in `intentActions`, a ten-minute confirmation (`@<user>: retry task #<issue>? It runs again from where it stopped.`, or, for a task that waits for another issue or asks about a dropped one, `start task #<issue> without waiting for #<other> or any other issue?`) with `Retry the task` (`Start anyway`) and `Cancel`; without it, ``I can't retry a task from here. Comment `/factory retry` on the issue, or open <link>`` and no broker call |
+| `retry`, `try again` | with `retry` in `intentActions`, a ten-minute confirmation (`@<user>: retry task #<issue>? It runs again from where it stopped.`, or, for a task that waits for another issue or asks about a dropped one, `start task #<issue> without waiting for #<other> or any other issue?`, or, for a split that lost a part, `go on with task #<issue> without #<part>?`) with `Retry the task` (`Start anyway`) and `Cancel`; without it, ``I can't retry a task from here. Comment `/factory retry` on the issue, or open <link>`` and no broker call |
 | `run it again deeper`, `retry deeper`, `retry with careful` | with `retry` in `intentActions`, a ten-minute confirmation naming the target workflow and total ceiling (`@<user>: run task #<issue> again under <workflow>? It may spend up to $<ceiling> in all.`) with `Run again deeper` and `Cancel`; without it, same fallback as `retry` |
@@ -373,3 +373,3 @@ By default, the App posts five transitions (`room.task_triaged`, `room.waiting_f
 - `room.task_triaged` (`changed`): `Started #<issue>. Room: <url>` (after one `task` read for the issue number, or `Started. Room: <url>`), with no mention.
-- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; when an issue the task waited for was dropped (`dependency_dropped`), `<@filer> Needs you: #<issue> was dropped; this task was waiting for it.` with a `Start anyway` button (today's retry, behind the same confirmation) where `retry` is in `intentActions`, and the room link, where the task is dropped, with the tasks that wait behind it; otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
+- `room.waiting_for_human` (`needs_you`): [the card](#the-card) for `forge.push` when `approvals: true`; when the task was bounced with a scoper question (`needs_author`), `<@author> The scoper asks: <question>. Reply to answer. If nothing is done, it stops in 7 days.` (falling back to `Needs you` when no question text is recorded), never an end line; when an issue the task waited for was dropped (`dependency_dropped`), `<@filer> Needs you: #<issue> was dropped; this task was waiting for it.` with a `Start anyway` button (today's retry, behind the same confirmation) where `retry` is in `intentActions`, and the room link, where the task is dropped, with the tasks that wait behind it (a split that lost a part, `child_dropped`, asks the same: `#<part> was reverted; it was a part of this task.`); otherwise `<@filer> Needs you (<reason>)` — carrying the merge gate's decision (`waits for a human: policy <name> is in shadow here`, `waits for a human: touches a protected file`, …) when the task waits on a merge — plus the room link and what happens if nothing is done.
 - `room.pr_opened` (`changed`): `Pull request #<pr> opened: https://github.com/<repo>/pull/<pr>`, the repository from the event or the thread's binding, with no mention.
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -56,3 +56,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
-| `status.waitsFor` | The issue the task waits for: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
+| `status.waitsFor` | The issue the task waits for, or the lost part its split asks about: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
 | `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
@@ -91,3 +91,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 | `status.overlap` | The bounded [outcome-overlap evaluation]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}}): repository-scoped `fingerprint` (64 lowercase hex), `classification`, at most 20 `matches` (Task/run 8-character ids, positive issue/PR numbers, `exact`/`lexical`, phase), at most four checked `sources` (`tasks`, `runs`, `rooms`, `github`), optional deterministic evaluation-run `scoperRun`, `checkedAt` and a note of at most 512 characters. Pending has neither classification nor `checkedAt`; a final classification and its evidence are immutable |
-| `status.split` | `state` (`proposed`, `approved`, `declined`, `superseded`, `expired`, `ignored`), `seq` (the split's handoff), `of`, `approvedBy` (`github:<login>`, every part's payer), `children[]` (`index`, `issue`, `task`, `outcome`: `landed`, `dropped`, `reverted`) and `serialised` (`true` once a part changed a file outside its declared files: the family then runs one part at a time) |
+| `status.split` | `state` (`proposed`, `approved`, `declined`, `superseded`, `expired`, `ignored`), `seq` (the split's handoff), `of`, `approvedBy` (`github:<login>`, every part's payer), `children[]` (`index`, `issue`, `task`, `outcome`: `landed`, `dropped`, `reverted`, and `without`: `true` once a maintainer let the split go on without that part) and `serialised` (`true` once a part changed a file outside its declared files: the family then runs one part at a time) |
 | `status.lastActivity` | The running run's last room event, for stuck detection |
@@ -97,3 +97,3 @@ stop) can follow almost any phase. `Coordinating` is a multi-repository parent's
 |---|---|
-| Annotation `agents.ogenki.io/stop` | Stop this task: `true` by hand, `label` from `factory/stop`, `superseded` by a new `factory/ready`, `family_dropped` on a part whose family ended `Closed`. `maku cancel` and the room's **cancel task** write it too |
+| Annotation `agents.ogenki.io/stop` | Stop this task: `true` by hand, `label` from `factory/stop`, `superseded` by a new `factory/ready`, `family_dropped` on a part whose parent task stopped. `maku cancel` and the room's **cancel task** write it too |
 | Annotation `agents.ogenki.io/revert` | A maintainer's `factory/revert` |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -81,5 +81,11 @@ to 5 parts instead of one change. The task waits with `factory/split-proposed` (
 
-Parts open one at a time, each after the previous one is `Done`. The whole family shares one budget;
-merging the last part completes the parent, and closing a part unmerged ends it. The parts show as
-lanes on the room's rail, a table in the issue's status comment, a Slack line and `maku status`.
+Parts open one at a time, each once the work of the previous one is done: its pull request merged, or
+somebody closed its issue as completed. The whole family shares one budget, and the last part completes
+the parent. The parts show as lanes on the room's rail, a table in the issue's status comment, a Slack
+line and `maku status`.
+
+When a part is closed as not planned or as a duplicate, deleted or moved, or its change is reverted, the
+parent asks what to do, as [a task that waits](#whole-plans) does: go on without that part, or drop the
+task with its open parts. Until you answer nothing is closed, the parts that are open go on, and no other
+part opens.
 
--- a/website/content/docs/use/workflow/when-the-factory-needs-you.md
+++ b/website/content/docs/use/workflow/when-the-factory-needs-you.md
@@ -21,3 +21,3 @@ By the end of this chapter you will know what to do each time a task stops and w
 | [Merge](#hand-off) or [review](#review) | GitHub: review or approve the current head, or `maku approve` | Link to GitHub |
-| [Dropped issue](#dropped-issue): the issue a task waits for will not be done | `/factory retry`, `maku retry`, `maku cancel --discard`, Slack, or the room | **Start anyway**, **Drop this task** |
+| [Dropped issue](#dropped-issue): the issue a task waits for, or a part of its split, will not be done | `/factory retry`, `maku retry`, `maku cancel --discard`, Slack, or the room | **Start anyway**, **Drop this task** |
 | [Failed check](#failed-check) or [recovery](#recovery) | GitHub re-run, `/factory retry [deeper]`, `maku retry`, Slack, or the room | **Retry**, **Run again deeper** |
@@ -88,2 +88,4 @@ assumption and pauses the task (`factory/needs-author`):
   that other issue, or close it as completed, and the question goes away by itself.
+  A split asks the same about a part that was dropped or reverted (`child_dropped`): **Start anyway** goes
+  on without that part, and **Drop this task** also drops the parts that are open. What merged stays merged.
 - **Failed check or recovery** (`budget-task`, `stalled`, `not_met`, a reverted merge): re-run a
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

- [ ] **Step 11: Commit**

```bash
git add api charts config internal web/src web/test website/content/docs
git commit -m "fix(factory): ask about a lost part instead of closing the split"
```

## Task 7: Another repository's issue is refused

`<!-- maku depends-on: acme/lib#12 -->` reads as #12 of this repository today (F6). The start label is now refused once, with a comment, and removed. This repository's own name before the number reads as its issue.

**Files:**
- Modify: `internal/factory/intake/issues.go`, `internal/factory/narrate/narrate.go`
- Pages: `website/content/docs/concepts/factory.md`, `website/content/docs/use/workflow/plans-and-splits.md`, `website/content/docs/use/workflow/when-things-go-wrong.md`
- Test: `internal/factory/intake/depends_test.go`, `internal/factory/narrate/narrate_test.go`

**Interfaces:**
- Consumes: nothing from the other tasks
- Produces:
  - `intake.ParseDependsOn(body, repository string, selfIssue int) (issues []int32, elsewhere string)`: `elsewhere` is the first issue of another repository the line names, `""` when none
  - `narrate.WaitsElsewhere(ref string, at time.Time) narrate.Event`
  - `(p *IssuePoller) answer(ctx context.Context, cfg *config.Config, n int, e narrate.Event) error`: posts a refusal once and removes the label, shared by three refusals

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/intake/depends_test.go
+++ b/internal/factory/intake/depends_test.go
@@ -6,3 +6,7 @@ import (
 	"slices"
+	"strings"
 	"testing"
+
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/forge/forgetest"
 )
@@ -11,5 +15,6 @@ func TestParseDependsOn(t *testing.T) {
 	for name, tc := range map[string]struct {
-		body string
-		self int
-		want []int32
+		body      string
+		self      int
+		want      []int32
+		elsewhere string
 	}{
@@ -40,6 +45,29 @@ func TestParseDependsOn(t *testing.T) {
 		},
+		"this repository, by its name": {
+			body: "<!-- maku depends-on: smana/Cloud-Native-Ref#12, #13 -->",
+			self: 14,
+			want: []int32{12, 13},
+		},
+		"another repository": {
+			body:      "<!-- maku depends-on: #11, acme/lib#12 -->",
+			self:      13,
+			want:      []int32{11},
+			elsewhere: "acme/lib#12",
+		},
+		"another repository, with no owner": {
+			body:      "<!-- maku depends-on: lib#12 -->",
+			self:      13,
+			elsewhere: "lib#12",
+		},
+		"another repository, after four": {
+			body:      "<!-- maku depends-on: #1, #2, #3, #4, acme/lib#5 -->",
+			self:      99,
+			want:      []int32{1, 2, 3, 4},
+			elsewhere: "acme/lib#5",
+		},
 	} {
 		t.Run(name, func(t *testing.T) {
-			if got := ParseDependsOn(tc.body, tc.self); !slices.Equal(got, tc.want) {
-				t.Fatalf("ParseDependsOn() = %v, want %v", got, tc.want)
+			got, elsewhere := ParseDependsOn(tc.body, "Smana/cloud-native-ref", tc.self)
+			if !slices.Equal(got, tc.want) || elsewhere != tc.elsewhere {
+				t.Fatalf("ParseDependsOn() = %v, %q, want %v, %q", got, elsewhere, tc.want, tc.elsewhere)
 			}
@@ -48 +76,28 @@ func TestParseDependsOn(t *testing.T) {
 }
+
+// F6: acme/lib#12 is no issue of this repository. The label is refused once, in words that say what to do,
+// and the same issue without that line starts.
+func TestAnIssueOfAnotherRepositoryIsNotWaitedFor(t *testing.T) {
+	f := forgetest.NewFake()
+	labelled(f, 7, "Smana")
+	f.SetIssue(forge.Issue{Number: 7, Title: "Use the new parser", Body: "docs/a.md is parsed twice.\n\n<!-- maku depends-on: acme/lib#12 -->"})
+	p, c := poller(t, f)
+	for range 2 {
+		if err := p.Poll(t.Context()); err != nil {
+			t.Fatal(err)
+		}
+		f.SetLabeled("factory/ready", forge.Item{Number: 7})
+	}
+	said := f.Comments(7)
+	if len(tasks(t, c)) != 0 || len(f.Removed(7)) != 2 || len(said) != 1 ||
+		!strings.Contains(said[0], "Maku can't wait for `acme/lib#12` yet. Start this issue once that work is done, without that line.") {
+		t.Fatalf("%d tasks, removed %q, said %q", len(tasks(t, c)), f.Removed(7), said)
+	}
+	f.SetIssue(forge.Issue{Number: 7, Title: "Use the new parser", Body: "docs/a.md is parsed twice."})
+	if err := p.Poll(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	if got := tasks(t, c); len(got) != 1 || len(got[0].Spec.DependsOn) != 0 {
+		t.Fatalf("%+v", got)
+	}
+}
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -995,2 +995,3 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"SkillSourceUntrusted":     {SkillSourceUntrusted(7, now), ClassChanged},
+		"WaitsElsewhere":           {WaitsElsewhere("acme/lib#12", now), ClassChanged},
 		"PersonOverBudget":         {PersonOverBudget(7, "github:smana", 5_000_000, now), ClassNeedsYou},
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/intake ./internal/factory/narrate -run 'DependsOn|AnotherRepository|NarrationEvent' -count=1
```

Expected: both builds fail, with `assignment mismatch: 2 variables but ParseDependsOn returns 1 value` and `undefined: WaitsElsewhere`. Called the old way, `ParseDependsOn("<!-- maku depends-on: acme/lib#12 -->", 13)` answers `[12]`.

- [ ] **Step 3: Read the name before the number**

The reference is the issue's own text, so the pattern lets through only a repository's characters, and the comment puts it in a code span.

````diff
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -336,23 +336,22 @@ var (
 	dependsOnMarkerRE = regexp.MustCompile(`(?i)<!--\s*maku\s+depends-on:\s*([^>]+?)\s*-->`)
-	dependsOnIssueRE  = regexp.MustCompile(`#([1-9][0-9]*)`)
+	// A name glued to the # is a repository's: owner/name, 140 characters at most; issue digits bounded to 9.
+	dependsOnIssueRE = regexp.MustCompile(`([A-Za-z0-9._/-]{0,140})#([1-9][0-9]{0,8})`)
 )
 
-// ParseDependsOn extracts issue dependencies from hidden `<!-- maku depends-on: #12, #13 -->`
-// markers in an issue body (phase H2). Positive integers other than selfIssue are kept in order,
-// deduplicated, and bounded to MaxDependsOn.
-func ParseDependsOn(body string, selfIssue int) []int32 {
-	var out []int32
+// ParseDependsOn extracts the dependencies of issue selfIssue of repository from hidden
+// `<!-- maku depends-on: #12, #13 -->` markers in its body (phase H2). Positive integers other than
+// selfIssue are kept in order, deduplicated, and bounded to MaxDependsOn. elsewhere is the first issue of
+// another repository a marker names, such as acme/lib#12, "" when none does: it is no issue here.
+func ParseDependsOn(body, repository string, selfIssue int) (issues []int32, elsewhere string) {
 	for _, m := range dependsOnMarkerRE.FindAllStringSubmatch(body, -1) {
-		for _, num := range dependsOnIssueRE.FindAllStringSubmatch(m[1], -1) {
-			v, err := strconv.ParseInt(num[1], 10, 32)
-			if err != nil || v <= 0 || v > math.MaxInt32 || int(v) == selfIssue {
-				continue
+		for _, ref := range dependsOnIssueRE.FindAllStringSubmatch(m[1], -1) {
+			if ref[1] != "" && !strings.EqualFold(ref[1], repository) {
+				return issues, ref[0]
 			}
-			n32 := int32(v)
-			if slices.Contains(out, n32) {
+			v, err := strconv.ParseInt(ref[2], 10, 32)
+			if err != nil || v <= 0 || v > math.MaxInt32 || int(v) == selfIssue {
 				continue
 			}
-			out = append(out, n32)
-			if len(out) >= MaxDependsOn {
-				return out
+			if n32 := int32(v); len(issues) < MaxDependsOn && !slices.Contains(issues, n32) {
+				issues = append(issues, n32)
 			}
@@ -360,3 +359,3 @@ func ParseDependsOn(body string, selfIssue int) []int32 {
 	}
-	return out
+	return issues, ""
 }
@@ -369,2 +368,3 @@ func (p *IssuePoller) issueTask(cfg *config.Config, n int, key, requestedBy stri
 	}
+	dependsOn, _ := ParseDependsOn(iss.Body, p.repo(cfg).Name, n)
 	return &v1alpha1.Task{
@@ -374,3 +374,3 @@ func (p *IssuePoller) issueTask(cfg *config.Config, n int, key, requestedBy stri
 				RequestedBy: requestedBy, Trust: "untrusted", ContentSHA256: sum},
-			Repository: p.repo(cfg).Name, Issue: n, DependsOn: ParseDependsOn(iss.Body, n), IssueAuthor: iss.Author, Text: text, DataClass: cfg.Defaults.DataClass,
+			Repository: p.repo(cfg).Name, Issue: n, DependsOn: dependsOn, IssueAuthor: iss.Author, Text: text, DataClass: cfg.Defaults.DataClass,
 		},
@@ -447,2 +447,5 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 	}
+	if _, elsewhere := ParseDependsOn(iss.Body, rc.Name, n); elsewhere != "" {
+		return p.answer(ctx, cfg, n, narrate.WaitsElsewhere(elsewhere, last.At))
+	}
 	clean := p.Sanitize
@@ -456,6 +459,3 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		if skillRefusal == ReasonSkillSourceUntrusted {
-			if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n), narrate.SkillSourceUntrusted(n, last.At)); err != nil {
-				return err
-			}
-			return p.Forge.RemoveLabel(ctx, n, p.repo(cfg).TriggerLabel)
+			return p.answer(ctx, cfg, n, narrate.SkillSourceUntrusted(n, last.At))
 		}
@@ -639,3 +639,8 @@ func (p *IssuePoller) writer(ctx context.Context, login string) (bool, error) {
 func (p *IssuePoller) refuse(ctx context.Context, cfg *config.Config, n int, last forge.LabelEvent, reason string) error {
-	if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n), narrate.Refused(n, reason, last.At)); err != nil {
+	return p.answer(ctx, cfg, n, narrate.Refused(n, reason, last.At))
+}
+
+// answer posts a refusal once, then consumes the trigger label.
+func (p *IssuePoller) answer(ctx context.Context, cfg *config.Config, n int, e narrate.Event) error {
+	if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n), e); err != nil {
 		return err
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -1543,2 +1543,10 @@ func SkillSourceUntrusted(number int, at time.Time) Event {
 
+// WaitsElsewhere refuses an issue that waits for ref, an issue of another repository: Maku reads only
+// those of the task's own. ref holds a repository's characters and a number, and the code span keeps it
+// from linking to that issue.
+func WaitsElsewhere(ref string, at time.Time) Event {
+	return Event{Key: fmt.Sprintf("refused-waits_elsewhere-%d", at.Unix()), Class: ClassChanged,
+		Body: fmt.Sprintf("Maku can't wait for `%s` yet. Start this issue once that work is done, without that line.", ref)}
+}
+
 // RevertNotFactoryMerged answers a maintainer's factory/revert on a pull request the factory did not
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/intake ./internal/factory/narrate -run 'DependsOn|AnotherRepository|Refus|Skill|Narration|Publish' -count=1
```

- [ ] **Step 5: Correct the pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -49,3 +49,3 @@ A `factory/ready` applied by the factory App counts only on an issue the broker
 
-Refused `factory/ready` labels are removed and answered once (`unauthorised_labeller`, `access_start_inactive`, `edited_after_label`, `task_active`, `unsanitisable`); a maintainer re-applying `factory/ready` while the issue's task is still running is answered `task_active`. The factory applies `factory/class:<class>`, `factory/stale` (closed after 14 quiet days), `factory/orphaned` (PR whose `Task` was lost, human-only thereafter), `factory/needs-author`, `factory/proposed`, `factory/split-proposed`, and `factory/child-of:#p`.
+Refused `factory/ready` labels are removed and answered once (`unauthorised_labeller`, `access_start_inactive`, `edited_after_label`, `task_active`, `unsanitisable`), and so is one on an issue that waits for another repository's; a maintainer re-applying `factory/ready` while the issue's task is still running is answered `task_active`. The factory applies `factory/class:<class>`, `factory/stale` (closed after 14 quiet days), `factory/orphaned` (PR whose `Task` was lost, human-only thereafter), `factory/needs-author`, `factory/proposed`, `factory/split-proposed`, and `factory/child-of:#p`.
 
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -41,2 +41,6 @@ it anyway, or drop it with every slice that waits behind it.
 
+A slice waits only for issues of its own repository. `factory/ready` is refused, with a comment, on an
+issue whose hidden line `<!-- maku depends-on: … -->` names another repository's (`acme/lib#12`): once that
+work is done, remove the line and label the issue again.
+
 ![Whole plans and dependencies. #101 schema, starts now; #102 API, waits for #101; #103 docs, waits for #101; #104 UI, waits for #102; #101 schema, starts now to #102 API, waits for #101: merged; #101 schema, starts now to #103 docs, waits for #101: merged; #102 API, waits for #101 to #104 UI, waits for #102: merged](/images/diagrams/docs-use-workflow-plans-and-splits-whole-plans-and-dependencies.svg)
--- a/website/content/docs/use/workflow/when-things-go-wrong.md
+++ b/website/content/docs/use/workflow/when-things-go-wrong.md
@@ -59,2 +59,3 @@ The factory answers a `factory/ready` it will not act on with a comment, and rem
 | `project_umbrella` | The issue is a project's umbrella, which never becomes a task: label a sub-issue instead |
+| Can't wait for `acme/lib#12` | [Another repository's issue]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}}) |
 | `model_unknown`, `model_public_only` | The `model:` label names no gateway alias, or an outside model for internal work: fix the label |
````

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh && bash hack/names.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory website/content/docs
git commit -m "fix(factory): refuse an issue that waits for another repository's"
```

## Task 8: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
task check
```

Expected: exit 0. It needs a running Docker daemon for the store tests.

- [ ] **Step 2: Open the pull request**

Issue numbers stay in code spans, so that GitHub makes no link from them.

```bash
git push -u origin HEAD
gh pr create --title "fix(factory): a task that waits says what for, and asks when that work is dropped" --body-file - <<'BODY'
A task that waits for another issue could start on reverted work, end because somebody closed the issue by hand, or show a link to a room that did not exist. This fixes the five faults, F3 to F7 of the design.

**What changes**

- A waiting task has its room from the start. It sits in the Waiting group and says `Waits for #12`, with a link.
- An issue closed as completed is done, whoever did the work. A reverted change is not done, by Maku or with GitHub's button: what waits for it keeps waiting.
- When that issue is closed as not planned or as a duplicate, deleted or moved, the task asks: **Start anyway**, or **Drop this task**. With other tasks behind it the button reads **Drop all 3**. The question goes away when the issue is reopened, or completed after all.
- A maintainer can start a waiting task anyway: a button in the room, `/factory retry`, `maku retry`, or Slack.
- A split asks the same about a part it lost, on the parent's issue, instead of closing everything.
- `factory/ready` on an issue that waits for another repository's (`acme/lib#12`) is refused with a comment. It was read as `#12` of this repository.

**When you upgrade:** the CRDs, then the broker, then the factory. An old CRD drops the new status fields. An old broker refuses the new `waitsFor` fact, and the factory sends it again until the broker is new. A task that had already ended `dependency_dropped` stays as it is.

**Release it with the next pull request of this series.** At each look, a waiting task now reads two things on GitHub instead of one: its own comments, for a maintainer's retry, and the issue it waits for. With `poll.tasks: 30s`, that is 240 requests an hour for each waiting task, instead of 120. The next pull request makes a read that finds nothing new free.

**How it was tested:** one case per row of the design's table, for a task and for a split's part, a revert by Maku and one by GitHub's button, and `task check`.

Design: `docs/superpowers/specs/2026-12-31-workflow-fixes-and-settings-design.md`, section 2.
BODY
```

- [ ] **Step 3: Wait for every check**

```bash
gh pr checks --watch
```

Expected: every check passes. Merging is the owner's step.

## Deviations and choices

**What the spec left open**

- **Start anyway** on a task that only waits is a button beside **Stop** in the room. It is no item of Needs you: nobody has to act.
- **Start anyway** skips every issue the task waits for, not only the one it names. One press is one decision, and the button, Slack and the comment on the issue all say "or any other issue". It also works while GitHub does not answer: the task then starts without asking about them again.
- **Drop all 3** means the same wherever a task that asks is discarded: the card, the box of **Stop**, `maku cancel --discard` and a coding agent's cancel form all say how many go with it. Whoever may discard one task may do this, since a person with write access can already close each of those issues.
- A discard of a task that runs, or that only waits, drops that task alone. Those behind it then ask. A plain stop, and a question that expires, leave the issue open, so those behind keep waiting.
- Two tasks that wait for the same dropped issue ask one question each.
- Slack has **Start anyway** and a link to the room. It has no discard today, and this adds none.
- The card's title is the spec's sentence, "#12 was dropped". `web/DESIGN.md` wants a question there, so it notes the exception.
- The room says who did the work only when no merge of Maku's did: "#12 was closed as completed by @sam."

**Splits**

- The buttons keep the spec's words. The sentences beside them say "go on without it", because the split has already started.
- Lost parts are asked about one at a time. The parts that are open go on, and no new one opens.
- A discard of a split that asks discards its open parts too. The card and the comment say so; the box of **Stop** and the cancel form do not. A stop of a split that still runs stops its parts, as today, and their issues stay open.
- A split that went on without every one of its parts ends `Closed`, with `child_dropped`, and its issue stays open. With one part merged it ends `Done`, and its last comment names the part that was left out.
- In the metrics, a part that a person finished makes the family's outcome `merged_human`. A part that was left out reads as the parent's own outcome.

**The reference to another repository**

- The spec's sentence is kept, with the reference in a code span, so that the comment makes no link in the other repository.
- A name without an owner (`lib#12`) is refused as well: it never means #12 here. A full issue URL in the hidden line is ignored, as today.

**Known limits**

- A person's revert of Maku's own revert is not seen. **Start anyway** gets past it.
- A task that waits for a split's parent issue does not see a later revert of one of its parts.
- A part reverted with GitHub's button is looked for before the split's next step, not at once.
- A question that goes away, and a reverted issue that is done again, are noticed within five minutes. So is the count of what waits behind; a discard takes the tasks that wait at that moment.
- When GitHub's search has more reverts than it returns, the read fails and the task keeps waiting.
- On a task that plans first, `/factory plan skip` answers the plan only: the question about #12 comes back.
