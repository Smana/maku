# Start and the Amount on the Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** You start a project on its page, with one button that says what it may cost at most. The page then says what was spent of that amount and why each issue waits, and lets you pause the project, add to its amount or stop it.

**Before this plan:** the first plan of phase 2, [Start and the amount in the factory](2026-12-31-projects-that-run-phase2-start-and-amount-plan.md), must be merged. Release both together, and upgrade the factory before the broker. The buttons call the factory's five routes, and the amounts are the ones it writes.

**Architecture:** What a Start covers, what it may cost and what an issue waits for are rules of `internal/projectstart`, which the first plan made. The broker asks them about the `Project` it already reads, for one viewer at a time. It adds what only it knows: what this viewer may read, and where they may start tasks. The answer is `project/v1`, and the page, `maku project` and the MCP `project` tool all read it. A button sends what the page showed. The broker checks who pressed, then asks the factory with that person's own token. The factory checks everything again and writes the record.

**Tech Stack:** Go, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 2: "The page", "The amount" and the words of "When an issue starts". Decisions PJ6, PJ7, PJ9 and PJ13.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes, phase 1 of the projects and the first plan of phase 2 applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. The copy had the plans that come before this one. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- No second rule. What a Start covers, what is left and why an issue waits come from `internal/projectstart`. The broker puts words on them, and the page draws them.
- A button is there only for who may press it. Everybody else reads who can.
- What costs money says how much before the press. A press carries what the page showed, so an old page never spends another amount.
- The buttons are the web page's alone. The terminal and a coding agent read the same facts, with a link to the page.
- A viewer never learns the number, the title or the cost of an issue they cannot read.
- Text from GitHub is set as text, never as markup. Logs hold ids, never a title or a body.
- No new setting, no new table, and no new permission in the cluster or on GitHub.
- After a change in `web/src`, run `npm run build` in `web/` and commit `internal/humanapi/ui/dist/` in the same commit.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Web commands need `web/node_modules`: run `npm ci --no-audit --no-fund` in `web/` once.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - The buttons: "Start 7 issues, up to $35.70", "Pause project", "Resume project", "Add $15.30", "Stop here". While they work: "Starting…", "Adding…", "Pausing…", "Resuming…"
  - The top line: "$9.55 of $35.70", "Paused by @sam · 31 Dec, 14:05"
  - Under it: "Each issue starts once the ones it waits for are done. You can pause the project at any time.", "1 more waits for someone who may start tasks in acme/infra."
  - In what needs you: "The amount is used up", "$1.20 of $35.70 left · 3 issues wait for more"
  - On an issue: "Not started", "Paused by @sam", "$1.20 of $35.70 left", "Starts tomorrow: today's 30 tasks are used", "Starting", "Next in line", "Its sub-issues do its work"
  - After a press: "Started 7 issues, up to $35.70. The first tasks appear within a few minutes.", "Added $15.30. What waited for it starts on its own.", "Paused. Running work goes on, and nothing new starts.", "Resumed. Each issue starts when its turn comes.", "Stopped. Running work finishes, and nothing else starts."
  - Before a stop: "Stop the project here?", "Running work finishes. 3 issues go back to not started, and the $1.20 left is gone: a later Start brings its own amount."

## From a press to what the page says

```mermaid
flowchart LR
  button["A button, with what<br/>the page showed"] --> may{"May this person start<br/>tasks there? (broker)"}
  may -->|no| why["The page says why not,<br/>and what to do next"]
  may -->|"yes, with their own token"| same{"Is the project still what<br/>they saw? (factory)"}
  same -->|no| why
  same -->|yes| record["The record<br/>(first plan)"]
  record --> again["The page reads the project<br/>again, and says what changed"]
```

## Who sees what

| The viewer may start tasks in | Before a Start | Once it runs | While it is paused | Once the amount is used up |
|---|---|---|---|---|
| The umbrella's repository | **Start**, for the issues of the repositories where they may | **Pause project**, and **Start** under "Not started" | **Resume project** | **Add $15.30** and **Stop here** |
| Another repository of the project only | **Start**, for those issues | **Start** under "Not started", for those issues. They read who can pause | What they can start once it is resumed, and who can resume it | How much is left, and who can add to it |
| None of them | Who can start it | Who can pause it | Who can resume it | How much is left, and who can add to it |

## File map

| File | Responsible for |
|---|---|
| `internal/projectwire/start.go` (new), `wire.go`, `reason.go` | The amount, the pause and the next Start in `project/v1` |
| `internal/projectview/start.go` (new), `filter.go`, `steps.go` | What one viewer reads of them, the words of each wait, and the issues that no Start covers |
| `internal/humanapi/projectstart.go` (new), `projects.go` | Where the viewer may start tasks |
| `internal/roomview/projectstart.go` (new), `projects.go`, `inert.go` | The same facts in the terminal and for a coding agent, with the page's link |
| `internal/runrequest/projects.go` | The call to the factory's five routes |
| `internal/humanapi/projectacts.go` (new), `server.go`, `internal/app/broker.go` | One route of the broker for each button |
| `web/src/refusals.ts` | Why a press was refused, in words |
| `web/src/project-start.ts` (new) | The buttons, and what they say while they work and after |
| `web/src/projects.ts`, `web/src/app.css`, `web/DESIGN.md` | Where they stand on the page, and how they look |
| `website/content/docs/use/repositories/projects.md`, `concepts/projects.md`, `use/interfaces/` and `reference/` | How to start a project, what the amount means, and the API |

## Task 1: The view says what a person decides

The broker draws a project for one viewer. It now adds three things: the amount, who paused the project, and what a Start pressed now would begin. It counts none of them itself.

- **Who may know the amount.** What the tasks cost together also tells what an issue you cannot read has cost. So a viewer with a hidden issue does not get the amount. Whoever may start tasks in the umbrella's repository gets it all the same, because they decide about it.
- **Who may press.** The rule is the factory's: GitHub lets them write in the repository, and the factory's config names them a maintainer or a starter. The broker asks both, from caches it already has.
- **Issues added later** leave the steps once the project runs, for a list of their own: `notStarted`.
- **A dropped issue** is asked about once, for everything that waits behind it. Until now each task behind it asked in its own room, and the page repeated them all.

This is what the page gets, for a project that runs and had three issues added since:

```json
{
  "amount": {"approvedMicroUSD": 35700000, "spentMicroUSD": 8420000, "leftMicroUSD": 22080000},
  "pending": 2,
  "start": {
    "issues": [{"repository": "acme/web", "issue": 91}],
    "amountMicroUSD": 5100000,
    "others": [{"repository": "acme/infra", "issues": 2}]
  },
  "mayControl": true
}
```

`amount.moreMicroUSD` comes once the amount is used up: what **Add** offers. `paused` is `{"by": "sam", "at": "…"}`. `pending` counts the issues that a pause would hold back.

**Files:**
- Create: `internal/projectwire/start.go`, `internal/projectview/start.go`, `internal/humanapi/projectstart.go`
- Modify: `internal/projectwire/wire.go`, `internal/projectwire/reason.go`, `internal/projectview/filter.go`, `internal/projectview/steps.go`, `internal/humanapi/projects.go`, `website/content/docs/reference/api.md`
- Test: `internal/projectwire/wire_test.go`, `internal/projectview/start_test.go` (new), `internal/projectview/steps_test.go`, `internal/humanapi/projectstart_test.go` (new), `internal/humanapi/projects_test.go`, `internal/humanapi/chatprojects_test.go`, `internal/humanapi/catalogue_test.go`

**Interfaces:**
- Consumes, from the first plan, in `internal/projectstart`:
  - `Next(p *v1alpha1.Project, may func(repository string) bool) (issues []v1alpha1.ProjectStartIssue, microUSD int64, others int)` and `Startable(p *v1alpha1.Project, i int) bool`
  - `Why(p *v1alpha1.Project, i int, at projectorder.Place) string`: the first row of "When an issue starts" that does not hold
  - `Approved(rec *v1alpha1.ProjectRecord) int64`, `Left(rec *v1alpha1.ProjectRecord, held int64) int64`, `Short(p *v1alpha1.Project) (more int64, short bool)` and `Covering(rec *v1alpha1.ProjectRecord, repository string, issue int32) *v1alpha1.ProjectStart`
- Consumes, from the first plan, in the `Project`'s status: `Record`, `SpentMicroUSD`, `HeldMicroUSD` and `TasksPerDay`. The factory wrote the sums there, and `Record.Paused` says who paused and when. So the broker calls neither `Totals` nor `Paused`
- Produces, in `internal/projectwire`:
  - `type Amount struct{ ApprovedMicroUSD, SpentMicroUSD, LeftMicroUSD, MoreMicroUSD int64 }`, `type Act struct{ By string; At time.Time }`
  - `type Start struct{ Issues []StartIssue; AmountMicroUSD int64; Others []StartOthers }`, `type StartIssue struct{ Repository string; Issue int }`, `type StartOthers struct{ Repository string; Issues int }`
  - `View` gains `Amount *Amount`, `Paused *Act`, `Pending int`, `Start *Start`, `MayControl bool` and `NotStarted []Member`
  - `ReasonParent = "parent"`
- Produces, in `internal/projectview`: `Viewer.MayStart func(repository string) bool`, and `StartRepos(p v1alpha1.Project) []string`, the repositories it is asked about
- Produces, in `internal/humanapi`, for task 3: `(s *Server) mayStartTasks(ctx context.Context, p authn.Principal, repository string) (bool, error)`

- [ ] **Step 1: Write the failing tests**

`TestWhatAStartedIssueWaitsFor` has one case for each row of the spec's table, with its words.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/projectview/start_test.go
@@ -0,0 +1,368 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"fmt"
+	"reflect"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+const usd1 = int64(1e6)
+
+var t0 = metav1.NewTime(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))
+
+// pressed is a Start at t0 for issues of acme/platform, and for acme/web#7.
+func pressed(microUSD int64, issues ...int32) v1alpha1.ProjectStart {
+	s := v1alpha1.ProjectStart{By: "alice", At: t0, AmountMicroUSD: microUSD}
+	for _, n := range issues {
+		repo := platform
+		if n == 7 {
+			repo = web
+		}
+		s.Issues = append(s.Issues, v1alpha1.ProjectStartIssue{Repository: repo, Issue: n})
+	}
+	return s
+}
+
+// begun is a task that the Start at t0 began. It waits when reason is the code of a wait before its first run.
+func begun(name, reason string) v1alpha1.ProjectTask {
+	queued := reason == v1alpha1.WaitingDailyBudget || reason == "waiting_run_slot"
+	return v1alpha1.ProjectTask{Name: name, Start: &t0, Reason: reason, Waiting: reason != "" && !queued}
+}
+
+// What the first row of "When an issue starts" that does not hold says on #12, which comes after #14.
+func TestWhatAStartedIssueWaitsFor(t *testing.T) {
+	const room = "h2k9x4mb"
+	line := map[string]Live{room: {Status: &projectwire.Status{Kind: "waiting", Icon: "⏳", Text: "Waiting — its project's amount is used up"}}}
+	stopped := pressed(40*usd1, 12)
+	stopped.Stopped = &v1alpha1.ProjectAct{By: "sam", At: t0}
+	sam := &v1alpha1.ProjectAct{By: "sam", At: t0}
+	for name, tc := range map[string]struct {
+		start  *v1alpha1.ProjectStart // nil: pressed for #12 with $40
+		none   bool                   // nobody pressed Start
+		paused *v1alpha1.ProjectAct
+		closed bool
+		free   bool // #14 is done
+		tasks  []v1alpha1.ProjectTask
+		unread bool  // the viewer may not read another issue of the project
+		held   int64 // by running tasks, over what the project has spent
+		want   string
+	}{
+		"nobody started it":                                     {none: true, want: "not_started not-started ○ Not started"},
+		"it comes after another":                                {want: "blocked waiting ⏳ Waits for #14"},
+		"the project is paused":                                 {paused: sam, want: "paused waiting ⏳ Paused by @sam"},
+		"the umbrella issue is closed":                          {closed: true, paused: sam, want: "paused waiting ⏳ Held back: the project's issue is closed"},
+		"its task is about to come":                             {free: true, want: "next waiting ⏳ Starting"},
+		"the amount left is too small":                          {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ $1.20 of $40.00 left"},
+		"and running work may leave some of its own":            {free: true, held: 1_000_000, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ $0.20 of $40.00 left until running work ends"},
+		"and the viewer may not know the amount":                {free: true, unread: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectAmount)}, want: "amount waiting ⏳ Waiting — its project's amount is used up"},
+		"today's tasks are used":                                {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingTaskLimit)}, want: "tomorrow waiting ⏳ Starts tomorrow: today's 30 tasks are used"},
+		"today's dollars are spent":                             {free: true, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingDailyBudget)}, want: "tomorrow waiting ⏳ Starts tomorrow: today's budget is spent"},
+		"no place is free":                                      {free: true, tasks: []v1alpha1.ProjectTask{begun(room, "waiting_run_slot")}, want: "next waiting ⏳ Next in line"},
+		"it waits for an issue its links do not name":           {free: true, tasks: []v1alpha1.ProjectTask{begun(room, "waiting_dependency")}, want: "blocked waiting ⏳ Waiting — its project's amount is used up"},
+		"its task runs":                                         {tasks: []v1alpha1.ProjectTask{begun(room, "")}, want: "running waiting ⏳ Waiting — its project's amount is used up"},
+		"its task ran when the project was stopped":             {start: &stopped, tasks: []v1alpha1.ProjectTask{begun(room, "")}, want: "running waiting ⏳ Waiting — its project's amount is used up"},
+		"its task waited when the project was stopped":          {start: &stopped, tasks: []v1alpha1.ProjectTask{begun(room, v1alpha1.WaitingProjectPaused)}, want: "not_started not-started ○ Not started"},
+		"its task ended, and its work is not done":              {tasks: []v1alpha1.ProjectTask{{Name: "a2k9x4ma", Start: &t0, Ended: true}}, want: "stopped stopped ■ Its last task ended"},
+		"a task started by hand waits, whatever holds the rest": {none: true, paused: sam, tasks: []v1alpha1.ProjectTask{{Name: "a2k9x4ma", Waiting: true}}, want: "blocked waiting ⏳ Waits for #14"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := feature()
+			blocker := on(platform, 14, "")
+			if tc.free {
+				blocker.Work = v1alpha1.WorkDone
+			}
+			p.Status.Members = []v1alpha1.ProjectMember{after(mem(platform, 12, "open", tc.tasks...), blocker), mem(web, 9, "open")}
+			p.Status.TasksPerDay, p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 30, 38_800_000, 38_800_000+tc.held
+			p.Status.Record = &v1alpha1.ProjectRecord{Paused: tc.paused}
+			switch {
+			case tc.start != nil:
+				p.Status.Record.Starts = []v1alpha1.ProjectStart{*tc.start}
+			case !tc.none:
+				p.Status.Record.Starts = []v1alpha1.ProjectStart{pressed(40*usd1, 12)}
+			}
+			if tc.closed {
+				p.Status.State = v1alpha1.ProjectClosed
+			}
+			view, ok := Filter(p, Viewer{CanRead: func(repo string) bool { return repo == platform || !tc.unread }}, line)
+			if !ok {
+				t.Fatal("the project must be visible")
+			}
+			for _, m := range everyMember(view) {
+				if m.Issue == 12 {
+					if got := fmt.Sprintf("%s %s %s %s", m.Reason, m.Status.Kind, m.Status.Icon, m.Status.Text); got != tc.want {
+						t.Errorf("got  %s\nwant %s", got, tc.want)
+					}
+				}
+			}
+		})
+	}
+}
+
+func everyMember(v projectwire.View) []projectwire.Member {
+	out := slices.Clone(v.NotStarted)
+	for _, s := range v.Steps {
+		out = append(out, s.Members...)
+	}
+	return out
+}
+
+// running is a project that alice started with $40 for #1 to #3 and web#7: #1 is done, #2 runs, #3 comes after it and
+// web#7 waits. #4 and web#8 were added since, and #5 has sub-issues of its own.
+func running() v1alpha1.Project {
+	p := feature()
+	cap5 := func(m v1alpha1.ProjectMember) v1alpha1.ProjectMember { m.CeilingMicroUSD = 5_100_000; return m }
+	parent := mem(platform, 5, "open")
+	parent.Parent = true
+	p.Status.Unserved, p.Status.Truncated = 0, 0
+	p.Status.Members = []v1alpha1.ProjectMember{
+		cap5(became(mem(platform, 1, "open", v1alpha1.ProjectTask{Name: "a2k9x4ma", CostMicroUSD: 3 * usd1, Start: &t0, Ended: true}), v1alpha1.WorkDone, "completed")),
+		cap5(after(mem(platform, 2, "open", begun("h2k9x4mb", "")), on(platform, 1, v1alpha1.WorkDone))),
+		cap5(after(mem(platform, 3, "open", begun("c2k9x4mc", "waiting_dependency")), on(platform, 2, ""))),
+		cap5(mem(web, 7, "open", begun("w2k9x4mc", v1alpha1.WaitingProjectAmount))),
+		cap5(mem(platform, 4, "open")),
+		cap5(mem(web, 8, "open")),
+		parent,
+	}
+	p.Status.Record = &v1alpha1.ProjectRecord{Starts: []v1alpha1.ProjectStart{pressed(40*usd1, 1, 2, 3, 7)}}
+	p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 9_550_000, 38_800_000
+	return p
+}
+
+// starter reads everything and may start tasks in repos.
+func starter(repos ...string) Viewer {
+	return Viewer{Admin: true, MayStart: func(r string) bool { return slices.Contains(repos, r) }}
+}
+
+// controls is what the view says of the amount, the pause and the next Start, in one line.
+func controls(v projectwire.View) string {
+	var out []string
+	if a := v.Amount; a != nil {
+		line := fmt.Sprintf("%.2f of %.2f, %.2f left", float64(a.SpentMicroUSD)/1e6, float64(a.ApprovedMicroUSD)/1e6, float64(a.LeftMicroUSD)/1e6)
+		if a.MoreMicroUSD > 0 {
+			line += fmt.Sprintf(", add %.2f", float64(a.MoreMicroUSD)/1e6)
+		}
+		out = append(out, line)
+	}
+	if v.Paused != nil {
+		out = append(out, "paused by "+v.Paused.By)
+	}
+	if v.Pending > 0 {
+		out = append(out, fmt.Sprintf("%d pending", v.Pending))
+	}
+	if s := v.Start; s != nil {
+		line := "start"
+		for _, i := range s.Issues {
+			line += fmt.Sprintf(" %s#%d", strings.TrimPrefix(i.Repository, "acme/"), i.Issue)
+		}
+		line += fmt.Sprintf(" for %.2f", float64(s.AmountMicroUSD)/1e6)
+		for _, o := range s.Others {
+			line += fmt.Sprintf(", others %s:%d", strings.TrimPrefix(o.Repository, "acme/"), o.Issues)
+		}
+		out = append(out, line)
+	}
+	if v.MayControl {
+		out = append(out, "controls")
+	}
+	return strings.Join(out, "; ")
+}
+
+func TestTheAmountThePauseAndTheNextStart(t *testing.T) {
+	sam := &v1alpha1.ProjectAct{By: "sam", At: t0}
+	for name, tc := range map[string]struct {
+		change func(*v1alpha1.Project)
+		viewer Viewer
+		want   string
+	}{
+		"someone who may start tasks everywhere": {viewer: starter(platform, web),
+			want: "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 web#8 for 10.20; controls"},
+		"someone who may in the umbrella's repository alone": {viewer: starter(platform),
+			want: "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 for 5.10, others web:1; controls"},
+		"someone who may in another repository alone": {viewer: starter(web),
+			want: "9.55 of 40.00, 1.20 left; 2 pending; start web#8 for 5.10, others platform:1"},
+		"someone who reads": {viewer: Viewer{Admin: true},
+			want: "9.55 of 40.00, 1.20 left; 2 pending; start for 0.00, others platform:1, others web:1"},
+		"someone who may not read every issue: no amount, and nothing of the rest": {viewer: readsOnly(platform),
+			want: "2 pending; start for 0.00, others platform:1"},
+		"someone who may not read every issue, and controls the project": {
+			viewer: Viewer{CanRead: readsOnly(platform).CanRead, MayStart: func(string) bool { return true }},
+			want:   "9.55 of 40.00, 1.20 left; 2 pending; start platform#4 for 5.10; controls"},
+		"before the first Start": {viewer: starter(platform, web),
+			change: func(p *v1alpha1.Project) {
+				p.Status.Record = nil
+				p.Status.Members = p.Status.Members[3:]
+				p.Status.Members[0].Tasks = nil
+			},
+			want: "start web#7 platform#4 web#8 for 15.30; controls"},
+		"paused": {viewer: starter(platform), change: func(p *v1alpha1.Project) { p.Status.Record.Paused = sam },
+			want: "9.55 of 40.00, 1.20 left; paused by sam; 2 pending; start platform#4 for 5.10, others web:1; controls"},
+		"used up": {viewer: starter(platform), change: func(p *v1alpha1.Project) {
+			p.Status.Members[1].Work, p.Status.Members[1].Tasks[0].Ended = v1alpha1.WorkDone, true
+			p.Status.Members[2].BlockedBy[0].Work = v1alpha1.WorkDone
+			p.Status.SpentMicroUSD = p.Status.HeldMicroUSD
+		}, want: "38.80 of 40.00, 1.20 left, add 10.20; 2 pending; start platform#4 for 5.10, others web:1; controls"},
+		"stopped: no amount, and everything left needs a Start": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) {
+			p.Status.Record.Starts[0].Stopped = sam
+			p.Status.Members[2].Tasks, p.Status.Members[3].Tasks = nil, nil
+		}, want: "start platform#3 web#7 platform#4 web#8 for 20.40; controls"},
+		"closed": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) { p.Status.State = v1alpha1.ProjectClosed },
+			want: "9.55 of 40.00, 1.20 left; 2 pending; controls"},
+		"nothing left to start": {viewer: starter(platform, web), change: func(p *v1alpha1.Project) { p.Status.Members = p.Status.Members[:1] },
+			want: "9.55 of 40.00, 1.20 left; controls"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := running()
+			if tc.change != nil {
+				tc.change(&p)
+			}
+			view, ok := Filter(p, tc.viewer, nil)
+			if !ok {
+				t.Fatal("the project must be visible")
+			}
+			if got := controls(view); got != tc.want {
+				t.Errorf("got  %s\nwant %s", got, tc.want)
+			}
+		})
+	}
+}
+
+// An issue that no Start covers is in no step once the project runs, and holds none open.
+func TestAnIssueAddedSinceTheStartIsInNoStep(t *testing.T) {
+	names := func(ms []projectwire.Member) (out []string) {
+		for _, m := range ms {
+			out = append(out, fmt.Sprintf("%s#%d %s", m.Repository, m.Issue, m.Reason))
+		}
+		return out
+	}
+	view, _ := Filter(running(), Viewer{Admin: true}, nil)
+	if got, want := stepsOf(view), []string{"1 now: acme/web#7 acme/platform#5 acme/platform#1", "2 later: acme/platform#2 (1 wait)", "3 later: acme/platform#3"}; !slices.Equal(got, want) {
+		t.Errorf("steps\ngot  %q\nwant %q", got, want)
+	}
+	if got, want := names(view.NotStarted), []string{"acme/platform#4 not_started", "acme/web#8 not_started"}; !slices.Equal(got, want) {
+		t.Errorf("not started\ngot  %q\nwant %q", got, want)
+	}
+	if view.Progress != (projectwire.Progress{Done: 1, Total: 7}) {
+		t.Errorf("progress = %+v", view.Progress)
+	}
+
+	t.Run("the first step that is at work is now, though one before it gained an issue", func(t *testing.T) {
+		p := running()
+		p.Status.Members = append(p.Status.Members[:3:3], p.Status.Members[4])
+		view, _ := Filter(p, Viewer{Admin: true}, nil)
+		if got, want := stepsOf(view), []string{"1 done: acme/platform#1", "2 now: acme/platform#2 (1 wait)", "3 later: acme/platform#3"}; !slices.Equal(got, want) {
+			t.Errorf("got  %q\nwant %q", got, want)
+		}
+	})
+	t.Run("a step that holds nothing else is left out", func(t *testing.T) {
+		p := running()
+		p.Status.Members = []v1alpha1.ProjectMember{p.Status.Members[0], after(p.Status.Members[4], on(platform, 1, v1alpha1.WorkDone))}
+		view, _ := Filter(p, Viewer{Admin: true}, nil)
+		if got, want := stepsOf(view), []string{"1 done: acme/platform#1"}; !slices.Equal(got, want) {
+			t.Errorf("got  %q\nwant %q", got, want)
+		}
+	})
+	t.Run("one the viewer may not read is counted once, and in no step", func(t *testing.T) {
+		p := running()
+		p.Status.Members = slices.Delete(p.Status.Members, 3, 4) // web#7
+		view, _ := Filter(p, readsOnly(platform), nil)
+		if view.Restricted != 1 || len(view.NotStarted) != 1 || view.Steps[0].Restricted != 0 {
+			t.Errorf("restricted %d, not started %q, step 1 %+v", view.Restricted, names(view.NotStarted), view.Steps[0])
+		}
+	})
+	t.Run("before the first Start every issue keeps its step", func(t *testing.T) {
+		p := running()
+		p.Status.Record = nil
+		view, _ := Filter(p, Viewer{Admin: true}, nil)
+		if len(view.NotStarted) != 0 || len(view.Steps[0].Members) != 5 {
+			t.Errorf("not started %q, step 1 %q", names(view.NotStarted), names(view.Steps[0].Members))
+		}
+	})
+}
+
+func TestAnIssueWithSubIssuesIsNoneToStart(t *testing.T) {
+	view, _ := Filter(running(), Viewer{Admin: true}, nil)
+	i := slices.IndexFunc(view.Steps[0].Members, func(m projectwire.Member) bool { return m.Issue == 5 })
+	got := view.Steps[0].Members[i]
+	if want := (projectwire.Status{Kind: "not-started", Icon: "○", Text: "Its sub-issues do its work"}); got.Reason != projectwire.ReasonParent || *got.Status != want {
+		t.Errorf("%s %+v, want %s %+v", got.Reason, *got.Status, projectwire.ReasonParent, want)
+	}
+}
+
+// The amount used up asks whoever may add to it, and nobody else.
+func TestAnAmountUsedUpNeedsWhoMayAddToIt(t *testing.T) {
+	p := running()
+	p.Status.Members[1].Work, p.Status.Members[1].Tasks[0].Ended = v1alpha1.WorkDone, true
+	p.Status.SpentMicroUSD = p.Status.HeldMicroUSD
+	for name, tc := range map[string]struct {
+		viewer Viewer
+		want   int
+	}{
+		"who controls the project":                 {starter(platform), 1},
+		"who starts tasks in another of its repos": {starter(web), 0},
+		"who reads": {Viewer{Admin: true}, 0},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if view, _ := Filter(p, tc.viewer, nil); view.NeedsYou != tc.want {
+				t.Errorf("needs you = %d, want %d", view.NeedsYou, tc.want)
+			}
+		})
+	}
+}
+
+// Every task that came right after a dropped issue asks about it in its own room; the project asks once.
+func TestADroppedIssueIsAskedAboutOnce(t *testing.T) {
+	ask := func(name string) v1alpha1.ProjectTask {
+		return v1alpha1.ProjectTask{Name: name, Start: &t0, Waiting: true}
+	}
+	need := func(room string) Live {
+		return Live{NeedsYou: true, Need: &projectwire.Need{Room: room, Kind: "recovery", ID: "dependency_dropped", Label: "Decide", Text: "Start the task anyway, or drop it"}}
+	}
+	live := map[string]Live{"a2k9x4ma": need("a2k9x4ma"), "b2k9x4mb": need("b2k9x4mb")}
+	gone := on(platform, 1, v1alpha1.WorkDropped)
+	p := feature()
+	p.Status.Members = []v1alpha1.ProjectMember{
+		became(mem(platform, 1, "open"), v1alpha1.WorkDropped, "not_planned"),
+		after(mem(platform, 2, "open", ask("a2k9x4ma")), gone),
+		after(mem(web, 3, "open", ask("b2k9x4mb")), gone),
+		after(mem(platform, 4, "open"), on(platform, 2, "")),
+		after(mem(web, 5, "open"), on(platform, 2, ""), on(web, 3, "")),
+	}
+	p.Status.Record = &v1alpha1.ProjectRecord{Starts: []v1alpha1.ProjectStart{pressed(40*usd1, 2, 4)}}
+	needs := func(v projectwire.View) (out []projectwire.Need) {
+		for _, m := range everyMember(v) {
+			if m.Need != nil {
+				out = append(out, *m.Need)
+			}
+		}
+		return out
+	}
+	want := func(text string) []projectwire.Need {
+		return []projectwire.Need{{Room: "a2k9x4ma", Kind: "recovery", ID: "dependency_dropped", Label: "Decide", Text: text}}
+	}
+	view, _ := Filter(p, Viewer{Admin: true}, live)
+	if got := needs(view); view.NeedsYou != 1 || !reflect.DeepEqual(got, want("platform#1 was dropped, and 4 issues wait behind it")) {
+		t.Errorf("needs you %d, %+v", view.NeedsYou, got)
+	}
+	t.Run("a viewer who reads less is told of what they read", func(t *testing.T) {
+		view, _ := Filter(p, readsOnly(platform), live)
+		if got := needs(view); view.NeedsYou != 1 || !reflect.DeepEqual(got, want("platform#1 was dropped, and 2 issues wait behind it")) {
+			t.Errorf("needs you %d, %+v", view.NeedsYou, got)
+		}
+	})
+	t.Run("one that waits alone", func(t *testing.T) {
+		p.Status.Members = p.Status.Members[:2]
+		view, _ := Filter(p, Viewer{Admin: true}, live)
+		if got := needs(view); !reflect.DeepEqual(got, want("platform#1 was dropped, and 1 issue waits behind it")) {
+			t.Errorf("%+v", got)
+		}
+	})
+}
--- a/internal/projectview/steps_test.go
+++ b/internal/projectview/steps_test.go
@@ -42,7 +42,7 @@ func TestReasonsAndTheirWords(t *testing.T) {
 	const done, dropped, reverted = v1alpha1.WorkDone, v1alpha1.WorkDropped, v1alpha1.WorkReverted
 	it := func(tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember { return mem(platform, 12, "open", tasks...) }
 	ended, waits := v1alpha1.ProjectTask{Name: "h2k9x4mb", Ended: true}, v1alpha1.ProjectTask{Name: "h2k9x4mb", Waiting: true}
-	hidden := func(n int32) v1alpha1.ProjectMember { m := it(); m.HiddenBlockers = n; return m }
+	hidden := func(n int32) v1alpha1.ProjectMember { m := it(waits); m.HiddenBlockers = n; return m }
 	nested := it()
 	nested.Project = "n5h7c4sb"
 	line := func(kind, icon, text string) map[string]Live {
@@ -70,28 +70,28 @@ func TestReasonsAndTheirWords(t *testing.T) {
 			members: []v1alpha1.ProjectMember{after(it(task("h2k9x4mb", 0)), on(platform, 14, "")), mem(platform, 14, "open")},
 			live:    line("running", "●", "Running — implementer, 12 min"), want: "running running ● Running — implementer, 12 min"},
 		"a task whose room cannot be read": {members: one(it(task("h2k9x4mb", 0))), want: "running running ● Running"},
-		"it waits for one":                 {members: one(after(it(), on(platform, 14, ""))), want: "blocked waiting ⏳ Waits for #14"},
+		"it waits for one":                 {members: one(after(it(waits), on(platform, 14, ""))), want: "blocked waiting ⏳ Waits for #14"},
 		"it waits for two":                 {members: one(after(it(waits), on(platform, 14, ""), on(platform, 15, done), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3"},
-		"it waits for another owner's":     {members: one(after(it(), on("octo/lib", 3, ""))), want: "blocked waiting ⏳ Waits for octo/lib#3"},
-		"it waits for five": {members: one(after(it(), on(platform, 1, ""), on(platform, 2, ""), on(platform, 3, ""), on(platform, 4, ""), on(platform, 5, ""))),
+		"it waits for another owner's":     {members: one(after(it(waits), on("octo/lib", 3, ""))), want: "blocked waiting ⏳ Waits for octo/lib#3"},
+		"it waits for five": {members: one(after(it(waits), on(platform, 1, ""), on(platform, 2, ""), on(platform, 3, ""), on(platform, 4, ""), on(platform, 5, ""))),
 			want: "blocked waiting ⏳ Waits for #1, #2, #3 and 2 more"},
-		"it waits for one the viewer may not read":        {members: one(after(it(), on(web, 3, reverted))), unread: web, want: "blocked waiting ⏳ Waits for an issue you can't see"},
-		"it waits for some the viewer may not read":       {members: one(after(it(), on(web, 3, ""), on(platform, 14, ""), on(web, 4, ""))), unread: web, want: "blocked waiting ⏳ Waits for #14 and 2 issues you can't see"},
-		"what it waits for was reverted":                  {members: one(after(it(), on(platform, 14, reverted))), want: "blocked waiting ⏳ Waits for #14: its change was reverted"},
-		"what it waits for was dropped":                   {members: one(after(it(), on(platform, 14, dropped))), want: "blocked waiting ⏳ Waits for #14: it was closed without being done"},
-		"one of those it waits for was reverted":          {members: one(after(it(), on(platform, 14, ""), on(web, 3, reverted))), want: "blocked waiting ⏳ Waits for #14 and web#3: the change of web#3 was reverted"},
-		"one of those it waits for was dropped":           {members: one(after(it(), on(platform, 14, dropped), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3: #14 was closed without being done"},
+		"it waits for one the viewer may not read":        {members: one(after(it(waits), on(web, 3, reverted))), unread: web, want: "blocked waiting ⏳ Waits for an issue you can't see"},
+		"it waits for some the viewer may not read":       {members: one(after(it(waits), on(web, 3, ""), on(platform, 14, ""), on(web, 4, ""))), unread: web, want: "blocked waiting ⏳ Waits for #14 and 2 issues you can't see"},
+		"what it waits for was reverted":                  {members: one(after(it(waits), on(platform, 14, reverted))), want: "blocked waiting ⏳ Waits for #14: its change was reverted"},
+		"what it waits for was dropped":                   {members: one(after(it(waits), on(platform, 14, dropped))), want: "blocked waiting ⏳ Waits for #14: it was closed without being done"},
+		"one of those it waits for was reverted":          {members: one(after(it(waits), on(platform, 14, ""), on(web, 3, reverted))), want: "blocked waiting ⏳ Waits for #14 and web#3: the change of web#3 was reverted"},
+		"one of those it waits for was dropped":           {members: one(after(it(waits), on(platform, 14, dropped), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3: #14 was closed without being done"},
 		"its task waits for an issue outside the project": {members: one(it(waits)), live: line("waiting", "⏳", "Waits for #90"), want: "blocked waiting ⏳ Waits for #90"},
 		"and the task's room cannot be read":              {members: one(it(waits)), want: "blocked waiting ⏳ Waits for another issue"},
 		"a blocker Maku cannot see":                       {members: one(hidden(1)), want: "hidden waiting ⏳ Waits for an issue Maku can't see"},
 		"blockers Maku cannot see":                        {members: one(hidden(2)), want: "hidden waiting ⏳ Waits for 2 issues Maku can't see"},
 		"two that wait for each other": {
-			members: []v1alpha1.ProjectMember{after(it(), on(platform, 14, "")), after(mem(platform, 14, "open"), on(platform, 12, ""))},
+			members: []v1alpha1.ProjectMember{after(it(waits), on(platform, 14, "")), after(mem(platform, 14, "open"), on(platform, 12, ""))},
 			want:    "circle waiting ⏳ #12 and #14 wait for each other"},
 		"two that wait for each other, one of them unread": {
-			members: []v1alpha1.ProjectMember{after(it(), on(web, 14, "")), after(mem(web, 14, "open"), on(platform, 12, ""))}, unread: web,
+			members: []v1alpha1.ProjectMember{after(it(waits), on(web, 14, "")), after(mem(web, 14, "open"), on(platform, 12, ""))}, unread: web,
 			want: "circle waiting ⏳ #12 and an issue you can't see wait for each other"},
-		"one that waits for itself":                 {members: one(after(it(), on(platform, 12, ""))), want: "circle waiting ⏳ #12 waits for itself"},
+		"one that waits for itself":                 {members: one(after(it(waits), on(platform, 12, ""))), want: "circle waiting ⏳ #12 waits for itself"},
 		"a project of its own":                      {members: one(nested), want: "nested not-started ○ A project of its own"},
 		"its last task ended":                       {members: one(it(ended)), live: line("stopped", "■", "Stopped — cancelled"), want: "stopped stopped ■ Stopped — cancelled"},
 		"its last task ended, and its room is gone": {members: one(it(ended)), want: "stopped stopped ■ Its last task ended"},
--- a/internal/projectwire/wire_test.go
+++ b/internal/projectwire/wire_test.go
@@ -14,7 +14,11 @@ import (
 
 // The project/v1 example, key for key and in its order.
 const specExample = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","observedAt":"2026-12-16T10:02:11Z","progress":{"done":4,"total":6},"needsYou":1,"costMicroUSD":8420000,"restricted":0,"unserved":1,"truncated":0,` +
-	`"steps":[{"number":1,"state":"now","members":[` + memberExample + `],"restricted":1}],"groups":[{"repository":"acme/platform","members":[` + memberExample + `]}]}`
+	`"amount":{"approvedMicroUSD":35700000,"spentMicroUSD":9550000,"leftMicroUSD":1200000,"moreMicroUSD":15300000},"paused":{"by":"sam","at":"2026-12-16T09:00:00Z"},"pending":3,` +
+	`"start":{"issues":[{"repository":"acme/web","issue":19}],"amountMicroUSD":5100000,"others":[{"repository":"acme/infra","issues":2}]},"mayControl":true,` +
+	`"steps":[{"number":1,"state":"now","members":[` + memberExample + `],"restricted":1}],"notStarted":[` + addedExample + `],"groups":[{"repository":"acme/platform","members":[` + memberExample + `]}]}`
+
+const addedExample = `{"repository":"acme/web","issue":19,"title":"Login button","url":"https://github.com/acme/web/issues/19","state":"open","status":{"kind":"not-started","icon":"○","text":"Not started"},"reason":"not_started","needsYou":false,"costMicroUSD":0}`
 
 const memberExample = `{"repository":"acme/platform","issue":413,"title":"OIDC client","url":"https://github.com/acme/platform/issues/413","state":"open","room":"h2k9x4mb","status":{"kind":"waiting-pr","icon":"⏳","text":"Waiting — review and approve PR #420"},"reason":"needs_you","needsYou":true,"need":{"room":"h2k9x4mb","kind":"merge","id":"420","label":"Review","text":"Approve pull request #420"},"waitedBy":2,"pullRequests":[{"repository":"acme/platform","number":420,"state":"open","url":"https://github.com/acme/platform/pull/420"}],"costMicroUSD":2310000}`
 
@@ -29,7 +33,13 @@ func example() View {
 	return View{Schema: Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
 		Repository: "acme/platform", Issue: 412, State: "open", ObservedAt: &at, Progress: Progress{Done: 4, Total: 6},
 		NeedsYou: 1, CostMicroUSD: &cost, Unserved: 1,
-		Steps:  []Step{{Number: 1, State: StepNow, Members: []Member{oidc}, Restricted: 1}},
+		Amount: &Amount{ApprovedMicroUSD: 35_700_000, SpentMicroUSD: 9_550_000, LeftMicroUSD: 1_200_000, MoreMicroUSD: 15_300_000},
+		Paused: &Act{By: "sam", At: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}, Pending: 3,
+		Start:      &Start{Issues: []StartIssue{{Repository: "acme/web", Issue: 19}}, AmountMicroUSD: 5_100_000, Others: []StartOthers{{Repository: "acme/infra", Issues: 2}}},
+		MayControl: true,
+		Steps:      []Step{{Number: 1, State: StepNow, Members: []Member{oidc}, Restricted: 1}},
+		NotStarted: []Member{{Repository: "acme/web", Issue: 19, Title: "Login button", URL: "https://github.com/acme/web/issues/19", State: "open",
+			Status: &Status{Kind: "not-started", Icon: "○", Text: "Not started"}, Reason: ReasonNotStarted}},
 		Groups: []Group{{Repository: "acme/platform", Members: []Member{oidc}}}}
 }
 
````

The broker asks about several repositories at once, so the tests' fake catalogue needs a lock.

````diff
--- a/internal/humanapi/catalogue_test.go
+++ b/internal/humanapi/catalogue_test.go
@@ -25,6 +25,7 @@ import (
 )
 
 type fakeCatalogue struct {
+	mu       sync.Mutex // a project's page asks about several repositories at once
 	calls    []string
 	err      error
 	repos    []string
@@ -32,8 +33,14 @@ type fakeCatalogue struct {
 	byUser   map[string]bool // access token -> maintainer
 }
 
+func (f *fakeCatalogue) called(with string) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.calls = append(f.calls, with)
+}
+
 func (f *fakeCatalogue) Catalogue(_ context.Context, token, repository, onBehalfOf string) (catalogue.Catalogue, error) {
-	f.calls = append(f.calls, token+"|"+repository+"|"+onBehalfOf)
+	f.called(token + "|" + repository + "|" + onBehalfOf)
 	if f.err != nil {
 		return catalogue.Catalogue{}, f.err
 	}
@@ -41,7 +48,7 @@ func (f *fakeCatalogue) Catalogue(_ context.Context, token, repository, onBehalf
 }
 
 func (f *fakeCatalogue) Repositories(_ context.Context, token string) ([]string, error) {
-	f.calls = append(f.calls, token+"|*repos*")
+	f.called(token + "|*repos*")
 	if f.reposErr != nil {
 		return nil, f.reposErr
 	}
--- a/internal/humanapi/chatprojects_test.go
+++ b/internal/humanapi/chatprojects_test.go
@@ -96,6 +96,7 @@ func TestChatProjectGet(t *testing.T) {
 
 	waits := testMember("Smana/pub", 415, "open")
 	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/pub", Issue: 414}, {Repository: "Smana/priv", Issue: 8}}
+	waits.Tasks = []factoryv1.ProjectTask{{Name: "d2k9x4mf", Waiting: true}}
 	internalRoomProject := testProject("p234567c", "Smana/pub", 420, factoryv1.ProjectOpen,
 		testMember("Smana/pub", 413, "open", roomID),
 		testMember("Smana/pub", 414, "open", roomC),
--- a/internal/humanapi/projects_test.go
+++ b/internal/humanapi/projects_test.go
@@ -362,6 +362,7 @@ func TestProjectPageNamesOnlyWhatTheViewerReads(t *testing.T) {
 	done.Work = factoryv1.WorkDone
 	done.PullRequests = []factoryv1.ProjectPullRequest{{Repository: "Smana/b", Number: 91, State: "merged", URL: "https://github.com/Smana/b/pull/91"}}
 	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/b", Issue: 90}}
+	waits.Tasks = []factoryv1.ProjectTask{{Name: "d2k9x4mf", Waiting: true}}
 	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}, "Smana/b": {"dev2"}})
 	e := setup(t, abc(t), w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{
 		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, done, waits)}}))
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/projectstart_test.go
@@ -0,0 +1,78 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"errors"
+	"net/http"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// startedProject is an open project on Smana/a: #413 was started with $10 and waits for the amount, Smana/b#7 was
+// added since.
+func startedProject() factoryv1.Project {
+	at := metav1.NewTime(time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))
+	p := testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, testMember("Smana/a", 413, "open"), testMember("Smana/b", 7, "open"))
+	p.Status.Members[0].CeilingMicroUSD, p.Status.Members[1].CeilingMicroUSD = 5_100_000, 5_100_000
+	p.Status.Members[0].Tasks = []factoryv1.ProjectTask{{Name: roomID, Start: &at, Waiting: true, Reason: factoryv1.WaitingProjectAmount}}
+	p.Status.Record = &factoryv1.ProjectRecord{Starts: []factoryv1.ProjectStart{{By: "dev1", At: at, AmountMicroUSD: 10_000_000,
+		Issues: []factoryv1.ProjectStartIssue{{Repository: "Smana/a", Issue: 413}}}}}
+	p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = 9_000_000, 9_000_000
+	return p
+}
+
+// starters serves startedProject: dev1 and dev2 write Smana/a, dev1 writes Smana/b too, and the factory names dev1 a
+// maintainer.
+func starters(t *testing.T, src *fakeCatalogue, opts ...option) (env, *gitHubWorld) {
+	t.Helper()
+	e, w := ssoEnv(t, &fakeProjects{items: []factoryv1.Project{startedProject()}},
+		append([]option{func(s *Server, _ *fanout.Hub, _ *hubView) { s.Catalogue = NewCatalogueCache(src, nil, nil) }}, opts...)...)
+	w.set(func() {
+		w.reads = nil
+		w.writes = map[string][]string{"Smana/a": {"dev1", "dev2"}, "Smana/b": {"dev1"}}
+	})
+	return e, w
+}
+
+func TestTheProjectPageOffersWhatTheViewerMayStart(t *testing.T) {
+	for name, tc := range map[string]struct {
+		user     string
+		err      error // the factory's answer
+		controls bool
+		start    int // the issues their Start would cover
+		others   int // the repositories where somebody else may
+		needs    int
+	}{
+		"a maintainer who writes both repositories": {user: "dev1", controls: true, start: 1, needs: 1},
+		"someone who writes, and is no starter":     {user: "dev2", others: 1},
+		"someone who reads":                         {user: "dev3", others: 1},
+		"the factory serves neither repository":     {user: "dev1", err: runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}, others: 1},
+		"the factory does not answer":               {user: "dev1", err: errors.New("down"), others: 1}, // fails closed so knowsAmounts never leaks private spend on transient errors
+	} {
+		t.Run(name, func(t *testing.T) {
+			e, _ := starters(t, &fakeCatalogue{err: tc.err, byUser: map[string]bool{"tok-dev1": true}})
+			h := header(tc.user, "X-Test-Token", "tok-"+tc.user)
+			view, _, code := projectPage(t, e, projectSSO, h)
+			if code != http.StatusOK || view.Start == nil {
+				t.Fatalf("%d %+v", code, view)
+			}
+			if view.MayControl != tc.controls || len(view.Start.Issues) != tc.start || len(view.Start.Others) != tc.others || view.NeedsYou != tc.needs {
+				t.Errorf("controls %v, start %+v, needs you %d", view.MayControl, view.Start, view.NeedsYou)
+			}
+			if want := (projectwire.Amount{ApprovedMicroUSD: 10_000_000, SpentMicroUSD: 9_000_000, LeftMicroUSD: 1_000_000, MoreMicroUSD: 5_100_000}); view.Amount == nil || *view.Amount != want {
+				t.Errorf("amount %+v, want %+v", view.Amount, want)
+			}
+			if rows := projectRows(t, e, "", h); len(rows) != 1 || rows[0].NeedsYou != tc.needs {
+				t.Errorf("the index says %+v, want %d needs", rows, tc.needs)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectwire ./internal/projectview ./internal/humanapi -run 'Project|View|Start' -count=1
```

Expected: none of the three builds. They say `unknown field Amount in struct literal of type View`, `unknown field MayStart in struct literal of type Viewer` and `view.Start undefined`.

- [ ] **Step 3: Write the fields**

````diff
--- a/internal/projectwire/reason.go
+++ b/internal/projectwire/reason.go
@@ -15,8 +15,9 @@ const (
 	ReasonBlocked    = "blocked"     // an issue it comes after is not done
 	ReasonAmount     = "amount"      // what is left of the amount approved does not cover a run
 	ReasonTomorrow   = "tomorrow"    // today's tasks are used, so it starts tomorrow
-	ReasonNext       = "next"        // it waits for a free place
+	ReasonNext       = "next"        // it waits for a free place, or its task is about to come
 	ReasonNested     = "nested"      // it is a project of its own, whose page says where it stands
+	ReasonParent     = "parent"      // it has sub-issues of its own, listed beside it, and they do its work
 	ReasonStopped    = "stopped"     // its last task ended or its change was reverted, and nothing holds it back
 	ReasonNotStarted = "not_started" // nothing holds it back, and no task has started
 )
new file mode 100644
--- /dev/null
+++ b/internal/projectwire/start.go
@@ -0,0 +1,45 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectwire
+
+import "time"
+
+// Amount is what a project's Starts approved, and how far it went. A running task counts at its full cap until it
+// ends, so what is left may be less than what was approved and is not spent.
+type Amount struct {
+	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
+	// SpentMicroUSD is what the tasks those Starts began have cost.
+	SpentMicroUSD int64 `json:"spentMicroUSD"`
+	LeftMicroUSD  int64 `json:"leftMicroUSD"`
+	// MoreMicroUSD is what the issues that wait for it may still cost: what Add offers. Set once the amount is used
+	// up, when no running task can give any of it back.
+	MoreMicroUSD int64 `json:"moreMicroUSD,omitempty"`
+}
+
+// Act is who did something to a project, by their GitHub login, and when.
+type Act struct {
+	By string    `json:"by"`
+	At time.Time `json:"at"`
+}
+
+// Start is what a Start pressed now would begin.
+type Start struct {
+	// Issues are those the viewer may start, in the project's order.
+	Issues []StartIssue `json:"issues"`
+	// AmountMicroUSD is the most they may cost together.
+	AmountMicroUSD int64 `json:"amountMicroUSD"`
+	// Others are the issues that somebody else has to start, as far as the viewer may read them.
+	Others []StartOthers `json:"others,omitempty"`
+}
+
+// StartIssue is one issue that a Start covers.
+type StartIssue struct {
+	Repository string `json:"repository"`
+	Issue      int    `json:"issue"`
+}
+
+// StartOthers counts a repository's issues that the viewer may not start.
+type StartOthers struct {
+	Repository string `json:"repository"`
+	Issues     int    `json:"issues"`
+}
--- a/internal/projectwire/wire.go
+++ b/internal/projectwire/wire.go
@@ -35,8 +35,22 @@ type View struct {
 	Truncated    int    `json:"truncated"`
 	// Following is true when the caller explicitly follows this project.
 	Following bool `json:"following,omitempty"`
+	// Amount is absent before the first Start, once the project was stopped, and for a viewer who may not read
+	// every member, unless they MayControl it.
+	Amount *Amount `json:"amount,omitempty"`
+	// Paused is who paused the project, absent while it is not.
+	Paused *Act `json:"paused,omitempty"`
+	// Pending counts the issues that a Start approved and no work has begun on: a pause holds them back.
+	Pending int `json:"pending,omitempty"`
+	// Start is absent when there is nothing to start, and while the umbrella issue is closed.
+	Start *Start `json:"start,omitempty"`
+	// MayControl: the viewer may start tasks in the project's own repository, so they may pause it, add to its
+	// amount and stop it.
+	MayControl bool `json:"mayControl,omitempty"`
 	// Steps are the members in the order of their "blocked by" links, as every surface shows them.
 	Steps []Step `json:"steps"`
+	// NotStarted are, once the project runs, the members that the next Start would cover. They are in no step.
+	NotStarted []Member `json:"notStarted,omitempty"`
 	// Groups are the same members by repository, for a reader from before the steps.
 	Groups []Group `json:"groups,omitempty"`
 }
````

- [ ] **Step 4: Fill them for one viewer**

`standing` says why an issue stands where it does. It asks `Why` first, then puts the words on the answer.

````diff
--- a/internal/projectview/filter.go
+++ b/internal/projectview/filter.go
@@ -12,6 +12,7 @@ import (
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectstart"
 	"github.com/Smana/maku/internal/projectwire"
 )
 
@@ -24,6 +25,8 @@ type Viewer struct {
 	CanRead func(repository string) bool
 	// Hides, when set, holds back an issue of a repository the viewer reads, as if it did not.
 	Hides func(repository string, issue int32) bool
+	// MayStart is where the viewer may start tasks, asked for StartRepos' repositories alone. nil: nowhere.
+	MayStart func(repository string) bool
 }
 
 // reads fails closed: no repository, or no check, reads nothing.
@@ -65,23 +68,39 @@ func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.Vie
 		Unserved: int(p.Status.Unserved), Truncated: int(p.Status.Truncated), Groups: []projectwire.Group{}}
 	at := map[string]int{} // a repository's index in view.Groups
 	places := projectorder.Order(p.Status.Members)
-	view.Steps = steps(p.Status.Members, places)
-	var cost int64
+	members, apart := make([]*projectwire.Member, len(places)), make([]bool, len(places)) // nil for one v may not read
 	for k, m := range p.Status.Members {
-		step := &view.Steps[places[k].Step-1]
+		apart[k] = runs(&p) && projectstart.Startable(&p, k)
 		if !v.sees(m.Repository, m.Issue) {
-			view.Restricted++
-			step.Restricted++
 			continue
 		}
 		out := memberOf(m, v, live)
-		out.Reason, out.Status = standing(m, places[k], out, v)
+		out.Reason, out.Status = standing(&p, k, places[k], out, v)
 		for _, j := range places[k].Holds {
 			if next := p.Status.Members[j]; v.sees(next.Repository, next.Issue) && !started(next) {
 				out.WaitedBy++
 			}
 		}
-		step.Members = append(step.Members, out)
+		members[k] = &out
+	}
+	view.NeedsYou = -askOnce(&p, places, v, members)
+	view.Steps = steps(p.Status.Members, places, apart)
+	var cost int64
+	for k, m := range p.Status.Members {
+		step, out := &view.Steps[places[k].Step-1], members[k]
+		switch {
+		case out == nil && apart[k]:
+			view.Restricted++
+			continue
+		case out == nil:
+			view.Restricted++
+			step.Restricted++
+			continue
+		case apart[k]:
+			view.NotStarted = append(view.NotStarted, *out)
+		default:
+			step.Members = append(step.Members, *out)
+		}
 		view.Progress.Total++
 		if finished(m) {
 			view.Progress.Done++
@@ -96,8 +115,9 @@ func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.Vie
 			at[m.Repository] = i
 			view.Groups = append(view.Groups, projectwire.Group{Repository: m.Repository})
 		}
-		view.Groups[i].Members = append(view.Groups[i].Members, out)
+		view.Groups[i].Members = append(view.Groups[i].Members, *out)
 	}
+	view.Steps = slices.DeleteFunc(view.Steps, func(s projectwire.Step) bool { return len(s.Members) == 0 && s.Restricted == 0 })
 	slices.SortStableFunc(view.Groups, func(a, b projectwire.Group) int {
 		if home := cmp.Compare(rank(a.Repository != p.Spec.Repository), rank(b.Repository != p.Spec.Repository)); home != 0 {
 			return home
@@ -110,6 +130,7 @@ func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.Vie
 	if view.Restricted == 0 {
 		view.CostMicroUSD = &cost
 	}
+	decide(&view, &p, places, v)
 	return view, true
 }
 
new file mode 100644
--- /dev/null
+++ b/internal/projectview/start.go
@@ -0,0 +1,210 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"fmt"
+	"slices"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectstart"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// askDropped is the id of a task's need when an issue it waited for was dropped: the factory's reason code.
+const askDropped = "dependency_dropped"
+
+// mayStart reports whether v may start tasks in a repository. Without the consumer's answers, in none.
+func (v Viewer) mayStart(repository string) bool {
+	return v.MayStart != nil && v.reads(repository) && v.MayStart(repository)
+}
+
+// StartRepos is every repository Filter asks MayStart about for p: its own, and those of the issues left to start.
+func StartRepos(p v1alpha1.Project) []string {
+	out := []string{p.Spec.Repository}
+	for i, m := range p.Status.Members {
+		if projectstart.Startable(&p, i) && !slices.Contains(out, m.Repository) {
+			out = append(out, m.Repository)
+		}
+	}
+	return out
+}
+
+// runs reports whether a Start of p is in force: its amount is approved, and nobody stopped the project since.
+func runs(p *v1alpha1.Project) bool { return projectstart.Approved(p.Status.Record) > 0 }
+
+// decide puts on view what p's Starts approved and how far it went, who paused it, what the next Start would begin,
+// and whether v may do any of it.
+func decide(view *projectwire.View, p *v1alpha1.Project, places []projectorder.Place, v Viewer) {
+	rec := p.Status.Record
+	view.MayControl = v.mayStart(p.Spec.Repository)
+	if runs(p) && v.knowsAmounts(p) {
+		more, _ := projectstart.Short(p)
+		view.Amount = &projectwire.Amount{ApprovedMicroUSD: projectstart.Approved(rec), SpentMicroUSD: p.Status.SpentMicroUSD,
+			LeftMicroUSD: projectstart.Left(rec, p.Status.HeldMicroUSD), MoreMicroUSD: more}
+		if more > 0 && view.MayControl {
+			view.NeedsYou++
+		}
+	}
+	if rec != nil && rec.Paused != nil {
+		view.Paused = &projectwire.Act{By: rec.Paused.By, At: rec.Paused.At.UTC()}
+	}
+	for i := range p.Status.Members {
+		m := p.Status.Members[i]
+		if (view.MayControl || v.sees(m.Repository, m.Issue)) && pending(p, i, places[i]) {
+			view.Pending++
+		}
+	}
+	if p.Status.State != v1alpha1.ProjectClosed {
+		view.Start = nextStart(p, v)
+	}
+}
+
+// nextStart is what v's Start would begin, and what somebody else has to start. nil when v sees nothing to start.
+func nextStart(p *v1alpha1.Project, v Viewer) *projectwire.Start {
+	issues, microUSD, others := projectstart.Next(p, v.mayStart)
+	out := &projectwire.Start{Issues: make([]projectwire.StartIssue, 0, len(issues)), AmountMicroUSD: microUSD}
+	for _, i := range issues {
+		out.Issues = append(out.Issues, projectwire.StartIssue{Repository: i.Repository, Issue: int(i.Issue)})
+	}
+	for i := 0; others > 0 && i < len(p.Status.Members); i++ {
+		m := &p.Status.Members[i]
+		if !projectstart.Startable(p, i) || v.mayStart(m.Repository) || !v.sees(m.Repository, m.Issue) {
+			continue
+		}
+		at := slices.IndexFunc(out.Others, func(o projectwire.StartOthers) bool { return o.Repository == m.Repository })
+		if at < 0 {
+			at, out.Others = len(out.Others), append(out.Others, projectwire.StartOthers{Repository: m.Repository})
+		}
+		out.Others[at].Issues++
+	}
+	if len(out.Issues) == 0 && len(out.Others) == 0 {
+		return nil
+	}
+	return out
+}
+
+// pending reports whether a Start approved member i of p and no work has begun on it.
+func pending(p *v1alpha1.Project, i int, at projectorder.Place) bool {
+	m := p.Status.Members[i]
+	if finished(m) || worked(p, m) {
+		return false
+	}
+	why := projectstart.Why(p, i, at)
+	return why != projectwire.ReasonNotStarted && (why != "" || !started(m))
+}
+
+// worked reports whether a task is at work on m that the Start in force did not begin: someone started it by hand, or
+// the project was stopped since.
+func worked(p *v1alpha1.Project, m v1alpha1.ProjectMember) bool {
+	start := projectstart.Covering(p.Status.Record, m.Repository, m.Issue)
+	return slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool {
+		return !t.Ended && !t.Waiting && (start == nil || !t.Start.Equal(&start.At))
+	})
+}
+
+// heldByStart is what keeps an approved issue m of p from starting, in words: one of the reasons that come from the
+// Start and not from a link.
+func heldByStart(p *v1alpha1.Project, m v1alpha1.ProjectMember, why string, v Viewer) string {
+	switch rec := p.Status.Record; why {
+	case projectwire.ReasonPaused:
+		if p.Status.State == v1alpha1.ProjectClosed {
+			return "Held back: the project's issue is closed"
+		}
+		return "Paused by @" + rec.Paused.By
+	case projectwire.ReasonAmount:
+		if !v.knowsAmounts(p) {
+			break
+		}
+		left := fmt.Sprintf("%s of %s left", usd(projectstart.Left(rec, p.Status.HeldMicroUSD)), usd(projectstart.Approved(rec)))
+		if p.Status.HeldMicroUSD > p.Status.SpentMicroUSD { // a running task counts at its full cap
+			left += " until running work ends"
+		}
+		return left
+	case projectwire.ReasonTomorrow:
+		switch n := p.Status.TasksPerDay; {
+		case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && t.Reason == v1alpha1.WaitingDailyBudget }):
+			return "Starts tomorrow: today's budget is spent"
+		case n == 1:
+			return "Starts tomorrow: today's one task is used"
+		case n > 1:
+			return fmt.Sprintf("Starts tomorrow: today's %d tasks are used", n)
+		}
+		return "Starts tomorrow: today's tasks are used"
+	case projectwire.ReasonNext:
+		return "Next in line"
+	}
+	return ""
+}
+
+// knowsAmounts reports whether v may know what p's tasks cost together: with a member they may not read, only whoever
+// controls the project may.
+func (v Viewer) knowsAmounts(p *v1alpha1.Project) bool {
+	return v.mayStart(p.Spec.Repository) || !slices.ContainsFunc(p.Status.Members, func(m v1alpha1.ProjectMember) bool { return !v.sees(m.Repository, m.Issue) })
+}
+
+// askOnce leaves one need for each dropped issue, on the first task that asks about it, and says how many issues wait
+// behind it. Every task that came right after that issue asks in its own room.
+func askOnce(p *v1alpha1.Project, places []projectorder.Place, v Viewer, members []*projectwire.Member) (fewer int) {
+	asked := map[string]bool{}
+	for i, m := range members {
+		if m == nil || m.Need == nil || m.Need.ID != askDropped {
+			continue
+		}
+		b := slices.IndexFunc(places[i].By, func(b v1alpha1.ProjectBlocker) bool { return b.Work == v1alpha1.WorkDropped })
+		if b < 0 {
+			continue
+		}
+		dropped := places[i].By[b]
+		key := fmt.Sprintf("%s#%d", dropped.Repository, dropped.Issue)
+		if asked[key] {
+			m.Need, fewer = nil, fewer+1
+			continue
+		}
+		asked[key] = true
+		name := "An issue you can't see"
+		if v.sees(dropped.Repository, dropped.Issue) {
+			name = projectwire.IssueName(p.Spec.Repository, dropped.Repository, int(dropped.Issue))
+		}
+		n := behind(p, places, v, dropped)
+		words := "issues wait"
+		if n == 1 {
+			words = "issue waits"
+		}
+		need := *m.Need
+		need.Text = fmt.Sprintf("%s was dropped, and %d %s behind it", name, n, words)
+		m.Need, m.WaitedBy = &need, 0
+	}
+	return fewer
+}
+
+// behind counts the issues v sees that come after b, directly or through others, and have not started.
+func behind(p *v1alpha1.Project, places []projectorder.Place, v Viewer, b v1alpha1.ProjectBlocker) int {
+	after := map[int]bool{}
+	var next []int
+	for i, at := range places {
+		if slices.ContainsFunc(at.By, func(o v1alpha1.ProjectBlocker) bool { return o.Repository == b.Repository && o.Issue == b.Issue }) {
+			next = append(next, i)
+		}
+	}
+	n := 0
+	for len(next) > 0 {
+		i := next[len(next)-1]
+		next = next[:len(next)-1]
+		if after[i] {
+			continue
+		}
+		after[i] = true
+		if m := p.Status.Members[i]; v.sees(m.Repository, m.Issue) && !started(m) {
+			n++
+		}
+		next = append(next, places[i].Holds...)
+	}
+	return n
+}
+
+// usd is an amount to the cent.
+func usd(micro int64) string {
+	cents := (micro + 5000) / 10000
+	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
+}
--- a/internal/projectview/steps.go
+++ b/internal/projectview/steps.go
@@ -11,6 +11,7 @@ import (
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectstart"
 	"github.com/Smana/maku/internal/projectwire"
 	"github.com/Smana/maku/internal/summary"
 )
@@ -22,8 +23,8 @@ const (
 	kindNotStarted = "not-started"
 )
 
-// steps are the project's steps, empty, each with its number and its state.
-func steps(members []v1alpha1.ProjectMember, places []projectorder.Place) []projectwire.Step {
+// steps are the project's steps, empty, each with its number and its state. An issue that is apart is in none.
+func steps(members []v1alpha1.ProjectMember, places []projectorder.Place, apart []bool) []projectwire.Step {
 	last := 0
 	for _, at := range places {
 		last = max(last, at.Step)
@@ -33,7 +34,7 @@ func steps(members []v1alpha1.ProjectMember, places []projectorder.Place) []proj
 		out[i] = projectwire.Step{Number: i + 1, State: projectwire.StepDone, Members: []projectwire.Member{}}
 	}
 	for i, m := range members {
-		if !finished(m) {
+		if !finished(m) && !apart[i] {
 			out[places[i].Step-1].State = projectwire.StepLater
 		}
 	}
@@ -63,9 +64,10 @@ func settled(m projectwire.Member) bool {
 	return m.Reason == projectwire.ReasonDone || m.Reason == projectwire.ReasonDropped
 }
 
-// standing is why m stands where it does, the first of projectwire's reasons that holds, and v's words for it.
-// at is its place in the order; out is m on the wire, whose status is still its room's.
-func standing(m v1alpha1.ProjectMember, at projectorder.Place, out projectwire.Member, v Viewer) (string, *projectwire.Status) {
+// standing is why member i of p stands where it does, the first of projectwire's reasons that holds, and v's words
+// for it. at is its place in the order; out is the member on the wire, whose status is still its room's.
+func standing(p *v1alpha1.Project, i int, at projectorder.Place, out projectwire.Member, v Viewer) (string, *projectwire.Status) {
+	m := p.Status.Members[i]
 	say := func(kind, icon, text string) *projectwire.Status {
 		return &projectwire.Status{Kind: kind, Icon: icon, Text: text}
 	}
@@ -79,17 +81,43 @@ func standing(m v1alpha1.ProjectMember, at projectorder.Place, out projectwire.M
 		return projectwire.ReasonDropped, say(summary.KindStopped, "■", "Closed as not planned")
 	case out.NeedsYou:
 		return projectwire.ReasonNeedsYou, room(summary.KindWaitingYou, "⏳", "Needs you")
-	case started(m):
+	case worked(p, m):
 		return projectwire.ReasonRunning, room(summary.KindRunning, "●", "Running")
-	case at.Why != "":
-		return at.Why, say(summary.KindWaiting, "⏳", heldBy(m, at, v))
-	case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return t.Waiting }): // for an issue that is not in the project
-		return projectwire.ReasonBlocked, room(summary.KindWaiting, "⏳", "Waits for another issue")
+	}
+	why := projectstart.Why(p, i, at)
+	if slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && t.Start == nil }) {
+		why = at.Why // started by hand: only its links hold it back
+	}
+	switch why {
+	case projectwire.ReasonNotStarted:
+		return unstarted(m, room, say)
+	case projectwire.ReasonCircle, projectwire.ReasonHidden, projectwire.ReasonBlocked:
+		return why, say(summary.KindWaiting, "⏳", heldBy(m, at, v))
+	case "":
+		switch {
+		case started(m):
+			return projectwire.ReasonRunning, room(summary.KindRunning, "●", "Running")
+		case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended }): // for an issue that is not in the project
+			return projectwire.ReasonBlocked, room(summary.KindWaiting, "⏳", "Waits for another issue")
+		}
+		return projectwire.ReasonNext, say(summary.KindWaiting, "⏳", "Starting") // the factory takes a Start to GitHub within minutes
+	}
+	if text := heldByStart(p, m, why, v); text != "" {
+		return why, say(summary.KindWaiting, "⏳", text)
+	}
+	return why, room(summary.KindWaiting, "⏳", "Its project's amount is used up")
+}
+
+// unstarted is why no work is on m, an issue that no Start speaks for.
+func unstarted(m v1alpha1.ProjectMember, room, say func(kind, icon, text string) *projectwire.Status) (string, *projectwire.Status) {
+	switch {
 	case m.Project != "":
 		return projectwire.ReasonNested, say(kindNotStarted, "○", "A project of its own")
-	case work == v1alpha1.WorkReverted:
+	case m.Parent:
+		return projectwire.ReasonParent, say(kindNotStarted, "○", "Its sub-issues do its work")
+	case m.Work == v1alpha1.WorkReverted:
 		return projectwire.ReasonStopped, say(summary.KindFailed, "✗", "Its change was reverted")
-	case len(m.Tasks) > 0:
+	case len(m.Tasks) > 0 && m.Tasks[0].Ended:
 		return projectwire.ReasonStopped, room(summary.KindStopped, "■", "Its last task ended")
 	}
 	return projectwire.ReasonNotStarted, say(kindNotStarted, "○", "Not started")
````

- [ ] **Step 5: Ask who may start tasks where**

While the factory does not answer, GitHub's word is enough to show a button: the factory checks again at the press.

````diff
--- a/internal/humanapi/projects.go
+++ b/internal/humanapi/projects.go
@@ -237,6 +237,7 @@ func (s *Server) projectIndex(ctx context.Context, p authn.Principal, withClosed
 		}
 	}
 	viewer, access, _ := s.projectViewer(ctx, p, projectRepos(kept), nil)
+	viewer.MayStart = s.projectStarters(ctx, p, amountsUsedUp(kept))
 	live := s.projectLive(ctx, p, kept, viewer)
 	subs, _ := s.loadSubscriptions(ctx, p)
 	rows := []projectwire.Row{}
@@ -327,6 +328,7 @@ func (s *Server) projectFor(ctx context.Context, id string, p authn.Principal) (
 	}
 	one := []factoryv1.Project{project}
 	viewer, access, unverified := s.projectViewer(ctx, p, namedRepos(project), nil)
+	viewer.MayStart = s.projectStarters(ctx, p, projectview.StartRepos(project))
 	view, ok := projectview.Filter(project, viewer, s.projectLive(ctx, p, one, viewer))
 	switch {
 	case ok:
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/projectstart.go
@@ -0,0 +1,71 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"errors"
+	"slices"
+
+	"golang.org/x/sync/errgroup"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/projectstart"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// projectStarters is where p may start tasks among repos, for a page that offers only what p may press. Nowhere
+// without a factory, or without a token of their own, which every press carries there.
+func (s *Server) projectStarters(ctx context.Context, p authn.Principal, repos []string) func(repository string) bool {
+	if p.Sponsored || p.AccessToken == "" || s.Catalogue == nil {
+		return nil
+	}
+	may := make([]bool, len(repos))
+	var g errgroup.Group
+	g.SetLimit(roomRepoCheckLimit)
+	for i, repo := range repos {
+		g.Go(func() error {
+			var err error
+			if may[i], err = s.mayStartTasks(ctx, p, repo); err != nil {
+				s.log().Warn("who may start tasks is unverified", "repository", repo, errAttr(err))
+			}
+			return nil
+		})
+	}
+	_ = g.Wait()
+	return func(repository string) bool {
+		i := slices.Index(repos, repository)
+		return i >= 0 && may[i]
+	}
+}
+
+// mayStartTasks is the factory's rule for p on repository: GitHub lets them write there, and the factory names them a
+// maintainer, or a starter. Fails closed on transient factory errors so knowsAmounts never leaks private-member spend
+// to a writer who is not a maintainer/starter.
+func (s *Server) mayStartTasks(ctx context.Context, p authn.Principal, repository string) (bool, error) {
+	writes, err := s.writesRepository(ctx, repository, p)
+	if err != nil || !writes {
+		return false, err
+	}
+	c, err := s.Catalogue.Get(ctx, p, repository, "")
+	var refused runrequest.ErrRefused
+	switch {
+	case errors.As(err, &refused):
+		return false, nil
+	case err != nil:
+		return false, err
+	}
+	return c.Maintainer || c.Starter, nil
+}
+
+// amountsUsedUp is the repository of every project whose amount is used up: whoever may start tasks there is asked.
+func amountsUsedUp(projects []factoryv1.Project) []string {
+	var out []string
+	for i := range projects {
+		if _, short := projectstart.Short(&projects[i]); short && !slices.Contains(out, projects[i].Spec.Repository) {
+			out = append(out, projects[i].Spec.Repository)
+		}
+	}
+	return out
+}
````

- [ ] **Step 6: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -769,6 +769,10 @@ unfiltered object never leaves the broker.
   "restricted": 0,
   "unserved": 2,
   "truncated": 0,
+  "amount": {"approvedMicroUSD": 35700000, "spentMicroUSD": 8420000, "leftMicroUSD": 22080000},
+  "pending": 2,
+  "start": {"issues": [{"repository": "acme/web", "issue": 91}], "amountMicroUSD": 5100000, "others": [{"repository": "acme/infra", "issues": 2}]},
+  "mayControl": true,
   "steps": [
     {
       "number": 1,
@@ -792,6 +796,8 @@ unfiltered object never leaves the broker.
       ]
     }
   ],
+  "notStarted": [{"repository": "acme/web", "issue": 91, "title": "Logout button", "url": "https://github.com/acme/web/issues/91", "state": "open",
+    "status": {"kind": "not-started", "icon": "○", "text": "Not started"}, "reason": "not_started", "needsYou": false, "costMicroUSD": 0}],
   "groups": [{"repository": "acme/platform", "members": ["the same members"]}]
 }
 ```
@@ -808,6 +814,12 @@ unfiltered object never leaves the broker.
 | `unserved` | Members in repositories this factory does not serve |
 | `truncated` | Members past the 100 the factory keeps |
 | `following?` | `true` when the caller explicitly follows this project |
+| `amount?` | What people approved for the project: `{approvedMicroUSD, spentMicroUSD, leftMicroUSD, moreMicroUSD?}`. A running task counts at its full cap in `leftMicroUSD`. `moreMicroUSD?` is there once the amount is used up: what the waiting issues could still cost. Absent before a Start, once the project was stopped, and to a caller who may not read every member, unless `mayControl` |
+| `paused?` | Who paused the project: `{by, at}` |
+| `pending?` | How many issues a Start covers that no work has begun on |
+| `start?` | What the next Start would cover: `issues` (`[{repository, issue}]`), those the caller may start, `amountMicroUSD`, the most these may cost together, and `others?` (`[{repository, issues}]`), how many wait for someone else, by repository. Absent when nothing is left to start, and while the umbrella is closed |
+| `mayControl?` | `true` when the caller may pause, resume and stop the project, and add to its amount: they may start tasks in the umbrella's repository |
+| `notStarted?` | While a Start is in force, the members that none covers, as in a step. They are in no step |
 | `steps` | `[{number, state, members, restricted?}]`, in order. An issue's step is one more than the highest step among the issues that block it, so a step's number is the same for every caller. `state` is `done`, `now` (the first step with work left) or `later`; `restricted?` counts its members the caller may not read. In a step the finished members come last |
 | `steps[].members[]` | `repository`, `issue`, `title`, `url`, `state` (`open` or `closed`, the issue's); `room?`, the room of the member's newest task; `author?`, the GitHub login that started it; `status`, where the issue stands (`{kind, icon, text}`): the room's status line as the room list gives it while a task works on it, else `reason` in words; `reason`, below; `needsYou`, whether a room of the member waits on the caller, and `need?`, what for (`{room, kind, id, label, text}`, `label` the word for the link to it); `waitedBy?`, how many of the members the caller sees wait for this one; `pullRequests?` (`[{repository, number, state, url}]`, `state` one of `open`, `closed`, `merged`, at most 5, those of a repository the caller may read); `costMicroUSD`, the member's tasks' cost; `project?`, the id of the member's own project when it is itself an umbrella |
 | `groups?` | `[{repository, members}]`: the same members by repository, the umbrella's first, for a `maku` older than the steps. Absent when no member is visible |
@@ -821,12 +833,17 @@ and never named.
 | `dropped` | Closed as a duplicate, or as not planned |
 | `needs_you` | Its task waits on the caller |
 | `running` | A task works on it |
+| `nested` | It is a project of its own |
+| `parent` | It has sub-issues of its own, listed beside it, which do its work |
+| `stopped` | Its last task ended, or its change was reverted, and no Start covers it since |
+| `not_started` | No Start covers it |
+| `paused` | The project is paused, or its umbrella is closed |
 | `circle` | It and other issues block each other |
 | `hidden` | An issue Maku can't see blocks it: one GitHub counts and does not list, or an unfinished one in a repository Maku does not serve |
 | `blocked` | An issue that blocks it is not done: open, dropped, or its change was reverted |
-| `nested` | It is a project of its own |
-| `stopped` | Its last task ended, or its change was reverted, and nothing blocks it |
-| `not_started` | Nothing blocks it, and no task has started |
+| `amount` | What is left of the amount is too little for its next run |
+| `tomorrow` | The day's tasks, or the day's budget, are used up |
+| `next` | It waits for a free place, or the factory is about to make its task |
 
 | Status | When |
 |---|---|
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 7: See them pass**

```bash
go test ./internal/projectwire ./internal/projectview -count=1
go test -race ./internal/humanapi -run 'Project' -count=1
```

- [ ] **Step 8: Commit**

```bash
git add internal/projectwire internal/projectview internal/humanapi website/content/docs/reference/api.md
git commit -m "feat(projects): say what a Start would cover, what it may cost and who may press it"
```

## Task 2: The terminal and the coding agent

`maku project` and the MCP `project` tool say what the page says, in the same order. They have no button and no new argument. A press spends money, and a coding agent holds its person's token: so the text links to the page, where the person decides.

**Files:**
- Create: `internal/roomview/projectstart.go`
- Modify: `internal/roomview/projects.go`, `internal/roomview/inert.go`, `website/content/docs/reference/cli.md`, `website/content/docs/use/interfaces/cli.md`, `website/content/docs/use/interfaces/coding-agents.md`
- Test: `internal/roomview/projectstart_test.go` (new), `internal/roomview/projects_test.go`, `internal/roomview/inert_test.go`, `internal/roomview/testdata/project-detail.md`, `internal/roomview/testdata/project-detail.txt`, `internal/humanapi/projectstart_test.go`

**Interfaces:**
- Consumes: task 1's `View.{Amount,Paused,Pending,Start,MayControl,NotStarted}`
- Produces: nothing new to call. `roomview.ProjectDetail` keeps its signature, and a link to `/projects/<id>` on the rooms' address is now one that a text may hold

- [ ] **Step 1: Write the failing tests**

The two pages in `testdata` are written by hand here: they are what the command must print.

````diff
--- a/internal/humanapi/projectstart_test.go
+++ b/internal/humanapi/projectstart_test.go
@@ -5,6 +5,7 @@ package humanapi
 import (
 	"errors"
 	"net/http"
+	"strings"
 	"testing"
 	"time"
 
@@ -76,3 +77,22 @@ func TestTheProjectPageOffersWhatTheViewerMayStart(t *testing.T) {
 		})
 	}
 }
+
+// A coding agent reads what its person could decide, and where. It decides none of it.
+func TestTheProjectToolSaysWhatAPersonDecides(t *testing.T) {
+	e, _ := starters(t, &fakeCatalogue{byUser: map[string]bool{"tok-dev1": true}}, mcpOn,
+		func(s *Server, _ *fanout.Hub, _ *hubView) { s.PublicURL = publicURL })
+	got := call(t, e, viaRoomctl("dev1", "X-Test-Token", "tok-dev1"), "project", map[string]any{"project": projectSSO})
+	for _, want := range []string{
+		"1 needs you · $9.00 of $10.00\n",
+		"The amount is used up · $1.00 of $10.00 left · 1 issue waits for more · add $5.10 or stop here on [its page](" + publicURL + "/projects/" + projectSSO + ")\n",
+		"**Not started**\nStart 1 issue, up to $5.10, on [its page](",
+	} {
+		if !strings.Contains(got.text, want) {
+			t.Errorf("no %q in:\n%s", want, got.text)
+		}
+	}
+	if got.isError || !strings.Contains(string(got.structured), `"start":{"amountMicroUSD":5100000,"issues":[{"issue":7,"repository":"Smana/b"}]}`) {
+		t.Errorf("structured: %s", got.structured)
+	}
+}
--- a/internal/roomview/inert_test.go
+++ b/internal/roomview/inert_test.go
@@ -156,7 +156,7 @@ func TestQuote(t *testing.T) {
 func TestAllowed(t *testing.T) {
 	o := Options{Rooms: rooms}
 	for _, u := range []string{
-		"https://rooms.example/r/26zfnuxm", "https://rooms.example/r/26zfnuxm#01M4A",
+		"https://rooms.example/r/26zfnuxm", "https://rooms.example/r/26zfnuxm#01M4A", "https://rooms.example/projects/k3f7a2qz",
 		"https://github.com/Smana/cloud-native-ref/issues/42", "https://github.com/Smana/cloud-native-ref/pull/2239",
 	} {
 		if !allowed(u, o) {
@@ -166,7 +166,7 @@ func TestAllowed(t *testing.T) {
 	for _, u := range []string{
 		"https://rooms.example.evil/r/26zfnuxm", "https://rooms.example/admin", "javascript:x",
 		"https://rooms.example/r/26zfnuxm)[x](https://evil.example", "https://rooms.example/r/26zfnuxm#a b",
-		"https://rooms.example/r/", "http://rooms.example/r/26zfnuxm", "",
+		"https://rooms.example/r/", "http://rooms.example/r/26zfnuxm", "https://rooms.example/projects/k3f7a2qz/../../admin", "",
 	} {
 		if allowed(u, o) {
 			t.Errorf("%q allowed", u)
--- a/internal/roomview/projects_test.go
+++ b/internal/roomview/projects_test.go
@@ -72,6 +72,9 @@ func projectDetailView() projectwire.View {
 	return projectwire.View{
 		Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
 		Repository: "acme/platform", Issue: 412, State: "open", Progress: projectwire.Progress{Done: 3, Total: 8}, NeedsYou: 1, CostMicroUSD: &cost,
+		Amount: &projectwire.Amount{ApprovedMicroUSD: 35_700_000, SpentMicroUSD: 3_400_000, LeftMicroUSD: 22_100_000}, Pending: 1, MayControl: true,
+		Start: &projectwire.Start{Issues: []projectwire.StartIssue{{Repository: "acme/platform", Issue: 416}}, AmountMicroUSD: 5_100_000,
+			Others: []projectwire.StartOthers{{Repository: "octo/lib", Issues: 1}}},
 		Steps: []projectwire.Step{
 			{Number: 1, State: projectwire.StepDone, Members: []projectwire.Member{
 				{Repository: "acme/platform", Issue: 413, Title: "OAuth callback", URL: "https://github.com/acme/platform/issues/413", State: "closed",
@@ -95,6 +98,12 @@ func projectDetailView() projectwire.View {
 				{Repository: "octo/lib", Issue: 3, Title: "A flag", State: "closed", Reason: projectwire.ReasonDropped},
 			}},
 		},
+		NotStarted: []projectwire.Member{
+			{Repository: "acme/platform", Issue: 416, Title: "A page for the docs", State: "open", Reason: projectwire.ReasonNotStarted,
+				Status: &projectwire.Status{Kind: "not-started", Icon: "○", Text: "Not started"}},
+			{Repository: "octo/lib", Issue: 4, Title: "Another flag", State: "open", Room: "d2k9x4mf", Author: "alice", Reason: projectwire.ReasonStopped,
+				Status: &projectwire.Status{Kind: "stopped", Icon: "■", Text: "Stopped — cancelled"}},
+		},
 	}
 }
 
new file mode 100644
--- /dev/null
+++ b/internal/roomview/projectstart_test.go
@@ -0,0 +1,66 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package roomview
+
+import (
+	"strings"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// The lines under the title and under "Needs you", for each way a project can stand.
+func TestProjectDetailSaysWhatAPersonDecides(t *testing.T) {
+	const page = "its page (" + rooms + "/projects/k3f7a2qz)"
+	paused := &projectwire.Act{By: "sam", At: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
+	start := func(mine int, others ...projectwire.StartOthers) *projectwire.Start {
+		s := &projectwire.Start{AmountMicroUSD: int64(mine) * 5_100_000, Others: others}
+		for i := range mine {
+			s.Issues = append(s.Issues, projectwire.StartIssue{Repository: "acme/platform", Issue: i + 1})
+		}
+		return s
+	}
+	infra, web := projectwire.StartOthers{Repository: "acme/infra", Issues: 2}, projectwire.StartOthers{Repository: "acme/web", Issues: 1}
+	usedUp := &projectwire.Amount{ApprovedMicroUSD: 35_700_000, SpentMicroUSD: 34_500_000, LeftMicroUSD: 1_200_000, MoreMicroUSD: 15_300_000}
+	for name, tc := range map[string]struct {
+		set  func(v *projectwire.View)
+		head string // the end of the first line
+		want string // what follows the second one, after an empty line
+	}{
+		"before a Start, for who may start all of it": {func(v *projectwire.View) { v.Start = start(7) }, "$8.42", "Start 7 issues, up to $35.70, on " + page + "."},
+		"for who may start some of it":                {func(v *projectwire.View) { v.Start = start(1, infra, web) }, "$8.42", "Start 1 issue, up to $5.10, on " + page + ".\n3 more wait for someone who may start tasks in acme/infra and acme/web."},
+		"for who may start none of it":                {func(v *projectwire.View) { v.Start = start(0, infra) }, "$8.42", "2 issues wait for someone who may start tasks in acme/infra."},
+		"one issue, for who may start none of it":     {func(v *projectwire.View) { v.Start = start(0, web) }, "$8.42", "1 issue waits for someone who may start tasks in acme/web."},
+		"paused, for who may resume it":               {func(v *projectwire.View) { v.Paused, v.MayControl = paused, true }, "$8.42", "Paused by @sam: nothing new starts until you resume it on " + page + "."},
+		"paused, for anyone else":                     {func(v *projectwire.View) { v.Paused = paused }, "$8.42", "Paused by @sam: nothing new starts until someone who may start tasks in acme/platform resumes it."},
+		"paused before anything else started": {func(v *projectwire.View) { v.Paused, v.MayControl, v.Start = paused, true, start(2) }, "$8.42",
+			"Paused by @sam: nothing new starts until you resume it on " + page + ".\nOnce it is resumed, you can start 2 issues, up to $10.20."},
+		"the amount used up, for who may add to it": {func(v *projectwire.View) { v.Amount, v.Pending, v.MayControl, v.NeedsYou = usedUp, 3, true, 1 }, "1 needs you · $34.50 of $35.70",
+			"Needs you\n- The amount is used up · $1.20 of $35.70 left · 3 issues wait for more · add $15.30 or stop here on " + page},
+		"the amount used up, for anyone else": {func(v *projectwire.View) { v.Amount, v.Pending = usedUp, 3 }, "$34.50 of $35.70",
+			"The amount is used up: $1.20 of $35.70 left. It takes someone who may start tasks in acme/platform to add to it."},
+		"closed": {func(v *projectwire.View) { v.State, v.Paused, v.Amount = "closed", paused, usedUp }, "$34.50 of $35.70", ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			cost := int64(8_420_000)
+			v := projectwire.View{ID: "k3f7a2qz", Title: "SSO", Repository: "acme/platform", Issue: 412, State: "open", CostMicroUSD: &cost}
+			tc.set(&v)
+			first, rest, _ := strings.Cut(projectDetail1(t, v, textOpts(now)), "\n")
+			_, rest, _ = strings.Cut(rest, "\n")
+			if !strings.HasSuffix(first, " · "+tc.head) || strings.Trim(rest, "\n") != tc.want {
+				t.Errorf("got  %q\n%s\nwant %q\n%s", first, rest, tc.head, tc.want)
+			}
+		})
+	}
+}
+
+// Under "Not started" an issue has its status only when the heading does not say it.
+func TestProjectDetailListsWhatIsNotStarted(t *testing.T) {
+	out := projectDetail1(t, projectDetailView(), textOpts(now))
+	want := "\nNot started\nStart 1 issue, up to $5.10, on its page (" + rooms + "/projects/k3f7a2qz).\n1 more waits for someone who may start tasks in octo/lib.\n" +
+		"- platform#416 A page for the docs\n- octo/lib#4 Another flag · by @alice · Stopped — cancelled · d2k9x4mf (" + rooms + "/r/d2k9x4mf)\n"
+	if !strings.HasSuffix(out, want) {
+		t.Errorf("want at the end\n%s\ngot\n%s", want, out)
+	}
+}
--- a/internal/roomview/testdata/project-detail.md
+++ b/internal/roomview/testdata/project-detail.md
@@ -1,4 +1,4 @@
-**SSO for tenants** · 3 of 8 · 1 needs you · $3.40
+**SSO for tenants** · 3 of 8 · 1 needs you · $3.40 of $35.70
 [acme/platform#412](https://github.com/acme/platform/issues/412) · `k3f7a2qz`
 
 **Needs you**
@@ -14,3 +14,9 @@
 - platform#415 Audit events · Waits for \#414 and web\#19
 
 **Step 4 · done** · web#20 and octo/lib#3
+
+**Not started**
+Start 1 issue, up to $5.10, on [its page](https://rooms.example/projects/k3f7a2qz).
+1 more waits for someone who may start tasks in octo/lib.
+- platform#416 A page for the docs
+- octo/lib#4 Another flag · by @alice · Stopped — cancelled · [d2k9x4mf](https://rooms.example/r/d2k9x4mf)
--- a/internal/roomview/testdata/project-detail.txt
+++ b/internal/roomview/testdata/project-detail.txt
@@ -1,4 +1,4 @@
-SSO for tenants · 3 of 8 · 1 needs you · $3.40
+SSO for tenants · 3 of 8 · 1 needs you · $3.40 of $35.70
 acme/platform#412 (https://github.com/acme/platform/issues/412) · k3f7a2qz
 
 Needs you
@@ -14,3 +14,9 @@ Step 3
 - platform#415 Audit events · Waits for #414 and web#19
 
 Step 4 · done · web#20 and octo/lib#3
+
+Not started
+Start 1 issue, up to $5.10, on its page (https://rooms.example/projects/k3f7a2qz).
+1 more waits for someone who may start tasks in octo/lib.
+- platform#416 A page for the docs
+- octo/lib#4 Another flag · by @alice · Stopped — cancelled · d2k9x4mf (https://rooms.example/r/d2k9x4mf)
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/roomview ./internal/humanapi -run 'Project|Allowed' -count=1
```

Expected: `project-detail.md differs from the view`, and the text it got ends before "Not started".

- [ ] **Step 3: Write the lines**

````diff
--- a/internal/roomview/inert.go
+++ b/internal/roomview/inert.go
@@ -143,11 +143,11 @@ func quote(s string) string {
 	return `"` + s + `"`
 }
 
-// roomPath is what follows the rooms base in a room link: the room, then an optional fragment.
-var roomPath = regexp.MustCompile(`^/r/[a-z0-9]{1,32}(#[A-Za-z0-9_-]{1,64})?$`)
+// pagePath is what follows the rooms base in a link: a room, then an optional fragment, or a project.
+var pagePath = regexp.MustCompile(`^/(r/[a-z0-9]{1,32}(#[A-Za-z0-9_-]{1,64})?|projects/[a-z2-7]{8})$`)
 
-// allowed reports whether url is one the broker builds: a room page on the rooms base, with an
-// optional fragment, or an issue or pull request on GitHub.
+// allowed reports whether url is one the broker builds: a room's or a project's page on the rooms
+// base, or an issue or pull request on GitHub.
 func allowed(url string, o Options) bool {
 	if envelope.GitHubURL(url) || envelope.GitHubPRCommentURL(url) {
 		return true
@@ -156,7 +156,7 @@ func allowed(url string, o Options) bool {
 	if base == "" || !strings.HasPrefix(url, base) {
 		return false
 	}
-	return roomPath.MatchString(strings.TrimPrefix(url, base))
+	return pagePath.MatchString(strings.TrimPrefix(url, base))
 }
 
 // link is text linking to url in Markdown, text (url) otherwise, and the text alone when url is
--- a/internal/roomview/projects.go
+++ b/internal/roomview/projects.go
@@ -79,9 +79,10 @@ func projectRow(r projectwire.Row, md bool) []string {
 }
 
 // ProjectDetail writes one project's consolidated view (project/v1), in the web page's order: title, progress,
-// needs count and cost (omitted while any member is restricted); what needs the caller; the steps, a finished
-// one on one line; and a single footer line for restricted, unserved, and truncated counts when non-zero. The
-// members of a broker from before the steps are listed by repository. All GitHub and member text is made inert.
+// needs count and the amount, or the cost (omitted while any member is restricted); what holds the whole project;
+// what needs the caller; the steps, a finished one on one line; what is not started, and who starts it; and a single
+// footer line for restricted, unserved, and truncated counts when non-zero. The members of a broker from before the
+// steps are listed by repository. All GitHub and member text is made inert.
 func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 	c := &card{o: o}
 	title := c.text(view.Title, false)
@@ -106,8 +107,8 @@ func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 	case view.NeedsYou > 1:
 		head += fmt.Sprintf(" · %d need you", view.NeedsYou)
 	}
-	if view.Restricted == 0 && view.CostMicroUSD != nil && *view.CostMicroUSD > 0 {
-		head += " · " + dollars(*view.CostMicroUSD)
+	if money := projectMoney(view); money != "" {
+		head += " · " + money
 	}
 	c.line(head)
 
@@ -127,10 +128,12 @@ func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 		c.line(strings.Join(meta, " · "))
 	}
 
+	projectStands(view, c)
 	projectNeeds(view, c)
 	for _, s := range view.Steps {
 		projectStep(view.Repository, s, c)
 	}
+	projectNotStarted(view, c)
 	if len(view.Steps) == 0 {
 		for _, g := range view.Groups {
 			c.line("")
@@ -167,9 +170,13 @@ func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 	return err
 }
 
-// projectNeeds is what the members ask of the caller, in the steps' order, or nothing.
+// projectNeeds is what the project asks of the caller, the amount before its members' needs in the steps' order, or
+// nothing.
 func projectNeeds(view projectwire.View, c *card) {
 	var lines []string
+	if amount := projectAmountNeed(view, c); amount != "" {
+		lines = append(lines, amount)
+	}
 	for _, s := range view.Steps {
 		for _, m := range s.Members {
 			if m.Need == nil {
new file mode 100644
--- /dev/null
+++ b/internal/roomview/projectstart.go
@@ -0,0 +1,130 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package roomview
+
+import (
+	"fmt"
+	"strings"
+
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// What a person decides about a project, in the words of its page (web/src/project-start.ts), which has the buttons.
+
+// projectMoney is how much of the amount approved is spent, or what the work cost when no Start is in force. Empty
+// when the viewer may not know.
+func projectMoney(view projectwire.View) string {
+	switch {
+	case view.Amount != nil:
+		return dollars(view.Amount.SpentMicroUSD) + " of " + dollars(view.Amount.ApprovedMicroUSD)
+	case view.Restricted == 0 && view.CostMicroUSD != nil && *view.CostMicroUSD > 0:
+		return dollars(*view.CostMicroUSD)
+	}
+	return ""
+}
+
+// projectStands is what holds the whole project or, before a Start, what there is to start. Nothing for a closed one.
+func projectStands(view projectwire.View, c *card) {
+	if view.State == "closed" {
+		return
+	}
+	var lines []string
+	who := whoMayStart(c, view.Repository)
+	if p := view.Paused; p != nil {
+		then := who + " resumes it."
+		if view.MayControl {
+			then = "you resume it on " + projectPage(view.ID, c) + "."
+		}
+		lines = append(lines, "Paused by "+formatAuthor(p.By, c.md(), false)+": nothing new starts until "+then)
+	}
+	if usedUp(view) && !view.MayControl {
+		lines = append(lines, "The amount is used up: "+leftOf(view.Amount)+". It takes "+who+" to add to it.")
+	}
+	if view.Amount == nil && len(view.NotStarted) == 0 {
+		lines = append(lines, projectStart(view, c)...)
+	}
+	if len(lines) > 0 {
+		c.line("")
+		c.line(strings.Join(lines, "\n"))
+	}
+}
+
+func usedUp(view projectwire.View) bool { return view.Amount != nil && view.Amount.MoreMicroUSD > 0 }
+
+func leftOf(a *projectwire.Amount) string {
+	return dollars(a.LeftMicroUSD) + " of " + dollars(a.ApprovedMicroUSD) + " left"
+}
+
+// projectAmountNeed asks whoever controls a project whose amount is used up. Empty for anyone else.
+func projectAmountNeed(view projectwire.View, c *card) string {
+	if !usedUp(view) || !view.MayControl {
+		return ""
+	}
+	return fmt.Sprintf("- The amount is used up · %s · %s · add %s or stop here on %s", leftOf(view.Amount),
+		plural(view.Pending, "issue waits for more", "issues wait for more"), dollars(view.Amount.MoreMicroUSD), projectPage(view.ID, c))
+}
+
+// projectNotStarted is the issues that no Start covers once the project runs, under who starts them.
+func projectNotStarted(view projectwire.View, c *card) {
+	if len(view.NotStarted) == 0 {
+		return
+	}
+	c.line("")
+	c.line(c.head("Not started"))
+	for _, l := range projectStart(view, c) {
+		c.line(l)
+	}
+	for _, m := range view.NotStarted {
+		line := projectMemberName(view.Repository, m, c) + " " + c.text(m.Title, false)
+		if m.Reason != projectwire.ReasonNotStarted { // the heading does not say it
+			line = projectMemberLine(view.Repository, m, c)
+		}
+		c.line("- " + line)
+	}
+}
+
+// projectStart is what the viewer may start and for how much, then what waits for someone else.
+func projectStart(view projectwire.View, c *card) []string {
+	s := view.Start
+	if s == nil {
+		return nil
+	}
+	var lines []string
+	mine := len(s.Issues)
+	switch issues := plural(mine, "issue", "issues") + ", up to " + dollars(s.AmountMicroUSD); {
+	case mine == 0:
+	case view.Paused != nil:
+		lines = append(lines, "Once it is resumed, you can start "+issues+".")
+	default:
+		lines = append(lines, "Start "+issues+", on "+projectPage(view.ID, c)+".")
+	}
+	others, repos := 0, make([]string, 0, len(s.Others))
+	for _, o := range s.Others {
+		others += o.Issues
+		repos = append(repos, o.Repository)
+	}
+	switch {
+	case others == 0:
+	case mine > 0:
+		lines = append(lines, plural(others, "more waits", "more wait")+" for "+whoMayStart(c, repos...)+".")
+	default:
+		lines = append(lines, plural(others, "issue waits", "issues wait")+" for "+whoMayStart(c, repos...)+".")
+	}
+	return lines
+}
+
+func whoMayStart(c *card, repos ...string) string {
+	names := make([]string, len(repos))
+	for i, r := range repos {
+		names[i] = c.token(r, false)
+	}
+	return "someone who may start tasks in " + projectwire.AndList(names)
+}
+
+// projectPage is the project's page, where a person presses.
+func projectPage(id string, c *card) string {
+	if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
+		return c.url("its page", base+"/projects/"+id)
+	}
+	return "its page"
+}
````

- [ ] **Step 4: Say it in the pages**

````diff
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -102,7 +102,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `why <room>` | Why the room's task stopped, in one line, then what to do next: for the common reasons, a step a developer or a maintainer takes on GitHub, in the room or with `maku`. Then its last run's outcome, the completion judge's verdict and up to five lines of its evidence, the pull request and the room. It reads the room's summary only |
 | `rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--following] [--all] [--format md\|text] [--json]` | The rooms you can read, as a table that leads with the task and ends with the room id: TASK (`#issue title`), REPO (when several), BY (`@login`), STATE, WHERE IT IS, PR, UPDATED, ROOM. `--mine`: tasks of issues you filed or labelled, PRs you authored or review. `--needs-me`: an approval you could decide, a task held on your room, a PR waiting for your merge, or an Escalated task waiting for its issue's author when you own the room. `--following`: only rooms you follow directly or through a followed project. `--all`: the rooms that ended over a week ago too. `--json`: the broker's rows as is. `--project`: only the rooms of a [project]({{< relref "/docs/concepts/projects.md" >}})'s issues, named by its id, `owner/name#N` or its umbrella issue's URL; a value that is none of the three is refused before any request |
 | `projects [--closed] [--format md\|text] [--json]` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) you can see, as a table: PROJECT (its title, `(closed)` after a closed one), REPOSITORIES, PROGRESS (finished issues over the ones you see), NEEDS YOU, OPEN and ID, the id `--project` takes. `--closed` adds the projects closed in the last 30 days; `--json` prints the broker's rows ([`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}})) as sent. When the broker has the Projects view off, it says so |
-| `project <project> [--format md\|text] [--json]` | One [project]({{< relref "/docs/concepts/projects.md" >}})'s page as text: progress, needs count and cost (omitted while any member is restricted); what needs you, first; its steps, a finished one on one line, each issue with its author, where it stands and why, its pull requests and its room; and restricted/unserved/truncated footer counts. `<project>` is an 8-character id, `owner/name#N` or the umbrella issue's URL; `--json` prints [`GET /api/projects/{id}`]({{< relref "/docs/reference/api.md#get-apiprojectsid" >}}) verbatim |
+| `project <project> [--format md\|text] [--json]` | One [project]({{< relref "/docs/concepts/projects.md" >}})'s page as text: progress, needs count and what is spent of the amount approved, or the cost before a Start (omitted while any member is restricted); who paused it; what needs you; its steps, a finished one on one line, each issue with its author, where it stands and why, its pull requests and its room; the issues not started, what starting them could cost and who may; and restricted/unserved/truncated footer counts. Starting, pausing and adding to the amount are the page's: the text links to it. `<project>` is an 8-character id, `owner/name#N` or the umbrella issue's URL; `--json` prints [`GET /api/projects/{id}`]({{< relref "/docs/reference/api.md#get-apiprojectsid" >}}) verbatim |
 | `needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--team] [--format md\|text] [--json]` | What needs you across every room you can read (including unread `@mentions` in Team), grouped by the five inbox types (`question`, `plan`, `review`, `blocked`, `failed`) with one entry per task (its most urgent type); stale entries for ended tasks are dropped. Each item shows its kind, what it asks, the one action and where it happens, and decides nothing. `--team` (`scope=team`) appends a **Team needs you can unblock** section listing open actionable teammate needs you have standing to act on. `--since`: only what moved after that instant, RFC 3339 as the answer's own cursor is; anything else is refused before any request, since it is neither everything nor nothing. Without it, the cursor the last call stored in `cursors.json`, which each call moves on. `--room` and `--repo` narrow the list; `--json` is the broker's answer as is (keeping `kind`, adding `type`, `scope` and `teamItems`). An empty list says so in one line, and a room whose state could not be read is named rather than passed off as quiet. Needs a broker whose `human.needs.enabled` serves `GET /api/needs`. `--project` keeps what waits in one project's rooms, named as for `rooms` |
 | `changes <room> [--cursor seq:N] [--format md\|text] [--json]` | What changed in a room since the cursor of your last call (the first call: 24 hours). The cursor is kept in `cursors.json` beside the config. Reads the broker's `task` tool |
 | `checkout <room>` | Checks the room's branch, `agent/<room>`, out into a new git worktree beside the repository you are in, `<repo>.<room>`, and prints its path. It never touches your current checkout, so a dirty tree or your branch is safe, and a second call prints the same path. It refuses outside a checkout of the room's repository, and prints the `gh repo clone` command. When the branch changes files that run code on open or on commit, it lists them and asks `y/N`, and refuses without a terminal ([below](#checking-out-an-agents-branch)) |
@@ -254,7 +254,7 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 | `wait` | broker | `{task?, project?, timeout?}` | Follows a task, your open tasks, or all open visible rooms in a project (`project`, mutually exclusive with `task`, capped at 20 rooms including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends (300 s by default, at most 1800 s): a native MCP task where supported, else a bounded wait within 50 s |
 | `answer` | broker | `{task, text?}` | Replies to an open question on the task's issue (and restarts the task when you may start work there) or leaves a note for its next run, behind the developer's form or text confirmation |
 | `cancel` | broker | `{task, discard?}` | Stops the task, or discards it (its pull request, its `agent/<task>` branch and its issue closed as not planned), behind the developer's confirmation; without confirmation it stops nothing |
-| `project` | broker | `{project?, closed?}` | Read-only project view: with no `project`, lists open visible projects (or open + closed when `closed: true`); with `project` (8-character id, `owner/name#N` or umbrella issue URL), returns the project as its page shows it (progress and cost, what needs you, then its steps and what each issue waits for) with its `project/v1` fields, without `groups`, under `untrusted: true`. Missing, unreadable or sponsored callers receive `project_unknown` |
+| `project` | broker | `{project?, closed?}` | Read-only project view: with no `project`, lists open visible projects (or open + closed when `closed: true`); with `project` (8-character id, `owner/name#N` or umbrella issue URL), returns the project as its page shows it (progress, what is spent of the amount approved, what needs you, its steps and what each issue waits for, then what is not started) with its `project/v1` fields, without `groups`, under `untrusted: true`. Missing, unreadable or sponsored callers receive `project_unknown` |
 | `notes` | broker | `{room, action, ref?, text?}` | Lists, edits or withdraws (`action`: `list`, `edit`, `withdraw`) the notes queued for the room's next run, as `maku queue` does |
 | `steer` | broker | `{task, text}` | Drafts a steer for you to send: it writes nothing to the room. It keeps the draft for 10 minutes, readable by you alone, and returns the room page's link with the composer filled in (`/r/<room>?steer=<draft>`). A client that supports URL prompts opens it for you; you read the note and press **Steer now** in the browser ([steer link drafts](#steer-link-drafts)) |
 
--- a/website/content/docs/use/interfaces/cli.md
+++ b/website/content/docs/use/interfaces/cli.md
@@ -64,7 +64,7 @@ and asks `File and start? [y/N]`. On yes it files the issue with your `gh` and l
 | `maku needs [--since …] [--repo …] [--project …] [--team]` | Everything waiting for you (including unread `@mentions`), in one order, each with its one action and where it happens; `--team` adds open teammate needs you can unblock |
 | `maku rooms [--mine] [--needs-me] [--following] [--all] [--project …]` | The rooms you can read, with each task's issue, author (`By`), phase and pull request; `--following` keeps rooms you follow directly or through a followed project |
 | `maku projects [--closed]` | The [projects]({{< relref "/docs/use/repositories/projects.md" >}}) you can see |
-| `maku project <project>` | One project as its page shows it: progress and cost, what needs you, then its steps and what each issue waits for |
+| `maku project <project>` | One project as its page shows it: progress and the amount, what needs you, its steps and what each issue waits for, then what is not started |
 | `maku status <room>` | Where a room stands, what needs you, the agents' notes |
 | `maku why <room>` | Why the task stopped, in words, then what to do next |
 | `maku changes <room>` | What changed since your last call (the first call: 24 hours) |
--- a/website/content/docs/use/interfaces/coding-agents.md
+++ b/website/content/docs/use/interfaces/coding-agents.md
@@ -85,7 +85,7 @@ confirms the same stored plan from your terminal.
 
 | Tool | Does |
 |---|---|
-| `project` | Lists open projects, or shows one as its page does: progress and cost, what needs you, then its steps and what each issue waits for |
+| `project` | Lists open projects, or shows one as its page does: progress and the amount, what needs you, its steps and what each issue waits for, then what is not started. It starts none of them: that is for you, on the page |
 | `wait` | Follows a task or a whole project (`project`, up to 20 open tasks including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends. Where the agent can run it in the background, it does so right after `start`, unasked |
 | `task` | Where one task stands, who started it (`By @login`), what it needs, what changed since you last asked, its spend, the gate's decision and the latest three read-only `Team` comments |
 | `inbox` | Everything waiting for you across your tasks, including unread `@mentions`; `scope: "team"` adds open teammate blockers you can unblock |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 5: See them pass**

```bash
go test ./internal/roomview -count=1
go test -race ./internal/humanapi ./internal/maku -run 'Project' -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/roomview internal/humanapi website/content/docs
git commit -m "feat(cli): read a project's amount, its pause and what is not started"
```

## Task 3: A press reaches the factory

One route of the broker for each button. It checks that the person sees the project and may start tasks there, then sends the press on with their own token. The factory's answer comes back as it is. A press that is done answers `{}`, and the page reads the project again.

Only the web page may call these routes: a session of the web UI, from the broker's own address. A token that a script or a coding agent holds gets `403 web_only`.

**Files:**
- Create: `internal/humanapi/projectacts.go`
- Modify: `internal/runrequest/projects.go`, `internal/humanapi/server.go`, `internal/app/broker.go`, `web/src/refusals.ts`, `website/content/docs/reference/api.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`
- Test: `internal/humanapi/projectacts_test.go` (new), `internal/runrequest/projects_test.go`, `web/test/refusals.test.ts`

**Interfaces:**
- Consumes, from the first plan: `POST /v1/projects/{project}/start`, `/add`, `/pause`, `/resume` and `/stop`, their bodies and their codes
- Consumes: task 1's `mayStartTasks`; `(s *Server) policyWriter(w http.ResponseWriter, r *http.Request) (authn.Principal, bool)` of `internal/humanapi`, as it is, which refuses every caller but the web page
- Produces, in `internal/runrequest`:
  - `type ProjectStart struct{ Issues []projectwire.StartIssue; AmountMicroUSD int64 }`, in JSON `{issues, amountMicroUSD}`
  - `type ProjectAdd struct{ AmountMicroUSD, ApprovedMicroUSD int64 }`, in JSON `{amountMicroUSD, approvedMicroUSD}`
  - `(f Factory) ActOnProject(ctx context.Context, accessToken, project, act string, body any) error`
- Produces, in `internal/humanapi`: `type ProjectActor interface{ ActOnProject(ctx context.Context, accessToken, project, act string, body any) error }`, the field `Server.ProjectActs ProjectActor`, and `POST /api/projects/{id}/start`, `/add`, `/pause`, `/resume` and `/stop`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/projectacts_test.go
@@ -0,0 +1,121 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"net/http"
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// fakeActor is the factory's side of a project's buttons: what it was sent, and its answer.
+type fakeActor struct {
+	sent []string
+	err  error
+}
+
+func (f *fakeActor) ActOnProject(_ context.Context, token, project, act string, body any) error {
+	raw, _ := json.Marshal(body)
+	f.sent = append(f.sent, strings.Join([]string{token, project, act, string(raw)}, " "))
+	return f.err
+}
+
+// pressing is a person signed in to the web UI.
+func pressing(user string) http.Header {
+	h := web(user)
+	h.Set("X-Test-Token", "tok-"+user)
+	return h
+}
+
+func TestAProjectsButtonsReachTheFactory(t *testing.T) {
+	const (
+		mine   = `{"issues":[{"repository":"Smana/a","issue":414}],"amountMicroUSD":5100000}`
+		both   = `{"issues":[{"repository":"Smana/a","issue":414},{"repository":"Smana/b","issue":7}],"amountMicroUSD":10200000}`
+		add    = `{"amountMicroUSD":5100000,"approvedMicroUSD":10000000}`
+		acted  = "{}\n"
+		nobody = "tok-dev3"
+	)
+	for name, tc := range map[string]struct {
+		user, act, body string
+		answers         error // the factory's
+		down            bool  // GitHub's
+		code            int
+		want            string // the answer
+		sent            string
+	}{
+		"start, in every repository where they may": {user: "dev1", act: "start", body: both, code: 200, want: acted, sent: "tok-dev1 k3f7a2qz start " + both},
+		"start, in one where they may not":          {user: "dev2", act: "start", body: both, code: 403, want: "may_not_start"},
+		"start, in the other alone":                 {user: "dev2", act: "start", body: mine, code: 200, want: acted, sent: "tok-dev2 k3f7a2qz start " + mine},
+		"start, in a repository not on the page":    {user: "dev1", act: "start", body: strings.ReplaceAll(mine, "Smana/a", "Smana/c"), code: 409, want: "project_changed"},
+		"start, with a field nobody knows":          {user: "dev1", act: "start", body: `{"issues":[],"amountMicroUSD":1,"force":true}`, code: 400, want: "bad_json"},
+		"add":                                       {user: "dev1", act: "add", body: add, code: 200, want: acted, sent: "tok-dev1 k3f7a2qz add " + add},
+		"add, by someone who reads":                 {user: "dev3", act: "add", body: add, code: 403, want: "may_not_start"},
+		"pause":                                     {user: "dev2", act: "pause", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz pause {}"},
+		"resume":                                    {user: "dev2", act: "resume", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz resume {}"},
+		"stop":                                      {user: "dev2", act: "stop", body: "{}", code: 200, want: acted, sent: "tok-dev2 k3f7a2qz stop {}"},
+		"stop, by someone who reads":                {user: "dev3", act: "stop", body: "{}", code: 403, want: "may_not_start"},
+		"a project they cannot read":                {user: "dev4", act: "pause", body: "{}", code: 404, want: "project_unknown"},
+		"GitHub does not answer":                    {user: "dev1", act: "pause", body: "{}", down: true, code: 503, want: "access_unverified"},
+		"the factory refuses": {user: "dev1", act: "start", body: mine, answers: runrequest.ErrRefused{Status: 409, Reason: "project_paused"}, code: 409, want: "project_paused",
+			sent: "tok-dev1 k3f7a2qz start " + mine},
+		"the factory does not answer": {user: "dev1", act: "pause", body: "{}", answers: errors.New("down"), code: 503, want: "projects_unavailable", sent: "tok-dev1 k3f7a2qz pause {}"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := &fakeActor{err: tc.answers}
+			e, w := starters(t, &fakeCatalogue{byUser: map[string]bool{"tok-dev1": true, "tok-dev2": true, nobody: true}},
+				func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectActs, s.PublicURL = f, publicURL })
+			w.set(func() {
+				w.reads, w.down = map[string][]string{"Smana/a": {"dev3"}, "Smana/b": {"dev2", "dev3"}}, tc.down
+			})
+			code, body := sendJSON(t, e, http.MethodPost, "/api/projects/"+projectSSO+"/"+tc.act, pressing(tc.user), tc.body)
+			if want := strings.Trim(tc.want, "{}\n"); code != tc.code || !strings.Contains(body, want) || (code == 200) != (body == acted) {
+				t.Errorf("%d %s, want %d %s", code, body, tc.code, tc.want)
+			}
+			var want []string
+			if tc.sent != "" {
+				want = []string{tc.sent}
+			}
+			if !slices.Equal(f.sent, want) {
+				t.Errorf("the factory was sent %q, want %q", f.sent, want)
+			}
+		})
+	}
+}
+
+// A press comes from the page: neither a coding agent nor a script sends one with the person's token.
+func TestAProjectsButtonsAreThePagesAlone(t *testing.T) {
+	change := func(key, value string) http.Header {
+		h := pressing("dev1")
+		if h.Del(key); value != "" {
+			h.Set(key, value)
+		}
+		return h
+	}
+	for name, tc := range map[string]struct {
+		h    http.Header
+		code int
+		want string
+	}{
+		"maku's token":          {change("X-Test-Client", "maku"), 403, "web_only"},
+		"another site":          {change("Origin", "https://evil.example"), 403, "cross_origin"},
+		"a form":                {change("Content-Type", "application/x-www-form-urlencoded"), 415, "unsupported_media_type"},
+		"no token of their own": {change("X-Test-Token", ""), 403, "human_only"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := &fakeActor{}
+			e, _ := starters(t, &fakeCatalogue{byUser: map[string]bool{"tok-dev1": true}},
+				func(s *Server, _ *fanout.Hub, _ *hubView) { s.ProjectActs, s.PublicURL = f, publicURL })
+			code, body := sendJSON(t, e, http.MethodPost, "/api/projects/"+projectSSO+"/pause", tc.h, "{}")
+			if code != tc.code || !strings.Contains(body, tc.want) || len(f.sent) != 0 {
+				t.Errorf("%d %s, sent %q; want %d %s and nothing sent", code, body, f.sent, tc.code, tc.want)
+			}
+		})
+	}
+}
--- a/internal/runrequest/projects_test.go
+++ b/internal/runrequest/projects_test.go
@@ -9,6 +9,8 @@ import (
 	"net/http/httptest"
 	"strings"
 	"testing"
+
+	"github.com/Smana/maku/internal/projectwire"
 )
 
 func TestLinkProjectMemberForwardsTheCallersToken(t *testing.T) {
@@ -64,3 +66,47 @@ func TestLinkProjectMemberForwardsTheCallersToken(t *testing.T) {
 		t.Fatal("a hostile project id reached a URL")
 	}
 }
+
+func TestActOnProjectSendsWhatThePersonSaw(t *testing.T) {
+	var seen []string
+	answers := func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) }
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		body, _ := io.ReadAll(r.Body)
+		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
+		answers(w)
+	}))
+	defer srv.Close()
+	f := Factory{URL: srv.URL, HC: srv.Client()}
+	start := ProjectStart{Issues: []projectwire.StartIssue{{Repository: "acme/web", Issue: 12}}, AmountMicroUSD: 5_100_000}
+
+	if err := f.ActOnProject(t.Context(), "", "k3f7a2qz", "start", start); !errors.Is(err, ErrForbidden) || len(seen) != 0 {
+		t.Fatalf("no token: %v, sent %v", err, seen)
+	}
+	if err := f.ActOnProject(t.Context(), "tok", "../tasks", "start", start); err == nil || len(seen) != 0 {
+		t.Fatalf("an id that is none: %v, sent %v", err, seen)
+	}
+	for _, tc := range []struct {
+		act  string
+		body any
+		want string
+	}{
+		{"start", start, `{"issues":[{"repository":"acme/web","issue":12}],"amountMicroUSD":5100000}`},
+		{"add", ProjectAdd{AmountMicroUSD: 15_300_000, ApprovedMicroUSD: 35_700_000}, `{"amountMicroUSD":15300000,"approvedMicroUSD":35700000}`},
+		{"stop", struct{}{}, `{}`},
+	} {
+		if err := f.ActOnProject(t.Context(), "tok", "k3f7a2qz", tc.act, tc.body); err != nil {
+			t.Fatal(err)
+		}
+		if want := "POST /v1/projects/k3f7a2qz/" + tc.act + " Bearer tok " + tc.want; seen[len(seen)-1] != want {
+			t.Errorf("sent %s\nwant %s", seen[len(seen)-1], want)
+		}
+	}
+	answers = func(w http.ResponseWriter) {
+		w.WriteHeader(http.StatusConflict)
+		_, _ = w.Write([]byte(`{"error":"project_changed"}`))
+	}
+	var ref ErrRefused
+	if err := f.ActOnProject(t.Context(), "tok", "k3f7a2qz", "start", start); !errors.As(err, &ref) || ref.Status != http.StatusConflict || ref.Reason != "project_changed" {
+		t.Errorf("a refusal: %v", err)
+	}
+}
````

The page has words for every code that the factory may send. This row reads the codes in the factory's source, so a new one without words fails.

````diff
--- a/web/test/refusals.test.ts
+++ b/web/test/refusals.test.ts
@@ -15,6 +15,7 @@ const SENT: [string, () => string[]][] = [
   ["a refused API call", () => readdirSync(join(__dirname, "../../internal/humanapi")).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))
     .flatMap((f) => all(go(`humanapi/${f}`), /refuseJSON\(\w+, [^,]+, "(\w+)"/g))],
   ["a refused room act", () => all(go("humanapi/acts.go"), /reject\w+\s*=\s*"(\w+)"/g)],
+  ["a refused act on a project", () => all(go("factory/api/project_acts.go"), /(?:refusal\{[^,]+|refuse\(w, [^,]+|failAct\(ctx, w, p\.ID), "(\w+)"/g)],
   ["a refused workflow", () => all(block(go("envelope/policy.go"), "var ProfileRefusalCodes"), quoted)],
   ["a stopped output", () => [...all(go("hardening/outputs.go"), /Refusal\s*=\s*"(\w+)"/g), ...all(go("hardening/shadow.go"), /WouldWait\s+ShadowVerdict = "(\w+)"/g)]],
 ];
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/runrequest ./internal/humanapi -run 'Project' -count=1
```

Expected: neither package builds: `f.ActOnProject undefined` and `s.ProjectActs undefined`.

```bash
cd web && npx vitest run test/refusals.test.ts
```

Expected: `a refused act on a project` fails, with nine codes that have no words, `may_not_start` first.

- [ ] **Step 3: Write the call and the routes**

````diff
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -453,9 +453,10 @@ func serveBroker(ctx context.Context, log *slog.Logger, getenv func(string) stri
 	humans.IssueStarter = issueStarterApp(apps.full)
 	humans.HandoffStarts = st
 	if cfg.Human.Projects.Enabled && cfg.FactoryURL != "" {
-		// Projects, phase 3: the factory links a filed issue under its project's umbrella, asked
-		// with the caller's own token. The URL is the config's, never a request's.
-		humans.ProjectLinks = runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
+		// The factory links a filed issue under its project's umbrella and keeps what people decide about the
+		// project, asked with the caller's own token. The URL is the config's, never a request's.
+		factory := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
+		humans.ProjectLinks, humans.ProjectActs = factory, factory
 	}
 	if humans.IssueStarter != nil { // broker-confirmed handoff: the factory reads the record of a web start
 		api.HandoffStarts, api.LinkReader = st, fconfig.PrincipalFactory
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/projectacts.go
@@ -0,0 +1,111 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"net/http"
+	"slices"
+
+	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// ProjectActor sends the factory what a person decided about a project, with their own token; runrequest.Factory
+// satisfies it.
+type ProjectActor interface {
+	ActOnProject(ctx context.Context, accessToken, project, act string, body any) error
+}
+
+// maxProjectActBody is enough for a Start of every issue that a project may have.
+const maxProjectActBody = 32 << 10
+
+// projectActRoutes are the buttons of a project's page, for the web UI alone: they spend money, so neither a coding
+// agent nor a script presses them with the person's token. What costs money comes with what the page showed, and the
+// factory, which keeps the record, checks it all again. An act that is done answers {}: the page reads the project anew.
+func (s *Server) projectActRoutes(mux *http.ServeMux) {
+	mux.HandleFunc("POST /api/projects/{id}/start", s.startProject)
+	mux.HandleFunc("POST /api/projects/{id}/add", s.addToProject)
+	for _, act := range []string{"pause", "resume", "stop"} {
+		mux.HandleFunc("POST /api/projects/{id}/"+act, func(w http.ResponseWriter, r *http.Request) {
+			s.projectAct(w, r, act, &struct{}{}, ownRepository)
+		})
+	}
+}
+
+func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
+	var in runrequest.ProjectStart
+	s.projectAct(w, r, "start", &in, func(projectwire.View) []string {
+		var out []string
+		for _, i := range in.Issues {
+			if !slices.Contains(out, i.Repository) {
+				out = append(out, i.Repository)
+			}
+		}
+		return out
+	})
+}
+
+func (s *Server) addToProject(w http.ResponseWriter, r *http.Request) {
+	s.projectAct(w, r, "add", &runrequest.ProjectAdd{}, ownRepository)
+}
+
+func ownRepository(view projectwire.View) []string { return []string{view.Repository} }
+
+// projectAct reads in from the request and sends act to the factory, for a person who sees the project and may start
+// tasks in each of the repositories that where names.
+func (s *Server) projectAct(w http.ResponseWriter, r *http.Request, act string, in any, where func(projectwire.View) []string) {
+	p, ok := s.policyWriter(w, r)
+	if !ok {
+		return
+	}
+	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProjectActBody))
+	dec.DisallowUnknownFields()
+	if err := dec.Decode(in); err != nil || dec.More() {
+		refuseJSON(w, http.StatusBadRequest, "bad_json")
+		return
+	}
+	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
+	defer cancel()
+	view, _, err := s.projectFor(ctx, r.PathValue("id"), p)
+	switch {
+	case errors.Is(err, errNoSuchProject):
+		refuseJSON(w, http.StatusNotFound, "project_unknown")
+		return
+	case errors.Is(err, errAccessUnverified):
+		refuseJSON(w, http.StatusServiceUnavailable, "access_unverified")
+		return
+	case err != nil || s.ProjectActs == nil:
+		refuseJSON(w, http.StatusServiceUnavailable, "projects_unavailable")
+		return
+	}
+	for _, repository := range where(view) {
+		if repository != view.Repository && !slices.ContainsFunc(view.Groups, func(g projectwire.Group) bool { return g.Repository == repository }) {
+			refuseJSON(w, http.StatusConflict, "project_changed") // nothing of it on the page they see now
+			return
+		}
+		may, err := s.mayStartTasks(ctx, p, repository)
+		if err != nil {
+			s.log().Warn("who may start tasks is unverified", "repository", repository, errAttr(err))
+			refuseJSON(w, http.StatusServiceUnavailable, "access_unverified")
+			return
+		}
+		if !may {
+			refuseJSON(w, http.StatusForbidden, "may_not_start")
+			return
+		}
+	}
+	err = s.ProjectActs.ActOnProject(ctx, p.AccessToken, view.ID, act, in)
+	var refused runrequest.ErrRefused
+	switch {
+	case errors.As(err, &refused):
+		refuseJSON(w, refused.Status, refused.Reason)
+	case err != nil:
+		s.log().Warn("project act not sent", "project", view.ID, "act", act, "err", err)
+		refuseJSON(w, http.StatusServiceUnavailable, "projects_unavailable")
+	default:
+		writeJSON(w, struct{}{})
+	}
+}
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -258,6 +258,9 @@ type Server struct {
 	// the caller's own token (Projects, phase 3). nil refuses a handoff's project
 	// (project_unavailable). Only beside Projects.
 	ProjectLinks ProjectLinker
+	// ProjectActs takes the buttons of a project's page to the factory. nil refuses them (projects_unavailable).
+	// Only beside Projects.
+	ProjectActs ProjectActor
 	// HandoffStarts records each web start (broker-confirmed handoff): the factory accepts the App's
 	// factory/ready on the filed issue only against that record. Nil refuses web start as unavailable.
 	HandoffStarts HandoffStartRecorder
@@ -436,6 +439,7 @@ func (s *Server) Routes() http.Handler {
 		mux.Handle("GET /projects/{id}", withCSP(index))
 		mux.HandleFunc("GET /api/projects", s.listProjects)
 		mux.HandleFunc("GET /api/projects/{id}", s.projectRoute)
+		s.projectActRoutes(mux)
 	}
 	if s.Stages != nil { // WR5, WR11: per-stage report and workflow dry-run forwarded from the factory.
 		mux.HandleFunc("GET /api/stages", s.stagesRoute)
--- a/internal/runrequest/projects.go
+++ b/internal/runrequest/projects.go
@@ -10,6 +10,7 @@ import (
 	"net/http"
 
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/projectwire"
 )
 
 // ProjectMember is one filed issue to show under a project's umbrella issue: the project's id,
@@ -53,3 +54,29 @@ func (f Factory) LinkProjectMember(ctx context.Context, accessToken string, m Pr
 	}
 	return nil
 }
+
+// ProjectStart is a project's Start as the person saw it: its issues, and the most they may cost together.
+type ProjectStart struct {
+	Issues         []projectwire.StartIssue `json:"issues"`
+	AmountMicroUSD int64                    `json:"amountMicroUSD"`
+}
+
+// ProjectAdd adds to a project's amount, on top of the amount that the person saw approved.
+type ProjectAdd struct {
+	AmountMicroUSD   int64 `json:"amountMicroUSD"`
+	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
+}
+
+// ActOnProject is POST /v1/projects/{project}/{act} with the caller's own token: act is start with a ProjectStart,
+// add with a ProjectAdd, or pause, resume or stop with an empty struct. nil means that the project is as asked, by
+// this call or by one before it; a refusal is an ErrRefused.
+func (f Factory) ActOnProject(ctx context.Context, accessToken, project, act string, body any) error {
+	if !envelope.ValidID(project) {
+		return fmt.Errorf("runrequest: %q is no project id", project)
+	}
+	raw, err := json.Marshal(body)
+	if err != nil {
+		return fmt.Errorf("runrequest: %w", err)
+	}
+	return f.call(ctx, http.MethodPost, accessToken, "/v1/projects/"+project+"/"+act, bytes.NewReader(raw), nil)
+}
````

- [ ] **Step 4: Write the words of a refusal**

Each one says what to do next. A press whose answer was lost may be pressed again: nothing is started or added twice.

````diff
--- a/web/src/refusals.ts
+++ b/web/src/refusals.ts
@@ -98,6 +98,18 @@ export const REFUSALS: Record<string, string> = {
   bad_window: "The digest covers 1 to 30 days.",
   routines_unavailable: "Routines cannot be read right now. Retry.",
 
+  // What a person decides about a project.
+  bad_amount: "That amount cannot be added. Reload the page, then retry.",
+  bad_start: "The request to start was not complete. Reload the page, then retry.",
+  may_not_start: "Only someone who may start tasks in that repository may do this.",
+  meter_unpriced: "This factory has no model prices, so it cannot count an amount. An operator sets them.",
+  project_changed: "The project has changed since this page was read. Look at it again, then press once more.",
+  project_closed: "The project's issue is closed on GitHub. Reopen it there first.",
+  project_full: "This project has had 100 Starts and added amounts, the most one may have. Put what is left under a new umbrella issue.",
+  project_paused: "The project is paused. Resume it first.",
+  project_unknown: "There is no such project, or you may not see it.",
+  projects_unavailable: "The project cannot be changed right now. Retry: nothing is started or added twice.",
+
   // Why a workflow asked for was not applied.
   catalogue_unavailable: "The list of workflows could not be read.",
   class_no_profiles: "The policy it ran under took no workflow.",
````

- [ ] **Step 5: See them pass, and build the bundle**

```bash
go test -race ./internal/runrequest ./internal/humanapi -run 'Project' -count=1
go vet ./internal/app
cd web && npx tsc --noEmit && npx vitest run test/refusals.test.ts && npm run build
```

- [ ] **Step 6: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -564,6 +564,7 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /api/needs` | What needs the caller, across every room they may read: [`needs/v1`](#get-apineeds), in the one order, with the cursor to ask from next. Served while `human.needs.enabled` (the default); off, `404`, and `inbox` lists the caller's own tasks instead |
 | `GET /api/projects` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read, one [row](#get-apiprojects) each; `?closed=1` adds the closed ones. Registered while `human.projects.enabled` is on; off, `404` |
 | `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
+| `POST /api/projects/{id}/start`, `/add`, `/pause`, `/resume`, `/stop` | The buttons of a project's page: the [factory's routes](#post-v1projectsprojectstart) with the same bodies and codes, sent on with the caller's own token. `/start` takes `start.issues` and `start.amountMicroUSD` of [`project/v1`](#get-apiprojectsid) as the page read them, `/add` its `amount.moreMicroUSD` and `amount.approvedMicroUSD`. For the web UI's session from the broker's own `Origin` alone (`web_only`, `cross_origin`); a body of 32 KiB at most. The broker first checks that the caller sees the project (`404 project_unknown`) and may start tasks in each repository named, or in the umbrella's (`403 may_not_start`). `200 {}` once it is done: read the project again |
 | `PUT` / `DELETE /api/subscriptions/{kind}/{id}` | Sets (`{"mode": "follow" \| "mute"}` → `200 {kind, id, mode, updatedAt}`) or deletes (`204`) the caller's explicit subscription on a readable `room` or `project` (`id` is an 8-character id). Checks target read access first; unreadable and missing targets both answer `404` |
 | `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). `GET` records `stopped` for a task that stopped before its end; absent (`404`) when `human.recommendations.enabled` is `false`. A configured chat provider's sponsored principal may call on behalf of an active linked user via `?user=<chatUser>` (enforcing `SponsoredRepositories` and Lock 3); other sponsored callers get `403` |
 | `POST /api/rooms/{id}/advice/dm` | `?user=<chatUser>`, for a configured chat provider only (`403` otherwise): whether it sends that person the task's question as a private message now. `{"ask": true, "why"}` is their one message of the day, recorded as sent. `{"ask": false}` when they had one in the last 24 hours, were already asked about this task, turned the question off or did not start the task, and when the repository is not one the provider serves or is private (Lock 3) |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 7: Commit**

```bash
git add internal/runrequest internal/humanapi internal/app web website/content/docs/reference/api.md
git commit -m "feat(broker): take a project's buttons to the factory"
```

## Task 4: The page

The layout is the one of the spec's picture, [project-by-step.png](../specs/assets/2026-12-31-workflows-and-projects/project-by-step.png), with the buttons at these places:

- **The top line** ends with the one control of the project: Start, then Pause project, then who paused it and Resume project. What is spent of the amount stands in the cost's place.
- **What needs you** starts with the amount once it is used up: Add, then Stop here.
- **Not started** is a group of its own after the steps, once the project runs: one button for all of it.

One strong button at a time. Start is blue only while nothing needs the viewer, and Stop here never is: it cannot be undone, so it asks first.

**Files:**
- Create: `web/src/project-start.ts`
- Modify: `web/src/projects.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/concepts/glossary.md`, `website/content/docs/concepts/projects.md`, `website/content/docs/status.md`, `website/content/docs/use/interfaces/web-ui.md`, `website/content/docs/use/repositories/projects.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`, `internal/humanapi/ui/dist/assets/app.css`
- Test: `web/test/project-start.test.ts` (new)

**Interfaces:**
- Consumes: task 1's fields of `project/v1` and task 3's routes; `askInPlace` of `web/src/confirm-box.ts`, `busy` of `web/src/busy.ts`, `post`, `explain` and `Refusal` of `web/src/settings-api.ts`, all as they are
- Produces, in `web/src/project-start.ts`:
  - `interface ProjectAmount { approvedMicroUSD: number; spentMicroUSD: number; leftMicroUSD: number; moreMicroUSD?: number }`
  - `interface ProjectStart { issues: { repository: string; issue: number }[]; amountMicroUSD: number; others?: { repository: string; issues: number }[] }`
  - `type Act = "start" | "add" | "pause" | "resume" | "stop"`, `type Press = (act: Act, b: HTMLButtonElement) => void`
  - `amountPart(v: ProjectView): HTMLElement | undefined`, `control(v: ProjectView, press: Press, now: number): HTMLElement | undefined`, `note(v: ProjectView): HTMLElement[]`, `whoPauses(v: ProjectView): string`, `amountNeed(v: ProjectView, press: Press): HTMLLIElement[]`
  - `unstarted(v: ProjectView, { press, said }: ProjectPresses, card: (m: ProjectMember, quiet: boolean) => HTMLLIElement): HTMLElement`
  - `projectPresses(o: { id: string; body: HTMLElement; get: typeof fetch; view: () => ProjectView; redraw: () => Promise<void> }): ProjectPresses`, which sends a press and says what came of it
- Produces, in `web/src/projects.ts`: `HELD`, the reasons of a card that waits for its turn. The style follows `data-held` and names no reason, so a later reason is added in this one place

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/web/test/project-start.test.ts
@@ -0,0 +1,314 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
+import { absoluteTime } from "../src/format";
+import { mountProject, type ProjectMember, type ProjectView } from "../src/projects";
+
+const ID = "k3f7a2qz";
+const AT = "2026-12-31T13:05:00Z";
+const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
+
+const member = (issue: number, over: Partial<ProjectMember> = {}): ProjectMember => {
+  const repository = over.repository ?? "acme/platform";
+  return { repository, issue, title: `Part ${issue}`, url: `https://github.com/${repository}/issues/${issue}`, state: "open", needsYou: false, costMicroUSD: 0,
+    status: { kind: "not-started", icon: "○", text: "Not started" }, reason: "not_started", ...over };
+};
+const waits = (issue: number, reason: string, text: string) =>
+  member(issue, { reason, status: { kind: "waiting", icon: "⏳", text } });
+const asks = (issue: number) => member(issue, { room: "c3k9x4md", needsYou: true, reason: "needs_you",
+  status: { kind: "waiting-pr", icon: "⏳", text: "Waiting — review and approve PR #421" },
+  need: { room: "c3k9x4md", kind: "merge", id: "421", label: "Review", text: "Approve pull request #421" } });
+
+// fresh is a project that nobody has started: the viewer may start two of its three issues.
+const fresh = (over: Partial<ProjectView> = {}): ProjectView => ({
+  schema: "project/v1", id: ID, title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412,
+  state: "open", observedAt: AT, progress: { done: 0, total: 3 }, needsYou: 0, costMicroUSD: 0, restricted: 0, unserved: 0, truncated: 0, mayControl: true,
+  start: { issues: [{ repository: "acme/platform", issue: 413 }, { repository: "acme/web", issue: 9 }], amountMicroUSD: 10_200_000, others: [{ repository: "acme/infra", issues: 1 }] },
+  steps: [{ number: 1, state: "now", members: [member(413), member(9, { repository: "acme/web" }), member(7, { repository: "acme/infra" })] }], ...over,
+});
+// going is the same project once it runs: one issue waits for its turn, one was added since.
+const going = (over: Partial<ProjectView> = {}): ProjectView => fresh({
+  amount: { approvedMicroUSD: 35_700_000, spentMicroUSD: 9_550_000, leftMicroUSD: 20_000_000 }, pending: 1,
+  steps: [{ number: 1, state: "now", members: [member(413, { reason: "running", status: { kind: "running", icon: "●", text: "Running — implementer, 12 min" } })] },
+    { number: 2, state: "later", members: [waits(9, "blocked", "Waits for #413")] }],
+  start: { issues: [{ repository: "acme/platform", issue: 420 }], amountMicroUSD: 5_100_000 }, notStarted: [member(420)], ...over,
+});
+const short = (over: Partial<ProjectView> = {}): ProjectView => going({ needsYou: 1, start: undefined, notStarted: undefined, pending: 3,
+  amount: { approvedMicroUSD: 35_700_000, spentMicroUSD: 34_500_000, leftMicroUSD: 1_200_000, moreMicroUSD: 15_300_000 },
+  steps: [{ number: 1, state: "now", members: [waits(413, "amount", "$1.20 of $35.70 left")] }], ...over });
+
+// broker answers each read with the next of views, the last one for good, and each press with the next of presses.
+function broker(views: ProjectView[], presses: (() => Response | Promise<Response>)[] = []) {
+  const sent: { path: string; body: unknown }[] = [];
+  const reads = [...views];
+  const get = ((input: RequestInfo | URL, init?: RequestInit) => {
+    const path = String(input);
+    if (path === "/api/install") return Promise.resolve(json({ unsafe: [] }));
+    if (init?.method === "POST") {
+      sent.push({ path, body: JSON.parse(String(init.body)) as unknown });
+      return Promise.resolve(presses.shift()?.() ?? json({}));
+    }
+    return Promise.resolve(path === `/api/projects/${ID}` ? json(reads.length > 1 ? reads.shift() : reads[0]) : new Response("", { status: 404 }));
+  }) as typeof fetch;
+  return { get, sent };
+}
+function manual() {
+  const fires: (() => void)[] = [];
+  return { fires, refresh: { clock: { now: () => 0, set: (f: () => void) => fires.push(f), clear: () => {} }, store: localStorage } };
+}
+
+let app: HTMLElement;
+beforeEach(() => { app = document.createElement("div"); document.body.append(app); });
+afterEach(() => { document.body.replaceChildren(); history.replaceState(null, "", "/"); });
+
+async function page(view: ProjectView | ReturnType<typeof broker>, refresh = {}): Promise<HTMLElement> {
+  await mountProject(app, ID, "get" in view ? view.get : broker([view]).get, undefined, refresh, () => Date.parse(AT) + 60_000);
+  return app;
+}
+const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim();
+const act = (name: string) => app.querySelector<HTMLButtonElement>(`.project button[data-act="${name}"]`);
+const acts = () => [...app.querySelectorAll<HTMLElement>(".project button[data-act]")].map((b) => b.dataset.act);
+const note = () => text(app.querySelector(".project-note"));
+const said = () => [...app.querySelectorAll(".project-said")].map(text);
+
+describe("a project before its Start", () => {
+  it("offers one Start with its amount, says how it goes and who starts the rest", async () => {
+    await page(fresh());
+    expect(acts()).toEqual(["start"]);
+    expect([act("start")?.textContent, act("start")?.className]).toEqual(["Start 2 issues, up to $10.20", "primary"]);
+    expect(act("start")?.closest(".project-summary")).not.toBeNull();
+    expect(note()).toBe("Each issue starts once the ones it waits for are done. You can pause the project at any time. "
+      + "1 more waits for someone who may start tasks in acme/infra.");
+    expect(app.querySelector(".project-amount")).toBeNull();
+    expect(text(app.querySelector(".project-cost"))).toBe("Cost $0.00");
+  });
+
+  it("gives no button to someone who may start none of it, and says who may", async () => {
+    await page(fresh({ mayControl: undefined, start: { issues: [], amountMicroUSD: 0, others: [{ repository: "acme/platform", issues: 1 }, { repository: "acme/web", issues: 1 }] } }));
+    expect(acts()).toEqual([]);
+    expect(note()).toBe("2 issues wait for someone who may start tasks in acme/platform and acme/web.");
+  });
+
+  it("promises no pause to someone who may not pause, and leaves the strong button to what needs the viewer", async () => {
+    await page(fresh({ mayControl: undefined, needsYou: 1, steps: [{ number: 1, state: "now", members: [member(413), asks(414)] }],
+      start: { issues: [{ repository: "acme/web", issue: 9 }], amountMicroUSD: 5_100_000 } }));
+    expect([act("start")?.textContent, act("start")?.className]).toEqual(["Start 1 issue, up to $5.10", ""]);
+    expect(note()).toBe("Each issue starts once the ones it waits for are done.");
+  });
+
+  it("offers nothing on a closed project", async () => {
+    await page(short({ state: "closed", mayControl: true, paused: { by: "sam", at: AT } }));
+    expect(acts()).toEqual([]);
+    expect(note()).toBeUndefined();
+  });
+});
+
+describe("a project that runs", () => {
+  it("shows what is spent of the amount, and Pause project", async () => {
+    await page(going());
+    expect(text(app.querySelector(".project-amount"))).toBe("Spent $9.55 of $35.70");
+    expect(app.querySelector<HTMLElement>(".project-amount .meter-bar")?.style.getPropertyValue("--fill")).toBe("27%");
+    expect(app.querySelector(".project-amount .meter-bar")?.getAttribute("aria-hidden")).toBe("true");
+    expect(app.querySelector(".project-cost")).toBeNull();
+    expect([act("pause")?.textContent, act("pause")?.className]).toEqual(["Pause project", ""]);
+    expect(note()).toBeUndefined();
+  });
+
+  it("offers no pause once nothing is left to hold back, and says who can pause to someone who may not", async () => {
+    await page(going({ pending: undefined }));
+    expect(acts()).toEqual(["start"]);
+    await page(going({ mayControl: undefined, start: undefined, notStarted: undefined }));
+    expect(acts()).toEqual([]);
+    expect(text(app.querySelector(".project-footer"))).toBe("Someone who may start tasks in acme/platform can pause this project.");
+  });
+
+  it("keeps the amount beside the members someone cannot see, and says no longer that the cost is withheld", async () => {
+    await page(going({ restricted: 2, costMicroUSD: undefined }));
+    expect(text(app.querySelector(".project-footer"))).toBe("2 members you cannot see");
+  });
+
+  it("says who paused it and when, and starts nothing until it is resumed", async () => {
+    await page(going({ paused: { by: "sam", at: AT } }));
+    expect(text(app.querySelector(".project-paused"))).toBe(`Paused by @sam · ${absoluteTime(AT, Date.parse(AT))}`);
+    expect(app.querySelector(".project-paused time")?.getAttribute("datetime")).toBe(AT);
+    expect(acts()).toEqual(["resume"]);
+    expect(act("resume")?.textContent).toBe("Resume project");
+    expect(text(app.querySelector(".project-unstarted .project-start-note"))).toBe("Once the project is resumed, you can start 1 issue, up to $5.10.");
+
+    await page(going({ paused: { by: "sam", at: AT }, mayControl: undefined, start: undefined, notStarted: undefined }));
+    expect(acts()).toEqual([]);
+    expect(note()).toBe("Nothing new starts until someone who may start tasks in acme/platform resumes it.");
+  });
+
+  it("gathers what is not started under one button, each issue without a word the heading says", async () => {
+    await page(going({ start: { issues: [{ repository: "acme/platform", issue: 420 }], amountMicroUSD: 5_100_000, others: [{ repository: "acme/infra", issues: 2 }] },
+      notStarted: [member(420), member(421, { reason: "stopped", status: { kind: "failed", icon: "✗", text: "Its change was reverted" } })] }));
+    const group = app.querySelector<HTMLElement>(".project-unstarted")!;
+    expect(text(group.querySelector("h2"))).toBe("Not started");
+    expect([...group.querySelectorAll("button")].map(text)).toEqual(["Start 1 issue, up to $5.10"]);
+    expect(act("start")?.className).toBe("primary");
+    expect(text(group.querySelector(".project-start-note"))).toBe("2 more wait for someone who may start tasks in acme/infra.");
+    expect([...group.querySelectorAll<HTMLElement>(".project-card")].map(text)).toEqual(["platform#420 ↗Part 420", "platform#421 ↗Part 421 Its change was reverted"]);
+    // It stands after the steps.
+    expect(app.querySelector(".project-steps")!.compareDocumentPosition(group) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
+  });
+
+  it("lists what was added since though nothing else is left", async () => {
+    await page(going({ steps: [] }));
+    expect(app.querySelector(".project-empty")).toBeNull();
+    expect(app.querySelectorAll(".project-unstarted .project-card")).toHaveLength(1);
+  });
+
+  it("draws an hourglass on whatever waits for the project, and no fill", async () => {
+    await page(going({ steps: [{ number: 1, state: "now", members: [waits(1, "paused", "Paused by @sam"), waits(2, "amount", "$1.20 of $35.70 left"),
+      waits(3, "tomorrow", "Starts tomorrow: today's 30 tasks are used"), waits(4, "next", "Next in line")] }] }));
+    expect(app.querySelectorAll(".project-steps .project-card[data-held] .icon-hourglass")).toHaveLength(4);
+    expect(app.querySelectorAll(".project-unstarted .project-card[data-held]")).toHaveLength(0);
+  });
+});
+
+describe("a project whose amount is used up", () => {
+  it("asks first for more, with Stop here beside it", async () => {
+    await page(short());
+    const need = app.querySelector<HTMLElement>(".project-needs > li")!;
+    expect([text(need.querySelector(".project-need-ask")), text(need.querySelector(".project-need-why"))]).toEqual(["The amount is used up", "$1.20 of $35.70 left · 3 issues wait for more"]);
+    expect([...need.querySelectorAll("button")].map((b) => [b.textContent, b.className])).toEqual([["Add $15.30", "primary"], ["Stop here", ""]]);
+  });
+
+  it("says who can add to it to someone who may not", async () => {
+    await page(short({ mayControl: undefined, needsYou: 0 }));
+    expect(acts()).toEqual([]);
+    expect(app.querySelector(".project-needs")).toBeNull();
+    expect(note()).toBe("The amount is used up: $1.20 of $35.70 left. It takes someone who may start tasks in acme/platform to add to it.");
+  });
+
+  it("asks before it stops, and says what goes and what stays", async () => {
+    const b = broker([short(), fresh()]);
+    await page(b);
+    act("stop")!.click();
+    const box = app.querySelector<HTMLElement>(".confirm-box")!;
+    expect(text(box.querySelector("strong"))).toBe("Stop the project here?");
+    expect(text(box.querySelector(".confirm-box-what"))).toBe("Running work finishes. 3 issues go back to not started, and the $1.20 left is gone: a later Start brings its own amount.");
+    expect(b.sent).toEqual([]);
+    const yes = box.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!;
+    expect([yes.textContent, yes.className]).toEqual(["Stop here", "destructive"]);
+    yes.click();
+    await vi.waitFor(() => expect(said()[0]).toBe("Stopped. Running work finishes, and nothing else starts."));
+    expect(b.sent).toEqual([{ path: `/api/projects/${ID}/stop`, body: {} }]);
+    expect(acts()).toEqual(["start"]);
+  });
+});
+
+describe("a press", () => {
+  const settle = () => new Promise((done) => setTimeout(done));
+
+  it.each([
+    ["start", fresh(), { issues: [{ repository: "acme/platform", issue: 413 }, { repository: "acme/web", issue: 9 }], amountMicroUSD: 10_200_000 },
+      "Starting…", "Started 2 issues, up to $10.20. The first tasks appear within a few minutes."],
+    ["add", short(), { amountMicroUSD: 15_300_000, approvedMicroUSD: 35_700_000 }, "Adding…", "Added $15.30. What waited for it starts on its own."],
+    ["pause", going(), {}, "Pausing…", "Paused. Running work goes on, and nothing new starts."],
+    ["resume", going({ paused: { by: "sam", at: AT } }), {}, "Resuming…", "Resumed. Each issue starts when its turn comes."],
+  ] as const)("%s sends what the page showed, once, and says what came of it", async (name, before, body, doing, done) => {
+    let answer = (_: Response) => {};
+    const b = broker([before, going({ pending: 2 })], [() => new Promise<Response>((ok) => { answer = ok; })]);
+    await page(b);
+    const pressed = act(name)!;
+    pressed.focus();
+    pressed.click();
+    pressed.click();
+    await settle();
+    expect([pressed.textContent, pressed.disabled, pressed.getAttribute("aria-busy")]).toEqual([doing, true, "true"]);
+    answer(json({}));
+    await vi.waitFor(() => expect(said().join("")).toBe(done));
+    expect(b.sent).toEqual([{ path: `/api/projects/${ID}/${name}`, body }]);
+    // The focus is on what was said, never on the button that took the place of the one pressed.
+    expect(document.activeElement?.textContent).toBe(done);
+    expect(app.querySelector(".project-said:not(:empty)")?.getAttribute("role")).toBe("status");
+  });
+
+  it("says in the group what came of a Start there, and in its place once the group is gone", async () => {
+    for (const left of [[member(7, { repository: "acme/infra" })], undefined]) {
+      await page(broker([going(), going({ start: undefined, notStarted: left })]));
+      act("start")!.click();
+      await vi.waitFor(() => expect(said()).toEqual(["", "Started 1 issue, up to $5.10. The first tasks appear within a few minutes."]));
+      expect(!!app.querySelector(".project-unstarted .project-said")).toBe(!!left);
+    }
+  });
+
+  it("says what to do next when it is refused, and shows the project as it is now", async () => {
+    const b = broker([fresh(), fresh({ start: { issues: [{ repository: "acme/platform", issue: 413 }], amountMicroUSD: 5_100_000 } })], [() => json({ error: "project_changed" }, 409)]);
+    await page(b);
+    act("start")!.focus();
+    act("start")!.click();
+    await vi.waitFor(() => expect(said()[0]).toBe("The project has changed since this page was read. Look at it again, then press once more."));
+    expect(act("start")?.textContent).toBe("Start 1 issue, up to $5.10");
+    expect(document.activeElement).toBe(app.querySelector(".project-said")); // a held Enter starts nothing unread
+    expect(app.querySelector<HTMLElement>(".project-said")?.dataset.tone).toBe("error");
+  });
+
+  it("keeps the focus on the button when nothing changed, and lets it be pressed again", async () => {
+    const b = broker([going()], [() => json({ error: "projects_unavailable" }, 503)]);
+    await page(b);
+    act("pause")!.focus();
+    act("pause")!.click();
+    await vi.waitFor(() => expect(said()[0]).toBe("The project cannot be changed right now. Retry: nothing is started or added twice."));
+    expect([document.activeElement, act("pause")!.disabled, act("pause")!.textContent]).toEqual([act("pause"), false, "Pause project"]);
+  });
+
+  it("says a refused stop in its own box, which stays open", async () => {
+    await page(broker([short()], [() => json({ error: "may_not_start" }, 403)]));
+    act("stop")!.click();
+    app.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')!.click();
+    await vi.waitFor(() => expect(text(app.querySelector(".confirm-box-error"))).toBe("Only someone who may start tasks in that repository may do this."));
+    expect(said().join("")).toBe("");
+  });
+});
+
+describe("a refresh of a project", () => {
+  it("leaves the page alone while it asks, and while a press is on its way", async () => {
+    const { fires, refresh } = manual();
+    let answer = (_: Response) => {};
+    await page(broker([short(), going({ pending: 7 }), going({ pending: 8 })], [() => new Promise<Response>((ok) => { answer = ok; })]), refresh);
+    act("stop")!.click();
+    const box = app.querySelector(".confirm-box")!;
+    fires.at(-1)!();
+    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(1));
+    expect(box.isConnected).toBe(true);
+    box.querySelector<HTMLButtonElement>('[data-act="confirm-box-cancel"]')!.click();
+    const add = act("add")!;
+    add.click();
+    const before = fires.length;
+    fires.at(-1)!();
+    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(before));
+    expect([add.isConnected, add.textContent]).toEqual([true, "Adding…"]);
+    answer(json({}));
+    await vi.waitFor(() => expect(add.isConnected).toBe(false));
+  });
+
+  it("never puts an older answer over a newer one", async () => {
+    const { fires, refresh } = manual();
+    let slow = (_: Response) => {};
+    const reads = [() => Promise.resolve(json(fresh())), () => new Promise<Response>((ok) => { slow = ok; }), () => Promise.resolve(json(going()))];
+    const get = ((input: RequestInfo | URL, init?: RequestInit) => init?.method === "POST" ? Promise.resolve(json({}))
+      : String(input) === "/api/install" ? Promise.resolve(json({ unsafe: [] })) : reads.shift()!()) as typeof fetch;
+    await mountProject(app, ID, get, undefined, refresh);
+    fires.at(-1)!(); // a refresh that the press overtakes
+    act("start")!.click();
+    await vi.waitFor(() => expect(act("pause")).not.toBeNull());
+    slow(json(fresh()));
+    await vi.waitFor(() => expect(fires.length).toBeGreaterThan(1));
+    expect(acts()).toEqual(["pause", "start"]);
+  });
+
+  it("clears what was said once the project moves on, and leaves the keyboard there", async () => {
+    const { fires, refresh } = manual();
+    await page(broker([going(), going({ paused: { by: "sam", at: AT } }), going()]), refresh);
+    act("pause")!.focus();
+    act("pause")!.click();
+    await vi.waitFor(() => expect(said()[0]).toContain("Paused."));
+    fires.at(-1)!();
+    await vi.waitFor(() => expect(acts()).toEqual(["pause", "start"]));
+    expect(said()).toEqual(["", ""]);
+    expect(document.activeElement).toBe(app.querySelector(".project-said"));
+  });
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/project-start.test.ts test/projects.test.ts
```

Expected: 24 tests fail, all in `project-start.test.ts`, with messages like `Cannot read properties of null (reading 'click')`: the page has no button yet.

- [ ] **Step 3: Write the buttons**

Three things keep a press safe:

- It sends what the page showed, and the factory refuses it when the project has changed since.
- While it is on its way, a second press does nothing, and a refresh does not redraw the page under it.
- Afterwards the focus goes to the line that says what changed. A key still held presses nothing that the person has not read.

````diff
new file mode 100644
--- /dev/null
+++ b/web/src/project-start.ts
@@ -0,0 +1,231 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// What a person decides about a project, on its page: one Start with its amount, a pause, more money, a stop.
+// The broker says what a press would cover and who may press (project/v1). A button is there only for whoever may
+// press it, and the others read who can. Each press sends what the page showed, so nobody pays for what they did
+// not read.
+
+import { SignInRequired } from "./api";
+import { busy } from "./busy";
+import { askInPlace } from "./confirm-box";
+import { button, el } from "./controls";
+import { absoluteTime, plural, usd } from "./format";
+import { icon } from "./icons";
+import type { ProjectMember, ProjectView } from "./projects";
+import { explain, post, Refusal } from "./settings-api";
+
+// What the project's Starts approved, and how far it went. moreMicroUSD is there once it is used up: what Add adds.
+export interface ProjectAmount { approvedMicroUSD: number; spentMicroUSD: number; leftMicroUSD: number; moreMicroUSD?: number }
+
+// What a Start pressed now begins, and how many issues wait for somebody else, by repository.
+export interface ProjectStart {
+  issues: { repository: string; issue: number }[]; amountMicroUSD: number; others?: { repository: string; issues: number }[];
+}
+
+export type Act = "start" | "add" | "pause" | "resume" | "stop";
+export type Press = (act: Act, b: HTMLButtonElement) => void;
+
+const closed = (v: ProjectView): boolean => v.state === "closed";
+const usedUp = (v: ProjectView): boolean => !closed(v) && !!v.amount?.moreMicroUSD;
+// begun: a Start is in force, so what is left to start has a group of its own.
+const begun = (v: ProjectView): boolean => !!v.amount || !!v.notStarted?.length;
+const needed = (v: ProjectView): boolean => v.needsYou > 0;
+
+const leftOf = (v: ProjectView): string => `${usd(v.amount!.leftMicroUSD)} of ${usd(v.amount!.approvedMicroUSD)} left`;
+const covers = (v: ProjectView): string => `${plural(v.start!.issues.length, "issue")}, up to ${usd(v.start!.amountMicroUSD)}`;
+
+function whoMayStart(...repositories: string[]): string {
+  const last = repositories.pop()!;
+  return `someone who may start tasks in ${repositories.length > 0 ? `${repositories.join(", ")} and ` : ""}${last}`;
+}
+
+// othersWords counts what the viewer may not start, and says who may.
+function othersWords(v: ProjectView): string {
+  const others = v.start?.others ?? [];
+  const n = others.reduce((sum, o) => sum + o.issues, 0);
+  if (n === 0) return "";
+  const waits = v.start!.issues.length > 0 ? plural(n, "more waits", "more wait") : plural(n, "issue waits", "issues wait");
+  return `${waits} for ${whoMayStart(...others.map((o) => o.repository))}.`;
+}
+
+// onResume is what the viewer could start if the project were not paused.
+const onResume = (v: ProjectView): string => (v.start?.issues.length ? `Once the project is resumed, you can start ${covers(v)}.` : "");
+
+function startButton(v: ProjectView, press: Press): HTMLButtonElement[] {
+  if (closed(v) || v.paused || !v.start?.issues.length) return [];
+  const b = button(`Start ${covers(v)}`, "start", () => press("start", b));
+  if (!needed(v)) b.className = "primary"; // one strong button at a time: what needs the viewer comes first
+  return [b];
+}
+
+// amountPart is how much of the amount is spent, in figures, then as a bar for the eye.
+export function amountPart(v: ProjectView): HTMLElement | undefined {
+  if (!v.amount) return undefined;
+  const { spentMicroUSD: spent, approvedMicroUSD: approved } = v.amount;
+  const out = el("span", { className: "project-amount" });
+  const bar = el("span", { className: "meter-bar" });
+  bar.setAttribute("aria-hidden", "true");
+  bar.style.setProperty("--fill", `${Math.min(100, Math.round((100 * spent) / approved))}%`); // CSSOM: the CSP refuses a style attribute
+  out.append(el("span", { className: "sr-only", textContent: "Spent " }), el("strong", { textContent: usd(spent) }),
+    el("span", { className: "fact-label", textContent: ` of ${usd(approved)}` }), " ", bar);
+  return out;
+}
+
+// control is the end of the summary line: the Start of a project nobody started, then its pause.
+export function control(v: ProjectView, press: Press, now: number): HTMLElement | undefined {
+  const out = el("span", { className: "project-control" });
+  if (closed(v)) return undefined;
+  if (v.paused) {
+    const words = el("span", { className: "project-paused" });
+    words.append(icon("pause"), ` Paused by @${v.paused.by} · `, el("time", { dateTime: v.paused.at, textContent: absoluteTime(v.paused.at, now) }));
+    out.append(words);
+    if (v.mayControl) {
+      const b = button("Resume project", "resume", () => press("resume", b));
+      out.append(b);
+    }
+  } else if (v.pending && v.mayControl) {
+    const b = button("Pause project", "pause", () => press("pause", b));
+    out.append(b);
+  } else if (!begun(v)) out.append(...startButton(v, press));
+  return out.childElementCount > 0 ? out : undefined;
+}
+
+// noteWords is the line under the summary: how a Start goes, or what only somebody else can do. Empty when the
+// controls say it all.
+function noteWords(v: ProjectView): string {
+  if (closed(v)) return "";
+  const out: string[] = [];
+  const control = whoMayStart(v.repository);
+  if (v.paused && !v.mayControl) out.push(`Nothing new starts until ${control} resumes it.`);
+  if (usedUp(v) && !v.mayControl) out.push(`The amount is used up: ${leftOf(v)}. It takes ${control} to add to it.`);
+  if (!begun(v)) {
+    if (v.paused) out.push(onResume(v));
+    else if (v.start?.issues.length) out.push("Each issue starts once the ones it waits for are done.", v.mayControl ? "You can pause the project at any time." : "");
+    out.push(othersWords(v));
+  }
+  return out.filter(Boolean).join(" ");
+}
+
+export function note(v: ProjectView): HTMLElement[] {
+  const textContent = noteWords(v);
+  return textContent ? [el("p", { className: "project-note", textContent })] : [];
+}
+
+// whoPauses is for a viewer who may not: who can, while there is something to hold back.
+export const whoPauses = (v: ProjectView): string =>
+  !closed(v) && !v.paused && v.pending && !v.mayControl ? `Someone who may start tasks in ${v.repository} can pause this project.` : "";
+
+// amountNeed asks whoever controls the project for more money, or to stop here.
+export function amountNeed(v: ProjectView, press: Press): HTMLLIElement[] {
+  if (!usedUp(v) || !v.mayControl) return [];
+  const li = el("li", { className: "project-need" });
+  li.dataset.keep = "need amount";
+  const add = button(`Add ${usd(v.amount!.moreMicroUSD!)}`, "add", () => press("add", add));
+  add.className = "primary";
+  const stop = button("Stop here", "stop", () => press("stop", stop));
+  const both = el("div", { className: "project-need-acts" });
+  both.append(add, stop);
+  li.append(icon("clock"), el("p", { className: "project-need-ask", textContent: "The amount is used up" }),
+    el("p", { className: "project-need-why", textContent: `${leftOf(v)}\u00a0· ${plural(v.pending ?? 0, "issue waits for more", "issues wait for more")}` }), both);
+  return [li];
+}
+
+// unstarted is the group of issues that no Start covers, once the project runs: one button for all of them. said
+// stands beside the button, and alone once the last of them started.
+export function unstarted(v: ProjectView, { press, said }: ProjectPresses, card: (m: ProjectMember, quiet: boolean) => HTMLLIElement): HTMLElement {
+  if (!v.notStarted?.length) return said[1];
+  const group = el("section", { className: "project-unstarted" });
+  group.dataset.keep = "not started";
+  const name = el("h2", { className: "project-step-name", id: "project-unstarted", textContent: "Not started" });
+  group.setAttribute("aria-labelledby", name.id);
+  const words = closed(v) ? "" : [v.paused ? onResume(v) : "", othersWords(v)].filter(Boolean).join(" ");
+  const cards = el("ul", { className: "rooms project-cards" });
+  cards.append(...v.notStarted.map((m) => card(m, m.reason === "not_started")));
+  group.append(name, ...startButton(v, press), said[1], ...(words ? [el("p", { className: "project-start-note", textContent: words })] : []), cards);
+  return group;
+}
+
+const DOING: Record<Exclude<Act, "stop">, string> = { start: "Starting…", add: "Adding…", pause: "Pausing…", resume: "Resuming…" };
+
+// doneWords is what a press changed, read from the page that was pressed.
+function doneWords(act: Act, v: ProjectView): string {
+  switch (act) {
+    case "start": return `Started ${covers(v)}. The first tasks appear within a few minutes.`;
+    case "add": return `Added ${usd(v.amount!.moreMicroUSD!)}. What waited for it starts on its own.`;
+    case "pause": return "Paused. Running work goes on, and nothing new starts.";
+    case "resume": return "Resumed. Each issue starts when its turn comes.";
+    case "stop": return "Stopped. Running work finishes, and nothing else starts.";
+  }
+}
+
+// bodyOf is what the person saw: the factory refuses the press when the project is no longer that.
+function bodyOf(act: Act, v: ProjectView): unknown {
+  if (act === "start") return { issues: v.start!.issues, amountMicroUSD: v.start!.amountMicroUSD };
+  if (act === "add") return { amountMicroUSD: v.amount!.moreMicroUSD, approvedMicroUSD: v.amount!.approvedMicroUSD };
+  return {};
+}
+
+// whyNot is a refusal and what to do next. A broker that did not answer may have done it all the same.
+const whyNot = (e: unknown): string => explain(e instanceof Refusal ? e.message : "projects_unavailable");
+
+export interface ProjectPresses {
+  press: Press;
+  // said are the two lines that tell what came of a press: under the summary, and in the group of issues not
+  // started. They stay in the page, so that a screen reader hears them change.
+  said: [top: HTMLElement, group: HTMLElement];
+  // holds: a press is on its way, or a question is open. The page is not redrawn under it.
+  holds(): boolean;
+  clear(): void;
+}
+
+// projectPresses sends a press of the page in body. view is what the page shows, and redraw reads the project again
+// and draws it.
+export function projectPresses(o: { id: string; body: HTMLElement; get: typeof fetch; view: () => ProjectView; redraw: () => Promise<void> }): ProjectPresses {
+  const line = () => {
+    const p = el("p", { className: "project-said", tabIndex: -1 });
+    p.setAttribute("role", "status");
+    return p;
+  };
+  const said: [HTMLElement, HTMLElement] = [line(), line()];
+  const clear = () => said.forEach((p) => { p.textContent = ""; delete p.dataset.tone; });
+  let sending = false;
+  // tell says words where the press was made. The focus follows when its button is gone, which brings the words into
+  // view, and a key still held presses nothing that the person has not read.
+  const tell = (at: HTMLElement, b: HTMLElement, words: string, error = false) => {
+    if (error) at.dataset.tone = "error";
+    at.textContent = words;
+    const on = document.activeElement;
+    if (!b.isConnected && (!on || on === document.body || o.body.contains(on))) at.focus();
+  };
+  const send = async (act: Act, v: ProjectView) => { await post(`/api/projects/${encodeURIComponent(o.id)}/${act}`, bodyOf(act, v), o.get); };
+
+  const press: Press = (act, b) => {
+    if (sending) return;
+    const v = o.view();
+    const at = said[b.closest(".project-unstarted") ? 1 : 0];
+    clear();
+    if (act === "stop") {
+      askInPlace(b, {
+        title: "Stop the project here?",
+        consequence: `Running work finishes. ${plural(v.pending ?? 0, "issue goes", "issues go")} back to not started, and the ${usd(v.amount!.leftMicroUSD)} left is gone: a later Start brings its own amount.`,
+        confirmLabel: "Stop here", tone: "destructive",
+        onConfirm: async () => {
+          try { await send(act, v); } catch (e) { throw e instanceof SignInRequired ? e : new Error(whyNot(e)); }
+          await o.redraw();
+          tell(at, b, doneWords(act, v));
+        },
+      });
+      return;
+    }
+    sending = true;
+    void (async () => {
+      let refused: unknown;
+      try { await busy(b, DOING[act], () => send(act, v)); } catch (e) { refused = e; }
+      sending = false;
+      await o.redraw();
+      if (!refused) tell(at, b, doneWords(act, v));
+      else if (!(refused instanceof SignInRequired)) tell(at, b, whyNot(refused), true);
+    })();
+  };
+  return { press, said, clear, holds: () => sending || !!o.body.querySelector(".confirm-box") };
+}
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -2,8 +2,9 @@
 
 // The Projects view: the index of the maku projects the viewer may read (/projects) and one
 // project's page (/projects/{id}), both on the shared shell. A project is a GitHub umbrella issue
-// and its sub-issues as the broker filtered them for this viewer, by step: the pages report, and
-// start nothing. Titles come from GitHub and are set as text, never as markup.
+// and its sub-issues as the broker filtered them for this viewer, by step. What a person decides
+// about it (Start, the amount, a pause) is in project-start.ts. Titles come from GitHub and are set
+// as text, never as markup.
 
 import { copyButton } from "./copy";
 import { fetchInstall } from "./install-banner";
@@ -16,6 +17,7 @@ import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
 import { el } from "./controls";
 import { icon } from "./icons";
 import { INTROS } from "./intros";
+import { amountNeed, amountPart, control, note, projectPresses, unstarted, whoPauses, type ProjectAmount, type ProjectPresses, type ProjectStart } from "./project-start";
 import { emptyState, loadingSkeleton, renderFetchError } from "./states";
 import { cardLink } from "./rooms-list";
 import { authorChip, cell, statusLineOf, type RowStatus } from "./rooms-table";
@@ -49,11 +51,16 @@ export interface ProjectMember {
 // One step: issues that wait for nothing but earlier steps. restricted counts those the viewer cannot see.
 export interface ProjectStep { number: number; state: "done" | "now" | "later"; members: ProjectMember[]; restricted?: number }
 
-// project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero.
+// project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero. amount is there once
+// people started the project, pending counts the issues a Start approved and no work has begun on, start is what the
+// next one would cover, notStarted the issues it is for once the project runs, and mayControl whether the viewer may
+// pause it, add to its amount and stop it.
 export interface ProjectView {
   schema: "project/v1"; id: string; title: string; url: string; repository: string; issue: number; state: string;
   closedAt?: string; observedAt?: string; progress: ProjectProgress; needsYou: number; costMicroUSD?: number;
-  restricted: number; unserved: number; truncated: number; following?: boolean; steps: ProjectStep[];
+  restricted: number; unserved: number; truncated: number; following?: boolean;
+  amount?: ProjectAmount; paused?: { by: string; at: string }; pending?: number; start?: ProjectStart; mayControl?: boolean;
+  steps: ProjectStep[]; notStarted?: ProjectMember[];
 }
 
 // A project's id, as the broker names it.
@@ -209,11 +216,11 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
   await refetch();
 }
 
-// footerWords is the line below the steps: the members the viewer cannot see, those outside this
-// factory and those beyond the cap. Empty when all three are zero.
+// footerWords is the line below the steps: who may pause the project, when the viewer may not, then the
+// members they cannot see, those outside this factory and those beyond the cap. Empty with none of it.
 function footerWords(v: ProjectView): string {
-  const parts: string[] = [];
-  if (v.restricted > 0) parts.push(`${plural(v.restricted, "member", "members")} you cannot see (the cost total is withheld)`);
+  const parts = [whoPauses(v)].filter(Boolean);
+  if (v.restricted > 0) parts.push(`${plural(v.restricted, "member", "members")} you cannot see${v.amount ? "" : " (the cost total is withheld)"}`);
   if (v.unserved > 0) parts.push(plural(v.unserved, "member in a repository this factory does not serve", "members in repositories this factory does not serve"));
   if (v.truncated > 0) parts.push(`${plural(v.truncated, "member", "members")} beyond the 100 shown`);
   return parts.join(" · ");
@@ -240,18 +247,21 @@ function issueTitle(m: ProjectMember): HTMLElement {
   return href ? el("a", { className: "project-title task-link", href, textContent }) : el("span", { className: "project-title", textContent });
 }
 
-// What waits for another issue, and for nobody, draws an hourglass: the clock is for what waits for a person.
-const HELD = ["circle", "hidden", "blocked"];
+// What waits for its turn, and for nobody, draws an hourglass and has no fill (data-held): the clock is for what
+// waits for a person.
+const HELD = ["paused", "circle", "hidden", "blocked", "amount", "tomorrow", "next"];
 
-function memberCard(m: ProjectMember, home: string): HTMLLIElement {
+// memberCard is one issue. quiet leaves out where it stands, when the heading above says so.
+function memberCard(m: ProjectMember, home: string, quiet = false): HTMLLIElement {
   const li = el("li", { className: "project-card" });
   li.dataset.keep = keyOf(m);
   li.dataset.reason = m.reason;
+  li.toggleAttribute("data-held", HELD.includes(m.reason));
   li.append(issueLink(m, home));
   if (m.costMicroUSD > 0) li.append(el("span", { className: "project-card-cost", textContent: usd(m.costMicroUSD) }));
   const status = statusLineOf(m.status, "");
   if (HELD.includes(m.reason)) status.querySelector(".row-status-icon")?.replaceChildren(icon("hourglass"));
-  li.append(issueTitle(m), status);
+  li.append(issueTitle(m), ...(quiet ? [] : [status]));
   const more = el("p", { className: "project-card-more" });
   const by = authorChip(m.author);
   if (by) more.append(by);
@@ -320,13 +330,15 @@ function needItem(m: ProjectMember, need: ProjectNeed, home: string): HTMLLIElem
   return li;
 }
 
-// projectBody is the page under its header: the totals, what needs the viewer, the steps in order, and the
-// counts of what is not listed.
-function projectBody(v: ProjectView): Node[] {
+// projectBody is the page under its header: the totals and the project's own control, what needs the viewer, the
+// steps in order, what is not started, and the counts of what is not listed.
+function projectBody(v: ProjectView, presses: ProjectPresses, now: number): Node[] {
   const summary = el("p", { className: "project-summary" });
   summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
   if (v.needsYou > 0) summary.append(el("span", { className: "needs-pill", textContent: plural(v.needsYou, "needs you", "need you") }));
-  if (v.costMicroUSD !== undefined) {
+  const amount = amountPart(v);
+  if (amount) summary.append(amount);
+  else if (v.costMicroUSD !== undefined) {
     const cost = el("span", { className: "project-cost" });
     cost.append(el("span", { className: "fact-label", textContent: "Cost" }), ` ${usd(v.costMicroUSD)}`);
     summary.append(cost);
@@ -335,21 +347,24 @@ function projectBody(v: ProjectView): Node[] {
   const umbrella = el("span", { className: "project-umbrella" });
   umbrella.append(outLink(`${v.repository}#${v.issue}`, v.url));
   summary.append(umbrella);
-  const out: Node[] = [summary];
-  const needs = v.steps.flatMap((s) => s.members).flatMap((m) => (m.need ? [needItem(m, m.need, v.repository)] : []));
+  const end = control(v, presses.press, now);
+  if (end) summary.append(end);
+  const out: Node[] = [summary, presses.said[0], ...note(v)];
+  const needs = [...amountNeed(v, presses.press), ...v.steps.flatMap((s) => s.members).flatMap((m) => (m.need ? [needItem(m, m.need, v.repository)] : []))];
   if (needs.length > 0) {
     const list = el("ul", { className: "project-needs" });
     list.setAttribute("aria-label", "Needs you");
     list.append(...needs);
     out.push(list);
   }
-  if (v.steps.length === 0) {
+  if (v.steps.length === 0 && !v.notStarted?.length) {
     out.push(el("p", { className: "project-empty", textContent: "No members you can see yet. Add sub-issues to the umbrella issue on GitHub." }));
   } else {
     const steps = el("ol", { className: "rooms project-steps" });
     steps.append(...v.steps.map((s) => stepItem(s, v.repository)));
     out.push(steps);
   }
+  out.push(unstarted(v, presses, (m, quiet) => memberCard(m, v.repository, quiet)));
   const foot = footerWords(v);
   if (foot) out.push(el("p", { className: "project-footer", textContent: foot }));
   return out;
@@ -413,9 +428,14 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
   shell.main.append(tools, synced, stale, body);
   const h1 = shell.header.querySelector("h1");
   const crumb = shell.header.querySelector('.breadcrumb [aria-current="page"]');
-  // paint leaves the DOM, and so the focus, alone when a refresh changes nothing.
-  let shown = "";
-  const paint = (v: ProjectView, followEpoch?: number) => {
+  // paint leaves the DOM, and so the focus, alone when a refresh changes nothing, and while a press is on its way
+  // or a question is open (pressed is the redraw that follows one).
+  let shown = "", view = first.view;
+  const presses = projectPresses({ id, body, get, view: () => view, redraw: async () => {
+    const next = await latest();
+    if (next && "view" in next) paint(next.view, undefined, true);
+  } });
+  const paint = (v: ProjectView, followEpoch?: number, pressed = false) => {
     document.title = tabTitle(v.title);
     if (h1) h1.textContent = v.title;
     if (crumb) crumb.textContent = v.title;
@@ -426,14 +446,28 @@ export async function mountProject(app: HTMLElement, id: string, get: typeof fet
     if (synced.textContent !== words[0]) synced.textContent = words[0];
     if (stale.textContent !== words[1]) stale.textContent = words[1];
     const key = JSON.stringify({ ...v, observedAt: undefined });
-    if (key === shown) return;
+    if (key === shown || (!pressed && presses.holds())) return;
     shown = key;
-    keepPlace(body, () => body.replaceChildren(...projectBody(v)));
+    view = v;
+    presses.clear();
+    const said = presses.said.find((p) => p === document.activeElement);
+    keepPlace(body, () => body.replaceChildren(...projectBody(v, presses, at)));
+    said?.focus({ preventScroll: true }); // the same line, put back: the keyboard goes on from there
+  };
+  // latest is undefined when a read asked for since has answered first: a slow answer never covers a newer one.
+  let asked = 0, answered = 0;
+  const latest = async (): Promise<Read | undefined> => {
+    const mark = ++asked;
+    const next = await read();
+    if (mark < answered) return undefined;
+    answered = mark;
+    return next;
   };
   paint(first.view);
   mountAutoRefresh(tools, async () => {
     const followEpoch = follow.epoch();
-    const next = await read();
+    const next = await latest();
+    if (!next) return true;
     if ("view" in next) {
       notice.textContent = "";
       paint(next.view, followEpoch);
````

- [ ] **Step 4: Write their style**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -437,10 +437,20 @@ with an outlined link that names the act; the list links to the card and never a
 primary act (`ShellOptions.action`) stands in the title row at every width.
 
 ### Project page
-A project reads from top to bottom (`projectBody`, `projects.ts`): the summary line, what needs you, then the
-steps.
+A project reads from top to bottom (`projectBody`, `projects.ts`): the summary line, what needs you, the
+steps, then what is not started.
+- **The summary line** ends with the project's one control (`control`, `project-start.ts`): **Start 7 issues, up
+  to $35.70** until somebody started it, then **Pause project**, then who paused it, when, and **Resume
+  project**. Once it runs, what is spent of the amount stands in the cost's place, with a bar in plain
+  `--primary`: the aurora stays the budget's. On a phone the control has a line of its own.
+- **A button is there only for who may press it.** One muted line under the summary tells the others who can.
+  What costs money says how much on the button, and a Start is blue only while nothing needs the viewer.
+- **After a press** the button says what it does, then one line beside it says what changed, or why not and what
+  to do next. That line takes the focus once the button is gone, so a held key presses nothing unread. The page
+  is not redrawn while a press is on its way. **Stop here** cannot be undone: it asks in place first.
 - **What needs you** is one amber banner per act: the act in words, then the issue and how many wait for it,
-  and the page's blue answer at its end. So **New task** is a plain button here.
+  and the page's blue answer at its end. So **New task** is a plain button here. An amount used up comes first,
+  with **Add $15.30**, then **Stop here** in plain.
 - **The steps** are an `<ol>` with one 28 px mark per step on a 2 px line: a green check once the step is
   finished, a blue disc for the first step with work left (`aria-current="step"`), a plain number after it. The
   mark is decorative; the step's `h2`, set as an eyebrow, says the same.
@@ -448,7 +458,9 @@ steps.
   issues of a step with work left go the same way, under its cards.
 - **Every other issue is a card** (`memberCard`): its number (GitHub) and cost, its title (its task, from
   anywhere on the card), then the line that says where it stands. `data-reason` picks the look. An issue that
-  waits for another has no fill and an hourglass; the clock is for what waits for a person.
+  waits for its turn (`data-held`) has no fill and an hourglass; the clock is for what waits for a person.
+- **Not started** is a group of its own under a line, once the project runs: one button for all of it, and no
+  word on a card that the heading says.
 - The order and every word come from the broker: the page sorts nothing and explains nothing of its own.
 
 ### Options
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -1432,12 +1432,12 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .project-card > :not(.project-ref, .project-card-cost) { grid-column: 1 / -1; }
 .project-card[data-reason="needs_you"] { border-color: var(--warning-border); }
 .project-card[data-reason="running"] { border-color: var(--primary); }
-.project-card:is([data-reason="circle"], [data-reason="hidden"], [data-reason="blocked"]) { background: transparent; }
+.project-card[data-held] { background: transparent; }
 .project-card:has(.task-link):is(:hover, :focus-within) { background: color-mix(in srgb, var(--primary) 6%, var(--card)); }
 .project-card .row-status { align-items: start; font-size: var(--text-small); line-height: var(--leading-small); }
 .project-card .row-status-icon { padding-top: 3px; }
 .project-card[data-reason="needs_you"] .row-status { color: var(--warning-foreground); }
-.project-card:is([data-reason="circle"], [data-reason="hidden"], [data-reason="blocked"]) :is(.row-status, .row-status .row-status-icon) { color: var(--muted-foreground); }
+.project-card[data-held] :is(.row-status, .row-status .row-status-icon) { color: var(--muted-foreground); }
 .project-card-cost { color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); font-variant-numeric: tabular-nums; }
 .project-card-more { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; margin: 6px 0 0; font-size: var(--text-small); line-height: var(--leading-small); }
 .project-card-more .chip-author { margin-left: 0; }
@@ -1460,10 +1460,34 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .project-unread { color: var(--muted-foreground); font-size: var(--text-small); line-height: 28px; }
 .project-footer, .project-empty { margin: 0; padding: 12px 16px 0; color: var(--muted-foreground); font-size: var(--text-small); }
 .project-empty a { color: var(--link); }
+/* What a person decides (project-start.ts): the amount and its bar, one control at the end of the summary line, the
+   amount used up as a need, and the issues no Start covers after the steps. */
+.project-amount { white-space: nowrap; }
+.project-amount .meter-bar { width: 120px; margin-left: 6px; background: color-mix(in srgb, var(--foreground) 14%, transparent); }
+.project-amount .meter-bar::after { background: var(--primary); }
+.project-control { display: inline-flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; margin-left: auto; }
+.project :is(.project-control, .project-need-acts, .project-unstarted) button { min-height: var(--hit); padding: 0 14px; }
+.project button.primary { font-weight: 700; }
+.project-paused { font-weight: 500; overflow-wrap: anywhere; }
+.project-paused time { font: inherit; }
+.project :is(.project-note, .project-start-note) { max-width: 80ch; margin: 0; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); text-wrap: pretty; overflow-wrap: anywhere; }
+.project .project-note { padding: 4px 16px 0; }
+.project-said { margin: 0; }
+.project-said:not(:empty) { padding: 8px 16px 0; font-weight: 500; text-wrap: pretty; }
+.project-said[data-tone="error"] { color: var(--destructive-text); }
+.project-said:focus { outline: none; }
+.project-unstarted > .project-said { padding: 0; }
+.project-need > .project-need-acts { grid-column: 3; grid-row: 1 / span 2; display: flex; flex-wrap: wrap; gap: 8px; margin-left: 8px; }
+.project-need > .project-need-acts:has(.confirm-box) { grid-column: 1 / -1; grid-row: auto; display: grid; justify-items: start; margin: 12px 0 0; }
+.project-unstarted { display: grid; justify-items: start; margin: 0 16px; padding-top: 16px; border-top: 1px solid var(--border); }
+.project-unstarted > h2 { margin: 0; }
+.project-unstarted > h2 ~ :not(:empty) { margin-top: 12px; }
+.project-unstarted > .project-cards { width: 100%; }
 @media (max-width: 640px) {
   .project-need { grid-template-columns: auto minmax(0, 1fr); }
   .project-need .project-need-why { grid-column: 1 / -1; margin-top: 2px; }
-  .project-need > a { grid-column: 1 / -1; grid-row: auto; justify-self: start; margin: 12px 0 0; }
+  .project-need > :is(a, .project-need-acts) { grid-column: 1 / -1; grid-row: auto; justify-self: start; margin: 12px 0 0; }
+  .project-control { flex-basis: 100%; margin: 4px 0 0; }
 }
 @media (max-width: 600px) {
   /* A phone stacks a project's cells under its name, each with its column's word. */
````

- [ ] **Step 5: See them pass, and build the bundle**

`polish`, `one-form`, `surfaces`, `contrast`, `overflow` and `layout` are the guards of the page's style.

```bash
cd web && npx tsc --noEmit && npx vitest run test/project-start.test.ts test/projects.test.ts test/polish.test.ts test/one-form.test.ts test/surfaces.test.ts test/contrast.test.ts test/overflow.test.ts test/layout.test.ts && npm run build && npx vitest run test/assets.test.ts
```

- [ ] **Step 6: Say it in the reader pages**

The pages said that a project starts nothing. The guide and the web UI's page have a ceiling of 1500 words and are close to it, so what the amount means is in the concept page.

````diff
--- a/website/content/docs/concepts/glossary.md
+++ b/website/content/docs/concepts/glossary.md
@@ -33,7 +33,7 @@ Everything that happens in a room is an event in its log, assigned a gapless seq
 | **Oracle class** | Class backed by a deterministic detector (`dead-links`) whose holdout check proves the PR fixed that exact finding |
 | **Held command** | A maintainer's slash command posted before the task reached the phase it applies in: kept in `status.held`, answered, and applied once when the task gets there ([Commands posted early]({{< relref "/docs/concepts/factory.md#commands-posted-early-and-input-that-is-not-acted-on" >}})) |
 | **Split** | Breaking a broad task into bounded parts proposed by the scoper and approved with `/factory split`, **Split** on the plan card, or `maku split accept`. Parts run one at a time, or two at once with `split.parallel: 2` when their declared files do not overlap |
-| **Project** | A GitHub umbrella issue and every issue below it, mirrored as a `Project` object and shown on `/projects` with progress, what needs you, pull requests and cost. It groups tasks and starts none ([Projects]({{< relref "/docs/concepts/projects.md" >}})) |
+| **Project** | A GitHub umbrella issue and every issue below it, mirrored as a `Project` object and shown on `/projects` with progress, what needs you, pull requests and cost. One **Start** on its page runs them all, each in its turn, up to an amount ([Projects]({{< relref "/docs/concepts/projects.md" >}})) |
 | **Kill switch** | `agent-factory-stop` ConfigMap or `factory/stop` on the control issue: pauses intake and revokes active runs |
 | **Narration** | Progress and status comments posted from the factory's outbox onto the issue and pull request |
 | **Needs you** | Items waiting on a viewer: a pending approval, a driver hold, an escalated question, or a human merge |
--- a/website/content/docs/concepts/projects.md
+++ b/website/content/docs/concepts/projects.md
@@ -1,7 +1,7 @@
 ---
 title: "Projects"
 weight: 65
-description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and what it is not."
+description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, what one Start runs and for how much, who may see what, its limits, and what it is not."
 diataxis: explanation
 ---
 
@@ -11,8 +11,9 @@ it is open. Maku mirrors that tree, joins each member to the task that works on
 whole feature on one page, step by step: what is done, what needs you, what waits for what, which
 pull requests are open and what it has cost.
 
-A project groups work. It starts no run, holds no plan and has no budget: a member becomes a task
-only when a maintainer puts the trigger label on that member, as for any other issue.
+A project starts nothing by itself. Someone who may start tasks presses **Start** on its page, for an
+amount. Maku then begins each issue once what it waits for is done, until they are all done or the
+amount is used up. No model decides what comes next.
 
 ## How a project reaches the page
 
@@ -27,8 +28,9 @@ only when a maintainer puts the trigger label on that member, as for any other i
    room knows: the member's status line and whether it waits on the viewer.
 4. The web UI renders the answer on `/projects` and `/projects/<id>`.
 
-Maku never writes to the umbrella. Closing the issue on GitHub closes the project; reopening it
-brings the project back.
+On the umbrella, Maku writes only a comment for each Start and each amount added: who, which issues and
+how much. Closing the issue on GitHub closes the project, and nothing new starts; reopening it brings the
+project back.
 
 ## The order of the steps {#the-order-of-the-steps}
 
@@ -40,22 +42,41 @@ What blocks a member is done once its work is merged, or once its issue is close
 issue closed for another reason still holds what comes after it, and so does a change reverted since.
 An issue in a repository the factory does not serve is done only when it is closed as completed.
 
-The links are for reading. They start nothing and stop nothing: an issue given the trigger label runs
-at once, whatever blocks it. Only the parts of one split or handoff wait for each other.
+A Start follows these links. An issue given the trigger label by hand does not: it runs at once, whatever
+blocks it. Only the parts of one split or handoff then wait for each other.
 
 Each issue that is not finished says where it stands. With a task at work, that is the task's status.
-Otherwise:
+Otherwise it is the first of these that holds:
 
 | The page says | What it means, and what to do |
 |---|---|
-| **Waits for #413 and web#88** | They come first. Nothing to do |
-| **Waits for #413: its change was reverted** | #413 was merged, then undone. Finish it, or remove the link on GitHub |
-| **Waits for #413: it was closed without being done** | #413 was closed as a duplicate, or as not planned. Reopen it, or remove the link |
+| **A project of its own** | The issue is itself an umbrella: its card opens that project |
+| **Its sub-issues do its work** | They are members too. A Start leaves the issue above them out |
+| **Not started** | No Start covers it. An issue added after a Start needs one of its own |
+| **Paused by @sam** | Nothing new starts until the project is resumed |
 | **#12 and #14 wait for each other** | The links make a circle. Remove one |
 | **Waits for an issue Maku can't see** | GitHub counts a blocker it does not show to Maku, or one in a repository the factory does not serve is still open. Open the issue on GitHub to see which |
 | **Waits for an issue you can't see** | It is in a repository your GitHub account cannot read |
-| **A project of its own** | The issue is itself an umbrella: its card opens that project |
-| **Not started** | Nothing holds it back. Give it the trigger label when you want it |
+| **Waits for #413 and web#88** | They come first. Nothing to do |
+| **Waits for #413: its change was reverted** | #413 was merged, then undone. Finish it, or remove the link on GitHub |
+| **Waits for #413: it was closed without being done** | #413 was closed as a duplicate, or as not planned. Reopen it, or remove the link |
+| **$1.20 of $35.70 left** | Too little of the amount for its next run. It goes on once a running task leaves some of its share, or once somebody adds to the amount |
+| **Starts tomorrow: today's 30 tasks are used** | The factory's limit for a day. It starts by itself the next day |
+| **Starting**, **Next in line** | Its task comes within a few minutes, or waits for a free place. Nothing to do |
+
+To start an issue that waits for another without it, press **Start anyway** in its room.
+
+## Start, and the amount {#start-and-amount}
+
+- **A Start covers the issues in the repositories where you may start tasks.** The others wait for
+  someone who may. Each Start brings its own amount: what the workflows of its issues may spend at most.
+- **The amount is a limit, not an estimate.** Retries, reviews and deeper runs count in it, and a running
+  task counts at its full cap until it ends
+  ([a project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}})).
+- **Once it is used up,** running tasks finish and nothing new starts. Whoever may start tasks in the
+  umbrella's repository adds what the waiting issues could still cost, or stops the project there.
+- **When an issue fails, only what comes after it waits.** The rest goes on.
+- **A project never changes how a repository merges.** Every pull request follows its repository's rules.
 
 ## Who sees what
 
@@ -64,7 +85,7 @@ A project follows the rule of the room list: what GitHub lets you read is what m
 | You can read | You see |
 |---|---|
 | The umbrella's repository and a member's repository | The member, with its room, status, pull requests and cost |
-| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost total is withheld, since it would reveal their spend |
+| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost and its amount are withheld, since they would reveal their spend. Whoever may start tasks in the umbrella's repository sees the amount all the same: they decide about it |
 | Not the umbrella's repository | No project: it is absent from the index, its page is `404`, and no room names it |
 
 Progress and "needs you" count only the members you see. A member you cannot read keeps its place in
@@ -97,6 +118,6 @@ listed. When GitHub cannot be read, the page keeps the last answer and says how
 Work can also be filed straight into a project: a handoff that names one has its issues added
 under the umbrella when they are filed
 ([File work into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})).
-Naming a project changes where the issue is listed, never whether or how its task runs.
+They start as any handoff does, and spend nothing of the project's amount.
 
 To make one, see [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
--- a/website/content/docs/status.md
+++ b/website/content/docs/status.md
@@ -159,7 +159,7 @@ One Evidence comment per head stays in sync on the pull request with reviewer ve
 {{< /status-row >}}
 
 {{< status-row title="Projects" state="live" tag="opt-in" >}}
-GitHub umbrella issues mirror into `/projects` with per-viewer access filtering, progress, and cost.
+GitHub umbrella issues mirror into `/projects` with per-viewer access filtering, progress, and cost. One Start runs a project's issues in the order of their links, up to an approved amount.
 {{< status-refs >}}[Projects]({{< relref "/docs/use/repositories/projects.md" >}}){{< /status-refs >}}
 {{< /status-row >}}
 
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -106,9 +106,9 @@ and a no-install entry for Claude Code and OpenCode ([CLI]({{< relref "/docs/use
 
 `/projects` lists the projects you can see, each with its repositories, progress, what needs you
 and how many issues are open; tick **Closed** for those closed in the last 30 days. A project's page
-puts what needs you on top, then its issues step by step: a finished step on one line, then a card
-per issue, which opens its room and says where it stands or what it waits for. **New task** files
-straight into the project. How to make and use one:
+puts what needs you on top, then its issues step by step, a card each, which opens its room and says
+what it waits for. **Start** runs them in order, up to the amount on the button, and **Pause project**
+holds back the rest. **New task** files straight into the project. How to use one:
 [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
 
 ## Routines {#routines}
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -8,12 +8,12 @@ aliases:
   - /docs/concepts/multi-repository/
   - /docs/guide/multi-repository/
   - /docs/multi-repository/
-description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, hand each one to the factory, and follow the whole feature on one page."
+description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, start them all at once up to an amount, and follow the whole feature on one page."
 ---
 
 A project shows one feature on one page: every issue under a GitHub umbrella issue, step by step,
-with the task that works on each. It never starts a run. For what a project is and who may see it,
-read [Projects]({{< relref "/docs/concepts/projects.md" >}}).
+with the task that works on each. One **Start** there runs them in order, up to an amount. For what a
+project is and who may see it, read [Projects]({{< relref "/docs/concepts/projects.md" >}}).
 
 ![Projects. Umbrella issue, labelled maku/project; #413 API; #414 docs; #88 UI; #89 UI tests; Task and room; Project page: progress, needs you, cost; Umbrella issue, labelled maku/project to #413 API: sub-issue; Umbrella issue, labelled maku/project to #414 docs: sub-issue; Umbrella issue, labelled maku/project to #88 UI: sub-issue, other repo, same owner; and 4 more](/images/diagrams/docs-use-repositories-projects-projects.svg)
 
@@ -24,7 +24,7 @@ read [Projects]({{< relref "/docs/concepts/projects.md" >}}).
   ([configuration]({{< relref "/docs/reference/config.md#broker-fields" >}})). The umbrella chart
   sets both from `global.projects.label`. The examples below use the label `maku/project`.
 - You can label issues in a repository the factory serves.
-- The web UI shows **Projects** in its header. If it does not, the feature is off.
+- The web UI shows **Projects** in its header. If not, the feature is off.
 
 ## 1. Label the umbrella issue
 
@@ -34,8 +34,7 @@ Open or pick the issue that describes the feature, and put the project label on
 gh issue edit 412 --repo acme/platform --add-label maku/project
 ```
 
-Within a minute the project appears on `/projects`, with no member yet. A project can exist
-before its first task.
+Within a minute the project appears on `/projects`, with no member yet.
 
 ## 2. Add sub-issues, and their order
 
@@ -52,26 +51,33 @@ with `gh` 2.94 or later:
 gh issue edit 414 --repo acme/platform --add-blocked-by 413
 ```
 
-The links set the steps you read. They hold nothing back: an issue you hand over starts at once.
+The links set the steps you read, and the order in which a Start runs them.
 
-## 3. Hand each sub-issue to the factory
+## 3. Start the project {#start}
 
-Membership starts nothing. Put the trigger label on each sub-issue you want worked on, as you
-would on any issue:
+Membership starts nothing. Open **Projects**, then the project, and press **Start 7 issues, up to
+$35.70**. Each one starts once the issues it waits for are done, and together they cost at most that
+amount. The button covers the repositories where you may start tasks; the page says who can start the
+rest.
+
+Maku comments on the umbrella who started what, then puts the trigger label on each issue. The first
+tasks appear within a few minutes.
+
+To run one issue by itself, put the trigger label on it. It starts at once, whatever blocks it, and
+outside the amount:
 
 ```bash
 gh issue edit 413 --repo acme/platform --add-label factory/ready
 ```
 
-The issue's card now opens its room and shows its status. Do not put the trigger label on the
-umbrella itself: the factory removes it and comments that the sub-issues are the way in.
+Do not put it on the umbrella: the factory removes it there.
 
-## 4. Follow the project
+## 4. Follow it, and decide what comes next
 
-Open **Projects**, then the project ([web UI]({{< relref "/docs/use/interfaces/web-ui.md#projects" >}})):
+On the project's page ([web UI]({{< relref "/docs/use/interfaces/web-ui.md#projects" >}})):
 
-- The first line gives the progress (finished members over those you see) and the cost. What needs
-  you comes next, each with its button.
+- The first line gives the progress (finished members over those you see) and what is spent of the
+  amount, or the cost so far before a Start. What needs you comes next, each with its button.
 - Then the steps: a finished one on one line, the others as cards that open the room and say
   [where each issue stands]({{< relref "/docs/concepts/projects.md#the-order-of-the-steps" >}}).
 - **Last synced** says when the factory last read the project from GitHub, and a line warns you
@@ -79,8 +85,16 @@ Open **Projects**, then the project ([web UI]({{< relref "/docs/use/interfaces/w
 - A line under the steps counts what is not listed: members you cannot read, members in
   repositories the factory does not serve, and members past the first 100.
 
+| You want to | Press |
+|---|---|
+| Hold back what has not started | **Pause project**, then **Resume project**. Running tasks go on |
+| Start the issues added since | **Start** under **Not started**, for an amount of their own |
+| Go on once the amount is used up | **Add $15.30**: what the waiting issues could still cost |
+| End it there | **Stop here**. Running tasks finish, and what was left of the amount is gone |
+
+Except for **Start**, these take the right to start tasks in the umbrella's repository.
+
 In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.
-The room page's breadcrumb starts with the project.
 
 From a terminal or your coding agent:
 
@@ -93,19 +107,17 @@ From a terminal or your coding agent:
 | A project's rooms (or followed rooms) | `maku rooms --project acme/platform#412` · `maku rooms --following` | `rooms_list` with `project` (includes `By @login` and `following`) |
 | What needs you or your team in it | `maku needs --project acme/platform#412` (`--team` adds teammate blockers) | `inbox` with `project` (and `scope: "team"` for teammate blockers) |
 
-`task` also shows who started each task (`By @login`) and the latest three `Team` comments as read-only untrusted context. To post a `Team` comment yourself, use the web UI, Slack or `maku comment <room> "<text>"`: coding agents never post into `Team` or Slack.
-
 ## 5. Close it
 
-Close the umbrella issue on GitHub when the feature is done. The project moves under the
-**Closed** toggle of the index and is kept for 30 days. Removing the project label instead
-removes the project at once; the issues and their tasks are untouched.
+Close the umbrella issue on GitHub when the feature is done. Nothing new starts, and the project moves
+under the **Closed** toggle of the index for 30 days. Removing the project label instead removes the
+project at once, with its Starts: running tasks go on, and those still waiting end.
 
 ## File work into a project {#file-work-into-a-project}
 
-Steps 2 and 3 add an issue that already exists. To have Maku write the issue and put it under
-the umbrella in one go, name the project when you hand the work over. A project is named by its
-id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or by that issue's URL.
+Step 2 adds an issue that already exists. To have Maku write the issue, put it under the
+umbrella and start it in one go, name the project when you hand the work over. A project is named by
+its id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or by that issue's URL.
 
 | From | How |
 |---|---|
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 7: Look at it**

Make a throwaway page with canned answers. Its buttons work: each press leads to the next state. Do not commit it.

`web/preview/start.ts`:

```ts
import { mountProject, type ProjectMember, type ProjectView } from "../src/projects";
import { initTheme } from "../src/theme";

const issue = (number: number, title: string, reason: string, [kind, icon, text]: string[], over: Partial<ProjectMember> = {}): ProjectMember => {
  const repository = over.repository ?? "acme/platform";
  return { repository, issue: number, title, url: `https://github.com/${repository}/issues/${number}`, state: "open",
    needsYou: false, costMicroUSD: 0, reason, status: { kind, icon, text }, ...over };
};
const web = { repository: "acme/web" };
const none = ["not-started", "○", "Not started"];
const waits = (text: string) => ["waiting", "⏳", text];
// later are the last two steps. same is what each of their issues says, in place of what blocks it.
const later = (same?: [reason: string, status: string[]]): ProjectView["steps"] => {
  const at = (text: string): [string, string[]] => same ?? ["blocked", waits(text)];
  return [
    { number: 2, state: "later", members: [issue(414, "Session cookie <b>for tenants</b>", ...at("Waits for #413")), issue(20, "Tenant picker", ...at("Waits for platform#413"), web)] },
    { number: 3, state: "later", members: [issue(415, "Audit events", ...at("Waits for #414 and web#20"))] },
  ];
};
const view = (over: Partial<ProjectView>): ProjectView => ({
  schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412,
  state: "open", observedAt: new Date().toISOString(), progress: { done: 0, total: 5 }, needsYou: 0, restricted: 0, unserved: 0, truncated: 0, mayControl: true,
  steps: [], ...over,
});
const running = issue(413, "OAuth callback", "running", ["running", "●", "Running — implementer, 12 min"], { room: "huwttc64", costMicroUSD: 1_200_000 });
const merged = issue(413, "OAuth callback", "done", ["done", "✓", "Merged in #420"], { room: "huwttc64", costMicroUSD: 19_200_000, state: "closed" });
const added = [issue(416, "A page for the docs", "not_started", none), issue(7, "Rotate the keys", "not_started", none, { repository: "acme/infra" })];
const start = (issues: number[], microUSD: number) => ({ issues: issues.map((n) => ({ repository: n < 100 ? "acme/web" : "acme/platform", issue: n })), amountMicroUSD: microUSD,
  others: [{ repository: "acme/infra", issues: 1 }] });
const amount = { approvedMicroUSD: 20_400_000, spentMicroUSD: 1_200_000, leftMicroUSD: 15_300_000 };

const pages: Record<string, ProjectView> = {
  fresh: view({ start: start([413, 414, 20, 415], 20_400_000), steps: [{ number: 1, state: "now", members: [issue(413, "OAuth callback", "not_started", none), added[1]] }, ...later(["not_started", none])] }),
  going: view({ amount, pending: 3, start: start([416], 5_100_000), notStarted: added, steps: [{ number: 1, state: "now", members: [running] }, ...later()] }),
  paused: view({ amount, pending: 3, paused: { by: "sam", at: new Date().toISOString() }, start: start([416], 5_100_000), notStarted: added,
    steps: [{ number: 1, state: "now", members: [running] }, ...later(["paused", waits("Paused by @sam")])] }),
  short: view({ amount: { approvedMicroUSD: 20_400_000, spentMicroUSD: 19_200_000, leftMicroUSD: 1_200_000, moreMicroUSD: 15_300_000 }, pending: 3, needsYou: 1,
    progress: { done: 1, total: 4 }, steps: [{ number: 1, state: "done", members: [merged] }, ...later(["amount", waits("$1.20 of $20.40 left")])] }),
};
const after: Record<string, string> = { start: "going", add: "going", pause: "paused", resume: "going", stop: "fresh" };
let now = new URLSearchParams(location.search).get("page") ?? "fresh";
const get = (async (url: RequestInfo | URL, init?: RequestInit) => {
  const act = /^\/api\/projects\/\w+\/(\w+)$/.exec(String(url))?.[1];
  if (act && init?.method === "POST") {
    await new Promise((done) => setTimeout(done, 1500));
    now = after[act];
    return new Response("{}");
  }
  return String(url).startsWith("/api/projects/") ? new Response(JSON.stringify(pages[now])) : new Response("{}", { status: 404 });
}) as typeof fetch;
void mountProject(document.getElementById("app")!, "k3f7a2qz", get, initTheme());
```

```bash
cd web
cat > preview/start.html <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/src/app.css">
<body><div id="app"></div><script type="module" src="/preview/start.js"></script></body>
</html>
HTML
npx esbuild preview/start.ts --bundle --format=esm --target=es2022 --outdir=preview
node preview/serve.mjs   # then open http://127.0.0.1:4180/preview/start.html, and ?page=going, paused or short
```

Check in light, in dark and at 390 px:

| Do | Expected |
|---|---|
| Open the page | One blue button: "Start 4 issues, up to $20.40". The line under it says that one more waits for someone who may start tasks in acme/infra |
| Press it, then press it again at once | It says "Starting…" and takes no second press. Then "Started 4 issues, up to $20.40. The first tasks appear within a few minutes." stands under the top line |
| Look at the page now | "$1.20 of $20.40" with a bar, **Pause project**, and a group "Not started" with its own button |
| Press **Pause project** | Each waiting card says "Paused by @sam". The group has no button, and says what you can start once the project is resumed |
| Open `?page=short` and press **Stop here** | It asks first, in place. **Cancel** closes the question and gives the focus back |
| Do all of it with the keyboard alone | The order is the one the eye reads. The focus never gets lost |
| Look at the phone | Every button is 44 px high, and nothing scrolls sideways |

`<b>` must show as text. Then stop the server and remove the three files:

```bash
rm web/preview/start.ts web/preview/start.html web/preview/start.js
```

- [ ] **Step 8: Commit**

```bash
git add web internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): start, pause and stop a project on its page"
```

## Task 5: The gate, the pull request and a trial

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat(projects): start, pause and stop a project on its page`

Description:

> The factory can run a whole project from one Start, but nobody could press it. This adds the buttons.
>
> A project's page now says "Start 7 issues, up to $35.70": how many issues it starts, and the most they may cost together. Each one runs once the issues it waits for are done.
>
> - **While it runs**, the top line says what was spent of the amount. **Pause project** holds back what has not started, and running work goes on.
> - **When the amount is used up**, the page asks first thing: add what the waiting issues could still cost, or stop here.
> - **Issues added later** stand under "Not started", with one button for all of them.
> - **Each issue says why it waits**: "Paused by @sam", "$1.20 of $35.70 left", "Starts tomorrow: today's 30 tasks are used".
> - **You see a button only when you may press it.** A Start covers the repositories where you may start tasks. The page counts the other issues and says who can start them.
> - **An old page never spends another amount.** A press carries what the page showed, and the factory refuses it when the project has changed since.
> - `maku project` and the coding agent's `project` tool say the same and link to the page. They start nothing.
> - Someone who cannot read every issue of a project does not see its amount, unless they may start tasks in the umbrella's repository.
> - Where nobody signs in (`human.mode: local`), the page shows no button yet: a press needs a person's own token.
> - Upgrade the factory to the release with the project routes first, then the broker.

- [ ] **Step 3: Try it on a real project, once it runs**

Ask the owner first: this writes seven issues on GitHub and runs six small tasks, which cost real money. It needs `gh` 2.94 or later and a repository where you may start tasks, here `acme/web`. `maku/project` stands for the factory's `projects.label`.

```bash
gh issue create --repo acme/web --label maku/project --title "Try one Start" --body "A test."
new() { gh issue create --repo acme/web --parent 500 --title "Add docs/trial/$1.md" \
  --body "$(printf 'One line: %s.\n\n## Acceptance check\n\n- `grep -qx %s docs/trial/%s.md` succeeds\n- no other file changes' "$1" "$1" "$1")" "${@:2}"; }
new one
new two --blocked-by 501
new three --blocked-by 501
new four --blocked-by 502,503
new five --blocked-by 504
```

Put the real numbers in place of 500 to 504. Within a minute the page shows five issues in four steps, each "Not started". Then:

| Do | Expected |
|---|---|
| Press **Start 5 issues, up to …** | The page says "Started 5 issues", with the amount. The umbrella issue gets one comment, with your name and the same amount. Within a few minutes each issue has a room. "one" runs, and the others say what they wait for |
| Run `maku project acme/web#500` | It says the same as the page, in the same order |
| Add a sixth issue: `new six` | It stands under "Not started" with its own button. It gets no label |
| Press **Pause project**, then merge the pull request of "one" | "two" and "three" say "Paused by", with your name. Nothing starts |
| Press **Resume project** | "two" and "three" run side by side |
| Merge what follows | "four" starts once both are merged, then "five" |
| Look at the amount | What was spent is the sum of the five rooms. Nothing was asked of you but the merges |
| Press **Start 1 issue, up to …** for "six" | It runs, and its amount is added to the project's |

Then delete `docs/trial/`, and close the umbrella issue.

## Where the later phases plug in

| Phase | Where |
|---|---|
| 3: releases, the handover | A card that waits for a release takes one more reason in `HELD` (`web/src/projects.ts`): the hourglass and the style follow. Its words come from `standing` (`internal/projectview/steps.go`), like every other wait. A release that needs the viewer goes in the list of `projectBody`, after the amount |
| 4: one handoff for several repositories | `mayStartTasks` says whether the viewer may start tasks in a repository, for the approval page too. That page starts through the handoff and not through these routes, because its project does not exist yet. Once it does, it is this page, already started |

## Deviations and choices

**What the page shows**

- Before a Start, an issue says "Not started" and not what blocks it, as in the spec's table. Its step says what comes before it.
- "Starting" is a word of its own. From the press to the task it takes a minute or two, and "Next in line" would promise a place that the issue does not wait for.
- "$1.20 of $35.70 left" goes on with "until running work ends" while a running task may still give some of it back. The page asks for more only once none can.
- An issue with sub-issues says "Its sub-issues do its work", because a Start leaves it out.
- Once a project runs, the top line says what its Starts have spent. A task that someone started by hand is not in it: its cost is on its card.
- An added issue that nothing blocks goes into step 1 once it is started, and that step is then the current one again. The steps follow the links, not the calendar.
- **Stop here** is offered only once the amount is used up, as in the spec. To hold a project back before that, pause it.
- The bar is plain blue. `web/DESIGN.md` keeps the gradient for a budget.
- The list of projects has no button. It counts an amount used up among what needs you.

**A press**

- The buttons work in the web page only. They spend money, and a script or a coding agent holds the same token as its person.
- The page reads the project again after every press, instead of trusting the answer. A refusal shows the project as it is now, with the reason beside the button.
- Only **Stop here** asks first. The others can be undone, or say their amount on the button.

**Who may press**

- The broker and the factory each keep GitHub's answer for a while. Somebody who just lost their rights may still see a button: the factory refuses the press.
- While the factory does not answer, the page goes by GitHub's write access alone.

**Known limits**

- In local mode (`human.mode: local`) nobody has a token of their own, so the page shows no button. It would need factory routes that take the broker's token for the one local user.
- Rooms do not link to the project's pause. They say that it is paused, and the page is one click away through the breadcrumb.
- A project whose umbrella you cannot read does not exist for you, as today, also when you may start tasks in one of its repositories.
