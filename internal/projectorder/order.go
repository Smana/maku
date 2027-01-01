// SPDX-License-Identifier: Apache-2.0

// Package projectorder is the order of a project's issues: the step each one is in, and what its links say holds
// it back. It is pure and reads the Project's members only, whoever looks, so the web page, `maku project`, the
// MCP tool and the factory tell one story. What a viewer may read of it is internal/projectview's.
package projectorder

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

// Place is where one issue stands.
type Place struct {
	// Step is one more than the highest step among the issues it comes after, 1 for one that comes after none.
	// Finished ones count, so a step keeps its number. Issues that wait for each other share theirs. One that
	// waits for a release comes after the issues that stand beside that release.
	Step int
	// Why is what holds it back: projectwire.ReasonCircle, ReasonHidden, ReasonBlocked or ReasonRelease, the
	// first that holds. Empty when nothing does, and for an issue that is finished.
	Why string
	// By are the issues to name: for a circle those on it, this one included, in the members' order; for
	// ReasonBlocked and ReasonRelease those that are not done, in the links' order.
	By []v1alpha1.ProjectBlocker
	// Shared is whether a release it waits for has to hold more than it waits for itself.
	Shared bool
	// Holds are the members it holds back, by index: those that come right after it.
	Holds []int
}

// Release is a version that a repository has to publish before issues of the others can start: one for each place
// in the order, however many issues it gathers and however many wait for it.
type Release struct {
	Repository string
	// Step is the one it comes before: the first with an issue that comes after it.
	Step int
	// Gathers are the issues it has to hold, by number, each with how far its release is.
	Gathers []v1alpha1.ProjectBlocker
	// Holds are the members that wait for it, by index.
	Holds []int

	level int
	after int // the member that comes after it, by index, before the releases of one place are one
}

// Order is each member's place, by index.
func Order(members []v1alpha1.ProjectMember) []Place {
	out, _ := order(members)
	return out
}

// Releases are the versions that members come after, from the first place to the last.
func Releases(members []v1alpha1.ProjectMember) []Release {
	_, out := order(members)
	return out
}

func finished(m v1alpha1.ProjectMember) bool {
	return m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped
}

func order(members []v1alpha1.ProjectMember) ([]Place, []Release) {
	at := map[string]int{}
	for i, m := range members {
		at[name(m.Repository, m.Issue)] = i
	}
	out := make([]Place, len(members))
	links, waits := make([][]int, len(members)), make([][]int, len(members)) // all of them, and those not done yet
	var releases []Release                                                   // what each member comes after, in links after the members
	for i, m := range members {
		from := map[string]int{} // the place in links of the release it comes after, by repository
		for _, b := range m.BlockedBy {
			before := i
			if b.Release != nil {
				repo := strings.ToLower(b.Repository)
				if _, seen := from[repo]; !seen {
					from[repo] = len(links)
					links = append(links, nil)
					links[i] = append(links[i], from[repo])
					releases = append(releases, Release{Repository: b.Repository, after: i})
				}
				before = from[repo]
				r := &releases[before-len(members)]
				r.Gathers = append(r.Gathers, b)
			}
			j, member := at[name(b.Repository, b.Issue)]
			if member {
				links[before] = append(links[before], j)
			}
			if member && !finished(m) && b.Work != v1alpha1.WorkDone {
				waits[i], out[j].Holds = append(waits[i], j), append(out[j].Holds, i)
			}
			if !finished(m) && !b.Done() {
				out[i].By = append(out[i].By, b)
				if out[i].Why = projectwire.ReasonBlocked; !slices.ContainsFunc(out[i].By, func(b v1alpha1.ProjectBlocker) bool { return !b.ToRelease() }) {
					out[i].Why = projectwire.ReasonRelease
				}
			}
		}
		if !finished(m) && m.HiddenBlockers > 0 {
			out[i].Why, out[i].By = projectwire.ReasonHidden, nil
		}
	}

	levels := levelsOf(links)
	steps := slices.Compact(slices.Sorted(slices.Values(levels[:len(members)]))) // a release has a level, and no step
	behind := reach(waits)
	for i := range members {
		step, _ := slices.BinarySearch(steps, levels[i])
		out[i].Step = step + 1
		if !behind[i][i] {
			continue
		}
		out[i].Why, out[i].By = projectwire.ReasonCircle, nil
		for j, m := range members {
			if behind[i][j] && behind[j][i] {
				out[i].By = append(out[i].By, v1alpha1.ProjectBlocker{Repository: m.Repository, Issue: m.Issue, Work: m.Work})
			}
		}
	}
	for i := range releases {
		releases[i].level = levels[len(members)+i]
	}
	return out, gather(releases, members, out)
}

// gather makes one release of those of a repository that stand at the same level, and marks the places whose
// release has to hold more than they wait for.
func gather(each []Release, members []v1alpha1.ProjectMember, places []Place) []Release {
	slices.SortStableFunc(each, func(a, b Release) int {
		return cmp.Or(cmp.Compare(a.level, b.level), strings.Compare(strings.ToLower(a.Repository), strings.ToLower(b.Repository)))
	})
	left := func(r Release) (n int) {
		for _, b := range r.Gathers {
			if !b.Done() {
				n++
			}
		}
		return n
	}
	var out []Release
	in := make([]int, len(each))
	for i, r := range each {
		if last := len(out) - 1; last < 0 || out[last].level != r.level || !strings.EqualFold(out[last].Repository, r.Repository) {
			out = append(out, Release{Repository: r.Repository, level: r.level, Step: places[r.after].Step})
		}
		in[i] = len(out) - 1
		all := &out[in[i]]
		all.Step = min(all.Step, places[r.after].Step)
		if !finished(members[r.after]) && left(r) > 0 {
			all.Holds = append(all.Holds, r.after)
		}
		for _, b := range r.Gathers {
			switch j := slices.IndexFunc(all.Gathers, func(had v1alpha1.ProjectBlocker) bool { return had.Issue == b.Issue }); {
			case j < 0:
				all.Gathers = append(all.Gathers, b)
			case b.Done(): // nobody asks again for an issue that has begun, so what it was told may be older
				all.Gathers[j] = b
			}
		}
		slices.SortFunc(all.Gathers, func(a, b v1alpha1.ProjectBlocker) int { return cmp.Compare(a.Issue, b.Issue) })
	}
	for i, r := range each {
		if n := left(r); n > 0 && n < left(out[in[i]]) {
			places[r.after].Shared = true
		}
	}
	return out
}

// levelsOf is how far each node of links is: one more than the highest among those it leads to, 1 for one that
// leads to none. Those that lead to each other share theirs.
func levelsOf(links [][]int) []int {
	out, after := make([]int, len(links)), reach(links)
	var level func(i int) int
	level = func(i int) int {
		if out[i] == 0 {
			out[i] = 1
			for j := range links {
				if after[i][j] && !after[j][i] { // not on a circle with it: this ends
					out[i] = max(out[i], level(j)+1)
				}
			}
		}
		return out[i]
	}
	for i := range links {
		level(i)
	}
	return out
}

// reach is, for each i, every j its links lead to, directly or through others: itself only on a circle.
func reach(links [][]int) [][]bool {
	out := make([][]bool, len(links))
	for i := range links {
		out[i] = make([]bool, len(links))
		for next := slices.Clone(links[i]); len(next) > 0; {
			j := next[len(next)-1]
			next = next[:len(next)-1]
			if !out[i][j] {
				out[i][j] = true
				next = append(next, links[j]...)
			}
		}
	}
	return out
}

// name is an issue across repositories; GitHub compares their names without case.
func name(repository string, issue int32) string {
	return fmt.Sprintf("%s#%d", strings.ToLower(repository), issue)
}
