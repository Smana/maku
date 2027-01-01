// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

const usd1 = int64(1e6)

var t0 = metav1.NewTime(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))

// pressed is a Start at t0 for issues of acme/platform, and for acme/web#7.
func pressed(microUSD int64, issues ...int32) v1alpha1.ProjectStart {
	s := v1alpha1.ProjectStart{By: "alice", At: t0, AmountMicroUSD: microUSD}
	for _, n := range issues {
		repo := platform
		if n == 7 {
			repo = web
		}
		s.Issues = append(s.Issues, v1alpha1.ProjectStartIssue{Repository: repo, Issue: n})
	}
	return s
}

// begun is a task that the Start at t0 began. It waits when reason is the code of a wait before its first run.
func begun(name, reason string) v1alpha1.ProjectTask {
	queued := reason == v1alpha1.WaitingDailyBudget || reason == "waiting_run_slot"
	return v1alpha1.ProjectTask{Name: name, Start: &t0, Reason: reason, Waiting: reason != "" && !queued}
}

// What the first row of "When an issue starts" that does not hold says on #12, which comes after #14.
func TestWhatAStartedIssueWaitsFor(t *testing.T) {
	const room = "h2k9x4mb"
	line := map[string]Live{room: {Status: &projectwire.Status{Kind: "waiting", Icon: "⏳", Text: "Waiting — its project's amount is used up"}}}
	stopped := pressed(40*usd1, 12)
	stopped.Stopped = &v1alpha1.ProjectAct{By: "sam", At: t0}
	sam := &v1alpha1.ProjectAct{By: "sam", At: t0}
	for name, tc := range map[string]struct {
		start  *v1alpha1.ProjectStart // nil: pressed for #12 with $40
		none   bool                   // nobody pressed Start
		paused *v1alpha1.ProjectAct
		closed bool
		free   bool // #14 is done
		tasks  []v1alpha1.ProjectTask
		unread bool  // the viewer may not read another issue of the project
		held   int64 // by running tasks, over what the project has spent
		want   string
	}{
		"nobody started it":                                     {none: true, want: "not_started not-started ○ Not started"},
		"it comes after another":                                {want: "blocked waiting ⏳ Waits for #14"},
		"the project is paused":                                 {paused: sam, want: "paused waiting ⏳ Paused by @sam"},
		"the umbrella issue is closed":                          {closed: true, paused: sam, want: "paused waiting ⏳ Held back: the project's issue is closed"},
		"its task is about to come":                             {free: true, want: "next waiting ⏳ Starting"},
		"the amount left is too small":                          {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ $1.20 of $40.00 left"},
		"and running work may leave some of its own":            {free: true, held: 1_000_000, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ $0.20 of $40.00 left until running work ends"},
		"and the viewer may not know the amount":                {free: true, unread: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ Waiting — its project's amount is used up"},
		"today's tasks are used":                                {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingTaskLimit)}, want: "tomorrow waiting ⏳ Starts tomorrow: today's 30 tasks are used"},
		"today's dollars are spent":                             {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingDailyBudget)}, want: "tomorrow waiting ⏳ Starts tomorrow: today's budget is spent"},
		"no place is free":                                      {free: true, tasks: []v1alpha1.ProjectTask{begun(room, "waiting_run_slot")}, want: "next waiting ⏳ Next in line"},
		"it waits for an issue its links do not name":           {free: true, tasks: []v1alpha1.ProjectTask{begun(room, "waiting_dependency")}, want: "blocked waiting ⏳ Waiting — its project's amount is used up"},
		"its task runs":                                         {tasks: []v1alpha1.ProjectTask{begun(room, "")}, want: "running waiting ⏳ Waiting — its project's amount is used up"},
		"its task ran when the project was stopped":             {start: &stopped, tasks: []v1alpha1.ProjectTask{begun(room, "")}, want: "running waiting ⏳ Waiting — its project's amount is used up"},
		"its task waited when the project was stopped":          {start: &stopped, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectPaused)}, want: "not_started not-started ○ Not started"},
		"its task ended, and its work is not done":              {tasks: []v1alpha1.ProjectTask{{Name: "a2k9x4ma", Start: &t0, Ended: true}}, want: "stopped stopped ■ Its last task ended"},
		"a task started by hand waits, whatever holds the rest": {none: true, paused: sam, tasks: []v1alpha1.ProjectTask{{Name: "a2k9x4ma", Waiting: true}}, want: "blocked waiting ⏳ Waits for #14"},
	} {
		t.Run(name, func(t *testing.T) {
			p := feature()
			blocker := on(platform, 14, "")
			if tc.free {
				blocker.Work = v1alpha1.WorkDone
			}
			p.Status.Members = []v1alpha1.ProjectMember{after(mem(platform, 12, "open", tc.tasks...), blocker), mem(web, 9, "open")}
			p.Status.TasksPerDay, p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 30, 38_800_000, 38_800_000+tc.held
			p.Status.Record = &v1alpha1.ProjectRecord{Paused: tc.paused}
			switch {
			case tc.start != nil:
				p.Status.Record.Starts = []v1alpha1.ProjectStart{*tc.start}
			case !tc.none:
				p.Status.Record.Starts = []v1alpha1.ProjectStart{pressed(40*usd1, 12)}
			}
			if tc.closed {
				p.Status.State = v1alpha1.ProjectClosed
			}
			view, ok := Filter(p, Viewer{CanRead: func(repo string) bool { return repo == platform || !tc.unread }}, line)
			if !ok {
				t.Fatal("the project must be visible")
			}
			for _, m := range everyMember(view) {
				if m.Issue == 12 {
					if got := fmt.Sprintf("%s %s %s %s", m.Reason, m.Status.Kind, m.Status.Icon, m.Status.Text); got != tc.want {
						t.Errorf("got  %s\nwant %s", got, tc.want)
					}
				}
			}
		})
	}
}

func everyMember(v projectwire.View) []projectwire.Member {
	out := slices.Clone(v.NotStarted)
	for _, s := range v.Steps {
		out = append(out, s.Members...)
	}
	return out
}

// running is a project that alice started with $40 for #1 to #3 and web#7: #1 is done, #2 runs, #3 comes after it and
// web#7 waits. #4 and web#8 were added since, and #5 has sub-issues of its own.
func running() v1alpha1.Project {
	p := feature()
	cap5 := func(m v1alpha1.ProjectMember) v1alpha1.ProjectMember { m.CeilingMicroUSD = 5_100_000; return m }
	parent := mem(platform, 5, "open")
	parent.Parent = true
	p.Status.Unserved, p.Status.Truncated = 0, 0
	p.Status.Members = []v1alpha1.ProjectMember{
		cap5(became(mem(platform, 1, "open", v1alpha1.ProjectTask{Name: "a2k9x4ma", CostMicroUSD: 3 * usd1, Start: &t0, Ended: true}), v1alpha1.WorkDone, "completed")),
		cap5(after(mem(platform, 2, "open", begun("h2k9x4mb", "")), on(platform, 1, v1alpha1.WorkDone))),
		cap5(after(mem(platform, 3, "open", begun("c2k9x4mc", "waiting_dependency")), on(platform, 2, ""))),
		cap5(mem(web, 7, "open", begun("w2k9x4mc", v1alpha1.WaitingProjectAmount))),
		cap5(mem(platform, 4, "open")),
		cap5(mem(web, 8, "open")),
		parent,
	}
	p.Status.Record = &v1alpha1.ProjectRecord{Starts: []v1alpha1.ProjectStart{pressed(40*usd1, 1, 2, 3, 7)}}
	p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 9_550_000, 38_800_000
	return p
}

// starter reads everything and may start tasks in repos.
func starter(repos ...string) Viewer {
	return Viewer{Admin: true, MayStart: func(r string) bool { return slices.Contains(repos, r) }}
}

// controls is what the view says of the amount, the pause and the next Start, in one line.
func controls(v projectwire.View) string {
	var out []string
	if a := v.Amount; a != nil {
		line := fmt.Sprintf("%.2f of %.2f, %.2f left", float64(a.SpentMicroUSD)/1e6, float64(a.ApprovedMicroUSD)/1e6, float64(a.LeftMicroUSD)/1e6)
		if a.MoreMicroUSD > 0 {
			line += fmt.Sprintf(", add %.2f", float64(a.MoreMicroUSD)/1e6)
		}
		out = append(out, line)
	}
	if v.Paused != nil {
		out = append(out, "paused by "+v.Paused.By)
	}
	if v.Pending > 0 {
		out = append(out, fmt.Sprintf("%d pending", v.Pending))
	}
	if s := v.Start; s != nil {
		line := "start"
		for _, i := range s.Issues {
			line += fmt.Sprintf(" %s#%d", strings.TrimPrefix(i.Repository, "acme/"), i.Issue)
		}
		line += fmt.Sprintf(" for %.2f", float64(s.AmountMicroUSD)/1e6)
		for _, o := range s.Others {
			line += fmt.Sprintf(", others %s:%d", strings.TrimPrefix(o.Repository, "acme/"), o.Issues)
		}
		out = append(out, line)
	}
	if v.MayControl {
		out = append(out, "controls")
	}
	return strings.Join(out, "; ")
}

func TestTheAmountThePauseAndTheNextStart(t *testing.T) {
	sam := &v1alpha1.ProjectAct{By: "sam", At: t0}
	for name, tc := range map[string]struct {
		change func(*v1alpha1.Project)
		viewer Viewer
		want   string
	}{
		"someone who may start tasks everywhere": {viewer: starter(platform, web),
			want: "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 web#8 for 10.20; controls"},
		"someone who may in the umbrella's repository alone": {viewer: starter(platform),
			want: "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 for 5.10, others web:1; controls"},
		"someone who may in another repository alone": {viewer: starter(web),
			want: "9.55 of 40.00, 1.20 left; 2 pending; start web#8 for 5.10, others platform:1"},
		"someone who reads": {viewer: Viewer{Admin: true},
			want: "9.55 of 40.00, 1.20 left; 2 pending; start for 0.00, others platform:1, others web:1"},
		"someone who may not read every issue: no amount, and nothing of the rest": {viewer: readsOnly(platform),
			want: "1 pending; start for 0.00, others platform:1"},
		"someone who may not read every issue, and controls the project": {
			viewer: Viewer{CanRead: readsOnly(platform).CanRead, MayStart: func(string) bool { return true }},
			want:   "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 for 5.10; controls"},
		"before the first Start": {viewer: starter(platform, web),
			change: func(p *v1alpha1.Project) {
				p.Status.Record = nil
				p.Status.Members = p.Status.Members[3:]
				p.Status.Members[0].Tasks = nil
			},
			want: "start web#7 platform#4 web#8 for 15.30; controls"},
		"paused": {viewer: starter(platform), change: func(p *v1alpha1.Project) { p.Status.Record.Paused = sam },
			want: "9.55 of 40.00, 1.20 left; paused by sam; 2 pending; start platform#4 for 5.10, others web:1; controls"},
		"used up": {viewer: starter(platform), change: func(p *v1alpha1.Project) {
			p.Status.Members[1].Work, p.Status.Members[1].Tasks[0].Ended = v1alpha1.WorkDone, true
			p.Status.Members[2].BlockedBy[0].Work = v1alpha1.WorkDone
			p.Status.SpentMicroUSD = p.Status.HeldMicroUSD
		}, want: "38.80 of 40.00, 1.20 left, add 10.20; 2 pending; start platform#4 for 5.10, others web:1; controls"},
		"stopped: no amount, and everything left needs a Start": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) {
			p.Status.Record.Starts[0].Stopped = sam
			p.Status.Members[2].Tasks, p.Status.Members[3].Tasks = nil, nil
		}, want: "start platform#3 web#7 platform#4 web#8 for 20.40; controls"},
		"closed": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) { p.Status.State = v1alpha1.ProjectClosed },
			want: "9.55 of 40.00, 1.20 left; 2 pending; controls"},
		"nothing left to start": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) { p.Status.Members = p.Status.Members[:1] },
			want: "9.55 of 40.00, 1.20 left; controls"},
	} {
		t.Run(name, func(t *testing.T) {
			p := running()
			if tc.change != nil {
				tc.change(&p)
			}
			view, ok := Filter(p, tc.viewer, nil)
			if !ok {
				t.Fatal("the project must be visible")
			}
			if got := controls(view); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// An issue that no Start covers is in no step once the project runs, and holds none open.
func TestAnIssueAddedSinceTheStartIsInNoStep(t *testing.T) {
	names := func(ms []projectwire.Member) (out []string) {
		for _, m := range ms {
			out = append(out, fmt.Sprintf("%s#%d %s", m.Repository, m.Issue, m.Reason))
		}
		return out
	}
	view, _ := Filter(running(), Viewer{Admin: true}, nil)
	if got, want := stepsOf(view), []string{"1 now: acme/web#7 acme/platform#5 acme/platform#1", "2 later: acme/platform#2 (1 wait)", "3 later: acme/platform#3"}; !slices.Equal(got, want) {
		t.Errorf("steps\ngot  %q\nwant %q", got, want)
	}
	if got, want := names(view.NotStarted), []string{"acme/platform#4 not_started", "acme/web#8 not_started"}; !slices.Equal(got, want) {
		t.Errorf("not started\ngot  %q\nwant %q", got, want)
	}
	if view.Progress != (projectwire.Progress{Done: 1, Total: 7}) {
		t.Errorf("progress = %+v", view.Progress)
	}

	t.Run("the first step that is at work is now, though one before it gained an issue", func(t *testing.T) {
		p := running()
		p.Status.Members = append(p.Status.Members[:3:3], p.Status.Members[4])
		view, _ := Filter(p, Viewer{Admin: true}, nil)
		if got, want := stepsOf(view), []string{"1 done: acme/platform#1", "2 now: acme/platform#2 (1 wait)", "3 later: acme/platform#3"}; !slices.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("a step that holds nothing else is left out", func(t *testing.T) {
		p := running()
		p.Status.Members = []v1alpha1.ProjectMember{p.Status.Members[0], after(p.Status.Members[4], on(platform, 1, v1alpha1.WorkDone))}
		view, _ := Filter(p, Viewer{Admin: true}, nil)
		if got, want := stepsOf(view), []string{"1 done: acme/platform#1"}; !slices.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("one the viewer may not read is counted once, and in no step", func(t *testing.T) {
		p := running()
		p.Status.Members = slices.Delete(p.Status.Members, 3, 4) // web#7
		view, _ := Filter(p, readsOnly(platform), nil)
		if view.Restricted != 1 || len(view.NotStarted) != 1 || view.Steps[0].Restricted != 0 {
			t.Errorf("restricted %d, not started %q, step 1 %+v", view.Restricted, names(view.NotStarted), view.Steps[0])
		}
	})
	t.Run("before the first Start every issue keeps its step", func(t *testing.T) {
		p := running()
		p.Status.Record = nil
		view, _ := Filter(p, Viewer{Admin: true}, nil)
		if len(view.NotStarted) != 0 || len(view.Steps[0].Members) != 5 {
			t.Errorf("not started %q, step 1 %q", names(view.NotStarted), names(view.Steps[0].Members))
		}
	})
}

func TestAnIssueWithSubIssuesIsNoneToStart(t *testing.T) {
	view, _ := Filter(running(), Viewer{Admin: true}, nil)
	i := slices.IndexFunc(view.Steps[0].Members, func(m projectwire.Member) bool { return m.Issue == 5 })
	got := view.Steps[0].Members[i]
	if want := (projectwire.Status{Kind: "not-started", Icon: "○", Text: "Its sub-issues do its work"}); got.Reason != projectwire.ReasonParent || *got.Status != want {
		t.Errorf("%s %+v, want %s %+v", got.Reason, *got.Status, projectwire.ReasonParent, want)
	}
}

// The amount used up asks whoever may add to it, and nobody else.
func TestAnAmountUsedUpNeedsWhoMayAddToIt(t *testing.T) {
	p := running()
	p.Status.Members[1].Work, p.Status.Members[1].Tasks[0].Ended = v1alpha1.WorkDone, true
	p.Status.SpentMicroUSD = p.Status.HeldMicroUSD
	for name, tc := range map[string]struct {
		viewer Viewer
		want   int
	}{
		"who controls the project":                 {starter(platform), 1},
		"who starts tasks in another of its repos": {starter(web), 0},
		"who reads":                                {Viewer{Admin: true}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			if view, _ := Filter(p, tc.viewer, nil); view.NeedsYou != tc.want {
				t.Errorf("needs you = %d, want %d", view.NeedsYou, tc.want)
			}
		})
	}
}

// Every task that came right after a dropped issue asks about it in its own room; the project asks once.
func TestADroppedIssueIsAskedAboutOnce(t *testing.T) {
	ask := func(name string) v1alpha1.ProjectTask {
		return v1alpha1.ProjectTask{Name: name, Start: &t0, Waiting: true}
	}
	need := func(room string) Live {
		return Live{NeedsYou: true, Need: &projectwire.Need{Room: room, Kind: "recovery", ID: "dependency_dropped", Label: "Decide", Text: "Start the task anyway, or drop it"}}
	}
	live := map[string]Live{"a2k9x4ma": need("a2k9x4ma"), "b2k9x4mb": need("b2k9x4mb")}
	gone := on(platform, 1, v1alpha1.WorkDropped)
	p := feature()
	p.Status.Members = []v1alpha1.ProjectMember{
		became(mem(platform, 1, "open"), v1alpha1.WorkDropped, "not_planned"),
		after(mem(platform, 2, "open", ask("a2k9x4ma")), gone),
		after(mem(web, 3, "open", ask("b2k9x4mb")), gone),
		after(mem(platform, 4, "open"), on(platform, 2, "")),
		after(mem(web, 5, "open"), on(platform, 2, ""), on(web, 3, "")),
	}
	p.Status.Record = &v1alpha1.ProjectRecord{Starts: []v1alpha1.ProjectStart{pressed(40*usd1, 2, 4)}}
	needs := func(v projectwire.View) (out []projectwire.Need) {
		for _, m := range everyMember(v) {
			if m.Need != nil {
				out = append(out, *m.Need)
			}
		}
		return out
	}
	want := func(text string) []projectwire.Need {
		return []projectwire.Need{{Room: "a2k9x4ma", Kind: "recovery", ID: "dependency_dropped", Label: "Decide", Text: text}}
	}
	view, _ := Filter(p, Viewer{Admin: true}, live)
	if got := needs(view); view.NeedsYou != 1 || !reflect.DeepEqual(got, want("platform#1 was dropped, and 4 issues wait behind it")) {
		t.Errorf("needs you %d, %+v", view.NeedsYou, got)
	}
	for _, m := range everyMember(view) {
		if m.Need == nil && m.NeedsYou {
			t.Errorf("member %s#%d has needsYou=true with nil need", m.Repository, m.Issue)
		}
	}
	t.Run("case-insensitive repository names match the same dropped issue", func(t *testing.T) {
		mixed := p
		mixed.Status.Members = slices.Clone(p.Status.Members)
		mixed.Status.Members[2] = after(mem(web, 3, "open", ask("b2k9x4mb")), on("Acme/Platform", 1, v1alpha1.WorkDropped))
		view, _ := Filter(mixed, Viewer{Admin: true}, live)
		if got := needs(view); view.NeedsYou != 1 || !reflect.DeepEqual(got, want("platform#1 was dropped, and 4 issues wait behind it")) {
			t.Errorf("needs you %d, %+v", view.NeedsYou, got)
		}
	})
	t.Run("a viewer who reads less is told of what they read", func(t *testing.T) {
		view, _ := Filter(p, readsOnly(platform), live)
		if got := needs(view); view.NeedsYou != 1 || !reflect.DeepEqual(got, want("platform#1 was dropped, and 2 issues wait behind it")) {
			t.Errorf("needs you %d, %+v", view.NeedsYou, got)
		}
	})
	t.Run("one that waits alone", func(t *testing.T) {
		p.Status.Members = p.Status.Members[:2]
		view, _ := Filter(p, Viewer{Admin: true}, live)
		if got := needs(view); !reflect.DeepEqual(got, want("platform#1 was dropped, and 1 issue waits behind it")) {
			t.Errorf("%+v", got)
		}
	})
}
