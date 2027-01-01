// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"fmt"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectstart"
	"github.com/Smana/maku/internal/projectwire"
)

// askDropped is the id of a task's need when an issue it waited for was dropped: the factory's reason code.
const askDropped = "dependency_dropped"

// mayStart reports whether v may start tasks in a repository. Without the consumer's answers, in none.
func (v Viewer) mayStart(repository string) bool {
	return v.MayStart != nil && v.reads(repository) && v.MayStart(repository)
}

// StartRepos is every repository Filter asks MayStart about for p: its own, and those of the issues left to start.
func StartRepos(p v1alpha1.Project) []string {
	out := []string{p.Spec.Repository}
	for i, m := range p.Status.Members {
		if projectstart.Startable(&p, i) && !slices.ContainsFunc(out, func(r string) bool { return strings.EqualFold(r, m.Repository) }) {
			out = append(out, m.Repository)
		}
	}
	return out
}

// runs reports whether a Start of p is in force: its amount is approved, and nobody stopped the project since.
func runs(p *v1alpha1.Project) bool { return projectstart.Approved(p.Status.Record) > 0 }

// decide puts on view what p's Starts approved and how far it went, who paused it, what the next Start would begin,
// and whether v may do any of it.
func decide(view *projectwire.View, p *v1alpha1.Project, places []projectorder.Place, v Viewer) {
	rec := p.Status.Record
	view.MayControl = v.mayStart(p.Spec.Repository)
	if runs(p) && v.knowsAmounts(p) {
		more, _ := projectstart.Short(p)
		view.Amount = &projectwire.Amount{ApprovedMicroUSD: projectstart.Approved(rec), SpentMicroUSD: p.Status.SpentMicroUSD,
			LeftMicroUSD: projectstart.Left(rec, p.Status.HeldMicroUSD), MoreMicroUSD: more}
		if more > 0 && view.MayControl {
			view.NeedsYou++
		}
	}
	if rec != nil && rec.Paused != nil {
		view.Paused = &projectwire.Act{By: rec.Paused.By, At: rec.Paused.At.UTC()}
	}
	for i := range p.Status.Members {
		m := p.Status.Members[i]
		if (view.MayControl || v.sees(m.Repository, m.Issue)) && pending(p, i, places[i]) {
			view.Pending++
		}
	}
	if p.Status.State != v1alpha1.ProjectClosed {
		view.Start = nextStart(p, v)
	}
}

// nextStart is what v's Start would begin, and what somebody else has to start. nil when v sees nothing to start.
func nextStart(p *v1alpha1.Project, v Viewer) *projectwire.Start {
	issues, microUSD, others := projectstart.Next(p, v.mayStart)
	out := &projectwire.Start{Issues: make([]projectwire.StartIssue, 0, len(issues)), AmountMicroUSD: microUSD}
	for _, i := range issues {
		out.Issues = append(out.Issues, projectwire.StartIssue{Repository: i.Repository, Issue: int(i.Issue)})
	}
	for i := 0; others > 0 && i < len(p.Status.Members); i++ {
		m := &p.Status.Members[i]
		if !projectstart.Startable(p, i) || v.mayStart(m.Repository) || !v.sees(m.Repository, m.Issue) {
			continue
		}
		at := slices.IndexFunc(out.Others, func(o projectwire.StartOthers) bool { return strings.EqualFold(o.Repository, m.Repository) })
		if at < 0 {
			at, out.Others = len(out.Others), append(out.Others, projectwire.StartOthers{Repository: m.Repository})
		}
		out.Others[at].Issues++
	}
	if len(out.Issues) == 0 && len(out.Others) == 0 {
		return nil
	}
	return out
}

// pending reports whether a Start approved member i of p and no work has begun on it.
func pending(p *v1alpha1.Project, i int, at projectorder.Place) bool {
	m := p.Status.Members[i]
	if finished(m) || worked(p, m) {
		return false
	}
	why := projectstart.Why(p, i, at)
	return why != projectwire.ReasonNotStarted && (why != "" || !started(m))
}

// worked reports whether a task is at work on m that the Start in force did not begin: someone started it by hand, or
// the project was stopped since.
func worked(p *v1alpha1.Project, m v1alpha1.ProjectMember) bool {
	start := projectstart.Covering(p.Status.Record, m.Repository, m.Issue)
	return slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool {
		return !t.Ended && !t.Waiting && (start == nil || !t.Start.Equal(&start.At))
	})
}

// heldByStart is what keeps an approved issue m of p from starting, in words: one of the reasons that come from the
// Start and not from a link.
func heldByStart(p *v1alpha1.Project, m v1alpha1.ProjectMember, why string, v Viewer) string {
	switch rec := p.Status.Record; why {
	case projectwire.ReasonPaused:
		if p.Status.State == v1alpha1.ProjectClosed {
			return "Held back: the project's issue is closed"
		}
		return "Paused by @" + rec.Paused.By
	case projectwire.ReasonAmount:
		if !v.knowsAmounts(p) {
			break
		}
		left := fmt.Sprintf("%s of %s left", usd(projectstart.Left(rec, p.Status.HeldMicroUSD)), usd(projectstart.Approved(rec)))
		if p.Status.HeldMicroUSD > p.Status.SpentMicroUSD { // a running task counts at its full cap
			left += " until running work ends"
		}
		return left
	case projectwire.ReasonTomorrow:
		switch n := p.Status.TasksPerDay; {
		case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && t.Reason == v1alpha1.WaitingDailyBudget }):
			return "Starts tomorrow: today's budget is spent"
		case n == 1:
			return "Starts tomorrow: today's one task is used"
		case n > 1:
			return fmt.Sprintf("Starts tomorrow: today's %d tasks are used", n)
		}
		return "Starts tomorrow: today's tasks are used"
	case projectwire.ReasonNext:
		return "Next in line"
	}
	return ""
}

// knowsAmounts reports whether v may know what p's tasks cost together: with a member they may not read, only whoever
// controls the project may.
func (v Viewer) knowsAmounts(p *v1alpha1.Project) bool {
	return v.mayStart(p.Spec.Repository) || !slices.ContainsFunc(p.Status.Members, func(m v1alpha1.ProjectMember) bool { return !v.sees(m.Repository, m.Issue) })
}

// askOnce leaves one need for each dropped issue, on the first task that asks about it, and says how many issues wait
// behind it. Every task that came right after that issue asks in its own room.
func askOnce(p *v1alpha1.Project, places []projectorder.Place, v Viewer, members []*projectwire.Member) {
	asked := map[string]bool{}
	for i, m := range members {
		if m == nil || m.Need == nil || m.Need.ID != askDropped {
			continue
		}
		b := slices.IndexFunc(places[i].By, func(b v1alpha1.ProjectBlocker) bool { return b.Work == v1alpha1.WorkDropped })
		if b < 0 {
			continue
		}
		dropped := places[i].By[b]
		key := fmt.Sprintf("%s#%d", strings.ToLower(dropped.Repository), dropped.Issue)
		if asked[key] {
			m.Need, m.NeedsYou = nil, false
			continue
		}
		asked[key] = true
		name := "An issue you can't see"
		if v.sees(dropped.Repository, dropped.Issue) {
			name = projectwire.IssueName(p.Spec.Repository, dropped.Repository, int(dropped.Issue))
		}
		n := behind(p, places, v, dropped)
		words := "issues wait"
		if n == 1 {
			words = "issue waits"
		}
		need := *m.Need
		need.Text = fmt.Sprintf("%s was dropped, and %d %s behind it", name, n, words)
		m.Need, m.WaitedBy = &need, 0
	}
}

// behind counts the issues v sees that come after b, directly or through others, and have not started.
func behind(p *v1alpha1.Project, places []projectorder.Place, v Viewer, b v1alpha1.ProjectBlocker) int {
	after := map[int]bool{}
	var next []int
	for i, at := range places {
		if slices.ContainsFunc(at.By, func(o v1alpha1.ProjectBlocker) bool {
			return strings.EqualFold(o.Repository, b.Repository) && o.Issue == b.Issue
		}) {
			next = append(next, i)
		}
	}
	n := 0
	for len(next) > 0 {
		i := next[len(next)-1]
		next = next[:len(next)-1]
		if after[i] {
			continue
		}
		after[i] = true
		if m := p.Status.Members[i]; v.sees(m.Repository, m.Issue) && !started(m) {
			n++
		}
		next = append(next, places[i].Holds...)
	}
	return n
}

// usd is an amount to the cent.
func usd(micro int64) string {
	cents := (micro + 5000) / 10000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
