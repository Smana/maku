// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/dependency"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/releases"
)

// maxBlockers is how many blockers a member keeps, the Project CRD's bound and GitHub's page.
const maxBlockers = 50

// blockers reads what blocks t's members, by the member's node id. Each repository that has a blocked member
// costs one point of its hourly GraphQL allowance a pass, and a project with no link costs nothing. A failed
// read fails the pass, as in the walk: a page that forgot a link would say an issue is ready.
func (p *Poller) blockers(ctx context.Context, t tree) (map[string][]forge.Blocker, error) {
	ids := map[string][]string{}
	for _, m := range t.members {
		if s := t.subs[keyOf(m.Repository, int(m.Issue))]; s.Blockers > 0 {
			ids[m.Repository] = append(ids[m.Repository], s.NodeID)
		}
	}
	out := map[string][]forge.Blocker{}
	for _, repo := range slices.Sorted(maps.Keys(ids)) {
		f, ok := p.Forges(repo)
		if !ok {
			return nil, errNoForge
		}
		by, err := f.Blockers(ctx, ids[repo])
		if err != nil {
			return nil, err
		}
		maps.Copy(out, by)
	}
	return out, nil
}

// settle fills what became of each member of t and what it comes after: by, GitHub's links, then the members
// its task waits for (spec.dependsOn), the order a handoff wrote. A blocker in a repository this factory does
// not serve is counted, never named, unless it was closed as completed; so is one GitHub counts and does not
// list. Completed is not enough where the repository's file was not read yet: it may publish releases.
func settle(t tree, by map[string][]forge.Blocker, ps *pass) {
	at := map[key]int{}
	for i := range t.members {
		m := &t.members[i]
		k := keyOf(m.Repository, int(m.Issue))
		at[k] = i
		m.Work = ps.work(k, m.State, m.StateReason, t.subs[k].ClosedAt)
	}
	for i := range t.members {
		m := &t.members[i]
		k := keyOf(m.Repository, int(m.Issue))
		listed := by[t.subs[k].NodeID]
		hidden := max(t.subs[k].Blockers-len(listed), 0)
		seen := map[key]bool{}
		add := func(repo string, number int, work string) {
			b := keyOf(repo, number)
			if j, ok := at[b]; ok {
				work = t.members[j].Work
			}
			switch {
			case seen[b]:
			case len(m.BlockedBy) == maxBlockers:
				hidden++
			default:
				m.BlockedBy = append(m.BlockedBy, v1alpha1.ProjectBlocker{Repository: repo, Issue: int32(number), Work: work}) //nolint:gosec // an issue number, GitHub's int32
			}
			seen[b] = true
		}
		for _, b := range listed {
			work := ps.work(keyOf(b.Repository, b.Number), b.State, b.StateReason, b.ClosedAt)
			if repo, ok := ps.servedName(b.Repository); ok {
				add(repo, b.Number, work)
			} else if work != v1alpha1.WorkDone || ps.unread[strings.ToLower(b.Repository)] {
				hidden++
			}
		}
		for _, task := range ps.live[k] {
			for _, n := range task.Spec.DependsOn {
				if _, ok := at[keyOf(m.Repository, int(n))]; ok {
					add(m.Repository, int(n), "")
				}
			}
		}
		m.HiddenBlockers = int32(hidden) //nolint:gosec // at most what GitHub counts and lists
	}
}

// across asks again about each blocker that reads as done in another repository than the issue it holds back. A
// revert made with GitHub's button is in no task, and the check before a start looks for one in its own repository
// only: of another one it takes what the Project says, so that two readers never disagree. Nobody asks for an
// issue that has begun.
func (p *Poller) across(ctx context.Context, ps *pass, members []v1alpha1.ProjectMember) error {
	ask := map[string][]int{}
	for _, m := range members {
		begun := slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && !t.Waiting })
		if begun || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped {
			continue
		}
		for _, b := range m.BlockedBy {
			if n := int(b.Issue); b.Work == v1alpha1.WorkDone && !strings.EqualFold(b.Repository, m.Repository) && !slices.Contains(ask[b.Repository], n) {
				ask[b.Repository] = append(ask[b.Repository], n)
			}
		}
	}
	for _, repo := range slices.Sorted(maps.Keys(ask)) {
		f, ok := p.Forges(repo)
		if !ok {
			return errNoForge
		}
		r := dependency.Reader{Forge: f, Repository: repo, Tasks: ps.tasks, Now: ps.now}
		issues, err := r.Read(ctx, ask[repo])
		if err == nil {
			err = r.Reverts(ctx, issues)
		}
		if err != nil {
			return err
		}
		done := map[int]releases.Work{}
		for _, i := range issues {
			if i.Why != "" {
				undo(members, keyOf(repo, i.Number), i.Why)
			} else {
				done[i.Number] = releases.Work{Commit: i.Commit, At: i.At}
			}
		}
		if !ps.asked {
			if err := p.released(ctx, ps, f, members, repo, done); err != nil {
				return err
			}
		}
	}
	return nil
}

// undo writes on every row of k that its work is not done after all, and why.
func undo(members []v1alpha1.ProjectMember, k key, why string) {
	work := ""
	if why == v1alpha1.WaitDropped || why == v1alpha1.WaitReverted {
		work = why
	}
	for i := range members {
		m := &members[i]
		if keyOf(m.Repository, int(m.Issue)) == k {
			m.Work = work
		}
		for j := range m.BlockedBy {
			if b := &m.BlockedBy[j]; keyOf(b.Repository, int(b.Issue)) == k {
				b.Work = work
				if b.Release != nil && b.Release.State == v1alpha1.ReleaseDone { // what is done again is in another version
					b.Release = &v1alpha1.ProjectRelease{State: v1alpha1.ReleaseWaiting}
				}
			}
		}
	}
}

// work is what became of the issue k, from its tasks and from how GitHub says it was closed. A revert made
// with GitHub's button is in neither: across looks for one, and so does the check before a start.
func (ps *pass) work(k key, st, reason string, closedAt time.Time) string {
	var merged, reverted, begun time.Time
	last := func(at *time.Time, t time.Time) {
		if t.After(*at) {
			*at = t
		}
	}
	for _, t := range ps.live[k] {
		at := v1alpha1.MergedAt(t, ps.now)
		if at.IsZero() {
			last(&begun, t.CreationTimestamp.Time)
		}
		last(&merged, at)
		last(&reverted, v1alpha1.RevertedAt(t, ps.now))
	}
	return v1alpha1.WorkOf(merged, reverted, begun, state(st) == v1alpha1.ProjectClosed, closedAt, reason)
}
