// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"math"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
)

func sizeBucket(lines int) string {
	switch {
	case lines <= 50:
		return "le50"
	case lines <= 200:
		return "le200"
	default:
		return "gt200"
	}
}

func workflowLabel(t *v1alpha1.Task) string {
	if t.Status.Profile != nil && t.Status.Profile.Name != "" {
		return t.Status.Profile.Name
	}
	return "standard"
}

func runRoleLabel(rec v1alpha1.RunRecord) string {
	if rec.Persona == "scoper" {
		return "scoper"
	}
	return rec.Role
}

func toRunTimings(rt envelope.RunTimings) *v1alpha1.RunTimings {
	out := &v1alpha1.RunTimings{}
	int32Ptr := func(v int) *int32 {
		if v < 0 {
			v = 0
		} else if v > math.MaxInt32 {
			v = math.MaxInt32
		}
		n := int32(v)
		return &n
	}
	for k, v := range rt.Phases {
		switch k {
		case "boot":
			out.Boot = int32Ptr(v)
		case "clone":
			out.Clone = int32Ptr(v)
		case "install":
			out.Install = int32Ptr(v)
		case "conversation":
			out.Conversation = int32Ptr(v)
		case "checks":
			out.Checks = int32Ptr(v)
		case "fix":
			out.Fix = int32Ptr(v)
		case "other":
			out.Other = int32Ptr(v)
		}
	}
	if rt.CheckRuns > 0 {
		out.CheckRuns = int32Ptr(rt.CheckRuns)
	}
	if rt.Steps > 0 {
		out.Steps = int32Ptr(rt.Steps)
	}
	return out
}

// recordRunTimings folds a finished run's wall-clock duration and optional harness timings summary
// into RunRecord.Timings and Prometheus. Called once when cur.Finished transitions from nil.
func (r *Reconciler) recordRunTimings(ctx context.Context, t *v1alpha1.Task, cur *v1alpha1.RunRecord, run runs.Run) {
	role := runRoleLabel(*cur)
	if cur.Started != nil && cur.Finished != nil {
		d := cur.Finished.Sub(cur.Started.Time)
		trigger := cur.Trigger
		record(ctx, func(ctx context.Context) { r.Metrics.RunDuration(ctx, role, trigger, d) })
	}
	if t.Status.RoomRef == "" {
		return
	}
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Message && e.RunID == cur.ID
	})
	if err != nil {
		r.log().Warn("room log unreadable for run timings", "task.id", t.Name, "run.id", cur.ID, "err", err)
		return
	}
	rt, ok := rooms.LastRunTimings(evs, cur.ID)
	if !ok {
		return
	}
	cur.Timings = toRunTimings(rt)
	for phase, secs := range rt.Phases {
		p, d := phase, time.Duration(secs)*time.Second
		record(ctx, func(ctx context.Context) { r.Metrics.RunPhase(ctx, role, p, d) })
	}
	if rt.CheckRuns > 0 {
		n := rt.CheckRuns
		record(ctx, func(ctx context.Context) { r.Metrics.CheckRuns(ctx, role, n) })
	}
	if conv, hasConv := rt.Phases["conversation"]; hasConv && conv > 0 && rt.Steps > 0 {
		perStep := float64(conv) / float64(rt.Steps)
		model := run.Model
		record(ctx, func(ctx context.Context) { r.Metrics.RunStep(ctx, role, model, perStep) })
	}
}

// recordReady latches PullRequestRef.ReadyAt once at the A1 instant (first reviewer approve on the
// current head or first PR-bearing AwaitingHuman) and records time_to_ready_seconds.
func (r *Reconciler) recordReady(ctx context.Context, t *v1alpha1.Task, pr *forge.PR) {
	ref := t.Status.PullRequest
	if ref == nil || ref.ReadyAt != nil {
		return
	}
	size := "other"
	if pr != nil {
		size = sizeBucket(pr.ChangedLines())
	} else if got, err := r.readPR(ctx, t); err == nil {
		size = sizeBucket(got.ChangedLines())
	}
	now := metav1.NewTime(r.Now())
	ref.ReadyAt = &now
	wf := workflowLabel(t)
	d := now.Sub(t.CreationTimestamp.Time)
	record(ctx, func(ctx context.Context) { r.Metrics.TimeToReady(ctx, wf, size, d) })
}

// recordMerged records time_to_merge_seconds once when a pull request merges.
func (r *Reconciler) recordMerged(ctx context.Context, t *v1alpha1.Task, pr forge.PR, how string) {
	ref := t.Status.PullRequest
	if ref == nil || ref.MergedAt == nil {
		return
	}
	wf := workflowLabel(t)
	size := sizeBucket(pr.ChangedLines())
	d := ref.MergedAt.Sub(t.CreationTimestamp.Time)
	record(ctx, func(ctx context.Context) { r.Metrics.TimeToMerge(ctx, wf, size, how, d) })
}
