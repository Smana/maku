// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"fmt"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectwire"
)

// Planned is an issue of a plan, with what its page does not show of it.
type Planned struct {
	projectwire.PlanIssue
	After   []int // the issues that it comes after, by index
	ToStart bool  // its start is still to come, and a Start may do it: not for one that someone filed by hand
}

// PlanOf is p with the steps of issues and the words around its Start. The steps and what stands between them are
// those its project will have, by the same rules and in the same words: only an issue's name is its title, for it
// has no number yet. releases is how a version of a repository is heard of, v1alpha1.ReleaseWaiting or
// v1alpha1.ReleaseUnseen, and empty where merged is enough.
func PlanOf(p projectwire.Plan, issues []Planned, releases func(repository string) string) projectwire.Plan {
	at, in := map[int]Planned{}, map[string]int{}
	for _, is := range issues {
		at[is.Index] = is
		in[strings.ToLower(is.Repository)]++
	}
	members := make([]v1alpha1.ProjectMember, len(issues))
	for i, is := range issues {
		m := v1alpha1.ProjectMember{Repository: is.Repository, Issue: int32(is.Index)} //nolint:gosec // a plan's issue index
		for _, dep := range is.After {
			b, ok := at[dep]
			if !ok {
				continue
			}
			blk := v1alpha1.ProjectBlocker{Repository: b.Repository, Issue: int32(b.Index)} //nolint:gosec // a plan's issue index
			if state := releases(b.Repository); state != "" && !strings.EqualFold(b.Repository, is.Repository) {
				blk.Release = &v1alpha1.ProjectRelease{State: state}
			}
			m.BlockedBy = append(m.BlockedBy, blk)
		}
		members[i] = m
	}
	v := Viewer{Admin: true, CanRelease: func(string) bool { return true }, title: func(issue int32) string { return at[int(issue)].Title }}
	places := projectorder.Order(members)
	for i, place := range places {
		for len(p.Steps) < place.Step {
			p.Steps = append(p.Steps, projectwire.PlanStep{Number: len(p.Steps) + 1})
		}
		is := issues[i].PlanIssue
		if len(place.By) > 0 {
			is.Waits = heldBy(members[i], place, v)
		}
		p.Steps[place.Step-1].Issues = append(p.Steps[place.Step-1].Issues, is)
	}
	for i, r := range projectorder.Releases(members) {
		out, how := releaseOf(r, p.Project.Repository, v, false)
		out.Text = onceMerged(len(r.Gathers), in[strings.ToLower(r.Repository)])
		if i == 0 && how != "" { // once on a page is enough
			out.Text += " " + how
		}
		out.WaitedBy = len(r.Holds)
		p.Steps[r.Step-1].Releases = append(p.Steps[r.Step-1].Releases, out)
	}
	addStart(&p, issues, in)
	return p
}

// onceMerged says what a release needs, n of a repository's issues in the plan, which the steps above it name.
func onceMerged(n, of int) string {
	switch {
	case of == 1:
		return "once its issue is merged."
	case n == of:
		return fmt.Sprintf("once its %d issues are merged.", of)
	case n == 1:
		return fmt.Sprintf("once 1 of its %d issues is merged.", of)
	}
	return fmt.Sprintf("once %d of its %d issues are merged.", n, of)
}

// addStart counts what p's Start starts, and says what it does. in is how many issues each repository has.
func addStart(p *projectwire.Plan, issues []Planned, in map[string]int) {
	may, filed := map[string]bool{}, 0
	for _, r := range p.Repositories {
		may[strings.ToLower(r.Repository)] = r.CanStart
	}
	for _, is := range issues {
		if is.Filed != nil {
			filed++
		}
		if is.ToStart && may[strings.ToLower(is.Repository)] {
			p.Issues, p.MicroUSD = p.Issues+1, p.MicroUSD+is.MicroUSD
		}
	}
	if p.Started {
		return
	}
	var others []string // what each repository that is not the person's to start waits for
	for _, r := range p.Repositories {
		if r.CanStart || r.CanStartWhy != projectwire.NotMaintainer {
			continue
		}
		name, who := projectwire.RepositoryName(p.Project.Repository, r.Repository), starters(r.Starters)
		switch n := in[strings.ToLower(r.Repository)]; {
		case p.Issues == 0:
			others = append(others, "You can't start tasks in "+name+": ask "+who+".")
		case n == 1:
			others = append(others, "You can't start tasks in "+name+": its issue waits until "+who+" starts it from the project's page.")
		default:
			others = append(others, fmt.Sprintf("You can't start tasks in %s: its %d issues wait until %s starts them from the project's page.", name, n, who))
		}
	}
	if p.Issues == 0 && len(others) > 0 {
		p.Does = others
		return
	}
	amount := ""
	if p.Project.ID != "" {
		amount = ", adds " + usd(p.MicroUSD) + " to the project's amount"
	}
	p.Does = append([]string{whatIsFiled(p, issues, filed, len(in)) + "links them in this order" + amount + ", and starts each one when its turn comes."}, others...)
	if p.Issues > 0 {
		p.Label = "Start " + counted(p.Issues) + ", up to " + usd(p.MicroUSD)
	}
}

// whatIsFiled is how the sentence about a Start begins: what it files or, after one that was cut short, the rest.
func whatIsFiled(p *projectwire.Plan, issues []Planned, filed, repositories int) string {
	where := fmt.Sprintf("in %d repositories", repositories)
	if repositories == 1 {
		where = "in " + projectwire.RepositoryName(p.Project.Repository, issues[0].Repository)
	}
	all, makes := len(issues), p.Project.ID == ""
	if makes { // its umbrella issue is filed first
		if all++; p.Project.Issue > 0 {
			filed++
		}
	}
	switch {
	case filed == all:
		return fmt.Sprintf("All %d are filed already. Start ", all)
	case filed == 1:
		return fmt.Sprintf("1 of %d is filed already. Start files the rest, ", all)
	case filed > 0:
		return fmt.Sprintf("%d of %d are filed already. Start files the rest, ", filed, all)
	case makes:
		return "Maku files an umbrella issue and " + counted(len(issues)) + " " + where + ", "
	}
	return "Maku files " + counted(len(issues)) + " " + where + " under this project, "
}

// starters names who may start a repository's tasks.
func starters(logins []string) string {
	if len(logins) == 0 {
		return "a maintainer"
	}
	var names []string
	for _, l := range logins {
		names = append(names, "@"+l)
	}
	names = few(names, 0)
	last := len(names) - 1
	return strings.TrimPrefix(strings.Join(names[:last], ", ")+" or "+names[last], " or ")
}

func counted(issues int) string {
	if issues == 1 {
		return "1 issue"
	}
	return fmt.Sprintf("%d issues", issues)
}
