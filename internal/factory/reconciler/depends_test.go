// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

// dependentRig is a rig with the open issue 12, its task dep11111, and task chld2222 on issue 13, which waits for 12.
func dependentRig(t *testing.T) *rig {
	t.Helper()
	child := issueTask("chld2222", 13, "# Dependent change\n\n## Acceptance check\n- tests pass")
	child.Spec.DependsOn = []int32{12}
	g := newRig(t, issueTask("dep11111", 12, "# Base change\n\n## Acceptance check\n- tests pass"), child)
	g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
	g.f.SetIssue(forge.Issue{Number: 13, State: "OPEN"})
	return g
}

// depended writes the status of issue 12's task: its phase since at, and its pull request 101.
func depended(t *testing.T, g *rig, phase string, at time.Time, mergedAt *time.Time, narrated ...string) {
	t.Helper()
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), taskKey("dep11111"), &tk); err != nil {
		t.Fatal(err)
	}
	since := metav1.NewTime(at)
	tk.Status.Phase, tk.Status.PhaseSince, tk.Status.Narrated = phase, &since, narrated
	tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/Smana/cloud-native-ref/pull/101"}
	if mergedAt != nil {
		m := metav1.NewTime(*mergedAt)
		tk.Status.PullRequest.MergedAt = &m
	}
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
}

// What became of #12 decides what the task that waits for it does. A revert is read first: Maku's own
// leaves the issue closed as completed.
func TestWhatBecameOfADependency(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	merged, reverted, since := now.Add(-3*time.Hour), now.Add(-2*time.Hour), now.Add(-time.Hour)
	closed := func(g *rig, reason string, at time.Time) {
		g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: reason, ClosedAt: at})
	}
	revertOf := func(n, of int, at time.Time, labels ...evidence.Label) evidence.Revert {
		return evidence.Revert{Number: n, State: "MERGED", MergedAt: at, Labels: labels, Body: "Reverts " + repo + "#" + strconv.Itoa(of)}
	}
	for name, tc := range map[string]struct {
		given func(t *testing.T, g *rig)
		why   string // why the task still waits, "" when it starts
	}{
		"open": {func(*testing.T, *rig) {}, v1alpha1.WaitOpen},
		"reopened": {func(_ *testing.T, g *rig) {
			g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN", StateReason: "REOPENED"})
		}, v1alpha1.WaitOpen},
		"closed as completed, by anyone": {func(_ *testing.T, g *rig) { closed(g, "COMPLETED", merged) }, ""},
		"closed with no reason given":    {func(_ *testing.T, g *rig) { closed(g, "", merged) }, ""},
		"closed as not planned":          {func(_ *testing.T, g *rig) { closed(g, "NOT_PLANNED", merged) }, v1alpha1.WaitDropped},
		"closed as a duplicate":          {func(_ *testing.T, g *rig) { closed(g, "DUPLICATE", merged) }, v1alpha1.WaitDropped},
		"deleted":                        {func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, v1alpha1.WaitMissing},
		"moved to another repository":    {func(_ *testing.T, g *rig) { g.f.MoveIssue(12) }, v1alpha1.WaitMissing},
		"its task's pull request merged": {func(t *testing.T, g *rig) { depended(t, g, v1alpha1.PhaseDone, merged, &merged) }, ""},
		"merged by a person after its task ended": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseClosed, merged, nil)
			g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: merged})
		}, ""},
		"reverted by Maku": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
			g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: merged})
			closed(g, "COMPLETED", merged)
		}, v1alpha1.WaitReverted},
		"reverted by Maku, closed as completed since": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
			closed(g, "COMPLETED", since)
		}, ""},
		"reverted by Maku, closed as not planned since": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged)
			closed(g, "NOT_PLANNED", since)
		}, v1alpha1.WaitDropped},
		"Maku's revert was closed, so the change stays": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseReverted, reverted, &merged, "revert-end-closed")
			closed(g, "COMPLETED", merged)
		}, ""},
		"reverted with GitHub's button": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
			closed(g, "COMPLETED", merged)
			g.f.SetReverts(revertOf(102, 101, reverted))
		}, v1alpha1.WaitReverted},
		"a person's pull request, reverted with GitHub's button": {func(_ *testing.T, g *rig) {
			closed(g, "COMPLETED", merged)
			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: repo, Number: 90, State: "merged", MergedAt: merged})
			g.f.SetReverts(revertOf(91, 90, reverted))
		}, v1alpha1.WaitReverted},
		"a person's pull request, reverted, then merged again as another": {func(_ *testing.T, g *rig) {
			closed(g, "COMPLETED", merged)
			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: repo, Number: 90, State: "merged", MergedAt: merged},
				forge.LinkedPR{Repository: repo, Number: 95, State: "merged", MergedAt: since})
			g.f.SetReverts(revertOf(91, 90, reverted))
		}, ""},
		"its revert was reverted too": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
			g.f.SetReverts(revertOf(102, 101, reverted), revertOf(103, 102, since))
		}, ""},
		"another change was reverted": {func(_ *testing.T, g *rig) {
			closed(g, "COMPLETED", merged)
			g.f.SetReverts(revertOf(81, 80, reverted))
		}, ""},
		"a rollback drill": {func(t *testing.T, g *rig) {
			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
			g.f.SetReverts(revertOf(102, 101, reverted, evidence.Label{Name: "factory/drill"}))
		}, ""},
		"a pull request, merged": {func(_ *testing.T, g *rig) {
			g.f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: merged})
		}, ""},
		"a pull request, merged then reverted": {func(_ *testing.T, g *rig) {
			g.f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: merged})
			g.f.SetReverts(revertOf(14, 12, reverted))
		}, v1alpha1.WaitReverted},
		"a pull request, closed without merging": {func(_ *testing.T, g *rig) {
			g.f.SetPR(forge.PR{Number: 12, State: "CLOSED"})
		}, v1alpha1.WaitDropped},
	} {
		t.Run(name, func(t *testing.T) {
			g := dependentRig(t)
			tc.given(t, g)
			got := g.reconcile(t, "chld2222", 3)
			switch w := got.Status.WaitsFor; {
			case tc.why == "":
				if w != nil || got.Status.Phase != v1alpha1.PhaseImplementing {
					t.Fatalf("%s %s, waits for %+v: want it started", got.Status.Phase, got.Status.Reason, w)
				}
			case w == nil || w.Issue != 12 || w.Why != tc.why:
				t.Fatalf("%s %s, waits for %+v: want #12 %s", got.Status.Phase, got.Status.Reason, w, tc.why)
			case tc.why == v1alpha1.WaitDropped || tc.why == v1alpha1.WaitMissing:
				if got.Status.Phase != v1alpha1.PhaseNoOp || got.Status.Reason != ReasonDependencyDropped {
					t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
				}
			default:
				if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency || len(g.runs.specs) != 0 {
					t.Fatalf("%s %s, %d runs", got.Status.Phase, got.Status.Reason, len(g.runs.specs))
				}
			}
		})
	}
}

// A dropped dependency is named before one still open: it is what the task cannot get past.
func TestTheMostPressingDependencyIsNamed(t *testing.T) {
	g := dependentRig(t)
	var child v1alpha1.Task
	if err := g.c.Get(t.Context(), taskKey("chld2222"), &child); err != nil {
		t.Fatal(err)
	}
	child.Spec.DependsOn = []int32{12, 11}
	if err := g.c.Update(t.Context(), &child); err != nil {
		t.Fatal(err)
	}
	g.f.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
	if w := g.reconcile(t, "chld2222", 2).Status.WaitsFor; w == nil || w.Issue != 12 || w.Why != v1alpha1.WaitOpen {
		t.Fatalf("two open: %+v, want the first", w)
	}
	g.f.SetIssue(forge.Issue{Number: 11, State: "CLOSED", StateReason: "NOT_PLANNED"})
	if w := g.reconcile(t, "chld2222", 1).Status.WaitsFor; w == nil || w.Issue != 11 || w.Why != v1alpha1.WaitDropped {
		t.Fatalf("one dropped: %+v", w)
	}
}

// Reverts are looked for only when the task is about to start, and a read that fails waits: the next
// pass asks again.
func TestAFailedDependencyReadWaits(t *testing.T) {
	g := dependentRig(t)
	g.reconcile(t, "chld2222", 3)
	if at := g.f.RevertsSince(); !at.IsZero() {
		t.Fatalf("reverts were read since %s for a task that cannot start", at)
	}
	closedAt := now.Add(-3 * time.Hour)
	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: closedAt})
	g.f.SetRevertsError(errors.New("502 Bad Gateway"))
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: taskKey("chld2222")}); err == nil {
		t.Fatal("the failed read must be returned, so that it is tried again")
	}
	if at := g.f.RevertsSince(); !at.Equal(closedAt) {
		t.Fatalf("reverts read since %s, want since #12 closed", at)
	}
	got := g.reconcile(t, "chld2222", 0)
	if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency || got.Status.WaitsFor == nil {
		t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, got.Status.WaitsFor)
	}
	g.f.SetRevertsError(nil)
	if got = g.reconcile(t, "chld2222", 2); got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("after the read: %s %s", got.Status.Phase, got.Status.Reason)
	}
}

// Phase H2: a task whose dependency issue has no merged pull request waits in Triaged with reason
// waiting_dependency, holding no run and no caps.activeTasks slot. Once the dependency merges, the
// dependent advances and runs.
func TestADependentTaskWaitsWithNoRun(t *testing.T) {
	dep := issueTask("dep11111", 12, "# Base change\n\n## Acceptance check\n- tests pass")
	dep.Labels = map[string]string{v1alpha1.LabelIssue: "12"}

	child := issueTask("chld2222", 13, "# Dependent change\n\n## Acceptance check\n- tests pass")
	child.Labels = map[string]string{v1alpha1.LabelIssue: "13"}
	child.Spec.DependsOn = []int32{12}

	other := issueTask("othr3333", 14, "# Independent change\n\n## Acceptance check\n- tests pass")
	other.Labels = map[string]string{v1alpha1.LabelIssue: "14"}

	g := newRig(t, dep, child, other)
	g.r.Cfg.Current().Caps.ActiveTasks = 1 // only one active task slot
	g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
	g.f.SetIssue(forge.Issue{Number: 13, State: "OPEN"})
	g.f.SetIssue(forge.Issue{Number: 14, State: "OPEN"})

	// Reconcile the dependent multiple times while #12 is open with no merged PR.
	got := g.reconcile(t, "chld2222", 3)
	if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency {
		t.Fatalf("dependent phase=%q reason=%q, want Triaged / %s", got.Status.Phase, got.Status.Reason, ReasonWaitingDependency)
	}
	if len(got.Status.Runs) != 0 || got.Status.RoomRef != "chld2222" {
		t.Fatalf("a waiting dependent has its room and no run: runs=%d room=%q", len(got.Status.Runs), got.Status.RoomRef)
	}
	if _, ok := g.room(t, "chld2222"); !ok {
		t.Fatal("the room it names does not exist")
	}
	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}) || len(g.log.states) != 0 {
		t.Fatalf("its room says what it waits for, and nothing else yet: %+v, %v", f, g.log.states)
	}
	if len(g.runs.specs) != 0 {
		t.Fatalf("no run may be created for waiting dependent: %+v", g.runs.specs)
	}

	// Verify the waiting dependent does NOT consume the single caps.activeTasks slot:
	// an independent task starts immediately.
	o := g.reconcile(t, "othr3333", 3)
	if o.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("independent task phase=%q reason=%q, want Implementing (waiting_dependency must not hold activeTasks slot)", o.Status.Phase, o.Status.Reason)
	}
	// Mark independent task Done so the single slot is free again.
	setPhase(t, g, "othr3333", v1alpha1.PhaseDone, "merged")

	// Now merge dependency #12's pull request.
	mergedAt := metav1.NewTime(now)
	var depObj v1alpha1.Task
	if err := g.c.Get(t.Context(), taskKey("dep11111"), &depObj); err != nil {
		t.Fatal(err)
	}
	depObj.Status.Phase = v1alpha1.PhaseDone
	depObj.Status.Reason = "merged"
	depObj.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/Smana/cloud-native-ref/pull/101", MergedAt: &mergedAt}
	if err := g.c.Status().Update(t.Context(), &depObj); err != nil {
		t.Fatal(err)
	}
	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED"})

	// Reconciling the dependent now advances it past Triaged to Queued and Implementing.
	got = g.reconcile(t, "chld2222", 2)
	if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 1 {
		t.Fatalf("dependent after dep merge: phase=%q reason=%q runs=%d, want Implementing with 1 run",
			got.Status.Phase, got.Status.Reason, len(got.Status.Runs))
	}
	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor != nil {
		t.Fatalf("it waits for nothing now: %+v", f.WaitsFor)
	}
	for _, said := range g.log.states {
		if strings.Contains(said, "closed as completed") {
			t.Fatalf("a merge of Maku's says it all: %q", said)
		}
	}
}

// No pull request of Maku's did the work, so the room says who did, after the snapshot: agents read the
// first message as the task.
func TestATaskThatStartsSaysWhoDidTheWork(t *testing.T) {
	g := dependentRig(t)
	g.reconcile(t, "chld2222", 2)
	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now.Add(-time.Hour)})
	g.f.SetClosedBy(12, "sam")
	if got := g.reconcile(t, "chld2222", 3); got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
	said := make([]string, 0, len(g.log.states))
	for _, seq := range slices.Sorted(maps.Keys(g.log.states)) {
		said = append(said, g.log.states[seq])
	}
	if len(said) != 2 || !strings.Contains(said[0], "Dependent change") || said[1] != "#12 was closed as completed by @sam." {
		t.Fatalf("%q", said)
	}
}

// Each look at a dependency a person reverted searches GitHub for reverts, so it comes every five minutes.
func TestARevertedDependencyIsReadSlowly(t *testing.T) {
	g := dependentRig(t)
	g.reconcile(t, "chld2222", 2)
	poll := func() time.Duration {
		t.Helper()
		res, err := g.r.Reconcile(t.Context(), reqFor("chld2222"))
		if err != nil {
			t.Fatal(err)
		}
		return res.RequeueAfter
	}
	if got := poll(); got != 30*time.Second {
		t.Fatalf("open: read again in %s, want the task poll", got)
	}
	merged := now.Add(-3 * time.Hour)
	depended(t, g, v1alpha1.PhaseDone, merged, &merged)
	g.f.SetReverts(evidence.Revert{Number: 102, State: "MERGED", MergedAt: now.Add(-time.Hour), Body: "Reverts Smana/cloud-native-ref#101"})
	if got := poll(); got != escalatedPoll {
		t.Fatalf("reverted: read again in %s, want %s", got, escalatedPoll)
	}
}

// Phase H2: a dependency issue closed as not planned ends its dependents NoOp dependency_dropped with no
// run started.
func TestADroppedDependencyEndsItsDependents(t *testing.T) {
	dep := issueTask("dep11111", 12, "# Base change\n\n## Acceptance check\n- tests pass")
	dep.Labels = map[string]string{v1alpha1.LabelIssue: "12"}

	child := issueTask("chld2222", 13, "# Dependent change\n\n## Acceptance check\n- tests pass")
	child.Labels = map[string]string{v1alpha1.LabelIssue: "13"}
	child.Spec.DependsOn = []int32{12}

	g := newRig(t, dep, child)
	g.f.SetIssue(forge.Issue{Number: 12, State: "OPEN"})
	g.f.SetIssue(forge.Issue{Number: 13, State: "OPEN"})

	// First waits in Triaged while #12 is open.
	got := g.reconcile(t, "chld2222", 2)
	if got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.Reason != ReasonWaitingDependency {
		t.Fatalf("before close: phase=%q reason=%q", got.Status.Phase, got.Status.Reason)
	}

	// #12 is closed as not planned.
	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED"})
	g.r.Now = func() time.Time { return now.Add(time.Minute) }

	got = g.reconcile(t, "chld2222", 1)
	if got.Status.Phase != v1alpha1.PhaseNoOp || got.Status.Reason != ReasonDependencyDropped {
		t.Fatalf("after unmerged close: phase=%q reason=%q, want NoOp / %s", got.Status.Phase, got.Status.Reason, ReasonDependencyDropped)
	}
	if len(got.Status.Runs) != 0 || len(g.runs.specs) != 0 {
		t.Fatalf("dropped dependent must start no run: runs=%d specs=%d", len(got.Status.Runs), len(g.runs.specs))
	}
	if g.r.noopRetryable(got) {
		t.Fatal("dependency_dropped NoOp task must not be retryable")
	}
}
