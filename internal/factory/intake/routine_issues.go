// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// LabelSkip on an issue keeps the issues probe away from it: a maintainer's "not this one".
const LabelSkip = "factory/skip"

// gapCandidate is one open issue the issues probe may work, and the resource its title names.
type gapCandidate struct {
	issue    forge.Issue
	resource string
}

// gapCandidates are the issues the probe may work, oldest created first: open, without LabelSkip,
// opened by author when it is set, whose title names a resource after prefix, and whose resource
// and number are not in skip.
func gapCandidates(issues []forge.Issue, author, prefix string, skip map[string]bool) []gapCandidate {
	var out []gapCandidate
	for _, iss := range issues {
		if iss.State != "" && !strings.EqualFold(iss.State, "OPEN") {
			continue
		}
		if slices.Contains(iss.Labels, LabelSkip) || (author != "" && !forge.SameLogin(iss.Author, author)) {
			continue
		}
		res, ok := upkeep.GapResource(iss.Title, prefix)
		if !ok || skip["resource:"+res] || skip["issue:"+strconv.Itoa(iss.Number)] {
			continue
		}
		out = append(out, gapCandidate{issue: iss, resource: res})
	}
	slices.SortStableFunc(out, func(a, b gapCandidate) int {
		if c := a.issue.CreatedAt.Compare(b.issue.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.issue.Number, b.issue.Number)
	})
	return out
}

// collectSkipGapKeys is the issues probe's skip set on repo: "resource:<r>" and "issue:<n>" for
// every task that works a gap, whatever started it. A task of routine gives its findingIDs; a
// label-intake task (source kind issue) its issue number and the resource its snapshot's title
// line names after prefix. A task counts while it is not terminal, for window once it ended, and
// for rejectWindow once it ended Closed or Reverted.
func collectSkipGapKeys(tasks []v1alpha1.Task, repo, routine, prefix string, window, rejectWindow time.Duration, now time.Time) map[string]bool {
	skip := map[string]bool{}
	for i := range tasks {
		t := &tasks[i]
		if !strings.EqualFold(t.Spec.Repository, repo) || !gapTaskCounts(t, window, rejectWindow, now) {
			continue
		}
		switch {
		case t.Spec.Source.Kind == v1alpha1.SourceKindRoutine && t.Spec.Routine != nil && t.Spec.Routine.Name == routine:
			for _, id := range t.Spec.Routine.FindingIDs {
				skip[id] = true
			}
		case t.Spec.Source.Kind == "issue":
			if t.Spec.Issue > 0 {
				skip["issue:"+strconv.Itoa(t.Spec.Issue)] = true
			}
			title, _, _ := strings.Cut(t.Spec.Text, "\n")
			if res, ok := upkeep.GapResource(strings.TrimPrefix(title, "# "), prefix); ok {
				skip["resource:"+res] = true
			}
		}
	}
	return skip
}

// gapTaskCounts reports whether t still holds its gap: not terminal, or ended inside its window.
func gapTaskCounts(t *v1alpha1.Task, window, rejectWindow time.Duration, now time.Time) bool {
	if !v1alpha1.TerminalPhase(t.Status.Phase) {
		return true
	}
	w := window
	if t.Status.Phase == v1alpha1.PhaseClosed || t.Status.Phase == v1alpha1.PhaseReverted {
		w = max(w, rejectWindow)
	}
	ts := taskEndedTime(t)
	return ts != nil && now.Sub(*ts) < w
}
