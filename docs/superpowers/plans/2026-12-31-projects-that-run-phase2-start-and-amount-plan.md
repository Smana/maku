# Start and the Amount in the Factory Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Once a project is started, its issues run in the order of their links, each in its own repository, until all are done or the amount approved is used up.

**This is the first of phase 2's two plans.** After it, the factory can run a started project, through its API. The buttons, the amount on the page, `maku project` and the coding agent's tool come with the second one, [Start and the amount on the page](2026-12-31-projects-that-run-phase2-on-the-page-plan.md).

**Architecture:** The `Project` object keeps a record: who pressed Start, when, for which issues and with how much, and who paused. Only the factory's API writes it, for a person who sends their own token. Each minute the project poller takes it to GitHub: one comment on the umbrella issue, then the start label on each issue. Intake makes a waiting task from each label that the record covers. In the reconciler, one function says whether such a task may start, and another how much it may cost. All the rules over the record are in one pure package, `internal/projectstart`. The second plan reads the same package, so the page will say what the factory does.

**Tech Stack:** Go, controller-runtime with two CRDs, GitHub's REST and GraphQL APIs as a GitHub App, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 2: "When an issue starts", "The amount", and the rules in "The page" about the pause and the issues added later. Decisions PJ1, PJ2, PJ5, PJ6, PJ9, PJ10, PJ13, PJ14 and PJ15. It comes after the seven plans of [workflow fixes and settings](../specs/2026-12-31-workflow-fixes-and-settings-design.md) and after [phase 1](2026-12-31-projects-that-run-phase1-page-by-step-plan.md).

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes and phase 1 of the projects applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- Only the record proves that somebody pressed Start, and only the factory writes it. A label, a comment or an issue's text never proves it.
- Every write of a `Project`'s status goes through `project.Change`. The poller and the API write the same object, and neither may lose what the other wrote.
- Money is counted in millionths of a dollar. A task that runs counts at its full cap until it ends.
- A project never changes how a repository merges (PJ14). Nothing here touches the merge gate.
- A read that fails starts nothing and refuses nothing. The next pass asks again.
- A room, the comments on an issue and the room's Slack thread never name an issue of another repository. The project's page and its card in Slack do, to whoever may read it.
- Logs hold ids, never a title or a body.
- No new setting, no new table, and no new permission in the cluster or on GitHub.
- Upgrade the CRDs first, then the broker, then the factory. An older CRD drops the record without a word, and an older broker refuses the new facts of a waiting task.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Web commands need `web/node_modules`: run `npm ci --no-audit --no-fund` in `web/` once.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - In the room: `Waiting — its project is paused`, `Waiting — its project's amount is used up`, `Waiting — today's tasks are used`, `Stopped — its project was stopped`, `Escalated — its issue was edited`
  - "Waits for an issue in another repository", "Waits for an issue Maku can't see", "Waits for #14, which waits for it too"
  - On the umbrella issue, where "The project page" is a link: "@sam started #413 and #414, with up to $15.00. Each one runs once everything it waits for is done. The project page says what that is.", "@sam added $15.00 to this project's amount. The project page says what is left."
  - "Maku did not step it up because too little is left of its project's amount."
  - "Run it with its new text?"

## From one press to the last issue

```mermaid
flowchart LR
  press["Someone presses Start<br/>(the button: second plan)"] -->|"task 7"| record["The record, in the Project"]
  record -->|"task 3, each minute"| github["GitHub: one comment, then the labels"]
  github -->|"task 3, intake"| waits["One waiting task for each issue"]
  waits --> gate{"May it start?"}
  gate -->|"tasks 4, 5 and 6: not yet"| why["Its room says why"]
  why --> gate
  gate -->|yes| run["It runs, within what is left of the amount"]
  run -->|"done, so the next ones may start"| gate
```

Pause, Stop here and an added amount are written to the same record. The gate reads the record live, so a press counts at the task's next look (`poll.tasks`).

## When an issue starts

These are the rows of the spec's table, as the factory checks them. The first one that does not hold is what the room says. The last column is the code that the second plan's page gets for it.

| The factory checks | What the task keeps | In the room | The page's code |
|---|---|---|---|
| A Start in the record speaks for it | It ends, `project_stopped` | `Stopped — its project was stopped` | `not_started` |
| The project is not paused, and its umbrella issue is open | `waiting_project_paused` | `Waiting — its project is paused` | `paused` |
| Its links make no circle | `waiting_dependency`, `circle` | "Waits for #14, which waits for it too" | `circle` |
| Maku sees every blocker | `waiting_dependency`, `hidden` | "Waits for an issue Maku can't see" | `hidden` |
| Every blocker is done | `waiting_dependency`, `open` or `reverted` | "Waits for #12" | `blocked` |
| No blocker was dropped | It asks, `dependency_dropped` | `Escalated — #12 was dropped` | `needs_you` |
| The amount left covers its next run | `waiting_project_amount` | `Waiting — its project's amount is used up` | `amount` |
| Today's tasks are not used up | `waiting_task_limit` | `Waiting — today's tasks are used` | `tomorrow` |
| A place is free | It is `Queued` | "Queued" | `next` |
| Its issue was not edited since the Start, or only by someone who may start tasks there | It asks, `issue_edited` | `Escalated — its issue was edited` | `needs_you` |
| The day's budget in dollars is not spent | `waiting_daily_budget` | "Queued" | `tomorrow` |

A maintainer may start a task anyway from the row about circles to the one about a dropped blocker. It then skips every issue it waits for. A pause and a missing amount still hold it.

## File map

| File | Responsible for |
|---|---|
| `api/factory/v1alpha1/project_types.go` | The record in `Project.status`, and what the project's tasks cost and hold |
| `api/factory/v1alpha1/task_types.go`, `task_phases.go` | Which Start began a task, what such a task waits for, and the day it counts on |
| `internal/projectstart/projectstart.go` (new) | Every rule over the record: what a Start covers and costs, what is left, what an issue waits for first. Pure |
| `internal/projectwire/reason.go` | Four more reasons for the page: paused, amount, tomorrow, next |
| `internal/factory/project/record.go` (new) | `Change`, the one way to write a `Project`'s status; the ceiling of an issue |
| `internal/factory/project/poller.go`, `status.go`, `join.go`, `tree.go`, `doc.go` | The mirror keeps the record, and says which Start began each task |
| `internal/factory/project/blockers.go` | What became of a blocker in another repository |
| `internal/factory/project/starts.go` (new) | Taking a Start to GitHub: the comment, then the labels |
| `internal/factory/narrate/projects.go` (new) | The words of that comment |
| `internal/factory/dependency/dependency.go` (new) | Whether the work on an issue is done: one rule, for a waiting task and for a project |
| `internal/factory/intake/projects.go`, `issues.go` | The factory's own label begins a task when the record covers the issue; an issue edited before its task |
| `internal/app/factory.go`, `factory_projects.go` | The issue poller can read the projects, and the project poller knows when the factory is stopped |
| `internal/factory/reconciler/projects.go` (new) | `awaitStart`: whether a project's task may start |
| `internal/factory/reconciler/depends.go`, `split.go` | The issues a task comes after, from its text and from the project's links |
| `internal/factory/reconciler/edited.go` (new) | An issue edited since its Start |
| `internal/factory/reconciler/amount.go` (new) | A task's part of the amount, and today's limit |
| `internal/factory/reconciler/reconciler.go`, `stepup.go`, `implement.go`, `ask.go` | Where those are asked; a step-up and a resume within the amount |
| `internal/factory/triage/triage.go` | A budget cut to what the project has left |
| `internal/factory/forge/forge.go`, `github.go` | Who last edited an issue's text and its title |
| `internal/factory/api/project_acts.go` (new), `projects.go`, `server.go` | Start, add, pause, resume and stop |
| `internal/factory/api/answers.go` | A question answered on the page keeps the task in its project |
| `internal/envelope`, `internal/summary`, `internal/factory/reasons`, `internal/factory/narrate/narrate.go`, `internal/webhook`, `internal/chat/slack`, `internal/humanapi`, `web/src` | The words of each wait, in the room, on the issue, in Slack and in the lists |
| `AGENTS.md`, `website/content/docs/` | The package maps, and the reader pages, each in the task that changes what they describe |

## Task 1: The record of a project's Starts

A Start is a fact that GitHub does not know, so it lives in the `Project`'s status, beside the mirror of GitHub. Every rule over it is a pure function of the `Project` and its tasks. The factory that starts the work, and the page that will explain it, then read the same rule.

**Files:**
- Create: `internal/projectstart/projectstart.go`, `internal/factory/project/record.go`
- Modify: `api/factory/v1alpha1/project_types.go`, `api/factory/v1alpha1/task_types.go`, `api/factory/v1alpha1/task_phases.go`, `internal/projectwire/reason.go`, `internal/factory/project/doc.go`, `internal/factory/project/join.go`, `internal/factory/project/poller.go`, `internal/factory/project/status.go`, `internal/factory/project/tree.go`, `AGENTS.md`, `website/content/docs/reference/components.md`, `website/content/docs/reference/project-crd.md`, `website/content/docs/reference/task-crd.md`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_projects.yaml`, `config/crd/maku.ogenki.io_tasks.yaml` and the copies of both in `charts/agent-factory-crds/files/`
- Test: `internal/projectstart/projectstart_test.go` (new), `internal/factory/project/record_test.go` (new), `internal/factory/project/tree_test.go`, `api/factory/v1alpha1/project_crd_test.go`, `api/factory/v1alpha1/task_crd_test.go`, `internal/factory/reconciler/split_envtest_test.go`

**Interfaces:**
- Consumes, from phase 1: `ProjectMember.{Work,BlockedBy,HiddenBlockers}`, `projectorder.Place`, and the reason codes of `internal/projectwire`
- Produces, in `v1alpha1`:
  - `ProjectStatus` gains `Record *ProjectRecord`, `SpentMicroUSD int64` and `HeldMicroUSD int64`
  - `type ProjectRecord struct{ Starts []ProjectStart; Paused *ProjectAct }`, `type ProjectAct struct{ By string; At metav1.Time }`
  - `type ProjectStart struct{ By string; At metav1.Time; AmountMicroUSD int64; Issues []ProjectStartIssue; Said bool; Stopped *ProjectAct }`. One that names no issue only adds its amount
  - `type ProjectStartIssue struct{ Repository string; Issue int32; LabelledAt *metav1.Time }`
  - `ProjectMember` gains `Parent bool` and `CeilingMicroUSD int64`; `ProjectTask` gains `Reason string` and `Start *metav1.Time`
  - `TaskSpec.Project *TaskProject`, fixed at creation, with `type TaskProject struct{ Name string; Start metav1.Time }`, and the label `LabelProject = "agents.ogenki.io/project"`
  - The reasons `WaitingProjectPaused`, `WaitingProjectAmount`, `WaitingTaskLimit` and `WaitingDailyBudget`
- Produces, in `internal/projectstart`:
  - `Begin(p *v1alpha1.Project, by string, now time.Time, issues []v1alpha1.ProjectStartIssue, microUSD int64) *v1alpha1.ProjectStart`
  - `Pause(p *v1alpha1.Project, by string, now time.Time)`, `Resume(p *v1alpha1.Project)`, `Stop(p *v1alpha1.Project, by string, now time.Time)`, `Paused(p *v1alpha1.Project) bool`
  - `Covering(rec *v1alpha1.ProjectRecord, repository string, issue int32) *v1alpha1.ProjectStart`, `Startable(p *v1alpha1.Project, i int) bool`, `StartOf(p *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.ProjectStart`
  - `Next(p *v1alpha1.Project, may func(repository string) bool) (issues []v1alpha1.ProjectStartIssue, microUSD int64, others int)`: what one more Start would cover and cost
  - `Why(p *v1alpha1.Project, i int, at projectorder.Place) string`: the first row of the table above that does not hold
  - `Approved(rec *v1alpha1.ProjectRecord) int64`, `Left(rec *v1alpha1.ProjectRecord, held int64) int64`, `Hold(t *v1alpha1.Task) int64`, `Totals(p *v1alpha1.Project, tasks []v1alpha1.Task) (spent, held int64)`, `Share(p *v1alpha1.Project, tasks []v1alpha1.Task, t *v1alpha1.Task) int64`, `Short(p *v1alpha1.Project) (more int64, short bool)`
  - Only tests call `Why` and `Short` in this plan: the second plan's page reads them
- Produces, in `internal/factory/project`: `Change(ctx context.Context, c client.Client, pr *v1alpha1.Project, change func(*v1alpha1.Project) error) error`
- Produces, in `internal/projectwire`: `ReasonPaused = "paused"`, `ReasonAmount = "amount"`, `ReasonTomorrow = "tomorrow"`, `ReasonNext = "next"`

- [ ] **Step 1: Write the failing tests**

`TestAPassAndAStartLoseNothingOfEachOther` writes a Start between the poller's read and its write, and the other way round.

````diff
--- a/api/factory/v1alpha1/project_crd_test.go
+++ b/api/factory/v1alpha1/project_crd_test.go
@@ -6,5 +6,8 @@ import (
 	"strings"
 	"testing"
+	"time"
 
+	apiequality "k8s.io/apimachinery/pkg/api/equality"
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
 	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
 	"k8s.io/apimachinery/pkg/runtime"
@@ -58,9 +61,11 @@ func TestProjectCRDBoundsEveryStringAndList(t *testing.T) {
 	members := status.Properties["members"]
 	member := members.Items.Schema.Properties
+	starts := status.Properties["record"].Properties["starts"]
 	for name, got := range map[string]*int64{
 		"members": members.MaxItems, "members[].tasks": member["tasks"].MaxItems, "members[].pullRequests": member["pullRequests"].MaxItems,
-		"members[].blockedBy": member["blockedBy"].MaxItems,
+		"members[].blockedBy": member["blockedBy"].MaxItems, "record.starts": starts.MaxItems, "record.starts[].issues": starts.Items.Schema.Properties["issues"].MaxItems,
 	} {
-		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5, "members[].blockedBy": 50}[name]
+		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5, "members[].blockedBy": 50,
+			"record.starts": 100, "record.starts[].issues": 100}[name]
 		if got == nil || *got != want {
 			t.Errorf("status.%s maxItems = %v, want %d", name, got, want)
@@ -125,4 +130,28 @@ func TestProjectAdmission(t *testing.T) {
 		}
 	})
+	// A Start's time names it on the tasks it began, so it must come back as it was written.
+	t.Run("a Start is read back as it was written", func(t *testing.T) {
+		at := metav1.NewTime(time.Date(2027, 4, 1, 9, 0, 7, 0, time.UTC))
+		typed := func(u *unstructured.Unstructured) Project {
+			var p Project
+			if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &p); err != nil {
+				t.Fatal(err)
+			}
+			return p
+		}
+		p := typed(get())
+		p.Status.Record = &ProjectRecord{Starts: []ProjectStart{{By: "sam", At: at, AmountMicroUSD: 35_700_000,
+			Issues: []ProjectStartIssue{{Repository: "acme/web", Issue: 7, LabelledAt: &at}}}}}
+		raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&p)
+		if err != nil {
+			t.Fatal(err)
+		}
+		if err := a.c.Status().Update(ctx, &unstructured.Unstructured{Object: raw}); err != nil {
+			t.Fatal(err)
+		}
+		if got := typed(get()).Status.Record; !apiequality.Semantic.DeepEqual(got, p.Status.Record) {
+			t.Fatalf("record = %+v, want %+v", got, p.Status.Record)
+		}
+	})
 	t.Run("the status keeps at most 100 members", func(t *testing.T) {
 		row := func(n int) any {
--- a/api/factory/v1alpha1/task_crd_test.go
+++ b/api/factory/v1alpha1/task_crd_test.go
@@ -36,4 +36,5 @@ func TestTaskCRDCarriesTheDesignRules(t *testing.T) {
 		"- Split",
 		"spec.parent is fixed at creation",
+		"spec.project is fixed at creation",
 		"spec.scope never changes once set",
 		"spec.intake is fixed at creation",
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/record_test.go
@@ -0,0 +1,212 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"context"
+	"errors"
+	"testing"
+	"time"
+
+	apierrors "k8s.io/apimachinery/pkg/api/errors"
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"k8s.io/apimachinery/pkg/runtime/schema"
+	"sigs.k8s.io/controller-runtime/pkg/client"
+	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+const usd = int64(1e6)
+
+// begin is the Start a person pressed for ns of repo at t0, as the factory's API writes it.
+func (r *rig) begin(by, repo string, umbrella int, microUSD int64, ns ...int32) v1alpha1.ProjectStart {
+	r.t.Helper()
+	var issues []v1alpha1.ProjectStartIssue
+	for _, n := range ns {
+		issues = append(issues, v1alpha1.ProjectStartIssue{Repository: repo, Issue: n})
+	}
+	p := r.must(repo, umbrella)
+	var start v1alpha1.ProjectStart
+	if err := Change(r.t.Context(), r.c, p, func(p *v1alpha1.Project) error {
+		start = *projectstart.Begin(p, by, r.now, issues, microUSD)
+		return nil
+	}); err != nil {
+		r.t.Fatal(err)
+	}
+	return start
+}
+
+// began is a task that start began.
+func began(project string, start v1alpha1.ProjectStart, capMicroUSD int64) func(*v1alpha1.Task) {
+	return func(t *v1alpha1.Task) {
+		t.Spec.Project = &v1alpha1.TaskProject{Name: project, Start: start.At}
+		t.Spec.Budget.TaskMicroUSD = capMicroUSD
+	}
+}
+
+// Only the record proves a Start: a pass that mirrors GitHub never loses it, whatever else it changes.
+func TestPollKeepsTheRecord(t *testing.T) {
+	r := sso(t)
+	r.poll()
+	r.begin("sam", "acme/platform", 412, 10*usd, 413)
+	want := r.must("acme/platform", 412)
+
+	r.after(time.Minute)
+	if got := r.must("acme/platform", 412); got.ResourceVersion != want.ResourceVersion {
+		t.Fatal("a record alone is no change of the mirror, yet the next pass wrote the project")
+	}
+	renamed := sub("acme/platform", 413, 0)
+	renamed.Title = "Add the claim to the token"
+	r.gh["acme/platform"].SetSubIssues(412, renamed)
+	r.after(time.Minute)
+	got := r.must("acme/platform", 412)
+	if got.Status.Members[0].Title != "Add the claim to the token" || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
+		t.Fatalf("after a change on GitHub: %+v, record %+v", got.Status.Members, got.Status.Record)
+	}
+
+	r.gh["acme/platform"].SetLabeled(projectLabel)
+	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: r.now})
+	r.after(time.Minute)
+	if got := r.must("acme/platform", 412); got.Status.State != v1alpha1.ProjectClosed || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
+		t.Fatalf("once its umbrella closed: %s, record %+v", got.Status.State, got.Status.Record)
+	}
+}
+
+// Someone presses Start while a pass reads GitHub: the pass writes its mirror beside the new record.
+func TestAPassAndAStartLoseNothingOfEachOther(t *testing.T) {
+	r := sso(t)
+	r.poll()
+	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0))
+	forges, pressed := r.p.Forges, false
+	r.p.Forges = func(repo string) (Forge, bool) {
+		if !pressed {
+			pressed = true
+			r.begin("sam", "acme/platform", 412, 5*usd, 413)
+		}
+		return forges(repo)
+	}
+	r.after(time.Minute)
+	got := r.must("acme/platform", 412)
+	if len(got.Status.Members) != 2 || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
+		t.Fatalf("members %v, record %+v", issues(got.Status.Members), got.Status.Record)
+	}
+	if r.m.results[resultError] != 0 {
+		t.Fatalf("the pass failed: %+v", r.m.results)
+	}
+}
+
+// Change writes what it was asked for over whatever was written meanwhile, and gives up in the end.
+func TestChange(t *testing.T) {
+	r := sso(t)
+	r.poll()
+	stale := r.must("acme/platform", 412)
+	r.begin("ana", "acme/platform", 412, 5*usd, 413)
+	pause := func(p *v1alpha1.Project) error { projectstart.Pause(p, "sam", r.now); return nil }
+	if err := Change(t.Context(), r.c, stale, pause); err != nil {
+		t.Fatal(err)
+	}
+	if got := r.must("acme/platform", 412).Status.Record; got.Paused == nil || len(got.Starts) != 1 {
+		t.Fatalf("record = %+v", got)
+	}
+
+	before := r.must("acme/platform", 412)
+	if err := Change(t.Context(), r.c, before.DeepCopy(), pause); err != nil {
+		t.Fatal(err)
+	}
+	refused := errors.New("refused")
+	if err := Change(t.Context(), r.c, before.DeepCopy(), func(p *v1alpha1.Project) error { p.Status.Record = nil; return refused }); !errors.Is(err, refused) {
+		t.Fatalf("err = %v", err)
+	}
+	if got := r.must("acme/platform", 412); got.ResourceVersion != before.ResourceVersion {
+		t.Fatal("a change that changes nothing, or that is refused, wrote the project")
+	}
+
+	writes := 0
+	busy := interceptor.NewClient(r.c.(client.WithWatch), interceptor.Funcs{
+		SubResourceUpdate: func(context.Context, client.Client, string, client.Object, ...client.SubResourceUpdateOption) error {
+			writes++
+			return apierrors.NewConflict(schema.GroupResource{Resource: "projects"}, before.Name, errors.New("modified"))
+		}})
+	if err := Change(t.Context(), busy, before.DeepCopy(), func(p *v1alpha1.Project) error { projectstart.Resume(p); return nil }); !apierrors.IsConflict(err) || writes != changeTries {
+		t.Fatalf("after %d writes: %v", writes, err)
+	}
+}
+
+// What the tasks of a project's Starts cost and hold of its amount, and what each issue may spend.
+func TestPollCountsTheAmount(t *testing.T) {
+	r := sso(t)
+	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel},
+		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}, "frontier": {TaskUSD: 15}},
+		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}, "thorough": {Budget: "frontier"}},
+		Repositories:    []config.Repository{{Name: "acme/platform"}, {Name: "acme/web", Workflow: config.RepositoryWorkflow{Default: "thorough"}}}}
+	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0, "Workflow:thorough"),
+		sub("acme/platform", 415, 0, "workflow:unknown"), sub("acme/web", 7, 0))
+	r.poll()
+	p := r.must("acme/platform", 412)
+	got := map[int32]int64{}
+	for _, m := range p.Status.Members {
+		got[m.Issue] = m.CeilingMicroUSD / usd
+	}
+	if got[413] != 5 || got[414] != 15 || got[415] != 5 || got[7] != 15 {
+		t.Fatalf("ceilings in dollars = %v: its label's workflow, else its repository's", got)
+	}
+	if p.Status.SpentMicroUSD != 0 || p.Status.HeldMicroUSD != 0 {
+		t.Fatalf("a project nobody started holds %d", p.Status.HeldMicroUSD)
+	}
+
+	start := r.begin("sam", "acme/platform", 412, 20*usd, 413, 414)
+	runs := task("aaaaaaa2", "acme/platform", 413, 1, cost(1*usd), began(p.Name, start, 5*usd))
+	runs.Spec.Budget.Tier = "frontier"                       // it stepped up
+	alone := task("aaaaaaa3", "acme/web", 7, 1, cost(4*usd)) // someone labelled it by hand
+	for _, tk := range []*v1alpha1.Task{&runs, &alone} {
+		if err := r.c.Create(t.Context(), tk); err != nil {
+			t.Fatal(err)
+		}
+	}
+	r.after(time.Minute)
+	st := r.must("acme/platform", 412).Status
+	if st.SpentMicroUSD != 1*usd || st.HeldMicroUSD != 5*usd {
+		t.Fatalf("spent %d, held %d: a running task counts at its cap, one started by hand does not count", st.SpentMicroUSD, st.HeldMicroUSD)
+	}
+	if got := st.Members[0].CeilingMicroUSD; got != 15*usd {
+		t.Fatalf("its task stepped up and may cost %d, want what its new workflow allows", got)
+	}
+	if row := st.Members[0].Tasks[0]; !row.Start.Equal(&start.At) {
+		t.Fatalf("the task's Start = %v", row.Start)
+	}
+	if row := st.Members[3].Tasks[0]; row.Start != nil {
+		t.Fatalf("a task started by hand has the Start %v", row.Start)
+	}
+}
+
+// heldFor is a task that waits before its first run, for reason.
+func heldFor(reason string) func(*v1alpha1.Task) {
+	return func(t *v1alpha1.Task) { t.Status.Reason = reason }
+}
+
+func TestJoinSaysWhatATaskWaitsFor(t *testing.T) {
+	at := metav1.NewTime(t0)
+	start := func(t *v1alpha1.Task) { t.Spec.Project = &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: at} }
+	for name, tc := range map[string]struct {
+		task v1alpha1.Task
+		want v1alpha1.ProjectTask
+	}{
+		"an issue":   {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseTriaged), waits(412), heldFor("waiting_dependency")), v1alpha1.ProjectTask{Waiting: true, Reason: "waiting_dependency"}},
+		"the amount": {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseTriaged), heldFor(v1alpha1.WaitingProjectAmount)), v1alpha1.ProjectTask{Waiting: true, Reason: v1alpha1.WaitingProjectAmount}},
+		"a place":    {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseQueued), heldFor("waiting_run_slot")), v1alpha1.ProjectTask{Reason: "waiting_run_slot"}},
+		"nothing":    {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseImplementing)), v1alpha1.ProjectTask{}},
+		"a person":   {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseEscalated), heldFor("budget-task")), v1alpha1.ProjectTask{}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			tc.want.Name, tc.want.Start = "aaaaaaa2", &at
+			got := join([]v1alpha1.ProjectMember{member("acme/platform", 413)}, []v1alpha1.Task{tc.task}, nil, nil)[0].Tasks[0]
+			if got.Name != tc.want.Name || got.Waiting != tc.want.Waiting || got.Reason != tc.want.Reason || !got.Start.Equal(tc.want.Start) {
+				t.Fatalf("row = %+v, want %+v", got, tc.want)
+			}
+		})
+	}
+}
--- a/internal/factory/project/tree_test.go
+++ b/internal/factory/project/tree_test.go
@@ -88,4 +88,25 @@ func TestWalkIsBreadthFirstAcrossRepositories(t *testing.T) {
 }
 
+// An issue with sub-issues of its own does no work itself, whether GitHub counts them or only lists them.
+func TestWalkSaysWhichMembersAreParents(t *testing.T) {
+	f := newForest()
+	f.add("acme/platform", 412, sub("acme/platform", 413, 1), sub("acme/platform", 414, -1), sub("acme/platform", 415, -1), sub("acme/platform", 416, 2, projectLabel))
+	f.add("acme/platform", 413, sub("acme/platform", 420, 0))
+	f.add("acme/platform", 414, sub("acme/platform", 421, 0))
+	got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
+	if err != nil {
+		t.Fatal(err)
+	}
+	var parents []int32
+	for _, m := range got.members {
+		if m.Parent {
+			parents = append(parents, m.Issue)
+		}
+	}
+	if fmt.Sprint(parents) != "[413 414]" {
+		t.Fatalf("parents = %v, want 413 and 414: 415 has none, and 416 is a project", parents)
+	}
+}
+
 func TestWalkStops(t *testing.T) {
 	t.Run("at a member that is itself a project", func(t *testing.T) {
--- a/internal/factory/reconciler/split_envtest_test.go
+++ b/internal/factory/reconciler/split_envtest_test.go
@@ -8,4 +8,5 @@ import (
 	"strings"
 	"testing"
+	"time"
 
 	corev1 "k8s.io/api/core/v1"
@@ -18,5 +19,6 @@ import (
 
 // Splitter design SL5: the API server holds a child's parent fixed from creation and its scope fixed
-// once set. Installing the CRD here proves the new rules' CEL cost is within the API server's budget.
+// once set, and the project's Start that began a task fixed from creation too. Installing the CRD here
+// proves the new rules' CEL cost is within the API server's budget.
 func TestEnvtestAChildsParentAndScopeAreFixed(t *testing.T) {
 	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
@@ -41,4 +43,5 @@ func TestEnvtestAChildsParentAndScopeAreFixed(t *testing.T) {
 		tk.CreationTimestamp = metav1.Time{}
 		tk.Spec.Parent = &p
+		tk.Spec.Project = &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: metav1.NewTime(now)}
 		return tk
 	}
@@ -64,4 +67,7 @@ func TestEnvtestAChildsParentAndScopeAreFixed(t *testing.T) {
 		"the parent changed": {func(t *v1alpha1.Task) { t.Spec.Parent.Index = 2 }, "spec.parent is fixed at creation"},
 		"the parent removed": {func(t *v1alpha1.Task) { t.Spec.Parent = nil }, "spec.parent is fixed at creation"},
+		"another Start": {func(t *v1alpha1.Task) { t.Spec.Project.Start = metav1.NewTime(now.Add(time.Second)) },
+			"spec.project is fixed at creation"},
+		"the project removed": {func(t *v1alpha1.Task) { t.Spec.Project = nil }, "spec.project is fixed at creation"},
 	} {
 		var cur v1alpha1.Task
@@ -83,3 +89,7 @@ func TestEnvtestAChildsParentAndScopeAreFixed(t *testing.T) {
 		t.Errorf("a parent added later: %v", err)
 	}
+	plain.Spec.Parent, plain.Spec.Project = nil, &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: metav1.NewTime(now)}
+	if err := c.Update(ctx, plain); err == nil || !strings.Contains(err.Error(), "spec.project is fixed at creation") {
+		t.Errorf("a project added later: %v", err)
+	}
 }
new file mode 100644
--- /dev/null
+++ b/internal/projectstart/projectstart_test.go
@@ -0,0 +1,421 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectstart
+
+import (
+	"fmt"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+const (
+	home = "acme/platform"
+	usd  = int64(1e6)
+)
+
+var t0 = time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC)
+
+// at is m minutes after t0.
+func at(m int) *metav1.Time {
+	t := metav1.NewTime(t0.Add(time.Duration(m) * time.Minute))
+	return &t
+}
+
+// member is an open issue whose task may spend $5.
+func member(n int32, tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember {
+	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, CeilingMicroUSD: 5 * usd, Tasks: tasks}
+}
+
+// seen is a project of members, mirrored an hour after t0.
+func seen(members ...v1alpha1.ProjectMember) *v1alpha1.Project {
+	return &v1alpha1.Project{Status: v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen, ObservedAt: at(60), Members: members}}
+}
+
+func issues(ns ...int32) []v1alpha1.ProjectStartIssue {
+	out := make([]v1alpha1.ProjectStartIssue, 0, len(ns))
+	for _, n := range ns {
+		out = append(out, v1alpha1.ProjectStartIssue{Repository: home, Issue: n})
+	}
+	return out
+}
+
+// labelled notes that every issue of p's Starts got its label at m.
+func labelled(p *v1alpha1.Project, m int) {
+	for i := range p.Status.Record.Starts {
+		for j := range p.Status.Record.Starts[i].Issues {
+			p.Status.Record.Starts[i].Issues[j].LabelledAt = at(m)
+		}
+	}
+}
+
+// said is p's record in one line: "sam 1,2 $10; ana 3 $5 stopped by sam".
+func said(p *v1alpha1.Project) string {
+	if p.Status.Record == nil {
+		return ""
+	}
+	var out []string
+	for _, s := range p.Status.Record.Starts {
+		var ns []string
+		for _, is := range s.Issues {
+			ns = append(ns, fmt.Sprint(is.Issue))
+		}
+		line := strings.Join(slices.DeleteFunc([]string{s.By, strings.Join(ns, ","), fmt.Sprintf("$%d", s.AmountMicroUSD/usd)}, func(s string) bool { return s == "" }), " ")
+		if s.Stopped != nil {
+			line += " stopped by " + s.Stopped.By
+		}
+		out = append(out, line)
+	}
+	if by := p.Status.Record.Paused; by != nil {
+		out = append(out, "paused by "+by.By)
+	}
+	return strings.Join(out, "; ")
+}
+
+func TestTheRecord(t *testing.T) {
+	p := seen(member(1), member(2), member(3))
+	first := Begin(p, "sam", t0.Add(400*time.Millisecond), issues(1, 2), 10*usd)
+	if !first.At.Time.Equal(t0) || first.AmountMicroUSD != 10*usd {
+		t.Fatalf("the first Start = %+v", first)
+	}
+	// A Start's time names it, so two in one second do not share it.
+	if second := Begin(p, "ana", t0, issues(3), 5*usd); !second.At.Time.Equal(t0.Add(time.Second)) {
+		t.Fatalf("a Start in the same second is at %s", second.At)
+	}
+	Begin(p, "ana", t0.Add(time.Minute), nil, 7*usd)
+	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7" {
+		t.Fatalf("record = %s", got)
+	}
+	if got := Approved(p.Status.Record); got != 22*usd {
+		t.Fatalf("approved = %d", got)
+	}
+	Pause(p, "sam", t0.Add(2*time.Minute))
+	Pause(p, "ana", t0.Add(3*time.Minute))
+	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7; paused by sam" {
+		t.Fatalf("paused twice: %s", got)
+	}
+	Resume(p)
+	if got := said(p); got != "sam 1,2 $10; ana 3 $5; ana $7" {
+		t.Fatalf("resumed: %s", got)
+	}
+	Pause(p, "sam", t0.Add(4*time.Minute))
+	Stop(p, "sam", t0.Add(5*time.Minute))
+	Begin(p, "ana", t0.Add(6*time.Minute), issues(3), 5*usd)
+	Stop(p, "ana", t0.Add(7*time.Minute))
+	if got := said(p); got != "sam 1,2 $10 stopped by sam; ana 3 $5 stopped by sam; ana $7 stopped by sam; ana 3 $5 stopped by ana" {
+		t.Fatalf("stopped: %s", got)
+	}
+	if got := Approved(p.Status.Record) + Approved(nil); got != 0 {
+		t.Fatalf("a stopped project and one nobody started approve %d", got)
+	}
+}
+
+func TestCovering(t *testing.T) {
+	p := seen(member(1), member(2))
+	if Covering(nil, home, 1) != nil {
+		t.Fatal("a project nobody started covers an issue")
+	}
+	Begin(p, "sam", t0, issues(1), 5*usd)
+	Begin(p, "ana", t0.Add(time.Minute), nil, 5*usd)
+	if s := Covering(p.Status.Record, "Acme/Platform", 1); s == nil || s.By != "sam" {
+		t.Fatalf("#1 is covered by %+v: GitHub compares names without case", s)
+	}
+	if Covering(p.Status.Record, home, 2) != nil || Covering(p.Status.Record, "acme/web", 1) != nil {
+		t.Fatal("an issue no Start names is covered")
+	}
+	Begin(p, "ana", t0.Add(2*time.Minute), issues(1), 5*usd)
+	if s := Covering(p.Status.Record, home, 1); s.By != "ana" {
+		t.Fatalf("#1 is covered by %+v, want the last Start", s)
+	}
+	Stop(p, "sam", t0.Add(3*time.Minute))
+	if Covering(p.Status.Record, home, 1) != nil {
+		t.Fatal("a stopped Start covers an issue")
+	}
+}
+
+// What the next Start covers: an issue with work left that nobody works on. Issue 1 is the one asked about.
+func TestStartable(t *testing.T) {
+	row := func(edit func(*v1alpha1.ProjectTask)) v1alpha1.ProjectTask {
+		r := v1alpha1.ProjectTask{Name: "aaaaaaa2"}
+		edit(&r)
+		return r
+	}
+	const first, second = 0, 30 // the minutes of two Starts
+	for name, tc := range map[string]struct {
+		issue v1alpha1.ProjectMember
+		given func(p *v1alpha1.Project)
+		want  bool
+	}{
+		"nobody started it": {member(1), nil, true},
+		"done": {func() v1alpha1.ProjectMember {
+			m := member(1)
+			m.State, m.Work = v1alpha1.ProjectClosed, v1alpha1.WorkDone
+			return m
+		}(), nil, false},
+		"merged, and its issue is still open": {func() v1alpha1.ProjectMember { m := member(1); m.Work = v1alpha1.WorkDone; return m }(), nil, false},
+		"its change was reverted":             {func() v1alpha1.ProjectMember { m := member(1); m.Work = v1alpha1.WorkReverted; return m }(), nil, true},
+		"reverted, and its issue is still closed": {func() v1alpha1.ProjectMember {
+			m := member(1)
+			m.State, m.Work = v1alpha1.ProjectClosed, v1alpha1.WorkReverted
+			return m
+		}(), nil, false},
+		"a project of its own":     {func() v1alpha1.ProjectMember { m := member(1); m.Project = "zrhrt6hq"; return m }(), nil, false},
+		"its sub-issues do it":     {func() v1alpha1.ProjectMember { m := member(1); m.Parent = true; return m }(), nil, false},
+		"someone started it alone": {member(1, row(func(*v1alpha1.ProjectTask) {})), nil, false},
+		"that task ended":          {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended = true })), nil, true},
+		"another issue's Start": {member(1), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(2), 5*usd)
+		}, true},
+		"started, its label not there yet": {member(1), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+		}, false},
+		"started, its label put a moment ago": {member(1), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 59)
+		}, false},
+		"started, and its label brought no task": {member(1), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 1)
+		}, true},
+		"its task waits": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Waiting, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 1)
+		}, false},
+		"its task ended, and the issue is not done": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 1)
+		}, true},
+		"started again since that task ended": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Ended, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			Begin(p, "sam", at(second).Time, issues(1), 5*usd)
+		}, false},
+		"stopped while its task waited": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Waiting, r.Start = true, at(first) })), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 1)
+			Stop(p, "sam", at(2).Time)
+		}, true},
+		"stopped while its task ran": {member(1, row(func(r *v1alpha1.ProjectTask) { r.Start = at(first) })), func(p *v1alpha1.Project) {
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			labelled(p, 1)
+			Stop(p, "sam", at(2).Time)
+		}, false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := seen(tc.issue, member(2))
+			if tc.given != nil {
+				tc.given(p)
+			}
+			if got := Startable(p, 0); got != tc.want {
+				t.Fatalf("startable = %v, want %v, with %s", got, tc.want, said(p))
+			}
+		})
+	}
+}
+
+// A Start covers the repositories where whoever presses it may start tasks. The others wait for someone who may.
+func TestNext(t *testing.T) {
+	web := member(7)
+	web.Repository, web.CeilingMicroUSD = "acme/web", 2*usd
+	done := member(4)
+	done.Work = v1alpha1.WorkDone
+	p := seen(member(1), web, member(3), done)
+	told := func(may func(string) bool) string {
+		is, micro, others := Next(p, may)
+		out := []string{}
+		for _, i := range is {
+			out = append(out, fmt.Sprintf("%s#%d", i.Repository, i.Issue))
+		}
+		return fmt.Sprintf("%s, $%d, %d others", strings.Join(out, " "), micro/usd, others)
+	}
+	if got := told(func(string) bool { return true }); got != "acme/platform#1 acme/web#7 acme/platform#3, $12, 0 others" {
+		t.Errorf("someone who may everywhere: %s", got)
+	}
+	if got := told(func(r string) bool { return r == home }); got != "acme/platform#1 acme/platform#3, $10, 1 others" {
+		t.Errorf("someone who may in one repository: %s", got)
+	}
+	Begin(p, "sam", t0, issues(1, 3), 10*usd)
+	if got := told(func(string) bool { return true }); got != "acme/web#7, $2, 0 others" {
+		t.Errorf("the next one, for someone else's repository: %s", got)
+	}
+	// An issue added later needs its own Start.
+	p.Status.Members = append(p.Status.Members, member(9))
+	if got := told(func(r string) bool { return r == home }); got != "acme/platform#9, $5, 1 others" {
+		t.Errorf("an issue added since: %s", got)
+	}
+}
+
+// The first row of "When an issue starts" that does not hold is the one shown.
+func TestWhy(t *testing.T) {
+	waiting := func(reason string) v1alpha1.ProjectTask {
+		return v1alpha1.ProjectTask{Name: "aaaaaaa2", Start: at(0), Waiting: true, Reason: reason}
+	}
+	blocked := projectorder.Place{Why: projectwire.ReasonBlocked}
+	for name, tc := range map[string]struct {
+		tasks []v1alpha1.ProjectTask
+		at    projectorder.Place
+		given func(p *v1alpha1.Project)
+		want  string
+	}{
+		"nobody started it, whatever blocks it": {nil, blocked, func(p *v1alpha1.Project) { p.Status.Record = nil }, projectwire.ReasonNotStarted},
+		"stopped":                               {nil, blocked, func(p *v1alpha1.Project) { Stop(p, "sam", t0) }, projectwire.ReasonNotStarted},
+		"paused before what blocks it":          {nil, blocked, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, projectwire.ReasonPaused},
+		"its umbrella is closed": {nil, blocked, func(p *v1alpha1.Project) {
+			p.Status.State = v1alpha1.ProjectClosed
+		}, projectwire.ReasonPaused},
+		"its task waits for an issue":           {[]v1alpha1.ProjectTask{waiting("waiting_dependency")}, blocked, nil, projectwire.ReasonBlocked},
+		"its task is not there yet":             {nil, blocked, nil, projectwire.ReasonBlocked},
+		"nothing holds it, and no task yet":     {nil, projectorder.Place{}, nil, ""},
+		"the amount":                            {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, projectorder.Place{}, nil, projectwire.ReasonAmount},
+		"the amount, started anyway":            {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, blocked, nil, projectwire.ReasonAmount},
+		"today's tasks are used":                {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingTaskLimit)}, projectorder.Place{}, nil, projectwire.ReasonTomorrow},
+		"paused before the amount":              {[]v1alpha1.ProjectTask{waiting(v1alpha1.WaitingProjectAmount)}, projectorder.Place{}, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, projectwire.ReasonPaused},
+		"today's budget is spent":               {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0), Reason: v1alpha1.WaitingDailyBudget}}, projectorder.Place{}, nil, projectwire.ReasonTomorrow},
+		"no place is free":                      {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0), Reason: "waiting_run_slot"}}, projectorder.Place{}, nil, projectwire.ReasonNext},
+		"it runs, and a pause does not hold it": {[]v1alpha1.ProjectTask{{Name: "aaaaaaa2", Start: at(0)}}, blocked, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := seen(member(1, tc.tasks...))
+			Begin(p, "sam", t0, issues(1), 5*usd)
+			if tc.given != nil {
+				tc.given(p)
+			}
+			if got := Why(p, 0, tc.at); got != tc.want {
+				t.Fatalf("why = %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
+
+// task is a task of project zrhrt6hq in phase, which has cost micro and may spend $5.
+func task(name, phase string, micro int64) v1alpha1.Task {
+	t := v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: name}}
+	t.Spec.Project = &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: *at(0)}
+	t.Spec.Budget.TaskMicroUSD = 5 * usd
+	t.Status.Phase, t.Status.Usage.CostMicroUSD = phase, micro
+	return t
+}
+
+// A task counts at its full cap from the moment it may start until it ends, so issues running side by side
+// cannot pass the amount together.
+func TestHold(t *testing.T) {
+	for phase, want := range map[string]int64{
+		"":                          1 * usd,
+		v1alpha1.PhaseReceived:      1 * usd,
+		v1alpha1.PhaseTriaged:       1 * usd, // it waits
+		v1alpha1.PhaseQueued:        5 * usd,
+		v1alpha1.PhaseImplementing:  5 * usd,
+		v1alpha1.PhaseReviewing:     5 * usd,
+		v1alpha1.PhaseAwaitingHuman: 5 * usd,
+		v1alpha1.PhaseEscalated:     1 * usd, // it runs nothing: a failed issue keeps the others from nothing
+		v1alpha1.PhaseDone:          1 * usd,
+		v1alpha1.PhaseStopped:       1 * usd,
+	} {
+		tk := task("aaaaaaa2", phase, 1*usd)
+		if got := Hold(&tk); got != want {
+			t.Errorf("%q holds $%d, want $%d", phase, got/usd, want/usd)
+		}
+	}
+	over := task("aaaaaaa2", v1alpha1.PhaseImplementing, 6*usd)
+	if got := Hold(&over); got != 6*usd {
+		t.Errorf("a task past its cap holds $%d, want what it cost", got/usd)
+	}
+}
+
+func TestTotals(t *testing.T) {
+	p := seen(member(1))
+	p.Name = "zrhrt6hq"
+	Begin(p, "sam", t0, issues(1), 20*usd)
+	alone, other := task("aaaaaaa5", v1alpha1.PhaseImplementing, 1*usd), task("aaaaaaa6", v1alpha1.PhaseImplementing, 1*usd)
+	alone.Spec.Project, other.Spec.Project.Name = nil, "yyyyyyy2"
+	tasks := []v1alpha1.Task{
+		task("aaaaaaa2", v1alpha1.PhaseDone, 2*usd), task("aaaaaaa3", v1alpha1.PhaseImplementing, 1*usd), task("aaaaaaa4", v1alpha1.PhaseQueued, 1*usd),
+		alone, // started by hand: it is not in the amount
+		other,
+	}
+	total := func() string {
+		spent, held := Totals(p, tasks)
+		return fmt.Sprintf("$%d spent, $%d held, $%d left", spent/usd, held/usd, Left(p.Status.Record, held)/usd)
+	}
+	share := func(i int) int64 { return Share(p, tasks, &tasks[i]) / usd }
+	if got := total(); got != "$4 spent, $12 held, $8 left" {
+		t.Error(got)
+	}
+	// A task that is about to start may cost what the others do not hold. Its own cap, and what it has cost, are in that.
+	if got := share(2); got != 13 {
+		t.Errorf("a task may cost $%d, want the $20 less the $7 of the two others", got)
+	}
+	if got := share(3); got != 0 {
+		t.Errorf("a task started by hand has $%d of the amount", got)
+	}
+	// Stopping ends the account. Its tasks finish within their own caps, and the next Start has its amount whole.
+	Stop(p, "sam", t0.Add(time.Minute))
+	if got := total(); got != "$0 spent, $0 held, $0 left" {
+		t.Errorf("stopped: %s", got)
+	}
+	again := Begin(p, "ana", t0.Add(2*time.Minute), issues(1), 10*usd)
+	next := task("aaaaaaa7", v1alpha1.PhaseImplementing, 1*usd)
+	next.Spec.Project.Start = again.At
+	tasks = append(tasks, next)
+	if got := total(); got != "$1 spent, $5 held, $5 left" || share(2) != 0 || share(5) != 10 {
+		t.Errorf("started again: %s, $%d for a task of the stopped Start, $%d for one of the new", got, share(2), share(5))
+	}
+}
+
+func TestLeft(t *testing.T) {
+	p := seen(member(1))
+	Begin(p, "sam", t0, issues(1), 5*usd)
+	for held, want := range map[int64]int64{0: 5, 3: 2, 5: 0, 7: 0} {
+		if got := Left(p.Status.Record, held*usd); got != want*usd {
+			t.Errorf("$%d held leaves $%d, want $%d", held, got/usd, want)
+		}
+	}
+	if Left(nil, 0) != 0 {
+		t.Error("a project nobody started has an amount")
+	}
+}
+
+// The project asks for more only when an issue that could start waits for money and no running work can give any
+// back. It asks for what the issues that have not started may cost.
+func TestShort(t *testing.T) {
+	poor := v1alpha1.ProjectTask{Name: "aaaaaaa2", Start: at(0), Waiting: true, Reason: v1alpha1.WaitingProjectAmount}
+	begun := poor
+	begun.CostMicroUSD = 3 * usd
+	behind := v1alpha1.ProjectTask{Name: "aaaaaaa3", Start: at(0), Waiting: true, Reason: "waiting_dependency"}
+	runs := v1alpha1.ProjectTask{Name: "aaaaaaa4", Start: at(0)}
+	ended := v1alpha1.ProjectTask{Name: "aaaaaaa5", Start: at(0), Ended: true}
+	for name, tc := range map[string]struct {
+		members []v1alpha1.ProjectMember
+		held    int64
+		given   func(p *v1alpha1.Project)
+		want    string
+	}{
+		"used up": {[]v1alpha1.ProjectMember{member(1, ended), member(2, poor), member(3, behind)}, 9, nil, "$10 true"},
+		"one of them began, and its next run waits": {[]v1alpha1.ProjectMember{member(2, begun)}, 9, nil, "$2 true"},
+		"an issue nobody started is not in it":      {[]v1alpha1.ProjectMember{member(2, poor), member(9)}, 9, nil, "$5 true"},
+		"running work may give some back":           {[]v1alpha1.ProjectMember{member(1, runs), member(2, poor)}, 12, nil, "$0 false"},
+		"nothing waits for money":                   {[]v1alpha1.ProjectMember{member(1, ended), member(3, behind)}, 9, nil, "$0 false"},
+		"a paused project asks nothing":             {[]v1alpha1.ProjectMember{member(2, poor)}, 9, func(p *v1alpha1.Project) { Pause(p, "sam", t0) }, "$0 false"},
+		"a stopped project asks nothing":            {[]v1alpha1.ProjectMember{member(2, poor)}, 9, func(p *v1alpha1.Project) { Stop(p, "sam", t0) }, "$0 false"},
+		"a project nobody started asks for a Start": {[]v1alpha1.ProjectMember{member(2)}, 0, func(p *v1alpha1.Project) { p.Status.Record = nil }, "$0 false"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := seen(tc.members...)
+			Begin(p, "sam", t0, issues(1, 2, 3), 10*usd)
+			p.Status.SpentMicroUSD, p.Status.HeldMicroUSD = min(tc.held, 9)*usd, tc.held*usd
+			if tc.given != nil {
+				tc.given(p)
+			}
+			more, short := Short(p)
+			if got := fmt.Sprintf("$%d %v", more/usd, short); got != tc.want {
+				t.Fatalf("short = %s, want %s", got, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectstart ./internal/factory/project ./api/factory/v1alpha1 -count=1
```

Expected: the three builds fail, with `undefined: v1alpha1.ProjectStartIssue`, `no non-test Go files in …/internal/projectstart` and `p.Status.Record undefined (type ProjectStatus has no field or method Record)`.

- [ ] **Step 3: Write the types of the record**

This is what a project keeps after one Start of two issues, while it is paused:

```yaml
status:
  record:
    starts:
      - by: sam
        at: "2027-04-12T09:00:07Z"
        amountMicroUSD: 15000000
        issues:
          - {repository: acme/web, issue: 413, labelledAt: "2027-04-12T09:01:02Z"}
          - {repository: acme/web, issue: 414, labelledAt: "2027-04-12T09:01:02Z"}
        said: true
    paused: {by: kim, at: "2027-04-12T14:10:00Z"}
  spentMicroUSD: 3100000
  heldMicroUSD: 8600000
```

A Start's time is its name: no two Starts of a project share it, and the tasks it began carry it. So a task of a Start that was stopped can't be taken for one of the next.

````diff
--- a/api/factory/v1alpha1/project_types.go
+++ b/api/factory/v1alpha1/project_types.go
@@ -23,7 +23,7 @@ const (
 )
 
-// Project mirrors one GitHub umbrella issue and its sub-issue tree (projects design): the factory
-// writes it, nobody edits it, and it groups and reports only. Its name is
-// taskid.Name(taskid.ProjectKey(repository, issue)), the project's id everywhere.
+// Project mirrors one GitHub umbrella issue and its sub-issue tree (projects design), and keeps what people
+// decided about it: who started which issues with how much. The factory writes it and nobody edits it. Its
+// name is taskid.Name(taskid.ProjectKey(repository, issue)), the project's id everywhere.
 //
 // +kubebuilder:object:root=true
@@ -65,5 +65,6 @@ type ProjectSpec struct {
 }
 
-// ProjectStatus is the mirror: the umbrella, its members, and how the last pass went.
+// ProjectStatus is the mirror: the umbrella, its members, and how the last pass went. record alone is not
+// read from GitHub.
 type ProjectStatus struct {
 	// +kubebuilder:validation:MaxLength=256
@@ -94,4 +95,17 @@ type ProjectStatus struct {
 	// +optional
 	Truncated int32 `json:"truncated,omitempty"`
+	// Record is what people decided about the project, unset until its first Start. Only it proves that an
+	// issue was started: a label, a comment or an issue's text never does.
+	// +optional
+	Record *ProjectRecord `json:"record,omitempty"`
+	// SpentMicroUSD is what the tasks its Starts began have cost, those of a stopped Start left out.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	SpentMicroUSD int64 `json:"spentMicroUSD,omitempty"`
+	// HeldMicroUSD is what those tasks take from the amount approved: one that runs counts at its full cap
+	// until it ends, any other at what it cost.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	HeldMicroUSD int64 `json:"heldMicroUSD,omitempty"`
 	// +listType=map
 	// +listMapKey=type
@@ -101,4 +115,58 @@ type ProjectStatus struct {
 }
 
+// ProjectRecord is what people decided about a project: its Starts, the amounts, a pause. The factory's API
+// writes it. The poller only notes on it what reached GitHub.
+type ProjectRecord struct {
+	// Starts are each Start and each amount added since, oldest first.
+	// +kubebuilder:validation:MaxItems=100
+	// +optional
+	Starts []ProjectStart `json:"starts,omitempty"`
+	// Paused is who paused the project: nothing new starts until someone resumes it, and running work goes on.
+	// +optional
+	Paused *ProjectAct `json:"paused,omitempty"`
+}
+
+// ProjectAct is who did something to a project, and when.
+type ProjectAct struct {
+	// By is their GitHub login.
+	// +kubebuilder:validation:MaxLength=64
+	By string      `json:"by"`
+	At metav1.Time `json:"at"`
+}
+
+// ProjectStart is one Start: the issues it approved and what they may spend. One that names no issue adds its
+// amount to the project's.
+type ProjectStart struct {
+	// By is the GitHub login of whoever pressed it: its tasks are theirs.
+	// +kubebuilder:validation:MaxLength=64
+	By string `json:"by"`
+	// At is when. No two Starts of a project share it, so it names this one on the tasks it began.
+	At metav1.Time `json:"at"`
+	// AmountMicroUSD is what it adds to the project's amount.
+	// +kubebuilder:validation:Minimum=0
+	AmountMicroUSD int64 `json:"amountMicroUSD"`
+	// +kubebuilder:validation:MaxItems=100
+	// +optional
+	Issues []ProjectStartIssue `json:"issues,omitempty"`
+	// Said: the umbrella issue has the comment that says so.
+	// +optional
+	Said bool `json:"said,omitempty"`
+	// Stopped is who stopped the project after it: an issue that had not started by then needs another Start.
+	// +optional
+	Stopped *ProjectAct `json:"stopped,omitempty"`
+}
+
+// ProjectStartIssue is an issue that a Start approved.
+type ProjectStartIssue struct {
+	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
+	// +kubebuilder:validation:MaxLength=140
+	Repository string `json:"repository"`
+	// +kubebuilder:validation:Minimum=1
+	Issue int32 `json:"issue"`
+	// LabelledAt is when the factory put the start label on it. It does so once.
+	// +optional
+	LabelledAt *metav1.Time `json:"labelledAt,omitempty"`
+}
+
 // ProjectMember is one issue under the umbrella.
 type ProjectMember struct {
@@ -142,4 +210,12 @@ type ProjectMember struct {
 	// +optional
 	Project string `json:"project,omitempty"`
+	// Parent: it has sub-issues of its own, and they carry its work. A Start leaves it out.
+	// +optional
+	Parent bool `json:"parent,omitempty"`
+	// CeilingMicroUSD is the most a task on it may spend under the workflow it runs, or would run: what a Start
+	// counts for it.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	CeilingMicroUSD int64 `json:"ceilingMicroUSD,omitempty"`
 	// Tasks are the member's tasks, newest first: the first is its room.
 	// +kubebuilder:validation:MaxItems=8
@@ -176,7 +252,15 @@ type ProjectTask struct {
 	// +optional
 	Ended bool `json:"ended,omitempty"`
-	// Waiting: the Task has not started, because an issue it depends on is not done.
+	// Waiting: the Task has not started, because something it waits for is not done.
 	// +optional
 	Waiting bool `json:"waiting,omitempty"`
+	// Reason is the Task's own code for what it waits for before a run ("waiting_dependency").
+	// +kubebuilder:validation:MaxLength=64
+	// +optional
+	Reason string `json:"reason,omitempty"`
+	// Start is the Start that began it, by its time. Unset for a task started in any other way, which is not
+	// in the project's amount.
+	// +optional
+	Start *metav1.Time `json:"start,omitempty"`
 }
 
--- a/api/factory/v1alpha1/task_phases.go
+++ b/api/factory/v1alpha1/task_phases.go
@@ -116,4 +116,8 @@ const AnnotationDrillScored = "agents.ogenki.io/drill-scored"
 const LabelParent = "agents.ogenki.io/parent"
 
+// LabelProject carries the id of the project whose Start began this task (spec.project): what a project's
+// tasks hold of its amount is a selector sum.
+const LabelProject = "agents.ogenki.io/project"
+
 // LabelRoutine carries the name of the upkeep Routine that started this Task.
 const LabelRoutine = "agents.ogenki.io/routine"
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -58,4 +58,5 @@ type TaskList struct {
 // +kubebuilder:validation:XValidation:rule="has(self.parent) == has(oldSelf.parent) && (!has(self.parent) || self.parent == oldSelf.parent)",message="spec.parent is fixed at creation"
 // +kubebuilder:validation:XValidation:rule="has(self.origin) == has(oldSelf.origin)",message="spec.origin is fixed at creation"
+// +kubebuilder:validation:XValidation:rule="has(self.project) == has(oldSelf.project) && (!has(self.project) || self.project == oldSelf.project)",message="spec.project is fixed at creation"
 // +kubebuilder:validation:XValidation:rule="!has(oldSelf.scope) || (has(self.scope) && self.scope == oldSelf.scope)",message="spec.scope never changes once set"
 // +kubebuilder:validation:XValidation:rule="has(self.intake) == has(oldSelf.intake) && (!has(self.intake) || self.intake == oldSelf.intake)",message="spec.intake is fixed at creation"
@@ -158,4 +159,8 @@ type TaskSpec struct {
 	// +optional
 	Origin string `json:"origin,omitempty"`
+	// Project is the Start of a project that began this task: it starts when everything before it is done and
+	// while the amount approved lasts. The issue poller sets it from the Project's record, never from an issue.
+	// +optional
+	Project *TaskProject `json:"project,omitempty"`
 	// Routine is the upkeep routine provenance and resolved parameters, fixed at creation when
 	// source.kind is routine.
@@ -168,4 +173,14 @@ type TaskSpec struct {
 }
 
+// TaskProject names the Start that began a task.
+type TaskProject struct {
+	// Name is the project's id.
+	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
+	// +kubebuilder:validation:MaxLength=8
+	Name string `json:"name"`
+	// Start is the Start's time, which no other Start of the project has.
+	Start metav1.Time `json:"start"`
+}
+
 // SkillRequestGenerate is TaskSkillRequest.Kind for a generated skill (skills design D14).
 const SkillRequestGenerate = "generate"
@@ -962,4 +977,12 @@ const (
 )
 
+// What else holds back a task that a project's Start began (status.reason), once no issue does.
+const (
+	WaitingProjectPaused = "waiting_project_paused" // someone paused the project, or its umbrella issue is closed
+	WaitingProjectAmount = "waiting_project_amount" // what is left of the amount approved does not cover a run
+	WaitingTaskLimit     = "waiting_task_limit"     // today's tasks are used
+	WaitingDailyBudget   = "waiting_daily_budget"   // today's budget in dollars is spent: any task waits for it
+)
+
 // WaitsFor is an issue a task waits for, as the factory last read it.
 type WaitsFor struct {
````

Then make the CRDs, their copies in the chart, and the deepcopy:

```bash
task crd:gen
```

- [ ] **Step 4: Write the rules**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/projectstart/projectstart.go
@@ -0,0 +1,292 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Package projectstart is what a project's Start means: the issues it covers, what its tasks take from the amount
+// approved, and the first thing an issue still waits for. It is pure and reads the Project and its Tasks only, so
+// the factory that starts the work, the web page, `maku project` and the MCP tool follow one rule. Who may press
+// what is the factory API's, and what a viewer may read is internal/projectview's.
+package projectstart
+
+import (
+	"slices"
+	"strings"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// MaxStarts is how many Starts and added amounts a project keeps, the Project CRD's bound.
+const MaxStarts = 100
+
+// labelWait is how long a label that brought no task keeps its issue under its Start: past it, intake refused the
+// label, and the issue says why.
+const labelWait = 10 * time.Minute
+
+// Begin records on p that by started issues at now with microUSD for them, and returns that Start. Without an
+// issue it adds the amount only. What by may start, and that the issues are Startable, is the caller's to check.
+func Begin(p *v1alpha1.Project, by string, now time.Time, issues []v1alpha1.ProjectStartIssue, microUSD int64) *v1alpha1.ProjectStart {
+	rec := recordOf(p)
+	at := now.UTC().Truncate(time.Second)
+	if n := len(rec.Starts); n > 0 {
+		if next := rec.Starts[n-1].At.Add(time.Second); at.Before(next) {
+			at = next
+		}
+	}
+	rec.Starts = append(rec.Starts, v1alpha1.ProjectStart{By: by, At: metav1.NewTime(at), AmountMicroUSD: microUSD, Issues: issues})
+	return &rec.Starts[len(rec.Starts)-1]
+}
+
+// Pause holds back whatever of p has not started, until Resume. Running work goes on. A paused project keeps who
+// paused it first.
+func Pause(p *v1alpha1.Project, by string, now time.Time) {
+	if rec := recordOf(p); rec.Paused == nil {
+		rec.Paused = act(by, now)
+	}
+}
+
+// Resume ends a pause.
+func Resume(p *v1alpha1.Project) { recordOf(p).Paused = nil }
+
+// Stop ends every Start of p: an issue that has not started needs another one. Running work goes on.
+func Stop(p *v1alpha1.Project, by string, now time.Time) {
+	rec := recordOf(p)
+	for i := range rec.Starts {
+		if rec.Starts[i].Stopped == nil {
+			rec.Starts[i].Stopped = act(by, now)
+		}
+	}
+	rec.Paused = nil
+}
+
+func recordOf(p *v1alpha1.Project) *v1alpha1.ProjectRecord {
+	if p.Status.Record == nil {
+		p.Status.Record = &v1alpha1.ProjectRecord{}
+	}
+	return p.Status.Record
+}
+
+func act(by string, now time.Time) *v1alpha1.ProjectAct {
+	return &v1alpha1.ProjectAct{By: by, At: metav1.NewTime(now.UTC().Truncate(time.Second))}
+}
+
+// Covering is the Start that approved an issue: the last that names it, unless it was stopped. nil when none did.
+func Covering(rec *v1alpha1.ProjectRecord, repository string, issue int32) *v1alpha1.ProjectStart {
+	if rec == nil {
+		return nil
+	}
+	for i := len(rec.Starts) - 1; i >= 0; i-- {
+		if s := &rec.Starts[i]; s.Stopped == nil && entry(s, repository, issue) != nil {
+			return s
+		}
+	}
+	return nil
+}
+
+func entry(s *v1alpha1.ProjectStart, repository string, issue int32) *v1alpha1.ProjectStartIssue {
+	for i := range s.Issues {
+		if is := &s.Issues[i]; is.Issue == issue && strings.EqualFold(is.Repository, repository) {
+			return is
+		}
+	}
+	return nil
+}
+
+// Paused reports whether nothing new of p starts: someone paused it, or its umbrella issue is closed.
+func Paused(p *v1alpha1.Project) bool {
+	return p.Status.State == v1alpha1.ProjectClosed || (p.Status.Record != nil && p.Status.Record.Paused != nil)
+}
+
+// Startable reports whether the next Start would cover member i of p: it is open with work left, it is no project
+// or parent of its own, no task works on it, and no Start speaks for it.
+func Startable(p *v1alpha1.Project, i int) bool {
+	m := &p.Status.Members[i]
+	if m.State != v1alpha1.ProjectOpen || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped || m.Project != "" || m.Parent {
+		return false
+	}
+	start := speaks(p, m)
+	for _, t := range m.Tasks {
+		stopped := t.Start != nil && (start == nil || !t.Start.Equal(&start.At))
+		if !t.Ended && (!t.Waiting || !stopped) { // one that waits for a stopped Start is about to end
+			return false
+		}
+	}
+	return start == nil
+}
+
+// speaks is the Start that still speaks for m. One does until the task it began ends, or until its label brought
+// none: an issue whose task ended with its work not done needs a Start of its own.
+func speaks(p *v1alpha1.Project, m *v1alpha1.ProjectMember) *v1alpha1.ProjectStart {
+	start := Covering(p.Status.Record, m.Repository, m.Issue)
+	if start == nil {
+		return nil
+	}
+	for _, t := range m.Tasks {
+		if t.Start.Equal(&start.At) {
+			if t.Ended {
+				return nil
+			}
+			return start
+		}
+	}
+	labelled := entry(start, m.Repository, m.Issue).LabelledAt
+	if labelled != nil && p.Status.ObservedAt != nil && p.Status.ObservedAt.Sub(labelled.Time) >= labelWait {
+		return nil
+	}
+	return start
+}
+
+// Next is what a Start pressed now would cover, in the project's order: the issues of the repositories where may
+// says its author may start tasks, and the most they may spend together. others counts those that wait for
+// someone else.
+func Next(p *v1alpha1.Project, may func(repository string) bool) (issues []v1alpha1.ProjectStartIssue, microUSD int64, others int) {
+	for i, m := range p.Status.Members {
+		switch {
+		case !Startable(p, i):
+		case !may(m.Repository):
+			others++
+		default:
+			issues = append(issues, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
+			microUSD += m.CeilingMicroUSD
+		}
+	}
+	return issues, microUSD, others
+}
+
+// Why is what holds back member i of p, whose place in the order is at, for an issue that no other task works on:
+// the first row of "When an issue starts" that does not hold, as one of projectwire's reasons. Empty: nothing does.
+func Why(p *v1alpha1.Project, i int, at projectorder.Place) string {
+	m := &p.Status.Members[i]
+	start := speaks(p, m)
+	if start == nil {
+		return projectwire.ReasonNotStarted
+	}
+	t := taskOf(m, start)
+	switch {
+	case t != nil && !t.Waiting && t.Reason == v1alpha1.WaitingDailyBudget:
+		return projectwire.ReasonTomorrow
+	case t != nil && !t.Waiting && t.Reason != "":
+		return projectwire.ReasonNext
+	case t != nil && !t.Waiting:
+		return ""
+	case Paused(p):
+		return projectwire.ReasonPaused
+	case t != nil && t.Reason == v1alpha1.WaitingProjectAmount:
+		return projectwire.ReasonAmount
+	case t != nil && t.Reason == v1alpha1.WaitingTaskLimit:
+		return projectwire.ReasonTomorrow
+	}
+	return at.Why
+}
+
+// taskOf is the live task that start began on m, nil when there is none.
+func taskOf(m *v1alpha1.ProjectMember, start *v1alpha1.ProjectStart) *v1alpha1.ProjectTask {
+	for i := range m.Tasks {
+		if t := &m.Tasks[i]; !t.Ended && t.Start.Equal(&start.At) {
+			return t
+		}
+	}
+	return nil
+}
+
+// Approved is a project's amount: what its Starts add up to. Stopping a project ends its account: what was left
+// lapses, and the next Start opens a new one.
+func Approved(rec *v1alpha1.ProjectRecord) int64 {
+	var sum int64
+	if rec != nil {
+		for _, s := range rec.Starts {
+			if s.Stopped == nil {
+				sum += s.AmountMicroUSD
+			}
+		}
+	}
+	return sum
+}
+
+// Left is what remains of the amount while the project's tasks hold held (Totals).
+func Left(rec *v1alpha1.ProjectRecord, held int64) int64 { return max(Approved(rec)-held, 0) }
+
+// Hold is what t takes from its project's amount: its full cap from the moment it may start until it ends, else
+// what it has cost. One that stopped and asks a person runs nothing, so it holds its cost alone and keeps no
+// other issue from starting.
+func Hold(t *v1alpha1.Task) int64 {
+	cost := t.Status.Usage.CostMicroUSD
+	switch t.Status.Phase {
+	case "", v1alpha1.PhaseReceived, v1alpha1.PhaseTriaged, v1alpha1.PhaseEscalated:
+		return cost
+	}
+	if v1alpha1.TerminalPhase(t.Status.Phase) {
+		return cost
+	}
+	return max(cost, t.Spec.Budget.TaskMicroUSD)
+}
+
+// Totals are what the tasks that p's Starts began have cost, and what they hold of the amount. Those of a stopped
+// Start are out of it, as its amount is.
+func Totals(p *v1alpha1.Project, tasks []v1alpha1.Task) (spent, held int64) {
+	for i := range tasks {
+		if t := &tasks[i]; counts(p, t) {
+			spent += t.Status.Usage.CostMicroUSD
+			held += Hold(t)
+		}
+	}
+	return spent, held
+}
+
+// counts reports whether t is in p's amount: a Start of it began t, and nobody stopped the project since.
+func counts(p *v1alpha1.Project, t *v1alpha1.Task) bool {
+	s := StartOf(p, t)
+	return s != nil && s.Stopped == nil
+}
+
+// Share is the most t may cost in all, as far as p's amount goes: what the project's other tasks do not hold. It is
+// nothing for a task out of that amount.
+func Share(p *v1alpha1.Project, tasks []v1alpha1.Task, t *v1alpha1.Task) int64 {
+	if !counts(p, t) {
+		return 0
+	}
+	_, held := Totals(p, slices.DeleteFunc(slices.Clone(tasks), func(o v1alpha1.Task) bool { return o.Name == t.Name }))
+	return Left(p.Status.Record, held)
+}
+
+// StartOf is the Start of p that began t, stopped or not; nil when none did.
+func StartOf(p *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.ProjectStart {
+	if by := t.Spec.Project; by != nil && by.Name == p.Name && p.Status.Record != nil {
+		for i := range p.Status.Record.Starts {
+			if s := &p.Status.Record.Starts[i]; s.At.Equal(&by.Start) {
+				return s
+			}
+		}
+	}
+	return nil
+}
+
+// Short reports that p used its amount up: an issue that could start waits for money, and no running work can
+// give any back. more is what the issues approved that wait may still cost, which "Add" offers.
+func Short(p *v1alpha1.Project) (more int64, short bool) {
+	if Paused(p) || p.Status.HeldMicroUSD > p.Status.SpentMicroUSD {
+		return 0, false
+	}
+	for i := range p.Status.Members {
+		m := &p.Status.Members[i]
+		start := speaks(p, m)
+		if start == nil || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped {
+			continue
+		}
+		t := taskOf(m, start)
+		if t != nil && !t.Waiting {
+			continue
+		}
+		more += m.CeilingMicroUSD
+		if t != nil { // one that began may wait for its next run
+			more -= min(t.CostMicroUSD, m.CeilingMicroUSD)
+		}
+		short = short || t != nil && t.Reason == v1alpha1.WaitingProjectAmount
+	}
+	if !short {
+		return 0, false
+	}
+	return more, true
+}
--- a/internal/projectwire/reason.go
+++ b/internal/projectwire/reason.go
@@ -10,7 +10,11 @@ const (
 	ReasonNeedsYou   = "needs_you"   // its task waits for the viewer
 	ReasonRunning    = "running"     // a task works on it
+	ReasonPaused     = "paused"      // it was started, and the project is paused or its umbrella issue is closed
 	ReasonCircle     = "circle"      // it and other issues wait for each other
 	ReasonHidden     = "hidden"      // an issue Maku cannot see blocks it
 	ReasonBlocked    = "blocked"     // an issue it comes after is not done
+	ReasonAmount     = "amount"      // what is left of the amount approved does not cover a run
+	ReasonTomorrow   = "tomorrow"    // today's tasks are used, so it starts tomorrow
+	ReasonNext       = "next"        // it waits for a free place
 	ReasonNested     = "nested"      // it is a project of its own, whose page says where it stands
 	ReasonStopped    = "stopped"     // its last task ended or its change was reverted, and nothing holds it back
````

- [ ] **Step 5: Keep the record through every pass of the poller**

The API may answer on another replica while the leader's poller writes. `Change` writes with the version it read. When someone else wrote meanwhile, it reads the object again and applies the same change to it. `synced` makes a new status on each pass, so it now carries the record over.

````diff
--- a/internal/factory/project/doc.go
+++ b/internal/factory/project/doc.go
@@ -5,9 +5,11 @@
 // An issue carrying projects.label in a served, owned repository is a project. The leader's
 // Poller walks its sub-issue tree, joins each member to the Tasks that work on it and writes the
-// result to a Project's status: one object the broker later reads instead of GitHub. A project
-// groups, orders and reports: each member keeps what became of it and the issues it comes after, from
-// GitHub's "blocked by" links (blockers.go), and internal/projectorder makes the steps from them.
-// Nothing here starts, stops or budgets a task, and no Task or Room carries a project field:
-// membership is this join, made every pass.
+// result to a Project's status: one object the broker later reads instead of GitHub. Each member keeps
+// what became of it and the issues it comes after, from GitHub's "blocked by" links (blockers.go), and
+// internal/projectorder makes the steps from them. Membership is this join, made every pass.
+//
+// The status also holds what GitHub does not know: the record of the project's Starts, its amount and
+// its pause (internal/projectstart), which the factory's API writes. Both write through Change
+// (record.go), so a pass never loses a Start and a Start never loses a pass.
 //
 // The walk (tree.go), the join (join.go) and the status rule (status.go) are pure; the Poller
--- a/internal/factory/project/join.go
+++ b/internal/factory/project/join.go
@@ -92,11 +92,9 @@ func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1
 		var rows []v1alpha1.ProjectTask
 		for _, t := range working[i] {
-			ended := v1alpha1.TerminalPhase(t.Status.Phase)
-			rows = append(rows, v1alpha1.ProjectTask{Name: t.Name, Ended: ended, Waiting: !ended && t.Status.WaitsFor != nil,
-				CostMicroUSD: max(cost[t.Name], t.Status.Usage.CostMicroUSD)})
+			rows = append(rows, rowOf(t, cost[t.Name]))
 		}
 		for _, pt := range before[k] {
 			if !exists[pt.Name] { // the Task is gone: its last cost stays
-				rows = append(rows, v1alpha1.ProjectTask{Name: pt.Name, CostMicroUSD: pt.CostMicroUSD, Ended: true})
+				rows = append(rows, v1alpha1.ProjectTask{Name: pt.Name, CostMicroUSD: pt.CostMicroUSD, Ended: true, Start: pt.Start})
 			}
 		}
@@ -109,4 +107,18 @@ func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1
 }
 
+// rowOf is t as its member keeps it; its cost never drops below recorded.
+func rowOf(t *v1alpha1.Task, recorded int64) v1alpha1.ProjectTask {
+	row := v1alpha1.ProjectTask{Name: t.Name, Ended: v1alpha1.TerminalPhase(t.Status.Phase), CostMicroUSD: max(recorded, t.Status.Usage.CostMicroUSD)}
+	triaged := t.Status.Phase == v1alpha1.PhaseTriaged
+	if (triaged || t.Status.Phase == v1alpha1.PhaseQueued) && strings.HasPrefix(t.Status.Reason, "waiting_") {
+		row.Reason = t.Status.Reason
+	}
+	row.Waiting = !row.Ended && (t.Status.WaitsFor != nil || triaged && row.Reason != "")
+	if t.Spec.Project != nil {
+		row.Start = t.Spec.Project.Start.DeepCopy()
+	}
+	return row
+}
+
 func newestFirst(ts []*v1alpha1.Task) {
 	slices.SortStableFunc(ts, func(a, b *v1alpha1.Task) int {
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -22,4 +22,5 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/taskid"
+	"github.com/Smana/maku/internal/projectstart"
 )
 
@@ -98,4 +99,5 @@ type linkedRead struct {
 // pass is what one Poll shares between its projects.
 type pass struct {
+	cfg    *config.Config
 	label  string
 	now    time.Time
@@ -183,5 +185,5 @@ func (p *Poller) Poll(ctx context.Context) error {
 		return fmt.Errorf("list tasks: %w", err)
 	}
-	ps := &pass{label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{},
+	ps := &pass{cfg: cfg, label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{},
 		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}}
 
@@ -305,18 +307,26 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 		return resultError
 	}
+	for i := range t.members {
+		m, k := &t.members[i], keyOf(t.members[i].Repository, int(t.members[i].Issue))
+		m.CeilingMicroUSD = ceiling(ps.cfg, m.Repository, t.subs[k].Labels)
+		for _, tk := range ps.live[k] { // one that runs may have stepped up since
+			m.CeilingMicroUSD = max(m.CeilingMicroUSD, config.MicroUSD(ps.cfg.Tiers[tk.Spec.Budget.Tier].TaskUSD))
+		}
+	}
 	built := v1alpha1.ProjectStatus{Title: clip(title, maxTitle), URL: link(url), State: st, ClosedAt: closedAt,
 		Members: t.members, Unserved: t.unserved, Truncated: t.truncated}
-	changed := visibleChanged(pr.Status, built)
-	next, write := synced(pr.Status, built, ps.now, ps.period)
-	if write {
-		pr.Status = next
-		if err := p.Projects.Status().Update(ctx, pr); err != nil {
-			p.log().Warn("project status write failed", "project", pr.Name, "err", err)
-			return resultError
-		}
-		if changed && p.NotifyProjectUpdated != nil {
-			if err := p.NotifyProjectUpdated(ctx, pr.Name, pr.Spec.Repository, pr.Status.State); err != nil {
-				p.log().Warn("project updated notification failed", "project", pr.Name, "repository", pr.Spec.Repository, "err", err)
-			}
+	changed := false
+	if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
+		built.SpentMicroUSD, built.HeldMicroUSD = projectstart.Totals(pr, ps.tasks)
+		changed = visibleChanged(pr.Status, built)
+		pr.Status, _ = synced(pr.Status, built, ps.now, ps.period)
+		return nil
+	}); err != nil {
+		p.log().Warn("project status write failed", "project", pr.Name, "err", err)
+		return resultError
+	}
+	if changed && p.NotifyProjectUpdated != nil {
+		if err := p.NotifyProjectUpdated(ctx, pr.Name, pr.Spec.Repository, pr.Status.State); err != nil {
+			p.log().Warn("project updated notification failed", "project", pr.Name, "repository", pr.Spec.Repository, "err", err)
 		}
 	}
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/record.go
@@ -0,0 +1,58 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"context"
+	"fmt"
+	"strings"
+
+	apiequality "k8s.io/apimachinery/pkg/api/equality"
+	apierrors "k8s.io/apimachinery/pkg/api/errors"
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// changeTries is how often Change writes before it gives up: a pass writes a project once a minute.
+const changeTries = 5
+
+// Change applies change to pr's status and writes it. When someone else wrote the project meanwhile, it reads it
+// again and applies change to that: the poller's mirror and the record the factory's API writes share one object,
+// and neither loses the other's. A change that changes nothing writes nothing. An error of change is returned as
+// it is, and nothing is written.
+func Change(ctx context.Context, c client.Client, pr *v1alpha1.Project, change func(*v1alpha1.Project) error) error {
+	for try := 1; ; try++ {
+		before := pr.Status.DeepCopy()
+		if err := change(pr); err != nil {
+			return err
+		}
+		if apiequality.Semantic.DeepEqual(*before, pr.Status) {
+			return nil
+		}
+		err := c.Status().Update(ctx, pr)
+		if err == nil || !apierrors.IsConflict(err) || try == changeTries {
+			return err
+		}
+		var fresh v1alpha1.Project // never read over the old one: a field the server left out would stay
+		if err := c.Get(ctx, client.ObjectKeyFromObject(pr), &fresh); err != nil {
+			return fmt.Errorf("read the project again: %w", err)
+		}
+		*pr = fresh
+	}
+}
+
+// ceiling is the most a task on an issue of repository with these labels may spend, in micro-dollars: under the
+// workflow a label names, else its repository's. A label its workflow refuses at triage changes what the task
+// gets, never what its project may spend.
+func ceiling(cfg *config.Config, repository string, labels []string) int64 {
+	rc := cfg.RepositoryFor(repository)
+	workflow := rc.DefaultWorkflow()
+	for _, l := range labels {
+		if name, ok := strings.CutPrefix(strings.ToLower(l), "workflow:"); ok && cfg.IsWorkflow(name) {
+			workflow = name
+		}
+	}
+	return config.MicroUSD(cfg.Tiers[cfg.TaskTier(rc, workflow, "standard")].TaskUSD)
+}
--- a/internal/factory/project/status.go
+++ b/internal/factory/project/status.go
@@ -28,9 +28,10 @@ func heartbeat(period time.Duration) time.Duration { return period + period/2 }
 
 // synced is the status to store after a pass that read GitHub, and whether to write it. built
-// is the mirror just read: no condition, no observedAt. The status is written when it differs
-// from the stored one, observedAt aside, or when observedAt is a heartbeat old; observedAt
-// moves on every write and only then.
+// is the mirror just read: no condition, no observedAt, and no record, which is no part of it and
+// stays as stored. The status is written when it differs from the stored one, observedAt aside, or
+// when observedAt is a heartbeat old; observedAt moves on every write and only then.
 func synced(stored, built v1alpha1.ProjectStatus, now time.Time, period time.Duration) (v1alpha1.ProjectStatus, bool) {
 	next := *built.DeepCopy()
+	next.Record = stored.Record
 	next.Conditions = slices.Clone(stored.Conditions)
 	meta.SetStatusCondition(&next.Conditions, condition(metav1.ConditionTrue, v1alpha1.ReasonProjectSynced, now))
@@ -46,10 +47,11 @@ func synced(stored, built v1alpha1.ProjectStatus, now time.Time, period time.Dur
 
 // visibleChanged reports whether built differs from stored on any user-visible project field
-// (title, URL, state, closedAt, members, unserved, or truncated), ignoring observedAt heartbeats
-// and Synced condition transitions.
+// (title, URL, state, closedAt, members, unserved, truncated, or what its tasks cost), ignoring
+// observedAt heartbeats, Synced condition transitions and the record, which built never holds.
 func visibleChanged(stored, built v1alpha1.ProjectStatus) bool {
 	prev := *stored.DeepCopy()
 	prev.Conditions = nil
 	prev.ObservedAt = nil
+	prev.Record = nil
 	return !apiequality.Semantic.DeepEqual(prev, built)
 }
--- a/internal/factory/project/tree.go
+++ b/internal/factory/project/tree.go
@@ -44,7 +44,8 @@ type tree struct {
 
 type node struct {
-	repo  string
-	issue int
-	depth int
+	repo   string
+	issue  int
+	depth  int
+	member int // its index among the members, -1 for the umbrella
 }
 
@@ -57,5 +58,5 @@ func (w walker) walk(ctx context.Context, repository string, issue int) (tree, e
 	out := tree{subs: map[key]forge.SubIssue{}}
 	seen := map[key]bool{keyOf(repository, issue): true}
-	queue := []node{{repo: repository, issue: issue}}
+	queue := []node{{repo: repository, issue: issue, member: -1}}
 	for len(queue) > 0 {
 		at := queue[0]
@@ -65,4 +66,7 @@ func (w walker) walk(ctx context.Context, repository string, issue int) (tree, e
 			return tree{}, err
 		}
+		if at.member >= 0 && len(subs) > 0 {
+			out.members[at.member].Parent = true
+		}
 		for _, s := range subs {
 			k := keyOf(s.Repository, s.Number)
@@ -91,9 +95,11 @@ func (w walker) walk(ctx context.Context, repository string, issue int) (tree, e
 			if nested {
 				m.Project = taskid.Name(taskid.ProjectKey(repo, s.Number))
+			} else {
+				m.Parent = s.Children > 0
 			}
 			out.members = append(out.members, m)
 			out.subs[k] = s
 			if !nested && s.Children != 0 && at.depth+1 < MaxDepth {
-				queue = append(queue, node{repo: repo, issue: s.Number, depth: at.depth + 1})
+				queue = append(queue, node{repo: repo, issue: s.Number, depth: at.depth + 1, member: len(out.members) - 1})
 			}
 		}
````

- [ ] **Step 6: Say it in the reference**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -202,4 +202,5 @@ flowchart LR
 | Viewers | `internal/projectwire` | a maku project's filtered view as its JSON reads: `project/v1`, an index row and the reference a room row and `summary/v1` carry; standard library only, so the CLI and the MCP relay share it; `ParseSelector`, the three spellings of a project a caller may use, and `SameOwner`, the limit on a project's members |
 | Viewers | `internal/projectorder` | the order of a project's issues: each one's step and what its links say holds it back (a circle, a blocker Maku cannot see, one that is not done); pure, over the Project's members, the same whoever looks |
+| Viewers | `internal/projectstart` | what a project's Start means: the issues it covers, what its tasks take from the amount approved, what the next one would cover and cost, and the first thing an issue still waits for; pure, over the Project and its Tasks, one rule for the factory and whoever looks |
 | Viewers | `internal/projectview` | the factory's `Project` objects read live (uncached, get and list) and the pure per-viewer `Filter`: the umbrella's repository gates the project, each member gates on its own, and the unfiltered object never leaves the broker |
 | Viewers | `internal/ghidentity`, `internal/repoaccess` | a member's GitHub login from their GitHub account link; whether it may read a room's repository, cached, failing closed |
@@ -227,5 +228,5 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Tasks | `internal/factory/steering` | a task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
 | Tasks | `internal/factory/ledger` | the budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
-| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
+| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), beside the record of its Starts, which no pass loses (`Change`); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | a class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
 | Gate | `internal/factory/skillref` | the paths and `task`/`make` targets a skill cites, found or missing at a pull request's head; informs, never blocks |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -178,4 +178,5 @@ Broker, bridge and CLI, by pipeline stage:
 | `internal/roomview` | The factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
 | `internal/projectorder` | The order of a project's issues: each one's step, and what its "blocked by" links say holds it back; pure, the same whoever looks |
+| `internal/projectstart` | What a project's Start means: the issues it covers, what its tasks take from the amount approved, and the first thing an issue still waits for; pure, one rule for the factory and whoever looks |
 | `internal/projectwire`, `internal/projectview` | A project's filtered view as its JSON reads (`project/v1`), and the broker's live read of `Project` objects with the per-viewer filter |
 | `internal/ghidentity`, `internal/repoaccess` | A member's GitHub login from their IdP link; whether it may read a room's repository, cached, failing closed |
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -79,4 +79,7 @@ Fixed at creation: another issue is another `Project`.
 | `unserved` | How many members sit in a repository this factory does not serve or own. Nothing of them is stored, not even a title |
 | `truncated` | How many members were found beyond the 100 kept. Their own sub-issues are not counted |
+| `record` | What people decided about the project, [below](#the-record). Absent until its first Start |
+| `spentMicroUSD` | What the tasks that its Starts began have cost, in millionths of a dollar. Those of a stopped Start are left out |
+| `heldMicroUSD` | What those tasks take from the amount approved: one that runs counts at its full cap until it ends, any other at what it cost |
 | `conditions` | `Synced`, below |
 
@@ -92,7 +95,23 @@ Fixed at creation: another issue is another `Project`.
 | `hiddenBlockers` | How many more issues hold it back without being named: GitHub counts them without showing them to this factory, or they sit in a repository it does not serve and were not closed as completed |
 | `project` | Set when the member is itself an umbrella: the id of its own `Project`. It is one row here, and its sub-issues are that project's |
-| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD`, `ended`, and `waiting` when it has not started because an issue it depends on is not done. A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
+| `parent` | The member has sub-issues of its own, and they carry its work: a Start leaves it out |
+| `ceilingMicroUSD` | The most a task on it may spend under the workflow it runs, or would run: what a Start counts for it |
+| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD`, `ended`, `waiting` when it has not started because something it waits for is not done, `reason` (its own code for what it waits for before a run) and `start` (the time of the Start that began it, absent for a task started any other way). A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
 | `pullRequests` | At most 5, each `repository`, `number`, `state` (`open`, `closed`, `merged`) and `url`. For a member with a task: its tasks' pull requests. For a member without one: the pull requests GitHub links to the issue as closing it |
 
+### The record
+
+Only the record proves that an issue was started: a label, a comment or an issue's text never does.
+
+| Field | Meaning |
+|---|---|
+| `starts` | Each Start and each amount added since, oldest first, at most 100 |
+| `starts[].by`, `starts[].at` | The GitHub login of whoever pressed it, and when. No two Starts of a project share their time: it names the Start on the tasks it began (`spec.project.start`) |
+| `starts[].amountMicroUSD` | What it adds to the project's amount |
+| `starts[].issues` | The issues it approved: `repository`, `issue`, and `labelledAt`, when the factory put the start label on it. None: it only adds its amount |
+| `starts[].said` | The umbrella issue has the comment that says so |
+| `starts[].stopped` | Who stopped the project after it: `by` and `at`. Its amount no longer counts |
+| `paused` | Who paused the project: `by` and `at`. Absent while it runs |
+
 ## Lifecycle
 
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -42,4 +42,5 @@ stop) can follow almost any phase.
 | `spec.routine` | A routine task's provenance: the routine, its generation, what fired it (`cron`, `manual`, `default_branch_red`, `runlore`) and its resolved parameters. Fixed at creation |
 | `spec.origin` | The `investigate` task whose published issue started this one, set by the issue poller from that task's `status.published` (never from issue text); never changes |
+| `spec.project` | The Start of a project that began the task: the [project]({{< relref "/docs/reference/project-crd.md" >}})'s `name`, and `start`, that Start's time. The issue poller sets it from the `Project`'s record, never from an issue. Fixed at creation |
 | `spec.issueAuthor` | The issue's author, for the room list's "mine" filter |
 | `spec.text` | The sanitised snapshot; admission caps it at `caps.maxTextBytes` |
@@ -99,4 +100,5 @@ stop) can follow almost any phase.
 | Annotation `maku.ogenki.io/skill-sources-unavailable` | Set on a `skill: generate` task when its latest brief could list no trusted skill sources after its retries: holds the closed failure codes (`<repo>: <why>`, `sources_timeout`, or `sources_not_recorded`); cleared once a brief pins its sources |
 | Label `agents.ogenki.io/issue` | The issue number |
+| Label `agents.ogenki.io/project` | The project whose Start began the task: how the factory lists them and sums what they cost. Only `spec.project` counts |
 | Label `agents.ogenki.io/parent` | A part's parent task: how the factory lists a family and sums its spend. Only `spec.parent` counts as membership |
 | Label `agents.ogenki.io/source-key` | Groups a RunLore finding's tasks |
````

- [ ] **Step 7: See them pass, on the real API server too**

```bash
export KUBEBUILDER_ASSETS=$(go tool setup-envtest use -p path 1.36.x)
go test ./internal/projectstart ./internal/factory/project ./api/factory/v1alpha1 -count=1
go test ./internal/factory/reconciler -run TestEnvtestAChildsParentAndScopeAreFixed -count=1
```

- [ ] **Step 8: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal/projectstart internal/projectwire internal/factory/project internal/factory/reconciler/split_envtest_test.go AGENTS.md website/content/docs/reference
git commit -m "feat(factory): keep the record of a project's Starts"
```

## Task 2: One reader says whether a blocker is done

`depends.go` already says whether the issue that a task waits for is done. An issue of a project can also wait for one in another repository, where the question is the same. So the reading moves to a package of its own, with two callers: the reconciler for the task's own repository, and the project poller for the others. The gate of task 4 takes the poller's answer from the `Project`, so the page and the gate can't disagree.

**Files:**
- Create: `internal/factory/dependency/dependency.go`
- Modify: `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/split.go`, `internal/factory/project/blockers.go`, `internal/factory/project/poller.go`, `AGENTS.md`, `website/content/docs/reference/components.md`
- Test: `internal/factory/dependency/dependency_test.go` (new), `internal/factory/project/blockers_test.go`

**Interfaces:**
- Consumes: `v1alpha1.WorkOf`, `v1alpha1.MergedAt` and `v1alpha1.RevertedAt` from phase 1; `evidence.Reverted`, as it is
- Produces, in `internal/factory/dependency`:
  - `type Reader struct{ Forge Forge; Repository string; Tasks []v1alpha1.Task; Now time.Time }`, for the issues of one repository
  - `(r Reader) Read(ctx context.Context, numbers []int) ([]Issue, error)`, then `(r Reader) Reverts(ctx context.Context, issues []Issue) error`, which looks for a revert made with GitHub's button and corrects `issues`
  - `type Issue struct{ Repository string; Number int; Why string; Open bool; Pull int; Commit string; At time.Time; Closed string }` and unexported fields. `Why` is empty once its work is done
  - `Forge`, an interface of four methods that `*forge.GitHub` has today: `PullRequest(ctx context.Context, number int) (forge.PR, error)`, `IssueState(ctx context.Context, number int) (forge.IssueStatus, error)`, `LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)` and `MergedReverts(ctx context.Context, since time.Time) ([]evidence.Revert, error)`
- Produces, in `internal/factory/project`: `(p *Poller) across(ctx context.Context, ps *pass, members []v1alpha1.ProjectMember) error`. Its answer is `ProjectBlocker.Work`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/dependency/dependency_test.go
@@ -0,0 +1,138 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package dependency
+
+import (
+	"cmp"
+	"errors"
+	"fmt"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/forge/forgetest"
+)
+
+const repo = "acme/web"
+
+var t0 = time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC)
+
+// at is the hour h of the day of t0.
+func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
+
+// done is a task on issue n of repository whose pull request merged as commit at hour h; not at all for 0.
+func done(repository string, n, pull int, commit string, h int) v1alpha1.Task {
+	t := v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: repository, Issue: n}}
+	t.Status.Phase = v1alpha1.PhaseClosed
+	t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: pull}
+	if h > 0 {
+		m := metav1.NewTime(at(h))
+		t.Status.Phase, t.Status.PullRequest.MergedAt, t.Status.PullRequest.MergeCommitSHA = v1alpha1.PhaseDone, &m, commit
+	}
+	return t
+}
+
+// said is i in a line: "acme/web#7 done by #31 as abc at 2h", "acme/web#7 open".
+func said(i Issue) string {
+	out := fmt.Sprintf("%s#%d %s", i.Repository, i.Number, cmp.Or(i.Why, "done"))
+	if i.Why != "" {
+		return out
+	}
+	if i.Pull > 0 {
+		out += fmt.Sprintf(" by #%d", i.Pull)
+	}
+	if i.Commit != "" {
+		out += " as " + i.Commit
+	}
+	out += fmt.Sprintf(" at %s", i.At.Sub(t0).String()[:2])
+	if i.Closed != "" {
+		out += ": " + i.Closed
+	}
+	return out
+}
+
+// What did the work on an issue, for what comes after it: the merge itself, or the time it was closed without one.
+func TestWhatDidTheWork(t *testing.T) {
+	again := v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: repo, Issue: 7}}
+	again.CreationTimestamp = metav1.NewTime(at(4))
+	closed := func(f *forgetest.Fake, reason string, h int) {
+		f.SetIssue(forge.Issue{Number: 7, State: "CLOSED", StateReason: reason, ClosedAt: at(h)})
+	}
+	for name, tc := range map[string]struct {
+		tasks []v1alpha1.Task
+		given func(f *forgetest.Fake)
+		want  string
+	}{
+		"nothing yet":                  {nil, nil, "acme/web#7 open"},
+		"its task's pull request":      {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, nil, "acme/web#7 done by #31 as abc at 2h"},
+		"the last of two":              {[]v1alpha1.Task{done(repo, 7, 35, "def", 4), done(repo, 7, 31, "abc", 2)}, nil, "acme/web#7 done by #35 as def at 4h"},
+		"another repository's issue 7": {[]v1alpha1.Task{done("acme/platform", 7, 31, "abc", 2)}, nil, "acme/web#7 open"},
+		"a person merged it, much later": {[]v1alpha1.Task{done(repo, 7, 31, "", 0)}, func(f *forgetest.Fake) {
+			f.SetPR(forge.PR{Number: 31, State: "MERGED", MergedAt: at(3), MergeCommitSHA: "fed"})
+		}, "acme/web#7 done by #31 as fed at 3h"},
+		"open again, with a new task": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, nil, "acme/web#7 open"},
+		"that one dropped": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, func(f *forgetest.Fake) {
+			closed(f, "NOT_PLANNED", 5)
+		}, "acme/web#7 done by #31 as abc at 2h"},
+		"that one's work done by a person": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 5)
+		}, "acme/web#7 done at 5h: #7 was closed as completed"},
+		"closed without one": {nil, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 5)
+			f.SetClosedBy(7, "sam")
+		}, "acme/web#7 done at 5h: #7 was closed as completed by @sam"},
+		"closed as completed since a revert": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 5)
+			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
+		}, "acme/web#7 done at 5h: #7 was closed as completed"},
+		"reverted with GitHub's button": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 2)
+			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
+		}, "acme/web#7 reverted"},
+		"closed by a person's, while another change was reverted": {nil, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 2)
+			f.SetLinkedPRs(7, forge.LinkedPR{Repository: repo, Number: 31, State: "merged", MergedAt: at(2)})
+			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#30"})
+		}, "acme/web#7 done at 2h: #7 was closed as completed"},
+		"merged again by another pull request": {nil, func(f *forgetest.Fake) {
+			closed(f, "COMPLETED", 2)
+			f.SetLinkedPRs(7, forge.LinkedPR{Repository: repo, Number: 31, State: "merged", MergedAt: at(2)}, forge.LinkedPR{Repository: repo, Number: 35, State: "merged", MergedAt: at(4)})
+			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
+		}, "acme/web#7 done by #35 at 4h"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := forgetest.NewFake()
+			if tc.given != nil {
+				tc.given(f)
+			}
+			r := Reader{Forge: f, Repository: repo, Tasks: tc.tasks, Now: at(8)}
+			got, err := r.Read(t.Context(), []int{7})
+			if err == nil {
+				err = r.Reverts(t.Context(), got)
+			}
+			if err != nil {
+				t.Fatal(err)
+			}
+			if said(got[0]) != tc.want {
+				t.Fatalf("got %s, want %s", said(got[0]), tc.want)
+			}
+		})
+	}
+}
+
+// A read that fails is never an answer.
+func TestAReadThatFails(t *testing.T) {
+	f := forgetest.NewFake()
+	r := Reader{Forge: f, Repository: repo, Tasks: []v1alpha1.Task{done(repo, 7, 31, "", 0)}, Now: at(8)} // its pull request is unknown
+	if got, err := r.Read(t.Context(), []int{7}); err == nil {
+		t.Fatalf("got %+v", got)
+	}
+	f.SetRevertsError(errors.New("boom"))
+	if err := r.Reverts(t.Context(), []Issue{{Repository: repo, Number: 7, At: at(2)}}); err == nil {
+		t.Fatal("a search that failed found no revert")
+	}
+}
--- a/internal/factory/project/blockers_test.go
+++ b/internal/factory/project/blockers_test.go
@@ -15,4 +15,5 @@ import (
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/evidence"
 	"github.com/Smana/maku/internal/factory/forge"
 )
@@ -184,4 +185,5 @@ func TestPollKeepsWhatBlocksAMember(t *testing.T) {
 	written := r.must("acme/platform", 412).ResourceVersion
 	platform.SetSubIssues(412, ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/web", 7, 1), blockedSub("acme/platform", 414, 2), blockedSub("acme/platform", 415, 1))
+	platform.SetIssue(forge.Issue{Number: 413, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: t0})
 	r.after(time.Second)
 	if got := r.must("acme/platform", 412); got.ResourceVersion == written || !strings.HasPrefix(members(), "#413 done; #7 to do, after acme/platform#413 done; ") {
@@ -197,2 +199,46 @@ func TestPollKeepsWhatBlocksAMember(t *testing.T) {
 	}
 }
+
+// An issue may wait for one of another repository, and the check before its start reads the Project, not GitHub
+// again. So the poller looks there for what no task records: a revert made with GitHub's button.
+func TestPollLooksForARevertInAnotherRepository(t *testing.T) {
+	merged := func(t *v1alpha1.Task) {
+		at := metav1.NewTime(t0.Add(-2 * time.Hour))
+		t.Status.Phase, t.Status.PullRequest = v1alpha1.PhaseDone, &v1alpha1.PullRequestRef{Number: 31, MergedAt: &at, MergeCommitSHA: "abc"}
+	}
+	web7 := task("aaaaaaa2", "acme/web", 7, 90, merged)
+	r := sso(t, &web7)
+	platform, web := r.gh["acme/platform"], r.gh["acme/web"]
+	platform.SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/web", 7, 0), blockedSub("acme/platform", 414, 1))
+	platform.SetBlockers("acme/platform#414", blocker("acme/web", 7, "completed"))
+	members := func() string { return strings.Join(toldAll(r.must("acme/platform", 412).Status.Members), "; ") }
+	r.poll()
+	if want := "#413 to do; #7 done; #414 to do, after acme/web#7 done"; members() != want {
+		t.Fatalf("got  %s\nwant %s", members(), want)
+	}
+	if !web.RevertsSince().Equal(t0.Add(-2*time.Hour)) || !platform.RevertsSince().IsZero() {
+		t.Fatalf("reverts read since %s in acme/web, %s in acme/platform: want those since the merge, and none where no other repository waits",
+			web.RevertsSince(), platform.RevertsSince())
+	}
+
+	web.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: t0.Add(-time.Hour), Body: "Reverts acme/web#31"})
+	r.after(time.Minute)
+	if want := "#413 to do; #7 reverted; #414 to do, after acme/web#7 reverted"; members() != want {
+		t.Fatalf("got  %s\nwant %s", members(), want)
+	}
+
+	web.SetRevertsError(errors.New("boom"))
+	r.after(time.Minute)
+	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionFalse {
+		t.Fatalf("a search that failed found no revert: %+v", c)
+	}
+	// Once the issue has begun, nobody asks any more.
+	begun := task("aaaaaaa3", "acme/platform", 414, 1)
+	if err := r.c.Create(t.Context(), &begun); err != nil {
+		t.Fatal(err)
+	}
+	r.after(time.Minute)
+	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionTrue {
+		t.Fatalf("reverts were read for an issue that runs: %+v", c)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/dependency ./internal/factory/project -count=1
```

Expected: one build fails with `undefined: Issue` and `undefined: Reader`. `TestPollLooksForARevertInAnotherRepository` fails with `want those since the merge, and none where no other repository waits`.

- [ ] **Step 3: Move the reading to its package**

The rules stay as they are, and the one about a reopened issue moves with them: an issue that was merged, is open again and has a new task is to do again. An `Issue` now also keeps the pull request that did the work and what it merged as, which phase 3 needs to find the release.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/dependency/dependency.go
@@ -0,0 +1,215 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Package dependency says whether the work on an issue is done, for whatever comes after it: its change was merged,
+// or it was closed as completed, and nobody took that back since. It is one rule for both places that wait: a task,
+// for an issue of its own repository (internal/factory/reconciler), and a project's issue, for one of another
+// repository (internal/factory/project). It reads GitHub and the Tasks given to it, and writes nothing.
+package dependency
+
+import (
+	"context"
+	"fmt"
+	"slices"
+	"strings"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+// Forge is what the issues of one repository are read with; *forge.GitHub is one.
+type Forge interface {
+	PullRequest(ctx context.Context, number int) (forge.PR, error)
+	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
+	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
+	MergedReverts(ctx context.Context, since time.Time) ([]evidence.Revert, error)
+}
+
+// Issue is an issue that other work comes after, as it was read.
+type Issue struct {
+	Repository string // owner/name
+	Number     int
+	Why        string // v1alpha1.Wait*, "" once its work is done
+	Open       bool   // the issue itself is open
+
+	// What did the work, once it is done. Pull and Commit are the pull request and what it merged as: none when the
+	// issue was closed without one that Maku knows of, and no Commit when no task of Maku's opened it.
+	Pull   int
+	Commit string
+	At     time.Time // when it merged, or when the issue was closed
+	Closed string    // who closed it as completed, in words, when no merge Maku knows of did the work
+
+	merged   time.Time // when one of its pull requests last merged, zero for none known
+	pull     int       // that one, and what it merged as
+	commit   string
+	reverted time.Time // when one of them was last reverted, zero for never
+	begun    time.Time // when the last of its tasks without a merge began, zero for none
+	pulls    []int     // its pull requests, as far as they are known
+}
+
+// Reader reads issues of one repository.
+type Reader struct {
+	Forge      Forge
+	Repository string
+	Tasks      []v1alpha1.Task // every task of the factory
+	Now        time.Time
+}
+
+// Read is what became of the work on each of numbers, in their order, as far as tasks and the issues themselves say.
+// It does not look for a person's revert: see Reverts.
+func (r Reader) Read(ctx context.Context, numbers []int) ([]Issue, error) {
+	out := make([]Issue, 0, len(numbers))
+	for _, n := range numbers {
+		i := Issue{Repository: r.Repository, Number: n, pulls: []int{n}} // the number may be a pull request's own
+		for j := range r.Tasks {
+			if t := &r.Tasks[j]; t.Spec.Issue == n && strings.EqualFold(t.Spec.Repository, r.Repository) {
+				if err := r.readTask(ctx, t, &i); err != nil {
+					return nil, err
+				}
+			}
+		}
+		if err := r.settle(ctx, &i); err != nil {
+			return nil, err
+		}
+		out = append(out, i)
+	}
+	return out, nil
+}
+
+// readTask adds to i what t, a task on it, says: when its pull request merged, else when the task began, and when
+// Maku reverted it.
+func (r Reader) readTask(ctx context.Context, t *v1alpha1.Task, i *Issue) error {
+	ref, merged := t.Status.PullRequest, v1alpha1.MergedAt(t, r.Now)
+	i.reverted = latest(i.reverted, v1alpha1.RevertedAt(t, r.Now))
+	pull, commit := 0, ""
+	if ref != nil && ref.Number > 0 {
+		i.pulls, pull, commit = append(i.pulls, ref.Number), ref.Number, ref.MergeCommitSHA
+		if merged.IsZero() { // a person may merge it after its task ended
+			pr, err := r.Forge.PullRequest(ctx, pull)
+			if err != nil {
+				return fmt.Errorf("read the pull request a task waits for: %w", err)
+			}
+			if pr.State == "MERGED" {
+				merged, commit = pr.MergedAt, pr.MergeCommitSHA
+			}
+		}
+	}
+	if merged.IsZero() {
+		i.begun = latest(i.begun, t.CreationTimestamp.Time)
+		return nil
+	}
+	i.merge(pull, commit, merged)
+	return nil
+}
+
+// merge notes that pull merged as commit at at, when it is the last of i's to merge.
+func (i *Issue) merge(pull int, commit string, at time.Time) {
+	if at.After(i.merged) {
+		i.merged, i.pull, i.commit = at, pull, commit
+	}
+}
+
+// settle says from what i holds, and from the issue itself unless a merge already settles it, whether its work is
+// done. A revert comes first: Maku's own leaves the issue closed as completed. A merge with a later task settles
+// nothing by itself: the issue may be open again.
+func (r Reader) settle(ctx context.Context, i *Issue) error {
+	i.Why, i.Closed, i.Open, i.Pull, i.Commit, i.At = "", "", false, i.pull, i.commit, i.merged
+	stands := i.merged.After(i.reverted)
+	if stands && !i.begun.After(i.merged) {
+		return nil
+	}
+	st, err := r.Forge.IssueState(ctx, i.Number)
+	if err != nil {
+		return fmt.Errorf("read the issue a task waits for: %w", err)
+	}
+	i.Pull, i.Commit = 0, ""
+	i.Open = !st.Closed && !st.Gone && !st.Moved
+	switch work := v1alpha1.WorkOf(i.merged, i.reverted, i.begun, st.Closed, st.ClosedAt, st.Reason); {
+	case st.Gone, st.Moved:
+		i.Why = v1alpha1.WaitMissing
+	case work == v1alpha1.WorkDone && stands && st.Reason != "completed": // what began since was dropped
+		i.Pull, i.Commit = i.pull, i.commit
+	case work == v1alpha1.WorkDone:
+		i.At, i.Closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", i.Number)
+		if st.ClosedBy != "" {
+			i.Closed += " by @" + st.ClosedBy
+		}
+	case work == "":
+		i.Why = v1alpha1.WaitOpen
+	default: // dropped or reverted: the wait has the same word
+		i.Why = work
+	}
+	return nil
+}
+
+// Reverts settles again each of issues that a merged revert took back: one a person made with GitHub's button too,
+// which no task records. It asks GitHub only when one of them reads as done, and for an issue's linked pull requests
+// only when some revert merged since.
+func (r Reader) Reverts(ctx context.Context, issues []Issue) error {
+	if !slices.ContainsFunc(issues, func(i Issue) bool { return i.Why == "" }) {
+		return nil
+	}
+	since := r.Now
+	for _, i := range issues {
+		if !i.At.IsZero() && i.At.Before(since) {
+			since = i.At
+		}
+	}
+	rs, err := r.Forge.MergedReverts(ctx, since)
+	if err != nil {
+		return fmt.Errorf("look for a revert of what a task waits for: %w", err)
+	}
+	reverts := standing(rs, r.Repository)
+	if len(reverts) == 0 {
+		return nil
+	}
+	for j := range issues {
+		i := &issues[j]
+		if _, own := reverts[i.Number]; !own { // a pull request's number has no linked ones
+			linked, err := r.Forge.LinkedPullRequests(ctx, i.Number)
+			if err != nil {
+				return fmt.Errorf("read the pull requests of an issue a task waits for: %w", err)
+			}
+			for _, l := range linked {
+				if l.State == "merged" && strings.EqualFold(l.Repository, r.Repository) {
+					i.pulls = append(i.pulls, l.Number)
+					i.merge(l.Number, "", l.MergedAt)
+				}
+			}
+		}
+		for _, n := range i.pulls {
+			i.reverted = latest(i.reverted, reverts[n])
+		}
+		if !i.reverted.IsZero() {
+			if err := r.settle(ctx, i); err != nil {
+				return err
+			}
+		}
+	}
+	return nil
+}
+
+// standing are the pull requests a merged revert took back, and when, by the merge gate's rule
+// (evidence.Reverted). A revert that was itself reverted since takes nothing back.
+func standing(rs []evidence.Revert, repository string) map[int]time.Time {
+	slices.SortFunc(rs, func(a, b evidence.Revert) int { return b.MergedAt.Compare(a.MergedAt) }) // newest first
+	out := map[int]time.Time{}
+	for _, rv := range rs {
+		if _, undone := out[rv.Number]; undone {
+			continue
+		}
+		for n, at := range evidence.Reverted([]evidence.Revert{rv}, repository) {
+			out[n] = latest(out[n], at)
+		}
+	}
+	return out
+}
+
+// latest is the later of two times; the zero one is before every other.
+func latest(a, b time.Time) time.Time {
+	if b.After(a) {
+		return b
+	}
+	return a
+}
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -9,5 +9,4 @@ import (
 	"strconv"
 	"strings"
-	"time"
 
 	"sigs.k8s.io/controller-runtime/pkg/client"
@@ -15,5 +14,5 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/dependency"
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/narrate"
@@ -26,17 +25,4 @@ const (
 )
 
-// dependency is one issue a task's work comes after, as this pass read it.
-type dependency struct {
-	issue    int
-	why      string    // v1alpha1.Wait*, "" once its work is done
-	done     time.Time // when its work was last done
-	merged   time.Time // when one of its pull requests last merged, zero for none known
-	reverted time.Time // when one of them was last reverted, zero for never
-	begun    time.Time // when the last of its tasks without a merge began, zero for none
-	pulls    []int     // its pull requests, as far as they are known
-	closed   string    // who closed it as completed, in words, when no merge Maku knows of did the work
-	open     bool      // its issue is open, as this pass read it
-}
-
 // awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
 // no run and no slot until then, or until a maintainer starts it anyway (WS12). One that is dropped or
@@ -133,9 +119,9 @@ func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) err
 // sayClosed posts in t's room, once, who closed d's issue as completed, when nobody's merge says it. It
 // writes a copy of t, since an update replaces what its caller still points into.
-func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency) error {
-	if d.closed == "" {
+func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency.Issue) error {
+	if d.Closed == "" {
 		return nil
 	}
-	return narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.issue), d.closed+".", func(ctx context.Context) error {
+	return narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.Number), d.Closed+".", func(ctx context.Context) error {
 		written := t.DeepCopy()
 		err := r.Client.Status().Update(ctx, written)
@@ -154,6 +140,6 @@ func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.
 	var w *v1alpha1.WaitsFor
 	for _, d := range deps {
-		if d.why != "" && (w == nil || lost(d.why) && !lost(w.Why)) {
-			w = &v1alpha1.WaitsFor{Issue: int32(d.issue), Why: d.why} //nolint:gosec // an int32 of spec.dependsOn
+		if d.Why != "" && (w == nil || lost(d.Why) && !lost(w.Why)) {
+			w = &v1alpha1.WaitsFor{Issue: int32(d.Number), Why: d.Why} //nolint:gosec // an int32 of spec.dependsOn
 		}
 	}
@@ -229,153 +215,31 @@ func lost(why string) bool { return why == v1alpha1.WaitDropped || why == v1alph
 // dependencies are issues of repository, in their order. It looks for a revert on GitHub only when every
 // one of them reads as done, since only then is their task about to start.
-func (r *Reconciler) dependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
-	deps, err := r.readDependencies(ctx, repository, issues)
-	if err != nil || slices.ContainsFunc(deps, func(d dependency) bool { return d.why != "" }) {
-		return deps, err
-	}
-	return deps, r.readReverts(ctx, repository, deps)
-}
-
-// readDependencies is dependencies without the search for a person's revert.
-func (r *Reconciler) readDependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
-	var tasks v1alpha1.TaskList
-	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
-		return nil, fmt.Errorf("list the tasks a task waits for: %w", err)
-	}
-	deps := make([]dependency, 0, len(issues))
-	for _, n := range issues {
-		d := dependency{issue: n, pulls: []int{n}} // the number may be a pull request's own
-		for i := range tasks.Items {
-			if dt := &tasks.Items[i]; dt.Spec.Issue == n && strings.EqualFold(dt.Spec.Repository, repository) {
-				if err := r.readTask(ctx, dt, &d); err != nil {
-					return nil, err
-				}
-			}
-		}
-		if err := r.settleDependency(ctx, &d); err != nil {
-			return nil, err
-		}
-		deps = append(deps, d)
-	}
-	return deps, nil
-}
-
-// readTask adds to d what dt, a task on its issue, says: when its pull request merged, else when the task began,
-// and when Maku reverted it.
-func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *dependency) error {
-	ref, merged := dt.Status.PullRequest, v1alpha1.MergedAt(dt, r.Now())
-	if ref != nil && ref.Number > 0 {
-		d.pulls = append(d.pulls, ref.Number)
-		if merged.IsZero() { // a person may merge it after its task ended
-			pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
-			if err != nil {
-				return fmt.Errorf("read the pull request a task waits for: %w", err)
-			}
-			if pr.State == "MERGED" {
-				merged = pr.MergedAt
-			}
-		}
-	}
-	if merged.IsZero() {
-		d.begun = latest(d.begun, dt.CreationTimestamp.Time)
-	}
-	d.merged, d.reverted = latest(d.merged, merged), latest(d.reverted, v1alpha1.RevertedAt(dt, r.Now()))
-	return nil
-}
-
-// settleDependency says from what d holds, and from its issue unless a merge already settles it, whether
-// its work is done. A revert comes first: Maku's own leaves the issue closed as completed. A merge with a
-// later task settles nothing by itself: the issue may be open again.
-func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
-	d.why, d.closed, d.open, d.done = "", "", false, d.merged
-	if d.merged.After(d.reverted) && !d.begun.After(d.merged) {
-		return nil
-	}
-	st, err := r.gh(ctx).IssueState(ctx, d.issue)
+func (r *Reconciler) dependencies(ctx context.Context, repository string, numbers []int) ([]dependency.Issue, error) {
+	rd, err := r.dependencyReader(ctx, repository)
 	if err != nil {
-		return fmt.Errorf("read the issue a task waits for: %w", err)
+		return nil, err
 	}
-	d.open = !st.Closed && !st.Gone && !st.Moved
-	switch work := v1alpha1.WorkOf(d.merged, d.reverted, d.begun, st.Closed, st.ClosedAt, st.Reason); {
-	case st.Gone, st.Moved:
-		d.why = v1alpha1.WaitMissing
-	case work == v1alpha1.WorkDone && d.merged.After(d.reverted) && st.Reason != "completed": // what began since was dropped
-	case work == v1alpha1.WorkDone:
-		d.done, d.closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", d.issue)
-		if st.ClosedBy != "" {
-			d.closed += " by @" + st.ClosedBy
-		}
-	case work == "":
-		d.why = v1alpha1.WaitOpen
-	default: // dropped or reverted: the wait has the same word
-		d.why = work
+	deps, err := rd.Read(ctx, numbers)
+	if err != nil || slices.ContainsFunc(deps, func(d dependency.Issue) bool { return d.Why != "" }) {
+		return deps, err
 	}
-	return nil
+	return deps, rd.Reverts(ctx, deps)
 }
 
-// readReverts settles again each of deps, all done, that a merged revert took back: one a person made
-// with GitHub's button too, which no task records. An issue's linked pull requests are read only when
-// some revert merged since the work was done.
-func (r *Reconciler) readReverts(ctx context.Context, repository string, deps []dependency) error {
-	since := r.Now()
-	for _, d := range deps {
-		if !d.done.IsZero() && d.done.Before(since) {
-			since = d.done
-		}
-	}
-	rs, err := r.gh(ctx).MergedReverts(ctx, since)
+// readDependencies is dependencies without the search for a person's revert.
+func (r *Reconciler) readDependencies(ctx context.Context, repository string, numbers []int) ([]dependency.Issue, error) {
+	rd, err := r.dependencyReader(ctx, repository)
 	if err != nil {
-		return fmt.Errorf("look for a revert of what a task waits for: %w", err)
-	}
-	reverts := standingReverts(rs, repository)
-	if len(reverts) == 0 {
-		return nil
-	}
-	for i := range deps {
-		d := &deps[i]
-		if _, own := reverts[d.issue]; !own { // a pull request's number has no linked ones
-			linked, err := r.gh(ctx).LinkedPullRequests(ctx, d.issue)
-			if err != nil {
-				return fmt.Errorf("read the pull requests of an issue a task waits for: %w", err)
-			}
-			for _, l := range linked {
-				if l.State == "merged" && strings.EqualFold(l.Repository, repository) {
-					d.pulls, d.merged = append(d.pulls, l.Number), latest(d.merged, l.MergedAt)
-				}
-			}
-		}
-		for _, n := range d.pulls {
-			d.reverted = latest(d.reverted, reverts[n])
-		}
-		if !d.reverted.IsZero() {
-			if err := r.settleDependency(ctx, d); err != nil {
-				return err
-			}
-		}
-	}
-	return nil
-}
-
-// standingReverts are the pull requests a merged revert took back, and when, by the merge gate's rule
-// (evidence.Reverted). A revert that was itself reverted since takes nothing back.
-func standingReverts(rs []evidence.Revert, repository string) map[int]time.Time {
-	slices.SortFunc(rs, func(a, b evidence.Revert) int { return b.MergedAt.Compare(a.MergedAt) }) // newest first
-	out := map[int]time.Time{}
-	for _, rv := range rs {
-		if _, undone := out[rv.Number]; undone {
-			continue
-		}
-		for n, at := range evidence.Reverted([]evidence.Revert{rv}, repository) {
-			out[n] = latest(out[n], at)
-		}
+		return nil, err
 	}
-	return out
+	return rd.Read(ctx, numbers)
 }
 
-// latest is the later of two times; the zero one is before every other.
-func latest(a, b time.Time) time.Time {
-	if b.After(a) {
-		return b
+// dependencyReader reads the issues of repository, the one this pass serves.
+func (r *Reconciler) dependencyReader(ctx context.Context, repository string) (dependency.Reader, error) {
+	var tasks v1alpha1.TaskList
+	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
+		return dependency.Reader{}, fmt.Errorf("list the tasks a task waits for: %w", err)
 	}
-	return a
+	return dependency.Reader{Forge: r.gh(ctx), Repository: repository, Tasks: tasks.Items, Now: r.Now()}, nil
 }
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -20,4 +20,5 @@ import (
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/dependency"
 	"github.com/Smana/maku/internal/factory/fmetrics"
 	"github.com/Smana/maku/internal/factory/forge"
@@ -228,6 +229,6 @@ func (r *Reconciler) partReturn(ctx context.Context, t *v1alpha1.Task) (bool, er
 			return false, err
 		}
-		if d := deps[0]; d.why != "" && !d.open {
-			return false, r.losePart(ctx, t, c, d.why)
+		if d := deps[0]; d.Why != "" && !d.Open {
+			return false, r.losePart(ctx, t, c, d.Why)
 		}
 	}
@@ -810,15 +811,15 @@ func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alp
 // settlePart records what became of part c from its issue's work d: landed once that is done, whoever did it;
 // open again while its issue is; else t asks about it.
-func (r *Reconciler) settlePart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c *v1alpha1.SplitChild, d dependency) error {
+func (r *Reconciler) settlePart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c *v1alpha1.SplitChild, d dependency.Issue) error {
 	switch {
-	case d.why == "":
+	case d.Why == "":
 		if err := r.sayClosed(ctx, t, d); err != nil {
 			return err
 		}
 		c.Outcome = ChildLanded
-	case d.open:
+	case d.Open:
 		c.Outcome = ""
 	default:
-		return r.askAboutPart(ctx, cfg, t, c, d.why)
+		return r.askAboutPart(ctx, cfg, t, c, d.Why)
 	}
 	return nil
@@ -838,7 +839,11 @@ func (r *Reconciler) takenBack(ctx context.Context, cfg *config.Config, t *v1alp
 		return false, nil
 	}
-	deps, err := r.readDependencies(ctx, t.Spec.Repository, issues)
+	rd, err := r.dependencyReader(ctx, t.Spec.Repository)
+	if err != nil {
+		return false, err
+	}
+	deps, err := rd.Read(ctx, issues)
 	if err == nil {
-		err = r.readReverts(ctx, t.Spec.Repository, deps)
+		err = rd.Reverts(ctx, deps)
 	}
 	if err != nil {
@@ -846,5 +851,5 @@ func (r *Reconciler) takenBack(ctx context.Context, cfg *config.Config, t *v1alp
 	}
 	for i, d := range deps {
-		if d.why == v1alpha1.WaitReverted {
+		if d.Why == v1alpha1.WaitReverted {
 			return true, r.settlePart(ctx, cfg, t, landed[i], d)
 		}
````

- [ ] **Step 4: Ask it about the other repositories**

No task records a revert made with GitHub's button, so it takes a search: one for each repository and pass, and only while an issue that has not begun waits for that repository.

````diff
--- a/internal/factory/project/blockers.go
+++ b/internal/factory/project/blockers.go
@@ -7,7 +7,9 @@ import (
 	"maps"
 	"slices"
+	"strings"
 	"time"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/dependency"
 	"github.com/Smana/maku/internal/factory/forge"
 )
@@ -92,6 +94,64 @@ func settle(t tree, by map[string][]forge.Blocker, ps *pass) {
 }
 
-// work is what became of the issue k, from its tasks and from how GitHub says it was closed. A revert that a
-// person made with GitHub's button is in neither, so it does not show here.
+// across asks again about each blocker that reads as done in another repository than the issue it holds back. A
+// revert made with GitHub's button is in no task, and the check before a start looks for one in its own repository
+// only: of another one it takes what the Project says, so that two readers never disagree. Nobody asks for an
+// issue that has begun.
+func (p *Poller) across(ctx context.Context, ps *pass, members []v1alpha1.ProjectMember) error {
+	ask := map[string][]int{}
+	for _, m := range members {
+		begun := slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && !t.Waiting })
+		if begun || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped {
+			continue
+		}
+		for _, b := range m.BlockedBy {
+			if n := int(b.Issue); b.Work == v1alpha1.WorkDone && !strings.EqualFold(b.Repository, m.Repository) && !slices.Contains(ask[b.Repository], n) {
+				ask[b.Repository] = append(ask[b.Repository], n)
+			}
+		}
+	}
+	for _, repo := range slices.Sorted(maps.Keys(ask)) {
+		f, ok := p.Forges(repo)
+		if !ok {
+			return errNoForge
+		}
+		r := dependency.Reader{Forge: f, Repository: repo, Tasks: ps.tasks, Now: ps.now}
+		issues, err := r.Read(ctx, ask[repo])
+		if err == nil {
+			err = r.Reverts(ctx, issues)
+		}
+		if err != nil {
+			return err
+		}
+		for _, i := range issues {
+			if i.Why != "" {
+				undo(members, keyOf(repo, i.Number), i.Why)
+			}
+		}
+	}
+	return nil
+}
+
+// undo writes on every row of k that its work is not done after all, and why.
+func undo(members []v1alpha1.ProjectMember, k key, why string) {
+	work := ""
+	if why == v1alpha1.WaitDropped || why == v1alpha1.WaitReverted {
+		work = why
+	}
+	for i := range members {
+		m := &members[i]
+		if keyOf(m.Repository, int(m.Issue)) == k {
+			m.Work = work
+		}
+		for j := range m.BlockedBy {
+			if b := &m.BlockedBy[j]; keyOf(b.Repository, int(b.Issue)) == k {
+				b.Work = work
+			}
+		}
+	}
+}
+
+// work is what became of the issue k, from its tasks and from how GitHub says it was closed. A revert made
+// with GitHub's button is in neither: across looks for one, and so does the check before a start.
 func (ps *pass) work(k key, st, reason string, closedAt time.Time) string {
 	var merged, reverted, begun time.Time
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -20,4 +20,5 @@ import (
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/dependency"
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/taskid"
@@ -43,9 +44,8 @@ var errNoForge = errors.New("project: no forge for the repository")
 // Forge is what the poller reads on one repository. *forge.GitHub implements it.
 type Forge interface {
+	dependency.Forge
 	Labeled(ctx context.Context, label string) ([]forge.Item, error)
-	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
 	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
 	Blockers(ctx context.Context, ids []string) (map[string][]forge.Blocker, error)
-	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 }
 
@@ -363,5 +363,5 @@ func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (t
 	}
 	t.members = join(t.members, ps.tasks, pr.Status.Members, linked)
-	return t, nil
+	return t, p.across(ctx, ps, t.members)
 }
 
````

- [ ] **Step 5: Name the package in the two maps**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -228,5 +228,6 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Tasks | `internal/factory/steering` | a task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
 | Tasks | `internal/factory/ledger` | the budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
-| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), beside the record of its Starts, which no pass loses (`Change`); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
+| Tasks | `internal/factory/dependency` | whether the work on an issue is done, for what comes after it: merged, or closed as completed, and not reverted since, GitHub's own button included; one rule for a task that waits in the issue's repository (the reconciler) and for a project's issue that waits in another one (the project poller); reads only |
+| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), those of another repository checked for a revert too, beside the record of its Starts, which no pass loses (`Change`); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | a class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
 | Gate | `internal/factory/skillref` | the paths and `task`/`make` targets a skill cites, found or missing at a pull request's head; informs, never blocks |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -204,4 +204,5 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
 | Tasks | `internal/factory/steering` | A task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
 | Tasks | `internal/factory/ledger` | The budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
+| Tasks | `internal/factory/dependency` | Whether the work on an issue is done, for what comes after it: merged, or closed as completed, and not reverted since; one rule for a waiting task and for a project's issue that waits for another repository |
 | Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them, each with what became of it and the issues it comes after; starts nothing, leader-only, bounded |
 | Tasks | `internal/factory/stages` | Ended tasks' per-stage costs and effects folded into the report `maku stages` prints, and a workflow's dry-run |
````

- [ ] **Step 6: See them pass, with the tests of waiting tasks and splits**

```bash
go test ./internal/factory/dependency ./internal/factory/project -count=1
go test ./internal/factory/reconciler -run 'Depend|Split|Wait|Drop|Revert|Anyway|Part' -count=1
```

- [ ] **Step 7: Commit**

```bash
git add internal/factory AGENTS.md website/content/docs/reference/components.md
git commit -m "refactor(factory): read what became of an issue in one place"
```

## Task 3: A Start reaches GitHub, and its labels begin the tasks

The start label on an issue stays the only way in. The leader's poller puts it on, on its next pass: first the comment on the umbrella issue, then the labels, because a label starts the work. Each one is noted on the record once it is on GitHub. When GitHub fails halfway, the next pass does the rest, and nothing is done twice.

Intake then meets a label of its own App, which it refuses today unless the broker recorded a handoff. It now accepts that label on an issue that the record covers, as the label of whoever pressed Start.

**Files:**
- Create: `internal/factory/project/starts.go`, `internal/factory/narrate/projects.go`
- Modify: `internal/projectstart/projectstart.go`, `internal/factory/project/poller.go`, `internal/factory/intake/issues.go`, `internal/factory/intake/projects.go`, `internal/app/factory.go`, `internal/app/factory_projects.go`, `AGENTS.md`, `website/content/docs/reference/components.md`, `website/content/docs/reference/project-crd.md`
- Test: `internal/factory/project/starts_test.go` (new), `internal/factory/project/record_test.go`, `internal/projectstart/projectstart_test.go`, `internal/factory/intake/projects_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/app/factory_projects_test.go`

**Interfaces:**
- Consumes: task 1's `Change`, `Covering` and the record; `(narrate.Narrator).PostOnce`, as it is
- Produces, in `internal/projectstart`: `Due(p *v1alpha1.Project) []v1alpha1.ProjectStartIssue`, `Labelled(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue, now time.Time)`, `Said(p *v1alpha1.Project, at metav1.Time)`
- Produces, in `internal/factory/project`: the interface `Forge` gains `RecentComments`, `Comment`, `AddLabels` and `Public`, which `*forge.GitHub` has; `Poller.Stopped func(context.Context) bool`; `(p *Poller) carry(ctx context.Context, ps *pass, pr *v1alpha1.Project) error`
- Produces, in `internal/factory/narrate`: `ProjectStarted(project string, s v1alpha1.ProjectStart, named []string, others int, roomsURL string) Event`
- Produces, in `internal/factory/intake`: `IssuePoller.Projects client.Reader`; `(p *IssuePoller) startedBy(ctx context.Context, cfg *config.Config, n int, last forge.LabelEvent) (*v1alpha1.TaskProject, string, error)`. A task it begins has `spec.project` and the label `LabelProject`

- [ ] **Step 1: Write the failing tests**

They make GitHub fail between the comment and the label, and between two labels. They also check what the comment does not say: an issue of a private repository has no name there.

````diff
--- a/internal/app/factory_projects_test.go
+++ b/internal/app/factory_projects_test.go
@@ -14,5 +14,5 @@ import (
 func TestProjectPollerWiring(t *testing.T) {
 	log := slog.New(slog.DiscardHandler)
-	p := projectPoller(&config.Config{}, newRepoConns(log), func(string) bool { return true }, nil, nil, "agent-system", nil, nil, log)
+	p := projectPoller(&config.Config{}, newRepoConns(log), func(string) bool { return true }, nil, nil, nil, "agent-system", nil, nil, log)
 	if !p.NeedLeaderElection() {
 		t.Fatal("two replicas would write the same Projects")
--- a/internal/factory/intake/projects_test.go
+++ b/internal/factory/intake/projects_test.go
@@ -4,12 +4,19 @@ package intake
 
 import (
+	"context"
+	"errors"
 	"slices"
 	"strings"
 	"testing"
+	"time"
 
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/forge/forgetest"
 	"github.com/Smana/maku/internal/factory/narrate"
+	"github.com/Smana/maku/internal/projectstart"
 )
 
@@ -59,2 +66,104 @@ func TestProjectUmbrellaNeverBecomesATask(t *testing.T) {
 	}
 }
+
+// begun is project zrhrt6hq, in which sam started issues of this repository at t0.
+func begun(issues ...int32) *v1alpha1.Project {
+	p := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "zrhrt6hq", Namespace: "agent-system"},
+		Spec: v1alpha1.ProjectSpec{Repository: "Smana/cloud-native-ref", Issue: 412}}
+	var is []v1alpha1.ProjectStartIssue
+	for _, n := range issues {
+		is = append(is, v1alpha1.ProjectStartIssue{Repository: "smana/cloud-native-ref", Issue: n})
+	}
+	projectstart.Begin(p, "Smana", t0, is, 15_000_000)
+	return p
+}
+
+// The factory App's label starts nothing by itself. On an issue that a project's Start covers, it is the label of
+// whoever pressed Start: the record in the Project says so, and nothing on GitHub does.
+func TestAProjectsStartBeginsATask(t *testing.T) {
+	for name, tc := range map[string]struct {
+		given func(p *IssuePoller, f *forgetest.Fake, pr *v1alpha1.Project)
+		want  string // the task, or why there is none
+	}{
+		"a covered issue": {nil, "github:Smana in zrhrt6hq"},
+		"with a workflow chosen for it": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Labels: []string{"factory/ready", "workflow:careful"}})
+		}, "github:Smana in zrhrt6hq under careful"},
+		"edited before the Start": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(-time.Minute)})
+		}, "github:Smana in zrhrt6hq"},
+		"edited since the Start": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute)})
+		}, "edited_after_label"},
+		"an issue the Start does not name": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
+			pr.Status.Record.Starts[0].Issues[0].Issue = 414
+		}, "unauthorised_labeller"},
+		"another repository's issue 413": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
+			pr.Status.Record.Starts[0].Issues[0].Repository = "Smana/maku"
+		}, "unauthorised_labeller"},
+		"a stopped project":               {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) { projectstart.Stop(pr, "Smana", t0) }, "unauthorised_labeller"},
+		"after a rebuild, with no record": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) { pr.Status.Record = nil }, "unauthorised_labeller"},
+		"someone who may not start tasks here": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
+			pr.Status.Record.Starts[0].By = "someone"
+		}, "unauthorised_labeller"},
+		"someone who cannot write here any more": {func(p *IssuePoller, _ *forgetest.Fake, _ *v1alpha1.Project) {
+			p.CanWrite = func(context.Context, string) (bool, error) { return false, nil }
+		}, "unauthorised_labeller"},
+		"the label of someone else": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetEvents(413, forge.LabelEvent{Actor: "someone", Label: "factory/ready", At: t0.Add(time.Minute)})
+		}, "unauthorised_labeller"},
+		"with projects off": {func(p *IssuePoller, _ *forgetest.Fake, _ *v1alpha1.Project) {
+			p.Cfg.(*config.Config).Projects.Label = ""
+		}, "unauthorised_labeller"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := forgetest.NewFake()
+			f.SetEvents(413, forge.LabelEvent{Actor: factoryBot, Label: "factory/ready", At: t0.Add(2 * time.Minute)})
+			f.SetLabeled("factory/ready", forge.Item{Number: 413})
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim"})
+			pr := begun(413)
+			p, c := poller(t, f)
+			p.Cfg.(*config.Config).Projects.Label = "maku/project"
+			p.Projects, p.Now = c, func() time.Time { return t0.Add(time.Hour) }
+			if tc.given != nil {
+				tc.given(p, f, pr)
+			}
+			if err := c.Create(t.Context(), pr); err != nil {
+				t.Fatal(err)
+			}
+			if err := p.Poll(t.Context()); err != nil {
+				t.Fatal(err)
+			}
+			got := strings.Join(f.Comments(413), "; ")
+			for _, tk := range tasks(t, c) {
+				got = tk.Spec.Source.RequestedBy
+				if by := tk.Spec.Project; by != nil && by.Start.Time.Equal(t0) && tk.Labels[v1alpha1.LabelProject] == by.Name {
+					got += " in " + by.Name
+				}
+				if in := tk.Spec.Intake; in != nil {
+					got += " under " + in.Profile
+				}
+			}
+			want := tc.want
+			if !strings.HasPrefix(want, "github:") {
+				want = narrate.Refused(413, tc.want, t0.Add(2*time.Minute)).Body
+				got, _, _ = strings.Cut(got, "\n\n<!--")
+			}
+			if got != want || !slices.Equal(f.Removed(413), []string{"factory/ready"}) {
+				t.Fatalf("got  %s\nwant %s, and the label gone: %q", got, want, f.Removed(413))
+			}
+		})
+	}
+}
+
+// No answer is no refusal: the label waits while the Projects or the person's access cannot be read.
+func TestAProjectsStartWaitsForAnAnswer(t *testing.T) {
+	f := forgetest.NewFake()
+	labelled(f, 413, factoryBot)
+	p, c := poller(t, f, begun(413))
+	p.Cfg.(*config.Config).Projects.Label = "maku/project"
+	p.Projects, p.CanWrite = c, func(context.Context, string) (bool, error) { return false, errors.New("502") }
+	if err := p.Poll(t.Context()); err == nil || len(tasks(t, c)) != 0 || len(f.Removed(413)) != 0 {
+		t.Fatalf("err %v, %d tasks, removed %q", err, len(tasks(t, c)), f.Removed(413))
+	}
+}
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -941,4 +941,5 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"PublishRejected":          {PublishRejected(7, "3buqdlot", "daily_task_cap", now), ClassChanged},
 		"NeedsAuthor":              {NeedsAuthor(tk, "Which command?", "Use task check", []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
+		"ProjectStarted":           {ProjectStarted("zrhrt6hq", v1alpha1.ProjectStart{By: "smana", At: metav1.NewTime(now)}, nil, 0, "https://rooms.example"), ClassChanged},
 		"DependencyLost":           {DependencyLost(tk, []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
 		"SplitProposed":            {SplitProposed(tk, "too wide", []string{"part 1", "part 2"}, []string{"smana"}, "https://rooms.example"), ClassNeedsYou},
--- a/internal/factory/project/record_test.go
+++ b/internal/factory/project/record_test.go
@@ -79,6 +79,5 @@ func TestPollKeepsTheRecord(t *testing.T) {
 // Someone presses Start while a pass reads GitHub: the pass writes its mirror beside the new record.
 func TestAPassAndAStartLoseNothingOfEachOther(t *testing.T) {
-	r := sso(t)
-	r.poll()
+	r := startable(t)
 	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0))
 	forges, pressed := r.p.Forges, false
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/starts_test.go
@@ -0,0 +1,195 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"context"
+	"errors"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// startable is sso's rig with what a Start needs of the config, and three open issues: two of acme/platform, one of
+// acme/web.
+func startable(t *testing.T) *rig {
+	t.Helper()
+	r := sso(t)
+	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel}, FactoryLogin: "maku-factory[bot]", RoomsURL: "https://maku.example",
+		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}},
+		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}},
+		Repositories:    []config.Repository{{Name: "acme/platform", TriggerLabel: "factory/ready"}, {Name: "acme/web", TriggerLabel: "maku/go"}}}
+	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0), sub("acme/web", 7, 0))
+	for _, f := range r.gh {
+		f.Author = "maku-factory[bot]"
+		f.SetPublic(true)
+	}
+	r.poll()
+	return r
+}
+
+// press is a Start of issues by sam, for $15.
+func (r *rig) press(issues ...v1alpha1.ProjectStartIssue) v1alpha1.ProjectStart {
+	r.t.Helper()
+	var start v1alpha1.ProjectStart
+	if err := Change(r.t.Context(), r.c, r.must("acme/platform", 412), func(p *v1alpha1.Project) error {
+		start = *projectstart.Begin(p, "sam", r.now, issues, 15*usd)
+		return nil
+	}); err != nil {
+		r.t.Fatal(err)
+	}
+	return start
+}
+
+func issue(repo string, n int32) v1alpha1.ProjectStartIssue {
+	return v1alpha1.ProjectStartIssue{Repository: repo, Issue: n}
+}
+
+// wrote is what the pass left on GitHub: the labels of each issue, then the umbrella's comments, markers off.
+func (r *rig) wrote() string {
+	var out []string
+	for _, i := range []v1alpha1.ProjectStartIssue{issue("acme/platform", 413), issue("acme/platform", 414), issue("acme/web", 7)} {
+		if l := r.gh[i.Repository].Added(int(i.Issue)); len(l) > 0 {
+			out = append(out, i.Repository+": "+strings.Join(l, " "))
+		}
+	}
+	for _, c := range r.gh["acme/platform"].Comments(412) {
+		text, _, _ := strings.Cut(c, "\n\n<!--")
+		out = append(out, text)
+	}
+	return strings.Join(out, "; ")
+}
+
+const pageLink = "[The project page](https://maku.example/projects/"
+
+func TestAStartReachesGitHubOnce(t *testing.T) {
+	r := startable(t)
+	r.press(issue("acme/platform", 413), issue("acme/web", 7))
+	r.after(time.Minute)
+	want := "acme/platform: factory/ready; acme/web: maku/go; @sam started #413 and acme/web#7, with up to $15.00. Each one runs once everything " +
+		"it waits for is done. " + pageLink + id("acme/platform", 412) + ") says what that is."
+	if got := r.wrote(); got != want {
+		t.Fatalf("got  %s\nwant %s", got, want)
+	}
+	st := r.must("acme/platform", 412).Status.Record.Starts[0]
+	if !st.Said || st.Issues[0].LabelledAt == nil || st.Issues[1].LabelledAt == nil {
+		t.Fatalf("the record does not say so: %+v", st)
+	}
+	version := r.must("acme/platform", 412).ResourceVersion
+	r.after(time.Second)
+	if got := r.wrote(); got != want || r.must("acme/platform", 412).ResourceVersion != version {
+		t.Fatalf("a second pass wrote again: %s", got)
+	}
+
+	// An amount added later is said too, and labels nothing: an issue added since needs its own Start.
+	r.press()
+	r.after(time.Minute)
+	if got := strings.TrimPrefix(r.wrote(), want+"; "); got != "@sam added $15.00 to this project's amount. "+pageLink+id("acme/platform", 412)+") says what is left." {
+		t.Fatalf("an added amount: %s", got)
+	}
+}
+
+// halfway is a GitHub that refuses the comments or the labels of one repository.
+type halfway struct {
+	Forge
+	comments, labels bool
+}
+
+func (h *halfway) Comment(ctx context.Context, n int, body string) error {
+	if h.comments {
+		return errors.New("502")
+	}
+	return h.Forge.Comment(ctx, n, body)
+}
+
+func (h *halfway) AddLabels(ctx context.Context, n int, labels ...string) error {
+	if h.labels {
+		return errors.New("502")
+	}
+	return h.Forge.AddLabels(ctx, n, labels...)
+}
+
+// GitHub fails halfway: the next pass does what is missing, and nothing twice. The labels come last, since they
+// start the work.
+func TestAStartThatGitHubFailsHalfway(t *testing.T) {
+	r := startable(t)
+	h := map[string]*halfway{}
+	forges := r.p.Forges
+	for repo := range r.gh {
+		f, _ := forges(repo)
+		h[repo] = &halfway{Forge: f}
+	}
+	r.p.Forges = func(repo string) (Forge, bool) { f, ok := h[repo]; return f, ok }
+	r.press(issue("acme/platform", 413), issue("acme/web", 7))
+
+	h["acme/platform"].comments = true
+	r.after(time.Minute)
+	if got := r.wrote(); got != "" || r.m.results[resultError] != 1 {
+		t.Fatalf("no comment yet, so no label: %q, %v", got, r.m.results)
+	}
+	h["acme/platform"].comments, h["acme/web"].labels = false, true
+	r.after(time.Minute)
+	if got := r.wrote(); !strings.HasPrefix(got, "acme/platform: factory/ready; @sam started ") {
+		t.Fatalf("one repository refuses its label: %q", got)
+	}
+	h["acme/web"].labels = false
+	r.after(time.Minute)
+	if got := r.wrote(); !strings.HasPrefix(got, "acme/platform: factory/ready; acme/web: maku/go; @sam started ") || strings.Count(got, "@sam") != 1 {
+		t.Fatalf("the rest: %q", got)
+	}
+}
+
+func TestWhatAStartDoesNotLabel(t *testing.T) {
+	for name, given := range map[string]func(r *rig){
+		"while every start is stopped": func(r *rig) { r.p.Stopped = func(context.Context) bool { return true } },
+		"once its umbrella is closed": func(r *rig) {
+			r.gh["acme/platform"].SetLabeled(projectLabel)
+			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: r.now})
+		},
+		"once it was stopped": func(r *rig) {
+			if err := Change(r.t.Context(), r.c, r.must("acme/platform", 412), func(p *v1alpha1.Project) error { projectstart.Stop(p, "sam", r.now); return nil }); err != nil {
+				r.t.Fatal(err)
+			}
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			r := startable(t)
+			r.press(issue("acme/platform", 413))
+			given(r)
+			r.after(time.Minute)
+			if got := r.wrote(); got != "" {
+				t.Fatalf("wrote %q", got)
+			}
+		})
+	}
+}
+
+// Whoever reads the umbrella issue may not be able to read the other repositories.
+func TestTheCommentNamesNoPrivateIssue(t *testing.T) {
+	r := startable(t)
+	r.gh["acme/web"].SetPublic(false)
+	r.press(issue("acme/platform", 413), issue("acme/web", 7))
+	r.press()
+	r.press(issue("acme/platform", 414))
+	r.after(time.Minute)
+	comments := r.gh["acme/platform"].Comments(412)
+	page := pageLink + id("acme/platform", 412)
+	for i, want := range []string{
+		"@sam started #413 and 1 issue in another repository. Each one runs once everything it waits for is done. " + page + ") says what that is, and the amount.",
+		"@sam added to this project's amount. " + page + ") says what is left.",
+		"@sam started #414, with up to $15.00. It runs once everything it waits for is done. " + page + ") says what that is.",
+	} {
+		if len(comments) <= i || !strings.HasPrefix(comments[i], want+"\n\n<!--") {
+			t.Fatalf("comment %d of %q\nwant %s", i, comments, want)
+		}
+	}
+	if slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "acme/web") }) {
+		t.Fatalf("a private repository is named: %q", comments)
+	}
+}
--- a/internal/projectstart/projectstart_test.go
+++ b/internal/projectstart/projectstart_test.go
@@ -220,4 +220,46 @@ func TestStartable(t *testing.T) {
 }
 
+// The start label goes once on each issue that a Start covers, in the project's order, while nobody works on it.
+func TestDue(t *testing.T) {
+	first := at(0)
+	merged, parent := member(3), member(4)
+	merged.Work, parent.Parent = v1alpha1.WorkDone, true
+	p := seen(member(1), member(2, v1alpha1.ProjectTask{Name: "aaaaaaa2"}), merged, parent,
+		member(5, v1alpha1.ProjectTask{Name: "aaaaaaa5", Start: first, Waiting: true}), member(6, v1alpha1.ProjectTask{Name: "aaaaaaa6", Start: first, Ended: true}),
+		member(7, v1alpha1.ProjectTask{Name: "aaaaaaa7", Ended: true}), member(8), member(9))
+	due := func() string {
+		var out []string
+		for _, i := range Due(p) {
+			out = append(out, fmt.Sprint(i.Issue))
+		}
+		return strings.Join(out, " ")
+	}
+	if got := due(); got != "" {
+		t.Fatalf("a project nobody started: %s", got)
+	}
+	Begin(p, "sam", t0, issues(1, 2, 3, 4, 5, 6, 7, 8), 40*usd)
+	if got := due(); got != "1 7 8" {
+		t.Fatalf("due = %s, want 1, 7 whose task ended before the Start, and 8: 2 is worked on by hand, 3 is done, 4 is a parent, "+
+			"5 and 6 had their task from this Start, 9 is not in it", got)
+	}
+	Labelled(p, issues(1, 8), t0.Add(time.Minute))
+	Labelled(p, issues(1), t0.Add(time.Hour))
+	if got := due(); got != "7" {
+		t.Fatalf("after two labels: %s", got)
+	}
+	if at := p.Status.Record.Starts[0].Issues[0].LabelledAt; !at.Time.Equal(t0.Add(time.Minute)) {
+		t.Fatalf("#1 was labelled at %s, want the first time", at)
+	}
+	p.Status.Members[7].State, p.Status.Members[6].State = v1alpha1.ProjectClosed, v1alpha1.ProjectClosed
+	if got := due(); got != "" {
+		t.Fatalf("a closed issue is due: %s", got)
+	}
+	p.Status.Members[6].State = v1alpha1.ProjectOpen
+	Stop(p, "sam", t0.Add(time.Hour))
+	if got := due(); got != "" {
+		t.Fatalf("a stopped project: %s", got)
+	}
+}
+
 // A Start covers the repositories where whoever presses it may start tasks. The others wait for someone who may.
 func TestNext(t *testing.T) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectstart ./internal/factory/project ./internal/factory/narrate ./internal/factory/intake ./internal/app -run 'Project|Start|Due|Comment|APass|EveryNarration' -count=1
```

Expected: the five builds fail, with `undefined: Due`, `h.Forge.AddLabels undefined (type Forge has no field or method AddLabels)`, `undefined: ProjectStarted`, `p.Projects undefined (type *IssuePoller has no field or method Projects)` and `too many arguments in call to projectPoller`.

- [ ] **Step 3: Take the record to GitHub**

Whoever reads the umbrella issue may not be able to read the other repositories. So the comment names the issues of its own repository and of public ones, and counts the others. When it has to count some, it leaves the amount to the page too: a total would tell something of the issues it does not name.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/narrate/projects.go
@@ -0,0 +1,43 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package narrate
+
+import (
+	"fmt"
+	"strings"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// ProjectStarted says on project's umbrella issue that someone started issues of it, and with how much, or added to
+// its amount. named are the issues that every reader of the umbrella may know of. others counts the rest: with one of
+// those the amount stays on the project's page, which shows each reader what they may read.
+func ProjectStarted(project string, s v1alpha1.ProjectStart, named []string, others int, roomsURL string) Event {
+	page := fmt.Sprintf("[The project page](%s/projects/%s) says ", strings.TrimSuffix(roomsURL, "/"), project)
+	e := Event{Key: fmt.Sprintf("project-start-%d", s.At.Unix()), Class: ClassChanged}
+	switch {
+	case len(s.Issues) == 0 && others > 0:
+		e.Body = fmt.Sprintf("@%s added to this project's amount. %swhat is left.", s.By, page)
+		return e
+	case len(s.Issues) == 0:
+		e.Body = fmt.Sprintf("@%s added %s to this project's amount. %swhat is left.", s.By, USD(s.AmountMicroUSD), page)
+		return e
+	}
+	amount, tail := ", with up to "+USD(s.AmountMicroUSD), "what that is."
+	switch {
+	case others == 1:
+		named = append(named[:len(named):len(named)], "1 issue in another repository")
+	case others > 1:
+		named = append(named[:len(named):len(named)], fmt.Sprintf("%d issues of other repositories", others))
+	}
+	if others > 0 {
+		amount, tail = "", "what that is, and the amount."
+	}
+	each := "Each one"
+	if len(s.Issues) == 1 {
+		each = "It"
+	}
+	e.Body = fmt.Sprintf("@%s started %s%s. %s runs once everything it waits for is done. %s%s", s.By, projectwire.AndList(named), amount, each, page, tail)
+	return e
+}
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -42,5 +42,5 @@ const maxReadsPerPass = 60
 var errNoForge = errors.New("project: no forge for the repository")
 
-// Forge is what the poller reads on one repository. *forge.GitHub implements it.
+// Forge is what the poller reads and writes on one repository. *forge.GitHub implements it.
 type Forge interface {
 	dependency.Forge
@@ -48,4 +48,9 @@ type Forge interface {
 	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
 	Blockers(ctx context.Context, ids []string) (map[string][]forge.Blocker, error)
+	// What a Start takes to GitHub (starts.go).
+	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
+	Comment(ctx context.Context, number int, body string) error
+	AddLabels(ctx context.Context, number int, labels ...string) error
+	Public(ctx context.Context) (bool, error)
 }
 
@@ -71,4 +76,6 @@ type Poller struct {
 	// Projects reads and writes Projects: an uncached client, so no informer needs the CRD.
 	Projects client.Client
+	// Stopped is the stop of the whole factory: while it holds, no Start reaches GitHub. nil never holds.
+	Stopped func(context.Context) bool
 	// Namespace is where Tasks and Projects live.
 	Namespace string
@@ -109,4 +116,5 @@ type pass struct {
 	reads  int // GraphQL reads so far
 	failed int // GraphQL reads that failed
+	labels int // start labels put on so far
 }
 
@@ -331,4 +339,8 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 		}
 	}
+	if err := p.carry(ctx, ps, pr); err != nil {
+		p.log().Warn("a project's start is not all on GitHub yet", "project", pr.Name, "err", err)
+		return resultError
+	}
 	if built.Truncated > 0 {
 		return resultTruncated
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/starts.go
@@ -0,0 +1,114 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"slices"
+	"strings"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/narrate"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// maxLabels is how many start labels one pass puts on, over every project: GitHub asks for at most 80 writes a
+// minute. The next pass does the rest.
+const maxLabels = 20
+
+// carry takes to GitHub what pr's record says and GitHub does not show yet: a comment on the umbrella issue for each
+// Start, then the start label on its issues. The label is last, since it starts the work. Each is noted on the
+// record once it is there, so what GitHub fails is left to the next pass, and nothing is done twice. A closed project
+// and the stop of the whole factory start nothing.
+func (p *Poller) carry(ctx context.Context, ps *pass, pr *v1alpha1.Project) error {
+	if pr.Status.Record == nil || pr.Status.State != v1alpha1.ProjectOpen || p.Stopped != nil && p.Stopped(ctx) {
+		return nil
+	}
+	for _, s := range slices.Clone(pr.Status.Record.Starts) {
+		if s.Said || s.Stopped != nil {
+			continue
+		}
+		if err := p.say(ctx, ps, pr, s); err != nil {
+			return err
+		}
+		if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
+			projectstart.Said(pr, s.At)
+			return nil
+		}); err != nil {
+			return fmt.Errorf("note a start's comment: %w", err)
+		}
+	}
+	var put []v1alpha1.ProjectStartIssue
+	var errs []error
+	for _, i := range projectstart.Due(pr) {
+		if ps.labels == maxLabels {
+			break
+		}
+		f, ok := p.Forges(i.Repository)
+		rc := ps.cfg.RepositoryFor(i.Repository)
+		if !ok || rc == nil {
+			errs = append(errs, errNoForge)
+			continue
+		}
+		ps.labels++
+		if err := f.AddLabels(ctx, int(i.Issue), rc.TriggerLabel); err != nil {
+			errs = append(errs, fmt.Errorf("put the start label on %s#%d: %w", i.Repository, i.Issue, err))
+			continue
+		}
+		put = append(put, i)
+	}
+	if len(put) > 0 {
+		if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
+			projectstart.Labelled(pr, put, ps.now)
+			return nil
+		}); err != nil {
+			errs = append(errs, fmt.Errorf("note the start labels: %w", err))
+		}
+	}
+	return errors.Join(errs...)
+}
+
+// say posts s on pr's umbrella issue, once. Whoever reads that issue may not be able to read the other repositories,
+// so only the public ones are named. An amount alone counts for every issue of the project.
+func (p *Poller) say(ctx context.Context, ps *pass, pr *v1alpha1.Project, s v1alpha1.ProjectStart) error {
+	f, ok := p.Forges(pr.Spec.Repository)
+	if !ok {
+		return errNoForge
+	}
+	about := s.Issues
+	if len(about) == 0 {
+		for _, m := range pr.Status.Members {
+			about = append(about, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
+		}
+	}
+	public := map[string]bool{}
+	var named []string
+	others := 0
+	for _, i := range about {
+		if strings.EqualFold(i.Repository, pr.Spec.Repository) {
+			named = append(named, fmt.Sprintf("#%d", i.Issue))
+			continue
+		}
+		open, known := public[i.Repository]
+		if !known {
+			of, ok := p.Forges(i.Repository)
+			if !ok {
+				return errNoForge
+			}
+			var err error
+			if open, err = of.Public(ctx); err != nil {
+				return fmt.Errorf("read who may see %s: %w", i.Repository, err)
+			}
+			public[i.Repository] = open
+		}
+		if open {
+			named = append(named, fmt.Sprintf("%s#%d", i.Repository, i.Issue))
+		} else {
+			others++
+		}
+	}
+	n := narrate.Narrator{Forge: f, Login: ps.cfg.FactoryLogin}
+	return n.PostOnce(ctx, int(pr.Spec.Issue), "project-"+pr.Name, narrate.ProjectStarted(pr.Name, s, named, others, ps.cfg.RoomsURL))
+}
--- a/internal/projectstart/projectstart.go
+++ b/internal/projectstart/projectstart.go
@@ -104,5 +104,5 @@ func Paused(p *v1alpha1.Project) bool {
 func Startable(p *v1alpha1.Project, i int) bool {
 	m := &p.Status.Members[i]
-	if m.State != v1alpha1.ProjectOpen || m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped || m.Project != "" || m.Parent {
+	if !idle(m) {
 		return false
 	}
@@ -117,4 +117,10 @@ func Startable(p *v1alpha1.Project, i int) bool {
 }
 
+// idle reports whether m has work left that a task of its own would do: neither a project nor a parent, whose work
+// is in the issues under it.
+func idle(m *v1alpha1.ProjectMember) bool {
+	return m.State == v1alpha1.ProjectOpen && m.Work != v1alpha1.WorkDone && m.Work != v1alpha1.WorkDropped && m.Project == "" && !m.Parent
+}
+
 // speaks is the Start that still speaks for m. One does until the task it began ends, or until its label brought
 // none: an issue whose task ended with its work not done needs a Start of its own.
@@ -139,4 +145,43 @@ func speaks(p *v1alpha1.Project, m *v1alpha1.ProjectMember) *v1alpha1.ProjectSta
 }
 
+// Due are the issues of p whose start label is still to be put on, in the project's order: a Start covers them and has
+// begun no task on them, they have work left, and nobody works on them.
+func Due(p *v1alpha1.Project) []v1alpha1.ProjectStartIssue {
+	var out []v1alpha1.ProjectStartIssue
+	for i := range p.Status.Members {
+		m := &p.Status.Members[i]
+		s := Covering(p.Status.Record, m.Repository, m.Issue)
+		if s == nil || !idle(m) || entry(s, m.Repository, m.Issue).LabelledAt != nil {
+			continue
+		}
+		if !slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended || t.Start.Equal(&s.At) }) {
+			out = append(out, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
+		}
+	}
+	return out
+}
+
+// Labelled notes on p that issues have had their start label since now.
+func Labelled(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue, now time.Time) {
+	for _, i := range issues {
+		if s := Covering(p.Status.Record, i.Repository, i.Issue); s != nil {
+			if e := entry(s, i.Repository, i.Issue); e.LabelledAt == nil {
+				at := metav1.NewTime(now.UTC().Truncate(time.Second))
+				e.LabelledAt = &at
+			}
+		}
+	}
+}
+
+// Said notes on p that the umbrella issue has the comment of the Start at at.
+func Said(p *v1alpha1.Project, at metav1.Time) {
+	rec := recordOf(p)
+	for i := range rec.Starts {
+		if rec.Starts[i].At.Equal(&at) {
+			rec.Starts[i].Said = true
+		}
+	}
+}
+
 // Next is what a Start pressed now would cover, in the project's order: the issues of the repositories where may
 // says its author may start tasks, and the most they may spend together. others counts those that wait for
````

- [ ] **Step 4: Begin the tasks**

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -928,5 +928,5 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 			Repository: name, Demo: cfg.Demo, Errors: m, Skills: m, Log: log.With("repository", name), Stopped: stopped, Owned: fenced.Owned, Ledger: ledgers,
 			CanWrite:      func(ctx context.Context, login string) (bool, error) { return perms.CanWrite(ctx, name, login) },
-			HandoffStarts: handoffStarts(broker), Logins: logins,
+			HandoffStarts: handoffStarts(broker), Logins: logins, Projects: ledgers,
 			Proposal: proposal, Redact: redactor, Breaker: breaker}, true
 	}}
@@ -939,5 +939,5 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 		notifyProjectUpdated = broker.ProjectUpdated
 	}
-	runnables = append(runnables, projectPoller(live, conns, fenced.Owned, mgr.GetClient(), ledgers, ns, notifyProjectUpdated, m, log))
+	runnables = append(runnables, projectPoller(live, conns, fenced.Owned, stopped, mgr.GetClient(), ledgers, ns, notifyProjectUpdated, m, log))
 	// #784 (D11): leader-only poller answering factory/ready once on unserved or fence-missing repositories.
 	runnables = append(runnables, &intake.Unserved{
--- a/internal/app/factory_projects.go
+++ b/internal/app/factory_projects.go
@@ -18,5 +18,5 @@ import (
 // come from the manager's cache; Projects go through live, an uncached client: no informer is
 // started for the kind, so a cluster whose CRD chart is older still starts the factory.
-func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool, tasks client.Reader, live client.Client,
+func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool, stopped func(context.Context) bool, tasks client.Reader, live client.Client,
 	namespace string, notify func(ctx context.Context, project, repository, state string) error, m *fmetrics.Set, log *slog.Logger) *project.Poller {
 	return &project.Poller{Cfg: cfg, Repositories: conns.names,
@@ -28,5 +28,5 @@ func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool,
 			return c.gh, true
 		},
-		Owned: owned, Tasks: tasks, Projects: live, Namespace: namespace, Now: time.Now, Metrics: m,
+		Owned: owned, Stopped: stopped, Tasks: tasks, Projects: live, Namespace: namespace, Now: time.Now, Metrics: m,
 		NotifyProjectUpdated: notify,
 		Log:                  log.With("poller", "projects")}
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -117,4 +117,7 @@ type IssuePoller struct {
 	HandoffStarts HandoffStarts
 	Logins        Logins
+	// Projects reads the Projects live: the App's label on an issue that a project's Start covers is the label of
+	// whoever pressed Start. nil confirms none.
+	Projects client.Reader
 	// Owned is v2 D7's fence: whether the repository's default branch names this factory. Not
 	// owned, the poller still honours stops and the control issue, and starts nothing; nil owns
@@ -390,6 +393,7 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		return rc.MayStart(login, cfg.Budgets) && !forge.SameLogin(login, cfg.FactoryLogin)
 	})
-	requester := last.Actor
+	requester, approved := last.Actor, last.At
 	var handoff *handoffConfirmation
+	var project *v1alpha1.TaskProject
 	if !ok && rc.WriteStartsConfigured() && !rc.WriteStarts(cfg.Budgets) && !rc.IsMaintainer(last.Actor) &&
 		!forge.SameLogin(last.Actor, cfg.FactoryLogin) {
@@ -404,4 +408,8 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 			return p.refuse(ctx, cfg, n, last, "unauthorised_labeller")
 		}
+	} else if by, login, err := p.startedBy(ctx, cfg, n, last); err != nil {
+		return err // no answer is no refusal either
+	} else if by != nil {
+		project, requester, approved = by, login, by.Start.Time
 	} else {
 		// Broker-confirmed handoff: the factory App's label on an issue the broker filed for a
@@ -439,5 +447,5 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		return p.refuse(ctx, cfg, n, last, reasonProjectUmbrella)
 	}
-	if iss.LastEditedAt.After(last.At) || iss.TitleEditedAt.After(last.At) {
+	if iss.LastEditedAt.After(approved) || iss.TitleEditedAt.After(approved) {
 		return p.refuse(ctx, cfg, n, last, "edited_after_label") // R5: the body and the title are the snapshot
 	}
@@ -500,4 +508,10 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		t.Spec.Intake = &v1alpha1.TaskIntake{Profile: handoff.Workflow, Login: handoff.Login, StepUpShown: handoff.StepUpShown}
 	}
+	if project != nil {
+		t.Spec.Project, t.Labels[v1alpha1.LabelProject] = project, project.Name
+		if name := startedWorkflow(iss.Labels); name != "" {
+			t.Spec.Intake = &v1alpha1.TaskIntake{Profile: name, Login: requester}
+		}
+	}
 	var outcomes []string
 	if config.HasLabel(iss.Labels, LabelPlanFirst) {
--- a/internal/factory/intake/projects.go
+++ b/internal/factory/intake/projects.go
@@ -4,8 +4,14 @@ package intake
 
 import (
+	"context"
+	"fmt"
 	"strings"
 
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/projectstart"
 )
 
@@ -27,2 +33,40 @@ func projectUmbrella(cfg *config.Config, iss forge.Issue) bool {
 	return false
 }
+
+// startedBy is the project's Start that the factory App's label on issue n carries out, and who pressed it. It is nil
+// when no Start covers the issue, or when they may not start tasks here any more: that label is then refused like
+// any other of the App's. The one proof is the record in the Project's status, which only the factory writes. The
+// label, the issue and its comments prove nothing, so what a rebuilt cluster finds on GitHub starts nothing.
+func (p *IssuePoller) startedBy(ctx context.Context, cfg *config.Config, n int, last forge.LabelEvent) (*v1alpha1.TaskProject, string, error) {
+	rc := p.repo(cfg)
+	if p.Projects == nil || !cfg.Projects.Enabled() || cfg.FactoryLogin == "" || !forge.SameLogin(last.Actor, cfg.FactoryLogin) {
+		return nil, "", nil
+	}
+	var l v1alpha1.ProjectList
+	if err := p.Projects.List(ctx, &l, client.InNamespace(p.Namespace)); err != nil {
+		return nil, "", fmt.Errorf("list projects: %w", err)
+	}
+	for i := range l.Items {
+		s := projectstart.Covering(l.Items[i].Status.Record, rc.Name, int32(n)) //nolint:gosec // an issue number, GitHub's int32
+		if s == nil || !rc.MayStart(s.By, cfg.Budgets) {
+			continue
+		}
+		if w, err := p.writer(ctx, s.By); err != nil {
+			return nil, "", err
+		} else if w {
+			return &v1alpha1.TaskProject{Name: l.Items[i].Name, Start: s.At}, s.By, nil
+		}
+	}
+	return nil, "", nil
+}
+
+// startedWorkflow is the workflow a label names on a project's issue, "" for none. The page showed it, with its
+// ceiling, to whoever pressed Start: the choice is theirs, whoever put the label on.
+func startedWorkflow(labels []string) string {
+	const prefix = "workflow:"
+	for _, l := range labels {
+		if len(l) >= len(prefix) && strings.EqualFold(l[:len(prefix)], prefix) {
+			if name := strings.ToLower(l[len(prefix):]); workflowName.MatchString(name) {
+				return name
+			}
+		}
+	}
+	return ""
+}
````

- [ ] **Step 5: Say it in the reference**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -216,5 +216,5 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Entry | `cmd/maku-factory` | the binary; `FACTORY_CONFIG`, `POD_NAMESPACE` |
 | Entry | `internal/factory/config` | the factory's config file: strict decode, defaults, validation, its hash |
-| Intake | `internal/factory/intake` | the issue poller: maintainer labels, snapshots, dedup, stop labels |
+| Intake | `internal/factory/intake` | the issue poller: maintainer labels, the App's own on an issue that a project's Start or a confirmed handoff covers, snapshots, dedup, stop labels |
 | Intake | `internal/factory/sanitize`, `internal/factory/taskid` | untrusted text defused to a fixpoint; task names and room ids |
 | Intake | `internal/factory/fence` | the single-owner fence: a repository is acted on only by the factory its default branch's `.github/maku.yaml` names |
@@ -229,5 +229,5 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Tasks | `internal/factory/ledger` | the budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
 | Tasks | `internal/factory/dependency` | whether the work on an issue is done, for what comes after it: merged, or closed as completed, and not reverted since, GitHub's own button included; one rule for a task that waits in the issue's repository (the reconciler) and for a project's issue that waits in another one (the project poller); reads only |
-| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), those of another repository checked for a revert too, beside the record of its Starts, which no pass loses (`Change`); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
+| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), those of another repository checked for a revert too, beside the record of its Starts, which no pass loses (`Change`); takes each Start to GitHub once, the comment on the umbrella first and the start labels last (`starts.go`); leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | a class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
 | Gate | `internal/factory/skillref` | the paths and `task`/`make` targets a skill cites, found or missing at a pull request's head; informs, never blocks |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -192,5 +192,5 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
 | Entry | `internal/factory/config` | The factory's config file: strict decode, defaults, validation, its hash |
 | Entry | `internal/factory/configsource` | The live config: the file merged with the `Factory`, `Repository`, `MergePolicy` and `Routine` objects, rebuilt on a watch event |
-| Intake | `internal/factory/intake` | The issue poller: maintainer labels, snapshots, dedup, stop labels |
+| Intake | `internal/factory/intake` | The issue poller: maintainer labels, the App's own on an issue that a project's Start or a confirmed handoff covers, snapshots, dedup, stop labels |
 | Intake | `internal/factory/sanitize`, `internal/factory/taskid` | Untrusted text defused to a fixpoint; task names and ids |
 | Intake | `internal/factory/fence` | The single-owner fence: a repository is acted on only by the factory its default branch's `.github/maku.yaml` names |
@@ -205,5 +205,5 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
 | Tasks | `internal/factory/ledger` | The budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
 | Tasks | `internal/factory/dependency` | Whether the work on an issue is done, for what comes after it: merged, or closed as completed, and not reverted since; one rule for a waiting task and for a project's issue that waits for another repository |
-| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them, each with what became of it and the issues it comes after; starts nothing, leader-only, bounded |
+| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them, each with what became of it and the issues it comes after; keeps the record of its Starts and takes each one to GitHub once, the start labels last; leader-only, bounded |
 | Tasks | `internal/factory/stages` | Ended tasks' per-stage costs and effects folded into the report `maku stages` prints, and a workflow's dry-run |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | A class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -12,8 +12,10 @@ refreshes it every `poll.projects`, and deletes it. Nobody else writes it. Sourc
 `api/factory/v1alpha1/project_types.go`.
 
-A project groups, orders and reports. It starts, stops and budgets nothing: each sub-issue becomes
-a task the usual way, when a maintainer labels it. A `Task` or a `Room` carries no project field;
-membership is read from GitHub's sub-issues, and the order from their "blocked by" links, on every
-pass.
+Membership is read from GitHub's sub-issues, and the order from their "blocked by" links, on every
+pass. A sub-issue becomes a task when a maintainer labels it, as any issue does, or when a
+[Start of the project](#the-record) names it: the leader then posts one comment on the umbrella issue,
+puts the start label on each issue (at most 20 a pass, over every project), and the issue poller
+makes a task of each, which names its Start in `spec.project`. A Start only ever begins a task: how a
+repository merges stays its own.
 
 ![Project Crd. GitHub: umbrella issue, + sub-issue tree; factory project poller; Tasks working, on the members; Project, (spec + status); broker; /projects, maku projects, --project, MCP rooms_list / inbox; GitHub: umbrella issue, + sub-issue tree to factory project poller: leader, every poll.projects; Tasks working, on the members to factory project poller: joined; and 2 more](/images/diagrams/docs-reference-project-crd-project-crd.svg)
@@ -122,5 +124,5 @@ Only the record proves that an issue was started: a label, a comment or an issue
 | The umbrella closes | Mirrored one last time, then `state: closed` and `closedAt`; deleted 30 days later |
 | The umbrella reopens with its label | `state: open` again, `closedAt` cleared |
-| The label is removed from an open umbrella, or the issue is deleted | Deleted on the next pass |
+| The label is removed from an open umbrella, or the issue is deleted | Deleted on the next pass, its record with it: after that, a new Start is needed |
 
 Setting `projects.label` back to nothing stops every read and write: the `Project` objects stay
````

- [ ] **Step 6: See them pass**

```bash
go test ./internal/projectstart ./internal/factory/project ./internal/factory/narrate ./internal/factory/intake ./internal/app -run 'Project|Start|Due|Comment|APass|EveryNarration' -count=1
```

- [ ] **Step 7: Commit**

```bash
git add internal/app internal/factory internal/projectstart AGENTS.md website/content/docs/reference
git commit -m "feat(factory): take a project's Start to GitHub"
```

## Task 4: A task starts when everything before it is done

One function, `awaitStart`, says whether a task may start, in the order of the table above. It runs once the task has its room, so the room can say what the task waits for. A task of no project goes through the same function and meets the rules it had.

A task asks about its own blockers only. So an issue that fails holds back what comes after it, and nothing else (PJ5).

**Files:**
- Create: `internal/factory/reconciler/projects.go`
- Modify: `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/reconciler.go`, `api/factory/v1alpha1/task_types.go`, `internal/envelope/payloads.go`, `internal/factory/reasons/reasons.go`, `internal/factory/narrate/narrate.go`, `internal/summary/runstatus.go`, `internal/summary/summary.go`, `internal/summary/waiting.go`, `internal/webhook/events.go`, `internal/chat/slack/acts.go`, `internal/humanapi/block.go`, `internal/humanapi/chatprojects.go`, `internal/humanapi/rooms.go`, `web/src/api.ts`, `web/src/controls.ts`, `web/src/needs.ts`, `web/src/rooms-table.ts`, `web/src/run-status.ts`, `web/src/summary.ts`, `website/content/docs/reference/api.md`, `website/content/docs/reference/event-envelope.md`, `website/content/docs/reference/narration.md`, `website/content/docs/reference/task-crd.md`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml` and its copy in `charts/agent-factory-crds/files/`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Test: `internal/factory/reconciler/projects_test.go` (new), `internal/envelope/payloads_test.go`, `internal/summary/summary_test.go`, `internal/summary/runstatus_cases.json`, `internal/webhook/events_test.go`, `internal/chat/slack/answer_test.go`, `internal/humanapi/block_test.go`, `internal/humanapi/chatprojects_test.go`, `internal/humanapi/rooms_list_test.go`, `web/test/needs.test.ts`, `web/test/room.test.ts`

**Interfaces:**
- Consumes: task 1's `StartOf` and `Paused`, task 2's `dependency.Issue`, and `projectorder.Order`
- Produces, in `internal/factory/reconciler`:
  - `(r *Reconciler) awaitStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error)`
  - `(r *Reconciler) heldByProject(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error)`, asked again in `Queued` before a run that starts the issue anew
  - `(r *Reconciler) project(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.Project, error)`: a task's project, read live, nil for none
  - `comesAfter(pr *v1alpha1.Project, t *v1alpha1.Task) (own []int, others []dependency.Issue)`: GitHub's links and the older hidden line, read in one place
  - `(r *Reconciler) blockers(ctx context.Context, t *v1alpha1.Task) ([]dependency.Issue, error)`: what the task came after
  - `ReasonProjectStopped = "project_stopped"`
- Produces: `v1alpha1.WaitsFor` gains `Repository string`, and its `Why` may be `circle` or `hidden`; `envelope.WaitsForFact` gains `Elsewhere bool`; in `internal/summary`, `AwaitedWords(w envelope.WaitsForFact) string` and `AnywayWords(w envelope.WaitsForFact) string`; in `web/src/run-status.ts`, `interface WaitsFor { issue?: number; why: string; elsewhere?: boolean; behind?: number; url?: string }`, `awaitedWords(w: WaitsFor): string` and `anywayWords(w?: WaitsFor): string`
- **Start anyway** says with the last pair what the task no longer waits for: "#12 or any other issue". Where the room may not name the issue, it says "any other issue" and nothing more

- [ ] **Step 1: Write the failing tests**

`TestWhenAProjectsIssueStarts` has a case for each row of the table and for what surrounds it: a rebuilt cluster without the record, a project that is gone, an issue taken out of the umbrella, a mirror that could not be read.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/projects_test.go
@@ -0,0 +1,360 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"fmt"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"k8s.io/apimachinery/pkg/types"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+const home, projectID = "Smana/cloud-native-ref", "zrhrt6hq"
+
+// pressed is when sam pressed Start on the test project.
+var pressed = now.Add(-time.Hour)
+
+// member is issue n of the project, open, after the issues its links name.
+func member(n int32, after ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
+	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, BlockedBy: after}
+}
+
+func after(n int32) v1alpha1.ProjectBlocker {
+	return v1alpha1.ProjectBlocker{Repository: home, Issue: n}
+}
+
+// elsewhere is issue 7 of another repository, as the project's poller read it.
+func elsewhere(work string) v1alpha1.ProjectBlocker {
+	return v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: 7, Work: work}
+}
+
+// started is a project of members, and the Start that names them all.
+func started(members ...v1alpha1.ProjectMember) *v1alpha1.Project {
+	pr := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: projectID, Namespace: "agent-system"},
+		Spec: v1alpha1.ProjectSpec{Repository: home, Issue: 10}, Status: v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen, Members: members,
+			Conditions: []metav1.Condition{{Type: v1alpha1.ConditionProjectSynced, Status: metav1.ConditionTrue}}}}
+	var issues []v1alpha1.ProjectStartIssue
+	for _, m := range members {
+		issues = append(issues, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
+	}
+	projectstart.Begin(pr, "sam", pressed, issues, 100_000_000)
+	return pr
+}
+
+// projectRig is a rig with pr, its issues open on GitHub, and the task that its Start began on each.
+func projectRig(t *testing.T, pr *v1alpha1.Project) *rig {
+	t.Helper()
+	g := newRig(t, pr)
+	g.r.Cfg.Current().Projects.Label = "maku/project"
+	for _, m := range pr.Status.Members {
+		iss := forge.Issue{Number: int(m.Issue), State: "OPEN", Title: "A change", Body: "## Acceptance check\n- tests pass"}
+		g.f.SetIssue(iss)
+		tk := issueTask(projectTask(m.Issue), int(m.Issue), forge.SnapshotRaw(iss))
+		tk.Spec.Source.ContentSHA256 = forge.SnapshotSHA256(iss)
+		tk.Spec.Project, tk.Labels = &v1alpha1.TaskProject{Name: pr.Name, Start: metav1.NewTime(pressed)}, map[string]string{v1alpha1.LabelProject: pr.Name}
+		if err := g.c.Create(t.Context(), tk); err != nil {
+			t.Fatal(err)
+		}
+	}
+	return g
+}
+
+// projectTask names the task of an issue below 100: a name holds no digit above 7.
+func projectTask(issue int32) string {
+	return "issue2" + string('a'+issue/10) + string('a'+issue%10)
+}
+
+// project changes the stored project.
+func (g *rig) project(t *testing.T, change func(pr *v1alpha1.Project)) {
+	t.Helper()
+	var pr v1alpha1.Project
+	if err := g.c.Get(t.Context(), types.NamespacedName{Namespace: "agent-system", Name: projectID}, &pr); err != nil {
+		t.Fatal(err)
+	}
+	change(&pr)
+	if err := g.c.Update(t.Context(), &pr); err != nil {
+		t.Fatal(err)
+	}
+}
+
+func pause(pr *v1alpha1.Project)   { projectstart.Pause(pr, "sam", now) }
+func resume(pr *v1alpha1.Project)  { projectstart.Resume(pr) }
+func stopped(pr *v1alpha1.Project) { projectstart.Stop(pr, "sam", now) }
+
+// stands is where tk is, and what it waits for.
+func stands(tk *v1alpha1.Task) string {
+	out := strings.TrimSpace(tk.Status.Phase + " " + tk.Status.Reason)
+	if w := tk.Status.WaitsFor; w != nil {
+		out += ":"
+		if w.Issue > 0 {
+			out += fmt.Sprintf(" %s#%d", w.Repository, w.Issue)
+		}
+		out += " " + w.Why
+	}
+	return out
+}
+
+// The task that a project's Start began runs once every row of the project's page holds: the first that does not is
+// what it waits for.
+func TestWhenAProjectsIssueStarts(t *testing.T) {
+	const (
+		runs    = "Implementing"
+		stop    = "Stopped project_stopped"
+		paused  = "Triaged waiting_project_paused"
+		waiting = "Triaged waiting_dependency: "
+	)
+	done := func(g *rig, n int) {
+		g.f.SetIssue(forge.Issue{Number: n, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now.Add(-30 * time.Minute)})
+	}
+	for name, tc := range map[string]struct {
+		members []v1alpha1.ProjectMember
+		given   func(t *testing.T, g *rig)
+		want    string // where the task of issue 13 stands
+	}{
+		"nothing comes before it": {[]v1alpha1.ProjectMember{member(13)}, nil, runs},
+		"the project was stopped": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) { g.project(t, stopped) }, stop},
+		"no record names its Start, after a rebuild": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
+			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Record = nil })
+		}, stop},
+		"the project is gone": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
+			if err := g.c.Delete(t.Context(), started()); err != nil {
+				t.Fatal(err)
+			}
+		}, stop},
+		"projects are off": {[]v1alpha1.ProjectMember{member(13)}, func(_ *testing.T, g *rig) { g.r.Cfg.Current().Projects.Label = "" }, stop},
+		"paused":           {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) { g.project(t, pause) }, paused},
+		"its umbrella issue is closed": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
+			g.project(t, func(pr *v1alpha1.Project) { pr.Status.State = v1alpha1.ProjectClosed })
+		}, paused},
+		"paused, and an issue comes first": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) { g.project(t, pause) }, paused},
+		"two issues wait for each other":   {[]v1alpha1.ProjectMember{member(12, after(13)), member(13, after(12))}, nil, waiting + "#12 circle"},
+		"an issue Maku can't see": {[]v1alpha1.ProjectMember{{Repository: home, Issue: 13, State: v1alpha1.ProjectOpen, HiddenBlockers: 1}}, nil,
+			waiting + "hidden"},
+		"an open issue comes first":  {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, nil, waiting + "#12 open"},
+		"done since the last mirror": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(_ *testing.T, g *rig) { done(g, 12) }, runs},
+		"dropped since":              {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, "Escalated dependency_dropped: #12 missing"},
+		"done, and a person reverted": {[]v1alpha1.ProjectMember{member(13, v1alpha1.ProjectBlocker{Repository: home, Issue: 12, Work: v1alpha1.WorkDone})}, func(_ *testing.T, g *rig) {
+			done(g, 12)
+			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: home, Number: 90, State: "merged", MergedAt: now.Add(-30 * time.Minute)})
+			g.f.SetReverts(evidence.Revert{Number: 91, State: "MERGED", MergedAt: now.Add(-time.Minute), Body: "Reverts " + home + "#90"})
+		}, waiting + "#12 reverted"},
+		"an issue in another repository comes first": {[]v1alpha1.ProjectMember{member(13, elsewhere(""))}, nil, waiting + "acme/web#7 open"},
+		"that one is done, the project says":         {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkDone))}, nil, runs},
+		"that one was reverted":                      {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkReverted))}, nil, waiting + "acme/web#7 reverted"},
+		"that one was dropped":                       {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkDropped))}, nil, "Escalated dependency_dropped: acme/web#7 dropped"},
+		"its own text names an issue too": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
+			g.f.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
+			g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.DependsOn = []int32{11} })
+		}, waiting + "#11 open"},
+		"stopped while it asks about a dropped one": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) {
+			g.f.DeleteIssue(12)
+			if got := g.reconcile(t, projectTask(13), 3); got.Status.Phase != v1alpha1.PhaseEscalated {
+				t.Fatalf("%s", stands(got))
+			}
+			g.project(t, stopped)
+		}, stop},
+		"its issue left the project since": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) {
+			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Members = pr.Status.Members[:1] })
+		}, runs},
+		"the last mirror could not be read": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
+			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Conditions[0].Status = metav1.ConditionFalse })
+		}, "Triaged"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := projectRig(t, started(tc.members...))
+			if tc.given != nil {
+				tc.given(t, g)
+			}
+			got := g.reconcile(t, projectTask(13), 4)
+			if stands(got) != tc.want || (len(g.runs.specs) > 0) != (tc.want == runs) {
+				t.Fatalf("%s, %d runs: want %s", stands(got), len(g.runs.specs), tc.want)
+			}
+		})
+	}
+}
+
+// Whatever a task came after is at hand once it starts: what Maku merged in its repository, with the commit, and what
+// the project says of another one.
+func TestWhatAProjectsTaskCameAfter(t *testing.T) {
+	g := projectRig(t, started(member(12), member(13, after(12), elsewhere(v1alpha1.WorkDone))))
+	merged := metav1.NewTime(now.Add(-time.Minute))
+	first := g.reconcile(t, projectTask(12), 0)
+	first.Status.Phase = v1alpha1.PhaseDone
+	first.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 90, MergeCommitSHA: "abc123", MergedAt: &merged}
+	if err := g.c.Status().Update(t.Context(), first); err != nil {
+		t.Fatal(err)
+	}
+	got, err := g.r.blockers(t.Context(), g.reconcile(t, projectTask(13), 0))
+	if err != nil || len(got) != 2 {
+		t.Fatalf("%+v %v", got, err)
+	}
+	if b := got[0]; b.Repository != home || b.Number != 12 || b.Why != "" || b.Pull != 90 || b.Commit != "abc123" || !b.At.Equal(merged.Time) {
+		t.Errorf("%+v", b)
+	}
+	if b := got[1]; b.Repository != "acme/web" || b.Number != 7 || b.Why != "" {
+		t.Errorf("%+v", b)
+	}
+}
+
+// change edits a stored task's spec, or its annotations.
+func (g *rig) change(t *testing.T, name string, edit func(tk *v1alpha1.Task)) {
+	t.Helper()
+	tk := g.reconcile(t, name, 0)
+	edit(tk)
+	if err := g.c.Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+}
+
+// A maintainer may start an issue of a project before what comes first is done. Nothing starts past a pause.
+func TestAProjectsIssueIsStartedAnyway(t *testing.T) {
+	for without, m := range map[string]v1alpha1.ProjectMember{
+		"#12": member(13, after(12)), "#14": member(13, after(14)), "an issue in another repository": member(13, elsewhere("")),
+		"an issue Maku can't see": {Repository: home, Issue: 13, State: v1alpha1.ProjectOpen, HiddenBlockers: 1},
+	} {
+		t.Run(without, func(t *testing.T) {
+			g := projectRig(t, started(member(12), m, member(14, after(13))))
+			if got := g.reconcile(t, projectTask(13), 3); !got.Waits() {
+				t.Fatalf("%s: a retry must start it", stands(got))
+			}
+			g.project(t, pause)
+			g.reconcile(t, projectTask(13), 1)
+			g.f.SetComments(13, retryBy(77, "Smana", 0))
+			if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.StartAnyway {
+				t.Fatalf("%s, while the project is paused", stands(got))
+			}
+			g.project(t, resume)
+			if got := g.reconcile(t, projectTask(13), 3); got.Status.Phase != v1alpha1.PhaseImplementing || !got.Status.StartAnyway {
+				t.Fatalf("%s", stands(got))
+			}
+			want := "any other issue"
+			if strings.HasPrefix(without, "#") { // a room names it
+				want = without + " or any other issue"
+			}
+			if said := strings.Join(eventCommentBodies(g.f, 13), "\n"); !strings.Contains(said, "starts without waiting for "+want+", as @Smana asked.") {
+				t.Fatalf("%s", said)
+			}
+		})
+	}
+}
+
+// A pause and a stop also reach a task that waits for a slot. Resumed, it runs.
+func TestAPauseReachesTheQueue(t *testing.T) {
+	g := projectRig(t, started(member(13)))
+	g.r.Cfg.Current().Caps.ConcurrentRuns = 0
+	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_run_slot" {
+		t.Fatalf("%s", stands(got))
+	}
+	g.project(t, pause)
+	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Triaged waiting_project_paused" {
+		t.Fatalf("%s", stands(got))
+	}
+	g.r.Cfg.Current().Caps.ConcurrentRuns = 1
+	g.project(t, resume)
+	if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseImplementing {
+		t.Fatalf("resumed: %s", stands(got))
+	}
+
+	g = projectRig(t, started(member(13)))
+	g.r.Cfg.Current().Caps.ConcurrentRuns = 0
+	g.reconcile(t, projectTask(13), 3)
+	g.project(t, stopped)
+	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Stopped project_stopped" {
+		t.Fatalf("%s", stands(got))
+	}
+}
+
+// Running work goes on during a pause, its reviews and fixes included. Running an issue again is a start: it waits,
+// and its pull request may merge meanwhile.
+func TestWhatAPauseHolds(t *testing.T) {
+	ran := func(t *testing.T, phase, reason, next string) *rig {
+		t.Helper()
+		g := projectRig(t, started(member(13)))
+		tk := g.reconcile(t, projectTask(13), 3)
+		tk.Status.Runs[0].Phase = "Succeeded"
+		tk.Status.Phase, tk.Status.Reason, tk.Status.NextTrigger = phase, reason, next
+		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/" + home + "/pull/101"}
+		if err := g.c.Status().Update(t.Context(), tk); err != nil {
+			t.Fatal(err)
+		}
+		g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
+		g.f.SetPR(forge.PR{Number: 101, State: "OPEN", HeadRef: "agent/" + tk.Name})
+		g.project(t, pause)
+		return g
+	}
+	for _, next := range []string{"review", "human", "resume"} {
+		g := ran(t, v1alpha1.PhaseQueued, "", next)
+		if got := g.reconcile(t, projectTask(13), 1); got.Status.Phase == v1alpha1.PhaseTriaged || len(got.Status.Runs) != 2 {
+			t.Errorf("%s: %s, %d runs: want the next one", next, stands(got), len(got.Status.Runs))
+		}
+	}
+
+	again := func(t *testing.T) *rig {
+		g := ran(t, v1alpha1.PhaseEscalated, "stalled", "")
+		g.f.SetComments(13, retryBy(77, "Smana", 0))
+		if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Triaged waiting_project_paused" || len(got.Status.Runs) != 1 {
+			t.Fatalf("a retry: %s, %d runs", stands(got), len(got.Status.Runs))
+		}
+		return g
+	}
+	g := again(t)
+	g.project(t, resume)
+	if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 {
+		t.Fatalf("resumed: %s, %d runs", stands(got), len(got.Status.Runs))
+	}
+	g = again(t)
+	g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: now, HeadRef: "agent/" + projectTask(13)})
+	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Done merged" {
+		t.Fatalf("merged meanwhile: %s", stands(got))
+	}
+}
+
+// Whoever reads a room may not be able to read the other repository: neither the room nor the issue names the one
+// that comes first there. The project's page does, to whoever may.
+func TestAnIssueOfAnotherRepositoryIsNotNamed(t *testing.T) {
+	g := projectRig(t, started(member(13, elsewhere(""))))
+	got := g.reconcile(t, projectTask(13), 3)
+	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Elsewhere: true, Why: envelope.WaitOpen}) {
+		t.Fatalf("the room reads %+v", f.WaitsFor)
+	}
+	g.project(t, func(pr *v1alpha1.Project) { pr.Status.Members[0].BlockedBy[0].Work = v1alpha1.WorkDropped })
+	g.reconcile(t, projectTask(13), 2)
+	said := eventCommentBodies(g.f, 13)
+	if len(said) != 1 || !strings.HasPrefix(said[0], "An issue in another repository was dropped. ") || strings.Contains(said[0], "acme") || strings.Contains(said[0], "#7") {
+		t.Fatalf("%q", said)
+	}
+}
+
+// Dropping what asks about a lost issue takes what waits behind it along, by the project's links and across its
+// repositories.
+func TestDropAllFollowsTheProjectsLinks(t *testing.T) {
+	web := v1alpha1.ProjectMember{Repository: "acme/web", Issue: 14, State: v1alpha1.ProjectOpen, BlockedBy: []v1alpha1.ProjectBlocker{after(13)}}
+	g := projectRig(t, started(member(12), member(13, after(12)), web, member(15, v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: 14}), member(16)))
+	g.change(t, projectTask(14), func(tk *v1alpha1.Task) { tk.Spec.Repository = "acme/web" })
+	g.f.DeleteIssue(12)
+	got := g.reconcile(t, projectTask(13), 3)
+	if stands(got) != "Escalated dependency_dropped: #12 missing" || got.Status.WaitsFor.Behind != 2 {
+		t.Fatalf("%s, %d behind: want 14 and 15", stands(got), got.Status.WaitsFor.Behind)
+	}
+	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Annotations = map[string]string{v1alpha1.AnnotationStop: "discard"} })
+	g.reconcile(t, projectTask(13), 1)
+	var asked []string
+	for _, n := range []int32{12, 14, 15, 16} {
+		if g.reconcile(t, projectTask(n), 0).Annotations[v1alpha1.AnnotationStop] == "discard" {
+			asked = append(asked, fmt.Sprint(n))
+		}
+	}
+	if !slices.Equal(asked, []string{"14", "15"}) {
+		t.Fatalf("dropped with it: %v", asked)
+	}
+}
````

The words have tests on both sides, in Go and in TypeScript, over the same file of cases:

````diff
--- a/internal/chat/slack/answer_test.go
+++ b/internal/chat/slack/answer_test.go
@@ -86,4 +86,9 @@ func TestADroppedDependencyOffersStartAnyway(t *testing.T) {
 			t.Fatalf("%q %s", c.text, c.blocks)
 		}
+		ab.sum.Status.WaitsFor = &summary.WaitsFor{WaitsForFact: envelope.WaitsForFact{Elsewhere: true, Why: envelope.WaitDropped}}
+		pressAct(t, rig, "U07GHI", p.ts, actionActRetry, "v1|act|retry|"+answerRoom, "1729.0602")
+		if c := rig.lastPost(); c.text != "<@U07GHI>: start task #42 without waiting for any other issue?" {
+			t.Fatalf("%q", c.text)
+		}
 	}
 }
--- a/internal/envelope/payloads_test.go
+++ b/internal/envelope/payloads_test.go
@@ -62,4 +62,6 @@ func TestTaskFactsValidate(t *testing.T) {
 		"fewer than none behind":   {TaskFacts{Phase: "Escalated", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitDropped, Behind: -1}}, "waitsFor"},
 		"waits, in other words":    {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: "soon"}}, "waitsFor"},
+		"elsewhere, yet numbered":  {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Elsewhere: true, Why: WaitOpen}}, "waitsFor"},
+		"hidden, yet numbered":     {TaskFacts{Phase: "Triaged", WaitsFor: &WaitsForFact{Issue: 12, Why: WaitHidden}}, "waitsFor"},
 		"over cap used":            {TaskFacts{Phase: "Queued", Spend: &SpendFact{UsedMicroUSD: MaxMicroUSD + 1}}, "usedMicroUSD"},
 		"over cap limit":           {TaskFacts{Phase: "Queued", Spend: &SpendFact{LimitMicroUSD: MaxMicroUSD + 1}}, "limitMicroUSD"},
--- a/internal/humanapi/block_test.go
+++ b/internal/humanapi/block_test.go
@@ -9,4 +9,5 @@ import (
 	"time"
 
+	"github.com/Smana/maku/api/v1alpha1"
 	"github.com/Smana/maku/internal/fanout"
 )
@@ -62,11 +63,19 @@ func TestEverydayToolsReturnUserAudienceBlocks(t *testing.T) {
 }
 
-// Nobody works on a task that waits for another issue: its block says what comes first.
+// Nobody works on a task that waits for another issue, or for its paused project: its block says what comes first.
 func TestTheTaskBlockSaysWhatATaskWaitsFor(t *testing.T) {
-	e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a")) })
-	_, out := rpc(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "task", "arguments": map[string]any{"task": roomID}})
-	b, _ := json.Marshal(out["result"])
-	if got := string(b); !strings.Contains(got, "Waits for #12") || !strings.Contains(got, "it starts once #12 is merged") || strings.Contains(got, "is working on it") {
-		t.Fatalf("%s", got)
+	for _, tc := range []struct {
+		room        func(v *hubView, id, repo string) *v1alpha1.Room
+		waits, next string
+	}{
+		{waitingRoom, "Waits for #12", "it starts once #12 is merged"},
+		{pausedRoom, "Waiting — its project is paused", "it starts once someone resumes the project"},
+	} {
+		e := setup(t, mcpDirectOn, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, tc.room(v, roomID, "Smana/a")) })
+		_, out := rpc(t, e, viaMCP("dev"), "tools/call", map[string]any{"name": "task", "arguments": map[string]any{"task": roomID}})
+		b, _ := json.Marshal(out["result"])
+		if got := string(b); !strings.Contains(got, tc.waits) || !strings.Contains(got, tc.next) || strings.Contains(got, "is working on it") {
+			t.Fatalf("%s: %s", tc.waits, got)
+		}
 	}
 }
--- a/internal/humanapi/chatprojects_test.go
+++ b/internal/humanapi/chatprojects_test.go
@@ -343,4 +343,8 @@ func TestTheChatProjectCardSaysWhatAMemberWaitsFor(t *testing.T) {
 		t.Fatalf("%+v", live.Status)
 	}
+	e = setup(t, func(_ *Server, _ *fanout.Hub, v *hubView) { room = pausedRoom(v, roomID, "Smana/a") })
+	if live := e.srv.chatProjectRoomLive(t.Context(), room); live.Status == nil || live.Status.Text != "Waiting — its project is paused" {
+		t.Fatalf("%+v", live.Status)
+	}
 }
 
--- a/internal/humanapi/rooms_list_test.go
+++ b/internal/humanapi/rooms_list_test.go
@@ -247,4 +247,19 @@ func waitingRoom(v *hubView, id, repo string) *v1alpha1.Room {
 }
 
+// pausedRoom is a room whose task waits for its paused project.
+func pausedRoom(v *hubView, id, repo string) *v1alpha1.Room {
+	r := waitingRoom(v, id, repo)
+	v.evs[len(v.evs)-1].Payload = envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_project_paused"})
+	return r
+}
+
+func TestARoomRowSaysThatItsProjectIsPaused(t *testing.T) {
+	e := setup(t, func(s *Server, _ *fanout.Hub, v *hubView) { s.Rooms = roomClient(t, pausedRoom(v, roomID, "Smana/a")) })
+	rows := rowsFor(t, e, "", admin("boss"))
+	if len(rows) != 1 || rows[0].Status == nil || *rows[0].Status != (rowStatus{Kind: summary.KindWaiting, Icon: "⏳", Text: "Waiting — its project is paused"}) {
+		t.Fatalf("%+v", rows)
+	}
+}
+
 // A task that waits for another issue has a row of its own, in the Waiting group, which says what for.
 func TestARoomRowSaysWhatItsTaskWaitsFor(t *testing.T) {
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -12,4 +12,9 @@
   {"name": "a task that waits for another issue", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"issue": 12, "why": "open"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for #12"}},
   {"name": "a task that waits for a reverted change", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"issue": 12, "why": "reverted"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for #12: its change was reverted"}},
+  {"name": "a task that waits for an issue in another repository", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"elsewhere": true, "why": "open"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for an issue in another repository"}},
+  {"name": "two issues that wait for each other", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"issue": 14, "why": "circle"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for #14, which waits for it too"}},
+  {"name": "a task that waits for an issue Maku can't see", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"why": "hidden"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for an issue Maku can't see"}},
+  {"name": "a task of a paused project", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_project_paused"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waiting — its project is paused"}},
+  {"name": "a triaged task, on its way", "in": {"state": "queued", "phase": "Triaged"}, "want": {"kind": "queued", "icon": "○", "words": "Queued"}},
   {"name": "one approval for the viewer", "in": {"state": "waiting_for_human", "phase": "AwaitingHuman", "mine": 1}, "want": {"kind": "waiting-you", "icon": "⏳", "words": "Waiting for you — approve a pending action"}},
   {"name": "several approvals for the viewer", "in": {"state": "running", "mine": 3}, "want": {"kind": "waiting-you", "icon": "⏳", "words": "Waiting for you — decide 3 approvals"}},
@@ -21,4 +26,5 @@
   {"name": "a task whose dependency was dropped", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"issue": 12, "why": "dropped"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — #12 was dropped"}},
   {"name": "a task whose dependency is gone", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"issue": 12, "why": "missing"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — Maku can't find #12 any more"}},
+  {"name": "a task whose dependency in another repository was dropped", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"elsewhere": true, "why": "dropped"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — an issue in another repository was dropped"}},
   {"name": "a split whose part was reverted", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "child_dropped", "waitsFor": {"issue": 501, "why": "reverted"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — #501 was reverted"}},
   {"name": "escalated for a maintainer", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "contract_disputed"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — a maintainer decides"}},
@@ -36,4 +42,5 @@
   {"name": "cancelled from the room", "in": {"state": "stopped", "phase": "Stopped", "reasonCode": "cancelled"}, "want": {"kind": "stopped", "icon": "■", "words": "Stopped — cancelled"}},
   {"name": "stopped as its issue was deleted", "in": {"state": "stopped", "phase": "Stopped", "reasonCode": "issue_deleted"}, "want": {"kind": "stopped", "icon": "■", "words": "Stopped — issue deleted"}},
+  {"name": "stopped with its project", "in": {"state": "stopped", "phase": "Stopped", "reasonCode": "project_stopped"}, "want": {"kind": "stopped", "icon": "■", "words": "Stopped — its project was stopped"}},
   {"name": "a sealed room without a state", "in": {"phase": "Sealed"}, "want": {"kind": "stopped", "icon": "■", "words": "Stopped"}},
   {"name": "an unknown state says nothing", "in": {"state": "", "phase": "Whatever"}, "want": {"kind": "", "icon": "", "words": ""}}
--- a/internal/summary/summary_test.go
+++ b/internal/summary/summary_test.go
@@ -13,4 +13,5 @@ import (
 	"reflect"
 	"slices"
+	"strconv"
 	"strings"
 	"testing"
@@ -418,25 +419,38 @@ func assertJSONEqual(t *testing.T, want json.RawMessage, got any) {
 func TestAWaitingTaskSaysWhatFor(t *testing.T) {
 	factory := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
-	facts := func(why string) envelope.Event {
-		return ev(1, envelope.StateChanged, factory, envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_dependency",
-			Issue: &envelope.IssueFact{Number: 13, URL: "https://github.com/Smana/a/issues/13"}, WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: why}}))
-	}
-	for why, want := range map[string][3]string{
-		envelope.WaitOpen: {"⏳ Waits for #12", "#12 comes first, and it is still open",
-			"nothing to do: it starts once #12 is merged, or closed as completed. To start it anyway, a maintainer comments `/factory retry`"},
-		envelope.WaitReverted: {"⏳ Waits for #12: its change was reverted", "#12 comes first, and its change was reverted",
-			"nothing to do: it starts once #12 is merged again, or closed as completed again. To start it anyway, a maintainer comments `/factory retry`"},
+	facts := func(reason string, w *envelope.WaitsForFact) envelope.Event {
+		return ev(1, envelope.StateChanged, factory, envelope.TaskStatePayload(envelope.TaskFacts{Phase: "Triaged", Reason: reason,
+			Issue: &envelope.IssueFact{Number: 13, URL: "https://github.com/Smana/a/issues/13"}, WaitsFor: w}))
+	}
+	const anyway = " To start it anyway, a maintainer comments `/factory retry`"
+	for name, tc := range map[string]struct {
+		reason string
+		w      *envelope.WaitsForFact
+		want   [3]string // the status line, the reason, and what ends the wait
+	}{
+		"an open issue": {"waiting_dependency", &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}, [3]string{"⏳ Waits for #12",
+			"#12 comes first, and it is still open", "nothing to do: it starts once #12 is merged, or closed as completed." + anyway}},
+		"a reverted one": {"waiting_dependency", &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitReverted}, [3]string{"⏳ Waits for #12: its change was reverted",
+			"#12 comes first, and its change was reverted", "nothing to do: it starts once #12 is merged again, or closed as completed again." + anyway}},
+		"an issue in another repository": {"waiting_dependency", &envelope.WaitsForFact{Elsewhere: true, Why: envelope.WaitOpen}, [3]string{"⏳ Waits for an issue in another repository",
+			"an issue in another repository comes first, and it is still open", "nothing to do: it starts once that issue is merged, or closed as completed." + anyway}},
+		"a circle": {"waiting_dependency", &envelope.WaitsForFact{Issue: 14, Why: envelope.WaitCircle}, [3]string{"⏳ Waits for #14, which waits for it too",
+			"#14 comes first, and it waits for this one too", "remove one of the links between them on GitHub." + anyway}},
+		"one Maku can't see": {"waiting_dependency", &envelope.WaitsForFact{Why: envelope.WaitHidden}, [3]string{"⏳ Waits for an issue Maku can't see",
+			"an issue Maku can't see comes first", "remove that link on GitHub once its work is done." + anyway}},
+		"a paused project": {"waiting_project_paused", nil, [3]string{"⏳ Waiting — its project is paused",
+			"someone paused the project, or its umbrella issue is closed", "nothing to do: it starts once someone resumes the project, on the project's page"}},
+		"nothing": {"", nil, [3]string{"○ Queued", "", ""}},
 	} {
-		s := view(summary.Fold([]envelope.Event{facts(why)}), "r", "u", owner(), 0, time.Now())
-		w := s.Status.WaitsFor
-		if w == nil || w.Issue != 12 || w.Why != why || w.URL != "https://github.com/Smana/a/issues/12" {
-			t.Fatalf("%s: %+v", why, w)
+		s := view(summary.Fold([]envelope.Event{facts(tc.reason, tc.w)}), "r", "u", owner(), 0, time.Now())
+		if w := s.Status.WaitsFor; (w == nil) != (tc.w == nil) || w != nil && (w.WaitsForFact != *tc.w || (w.URL == "https://github.com/Smana/a/issues/"+strconv.Itoa(w.Issue)) != (w.Issue > 0)) {
+			t.Fatalf("%s: %+v", name, w)
 		}
-		if got := [3]string{summary.StatusOf(s, time.Now()).String(), s.Status.Reason, s.Status.Next}; got != want {
-			t.Errorf("%s: %q, want %q", why, got, want)
+		if got := [3]string{summary.StatusOf(s, time.Now()).String(), s.Status.Reason, s.Status.Next}; got != tc.want {
+			t.Errorf("%s: %q, want %q", name, got, tc.want)
 		}
 	}
 	closed := envelope.StatePayload("room_phase", map[string]any{"phase": "Closed", "reason": "owner"})
-	sealed := []envelope.Event{facts(envelope.WaitOpen), ev(2, envelope.StateChanged, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"}, closed)}
+	sealed := []envelope.Event{facts("waiting_dependency", &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}), ev(2, envelope.StateChanged, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"}, closed)}
 	if s := view(summary.Fold(sealed), "r", "u", owner(), 0, time.Now()); s.Status.WaitsFor != nil {
 		t.Fatalf("a sealed room waits for %+v", s.Status.WaitsFor)
--- a/internal/webhook/events_test.go
+++ b/internal/webhook/events_test.go
@@ -130,5 +130,8 @@ func TestATaskThatWaitsHasNotStarted(t *testing.T) {
 		t.Fatalf("while it waits: %+v", got)
 	}
-	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(2, envelope.TaskFacts{Phase: "Triaged"}))
+	if got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(2, envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_project_paused"})); len(got) != 0 {
+		t.Fatalf("while its project is paused: %+v", got)
+	}
+	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(3, envelope.TaskFacts{Phase: "Triaged"}))
 	if len(got) != 1 || got[0].Type != "room.task_triaged" {
 		t.Fatalf("once it waits for nothing: %+v", got)
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -615,4 +615,8 @@ describe("a need's one action", () => {
     expect(card().querySelector('[data-act="need-drop"]')?.textContent).toBe("Drop all 3");
     expect([...card().querySelectorAll(".need-starts")].at(-1)?.textContent).toBe("They stop, and their issues close as not planned.");
+    // A room does not name an issue in another repository.
+    const other = needCard({ kind: "recovery", id: "dependency_dropped", what: "w", waitsFor: { elsewhere: true, why: "dropped" } }, { hands: { retry() {} } });
+    expect(other.querySelector(".need-title")?.textContent).toBe("An issue in another repository was dropped");
+    expect(other.querySelector(".need-starts")?.textContent).toBe("It starts now, without waiting for any other issue. Cost not known.");
     // Someone who may start it but not stop it sees one button.
     const one = needCard({ kind: "recovery", id: "dependency_dropped", what: "w", why: "this task was waiting for it", waitsFor: { issue: 12, why: "dropped" } }, { hands: { retry() {} } });
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -1507,7 +1507,13 @@ describe("the room page", () => {
     await vi.advanceTimersByTimeAsync(0);
     expect([start.disabled, slot.textContent]).toEqual([false, expect.stringContaining("Only a maintainer of the repository, or whoever asked for the task")]);
+    // One it cannot name is waited for as well.
+    sum.status = { ...sum.status, waitsFor: { why: "hidden" } };
+    s.recv(event(1, "state_changed", { kind: "task", phase: "Triaged" }));
+    await vi.advanceTimersByTimeAsync(1000);
+    start.click();
+    expect([!!start.closest("[hidden]"), slot.textContent]).toEqual([false, expect.stringContaining("It starts now, without waiting for any other issue.")]);
     // It has started: nothing is left to start.
     sum.status = { ...sum.status, phase: "Queued", waitsFor: undefined };
-    s.recv(event(1, "state_changed", { kind: "task", phase: "Queued" }));
+    s.recv(event(2, "state_changed", { kind: "task", phase: "Queued" }));
     await vi.advanceTimersByTimeAsync(1000);
     expect(!!start.closest("[hidden]")).toBe(true);
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/reconciler -run 'Project|Pause|Issue' -count=1
```

Expected: the build fails, with `g.r.blockers undefined (type *Reconciler has no field or method blockers)` and `w.Repository undefined`.

```bash
go test ./internal/envelope ./internal/summary ./internal/webhook ./internal/chat/slack ./internal/humanapi -run 'TaskFacts|Waits|StatusLine|RunStatus|StartAnyway|UserAudience|ProjectCard|RoomRow' -count=1
```

Expected: three builds fail, with `unknown field Elsewhere in struct literal of type envelope.WaitsForFact` and `undefined: envelope.WaitHidden`. In the two others, `TestATaskThatWaitsHasNotStarted` and `TestARoomRowSaysThatItsProjectIsPaused` fail: a task of a paused project reads `Queued`.

```bash
cd web && npx vitest run test/needs.test.ts test/room.test.ts test/run-status.test.ts
```

Expected: 8 tests fail, one of them with `expected '#undefined was dropped' to be 'An issue in another repository was dr…'`.

- [ ] **Step 3: Write the gate**

A link can change on GitHub at any time, so the gate reads the links of the project's last pass and waits while that pass failed. It reads a blocker of its own repository from GitHub, just before the start. For one of another repository it takes what the project says.

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -975,4 +975,6 @@ const (
 	WaitDropped  = envelope.WaitDropped
 	WaitMissing  = envelope.WaitMissing
+	WaitCircle   = envelope.WaitCircle
+	WaitHidden   = envelope.WaitHidden
 )
 
@@ -987,8 +989,14 @@ const (
 // WaitsFor is an issue a task waits for, as the factory last read it.
 type WaitsFor struct {
-	// The issue's number, in the task's repository.
+	// The issue's repository, when it is not the task's own.
+	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
+	// +kubebuilder:validation:MaxLength=140
+	// +optional
+	Repository string `json:"repository,omitempty"`
+	// The issue's number. Absent for one that GitHub counts and does not show (hidden).
 	// +kubebuilder:validation:Minimum=1
-	Issue int32 `json:"issue"`
-	// +kubebuilder:validation:Enum=open;reverted;dropped;missing
+	// +optional
+	Issue int32 `json:"issue,omitempty"`
+	// +kubebuilder:validation:Enum=open;reverted;dropped;missing;circle;hidden
 	Why string `json:"why"`
 	// How many tasks that never ran wait behind this one, directly or through one another, while it asks
@@ -1001,7 +1009,11 @@ type WaitsFor struct {
 func (t *Task) Waits() bool { return t.Status.Phase == PhaseTriaged && t.Status.WaitsFor != nil }
 
-// Fact is w as the task's room reads it.
+// Fact is w as the task's room reads it: without the name of an issue in another repository.
 func (w WaitsFor) Fact() *envelope.WaitsForFact {
-	return &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why, Behind: int(w.Behind)}
+	f := &envelope.WaitsForFact{Issue: int(w.Issue), Why: w.Why, Behind: int(w.Behind)}
+	if w.Repository != "" {
+		f.Issue, f.Elsewhere = 0, true
+	}
+	return f
 }
 
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -10,4 +10,5 @@ import (
 	"strings"
 
+	"k8s.io/apimachinery/pkg/api/meta"
 	"sigs.k8s.io/controller-runtime/pkg/client"
 
@@ -25,18 +26,28 @@ const (
 )
 
-// awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
-// no run and no slot until then, or until a maintainer starts it anyway (WS12). One that is dropped or
-// missing is asked about (WS6). A read that fails leaves it waiting, and the retried pass asks again.
-func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
-	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway {
+// awaitDependencies reports whether t, a task of pr when that is set, still waits for an issue its work comes
+// after, and records which: it holds no run and no slot until then, or until a maintainer starts it anyway
+// (WS12). One that is dropped or missing is asked about (WS6). A read that fails leaves it waiting, and the
+// retried pass asks again.
+func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
+	if t.Status.StartAnyway || len(t.Status.Runs) > 0 {
 		return false, nil
 	}
-	if t.Status.WaitsFor == nil {
-		t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: t.Spec.DependsOn[0], Why: v1alpha1.WaitOpen}
-	} else if started, err := r.startedAnyway(ctx, cfg, t); started || err != nil {
-		return !started, err
+	if t.Status.WaitsFor != nil {
+		if started, err := r.startedAnyway(ctx, cfg, t); started || err != nil {
+			return !started, err
+		}
+	}
+	if pr != nil && !meta.IsStatusConditionTrue(pr.Status.Conditions, v1alpha1.ConditionProjectSynced) {
+		return true, nil // GitHub could not be read: its links may have changed since
+	}
+	if first := firstNamed(pr, t); first == nil {
+		t.Status.WaitsFor = nil
+		return false, nil
+	} else if t.Status.WaitsFor == nil {
+		t.Status.WaitsFor = first
 	}
 	t.Status.Reason = ReasonWaitingDependency
-	w, err := r.waitsFor(ctx, t)
+	w, err := r.waitsFor(ctx, t, pr)
 	if err != nil {
 		return true, err
@@ -51,11 +62,30 @@ func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config,
 }
 
+// firstNamed is the first that t waits for before any is read, nil when its work comes after none.
+func firstNamed(pr *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.WaitsFor {
+	own, others := comesAfter(pr, t)
+	switch w := heldByLinks(pr, t); {
+	case w != nil:
+		return w
+	case len(own) > 0:
+		return &v1alpha1.WaitsFor{Issue: int32(own[0]), Why: v1alpha1.WaitOpen} //nolint:gosec // an int32 of spec.dependsOn, or of a link
+	case len(others) > 0:
+		return awaited(t, others[0])
+	}
+	return nil
+}
+
 // dependencyReturn sends t, which asks about a dependency, back to Triaged once that issue is open again or
-// done after all, and reports whether it did. A read that fails is no answer: the question stays.
+// done after all, or once its project was stopped, and reports whether it did. A read that fails is no answer:
+// the question stays.
 func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) bool {
 	if t.Status.Reason != ReasonDependencyDropped {
 		return false
 	}
-	w, err := r.waitsFor(ctx, t)
+	pr, err := r.project(ctx, t)
+	var w *v1alpha1.WaitsFor
+	if err == nil && (t.Spec.Project == nil || stillAsked(pr, t)) {
+		w, err = r.waitsFor(ctx, t, pr)
+	}
 	if err != nil {
 		r.log().Warn("dependency unreadable", "task.id", t.Name, "err", err)
@@ -102,8 +132,8 @@ func startAnyway(t *v1alpha1.Task, reason string) {
 // tells a reader why the task starts. It comes after the snapshot, the room's first message.
 func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) error {
-	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway { // started anyway, it waited for nobody's work
+	if t.Status.StartAnyway { // it waited for nobody's work
 		return nil
 	}
-	deps, err := r.readDependencies(ctx, t.Spec.Repository, dependsOn(t))
+	deps, err := r.blockers(ctx, t)
 	if err != nil {
 		return err
@@ -131,15 +161,39 @@ func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependen
 }
 
-// waitsFor is the dependency that holds t back (spec.dependsOn), nil when none does. A dropped or a
-// missing one comes before one still waited for, then the order the issue names them in.
-func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.WaitsFor, error) {
-	deps, err := r.dependencies(ctx, t.Spec.Repository, dependsOn(t))
+// blockers are the issues that t's work comes after, with what became of each: its merge commit and time, or its
+// closing time when nobody merged anything. It doesn't look for a person's revert, and says no more than that it is
+// done for one of another repository.
+func (r *Reconciler) blockers(ctx context.Context, t *v1alpha1.Task) ([]dependency.Issue, error) {
+	pr, err := r.project(ctx, t)
+	if err != nil {
+		return nil, err
+	}
+	own, others := comesAfter(pr, t)
+	if len(own) == 0 {
+		return others, nil
+	}
+	deps, err := r.readDependencies(ctx, t.Spec.Repository, own)
+	return append(deps, others...), err
+}
+
+// waitsFor is what holds t back among the issues its work comes after, nil when none does. A dropped or a
+// missing one comes before one still waited for, then the order they are named in.
+func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task, pr *v1alpha1.Project) (*v1alpha1.WaitsFor, error) {
+	if w := heldByLinks(pr, t); w != nil {
+		return w, nil
+	}
+	own, others := comesAfter(pr, t)
+	read := r.dependencies
+	if slices.ContainsFunc(others, unmet) {
+		read = r.readDependencies // it waits whatever a search for reverts says
+	}
+	deps, err := read(ctx, t.Spec.Repository, own)
 	if err != nil {
 		return nil, err
 	}
 	var w *v1alpha1.WaitsFor
-	for _, d := range deps {
-		if d.Why != "" && (w == nil || lost(d.Why) && !lost(w.Why)) {
-			w = &v1alpha1.WaitsFor{Issue: int32(d.Number), Why: d.Why} //nolint:gosec // an int32 of spec.dependsOn
+	for _, d := range append(deps, others...) {
+		if unmet(d) && (w == nil || lost(d.Why) && !lost(w.Why)) {
+			w = awaited(t, d)
 		}
 	}
@@ -160,11 +214,35 @@ func (r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.
 		return nil, fmt.Errorf("list the tasks that wait behind one: %w", err)
 	}
+	projects := map[string]*v1alpha1.Project{} // each read once
+	after := make([][]string, len(tasks.Items))
+	for i := range tasks.Items {
+		b := &tasks.Items[i]
+		if b.Name == t.Name || len(b.Status.Runs) > 0 || b.Status.StartAnyway || v1alpha1.TerminalPhase(b.Status.Phase) {
+			continue
+		}
+		var pr *v1alpha1.Project
+		if b.Spec.Project != nil {
+			known := false
+			if pr, known = projects[b.Spec.Project.Name]; !known {
+				var err error
+				if pr, err = r.project(ctx, b); err != nil {
+					return nil, err
+				}
+				projects[b.Spec.Project.Name] = pr
+			}
+		}
+		own, others := comesAfter(pr, b)
+		for _, n := range own {
+			after[i] = append(after[i], issueName(b.Spec.Repository, n))
+		}
+		for _, d := range others {
+			after[i] = append(after[i], issueName(d.Repository, d.Number))
+		}
+	}
 	var out []*v1alpha1.Task
-	for issues := []int{t.Spec.Issue}; len(issues) > 0; issues = issues[1:] {
+	for issues := []string{issueName(t.Spec.Repository, t.Spec.Issue)}; len(issues) > 0; issues = issues[1:] {
 		for i := range tasks.Items {
-			b := &tasks.Items[i]
-			waits := len(b.Status.Runs) == 0 && !b.Status.StartAnyway && !v1alpha1.TerminalPhase(b.Status.Phase) && slices.Contains(dependsOn(b), issues[0])
-			if waits && b.Name != t.Name && strings.EqualFold(b.Spec.Repository, t.Spec.Repository) && !slices.Contains(out, b) {
-				out, issues = append(out, b), append(issues, b.Spec.Issue)
+			if b := &tasks.Items[i]; slices.Contains(after[i], issues[0]) && !slices.Contains(out, b) {
+				out, issues = append(out, b), append(issues, issueName(b.Spec.Repository, b.Spec.Issue))
 			}
 		}
@@ -173,4 +251,9 @@ func (r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.
 }
 
+// issueName is an issue across repositories, whose names GitHub compares without case.
+func issueName(repository string, n int) string {
+	return strings.ToLower(repository) + "#" + strconv.Itoa(n)
+}
+
 // dropBehind discards what waits behind t with it, while t asks about a dropped dependency or a lost part
 // (WS6): each is told before t's own issue closes as not planned, or it would ask about that one in its turn.
@@ -210,4 +293,7 @@ func dependsOn(t *v1alpha1.Task) []int {
 }
 
+// unmet reports a dependency whose work is not done.
+func unmet(d dependency.Issue) bool { return d.Why != "" }
+
 // lost reports a dependency no wait brings back on its own: a person decides.
 func lost(why string) bool { return why == v1alpha1.WaitDropped || why == v1alpha1.WaitMissing }
@@ -221,5 +307,5 @@ func (r *Reconciler) dependencies(ctx context.Context, repository string, number
 	}
 	deps, err := rd.Read(ctx, numbers)
-	if err != nil || slices.ContainsFunc(deps, func(d dependency.Issue) bool { return d.Why != "" }) {
+	if err != nil || slices.ContainsFunc(deps, unmet) {
 		return deps, err
 	}
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/projects.go
@@ -0,0 +1,166 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"context"
+	"fmt"
+	"slices"
+	"strings"
+
+	apierrors "k8s.io/apimachinery/pkg/api/errors"
+	"k8s.io/apimachinery/pkg/types"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/dependency"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectstart"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// ReasonProjectStopped ends a task that its project's Start speaks for no more.
+const ReasonProjectStopped = "project_stopped"
+
+// awaitStart reports whether t may not start yet, and records what for. It is the one place that says so: first what
+// its project says, then the issues its work comes after.
+func (r *Reconciler) awaitStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	if t.Spec.Project != nil && t.Status.PullRequest != nil { // one that runs again: its pull request may merge while it waits
+		pr, err := r.readPR(ctx, t)
+		if err != nil {
+			return true, err
+		}
+		if ended, err := r.prEnded(ctx, cfg, t, pr); ended || err != nil {
+			return true, err
+		}
+	}
+	pr, err := r.project(ctx, t)
+	if err != nil {
+		return true, err
+	}
+	if held, err := r.heldByProject(ctx, cfg, t, pr); held || err != nil {
+		return true, err
+	}
+	return r.awaitDependencies(ctx, cfg, t, pr)
+}
+
+// heldByProject reports whether pr, the project whose Start began t, keeps it from starting. A pause sends t back to
+// wait. A Start that was stopped, or that no record holds any more, ends it: only the record proves that somebody
+// asked for it.
+func (r *Reconciler) heldByProject(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
+	switch {
+	case t.Spec.Project == nil:
+		return false, nil
+	case !stillAsked(pr, t):
+		return true, r.end(ctx, cfg, t, v1alpha1.PhaseStopped, ReasonProjectStopped)
+	case projectstart.Paused(pr):
+		r.to(t, v1alpha1.PhaseTriaged, v1alpha1.WaitingProjectPaused)
+		t.Status.WaitsFor = nil
+		return true, nil
+	case t.Status.Reason == v1alpha1.WaitingProjectPaused: // resumed
+		t.Status.Reason = ""
+	}
+	return false, nil
+}
+
+// stillAsked reports whether a Start that pr records still speaks for t.
+func stillAsked(pr *v1alpha1.Project, t *v1alpha1.Task) bool {
+	if pr == nil {
+		return false
+	}
+	s := projectstart.StartOf(pr, t)
+	return s != nil && s.Stopped == nil
+}
+
+// startsAnew reports whether t's next run starts work on its issue: its first one, and the one that a retry or a
+// deeper attempt asks for. A review, a fix or a revision goes on with work that started.
+func startsAnew(t *v1alpha1.Task) bool {
+	return len(t.Status.Runs) == 0 || t.Status.NextTrigger == "retry" || t.Status.NextTrigger == TriggerEscalation
+}
+
+// project is the project whose Start began t, as it is now. nil for a task of none, and once the project is gone or
+// this factory follows none.
+func (r *Reconciler) project(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.Project, error) {
+	if t.Spec.Project == nil || r.Cfg.Current().Projects.Label == "" {
+		return nil, nil
+	}
+	pr := &v1alpha1.Project{}
+	err := r.Ledger.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: t.Spec.Project.Name}, pr)
+	if apierrors.IsNotFound(err) {
+		return nil, nil
+	}
+	if err != nil {
+		return nil, fmt.Errorf("read the project of a task: %w", err)
+	}
+	return pr, nil
+}
+
+// memberOf is where t's issue stands among the members of its project pr, -1 for a task of no project and for an issue
+// taken out of it since its Start.
+func memberOf(pr *v1alpha1.Project, t *v1alpha1.Task) int {
+	if pr == nil {
+		return -1
+	}
+	return slices.IndexFunc(pr.Status.Members, func(m v1alpha1.ProjectMember) bool {
+		return m.Issue == int32(t.Spec.Issue) && strings.EqualFold(m.Repository, t.Spec.Repository) //nolint:gosec // an issue number
+	})
+}
+
+// comesAfter is the issues t's work comes after: those its own issue names (spec.dependsOn) and, in a project, those
+// its links name. GitHub says what became of one in its repository (own); the project's poller, of any other.
+func comesAfter(pr *v1alpha1.Project, t *v1alpha1.Task) (own []int, others []dependency.Issue) {
+	own = dependsOn(t)
+	i := memberOf(pr, t)
+	if i < 0 {
+		return own, nil
+	}
+	for _, b := range pr.Status.Members[i].BlockedBy {
+		switch n := int(b.Issue); {
+		case !strings.EqualFold(b.Repository, t.Spec.Repository):
+			others = append(others, dependency.Issue{Repository: b.Repository, Number: n, Why: whyOf(b.Work)})
+		case !slices.Contains(own, n):
+			own = append(own, n)
+		}
+	}
+	return own, others
+}
+
+// whyOf is a blocker's work, as the project's poller writes it, in the words of a wait: empty once it is done.
+func whyOf(work string) string {
+	switch work {
+	case "":
+		return v1alpha1.WaitOpen
+	case v1alpha1.WorkDone:
+		return ""
+	}
+	return work // dropped and reverted are the same words
+}
+
+// heldByLinks is what t waits for before any issue it comes after is read: one it waits for in a circle, then one
+// that GitHub counts and does not show.
+func heldByLinks(pr *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.WaitsFor {
+	i := memberOf(pr, t)
+	if i < 0 {
+		return nil
+	}
+	switch at := projectorder.Order(pr.Status.Members)[i]; at.Why {
+	case projectwire.ReasonCircle:
+		for _, b := range at.By {
+			if b.Issue != pr.Status.Members[i].Issue || !strings.EqualFold(b.Repository, pr.Status.Members[i].Repository) {
+				return awaited(t, dependency.Issue{Repository: b.Repository, Number: int(b.Issue), Why: v1alpha1.WaitCircle})
+			}
+		}
+		if len(at.By) > 0 { // self-cycle fallback
+			b := at.By[0]
+			return awaited(t, dependency.Issue{Repository: b.Repository, Number: int(b.Issue), Why: v1alpha1.WaitCircle})
+		}
+	case projectwire.ReasonHidden:
+		return &v1alpha1.WaitsFor{Why: v1alpha1.WaitHidden}
+	}
+	return nil
+}
+
+// awaited is d as t's status names it.
+func awaited(t *v1alpha1.Task, d dependency.Issue) *v1alpha1.WaitsFor {
+	w := &v1alpha1.WaitsFor{Issue: int32(d.Number), Why: d.Why} //nolint:gosec // an int32 of spec.dependsOn, or of a link
+	if !strings.EqualFold(d.Repository, t.Spec.Repository) {
+		w.Repository = d.Repository
+	}
+	return w
+}
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -232,5 +232,6 @@ type Reconciler struct {
 	Client client.Client
 	// Ledger reads and writes R50's day ledgers live, as the API and the meter do: the cached
-	// client watches one ConfigMap, the stop object. Queued reserves its runs there (#78).
+	// client watches one ConfigMap, the stop object. Queued reserves its runs there (#78). A task's
+	// project is read through it too: what a person pressed a moment ago counts.
 	Ledger    client.Client
 	Namespace string
@@ -1580,5 +1581,5 @@ func (r *Reconciler) triaged(ctx context.Context, cfg *config.Config, t *v1alpha
 	}
 	t.Status.RoomRef = t.Name // before the wait: the room says what the task waits for
-	if waits, err := r.awaitDependencies(ctx, cfg, t); waits || err != nil {
+	if waits, err := r.awaitStart(ctx, cfg, t); waits || err != nil {
 		return err
 	}
@@ -1623,7 +1624,8 @@ func roomApprovers(cfg *config.Config, t *v1alpha1.Task, taken int) []roomv1.Mem
 // retryPhase is where a retry sends an escalated task: Queued when it has a room and has run, else
 // Triaged, which checks its room (foreign_room) and its dependencies again and resolves an unscoped
-// task, as a first pass does. A task bounced at intake has a room (askAtIntake) but never ran.
+// task, as a first pass does. A task bounced at intake has a room (askAtIntake) but never ran. A
+// project's task goes there too: running its issue again waits for what its project says.
 func retryPhase(t *v1alpha1.Task) string {
-	if t.Status.RoomRef == "" || len(t.Status.Runs) == 0 {
+	if t.Status.RoomRef == "" || len(t.Status.Runs) == 0 || t.Spec.Project != nil {
 		return v1alpha1.PhaseTriaged
 	}
@@ -1844,4 +1846,13 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 		return nil
 	}
+	project, err := r.project(ctx, t)
+	if err != nil {
+		return err
+	}
+	if startsAnew(t) { // it may have been paused or stopped since t was let in
+		if held, err := r.heldByProject(ctx, cfg, t, project); held || err != nil {
+			return err
+		}
+	}
 	ok, why, err := r.slotFree(ctx, cfg, t)
 	if err != nil {
````

- [ ] **Step 4: Say what a task waits for**

The status of a task names an issue of another repository. The facts that go to its room do not: not everybody who reads the room may read that issue.

````diff
--- a/internal/chat/slack/acts.go
+++ b/internal/chat/slack/acts.go
@@ -29,6 +29,6 @@ const (
 	actRetryPrompt        = "<@%s>: retry task #%d? It runs again from where it stopped."
 	actRetryPromptNoIssue = "<@%s>: retry this task? It runs again from where it stopped."
-	actStartAnywayPrompt  = "<@%s>: start task #%d without waiting for #%d or any other issue?"
-	actGoOnWithoutPrompt  = "<@%s>: go on with task #%d without #%d?"
+	actStartAnywayPrompt  = "<@%s>: start task #%d without waiting for %s?"
+	actGoOnWithoutPrompt  = "<@%s>: go on with task #%d without %s?"
 
 	actConfirmStopLabel        = "Stop the task"
@@ -254,9 +254,8 @@ func (a *App) actConfirm(ctx context.Context, th Thread, action, room, user stri
 		switch w := sum.Status.WaitsFor; {
 		case w != nil && issue > 0:
-			prompt := actStartAnywayPrompt
+			confirmLabel, text = actStartAnywayLabel, fmt.Sprintf(actStartAnywayPrompt, user, issue, summary.AnywayWords(w.WaitsForFact))
 			if sum.Status.ReasonCode == reasonChildDropped {
-				prompt = actGoOnWithoutPrompt
+				text = fmt.Sprintf(actGoOnWithoutPrompt, user, issue, summary.AwaitedWords(w.WaitsForFact))
 			}
-			confirmLabel, text = actStartAnywayLabel, fmt.Sprintf(prompt, user, issue, w.Issue)
 		case issue > 0:
 			text = fmt.Sprintf(actRetryPrompt, user, issue)
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -623,6 +623,10 @@ type TaskFacts struct {
 // WaitsForFact is an issue a task waits for, and what became of it: one of the Wait words.
 type WaitsForFact struct {
-	Issue int    `json:"issue"`
+	// Issue is its number in the room's repository, absent for one of another (Elsewhere) and for WaitHidden.
+	Issue int    `json:"issue,omitempty"`
 	Why   string `json:"why"`
+	// Elsewhere: it is an issue in another repository, which the room's readers may not be able to read. The
+	// fact does not name it: the project's page does, to whoever may.
+	Elsewhere bool `json:"elsewhere,omitempty"`
 	// Behind counts the tasks that wait behind the one that asks about a dropped or a missing issue, and
 	// never ran: a discard drops them with it.
@@ -636,8 +640,12 @@ const (
 	WaitDropped  = "dropped"  // it was closed as not planned, or as a duplicate
 	WaitMissing  = "missing"  // it was deleted, or moved to another repository
+	WaitCircle   = "circle"   // it waits for the task's own issue, directly or through others
+	WaitHidden   = "hidden"   // GitHub counts it and does not show it
 )
 
 func (w WaitsForFact) valid() bool {
-	return w.Issue > 0 && w.Behind >= 0 && slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing}, w.Why)
+	named := w.Issue > 0
+	return w.Issue >= 0 && w.Behind >= 0 && named != (w.Elsewhere || w.Why == WaitHidden) &&
+		slices.Contains([]string{WaitOpen, WaitReverted, WaitDropped, WaitMissing, WaitCircle, WaitHidden}, w.Why)
 }
 
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -428,5 +428,5 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 		at = t.Status.PhaseSince.Unix()
 	}
-	lost, closed := fmt.Sprintf("Agent factory task `%s` was waiting for it", t.Name), "this issue is"
+	said, lost, closed := summ.LostWords(w.Fact()), fmt.Sprintf("Agent factory task `%s` was waiting for it", t.Name), "this issue is"
 	if w.Behind > 0 {
 		closed = "their issues are"
@@ -437,8 +437,8 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 	_, retry := summ.AskWords(t.Status.Reason, w.Fact())
 	body := fmt.Sprintf("%s. %s%s.\n\n**To %s**, a maintainer comments `/factory retry`. "+
-		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", summ.LostWords(w.Fact()), lost, summ.BehindWords(w.Fact()),
+		"**To drop %s**, open [its room](%s/r/%s): %s then closed as not planned.", strings.ToUpper(said[:1])+said[1:], lost, summ.BehindWords(w.Fact()),
 		retry, summ.DropWords(w.Fact()), strings.TrimSuffix(roomsURL, "/"), t.Name, closed)
 	if w.Why != v1alpha1.WaitMissing {
-		body += fmt.Sprintf(" If #%d is reopened, or closed as completed after all, the question goes away by itself.", w.Issue)
+		body += fmt.Sprintf(" If %s is reopened, or closed as completed after all, the question goes away by itself.", summ.AwaitedWords(*w.Fact()))
 	}
 	body += " Without an answer, the task stops when its escalation expires."
@@ -446,5 +446,5 @@ func DependencyLost(t *v1alpha1.Task, maintainers []string, roomsURL string) Eve
 		body += "\n\n@" + strings.Join(maintainers, " @") + ": this task waits on a maintainer."
 	}
-	return Event{Key: fmt.Sprintf("dependency-lost-%d-%d", w.Issue, at), Class: ClassNeedsYou, Body: body}
+	return Event{Key: fmt.Sprintf("dependency-lost-%d-%d", w.Fact().Issue, at), Class: ClassNeedsYou, Body: body}
 }
 
@@ -796,5 +796,5 @@ func Retrying(t *v1alpha1.Task, by, after string) Event {
 	case w == nil:
 	case after == "waiting_dependency", after == "dependency_dropped":
-		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for #%d or any other issue, as @%s asked.", t.Name, w.Issue, by)
+		body = fmt.Sprintf("Agent factory task `%s` starts without waiting for %s, as @%s asked.", t.Name, summ.AnywayWords(*w.Fact()), by)
 	case after == "child_dropped":
 		body = fmt.Sprintf("Agent factory task `%s` goes on without #%d, as @%s asked.", t.Name, w.Issue, by)
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -177,4 +177,5 @@ var table = map[string]Words{
 	"private_code_unacknowledged":   {Short: "this repository is private code; a fact…", Long: "this repository is private code. " + PrivateCodeSentence + " A maintainer of the factory sets it on the Repository, then labels the issue again", Next: ""},
 	"private_repository":            {Short: "This factory runs as a demo, which serv…", Long: "This factory runs as a demo, which serves public repositories only: in the demo, an agent can read the model key and the GitHub token", Next: ""},
+	"project_stopped":               {Short: "its project was stopped", Long: "its project was stopped, or Maku doesn't follow it any more", Next: "someone who may start tasks here presses Start on the project's page"},
 	"project_umbrella":              {Short: "this issue is a project's umbrella", Long: "this issue is a project's umbrella: it groups its sub-issues and never becomes a task", Next: "label the sub-issue that should become a task"},
 	"prompt_invalid":                {Short: "the routine prompt failed validation", Long: "the repo-owned routine prompt failed validation or could not be read as a regular file", Next: "a maintainer fixes the routine prompt on the default branch and retries"},
@@ -252,4 +253,5 @@ var table = map[string]Words{
 	"waiting_daily_budget":          {Short: "waiting for tomorrow's budget", Long: "the factory's daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
 	"waiting_dependency":            {Short: "waiting for another issue", Long: "another issue comes first, and its work is not done yet", Next: "nothing to do: it starts once that issue is merged, or closed as completed"},
+	"waiting_project_paused":        {Short: "waiting: its project is paused", Long: "someone paused the project, or its umbrella issue is closed", Next: "nothing to do: it starts once someone resumes the project, on the project's page"},
 	"waiting_human_driver":          {Short: "a person drives its room; the hold ends…", Long: "a person drives its room; the hold ends when they hand the driver back or their lease lapses", Next: ""},
 	"waiting_human_priority":        {Short: "waiting behind a human task", Long: "a human task is waiting for the run slot ahead of this upkeep task", Next: "nothing to do: it starts once the queued human tasks clear"},
--- a/internal/humanapi/block.go
+++ b/internal/humanapi/block.go
@@ -120,5 +120,5 @@ func (s *Server) taskBlock(ctx context.Context, p authn.Principal, env taskEnvel
 		in.State = roomview.BlockPROpened
 		in.Next = "review the pull request when ready."
-	case env.sum.Status.WaitsFor != nil: // nobody works on it yet
+	case env.sum.Status.WaitsFor != nil, phase == "Triaged" && env.sum.Status.Next != "": // nobody works on it yet
 		in.State = roomview.BlockRunning
 		in.Status, in.Next = summary.StatusOf(env.sum, s.now()).Words, env.sum.Status.Next+"."
--- a/internal/humanapi/chatprojects.go
+++ b/internal/humanapi/chatprojects.go
@@ -403,4 +403,5 @@ func (s *Server) chatProjectRoomLive(ctx context.Context, roomCR *v1alpha1.Room)
 	}
 	state := summary.Coarse(taskPhase, roomCR.Status.Phase, s.nextRun(roomCR.Name))
+	facts := s.taskFacts(ctx, roomCR)
 	in := summary.StatusIn{
 		State: state,
@@ -410,5 +411,8 @@ func (s *Server) chatProjectRoomLive(ctx context.Context, roomCR *v1alpha1.Room)
 		Now:   s.now(),
 
-		WaitsFor: waitsFor(taskPhase, s.taskFacts(ctx, roomCR)),
+		WaitsFor: waitsFor(taskPhase, facts),
+	}
+	if taskPhase == "Triaged" {
+		in.ReasonCode = waitReason(facts)
 	}
 	in.MergedByHand = roomCR.Status.Task != nil && roomCR.Status.Task.MergedByHand
--- a/internal/humanapi/rooms.go
+++ b/internal/humanapi/rooms.go
@@ -752,5 +752,5 @@ func (s *Server) roomRows(ctx context.Context, p authn.Principal, f *roomFilter)
 		}
 		in := s.statusIn(room, row, web, live, expired)
-		in.WaitsFor = waitsFor(row.Task, facts)
+		in.WaitsFor, in.ReasonCode = waitsFor(row.Task, facts), row.Reason
 		ins = append(ins, in)
 		if row.State == summary.StateFailed || row.Task == "Escalated" { // an escalation names its reason too
--- a/internal/summary/runstatus.go
+++ b/internal/summary/runstatus.go
@@ -163,8 +163,15 @@ func StatusLine(in StatusIn) RunStatus {
 	case in.State == StateWaiting:
 		return s(KindWaiting, "⏳", "Waiting — for the next message or run")
-	case in.Phase == "Triaged" && in.WaitsFor != nil && in.WaitsFor.Why == envelope.WaitReverted:
-		return s(KindWaiting, "⏳", fmt.Sprintf("Waits for #%d: its change was reverted", in.WaitsFor.Issue))
 	case in.Phase == "Triaged" && in.WaitsFor != nil:
-		return s(KindWaiting, "⏳", fmt.Sprintf("Waits for #%d", in.WaitsFor.Issue))
+		w := "Waits for " + AwaitedWords(*in.WaitsFor)
+		switch in.WaitsFor.Why {
+		case envelope.WaitReverted:
+			w += ": its change was reverted"
+		case envelope.WaitCircle:
+			w += ", which waits for it too"
+		}
+		return s(KindWaiting, "⏳", w)
+	case in.Phase == "Triaged" && waitWords()[in.ReasonCode] != "":
+		return s(KindWaiting, "⏳", "Waiting — "+waitWords()[in.ReasonCode])
 	case in.State == StateQueued:
 		return s(KindQueued, "○", "Queued")
@@ -261,4 +268,9 @@ func ClosedLine(in StatusIn, by string) RunStatus {
 // stopWords are the stops the status line names (#644); web/src/run-status.ts holds the same.
 func stopWords() map[string]string {
-	return map[string]string{"cancelled": "cancelled", "discarded": "discarded", "issue_deleted": "issue deleted"}
+	return map[string]string{"cancelled": "cancelled", "discarded": "discarded", "issue_deleted": "issue deleted", "project_stopped": "its project was stopped"}
+}
+
+// waitWords is what holds back a task that waits for no issue and may not start yet; web/src/run-status.ts holds the same.
+func waitWords() map[string]string {
+	return map[string]string{"waiting_project_paused": "its project is paused"}
 }
--- a/internal/summary/summary.go
+++ b/internal/summary/summary.go
@@ -683,5 +683,5 @@ func View(st State, room, url string, sub matrix.Subject, standing GitHubStandin
 	if f := st.Facts; f != nil && f.WaitsFor != nil {
 		s.Status.WaitsFor = &WaitsFor{WaitsForFact: *f.WaitsFor}
-		if repo := repoOf(f); repo != "" {
+		if repo := repoOf(f); repo != "" && f.WaitsFor.Issue > 0 {
 			s.Status.WaitsFor.URL = fmt.Sprintf("https://github.com/%s/issues/%d", repo, f.WaitsFor.Issue)
 		}
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -184,4 +184,5 @@ var summaryReasonCodes = []string{
 	"waiting_human_priority",
 	"waiting_daily_budget",
+	"waiting_project_paused",
 	"waiting_room_log",
 	"waiting_broker_permission",
@@ -468,10 +469,40 @@ func WaitingWithPolicyBot(f *envelope.TaskFacts, policyBot bool) (reason, next s
 // waitsFor is why a task waits for another issue, and what ends the wait.
 func waitsFor(w envelope.WaitsForFact) (reason, next string) {
-	is, again := "it is still open", ""
-	if w.Why == envelope.WaitReverted {
+	const anyway = ". To start it anyway, a maintainer comments `/factory retry`"
+	name, is, again := AwaitedWords(w), "it is still open", ""
+	switch w.Why {
+	case envelope.WaitCircle:
+		return name + " comes first, and it waits for this one too", "remove one of the links between them on GitHub" + anyway
+	case envelope.WaitHidden:
+		return name + " comes first", "remove that link on GitHub once its work is done" + anyway
+	case envelope.WaitReverted:
 		is, again = "its change was reverted", " again"
 	}
-	return fmt.Sprintf("#%d comes first, and %s", w.Issue, is),
-		fmt.Sprintf("nothing to do: it starts once #%d is merged%s, or closed as completed%s. To start it anyway, a maintainer comments `/factory retry`", w.Issue, again, again)
+	reason = name + " comes first, and " + is
+	if w.Elsewhere {
+		name = "that issue"
+	}
+	return reason, fmt.Sprintf("nothing to do: it starts once %s is merged%s, or closed as completed%s", name, again, again) + anyway
+}
+
+// AwaitedWords names the issue w is about. A room does not name one of another repository, which its readers may not
+// be able to read.
+func AwaitedWords(w envelope.WaitsForFact) string {
+	switch {
+	case w.Why == envelope.WaitHidden:
+		return "an issue Maku can't see"
+	case w.Elsewhere:
+		return "an issue in another repository"
+	}
+	return fmt.Sprintf("#%d", w.Issue)
+}
+
+// AnywayWords is what a task no longer waits for once it starts anyway: every issue, w's by its number where a room
+// names it.
+func AnywayWords(w envelope.WaitsForFact) string {
+	if w.Why == envelope.WaitHidden || w.Elsewhere {
+		return "any other issue"
+	}
+	return AwaitedWords(w) + " or any other issue"
 }
 
@@ -509,9 +540,9 @@ func LostWords(w *envelope.WaitsForFact) string {
 	case w == nil:
 	case w.Why == envelope.WaitReverted:
-		return fmt.Sprintf("#%d was reverted", w.Issue)
+		return AwaitedWords(*w) + " was reverted"
 	case w.Why == envelope.WaitDropped:
-		return fmt.Sprintf("#%d was dropped", w.Issue)
+		return AwaitedWords(*w) + " was dropped"
 	case w.Why == envelope.WaitMissing:
-		return fmt.Sprintf("Maku can't find #%d any more", w.Issue)
+		return fmt.Sprintf("Maku can't find %s any more", AwaitedWords(*w))
 	}
 	return ""
@@ -540,9 +571,11 @@ func waiting(f *envelope.TaskFacts, policyBot bool) (reason, next string) {
 	next = nextStep(f)
 	switch f.Phase {
-	case "Triaged": // on its way to a run, unless it waits for another issue
-		if f.WaitsFor == nil {
+	case "Triaged": // on its way to a run, unless something comes first
+		switch {
+		case f.WaitsFor != nil:
+			return waitsFor(*f.WaitsFor)
+		case f.Reason == "":
 			return "", ""
 		}
-		return waitsFor(*f.WaitsFor)
 	case "Queued":
 		if why == "" {
--- a/internal/webhook/events.go
+++ b/internal/webhook/events.go
@@ -290,6 +290,6 @@ func (t *Tracker) task(room, repo string, f envelope.TaskFacts) []Event {
 	}
 	phase := f.Phase
-	if phase == "Triaged" && f.WaitsFor != nil {
-		phase = "" // another issue comes first: it is triaged, to a subscriber, once nothing holds it back
+	if phase == "Triaged" && (f.WaitsFor != nil || f.Reason != "") {
+		phase = "" // something comes first: it is triaged, to a subscriber, once nothing holds it back
 	}
 	if phase == t.phase {
````

- [ ] **Step 5: Say the same on the web**

````diff
--- a/web/src/api.ts
+++ b/web/src/api.ts
@@ -2,4 +2,5 @@
 
 import type { RoomEvent } from "./conn";
+import type { WaitsFor } from "./run-status";
 
 // Where the page goes; an object so tests can replace it (jsdom does not navigate).
@@ -89,5 +90,5 @@ export interface NeedItem {
   deeper?: { workflow: string; ceilingMicroUSD?: number };
   retryHeld?: boolean; // recovery: the factory refuses a plain retry (the task cap holds, F-4)
-  waitsFor?: { issue: number; why: string; behind?: number }; // recovery: the issue the task waited for was dropped, or is missing; the tasks a drop takes along
+  waitsFor?: WaitsFor; // recovery: the issue the task waited for was dropped, or is missing; the tasks a drop takes along
   action?: { kind: string; label: string; url?: string };
   source?: { kind: string; seq?: number; reason?: string };
--- a/web/src/controls.ts
+++ b/web/src/controls.ts
@@ -9,4 +9,5 @@ import { icon } from "./icons";
 import { personEl, personName } from "./person";
 import type { RoomState } from "./room-state";
+import { anywayWords, type WaitsFor } from "./run-status";
 import type { Summary } from "./summary";
 
@@ -327,5 +328,5 @@ export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomSta
   const status = el("span", { className: "stop-ack" });
   status.setAttribute("role", "status");
-  let issue = 0; // the one it waits for, 0 for none
+  let waits: WaitsFor | undefined; // the issue it waits for
   const start = confirmButton("Start anyway", "start_anyway", () => {
     const b = start.querySelector("button")!;
@@ -338,5 +339,5 @@ export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomSta
       status.textContent = !f ? stopStalledText : f.rejected ? rejection(f.rejected, "retry") : "Start requested — a run starts next.";
     });
-  }, undefined, { note: () => `It starts now, without waiting for #${issue} or any other issue.` });
+  }, undefined, { note: () => `It starts now, without waiting for ${anywayWords(waits)}.` });
   const span = el("span", { className: "confirm", hidden: true });
   span.append(start, status);
@@ -344,5 +345,5 @@ export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomSta
   const refresh = () => {
     const role = you()?.role;
-    span.hidden = state.sealed || !issue || !on() || (role !== "owner" && role !== "collaborator");
+    span.hidden = state.sealed || !waits || !on() || (role !== "owner" && role !== "collaborator");
     if (span.hidden) { start.disarm(); start.querySelector("button")!.disabled = false; status.textContent = ""; }
   };
@@ -352,5 +353,5 @@ export function mountStartAnyway(root: HTMLElement, conn: Sender, state: RoomSta
     onAck: acks.onAck,
     setSummary(s?: Summary) {
-      issue = s?.status.phase === "Triaged" ? s.status.waitsFor?.issue ?? 0 : 0;
+      waits = s?.status.phase === "Triaged" ? s.status.waitsFor : undefined;
       refresh();
     },
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -19,5 +19,5 @@ import { answers, busy } from "./busy";
 import { act, approvalAnchor, approvalCard, button, confirmButton, el, keyed, named, rejection, renderFetchError, type Sender } from "./controls";
 import type { RoomState } from "./room-state";
-import { lostWords } from "./run-status";
+import { anywayWords, awaitedWords, lostWords } from "./run-status";
 import { inlineCode, needsItems, spendWords, type ProposedPlan, type Summary } from "./summary";
 
@@ -152,5 +152,5 @@ const lostPart = (n: NeedItem) => n.id === "child_dropped";
 // again deeper only when a deeper workflow is offered. A dropped dependency's says what happened.
 export function recoveryTitle(n: NeedItem): string {
-  if (n.waitsFor) return lostWords(n.waitsFor);
+  if (n.waitsFor) return cap(lostWords(n.waitsFor));
   if (n.retryHeld) return n.deeper?.workflow ? "Run this task again, deeper?" : n.id === "budget-task" ? "Close this room?" : "The task cannot run again";
   return "Run this task again?";
@@ -328,5 +328,5 @@ export function needCard(n: NeedItem, ctx: { hands: NeedHands; release?: () => v
     performed = !!(start || drop);
     if (start) bar.append(choice(confirmButton("Start anyway", "need-retry", () => start(false), undefined, { tone: "primary" }),
-      lostPart(n) ? `The other parts go on without #${n.waitsFor.issue}.` : `It starts now, without waiting for #${n.waitsFor.issue} or any other issue. ${leftWords(ctx.left)}`));
+      lostPart(n) ? `The other parts go on without ${awaitedWords(n.waitsFor)}.` : `It starts now, without waiting for ${anywayWords(n.waitsFor)}. ${leftWords(ctx.left)}`));
     const all = 1 + (n.waitsFor.behind ?? 0); // with what waits behind it
     if (drop) bar.append(choice(confirmButton(all > 1 ? `Drop all ${all}` : "Drop this task", "need-drop", drop, undefined, { tone: "destructive" }),
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -6,4 +6,5 @@
 import { statusIcon } from "./icons";
 import { needType, needTypeRank } from "./needs";
+import type { WaitsFor } from "./run-status";
 import { ago } from "./summary";
 
@@ -14,5 +15,5 @@ export interface RoomRow {
   prURL?: string; // the pull request on GitHub; absent from an older broker
   following?: boolean; needsYou?: number;
-  need?: { kind: string; type?: string; id: string; what: string; url?: string; retryHeld?: boolean; waitsFor?: { issue: number; why: string } };
+  need?: { kind: string; type?: string; id: string; what: string; url?: string; retryHeld?: boolean; waitsFor?: WaitsFor };
   lastEventAt?: string;
   // status is the room page's status line, computed by the broker (summary.StatusLine): fixed words
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -18,5 +18,5 @@ export interface StatusIn {
   pr?: number; issue?: number;
   mergedByHand?: boolean; // a person merged the pull request, not Maku and not another App
-  waitsFor?: { issue: number; why: string }; // the issue the task waits for or asks about, and what became of it
+  waitsFor?: WaitsFor; // the issue the task waits for or asks about, and what became of it
   mine?: number; others?: number; // live approvals the viewer may decide, and those only others may
   step?: { kind: string; label?: string; approve?: boolean } | null; // approve: an approval settles the PR
@@ -24,4 +24,8 @@ export interface StatusIn {
 }
 
+// WaitsFor names an issue by its number in the room's repository. One of another repository (elsewhere), or one that
+// Maku can't see (hidden), has no number here.
+export interface WaitsFor { issue?: number; why: string; elsewhere?: boolean; behind?: number; url?: string }
+
 // FAILURES is why a task failed, in words, by the factory's reason code.
 const FAILURES: Record<string, string> = {
@@ -35,12 +39,23 @@ const FAILURES: Record<string, string> = {
 
 // The stops the status line names (#644), as internal/summary/runstatus.go's stopWords.
-const STOPS: Record<string, string> = { cancelled: "cancelled", discarded: "discarded", issue_deleted: "issue deleted" };
+const STOPS: Record<string, string> = { cancelled: "cancelled", discarded: "discarded", issue_deleted: "issue deleted", project_stopped: "its project was stopped" };
+
+// What holds back a task that waits for no issue and may not start yet, as internal/summary/runstatus.go's waitWords.
+const WAITS: Record<string, string> = { waiting_project_paused: "its project is paused" };
 
 const ROLE = /^[a-z][a-z0-9-]{0,23}$/;
 
+// awaitedWords names the issue w is about: internal/summary/waiting.go's AwaitedWords.
+export const awaitedWords = (w: WaitsFor): string =>
+  w.why === "hidden" ? "an issue Maku can't see" : w.elsewhere ? "an issue in another repository" : `#${w.issue}`;
+
+// anywayWords is what a task no longer waits for once it starts anyway: internal/summary/waiting.go's AnywayWords.
+export const anywayWords = (w?: WaitsFor): string =>
+  !w || w.why === "hidden" || w.elsewhere ? "any other issue" : `${awaitedWords(w)} or any other issue`;
+
 // lostWords is what became of the issue a task asks about, "" for one that is open: internal/summary/waiting.go's LostWords.
-export function lostWords(w?: { issue: number; why: string }): string {
-  if (w?.why === "missing") return `Maku can't find #${w.issue} any more`;
-  return w?.why === "dropped" || w?.why === "reverted" ? `#${w.issue} was ${w.why}` : "";
+export function lostWords(w?: WaitsFor): string {
+  if (w?.why === "missing") return `Maku can't find ${awaitedWords(w)} any more`;
+  return w?.why === "dropped" || w?.why === "reverted" ? `${awaitedWords(w)} was ${w.why}` : "";
 }
 
@@ -71,5 +86,9 @@ export function statusLine(i: StatusIn): RunStatus {
   if (i.phase === "AwaitingHuman") return s("waiting", "⏳", "Waiting on a maintainer");
   if (i.state === "waiting_for_human") return s("waiting", "⏳", "Waiting — for the next message or run");
-  if (i.phase === "Triaged" && i.waitsFor) return s("waiting", "⏳", `Waits for #${i.waitsFor.issue}${i.waitsFor.why === "reverted" ? ": its change was reverted" : ""}`);
+  if (i.phase === "Triaged" && i.waitsFor) {
+    const { why } = i.waitsFor;
+    return s("waiting", "⏳", `Waits for ${awaitedWords(i.waitsFor)}${why === "reverted" ? ": its change was reverted" : why === "circle" ? ", which waits for it too" : ""}`);
+  }
+  if (i.phase === "Triaged" && i.reasonCode && Object.hasOwn(WAITS, i.reasonCode)) return s("waiting", "⏳", `Waiting — ${WAITS[i.reasonCode]}`);
   if (i.state === "queued") return s("queued", "○", "Queued");
   if (i.state === "running") {
--- a/web/src/summary.ts
+++ b/web/src/summary.ts
@@ -12,4 +12,5 @@ import { approvalAnchor, el } from "./controls";
 import { ago as durationAgo } from "./duration";
 import { usd } from "./format";
+import type { WaitsFor } from "./run-status";
 
 export interface RunModel { run: string; model?: string; effort?: string }
@@ -93,5 +94,5 @@ export interface Summary {
     reasonCode?: string; // the factory's raw reason code, the status line's key
     next?: string; // what happens or who acts next
-    waitsFor?: { issue: number; why: string; behind?: number; url?: string }; // the issue the task waits for before it starts
+    waitsFor?: WaitsFor; // the issue the task waits for before it starts
     // The scoper's ready plan while a plan-first task waits in plan review: agent-written, set as text.
     proposedPlan?: ProposedPlan;
@@ -131,5 +132,5 @@ export interface Summary {
     type?: string; act?: string;
     id: string; what: string; head?: string; deadline?: string; url: string; author?: string; approve?: boolean;
-    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean; why?: string; waitsFor?: { issue: number; why: string; behind?: number } }[];
+    deeper?: { workflow: string; ceilingMicroUSD?: number }; retryHeld?: boolean; why?: string; waitsFor?: WaitsFor }[];
   // The one thing to do for the room and where: "pr" and "answer" are on GitHub, "approve" on this page.
   // approve: the pr step is an approval of the current commit, not a merge by hand.
````

- [ ] **Step 6: Make the generated files**

```bash
task crd:gen
go run ./hack/gen-reasons.go
cd web && npx tsc --noEmit && npm run build
```

- [ ] **Step 7: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -619,5 +619,5 @@ keeps only the notes after `seq` N; pass back the number of the previous answer'
 | `apiVersion` | `summary/v1`, the contract both renderers check |
 | `room`, `url` | The room id and its page |
-| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, or the lost part its split asks about, `why`: `open`, `reverted`, `dropped` or `missing`, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
+| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue or with its project paused, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue?, elsewhere?, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, or the lost part its split asks about, `why`: `open`, `reverted`, `dropped`, `missing`, `circle` (it waits for this task's issue too) or `hidden` (GitHub counts it and does not show it), `elsewhere: true` in place of the number for one of another repository, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
 | `runs` | The task's run history, oldest first, at most 20, from the factory's latest facts: `id`, `role`, `trigger?`, `startedAt?`, `endedAt?`, `outcome?` (`succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`; absent while the run goes on), `verdict?` (at most 32 bytes), `microUSD?` (the run's dollars). Absent when the task has none. Kept in a sealed room, like `status.spend`: they are facts, not needs |
 | `needsYou` | `kind: merge` (owners; `id` is the PR number): the task is `AwaitingHuman` on a PR; `what` says how to merge under the repository ruleset (the bypass box, or `gh pr merge N --squash --admin --repo owner/name`), `url` is the PR. With `approve: true` the factory's approval returns the hand-off (`merge.approveToMerge`, the task's facts `mergeByApproval`): `what` says to approve the head read, by its commit (`gh api repos/owner/name/pulls/N/reviews -f commit_id=<sha> -f event=APPROVE`), and the merger merges it. `[{kind: approval, id, what, deadline, url}]`: the pending approvals the caller could decide in the web UI. Each carries a link to its card in the room, never a command. `kind: answer` (owners; `id` is the issue number): an Escalated task waits for its issue's author (`needs_author`); `author?` is the author's GitHub login, `url` the issue, and `planFirst: true` marks a `plan-first` task, whose retry shows a plan for approval. `kind: hold` (no `deadline`): the factory's task is `Queued` behind a hold on the room (a person driving it, or another run in it), listed for its driver and owner; `id` is the wait (`waiting_human_driver`, `waiting_room_busy`), `what` says what releases it, `url` is the room. It goes with the factory's next facts |
@@ -858,5 +858,5 @@ off, it is a `404`, and `inbox` lists the caller's own tasks instead.
 | `apiVersion` | `needs/v1` |
 | `scope?` | Effective scope (`mine` or `team`) |
-| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`, or about a split whose part was, or was `reverted`; a retry goes on without that issue, a stop with `discard` drops the task and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
+| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue?, elsewhere?, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`, or about a split whose part was, or was `reverted`; a retry goes on without that issue, a stop with `discard` drops the task and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
 | `teamItems?` | Present when `scope=team` and non-empty: open actionable teammate needs the caller has standing to unblock (four-eyes approvals, requested PR reviews, proposed splits), each carrying `author?` |
 | `cursor` | This answer's instant, truncated to the second: ask with it as `since` |
--- a/website/content/docs/reference/event-envelope.md
+++ b/website/content/docs/reference/event-envelope.md
@@ -149,5 +149,5 @@ see [the room log]({{< relref "/docs/reference/room-log.md#output-events" >}}).
 | `run_requested` | `role`, `runId`, `via: manifest \| factory`, `baseRef`, `taskUrl` (a reviewer's PR), `consumed`: the refs of the queued messages its brief quoted, moved to `consumed` in the same transaction | Broker, on a human's `start_run` |
 | `policy_decision`, `decision_applied` | `callId`, `class`, `decision` (`allow` or `deny`, the bridge's local verdict; a `human` class shows as `approval_requested` instead); or `ref`, `runId`: an approver's decision the bridge answered the harness with | Bridge |
-| `task` | `phase`, `reason?`, `waitsFor?{issue, why, behind?}` (the issue the task waits for, or the lost part its split asks about, and what became of it: `open`, `reverted`, `dropped` or `missing`; `behind` counts the tasks a discard drops with one that asks), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
+| `task` | `phase`, `reason?`, `waitsFor?{issue?, elsewhere?, why, behind?}` (the issue the task waits for, or the lost part its split asks about, and what became of it: `open`, `reverted`, `dropped`, `missing`, `circle` for one that waits for this task's issue too, or `hidden` for one that GitHub counts and does not show; one of another repository is `elsewhere`, without its number: the room's readers may not be able to read it; `behind` counts the tasks a discard drops with one that asks), `request?{scope?, acceptance?}` (whether the request named what to touch/leave alone and how to check the result, without carrying any text), `run?{id, role, persona?, trigger?, startedAt?, endedAt?, outcome?, verdict?, microUSD?, provenance?{factoryVersion?, compositionRevision?, harnessImage?, servedModels?}}`, `runs?[]` (`persona` is what the run is for, a lowercase name of 1 to 32 characters `[a-z][a-z0-9-]`, set by the factory alone; the run history, oldest first, at most 20, each shaped like `run`; `outcome` is `succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`, empty while the run goes on; `verdict` at most 32 bytes; `microUSD` the run's dollars), `budget?{usedTokens, limitTokens}`, `profile?{name, source, cohort, recommended?, reason?, why?}` (the active workflow and evaluation cohort from the Task's status; `source` is `label`, `floor`, `control`, `treatment`, `scoper` or `escalation`, `cohort` is `labeled`, `control` or `treatment`; `recommended` and `why` record the scoper's choice even when observe mode keeps the floor; omitted for older tasks), `spend?{usedMicroUSD, limitMicroUSD?}` (the task's dollars), `spendFinal?` (`true` when the factory claims that `spend` is the task's last figure: its runs priced again, after the settle window, and the figure left unbucketed by the factory's facts key; absent while the dollars may still move and for a task whose runs the meter could not price, so a surface that prints dollars reads it first and says `spend settling` or `spend unpriced` in place of a figure), `issue?{number, url, author?, labelledBy?}` (`author` as GitHub reports it; a view names it only when it is a GitHub login, 1 to 39 letters and digits with single inner hyphens, or an App's `<slug>[bot]`, and otherwise says "the issue's author"), `pr?{number, url, head?, approvable?, author?, reviewers?, approvedBy?, approvedCommit?, approvalStale?, evidenceComment?, mergedBy?, humanCommits?, changedFiles?, lookFirst?}` (the maintainer's approval an `AwaitingHuman` agents pull request shows with `merge.approveToMerge` off, beside its reason, which stands: `approvedBy` a GitHub login, `approvedCommit` up to 64 lowercase hex characters, `approvalStale` empty while current, else `older_commit` (newer commits landed) or `before_runs_ended` (an approval of the head submitted before the task's last pushing run ended); neither of the last two without `approvedBy`; `lookFirst` holds up to 4 short diff facts computed when handing an `AwaitingHuman` pull request to a person), `origin?` (the room id of the investigate task whose published issue started this task; the webhook tracker repeats it on every event of the room), `plan?` (the personas the task expects to run, in order, each a persona name, at most 8), `split?{of, parts?[]}` (a split parent's parts: `of` 2 to 5, at most `of` parts, each `{index, issue, room, outcome?}` with `index` 1 to `of`, `room` a room id, `outcome` `landed`, `dropped` or `reverted`, empty while open), `parent?{room, issue, index, of}` (on a part's room: the task it was split from, `room` a room id, `of` 2 to 5, `index` 1 to `of`), `monitor?` (the post-merge monitor's verdict, `healthy`, `regression` or `inconclusive`, only for a task with an `origin`; final once set, so the webhook tracker sends `room.monitor_verdict` once), `mergeByApproval?` (an `AwaitingHuman` pull request a maintainer's approval returns to the gate, as the hand-off comment says: `merge.approveToMerge` on, an agents class, a reason no human must fix on the PR), `retryHeld?` (an `Escalated` `budget-task` task whose enforced task cap still leaves less than a whole run: a plain retry is refused `task_cap_holds`, so no view offers one), `chatAct?{kind, proof}` (the last chat action the factory recorded on the task: `kind` in `stop | retry | answer | plan | split`, `proof` in `signed | unsigned`), `policy?{class?, mode, gateOff?, approveToMerge?, adopted?, conditions?{allowedFiles?, protectedFiles?, modifyOnly?, maxPatchFiles?, maxModifiedLines?, diffShape?, holdoutChecks?, maxPerDay?, adoptLogins?, requiredLabel?, oracle?}, classes?[]{name, mode, adopted?}, mergedHow?, name?, decision?, signal?, truncated?}` (the merge policy that governs the task, from the factory's config: `mode` `live`, `shadow` or `unarmed`; `signal` is what checks the meaning of the policy named by `name` (`links-only`, `semver-patch`, `semver-minor`, `oracle`, `contract` or `none`, see [merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})); at most 16 classes, each list at most 8 entries of at most 120 characters, class names `[a-z0-9-]`, `mergedHow` `class` or `approved`; the room's own repository only, so it is as visible as the room): the factory's facts about the room's task, which the room summary and the Room's `status.task` read. The latest by `seq` wins; a fork reads only its own, after `forked_from` | The factory, through the system route `POST /v1/rooms/{id}/task`: no bridge, room tool or human can write it |
 | `forked_from` | `room`, `seq`, `commit?` (the latest agent commit at or before `seq`: the fork's first `baseRef`, and its PRs' `Forked-from: agent/<room>@<commit>`), `note?` (redacted) | The forker, a human |
 | `commit` | — (no writer sets it yet) | — |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -98,4 +98,11 @@ When a maintainer's workflow pin ([Pinning a workflow]({{< relref "/docs/concept
 The room page and `maku status` show the reason and the next step below; the factory's issue comments use the same words.
 
+**Triaged:** the task has its room, and something else comes first.
+
+| Reason | Why |
+|---|---|
+| `waiting_dependency` | Another issue comes first, and its work is not done yet. Next step: nothing to do, the task starts once that issue is merged, or closed as completed; `/factory retry` starts it anyway |
+| `waiting_project_paused` | Someone paused the project that the task belongs to, or its umbrella issue is closed. Next step: resume the project on its page |
+
 **Queued:** the next run waits. Next step, unless the row says otherwise: nothing to do, the run starts once the room and the factory are free.
 
@@ -259,5 +266,5 @@ A task ends with one of these:
 | `Rejected` | `text_too_long` (over `caps.maxTextBytes`), `daily_task_cap` (`caps.tasksPerDay`), `overlap_active_duplicate` (an enforced exact or scoper-confirmed active outcome match; see [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}})), `skill_not_found` (a `skill: remove` request names a skill absent from the default branch), `skill_removal_branch_exists` (an earlier `maku/skill-remove-<name>` branch still exists; a maintainer deletes it and re-files), `skill_removal_unsupported` (the skill's directory is a symlink or file, holds a submodule or more than 500 files, or GitHub returned a truncated tree; remove it by hand), `skill_removal_off` (no App connection with `contents: write` is wired to open a removal pull request). Fix it and re-apply `factory/ready`; an overlap refusal's citations identify the existing work to reuse or coordinate with |
 | `Closed` | `pr_closed`, `stale`, `child_dropped` (a split went on without every one of its parts) |
-| `Stopped` | `stopped_by_label`, `stopped_by_annotation`, `superseded`, `kill_switch`, `escalation_expired`, `family_dropped` (a part stopped because its parent task did), `cancelled` (its owner or a maintainer cancelled it), `issue_deleted`, `issue_closed` (its issue was closed while it had no pull request) |
+| `Stopped` | `stopped_by_label`, `stopped_by_annotation`, `superseded`, `kill_switch`, `escalation_expired`, `family_dropped` (a part stopped because its parent task did), `cancelled` (its owner or a maintainer cancelled it), `issue_deleted`, `issue_closed` (its issue was closed while it had no pull request), `project_stopped` (the project that started it was stopped, or Maku doesn't follow it any more) |
 | `Reverted` | `main_red`, `revert_requested` |
 
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -55,5 +55,5 @@ stop) can follow almost any phase.
 | `spec.skillRequest` | `kind` (`generate`, `import` or `remove`), `sentence` (≤ 1024 bytes, for `generate`), `name` (1–64 lowercase DNS-like skill directory name, for `remove`): set at intake when a maintainer's issue starts with `skill:`, assigning the built-in class `skill`. `skill: remove` tasks are excluded from `caps.tasksPerDay` (`SpendsDailyCap`, alongside `adopt` tasks) because they open their removal pull request with no room, no run and no model |
 | `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
-| `status.waitsFor` | The issue the task waits for, or the lost part its split asks about: `issue`, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate) or `missing` (deleted, or moved to another repository). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
+| `status.waitsFor` | The issue the task waits for, or the lost part its split asks about: `issue`, its `repository` when that is not the task's own, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate), `missing` (deleted, or moved to another repository), `circle` (it waits for this task's issue too) or `hidden` (GitHub counts it and does not show it, so there is no `issue`). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
 | `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
 | `status.classification` | The classifier's `tier`, `confidence`, `classifier`, `fallback` (`none`, `default`, `static`), `shadow` verdicts, `control` (forced to `frontier`) and `fit` (scored at the end) |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 8: See them pass**

```bash
go test ./internal/factory/reconciler -run 'Project|Pause|Issue|Depend|Split|Wait|Drop|Anyway' -count=1
go test ./internal/envelope ./internal/summary ./internal/webhook ./internal/chat/slack ./internal/humanapi -run 'TaskFacts|Waits|StatusLine|RunStatus|StartAnyway|UserAudience|ProjectCard|RoomRow' -count=1
cd web && npx vitest run test/needs.test.ts test/room.test.ts test/run-status.test.ts
```

- [ ] **Step 9: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal web website/content/docs/reference
git commit -m "feat(factory): start a project's task when everything before it is done"
```

## Task 5: An issue edited since its Start

A project's task may wait for days, and its issue may change meanwhile. When whoever last changed the text and the title may start tasks in that repository, the task runs with the new text. Otherwise it asks first (PJ15): nobody who may start it has approved those words. It uses the card that an escalated task has today, so **Retry** is the answer.

**Files:**
- Create: `internal/factory/reconciler/edited.go`
- Modify: `internal/factory/forge/forge.go`, `internal/factory/forge/github.go`, `internal/factory/intake/issues.go`, `internal/factory/intake/projects.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/api/answers.go`, `api/factory/v1alpha1/task_types.go`, `internal/factory/reasons/reasons.go`, `internal/summary/needs.go`, `internal/summary/runstatus.go`, `internal/summary/waiting.go`, `web/src/needs.ts`, `web/src/run-status.ts`, `website/content/docs/concepts/factory.md`, `website/content/docs/reference/narration.md`, `website/content/docs/reference/task-crd.md`, `website/content/docs/use/workflow/when-things-go-wrong.md`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml` and its copy in `charts/agent-factory-crds/files/`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Test: `internal/factory/reconciler/edited_test.go` (new), `internal/factory/forge/github_test.go`, `internal/factory/intake/projects_test.go`, `internal/factory/api/answers_test.go`, `internal/summary/needs_test.go`, `internal/summary/runstatus_cases.json`, `web/test/needs.test.ts`

**Interfaces:**
- Consumes: task 1's `TaskSpec.Project`, task 3's `startedBy`, and `Reconciler.CanWrite`, as it is
- Produces:
  - `forge.Issue` gains `EditedBy string` and `TitleEditedBy string`; `(i Issue) EditedSince(at time.Time) []string`
  - In the reconciler: `(r *Reconciler) edited(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error)`, asked in `Queued` before the first run; `(r *Reconciler) takeEdited(ctx context.Context, t *v1alpha1.Task) error`; `ReasonIssueEdited = "issue_edited"`
  - In intake: `(p *IssuePoller) mayStart(ctx context.Context, cfg *config.Config, logins ...string) (bool, error)`, and the refusal `edited_after_start`
  - `TaskStatus.EditedText string`, the digest of the text that the task reads next or asks about

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/api/answers_test.go
+++ b/internal/factory/api/answers_test.go
@@ -5,6 +5,11 @@ package api_test
 import (
 	"net/http"
+	"slices"
 	"strings"
 	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"sigs.k8s.io/controller-runtime/pkg/client"
 
 	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
@@ -285,2 +290,27 @@ func TestAnswerAcceptanceQuestionDoesNotAskAgain(t *testing.T) {
 	}
 }
+
+// A maintainer's answer starts the issue again in a new task: it is still the work that the project's Start approved,
+// after the same issues and under the same workflow.
+func TestAnAnswerKeepsTheTasksProject(t *testing.T) {
+	tk := makeActTask("3buqdlot", factoryv1.PhaseEscalated, "needs_author")
+	tk.Labels = map[string]string{factoryv1.LabelProject: "zrhrt6hq"}
+	tk.Spec.Project = &factoryv1.TaskProject{Name: "zrhrt6hq", Start: metav1.NewTime(actNow.Add(-time.Hour).Truncate(time.Second))}
+	tk.Spec.DependsOn = []int32{6}
+	tk.Spec.Intake = &factoryv1.TaskIntake{Profile: "careful", Login: "Smana"}
+	env := newActEnv(t, tk)
+	env.forge.SetIssue(makeQuestionIssue("contributor"))
+	if got := actResult(t, postAct(t, env.srv, "slack", "/v1/tasks/3buqdlot/answers", `{"onBehalfOf":"slack:T01ABC/UMAINT","text":"use task check"}`)); got != api.AnswerRestarted {
+		t.Fatalf("result = %q, want %q", got, api.AnswerRestarted)
+	}
+	var list factoryv1.TaskList
+	if err := env.client.List(t.Context(), &list, client.MatchingLabels{factoryv1.LabelProject: "zrhrt6hq"}); err != nil || len(list.Items) != 2 {
+		t.Fatalf("%d tasks carry the project's label, err %v", len(list.Items), err)
+	}
+	for _, got := range list.Items {
+		if p, in := got.Spec.Project, got.Spec.Intake; p == nil || p.Name != "zrhrt6hq" || !p.Start.Equal(&tk.Spec.Project.Start) ||
+			!slices.Equal(got.Spec.DependsOn, []int32{6}) || in == nil || in.Profile != "careful" {
+			t.Errorf("task %s: project %+v, after %v, intake %+v", got.Name, p, got.Spec.DependsOn, in)
+		}
+	}
+}
--- a/internal/factory/forge/github_test.go
+++ b/internal/factory/forge/github_test.go
@@ -494,4 +494,11 @@ func newFakeGitHub(t *testing.T, pub *rsa.PublicKey, now func() time.Time) *fake
 			return
 		}
+		if strings.Contains(string(b), `"number":19`) { // edited since it was opened: its body by a person, its title by the App
+			_, _ = io.WriteString(w, strings.NewReplacer(
+				`"lastEditedAt":null`, `"lastEditedAt":"2026-09-27T10:00:00Z","editor":{"__typename":"User","login":"dev1"}`,
+				`{"createdAt":"2026-09-27T09:04:00Z"}`, `{"createdAt":"2026-09-27T09:04:00Z","actor":{"__typename":"Bot","login":"ogenki-agent-factory"}}`,
+			).Replace(issueJSON))
+			return
+		}
 		_, _ = io.WriteString(w, issueJSON)
 	}))
@@ -1465,4 +1472,29 @@ func TestIssueAuthorIsItsLogin(t *testing.T) {
 }
 
+// The body and the title of an issue are edited apart, and GitHub names who last changed each.
+func TestWhoEditedAnIssue(t *testing.T) {
+	iss, err := newRig(t).g.Issue(t.Context(), 19)
+	if err != nil {
+		t.Fatal(err)
+	}
+	const app = "ogenki-agent-factory[bot]"
+	for name, tc := range map[string]struct {
+		since time.Time
+		want  []string
+	}{
+		"both changed since":             {iss.TitleEditedAt.Add(-time.Minute), []string{"dev1", app}},
+		"only the body changed since":    {iss.TitleEditedAt, []string{"dev1"}},
+		"nothing changed since the last": {iss.LastEditedAt, nil},
+	} {
+		if got := iss.EditedSince(tc.since); !slices.Equal(got, tc.want) {
+			t.Errorf("%s: %q, want %q", name, got, tc.want)
+		}
+	}
+	iss.EditedBy = "" // the account is gone
+	if got := iss.EditedSince(iss.TitleEditedAt); !slices.Equal(got, []string{""}) {
+		t.Errorf("an edit by nobody GitHub names is still an edit: %q", got)
+	}
+}
+
 func TestIssueAndLabels(t *testing.T) {
 	r := newRig(t)
--- a/internal/factory/intake/projects_test.go
+++ b/internal/factory/intake/projects_test.go
@@ -93,7 +93,23 @@ func TestAProjectsStartBeginsATask(t *testing.T) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(-time.Minute)})
 		}, "github:Smana in zrhrt6hq"},
-		"edited since the Start": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+		"edited since by someone who may start tasks": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "Smana"})
+		}, "github:Smana in zrhrt6hq"},
+		"edited since by someone who may not": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "someone"})
+		}, "edited_after_start"},
+		"renamed since by someone who may not, then edited by someone who may": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", TitleEditedAt: t0.Add(time.Minute), TitleEditedBy: "someone",
+				LastEditedAt: t0.Add(2 * time.Minute), EditedBy: "Smana"})
+		}, "edited_after_start"},
+		"made a skill request since by someone who may start tasks and maintains nothing": {func(p *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
+			cfg := p.Cfg.(*config.Config)
+			cfg.Repositories[0].Access = config.RepositoryAccess{Start: config.AccessWrite}
+			cfg.Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 20}}
+			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Body: "skill: generate Release notes", LastEditedAt: t0.Add(time.Minute), EditedBy: "dev1"})
+		}, "skill_request_not_maintainer"},
+		"edited since by an account that is gone": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute)})
-		}, "edited_after_label"},
+		}, "edited_after_start"},
 		"an issue the Start does not name": {func(_ *IssuePoller, _ *forgetest.Fake, pr *v1alpha1.Project) {
 			pr.Status.Record.Starts[0].Issues[0].Issue = 414
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/edited_test.go
@@ -0,0 +1,115 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"strings"
+	"testing"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+const accepted = "\n\n## Acceptance check\n- tests pass"
+
+// edit is issue 13 of the test project as by left it, ago before now.
+func edit(body, by string, ago time.Duration) forge.Issue {
+	return forge.Issue{Number: 13, State: "OPEN", Title: "A change", Body: body, LastEditedAt: now.Add(-ago), EditedBy: by}
+}
+
+// PJ15: an issue edited after its project was started runs with its new text when whoever edited it may start tasks
+// there. Otherwise a maintainer reads it first.
+func TestAnIssueEditedSinceItsStart(t *testing.T) {
+	const asks, body = "Escalated issue_edited", "Use the other queue." + accepted
+	for name, tc := range map[string]struct {
+		issue forge.Issue
+		want  string // where its task stands
+		text  string // what the text it has says
+	}{
+		"by someone who may start tasks":          {edit(body, "Smana", time.Minute), "Implementing", "the other queue"},
+		"by someone who may not":                  {edit(body, "someone", time.Minute), asks, "tests pass"},
+		"by an account GitHub no longer names":    {edit(body, "", time.Minute), asks, "tests pass"},
+		"with no word of when it was":             {edit(body, "Smana", 2*time.Hour), asks, "tests pass"},
+		"and it says no longer when it is done":   {edit("Use the other queue.", "Smana", time.Minute), "Escalated needs_author", "the other queue"},
+		"and put back as it was, by someone else": {edit("## Acceptance check\n- tests pass", "someone", time.Minute), "Implementing", "tests pass"},
+		"and it now comes after another issue": {edit(body+"\n<!-- maku depends-on: #12 -->", "Smana", time.Minute),
+			"Triaged waiting_dependency: #12 open", "the other queue"},
+		"its title by someone who may not": {func() forge.Issue {
+			i := edit(body, "Smana", time.Minute)
+			i.Title, i.TitleEditedAt, i.TitleEditedBy = "Another change", now.Add(-2*time.Minute), "someone"
+			return i
+		}(), asks, "tests pass"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := projectRig(t, started(member(12), member(13)))
+			c := g.r.Cfg.Current()
+			c.Caps.ConcurrentRuns, c.Loops = 0, map[string]config.Loop{"default": {Ask: new(true)}}
+			if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_run_slot" {
+				t.Fatalf("%s", stands(got))
+			}
+			g.f.SetIssue(tc.issue)
+			c.Caps.ConcurrentRuns = 1
+			got := g.reconcile(t, projectTask(13), 4)
+			if stands(got) != tc.want || !strings.Contains(got.Spec.Text, tc.text) || len(g.runs.specs) != len(got.Status.Runs) {
+				t.Fatalf("%s, %d runs, text %q\nwant %s, with %q", stands(got), len(g.runs.specs), got.Spec.Text, tc.want, tc.text)
+			}
+			if got.Status.Phase == v1alpha1.PhaseImplementing && got.Spec.Source.ContentSHA256 != forge.SnapshotSHA256(tc.issue) {
+				t.Errorf("the brief names another text's hash: %s", got.Spec.Source.ContentSHA256)
+			}
+		})
+	}
+}
+
+// The question is about one text. A retry runs that one, and a later edit asks again.
+func TestARetryTakesTheEditedText(t *testing.T) {
+	asked := func(t *testing.T) *rig {
+		t.Helper()
+		g := projectRig(t, started(member(13)))
+		g.f.SetIssue(edit("Use the other queue."+accepted, "someone", time.Minute))
+		if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 {
+			t.Fatalf("%s, %d runs", stands(got), len(g.runs.specs))
+		}
+		if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Escalated issue_edited" {
+			t.Fatalf("with no answer: %s", stands(got))
+		}
+		g.f.SetComments(13, retryBy(77, "Smana", 0))
+		return g
+	}
+	g := asked(t)
+	got := g.reconcile(t, projectTask(13), 6)
+	if got.Status.Phase != v1alpha1.PhaseImplementing || !strings.Contains(got.Spec.Text, "the other queue") {
+		t.Fatalf("%s, text %q", stands(got), got.Spec.Text)
+	}
+
+	g = asked(t)
+	g.f.SetIssue(edit("Use no queue."+accepted, "someone", time.Second))
+	got = g.reconcile(t, projectTask(13), 6)
+	if stands(got) != "Escalated issue_edited" || len(g.runs.specs) != 0 || strings.Contains(got.Spec.Text, "queue") {
+		t.Fatalf("edited again: %s, %d runs, text %q", stands(got), len(g.runs.specs), got.Spec.Text)
+	}
+}
+
+// A task that somebody started by hand keeps the text it was labelled with, and one that ran keeps the text it began on.
+func TestWhoseTextStays(t *testing.T) {
+	g := projectRig(t, started(member(13)))
+	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.Project = nil })
+	g.f.SetIssue(edit("Use the other queue."+accepted, "Smana", time.Minute))
+	if got := g.reconcile(t, projectTask(13), 4); got.Status.Phase != v1alpha1.PhaseImplementing || strings.Contains(got.Spec.Text, "queue") {
+		t.Fatalf("by hand: %s, text %q", stands(got), got.Spec.Text)
+	}
+
+	g = projectRig(t, started(member(13)))
+	tk := g.reconcile(t, projectTask(13), 3)
+	g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
+	tk.Status.Runs[0].Phase = "Succeeded"
+	tk.Status.Phase, tk.Status.NextTrigger = v1alpha1.PhaseQueued, "resume"
+	if err := g.c.Status().Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+	g.f.SetIssue(edit("Use the other queue."+accepted, "someone", time.Minute))
+	if got := g.reconcile(t, projectTask(13), 1); len(got.Status.Runs) != 2 || strings.Contains(got.Spec.Text, "queue") {
+		t.Fatalf("after a run: %s, %d runs, text %q", stands(got), len(got.Status.Runs), got.Spec.Text)
+	}
+}
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -660,4 +660,20 @@ func TestAnEscalationWhosePullRequestClosedAsksNothing(t *testing.T) {
 }
 
+// An issue that someone edited since its project was started asks a maintainer to read it: no run failed.
+func TestAnEditedIssueAsksToBeRead(t *testing.T) {
+	got := summary.Items(summary.NeedsIn{Room: "chld2222", URL: "https://rooms.example/r/chld2222", Repository: "Smana/maku", FactsRead: true,
+		GitHub: summary.GitHubStanding{Login: "bob", MayWrite: true},
+		Facts: &envelope.TaskFacts{Phase: "Escalated", Reason: "issue_edited",
+			Issue: &envelope.IssueFact{Number: 13, URL: "https://github.com/Smana/maku/issues/13"}}})
+	if len(got) != 1 || got[0].Type != summary.TypeBlocked || got[0].Act != "retry" || got[0].URL != "https://github.com/Smana/maku/issues/13" ||
+		got[0].What != "a maintainer reads issue #13 as it is now, then comments `/factory retry` on it to run it, or closes the room" ||
+		got[0].Action.Label != "run it with its new text or close the room" {
+		t.Fatalf("items %+v", got)
+	}
+	if label, text := got[0].Ask(); label != "Review" || text != "Read the new text of issue #13" {
+		t.Errorf("asks %q %q", label, text)
+	}
+}
+
 // Every kind asks in its own few words, under the word the room list has for it (web/test/rooms-list.test.ts).
 // They hold the item's numbers and never its prose: an approval's What is an agent's.
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -28,4 +28,5 @@
   {"name": "a task whose dependency in another repository was dropped", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "dependency_dropped", "waitsFor": {"elsewhere": true, "why": "dropped"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — an issue in another repository was dropped"}},
   {"name": "a split whose part was reverted", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "child_dropped", "waitsFor": {"issue": 501, "why": "reverted"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — #501 was reverted"}},
+  {"name": "an issue edited since its project's Start", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "issue_edited"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — its issue was edited"}},
   {"name": "escalated for a maintainer", "in": {"state": "waiting_for_human", "phase": "Escalated", "reasonCode": "contract_disputed"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Escalated — a maintainer decides"}},
   {"name": "idle room", "in": {"state": "waiting_for_human", "phase": "Idle"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waiting — for the next message or run"}},
--- a/web/test/needs.test.ts
+++ b/web/test/needs.test.ts
@@ -634,4 +634,9 @@ describe("a need's one action", () => {
     expect(ackText({ kind: "retry" }, { kind: "recovery", id: "child_dropped", what: "w", waitsFor: { issue: 501, why: "reverted" } })).toBe("✓ Requested — the other parts go on.");
   });
+  it("asks to run an issue that was edited since its project's Start with its new text", () => {
+    const edited = needCard({ kind: "recovery", type: "blocked", act: "retry", id: "issue_edited", what: "w", issue: 13 }, { hands: { retry() {} } });
+    expect(edited.querySelector(".need-title")?.textContent).toBe("Run it with its new text?");
+    expect([...edited.querySelectorAll("button")].map((b) => b.textContent)).toContain("Retry");
+  });
   it("a recovery card offers only what the factory takes: no Retry at a held task cap, and no deeper promise without one", () => {
     const retries: boolean[] = [];
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge ./internal/factory/intake ./internal/factory/reconciler ./internal/factory/api ./internal/summary -run 'Edited|AProjects|WhoseText|KeepsTheTasksProject|StatusLine|RunStatus|ClosedAsks' -count=1
```

Expected: three builds fail, with `iss.EditedSince undefined (type Issue has no field or method EditedSince)` and `unknown field EditedBy in struct literal of type forge.Issue`. `TestAnAnswerKeepsTheTasksProject` fails with `1 tasks carry the project's label`, and `TestStatusLineCases` with `Words:"Escalated — a maintainer decides"`.

```bash
cd web && npx vitest run test/needs.test.ts test/run-status.test.ts
```

Expected: 2 tests fail, one with `expected 'Run this task again?' to be 'Run it with its new text?'`.

- [ ] **Step 3: Read who edited an issue**

GitHub keeps the last editor of the text and that of the title apart, so both must be allowed.

````diff
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -177,7 +177,22 @@ type Issue struct {
 	Labels       []string
 	LastEditedAt time.Time // the body's last edit; zero when never edited
+	EditedBy     string    // who made it, a bot's with "[bot]"; "" for an account that is gone
 	// The last title rename (a RenamedTitleEvent): lastEditedAt does not cover the title,
 	// which is part of the snapshot (R5).
 	TitleEditedAt time.Time
+	TitleEditedBy string // as EditedBy
+}
+
+// EditedSince is who last changed the body, then the title, of those that changed after at; "" for someone
+// GitHub no longer names. It is empty when neither changed.
+func (i Issue) EditedSince(at time.Time) []string {
+	var by []string
+	if i.LastEditedAt.After(at) {
+		by = append(by, i.EditedBy)
+	}
+	if i.TitleEditedAt.After(at) {
+		by = append(by, i.TitleEditedBy)
+	}
+	return by
 }
 
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -1164,5 +1164,5 @@ func (g *GitHub) vars(number int) (map[string]any, error) {
 
 // Issue is one GraphQL snapshot of an issue: text, labels, the body's last edit and the last
-// title rename.
+// title rename, each with its author.
 func (g *GitHub) Issue(ctx context.Context, number int) (Issue, error) {
 	var q struct {
@@ -1180,8 +1180,12 @@ func (g *GitHub) Issue(ctx context.Context, number int) (Issue, error) {
 				ClosedAt          *githubv4.DateTime
 				LastEditedAt      *githubv4.DateTime
+				Editor            *actor
 				Labels            struct{ Nodes []struct{ Name string } } `graphql:"labels(first: 50)"`
 				Renames           struct {
 					Nodes []struct {
-						RenamedTitleEvent struct{ CreatedAt githubv4.DateTime } `graphql:"... on RenamedTitleEvent"`
+						RenamedTitleEvent struct {
+							CreatedAt githubv4.DateTime
+							Actor     *actor
+						} `graphql:"... on RenamedTitleEvent"`
 					}
 				} `graphql:"timelineItems(itemTypes: [RENAMED_TITLE_EVENT], last: 1)"`
@@ -1211,8 +1215,8 @@ func (g *GitHub) Issue(ctx context.Context, number int) (Issue, error) {
 	}
 	if i.LastEditedAt != nil {
-		out.LastEditedAt = i.LastEditedAt.Time
+		out.LastEditedAt, out.EditedBy = i.LastEditedAt.Time, i.Editor.login()
 	}
 	if n := i.Renames.Nodes; len(n) == 1 {
-		out.TitleEditedAt = n[0].RenamedTitleEvent.CreatedAt.Time
+		out.TitleEditedAt, out.TitleEditedBy = n[0].RenamedTitleEvent.CreatedAt.Time, n[0].RenamedTitleEvent.Actor.login()
 	}
 	for _, l := range i.Labels.Nodes {
````

- [ ] **Step 4: Check it before the task, and before its first run**

Between the Start and its task, an edit by someone else is refused on the issue, as for a label today. It then needs another Start. After that, the check comes just before the first run, and an accepted text goes through triage from the start.

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -661,4 +661,10 @@ type TaskStatus struct {
 	// +optional
 	StartAnyway bool `json:"startAnyway,omitempty"`
+	// The sha256 of the issue's text as it was edited after the project's Start, for a task that has not run yet:
+	// the text it reads next, or the one it asks about (issue_edited).
+	// +kubebuilder:validation:Pattern=`^[0-9a-f]{64}$`
+	// +kubebuilder:validation:MaxLength=64
+	// +optional
+	EditedText string `json:"editedText,omitempty"`
 	// The scoper's outcome (scoper design SC8): set when the scoper ends, cleared on a plan revision.
 	// +optional
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -447,6 +447,17 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		return p.refuse(ctx, cfg, n, last, reasonProjectUmbrella)
 	}
-	if iss.LastEditedAt.After(approved) || iss.TitleEditedAt.After(approved) {
-		return p.refuse(ctx, cfg, n, last, "edited_after_label") // R5: the body and the title are the snapshot
+	author := requester                               // who stands for the text: a maintainer, for a skill request
+	if by := iss.EditedSince(approved); len(by) > 0 { // R5: the body and the title are the snapshot
+		if project == nil {
+			return p.refuse(ctx, cfg, n, last, "edited_after_label")
+		}
+		if ok, err := p.mayStart(ctx, cfg, by...); err != nil {
+			return err
+		} else if !ok {
+			return p.refuse(ctx, cfg, n, last, reasonEditedAfterStart)
+		}
+		if i := slices.IndexFunc(by, func(login string) bool { return !rc.IsMaintainer(login) }); i >= 0 {
+			author = by[i]
+		}
 	}
 	if _, elsewhere := ParseDependsOn(iss.Body, rc.Name, n); elsewhere != "" {
@@ -458,5 +469,5 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 	}
 	// Skills design D15, R14: a request is read from the issue as labelled, by a maintainer only.
-	skillReq, skillKind, skillRefusal := skillRequestOf(p.repo(cfg), cfg.Skills.TrustedSources, requester, iss.Body, clean)
+	skillReq, skillKind, skillRefusal := skillRequestOf(p.repo(cfg), cfg.Skills.TrustedSources, author, iss.Body, clean)
 	if skillRefusal != "" {
 		p.countSkillRequest(ctx, skillKind, "refused")
--- a/internal/factory/intake/projects.go
+++ b/internal/factory/intake/projects.go
@@ -20,4 +20,8 @@ import (
 const reasonProjectUmbrella = "project_umbrella"
 
+// reasonEditedAfterStart is an issue of a project that someone who may not start tasks here edited between its Start and
+// its task (PJ15): nobody who may start it has approved the text it has now.
+const reasonEditedAfterStart = "edited_after_start"
+
 // projectUmbrella reports whether iss carries projects.label. GitHub compares label names
 // without case. With projects off, no issue is an umbrella.
@@ -49,10 +53,10 @@ func (p *IssuePoller) startedBy(ctx context.Context, cfg *config.Config, n int,
 	for i := range l.Items {
 		s := projectstart.Covering(l.Items[i].Status.Record, rc.Name, int32(n)) //nolint:gosec // an issue number, GitHub's int32
-		if s == nil || !rc.MayStart(s.By, cfg.Budgets) {
+		if s == nil {
 			continue
 		}
-		if w, err := p.writer(ctx, s.By); err != nil {
+		if ok, err := p.mayStart(ctx, cfg, s.By); err != nil {
 			return nil, "", err
-		} else if w {
+		} else if ok {
 			return &v1alpha1.TaskProject{Name: l.Items[i].Name, Start: s.At}, s.By, nil
 		}
@@ -61,4 +65,18 @@ func (p *IssuePoller) startedBy(ctx context.Context, cfg *config.Config, n int,
 }
 
+// mayStart is whether every one of logins may start tasks here: a maintainer or, with access.start: write, anyone,
+// each able to write on GitHub.
+func (p *IssuePoller) mayStart(ctx context.Context, cfg *config.Config, logins ...string) (bool, error) {
+	for _, login := range logins {
+		if !p.repo(cfg).MayStart(login, cfg.Budgets) {
+			return false, nil
+		}
+		if ok, err := p.writer(ctx, login); err != nil || !ok {
+			return false, err
+		}
+	}
+	return true, nil
+}
+
 // startedWorkflow is the workflow a label names on a project's issue, "" for none. The page showed it, with its
 // ceiling, to whoever pressed Start: the choice is theirs, whoever put the label on.
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/edited.go
@@ -0,0 +1,77 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"context"
+	"fmt"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/intake"
+)
+
+// ReasonIssueEdited asks a maintainer to read the issue before it runs: someone who may not start tasks in the
+// repository edited it after its project was started.
+const ReasonIssueEdited = "issue_edited"
+
+// edited is whether t's issue reads otherwise than t does, for a project's task that has not run yet: it may have waited
+// for days (PJ15). When whoever last changed its body and its title may start tasks in the repository, or a maintainer
+// retried after the question about this very text, t is read again from the start with it. Otherwise t asks. Any other
+// task keeps the text it was given.
+func (r *Reconciler) edited(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	if t.Spec.Project == nil || t.Spec.Issue <= 0 || len(t.Status.Runs) > 0 {
+		return false, nil
+	}
+	iss, err := r.gh(ctx).Issue(ctx, t.Spec.Issue)
+	if err != nil {
+		return false, err // no answer starts nothing
+	}
+	_, sum, rep := intake.Snapshot(iss)
+	if sum == t.Spec.Source.ContentSHA256 {
+		return false, nil
+	}
+	ok := sum == t.Status.EditedText // only a maintainer brings a task that asks back here
+	if !ok {
+		if ok, err = r.mayStart(ctx, cfg, t, iss.EditedSince(t.Spec.Project.Start.Time)); err != nil {
+			return false, err
+		}
+	}
+	t.Status.EditedText = sum // written with the phase: a lost write asks again
+	if !ok || rep.Withheld {
+		return true, r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonIssueEdited)
+	}
+	r.to(t, v1alpha1.PhaseReceived, "")
+	return true, nil
+}
+
+// takeEdited gives t the text that edited let in, before triage reads it. A later edit stays out: edited judges it next.
+func (r *Reconciler) takeEdited(ctx context.Context, t *v1alpha1.Task) error {
+	if t.Status.EditedText == "" || t.Status.EditedText == t.Spec.Source.ContentSHA256 {
+		return nil
+	}
+	iss, err := r.gh(ctx).Issue(ctx, t.Spec.Issue)
+	if err != nil {
+		return err
+	}
+	if text, sum, _ := intake.Snapshot(iss); sum == t.Status.EditedText {
+		t.Spec.Text, t.Spec.Source.ContentSHA256 = text, sum
+		t.Spec.DependsOn, _ = intake.ParseDependsOn(iss.Body, t.Spec.Repository, t.Spec.Issue)
+	}
+	return nil
+}
+
+// mayStart is whether every one of logins, and there is one, may start tasks on t's repository.
+func (r *Reconciler) mayStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, logins []string) (bool, error) {
+	for _, login := range logins {
+		if !r.repo(cfg, t).MayStart(login, cfg.Budgets) || r.CanWrite == nil {
+			return false, nil
+		}
+		if ok, err := r.CanWrite(ctx, t.Spec.Repository, login); err != nil {
+			return false, fmt.Errorf("write check of %s: %w", login, err)
+		} else if !ok {
+			return false, nil
+		}
+	}
+	return len(logins) > 0, nil
+}
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -1315,4 +1315,7 @@ func (r *Reconciler) received(ctx context.Context, cfg *config.Config, t *v1alph
 		return r.receivedSkillImport(ctx, cfg, t)
 	}
+	if err := r.takeEdited(ctx, t); err != nil {
+		return err
+	}
 	reason, err := r.admit(ctx, cfg, t)
 	if err != nil {
@@ -1871,4 +1874,7 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 		return r.stop(ctx, cfg, t, stopWhy)
 	}
+	if edited, err := r.edited(ctx, cfg, t); edited || err != nil {
+		return err
+	}
 	// A pull request merged or closed meanwhile ends the wait with no run, so it is read before
 	// the caps that guard a run's start: a landed task never escalates for a budget it no longer
````

- [ ] **Step 5: An answered question keeps the project**

A question answered on the page makes a new task for the same issue. It now keeps the project, the workflow and the issues it comes after.

````diff
--- a/internal/factory/api/answers.go
+++ b/internal/factory/api/answers.go
@@ -442,4 +442,5 @@ func (s *Server) restartAnsweredIssue(ctx context.Context, cfg *config.Config, r
 			DataClass:      dataClass,
 			MaxMicroUSD:    prev.Spec.MaxMicroUSD,
+			DependsOn:      slices.Clone(prev.Spec.DependsOn),
 			Parent:         parent,
 			Origin:         prev.Spec.Origin,
@@ -447,4 +448,8 @@ func (s *Server) restartAnsweredIssue(ctx context.Context, cfg *config.Config, r
 		},
 	}
+	if prev.Spec.Project != nil { // still what the project's Start approved, under the workflow it showed
+		next.Spec.Project, next.Spec.Intake = prev.Spec.Project.DeepCopy(), prev.Spec.Intake.DeepCopy()
+		labels[factoryv1.LabelProject] = prev.Spec.Project.Name
+	}
 	if err := s.Rooms.Create(ctx, next); err != nil && !apierrors.IsAlreadyExists(err) {
 		return err
````

- [ ] **Step 6: Write its words**

````diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -82,4 +82,5 @@ var table = map[string]Words{
 	"draft_pr":                 {Short: "waiting on Ready for review", Long: "this pull request is a draft: the factory waits until a maintainer marks it Ready for review", Next: "a maintainer clicks Ready for review when the draft is ready for the merge gate"},
 	"edited_after_label":       {Short: "the issue was edited after it was label…", Long: "the issue was edited after it was labelled", Next: "label the issue `factory/ready` again: the task reads the issue as it is then"},
+	"edited_after_start":       {Short: "edited after its project was started", Long: "someone who may not start tasks here edited the issue after its project was started", Next: "read the issue as it is now, then start it again on the project page"},
 	"skill_request_invalid": {Short: "the skill request does not parse",
 		Long: "the issue starts with skill: but its first lines break the request grammar",
@@ -126,4 +127,5 @@ var table = map[string]Words{
 	"issue_closed":                  {Short: "its issue was closed on GitHub", Long: "its issue was closed on GitHub", Next: ""},
 	"issue_deleted":                 {Short: "its issue was deleted on GitHub", Long: "its issue was deleted on GitHub", Next: ""},
+	"issue_edited":                  {Short: "its issue was edited since the Start", Long: "someone who may not start tasks here edited the issue after its project was started", Next: "a maintainer reads the issue as it is now, then comments `/factory retry` on it: the task runs with that text"},
 	"judge_impossible":              {Short: "the judge found it cannot be done", Long: "the completion judge found the task cannot be done as asked", Next: "read why in the room; rewrite the issue so it can be done, then a maintainer comments `/factory retry`"},
 	"kill_switch":                   {Short: "the factory's kill switch is engaged", Long: "the factory's kill switch is engaged", Next: ""},
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -345,4 +345,7 @@ func OfferedDeeper(p *envelope.ProfileFact) *DeeperOffer {
 }
 
+// reasonIssueEdited is a project's task whose issue someone edited since its Start.
+const reasonIssueEdited = "issue_edited"
+
 // recoveryNeed is an escalated task: a maintainer decides whether to retry it or to close it. It offers
 // what the factory accepts: a retry, unless the task's cap holds (RetryHeld) or its reason takes none.
@@ -362,4 +365,10 @@ func recoveryNeed(in NeedsIn, f *envelope.TaskFacts) Need {
 		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
 	}
+	if f.Reason == reasonIssueEdited && n.Issue > 0 { // no run failed: nobody who may start the task has read its text
+		n.Type, n.Deeper = TypeBlocked, nil
+		n.What = clipWhat(fmt.Sprintf("a maintainer reads issue #%d as it is now, then comments `/factory retry` on it to run it, or closes the room", n.Issue))
+		n.Action.Label = "run it with its new text or close the room"
+		return stamp(n, in, NeedSource{Kind: "facts", Reason: f.Reason})
+	}
 	if do := notRetried(f.Reason); do != "" {
 		n.RetryHeld, n.Act, n.Deeper = true, "", nil
@@ -514,4 +523,6 @@ func (n Need) Ask() (label, text string) {
 	case NeedRecovery:
 		switch {
+		case n.ID == reasonIssueEdited:
+			return "Review", fmt.Sprintf("Read the new text of issue #%d", n.Issue)
 		case n.Type == TypeBlocked: // nothing failed: what the task waited for is not coming
 			return "Decide", "Start the task anyway, or drop it"
--- a/internal/summary/runstatus.go
+++ b/internal/summary/runstatus.go
@@ -103,4 +103,5 @@ func failureWords() map[string]string {
 		"run_unschedulable": "no capacity for the run", "secret_scan_red": "the secret scan failed",
 		"review_rounds_exhausted": "the review did not settle", "no_verdict": "no review verdict",
+		reasonIssueEdited: "its issue was edited",
 	}
 }
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -280,4 +280,5 @@ var summaryReasonCodes = []string{
 	"child_dropped",
 	"dependency_dropped",
+	"issue_edited",
 	"family_dropped",
 	"parent_not_split",
--- a/web/src/needs.ts
+++ b/web/src/needs.ts
@@ -153,4 +153,5 @@ const lostPart = (n: NeedItem) => n.id === "child_dropped";
 export function recoveryTitle(n: NeedItem): string {
   if (n.waitsFor) return cap(lostWords(n.waitsFor));
+  if (n.id === "issue_edited") return "Run it with its new text?";
   if (n.retryHeld) return n.deeper?.workflow ? "Run this task again, deeper?" : n.id === "budget-task" ? "Close this room?" : "The task cannot run again";
   return "Run this task again?";
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -36,4 +36,5 @@ const FAILURES: Record<string, string> = {
   run_unschedulable: "no capacity for the run", secret_scan_red: "the secret scan failed",
   review_rounds_exhausted: "the review did not settle", no_verdict: "no review verdict",
+  issue_edited: "its issue was edited",
 };
 
````

```bash
task crd:gen
go run ./hack/gen-reasons.go
cd web && npx tsc --noEmit && npm run build
```

- [ ] **Step 7: Say it in the reader pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -48,5 +48,5 @@ Every label below is read once a minute (`poll.issues`). Labels applied by non-m
 A `factory/ready` applied by the factory App counts only on an issue the broker filed from a web **New task** start and recorded: the task is then the recorded maintainer's ([broker-confirmed handoff]({{< relref "/docs/concepts/security.md#authorization" >}})). The label waits up to two minutes for the broker's record.
 
-Refused `factory/ready` labels are removed and answered once (`unauthorised_labeller`, `access_start_inactive`, `edited_after_label`, `task_active`, `unsanitisable`), and so is one on an issue that waits for another repository's; a maintainer re-applying `factory/ready` while the issue's task is still running is answered `task_active`. The factory applies `factory/class:<class>`, `factory/stale` (closed after 14 quiet days), `factory/orphaned` (PR whose `Task` was lost, human-only thereafter), `factory/needs-author`, `factory/proposed`, `factory/split-proposed`, and `factory/child-of:#p`.
+Refused `factory/ready` labels are removed and answered once (`unauthorised_labeller`, `access_start_inactive`, `edited_after_label`, `edited_after_start`, `task_active`, `unsanitisable`), and so is one on an issue that waits for another repository's; a maintainer re-applying `factory/ready` while the issue's task is still running is answered `task_active`. The factory applies `factory/class:<class>`, `factory/stale` (closed after 14 quiet days), `factory/orphaned` (PR whose `Task` was lost, human-only thereafter), `factory/needs-author`, `factory/proposed`, `factory/split-proposed`, and `factory/child-of:#p`.
 
 ### Commands posted early, and input that is not acted on
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -234,4 +234,5 @@ A holdout's workflow file must be a gate path (policy-bot's gate paths cover it)
 | `dependency_dropped` | An issue the task waited for was closed as not planned or as a duplicate, deleted, or moved to another repository. Next step: `/factory retry` starts the task without it, and discarding the task from its room drops it, with the tasks that wait behind it and never ran. The question goes away by itself when that issue is reopened, or closed as completed after all |
 | `child_dropped` | A part of the split was dropped as above, or its merge was reverted. Next step: `/factory retry` goes on without that part, and discarding the task from its room drops it with its open parts and the tasks that wait behind it. The question goes away by itself when the part's issue is reopened, or closed as completed after all |
+| `issue_edited` | The issue of a project's task was edited after the Start and before its first run, by someone who may not start tasks in the repository. Nothing ran. Next step: read the issue, then `/factory retry` runs it with that text. A later edit by them asks again. An edit by someone who may start tasks there is used as it is |
 | `run_unschedulable` | The cluster did not admit the run within `caps.maxPendingMinutes` |
 | `loop_unsupported` | The class has a `loops` row, `search: true` or `checks: true`, but the cluster refused the run claim's `spec.loop` (its AgentRun schema predates the loop policy, `loop.checks` or `loop.search`). No run started and none is retried: roll out crossplane-configuration with `spec.loop` (and `loop.checks`, `loop.search`) first ([operations]({{< relref "/docs/operate/rooms.md#upgrades" >}})) |
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -34,5 +34,5 @@ stop) can follow almost any phase.
 | `spec.maxMicroUSD` | `api` tasks only: the request's `max_cost` ceiling in micro-USD, immutable; 0 for every other task. See [sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}) |
 | `spec.source.trust` | `untrusted` text is fenced as data for the agent; `trusted` (a routine's configured prompt) is not |
-| `spec.source.contentSHA256` | sha256 of the text as labelled |
+| `spec.source.contentSHA256` | sha256 of the text as labelled, or as the task read it again (`status.editedText`) |
 | `spec.repository` | `owner/name` |
 | `spec.issue` | The issue the factory narrates on; 0 for none |
@@ -57,4 +57,5 @@ stop) can follow almost any phase.
 | `status.waitsFor` | The issue the task waits for, or the lost part its split asks about: `issue`, its `repository` when that is not the task's own, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate), `missing` (deleted, or moved to another repository), `circle` (it waits for this task's issue too) or `hidden` (GitHub counts it and does not show it, so there is no `issue`). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
 | `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
+| `status.editedText` | A project's task that has not run yet: the sha256 of its issue as edited since the Start. The task reads that text next, or asks about it (`issue_edited`) |
 | `status.classification` | The classifier's `tier`, `confidence`, `classifier`, `fallback` (`none`, `default`, `static`), `shadow` verdicts, `control` (forced to `frontier`) and `fit` (scored at the end) |
 | `spec.split` | `maxChildren` (2–5), `familyMicroUSD`, `childTier`, `parallel` (1 or 2: how many parts may be open at once): set at triage on a task rated `frontier` (any task, with `split.anyTier`) whose workflow's row has a `split`. The family's cap lives here; the parent's `spec.budget` stays its tier's |
--- a/website/content/docs/use/workflow/when-things-go-wrong.md
+++ b/website/content/docs/use/workflow/when-things-go-wrong.md
@@ -55,5 +55,5 @@ The factory answers a `factory/ready` it will not act on with a comment, and rem
 |---|---|
 | `unauthorised_labeller` | The label was not a maintainer's: ask one to apply it |
-| `edited_after_label` | The issue changed after the label: re-apply it |
+| `edited_after_label`, `edited_after_start` | The issue changed after the label, or its project's Start: read it, then label or start it again |
 | `task_active` | A task for this issue is still running: wait, or stop it first |
 | `project_umbrella` | The issue is a project's umbrella, which never becomes a task: label a sub-issue instead |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 8: See them pass**

```bash
go test ./internal/factory/forge ./internal/factory/intake ./internal/factory/reconciler ./internal/factory/api ./internal/summary -run 'Edited|AProjects|WhoseText|KeepsTheTasksProject|StatusLine|RunStatus|ClosedAsks' -count=1
cd web && npx vitest run test/needs.test.ts test/run-status.test.ts
```

- [ ] **Step 9: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal web website/content/docs
git commit -m "feat(factory): ask before an edited issue of a project runs"
```

## Task 6: The amount, and the next day

Before each run, a project's task gets its part of the amount: the lower of its workflow's ceiling and what the project's other tasks leave. The reconciler works on one task at a time, and it reads the list of those tasks past the cache. So of two issues that are ready in the same second, the second knows what the first took, and only one gets the last dollars.

A retry, a review, a fix and a step-up are runs like any other, so they spend the same amount without a rule of their own.

**Files:**
- Create: `internal/factory/reconciler/amount.go`
- Modify: `internal/factory/reconciler/projects.go`, `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/stepup.go`, `internal/factory/reconciler/implement.go`, `internal/factory/reconciler/split.go`, `internal/factory/reconciler/ask.go`, `internal/factory/triage/triage.go`, `internal/factory/intake/issues.go`, `internal/factory/project/poller.go`, `api/factory/v1alpha1/project_types.go`, `api/factory/v1alpha1/task_phases.go`, `internal/factory/narrate/narrate.go`, `internal/factory/reasons/reasons.go`, `internal/summary/runstatus.go`, `internal/summary/waiting.go`, `web/src/run-status.ts`, `website/content/docs/concepts/factory.md`, `website/content/docs/operate/budgets.md`, `website/content/docs/reference/budgets.md`, `website/content/docs/reference/config.md`, `website/content/docs/reference/narration.md`, `website/content/docs/reference/project-crd.md`, `website/content/docs/reference/task-crd.md`, `website/content/docs/use/workflow/plans-and-splits.md`
- Generated: `config/crd/maku.ogenki.io_projects.yaml` and its copy in `charts/agent-factory-crds/files/`, `web/src/reasons.ts`, `internal/humanapi/ui/dist/assets/app.js`
- Test: `internal/factory/reconciler/amount_test.go` (new), `api/factory/v1alpha1/task_crd_test.go`, `internal/factory/triage/ceiling_test.go`, `internal/factory/intake/projects_test.go`, `internal/factory/project/record_test.go`, `internal/factory/narrate/narrate_test.go`, `internal/summary/summary_test.go`, `internal/summary/runstatus_cases.json`

**Interfaces:**
- Consumes: task 1's `Share`, task 4's `awaitStart`, `project` and `heldByProject`
- Produces, in `internal/factory/reconciler`:
  - `(r *Reconciler) awaitAmount(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error)`, asked by `awaitStart` and again in `Queued` before every run
  - `(r *Reconciler) awaitDay(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error)`
  - `(r *Reconciler) share(ctx context.Context, t *v1alpha1.Task, pr *v1alpha1.Project) (int64, error)`, `ownBudget(cfg *config.Config, t *v1alpha1.Task) v1alpha1.Budget`, `taskCapHolds(cfg *config.Config, t *v1alpha1.Task) bool`
- Produces: `triage.Share(b v1alpha1.Budget, microUSD int64) v1alpha1.Budget`; `ProjectStatus.TasksPerDay int32`; `v1alpha1.SpendsDailyCap` keeps its signature and counts a project's task on the day of its first run

- [ ] **Step 1: Write the failing tests**

`TestTheLastDollarsGoOnce` is the one about two issues in the same second.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/amount_test.go
@@ -0,0 +1,338 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"context"
+	"errors"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/runs"
+	"github.com/Smana/maku/internal/factory/triage"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+const usd = 1_000_000
+
+const shortOfMoney = "Triaged waiting_project_amount"
+
+// amountRig is a project of issues 12 and 13, started with amount micro-dollars. A run may cost $2, and a task $6.
+func amountRig(t *testing.T, amount int64) *rig {
+	t.Helper()
+	pr := started(member(12), member(13))
+	pr.Status.Record.Starts[0].AmountMicroUSD = amount
+	g := projectRig(t, pr)
+	g.r.Cfg.Current().Tiers["standard"] = config.Tier{Model: "agent-default", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMinutes: 45, RunUSD: 2, TaskUSD: 6}
+	return g
+}
+
+// began puts issue n's task in phase after a first run that cost micro-dollars.
+func (g *rig) began(t *testing.T, n int32, phase string, cost int64, edit func(*v1alpha1.Task)) {
+	t.Helper()
+	tk := g.reconcile(t, projectTask(n), 3)
+	if tk.Status.Phase != v1alpha1.PhaseImplementing {
+		t.Fatalf("issue %d: %s", n, stands(tk))
+	}
+	g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
+	tk.Status.Runs[0].Phase, tk.Status.Runs[0].CostMicroUSD = "Succeeded", cost
+	tk.Status.Phase, tk.Status.Usage.CostMicroUSD = phase, cost
+	if edit != nil {
+		edit(tk)
+	}
+	if err := g.c.Status().Update(t.Context(), tk); err != nil {
+		t.Fatal(err)
+	}
+}
+
+// add is ana adding dollars to the project's amount.
+func add(dollars int64) func(*v1alpha1.Project) {
+	return func(pr *v1alpha1.Project) { projectstart.Begin(pr, "ana", now, nil, dollars*usd) }
+}
+
+// A task's cap is the lower of its workflow's ceiling and what its project has left. A task that runs holds its whole cap
+// until it ends, so issues that run side by side cannot pass the amount together.
+func TestAProjectsAmountCapsItsTasks(t *testing.T) {
+	for name, tc := range map[string]struct {
+		amount int64
+		first  string // where issue 12's task is, after a run that cost $1. Empty: it has not started
+		want   string
+		capped int64
+	}{
+		"more than its workflow's ceiling":      {20, "", "Implementing", 6},
+		"less than that":                        {5, "", "Implementing", 5},
+		"one run":                               {2, "", "Implementing", 2},
+		"less than one run":                     {1, "", shortOfMoney, 0},
+		"another task runs":                     {9, v1alpha1.PhaseReviewing, "Implementing", 3},
+		"another runs, and leaves too little":   {7, v1alpha1.PhaseReviewing, shortOfMoney, 0},
+		"that one waits for a review on GitHub": {7, v1alpha1.PhaseAwaitingHuman, shortOfMoney, 0},
+		"that one ended":                        {7, v1alpha1.PhaseDone, "Implementing", 6},
+		"that one failed, and asks a person":    {7, v1alpha1.PhaseEscalated, "Implementing", 6},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := amountRig(t, tc.amount*usd)
+			if tc.first != "" {
+				g.began(t, 12, tc.first, 1*usd, nil)
+			}
+			got := g.reconcile(t, projectTask(13), 3)
+			if stands(got) != tc.want {
+				t.Fatalf("%s, want %s", stands(got), tc.want)
+			}
+			if tc.capped == 0 {
+				if _, ran := g.runs.specs[runID(got.Name, 0)]; ran {
+					t.Fatal("it ran")
+				}
+				return
+			}
+			if got.Spec.Budget.TaskMicroUSD != tc.capped*usd || g.runs.specs[runID(got.Name, 0)].MaxMicroUSD != 2*usd {
+				t.Fatalf("a task of at most %d, a run of %d", got.Spec.Budget.TaskMicroUSD, g.runs.specs[runID(got.Name, 0)].MaxMicroUSD)
+			}
+		})
+	}
+}
+
+// behind is a cache that has seen nothing written since tasks.
+type behind struct {
+	client.Client
+	tasks v1alpha1.TaskList
+}
+
+func (b behind) List(ctx context.Context, l client.ObjectList, opts ...client.ListOption) error {
+	if l, ok := l.(*v1alpha1.TaskList); ok {
+		b.tasks.DeepCopyInto(l)
+		return nil
+	}
+	return b.Client.List(ctx, l, opts...)
+}
+
+// Two issues that become ready in the same second never both take the last dollars: the cache may not know yet that the
+// first one started.
+func TestTheLastDollarsGoOnce(t *testing.T) {
+	g := amountRig(t, 7*usd)
+	for _, n := range []int32{12, 13} {
+		if got := g.reconcile(t, projectTask(n), 1); stands(got) != "Triaged" {
+			t.Fatalf("issue %d: %s", n, stands(got))
+		}
+	}
+	old := behind{Client: g.c}
+	if err := g.c.List(t.Context(), &old.tasks); err != nil {
+		t.Fatal(err)
+	}
+	g.r.Client = old
+	for range 2 {
+		g.reconcile(t, projectTask(12), 1)
+		g.reconcile(t, projectTask(13), 1)
+	}
+	first, second := g.reconcile(t, projectTask(12), 0), g.reconcile(t, projectTask(13), 0)
+	if stands(first) != "Implementing" || stands(second) != shortOfMoney || len(g.runs.specs) != 1 {
+		t.Fatalf("%s, %s, %d runs", stands(first), stands(second), len(g.runs.specs))
+	}
+}
+
+// What a task cost counts when it runs again, for a retry, a fix or after a lost node. Too little left, it waits without
+// holding any of the amount, and goes on once someone adds to it.
+func TestWorkThatBeganWaitsForTheAmount(t *testing.T) {
+	for name, tc := range map[string]struct {
+		cost  int64
+		again func(t *testing.T, g *rig, cost int64)
+	}{
+		"a retry": {3 * usd, func(t *testing.T, g *rig, cost int64) {
+			g.began(t, 13, v1alpha1.PhaseEscalated, cost, func(tk *v1alpha1.Task) { tk.Status.Reason = "agent_error" })
+			g.f.SetComments(13, retryBy(77, "Smana", 0))
+			g.reconcile(t, projectTask(13), 1)
+		}},
+		"a revision, a quarter of a run": {3_600_000, func(t *testing.T, g *rig, cost int64) { g.reviewed(t, cost) }},
+		"a run lost with its node": {3 * usd, func(t *testing.T, g *rig, cost int64) {
+			g.began(t, 13, v1alpha1.PhaseImplementing, cost, func(tk *v1alpha1.Task) { tk.Status.Runs[0].Phase = "Running" })
+			g.lose(runID(projectTask(13), 0), runs.ReasonDisrupted)
+		}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := amountRig(t, 4*usd)
+			tc.again(t, g, tc.cost)
+			got := g.reconcile(t, projectTask(13), 2)
+			if stands(got) != shortOfMoney || len(got.Status.Runs) != 1 || projectstart.Hold(got) != tc.cost {
+				t.Fatalf("%s, %d runs, holds %d", stands(got), len(got.Status.Runs), projectstart.Hold(got))
+			}
+			g.project(t, add(5))
+			got = g.reconcile(t, projectTask(13), 2)
+			if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 || got.Spec.Budget.TaskMicroUSD != 6*usd {
+				t.Fatalf("$5 added: %s, %d runs, at most %d", stands(got), len(got.Status.Runs), got.Spec.Budget.TaskMicroUSD)
+			}
+		})
+	}
+}
+
+// reviewed puts issue 13's task, which cost micro-dollars, before the run that answers a review of its pull request.
+func (g *rig) reviewed(t *testing.T, cost int64) {
+	t.Helper()
+	g.began(t, 13, v1alpha1.PhaseQueued, cost, func(tk *v1alpha1.Task) {
+		tk.Status.NextTrigger = "human"
+		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/" + home + "/pull/101"}
+	})
+	g.f.SetPR(forge.PR{Number: 101, State: "OPEN", HeadRef: "agent/" + projectTask(13)})
+}
+
+// Dollars cap a run that has a price, so what the amount cuts never starves one of tokens.
+func TestTheAmountLeavesAPricedRunItsTokens(t *testing.T) {
+	tk := issueTask("3buqdlot", 7, "x")
+	tk.Spec.Project = &v1alpha1.TaskProject{Name: projectID}
+	tk.Spec.Budget = triage.Share(v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMicroUSD: 2 * usd, TaskMicroUSD: 6 * usd}, 2*usd)
+	tk.Status.Usage = v1alpha1.Usage{Tokens: 1_200_000, CostMicroUSD: usd / 2}
+	tk.Status.Runs = []v1alpha1.RunRecord{{ID: rid(0), Tokens: 1_200_000, CostMicroUSD: usd / 2}}
+	if got := runCapTokens(newRig(t).r.Cfg.Current(), tk, "reviewer"); got != 1_500_000 {
+		t.Fatalf("a review of at most %d tokens", got)
+	}
+}
+
+// "Stop here" ends the account, and running work finishes within the cap it began with.
+func TestAStoppedProjectLeavesRunningWorkItsCap(t *testing.T) {
+	g := amountRig(t, 5*usd)
+	g.reviewed(t, 1*usd)
+	g.project(t, stopped)
+	got := g.reconcile(t, projectTask(13), 1)
+	if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 || got.Spec.Budget.TaskMicroUSD != 5*usd {
+		t.Fatalf("%s, %d runs, at most %d", stands(got), len(got.Status.Runs), got.Spec.Budget.TaskMicroUSD)
+	}
+}
+
+// A person approved the sum of the ceilings: one task never spends another's part, even where a task's cap is only
+// counted (enforceTask: false).
+func TestAProjectsTaskNeverPassesItsCeiling(t *testing.T) {
+	g := amountRig(t, 100*usd)
+	g.began(t, 13, v1alpha1.PhaseQueued, 5*usd, func(tk *v1alpha1.Task) { tk.Status.NextTrigger = "ci" })
+	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Escalated budget-task" || !RetryHeld(g.r.Cfg.Current(), got) {
+		t.Fatalf("%s", stands(got))
+	}
+}
+
+// A project's task steps up by itself while the project can pay for the next workflow's ceiling. Else a person decides,
+// and the issue says why.
+func TestAProjectsTaskStepsUpWithinTheAmount(t *testing.T) {
+	const because = "Maku did not step it up because too little is left of its project's amount."
+	for name, tc := range map[string]struct {
+		from    string
+		amount  int64
+		stopped bool
+		to      string // empty: it asks
+		ceiling int64
+	}{
+		"the amount covers it":                 {config.WorkflowStandard, 14, false, config.WorkflowCareful, 14},
+		"the amount does not":                  {config.WorkflowStandard, 13, false, "", 14},
+		"the same budget, its own cap was cut": {config.WorkflowQuick, 6, false, config.WorkflowStandard, 6},
+		"the project was stopped":              {config.WorkflowStandard, 14, true, "", 14},
+	} {
+		t.Run(name, func(t *testing.T) {
+			cf := ladderCfg()
+			cf.Projects.Label = "maku/project"
+			cf.Tiers["standard"] = config.Tier{Model: "agent-default", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMinutes: 45, RunUSD: 2, TaskUSD: 6}
+			cf.Tiers["frontier"] = config.Tier{Model: "tier-frontier", RunTokens: 4_000_000, TaskTokens: 8_000_000, RunMinutes: 90, RunUSD: 7, TaskUSD: 14}
+			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
+				tk.Status.Profile.Name = tc.from
+				tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = 3*usd, 3*usd
+				tk.Labels = map[string]string{v1alpha1.LabelProject: projectID}
+				tk.Spec.Project = &v1alpha1.TaskProject{Name: projectID, Start: metav1.NewTime(pressed)}
+				tk.Spec.Intake = &v1alpha1.TaskIntake{Login: "sam", StepUpShown: true}
+			})
+			st := tk.Status
+			tk.Spec.Budget.TaskMicroUSD = 4 * usd // what was left when it began
+			if err := g.c.Update(t.Context(), tk); err != nil {
+				t.Fatal(err)
+			}
+			tk.Status = st
+			pr := started(member(7))
+			pr.Status.Record.Starts[0].AmountMicroUSD = tc.amount * usd
+			if tc.stopped {
+				stopped(pr)
+			}
+			if err := errors.Join(g.c.Create(t.Context(), pr), g.c.Delete(t.Context(), roomOf(tk.Name))); err != nil { // the pass makes its own room
+				t.Fatal(err)
+			}
+
+			got := g.fail(t, tk, "stalled")
+			step := got.Status.Profile.StepUp
+			if step == nil || step.CeilingMicroUSD != tc.ceiling*usd {
+				t.Fatalf("the step is %+v, want at most $%d", step, tc.ceiling)
+			}
+			if tc.to == "" {
+				if stands(got) != "Escalated stalled" || step.Mode != "offered" || !strings.Contains(outbox(got), because) {
+					t.Fatalf("%s, %+v, says\n%s", stands(got), step, outbox(got))
+				}
+				return
+			}
+			got = g.reconcile(t, got.Name, 1)
+			if stands(got) != "Queued" || got.Status.Profile.Name != tc.to || step.Mode != "auto" || got.Spec.Budget.TaskMicroUSD != tc.ceiling*usd {
+				t.Fatalf("%s under %s, at most %d, %+v", stands(got), got.Status.Profile.Name, got.Spec.Budget.TaskMicroUSD, step)
+			}
+		})
+	}
+}
+
+// Past today's limit an ordinary task is refused. A project's waits for the next day and counts on the day it starts,
+// not on the day someone pressed Start.
+func TestAProjectsTaskWaitsForTheNextDay(t *testing.T) {
+	g := amountRig(t, 100*usd)
+	g.r.Cfg.Current().Caps.TasksPerDay = 1
+	g.began(t, 12, v1alpha1.PhaseTriaged, 1*usd, func(tk *v1alpha1.Task) { tk.Status.NextTrigger = "retry" })
+	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Triaged waiting_task_limit" {
+		t.Fatalf("the second: %s", stands(got))
+	}
+	ordinary := issueTask("3buqdlot", 7, "x")
+	if err := g.c.Create(t.Context(), ordinary); err != nil {
+		t.Fatal(err)
+	}
+	if got := g.reconcile(t, "3buqdlot", 1); stands(got) != "Rejected daily_task_cap" {
+		t.Fatalf("one that a label started: %s", stands(got))
+	}
+	g.r.Now = func() time.Time { return now.Add(24 * time.Hour) }
+	if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Implementing" {
+		t.Fatalf("the next day: %s", stands(got))
+	}
+	if got := g.reconcile(t, projectTask(12), 1); stands(got) != "Queued" {
+		t.Fatalf("the first runs again, and spent its place the day before: %s", stands(got))
+	}
+}
+
+// The same holds for the day of whoever pressed Start: a Start can be days old, so its tasks wait and ask nobody.
+func TestAProjectsTaskWaitsForItsPersonsNextDay(t *testing.T) {
+	g := amountRig(t, 100*usd)
+	if err := g.c.Create(t.Context(), spentLedger(map[string]int64{"github:smana": 5 * usd})); err != nil {
+		t.Fatal(err)
+	}
+	g.r.Cfg.Current().Budgets = personBudgets(true, true)
+	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_daily_budget" {
+		t.Fatalf("%s", stands(got))
+	}
+	g.r.Now = func() time.Time { return now.Add(24 * time.Hour) }
+	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Implementing" {
+		t.Fatalf("the next day: %s", stands(got))
+	}
+}
+
+// The parts of a split spend a cap of their own, out of any project's amount: a project's task is never split.
+func TestAProjectsTaskIsNeverSplit(t *testing.T) {
+	for _, of := range []*v1alpha1.TaskProject{nil, {Name: projectID, Start: metav1.NewTime(pressed)}} {
+		g := splitRigWith(t, "frontier", false, func(tk *v1alpha1.Task) { tk.Spec.Project = of })
+		if got := g.reconcile(t, "3buqdlot", 1); (got.Spec.Split != nil) != (of == nil) {
+			t.Errorf("of %+v: split %+v", of, got.Spec.Split)
+		}
+	}
+}
+
+// Nobody was asked what the work is done by when they pressed Start: the intake record of a project's task answers
+// no question.
+func TestAProjectsStartAnswersNoQuestion(t *testing.T) {
+	g := amountRig(t, 100*usd)
+	g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Ask: new(true)}}
+	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.Intake = &v1alpha1.TaskIntake{Login: "sam", StepUpShown: true} })
+	if got := stageEffectOf(g.reconcile(t, projectTask(13), 1), "ask"); got != "not_needed" {
+		t.Fatalf("the question: %s", got)
+	}
+}
````

````diff
--- a/api/factory/v1alpha1/task_crd_test.go
+++ b/api/factory/v1alpha1/task_crd_test.go
@@ -299,2 +299,31 @@ func TestSkillRemovalSpendsNoDailySlot(t *testing.T) {
 	}
 }
+
+// PJ10: a project's task may wait for days. It spends a slot of the day it starts, and none while it waits.
+func TestAProjectsTaskSpendsTheDayItStarts(t *testing.T) {
+	day := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
+	began := func(at time.Time) []RunRecord {
+		return []RunRecord{{Started: new(metav1.NewTime(at))}, {Started: new(metav1.NewTime(day))}}
+	}
+	for name, tc := range map[string]struct {
+		phase string
+		runs  []RunRecord
+		want  bool
+	}{
+		"it waits":                       {PhaseTriaged, nil, false},
+		"it may start":                   {PhaseQueued, nil, true},
+		"it started today":               {PhaseReviewing, began(day.Add(-time.Hour)), true},
+		"it started today and is done":   {PhaseDone, began(day.Add(-time.Hour)), true},
+		"it started before, and goes on": {PhaseQueued, began(day.Add(-24 * time.Hour)), false},
+		"it was stopped while it waited": {PhaseStopped, nil, false},
+		"a run whose start is not known": {PhaseImplementing, []RunRecord{{}}, true},
+	} {
+		t.Run(name, func(t *testing.T) {
+			task := &Task{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(day)},
+				Spec: TaskSpec{Project: &TaskProject{Name: "zrhrt6hq"}}, Status: TaskStatus{Phase: tc.phase, Runs: tc.runs}}
+			if got := SpendsDailyCap(task, day); got != tc.want {
+				t.Errorf("SpendsDailyCap = %v, want %v", got, tc.want)
+			}
+		})
+	}
+}
--- a/internal/factory/intake/projects_test.go
+++ b/internal/factory/intake/projects_test.go
@@ -11,4 +11,5 @@ import (
 	"time"
 
+	corev1 "k8s.io/api/core/v1"
 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
 
@@ -17,4 +18,5 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/forge/forgetest"
+	"github.com/Smana/maku/internal/factory/ledger"
 	"github.com/Smana/maku/internal/factory/narrate"
 	"github.com/Smana/maku/internal/projectstart"
@@ -86,14 +88,14 @@ func TestAProjectsStartBeginsATask(t *testing.T) {
 		want  string // the task, or why there is none
 	}{
-		"a covered issue": {nil, "github:Smana in zrhrt6hq"},
+		"a covered issue": {nil, "github:Smana in zrhrt6hq, may step up"},
 		"with a workflow chosen for it": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", Labels: []string{"factory/ready", "workflow:careful"}})
-		}, "github:Smana in zrhrt6hq under careful"},
+		}, "github:Smana in zrhrt6hq, may step up, under careful"},
 		"edited before the Start": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(-time.Minute)})
-		}, "github:Smana in zrhrt6hq"},
+		}, "github:Smana in zrhrt6hq, may step up"},
 		"edited since by someone who may start tasks": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "Smana"})
-		}, "github:Smana in zrhrt6hq"},
+		}, "github:Smana in zrhrt6hq, may step up"},
 		"edited since by someone who may not": {func(_ *IssuePoller, f *forgetest.Fake, _ *v1alpha1.Project) {
 			f.SetIssue(forge.Issue{Number: 413, Title: "Add the claim", LastEditedAt: t0.Add(time.Minute), EditedBy: "someone"})
@@ -157,6 +159,9 @@ func TestAProjectsStartBeginsATask(t *testing.T) {
 					got += " in " + by.Name
 				}
-				if in := tk.Spec.Intake; in != nil {
-					got += " under " + in.Profile
+				if in := tk.Spec.Intake; in != nil && in.Login == "Smana" && in.StepUpShown {
+					got += ", may step up"
+					if in.Profile != "" {
+						got += ", under " + in.Profile
+					}
 				}
 			}
@@ -173,4 +178,22 @@ func TestAProjectsStartBeginsATask(t *testing.T) {
 }
 
+// A Start can be days old. Past the day of whoever pressed it, its issues still get their tasks, which wait for the
+// next day.
+func TestAProjectsStartOutlivesItsPersonsDay(t *testing.T) {
+	l := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: ledger.Prefix + t0.Format(ledger.DayLayout), Namespace: "agent-system"}}
+	if err := ledger.SetSpentColumn(l, map[string]int64{"github:smana": 5_000_000}); err != nil {
+		t.Fatal(err)
+	}
+	f := forgetest.NewFake()
+	labelled(f, 413, factoryBot)
+	p, c := poller(t, f, l, begun(413))
+	p.Cfg.(*config.Config).Projects.Label = "maku/project"
+	p.Cfg.(*config.Config).Budgets = config.Budgets{EnforcePrincipal: true, PerPerson: config.PerPerson{Enabled: true, DailyUSD: 5}}
+	p.Projects, p.Ledger, p.Now = c, c, func() time.Time { return t0 }
+	if err := p.Poll(t.Context()); err != nil || len(tasks(t, c)) != 1 {
+		t.Fatalf("err %v, %d tasks, said %q", err, len(tasks(t, c)), f.Comments(413))
+	}
+}
+
 // No answer is no refusal: the label waits while the Projects or the person's access cannot be read.
 func TestAProjectsStartWaitsForAnAnswer(t *testing.T) {
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -837,4 +837,5 @@ func TestAnOfferSaysWhyItDidNotStep(t *testing.T) {
 		"ask":       "this repository asks first",
 		"not_shown": "the plan you confirmed did not show the stepped-up cost",
+		"amount":    "too little is left of its project's amount",
 	} {
 		ev := StepUpOffered(task(), "standard", "careful", "budget-run", 13_600_000, why)
--- a/internal/factory/project/record_test.go
+++ b/internal/factory/project/record_test.go
@@ -139,5 +139,5 @@ func TestChange(t *testing.T) {
 func TestPollCountsTheAmount(t *testing.T) {
 	r := sso(t)
-	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel},
+	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel}, Caps: config.Caps{TasksPerDay: 30},
 		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}, "frontier": {TaskUSD: 15}},
 		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}, "thorough": {Budget: "frontier"}},
@@ -157,4 +157,7 @@ func TestPollCountsTheAmount(t *testing.T) {
 		t.Fatalf("a project nobody started holds %d", p.Status.HeldMicroUSD)
 	}
+	if p.Status.TasksPerDay != 30 {
+		t.Fatalf("its page would say that today's %d tasks are used", p.Status.TasksPerDay)
+	}
 
 	start := r.begin("sam", "acme/platform", 412, 20*usd, 413, 414)
--- a/internal/factory/triage/ceiling_test.go
+++ b/internal/factory/triage/ceiling_test.go
@@ -25,2 +25,23 @@ func TestCeilingFloorsEveryCapAtOne(t *testing.T) {
 	}
 }
+
+// What a project has left cuts the task's cap and no run's: a run then fits, or the task waits for more.
+func TestShareCutsTheTaskAndNoRun(t *testing.T) {
+	own := v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMicroUSD: 2_550_000, TaskMicroUSD: 5_100_000}
+	cut := func(tokens, microUSD int64) v1alpha1.Budget {
+		b := own
+		b.TaskTokens, b.TaskMicroUSD = tokens, microUSD
+		return b
+	}
+	for left, want := range map[int64]v1alpha1.Budget{
+		9_000_000: own,
+		5_100_000: own,
+		3_400_000: cut(2_000_000, 3_400_000),
+		0:         cut(1, 1), // 0 reads as unset
+		-50_000:   cut(1, 1),
+	} {
+		if got := Share(own, left); got != want {
+			t.Errorf("%d left: %+v, want %+v", left, got, want)
+		}
+	}
+}
--- a/internal/summary/runstatus_cases.json
+++ b/internal/summary/runstatus_cases.json
@@ -16,4 +16,6 @@
   {"name": "a task that waits for an issue Maku can't see", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_dependency", "waitsFor": {"why": "hidden"}}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waits for an issue Maku can't see"}},
   {"name": "a task of a paused project", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_project_paused"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waiting — its project is paused"}},
+  {"name": "a task of a project whose amount is used up", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_project_amount"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waiting — its project's amount is used up"}},
+  {"name": "a project's task past today's limit", "in": {"state": "queued", "phase": "Triaged", "reasonCode": "waiting_task_limit"}, "want": {"kind": "waiting", "icon": "⏳", "words": "Waiting — today's tasks are used"}},
   {"name": "a triaged task, on its way", "in": {"state": "queued", "phase": "Triaged"}, "want": {"kind": "queued", "icon": "○", "words": "Queued"}},
   {"name": "one approval for the viewer", "in": {"state": "waiting_for_human", "phase": "AwaitingHuman", "mine": 1}, "want": {"kind": "waiting-you", "icon": "⏳", "words": "Waiting for you — approve a pending action"}},
--- a/internal/summary/summary_test.go
+++ b/internal/summary/summary_test.go
@@ -441,4 +441,8 @@ func TestAWaitingTaskSaysWhatFor(t *testing.T) {
 		"a paused project": {"waiting_project_paused", nil, [3]string{"⏳ Waiting — its project is paused",
 			"someone paused the project, or its umbrella issue is closed", "nothing to do: it starts once someone resumes the project, on the project's page"}},
+		"a project with too little left": {"waiting_project_amount", nil, [3]string{"⏳ Waiting — its project's amount is used up",
+			"what is left of its project's amount does not cover a run", "add to the amount on the project's page, or wait: a running task of the project may leave enough"}},
+		"today's limit": {"waiting_task_limit", nil, [3]string{"⏳ Waiting — today's tasks are used",
+			"the factory started as many tasks today as it may", "nothing to do: it starts after 00:00 UTC"}},
 		"nothing": {"", nil, [3]string{"○ Queued", "", ""}},
 	} {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/reconciler -run 'Project|LastDollars|WorkThatBegan|TheAmount' -count=1
```

Expected: the build fails with `undefined: triage.Share`.

```bash
go test ./api/factory/v1alpha1 ./internal/factory/intake ./internal/factory/narrate ./internal/factory/project ./internal/factory/triage ./internal/summary -run 'AProjects|DidNotStep|CountsTheAmount|Share|StatusLine|RunStatus|Waiting' -count=1
```

Expected: two builds fail, with `undefined: Share` and `p.Status.TasksPerDay undefined`. Among the others, `TestAProjectsTaskSpendsTheDayItStarts` says `SpendsDailyCap = true, want false` for a task that waits, and `TestAProjectsStartOutlivesItsPersonsDay` finds no task.

```bash
cd web && npx vitest run test/run-status.test.ts
```

Expected: 2 tests fail: both tasks read `queued` instead of `waiting`.

- [ ] **Step 3: Give each task its part**

What a task may still spend is counted before every run. A task whose next run no longer fits goes back to wait, also in the middle of its work, and holds only what it cost so far. It goes on by itself when another task ends below its cap, or when someone adds to the amount.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/amount.go
@@ -0,0 +1,90 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"cmp"
+	"context"
+	"fmt"
+
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/triage"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// awaitAmount gives t its part of the amount of pr, its project: t's cap becomes the lower of its workflow's ceiling
+// and what the project's other tasks leave. It reports whether that part is too small for t's next run: t then waits
+// for more, and holds none of it meanwhile. One that its workflow's ceiling stops is not waiting, and one whose
+// project was stopped since it started keeps the cap it has.
+func (r *Reconciler) awaitAmount(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
+	if !stillAsked(pr, t) {
+		return false, nil
+	}
+	share, err := r.share(ctx, t, pr)
+	if err != nil {
+		return true, err
+	}
+	next, role := t.DeepCopy(), nextRunRole(cfg, t)
+	next.Spec.Budget = ownBudget(cfg, t)
+	allowed := runFitsForCfg(cfg, next, role)
+	next.Spec.Budget = triage.Share(next.Spec.Budget, share)
+	if allowed && !runFitsForCfg(cfg, next, role) {
+		r.to(t, v1alpha1.PhaseTriaged, v1alpha1.WaitingProjectAmount)
+		return true, nil
+	}
+	if t.Spec.Budget == next.Spec.Budget {
+		return false, nil
+	}
+	t.Spec.Budget = next.Spec.Budget
+	status := t.Status // Update returns the server's status into t; keep ours
+	if err := r.Client.Update(ctx, t); err != nil {
+		return true, fmt.Errorf("write a task's part of its project's amount: %w", err)
+	}
+	t.Status = status
+	return false, nil
+}
+
+// share is the most t may cost in all, as far as the amount of pr, its project, goes. The project's tasks are read past
+// the cache: of two issues that become ready in the same second, the second knows what the first took.
+func (r *Reconciler) share(ctx context.Context, t *v1alpha1.Task, pr *v1alpha1.Project) (int64, error) {
+	if pr == nil {
+		return 0, nil
+	}
+	var tasks v1alpha1.TaskList
+	if err := r.Ledger.List(ctx, &tasks, client.InNamespace(r.Namespace), client.MatchingLabels{v1alpha1.LabelProject: pr.Name}); err != nil {
+		return 0, fmt.Errorf("list a project's tasks: %w", err)
+	}
+	return projectstart.Share(pr, tasks.Items, t), nil
+}
+
+// ownBudget is what t's workflow lets it spend, whatever its project has left. A tier capped in tokens alone counts at
+// the reference rate, as in the day's ledger (TC7).
+func ownBudget(cfg *config.Config, t *v1alpha1.Task) v1alpha1.Budget {
+	b := triage.Ceiling(triage.BudgetFor(cfg, t.Spec.Budget.Tier), t.Spec.MaxMicroUSD)
+	b.RunMicroUSD, b.TaskMicroUSD = runMicroUSD(b), cmp.Or(b.TaskMicroUSD, config.RefMicroUSD(b.TaskTokens))
+	return b
+}
+
+// awaitDay reports whether a project's task, about to start, must wait for the next day because today's tasks are
+// used (PJ10). Any other task is refused at its admission instead (admit).
+func (r *Reconciler) awaitDay(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	if t.Spec.Project == nil || len(t.Status.Runs) > 0 {
+		return false, nil
+	}
+	used, err := r.dayUsed(ctx, cfg, t)
+	if used {
+		t.Status.Reason = v1alpha1.WaitingTaskLimit
+	}
+	return used || err != nil, err
+}
+
+// dayUsed reports whether the tasks other than t used today's limit (§6.2).
+func (r *Reconciler) dayUsed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
+	today, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
+		return o.Name != t.Name && v1alpha1.SpendsDailyCap(o, r.Now())
+	})
+	return err == nil && today >= cfg.Caps.TasksPerDay, err
+}
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -1339,10 +1339,11 @@ func infraLost(run runs.Run) bool {
 // so it never spends past the cap, even while the cap is shadow elsewhere (disruption design §4).
 // The usage it reads can trail the meter by one poll.meter, so a resume can overshoot the cap by
-// what the lost run spent in its last poll, and no more.
+// what the lost run spent in its last poll, and no more. A project's task may hold a cap that its project's amount cut:
+// it resumes, and Queued says whether the amount covers the run (awaitAmount).
 func (r *Reconciler) resumeBlock(cfg *config.Config, t *v1alpha1.Task) string {
 	if int(t.Status.Resumes) >= cfg.Resume.MaxPerTask {
 		return "resumes_exhausted"
 	}
-	if !runFitsForCfg(cfg, t, current(t).Role) {
+	if t.Spec.Project == nil && !runFitsForCfg(cfg, t, current(t).Role) {
 		return "resume_budget"
 	}
--- a/internal/factory/reconciler/projects.go
+++ b/internal/factory/reconciler/projects.go
@@ -23,6 +23,6 @@ import (
 const ReasonProjectStopped = "project_stopped"
 
-// awaitStart reports whether t may not start yet, and records what for. It is the one place that says so: first what
-// its project says, then the issues its work comes after.
+// awaitStart reports whether t may not start yet, and records what for. It is the one place that says so, in the
+// order of the project's page: what its project says, the issues its work comes after, the amount left, today's limit.
 func (r *Reconciler) awaitStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
 	if t.Spec.Project != nil && t.Status.PullRequest != nil { // one that runs again: its pull request may merge while it waits
@@ -42,5 +42,11 @@ func (r *Reconciler) awaitStart(ctx context.Context, cfg *config.Config, t *v1al
 		return true, err
 	}
-	return r.awaitDependencies(ctx, cfg, t, pr)
+	if waits, err := r.awaitDependencies(ctx, cfg, t, pr); waits || err != nil {
+		return true, err
+	}
+	if short, err := r.awaitAmount(ctx, cfg, t, pr); short || err != nil {
+		return true, err
+	}
+	return r.awaitDay(ctx, cfg, t)
 }
 
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -1278,22 +1278,17 @@ func sameUTCDay(a, b time.Time) bool {
 }
 
-// admit is R6's text cap and §6.2's daily task cap; a rejected task does not count.
+// admit is R6's text cap and §6.2's daily task cap; a rejected task does not count. A project's task waits for the
+// next day instead of being refused, when it is about to start (awaitDay).
 func (r *Reconciler) admit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (string, error) {
 	if len(t.Spec.Text) > cfg.Caps.MaxTextBytes {
 		return "text_too_long", nil
 	}
-	if t.Spec.Source.Kind == "adopt" {
+	if t.Spec.Source.Kind == "adopt" || t.Spec.Project != nil {
 		return "", nil // R39: Renovate's own pull request starts no run: the daily task cap is not its to spend
 	}
-	today, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
-		return o.Name != t.Name && v1alpha1.SpendsDailyCap(o, r.Now())
-	})
-	if err != nil {
+	if used, err := r.dayUsed(ctx, cfg, t); !used || err != nil {
 		return "", err
 	}
-	if today >= cfg.Caps.TasksPerDay {
-		return "daily_task_cap", nil
-	}
-	return "", nil
+	return "daily_task_cap", nil
 }
 
@@ -1650,6 +1645,11 @@ func runFits(cfg *config.Config, t *v1alpha1.Task) bool { return runFitsForCfg(c
 // reconciler then refuses.
 func RetryHeld(cfg *config.Config, t *v1alpha1.Task) bool {
-	return t.Status.Phase == v1alpha1.PhaseEscalated && t.Status.Reason == "budget-task" && !runFits(cfg, t) &&
-		(cfg.Budgets.EnforceTask || t.Sponsored() != "")
+	return t.Status.Phase == v1alpha1.PhaseEscalated && t.Status.Reason == "budget-task" && !runFits(cfg, t) && taskCapHolds(cfg, t)
+}
+
+// taskCapHolds reports whether t stops at its cap: where the cap is enforced, and always for a task whose cost a person
+// approved, an api request's (F4) or a project's.
+func taskCapHolds(cfg *config.Config, t *v1alpha1.Task) bool {
+	return cfg.Budgets.EnforceTask || t.Sponsored() != "" || t.Spec.Project != nil
 }
 
@@ -1677,4 +1677,16 @@ func runFitsForCfg(cfg *config.Config, t *v1alpha1.Task, role string) bool {
 }
 
+// nextRunRole is what t's next run does, as the fit check sizes it.
+func nextRunRole(cfg *config.Config, t *v1alpha1.Task) string {
+	role := t.Status.NextRole
+	if rr, ok := cfg.RoleRunRole(role); ok {
+		role = rr
+	}
+	if role == "" && t.Status.PullRequest != nil && revisionTrigger(t.Status.NextTrigger) {
+		return "revision" // D15: admitted like a reviewer
+	}
+	return role
+}
+
 // partialRole: a run of role starts on a partial remainder of the task's cap (a quarter run),
 // capped at what remains: a reviewer, and a revision after changes were asked for (D15).
@@ -1701,6 +1713,6 @@ const reviewFloorDiv = 4
 
 // effectiveTokenBudget returns the run and task token ceilings enforced for t.
-// When t carries spec.maxMicroUSD (routines, Slack/API handoffs), triage.Ceiling shrinks
-// RunTokens and TaskTokens at the reference rate ($1.70/M) so unpriced tasks stay bounded.
+// When t carries spec.maxMicroUSD (routines, Slack/API handoffs) or is a project's, triage.Ceiling or
+// triage.Share shrinks its tokens at the reference rate ($1.70/M) so unpriced tasks stay bounded.
 // While t is priced (usdCapped(t)), TaskMicroUSD/RunMicroUSD hold the dollar ceiling and the #465
 // runaway token ceiling stays at the tier's RunTokens/TaskTokens.
@@ -1708,5 +1720,5 @@ func effectiveTokenBudget(cfg *config.Config, t *v1alpha1.Task) (runTok, taskTok
 	b := t.Spec.Budget
 	runTok, taskTok = b.RunTokens, b.TaskTokens
-	if cfg == nil || t.Spec.MaxMicroUSD <= 0 || !usdCapped(t) {
+	if cfg == nil || t.Spec.MaxMicroUSD <= 0 && t.Spec.Project == nil || !usdCapped(t) {
 		return runTok, taskTok
 	}
@@ -1894,18 +1906,15 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 		}
 	}
-	nextRunRole := t.Status.NextRole
-	if rr, ok := cfg.RoleRunRole(nextRunRole); ok {
-		nextRunRole = rr
-	}
-	if nextRunRole == "" && t.Status.PullRequest != nil && revisionTrigger(t.Status.NextTrigger) {
-		nextRunRole = "revision" // D15: admitted like a reviewer
+	if short, err := r.awaitAmount(ctx, cfg, t, project); short || err != nil {
+		return err
 	}
-	if !runFitsForCfg(cfg, t, nextRunRole) {
+	role := nextRunRole(cfg, t)
+	if !runFitsForCfg(cfg, t, role) {
 		if t.Status.ModelHolds > 0 && envelope.ModelUnavailable(t.Status.Reason) {
 			// #945: the task is held on its provider's refusal; the cap it now meets is not the cause.
 			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, t.Status.Reason)
 		}
-		limit := taskLimit(cfg, t, nextRunRole)
-		if cfg.Budgets.EnforceTask || t.Sponsored() != "" { // F4: an api task's ceiling is never a shadow
+		limit := taskLimit(cfg, t, role)
+		if taskCapHolds(cfg, t) {
 			record(ctx, func(ctx context.Context) { r.Metrics.RunRevoked(ctx, "budget-task", limit) })
 			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "budget-task") // no new run past the task cap (C5)
@@ -1927,4 +1936,7 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 		over, err := r.reserveFactoryDay(ctx, cfg, t, limit)
 		switch {
+		case errors.Is(err, ledger.ErrPersonOverBudget) && t.Spec.Project != nil:
+			t.Status.Reason = v1alpha1.WaitingDailyBudget // their Start may be days old: it waits, as for the fleet's day (PJ10)
+			return nil
 		case errors.Is(err, ledger.ErrPersonOverBudget), errors.Is(err, ledger.ErrSponsorOverBudget):
 			// D4/D5: the person's day, not the fleet's: refused, not queued. A linked chat task's
@@ -1937,5 +1949,5 @@ func (r *Reconciler) queued(ctx context.Context, cfg *config.Config, t *v1alpha1
 			return r.endFor(ctx, cfg, t, v1alpha1.PhaseEscalated, reason, over) // the ledger's over key names whose cap
 		case errors.Is(err, ledger.ErrOverBudget):
-			t.Status.Reason = "waiting_daily_budget" // no new factory run until 00:00 UTC
+			t.Status.Reason = v1alpha1.WaitingDailyBudget // no new factory run until 00:00 UTC
 			return nil
 		case errors.Is(err, ledger.ErrMeterBlind): // an enforced cap the meter cannot feed holds (#54)
--- a/internal/factory/triage/triage.go
+++ b/internal/factory/triage/triage.go
@@ -139,4 +139,15 @@ func Ceiling(b v1alpha1.Budget, maxMicroUSD int64) v1alpha1.Budget {
 }
 
+// Share cuts a task's budget to the most its project lets it cost. Each run keeps its own cap. The task's tokens follow
+// at the reference rate, for a run without a price. Never 0, which reads as unset (I-2).
+func Share(b v1alpha1.Budget, microUSD int64) v1alpha1.Budget {
+	if b.TaskMicroUSD > 0 && b.TaskMicroUSD <= microUSD {
+		return b
+	}
+	b.TaskMicroUSD = max(1, microUSD)
+	b.TaskTokens = capAt(b.TaskTokens, max(1, int64(float64(microUSD)/config.RefUSDPerMToken)))
+	return b
+}
+
 // capAt is v under c: c when v is unset (0) or above it.
 func capAt(v, c int64) int64 {
````

- [ ] **Step 4: Step up within the amount, and never split**

Whoever pressed Start agreed to a step-up as long as the amount covers it. So intake writes `stepUpShown` from the record, and the step-up checks that the project has the deeper workflow's whole ceiling left. Otherwise the task stays where it is and offers the step, and the issue says why in one line.

A project's task does not split into parts: each part would have a cap of its own, outside the amount.

````diff
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -502,5 +502,6 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 		}
 	}
-	if !slices.ContainsFunc(open, func(t *v1alpha1.Task) bool { return t.Name == name }) { // a created Task is past the door
+	// A created Task is past the door. A project's waits for the day it can start, if this one is spent (PJ10).
+	if project == nil && !slices.ContainsFunc(open, func(t *v1alpha1.Task) bool { return t.Name == name }) {
 		if spent, err := p.personSpent(ctx, cfg, n, requester, last); err != nil || spent {
 			return err
@@ -521,7 +522,6 @@ func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error
 	if project != nil {
 		t.Spec.Project, t.Labels[v1alpha1.LabelProject] = project, project.Name
-		if name := startedWorkflow(iss.Labels); name != "" {
-			t.Spec.Intake = &v1alpha1.TaskIntake{Profile: name, Login: requester}
-		}
+		// The Start speaks for whoever pressed it: the workflow they saw, and a step up while the project's amount covers it (PJ6).
+		t.Spec.Intake = &v1alpha1.TaskIntake{Profile: startedWorkflow(iss.Labels), Login: requester, StepUpShown: true}
 	}
 	var outcomes []string
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -1998,4 +1998,6 @@ func StepUpOffered(t *v1alpha1.Task, from, to, trigger string, ceilingMicroUSD i
 	case "not_shown":
 		because = "the plan you confirmed did not show the stepped-up cost"
+	case "amount":
+		because = "too little is left of its project's amount"
 	case "role":
 		because = "the run that stopped is not one this trigger steps up on its own"
--- a/internal/factory/reconciler/ask.go
+++ b/internal/factory/reconciler/ask.go
@@ -56,5 +56,6 @@ func (r *Reconciler) askAtIntake(ctx context.Context, cfg *config.Config, t *v1a
 		return false, nil
 	}
-	if t.Spec.Intake != nil && (statesAcceptance(t.Spec.Text) || intake.DoneWhen(t.Spec.Text) != "") {
+	planned := t.Spec.Intake != nil && t.Spec.Project == nil // a project's Start answers no question
+	if planned && (statesAcceptance(t.Spec.Text) || intake.DoneWhen(t.Spec.Text) != "") {
 		r.noteStage(t, "ask", "asked_answered")
 		return false, nil
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -33,8 +33,9 @@ import (
 // status.classification.tier, which the control group never changes (OD-14), unless the row sets
 // split.anyTier (SP1's option (b)): then every task of the class. Recorded at triage, so
-// a config change never moves a task already triaged.
+// a config change never moves a task already triaged. A project's task is never split: its parts would spend a cap
+// of their own, out of the project's amount.
 func (r *Reconciler) splitAtTriage(cfg *config.Config, t *v1alpha1.Task, row string, cl v1alpha1.Classification) {
 	t.Spec.Split = nil
-	if t.Spec.Issue == 0 || t.Spec.MaxMicroUSD > 0 || t.Spec.ScopeMode != string(config.ScopeScoper) {
+	if t.Spec.Issue == 0 || t.Spec.MaxMicroUSD > 0 || t.Spec.Project != nil || t.Spec.ScopeMode != string(config.ScopeScoper) {
 		return
 	}
--- a/internal/factory/reconciler/stepup.go
+++ b/internal/factory/reconciler/stepup.go
@@ -68,4 +68,7 @@ func deeperUnder(cfg *config.Config, t *v1alpha1.Task, target string) deeper {
 	v, _ := cfg.Workflow(target)
 	d := deeper{trial: t.DeepCopy()}
+	if t.Spec.Project != nil { // its cap may be what its project had left: the workflow's own is the one to quote
+		d.trial.Spec.Budget = ownBudget(cfg, t)
+	}
 	profileSpec(cfg, d.trial, target, v)
 	d.CeilingMicroUSD = d.trial.Spec.Budget.TaskMicroUSD
@@ -110,5 +113,6 @@ func deeperOffered(cfg *config.Config, t *v1alpha1.Task) bool {
 // for reason, instead of escalating it (WR4). When auto step-up is held back (a run of a role the
 // reason does not step, a workflow-evaluation arm, pinned workflow, capped below target ceiling,
-// repository stepUp: ask, or a confirmed plan that did not show the stepped-up figure), it records
+// repository stepUp: ask, a confirmed plan that did not show the stepped-up figure, or a project with less
+// than that left), it records
 // StepUp{Mode: "offered"} and lets the task escalate with the offer and its reason. Two cases escalate
 // without one: a repository's stepUp: off, and a deeper workflow whose cap leaves less than one run.
@@ -185,4 +189,17 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 		return offer("not_shown")
 	}
+	if t.Spec.Project != nil { // whoever pressed Start agreed to a step within the project's amount (PJ6)
+		pr, err := r.project(ctx, t)
+		if err != nil {
+			return false, err
+		}
+		share, err := r.share(ctx, t, pr)
+		if err != nil {
+			return false, err
+		}
+		if share < ceiling {
+			return offer("amount")
+		}
+	}
 	// TestFirst stays: the tester branches from main, which an implementer run has already left.
 	su := &v1alpha1.StepUpStatus{
````

- [ ] **Step 5: Wait for the next day**

Past `caps.tasksPerDay` any other task is still refused.

````diff
--- a/api/factory/v1alpha1/project_types.go
+++ b/api/factory/v1alpha1/project_types.go
@@ -108,4 +108,9 @@ type ProjectStatus struct {
 	// +optional
 	HeldMicroUSD int64 `json:"heldMicroUSD,omitempty"`
+	// TasksPerDay is how many tasks the factory may start in a day (caps.tasksPerDay), for the page to say why an
+	// issue starts tomorrow.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	TasksPerDay int32 `json:"tasksPerDay,omitempty"`
 	// +listType=map
 	// +listMapKey=type
--- a/api/factory/v1alpha1/task_phases.go
+++ b/api/factory/v1alpha1/task_phases.go
@@ -165,9 +165,20 @@ func ActivePhase(p string) bool {
 // created that day, past its first reconcile (a phase is set) and not rejected, and not an adopted pull
 // request (R39), which starts no run, and not a skill removal (D44) or verbatim skill import (R14),
-// which open their pull requests with no model. The reconciler's admission and the API's refusal both
-// read it.
+// which open their pull requests with no model. A project's task may wait for days: it counts on the day it
+// starts (PJ10), from the moment it may. The reconciler's admission and the API's refusal both read it.
 func SpendsDailyCap(t *Task, now time.Time) bool {
 	directSkill := t.Spec.SkillRequest != nil && (t.Spec.SkillRequest.Kind == SkillRequestRemove || t.Spec.SkillRequest.Kind == SkillRequestImport)
-	return t.Spec.Source.Kind != "adopt" && !directSkill && t.Status.Phase != "" && t.Status.Phase != PhaseRejected &&
-		t.CreationTimestamp.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly)
+	if t.Spec.Source.Kind == "adopt" || directSkill || t.Status.Phase == "" || t.Status.Phase == PhaseRejected {
+		return false
+	}
+	day := t.CreationTimestamp
+	if t.Spec.Project != nil {
+		if len(t.Status.Runs) == 0 {
+			return t.Status.Phase == PhaseQueued
+		}
+		if s := t.Status.Runs[0].Started; s != nil {
+			day = *s
+		}
+	}
+	return day.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly)
 }
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -323,5 +323,5 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 	}
 	built := v1alpha1.ProjectStatus{Title: clip(title, maxTitle), URL: link(url), State: st, ClosedAt: closedAt,
-		Members: t.members, Unserved: t.unserved, Truncated: t.truncated}
+		Members: t.members, Unserved: t.unserved, Truncated: t.truncated, TasksPerDay: int32(ps.cfg.Caps.TasksPerDay)} //nolint:gosec // a day's tasks
 	changed := false
 	if err := Change(ctx, p.Projects, pr, func(pr *v1alpha1.Project) error {
````

- [ ] **Step 6: Write the words**

````diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -253,7 +253,9 @@ var table = map[string]Words{
 	"waiting_active_tasks":          {Short: "waiting for other tasks to finish", Long: "the factory's cap on active tasks is reached", Next: ""},
 	"waiting_broker_permission":     {Short: "waiting for the broker's permission", Long: "the broker does not let the factory write to rooms yet", Next: ""},
-	"waiting_daily_budget":          {Short: "waiting for tomorrow's budget", Long: "the factory's daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
+	"waiting_daily_budget":          {Short: "waiting for tomorrow's budget", Long: "a daily budget in dollars is spent: the factory's, or that of the person it is charged to", Next: "nothing to do: it resumes after 00:00 UTC"},
 	"waiting_dependency":            {Short: "waiting for another issue", Long: "another issue comes first, and its work is not done yet", Next: "nothing to do: it starts once that issue is merged, or closed as completed"},
+	"waiting_project_amount":        {Short: "waiting: its project's amount is used up", Long: "what is left of its project's amount does not cover a run", Next: "add to the amount on the project's page, or wait: a running task of the project may leave enough"},
 	"waiting_project_paused":        {Short: "waiting: its project is paused", Long: "someone paused the project, or its umbrella issue is closed", Next: "nothing to do: it starts once someone resumes the project, on the project's page"},
+	"waiting_task_limit":            {Short: "waiting: today's tasks are used", Long: "the factory started as many tasks today as it may", Next: "nothing to do: it starts after 00:00 UTC"},
 	"waiting_human_driver":          {Short: "a person drives its room; the hold ends…", Long: "a person drives its room; the hold ends when they hand the driver back or their lease lapses", Next: ""},
 	"waiting_human_priority":        {Short: "waiting behind a human task", Long: "a human task is waiting for the run slot ahead of this upkeep task", Next: "nothing to do: it starts once the queued human tasks clear"},
--- a/internal/summary/runstatus.go
+++ b/internal/summary/runstatus.go
@@ -274,4 +274,5 @@ func stopWords() map[string]string {
 // waitWords is what holds back a task that waits for no issue and may not start yet; web/src/run-status.ts holds the same.
 func waitWords() map[string]string {
-	return map[string]string{"waiting_project_paused": "its project is paused"}
+	return map[string]string{"waiting_project_paused": "its project is paused", "waiting_project_amount": "its project's amount is used up",
+		"waiting_task_limit": "today's tasks are used"}
 }
--- a/internal/summary/waiting.go
+++ b/internal/summary/waiting.go
@@ -185,4 +185,6 @@ var summaryReasonCodes = []string{
 	"waiting_daily_budget",
 	"waiting_project_paused",
+	"waiting_project_amount",
+	"waiting_task_limit",
 	"waiting_room_log",
 	"waiting_broker_permission",
--- a/web/src/run-status.ts
+++ b/web/src/run-status.ts
@@ -43,5 +43,8 @@ const STOPS: Record<string, string> = { cancelled: "cancelled", discarded: "disc
 
 // What holds back a task that waits for no issue and may not start yet, as internal/summary/runstatus.go's waitWords.
-const WAITS: Record<string, string> = { waiting_project_paused: "its project is paused" };
+const WAITS: Record<string, string> = {
+  waiting_project_paused: "its project is paused", waiting_project_amount: "its project's amount is used up",
+  waiting_task_limit: "today's tasks are used",
+};
 
 const ROLE = /^[a-z][a-z0-9-]{0,23}$/;
````

```bash
task crd:gen
go run ./hack/gen-reasons.go
cd web && npx tsc --noEmit && npm run build
```

- [ ] **Step 7: Say it in the reader pages**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -175,4 +175,5 @@ and never falls back to a token cap. A token cap binds only a run whose model ha
 - **Per-run cap (`runUSD`, or `runTokens` when unpriced):** each run is told its binding cap. At 80 % it gets one [wrap-up]({{< relref "/docs/concepts/glossary.md#wrap-up" >}}) message; at the cap the harness stops itself and pushes its work to the task's branch (a [saved stop]({{< relref "/docs/concepts/glossary.md#saved-stop" >}})). The meter's revocation (`budget-run`) stays as the backstop. A retry continues from that branch, and after two budget stops the factory advises splitting the task.
 - **Per-task cap (`taskUSD`, or `taskTokens` when unpriced):** before starting a run, the task must have at least one full run left (one quarter for a reviewer or a revision, capped at what the task has left; the overlap evaluation scoper is recorded without counting against task caps). When insufficient and `budgets.enforceTask` is `true` (default), the task escalates as `budget-task` and `/factory retry` cannot bypass it: the retries route answers a plain retry `task_cap_holds`, and the room offers none (its facts carry `retryHeld`), only an offered **Run again deeper**; lost sandboxes also resume only within the remaining cap.
+- **A project's amount:** the tasks that a project's Start began share the amount approved with it. Past it they wait, whatever `budgets.enforceTask` says ([A project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}})).
 - **Fleet, upkeep, and human daily caps (`factoryDailyUSD`, `upkeepDailyUSD`, `humanDailyUSD`):** reservations and settled spend are tracked per UTC day in `agent-factory-ledger-usd-<YYYYMMDD>` ConfigMaps. Exhausting the fleet day holds queued tasks in `waiting_daily_budget` until `00:00 UTC`; gateway fleet 429s revoke runs as `budget-fleet`. Routines fired by their cron or an `on:` event reserve against `system:upkeep` bounded by `budgets.upkeepDailyUSD` (defaults to `min(10.00, 0.25 * factoryDailyUSD)`, `0` disables cron routine spend), while manual routine runs charge `github:<login>` when `budgets.perPerson.enabled` is on (else `system:upkeep`). `caps.upkeepAwaitingHumanWIP` (defaults to `max(1, awaitingHumanWIP / 2)`) isolates routine PRs from starving non-routine queued tasks.
 
--- a/website/content/docs/operate/budgets.md
+++ b/website/content/docs/operate/budgets.md
@@ -19,4 +19,5 @@ operator sets, watches and does.
 | Run | The tier's `runUSD` (or the workflow card's ceiling) | The harness warns the agent once at 80 % to wrap up, and notes it in the room (`Harness (implementer): the agent was told to wrap up at 84% of the run's budget.`), then stops at 100 % and saves its work on the task branch. A usage reading that jumps past the cap gets no warning, only the stop. The meter revokes a run that overshoots anyway |
 | Task | The tier's `taskUSD`, or `maxCostUSD` | No new run starts unless a whole run fits in what is left (`budget-task`) |
+| Project | The amount of each Start of the project | No new run of the project's tasks starts unless it fits in what is left: the task waits (`waiting_project_amount`), see [A project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}}) |
 | Split family | `split.familyMicroUSD` | The parent and its parts together (`budget-family`) |
 | Person | `budgets.perPerson.dailyUSD` with `perPerson.enabled` | The person who caused a run, per UTC day (`budget-person`) |
--- a/website/content/docs/reference/budgets.md
+++ b/website/content/docs/reference/budgets.md
@@ -79,4 +79,15 @@ Each tick the meter charges a run's priced increase, or its token increase at $1
 The meter deletes the ledgers after 35 days, and the token ledgers `agent-factory-ledger-<YYYYMMDD>` they replaced the same way. A run the meter first sees ended, with its usage annotated, is taken as charged for what it has spent so far when nothing is settled for it, or when it began before the oldest retained ledger: that spend was charged in the token ledgers, or partly in a day since deleted. The meter keeps that amount pending and writes it into the run's `settled.<runId>` with the run's next charge, so a new leader after a failover does not charge it again. Only that first sighting is judged so: what the run's later readings add is charged. So the day of the switch to USD starts at $0: runs that ended before it are not charged again, and runs in flight are charged their whole cost.
 
+## A project's amount {#project-amount}
+
+A Start of a project carries an amount, and every task it begins spends from the project's amount:
+
+- **What is left** is the sum of the project's Starts, less what its ended tasks cost and the whole cap of each task under way. A task holds its cap from the moment it may run until it ends, so tasks side by side never pass the amount together.
+- **A task's cap** is the lower of its workflow's ceiling and what is left. The factory counts it again before every run: a retry, a review, a fix and a step-up spend the same amount. The cap holds with `budgets.enforceTask: false` too.
+- **When what is left does not cover the next run**, the task waits (`waiting_project_amount`) and holds only what it cost so far. It goes on by itself once another task ends below its cap, or once someone adds to the amount.
+- **A project's task is never split**: its parts would spend a cap of their own.
+
+A task that someone started by hand on a project's issue spends nothing of the amount.
+
 ## Per-person caps
 
@@ -108,3 +119,5 @@ When admission reserves a linked chat task through `ledger.ReserveSponsored`, it
 | `budgets.enforcePrincipal` | With `enabled`, refuse: intake comments and drops the label, Queued escalates `budget-person`, the API answers `429 person_budget_exhausted`, and the meter revokes a live run once its person's day is spent (`budget-principal`). The fleet's day keeps its wait |
 
+A project's task never escalates for its person's day: its Start may be days old, so it waits for the next one (`waiting_daily_budget`).
+
 The person's day is in USD, like the fleet's ([Daily budgets](#daily-budgets)). Turning it on: set `enabled` and watch `budget-principal-shadow{principal}` for a week, then set `enforcePrincipal`.
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -45,5 +45,5 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | `tiers` | Exactly `light`, `standard`, `frontier`; see [Triage]({{< relref "/docs/concepts/factory.md#triage-tiers-templates-classes" >}}) | `runUSD`, `taskUSD` from the token caps when `meter.prices` is set |
 | `templates` | Deprecated in favor of `workflows.<name>.stages` (warns at load; refused from the next minor). `<name>: {roles, maxReviewRounds, reviewerModel}`; every template but a lone `triager` has an `implementer`; `reviewerModel` (a gateway logical name) needs a `reviewer` role. `solo` and `pair` are chosen by triage by class and tier, and a workflow's template replaces triage's; `trio` is refused. Once `runlore` or `api.internalPrincipals` is set, `investigate` is required as `{roles: [triager]}` | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})' `solo`, `pair` and `investigate` where the file omits them; `reviewerModel` unset: the other tier's model |
-| `caps` | `activeTasks`, `concurrentRuns`, `tasksPerDay`, `maxTextBytes` (≤ 14336), `awaitingHumanWIP`, `upkeepAwaitingHumanWIP` (0..`awaitingHumanWIP`, isolates routine PRs in `AwaitingHuman` while leaving non-routine queued tasks slot priority), `maxPendingMinutes` (5–480), `escalatedHours`, `preferRevisions` (a revision runs before new intake, caps still binding) | `maxPendingMinutes` 30, `escalatedHours` 168, `preferRevisions` false, `upkeepAwaitingHumanWIP` `max(1, awaitingHumanWIP / 2)` |
+| `caps` | `activeTasks`, `concurrentRuns`, `tasksPerDay` (past it a task is refused, and a project's task waits for the next day), `maxTextBytes` (≤ 14336), `awaitingHumanWIP`, `upkeepAwaitingHumanWIP` (0..`awaitingHumanWIP`, isolates routine PRs in `AwaitingHuman` while leaving non-routine queued tasks slot priority), `maxPendingMinutes` (5–480), `escalatedHours`, `preferRevisions` (a revision runs before new intake, caps still binding) | `maxPendingMinutes` 30, `escalatedHours` 168, `preferRevisions` false, `upkeepAwaitingHumanWIP` `max(1, awaitingHumanWIP / 2)` |
 | `budgets` | `enforceTask`, `enforcePrincipal`, `factoryDailyUSD`, `upkeepDailyUSD` (`system:upkeep` daily cap for cron routines; `0` disables cron routine spend; manual runs charge `github:<login>` when `perPerson.enabled`, else `system:upkeep`), `humanDailyUSD` ([daily budgets]({{< relref "/docs/reference/budgets.md#daily-budgets" >}})), `perPerson: {enabled, dailyUSD}` ([per-person caps]({{< relref "/docs/reference/budgets.md#per-person-caps" >}})), each day positive (`upkeepDailyUSD` may be `0`). The token days `factoryDaily`, `humanDaily` and `perPerson.dailyTokens` load in this release only, ignored, each named in a startup warning | `enforceTask` true, `factoryDailyUSD` 42.50, `upkeepDailyUSD` `min(10.00, 0.25 * factoryDailyUSD)`, `humanDailyUSD` 8.50, `perPerson.enabled` false, `perPerson.dailyUSD` `humanDailyUSD` |
 | `routines` | `{uiWrite}` (`bool`): when `true`, maintainers with GitHub write access can save routine bindings from the `/routines` Web UI into ConfigMap `agent-factory-routine-bindings` (counted by `maku_factory_routine_config_writes_total`). Cluster RBAC on `Repository` and `Routine` CRs stays read-only | `uiWrite: false` |
--- a/website/content/docs/reference/narration.md
+++ b/website/content/docs/reference/narration.md
@@ -104,4 +104,6 @@ The room page and `maku status` show the reason and the next step below; the fac
 | `waiting_dependency` | Another issue comes first, and its work is not done yet. Next step: nothing to do, the task starts once that issue is merged, or closed as completed; `/factory retry` starts it anyway |
 | `waiting_project_paused` | Someone paused the project that the task belongs to, or its umbrella issue is closed. Next step: resume the project on its page |
+| `waiting_project_amount` | What is left of the [amount of its project]({{< relref "/docs/reference/budgets.md#project-amount" >}}) does not cover its next run. A task in the middle of its work waits here too. Next step: add to the amount on the project's page, or wait for a running task of the project to leave enough |
+| `waiting_task_limit` | `caps.tasksPerDay` tasks started today, and this one belongs to a project (any other is refused, `daily_task_cap`). It starts after 00:00 UTC |
 
 **Queued:** the next run waits. Next step, unless the row says otherwise: nothing to do, the run starts once the room and the factory are free.
@@ -113,5 +115,5 @@ The room page and `maku status` show the reason and the next step below; the fac
 | `waiting_active_tasks` | `caps.activeTasks` tasks are active |
 | `waiting_review_wip` | `caps.awaitingHumanWIP` tasks already wait on a maintainer; only a task's first run of a class that is not live waits for this |
-| `waiting_daily_budget` | `budgets.factoryDailyUSD` is spent. It resumes after 00:00 UTC |
+| `waiting_daily_budget` | `budgets.factoryDailyUSD` is spent or, for a project's task, the day of the person it is charged to. It resumes after 00:00 UTC |
 | `waiting_meter_blind` | The meter cannot read usage, so the daily cap cannot be checked |
 | `waiting_room_log` | The room's log is not open on the broker yet |
@@ -265,5 +267,5 @@ A task ends with one of these:
 | `Done` | `children_merged` (the parts of a split merged; the comment names one it went on without), `merged` (by a maintainer), `merged_verified` (auto-merged, main green for `merge.verifyFor`), `merged_unverified` (auto-merged, main's CI gave no result within twice `merge.verifyFor`, a check cancelled or never finished; the comment names the merge commit, and `factory/revert` still reverts it within `merge.revertWindow`), `proposal_ready` (a triager's proposal: label its issue `factory/publish`, read the new issue the factory files, then label that one `factory/ready`), `skill_pr_opened` (the factory opened a `skill: import` or `skill: remove` pull request with no run and no model; a maintainer reviews and merges or closes it) |
 | `NoOp` | `no_pr` (the run changed nothing and opened no pull request), `no_action` (the triager found nothing to change). Add detail and re-apply `factory/ready` |
-| `Rejected` | `text_too_long` (over `caps.maxTextBytes`), `daily_task_cap` (`caps.tasksPerDay`), `overlap_active_duplicate` (an enforced exact or scoper-confirmed active outcome match; see [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}})), `skill_not_found` (a `skill: remove` request names a skill absent from the default branch), `skill_removal_branch_exists` (an earlier `maku/skill-remove-<name>` branch still exists; a maintainer deletes it and re-files), `skill_removal_unsupported` (the skill's directory is a symlink or file, holds a submodule or more than 500 files, or GitHub returned a truncated tree; remove it by hand), `skill_removal_off` (no App connection with `contents: write` is wired to open a removal pull request). Fix it and re-apply `factory/ready`; an overlap refusal's citations identify the existing work to reuse or coordinate with |
+| `Rejected` | `text_too_long` (over `caps.maxTextBytes`), `daily_task_cap` (`caps.tasksPerDay`; a project's task waits for the next day instead), `overlap_active_duplicate` (an enforced exact or scoper-confirmed active outcome match; see [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}})), `skill_not_found` (a `skill: remove` request names a skill absent from the default branch), `skill_removal_branch_exists` (an earlier `maku/skill-remove-<name>` branch still exists; a maintainer deletes it and re-files), `skill_removal_unsupported` (the skill's directory is a symlink or file, holds a submodule or more than 500 files, or GitHub returned a truncated tree; remove it by hand), `skill_removal_off` (no App connection with `contents: write` is wired to open a removal pull request). Fix it and re-apply `factory/ready`; an overlap refusal's citations identify the existing work to reuse or coordinate with |
 | `Closed` | `pr_closed`, `stale`, `child_dropped` (a split went on without every one of its parts) |
 | `Stopped` | `stopped_by_label`, `stopped_by_annotation`, `superseded`, `kill_switch`, `escalation_expired`, `family_dropped` (a part stopped because its parent task did), `cancelled` (its owner or a maintainer cancelled it), `issue_deleted`, `issue_closed` (its issue was closed while it had no pull request), `project_stopped` (the project that started it was stopped, or Maku doesn't follow it any more) |
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -84,4 +84,5 @@ Fixed at creation: another issue is another `Project`.
 | `spentMicroUSD` | What the tasks that its Starts began have cost, in millionths of a dollar. Those of a stopped Start are left out |
 | `heldMicroUSD` | What those tasks take from the amount approved: one that runs counts at its full cap until it ends, any other at what it cost |
+| `tasksPerDay` | How many tasks the factory may start in a day (`caps.tasksPerDay`), for the page to say why an issue starts tomorrow |
 | `conditions` | `Synced`, below |
 
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -39,5 +39,5 @@ stop) can follow almost any phase.
 | `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency` (its room says `Waits for #N`), and escalates with `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved: a maintainer starts it anyway, or drops it. Written when a whole plan is filed |
 | `spec.outcome` | `change` (the default: a pull request), `plan-first` (a plan to approve before any code), `review` (a person's pull request reviewed) or `report` (findings posted on the issue) |
-| `spec.intake` | A planned `api` task's intake record: the plan's class, the planner's suggested workflow and the sponsor's login. Fixed at creation |
+| `spec.intake` | A planned `api` task's intake record: the plan's class, the planner's suggested workflow and the sponsor's login. On a project's task: who pressed Start (`login`), the workflow that the issue's label names (`profile`), and `stepUpShown: true`, since a step-up spends the project's amount. Fixed at creation |
 | `spec.routine` | A routine task's provenance: the routine, its generation, what fired it (`cron`, `manual`, `default_branch_red`, `runlore`) and its resolved parameters. Fixed at creation |
 | `spec.origin` | The `investigate` task whose published issue started this one, set by the issue poller from that task's `status.published` (never from issue text); never changes |
@@ -48,5 +48,5 @@ stop) can follow almost any phase.
 | `spec.predictedClass` | The merge policy (class) triage predicted. Intent, not authority: only the gate merges |
 | `spec.template` | `solo`, `pair`, `investigate` or `review`, resolved from the workflow's stages |
-| `spec.budget` | `tier`, `model`, `runTokens` (≤ 5,000,000), `taskTokens`, `runMinutes` (≤ 480), `runMicroUSD`, `taskMicroUSD`. When the run is priced, the dollar caps bind and the token caps do not; the token caps bind only an unpriced run ([budgets]({{< relref "/docs/reference/budgets.md" >}})) |
+| `spec.budget` | `tier`, `model`, `runTokens` (≤ 5,000,000), `taskTokens`, `runMinutes` (≤ 480), `runMicroUSD`, `taskMicroUSD`. When the run is priced, the dollar caps bind and the token caps do not; the token caps bind only an unpriced run ([budgets]({{< relref "/docs/reference/budgets.md" >}})). On a project's task, `taskMicroUSD` is at most what is left of the [project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}}), counted again before each run |
 | `spec.loop` | `stallSteps`, `continuations`, `judgeModel` (empty: no judge): the class's `loops` row, resolved at triage; every implementer run of the task gets it as `spec.loop`. Unset: the loop is off |
 | `spec.scopeMode` | `off`, `steering` or `scoper`: the class's `loops` row, fixed at triage. Empty: triaged before the field existed, read as `off`. An `investigate` task is always `off` |
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -108,4 +108,6 @@ cost in advance: `up to $5.10 · up to $13.60 if it steps up`. A task on the rep
 moves on by itself; one whose workflow you picked asks first. A repository's own cap
 (`workflow.budget`) beats the deeper workflow's: when it leaves less than one run, the task stops and says so.
+In a project, the task steps up while what is left of the project's amount covers the deeper workflow's cost.
+Else it stops and offers the step.
 A repository can also set step-ups to ask first, so the task stops and offers the step, or turn them off.
 
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 8: See them pass**

```bash
go test ./internal/factory/reconciler -run 'Project|LastDollars|WorkThatBegan|TheAmount|StepUp|Split|Resume|Budget|DailyCap' -count=1
go test ./api/factory/v1alpha1 ./internal/factory/intake ./internal/factory/narrate ./internal/factory/project ./internal/factory/triage ./internal/summary -run 'AProjects|DidNotStep|CountsTheAmount|Share|StatusLine|RunStatus|Waiting' -count=1
cd web && npx vitest run test/run-status.test.ts
```

- [ ] **Step 9: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal web website/content/docs
git commit -m "feat(factory): share a project's amount between its tasks"
```

## Task 7: Start, add, pause, resume and stop

Five routes of the factory, for a person who sends their own token through the broker. They write the record and nothing else. The broker's own routes and the buttons come with the second plan.

Each act that costs money carries what the person saw: a Start, its issues and its amount; an added amount, the sum that was approved before it. An old page then never spends another amount than it showed. A second press, or two people at once, adds nothing: a live Start already speaks for those issues.

**Files:**
- Create: `internal/factory/api/project_acts.go`
- Modify: `internal/factory/api/projects.go`, `internal/factory/api/server.go`, `internal/projectstart/projectstart.go`, `AGENTS.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/project-crd.md`
- Test: `internal/factory/api/project_acts_test.go` (new), `internal/factory/api/acts_test.go`, `internal/projectstart/projectstart_test.go`

**Interfaces:**
- Consumes: task 1's `Change`, `Begin`, `Next`, `Approved`, `Pause`, `Resume`, `Stop` and `Paused`
- Produces, in `internal/factory/api`:
  - `ProjectStartRoute`, `ProjectAddRoute`, `ProjectPauseRoute`, `ProjectResumeRoute`, `ProjectStopRoute`: `POST /v1/projects/{project}/start`, `/add`, `/pause`, `/resume` and `/stop`, `200` with no body
  - `type ProjectStartRequest struct{ Issues []ProjectIssue; AmountMicroUSD int64 }`, in JSON `{issues, amountMicroUSD}`; `type ProjectIssue struct{ Repository string; Issue int32 }`, in JSON `{repository, issue}`
  - `type ProjectAddRequest struct{ AmountMicroUSD, ApprovedMicroUSD int64 }`, in JSON `{amountMicroUSD, approvedMicroUSD}`. The three others take `{}`
  - `agreed(pr *factoryv1.Project, asked []factoryv1.ProjectStartIssue, microUSD int64) ([]factoryv1.ProjectStartIssue, bool)`: whether the project is still what the person saw
  - `(s *Server) mayStart(ctx context.Context, cfg *config.Config, repository, login string) (bool, error)`: PJ13's rule
- Produces, in `internal/projectstart`: `Started(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue) bool`
- Codes: `bad_start`, `bad_amount` (400); `may_not_start`, `private_code_unacknowledged` (403); `project_unknown` (404); `project_changed`, `project_paused`, `project_closed`, `project_full` (409); `meter_unpriced` (503), and those that every act of a person has today

- [ ] **Step 1: Write the failing tests**

`TestTwoPeopleStartAtOnce` writes the second Start between the read and the write of the first.

````diff
--- a/internal/factory/api/acts_test.go
+++ b/internal/factory/api/acts_test.go
@@ -161,5 +161,5 @@ func newActEnv(t *testing.T, objs ...client.Object) *actEnv {
 
 	cl := fake.NewClientBuilder().WithScheme(sch).
-		WithStatusSubresource(&factoryv1.Task{}, &roomv1.Room{}).
+		WithStatusSubresource(&factoryv1.Task{}, &roomv1.Room{}, &factoryv1.Project{}).
 		WithObjects(objs...).Build()
 	if err := ledger.StampMeter(t.Context(), cl, "agent-system", actNow, time.Hour); err != nil {
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/project_acts_test.go
@@ -0,0 +1,375 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api_test
+
+import (
+	"context"
+	"fmt"
+	"net/http"
+	"strings"
+	"testing"
+	"time"
+
+	"sigs.k8s.io/controller-runtime/pkg/client"
+	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+const dollar = 1_000_000
+
+// startEnv serves project linkOpen: of actRepo, #413 and #414 are to do, #410 is done and #411 has a task that someone
+// labelled by hand; of Smana/web, #7 is to do. "sam" may start tasks in both repositories, "ana" in Smana/web only,
+// and "reader" nowhere. "outsider" cannot read the umbrella's repository.
+func startEnv(t *testing.T) *actEnv {
+	t.Helper()
+	todo := func(repository string, issue int32, dollars int64) factoryv1.ProjectMember {
+		return factoryv1.ProjectMember{Repository: repository, Issue: issue, State: factoryv1.ProjectOpen, CeilingMicroUSD: dollars * dollar}
+	}
+	pr := linkProject(linkOpen, actRepo, 412, factoryv1.ProjectOpen)
+	done, byHand := todo(actRepo, 410, 5), todo(actRepo, 411, 5)
+	done.State, done.Work = factoryv1.ProjectClosed, factoryv1.WorkDone
+	byHand.Tasks = []factoryv1.ProjectTask{{Name: "3buqdlot"}}
+	pr.Status.Members = []factoryv1.ProjectMember{done, byHand, todo(actRepo, 413, 5), todo(linkMember, 7, 15), todo(actRepo, 414, 5)}
+
+	env := newActEnv(t, pr)
+	cfg := env.srv.Cfg.(*config.Config)
+	cfg.Projects = config.Projects{Label: "maku/project"}
+	cfg.Repositories[0].Maintainers = []string{"sam", "nowrite"}
+	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: linkMember, Maintainers: []string{"Sam", "ana", "nowrite"}})
+	env.srv.Auth = actTokens{
+		"sam":      {Kind: envelope.ActorHuman, ID: "human:1", Sub: "zsub-sam"},
+		"ana":      {Kind: envelope.ActorHuman, ID: "human:2", Sub: "zsub-ana"},
+		"reader":   {Kind: envelope.ActorHuman, ID: "human:3", Sub: "zsub-reader"},
+		"nowrite":  {Kind: envelope.ActorHuman, ID: "human:4", Sub: "zsub-nowrite"},
+		"nolink":   {Kind: envelope.ActorHuman, ID: "human:5", Sub: "zsub-nolink"},
+		"outsider": {Kind: envelope.ActorHuman, ID: "human:6", Sub: "zsub-sam"},
+		"slack":    {Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "slack"},
+	}
+	env.srv.Logins = actLogins{"zsub-sam": "sam", "zsub-ana": "ana", "zsub-reader": "reader", "zsub-nowrite": "nowrite"}
+	reads := linkAccess{}
+	for _, human := range []string{"1", "2", "3", "4", "5"} {
+		reads["human:"+human+"|"+actRepo] = true
+	}
+	env.srv.Access = reads
+	env.srv.Writers = func(_ context.Context, _, login string) (bool, error) { return login == "sam" || login == "ana", nil }
+	return env
+}
+
+// project is the served project as it is stored now.
+func (e *actEnv) project(t *testing.T) *factoryv1.Project {
+	t.Helper()
+	var pr factoryv1.Project
+	if err := e.client.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: linkOpen}, &pr); err != nil {
+		t.Fatal(err)
+	}
+	return &pr
+}
+
+// edit changes the stored project as the factory's poller would.
+func (e *actEnv) edit(t *testing.T, change func(*factoryv1.Project)) {
+	t.Helper()
+	pr := e.project(t)
+	change(pr)
+	if err := e.client.Status().Update(t.Context(), pr); err != nil {
+		t.Fatal(err)
+	}
+}
+
+// record is what the project's record says, in a line per Start.
+func record(p *factoryv1.Project) string {
+	rec := p.Status.Record
+	if rec == nil {
+		return ""
+	}
+	var out []string
+	for _, s := range rec.Starts {
+		line := fmt.Sprintf("%s $%d", s.By, s.AmountMicroUSD/dollar)
+		for _, i := range s.Issues {
+			line += fmt.Sprintf(" %s#%d", i.Repository, i.Issue)
+		}
+		if s.Stopped != nil {
+			line += " stopped by " + s.Stopped.By
+		}
+		out = append(out, line)
+	}
+	if rec.Paused != nil {
+		out = append(out, "paused by "+rec.Paused.By)
+	}
+	return strings.Join(out, "; ")
+}
+
+func (e *actEnv) press(t *testing.T, who, act, body string) (code int, answer string) {
+	t.Helper()
+	rec := postAct(t, e.srv, who, "/v1/projects/"+linkOpen+"/"+act, body)
+	return rec.Code, rec.Body.String()
+}
+
+const (
+	all     = `{"issues":[{"repository":"` + actRepo + `","issue":413},{"repository":"` + linkMember + `","issue":7},{"repository":"` + actRepo + `","issue":414}],"amountMicroUSD":25000000}`
+	webOnly = `{"issues":[{"repository":"` + linkMember + `","issue":7}],"amountMicroUSD":15000000}`
+	samsAll = "sam $25 " + actRepo + "#413 " + linkMember + "#7 " + actRepo + "#414"
+	anasWeb = "ana $15 " + linkMember + "#7"
+)
+
+// A Start records what the person saw, or nothing: who, when, which issues, how much.
+func TestStartAProject(t *testing.T) {
+	part := `{"issues":[{"repository":"` + actRepo + `","issue":413}],"amountMicroUSD":5000000}`
+	for name, tc := range map[string]struct {
+		who, body string
+		given     func(t *testing.T, e *actEnv)
+		code      int
+		refused   string
+		want      string // the record afterwards
+	}{
+		"everything they may start": {"sam", all, nil, 200, "", samsAll},
+		"in another order, and case": {"sam", `{"issues":[{"repository":"` + actRepo + `","issue":414},{"repository":"` + strings.ToUpper(linkMember) + `","issue":7},{"repository":"` +
+			strings.ToLower(actRepo) + `","issue":413}],"amountMicroUSD":25000000}`, nil, 200, "", samsAll},
+		"who may start in one repository covers that one": {"ana", webOnly, nil, 200, "", anasWeb},
+		"one repository of the two they may start in":     {"sam", webOnly, nil, 200, "", "sam $15 " + linkMember + "#7"},
+		"a repository where they may not start tasks":     {"ana", all, nil, 403, "may_not_start", ""},
+		"a repository this factory does not serve":        {"sam", `{"issues":[{"repository":"Other/x","issue":5}],"amountMicroUSD":5000000}`, nil, 403, "may_not_start", ""},
+		"who maintains it and lost their write access":    {"nowrite", all, nil, 403, "may_not_start", ""},
+		"who may start tasks nowhere":                     {"reader", all, nil, 403, "may_not_start", ""},
+		"who linked no GitHub account":                    {"nolink", all, nil, 403, "not_linked", ""},
+		"who cannot read the umbrella's repository":       {"outsider", all, nil, 404, "project_unknown", ""},
+		"no human":                      {"slack", all, nil, 403, "human_only", ""},
+		"nobody":                        {"", all, nil, 401, "unauthenticated", ""},
+		"a part of what it would cover": {"sam", part, nil, 409, "project_changed", ""},
+		"another amount":                {"sam", strings.Replace(all, "25000000", "20000000", 1), nil, 409, "project_changed", ""},
+		"an issue twice":                {"sam", strings.Replace(all, "414", "413", 1), nil, 409, "project_changed", ""},
+		"no issue":                      {"sam", `{"issues":[],"amountMicroUSD":5000000}`, nil, 400, "bad_start", ""},
+		"no amount":                     {"sam", `{"issues":[{"repository":"` + actRepo + `","issue":413}]}`, nil, 400, "bad_start", ""},
+		"an issue that is no number":    {"sam", strings.Replace(all, "414", "0", 1), nil, 400, "bad_start", ""},
+		"a repository that is no name":  {"sam", strings.Replace(all, linkMember, "web", 1), nil, 400, "bad_start", ""},
+		"a field nobody knows":          {"sam", `{"all":true}`, nil, 400, "bad_json", ""},
+		"an issue done since": {"sam", all, func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { p.Status.Members[2].Work = factoryv1.WorkDone })
+		}, 409, "project_changed", ""},
+		"an issue that costs more since": {"sam", all, func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { p.Status.Members[2].CeilingMicroUSD = 15 * dollar })
+		}, 409, "project_changed", ""},
+		"a paused project": {"sam", all, func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) })
+		}, 409, "project_paused", "paused by ana"},
+		"a closed project": {"sam", all, func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { p.Status.State = factoryv1.ProjectClosed })
+		}, 409, "project_closed", ""},
+		"private code nobody agreed to send to a model": {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.PrivateRefused = func(r string) bool { return r == linkMember } }, 403, "private_code_unacknowledged", ""},
+		"a factory that knows no price":                 {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Meter.Prices = nil }, 503, "meter_unpriced", ""},
+		"a factory that follows no project":             {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Projects.Label = "" }, 404, "404 page not found", ""},
+		"another factory's repository":                  {"sam", all, func(_ *testing.T, e *actEnv) { e.srv.Owned = func(r string) bool { return r == actRepo } }, 403, "may_not_start", ""},
+		"their access cannot be read": {"sam", all, func(_ *testing.T, e *actEnv) {
+			e.srv.Writers = func(context.Context, string, string) (bool, error) { return false, context.DeadlineExceeded }
+		}, 503, "access_unverified", ""},
+		"an amount is all it has, and nobody pressed Start": {"ana", webOnly, func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { projectstart.Begin(p, "sam", actNow, nil, dollar) })
+		}, 200, "", "sam $1; " + anasWeb},
+	} {
+		t.Run(name, func(t *testing.T) {
+			e := startEnv(t)
+			if tc.given != nil {
+				tc.given(t, e)
+			}
+			code, answer := e.press(t, tc.who, "start", tc.body)
+			if code != tc.code || !strings.Contains(answer, tc.refused) || (code == http.StatusOK) != (answer == "") {
+				t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
+			}
+			if got := record(e.project(t)); got != tc.want {
+				t.Fatalf("the record is %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
+
+// Pressing again changes nothing while the first Start speaks for the issues. One whose task ended with its work not
+// done needs a Start of its own.
+func TestStartIsPressedAgain(t *testing.T) {
+	e := startEnv(t)
+	for range 2 {
+		if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
+			t.Fatalf("%d %s", code, answer)
+		}
+	}
+	if code, answer := e.press(t, "ana", "start", webOnly); code != http.StatusOK {
+		t.Fatalf("ana, for what sam started: %d %s", code, answer)
+	}
+	if got := record(e.project(t)); got != samsAll {
+		t.Fatalf("the record is %q", got)
+	}
+	e.edit(t, func(p *factoryv1.Project) {
+		p.Status.Members[3].Tasks = []factoryv1.ProjectTask{{Name: "aaaaaaa2", Ended: true, Start: &p.Status.Record.Starts[0].At}}
+	})
+	if code, answer := e.press(t, "sam", "start", all); code != http.StatusConflict || !strings.Contains(answer, "project_changed") {
+		t.Fatalf("the list of before, once one task ended: %d %s", code, answer)
+	}
+	if code, answer := e.press(t, "ana", "start", webOnly); code != http.StatusOK {
+		t.Fatalf("%d %s", code, answer)
+	}
+	if got := record(e.project(t)); got != samsAll+"; "+anasWeb {
+		t.Fatalf("the record is %q", got)
+	}
+}
+
+// meanwhile makes the API's next write of the project meet someone else's.
+func (e *actEnv) meanwhile(t *testing.T, change func(*factoryv1.Project)) {
+	t.Helper()
+	wrote := false
+	e.srv.Rooms = interceptor.NewClient(e.client.(client.WithWatch), interceptor.Funcs{
+		SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
+			if !wrote {
+				wrote = true
+				e.edit(t, change)
+			}
+			return c.SubResource(sub).Update(ctx, obj, opts...)
+		}})
+}
+
+// Two people press at once. Each Start is judged on what the other one left.
+func TestTwoPeopleStartAtOnce(t *testing.T) {
+	by := func(who string, micro int64, issues ...factoryv1.ProjectStartIssue) func(*factoryv1.Project) {
+		return func(p *factoryv1.Project) { projectstart.Begin(p, who, actNow, issues, micro) }
+	}
+	web, auth := factoryv1.ProjectStartIssue{Repository: linkMember, Issue: 7}, factoryv1.ProjectStartIssue{Repository: actRepo, Issue: 413}
+	for name, tc := range map[string]struct {
+		other   func(*factoryv1.Project)
+		who     string
+		body    string
+		code    int
+		refused string
+		want    string
+	}{
+		"the same issues":             {by("sam", 15*dollar, web), "ana", webOnly, 200, "", "sam $15 " + linkMember + "#7"},
+		"other issues":                {by("sam", 5*dollar, auth), "ana", webOnly, 200, "", "sam $5 " + actRepo + "#413; " + anasWeb},
+		"a part of them":              {by("ana", 15*dollar, web), "sam", all, 409, "project_changed", anasWeb},
+		"the other one paused it":     {func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) }, "sam", all, 409, "project_paused", "paused by ana"},
+		"the poller wrote its mirror": {func(p *factoryv1.Project) { p.Status.Title = "Sign in with a passkey" }, "sam", all, 200, "", samsAll},
+	} {
+		t.Run(name, func(t *testing.T) {
+			e := startEnv(t)
+			e.meanwhile(t, tc.other)
+			code, answer := e.press(t, tc.who, "start", tc.body)
+			if code != tc.code || !strings.Contains(answer, tc.refused) {
+				t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
+			}
+			if got := record(e.project(t)); got != tc.want {
+				t.Fatalf("the record is %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
+
+// An amount goes on top of the amount that the person saw approved, once.
+func TestAddToAProject(t *testing.T) {
+	add := func(amount, approved int64) string {
+		return fmt.Sprintf(`{"amountMicroUSD":%d,"approvedMicroUSD":%d}`, amount*dollar, approved*dollar)
+	}
+	for name, tc := range map[string]struct {
+		who, body string
+		given     func(*factoryv1.Project)
+		code      int
+		refused   string
+		want      string
+	}{
+		"on top of what they saw":                   {"sam", add(10, 25), nil, 200, "", samsAll + "; sam $10"},
+		"on top of another amount":                  {"sam", add(10, 20), nil, 409, "project_changed", samsAll},
+		"what somebody else just added":             {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Begin(p, "ana", actNow, nil, 10*dollar) }, 200, "", samsAll + "; ana $10"},
+		"once the project was stopped":              {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Stop(p, "ana", actNow) }, 409, "project_changed", samsAll + " stopped by ana"},
+		"to a stopped project, as it is":            {"sam", add(10, 0), func(p *factoryv1.Project) { projectstart.Stop(p, "ana", actNow) }, 409, "project_changed", samsAll + " stopped by ana"},
+		"to a paused one":                           {"sam", add(10, 25), func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) }, 200, "", samsAll + "; sam $10; paused by ana"},
+		"who may not start tasks at the umbrella's": {"ana", add(10, 25), nil, 403, "may_not_start", samsAll},
+		"nothing":                  {"sam", add(0, 25), nil, 400, "bad_amount", samsAll},
+		"less than nothing":        {"sam", add(-10, 25), nil, 400, "bad_amount", samsAll},
+		"more than a typo's worth": {"sam", add(1_000_001, 25), nil, 400, "bad_amount", samsAll},
+	} {
+		t.Run(name, func(t *testing.T) {
+			e := startEnv(t)
+			if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
+				t.Fatalf("%d %s", code, answer)
+			}
+			if tc.given != nil {
+				e.edit(t, tc.given)
+			}
+			for range 2 { // pressed twice
+				code, answer := e.press(t, tc.who, "add", tc.body)
+				if code != tc.code || !strings.Contains(answer, tc.refused) || (code == http.StatusOK) != (answer == "") {
+					t.Fatalf("%d %q, want %d %q", code, answer, tc.code, tc.refused)
+				}
+				if got := record(e.project(t)); got != tc.want {
+					t.Fatalf("the record is %q, want %q", got, tc.want)
+				}
+			}
+		})
+	}
+}
+
+// A project keeps a hundred Starts and added amounts, and says so when it is full.
+func TestAProjectIsFull(t *testing.T) {
+	e := startEnv(t)
+	e.edit(t, func(p *factoryv1.Project) {
+		for range projectstart.MaxStarts {
+			projectstart.Begin(p, "sam", actNow, nil, dollar)
+		}
+	})
+	for act, body := range map[string]string{"start": all, "add": `{"amountMicroUSD":1000000,"approvedMicroUSD":100000000}`} {
+		if code, answer := e.press(t, "sam", act, body); code != http.StatusConflict || !strings.Contains(answer, "project_full") {
+			t.Errorf("%s: %d %s", act, code, answer)
+		}
+	}
+}
+
+// Anyone who may start tasks in the umbrella's repository pauses, resumes and stops the project. Each act is done once,
+// however often it is pressed.
+func TestPauseResumeAndStop(t *testing.T) {
+	e := startEnv(t)
+	for _, act := range []string{"resume", "stop"} {
+		if code, _ := e.press(t, "sam", act, "{}"); code != http.StatusOK || e.project(t).Status.Record != nil {
+			t.Fatalf("%s before any Start: %d, record %+v", act, code, e.project(t).Status.Record)
+		}
+	}
+	if code, answer := e.press(t, "sam", "start", all); code != http.StatusOK {
+		t.Fatalf("%d %s", code, answer)
+	}
+	for _, step := range []struct {
+		who, act string
+		code     int
+		refused  string
+		want     string
+	}{
+		{"ana", "pause", 403, "may_not_start", samsAll}, // she starts tasks in Smana/web only
+		{"sam", "pause", 200, "", samsAll + "; paused by sam"},
+		{"sam", "pause", 200, "", samsAll + "; paused by sam"},
+		{"ana", "resume", 403, "may_not_start", samsAll + "; paused by sam"},
+		{"sam", "resume", 200, "", samsAll},
+		{"sam", "resume", 200, "", samsAll},
+		{"ana", "stop", 403, "may_not_start", samsAll},
+		{"sam", "stop", 200, "", samsAll + " stopped by sam"},
+		{"sam", "stop", 200, "", samsAll + " stopped by sam"},
+	} {
+		code, answer := e.press(t, step.who, step.act, "{}")
+		if code != step.code || !strings.Contains(answer, step.refused) || (code == http.StatusOK) != (answer == "") {
+			t.Fatalf("%s %s: %d %q", step.who, step.act, code, answer)
+		}
+		if got := record(e.project(t)); got != step.want {
+			t.Fatalf("%s %s: the record is %q, want %q", step.who, step.act, got, step.want)
+		}
+	}
+	if at := e.project(t).Status.Record.Starts[0].Stopped.At; !at.Time.Equal(actNow.Truncate(time.Second)) {
+		t.Fatalf("stopped at %s", at)
+	}
+}
+
+// The five answers of a project that the person may not see are those of one that does not exist.
+func TestAProjectActDoesNotTellAProjectExists(t *testing.T) {
+	e := startEnv(t)
+	for act, body := range map[string]string{"start": all, "add": `{"amountMicroUSD":1000000,"approvedMicroUSD":0}`, "pause": "{}", "resume": "{}", "stop": "{}"} {
+		unknown := postAct(t, e.srv, "outsider", "/v1/projects/aaaaaaaa/"+act, body)
+		hidden := postAct(t, e.srv, "outsider", "/v1/projects/"+linkOpen+"/"+act, body)
+		if unknown.Code != http.StatusNotFound || unknown.Code != hidden.Code || unknown.Body.String() != hidden.Body.String() {
+			t.Errorf("%s: unknown %d %q, hidden %d %q", act, unknown.Code, unknown.Body, hidden.Code, hidden.Body)
+		}
+	}
+}
--- a/internal/projectstart/projectstart_test.go
+++ b/internal/projectstart/projectstart_test.go
@@ -141,4 +141,31 @@ func TestCovering(t *testing.T) {
 }
 
+// A Start pressed twice adds nothing the second time.
+func TestStarted(t *testing.T) {
+	p := seen(member(1), member(2), member(3))
+	Resume(p)
+	Stop(p, "sam", t0)
+	if p.Status.Record != nil || Started(p, issues(1)) {
+		t.Fatalf("a project nobody started: record %+v", p.Status.Record)
+	}
+	start := Begin(p, "sam", t0, issues(1, 2, 9), 15*usd)
+	check := func(when string, want bool, ns ...int32) {
+		t.Helper()
+		if got := Started(p, issues(ns...)); got != want {
+			t.Errorf("%s, %v started = %t", when, ns, got)
+		}
+	}
+	check("after a Start", true, 1, 2)
+	check("after a Start", true, 2)
+	check("after a Start", true, 9) // the umbrella does not list it
+	check("after a Start", false, 1, 3)
+	p.Status.Members[0].Tasks = []v1alpha1.ProjectTask{{Name: "aaaaaaaa", Ended: true, Start: &start.At}}
+	check("once the task on #1 ended, its work not done", false, 1, 2)
+	check("once the task on #1 ended, its work not done", true, 2)
+	Stop(p, "ana", t0.Add(time.Minute))
+	check("once stopped", false, 2)
+	check("once stopped", false, 9)
+}
+
 // What the next Start covers: an issue with work left that nobody works on. Issue 1 is the one asked about.
 func TestStartable(t *testing.T) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectstart ./internal/factory/api -run 'Started|Project|StartAtOnce|PressedAgain|Pause' -count=1
```

Expected: one build fails with `undefined: Started`. In the other package every act answers `404 page not found`.

- [ ] **Step 3: Write the acts**

A Start is compared within the repositories it names, and nowhere else. The broker and the factory each ask GitHub who may start tasks where, and each keeps the answer for a while. A repository that the page left out must not refuse the Start of the others.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/project_acts.go
@@ -0,0 +1,252 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"net/http"
+	"slices"
+	"strings"
+	"time"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/project"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// The acts on a project that runs, which the broker sends with the person's own token. They write the record in the
+// Project's status and nothing on GitHub: the project poller, on the leader, puts the labels on and comments. What
+// costs money comes with what the person saw, so an old page never spends another amount than it showed, and a second
+// press changes nothing. Each is a 404 while projects.label is unset, and answers 200 with no body.
+const (
+	ProjectStartRoute  = "POST /v1/projects/{project}/start"
+	ProjectAddRoute    = "POST /v1/projects/{project}/add"
+	ProjectPauseRoute  = "POST /v1/projects/{project}/pause"
+	ProjectResumeRoute = "POST /v1/projects/{project}/resume"
+	ProjectStopRoute   = "POST /v1/projects/{project}/stop"
+)
+
+// ProjectStartRequest is a Start as the person saw it: its issues, and the most they may spend together.
+type ProjectStartRequest struct {
+	Issues         []ProjectIssue `json:"issues"`
+	AmountMicroUSD int64          `json:"amountMicroUSD"`
+}
+
+// ProjectIssue is one issue of a project.
+type ProjectIssue struct {
+	Repository string `json:"repository"`
+	Issue      int32  `json:"issue"`
+}
+
+// ProjectAddRequest adds to a project's amount, on top of the amount the person saw approved.
+type ProjectAddRequest struct {
+	AmountMicroUSD   int64 `json:"amountMicroUSD"`
+	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
+}
+
+// refusal is an act's answer when it is not done.
+type refusal struct {
+	code   int
+	reason string
+}
+
+func (r refusal) Error() string { return r.reason }
+
+var (
+	errMayNotStart    = refusal{http.StatusForbidden, "may_not_start"}
+	errProjectChanged = refusal{http.StatusConflict, "project_changed"} // the page is older than the project
+	errProjectFull    = refusal{http.StatusConflict, "project_full"}
+)
+
+// startProject records one Start: who, when, which issues and how much.
+func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
+	var in ProjectStartRequest
+	p, ok := s.humanAct(w, r, &in)
+	if !ok {
+		return
+	}
+	asked, repositories := in.asked()
+	if len(asked) == 0 || in.AmountMicroUSD <= 0 {
+		refuse(w, http.StatusBadRequest, "bad_start")
+		return
+	}
+	s.actOnProject(w, r, p, "start", repositories, func(pr *factoryv1.Project, by string) error {
+		if projectstart.Started(pr, asked) {
+			return nil
+		}
+		next, ok := agreed(pr, asked, in.AmountMicroUSD)
+		switch {
+		case pr.Status.State == factoryv1.ProjectClosed:
+			return refusal{http.StatusConflict, "project_closed"}
+		case projectstart.Paused(pr):
+			return refusal{http.StatusConflict, "project_paused"}
+		case slices.ContainsFunc(repositories, s.privateRefused): // v4 D3
+			return refusal{http.StatusForbidden, "private_code_unacknowledged"}
+		case len(s.Cfg.Current().Meter.Prices) == 0:
+			return refusal{http.StatusServiceUnavailable, "meter_unpriced"} // an amount could not be counted
+		case !ok:
+			return errProjectChanged
+		case full(pr):
+			return errProjectFull
+		}
+		projectstart.Begin(pr, by, s.nowTime(), next, in.AmountMicroUSD)
+		return nil
+	})
+}
+
+// asked is the issues a Start names, none when one of them is no issue of a page, and their repositories, each once.
+func (in ProjectStartRequest) asked() (issues []factoryv1.ProjectStartIssue, repositories []string) {
+	for _, i := range in.Issues {
+		if !projectRepository.MatchString(i.Repository) || i.Issue <= 0 {
+			return nil, nil
+		}
+		issues = append(issues, factoryv1.ProjectStartIssue{Repository: i.Repository, Issue: i.Issue})
+		if !among(repositories, i.Repository) {
+			repositories = append(repositories, i.Repository)
+		}
+	}
+	return issues, repositories
+}
+
+// among reports whether repositories has one of this name, as GitHub compares them.
+func among(repositories []string, name string) bool {
+	return slices.ContainsFunc(repositories, func(r string) bool { return strings.EqualFold(r, name) })
+}
+
+// agreed is what a Start of pr covers now in the repositories of asked, in the project's order, and whether that is
+// still what the person saw: the same issues, for the same amount.
+func agreed(pr *factoryv1.Project, asked []factoryv1.ProjectStartIssue, microUSD int64) ([]factoryv1.ProjectStartIssue, bool) {
+	var repositories, saw, now []string
+	for _, i := range asked {
+		repositories, saw = append(repositories, i.Repository), append(saw, issueKey(i))
+	}
+	next, most, _ := projectstart.Next(pr, func(repository string) bool { return among(repositories, repository) })
+	for _, i := range next {
+		now = append(now, issueKey(i))
+	}
+	slices.Sort(saw)
+	slices.Sort(now)
+	return next, most == microUSD && slices.Equal(saw, now)
+}
+
+func issueKey(i factoryv1.ProjectStartIssue) string {
+	return fmt.Sprintf("%s#%d", strings.ToLower(i.Repository), i.Issue)
+}
+
+// addToProject adds to the amount of a project that runs.
+func (s *Server) addToProject(w http.ResponseWriter, r *http.Request) {
+	var in ProjectAddRequest
+	p, ok := s.humanAct(w, r, &in)
+	if !ok {
+		return
+	}
+	if in.AmountMicroUSD <= 0 || in.AmountMicroUSD > envelope.MaxMicroUSD || in.ApprovedMicroUSD < 0 {
+		refuse(w, http.StatusBadRequest, "bad_amount")
+		return
+	}
+	s.actOnProject(w, r, p, "add", nil, func(pr *factoryv1.Project, by string) error {
+		switch approved := projectstart.Approved(pr.Status.Record); {
+		case pr.Status.State == factoryv1.ProjectClosed:
+			return errProjectChanged
+		case approved == in.ApprovedMicroUSD+in.AmountMicroUSD:
+			return nil
+		case approved != in.ApprovedMicroUSD || approved == 0: // a stopped project needs a Start, not money
+			return errProjectChanged
+		case full(pr):
+			return errProjectFull
+		}
+		projectstart.Begin(pr, by, s.nowTime(), nil, in.AmountMicroUSD)
+		return nil
+	})
+}
+
+// controlProject is an act that needs no more than who asks: pause, resume and stop.
+func (s *Server) controlProject(act string, change func(pr *factoryv1.Project, by string, now time.Time)) http.HandlerFunc {
+	return func(w http.ResponseWriter, r *http.Request) {
+		p, ok := s.humanAct(w, r, &struct{}{})
+		if !ok {
+			return
+		}
+		s.actOnProject(w, r, p, act, nil, func(pr *factoryv1.Project, by string) error {
+			change(pr, by, s.nowTime())
+			return nil
+		})
+	}
+}
+
+// full reports whether pr's record has no room for another Start or added amount.
+func full(pr *factoryv1.Project) bool {
+	return pr.Status.Record != nil && len(pr.Status.Record.Starts) >= projectstart.MaxStarts
+}
+
+// humanAct is the person who sends an act with their own token, its body read into in.
+func (s *Server) humanAct(w http.ResponseWriter, r *http.Request, in any) (authn.Principal, bool) {
+	p, ok := s.caller(w, r)
+	if !ok {
+		return p, false
+	}
+	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
+		refuse(w, http.StatusForbidden, "human_only")
+		return p, false
+	}
+	return p, decodeStrict(w, r, in)
+}
+
+// actOnProject applies change to the project of the request, for a person who may read its umbrella and start tasks in
+// each of repositories, the umbrella's when it names none. change sees the Project as it is stored, once more when
+// someone else wrote it meanwhile, and a refusal it returns is the answer.
+func (s *Server) actOnProject(w http.ResponseWriter, r *http.Request, p authn.Principal, act string, repositories []string,
+	change func(pr *factoryv1.Project, by string) error) {
+	ctx := r.Context()
+	pr, ok := s.visibleProject(ctx, w, p, r.PathValue("project"))
+	if !ok {
+		return
+	}
+	login, code, reason := s.linkedLogin(ctx, p, pr.Spec.Repository)
+	if reason != "" {
+		refuse(w, code, reason)
+		return
+	}
+	if len(repositories) == 0 {
+		repositories = []string{pr.Spec.Repository}
+	}
+	for _, repository := range repositories {
+		may, err := s.mayStart(ctx, s.Cfg.Current(), repository, login)
+		if err != nil {
+			s.failAct(ctx, w, p.ID, "access_unverified", err)
+			return
+		}
+		if !may {
+			refuse(w, errMayNotStart.code, errMayNotStart.reason)
+			return
+		}
+	}
+	err := project.Change(ctx, s.Rooms, pr, func(pr *factoryv1.Project) error { return change(pr, login) })
+	var no refusal
+	switch {
+	case errors.As(err, &no):
+		refuse(w, no.code, no.reason)
+	case err != nil:
+		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
+	default:
+		s.log().InfoContext(ctx, "project act", "project", pr.Name, "act", act, "principal", p.ID)
+		w.WriteHeader(http.StatusOK)
+	}
+}
+
+// mayStart is whether login may start tasks in repository (PJ13): one this factory serves and owns, whose rule lets
+// them, and that GitHub lets them write. The broker asserts nothing, so it is asked here again.
+func (s *Server) mayStart(ctx context.Context, cfg *config.Config, repository, login string) (bool, error) {
+	rc := cfg.RepositoryFor(repository)
+	if rc == nil || s.Owned == nil || !s.Owned(rc.Name) || !rc.MayStart(login, cfg.Budgets) {
+		return false, nil
+	}
+	writes, err := s.actLoginWrites(ctx, rc.Name, login)
+	if err != nil {
+		return false, fmt.Errorf("read who may write %s: %w", rc.Name, err)
+	}
+	return writes, nil
+}
--- a/internal/factory/api/projects.go
+++ b/internal/factory/api/projects.go
@@ -14,4 +14,5 @@ import (
 
 	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/projectwire"
@@ -67,14 +68,7 @@ var projectRepository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
 func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	p, ok := s.caller(w, r)
-	if !ok {
-		return
-	}
-	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
-		refuse(w, http.StatusForbidden, "human_only")
-		return
-	}
 	var in ProjectMemberRequest
-	if !decodeStrict(w, r, &in) {
+	p, ok := s.humanAct(w, r, &in)
+	if !ok {
 		return
 	}
@@ -86,17 +80,6 @@ func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
 	}
 	ctx := r.Context()
-	var project factoryv1.Project
-	err := s.Rooms.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &project)
-	switch {
-	case apierrors.IsNotFound(err):
-		refuse(w, http.StatusNotFound, reasonProjectUnknown)
-		return
-	case err != nil:
-		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
-		return
-	}
-	// Before anything about the project is told. A check that could not run hides it too.
-	if reads, err := s.reads(ctx, p, project.Spec.Repository); err != nil || !reads {
-		refuse(w, http.StatusNotFound, reasonProjectUnknown)
+	project, ok := s.visibleProject(ctx, w, p, id)
+	if !ok {
 		return
 	}
@@ -167,2 +150,21 @@ func (s *Server) linkProjectMember(w http.ResponseWriter, r *http.Request) {
 	reply(w, http.StatusOK, ProjectMemberResult{Result: ProjectMemberLinked})
 }
+
+// visibleProject is the project id, read live, for someone who may read its umbrella's repository. Anyone else gets
+// the answer of a project that does not exist, before anything about it is told; a check that could not run hides it
+// too.
+func (s *Server) visibleProject(ctx context.Context, w http.ResponseWriter, p authn.Principal, id string) (*factoryv1.Project, bool) {
+	var pr factoryv1.Project
+	switch err := s.Rooms.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: id}, &pr); {
+	case apierrors.IsNotFound(err):
+	case err != nil:
+		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
+		return nil, false
+	default:
+		if reads, err := s.reads(ctx, p, pr.Spec.Repository); err == nil && reads {
+			return &pr, true
+		}
+	}
+	refuse(w, http.StatusNotFound, reasonProjectUnknown)
+	return nil, false
+}
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -41,4 +41,5 @@ import (
 	"github.com/Smana/maku/internal/harness"
 	"github.com/Smana/maku/internal/policy"
+	"github.com/Smana/maku/internal/projectstart"
 	"github.com/Smana/maku/internal/tlsreload"
 )
@@ -297,5 +298,11 @@ func (s *Server) Handler() http.Handler {
 	// Projects, phase 3: a 404 while projects.label is unset, evaluated per request, so a label
 	// turned off refuses at once even though its Project objects are still in the cluster.
-	mux.HandleFunc(ProjectMemberRoute, gate(func(c *config.Config) bool { return c.Projects.Enabled() }, s.linkProjectMember))
+	projectsOn := func(c *config.Config) bool { return c.Projects.Enabled() }
+	mux.HandleFunc(ProjectMemberRoute, gate(projectsOn, s.linkProjectMember))
+	mux.HandleFunc(ProjectStartRoute, gate(projectsOn, s.startProject))
+	mux.HandleFunc(ProjectAddRoute, gate(projectsOn, s.addToProject))
+	mux.HandleFunc(ProjectPauseRoute, gate(projectsOn, s.controlProject("pause", projectstart.Pause)))
+	mux.HandleFunc(ProjectResumeRoute, gate(projectsOn, s.controlProject("resume", func(pr *factoryv1.Project, _ string, _ time.Time) { projectstart.Resume(pr) })))
+	mux.HandleFunc(ProjectStopRoute, gate(projectsOn, s.controlProject("stop", projectstart.Stop)))
 	mux.HandleFunc(ApproveRoute, s.approveTask)
 	// RA11, D4: a 404 until an internal principal may send verdicts.
--- a/internal/projectstart/projectstart.go
+++ b/internal/projectstart/projectstart.go
@@ -49,9 +49,16 @@ func Pause(p *v1alpha1.Project, by string, now time.Time) {
 
 // Resume ends a pause.
-func Resume(p *v1alpha1.Project) { recordOf(p).Paused = nil }
+func Resume(p *v1alpha1.Project) {
+	if rec := p.Status.Record; rec != nil {
+		rec.Paused = nil
+	}
+}
 
 // Stop ends every Start of p: an issue that has not started needs another one. Running work goes on.
 func Stop(p *v1alpha1.Project, by string, now time.Time) {
-	rec := recordOf(p)
+	rec := p.Status.Record
+	if rec == nil {
+		return
+	}
 	for i := range rec.Starts {
 		if rec.Starts[i].Stopped == nil {
@@ -145,4 +152,19 @@ func speaks(p *v1alpha1.Project, m *v1alpha1.ProjectMember) *v1alpha1.ProjectSta
 }
 
+// Started reports whether p's Starts speak for every one of issues already, so that one more would only add money.
+// The Start that names an issue speaks for it too when the umbrella does not list it: it was taken out since, or no
+// pass has read it yet.
+func Started(p *v1alpha1.Project, issues []v1alpha1.ProjectStartIssue) bool {
+	return !slices.ContainsFunc(issues, func(is v1alpha1.ProjectStartIssue) bool {
+		i := slices.IndexFunc(p.Status.Members, func(m v1alpha1.ProjectMember) bool {
+			return m.Issue == is.Issue && strings.EqualFold(m.Repository, is.Repository)
+		})
+		if i < 0 {
+			return Covering(p.Status.Record, is.Repository, is.Issue) == nil
+		}
+		return speaks(p, &p.Status.Members[i]) == nil
+	})
+}
+
 // Due are the issues of p whose start label is still to be put on, in the project's order: a Start covers them and has
 // begun no task on them, they have work left, and nobody works on them.
````

- [ ] **Step 4: Say it in the reference**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -245,5 +245,5 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Out | `internal/factory/applier` | hardening H2's safe-output applier: checks each `output_requested` and applies it as the publisher (the agents App, its token from `PublisherTokens`, the minter's) or the factory App, answered exactly once; not started until `enforceOutputs` exists |
 | Ops | `internal/factory/meter`, `internal/factory/fmetrics`, `internal/factory/tracing` | the run meter; the §7 metrics; one root span per task |
-| API | `internal/factory/api` | the run-request API, `POST /v1/runs` (the chart's `api` port, `:8082`; TLS 1.3 with `api.tls`) |
+| API | `internal/factory/api` | the run-request API, `POST /v1/runs` (the chart's `api` port, `:8082`; TLS 1.3 with `api.tls`), and what a person does with a task or with a project that runs: a Start is recorded here (`project_acts.go`), and nowhere else |
 
 ## Seams
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1933,4 +1933,33 @@ never takes a person's own token. A task whose issue is deleted on GitHub (`404`
 probe at most every 5 minutes) ends on its own, reason `issue_deleted`.
 
+### `POST /v1/projects/{project}/start`, `/add`, `/pause`, `/resume` and `/stop` {#post-v1projectsprojectstart}
+
+What a person does with a [project]({{< relref "/docs/concepts/projects.md" >}}) that runs. Served on the same port while
+`projects.label` is set (otherwise `404`), for a person's own token only (`403 human_only`). Each writes the
+[project's record]({{< relref "/docs/reference/project-crd.md#the-record" >}}) and answers `200` with no body. The factory's
+next pass over the project puts the labels and the comment on GitHub.
+
+| Route | Body | What it does | Who may |
+|---|---|---|---|
+| `/start` | `{issues: [{repository, issue}], amountMicroUSD}`: what the person saw | Records one Start of these issues, for this amount | Who may start tasks in every repository it names |
+| `/add` | `{amountMicroUSD, approvedMicroUSD}`: how much more, and the amount the person saw approved | Adds to the amount of a project that has a Start | Who may start tasks in the umbrella's repository |
+| `/pause`, `/resume` | `{}` | Holds back whatever has not started, until it is resumed. Running tasks go on | The same |
+| `/stop` | `{}` | Ends every Start. What was left of the amount is gone, and an issue that has not started needs another Start. Running tasks go on | The same |
+
+Who may start tasks in a repository is its `access.start`, with write on GitHub, checked for the person's linked login.
+
+Pressing twice changes nothing. `/start` adds nothing while an earlier Start, whoever pressed it, still speaks for every
+issue it names; one whose task ended with its work not done needs another Start. `/add` adds nothing when the amount
+approved is already the sum of its two numbers. When the project is no longer what the person saw (other issues are left
+to start in the repositories named, or for another amount), nothing is recorded and the answer is `409 project_changed`.
+
+| | |
+|---|---|
+| `400` | `bad_json`; `bad_start` (no issue, no amount, or a name or number that is none); `bad_amount` (not above 0, or above $1,000,000) |
+| `401`, `403` | `unauthenticated`; `human_only`, `not_linked`, `may_not_start`, `private_code_unacknowledged` (a Start only) |
+| `404` | `project_unknown`: there is none, or the person may not read its umbrella's repository |
+| `409` | `project_changed`; `project_paused`, `project_closed` (a Start of a paused project, or of one whose umbrella issue is closed); `project_full` (100 Starts and added amounts) |
+| `503` | `kill_switch`, `meter_unpriced` (without `meter.prices` a Start's amount cannot be counted), `link_unverified`, `access_unverified`, `projects_unavailable` |
+
 ### `POST /v1/tasks/{task}/verification`
 
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -9,5 +9,5 @@ diataxis: reference
 one `Project` for each open issue that carries `projects.label`
 ([the config file]({{< relref "/docs/reference/config.md" >}})) in a repository it serves and owns,
-refreshes it every `poll.projects`, and deletes it. Nobody else writes it. Source:
+refreshes it every `poll.projects`, and deletes it. Nothing but the factory writes it. Source:
 `api/factory/v1alpha1/project_types.go`.
 
@@ -105,5 +105,6 @@ Fixed at creation: another issue is another `Project`.
 ### The record
 
-Only the record proves that an issue was started: a label, a comment or an issue's text never does.
+What people decided, written by [the factory's API]({{< relref "/docs/reference/api.md#post-v1projectsprojectstart" >}}). Only the
+record proves that an issue was started: a label, a comment or an issue's text never does.
 
 | Field | Meaning |
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 5: See them pass**

```bash
go test ./internal/projectstart ./internal/factory/api -run 'Started|Project|StartAtOnce|PressedAgain|Pause' -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/api internal/projectstart AGENTS.md website/content/docs/reference
git commit -m "feat(factory): start, pause and stop a project"
```

## Task 8: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat(factory): run a started project within its amount`

Description:

> A project's page says in which order its issues come. Someone still has to label each one at the right time.
>
> With this, the factory can run a project that was started once. It keeps the record of the Start: who, when, which issues and how much. It puts the start label on each of them. An issue runs when everything that blocks it is done, in its own repository and under that repository's rules, until all are done or the amount is used up.
>
> **Nobody can press anything yet.** This is the factory's side, with five routes: start, add, pause, resume and stop. The next pull request adds the buttons, the amount on the page, `maku project` and the coding agent's tool. Until then nothing starts by itself.
>
> - A pause holds back what has not started. Running work goes on. Closing the umbrella issue does the same.
> - When the amount is used up, running work finishes and nothing new starts, until someone adds more or stops the project.
> - An issue added after the Start needs its own Start.
> - Past the daily limit, a project's issues wait for the next day. Any other task is still refused.
> - When someone who may not start tasks edits an issue after the Start, a maintainer reads it before it runs.
> - A Start covers only repositories where the person may start tasks.
> - A project never changes how a repository merges.
> - The record of a Start is in the `Project` object. After a rebuild of the cluster it is gone, and the project needs one new Start: the labels left on GitHub start nothing.
> - A factory without `meter.prices`, such as the demo, refuses a Start, because it could not count the amount.
> - One thing shows today: the project page also sees when a blocker in another repository was reverted with GitHub's button.
> - Upgrade the CRDs first, then the broker, then the factory.

- [ ] **Step 3: Look at it once it runs**

Where `projects.label` is set, each of the five routes answers `401` without a token, and nothing starts by itself: no label and no comment appear. The trial on a real project is in the second plan.

## Where the later phases plug in

| Phase | Where |
|---|---|
| 2, on the page (the second plan) | The broker sends the five acts with the person's token. `projectstart` has the rest: `Next` for what a Start would cover and cost, `Why` for each issue, `Approved` and `Left` for the amount, `Short` for when to ask for more |
| 3: releases, the handover | The project poller has the `dependency.Issue` of each blocker in another repository in hand (`across`), with its merge commit and time: it asks for the release there, and writes it beside `ProjectBlocker.Work`. The gate takes its condition in `comesAfter`, and nothing else in `awaitStart` changes. A new word for the wait goes in the enum of `WaitsFor.Why`, in `internal/envelope/payloads.go`, `internal/summary/waiting.go` and `web/src/run-status.ts`, with a case in `internal/summary/runstatus_cases.json`. `blockers` says what a task came after, for the handover in its first brief |
| 4: one handoff for several repositories | Once the issues and links exist, the handoff records its Start with `projectstart.Begin`, inside `project.Change`. Its project may be one that no pass has read yet, so "is this what the person saw" needs an answer of its own beside `agreed`. `mayStart` is the rule on who may start where |

## Deviations and choices

**What the spec left open**

- A task that someone started by hand keeps running. It is not in the record and spends nothing of the amount. Maku's own review and fix tasks, which the factory starts for other reasons, are outside it too.
- A Start covers the open issues with work left. It leaves out an issue that has sub-issues, since they carry its work, and one that is a project of its own.
- An issue whose task ended with its work not done needs another Start, like an issue added later.
- A Start has no limit of 20 issues (PJ11): that one is for the handoff of phase 4. A project made by hand has 100 issues at most.
- **Stop here** ends every Start. A task that waits ends with it (`project_stopped`), and one that runs keeps the cap it has. The next Start opens a new amount.
- A project that is paused refuses a Start: resume it first. It takes an added amount.
- An issue taken out of the umbrella after its Start still runs, because the record names it. It no longer waits for its links: Maku reads those of a project's issues only.
- When the factory can't read the project on GitHub, nothing new of it starts until it can. The rooms do not say so, since it lasts a minute as a rule.
- **Start anyway** is a maintainer's, as for every waiting task.
- Taking the project label off the umbrella issue deletes the `Project`, as today, and the record with it. The tasks that wait then end. So they do when projects are turned off in the config.

**The amount**

- A task holds its full cap from the moment it may run until it ends, also while its pull request waits for a review. One that waits or asks holds what it cost so far.
- A task says that the amount is used up even when it is only held by running work, which may still give some back. `Short` tells the two apart: the second plan's page asks for more only once nothing can come back.
- A run that was lost with its node resumes within the amount too, and waits when nothing is left.
- The cap binds a project's task even where `budgets.enforceTask` is off, because a person approved it.
- A `workflow:` label still pins the workflow: such a task offers a step-up and does not take it.
- The short run that looks for an overlap with other work is in the project's cost, and not in the cap of its task.
- A project keeps 100 Starts and added amounts. One added amount is at most $1,000,000.

**The day**

- A project's task counts on the day of its first run. The daily budget of the person who pressed Start makes it wait too, where any other task is refused: their Start may be days old.
- `status.tasksPerDay` exists for one sentence of the second plan's page, "today's 30 tasks are used": only the factory's config has the number.

**An edited issue**

- The check comes once, just before the first run. A later edit changes nothing, as for every task.
- An edit by the factory's own App asks as well, and so does a text that can't be made safe.
- **Retry** accepts the text that the task asked about. An edit after the question asks again.

**Who learns what**

- A person who can't read the umbrella's repository gets `project_unknown`, as if the project did not exist.
- After an act the factory tells nobody: the broker that sent it knows (the second plan), and the poller's next pass does the rest.

**Known limits**

- From a Start to its waiting tasks it takes up to two minutes: one pass of the project poller, then one of the issue poller. A pass puts on 20 labels at most, over every project.
- A revert made with GitHub's button in another repository is seen at the poller's next pass, not at once.
- A blocker that a person's own pull request closed has no merge commit here, because no task records it. Phase 3 has to read it.
- A task that already runs when its blocker is reverted keeps running, as the spec says. The project page shows that the blocker's change was reverted, and its room does not.
- Some words name a button that comes with the second plan: "resumes the project, on the project's page", and the same in the reference of the codes. Nobody meets them before, because only the API can start a project. Put both pull requests in the same release.
