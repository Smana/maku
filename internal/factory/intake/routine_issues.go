// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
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
// for rejectWindow once it ended Closed or Reverted; a terminal task with no end time counts.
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
	// A terminal task with no end time still holds its gap: failing closed files nothing twice.
	return ts == nil || now.Sub(*ts) < w
}

// maxKBEntryReads bounds the entries one issues probe reads on the default branch: past it the
// probe files nothing rather than guess whether an entry exists.
const maxKBEntryReads = 200

// kbDirs are where a knowledge base keeps its entries: the root and incidents/.
var kbDirs = []string{"", "incidents"}

// issuesProbeForge is what the issues probe reads beyond ScheduleForge: the open issues one login
// opened, oldest first, and a directory and the head commit of the default branch. *forge.GitHub
// has all three.
type issuesProbeForge interface {
	OpenIssuesBy(ctx context.Context, creator string) ([]forge.Issue, error)
	DefaultBranchDir(ctx context.Context, dir string) ([]forge.DirEntry, bool, error)
	DefaultBranchHead(ctx context.Context) (string, error)
}

// issuesProbe (kb-gaps, spec §1 v2) works the oldest open issue rr's author opened whose title
// names a resource after rr's prefix, unless a task holds that resource or issue
// (collectSkipGapKeys) or an entry on the default branch already names the resource. One task per
// run: its text is rr's prompt and the issue, fenced, and it is untrusted.
//
// Only "every candidate covered" is cached, keyed on the candidates and the default branch's
// head, so an edited or removed entry is read again. A gap the text cap leaves no room for is
// not covered: it is logged at Warn and never cached. A filed gap is never cached: once its task's
// hold ends, the same issue is worked again by the same process.
//
// The skip set is built from a fresh Task list (freshGapTasks); the caller's possibly cached list
// is ignored: a gap task created moments earlier must already hold its resource. The caller holds
// the routine's lock (lockRoutine) from here through the Task's Create. The resource is
// untrusted text: it is only compared as a string and written into finding ids, never used as a
// path, a URL segment or an argument.
func (s *Scheduler) issuesProbe(ctx context.Context, cfg *config.Config, rc *config.Repository, rr *config.ResolvedRoutine, _ []v1alpha1.Task, now time.Time, useCache bool) (routineProbeResult, error) {
	gh, _, err := s.conns(rc)
	if err != nil {
		return routineProbeResult{}, err
	}
	if gh == nil {
		return routineProbeResult{}, nil
	}
	ir, ok := gh.(issuesProbeForge)
	if !ok {
		return routineProbeResult{}, fmt.Errorf("intake: the GitHub connection for %s cannot list issues", rc.Name)
	}
	issues, err := ir.OpenIssuesBy(ctx, rr.ProbeAuthor)
	switch {
	case errors.Is(err, forge.ErrIssuesTruncated):
		s.log().Info("issues probe read the oldest open issues only", "routine", rr.Name, "read", len(issues))
	case err != nil:
		return routineProbeResult{}, err
	}
	if len(issues) == 0 {
		return routineProbeResult{}, nil
	}
	tasks, err := s.freshGapTasks(ctx)
	if err != nil {
		return routineProbeResult{}, err
	}
	skip := collectSkipGapKeys(tasks, rc.Name, rr.Name, rr.ProbeTitlePrefix, rr.Cooldown, max(rr.Cooldown, findingRejectMemoryWindow), now)
	cands := gapCandidates(issues, rr.ProbeAuthor, rr.ProbeTitlePrefix, skip)
	if len(cands) == 0 {
		return routineProbeResult{}, nil
	}
	head, err := ir.DefaultBranchHead(ctx)
	if err != nil {
		return routineProbeResult{}, fmt.Errorf("intake: read the default branch head: %w", err)
	}
	cacheKey := "routine:" + rc.Name + ":" + rr.Name
	pairKey := gapsCacheKey(cands) + "@" + head
	if useCache {
		if hit, _ := s.lookupRoutineCache(cacheKey, pairKey); hit {
			return routineProbeResult{}, nil
		}
	}
	kb, err := kbResources(ctx, gh, ir)
	if err != nil {
		return routineProbeResult{}, err
	}
	for _, c := range cands {
		if kb[c.resource] {
			continue
		}
		text, ok := upkeep.RenderIssueText(rr.DefaultPrompt, c.issue, s.nonce(), cfg.Caps.MaxTextBytes)
		if !ok {
			// Not cached as covered: the gap is open, so the next tick tries again and warns again.
			s.log().Warn("issues probe text cap leaves no room", "routine", rr.Name, "issue", c.issue.Number)
			return routineProbeResult{}, nil
		}
		return routineProbeResult{
			found:      true,
			text:       text,
			trust:      "untrusted",
			findingIDs: []string{"resource:" + c.resource, "issue:" + strconv.Itoa(c.issue.Number)},
		}, nil
	}
	if useCache {
		s.rememberRoutine(cacheKey, pairKey, false)
	}
	return routineProbeResult{}, nil
}

// freshGapTasks is the namespace's Tasks read through APIReader, past the informer cache, so a
// task created a moment ago is seen. Without an APIReader it is an error: a cached list could
// miss that task and file its gap twice.
func (s *Scheduler) freshGapTasks(ctx context.Context) ([]v1alpha1.Task, error) {
	if s.APIReader == nil {
		return nil, errors.New("intake: the issues probe needs an APIReader for a fresh task list")
	}
	var l v1alpha1.TaskList
	if err := s.APIReader.List(ctx, &l, client.InNamespace(s.Namespace)); err != nil {
		return nil, fmt.Errorf("intake: list tasks for the issues probe: %w", err)
	}
	return l.Items, nil
}

// gapsCacheKey is the candidate set's issue numbers, in order; the caller adds the head.
func gapsCacheKey(cands []gapCandidate) string {
	var b strings.Builder
	for i, c := range cands {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(c.issue.Number))
	}
	return b.String()
}

// kbResources is the set of frontmatter resource: values of the Markdown entries on the default
// branch, at the root and under incidents/, reserved files left out. Past maxKBEntryReads entries
// it is an error, decided from the two directory listings before any entry is read: the error is
// not cached and the scheduler retries, so a refusal must cost the listings alone.
func kbResources(ctx context.Context, files ScheduleForge, dirs issuesProbeForge) (map[string]bool, error) {
	var paths []string
	for _, dir := range kbDirs {
		entries, found, err := dirs.DefaultBranchDir(ctx, dir)
		if err != nil {
			return nil, fmt.Errorf("intake: list knowledge-base entries: %w", err)
		}
		if !found {
			continue
		}
		for _, e := range entries {
			if e.Type != "file" || !strings.HasSuffix(strings.ToLower(e.Path), ".md") || upkeep.ReservedKBFile(e.Path) {
				continue
			}
			paths = append(paths, e.Path)
		}
	}
	if len(paths) > maxKBEntryReads {
		return nil, fmt.Errorf("intake: more than %d knowledge-base entries on the default branch", maxKBEntryReads)
	}
	out := map[string]bool{}
	for _, p := range paths {
		text, _, found, err := files.DefaultBranchFile(ctx, p)
		switch {
		case errors.Is(err, forge.ErrNotAFile), err == nil && !found:
			continue
		case err != nil:
			return nil, fmt.Errorf("intake: read knowledge-base entry %s: %w", p, err)
		}
		if r, ok := upkeep.FrontmatterResource(text); ok {
			out[r] = true
		}
	}
	return out, nil
}
