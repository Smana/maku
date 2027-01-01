// SPDX-License-Identifier: Apache-2.0

package projectstart

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectwire"
)

const (
	home = "acme/platform"
	usd  = int64(1e6)
)

var t0 = time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC)

// at is m minutes after t0.
func at(m int) *metav1.Time {
	t := metav1.NewTime(t0.Add(time.Duration(m) * time.Minute))
	return &t
}

// member is an open issue whose task may spend $5.
func member(n int32, tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember {
	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, CeilingMicroUSD: 5 * usd, Tasks: tasks}
}

// seen is a project of members, mirrored an hour after t0.
func seen(members ...v1alpha1.ProjectMember) *v1alpha1.Project {
	return &v1alpha1.Project{Status: v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen, ObservedAt: at(60), Members: members}}
}

func issues(ns ...int32) []v1alpha1.ProjectStartIssue {
	out := make([]v1alpha1.ProjectStartIssue, 0, len(ns))
	for _, n := range ns {
		out = append(out, v1alpha1.ProjectStartIssue{Repository: home, Issue: n})
	}
	return out
}

// labelled notes that every issue of p's Starts got its label at m.
func labelled(p *v1alpha1.Project, m int) {
	for i := range p.Status.Record.Starts {
		for j := range p.Status.Record.Starts[i].Issues {
			p.Status.Record.Starts[i].Issues[j].LabelledAt = at(m)
		}
	}
}

// said is p's record in one line: "sam 1,2 $10; ana 3 $5 stopped by sam".
func said(p *v1alpha1.Project) string {
	if p.Status.Record == nil {
		return ""
	}
	var out []string
	for _, s := range p.Status.Record.Starts {
		var ns []string
		for _, is := range s.Issues {
			ns = append(ns, fmt.Sprint(is.Issue))
		}
		line := strings.Join(slices.DeleteFunc([]string{s.By, strings.Join(ns, ","), fmt.Sprintf("$%d", s.AmountMicroUSD/usd)}, func(s string) bool { return s == "" }), " ")
		if s.Stopped != nil {
			line += " stopped by " + s.Stopped.By
		}
		out = append(out, line)
	}
	if by := p.Status.Record.Paused; by != nil {
		out = append(out, "paused by "+by.By)
	}
	return strings.Join(out, "; ")
}

func TestTheRecord(t *testing.T) {
	p := seen(member(1), member(2), member(3))
	first := Begin(p, "sam", t0.Add(400*time.Millisecond), issues(1, 2), 10*usd)
	if !first.At.Time.Equal(t0) || first.AmountMicroUSD != 10*usd {
		t.Fatalf("the first Start = %+v", first)
	}
	// A Start's time names it, so two in one second do not share it.
	if second := Begin(p, "ana", t0, issues(3), 5*usd); !second.At.Time.Equal(t0.Add(time.Second)) {
		t.Fatalf("a Start in the same second is at %s", second.At)
	}
	Begin(p, "ana", t0.Add(time.Minute), nil, 7*usd)
	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7" {
		t.Fatalf("record = %s", got)
	}
	if got := Approved(p.Status.Record); got != 22*usd {
		t.Fatalf("approved = %d", got)
	}
	Pause(p, "sam", t0.Add(2*time.Minute))
	Pause(p, "ana", t0.Add(3*time.Minute))
	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7; paused by sam" {
		t.Fatalf("paused twice: %s", got)
	}
	Resume(p)
	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7" {
		t.Fatalf("resumed: %s", got)
	}
	Pause(p, "sam", t0.Add(4*time.Minute))
	Stop(p, "sam", t0.Add(5*time.Minute))
	Begin(p, "ana", t0.Add(6*time.Minute), issues(3), 5*usd)
	Stop(p, "ana", t0.Add(7*time.Minute))
	if got := said(p); got != "sam 1,2 $10 stopped by sam; ana 3 $5 stopped by sam; ana $7 stopped by sam; ana 3 $5 stopped by ana" {
		t.Fatalf("stopped: %s", got)
	}
	if got := Approved(p.Status.Record) + Approved(nil); got != 0 {
		t.Fatalf("a stopped project and one nobody started approve %d", got)
	}
}

func TestCovering(t *testing.T) {
	p := seen(member(1), member(2))
	if Covering(nil, home, 1) != nil {
		t.Fatal("a project nobody started covers an issue")
	}
	Begin(p, "sam", t0, issues(1), 5*usd)
	Begin(p, "ana", t0.Add(time.Minute), nil, 5*usd)
	if s := Covering(p.Status.Record, "Acme/Platform", 1); s == nil || s.By != "sam" {
		t.Fatalf("#1 is covered by %+v: GitHub compares names without case", s)
	}
	if Covering(p.Status.Record, home, 2) != nil || Covering(p.Status.Record, "acme/web", 1) != nil {
		t.Fatal("an issue no Start names is covered")
	}
	Begin(p, "ana", t0.Add(2*time.Minute), issues(1), 5*usd)
	if s := Covering(p.Status.Record, home, 1); s.By != "ana" {
		t.Fatalf("#1 is covered by %+v, want the last Start", s)
	}
	Stop(p, "sam", t0.Add(3*time.Minute))
	if Covering(p.Status.Record, home, 1) != nil {
		t.Fatal("a stopped Start covers an issue")
	}
}

// A Start pressed twice adds nothing the second time.
func TestStarted(t *testing.T) {
	p := seen(member(1), member(2), member(3))
	Resume(p)
	Stop(p, "sam", t0)
	if p.Status.Record != nil || Started(p, issues(1)) {
		t.Fatalf("a project nobody started: record %+v", p.Status.Record)
	}
	start := Begin(p, "sam", t0, issues(1, 2, 9), 15*usd)
	check := func(when string, want bool, ns ...int32) {
		t.Helper()
		if got := Started(p, issues(ns...)); got != want {
			t.Errorf("%s, %v started = %t", when, ns, got)
		}
	}
	check("after a Start", true, 1, 2)
	check("after a Start", true, 2)
	check("after a Start", true, 9) // the umbrella does not list it
	check("after a Start", false, 1, 3)
	p.Status.Members[0].Tasks = []v1alpha1.ProjectTask{{Name: "aaaaaaaa", Ended: true, Start: &start.At}}
	check("once the task on #1 ended, its work not done", false, 1, 2)
	check("once the task on #1 ended, its work not done", true, 2)
	Stop(p, "ana", t0.Add(time.Minute))
	check("once stopped", false, 2)
	check("once stopped", false, 9)
}

// What the next Start covers: an issue with work left that nobody works on. Issue 1 is the one asked about.
func TestStartable(t *testing.T) {
	row := func(edit func(*v1alpha1.ProjectTask)) v1alpha1.ProjectTask {
		r := v1alpha1.ProjectTask{Name: "aaaaaaa2"}
		edit(&r)
		return r
	}
	const first, second = 0, 30 // the minutes of two Starts
	for name, tc := range map[string]struct {
		issue v1alpha1.ProjectMember
		given func(p *v1alpha1.Project)
		want  bool
	}{
		"nobody started it": {member(1), nil, true},
		"done": {func() v1alpha1.ProjectMember {
			m := member(1)
			m.State, m.Work = v1alpha1.ProjectClosed, v1alpha1.WorkDone
			return m
		}(), nil, false},
		"merged, and its issue is still open": {func() v1alpha1.ProjectMember { m := member(1); m.Work = v1alpha1.WorkDone; return m }(), nil, false},
		"its change was reverted":             {func() v1alpha1.ProjectMember { m := member(1); m.Work = v1alpha1.WorkReverted; return m }(), nil, true},
		"reverted, and its issue is still closed": {func() v1alpha1.ProjectMember {
			m := member(1)
			m.State, m.Work = v1alpha1.ProjectClosed, v1alpha1.WorkReverted
			return m
		}(), nil, false},
		"a project of its own":     {func() v1alpha1.ProjectMember { m := member(1); m.Project = "zrhrt6hq"; return m }(), nil, false},
		"its sub-issues do it":     {func() v1alpha1.ProjectMember { m := member(1); m.Parent = true; return m }(), nil, false},
		"someone started it alone": {member(1, row(func(*v1alpha1.ProjectTask) {})), nil, false},
		"that task ended":          {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended = true })), nil, true},
		"another issue's Start": {member(1), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(2), 5*usd)
		}, true},
		"started, its label not there yet": {member(1), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
		}, false},
		"started, its label put a moment ago": {member(1), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 59)
		}, false},
		"started, and its label brought no task": {member(1), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 1)
		}, true},
		"its task waits": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Waiting, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 1)
		}, false},
		"its task ended, and the issue is not done": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 1)
		}, true},
		"started again since that task ended": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			Begin(p, "sam", at(second).Time, issues(1), 5*usd)
		}, false},
		"stopped while its task waited": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Waiting, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 1)
			Stop(p, "sam", at(2).Time)
		}, true},
		"stopped while its task ran": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Start = at(first) })), func(p *v1alpha1.Project) {
			Begin(p, "sam", t0, issues(1), 5*usd)
			labelled(p, 1)
			Stop(p, "sam", at(2).Time)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			p := seen(tc.issue, member(2))
			if tc.given != nil {
				tc.given(p)
			}
			if got := Startable(p, 0); got != tc.want {
				t.Fatalf("startable = %v, want %v, with %s", got, tc.want, said(p))
			}
		})
	}
}

// The start label goes once on each issue that a Start covers, in the project's order, while nobody works on it.
func TestDue(t *testing.T) {
	first := at(0)
	merged, parent := member(3), member(4)
	merged.Work, parent.Parent = v1alpha1.WorkDone, true
	p := seen(member(1), member(2, v1alpha1.ProjectTask{Name: "aaaaaaa2"}), merged, parent,
		member(5, v1alpha1.ProjectTask{Name: "aaaaaaa5", Start: first, Waiting: true}), member(6, v1alpha1.ProjectTask{Name: "aaaaaaa6", Start: first, Ended: true}),
		member(7, v1alpha1.ProjectTask{Name: "aaaaaaa7", Ended: true}), member(8), member(9))
	due := func() string {
		var out []string
		for _, i := range Due(p) {
			out = append(out, fmt.Sprint(i.Issue))
		}
		return strings.Join(out, " ")
	}
	if got := due(); got != "" {
		t.Fatalf("a project nobody started: %s", got)
	}
	Begin(p, "sam", t0, issues(1, 2, 3, 4, 5, 6, 7, 8), 40*usd)
	if got := due(); got != "1 7 8" {
		t.Fatalf("due = %s, want 1, 7 whose task ended before the Start, and 8: 2 is worked on by hand, 3 is done, 4 is a parent, "+
			"5 and 6 had their task from this Start, 9 is not in it", got)
	}
	Labelled(p, issues(1, 8), t0.Add(time.Minute))
	Labelled(p, issues(1), t0.Add(time.Hour))
	if got := due(); got != "7" {
		t.Fatalf("after two labels: %s", got)
	}
	if at := p.Status.Record.Starts[0].Issues[0].LabelledAt; !at.Time.Equal(t0.Add(time.Minute)) {
		t.Fatalf("#1 was labelled at %s, want the first time", at)
	}
	p.Status.Members[7].State, p.Status.Members[6].State = v1alpha1.ProjectClosed, v1alpha1.ProjectClosed
	if got := due(); got != "" {
		t.Fatalf("a closed issue is due: %s", got)
	}
	p.Status.Members[6].State = v1alpha1.ProjectOpen
	Stop(p, "sam", t0.Add(time.Hour))
	if got := due(); got != "" {
		t.Fatalf("a stopped project: %s", got)
	}
}

// A Start covers the repositories where whoever presses it may start tasks. The others wait for someone who may.
func TestNext(t *testing.T) {
	web := member(7)
	web.Repository, web.CeilingMicroUSD = "acme/web", 2*usd
	done := member(4)
	done.Work = v1alpha1.WorkDone
	p := seen(member(1), web, member(3), done)
	told := func(may func(string) bool) string {
		is, micro, others := Next(p, may)
		out := []string{}
		for _, i := range is {
			out = append(out, fmt.Sprintf("%s#%d", i.Repository, i.Issue))
		}
		return fmt.Sprintf("%s, $%d, %d others", strings.Join(out, " "), micro/usd, others)
	}
	if got := told(func(string) bool { return true }); got != "acme/platform#1 acme/web#7 acme/platform#3, $12, 0 others" {
		t.Errorf("someone who may everywhere: %s", got)
	}
	if got := told(func(r string) bool { return r == home }); got != "acme/platform#1 acme/platform#3, $10, 1 others" {
		t.Errorf("someone who may in one repository: %s", got)
	}
	Begin(p, "sam", t0, issues(1, 3), 10*usd)
	if got := told(func(string) bool { return true }); got != "acme/web#7, $2, 0 others" {
		t.Errorf("the next one, for someone else's repository: %s", got)
	}
	// An issue added later needs its own Start.
	p.Status.Members = append(p.Status.Members, member(9))
	if got := told(func(r string) bool { return r == home }); got != "acme/platform#9, $5, 1 others" {
		t.Errorf("an issue added since: %s", got)
	}
}

// The first row of "When an issue starts" that does not hold is the one shown.
func TestWhy(t *testing.T) {
	waiting := func(reason string) v1alpha1.ProjectTask {
		return v1alpha1.ProjectTask{Name: "aaaaaaa2", Start: at(0), Waiting: true, Reason: reason}
	}
	blocked := projectorder.Place{Why: projectwire.ReasonBlocked}
	for name, tc := range map[string]struct {
		tasks []v1alpha1.ProjectTask
		at    projectorder.Place
		given func(p *v1alpha1.Project)
		want  string
	}{
		"nobody started it, whatever blocks it": {nil, blocked, func(p *v1alpha1.Project) { p.Status.Record = nil }, projectwire.ReasonNotStarted},
		"stopped":                               {nil, blocked, func(p *v1alpha1.Project) { Stop(p, "sam", t0) }, projectwire.ReasonNotStarted},
		"paused before what blocks it":          {nil, blocked, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, projectwire.ReasonPaused},
		"its umbrella is closed": {nil, blocked, func(p *v1alpha1.Project) {
			p.Status.State = v1alpha1.ProjectClosed
		}, projectwire.ReasonPaused},
		"its task waits for an issue":           {[]v1alpha1.ProjectTask{waiting("waiting_dependency")}, blocked, nil, projectwire.ReasonBlocked},
		"its task is not there yet":             {nil, blocked, nil, projectwire.ReasonBlocked},
		"nothing holds it, and no task yet":     {nil, projectorder.Place{}, nil, ""},
		"the amount":                            {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, projectorder.Place{}, nil, projectwire.ReasonAmount},
		"the amount, started anyway":            {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, blocked, nil, projectwire.ReasonAmount},
		"today's tasks are used":                {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingTaskLimit)}, projectorder.Place{}, nil, projectwire.ReasonTomorrow},
		"paused before the amount":              {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, projectorder.Place{}, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, projectwire.ReasonPaused},
		"today's budget is spent":               {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0), Reason: v1alpha1.WaitingDailyBudget}}, projectorder.Place{}, nil, projectwire.ReasonTomorrow},
		"no place is free":                      {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0), Reason: "waiting_run_slot"}}, projectorder.Place{}, nil, projectwire.ReasonNext},
		"it runs, and a pause does not hold it": {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0)}}, blocked, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := seen(member(1, tc.tasks...))
			Begin(p, "sam", t0, issues(1), 5*usd)
			if tc.given != nil {
				tc.given(p)
			}
			if got := Why(p, 0, tc.at); got != tc.want {
				t.Fatalf("why = %q, want %q", got, tc.want)
			}
		})
	}
}

// task is a task of project zrhrt6hq in phase, which has cost micro and may spend $5.
func task(name, phase string, micro int64) v1alpha1.Task {
	t := v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: name}}
	t.Spec.Project = &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: *at(0)}
	t.Spec.Budget.TaskMicroUSD = 5 * usd
	t.Status.Phase, t.Status.Usage.CostMicroUSD = phase, micro
	return t
}

// A task counts at its full cap from the moment it may start until it ends, so issues running side by side
// cannot pass the amount together.
func TestHold(t *testing.T) {
	for phase, want := range map[string]int64{
		"":                          1 * usd,
		v1alpha1.PhaseReceived:      1 * usd,
		v1alpha1.PhaseTriaged:       1 * usd, // it waits
		v1alpha1.PhaseQueued:        5 * usd,
		v1alpha1.PhaseImplementing:  5 * usd,
		v1alpha1.PhaseReviewing:     5 * usd,
		v1alpha1.PhaseAwaitingHuman: 5 * usd,
		v1alpha1.PhaseEscalated:     1 * usd, // it runs nothing: a failed issue keeps the others from nothing
		v1alpha1.PhaseDone:          1 * usd,
		v1alpha1.PhaseStopped:       1 * usd,
	} {
		tk := task("aaaaaaa2", phase, 1*usd)
		if got := Hold(&tk); got != want {
			t.Errorf("%q holds $%d, want $%d", phase, got/usd, want/usd)
		}
	}
	over := task("aaaaaaa2", v1alpha1.PhaseImplementing, 6*usd)
	if got := Hold(&over); got != 6*usd {
		t.Errorf("a task past its cap holds $%d, want what it cost", got/usd)
	}
}

func TestTotals(t *testing.T) {
	p := seen(member(1))
	p.Name = "zrhrt6hq"
	Begin(p, "sam", t0, issues(1), 20*usd)
	alone, other := task("aaaaaaa5", v1alpha1.PhaseImplementing, 1*usd), task("aaaaaaa6", v1alpha1.PhaseImplementing, 1*usd)
	alone.Spec.Project, other.Spec.Project.Name = nil, "yyyyyyy2"
	tasks := []v1alpha1.Task{
		task("aaaaaaa2", v1alpha1.PhaseDone, 2*usd), task("aaaaaaa3", v1alpha1.PhaseImplementing, 1*usd), task("aaaaaaa4", v1alpha1.PhaseQueued, 1*usd),
		alone, // started by hand: it is not in the amount
		other,
	}
	total := func() string {
		spent, held := Totals(p, tasks)
		return fmt.Sprintf("$%d spent, $%d held, $%d left", spent/usd, held/usd, Left(p.Status.Record, held)/usd)
	}
	share := func(i int) int64 { return Share(p, tasks, &tasks[i]) / usd }
	if got := total(); got != "$4 spent, $12 held, $8 left" {
		t.Error(got)
	}
	// A task that is about to start may cost what the others do not hold. Its own cap, and what it has cost, are in that.
	if got := share(2); got != 13 {
		t.Errorf("a task may cost $%d, want the $20 less the $7 of the two others", got)
	}
	if got := share(3); got != 0 {
		t.Errorf("a task started by hand has $%d of the amount", got)
	}
	// Stopping ends the account. Its tasks finish within their own caps, and the next Start has its amount whole.
	Stop(p, "sam", t0.Add(time.Minute))
	if got := total(); got != "$0 spent, $0 held, $0 left" {
		t.Errorf("stopped: %s", got)
	}
	again := Begin(p, "ana", t0.Add(2*time.Minute), issues(1), 10*usd)
	next := task("aaaaaaa7", v1alpha1.PhaseImplementing, 1*usd)
	next.Spec.Project.Start = again.At
	tasks = append(tasks, next)
	if got := total(); got != "$1 spent, $5 held, $5 left" || share(2) != 0 || share(5) != 10 {
		t.Errorf("started again: %s, $%d for a task of the stopped Start, $%d for one of the new", got, share(2), share(5))
	}
}

func TestLeft(t *testing.T) {
	p := seen(member(1))
	Begin(p, "sam", t0, issues(1), 5*usd)
	for held, want := range map[int64]int64{0: 5, 3: 2, 5: 0, 7: 0} {
		if got := Left(p.Status.Record, held*usd); got != want*usd {
			t.Errorf("$%d held leaves $%d, want $%d", held, got/usd, want)
		}
	}
	if Left(nil, 0) != 0 {
		t.Error("a project nobody started has an amount")
	}
}

// The project asks for more only when an issue that could start waits for money and no running work can give any
// back. It asks for what the issues that have not started may cost.
func TestShort(t *testing.T) {
	poor := v1alpha1.ProjectTask{Name: "aaaaaaa2", Start: at(0), Waiting: true, Reason: v1alpha1.WaitingProjectAmount}
	begun := poor
	begun.CostMicroUSD = 3 * usd
	behind := v1alpha1.ProjectTask{Name: "aaaaaaa3", Start: at(0), Waiting: true, Reason: "waiting_dependency"}
	runs := v1alpha1.ProjectTask{Name: "aaaaaaa4", Start: at(0)}
	ended := v1alpha1.ProjectTask{Name: "aaaaaaa5", Start: at(0), Ended: true}
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		held    int64
		given   func(p *v1alpha1.Project)
		want    string
	}{
		"used up": {[]v1alpha1.ProjectMember{member(1, ended), member(2, poor), member(3, behind)}, 9, nil, "$10 true"},
		"one of them began, and its next run waits": {[]v1alpha1.ProjectMember{member(2, begun)}, 9, nil, "$2 true"},
		"an issue nobody started is not in it":      {[]v1alpha1.ProjectMember{member(2, poor), member(9)}, 9, nil, "$5 true"},
		"running work may give some back":           {[]v1alpha1.ProjectMember{member(1, runs), member(2, poor)}, 12, nil, "$0 false"},
		"nothing waits for money":                   {[]v1alpha1.ProjectMember{member(1, ended), member(3, behind)}, 9, nil, "$0 false"},
		"a paused project asks nothing":             {[]v1alpha1.ProjectMember{member(2, poor)}, 9, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, "$0 false"},
		"a stopped project asks nothing":            {[]v1alpha1.ProjectMember{member(2, poor)}, 9, func(p *v1alpha1.Project) { Stop(p, "sam", t0) }, "$0 false"},
		"a project nobody started asks for a Start": {[]v1alpha1.ProjectMember{member(2)}, 0, func(p *v1alpha1.Project) { p.Status.Record = nil }, "$0 false"},
	} {
		t.Run(name, func(t *testing.T) {
			p := seen(tc.members...)
			Begin(p, "sam", t0, issues(1, 2, 3), 10*usd)
			p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = min(tc.held, 9)*usd, tc.held*usd
			if tc.given != nil {
				tc.given(p)
			}
			more, short := Short(p)
			if got := fmt.Sprintf("$%d %v", more/usd, short); got != tc.want {
				t.Fatalf("short = %s, want %s", got, tc.want)
			}
		})
	}
}
