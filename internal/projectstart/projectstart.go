// SPDX-License-Identifier: Apache-2.0

// Package projectstart is what a project's Start means: the issues it covers, what its tasks take from the amount
// approved, and the first thing an issue still waits for. It is pure and reads the Project and its Tasks only, so
// the factory that starts the work, the web page, `maku project` and the MCP tool follow one rule. Who may press
// what is the factory API's, and what a viewer may read is internal/projectview's.
package projectstart

import (
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectwire"
)

// MaxStarts is how many Starts and added amounts a project keeps, the Project CRD's bound.
const MaxStarts = 100

// labelWait is how long a label that brought no task keeps its issue under its Start: past it, intake refused the
// label, and the issue says why.
const labelWait = 10 * time.Minute

// Begin records on p that by started issues at now with microUSD for them, and returns that Start. Without an
// issue it adds the amount only. What by may start, and that the issues are Startable, is the caller's to check.
func Begin(p *v1alpha1.Project, by string, now time.Time, issues []v1alpha1.ProjectStartIssue, microUSD int64) *v1alpha1.ProjectStart {
	rec := recordOf(p)
	at := now.UTC().Truncate(time.Second)
	if n := len(rec.Starts); n > 0 {
		if next := rec.Starts[n-1].At.Add(time.Second); at.Before(next) {
			at = next
		}
	}
	rec.Starts = append(rec.Starts, v1alpha1.ProjectStart{By: by, At: metav1.NewTime(at), AmountMicroUSD: microUSD, Issues: issues})
	return &rec.Starts[len(rec.Starts)-1]
}

// Pause holds back whatever of p has not started, until Resume. Running work goes on. A paused project keeps who
// paused it first.
func Pause(p *v1alpha1.Project, by string, now time.Time) {
	if rec := recordOf(p); rec.Paused == nil {
		rec.Paused = act(by, now)
	}
}

// Resume ends a pause.
func Resume(p *v1alpha1.Project) {
	if rec := p.Status.Record; rec != nil {
		rec.Paused = nil
	}
}

// Stop ends every Start of p: an issue that has not started needs another one. Running work goes on.
func Stop(p *v1alpha1.Project, by string, now time.Time) {
	rec := p.Status.Record
	if rec == nil {
		return
	}
	for i := range rec.Starts {
		if rec.Starts[i].Stopped == nil {
			rec.Starts[i].Stopped = act(by, now)
		}
	}
	rec.Paused = nil
}

func recordOf(p *v1alpha1.Project) *v1alpha1.ProjectRecord {
	if p.Status.Record == nil {
		p.Status.Record = &v1alpha1.ProjectRecord{}
	}
	return p.Status.Record
}

func act(by string, now time.Time) *v1alpha1.ProjectAct {
	return &v1alpha1.ProjectAct{By: by, At: metav1.NewTime(now.UTC().Truncate(time.Second))}
}

// Covering is the Start that approved an issue: the last that names it, unless it was stopped. nil when none did.
func Covering(rec *v1alpha1.ProjectRecord, repository string, issue int32) *v1alpha1.ProjectStart {
	if rec == nil {
		return nil
	}
	for i := len(rec.Starts) - 1; i >= 0; i-- {
		if s := &rec.Starts[i]; s.Stopped == nil && entry(s, repository, issue) != nil {
			return s
		}
	}
	return nil
}

func entry(s *v1alpha1.ProjectStart, repository string, issue int32) *v1alpha1.ProjectStartIssue {
	for i := range s.Issues {
		if is := &s.Issues[i]; is.Issue == issue && strings.EqualFold(is.Repository, repository) {
			return is
		}
	}
	return nil
}

// Paused reports whether nothing new of p starts: someone paused it, or its umbrella issue is closed.
func Paused(p *v1alpha1.Project) bool {
	return p.Status.State == v1alpha1.ProjectClosed || (p.Status.Record != nil && p.Status.Record.Paused != nil)
}

// Startable reports whether the next Start would cover member i of p: it is open with work left, it is no project
// or parent of its own, no task works on it, and no Start speaks for it.
func Startable(p *v1alpha1.Project, i int) bool {
	m := &p.Status.Members[i]
	if !idle(m) {
		return false
	}
	start := speaks(p, m)
	for _, t := range m.Tasks {
		stopped := t.Start != nil && (start == nil || !t.Start.Equal(&start.At))
		if !t.Ended && (!t.Waiting || !stopped) { // one that waits for a stopped Start is about to end
			return false
		}
	}
	return start == nil
}

// idle reports whether m has work left that a task of its own would do: neither a project nor a parent, whose work
// is in the issues under it.
func idle(m *v1alpha1.ProjectMember) bool {
	return m.State == v1alpha1.ProjectOpen && m.Work != v1alpha1.WorkDone && m.Work != v1alpha1.WorkDropped && m.Project == "" && !m.Parent
}

// speaks is the Start that still speaks for m. One does until the task it began ends, or until its label brought
// none: an issue whose task ended with its work not done needs a Start of its own.
func speaks(p *v1alpha1.Project, m *v1alpha1.ProjectMember) *v1alpha1.ProjectStart {
	start := Covering(p.Status.Record, m.Repository, m.Issue)
	if start == nil {
		return nil
	}
	for _, t := range m.Tasks {
		if t.Start.Equal(&start.At) {
			if t.Ended {
				return nil
			}
			return start
		}
	}
	labelled := entry(start, m.Repository, m.Issue).LabelledAt
	if labelled != nil && p.Status.ObservedAt != nil && p.Status.ObservedAt.Sub(labelled.Time) >= labelWait {
		return nil
	}
	return start
}

// Started reports whether p's Starts speak for every one of issues already, so that one more would only add money.
// The Start that names an issue speaks for it too when the umbrella does not list it: it was taken out since, or no
// pass has read it yet.
func Started(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue) bool {
	return !slices.ContainsFunc(issues, func(is v1alpha1.ProjectStartIssue) bool {
		i := slices.IndexFunc(p.Status.Members, func(m v1alpha1.ProjectMember) bool {
			return m.Issue == is.Issue && strings.EqualFold(m.Repository, is.Repository)
		})
		if i < 0 {
			return Covering(p.Status.Record, is.Repository, is.Issue) == nil
		}
		return speaks(p, &p.Status.Members[i]) == nil
	})
}

// Due are the issues of p whose start label is still to be put on, in the project's order: a Start covers them and has
// begun no task on them, they have work left, and nobody works on them.
func Due(p *v1alpha1.Project) []v1alpha1.ProjectStartIssue {
	var out []v1alpha1.ProjectStartIssue
	for i := range p.Status.Members {
		m := &p.Status.Members[i]
		s := Covering(p.Status.Record, m.Repository, m.Issue)
		if s == nil || !idle(m) || entry(s, m.Repository, m.Issue).LabelledAt != nil {
			continue
		}
		if !slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended || t.Start.Equal(&s.At) }) {
			out = append(out, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
		}
	}
	return out
}

// Labelled notes on p that issues have had their start label since now.
func Labelled(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue, now time.Time) {
	for _, i := range issues {
		if s := Covering(p.Status.Record, i.Repository, i.Issue); s != nil {
			if e := entry(s, i.Repository, i.Issue); e.LabelledAt == nil {
				at := metav1.NewTime(now.UTC().Truncate(time.Second))
				e.LabelledAt = &at
			}
		}
	}
}

// Said notes on p that the umbrella issue has the comment of the Start at at.
func Said(p *v1alpha1.Project, at metav1.Time) {
	rec := recordOf(p)
	for i := range rec.Starts {
		if rec.Starts[i].At.Equal(&at) {
			rec.Starts[i].Said = true
		}
	}
}

// Next is what a Start pressed now would cover, in the project's order: the issues of the repositories where may
// says its author may start tasks, and the most they may spend together. others counts those that wait for
// someone else.
func Next(p *v1alpha1.Project, may func(repository string) bool) (issues []v1alpha1.ProjectStartIssue, microUSD int64, others int) {
	for i, m := range p.Status.Members {
		switch {
		case !Startable(p, i):
		case !may(m.Repository):
			others++
		default:
			issues = append(issues, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
			microUSD += m.CeilingMicroUSD
		}
	}
	return issues, microUSD, others
}

// Why is what holds back member i of p, whose place in the order is at, for an issue that no other task works on:
// the first row of "When an issue starts" that does not hold, as one of projectwire's reasons. Empty: nothing does.
func Why(p *v1alpha1.Project, i int, at projectorder.Place) string {
	m := &p.Status.Members[i]
	start := speaks(p, m)
	if start == nil {
		return projectwire.ReasonNotStarted
	}
	t := taskOf(m, start)
	switch {
	case t != nil && !t.Waiting && t.Reason == v1alpha1.WaitingDailyBudget:
		return projectwire.ReasonTomorrow
	case t != nil && !t.Waiting && t.Reason != "":
		return projectwire.ReasonNext
	case t != nil && !t.Waiting:
		return ""
	case Paused(p):
		return projectwire.ReasonPaused
	case t != nil && t.Reason == v1alpha1.WaitingProjectAmount:
		return projectwire.ReasonAmount
	case t != nil && t.Reason == v1alpha1.WaitingTaskLimit:
		return projectwire.ReasonTomorrow
	}
	return at.Why
}

// taskOf is the live task that start began on m, nil when there is none.
func taskOf(m *v1alpha1.ProjectMember, start *v1alpha1.ProjectStart) *v1alpha1.ProjectTask {
	for i := range m.Tasks {
		if t := &m.Tasks[i]; !t.Ended && t.Start.Equal(&start.At) {
			return t
		}
	}
	return nil
}

// Approved is a project's amount: what its Starts add up to. Stopping a project ends its account: what was left
// lapses, and the next Start opens a new one.
func Approved(rec *v1alpha1.ProjectRecord) int64 {
	var sum int64
	if rec != nil {
		for _, s := range rec.Starts {
			if s.Stopped == nil {
				sum += s.AmountMicroUSD
			}
		}
	}
	return sum
}

// Left is what remains of the amount while the project's tasks hold held (Totals).
func Left(rec *v1alpha1.ProjectRecord, held int64) int64 { return max(Approved(rec)-held, 0) }

// Hold is what t takes from its project's amount: its full cap from the moment it may start until it ends, else
// what it has cost. One that stopped and asks a person runs nothing, so it holds its cost alone and keeps no
// other issue from starting.
func Hold(t *v1alpha1.Task) int64 {
	cost := t.Status.Usage.CostMicroUSD
	switch t.Status.Phase {
	case "", v1alpha1.PhaseReceived, v1alpha1.PhaseTriaged, v1alpha1.PhaseEscalated:
		return cost
	}
	if v1alpha1.TerminalPhase(t.Status.Phase) {
		return cost
	}
	return max(cost, t.Spec.Budget.TaskMicroUSD)
}

// Totals are what the tasks that p's Starts began have cost, and what they hold of the amount. Those of a stopped
// Start are out of it, as its amount is.
func Totals(p *v1alpha1.Project, tasks []v1alpha1.Task) (spent, held int64) {
	for i := range tasks {
		if t := &tasks[i]; counts(p, t) {
			spent += t.Status.Usage.CostMicroUSD
			held += Hold(t)
		}
	}
	return spent, held
}

// counts reports whether t is in p's amount: a Start of it began t, and nobody stopped the project since.
func counts(p *v1alpha1.Project, t *v1alpha1.Task) bool {
	s := StartOf(p, t)
	return s != nil && s.Stopped == nil
}

// Share is the most t may cost in all, as far as p's amount goes: what the project's other tasks do not hold. It is
// nothing for a task out of that amount.
func Share(p *v1alpha1.Project, tasks []v1alpha1.Task, t *v1alpha1.Task) int64 {
	if !counts(p, t) {
		return 0
	}
	_, held := Totals(p, slices.DeleteFunc(slices.Clone(tasks), func(o v1alpha1.Task) bool { return o.Name == t.Name }))
	return Left(p.Status.Record, held)
}

// StartOf is the Start of p that began t, stopped or not; nil when none did.
func StartOf(p *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.ProjectStart {
	if by := t.Spec.Project; by != nil && by.Name == p.Name && p.Status.Record != nil {
		for i := range p.Status.Record.Starts {
			if s := &p.Status.Record.Starts[i]; s.At.Equal(&by.Start) {
				return s
			}
		}
	}
	return nil
}

// Short reports that p used its amount up: an issue that could start waits for money, and no running work can
// give any back. more is what the issues approved that wait may still cost, which "Add" offers.
func Short(p *v1alpha1.Project) (more int64, short bool) {
	if Paused(p) || p.Status.HeldMicroUSD > p.Status.SpentMicroUSD {
		return 0, false
	}
	for i := range p.Status.Members {
		m := &p.Status.Members[i]
		start := speaks(p, m)
		if start == nil || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped {
			continue
		}
		t := taskOf(m, start)
		if t != nil && !t.Waiting {
			continue
		}
		more += m.CeilingMicroUSD
		if t != nil { // one that began may wait for its next run
			more -= min(t.CostMicroUSD, m.CeilingMicroUSD)
		}
		short = short || t != nil && t.Reason == v1alpha1.WaitingProjectAmount
	}
	if !short {
		return 0, false
	}
	return more, true
}
