// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// A routine's own text is trusted; the issues probe's carries an issue written outside the
// platform, so its task is untrusted (spec §1, v2).
func TestBuildRoutineTaskTrustFollowsTheProbe(t *testing.T) {
	rr := config.ResolvedRoutine{Name: "kb-gaps", Mode: config.RoutineModePR, DefaultPrompt: "p", MaxCostUSD: 1}
	cfg := baseRoutineCfg(rr)
	rc := &cfg.Repositories[0]
	sch := &Scheduler{Namespace: "maku"}
	for name, tc := range map[string]struct{ trust, want string }{
		"a probe that sets none is trusted":    {"", "trusted"},
		"the issues probe's text is untrusted": {"untrusted", "untrusted"},
	} {
		t.Run(name, func(t *testing.T) {
			res := routineProbeResult{found: true, text: "t", trust: tc.trust}
			tk := sch.buildRoutineTask(cfg, rc, &rr, rr.Mode, "aaaaaaaa", "k", "system:scheduler", res, upkeep.LoadedPrompt{})
			if tk.Spec.Source.Trust != tc.want {
				t.Fatalf("trust %q, want %q", tk.Spec.Source.Trust, tc.want)
			}
		})
	}
}

// gapTask is a Task on acme/app: a kb-gaps routine task carrying ids, or a label-intake task of
// issue with text; ended at since when since is set.
func gapTask(name, kind string, issue int, text, phase string, since time.Time, ids ...string) *v1alpha1.Task {
	tk := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "maku"},
		Spec:       v1alpha1.TaskSpec{Repository: "acme/app", Source: v1alpha1.Source{Kind: kind}, Issue: issue, Text: text},
		Status:     v1alpha1.TaskStatus{Phase: phase},
	}
	if !since.IsZero() {
		tk.Status.PhaseSince = &metav1.Time{Time: since}
	}
	if kind == v1alpha1.SourceKindRoutine {
		tk.Spec.Source.Ref = "kb-gaps"
		tk.Spec.Routine = &v1alpha1.TaskRoutine{Name: "kb-gaps", Mode: "pr", PromptSource: "routine", PromptSHA: strings.Repeat("a", 64), FindingIDs: ids}
	}
	return tk
}

// The skip set reads routine tasks by their ids and label-intake tasks by their snapshot's title:
// open, inside cooldown once ended, inside 30 days once closed or reverted (spec §1 "skip by
// resource").
func TestCollectSkipGapKeys(t *testing.T) {
	now := time.Date(2026, 11, 26, 6, 15, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	day := 24 * time.Hour
	otherRoutine := gapTask("t9", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseImplementing, time.Time{}, "resource:apps/other-routine")
	otherRoutine.Spec.Routine.Name = "dead-links"
	elsewhere := gapTask("t10", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseImplementing, time.Time{}, "resource:apps/elsewhere")
	elsewhere.Spec.Repository = "acme/other"
	tasks := []v1alpha1.Task{
		*gapTask("t1", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseImplementing, time.Time{}, "resource:apps/open", "issue:10"),
		*gapTask("t2", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseClosed, ago(5*day), "resource:apps/rejected", "issue:11"),
		*gapTask("t3", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseClosed, ago(40*day), "resource:apps/old", "issue:12"),
		*gapTask("t4", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseNoOp, ago(2*time.Hour), "resource:apps/noop-recent", "issue:13"),
		*gapTask("t5", v1alpha1.SourceKindRoutine, 0, "", v1alpha1.PhaseNoOp, ago(2*day), "resource:apps/noop-old", "issue:14"),
		*gapTask("t6", "issue", 20, "# knowledge-gap: apps/labelled\n\nbody", v1alpha1.PhaseReviewing, time.Time{}),
		*gapTask("t7", "issue", 21, "# Fix the README\n\nbody", v1alpha1.PhaseReviewing, time.Time{}),
		*gapTask("t8", "issue", 22, "# knowledge-gap: apps/long-closed\n\nbody", v1alpha1.PhaseClosed, ago(40*day)),
		*otherRoutine,
		*elsewhere,
	}
	got := collectSkipGapKeys(tasks, "acme/app", "kb-gaps", "knowledge-gap: ", day, findingRejectMemoryWindow, now)
	want := map[string]bool{
		"resource:apps/open": true, "issue:10": true,
		"resource:apps/rejected": true, "issue:11": true,
		"resource:apps/noop-recent": true, "issue:13": true,
		"resource:apps/labelled": true, "issue:20": true,
		"issue:21": true,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("skip set %v, want %v", got, want)
	}
}

// Candidates: open, not factory/skip, the configured author, a resource after the prefix, not in
// the skip set; oldest created first.
func TestGapCandidates(t *testing.T) {
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	issue := func(n int, title, author, state string, at time.Time, labels ...string) forge.Issue {
		return forge.Issue{Number: n, Title: title, Author: author, State: state, CreatedAt: at, Labels: labels}
	}
	issues := []forge.Issue{
		issue(201, "knowledge-gap: flux-system/podinfo", "runlore[bot]", "OPEN", t0.Add(48*time.Hour)),
		issue(194, "knowledge-gap: apps/image-gallery", "runlore[bot]", "OPEN", t0.Add(24*time.Hour)),
		issue(172, "knowledge-gap: apps/closed", "runlore[bot]", "CLOSED", t0),
		issue(180, "knowledge-gap: apps/skipped", "runlore[bot]", "OPEN", t0, LabelSkip),
		issue(185, "knowledge-gap: apps/spoofed", "mallory", "OPEN", t0),
		issue(186, "Something else", "runlore[bot]", "OPEN", t0),
		issue(187, "knowledge-gap: apps/x; rm -rf /", "runlore[bot]", "OPEN", t0),
		issue(210, "knowledge-gap: apps/image-gallery", "runlore[bot]", "OPEN", t0.Add(72*time.Hour)),
		issue(211, "knowledge-gap: apps/in-flight", "runlore[bot]", "OPEN", t0),
		issue(212, "knowledge-gap: apps/same-issue", "runlore[bot]", "OPEN", t0),
	}
	got := gapCandidates(issues, "runlore[bot]", "knowledge-gap: ", map[string]bool{"resource:apps/in-flight": true, "issue:212": true})
	var have []string
	for _, c := range got {
		have = append(have, strconv.Itoa(c.issue.Number)+"="+c.resource)
	}
	if want := "194=apps/image-gallery 201=flux-system/podinfo 210=apps/image-gallery"; strings.Join(have, " ") != want {
		t.Fatalf("candidates %q, want %q", strings.Join(have, " "), want)
	}
}
