# The Workflows Page, Phase 2: How Each Workflow Has Done Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each workflow on the Workflows page says how it has done: how many of its tasks merged, what a typical one costs and how long it takes. Once its settings have changed, it says so for before and for since.

**Architecture:** A task already records the workflow it runs and that workflow's version. One pure function of the factory turns the tasks of the repositories a person can read into a few figures for each workflow, and parts them at the last change of version. `GET /v1/workflows` carries the figures and the broker passes them on. One small TypeScript file turns them into a line of text, or two.

**Tech Stack:** Go, controller-runtime, TypeScript without a framework, vitest with jsdom, esbuild.

**Spec:** [2026-12-31-workflows-page-design.md](../specs/2026-12-31-workflows-page-design.md), section "How it has done", decisions WP2 and WP5. This is phase 2 of 3. Trying a change (phase 3) is not here.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes and phase 1 of the Workflows page applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package, hand-written fakes, controller-runtime's fake client and vitest. The failing test comes first.
- The line states facts. It has no verdict, no rank, no colour, no bar and no arrow up or down.
- The figures cover only the repositories the person can read. When the factory cannot know all of them, it sends none: a part would read as the whole.
- Nothing is stored: no table, no metric, no setting. The factory counts its `Task` objects at each request, from its cache.
- `internal/factory/catalogue/offer` stays free of Kubernetes: the broker, the command line and the Slack adapter import it.
- Names come from a config. The page sets them as text, never as markup.
- In the web UI, money goes through `usd` (it takes micro-dollars), a time through `span` and a date through `dayText`. `web/test/one-form.test.ts` refuses a second copy of them.
- Two things are generated, and committed with the change that makes them: the CRDs (`task crd:gen`) and the bundle under `internal/humanapi/ui/dist/` (`npm run build` in `web/`).
- `website/content/docs/use/interfaces/web-ui.md` is at its limit of 1,500 words. Add nothing there.
- Say "workflow" on the page and in the reader pages, never "profile".
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, the whole vitest suite, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min."
  - "Before: 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min."
  - "Since your change, first used on 3 Jan: 12 of 20 merged, 9 more moved on to careful. $0.58, 38 min. Too few tasks to compare."
  - In place of "your change", after an upgrade that changed a shipped workflow: "an upgrade"
  - "Since your change: no task has run yet." and "Since your change, first used on 3 Jan: none has ended yet."
  - "It gets the harder tasks." and "No task has ended in it yet."
  - Above the workflows: "Results cover the repositories you can read."

## What the line counts

```mermaid
flowchart LR
  tasks["The tasks: each one's workflow,<br>its version, its runs, its merge"] --> count["stages.Results<br>the figures of each workflow"]
  reads["The repositories<br>this person reads"] --> count
  config["The config: each workflow's<br>version today"] --> count
  count -->|"GET /v1/workflows"| broker["maku-broker"]
  broker -->|"GET /api/workflows"| words["workflow-results.ts<br>one line, or two"]
```

| A task that | Counts |
|---|---|
| ended after at least one run | in the workflow it ended in (WP5), merged or not. One that somebody stopped did not merge |
| failed and moved on | in the next workflow, once it has ended there. The first one says how many moved on |
| still runs, or ended before its first run | nowhere |
| was split | once, with the cost of its parts, up to the last part's merge |
| is a review or a report | nowhere: it has nothing to merge |

A **change** is another version of the workflow among its tasks. Nothing records the day it was made, so the line gives the first run on today's version. What ran before that is "Before".

## File map

| File | Responsible for |
|---|---|
| `api/factory/v1alpha1/task_types.go`, `internal/factory/reconciler/stepup.go` | A step-up keeps the version of the workflow it leaves |
| `internal/factory/catalogue/offer/workflows.go` | The shape of the figures, shared by the factory and the broker |
| `internal/factory/stages/workflows.go` (new) | Which tasks count, where, and on which side of a change |
| `internal/factory/config/workflowsettings.go` | Who changed a workflow: the platform or an upgrade |
| `internal/factory/api/workflows.go` | The tasks that count for one person, and nothing when they cannot all be known |
| `internal/runrequest/stages.go` | How long an answer the broker reads |
| `web/src/workflow-results.ts` (new) | The figures in words |
| `web/src/workflows-page.ts`, `web/src/app.css`, `web/DESIGN.md` | Where the line stands, and the rule for it |
| `internal/humanapi/` | Only its test changes: it pins that the broker passes the figures on |

## Task 1: A step-up keeps the version it leaves

A task records the version of its workflow in `status.profile.hash`. A step-up replaces it with the next workflow's. So a task that failed in `standard` no longer says in which version of `standard`.

**Files:**
- Modify: `api/factory/v1alpha1/task_types.go`, `internal/factory/reconciler/stepup.go`, `website/content/docs/reference/task-crd.md`
- Generated: `config/crd/maku.ogenki.io_tasks.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml`
- Test: `internal/factory/reconciler/stepup_test.go`

**Interfaces:**
- Consumes: `ProfileStatus.Hash string`, which triage and a step-up write
- Produces: `StepUpStatus.FromHash string`, JSON `status.profile.stepUp.fromHash`, empty for a step taken before this change

- [ ] **Step 1: Write the failing test**

````diff
--- a/internal/factory/reconciler/stepup_test.go
+++ b/internal/factory/reconciler/stepup_test.go
@@ -180,6 +180,29 @@ func TestStepTable(t *testing.T) {
 	}
 }
 
+// WP2: the step replaces the workflow and its version, and keeps the ones the task leaves.
+func TestAStepKeepsTheVersionItLeaves(t *testing.T) {
+	const was = "0123456789ab"
+	for name, asked := range map[string]bool{"on its own": false, "on a person's request": true} {
+		t.Run(name, func(t *testing.T) {
+			cf := stepCfg()
+			if asked {
+				cf.Repositories[0].Workflow.StepUp = "ask"
+			}
+			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) { tk.Status.Profile.Hash = was })
+			tk = g.fail(t, tk, "not_met")
+			if asked {
+				if err := g.r.stepUpBy(t.Context(), cf, tk, "smana", 77); err != nil {
+					t.Fatal(err)
+				}
+			}
+			if p := tk.Status.Profile; p.StepUp == nil || p.StepUp.FromHash != was || p.Hash != cf.WorkflowHash("review-search") {
+				t.Fatalf("it runs version %q, and the step says %+v, want it from %q", p.Hash, p.StepUp, was)
+			}
+		})
+	}
+}
+
 func TestStepOnce(t *testing.T) {
 	g, tk := stepRig(t, stepCfg(), func(tk *v1alpha1.Task) {
 		tk.Status.Profile.Name, tk.Status.Profile.Source, tk.Status.Profile.Reason = "review-frontier", "escalation", "out_of_budget"
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/factory/reconciler -run TestAStepKeepsTheVersionItLeaves -count=1
```

Expected: it does not build. `p.StepUp.FromHash undefined (type *"github.com/Smana/maku/api/factory/v1alpha1".StepUpStatus has no field or method FromHash)`.

- [ ] **Step 3: Keep it, for both kinds of step**

`stepUp` is the step a failed task takes on its own. `stepUpBy` is the one a maintainer asks for.

````diff
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -611,6 +611,10 @@ type ClassRequiresStatus struct {
 type StepUpStatus struct {
 	// +kubebuilder:validation:MaxLength=63
 	From string `json:"from"`
+	// FromHash is From's version when the task took it: hash until the step replaced it with To's (WP2).
+	// +kubebuilder:validation:MaxLength=12
+	// +optional
+	FromHash string `json:"fromHash,omitempty"`
 	// +kubebuilder:validation:MaxLength=63
 	To string `json:"to"`
 	// +kubebuilder:validation:MaxLength=32
--- a/internal/factory/reconciler/stepup.go
+++ b/internal/factory/reconciler/stepup.go
@@ -187,6 +187,7 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 	// TestFirst stays: the tester branches from main, which an implementer run has already left.
 	su := &v1alpha1.StepUpStatus{
 		From:            p.Name,
+		FromHash:        p.Hash,
 		To:              target,
 		Trigger:         reason,
 		Mode:            "auto",
@@ -223,6 +224,7 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 	wasOffered := p.StepUp != nil && p.StepUp.Mode == "offered"
 	su := &v1alpha1.StepUpStatus{
 		From:            p.Name,
+		FromHash:        p.Hash,
 		To:              target,
 		Trigger:         "manual",
 		Mode:            "manual",
````

Then make the CRDs:

```bash
task crd:gen
```

- [ ] **Step 4: See it pass**

```bash
go test ./internal/factory/reconciler -run 'TestAStep|TestStep' -count=1
```

- [ ] **Step 5: Say it in the reference**

````diff
--- a/website/content/docs/reference/task-crd.md
+++ b/website/content/docs/reference/task-crd.md
@@ -71,7 +71,7 @@ stop) can follow almost any phase.
 | `status.reviewRounds`, `status.fixRuns`, `status.retries`, `status.resumes` | Counters behind `maxReviewRounds`, `merge.fixRuns`, `/factory retry` and `resume.maxPerTask`. `status.fixRunsBeforeStep` is `fixRuns` at the escalation step: the cap counts from it. `status.retriedBy` is the maintainer whose retry sent the task back: its later runs are charged to them |
 | `status.modelHolds`, `status.modelHoldUntil` | A reviewer the model provider refused is held, not ended: the task waits in `Queued` until `modelHoldUntil`, and escalates past the bound |
 | `status.plan` | A plan-first task's plan gate: `state` (`skipped` after `/factory plan skip`, by `skippedBy`), `revisions`, `parked`, `revisionNote` |
-| `status.profile` | The workflow frozen at triage (its stages, harness and model) and the evaluation cohort. `hash` is the workflow's version when the task took it: it changes with each of the workflow's settings, never with its description |
+| `status.profile` | The workflow frozen at triage (its stages, harness and model) and the evaluation cohort. `hash` is the workflow's version when the task took it: it changes with each of the workflow's settings, never with its description. After a [step-up]({{< relref "/docs/use/workflow/plans-and-splits.md#step-up" >}}), `stepUp.fromHash` is the version the task left |
 | `status.statusComment` | The issue's one live status comment, edited in place as the task moves |
 | `status.monitor`, `status.published` | The post-merge monitor's readings and verdict; the issue an `investigate` task's proposal was filed as |
 | `status.inputTrust` | What the runs read, by source kind and author trust (never content), while hardening is `audit` or `enforce` |
````

- [ ] **Step 6: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal/factory/reconciler website/content/docs/reference/task-crd.md
git commit -m "feat(factory): a step-up keeps the version of the workflow it leaves"
```

## Task 2: Count how each workflow has done

**Files:**
- Create: `internal/factory/stages/workflows.go`
- Modify: `internal/factory/catalogue/offer/workflows.go`
- Test: `internal/factory/stages/workflows_test.go` (new)

**Interfaces:**
- Consumes:
  - in `internal/factory/config`: `(*Config).WorkflowNames() []string`, `(*Config).Investigates(template string) bool`, `(*Config).ReviewsOnly(template string) bool`
  - in `internal/factory/stages`: `isMerged(t *v1alpha1.Task) bool`, `taskMicroUSD(t *v1alpha1.Task) int64`, `percentile(sorted []float64, p float64) float64`, `roundCents(v float64) float64`
  - `v1alpha1.TerminalPhase(p string) bool`
- Produces:
  - `type offer.Figures struct`, with the JSON keys `tasks`, `merged`, `steppedIn`, `steppedUp`, `steppedUpTo`, `typicalUSD` and `typicalMinutes`
  - `type offer.Results struct{ Figures }` and `offer.Workflow.Results *Results`, JSON `results`
  - `stages.Results(cfg *config.Config, tasks []v1alpha1.Task) map[string]offer.Results`, with one entry for each workflow of the config

- [ ] **Step 1: Write the failing tests**

One case for each way a task can end, then one for each thing that could make a typical cost or time wrong.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/stages/workflows_test.go
@@ -0,0 +1,198 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package stages
+
+import (
+	"fmt"
+	"os"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// acme is the platform of the catalogue's tests: standard steps up to careful.
+func acme(t *testing.T) *config.Config {
+	t.Helper()
+	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	return cfg
+}
+
+var monday = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
+
+// taskIn is a task of workflow, whose one run started at at and is not over.
+func taskIn(workflow string, at time.Time) v1alpha1.Task {
+	start := metav1.NewTime(at)
+	return v1alpha1.Task{
+		ObjectMeta: metav1.ObjectMeta{Name: "aaaaaaaa", CreationTimestamp: metav1.NewTime(at.Add(-time.Hour))},
+		Spec:       v1alpha1.TaskSpec{Repository: "acme/api", Template: "pair"},
+		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing, Profile: &v1alpha1.ProfileStatus{Name: workflow},
+			Runs: []v1alpha1.RunRecord{{Role: "implementer", Started: &start}}},
+	}
+}
+
+// ends ends a task.
+func ends(phase, outcome string) func(*v1alpha1.Task) {
+	return func(tk *v1alpha1.Task) { tk.Status.Phase, tk.Status.Outcome = phase, outcome }
+}
+
+// stepsUp moves a task of standard to careful, then runs it there so many times.
+func stepsUp(tk *v1alpha1.Task, runs int) {
+	tk.Status.RunsBeforeStep = int32(len(tk.Status.Runs))
+	tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "careful", StepUp: &v1alpha1.StepUpStatus{From: "standard", To: "careful", Mode: "auto"}}
+	for range runs {
+		start := metav1.NewTime(tk.Status.Runs[len(tk.Status.Runs)-1].Started.Add(10 * time.Minute))
+		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{Role: "implementer", Started: &start})
+	}
+}
+
+// WP5: a task counts once it has ended after a run, in the workflow it ended in, whatever ended it.
+func TestWhichTasksCountInAWorkflow(t *testing.T) {
+	type figures = offer.Figures
+	cfg := acme(t)
+	for name, tc := range map[string]struct {
+		task              func(*v1alpha1.Task)
+		standard, careful figures
+	}{
+		"merged":                                {ends(v1alpha1.PhaseDone, "accepted"), figures{Tasks: 1, Merged: 1}, figures{}},
+		"merged with a person's commits":        {ends(v1alpha1.PhaseDone, "merged_human"), figures{Tasks: 1, Merged: 1}, figures{}},
+		"merged, then reverted":                 {ends(v1alpha1.PhaseReverted, "accepted"), figures{Tasks: 1, Merged: 1}, figures{}},
+		"reverted before its checks were over":  {ends(v1alpha1.PhaseReverted, "reverted"), figures{Tasks: 1}, figures{}},
+		"closed by a person":                    {ends(v1alpha1.PhaseClosed, "closed"), figures{Tasks: 1}, figures{}},
+		"stopped by a person":                   {ends(v1alpha1.PhaseStopped, "stopped"), figures{Tasks: 1}, figures{}},
+		"nothing to change":                     {ends(v1alpha1.PhaseNoOp, "no_op"), figures{Tasks: 1}, figures{}},
+		"still running":                         {ends(v1alpha1.PhaseImplementing, ""), figures{}, figures{}},
+		"waiting for a person":                  {ends(v1alpha1.PhaseEscalated, ""), figures{}, figures{}},
+		"stopped before it ran":                 {func(tk *v1alpha1.Task) { ends(v1alpha1.PhaseStopped, "stopped")(tk); tk.Status.Runs = nil }, figures{}, figures{}},
+		"stepped up, then merged":               {func(tk *v1alpha1.Task) { stepsUp(tk, 2); ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{Tasks: 1, Merged: 1, SteppedIn: 1}},
+		"stepped up, and closed":                {func(tk *v1alpha1.Task) { stepsUp(tk, 1); ends(v1alpha1.PhaseClosed, "closed")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{Tasks: 1, SteppedIn: 1}},
+		"stepped up, and still running":         {func(tk *v1alpha1.Task) { stepsUp(tk, 1) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{}},
+		"stepped up, and stopped before it ran": {func(tk *v1alpha1.Task) { stepsUp(tk, 0); ends(v1alpha1.PhaseStopped, "stopped")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{}},
+		"offered a step nobody took": {func(tk *v1alpha1.Task) {
+			tk.Status.Profile.StepUp = &v1alpha1.StepUpStatus{From: "standard", To: "careful", Mode: "offered"}
+			ends(v1alpha1.PhaseStopped, "stopped")(tk)
+		}, figures{Tasks: 1}, figures{}},
+		// Only a model a person picked gives these a workflow's name, and they have nothing to merge.
+		"a review": {func(tk *v1alpha1.Task) { tk.Spec.Template = "review"; ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{}, figures{}},
+		"a report": {func(tk *v1alpha1.Task) {
+			tk.Spec.Template = "investigate"
+			ends(v1alpha1.PhaseDone, "accepted")(tk)
+		}, figures{}, figures{}},
+		"a task without a workflow": {func(tk *v1alpha1.Task) { tk.Status.Profile = nil; ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{}, figures{}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			tk := taskIn("standard", monday)
+			tc.task(&tk)
+			got := Results(cfg, []v1alpha1.Task{tk})
+			if got["standard"].Figures != tc.standard || got["careful"].Figures != tc.careful {
+				t.Fatalf("standard %+v, want %+v; careful %+v, want %+v", got["standard"].Figures, tc.standard, got["careful"].Figures, tc.careful)
+			}
+			if len(got) != len(cfg.WorkflowNames()) {
+				t.Fatalf("results of %d workflows, want one of each", len(got))
+			}
+		})
+	}
+
+	// A platform that changed stepUp has tasks that moved on to another workflow: the figures then name none.
+	up, other := taskIn("standard", monday), taskIn("standard", monday)
+	stepsUp(&up, 1)
+	stepsUp(&other, 1)
+	other.Status.Profile.Name, other.Status.Profile.StepUp.To = "thorough", "thorough"
+	if got := Results(cfg, []v1alpha1.Task{up, up, other, up})["standard"].Figures; got != (figures{SteppedUp: 4}) {
+		t.Errorf("moved on to two workflows: %+v", got)
+	}
+}
+
+// The median merged task: all that it cost, its failed workflow and its parts included, from its first run to its merge.
+func TestATypicalTaskOfAWorkflow(t *testing.T) {
+	merged := func(tk *v1alpha1.Task, usd float64, after time.Duration) {
+		at := metav1.NewTime(tk.Status.Runs[0].Started.Add(after))
+		tk.Status.Phase, tk.Status.Outcome, tk.Status.Usage.CostMicroUSD = v1alpha1.PhaseDone, "accepted", config.MicroUSD(usd)
+		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 9, MergedAt: &at}
+	}
+	cfg := acme(t)
+	for name, tc := range map[string]struct {
+		n        int
+		workflow string
+		tasks    func(i int) []v1alpha1.Task // the i-th task, with its parts
+		usd      float64
+		minutes  int
+	}{
+		"ten merged tasks": {10, "standard", func(i int) []v1alpha1.Task {
+			tk := taskIn("standard", monday)
+			merged(&tk, 0.1*float64(i+1), time.Duration(i+1)*10*time.Minute)
+			return []v1alpha1.Task{tk}
+		}, 0.55, 55},
+		"nine are too few": {9, "standard", func(int) []v1alpha1.Task {
+			tk := taskIn("standard", monday)
+			merged(&tk, 0.5, 40*time.Minute)
+			return []v1alpha1.Task{tk}
+		}, 0, 0},
+		"a task that did not merge is none": {10, "standard", func(int) []v1alpha1.Task {
+			tk, dear := taskIn("standard", monday), taskIn("standard", monday)
+			merged(&tk, 0.5, 40*time.Minute)
+			merged(&dear, 9, 9*time.Hour)
+			ends(v1alpha1.PhaseClosed, "closed")(&dear)
+			return []v1alpha1.Task{tk, dear}
+		}, 0.5, 40},
+		"with what it cost before it stepped up": {10, "careful", func(int) []v1alpha1.Task {
+			tk := taskIn("standard", monday)
+			stepsUp(&tk, 1)
+			merged(&tk, 2.26, 2*time.Hour)
+			return []v1alpha1.Task{tk}
+		}, 2.26, 120},
+		"with its parts, to the last one's merge": {10, "careful", func(i int) []v1alpha1.Task {
+			whole := taskIn("careful", monday)
+			merged(&whole, 0.2, 0)
+			whole.Name, whole.Status.PullRequest = fmt.Sprintf("whole%d", i), nil
+			out := []v1alpha1.Task{whole}
+			for k, cost := range []float64{0.1, 0.5, 0.7} {
+				part := taskIn("careful", monday.Add(time.Hour))
+				merged(&part, cost, time.Duration(k)*time.Hour)
+				part.Spec.Parent, part.Status.Profile = &v1alpha1.Parent{Task: whole.Name}, nil
+				if k == 0 { // its first try, closed
+					part.Status.PullRequest = nil
+					ends(v1alpha1.PhaseClosed, "closed")(&part)
+				}
+				out = append(out, part)
+			}
+			return out
+		}, 1.5, 180},
+		"a run that nobody priced": {10, "standard", func(int) []v1alpha1.Task {
+			tk := taskIn("standard", monday)
+			merged(&tk, 0.5, 40*time.Minute)
+			tk.Status.Runs[0].Unpriced = "unpriced"
+			return []v1alpha1.Task{tk}
+		}, 0, 40},
+		"one of ten has no price and no merge time": {10, "standard", func(i int) []v1alpha1.Task {
+			tk := taskIn("standard", monday)
+			merged(&tk, 0.5, 40*time.Minute)
+			if i == 0 {
+				tk.Status.Usage.CostMicroUSD, tk.Status.PullRequest = 0, nil
+			}
+			return []v1alpha1.Task{tk}
+		}, 0, 0},
+	} {
+		t.Run(name, func(t *testing.T) {
+			var tasks []v1alpha1.Task
+			for i := range tc.n {
+				tasks = append(tasks, tc.tasks(i)...)
+			}
+			got := Results(cfg, tasks)[tc.workflow].Figures
+			if got.Merged != tc.n || got.TypicalUSD != tc.usd || got.TypicalMinutes != tc.minutes {
+				t.Fatalf("got %+v, want %d merged, $%.2f, %d minutes", got, tc.n, tc.usd, tc.minutes)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/stages -run 'TestWhichTasksCountInAWorkflow|TestATypicalTaskOfAWorkflow' -count=1
```

Expected: it does not build. `undefined: offer.Figures` and `undefined: Results`.

- [ ] **Step 3: Count**

Three rules need care:

- **A task that stepped up was in two workflows.** Its runs before the step (`status.runsBeforeStep`) belong to the first one, and the rest to the second. A step that still waits for a maintainer has not happened.
- **An unknown cost or time is left out.** Counted as zero, it would lower the typical one.
- **A part of a split is not a task of its own.** Its cost and its merge go to the task that was split.

````diff
--- a/internal/factory/catalogue/offer/workflows.go
+++ b/internal/factory/catalogue/offer/workflows.go
@@ -23,6 +23,8 @@ type Workflow struct {
 	Stages []WorkflowStage `json:"stages,omitempty"`
 	// DefaultIn are the repositories that run it when nothing names another, of those the person can read.
 	DefaultIn []string `json:"defaultIn,omitempty"`
+	// Results is how it has done in the repositories the person can read, when the factory knows all of them.
+	Results *Results `json:"results,omitempty"`
 	// From is where each setting of the whole workflow comes from, by its name in the config; stages is their list.
 	From map[string]string `json:"from"`
 }
@@ -42,3 +44,25 @@ type WorkflowStage struct {
 	// From is where each of its settings comes from, by its name in the config.
 	From map[string]string `json:"from"`
 }
+
+// Results is how a workflow has done.
+type Results struct {
+	Figures
+}
+
+// Figures count a workflow's tasks, each once it has ended after at least one run, in the workflow it ended in. A split
+// is one task, and a review or a report, which has nothing to merge, is none.
+type Figures struct {
+	Tasks  int `json:"tasks"`
+	Merged int `json:"merged"`
+	// SteppedIn are those of Tasks that had failed in another workflow first.
+	SteppedIn int `json:"steppedIn,omitempty"`
+	// SteppedUp are the tasks that failed here and moved on, which are not in Tasks. SteppedUpTo is where they went, ""
+	// for more than one workflow.
+	SteppedUp   int    `json:"steppedUp,omitempty"`
+	SteppedUpTo string `json:"steppedUpTo,omitempty"`
+	// TypicalUSD and TypicalMinutes are the median of the merged tasks: all that one cost, and its time from its first
+	// run to its merge. 0 is not known, or fewer than ten tasks to tell it from.
+	TypicalUSD     float64 `json:"typicalUSD,omitempty"`
+	TypicalMinutes int     `json:"typicalMinutes,omitempty"`
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/stages/workflows.go
@@ -0,0 +1,122 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package stages
+
+import (
+	"math"
+	"slices"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
+	"github.com/Smana/maku/internal/factory/config"
+)
+
+// minMedian is the fewest merged tasks a workflow's typical cost or time comes from, as in the public record.
+const minMedian = 10
+
+// stint is a task's time in one workflow. A task that steps up has two.
+type stint struct {
+	task *v1alpha1.Task
+	ran  time.Time // its first run there, zero when there is none
+	left bool      // the task stepped up from there
+}
+
+// Results is how each workflow of cfg has done (WP2), over the tasks given: those of the repositories a person can read.
+func Results(cfg *config.Config, tasks []v1alpha1.Task) map[string]offer.Results {
+	stints, parts := map[string][]stint{}, map[string][]*v1alpha1.Task{}
+	for i := range tasks {
+		t := &tasks[i]
+		switch p := t.Status.Profile; {
+		case t.Spec.Parent != nil:
+			parts[t.Spec.Parent.Task] = append(parts[t.Spec.Parent.Task], t)
+		case p == nil, cfg.Investigates(t.Spec.Template), cfg.ReviewsOnly(t.Spec.Template): // it changes nothing
+		case !steppedUp(t):
+			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, 0)})
+		default:
+			stints[p.StepUp.From] = append(stints[p.StepUp.From], stint{task: t, ran: startOf(t, 0), left: true})
+			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, int(t.Status.RunsBeforeStep))})
+		}
+	}
+	out := map[string]offer.Results{}
+	for _, name := range cfg.WorkflowNames() {
+		out[name] = offer.Results{Figures: figuresOf(stints[name], parts)}
+	}
+	return out
+}
+
+// steppedUp is whether t left a workflow for its next one. A step that waits for a maintainer left nothing.
+func steppedUp(t *v1alpha1.Task) bool {
+	up := t.Status.Profile.StepUp
+	return up != nil && up.Mode != "offered"
+}
+
+// startOf is when t's run i started, zero when it has none.
+func startOf(t *v1alpha1.Task, i int) time.Time {
+	if i >= len(t.Status.Runs) || t.Status.Runs[i].Started == nil {
+		return time.Time{}
+	}
+	return t.Status.Runs[i].Started.Time
+}
+
+// figuresOf counts stints, all of one workflow. parts are the parts of each split task, by its name.
+func figuresOf(stints []stint, parts map[string][]*v1alpha1.Task) offer.Figures {
+	var f offer.Figures
+	var usd, minutes []float64
+	for _, s := range stints {
+		switch {
+		case s.ran.IsZero():
+		case s.left:
+			to := s.task.Status.Profile.StepUp.To
+			if f.SteppedUp++; f.SteppedUp > 1 && to != f.SteppedUpTo {
+				to = ""
+			}
+			f.SteppedUpTo = to
+		case v1alpha1.TerminalPhase(s.task.Status.Phase):
+			f.Tasks++
+			if steppedUp(s.task) {
+				f.SteppedIn++
+			}
+			if !isMerged(s.task) {
+				continue
+			}
+			f.Merged++
+			whole := append([]*v1alpha1.Task{s.task}, parts[s.task.Name]...)
+			usd = append(usd, costOf(whole))
+			if start, merged := startOf(s.task, 0), mergedAt(whole); !start.IsZero() && !merged.IsZero() {
+				minutes = append(minutes, merged.Sub(start).Minutes())
+			}
+		}
+	}
+	f.TypicalUSD, f.TypicalMinutes = roundCents(median(usd)), int(math.Round(median(minutes)))
+	return f
+}
+
+// costOf is what a task cost with its parts, 0 when nobody priced it all.
+func costOf(whole []*v1alpha1.Task) float64 {
+	var micro int64
+	for _, t := range whole {
+		if slices.ContainsFunc(t.Status.Runs, func(r v1alpha1.RunRecord) bool { return r.Unpriced != "" }) {
+			return 0
+		}
+		micro += taskMicroUSD(t)
+	}
+	return float64(micro) / 1e6
+}
+
+// mergedAt is when a task merged, or the last of its parts, zero when none says.
+func mergedAt(whole []*v1alpha1.Task) (at time.Time) {
+	for _, t := range whole {
+		if pr := t.Status.PullRequest; pr != nil && pr.MergedAt != nil && pr.MergedAt.After(at) {
+			at = pr.MergedAt.Time
+		}
+	}
+	return at
+}
+
+// median is the median of the known values of v, those above 0, and 0 when they are too few.
+func median(v []float64) float64 {
+	v = slices.DeleteFunc(v, func(x float64) bool { return x <= 0 })
+	if len(v) < minMedian {
+		return 0
+	}
+	slices.Sort(v)
+	return percentile(v, 0.50)
+}
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/stages ./internal/factory/catalogue/... -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/stages internal/factory/catalogue/offer
git commit -m "feat(factory): count how each workflow has done"
```

## Task 3: Before and since the last change

**Files:**
- Modify: `internal/factory/stages/workflows.go`, `internal/factory/catalogue/offer/workflows.go`, `internal/factory/config/workflowsettings.go`
- Test: `internal/factory/stages/workflows_test.go`, `internal/factory/config/workflowsettings_test.go`, `internal/factory/config/resolvedhash_test.go`

**Interfaces:**
- Consumes:
  - in `internal/factory/config`: `(*Config).WorkflowHash(name string) string`, `shippedReleases() ([]shippedRelease, error)`, `(*Config).under(r shippedRelease) *Config`
  - `StepUpStatus.FromHash` from task 1, and `stages.Results` from task 2
- Produces:
  - `type offer.LastChange struct`, with the JSON keys `from` (`yours`, or `shipped` for an upgrade), `firstUsed`, `before` and `since`
  - `offer.Results.LastChange *LastChange`, JSON `lastChange`, nil when nothing has changed
  - `(*config.Config).UpgradeChanged(name, was string) bool`

- [ ] **Step 1: Write the failing tests**

`TestAWorkflowKeepsItsHashInALaterRelease` is for later. It pins the version of each shipped workflow: if a new setting changed it, the page would show every platform a change that nobody made.

````diff
--- a/internal/factory/config/resolvedhash_test.go
+++ b/internal/factory/config/resolvedhash_test.go
@@ -80,3 +80,18 @@ func TestWorkflowHash(t *testing.T) {
 		t.Errorf("an unknown workflow has a hash: %s", got)
 	}
 }
+
+// WP2: tasks of two releases are compared by this hash, so it must read the same workflow the same way for ever.
+func TestAWorkflowKeepsItsHashInALaterRelease(t *testing.T) {
+	releases, err := shippedReleases()
+	if err != nil {
+		t.Fatal(err)
+	}
+	first := mustParse(t, metered).under(releases[0])
+	for name, want := range map[string]string{WorkflowQuick: "000a7e641769", WorkflowStandard: "1ac3906fad71", WorkflowCareful: "0442e0031885"} {
+		if got := first.WorkflowHash(name); got != want {
+			t.Errorf(`%s, as %s shipped it, has the hash %s, and its tasks recorded %s: the page would show a change nobody made.
+Leave a new setting out of WorkflowHash while it has the value that changes nothing.`, name, releases[0].Version, got, want)
+		}
+	}
+}
--- a/internal/factory/config/workflowsettings_test.go
+++ b/internal/factory/config/workflowsettings_test.go
@@ -366,3 +366,31 @@ careful implementer.maxRounds none -> 2`},
 		})
 	}
 }
+
+// WP2: an upgrade changed a workflow when what the platform writes, over an earlier release, gives the version it had.
+func TestUpgradeChanged(t *testing.T) {
+	now, _, loops := ShippedWorkflows()
+	was := maps.Clone(now)
+	p := was[WorkflowCareful]
+	p.Budget = "standard"
+	was[WorkflowCareful] = p
+	releases := []shippedRelease{{Version: "v0.67.0", Workflows: was, Loops: loops}, {Version: "v0.68.0", Workflows: now, Loops: loops}}
+
+	plain := mustParse(t, metered)
+	own := "workflows: {careful: {effort: {reviewer: low}}}\n"
+	for name, tc := range map[string]struct {
+		file, was string
+		want      bool
+	}{
+		"the release did":                    {"", plain.under(releases[0]).WorkflowHash(WorkflowCareful), true},
+		"the release did, over their keys":   {own, mustParse(t, metered+own).under(releases[0]).WorkflowHash(WorkflowCareful), true},
+		"the platform did":                   {own, plain.WorkflowHash(WorkflowCareful), false},
+		"both did":                           {own, plain.under(releases[0]).WorkflowHash(WorkflowCareful), false},
+		"a version nobody can explain":       {"", "0123456789ab", false},
+		"another workflow changed, not this": {"", plain.under(releases[0]).WorkflowHash(WorkflowQuick), false},
+	} {
+		if got := mustParse(t, metered+tc.file).upgradeChanged(releases, WorkflowCareful, tc.was); got != tc.want {
+			t.Errorf("%s: %v, want %v", name, got, tc.want)
+		}
+	}
+}
--- a/internal/factory/stages/workflows_test.go
+++ b/internal/factory/stages/workflows_test.go
@@ -196,3 +196,129 @@ func TestATypicalTaskOfAWorkflow(t *testing.T) {
 		})
 	}
 }
+
+// WP2: a change is another version of the workflow, and a task falls on the side of the version it ran.
+func TestBeforeAndSinceTheLastChange(t *testing.T) {
+	cfg := acme(t)
+	now := cfg.WorkflowHash("standard")
+	day := func(n int) time.Time { return monday.AddDate(0, 0, n) }
+	// ran is a task of that version of standard: triaged on day took, run on day at, and merged or not.
+	ran := func(version string, took, at int, merged bool) v1alpha1.Task {
+		tk := taskIn("standard", day(at))
+		tk.CreationTimestamp, tk.Status.Profile.Hash = metav1.NewTime(day(took).Add(-time.Hour)), version
+		if ends(v1alpha1.PhaseClosed, "closed")(&tk); merged {
+			ends(v1alpha1.PhaseDone, "accepted")(&tk)
+		}
+		return tk
+	}
+	started := func(version string, n int) v1alpha1.Task {
+		tk := ran(version, n, n, false)
+		ends(v1alpha1.PhaseImplementing, "")(&tk)
+		return tk
+	}
+	stepped := func(from string, took, at int) v1alpha1.Task {
+		tk := ran("", took, at, false)
+		stepsUp(&tk, 1)
+		tk.Status.Profile.StepUp.FromHash = from
+		return tk
+	}
+	type figures = offer.Figures
+	for name, tc := range map[string]struct {
+		tasks         []v1alpha1.Task
+		firstUsed     time.Time
+		before, since figures
+		unchanged     bool
+	}{
+		"never changed":                     {tasks: []v1alpha1.Task{ran(now, 0, 0, true), ran(now, 1, 1, true)}, unchanged: true},
+		"no version was recorded before it": {tasks: []v1alpha1.Task{ran("", 0, 0, true), ran(now, 1, 1, true)}, unchanged: true},
+		"no task":                           {unchanged: true},
+		"nothing had ended before it":       {tasks: []v1alpha1.Task{started("old", 0), stepped("old", 0, 0), ran(now, 1, 1, true)}, unchanged: true},
+		"changed once": {
+			[]v1alpha1.Task{ran("old", 0, 0, true), ran("", 1, 1, true), ran("old", 2, 2, false), ran(now, 3, 3, true), ran(now, 4, 4, false)},
+			day(3), figures{Tasks: 3, Merged: 2}, figures{Tasks: 2, Merged: 1}, false,
+		},
+		"changed twice": {
+			[]v1alpha1.Task{ran("older", 0, 0, true), ran("old", 1, 1, true), ran(now, 2, 2, true)},
+			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 1, Merged: 1}, false,
+		},
+		"changed twice, and back each time": {
+			[]v1alpha1.Task{ran("older", 0, 0, true), ran(now, 1, 1, true), ran("old", 2, 2, true), ran(now, 3, 3, true)},
+			day(3), figures{Tasks: 3, Merged: 3}, figures{Tasks: 1, Merged: 1}, false,
+		},
+		"changed, and changed back": {
+			[]v1alpha1.Task{ran(now, 0, 0, true), ran("old", 1, 1, true), ran(now, 2, 2, false)},
+			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 1}, false,
+		},
+		"a task took the old version and waited": {
+			[]v1alpha1.Task{ran("old", 0, 5, true), ran(now, 2, 2, false)},
+			day(2), figures{Tasks: 1, Merged: 1}, figures{Tasks: 1}, false,
+		},
+		"nobody has run the new one": {
+			[]v1alpha1.Task{ran("old", 0, 0, true)},
+			time.Time{}, figures{Tasks: 1, Merged: 1}, figures{}, false,
+		},
+		"its first task is still running": {
+			[]v1alpha1.Task{ran("old", 0, 0, true), started(now, 1)},
+			day(1), figures{Tasks: 1, Merged: 1}, figures{}, false,
+		},
+		"a task of no known version goes by its date": {
+			[]v1alpha1.Task{ran("old", 0, 0, true), ran(now, 2, 2, true), ran("", 1, 1, true), ran("", 3, 3, false)},
+			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 2, Merged: 1}, false,
+		},
+		"a task that stepped up counts by the version it left": {
+			[]v1alpha1.Task{ran("old", 0, 0, true), stepped("old", 0, 0), stepped("old", 1, 4), stepped(now, 2, 2)},
+			day(2), figures{Tasks: 1, Merged: 1, SteppedUp: 2, SteppedUpTo: "careful"}, figures{SteppedUp: 1, SteppedUpTo: "careful"}, false,
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got := Results(cfg, tc.tasks)["standard"].LastChange
+			if tc.unchanged {
+				if got != nil {
+					t.Fatalf("a change: %+v", got)
+				}
+				return
+			}
+			if got == nil || !got.FirstUsed.Equal(tc.firstUsed) || got.Before != tc.before || got.Since != tc.since || got.From != offer.FromYours {
+				t.Fatalf("got %+v, want %s, %+v before, %+v since, by the platform", got, tc.firstUsed, tc.before, tc.since)
+			}
+		})
+	}
+
+	// A step dates the version of the next workflow: after the last run before it, and by the first run there.
+	careful := func(version string, n int) v1alpha1.Task {
+		tk := ran(version, n, n, true)
+		tk.Status.Profile.Name = "careful"
+		return tk
+	}
+	current := cfg.WorkflowHash("careful")
+	to := func(version string, took, at int) v1alpha1.Task {
+		tk := stepped("", took, at)
+		tk.Status.Profile.Hash = version
+		return tk
+	}
+	for name, tc := range map[string]struct {
+		tasks     []v1alpha1.Task
+		firstUsed time.Time
+	}{
+		"to the new version":         {[]v1alpha1.Task{careful("old", 0), to(current, 1, 1)}, day(1).Add(10 * time.Minute)},
+		"to the old one, days later": {[]v1alpha1.Task{careful(current, 2), to("old", 0, 5), careful(current, 7)}, day(7)},
+	} {
+		if got := Results(cfg, tc.tasks)["careful"].LastChange; got == nil || !got.FirstUsed.Equal(tc.firstUsed) {
+			t.Errorf("a step %s: %+v, want %s", name, got, tc.firstUsed)
+		}
+	}
+}
+
+// The line says whose change it was: an upgrade's, when what the platform writes did not change.
+func TestWhoChangedAWorkflow(t *testing.T) {
+	cfg := acme(t)
+	older, old := taskIn("standard", monday), taskIn("standard", monday.AddDate(0, 0, 1))
+	older.Status.Profile.Hash, old.Status.Profile.Hash = "older", "old"
+	ends(v1alpha1.PhaseDone, "accepted")(&older)
+	for from, upgraded := range map[string]bool{offer.FromYours: false, offer.FromShipped: true} {
+		got := results(cfg, []v1alpha1.Task{older, old}, func(name, was string) bool { return upgraded && name == "standard" && was == "old" })
+		if c := got["standard"].LastChange; c == nil || c.From != from {
+			t.Errorf("%+v, want %s", c, from)
+		}
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/stages ./internal/factory/config -run 'TestBeforeAndSinceTheLastChange|TestWhoChangedAWorkflow|TestUpgradeChanged|TestAWorkflowKeepsItsHashInALaterRelease' -count=1
```

Expected: neither package builds. `LastChange undefined (type offer.Results has no field or method LastChange)`, `undefined: results` and `upgradeChanged undefined (type *Config has no field or method upgradeChanged)`.

- [ ] **Step 3: Find the change, and who made it**

1. The version before is the one that the last task on another version took.
2. The change shows from the first run on today's version after that.
3. Each task falls on the side of the version it ran. One that recorded no version (before v0.68.0, or a step-up before task 1) falls by its date.
4. When nothing had ended before the change, there is nothing to compare, so the line shows none.

Nothing records who made a change. But Maku keeps the shipped workflows of each release. It puts what the platform writes today over each of them: if one gives the old version, an upgrade made the change.

````diff
--- a/internal/factory/catalogue/offer/workflows.go
+++ b/internal/factory/catalogue/offer/workflows.go
@@ -2,6 +2,8 @@
 
 package offer
 
+import "time"
+
 // Where a setting of a workflow comes from, in a From.
 const (
 	FromYours   = "yours"   // the platform's own config
@@ -48,6 +50,18 @@ type WorkflowStage struct {
 // Results is how a workflow has done.
 type Results struct {
 	Figures
+	// LastChange parts them at the last change of its settings, when its tasks show one that a task had ended before.
+	LastChange *LastChange `json:"lastChange,omitempty"`
+}
+
+// LastChange is the last time a workflow's settings changed, and how it did before and since.
+type LastChange struct {
+	// From is who changed it: FromYours is the platform's own config, FromShipped an upgrade of Maku.
+	From string `json:"from"`
+	// FirstUsed is when a task first ran on the settings it has now, a little after the change; zero when none has.
+	FirstUsed time.Time `json:"firstUsed,omitzero"`
+	Before    Figures   `json:"before"`
+	Since     Figures   `json:"since"`
 }
 
 // Figures count a workflow's tasks, each once it has ended after at least one run, in the workflow it ended in. A split
--- a/internal/factory/config/workflowsettings.go
+++ b/internal/factory/config/workflowsettings.go
@@ -258,6 +258,17 @@ func (c *Config) changesSince(releases []shippedRelease, since string) ([]Shippe
 	return out, nil
 }
 
+// UpgradeChanged is whether an upgrade took workflow name from version was to the one it has: what the platform writes
+// today, over the shipped workflows of an earlier release, is version was (WP2). If not, the platform changed it.
+func (c *Config) UpgradeChanged(name, was string) bool {
+	releases, err := shippedReleases()
+	return err == nil && c.upgradeChanged(releases, name, was)
+}
+
+func (c *Config) upgradeChanged(releases []shippedRelease, name, was string) bool {
+	return slices.ContainsFunc(releases, func(r shippedRelease) bool { return c.under(r).WorkflowHash(name) == was })
+}
+
 // under is c with the shipped workflows of release r in place of this one's.
 func (c *Config) under(r shippedRelease) *Config {
 	past := *c
--- a/internal/factory/stages/workflows.go
+++ b/internal/factory/stages/workflows.go
@@ -17,13 +17,19 @@ const minMedian = 10
 
 // stint is a task's time in one workflow. A task that steps up has two.
 type stint struct {
-	task *v1alpha1.Task
-	ran  time.Time // its first run there, zero when there is none
-	left bool      // the task stepped up from there
+	task    *v1alpha1.Task
+	version string    // the workflow's when the task took it, "" when nothing recorded it
+	took    time.Time // the task took it then or later
+	ran     time.Time // its first run there, zero when there is none
+	left    bool      // the task stepped up from there
 }
 
 // Results is how each workflow of cfg has done (WP2), over the tasks given: those of the repositories a person can read.
 func Results(cfg *config.Config, tasks []v1alpha1.Task) map[string]offer.Results {
+	return results(cfg, tasks, cfg.UpgradeChanged)
+}
+
+func results(cfg *config.Config, tasks []v1alpha1.Task, upgraded func(name, was string) bool) map[string]offer.Results {
 	stints, parts := map[string][]stint{}, map[string][]*v1alpha1.Task{}
 	for i := range tasks {
 		t := &tasks[i]
@@ -32,19 +38,60 @@ func Results(cfg *config.Config, tasks []v1alpha1.Task) map[string]offer.Results
 			parts[t.Spec.Parent.Task] = append(parts[t.Spec.Parent.Task], t)
 		case p == nil, cfg.Investigates(t.Spec.Template), cfg.ReviewsOnly(t.Spec.Template): // it changes nothing
 		case !steppedUp(t):
-			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, 0)})
+			stints[p.Name] = append(stints[p.Name], stint{t, p.Hash, t.CreationTimestamp.Time, startOf(t, 0), false})
 		default:
-			stints[p.StepUp.From] = append(stints[p.StepUp.From], stint{task: t, ran: startOf(t, 0), left: true})
-			stints[p.Name] = append(stints[p.Name], stint{task: t, ran: startOf(t, int(t.Status.RunsBeforeStep))})
+			up, before := p.StepUp, int(t.Status.RunsBeforeStep)
+			stints[up.From] = append(stints[up.From], stint{t, up.FromHash, t.CreationTimestamp.Time, startOf(t, 0), true})
+			stints[p.Name] = append(stints[p.Name], stint{t, p.Hash, startOf(t, max(before-1, 0)), startOf(t, before), false})
 		}
 	}
 	out := map[string]offer.Results{}
 	for _, name := range cfg.WorkflowNames() {
-		out[name] = offer.Results{Figures: figuresOf(stints[name], parts)}
+		r := offer.Results{Figures: figuresOf(stints[name], parts)}
+		if was, c := lastChange(stints[name], cfg.WorkflowHash(name), parts); c != nil {
+			if upgraded(name, was) {
+				c.From = offer.FromShipped
+			}
+			r.LastChange = c
+		}
+		out[name] = r
 	}
 	return out
 }
 
+// lastChange is the last change of a workflow, to version now from version was, as its stints show it; nil when they
+// show none, or nothing had ended before it. Each one falls on the side of the version it ran, or by its date when
+// nothing recorded that.
+func lastChange(stints []stint, now string, parts map[string][]*v1alpha1.Task) (was string, c *offer.LastChange) {
+	var last, first time.Time // the last task that took another version, the first run on this one since
+	for _, s := range stints {
+		if s.version != "" && s.version != now && (was == "" || s.took.After(last)) {
+			was, last = s.version, s.took
+		}
+	}
+	if was == "" {
+		return "", nil
+	}
+	for _, s := range stints {
+		if s.version == now && s.ran.After(last) && (first.IsZero() || s.ran.Before(first)) {
+			first = s.ran
+		}
+	}
+	var before, since []stint
+	for _, s := range stints {
+		if first.IsZero() || s.ran.Before(first) || s.version != now && s.version != "" {
+			before = append(before, s)
+		} else {
+			since = append(since, s)
+		}
+	}
+	c = &offer.LastChange{From: offer.FromYours, FirstUsed: first.UTC(), Before: figuresOf(before, parts), Since: figuresOf(since, parts)}
+	if c.Before.Tasks == 0 { // nothing to compare with
+		return "", nil
+	}
+	return was, c
+}
+
 // steppedUp is whether t left a workflow for its next one. A step that waits for a maintainer left nothing.
 func steppedUp(t *v1alpha1.Task) bool {
 	up := t.Status.Profile.StepUp
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/stages ./internal/factory/config ./internal/factory/catalogue/... -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/stages internal/factory/catalogue/offer internal/factory/config
git commit -m "feat(factory): part a workflow's results at its last change"
```

## Task 4: The route carries them, for what its reader can read

**Files:**
- Modify: `internal/factory/api/workflows.go`, `internal/runrequest/stages.go`, `website/content/docs/reference/api.md`
- Test: `internal/factory/api/workflows_test.go`, `internal/runrequest/stages_test.go`, `internal/humanapi/workflows_test.go`

**Interfaces:**
- Consumes:
  - `stages.Results`, from tasks 2 and 3
  - `(*api.Server).readableRepositories(w http.ResponseWriter, r *http.Request, cfg *config.Config) (out []string, ok bool, err error)`, where `err` says that GitHub did not answer for a repository
  - `(*api.Server).taskReader() client.Reader`, the factory's cache of tasks, nil when it has none
- Produces: `results` on each workflow of `GET /v1/workflows` and of `GET /api/workflows`

- [ ] **Step 1: Write the failing tests**

The first test is about privacy: two people who read different repositories get different figures, and nothing tells either of them about a task elsewhere. In the other two packages, the tests pin that no field is lost on the way to the page, and that a long answer is read whole.

````diff
--- a/internal/factory/api/workflows_test.go
+++ b/internal/factory/api/workflows_test.go
@@ -3,13 +3,24 @@
 package api
 
 import (
+	"context"
 	"encoding/json"
+	"errors"
+	"fmt"
 	"net/http"
 	"os"
 	"slices"
 	"strings"
 	"testing"
+	"time"
 
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+	"k8s.io/apimachinery/pkg/runtime"
+	"sigs.k8s.io/controller-runtime/pkg/client"
+	"sigs.k8s.io/controller-runtime/pkg/client/fake"
+	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/catalogue"
@@ -78,3 +89,93 @@ func TestWorkflowsRoute(t *testing.T) {
 		})
 	}
 }
+
+// partlyAnswered is a GitHub that does not answer for one repository.
+type partlyAnswered struct {
+	routineReadWriteAccess
+	silent string
+}
+
+func (a partlyAnswered) CanRead(ctx context.Context, p authn.Principal, repository string) (bool, error) {
+	if repository == a.silent {
+		return false, errors.New("github unavailable")
+	}
+	return a.routineReadWriteAccess.CanRead(ctx, p, repository)
+}
+
+// WP2: the figures cover the repositories the person can read, and nothing tells them of a task elsewhere. They are
+// left out when the factory cannot know them all: a part of them would read as all.
+func TestAWorkflowsResultsAreTheReadersOwn(t *testing.T) {
+	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
+	if err != nil {
+		t.Fatal(err)
+	}
+	cfg, err := config.Parse(raw)
+	if err != nil {
+		t.Fatal(err)
+	}
+	sch := runtime.NewScheme()
+	if err := v1alpha1.AddToScheme(sch); err != nil {
+		t.Fatal(err)
+	}
+	var tasks []client.Object
+	for i, of := range []struct {
+		repository, phase, version string
+	}{
+		{"acme/docs", v1alpha1.PhaseDone, ""}, {"Acme/Docs", v1alpha1.PhaseDone, ""}, {"acme/web", v1alpha1.PhaseClosed, ""},
+		{"acme/api", v1alpha1.PhaseDone, "0123456789ab"}, {"acme/api", v1alpha1.PhaseDone, cfg.WorkflowHash("standard")},
+		{"acme/gone", v1alpha1.PhaseDone, "0123456789ab"}, // the factory no longer serves it
+	} {
+		at := metav1.NewTime(time.Date(2027, 1, 4, i, 0, 0, 0, time.UTC))
+		tasks = append(tasks, &v1alpha1.Task{
+			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("aaaaaaa%d", i), Namespace: "agent-system", CreationTimestamp: at},
+			Spec:       v1alpha1.TaskSpec{Repository: of.repository, Template: "pair"},
+			Status: v1alpha1.TaskStatus{Phase: of.phase, Runs: []v1alpha1.RunRecord{{Started: &at}},
+				Profile: &v1alpha1.ProfileStatus{Name: "standard", Hash: of.version}},
+		})
+	}
+	s := catalogueServer(false)
+	s.Cfg, s.Namespace, s.Owned = cfg, "agent-system", func(string) bool { return true }
+	readers := routineReadWriteAccess{reads: map[string]bool{"human:291|acme/docs": true, "human:291|acme/web": true, "human:5|acme/web": true}}
+	held := fake.NewClientBuilder().WithScheme(sch).WithObjects(tasks...).Build()
+	broken := interceptor.NewClient(held, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
+		return errors.New("the cache is not ready")
+	}})
+
+	for name, tc := range map[string]struct {
+		token  string
+		access WriteChecker
+		rooms  client.Client
+		want   string // standard's results
+	}{
+		"a reader of two repositories":           {"human", readers, held, `{"tasks":3,"merged":2}`},
+		"a reader of one":                        {"nonmaint", readers, held, `{"tasks":1,"merged":0}`},
+		"the broker, for the one person it has":  {"system-with-sub", readers, held, `{"tasks":5,"merged":4,"lastChange":{"from":"yours","firstUsed":"2027-01-04T04:00:00Z","before":{"tasks":4,"merged":3},"since":{"tasks":1,"merged":1}}}`},
+		"GitHub does not answer for one of them": {"human", partlyAnswered{readers, "acme/web"}, held, ""},
+		"the tasks cannot be read":               {"human", readers, broken, ""},
+		"there is no reader of tasks":            {"human", readers, nil, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			s.Access, s.Rooms = tc.access, tc.rooms
+			w := getAs(s.Handler(), tc.token, "/v1/workflows")
+			var out struct {
+				Workflows []struct {
+					Name    string          `json:"name"`
+					Results json.RawMessage `json:"results"`
+				} `json:"workflows"`
+			}
+			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK || len(out.Workflows) != 4 {
+				t.Fatalf("%d %s (%v), want the four workflows", w.Code, w.Body, err)
+			}
+			for _, wf := range out.Workflows {
+				want := tc.want
+				if want != "" && wf.Name != "standard" {
+					want = `{"tasks":0,"merged":0}`
+				}
+				if string(wf.Results) != want {
+					t.Errorf("%s: %s, want %s", wf.Name, wf.Results, want)
+				}
+			}
+		})
+	}
+}
--- a/internal/humanapi/workflows_test.go
+++ b/internal/humanapi/workflows_test.go
@@ -11,6 +11,7 @@ import (
 	"testing"
 
 	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
 	"github.com/Smana/maku/internal/fanout"
 	"github.com/Smana/maku/internal/runrequest"
 )
@@ -24,13 +25,14 @@ type fakeWorkflows struct {
 
 func (f *fakeWorkflows) Workflows(_ context.Context, token string) ([]catalogue.Workflow, error) {
 	f.tokens = append(f.tokens, token)
-	return []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, From: map[string]string{"budget": "yours"}}}, f.err
+	return []catalogue.Workflow{{Name: "careful", CeilingUSD: 5.1, Results: &offer.Results{Figures: offer.Figures{Tasks: 3, Merged: 1}},
+		From: map[string]string{"budget": "yours"}}}, f.err
 }
 
 // The factory answers for the reader's own token, and its refusal reaches the page. The one person signed in to the
 // broker alone has none: the broker asks with its own (D33), and never for anyone else.
 func TestWorkflowsRoute(t *testing.T) {
-	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"from":{"budget":"yours"}}]}`
+	const served = `{"workflows":[{"name":"careful","ceilingUSD":5.1,"results":{"tasks":3,"merged":1},"from":{"budget":"yours"}}]}`
 	refused := func(status int, reason string) error { return runrequest.ErrRefused{Status: status, Reason: reason} }
 	for name, tc := range map[string]struct {
 		who   http.Header
--- a/internal/runrequest/stages_test.go
+++ b/internal/runrequest/stages_test.go
@@ -3,15 +3,34 @@
 package runrequest
 
 import (
+	"encoding/json"
 	"errors"
 	"net/http"
 	"net/http/httptest"
 	"reflect"
+	"slices"
+	"strings"
 	"testing"
+	"time"
 
 	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/catalogue/offer"
 )
 
+// Every workflow, with its stages and its results, can be more than the 64 KiB that the other answers have.
+func TestWorkflowsClientReadsOver64KiB(t *testing.T) {
+	want := slices.Repeat([]catalogue.Workflow{{Name: "careful", Description: strings.Repeat("d", 400)}}, 200)
+	body, err := json.Marshal(map[string]any{"workflows": want})
+	if err != nil || len(body) <= maxResponse {
+		t.Fatalf("an answer of %d bytes, %v", len(body), err)
+	}
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
+	defer srv.Close()
+	if got, err := (Factory{URL: srv.URL, HC: srv.Client()}).Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
+		t.Fatalf("%d workflows of %d, %v", len(got), len(want), err)
+	}
+}
+
 // The workflows are read with the caller's own token, and every setting reaches the page under the name the factory
 // gives it; a refusal keeps its reason.
 func TestWorkflowsClient(t *testing.T) {
@@ -23,6 +42,8 @@ func TestWorkflowsClient(t *testing.T) {
 		}
 		_, _ = w.Write([]byte(`{"workflows":[{"name":"careful","description":"Riskier work","ceilingUSD":5.1,"stepUp":"mine","stepUpCeilingUSD":13.6,` +
 			`"escalation":{"notConverged":"mine"},"defaultIn":["acme/api"],"from":{"budget":"yours"},` +
+			`"results":{"tasks":113,"merged":69,"steppedUp":50,"typicalUSD":0.62,"typicalMinutes":40,"lastChange":{"from":"shipped",` +
+			`"firstUsed":"2027-01-03T09:12:44Z","before":{"tasks":93,"merged":57},"since":{"tasks":20,"merged":12}}},` +
 			`"stages":[{"role":"implementer","model":"tier-standard","effort":"high","tier":"standard","privateModel":"tier-light",` +
 			`"checks":true,"stallSteps":80,"from":{"model":"budget"}}]}]}`))
 	}))
@@ -31,6 +52,9 @@ func TestWorkflowsClient(t *testing.T) {
 
 	want := []catalogue.Workflow{{Name: "careful", Description: "Riskier work", CeilingUSD: 5.1, StepUp: "mine", StepUpCeilingUSD: 13.6,
 		Escalation: &catalogue.Escalation{NotConverged: "mine"}, DefaultIn: []string{"acme/api"}, From: map[string]string{"budget": "yours"},
+		Results: &offer.Results{Figures: offer.Figures{Tasks: 113, Merged: 69, SteppedUp: 50, TypicalUSD: 0.62, TypicalMinutes: 40},
+			LastChange: &offer.LastChange{From: offer.FromShipped, FirstUsed: time.Date(2027, 1, 3, 9, 12, 44, 0, time.UTC),
+				Before: offer.Figures{Tasks: 93, Merged: 57}, Since: offer.Figures{Tasks: 20, Merged: 12}}},
 		Stages: []catalogue.WorkflowStage{{Stage: catalogue.Stage{Role: "implementer", Model: "tier-standard", Effort: "high"}, Tier: "standard",
 			PrivateModel: "tier-light", Checks: true, StallSteps: 80, From: map[string]string{"model": "budget"}}}}}
 	if got, err := f.Workflows(t.Context(), "tok"); err != nil || !reflect.DeepEqual(got, want) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/api -run TestAWorkflowsResultsAreTheReadersOwn -count=1
```

Expected, for the reader of two repositories: `standard: null, want {"tasks":3,"merged":2}`.

```bash
go test ./internal/runrequest -run TestWorkflowsClientReadsOver64KiB -count=1
```

Expected: `0 workflows of 200, runrequest: factory: response body too large: over 65536 bytes`.

- [ ] **Step 3: Count what this person can read**

The factory counts only when GitHub answered for every repository. And an answer without results is still a good answer: the page is about the workflows first.

The broker reads at most 64 KiB from most routes. The most workflows a config can hold, with their results, are about 140 KiB, so this route gets its own limit.

````diff
--- a/internal/factory/api/workflows.go
+++ b/internal/factory/api/workflows.go
@@ -3,27 +3,63 @@
 package api
 
 import (
+	"context"
 	"net/http"
+	"slices"
+	"strings"
 
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/stages"
 )
 
 // workflowsRoute is the Workflows page's path: GET /v1/workflows.
 const workflowsRoute = "GET /v1/workflows"
 
-// workflows is GET /v1/workflows: every workflow, with what its stages run on and where each setting comes from, for a
-// caller that reads one of this factory's repositories. It names only the ones they read.
+// workflows is GET /v1/workflows: every workflow, with what its stages run on, where each setting comes from and how it
+// has done, for a human caller that reads one of this factory's repositories. It names and counts only the ones they read.
 func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
 	cfg := s.Cfg.Current()
-	readable, ok, err := s.readableRepositories(w, r, cfg)
+	// Exclude sponsored principals (human_only): workflow results and costs are for human callers only.
+	// Pass the authenticated principal into readableRepositories (or take allowSponsored=false) so Authenticate runs once.
+	readable, ok, err := s.readableRepositories(w, r, cfg, false)
 	switch {
 	case !ok:
 	case len(readable) > 0:
+		out := catalogue.Workflows(cfg, readable)
+		if err == nil { // else GitHub did not answer for a repository: figures without it would read as all of them
+			s.addResults(r.Context(), cfg, readable, out)
+		}
 		w.Header().Set("Cache-Control", "no-store")
-		reply(w, http.StatusOK, map[string][]catalogue.Workflow{"workflows": catalogue.Workflows(cfg, readable)})
+		reply(w, http.StatusOK, map[string][]catalogue.Workflow{"workflows": out})
 	case err != nil:
 		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
 	default:
 		refuse(w, http.StatusNotFound, "not_found")
 	}
 }
+
+// addResults puts on each workflow of list how it has done in the repositories readable (WP2), and nothing when the
+// tasks cannot be read: the page is about the workflows first.
+func (s *Server) addResults(ctx context.Context, cfg *config.Config, readable []string, list []catalogue.Workflow) {
+	reader := s.taskReader()
+	if reader == nil {
+		return
+	}
+	var tasks v1alpha1.TaskList
+	if err := reader.List(ctx, &tasks, client.InNamespace(s.Namespace)); err != nil {
+		if s.Log != nil {
+			s.Log.WarnContext(ctx, "workflow results: tasks unread", "err", err)
+		}
+		return
+	}
+	own := slices.DeleteFunc(tasks.Items, func(t v1alpha1.Task) bool {
+		return !slices.ContainsFunc(readable, func(name string) bool { return strings.EqualFold(name, t.Spec.Repository) })
+	})
+	results := stages.Results(cfg, own)
+	for i := range list {
+		r := results[list[i].Name]
+		list[i].Results = &r
+	}
+}
--- a/internal/runrequest/stages.go
+++ b/internal/runrequest/stages.go
@@ -36,12 +36,16 @@ func (f Factory) Stages(ctx context.Context, accessToken, repository, class stri
 	return out, err
 }
 
-// Workflows is GET /v1/workflows with the caller's token: every workflow, with each setting's origin (WP3).
+// maxWorkflowsResponse bounds GET /v1/workflows: 19 workflows of eight stages, the most a config holds, are about 140 KiB.
+const maxWorkflowsResponse = 256 << 10
+
+// Workflows is GET /v1/workflows with the caller's token: every workflow, with each setting's origin (WP3) and how it
+// has done (WP2).
 func (f Factory) Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error) {
 	var out struct {
 		Workflows []catalogue.Workflow `json:"workflows"`
 	}
-	err := f.call(ctx, http.MethodGet, accessToken, "/v1/workflows", http.NoBody, &out)
+	err := f.callLimit(ctx, http.MethodGet, accessToken, "/v1/workflows", http.NoBody, &out, maxWorkflowsResponse)
 	return out.Workflows, err
 }
 
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/runrequest -count=1
go test ./internal/factory/api ./internal/humanapi -run 'TestAWorkflowsResults|TestWorkflowsRoute|TestCatalogue' -count=1
```

- [ ] **Step 5: Describe the field**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2087,8 +2087,8 @@ The broker proxies this route at `GET /api/stages` for `maku stages`.
 
 ### `GET /v1/workflows`
 
-Every workflow of this factory, the shipped ones first: what each stage's runs get, and where each setting comes
-from (`Cache-Control: no-store`). Its callers are those of [`GET /v1/catalogue`](#get-v1catalogue). One that reads none
+Every workflow of this factory, the shipped ones first: what each stage's runs get, where each setting comes from and
+how the workflow has done (`Cache-Control: no-store`). Its callers are those of [`GET /v1/catalogue`](#get-v1catalogue). One that reads none
 of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub could not be asked.
 
 ```json
@@ -2108,6 +2108,12 @@ of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub c
          "privateModel": "tier-frontier", "from": {"model": "yours", "effort": "yours", "maxRounds": "shipped"}}
       ],
       "defaultIn": ["acme/docs", "acme/web"],
+      "results": {"tasks": 113, "merged": 69, "steppedUp": 45, "steppedUpTo": "careful", "typicalUSD": 0.62, "typicalMinutes": 40,
+                  "lastChange": {"from": "yours", "firstUsed": "2027-01-03T09:12:44Z",
+                                 "before": {"tasks": 93, "merged": 57, "steppedUp": 36, "steppedUpTo": "careful",
+                                            "typicalUSD": 0.63, "typicalMinutes": 41},
+                                 "since": {"tasks": 20, "merged": 12, "steppedUp": 9, "steppedUpTo": "careful",
+                                           "typicalUSD": 0.58, "typicalMinutes": 38}}},
       "from": {"description": "shipped", "budget": "shipped", "stepUp": "shipped", "stages": "shipped"}
     }
   ]
@@ -2123,7 +2129,19 @@ of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub c
   (Maku), `budget` (the model of the run's tier, when nothing names one) or `agent` (the coding agent's own effort). A
   workflow's `budget` gives its ceiling.
 - **`defaultIn`:** the repositories that run the workflow by default, of those the caller can read.
-
+- **`results`:** how the workflow has done in the repositories the caller can read. `tasks` are the ones that ended in
+  this workflow after at least one run, whatever ended them: a task that somebody stopped is one of them. A split is one
+  task. A review or a report has nothing to merge, and is left out. `merged` is how many of them merged, and `steppedIn`
+  how many had failed in another workflow first. `steppedUp` counts the tasks that failed here and moved on: they are not
+  in `tasks`. `steppedUpTo` is where they went, when it is one workflow. `typicalUSD` and `typicalMinutes` are the median
+  of the merged tasks, from ten on: all that one cost, earlier workflow included, and its time from its first run to its
+  merge.
+- **`lastChange`:** the same figures before and since the last change of the workflow's settings, when its tasks record
+  one in their [`status.profile.hash`]({{< relref "/docs/reference/task-crd.md" >}}) and one of them had ended before it.
+  `from` is `yours` for a change of the platform's config and `shipped` for an upgrade of Maku. `firstUsed` is when a task
+  first ran on today's settings, absent until one has.
+
+`results` is left out when the factory cannot read its tasks, or when GitHub does not answer for one of the repositories.
 The broker proxies this route at `GET /api/workflows` for the page at `/workflows`, with its own token under
 `human.mode: local`. It answers `503 stages_unavailable` when the factory does not answer. Without `factoryURL` the page
 and the route are a `404`.
````

```bash
bash hack/docs.sh
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/api internal/runrequest internal/humanapi/workflows_test.go website/content/docs/reference/api.md
git commit -m "feat(api): GET /v1/workflows says how each workflow has done"
```

## Task 5: The page says it in a line

**Files:**
- Create: `web/src/workflow-results.ts`
- Modify: `web/src/workflows-page.ts`, `web/src/app.css`, `web/DESIGN.md`, `website/content/docs/reference/web-ui-settings.md`
- Generated: `internal/humanapi/ui/dist/`
- Test: `web/test/workflow-results.test.ts` (new), `web/test/workflows-page.test.ts`

**Interfaces:**
- Consumes:
  - `results` of `GET /api/workflows`, from task 4
  - `dayText(iso: string, now?: number): string`, `usd(microUSD: number): string` and `grouped(n: number): string` in `web/src/format.ts`, `span(ms: number): string` in `web/src/duration.ts`
- Produces:
  - `interface Figures` and `interface Results extends Figures`, with the JSON's own keys
  - `workflowResults(r: Results | undefined, now?: number): HTMLElement[]`: one paragraph for each line, none when the factory sent no results
  - `Workflow.results?: Results` in `web/src/workflows-page.ts`

- [ ] **Step 1: Write the failing tests**

| When | The line |
|---|---|
| The factory sent no results | Is not there |
| No task has ended | "No task has ended in it yet." |
| Under 20 tasks | No percentage, and "Too few tasks to compare." |
| Under ten merged tasks | No typical cost or time |
| Since a change, under 80 tasks on either side | No percentage for since, and "Too few tasks to compare." |
| More than half of its tasks had failed in another workflow first | "It gets the harder tasks." at the end |

````diff
new file mode 100644
--- /dev/null
+++ b/web/test/workflow-results.test.ts
@@ -0,0 +1,57 @@
+// SPDX-License-Identifier: Apache-2.0
+
+import { describe, expect, it } from "vitest";
+import { workflowResults, type Figures, type Results } from "../src/workflow-results";
+
+const now = Date.parse("2027-02-01T12:00:00Z");
+const firstUsed = "2027-01-03T12:00:00Z";
+const before: Figures = { tasks: 93, merged: 57, steppedUp: 36, steppedUpTo: "careful", typicalUSD: 0.63, typicalMinutes: 41 };
+const since: Figures = { tasks: 20, merged: 12, steppedUp: 9, steppedUpTo: "careful", typicalUSD: 0.58, typicalMinutes: 38 };
+const changed = (over: Partial<NonNullable<Results["lastChange"]>> = {}): Results =>
+  ({ tasks: 113, merged: 69, lastChange: { from: "yours", firstUsed, before, since, ...over } });
+const line1 = "Before: 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min.";
+const since1 = "Since your change, first used on 3 Jan: ";
+const text = (p: HTMLElement) => p.textContent?.replaceAll("\u00a0", " ");
+
+describe("how a workflow has done", () => {
+  it.each<[string, Results | undefined, string[]]>([
+    ["in one line", before, ["57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min."]],
+    ["before and since a change", changed(), [line1, `${since1}12 of 20 merged, 9 more moved on to careful. $0.58, 38 min. Too few tasks to compare.`]],
+    ["with enough tasks on both sides", changed({ since: { ...since, tasks: 80, merged: 52 } }), [line1, `${since1}52 of 80 merged (65%), 9 more moved on to careful. $0.58, 38 min.`]],
+    ["with too few before", changed({ before: { tasks: 79, merged: 40 }, since: { tasks: 90, merged: 50 } }),
+      ["Before: 40 of 79 merged (51%).", `${since1}50 of 90 merged. Too few tasks to compare.`]],
+    ["since an upgrade", changed({ from: "shipped", since: { tasks: 1, merged: 1 } }), [line1, "Since an upgrade, first used on 3 Jan: 1 of 1 merged. Too few tasks to compare."]],
+    ["when no task has run since", changed({ firstUsed: undefined, since: { tasks: 0, merged: 0 } }), [line1, "Since your change: no task has run yet."]],
+    ["when none has ended since", changed({ since: { tasks: 0, merged: 0, steppedUp: 2, steppedUpTo: "careful" } }), [line1, `${since1}none has ended yet, 2 moved on to careful.`]],
+    ["naming a value the first line has not", changed({ before: { tasks: 12, merged: 4 } }),
+      ["Before: 4 of 12 merged.", `${since1}12 of 20 merged, 9 more moved on to careful. Typical cost $0.58, typical time 38 min. Too few tasks to compare.`]],
+    ["with no percentage under 20 tasks", { tasks: 19, merged: 11 }, ["11 of 19 merged. Too few tasks to compare."]],
+    ["with one from 20 on", { tasks: 20, merged: 11 }, ["11 of 20 merged (55%)."]],
+    ["with the one typical value it has", { tasks: 2400, merged: 1200, typicalMinutes: 130 }, ["1,200 of 2,400 merged (50%). Typical time 2 h 10 min."]],
+    ["when they moved on to several", { ...before, steppedUpTo: undefined }, ["57 of 93 merged (61%), 36 more moved on. Typical cost $0.63, typical time 41 min."]],
+    ["when nothing has ended", { tasks: 0, merged: 0 }, ["No task has ended in it yet."]],
+    ["when all moved on", { tasks: 0, merged: 0, steppedUp: 3, steppedUpTo: "careful" }, ["No task has ended in it yet, 3 moved on to careful."]],
+    ["when most of its tasks had failed elsewhere", { tasks: 41, merged: 21, steppedIn: 21 }, ["21 of 41 merged (51%). It gets the harder tasks."]],
+    ["when a few had", { tasks: 42, merged: 21, steppedIn: 21 }, ["21 of 42 merged (50%)."]],
+    ["when the factory did not say", undefined, []],
+  ])("%s", (_, results, want) => {
+    expect(workflowResults(results, now).map(text)).toEqual(want);
+  });
+
+  it("ends the last line with who gets the harder tasks, and puts the merged count alone in bold", () => {
+    const lines = workflowResults({ ...changed(), steppedIn: 100 }, now);
+    expect(lines.map((p) => p.textContent?.endsWith(" It gets the harder tasks."))).toEqual([false, true]);
+    expect(lines.map((p) => [...p.children].map((c) => `${c.tagName} ${c.textContent}`))).toEqual([["STRONG 57 of 93 merged"], ["STRONG 12 of 20 merged"]]);
+  });
+
+  it("keeps a time and a date on one line", () => {
+    const [was, is] = workflowResults(changed(), now).map((p) => p.textContent);
+    expect([was, is]).toEqual([expect.stringContaining("time 41\u00a0min."), expect.stringContaining("used on 3\u00a0Jan:")]);
+  });
+
+  it("sets a workflow's name as text", () => {
+    const [p] = workflowResults({ ...before, steppedUpTo: '<img src="x" onerror="alert(1)">' }, now);
+    expect(p.querySelector("img")).toBeNull();
+    expect(p.textContent).toContain('moved on to <img src="x"');
+  });
+});
--- a/web/test/workflows-page.test.ts
+++ b/web/test/workflows-page.test.ts
@@ -120,6 +120,20 @@ describe("the Workflows page", () => {
     expect(card(app, "quick").querySelector(".workflow-elsewhere")?.textContent).toBe(sentence);
   });
 
+  it("says how each one has done under its stages, and over which repositories", async () => {
+    const results = { tasks: 93, merged: 57, steppedUp: 36, steppedUpTo: "careful" };
+    const [quick, standard, careful, thorough] = answer();
+    const { app } = await page({ workflows: [{ ...quick, results: { tasks: 0, merged: 0 } }, { ...standard, results }, careful, { ...thorough, results }] });
+    const under = (name: string) => [...card(app, name).children].map((c) => `${c.className}: ${seen(c)}`).slice(2, -1);
+    expect(under("quick")).toEqual(["workflow-results: No task has ended in it yet."]);
+    expect(under("standard")).toEqual(["workflow-results: 57 of 93 merged (61%), 36 more moved on to careful."]);
+    expect(under("careful")).toEqual([]); // the factory did not say
+    expect(under("thorough").map((l) => l.split(":")[0])).toEqual(["workflow-results", "workflow-elsewhere"]);
+    expect(app.querySelector(".workflow-legend")?.textContent).toMatch(/ The rest comes with Maku\. Results cover the repositories you can read\.$/);
+    const plain = await page({ workflows: [{ ...quick, results }] });
+    expect(plain.app.querySelector(".workflow-legend")?.textContent).toBe("Results cover the repositories you can read.");
+  });
+
   it("names where a workflow is the default: a link to the one repository, a list of several", async () => {
     const { app } = await page();
     const links = (name: string) => [...card(app, name).querySelectorAll<HTMLAnchorElement>(".workflow-top a")].map((a) => [a.textContent, a.getAttribute("href")]);
````

- [ ] **Step 2: See them fail**

```bash
(cd web && npx vitest run test/workflow-results.test.ts test/workflows-page.test.ts)
```

Expected: `Failed to resolve import "../src/workflow-results" from "test/workflow-results.test.ts". Does the file exist?`, and for the page `expected [] to deeply equal [ Array(1) ]`.

- [ ] **Step 3: Write the line**

The second line names its cost and time only when the first one does not: "$0.58, 38 min" is clear right under "Typical cost $0.63, typical time 41 min". A time and a date never break at the end of a line.

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -369,6 +369,9 @@ boxes on the page's surface (`.stage-box`, 6 px corners), each in the column its
 one hairline runs behind them. Dashed is a stage that runs only where a repository asks for it, and its text
 says so. **yours**, in mono and the link's colour, marks what the platform's config sets; a workflow that is
 all the platform's wears it once, beside its name. The arrow between two cards is where a failed task goes.
+How the workflow has done is a line of text under its stages, two once its settings have changed
+(`web/src/workflow-results.ts`): in the card's own ink, the merged count first and bold, with no colour, no bar
+and no arrow up or down. It states facts and never ranks.
 At 900 px and below the boxes stack in one column. A box is a button: it opens its stage at the foot of the
 card, on the page's surface (`.stage-panel`), one in each card, and a 10 % blue tint marks it.
 
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2873,6 +2873,8 @@ a.workflow-default { display: inline-flex; align-items: center; min-height: var(
 .settings .workflow-next { margin: 4px var(--space-4); font-size: var(--text-small); }
 .settings .workflow-next + .workflow { margin-top: 0; }
 .workflow-next [aria-hidden] { display: inline-flex; align-items: center; gap: 8px; }
+.settings .workflow-results { margin: var(--space-3) 0 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
+.settings .workflow-results + .workflow-results { margin-top: 4px; }
 .workflow-elsewhere { margin: var(--space-3) 0 0; font-size: var(--text-small); }
 .workflow-triage { margin: 0; }
 .yours { font: 500 var(--text-small)/var(--leading-small) var(--font-mono); color: var(--link); }
new file mode 100644
--- /dev/null
+++ b/web/src/workflow-results.ts
@@ -0,0 +1,69 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// How a workflow has done, in one plain line, or two once its settings have changed: facts, and no verdict. The names in
+// it come from a config, so they are set as text.
+
+import { el } from "./controls";
+import { span } from "./duration";
+import { dayText, grouped, usd } from "./format";
+
+// Figures and Results are Go's offer.Figures and offer.Results: the tasks that ended in a workflow, in the repositories
+// the viewer reads.
+export interface Figures {
+  tasks: number; merged: number;
+  steppedIn?: number; // of tasks, how many had failed in another workflow first
+  steppedUp?: number; // how many failed here and moved on: they are not in tasks
+  steppedUpTo?: string; // where they went, when it is one workflow
+  typicalUSD?: number; typicalMinutes?: number; // the median merged task's
+}
+export interface Results extends Figures {
+  lastChange?: { from: string; firstUsed?: string; before: Figures; since: Figures }; // from "shipped": an upgrade's
+}
+
+const PERCENT = 20; // fewer tasks have no percentage
+const COMPARE = 80; // with fewer on either side of a change, even 20 points can be chance
+const TOO_FEW = " Too few tasks to compare.";
+
+const whole = (words: string) => words.replaceAll(" ", "\u00a0"); // never cut at the end of a line
+
+const movedOn = (f: Figures, more = "") =>
+  f.steppedUp ? `, ${grouped(f.steppedUp)}${more} moved on${f.steppedUpTo ? ` to ${f.steppedUpTo}` : ""}` : "";
+
+// counted is f as a line's facts, the merged count first. named is whether its typical values say what they are.
+function counted(f: Figures, percent: boolean, named = true): (string | Node)[] {
+  const typical = [
+    f.typicalUSD ? `${named ? "typical cost " : ""}${usd(f.typicalUSD * 1e6)}` : "",
+    f.typicalMinutes ? `${named ? "typical time " : ""}${whole(span(f.typicalMinutes * 60_000))}` : "",
+  ].filter(Boolean).join(", ");
+  return [
+    el("strong", { textContent: `${grouped(f.merged)} of ${grouped(f.tasks)} merged` }),
+    percent ? ` (${Math.round(100 * f.merged / f.tasks)}%)` : "", movedOn(f, " more"), ".",
+    typical && ` ${typical[0].toUpperCase()}${typical.slice(1)}.`,
+  ];
+}
+
+// workflowResults is how a workflow has done, a paragraph for each line; none when the factory did not say.
+export function workflowResults(r: Results | undefined, now: number = Date.now()): HTMLElement[] {
+  if (!r) return [];
+  const p = (...parts: (string | Node)[]) => {
+    const line = el("p", { className: "workflow-results" });
+    line.append(...parts);
+    return line;
+  };
+  const harder = (r.steppedIn ?? 0) * 2 > r.tasks ? " It gets the harder tasks." : "";
+  const c = r.lastChange;
+  if (!c) {
+    if (!r.tasks) return [p(`No task has ended in it yet${movedOn(r)}.`)];
+    const few = r.tasks < PERCENT;
+    return [p(...counted(r, !few), few ? TOO_FEW : "", harder)];
+  }
+  const few = Math.min(c.before.tasks, c.since.tasks) < COMPARE;
+  const since = !c.firstUsed ? ["no task has run yet."]
+    : !c.since.tasks ? [`none has ended yet${movedOn(c.since)}.`]
+      : [...counted(c.since, !few, !c.before.typicalUSD || !c.before.typicalMinutes), few ? TOO_FEW : ""];
+  const date = c.firstUsed ? `, first used on ${whole(dayText(c.firstUsed, now))}` : "";
+  return [
+    p("Before: ", ...counted(c.before, c.before.tasks >= PERCENT)),
+    p(`Since ${c.from === "shipped" ? "an upgrade" : "your change"}${date}: `, ...since, harder),
+  ];
+}
--- a/web/src/workflows-page.ts
+++ b/web/src/workflows-page.ts
@@ -1,8 +1,8 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// The Workflows page: what each workflow runs, stage by stage, which settings the platform wrote itself, and where a
-// failed task goes next. It changes nothing: workflows live in the platform's config. The names and the descriptions
-// come from there, so they are set as text, never as markup.
+// The Workflows page: what each workflow runs, stage by stage, which settings the platform wrote itself, how it has
+// done, and where a failed task goes next. It changes nothing: workflows live in the platform's config. The names and
+// the descriptions come from there, so they are set as text, never as markup.
 
 import { statePill } from "./badges";
 import { el } from "./controls";
@@ -16,6 +16,7 @@ import { failed, settingsFrame, type CatalogueProfile } from "./settings";
 import { read } from "./settings-api";
 import { loadingSkeleton } from "./states";
 import type { ThemeController } from "./theme";
+import { workflowResults, type Results } from "./workflow-results";
 import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "./workflow-words";
 
 // Stage and Workflow are GET /api/workflows's shapes (Go's offer.WorkflowStage and offer.Workflow). from is where each
@@ -29,6 +30,7 @@ export interface Workflow extends Pick<CatalogueProfile, "stepUp" | "stepUpCeili
   name: string; description?: string; ceilingUSD: number;
   stages?: Stage[]; // in the order they run, the judge as one of its own; none where triage chooses them
   defaultIn?: string[]; // only the repositories the viewer reads
+  results?: Results;
   from: Record<string, string>;
 }
 
@@ -170,8 +172,8 @@ function arrow(w: Workflow, below: string | undefined): string {
   return w.escalation?.outOfBudget === below && w.escalation.notConverged === below ? "if it runs out of budget or rounds" : "";
 }
 
-// workflowCard is one workflow's row: its name and what it may spend, its stages, where a failed task goes when that is
-// not the workflow below, and under them the stage that is open.
+// workflowCard is one workflow's row: its name and what it may spend, its stages, how it has done, where a failed task
+// goes when that is not the workflow below, and under them the stage that is open.
 function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
   const card = el("section", { className: "workflow" });
   card.dataset.workflow = w.name;
@@ -191,6 +193,7 @@ function workflowCard(w: Workflow, elsewhere: boolean): HTMLElement {
     ol.append(...stages.map((s, i) => stageItem(w, s, stages.slice(0, i), panel)));
     card.append(ol);
   } else card.append(el("p", { className: "workflow-triage", textContent: "Triage chooses its stages for each task." }));
+  card.append(...workflowResults(w.results));
   const next = nextWorkflow(w);
   if (next && elsewhere) {
     const p = el("p", { className: "workflow-elsewhere" });
@@ -215,10 +218,10 @@ function page(workflows: Workflow[]): Node[] {
     p.append(short, el("span", { className: "sr-only", textContent: nextWorkflow(w) }));
     out.push(p);
   }
-  if (!out.some((e) => e.querySelector(".yours"))) return out;
   const legend = el("p", { className: "workflow-legend" });
-  legend.append(mark(), " marks a setting from your platform's config. The rest comes with Maku.");
-  return [legend, ...out];
+  if (out.some((e) => e.querySelector(".yours"))) legend.append(mark(), " marks a setting from your platform's config. The rest comes with Maku.");
+  if (workflows.some((w) => w.results)) legend.append(legend.hasChildNodes() ? " " : "", "Results cover the repositories you can read.");
+  return legend.hasChildNodes() ? [legend, ...out] : out;
 }
 
 // mountWorkflows renders the page. Its address may name a workflow, and a stage to open:
````

- [ ] **Step 4: Explain it, build, and see everything pass**

````diff
--- a/website/content/docs/reference/web-ui-settings.md
+++ b/website/content/docs/reference/web-ui-settings.md
@@ -67,7 +67,7 @@ bookmarks redirect client-side to `/system` and `/policies*`.
 | Page | Shows |
 |---|---|
 | `/system` | The **Environment** panel printing broker and factory Maku versions (flagging version skew), factory name, namespace, sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting, and install notices from `GET /api/install` ([light](/images/web-ui/settings-env-1280-light.png), [dark](/images/web-ui/settings-env-1280-dark.png)), followed by **Workflows** (with a factory: the way to [the Workflows page](#workflows-page)), **Accounts** (who you are signed in as, whether your GitHub account is linked, and links to `/link/github` and `/link/slack`) and, when `human.recommendations` is on, **Recommendations** switches (toggling the post-task question and the start-form tip via `PUT /api/advice/switches`) |
-| `/workflows` | What each workflow runs, stage by stage, which settings are yours, and where a failed task goes next ([The Workflows page](#workflows-page)) |
+| `/workflows` | What each workflow runs, stage by stage, which settings are yours, how it has done, and where a failed task goes next ([The Workflows page](#workflows-page)) |
 | `/policies` | One row per repository, the one whose policy is closest to going live first and any that cannot be read last: live and shadow policies, pull requests merged on their own and after approval over 30 days, and the next step of the closest policy. Reports are read four at a time and each row fills in alone (`…` until then). A row opens to its policies: mode, agreed decisions with a bar (`4 of 20`), wrong calls, rollback drill and next step; policies with nothing counted fold under **No evidence yet (N)**. A refused binding shows as a word on the row and in full inside it. The policy catalog below links each reusable policy by what it allows and how many repositories use it |
 | `/policies/<owner>/<name>` | A repository's five tabs — **Policies** (default), **Decisions** (`?tab=decisions`), **Edit** (`?tab=edit`), **Skills** (`?tab=skills`), and **Suggestions** (`?tab=suggestions`). On **Policies**: one line when the repository is **Connected and valid**, else a chip per problem in words, a refused binding's field and fix, and the hardening readiness with who can see more. **Repository and merge settings** folds what serves it. Then a row per policy, the closest to going live first: what it merges in plain words, mode, progress, next step. It opens to the rest: raw patterns behind **Show raw file patterns**, statistics under **How sure is this?**, what blocks its promotion, each command with **Copy**. `#class-<policy>` opens one. Folds below say once what holds for every policy: the modes, **Workflows (N)**, **Protected paths (N)**, the factory's guardrails, how confidence is calculated ([light](/images/web-ui/policy-repository-1280-light.png), [dark](/images/web-ui/policy-repository-1280-dark.png)) |
 | `/policies/<owner>/<name>?tab=decisions` | The recent decisions, read when the tab opens, one row per pull request and ten at a time: its latest outcome (the others folded, with a link to everything recorded), policy (linked to its card), deciding criterion with measured files and lines (plus **Create approval rule** on human-held decisions), and age; and a field to open one pull request's timeline |
@@ -135,6 +135,21 @@ opened (`/workflows?workflow=careful&stage=reviewer`).
 | `follows the budget` | Nothing names a model: the workflow's budget gives its size |
 | `the agent's own` | Nothing sets an effort: the coding agent uses its own |
 
+Under the stages, a line says how the workflow has done: `57 of 93 merged (61%), 36 more moved on to careful. Typical
+cost $0.63, typical time 41 min.` It covers the repositories you can read, so two people may see different numbers.
+
+| In the line | Means |
+|---|---|
+| `57 of 93 merged` | 93 tasks ended in this workflow after at least one run, and 57 of them merged. The 93 include the tasks that somebody stopped. A split is one task. A review or a report has nothing to merge, and is left out |
+| `36 more moved on to careful` | They failed here and went on to the next workflow. They count there, not here |
+| `Typical cost`, `typical time` | The median of the merged tasks, from ten on: all that one cost, and the time from its first run to its merge. Both include what a task did in another workflow before it moved on to this one, so `careful` by itself costs less |
+| `Before`, then `Since your change` or `Since an upgrade` | The workflow's own settings changed: in your platform's config, or with a release of Maku. The date is the first run on the new settings. Another model for a budget (`tiers`) is not such a change, and neither is a new model behind the same name |
+| `Too few tasks to compare` | Fewer than 20 tasks, or fewer than 80 on one side of a change, where even 20 points of difference can be chance. The line then has no percentage |
+| `It gets the harder tasks` | More than half of its tasks had failed in another workflow first |
+
+The [public record]({{< relref "/docs/concepts/record.md#by-workflow" >}}) counts a task in the workflow it **started**
+in, so its numbers differ.
+
 ### A policy's page, in words
 
 A policy's page opens with the sentence the factory builds about it: what it merges without you,
````

```bash
(cd web && npx tsc --noEmit && npx vitest run test/workflow-results.test.ts test/workflows-page.test.ts test/one-form.test.ts test/surfaces.test.ts && npm run build)
bash hack/docs.sh
bash hack/vocabulary.sh
```

- [ ] **Step 5: Look at it, on a phone too**

This makes a throwaway page with canned answers, outside the repository, and a script that opens it in light, in dark and 390 px wide. It needs Chromium for Playwright 1.56.0: `uv run --no-project --with playwright==1.56.0 playwright install chromium` fetches it if it is missing.

```bash
seen="${TMPDIR:-/tmp}/maku-seen"; mkdir -p "$seen/site"
cat > "$seen/seen.ts" <<'TS'
// The Workflows page with canned answers, and no broker. ?results= is changed, one (nothing changed yet) or none (an older factory).
import { applyTheme, initTheme } from "./src/theme";
import type { Figures, Results } from "./src/workflow-results";
import { mountWorkflows, type Stage, type Workflow } from "./src/workflows-page";

const asked = new URLSearchParams(location.search), which = asked.get("results");
const stage = (role: string, over: Partial<Stage> = {}): Stage =>
  ({ role, model: "agent-default", effort: "high", tier: "standard", from: { model: "budget", effort: "agent" }, ...over });
const implementer = stage("implementer", { checks: true }), reviewer = stage("reviewer", { rounds: 2 });
const from = { description: "shipped", budget: "shipped", stepUp: "shipped", stages: "shipped" };
const before: Figures = { tasks: 93, merged: 57, steppedUp: 36, steppedUpTo: "careful", typicalUSD: 0.63, typicalMinutes: 41 };
const since: Figures = { tasks: 20, merged: 12, steppedUp: 9, steppedUpTo: "careful", typicalUSD: 0.58, typicalMinutes: 38 };
const firstUsed = `${new Date().getFullYear()}-01-03T12:00:00Z`;
const long = "changes-to-the-payment-service-that-need-two-security-reviews";
const results: Record<string, Results> = {
  quick: { tasks: 12, merged: 9, steppedUp: 2, steppedUpTo: "standard" },
  standard: which === "one" ? before : { tasks: 113, merged: 69, steppedUp: 45, steppedUpTo: "careful", lastChange: { from: "yours", firstUsed, before, since } },
  careful: { tasks: 41, merged: 26, steppedIn: 33, typicalUSD: 2.14, typicalMinutes: 112 },
  [long]: { tasks: 1180, merged: 802, steppedUp: 240, steppedUpTo: long, lastChange: { from: "shipped", firstUsed,
    before: { ...before, tasks: 1000, merged: 701, steppedUp: 200, steppedUpTo: long }, since: { ...since, tasks: 180, merged: 101, steppedUp: 40, steppedUpTo: long } } },
};
const workflows: Workflow[] = [
  { name: "quick", description: "One implementer. For changes a check can verify.", ceilingUSD: 5.1, stepUp: "standard", stepUpCeilingUSD: 5.1, from, stages: [implementer] },
  { name: "standard", description: "An implementer and a reviewer. The default.", ceilingUSD: 5.1, stepUp: "careful", stepUpCeilingUSD: 13.6, from, defaultIn: ["acme/api"],
    stages: [implementer, { ...reviewer, model: "gemini-standard", effort: "medium", from: { model: "yours", effort: "yours" } }] },
  { name: "careful", description: "Planned first, judged before review. For wide or unclear tasks.", ceilingUSD: 13.6, from,
    stages: [stage("scoper", { maxParts: 4 }), implementer, { role: "judge", model: "tier-light", rounds: 2, from: {} }, reviewer] },
  { name: long, description: "Two reviews.", ceilingUSD: 13.6, from: { description: "yours", stages: "yours" }, stages: [implementer, stage("security-reviewer"), reviewer] },
].map((w) => ({ ...w, results: which === "none" ? undefined : results[w.name] }));

const get = (async (path: RequestInfo | URL) =>
  String(path) === "/api/workflows" ? new Response(JSON.stringify({ workflows })) : new Response("{}", { status: 404 })) as typeof fetch;
const theme = initTheme();
applyTheme(asked.get("theme") === "dark" ? "dark" : "light");
void mountWorkflows(document.getElementById("app")!, get, theme);
TS
cat > "$seen/seen.html" <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/assets/app.css">
<body><div id="app"></div><script type="module" src="/seen.js"></script></body>
</html>
HTML
cat > "$seen/look.py" <<'PY'
# look.py <folder> <results>: the page in light, in dark and on a phone, with a screenshot of each.
import sys
from playwright.sync_api import sync_playwright

folder, results = sys.argv[1:]
with sync_playwright() as p:
    browser = p.chromium.launch()
    for name, width, height, theme in [("light", 1280, 900, "light"), ("dark", 1280, 900, "dark"), ("phone", 390, 844, "light")]:
        page = browser.new_page(viewport={"width": width, "height": height})
        page.goto(f"http://127.0.0.1:4198/seen.html?theme={theme}&results={results}")
        page.wait_for_selector(".workflow")
        if name == "light":
            for card in page.locator(".workflow").all():
                for line in card.locator(".workflow-results").all_text_contents():
                    print(f"{results}, {card.get_attribute('data-workflow')[:20]}: {line}")
        assert not page.evaluate("document.documentElement.scrollWidth > innerWidth"), f"{results}, {name}: the page scrolls sideways"
        page.screenshot(path=f"{folder}/{results}-{name}.png", full_page=True)
    browser.close()
PY
cat > "$seen/look.sh" <<'SH'
# From the repository's root: look.sh <results>... It serves the built bundle's styles.
set -euo pipefail
seen=$(cd "$(dirname "$0")" && pwd)
cd web
npx esbuild --loader=ts --bundle --format=esm --target=es2022 --log-level=warning --outfile="$seen/site/seen.js" < "$seen/seen.ts"
cp -r ../internal/humanapi/ui/dist/. "$seen/seen.html" "$seen/site/"
SERVE_ROOT="$seen/site" PORT=4198 node preview/serve.mjs >/dev/null & trap "kill $!" EXIT
sleep 1
for results in "$@"; do uv run --quiet --no-project --with playwright==1.56.0 python "$seen/look.py" "$seen" "$results"; done
SH
bash "$seen/look.sh" changed one none
```

Expected: no error about a sideways scroll, and these lines among the ones it prints:

```text
changed, quick: 9 of 12 merged, 2 more moved on to standard. Too few tasks to compare.
changed, standard: Before: 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min.
changed, standard: Since your change, first used on 3 Jan: 12 of 20 merged, 9 more moved on to careful. $0.58, 38 min. Too few tasks to compare.
changed, careful: 26 of 41 merged (63%). Typical cost $2.14, typical time 1 h 52 min. It gets the harder tasks.
one, standard: 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min.
```

Then open the pictures in `${TMPDIR:-/tmp}/maku-seen`:

- `changed-light.png` and `changed-dark.png`: the line is plain text under the stages, in the card's own ink, and only the merged count is bold.
- `changed-phone.png`: the lines wrap, a time stays with its unit, and the long name breaks. The bar across the page is where the first screen ends.
- `one-light.png`: `standard` has one line, without "Before".
- `none-light.png`: a page from an older factory. No line, no gap, and nothing says "Results" above the workflows.

Remove it all once you have looked:

```bash
rm -r -- "${TMPDIR:-/tmp}/maku-seen"
```

- [ ] **Step 6: Commit**

```bash
git add web/src web/test web/DESIGN.md internal/humanapi/ui/dist website/content/docs/reference/web-ui-settings.md
git commit -m "feat(web): say how each workflow has done"
```

## Task 6: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat: the Workflows page says how each workflow has done`

Description:

> The Workflows page showed what each workflow runs, and not what comes out of it. Each one now has a line: "57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min."
>
> Once you change a workflow, or an upgrade does, it has two lines: before, and since. With too few tasks to tell, the page says so instead of a percentage.
>
> - **What counts:** every task that ended after at least one run, in the workflow it ended in. A task that failed and moved on counts in the next one. Reviews and reports have nothing to merge, so they are left out.
> - **Whose tasks:** those of the repositories you can read. Two people may see different numbers.
> - **What a change is:** one of the workflow's own settings. Another model for a budget, or a new model behind the same name, is not one.
>
> `GET /v1/workflows` and `GET /api/workflows` have a new field on each workflow, `results`. A `Task` has one new status field, `status.profile.stepUp.fromHash`. Nothing is stored elsewhere, and there is no migration. With an older factory, the page shows no line.

- [ ] **Step 3: Try it on the platform**

After the deploy, open **System**, then **Workflows**, as someone who reads every repository. Count one workflow by hand:

```bash
kubectl get tasks.maku.ogenki.io -A -o json | jq -r '
  [.items[] | select(.status.profile.name == "careful" and .status.outcome and .status.runs and (.spec.parent | not))
   | select(.spec.template | IN("review", "investigate") | not) | .status.outcome] | group_by(.)[] | "\(length) \(.[0])"'
```

The first number of the line for `careful` is `accepted` plus `merged_human`, and the second is the sum of all.

Then let one small task end in `standard`. Change one setting of `standard` in the `Factory` object, such as the reviewer's effort, and start another task. Once it runs, `standard` has a second line: "Since your change, first used on", with today's date.

## Deviations and choices

| Point | What the plan does |
|---|---|
| "It gets the harder tasks" | The line says it when more than half of the workflow's tasks had failed in another one first, matching the design. On the public record of 23 December, no task of `standard` had failed in `quick`, and 36 of the 42 in `careful` had failed in `standard` |
| The typical cost of `careful` | It is what its tasks cost, so it includes their runs in `standard` before they moved on. `careful` by itself costs less, and the reader page says so |
| Where a task moved on to | It comes from the tasks, not from today's `stepUp`, so it stays true after somebody changes that. When they went to several workflows: "36 more moved on" |
| The date | "3 Jan", with the year when it is not this year's: the one form that the web UI has |
| Bold | The merged count, on both lines. The design's example has the label in bold |
| No percentage since a change | Until both sides have 80 tasks. The design's own example, 12 of 20, has none |
| A change before which nothing had ended | The line shows no change, and no "Before" |
| A task that somebody stopped | It counts as not merged. Of 46 tasks that people cancelled or discarded on public repositories, 31 had already failed. Without the stopped ones, the rate read 68% instead of 50% |
| A split | One task. It merged when all its parts did |
| How far back | All tasks. Maku deletes no `Task`, and a window would leave small platforms with too few |
| GitHub does not answer for one repository | No results at all, and the rest of the page as usual |
| Results above the workflows | One sentence says what they cover. Without it, two people would wonder why their numbers differ |
| What is not a change | The version covers the workflow's own settings. It does not cover the model of a budget (`tiers`), nor what a model's name points to at the gateway. Each run records the models that answered (`provenance.servedModels`), so a later plan can show both |
| Tasks from before v0.68.0 | They recorded no version. They count, by their date |
| `maku stages` | Its numbers differ: it counts by policy, over the last tasks |
| The broker's limit | 256 KiB for this route. At 64 KiB, the page would say that the workflows cannot be read, for a config near the most it can hold |
