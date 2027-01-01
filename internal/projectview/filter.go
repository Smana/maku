// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectstart"
	"github.com/Smana/maku/internal/projectwire"
)

// Viewer is what one caller may read. An admin reads every repository; anyone else reads the
// repositories CanRead answers true for. The consumer resolves each repository once per request
// and hands the answers over, so the filter stays pure: a missing login, a refusal and a failed
// check all arrive as false.
type Viewer struct {
	Admin   bool
	CanRead func(repository string) bool
	// Hides, when set, holds back an issue of a repository the viewer reads, as if it did not.
	Hides func(repository string, issue int32) bool
	// MayStart is where the viewer may start tasks, asked for StartRepos' repositories alone. nil: nowhere.
	MayStart func(repository string) bool
	// CanRelease answers true for a repository where the viewer may push a tag, and so make a release. Nil, or
	// false when nobody can tell, makes a release a fact and not something to do.
	CanRelease func(repository string) bool
	// title, when set, is the name of an issue that has no number yet: one of a plan.
	title func(issue int32) string
}

// reads fails closed: no repository, or no check, reads nothing.
func (v Viewer) reads(repository string) bool {
	if v.Admin {
		return true
	}
	return repository != "" && v.CanRead != nil && v.CanRead(repository)
}

// sees reports whether v may read one issue. Of one it may not, no number and no title leaves this package.
func (v Viewer) sees(repository string, issue int32) bool {
	return v.reads(repository) && (v.Hides == nil || !v.Hides(repository, issue))
}

// name is how the words for v name b in a sentence about home's issues.
func (v Viewer) name(home string, b v1alpha1.ProjectBlocker) string {
	if v.title != nil {
		return "“" + v.title(b.Issue) + "”"
	}
	return ref(home, b.Repository, int(b.Issue))
}

// Live is what only a live room knows of a task, keyed by room id in Filter's argument: its
// status line, whether it waits on the viewer and what for, and who started the task.
type Live struct {
	Status   *projectwire.Status
	NeedsYou bool
	Need     *projectwire.Need
	Author   string
}

// Filter is p as v may read it, and whether v may read it at all. Without read on the umbrella's
// repository the project does not exist for v: the zero View and false. A member v may not read is
// counted in Restricted and never listed; progress, needs-you, the steps and the groups cover the
// visible members only, and the cost is withheld while any member is restricted. The steps come from
// every member (projectorder.Order), so their numbers are the same for everyone. Groups lead with the
// umbrella's repository, then go by name; members keep the factory's order. live holds the rooms the
// consumer could read for v, keyed by room id.
func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.View, bool) {
	if !v.reads(p.Spec.Repository) {
		return projectwire.View{}, false
	}
	view := projectwire.View{Schema: projectwire.Schema, ID: p.Name, Title: titleOf(p), URL: p.Status.URL,
		Repository: p.Spec.Repository, Issue: int(p.Spec.Issue), State: stateOf(p),
		ClosedAt: timeOf(p.Status.ClosedAt), ObservedAt: timeOf(p.Status.ObservedAt),
		Unserved: int(p.Status.Unserved), Truncated: int(p.Status.Truncated), Groups: []projectwire.Group{}}
	at := map[string]int{} // a repository's index in view.Groups
	places := projectorder.Order(p.Status.Members)
	members, apart := make([]*projectwire.Member, len(places)), make([]bool, len(places)) // nil for one v may not read
	for k, m := range p.Status.Members {
		apart[k] = runs(&p) && projectstart.Startable(&p, k)
		if !v.sees(m.Repository, m.Issue) {
			continue
		}
		out := memberOf(m, v, live)
		for _, j := range places[k].Holds {
			if next := p.Status.Members[j]; v.sees(next.Repository, next.Issue) && !started(next) {
				out.WaitedBy++
			}
		}
		members[k] = &out
	}
	askOnce(&p, places, v, members)
	for k, out := range members {
		if out != nil {
			out.Reason, out.Status = standing(&p, k, places[k], *out, v)
		}
	}
	view.Steps = steps(p.Status.Members, places, apart)
	var cost int64
	for k, m := range p.Status.Members {
		step, out := &view.Steps[places[k].Step-1], members[k]
		switch {
		case out == nil && apart[k]:
			view.Restricted++
			continue
		case out == nil:
			view.Restricted++
			step.Restricted++
			continue
		case apart[k]:
			view.NotStarted = append(view.NotStarted, *out)
		default:
			step.Members = append(step.Members, *out)
		}
		view.Progress.Total++
		if finished(m) {
			view.Progress.Done++
		}
		if out.NeedsYou {
			view.NeedsYou++
		}
		cost += out.CostMicroUSD
		i, seen := at[m.Repository]
		if !seen {
			i = len(view.Groups)
			at[m.Repository] = i
			view.Groups = append(view.Groups, projectwire.Group{Repository: m.Repository})
		}
		view.Groups[i].Members = append(view.Groups[i].Members, *out)
	}
	view.Steps = slices.DeleteFunc(view.Steps, func(s projectwire.Step) bool { return len(s.Members) == 0 && s.Restricted == 0 })
	slices.SortStableFunc(view.Groups, func(a, b projectwire.Group) int {
		if home := cmp.Compare(rank(a.Repository != p.Spec.Repository), rank(b.Repository != p.Spec.Repository)); home != 0 {
			return home
		}
		return cmp.Compare(a.Repository, b.Repository)
	})
	for i := range view.Steps {
		slices.SortStableFunc(view.Steps[i].Members, func(a, b projectwire.Member) int { return cmp.Compare(rank(settled(a)), rank(settled(b))) })
	}
	addReleases(&p, places, apart, v, &view)
	if view.Restricted == 0 {
		view.CostMicroUSD = &cost
	}
	decide(&view, &p, places, v)
	return view, true
}

// RowOf is view as a row of the index.
func RowOf(view projectwire.View) projectwire.Row {
	return projectwire.Row{ID: view.ID, Title: view.Title, URL: view.URL, Repository: view.Repository, Issue: view.Issue,
		State: view.State, Repositories: len(view.Groups), Progress: view.Progress, NeedsYou: view.NeedsYou,
		Open: view.Progress.Total - view.Progress.Done, Following: view.Following}
}

// RefFor maps each room to the project v may see it in: every task of every member v reads, in
// every project whose umbrella v reads. A room's id is its task's name. An open project wins a
// room over a closed one, then the lower id does.
func RefFor(projects []v1alpha1.Project, v Viewer) map[string]projectwire.Ref {
	ordered := slices.Clone(projects)
	slices.SortStableFunc(ordered, func(a, b v1alpha1.Project) int {
		if open := cmp.Compare(rank(stateOf(a) == v1alpha1.ProjectClosed), rank(stateOf(b) == v1alpha1.ProjectClosed)); open != 0 {
			return open
		}
		return cmp.Compare(a.Name, b.Name)
	})
	refs := map[string]projectwire.Ref{}
	for i := range ordered {
		p := &ordered[i]
		if !v.reads(p.Spec.Repository) {
			continue
		}
		ref := projectwire.Ref{ID: p.Name, Title: titleOf(*p)}
		for _, m := range p.Status.Members {
			if !v.sees(m.Repository, m.Issue) {
				continue
			}
			for _, t := range m.Tasks {
				if _, taken := refs[t.Name]; !taken {
					refs[t.Name] = ref
				}
			}
		}
	}
	return refs
}

// memberOf is m on the wire, as v may read it: a pull request in a repository v cannot read is left out. Its
// room is its newest task's; its cost is the sum of its tasks'; it needs the viewer when any of its tasks'
// rooms does, since an older task can still hold a merge.
func memberOf(m v1alpha1.ProjectMember, v Viewer, live map[string]Live) projectwire.Member {
	out := projectwire.Member{Repository: m.Repository, Issue: int(m.Issue), Title: m.Title, URL: m.URL, State: m.State, Project: m.Project}
	for i, t := range m.Tasks {
		out.CostMicroUSD += t.CostMicroUSD
		l, ok := live[t.Name]
		if i == 0 {
			out.Room = t.Name
			if ok {
				out.Status = l.Status
				out.Author = l.Author
			}
		}
		if ok && l.NeedsYou && !out.NeedsYou {
			out.NeedsYou, out.Need = true, l.Need
		}
	}
	for _, pr := range m.PullRequests {
		if v.reads(pr.Repository) {
			out.PullRequests = append(out.PullRequests, projectwire.PullRequest{Repository: pr.Repository, Number: int(pr.Number),
				State: pr.State, URL: pr.URL})
		}
	}
	return out
}

// titleOf is the umbrella's title, or owner/name#N before the first sync wrote one.
func titleOf(p v1alpha1.Project) string {
	if p.Status.Title != "" {
		return p.Status.Title
	}
	return fmt.Sprintf("%s#%d", p.Spec.Repository, p.Spec.Issue)
}

// stateOf is the umbrella's state: open until a sync says closed.
func stateOf(p v1alpha1.Project) string {
	if p.Status.State == v1alpha1.ProjectClosed {
		return v1alpha1.ProjectClosed
	}
	return v1alpha1.ProjectOpen
}

func timeOf(t *metav1.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// rank orders false before true.
func rank(b bool) int {
	if b {
		return 1
	}
	return 0
}
