// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/store"
)

// EvidenceSink is the broker's task evidence route (rooms.Client): the facts only the factory
// sees, which skill recommendations read (run skills plan 4).
type EvidenceSink interface {
	TaskEvidence(ctx context.Context, room, repository string, e rooms.Evidence) error
}

// evidenceTimeout bounds each network call evidence makes on the reconcile path.
const evidenceTimeout = 5 * time.Second

// maxChangedDirs is the broker's per-room cap on one kind of evidence.
const maxChangedDirs = 50

// changedDirs is files' directories two segments deep, distinct and sorted, at most maxChangedDirs:
// what a skill would cover, without naming every file.
func changedDirs(files []forge.FilePatch) []string {
	var out []string
	for _, f := range files {
		segs := strings.Split(strings.Trim(path.Clean(f.Path), "/"), "/")
		var d string
		switch {
		case len(segs) >= 3: // internal/store/a.go -> internal/store
			d = segs[0] + "/" + segs[1]
		case len(segs) == 2: // docs/a.md -> docs
			d = segs[0]
		default: // README.md -> README.md
			d = segs[0]
		}
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	if len(out) > maxChangedDirs {
		out = out[:maxChangedDirs]
	}
	return out
}

// maxSummaryReads bounds the check runs whose summary one post reads by id (I3).
const maxSummaryReads = 10

// noteFailingChecks posts names as t's failing checks, each with a one-line summary: the rollup's
// title from runs, else, for at most maxSummaryReads runs and within one evidenceTimeout, the
// run's own summary read by id. Best
// effort: a failure is logged with the task id only and never holds the task.
func (r *Reconciler) noteFailingChecks(ctx context.Context, t *v1alpha1.Task, names []string, runs []forge.Check) {
	if r.Evidence == nil || t.Status.RoomRef == "" {
		return
	}
	var ok []string // check names and summaries are attacker-influenced: only what the broker would store
	var details map[string]string
	m := r.merger(ctx)
	if _, absent := m.(forge.Absent); absent {
		m = nil
	}
	// Every read shares one deadline (N2): a slow GitHub holds the reconcile evidenceTimeout at
	// most, and no read starts once it has passed.
	rctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	reads := 0
	for _, n := range names {
		if !store.ValidEvidenceItem(n) || len(ok) >= store.MaxEvidenceItems {
			continue
		}
		ok = append(ok, n)
		i := slices.IndexFunc(runs, func(c forge.Check) bool { return c.Name == n })
		if i < 0 {
			continue
		}
		sum := runs[i].Summary
		if sum == "" && runs[i].ID != 0 && m != nil && reads < maxSummaryReads && rctx.Err() == nil {
			reads++
			s, err := m.CheckRunSummary(rctx, runs[i].ID)
			if err != nil {
				r.log().Warn("task evidence: a check run's summary is unread", "task.id", t.Name, "outcome", evidenceOutcome(err))
			}
			sum = s
		}
		if store.ValidEvidenceItem(sum) {
			if details == nil {
				details = map[string]string{}
			}
			details[n] = sum
		}
	}
	r.postEvidence(ctx, t, rooms.Evidence{Kind: "ci_failure", Items: ok, Details: details})
}

// noteMerged posts the directories t's merged pull request changed, read once from GitHub.
func (r *Reconciler) noteMerged(ctx context.Context, t *v1alpha1.Task) {
	if r.Evidence == nil || t.Status.PullRequest == nil || t.Status.PullRequest.Number == 0 {
		return
	}
	type fileLister interface {
		PullFiles(ctx context.Context, number int) ([]forge.FilePatch, error)
	}
	var src fileLister = r.merger(ctx)
	if _, absent := src.(forge.Absent); absent { // no merger App: read with the factory App when it can
		if g, ok := r.gh(ctx).(fileLister); ok {
			src = g
		}
	}
	rctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	files, err := src.PullFiles(rctx, t.Status.PullRequest.Number)
	if err != nil {
		r.log().Warn("task evidence: the merged files are unread", "task.id", t.Name, "outcome", evidenceOutcome(err))
		return
	}
	r.postEvidence(ctx, t, rooms.Evidence{Kind: "changed_path", Items: changedDirs(files)})
}

// postEvidence posts e for t, with t's pull request number.
func (r *Reconciler) postEvidence(ctx context.Context, t *v1alpha1.Task, e rooms.Evidence) {
	if r.Evidence == nil || t.Status.RoomRef == "" || len(e.Items) == 0 {
		return
	}
	if t.Status.PullRequest != nil {
		e.PR = t.Status.PullRequest.Number
	}
	pctx, cancel := context.WithTimeout(ctx, evidenceTimeout)
	defer cancel()
	if err := r.Evidence.TaskEvidence(pctx, t.Status.RoomRef, t.Spec.Repository, e); err != nil {
		r.log().Warn("task evidence: not posted", "task.id", t.Name, "kind", e.Kind, "outcome", evidenceOutcome(err))
	}
}

// evidenceOutcome is the closed code logged for a failed call: never the error, which may echo a response.
func evidenceOutcome(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "error"
}
