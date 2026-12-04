// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"time"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/skills"
)

// skillPinTimeout bounds the default-branch read and the broker's store together: past it the run
// starts without skills, as it does without lessons when recall fails.
const skillPinTimeout = 10 * time.Second

// SkillReader reads the run skills a role is offered on a repository's default branch;
// *skillpin.Reader implements it.
type SkillReader interface {
	Pin(ctx context.Context, repository, role string) (skills.Pin, error)
}

// SkillPinStore keeps a run's pin on the broker; *rooms.Client implements it.
type SkillPinStore interface {
	PinSkills(ctx context.Context, in rooms.SkillPinRequest) (rooms.SkillPinResult, error)
}

var _ SkillPinStore = (*rooms.Client)(nil)

// pinSkills reads s's skills on the default branch and stores the pin on the broker before the claim
// exists (skills for task runs, D8). The run is offered skills only when the broker answers with at
// least one: s then carries the commit, which :8090 reads off the claim. Any failure is logged and
// the run starts without skills.
func (r *Reconciler) pinSkills(ctx context.Context, t *v1alpha1.Task, s *runs.Spec) {
	if r.Skills == nil || r.SkillPins == nil || !skills.ForRun(s.Role, s.Persona) || t.Status.RoomRef == "" {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, skillPinTimeout)
	defer cancel()
	pin, err := r.Skills.Pin(pctx, t.Spec.Repository, s.Role)
	if err != nil {
		r.log().Warn("run skills not read; the run starts without skills", "task.id", t.Name, "run.id", s.RunID, "role", s.Role, "err", err)
		pin = skills.Pin{Outcome: skills.OutcomeUnavailable}
	}
	record(ctx, func(ctx context.Context) { r.Metrics.SkillRead(ctx, pin.Outcome) })
	res, err := r.SkillPins.PinSkills(pctx, rooms.SkillPinRequest{RoomID: t.Status.RoomRef, RunID: s.RunID,
		Repository: t.Spec.Repository, Role: s.Role, Pin: pin})
	if err != nil {
		r.log().Warn("run skills not stored on the broker; the run starts without skills", "task.id", t.Name, "run.id", s.RunID, "err", err)
		return
	}
	if res.Outcome == skills.OutcomePinned && len(res.Offered) > 0 && skills.ValidCommit(res.Commit) {
		s.SkillsCommit = res.Commit
	}
}

// implementerSkills are the skills an implementer of t would be offered now, for the scoper's brief
// to name (trial 1, finding 1). It reads, never pins: the scoper itself is offered nothing. Any
// failure is logged and the brief lists none.
func (r *Reconciler) implementerSkills(ctx context.Context, t *v1alpha1.Task) []skills.Entry {
	if r.Skills == nil {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, skillPinTimeout)
	defer cancel()
	pin, err := r.Skills.Pin(pctx, t.Spec.Repository, "implementer")
	if err != nil {
		r.log().Warn("the implementer's skills not read; the scoper's brief lists none", "task.id", t.Name, "err", err)
		return nil
	}
	return pin.Offered()
}
