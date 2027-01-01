// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectwire"
)

const platform, web = "acme/platform", "acme/web"

func after(m v1alpha1.ProjectMember, by ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
	m.BlockedBy = by
	return m
}

func on(repo string, issue int32, work string) v1alpha1.ProjectBlocker {
	return v1alpha1.ProjectBlocker{Repository: repo, Issue: issue, Work: work}
}

// became is m, closed for reason when there is one, with what became of its work.
func became(m v1alpha1.ProjectMember, work, reason string, prs ...v1alpha1.ProjectPullRequest) v1alpha1.ProjectMember {
	m.Work, m.StateReason, m.PullRequests = work, reason, prs
	if reason != "" {
		m.State = v1alpha1.ProjectClosed
	}
	return m
}

func merged(repo string, n int32) v1alpha1.ProjectPullRequest {
	return v1alpha1.ProjectPullRequest{Repository: repo, Number: n, State: "merged"}
}

// The first member's reason and its words, for a viewer who reads every repository but those named.
func TestReasonsAndTheirWords(t *testing.T) {
	const done, dropped, reverted = v1alpha1.WorkDone, v1alpha1.WorkDropped, v1alpha1.WorkReverted
	it := func(tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember { return mem(platform, 12, "open", tasks...) }
	ended, waits := v1alpha1.ProjectTask{Name: "h2k9x4mb", Ended: true}, v1alpha1.ProjectTask{Name: "h2k9x4mb", Waiting: true}
	hidden := func(n int32) v1alpha1.ProjectMember { m := it(waits); m.HiddenBlockers = n; return m }
	nested := it()
	nested.Project = "n5h7c4sb"
	line := func(kind, icon, text string) map[string]Live {
		return map[string]Live{"h2k9x4mb": {Status: &projectwire.Status{Kind: kind, Icon: icon, Text: text}}}
	}
	asks := line("waiting-pr", "⏳", "Waiting — review and approve PR #91")
	asks["h2k9x4mb"] = Live{Status: asks["h2k9x4mb"].Status, NeedsYou: true}
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		live    map[string]Live
		unread  string // a repository the viewer may not read
		want    string // the reason, the status's kind, its icon and its words
	}{
		"merged":                                {members: one(became(it(ended), done, "completed", merged(platform, 431))), want: "done done ✓ Merged in #431"},
		"merged, its issue still open":          {members: one(became(it(ended), done, "", merged(platform, 431))), want: "done done ✓ Merged in #431"},
		"merged from another repository":        {members: one(became(it(), done, "completed", merged(web, 5))), want: "done done ✓ Merged in web#5"},
		"merged where the viewer may not read":  {members: one(became(it(), done, "completed", merged(web, 5))), unread: web, want: "done done ✓ Closed as completed"},
		"closed by hand, its pull request open": {members: one(became(it(), done, "completed", v1alpha1.ProjectPullRequest{Repository: platform, Number: 9, State: "open"})), want: "done done ✓ Closed as completed"},
		"every part of a split task merged":     {members: one(became(it(ended), done, "")), want: "done done ✓ Done"},
		"closed as not planned":                 {members: one(became(it(), dropped, "not_planned")), want: "dropped stopped ■ Closed as not planned"},
		"closed as a duplicate":                 {members: one(became(it(), dropped, "duplicate")), want: "dropped stopped ■ Closed as a duplicate"},
		"closed, in a mirror from before links": {members: one(mem(platform, 12, "closed")), want: "done done ✓ Closed as completed"},
		"it needs the viewer":                   {members: one(it(task("h2k9x4mb", 0))), live: asks, want: "needs_you waiting-pr ⏳ Waiting — review and approve PR #91"},
		"a task is at work, though it should have waited": {
			members: []v1alpha1.ProjectMember{after(it(task("h2k9x4mb", 0)), on(platform, 14, "")), mem(platform, 14, "open")},
			live:    line("running", "●", "Running — implementer, 12 min"), want: "running running ● Running — implementer, 12 min"},
		"a task whose room cannot be read": {members: one(it(task("h2k9x4mb", 0))), want: "running running ● Running"},
		"it waits for one":                 {members: one(after(it(waits), on(platform, 14, ""))), want: "blocked waiting ⏳ Waits for #14"},
		"it waits for two":                 {members: one(after(it(waits), on(platform, 14, ""), on(platform, 15, done), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3"},
		"it waits for another owner's":     {members: one(after(it(waits), on("octo/lib", 3, ""))), want: "blocked waiting ⏳ Waits for octo/lib#3"},
		"it waits for five": {members: one(after(it(waits), on(platform, 1, ""), on(platform, 2, ""), on(platform, 3, ""), on(platform, 4, ""), on(platform, 5, ""))),
			want: "blocked waiting ⏳ Waits for #1, #2, #3 and 2 more"},
		"it waits for one the viewer may not read":        {members: one(after(it(waits), on(web, 3, reverted))), unread: web, want: "blocked waiting ⏳ Waits for an issue you can't see"},
		"it waits for some the viewer may not read":       {members: one(after(it(waits), on(web, 3, ""), on(platform, 14, ""), on(web, 4, ""))), unread: web, want: "blocked waiting ⏳ Waits for #14 and 2 issues you can't see"},
		"what it waits for was reverted":                  {members: one(after(it(waits), on(platform, 14, reverted))), want: "blocked waiting ⏳ Waits for #14: its change was reverted"},
		"what it waits for was dropped":                   {members: one(after(it(waits), on(platform, 14, dropped))), want: "blocked waiting ⏳ Waits for #14: it was closed without being done"},
		"one of those it waits for was reverted":          {members: one(after(it(waits), on(platform, 14, ""), on(web, 3, reverted))), want: "blocked waiting ⏳ Waits for #14 and web#3: the change of web#3 was reverted"},
		"one of those it waits for was dropped":           {members: one(after(it(waits), on(platform, 14, dropped), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3: #14 was closed without being done"},
		"its task waits for an issue outside the project": {members: one(it(waits)), live: line("waiting", "⏳", "Waits for #90"), want: "blocked waiting ⏳ Waits for #90"},
		"and the task's room cannot be read":              {members: one(it(waits)), want: "blocked waiting ⏳ Waits for another issue"},
		"a blocker Maku cannot see":                       {members: one(hidden(1)), want: "hidden waiting ⏳ Waits for an issue Maku can't see"},
		"blockers Maku cannot see":                        {members: one(hidden(2)), want: "hidden waiting ⏳ Waits for 2 issues Maku can't see"},
		"two that wait for each other": {
			members: []v1alpha1.ProjectMember{after(it(waits), on(platform, 14, "")), after(mem(platform, 14, "open"), on(platform, 12, ""))},
			want:    "circle waiting ⏳ #12 and #14 wait for each other"},
		"two that wait for each other, one of them unread": {
			members: []v1alpha1.ProjectMember{after(it(waits), on(web, 14, "")), after(mem(web, 14, "open"), on(platform, 12, ""))}, unread: web,
			want: "circle waiting ⏳ #12 and an issue you can't see wait for each other"},
		"one that waits for itself":                 {members: one(after(it(waits), on(platform, 12, ""))), want: "circle waiting ⏳ #12 waits for itself"},
		"a project of its own":                      {members: one(nested), want: "nested not-started ○ A project of its own"},
		"its last task ended":                       {members: one(it(ended)), live: line("stopped", "■", "Stopped — cancelled"), want: "stopped stopped ■ Stopped — cancelled"},
		"its last task ended, and its room is gone": {members: one(it(ended)), want: "stopped stopped ■ Its last task ended"},
		"its change was reverted":                   {members: one(became(it(ended), reverted, "completed", merged(platform, 431))), want: "stopped failed ✗ Its change was reverted"},
		"nothing holds it back":                     {members: one(after(it(), on(platform, 14, done))), want: "not_started not-started ○ Not started"},
	} {
		t.Run(name, func(t *testing.T) {
			p := feature()
			p.Status.Members = tc.members
			view, ok := Filter(p, Viewer{CanRead: func(repo string) bool { return repo != tc.unread }}, tc.live)
			if !ok {
				t.Fatal("the project must be visible")
			}
			for _, s := range view.Steps {
				for _, m := range s.Members {
					if m.Issue != 12 {
						continue
					}
					if got := fmt.Sprintf("%s %s %s %s", m.Reason, m.Status.Kind, m.Status.Icon, m.Status.Text); got != tc.want {
						t.Errorf("got  %s\nwant %s", got, tc.want)
					}
					return
				}
			}
			t.Fatal("the issue is in no step")
		})
	}
}

func one(m v1alpha1.ProjectMember) []v1alpha1.ProjectMember { return []v1alpha1.ProjectMember{m} }

// ordered is a project over two repositories: #1 is done, web#7 comes after it, and #3, #4 and a second issue
// of #1's step come where their links say.
func ordered() v1alpha1.Project {
	p := feature()
	p.Status.Unserved, p.Status.Truncated = 0, 0
	p.Status.Members = []v1alpha1.ProjectMember{
		after(mem(platform, 3, "open"), on(web, 7, "")),
		became(mem(platform, 1, "open"), v1alpha1.WorkDone, "completed", merged(platform, 2)),
		after(mem(web, 7, "open", task("w2k9x4mc", 1_000_000)), on(platform, 1, v1alpha1.WorkDone)),
		after(mem(platform, 4, "open"), on(web, 7, "")),
		after(became(mem(platform, 5, "open"), v1alpha1.WorkDone, "completed"), on(platform, 1, v1alpha1.WorkDone)),
		after(mem(platform, 6, "open"), on(platform, 1, v1alpha1.WorkDone)),
	}
	return p
}

// stepsOf is each step as a line: its number, its state, its issues, and how many are not shown.
func stepsOf(v projectwire.View) []string {
	var out []string
	for _, s := range v.Steps {
		line := fmt.Sprintf("%d %s:", s.Number, s.State)
		for _, m := range s.Members {
			line += fmt.Sprintf(" %s#%d", m.Repository, m.Issue)
			if m.WaitedBy > 0 {
				line += fmt.Sprintf(" (%d wait)", m.WaitedBy)
			}
		}
		if s.Restricted > 0 {
			line += fmt.Sprintf(" and %d unread", s.Restricted)
		}
		out = append(out, line)
	}
	return out
}

func TestSteps(t *testing.T) {
	view, _ := Filter(ordered(), Viewer{Admin: true}, nil)
	want := []string{"1 done: acme/platform#1", "2 now: acme/web#7 (2 wait) acme/platform#6 acme/platform#5", "3 later: acme/platform#3 acme/platform#4"}
	if got := stepsOf(view); !slices.Equal(got, want) {
		t.Errorf("what is done comes last in a step\ngot  %q\nwant %q", got, want)
	}
	if view.Progress != (projectwire.Progress{Done: 2, Total: 6}) {
		t.Errorf("progress = %+v", view.Progress)
	}

	t.Run("the numbers and the states are the same for a viewer who reads less, and nothing of the rest shows", func(t *testing.T) {
		view, _ := Filter(ordered(), readsOnly(platform), nil)
		want := []string{"1 done: acme/platform#1", "2 now: acme/platform#6 acme/platform#5 and 1 unread", "3 later: acme/platform#3 acme/platform#4"}
		if got := stepsOf(view); !slices.Equal(got, want) {
			t.Errorf("got  %q\nwant %q", got, want)
		}
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"web", "#7", "issue 7", "w2k9x4mc"} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("the view names %q, which the viewer may not read: %s", leak, raw)
			}
		}
	})
	t.Run("an issue the consumer hides is counted, and named nowhere", func(t *testing.T) {
		view, _ := Filter(ordered(), Viewer{Admin: true, Hides: func(repo string, issue int32) bool { return repo == platform && issue == 1 }}, nil)
		if view.Restricted != 1 || view.CostMicroUSD != nil || view.Steps[0].Restricted != 1 || len(view.Steps[0].Members) != 0 {
			t.Errorf("restricted %d, step 1 %+v", view.Restricted, view.Steps[0])
		}
	})
	t.Run("an issue that started all the same does not wait", func(t *testing.T) {
		p := ordered()
		p.Status.Members[3].Tasks = []v1alpha1.ProjectTask{task("d2k9x4mf", 0)}
		view, _ := Filter(p, Viewer{Admin: true}, nil)
		if got := view.Steps[1].Members[0]; got.Repository != web || got.WaitedBy != 1 {
			t.Errorf("%d issues wait for %s#%d, want 1 for %s#7", got.WaitedBy, got.Repository, got.Issue, web)
		}
	})
	t.Run("a project where all is done has no step that is now", func(t *testing.T) {
		p := ordered()
		p.Status.Members = p.Status.Members[1:2]
		view, _ := Filter(p, Viewer{Admin: true}, nil)
		if got := stepsOf(view); !slices.Equal(got, []string{"1 done: acme/platform#1"}) {
			t.Errorf("got %q", got)
		}
	})
}

// What a member asks of the viewer comes from the room that asks, though a newer task has another.
func TestNeedIsTheAskingRooms(t *testing.T) {
	need := &projectwire.Need{Room: "a2k9x4ma", Kind: "merge", ID: "420", Label: "Review", Text: "Approve pull request #420"}
	view, _ := Filter(feature(), Viewer{Admin: true}, map[string]Live{"a2k9x4ma": {NeedsYou: true, Need: need}})
	for _, m := range view.Steps[0].Members {
		if want := m.Issue == 413; m.NeedsYou != want || (m.Need != nil) != want || want && *m.Need != *need {
			t.Errorf("#%d: needs you %v, need %+v", m.Issue, m.NeedsYou, m.Need)
		}
	}
}
