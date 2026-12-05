// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"path"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// EvidenceSink is the broker's task evidence route (rooms.Client): the facts only the factory
// sees, which skill recommendations read (run skills plan 4).
type EvidenceSink interface {
	TaskEvidence(ctx context.Context, room, repository, kind string, items []string) error
}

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

// noteFailingChecks posts names as t's failing checks. Best effort: a failure is logged with the
// task id only and never holds the task.
func (r *Reconciler) noteFailingChecks(ctx context.Context, t *v1alpha1.Task, names []string) {
	r.postEvidence(ctx, t, "ci_failure", names)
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
	files, err := src.PullFiles(ctx, t.Status.PullRequest.Number)
	if err != nil {
		r.log().Warn("task evidence: the merged files are unread", "task.id", t.Name, "err", err)
		return
	}
	r.postEvidence(ctx, t, "changed_path", changedDirs(files))
}

func (r *Reconciler) postEvidence(ctx context.Context, t *v1alpha1.Task, kind string, items []string) {
	if r.Evidence == nil || t.Status.RoomRef == "" || len(items) == 0 {
		return
	}
	if err := r.Evidence.TaskEvidence(ctx, t.Status.RoomRef, t.Spec.Repository, kind, items); err != nil {
		r.log().Warn("task evidence: not posted", "task.id", t.Name, "kind", kind, "err", err)
	}
}
