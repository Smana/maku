// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectstart"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/summary"
)

const (
	// maxNamed is how many issues a reason names; the rest are counted.
	maxNamed = 3
	// kindNotStarted is the one status kind that no room has: there is no room yet.
	kindNotStarted = "not-started"
)

// steps are the project's steps, empty, each with its number and its state. An issue that is apart is in none.
func steps(members []v1alpha1.ProjectMember, places []projectorder.Place, apart []bool) []projectwire.Step {
	last := 0
	for _, at := range places {
		last = max(last, at.Step)
	}
	out := make([]projectwire.Step, last)
	for i := range out {
		out[i] = projectwire.Step{Number: i + 1, State: projectwire.StepDone, Members: []projectwire.Member{}}
	}
	for i, m := range members {
		if !finished(m) && !apart[i] {
			out[places[i].Step-1].State = projectwire.StepLater
		}
	}
	if i := slices.IndexFunc(out, func(s projectwire.Step) bool { return s.State == projectwire.StepLater }); i >= 0 {
		out[i].State = projectwire.StepNow
	}
	return out
}

// workOf is what became of m. A mirror from before the factory kept it has only how the issue was closed.
func workOf(m v1alpha1.ProjectMember) string {
	return cmp.Or(m.Work, v1alpha1.WorkOf(time.Time{}, time.Time{}, time.Time{}, m.State == v1alpha1.ProjectClosed, time.Time{}, m.StateReason))
}

// finished reports whether nothing is left to do on m.
func finished(m v1alpha1.ProjectMember) bool {
	work := workOf(m)
	return work == v1alpha1.WorkDone || work == v1alpha1.WorkDropped
}

// started reports whether a task works on m, whatever m comes after.
func started(m v1alpha1.ProjectMember) bool {
	return slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && !t.Waiting })
}

func settled(m projectwire.Member) bool {
	return m.Reason == projectwire.ReasonDone || m.Reason == projectwire.ReasonDropped
}

// standing is why member i of p stands where it does, the first of projectwire's reasons that holds, and v's words
// for it. at is its place in the order; out is the member on the wire, whose status is still its room's.
func standing(p *v1alpha1.Project, i int, at projectorder.Place, out projectwire.Member, v Viewer) (string, *projectwire.Status) {
	m := p.Status.Members[i]
	say := func(kind, icon, text string) *projectwire.Status {
		return &projectwire.Status{Kind: kind, Icon: icon, Text: text}
	}
	room := func(kind, icon, text string) *projectwire.Status { return cmp.Or(out.Status, say(kind, icon, text)) }
	switch work := workOf(m); {
	case work == v1alpha1.WorkDone:
		return projectwire.ReasonDone, say(summary.KindDone, "✓", howDone(out))
	case work == v1alpha1.WorkDropped && m.StateReason == "duplicate":
		return projectwire.ReasonDropped, say(summary.KindStopped, "■", "Closed as a duplicate")
	case work == v1alpha1.WorkDropped:
		return projectwire.ReasonDropped, say(summary.KindStopped, "■", "Closed as not planned")
	case out.NeedsYou:
		return projectwire.ReasonNeedsYou, room(summary.KindWaitingYou, "⏳", "Needs you")
	case worked(p, m):
		return projectwire.ReasonRunning, room(summary.KindRunning, "●", "Running")
	}
	why := projectstart.Why(p, i, at)
	if slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && t.Start == nil }) {
		why = at.Why // started by hand: only its links hold it back
	}
	switch why {
	case projectwire.ReasonNotStarted:
		return unstarted(m, room, say)
	case projectwire.ReasonCircle, projectwire.ReasonHidden, projectwire.ReasonBlocked, projectwire.ReasonRelease:
		if why == projectwire.ReasonRelease && !slices.ContainsFunc(at.By, func(b v1alpha1.ProjectBlocker) bool { return v.sees(b.Repository, b.Issue) }) {
			why = projectwire.ReasonBlocked // never leak release-waiting state when all blockers are unreadable
		}
		return why, say(summary.KindWaiting, "⏳", heldBy(m, at, v))
	case "":
		switch {
		case started(m):
			return projectwire.ReasonRunning, room(summary.KindRunning, "●", "Running")
		case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended }): // for an issue that is not in the project
			return projectwire.ReasonBlocked, room(summary.KindWaiting, "⏳", "Waits for another issue")
		}
		return projectwire.ReasonNext, say(summary.KindWaiting, "⏳", "Starting") // the factory takes a Start to GitHub within minutes
	}
	if text := heldByStart(p, m, why, v); text != "" {
		return why, say(summary.KindWaiting, "⏳", text)
	}
	return why, room(summary.KindWaiting, "⏳", "Its project's amount is used up")
}

// unstarted is why no work is on m, an issue that no Start speaks for.
func unstarted(m v1alpha1.ProjectMember, room, say func(kind, icon, text string) *projectwire.Status) (string, *projectwire.Status) {
	switch {
	case m.Project != "":
		return projectwire.ReasonNested, say(kindNotStarted, "○", "A project of its own")
	case m.Parent:
		return projectwire.ReasonParent, say(kindNotStarted, "○", "Its sub-issues do its work")
	case m.Work == v1alpha1.WorkReverted:
		return projectwire.ReasonStopped, say(summary.KindFailed, "✗", "Its change was reverted")
	case len(m.Tasks) > 0 && m.Tasks[0].Ended:
		return projectwire.ReasonStopped, room(summary.KindStopped, "■", "Its last task ended")
	}
	return projectwire.ReasonNotStarted, say(kindNotStarted, "○", "Not started")
}

// howDone is the pull request that did the work, or how the issue was closed.
func howDone(m projectwire.Member) string {
	for _, pr := range m.PullRequests {
		if pr.State == "merged" {
			return "Merged in " + ref(m.Repository, pr.Repository, pr.Number)
		}
	}
	if m.State == v1alpha1.ProjectClosed {
		return "Closed as completed"
	}
	return "Done"
}

// heldBy is what holds m back, in words that name only what v may read.
func heldBy(m v1alpha1.ProjectMember, at projectorder.Place, v Viewer) string {
	if at.Why == projectwire.ReasonHidden {
		return "Waits for " + issues(int(m.HiddenBlockers), "Maku can't see")
	}
	var named []string
	var releases [][]v1alpha1.ProjectBlocker // by repository
	unread, after := 0, ""
	for _, b := range at.By {
		if !v.sees(b.Repository, b.Issue) {
			unread++
			continue
		}
		if b.ToRelease() {
			i := slices.IndexFunc(releases, func(of []v1alpha1.ProjectBlocker) bool { return strings.EqualFold(of[0].Repository, b.Repository) })
			if i < 0 {
				i, releases = len(releases), append(releases, nil)
			}
			releases[i] = append(releases[i], b)
			continue
		}
		name := ref(m.Repository, b.Repository, int(b.Issue))
		named = append(named, name)
		switch one := len(at.By) == 1; {
		case after != "":
		case b.Work == v1alpha1.WorkReverted && one:
			after = ": its change was reverted"
		case b.Work == v1alpha1.WorkReverted:
			after = ": the change of " + name + " was reverted"
		case b.Work == v1alpha1.WorkDropped && one:
			after = ": it was closed without being done"
		case b.Work == v1alpha1.WorkDropped:
			after = ": " + name + " was closed without being done"
		}
	}
	named = few(named, unread)
	for _, of := range releases {
		name, howFar := awaited(m.Repository, of, at.Shared)
		if named = append(named, name); len(at.By) == len(of) { // it waits for nothing else
			after = howFar
		}
	}
	list := projectwire.AndList(named)
	switch {
	case at.Why != projectwire.ReasonCircle:
		return "Waits for " + list + after
	case len(at.By) == 1:
		return list + " waits for itself"
	}
	return list + " wait for each other"
}

// few is names, or the first of them and how many more there are, then how many issues the viewer may not read.
func few(names []string, unread int) []string {
	if n := len(names) - maxNamed; n > 0 {
		names = append(names[:maxNamed], fmt.Sprintf("%d more", n))
	}
	if unread > 0 {
		names = append(names, issues(unread, "you can't see"))
	}
	return names
}

// issues counts issues nobody may name: "an issue you can't see", "2 issues you can't see".
func issues(n int, which string) string {
	if n == 1 {
		return "an issue " + which
	}
	return fmt.Sprintf("%d issues %s", n, which)
}

// ref names an issue or a pull request for someone reading about one in home: #12 in the same repository,
// web#12 or octo/lib#12 elsewhere.
func ref(home, repository string, number int) string {
	if strings.EqualFold(home, repository) {
		repository = ""
	}
	return projectwire.IssueName(home, repository, number)
}
