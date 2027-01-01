// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"maps"
	"slices"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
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
// list.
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
			} else if work != v1alpha1.WorkDone {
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

// work is what became of the issue k, from its tasks and from how GitHub says it was closed. A revert that a
// person made with GitHub's button is in neither, so it does not show here.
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
