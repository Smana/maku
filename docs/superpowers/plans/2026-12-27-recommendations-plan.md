# Recommendations, Stage 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** When a task goes badly for the person who asked for it, Maku asks one optional question, offers one tip for next time, and keeps the history behind a bell.

**Architecture:** `internal/advice` holds the rules and the catalogue: pure functions over a room's facts, with no model. The factory adds four small facts to what it already posts. The broker keeps answers, tips and switches in three tables and answers for the caller only. Nothing runs in the background: a task is judged when the person who started it opens its room.

**Tech Stack:** Go 1.27 (stdlib `testing`), Postgres with Atlas, TypeScript with no framework (vitest), Helm.

**Spec:** [Recommendations](../specs/2026-12-27-recommendations-design.md), stage 1 (R1 to R10)

**When:** from April 2027, or sooner if an adopter asks. Stages 2 and 3 get their own plans, after the gate at the end of this one.

## Global Constraints

- It is a bonus: one line at the end of a bad task, one line at the next start, one icon. No popup, no page, no navigation entry, no number on the bell.
- Only the person who started the task sees the question and the tip. No route takes a name. Sponsored callers get nothing.
- The question, the answer and the tip never reach GitHub, a room's log, a log line, a trace or a metric label.
- No model and no tokens.
- `line` is at most 120 characters, `insert` at most 60, both plain text.
- `human.recommendations.enabled` is on unless `false`. Off: no route, no icon, no row written.
- Tips are deleted 90 days after their last change. Answers go with their room.
- The broker is upgraded before the factory: it refuses a fact it does not know.
- Every commit that changes `web/src` also commits the built bundle: run `npm run build` in `web/`, then `git add internal/humanapi/ui/dist`.
- New Go files start with `// SPDX-License-Identifier: Apache-2.0`. `task check` passes before every pull request.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

| Checked, on `d764b906` | Result |
|---|---|
| Tasks 1 and 2: tests of `internal/advice`, `internal/envelope`, `internal/factory/forge` | Pass |
| Task 1: the facts, merge and provenance tests of `internal/factory/reconciler` | Pass |
| **Not built, not run** | Tasks 3 to 8. Their code is a draft: compile it, and expect small corrections |

This plan is built months after it is written. Before Task 1, check that the names under each **Consumes** still exist, and take the migration's timestamp from the day.

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| A | `feat/advice-rules` | `feat(factory): say what a finished task's request had, and add the tips catalogue` | 1, 2 | The plans for rules and for defaults, merged |
| B | `feat/advice-broker` | `feat(broker): ask what went wrong, and keep one tip` | 3, 4, 5 | A |
| C | `feat/advice-web` | `feat(web): one question, one tip and a bell` | 6, 7, 8 | B |

## Requirements → Task

| Spec | Task |
|---|---|
| R1 signals | 1 (facts), 2 (judging) |
| R2 who | 4 |
| R3 the question | 4, 6 |
| R4 the catalogue | 2, 4 (turning entries off) |
| R5 the line in the room | 6 |
| R6 the line at the start | 5, 7 |
| R7 quiet | 3, 4, 5, 8 |
| R8 the bell | 8 |
| R9 privacy | 3, 4 |
| R10 what is measured | 4 |

---

## Pull request A: facts and rules

### Task 1: The factory says what a tip is chosen by

**Files:**

- Modify: `internal/envelope/payloads.go`, `internal/factory/forge/{forge,github}.go`, `internal/factory/reconciler/{facts,merge,audit}.go`, `api/factory/v1alpha1/task_types.go`
- Generate: the Task CRD, with `task crd:gen`
- Test: `internal/factory/reconciler/{facts,merge}_test.go`

**Interfaces:**

- Consumes: `issuebody.ParseScope(text).Empty()`, `issuebody.Acceptance(text)`, `(*Reconciler).factoryMade`, `pushedUntilDeleted`.
- Produces: `envelope.TaskFacts.Request *RequestFact{Scope, Acceptance bool}`, `envelope.PRFact.HumanCommits bool`, `envelope.PRFact.ChangedFiles int`; `PullRequestRef.Edited`, `PullRequestRef.ChangedFiles`.

Three things to keep:

- A task the evaluation does not count still completes when GitHub's branch record is down, and still counts no `human_commit`. So its answer goes to `Edited`, which only the facts read.
- **API budget impact of `mergedHumanCommits`:** on `main` (R39), `!evaluated(t)` returns `nil` with 0 broker and 0 GitHub calls. Calling `r.humanCommits` for unevaluated merges (`merge.go:71`, `merge.go:1535`, `implement.go:1623`, all gated on `pr.State == "MERGED"`, never during open-PR polling) adds **1 broker `roomTail` read + 0–2 paginated GitHub API calls** (`PullRequestCommits` only if `reported == pr.HeadSHA`, and `BranchActivity` only if `factoryCommits` returns true) once per unevaluated merged PR. Guarding `if ref.HumanCommits || ref.Edited || adoptedTask(t)` avoids repeating those reads on reconcile retries after `end`. Because the factory does not read the broker's `human.recommendations.enabled` switch, these reads run for every unevaluated merge. In `merge_test.go`, `TestANoProfileMergeCompletesAsOnMain` still passes its assertions (because `SetCommitsTruncated` stops before `BranchActivity` and `!evaluated(t)` swallows `err`), **but its comment** (*"no commit list, no branch record"*) must be updated to reflect the best-effort `Edited` read.
- **`Request` gating without dropping PR-less escalated tasks:** `factsOf` populates `f.Request` whenever `t.Spec.Text != ""` (outside the `if pr := t.Status.PullRequest` block), so tasks that escalate (`budget-task`/`stalled`) before opening a PR or with 0 changed files still carry `Request: {Scope, Acceptance}`. To preserve `TestAnUpgradeLeavesAnEndedTasksFactsAlone` (in `facts_retained_test.go`, which pins `factsKey` for `retainedTask` with `tk.Spec.Text = "# title"` and `tk.Status.PullRequest = nil` in `PhaseDone`/`PhaseEscalated`), `factsKey` strips `f.Request = nil` when `ended` — the same idiom already used for `f.Plan`, `f.Parent`, `f.Policy`, `f.Source` and `f.Routine`. Because `t.Spec.Text` is immutable after intake and an ending transition changes `Phase`, new/ending tasks still post `f.Request` while retained pre-upgrade ended tasks keep their exact pinned hashes and post nothing. (Tasks that ended with a PR before the upgrade keep `ChangedFiles: 0` and `Edited: false`, both `omitempty`, so their hashes stay unchanged too.)

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/factory/reconciler/facts_test.go b/internal/factory/reconciler/facts_test.go
--- a/internal/factory/reconciler/facts_test.go
+++ b/internal/factory/reconciler/facts_test.go
@@ -56,6 +56,21 @@ func TestFactsOfATaskWithARunAndAPR(t *testing.T) {
 	}
 }
 
+// What a tip is chosen by: which parts the request had, how large the change was, and whether a person
+// changed it. The request's text stays out.
+func TestFactsCarryWhatATipReads(t *testing.T) {
+	task := awaiting()
+	task.Spec.Text = "# Fix the login page\n\n## Scope\n- Touches: web/login.ts\n"
+	task.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/acme/web/pull/12", ChangedFiles: 14, Edited: true}
+	f := factsOf(task)
+	if f.Request == nil || !f.Request.Scope || f.Request.Acceptance || f.PR.ChangedFiles != 14 || !f.PR.HumanCommits {
+		t.Fatalf("facts %+v, pull request %+v", f.Request, f.PR)
+	}
+	if err := f.Validate(); err != nil {
+		t.Fatalf("invalid: %v", err)
+	}
+	// An escalated task with no PR still carries Request, while an ended task's factsKey strips it so
+	// TestAnUpgradeLeavesAnEndedTasksFactsAlone stays green.
+	noPR := awaiting()
+	noPR.Spec.Text = task.Spec.Text
+	noPR.Status.Phase, noPR.Status.Reason, noPR.Status.PullRequest = v1alpha1.PhaseEscalated, "budget-task", nil
+	fn := factsOf(noPR)
+	if fn.Request == nil || !fn.Request.Scope || fn.Request.Acceptance || fn.PR != nil {
+		t.Fatalf("escalated task without PR: %+v, PR %+v", fn.Request, fn.PR)
+	}
+	bare := fn
+	bare.Request = nil
+	if factsKey(fn) != factsKey(bare) {
+		t.Fatal("ended task factsKey must strip Request")
+	}
+}
+
 // The issue's title is the snapshot's first line ("# title"), bounded; a snapshot without one
 // has none.
 func TestFactsCarryTheIssueTitle(t *testing.T) {
diff --git a/internal/factory/reconciler/merge_test.go b/internal/factory/reconciler/merge_test.go
--- a/internal/factory/reconciler/merge_test.go
+++ b/internal/factory/reconciler/merge_test.go
@@ -1619,6 +1619,20 @@ func TestANoProfileMergeCompletesAsOnMain(t *testing.T) {
 	}
 }
 
+// The room's facts still say that a person changed it, when the read answers, and how large it was.
+func TestANoProfileMergeSaysWhetherAPersonChangedIt(t *testing.T) {
+	g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
+	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "m1", MergedAt: now,
+		HeadRef: "agent/3buqdlot", HeadSHA: "a-person-pushed-this", Author: "Smana", ChangedFiles: 14})
+	got := g.reconcile(t, "3buqdlot", 1)
+	if pr := got.Status.PullRequest; got.Status.Phase != v1alpha1.PhaseDone || pr.HumanCommits || !pr.Edited || pr.ChangedFiles != 14 {
+		t.Fatalf("%s %s %+v", got.Status.Phase, got.Status.Reason, pr)
+	}
+	if got := interventions(g.metrics.recorded); len(got) != 0 {
+		t.Fatalf("no profile, no human_commit: %v", got)
+	}
+}
+
 // A human pushes and merges between two reconciles: the merged pull request is read by the gate's
 // provenance, never by who merged it: the room's reported head, every commit's Agent-Run claim, and
 // every push the agents App's in GitHub's record of the branch, read past the deletion that follows
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler -run 'ATipReads|WhetherAPerson'`
Expected: build failure, unknown field `ChangedFiles`

- [ ] **Step 3: Add the facts**

```diff
diff --git a/api/factory/v1alpha1/task_types.go b/api/factory/v1alpha1/task_types.go
--- a/api/factory/v1alpha1/task_types.go
+++ b/api/factory/v1alpha1/task_types.go
@@ -1444,6 +1444,14 @@ type PullRequestRef struct {
 	// HumanCommits is never cleared: one human commit makes the merge merged_human, not accepted.
 	// +optional
 	HumanCommits bool `json:"humanCommits,omitempty"`
+	// Edited is HumanCommits for a merge the evaluation does not count: read at best effort for the
+	// room's facts alone, never for an outcome.
+	// +optional
+	Edited bool `json:"edited,omitempty"`
+	// ChangedFiles is how many files the pull request changed when it ended.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	ChangedFiles int `json:"changedFiles,omitempty"`
 	// MergedHow says who judged the merge the merger made (human path AM1): "class", the class's
 	// own conditions (AutoMerged), or "approved", a maintainer's approval of the head, named in
 	// ApprovedBy. Empty for a merge the merger did not make.
diff --git a/internal/envelope/payloads.go b/internal/envelope/payloads.go
--- a/internal/envelope/payloads.go
+++ b/internal/envelope/payloads.go
@@ -611,10 +611,12 @@ const MaxProgressNote = 280
 // TaskFacts are what the factory knows about a room's task, written as state_changed{kind:task}
 // so the room summary depends on the room log alone.
 type TaskFacts struct {
-	Phase  string      `json:"phase"`
-	Reason string      `json:"reason,omitempty"`
-	Run    *RunFact    `json:"run,omitempty"`
-	Budget *BudgetFact `json:"budget,omitempty"`
+	Phase  string `json:"phase"`
+	Reason string `json:"reason,omitempty"`
+	// Request is what the request said beside its text, which never enters the facts. Nil: not known.
+	Request *RequestFact `json:"request,omitempty"`
+	Run     *RunFact     `json:"run,omitempty"`
+	Budget  *BudgetFact  `json:"budget,omitempty"`
 	// Spend is the task's dollars, beside Budget's tokens (BudgetFact is unchanged).
 	Spend *SpendFact `json:"spend,omitempty"`
 	// SpendFinal is CD23: the Spend beside it is the task's last figure — priced again after the
@@ -889,6 +891,12 @@ type IssueFact struct {
 	LabelledBy string `json:"labelledBy,omitempty"`
 }
 
+// RequestFact is which parts of a good request a task's own had.
+type RequestFact struct {
+	Scope      bool `json:"scope,omitempty"`      // it says what to touch, or what to leave alone
+	Acceptance bool `json:"acceptance,omitempty"` // it says how to check the result
+}
+
 // PRFact is a GitHub pull request linked to a task.
+// Note: when rebasing onto the better-defaults plan, PRFact also carries LookFirst []string after
+// MergedBy; place HumanCommits and ChangedFiles after it.
 type PRFact struct {
 	Number     int      `json:"number"`
@@ -909,6 +917,11 @@ type PRFact struct {
 	// MergedBy is who merged it, a GitHub login; the factory's own merger is "<slug>[bot]", and the
 	// policy facts' mergedHow says on what ground it merged. Empty: not merged, or not known.
 	MergedBy string `json:"mergedBy,omitempty"`
+	// HumanCommits: a person pushed a commit of their own to it, or updated its branch, which GitHub
+	// does not tell apart.
+	HumanCommits bool `json:"humanCommits,omitempty"`
+	// ChangedFiles is how many files it changes, 0 when not known.
+	ChangedFiles int `json:"changedFiles,omitempty"`
 }
 
 // Why a shown approval is stale (PRFact.ApprovalStale): it is of an older commit than the head, or
@@ -998,6 +1011,8 @@ func (f TaskFacts) Validate() error {
 		return fmt.Errorf("task facts: runs are at most %d, got %d", MaxRuns, len(f.Runs))
 	case f.Issue != nil && !githubURL.MatchString(f.Issue.URL):
 		return errors.New("task facts: the issue URL is a github.com issue")
+	case f.PR != nil && f.PR.ChangedFiles < 0:
+		return errors.New("task facts: changedFiles is not negative")
 	case f.PR != nil && !githubURL.MatchString(f.PR.URL):
 		return errors.New("task facts: the PR URL is a github.com pull request")
 	case f.PR != nil && !ValidCommit(f.PR.Head):
diff --git a/internal/factory/forge/forge.go b/internal/factory/forge/forge.go
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -242,9 +242,11 @@ type PR struct {
 	// Additions and Deletions are the pull request's line counts from GraphQL.
 	Additions int
 	Deletions int
-	Labels    []string
-	Reviews   []Review
-	Comments  []Comment
+	// ChangedFiles is how many files it changes, from GraphQL.
+	ChangedFiles int
+	Labels       []string
+	Reviews      []Review
+	Comments     []Comment
 }
 
 // ChangedLines is the pull request's total changed lines (additions plus deletions).
diff --git a/internal/factory/forge/github.go b/internal/factory/forge/github.go
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -1278,6 +1278,7 @@ func (g *GitHub) PullRequest(ctx context.Context, number int) (PR, error) {
 				IsDraft          bool `graphql:"isDraft"`
 				Additions        int
 				Deletions        int
+				ChangedFiles     int
 				BaseRefName      string
 				HeadRefName      string
 				HeadRefOid       string
@@ -1346,7 +1347,7 @@ func (g *GitHub) PullRequest(ctx context.Context, number int) (PR, error) {
 		BaseRef: p.BaseRefName, HeadRef: p.HeadRefName, HeadSHA: p.HeadRefOid, CrossRepository: p.IsCrossRepo,
 		ReviewsTruncated: p.Reviews.PageInfo.HasPreviousPage, LabelsTruncated: p.Labels.PageInfo.HasNextPage,
 		MergedBy: p.MergedBy.login(), AutoMerge: p.AutoMergeRequest != nil,
-		Additions: p.Additions, Deletions: p.Deletions}
+		Additions: p.Additions, Deletions: p.Deletions, ChangedFiles: p.ChangedFiles}
 	if p.MergeCommit != nil {
 		out.MergeCommitSHA = p.MergeCommit.Oid
 	}
```

- [ ] **Step 4: Fill them**

```diff
diff --git a/internal/factory/reconciler/audit.go b/internal/factory/reconciler/audit.go
--- a/internal/factory/reconciler/audit.go
+++ b/internal/factory/reconciler/audit.go
@@ -563,6 +563,9 @@ func (r *Reconciler) settleEnded(ctx context.Context, cfg *config.Config, t *v1a
 	if pr.State == "OPEN" {
 		return nil
 	}
+	if ref := t.Status.PullRequest; ref != nil && ref.Number == pr.Number {
+		ref.ChangedFiles = pr.ChangedFiles
+	}
 	rc := r.repo(cfg, t)
 	class, err := r.askedUnder(ctx, rc, pr, "")
 	if err == nil && class != "" {
diff --git a/internal/factory/reconciler/facts.go b/internal/factory/reconciler/facts.go
--- a/internal/factory/reconciler/facts.go
+++ b/internal/factory/reconciler/facts.go
@@ -19,6 +19,7 @@ import (
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/issuebody"
 	"github.com/Smana/maku/internal/factory/rooms"
 	"github.com/Smana/maku/internal/factory/runs"
 	"github.com/Smana/maku/internal/summary"
@@ -97,15 +98,19 @@ func factsOf(t *v1alpha1.Task) envelope.TaskFacts {
 	if t.Spec.Budget.TaskTokens > 0 {
 		f.Budget = &envelope.BudgetFact{UsedTokens: chargedTokens(t), LimitTokens: t.Spec.Budget.TaskTokens}
 	}
+	if t.Spec.Text != "" {
+		f.Request = &envelope.RequestFact{Scope: !issuebody.ParseScope(t.Spec.Text).Empty(), Acceptance: issuebody.Acceptance(t.Spec.Text) != ""}
+	}
 	if t.Spec.Issue > 0 {
 		f.Issue = &envelope.IssueFact{Number: t.Spec.Issue,
 			URL:   fmt.Sprintf("https://github.com/%s/issues/%d", t.Spec.Repository, t.Spec.Issue),
 			Title: issueTitle(t.Spec.Text), Author: t.Spec.IssueAuthor}
 		if login, ok := strings.CutPrefix(t.Spec.Source.RequestedBy, "github:"); ok { // system:runlore labelled nothing
 			f.Issue.LabelledBy = login
 		}
 	}
 	if pr := t.Status.PullRequest; pr != nil && pr.Number > 0 {
-		f.PR = &envelope.PRFact{Number: pr.Number, URL: pr.URL, Author: pr.Author, Reviewers: pr.Reviewers}
+		f.PR = &envelope.PRFact{Number: pr.Number, URL: pr.URL, Author: pr.Author, Reviewers: pr.Reviewers,
+			HumanCommits: pr.HumanCommits || pr.Edited, ChangedFiles: pr.ChangedFiles}
 		if pr.HeadSHA != "" && envelope.ValidCommit(pr.HeadSHA) {
 			f.PR.Head = pr.HeadSHA
 		}
@@ -233,6 +238,7 @@ func factsKey(f envelope.TaskFacts) string {
 	if ended {
 		f.Plan, f.Parent, f.Policy = nil, nil, nil
 		f.Source, f.Routine = "", ""
+		f.Request = nil
 		if f.Profile != nil {
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -1029,26 +1029,32 @@ func (r *Reconciler) factoryMade(ctx context.Context, t *v1alpha1.Task, head str
 // nobody's push; a record not yet written is not waited for, the pull request being merged. What
 // cannot be proven the factory's is a human's. An adopted pull request has no run to claim its
 // commits and is left as it is. The read is the evaluation's (R39): a task it does not count, with
-// no profile and no mark from a parent with one, completes as on main, reading nothing.
+// no profile and no mark from a parent with one, completes whatever the read says. Its answer goes to
+// Edited, which only the room's facts carry.
 func (r *Reconciler) mergedHumanCommits(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
 	ref := t.Status.PullRequest
-	if ref.HumanCommits || adoptedTask(t) {
+	if ref.HumanCommits || ref.Edited || adoptedTask(t) {
 		return nil
 	}
+	human, err := r.humanCommits(ctx, cfg, t, pr)
 	if !evaluated(t) {
+		if err != nil {
+			r.log().Warn("cannot tell whether a person changed the pull request", "task.id", t.Name, "pr", pr.Number, "err", err)
+		}
+		ref.Edited = human && err == nil
 		return nil
 	}
+	ref.HumanCommits = human && err == nil
+	return err
+}
+
+func (r *Reconciler) humanCommits(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
 	made, err := r.factoryMade(ctx, t, pr.HeadSHA)
 	if err != nil || !made {
-		ref.HumanCommits = err == nil
-		return err
+		return !made, err
 	}
 	pushed, err := r.pushedUntilDeleted(ctx, "agent/"+t.Name, []string{cfg.AgentsLogin}, pr.HeadSHA)
-	if err != nil {
-		return err
-	}
-	ref.HumanCommits = pushed != pushFactory
-	return nil
+	return pushed != pushFactory, err
 }
 
 // evaluated: t's outcome is counted by the team evaluation, under its own profile or, for a split's
```

- [ ] **Step 5: Generate the CRD and run the tests**

Run: `task crd:gen && go test ./internal/envelope ./internal/factory/forge ./internal/factory/reconciler`
Expected: `ok` three times

- [ ] **Step 6: Commit**

```bash
git add internal/envelope internal/factory api config/crd charts
git commit -m "feat(factory): post what a finished task's request had and how large its change was"
```

### Task 2: The rules and the catalogue

**Files:**

- Create: `internal/advice/catalogue.go`, `internal/advice/signal.go`, `internal/advice/catalogue/*.yaml`
- Test: `internal/advice/advice_test.go`

**Interfaces:**

- Consumes: the facts of Task 1.
- Produces: `Catalogue(disabled []string) ([]Entry, error)` and `CatalogueFrom(extra fs.FS, disabled []string) ([]Entry, error)`; `Entry{ID, Pain, When, Line, Insert, Source}`; `Answers() []string`; `Task{Facts envelope.TaskFacts, Steered int}`; `Judge(Task) Outcome`, one of `Nothing`, `Ask`, `Known`; `Choose(entries, pain, task, dismissed) (Entry, bool)`; the constants `OffCourse`, `NotDone`, `HardToReview`, `Other`, `Stopped`.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/advice/advice_test.go b/internal/advice/advice_test.go
new file mode 100644
--- /dev/null
+++ b/internal/advice/advice_test.go
@@ -0,0 +1,118 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package advice
+
+import (
+	"strings"
+	"testing"
+	"testing/fstest"
+
+	"github.com/Smana/maku/internal/envelope"
+)
+
+func TestTheBuiltInCatalogueIsValid(t *testing.T) {
+	all, err := Catalogue(nil)
+	if err != nil {
+		t.Fatal(err)
+	}
+	covered := map[string]bool{}
+	for _, e := range all {
+		if e.When == "always" {
+			covered[e.Pain] = true
+		}
+	}
+	for _, pain := range []string{OffCourse, NotDone, HardToReview, Stopped} {
+		if !covered[pain] {
+			t.Errorf("no entry always answers %s", pain)
+		}
+	}
+	some, err := Catalogue([]string{"scope"})
+	if err != nil || len(some) != len(all)-1 {
+		t.Errorf("without scope: %d of %d entries, %v", len(some), len(all), err)
+	}
+	if _, err := Catalogue([]string{"typo"}); err == nil {
+		t.Error("an unknown id is accepted")
+	}
+	extra := fstest.MapFS{"90-local.yaml": {Data: []byte("id: local-tip\npain: not_done\nwhen: always\nline: Check the local case.\nsource: https://example.com/local\n")}}
+	withExtra, err := CatalogueFrom(extra, nil)
+	if err != nil || len(withExtra) != len(all)+1 {
+		t.Errorf("with overlay: %d of %d entries, %v", len(withExtra), len(all)+1, err)
+	}
+	dup := fstest.MapFS{"90-dup.yaml": {Data: []byte("id: scope\npain: off_course\nwhen: always\nline: Duplicate.\nsource: https://example.com/dup\n")}}
+	if _, err := CatalogueFrom(dup, nil); err == nil {
+		t.Error("an overlay reusing a built-in id is accepted")
+	}
+}
+
+func TestAnEntryIsRefused(t *testing.T) {
+	const good = "id: a-tip\npain: not_done\nwhen: always\nline: Try this.\nsource: https://example.com/a\n"
+	for name, change := range map[string][2]string{
+		"an unknown field":     {"line:", "extra: x\nline:"},
+		"an unknown pain":      {"not_done", "sad"},
+		"a pain with no tips":  {"not_done", "other"},
+		"an unknown condition": {"always", "sometimes"},
+		"a line too long":      {"Try this.", strings.Repeat("a", 121)},
+		"markup in a line":     {"Try this.", "Try <b>this</b>."},
+		"a source not https":   {"https://", "http://"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			raw := strings.Replace(good, change[0], change[1], 1)
+			if _, err := load(fstest.MapFS{"catalogue/a.yaml": {Data: []byte(raw)}}); err == nil {
+				t.Errorf("accepted:\n%s", raw)
+			}
+		})
+	}
+	two := fstest.MapFS{"catalogue/a.yaml": {Data: []byte(good)}, "catalogue/b.yaml": {Data: []byte(good)}}
+	if _, err := load(two); err == nil {
+		t.Error("one id twice is accepted")
+	}
+}
+
+func TestJudge(t *testing.T) {
+	pr := func(human bool) *envelope.PRFact { return &envelope.PRFact{Number: 12, HumanCommits: human} }
+	for name, tc := range map[string]struct {
+		task Task
+		want Outcome
+	}{
+		"merged as it was":              {Task{Facts: envelope.TaskFacts{Phase: "Merged", Source: "issue", PR: pr(false)}}, Nothing},
+		"still running":                 {Task{Facts: envelope.TaskFacts{Phase: "Implementing"}, Steered: 5}, Nothing},
+		"closed without merging":        {Task{Facts: envelope.TaskFacts{Phase: "Closed", PR: pr(false)}}, Ask},
+		"closed with no pull request":   {Task{Facts: envelope.TaskFacts{Phase: "Closed"}}, Nothing},
+		"a person asked for changes":    {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false), Runs: []envelope.RunFact{{Trigger: "initial"}, {Trigger: "human"}}}}, Ask},
+		"a person pushed commits":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(true)}}, Ask},
+		"one message to a run":          {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 1}, Nothing},
+		"two messages to one run":       {Task{Facts: envelope.TaskFacts{Phase: "Merged", PR: pr(false)}, Steered: 2}, Ask},
+		"stopped on its budget":         {Task{Facts: envelope.TaskFacts{Phase: "Escalated", Reason: "budget-task", PR: pr(true)}}, Known},
+		"a routine someone had to redo": {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "routine", PR: pr(true)}}, Nothing},
+		"an adopted dependency update":  {Task{Facts: envelope.TaskFacts{Phase: "Closed", Source: "adopt", PR: pr(true)}}, Nothing},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := Judge(tc.task); got != tc.want {
+				t.Errorf("Judge = %v, want %v", got, tc.want)
+			}
+		})
+	}
+}
+
+func TestChoose(t *testing.T) {
+	all, err := Catalogue(nil)
+	if err != nil {
+		t.Fatal(err)
+	}
+	bare := Task{Facts: envelope.TaskFacts{Request: &envelope.RequestFact{}, PR: &envelope.PRFact{ChangedFiles: 3}}}
+	full := Task{Facts: envelope.TaskFacts{Request: &envelope.RequestFact{Scope: true, Acceptance: true}, PR: &envelope.PRFact{ChangedFiles: 11}}}
+	for name, tc := range map[string]struct {
+		pain      string
+		task      Task
+		dismissed []string
+		want      string
+	}{
+		"no scope in the request":       {OffCourse, bare, nil, "scope"},
+		"a scope, and a large change":   {OffCourse, full, nil, "plan-first"},
+		"the first one dismissed":       {OffCourse, bare, []string{"scope"}, "one-outcome"},
+		"no acceptance check":           {NotDone, bare, nil, "acceptance-check"},
+		"it had an acceptance check":    {NotDone, full, nil, "edge-case"},
+		"a request nothing is known of": {OffCourse, Task{}, nil, "one-outcome"},
+		"a small change hard to review": {HardToReview, bare, nil, "why"},
+		"something else":                {Other, bare, nil, ""},
+		"every one dismissed":           {Stopped, bare, []string{"smaller"}, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got, ok := Choose(all, tc.pain, tc.task, tc.dismissed)
+			if got.ID != tc.want || ok != (tc.want != "") {
+				t.Errorf("Choose = %q %v, want %q", got.ID, ok, tc.want)
+			}
+		})
+	}
+}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/advice`
Expected: build failure, `undefined: Catalogue`

- [ ] **Step 3: Write the catalogue**

```diff
diff --git a/internal/advice/catalogue.go b/internal/advice/catalogue.go
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue.go
@@ -0,0 +1,117 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Package advice turns a task that went badly into one tip for the person who asked for it: when to ask
+// what went wrong, and which entry of a built-in catalogue answers it. Pure functions over a room's
+// facts: no model, no Kubernetes, no storage.
+package advice
+
+import (
+	"bytes"
+	"embed"
+	"fmt"
+	"io/fs"
+	"net/url"
+	"regexp"
+	"slices"
+	"strings"
+	"unicode"
+
+	"go.yaml.in/yaml/v3"
+)
+
+// Pains: what went wrong, as a person answers it. Stopped is never asked: Maku knows it.
+const (
+	OffCourse    = "off_course"
+	NotDone      = "not_done"
+	HardToReview = "hard_to_review"
+	Other        = "other"
+	Stopped      = "stopped"
+)
+
+// Answers are the pains a person may give, in the order the question shows them.
+func Answers() []string { return []string{OffCourse, NotDone, HardToReview, Other} }
+
+const (
+	maxLine   = 120
+	maxInsert = 60
+)
+
+// Entry is one tip of the catalogue.
+type Entry struct {
+	ID     string `yaml:"id"`
+	Pain   string `yaml:"pain"`
+	When   string `yaml:"when"`
+	Line   string `yaml:"line"`
+	Insert string `yaml:"insert"`
+	Source string `yaml:"source"`
+}
+
+//go:embed catalogue/*.yaml
+var files embed.FS
+
+var entryID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
+
+// Catalogue is the built-in entries in file order, without the ids in disabled.
+func Catalogue(disabled []string) ([]Entry, error) { return CatalogueFrom(nil, disabled) }
+
+// CatalogueFrom loads the built-in entries, optionally overlays extra *.yaml files (for example
+// os.DirFS from a mounted Kubernetes ConfigMap in a future release), rejects duplicate ids, and
+// removes the ids in disabled.
+func CatalogueFrom(extra fs.FS, disabled []string) ([]Entry, error) {
+	all, err := load(files)
+	if err != nil {
+		return nil, err
+	}
+	if extra != nil {
+		more, err := loadPattern(extra, "*.yaml")
+		if err != nil {
+			return nil, err
+		}
+		for _, e := range more {
+			if slices.ContainsFunc(all, func(o Entry) bool { return o.ID == e.ID }) {
+				return nil, fmt.Errorf("advice: extra: the id %q is taken", e.ID)
+			}
+			all = append(all, e)
+		}
+	}
+	for _, id := range disabled {
+		if !slices.ContainsFunc(all, func(e Entry) bool { return e.ID == id }) {
+			return nil, fmt.Errorf("advice: no catalogue entry is called %q", id)
+		}
+	}
+	return slices.DeleteFunc(all, func(e Entry) bool { return slices.Contains(disabled, e.ID) }), nil
+}
+
+func load(from fs.FS) ([]Entry, error) { return loadPattern(from, "catalogue/*.yaml") }
+
+func loadPattern(from fs.FS, pattern string) ([]Entry, error) {
+	names, err := fs.Glob(from, pattern) // sorted: file order is the order of choice
+	if err != nil {
+		return nil, fmt.Errorf("advice: %w", err)
+	}
+	var out []Entry
+	for _, name := range names {
+		raw, err := fs.ReadFile(from, name)
+		if err != nil {
+			return nil, fmt.Errorf("advice: %w", err)
+		}
+		dec := yaml.NewDecoder(bytes.NewReader(raw))
+		dec.KnownFields(true)
+		var e Entry
+		if err := dec.Decode(&e); err != nil {
+			return nil, fmt.Errorf("advice: %s: %w", name, err)
+		}
+		if err := e.validate(); err != nil {
+			return nil, fmt.Errorf("advice: %s: %w", name, err)
+		}
+		if slices.ContainsFunc(out, func(o Entry) bool { return o.ID == e.ID }) {
+			return nil, fmt.Errorf("advice: %s: the id %q is taken", name, e.ID)
+		}
+		out = append(out, e)
+	}
+	return out, nil
+}
+
+func (e Entry) validate() error {
+	u, err := url.Parse(e.Source)
+	switch {
+	case !entryID.MatchString(e.ID):
+		return fmt.Errorf("id %q is not 3 to 40 lower-case letters, digits and dashes", e.ID)
+	case e.Pain == Other || e.Pain != Stopped && !slices.Contains(Answers(), e.Pain):
+		return fmt.Errorf("pain %q has no tips", e.Pain)
+	case conditions[e.When] == nil:
+		return fmt.Errorf("when %q is not a known condition", e.When)
+	case e.Line == "" || len([]rune(e.Line)) > maxLine || !plain(e.Line):
+		return fmt.Errorf("line is one plain line of 1 to %d characters", maxLine)
+	case len([]rune(e.Insert)) > maxInsert || !plain(e.Insert):
+		return fmt.Errorf("insert is one plain line of at most %d characters", maxInsert)
+	case err != nil || u.Scheme != "https" || u.Host == "":
+		return fmt.Errorf("source %q is not an https address", e.Source)
+	}
+	return nil
+}
+
+func plain(s string) bool {
+	return !strings.ContainsAny(s, "<>`*[]") && !strings.ContainsFunc(s, unicode.IsControl)
+}
diff --git a/internal/advice/catalogue/10-scope.yaml b/internal/advice/catalogue/10-scope.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/10-scope.yaml
@@ -0,0 +1,6 @@
+id: scope
+pain: off_course
+when: no_scope
+line: "Next time, say what to leave alone: a path or a feature."
+insert: "Leave alone: "
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
diff --git a/internal/advice/catalogue/20-plan-first.yaml b/internal/advice/catalogue/20-plan-first.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/20-plan-first.yaml
@@ -0,0 +1,5 @@
+id: plan-first
+pain: off_course
+when: large_change
+line: "Next time, ask for a plan first: add the plan-first label."
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
diff --git a/internal/advice/catalogue/30-one-outcome.yaml b/internal/advice/catalogue/30-one-outcome.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/30-one-outcome.yaml
@@ -0,0 +1,6 @@
+id: one-outcome
+pain: off_course
+when: always
+line: "Next time, describe one result, and how you would see it."
+insert: "Result: "
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
diff --git a/internal/advice/catalogue/40-acceptance-check.yaml b/internal/advice/catalogue/40-acceptance-check.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/40-acceptance-check.yaml
@@ -0,0 +1,6 @@
+id: acceptance-check
+pain: not_done
+when: no_acceptance_check
+line: "Next time, add an acceptance check: a command that must pass."
+insert: "Acceptance check: "
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
diff --git a/internal/advice/catalogue/50-edge-case.yaml b/internal/advice/catalogue/50-edge-case.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/50-edge-case.yaml
@@ -0,0 +1,6 @@
+id: edge-case
+pain: not_done
+when: always
+line: "Next time, name the case that was missed as a second check."
+insert: "Also check: "
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
diff --git a/internal/advice/catalogue/60-split.yaml b/internal/advice/catalogue/60-split.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/60-split.yaml
@@ -0,0 +1,5 @@
+id: split
+pain: hard_to_review
+when: large_change
+line: "Next time, hand over one part at a time."
+source: https://arxiv.org/abs/2611.10058
diff --git a/internal/advice/catalogue/70-why.yaml b/internal/advice/catalogue/70-why.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/70-why.yaml
@@ -0,0 +1,6 @@
+id: why
+pain: hard_to_review
+when: always
+line: "Next time, say which decision you want explained in the pull request."
+insert: "Explain in the pull request: "
+source: https://arxiv.org/abs/2611.10058
diff --git a/internal/advice/catalogue/80-smaller.yaml b/internal/advice/catalogue/80-smaller.yaml
new file mode 100644
--- /dev/null
+++ b/internal/advice/catalogue/80-smaller.yaml
@@ -0,0 +1,5 @@
+id: smaller
+pain: stopped
+when: always
+line: "Next time, narrow it: one file or one behaviour."
+source: https://maku.build/docs/use/workflow/writing-a-good-task/
```

- [ ] **Step 4: Write the rules**

```diff
diff --git a/internal/advice/signal.go b/internal/advice/signal.go
new file mode 100644
--- /dev/null
+++ b/internal/advice/signal.go
@@ -0,0 +1,76 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package advice
+
+import (
+	"slices"
+
+	"github.com/Smana/maku/internal/envelope"
+)
+
+const (
+	largeChange = 10 // changed files, above which a change is large
+	steeredRun  = 2  // messages to one run, from which people redid its work
+)
+
+// Task is what the rules read about an ended task.
+type Task struct {
+	Facts   envelope.TaskFacts
+	Steered int // the most messages people sent to one run
+}
+
+// Outcome is what Maku does when a task has ended.
+type Outcome int
+
+// Outcomes.
+const (
+	Nothing Outcome = iota // it went well, or nobody wrote it
+	Ask                    // someone redid work: ask what went wrong
+	Known                  // it stopped, and Maku knows why
+)
+
+// writtenByNobody are the sources whose tasks no person asked for.
+var writtenByNobody = []string{"routine", "schedule", "adopt", "runlore"}
+
+// stoppedReasons are the reasons a task ended on before it was finished.
+var stoppedReasons = []string{"budget-task", "budget-run", "stalled", "stuck", "agent_stuck"}
+
+// ended are the phases a task stays in.
+var ended = []string{"Merged", "Done", "Reverted", "Escalated", "Closed"}
+
+// Judge says what to do about t. A task someone stopped by hand, or that had nothing to do, is Nothing.
+func Judge(t Task) Outcome {
+	f := t.Facts
+	if !slices.Contains(ended, f.Phase) || slices.Contains(writtenByNobody, f.Source) {
+		return Nothing
+	}
+	if slices.Contains(stoppedReasons, f.Reason) {
+		return Known
+	}
+	redone := f.Phase == "Closed" && f.PR != nil || f.Phase == "Reverted" ||
+		f.PR != nil && f.PR.HumanCommits || t.Steered >= steeredRun ||
+		slices.ContainsFunc(f.Runs, func(r envelope.RunFact) bool { return r.Trigger == "human" })
+	if redone {
+		return Ask
+	}
+	return Nothing
+}
+
+// conditions are the closed list an entry's when is one of. What is not known holds for none of them.
+var conditions = map[string]func(Task) bool{
+	"always":              func(Task) bool { return true },
+	"no_acceptance_check": func(t Task) bool { return t.Facts.Request != nil && !t.Facts.Request.Acceptance },
+	"no_scope":            func(t Task) bool { return t.Facts.Request != nil && !t.Facts.Request.Scope },
+	"large_change":        func(t Task) bool { return t.Facts.PR != nil && t.Facts.PR.ChangedFiles > largeChange },
+}
+
+// Choose is the tip for pain on t: the first entry of entries whose condition holds and that is not
+// dismissed. False when none is left, and for Other.
+func Choose(entries []Entry, pain string, t Task, dismissed []string) (Entry, bool) {
+	for _, e := range entries {
+		if e.Pain == pain && !slices.Contains(dismissed, e.ID) && conditions[e.When](t) {
+			return e, true
+		}
+	}
+	return Entry{}, false
+}
```

- [ ] **Step 5: Run the tests, and check the package stays small**

Run: `go test ./internal/advice && go list -deps ./internal/advice | grep -c k8s.io`
Expected: `ok`, then `0`

- [ ] **Step 6: Document, commit, and open pull request A**

In `CONTRIBUTING.md`, add "Add a tip": one file in `internal/advice/catalogue/`, its fields, and `go test ./internal/advice`. Add the package to the map in `AGENTS.md`.

```bash
task check
git add internal/advice CONTRIBUTING.md AGENTS.md
git commit -m "feat: a catalogue of tips for tasks that went badly"
```

---

## Pull request B: the broker

### Task 3: Three tables

**Files:**

- Create: `internal/store/migrations/<timestamp>_advice.sql`, `internal/store/advice.go`
- Modify: `internal/store/migrations/{atlas.sum,kustomization.yaml,embed_test.go}`, `internal/store/retention.go`, `internal/app/broker.go`
- Test: `internal/store/advice_test.go`

**Interfaces:**

- Consumes: `open(t)`, `forge(t, super, sql)` and `room` from the store's tests.
- Produces, on `*store.Store`:

```go
AskAdvice(ctx context.Context, principal, room string) (first bool, err error)
AdviceAnswer(ctx context.Context, principal, room string) (a AdviceAnswer, asked bool, err error)
AnswerAdvice(ctx context.Context, principal, room, answer string) error
OfferTip(ctx context.Context, t Tip) (changed bool, err error)
Tips(ctx context.Context, principal string) ([]Tip, error)
ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error)
MarkTipsSeen(ctx context.Context, principal string) error
AdvicePrefs(ctx context.Context, principal string) (AdvicePrefs, error)
SetAdvicePrefs(ctx context.Context, principal string, p AdvicePrefs) error
PurgeTips(ctx context.Context, now time.Time) (int64, error)
```

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"
)

func tipOf(t *testing.T, s *Store, principal, entry string) (Tip, bool) {
	t.Helper()
	all, err := s.Tips(t.Context(), principal)
	if err != nil {
		t.Fatal(err)
	}
	for _, tip := range all {
		if tip.Entry == entry {
			return tip, true
		}
	}
	return Tip{}, false
}

func TestAnswersBelongToOnePerson(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for i, want := range []bool{true, false} {
		if first, err := s.AskAdvice(ctx, "human:alice", room); err != nil || first != want {
			t.Fatalf("ask %d: first %v, %v", i, first, err)
		}
	}
	for _, answer := range []string{"off_course", "not_done"} { // an answer can be changed
		if err := s.AnswerAdvice(ctx, "human:alice", room, answer); err != nil {
			t.Fatal(err)
		}
	}
	if got, asked, err := s.AdviceAnswer(ctx, "human:alice", room); got.Answer != "not_done" || !asked || err != nil {
		t.Fatalf("alice's answer: %q %v %v", got, asked, err)
	}
	if got, asked, err := s.AdviceAnswer(ctx, "human:bob", room); got != (AdviceAnswer{}) || asked || err != nil {
		t.Fatalf("bob reads alice's answer: %q %v %v", got, asked, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", room, "sad"); err == nil {
		t.Fatal("an answer outside the closed list is stored")
	}
}

func TestATaskRemembersTheTipItBrought(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if err := s.AnswerAdvice(ctx, "human:alice", room, "off_course"); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}); err != nil || !changed {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if got, _, err := s.AdviceAnswer(ctx, "human:alice", room); err != nil || got.Entry != "scope" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", room, "not_done"); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.AdviceAnswer(ctx, "human:alice", room)
	if _, still := tipOf(t, s, "human:alice", "scope"); err != nil || got.Entry != "" || still {
		t.Fatalf("a changed answer keeps the earlier tip: %+v, tip %v, %v", got, still, err)
	}
}

func TestChangingAnAnswerPreservesPriorShownHistory(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if _, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ActOnTip(ctx, "human:alice", "acme/web", "scope", "shown"); err != nil || !ok {
		t.Fatalf("shown: %v %v", ok, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", "k3f7a2qz", "off_course"); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: "k3f7a2qz"}); err != nil || !changed {
		t.Fatalf("re-offer: changed %v, %v", changed, err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", "k3f7a2qz", "not_done"); err != nil {
		t.Fatal(err)
	}
	got, ok := tipOf(t, s, "human:alice", "scope")
	if !ok || got.Shown != 1 || got.RoomID != "" || got.Fresh || got.Kept || !got.Seen || got.AtStart() {
		t.Fatalf("changing answer wiped prior shown history: ok=%v %+v", ok, got)
	}
}

func TestATipGoesQuiet(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	tip := Tip{Principal: "human:alice", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: room}
	offer := func(in string, wantChanged bool) {
		t.Helper()
		tip.RoomID = in
		if changed, err := s.OfferTip(ctx, tip); err != nil || changed != wantChanged {
			t.Fatalf("offer %s: changed %v (want %v), %v", in, changed, wantChanged, err)
		}
	}
	act := func(what string) {
		t.Helper()
		if ok, err := s.ActOnTip(ctx, "human:alice", "acme/web", "scope", what); err != nil || !ok {
			t.Fatalf("%s: %v %v", what, ok, err)
		}
	}
	check := func(when string, atStart bool) {
		t.Helper()
		if got, ok := tipOf(t, s, "human:alice", "scope"); !ok || got.AtStart() != atStart {
			t.Fatalf("%s: %+v, want at start %v", when, got, atStart)
		}
	}
	offer(room, true)
	check("new", true)
	if got, _ := tipOf(t, s, "human:alice", "scope"); got.Seen {
		t.Fatalf("new tip should be unseen: %+v", got)
	}
	before, _ := tipOf(t, s, "human:alice", "scope")
	if err := s.MarkTipsSeen(ctx, "human:alice"); err != nil {
		t.Fatal(err)
	}
	if after, _ := tipOf(t, s, "human:alice", "scope"); !after.Seen || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("mark seen: before %+v, after %+v", before, after)
	}
	act("shown")
	check("shown once", false)
	offer(room, false)
	check("the same task read again", false)
	offer("k3f7a2qz", true)
	check("the same pain on another task", true)
	if got, _ := tipOf(t, s, "human:alice", "scope"); got.Seen {
		t.Fatalf("re-offered tip should reset seen: %+v", got)
	}
	act("shown")
	offer("m2n3p4q5", true)
	check("ignored twice", false)
	act("kept")
	check("kept for the next task", true)
	act("shown")
	check("kept tip shown once", false)
	act("kept")
	check("kept again", true)
	act("used")
	check("used", false)
	act("dismissed")
	offer("a2b3c4d5", false)
	got, _ := tipOf(t, s, "human:alice", "scope")
	if got.State != "dismissed" || got.RoomID != "" {
		t.Fatalf("a dismissed tip came back, or names its task: %+v", got)
	}
	if ok, err := s.ActOnTip(ctx, "human:bob", "acme/web", "scope", "used"); ok || err != nil {
		t.Fatalf("bob acts on alice's tip: %v %v", ok, err)
	}
}

func TestTipsAreDeletedAfterNinetyDays(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	for _, entry := range []string{"scope", "split"} {
		if _, err := s.OfferTip(ctx, Tip{Principal: "human:alice", Repository: "acme/web", Entry: entry, Pain: "off_course", RoomID: room}); err != nil {
			t.Fatal(err)
		}
	}
	forge(t, super, `UPDATE advice_tips SET updated_at = now() - interval '91 days' WHERE entry = 'scope'`)
	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if n, err := r.PurgeTips(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if _, ok := tipOf(t, s, "human:alice", "split"); !ok {
		t.Fatal("a recent tip was purged")
	}
}

func TestSwitchesAreOnUntilTurnedOff(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || !got.Ask || !got.Start {
		t.Fatalf("with no row: %+v %v", got, err)
	}
	if err := s.SetAdvicePrefs(ctx, "human:alice", AdvicePrefs{Ask: false, Start: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AdvicePrefs(ctx, "human:alice"); err != nil || got.Ask || !got.Start {
		t.Fatalf("ask off: %+v %v", got, err)
	}
}
```

Extend `TestSubscriptionRetentionAndPurge`'s pattern with one `advice_answers` row in an expired room: `PurgeExpired` deletes it.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/store -run 'Answers|Tip|Switches'`
Expected: build failure, `undefined: Tip`

- [ ] **Step 3: Write the migration**

```sql
-- Recommendations, stage 1: one person's answers to "What went wrong?", their tips, and their switches.
-- The rows are personal: the broker answers for the caller only, and retention reads no principal.
CREATE TABLE advice_answers (
  room_id   text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  principal text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  answer    text        NOT NULL DEFAULT '' CHECK (answer IN ('', 'off_course', 'not_done', 'hard_to_review', 'other', 'closed', 'stopped')),
  entry     text        NOT NULL DEFAULT '' CHECK (length(entry) <= 40), -- the tip this task brought
  asked_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (room_id, principal)
);
CREATE TABLE advice_tips (
  principal  text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  repository text        NOT NULL CHECK (length(repository) BETWEEN 3 AND 140 AND repository = lower(repository)),
  entry      text        NOT NULL CHECK (entry ~ '^[a-z][a-z0-9-]{1,38}[a-z0-9]$'),
  pain       text        NOT NULL CHECK (pain IN ('off_course', 'not_done', 'hard_to_review', 'stopped')),
  room_id    text        NOT NULL DEFAULT '' CHECK (room_id = '' OR room_id ~ '^[a-z2-7]{8}$'),
  state      text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'used', 'dismissed')),
  kept       boolean     NOT NULL DEFAULT false,
  fresh      boolean     NOT NULL DEFAULT true,
  seen       boolean     NOT NULL DEFAULT false,
  shown      integer     NOT NULL DEFAULT 0 CHECK (shown >= 0),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (principal, repository, entry)
);
CREATE INDEX advice_tips_updated ON advice_tips (updated_at);
CREATE TABLE advice_prefs (
  principal text    PRIMARY KEY CHECK (length(principal) BETWEEN 1 AND 261),
  ask       boolean NOT NULL DEFAULT true,
  at_start  boolean NOT NULL DEFAULT true
);

GRANT SELECT, INSERT, UPDATE, DELETE ON advice_answers, advice_tips, advice_prefs TO rooms_broker;
GRANT SELECT (room_id), DELETE ON advice_answers TO rooms_retention;
GRANT SELECT (updated_at), DELETE ON advice_tips TO rooms_retention;

ALTER TABLE advice_answers ENABLE ROW LEVEL SECURITY;
ALTER TABLE advice_tips ENABLE ROW LEVEL SECURITY;
ALTER TABLE advice_prefs ENABLE ROW LEVEL SECURITY;
CREATE POLICY broker_advice_answers ON advice_answers FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_advice_tips ON advice_tips FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY broker_advice_prefs ON advice_prefs FOR ALL TO rooms_broker USING (true) WITH CHECK (true);
CREATE POLICY retention_read_advice_answers ON advice_answers FOR SELECT TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_purge_advice_answers ON advice_answers FOR DELETE TO rooms_retention
  USING (room_id IN (SELECT room_id FROM rooms WHERE sealed AND closed_at IS NOT NULL AND closed_at < now() - retention));
CREATE POLICY retention_read_advice_tips ON advice_tips FOR SELECT TO rooms_retention USING (updated_at < now() - interval '90 days');
CREATE POLICY retention_purge_advice_tips ON advice_tips FOR DELETE TO rooms_retention USING (updated_at < now() - interval '90 days');
```

Name the file with the day's timestamp, add it to `kustomization.yaml` and to `wantNames` and the last version in `embed_test.go`, then run `atlas migrate hash --dir file://internal/store/migrations`.

- [ ] **Step 4: Write the store**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// tipRetention is how long a tip is kept after its last change.
const tipRetention = 90 * 24 * time.Hour

// maxIgnored is how often a tip shows at a start with no answer before it stays in the bell.
const maxIgnored = 2

// Tip is one catalogue entry offered to one person for one repository.
type Tip struct {
	Principal, Repository, Entry, Pain string
	RoomID                             string // the task it came from; empty once dismissed
	State                              string // open, used or dismissed
	Kept                               bool   // the person asked for it at their next start
	Fresh                              bool   // not shown since the pain last came (governs AtStart)
	Seen                               bool   // opened in the bell since the pain last came
	Shown                              int    // times shown at a start with no answer
	UpdatedAt                          time.Time
}

// AtStart reports whether the next start on the repository shows it.
func (t Tip) AtStart() bool { return t.State == "open" && (t.Kept || t.Fresh && t.Shown < maxIgnored) }

// AdvicePrefs are one person's two switches.
type AdvicePrefs struct{ Ask, Start bool }

// AdviceAnswer is what one person said about one task, "" while they have not, or "stopped" when Maku knew;
// and the tip the task brought them.
type AdviceAnswer struct{ Answer, Entry string }

// AskAdvice records that principal was asked about room. True the first time.
func (s *Store) AskAdvice(ctx context.Context, principal, room string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO advice_answers (room_id, principal) VALUES ($1, $2) ON CONFLICT DO NOTHING`, room, principal)
	if err != nil {
		return false, fmt.Errorf("store: ask advice: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AdviceAnswer is principal's own answer about room. False when they were never asked.
func (s *Store) AdviceAnswer(ctx context.Context, principal, room string) (a AdviceAnswer, asked bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT answer, entry FROM advice_answers WHERE room_id = $1 AND principal = $2`, room, principal).Scan(&a.Answer, &a.Entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdviceAnswer{}, false, nil
	}
	if err != nil {
		return AdviceAnswer{}, false, fmt.Errorf("store: advice answer: %w", err)
	}
	return a, true, nil
}

// AnswerAdvice records or changes principal's answer about room. It deletes an open tip brought by
// an earlier answer when it was never shown at start; when shown > 0 (history from an older room),
// it preserves the row and its shown count while clearing the revoked offer.
func (s *Store) AnswerAdvice(ctx context.Context, principal, room, answer string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO advice_answers (room_id, principal, answer) VALUES ($1, $2, $3)
			ON CONFLICT (room_id, principal) DO UPDATE SET answer = EXCLUDED.answer, entry = ''
			WHERE advice_answers.answer <> EXCLUDED.answer`, room, principal, answer); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM advice_tips WHERE principal = $1 AND room_id = $2 AND state = 'open' AND pain <> $3 AND shown = 0`, principal, room, answer); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE advice_tips SET room_id = '', fresh = false, kept = false, seen = true, updated_at = now()
			WHERE principal = $1 AND room_id = $2 AND state = 'open' AND pain <> $3 AND shown > 0`, principal, room, answer)
		return err
	})
	if err != nil {
		return fmt.Errorf("store: answer advice: %w", err)
	}
	return nil
}

// OfferTip records t, and when it inserts or re-opens the tip for a new task, records on that task's
// answer that this is the tip it brought and returns changed = true. The same task again changes
// nothing; another task with the same pain brings the tip back unseen; a dismissed tip stays dismissed.
func (s *Store) OfferTip(ctx context.Context, t Tip) (changed bool, err error) {
	repository := strings.ToLower(t.Repository)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO advice_tips (principal, repository, entry, pain, room_id) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (principal, repository, entry) DO UPDATE SET
				pain = EXCLUDED.pain, room_id = EXCLUDED.room_id, state = 'open', fresh = true, seen = false, updated_at = now()
			WHERE advice_tips.state <> 'dismissed' AND advice_tips.room_id <> EXCLUDED.room_id`,
			t.Principal, repository, t.Entry, t.Pain, t.RoomID)
		if err != nil {
			return err
		}
		changed = tag.RowsAffected() == 1
		if !changed {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE advice_answers SET entry = $3 WHERE room_id = $1 AND principal = $2`, t.RoomID, t.Principal, t.Entry)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: offer tip: %w", err)
	}
	return changed, nil
}

// Tips is every tip of principal, the last changed first.
func (s *Store) Tips(ctx context.Context, principal string) ([]Tip, error) {
	rows, err := s.pool.Query(ctx, `SELECT principal, repository, entry, pain, room_id, state, kept, fresh, seen, shown, updated_at
		FROM advice_tips WHERE principal = $1 ORDER BY updated_at DESC, repository, entry LIMIT 200`, principal)
	if err != nil {
		return nil, fmt.Errorf("store: tips: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (t Tip, err error) {
		err = r.Scan(&t.Principal, &t.Repository, &t.Entry, &t.Pain, &t.RoomID, &t.State, &t.Kept, &t.Fresh, &t.Seen, &t.Shown, &t.UpdatedAt)
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: tips: %w", err)
	}
	return out, nil
}

// tipActs is what each act writes. "shown" clears kept too so a kept tip without insert never repeats forever.
var tipActs = map[string]string{
	"shown":     `fresh = false, kept = false, shown = shown + 1`,
	"kept":      `kept = true, state = 'open'`,
	"used":      `state = 'used', kept = false, fresh = false, seen = true, shown = 0`,
	"dismissed": `state = 'dismissed', kept = false, fresh = false, seen = true, room_id = ''`,
}

// MarkTipsSeen clears the bell's unread dot for principal's open tips without changing updated_at,
// so opening the bell does not extend retention.
func (s *Store) MarkTipsSeen(ctx context.Context, principal string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE advice_tips SET seen = true WHERE principal = $1 AND state = 'open' AND NOT seen`, principal); err != nil {
		return fmt.Errorf("store: mark tips seen: %w", err)
	}
	return nil
}

// ActOnTip records what principal did with their own tip. False when they have no such tip.
func (s *Store) ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error) {
	set, ok := tipActs[act]
	if !ok {
		return false, fmt.Errorf("store: act on tip: %q is not an act", act)
	}
	// set is one of the constants above, never input.
	tag, err := s.pool.Exec(ctx, `UPDATE advice_tips SET `+set+`, updated_at = now()
		WHERE principal = $1 AND repository = $2 AND entry = $3 AND state <> 'dismissed'`, principal, strings.ToLower(repository), entry)
	if err != nil {
		return false, fmt.Errorf("store: act on tip: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AdvicePrefs is principal's switches, both on until they turn one off.
func (s *Store) AdvicePrefs(ctx context.Context, principal string) (AdvicePrefs, error) {
	p := AdvicePrefs{Ask: true, Start: true}
	err := s.pool.QueryRow(ctx, `SELECT ask, at_start FROM advice_prefs WHERE principal = $1`, principal).Scan(&p.Ask, &p.Start)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return AdvicePrefs{}, fmt.Errorf("store: advice switches: %w", err)
	}
	return p, nil
}

// SetAdvicePrefs records principal's switches.
func (s *Store) SetAdvicePrefs(ctx context.Context, principal string, p AdvicePrefs) error {
	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_prefs (principal, ask, at_start) VALUES ($1, $2, $3)
		ON CONFLICT (principal) DO UPDATE SET ask = EXCLUDED.ask, at_start = EXCLUDED.at_start`, principal, p.Ask, p.Start); err != nil {
		return fmt.Errorf("store: set advice switches: %w", err)
	}
	return nil
}

// PurgeTips deletes the tips nobody changed for tipRetention. Retention's role runs it.
func (s *Store) PurgeTips(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM advice_tips WHERE updated_at < $1`, now.UTC().Add(-tipRetention))
	if err != nil {
		return 0, fmt.Errorf("store: purge tips: %w", err)
	}
	return tag.RowsAffected(), nil
}
```

In `retention.go`, add `"advice_answers"` to the list of tables deleted by room. In `internal/app/broker.go`, call `PurgeTips` after `PurgeRecPasses`, with the same three lines.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/store/... && task migrations`
Expected: `ok`, and Atlas reports no error

- [ ] **Step 6: Commit**

```bash
git add internal/store internal/app/broker.go
git commit -m "feat(store): keep a person's answers and tips"
```

### Task 4: The routes

**Files:**

- Create: `internal/humanapi/advice.go`
- Modify: `internal/humanapi/{server,install}.go`, `internal/config/config.go`, `internal/metrics/metrics.go`, `internal/app/broker.go`, `charts/maku-core/{values.schema.json,templates/broker-config.yaml,tests/render.sh}`, `internal/install/schema/maku-core.json`
- Test: `internal/humanapi/advice_test.go`, `internal/config/config_test.go`

**Interfaces:**

- Consumes: Task 3's methods, as `humanapi.AdviceStore`; `advice.Judge`, `advice.Choose` (Task 2); `(*Server).summaryOf`, `readRoom`, `foldOf`, `actorAuthorLogin`.
- Produces:

| Route | Answer |
|---|---|
| `GET /api/rooms/{id}/advice` | `{"ask": bool, "answer"?: string, "tip"?: Tip}` (read-only for `stopped` tasks; idempotent `ON CONFLICT DO NOTHING` for `Ask`) |
| `POST /api/rooms/{id}/advice` `{"answer"}` | The same. `closed` closes the question |
| `GET /api/advice` | `{"tips": [Tip], "ask": bool, "start": bool}` |
| `POST /api/advice/tips` `{"repository", "entry", "act", "room"?}` | 204. `act`: `kept`, `used` or `dismissed` (`room` materializes an unpersisted `stopped` tip on `kept`/`dismissed`) |
| `POST /api/advice/seen` | 204. Marks the caller's open tips `seen` (clears the bell dot without touching `updated_at`) |
| `PUT /api/advice/switches` `{"ask", "start"}` | 204 |

`Tip` is `{repository, entry, pain, line, insert?, source, room?, state, kept, new, at}`. `capabilities.recommendations` says whether the routes are there. `(*Server).startTip(ctx, p, repository) *adviceTip` is for Task 5.

- [ ] **Step 1: Write the failing tests**

`fakeAdvice` implements `AdviceStore` over maps, as `fakeSubStore` does. `endedRoom` is a room whose log holds one `task_state` with the given facts; build it with the helpers `summary_test.go` uses.

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
)

func closedUnmerged() envelope.TaskFacts {
	return envelope.TaskFacts{Phase: "Closed", Source: "issue", Request: &envelope.RequestFact{},
		Issue: &envelope.IssueFact{Number: 7, URL: "https://github.com/acme/web/issues/7", Author: "someone", LabelledBy: "dev1"},
		PR:    &envelope.PRFact{Number: 12, URL: "https://github.com/acme/web/pull/12", ChangedFiles: 3}}
}

func TestOnlyWhoStartedTheTaskIsAsked(t *testing.T) {
	st := newFakeAdvice()
	e := endedRoom(t, st, closedUnmerged())
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
		t.Fatalf("who started it: %d %s", code, body)
	}
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev2")); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("a teammate: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"off_course"}`, header("dev2")); code != http.StatusForbidden {
		t.Fatalf("a teammate answers: %d", code)
	}
}

func TestAnAnswerBringsOneTip(t *testing.T) {
	st := newFakeAdvice()
	e := endedRoom(t, st, closedUnmerged())
	code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", `{"answer":"off_course"}`, header("dev1"))
	if code != http.StatusOK || !strings.Contains(body, `"entry":"scope"`) || !strings.Contains(body, `"ask":false`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"dismissed"}`, header("dev1")); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d", code)
	}
	if _, body = doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.Contains(body, `"tip"`) {
		t.Fatalf("a dismissed tip shows: %s", body)
	}
	for _, bad := range []string{`{"answer":"sad"}`, `{"answer":"off_course","who":"dev2"}`} {
		if code, _ := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice", bad, header("dev1")); code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, code)
		}
	}
}

func TestAStoppedTaskBringsATipAndNoQuestion(t *testing.T) {
	f := closedUnmerged()
	f.Phase, f.Reason = "Escalated", "budget-task"
	st := newFakeAdvice()
	e := endedRoom(t, st, f)
	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"ask":false`) || !strings.Contains(body, `"entry":"smaller"`) || st.rows() != 0 {
		t.Fatalf("%s, %d rows (GET on stopped must not write)", body, st.rows())
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNotFound {
		t.Fatalf("unmatched entry for stopped room: %d, want 404", code)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"smaller","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNoContent || st.rows() == 0 {
		t.Fatalf("keeping stopped tip: %d, %d rows", code, st.rows())
	}
}

func TestAGoodTaskBringsNothing(t *testing.T) {
	f := closedUnmerged()
	f.Phase = "Merged"
	st := newFakeAdvice()
	e := endedRoom(t, st, f)
	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` || st.rows() != 0 {
		t.Fatalf("%s, %d rows", body, st.rows())
	}
}

func TestAdviceOffServesNothing(t *testing.T) {
	e := endedRoom(t, nil, closedUnmerged())
	for _, path := range []string{"/api/advice", "/api/rooms/" + roomID + "/advice"} {
		if code, _ := doReq(t, e, http.MethodGet, path, "", header("dev1")); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
}
```

In `config_test.go`:

```go
func TestRecommendationsAreOnUntilTurnedOff(t *testing.T) {
	for body, want := range map[string]bool{"": true, "  recommendations: {}\n": true, "  recommendations:\n    enabled: false\n": false} {
		c, err := Load(write(t, strings.Replace(valid, "human:\n", "human:\n"+body, 1)))
		if err != nil || c.Human.Recommendations.On() != want {
			t.Errorf("%q: on %v, %v", body, c.Human.Recommendations.On(), err)
		}
	}
	if _, err := Load(write(t, strings.Replace(valid, "human:\n", "human:\n  recommendations:\n    disabledEntries: [typo]\n", 1))); err == nil {
		t.Error("an unknown entry is accepted")
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/humanapi ./internal/config -run 'Advice|Asked|Tip|GoodTask|Recommendations'`
Expected: build failure

- [ ] **Step 3: Read the setting**

```go
// RecommendationsConfig is the question after a task that went badly, and its tips. On unless enabled is false.
type RecommendationsConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
	// DisabledEntries are ids of the built-in catalogue this install does not offer.
	DisabledEntries []string `json:"disabledEntries,omitempty"`
}

// On reports whether the install asks and offers tips.
func (r RecommendationsConfig) On() bool { return r.Enabled == nil || *r.Enabled }
```

Add `Recommendations RecommendationsConfig` with the tag `json:"recommendations,omitzero"` to the human config. In `Validate`, call `advice.Catalogue(c.Human.Recommendations.DisabledEntries)` and append its error, prefixed `human.recommendations.disabledEntries: `. Mode `local` accepts the block.

In both copies of the schema, under `broker.human.properties`:

```json
"recommendations": {
  "description": "The question after a task that went badly, and its tips. On unless enabled is false; disabledEntries turns catalogue entries off by id.",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "enabled": {"type": "boolean"},
    "disabledEntries": {"type": "array", "items": {"type": "string"}}
  }
},
```

In `broker-config.yaml`'s `mode: local` branch, after `skillRecommendations`:

```yaml
      {{- with $b.human.recommendations }}
      recommendations: {{- toYaml . | nindent 8 }}
      {{- end }}
```

- [ ] **Step 4: Write the routes**

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
)

// AdviceStore keeps one person's answers, tips and switches. *store.Store implements it.
type AdviceStore interface {
	AskAdvice(ctx context.Context, principal, room string) (bool, error)
	AdviceAnswer(ctx context.Context, principal, room string) (store.AdviceAnswer, bool, error)
	AnswerAdvice(ctx context.Context, principal, room, answer string) error
	OfferTip(ctx context.Context, t store.Tip) (bool, error)
	Tips(ctx context.Context, principal string) ([]store.Tip, error)
	ActOnTip(ctx context.Context, principal, repository, entry, act string) (bool, error)
	MarkTipsSeen(ctx context.Context, principal string) error
	AdvicePrefs(ctx context.Context, principal string) (store.AdvicePrefs, error)
	SetAdvicePrefs(ctx context.Context, principal string, p store.AdvicePrefs) error
}

// answerClosed is the answer of someone who closed the question.
const answerClosed = "closed"

type adviceTip struct {
	Repository string    `json:"repository"`
	Entry      string    `json:"entry"`
	Pain       string    `json:"pain"`
	Line       string    `json:"line"`
	Insert     string    `json:"insert,omitempty"`
	Source     string    `json:"source"`
	Room       string    `json:"room,omitempty"`
	State      string    `json:"state"`
	Kept       bool      `json:"kept"`
	New        bool      `json:"new"`
	At         time.Time `json:"at"`
}

type roomAdvice struct {
	Ask    bool       `json:"ask"`
	Answer string     `json:"answer,omitempty"`
	Tip    *adviceTip `json:"tip,omitempty"`
}

// adviceCaller is a person the routes may answer, with the read rate limit applied.
func (s *Server) adviceCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowed(w, r, p) {
		return p, false
	}
	if p.Sponsored || p.Kind != envelope.ActorHuman || !memberPrincipal.MatchString(p.ID) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return p, false
	}
	return p, true
}

// startedBy reports whether p is the one person a task is asked about: its room's owner when that is a
// person, else who added the label, else the issue's author. An App is nobody.
func (s *Server) startedBy(ctx context.Context, room *v1alpha1.Room, f *envelope.TaskFacts, p authn.Principal) bool {
	if strings.HasPrefix(room.Spec.Owner, "human:") {
		return room.Spec.Owner == p.ID
	}
	if f.Issue == nil {
		return false
	}
	who := f.Issue.LabelledBy
	if !validHumanGitHubLogin(who) {
		who = f.Issue.Author
	}
	return validHumanGitHubLogin(who) && strings.EqualFold(who, s.actorAuthorLogin(ctx, room, p))
}

// judged is the task of room id as the rules read it, and whether p is who they are about.
func (s *Server) judged(ctx context.Context, id string, p authn.Principal) (*v1alpha1.Room, advice.Task, bool, error) {
	room, row, _, err := s.readRoom(ctx, id, p)
	if err != nil {
		return nil, advice.Task{}, false, err
	}
	fold, err := s.foldOf(ctx, room, row)
	if err != nil || fold.Facts == nil || room.Spec.Repository == "" {
		return room, advice.Task{}, false, err
	}
	t := advice.Task{Facts: *fold.Facts, Steered: fold.MostSteered()}
	return room, t, s.startedBy(ctx, room, fold.Facts, p), nil
}

// adviceOf is what p sees under room's outcome: the question, or the one tip the task brought.
func (s *Server) adviceOf(ctx context.Context, room *v1alpha1.Room, t advice.Task, p authn.Principal) (roomAdvice, error) {
	verdict := advice.Judge(t)
	if verdict == advice.Nothing {
		return roomAdvice{}, nil
	}
	said, asked, err := s.Advice.AdviceAnswer(ctx, p.ID, room.Name)
	if err != nil {
		return roomAdvice{}, err
	}
	var out roomAdvice
	switch {
	case verdict == advice.Known:
		// Compute stopped tips purely on read (idempotent under Ingress/Envoy retries); POST /api/advice/tips
		// persists the row once the user keeps or dismisses it.
		out.Answer = advice.Stopped
	case said.Answer == "":
		prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
		if err != nil || !prefs.Ask {
			return out, err
		}
		if !asked {
			first, err := s.Advice.AskAdvice(ctx, p.ID, room.Name) // ON CONFLICT DO NOTHING
			if err != nil {
				return out, err
			}
			if first {
				s.Metrics.AdviceAsked(ctx)
			}
		}
		out.Ask = true
		return out, nil
	default:
		out.Answer = said.Answer
	}
	if out.Answer == answerClosed || out.Answer == advice.Other {
		return out, nil
	}
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return out, err
	}
	repository := strings.ToLower(room.Spec.Repository)
	if said.Entry != "" { // one tip per task: this one, until the person uses or dismisses it
		for _, tip := range tips {
			if tip.Repository == repository && tip.Entry == said.Entry && tip.State == "open" {
				out.Tip = s.tipView(tip)
			}
		}
		return out, nil
	}
	var dismissed []string
	for _, tip := range tips {
		if tip.Repository == repository && tip.State == "dismissed" {
			dismissed = append(dismissed, tip.Entry)
		}
	}
	entry, ok := advice.Choose(s.AdviceEntries, out.Answer, t, dismissed)
	if !ok {
		return out, nil
	}
	if verdict == advice.Known {
		for _, existing := range tips {
			if existing.Repository == repository && existing.Entry == entry.ID && existing.RoomID == room.Name {
				if existing.State == "open" {
					out.Tip = s.tipView(existing)
				}
				return out, nil
			}
		}
		out.Tip = s.tipView(store.Tip{Principal: p.ID, Repository: repository, Entry: entry.ID, Pain: advice.Stopped, RoomID: room.Name, State: "open", Fresh: true, UpdatedAt: s.now()})
		return out, nil
	}
	tip := store.Tip{Principal: p.ID, Repository: repository, Entry: entry.ID, Pain: out.Answer, RoomID: room.Name, State: "open", Fresh: true, UpdatedAt: s.now()}
	changed, err := s.Advice.OfferTip(ctx, tip)
	if err != nil {
		return out, err
	}
	if changed {
		s.Metrics.AdviceTip(ctx, entry.ID, "offered")
	}
	out.Tip = s.tipView(tip)
	return out, nil
}

// tipView is tip with its entry's words; nil for an entry the install no longer offers.
func (s *Server) tipView(t store.Tip) *adviceTip {
	i := slices.IndexFunc(s.AdviceEntries, func(e advice.Entry) bool { return e.ID == t.Entry })
	if i < 0 {
		return nil
	}
	e := s.AdviceEntries[i]
	return &adviceTip{Repository: t.Repository, Entry: t.Entry, Pain: t.Pain, Line: e.Line, Insert: e.Insert, Source: e.Source,
		Room: t.RoomID, State: t.State, Kept: t.Kept, New: t.State == "open" && !t.Seen, At: t.UpdatedAt}
}

// roomAdviceRoute serves GET and POST /api/rooms/{id}/advice.
func (s *Server) roomAdviceRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	room, t, mine, err := s.judged(ctx, r.PathValue("id"), p)
	if err != nil {
		http.Error(w, err.Error(), roomStatus(err))
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			Answer string `json:"answer"`
		}
		if !adviceBody(w, r, &in) {
			return
		}
		switch {
		case !mine || advice.Judge(t) != advice.Ask:
			http.Error(w, "not permitted", http.StatusForbidden)
			return
		case in.Answer != answerClosed && !slices.Contains(advice.Answers(), in.Answer):
			http.Error(w, "answer is off_course, not_done, hard_to_review, other or closed", http.StatusBadRequest)
			return
		}
		if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, in.Answer); err != nil {
			s.adviceDown(w, r, err)
			return
		}
		s.Metrics.AdviceAnswered(ctx, in.Answer)
	}
	if !mine {
		writeJSON(w, roomAdvice{})
		return
	}
	out, err := s.adviceOf(ctx, room, t, p)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	writeJSON(w, out)
}

// adviceList serves GET /api/advice: the bell.
func (s *Server) adviceList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	tips, err := s.Advice.Tips(r.Context(), p.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	prefs, err := s.Advice.AdvicePrefs(r.Context(), p.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	out := struct {
		Tips  []*adviceTip `json:"tips"`
		Ask   bool         `json:"ask"`
		Start bool         `json:"start"`
	}{Tips: []*adviceTip{}, Ask: prefs.Ask, Start: prefs.Start}
	for _, t := range tips {
		if v := s.tipView(t); v != nil {
			out.Tips = append(out.Tips, v)
		}
	}
	writeJSON(w, out)
}

// adviceAct serves POST /api/advice/tips.
func (s *Server) adviceAct(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
		Entry      string `json:"entry"`
		Act        string `json:"act"`
		Room       string `json:"room,omitempty"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if !slices.Contains([]string{"kept", "used", "dismissed"}, in.Act) || len(in.Repository) > 140 || len(in.Entry) > 40 || len(in.Room) > 8 {
		http.Error(w, "act is kept, used or dismissed", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	done, err := s.Advice.ActOnTip(ctx, p.ID, in.Repository, in.Entry, in.Act)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	if !done && in.Room != "" && (in.Act == "kept" || in.Act == "dismissed") {
		done, err = s.persistStoppedAct(ctx, p, in.Room, in.Repository, in.Entry, in.Act)
		if err != nil {
			s.adviceDown(w, r, err)
			return
		}
	}
	if !done {
		http.Error(w, "no such tip", http.StatusNotFound)
		return
	}
	s.Metrics.AdviceTip(ctx, in.Entry, in.Act)
	w.WriteHeader(http.StatusNoContent)
}

// persistStoppedAct materializes a read-only stopped tip when the user explicitly keeps or dismisses it.
func (s *Server) persistStoppedAct(ctx context.Context, p authn.Principal, roomID, repository, entryID, act string) (bool, error) {
	room, t, mine, err := s.judged(ctx, roomID, p)
	if err != nil || !mine || advice.Judge(t) != advice.Known || !strings.EqualFold(room.Spec.Repository, repository) {
		return false, nil
	}
	repo := strings.ToLower(room.Spec.Repository)
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return false, err
	}
	var dismissed []string
	for _, tip := range tips {
		if tip.Repository == repo && tip.State == "dismissed" {
			dismissed = append(dismissed, tip.Entry)
		}
	}
	chosen, ok := advice.Choose(s.AdviceEntries, advice.Stopped, t, dismissed)
	if !ok || chosen.ID != entryID {
		return false, nil
	}
	if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, advice.Stopped); err != nil {
		return false, err
	}
	changed, err := s.Advice.OfferTip(ctx, store.Tip{Principal: p.ID, Repository: repo, Entry: chosen.ID, Pain: advice.Stopped, RoomID: room.Name})
	if err != nil {
		return false, err
	}
	if changed {
		s.Metrics.AdviceTip(ctx, chosen.ID, "offered")
	}
	return s.Advice.ActOnTip(ctx, p.ID, repo, chosen.ID, act)
}

// adviceSeen serves POST /api/advice/seen: opening the bell clears the unread dot without changing updated_at.
func (s *Server) adviceSeen(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	if err := s.Advice.MarkTipsSeen(r.Context(), p.ID); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adviceSwitches serves PUT /api/advice/switches.
func (s *Server) adviceSwitches(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Ask   bool `json:"ask"`
		Start bool `json:"start"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if err := s.Advice.SetAdvicePrefs(r.Context(), p.ID, store.AdvicePrefs{Ask: in.Ask, Start: in.Start}); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func adviceBody(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	var extra struct{}
	if err := dec.Decode(into); err != nil || !errors.Is(dec.Decode(&extra), io.EOF) {
		http.Error(w, "the body is not what this route takes", http.StatusBadRequest)
		return false
	}
	return true
}

// adviceDown logs no answer and no person: only that the store failed.
func (s *Server) adviceDown(w http.ResponseWriter, r *http.Request, err error) {
	s.log().WarnContext(r.Context(), "recommendations unavailable", errAttr(err))
	http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
}
```

In `server.go`, add the fields `Advice AdviceStore` and `AdviceEntries []advice.Entry`, and register the routes only when `Advice` is set:

```go
if s.Advice != nil {
	mux.HandleFunc("GET /api/rooms/{id}/advice", s.roomAdviceRoute)
	mux.HandleFunc("POST /api/rooms/{id}/advice", s.roomAdviceRoute)
	mux.HandleFunc("GET /api/advice", s.adviceList)
	mux.HandleFunc("POST /api/advice/tips", s.adviceAct)
	mux.HandleFunc("POST /api/advice/seen", s.adviceSeen)
	mux.HandleFunc("PUT /api/advice/switches", s.adviceSwitches)
}
```

In `install.go`, add `Recommendations bool` with the tag `json:"recommendations"` to the capabilities, set to `s.Advice != nil`.

In `internal/summary/flow.go`, beside `countHuman`:

```go
// MostSteered is the most messages people sent to one run while it was open.
func (st State) MostSteered() int {
	most := 0
	for _, r := range st.flow.runs {
		steered, _ := st.flow.countHuman(r.from, r.to)
		most = max(most, steered)
	}
	return most
}
```

Test it in `flow_test.go` with two messages sent to one run and one sent to another: it answers 2.

In `broker.go`, beside `humans.Subscriptions = st`:

```go
if rec := cfg.Human.Recommendations; rec.On() {
	entries, err := advice.Catalogue(rec.DisabledEntries)
	if err != nil {
		return err
	}
	humans.Advice, humans.AdviceEntries = st, entries
}
```

- [ ] **Step 5: Count, without saying who or where**

In `internal/metrics/metrics.go`, three counters with closed labels, safe on a nil `*Set` as the others are:

| Counter in Go | Method | Label |
|---|---|---|
| `rooms_advice_questions_total` | `AdviceAsked(ctx)` | None |
| `rooms_advice_answers_total` | `AdviceAnswered(ctx, answer)` | `answer`: the four answers, `closed` |
| `rooms_advice_tips_total` | `AdviceTip(ctx, entry, result)` | `entry`: the catalogue's ids; `result`: `offered`, `shown`, `kept`, `used`, `dismissed` |

They are served as `maku_rooms_advice_*`. They go through the file's `closed(set, value)`. Test that a value outside the set never becomes a label.

- [ ] **Step 6: Run the tests**

Run: `go build ./... && go test ./internal/humanapi ./internal/summary ./internal/config ./internal/metrics ./internal/app && task chart:check`
Expected: every test passes

- [ ] **Step 7: Commit**

```bash
git add internal charts
git commit -m "feat(broker): ask what went wrong, and offer one tip"
```

### Task 5: The line at the next start

**Files:**

- Modify: `internal/humanapi/{advice,handoff}.go`, `internal/maku/client.go`, `internal/app/maku.go`, and the relay's start form in `internal/maku/`
- Test: `internal/humanapi/advice_test.go`, `internal/app/maku_test.go`

**Interfaces:**

- Consumes: `store.Tip.AtStart()`, `(*Server).tipView`.
- Produces: `tip` on the answer of `POST /api/handoffs/{id}/check` and the MCP tool `handoff_check`: `{"entry", "pain", "line", "insert"?}`. One field serves the web form, `maku start` and the MCP start form.

- [ ] **Step 1: Write the failing test**

```go
func TestTheNextStartShowsTheTipOnce(t *testing.T) {
	st := newFakeAdvice()
	st.offer(store.Tip{Principal: "human:dev1", Repository: "acme/web", Entry: "scope", Pain: "off_course", RoomID: roomID, State: "open", Fresh: true})
	s := &Server{Advice: st, AdviceEntries: mustCatalogue(t)}
	p := authn.Principal{ID: "human:dev1", Kind: envelope.ActorHuman}
	if got := s.startTip(t.Context(), p, "acme/other"); got != nil {
		t.Fatalf("another repository: %+v", got)
	}
	if got := s.startTip(t.Context(), p, "Acme/Web"); got == nil || got.Entry != "scope" {
		t.Fatalf("the next start: %+v", got)
	}
	if got := s.startTip(t.Context(), p, "acme/web"); got != nil {
		t.Fatalf("shown twice: %+v", got)
	}
	p.Sponsored = true
	if got := s.startTip(t.Context(), p, "acme/web"); got != nil {
		t.Fatalf("a sponsored caller: %+v", got)
	}
}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/humanapi -run NextStart`
Expected: build failure, no `startTip`

- [ ] **Step 3: Write it**

```go
// startTip is the tip p sees when they start on repository, counted as shown; nil when there is none. A
// failure costs the tip, never the start.
func (s *Server) startTip(ctx context.Context, p authn.Principal, repository string) *adviceTip {
	if s.Advice == nil || p.Sponsored || p.Kind != envelope.ActorHuman {
		return nil
	}
	prefs, err := s.Advice.AdvicePrefs(ctx, p.ID)
	if err != nil || !prefs.Start {
		return nil
	}
	tips, err := s.Advice.Tips(ctx, p.ID)
	if err != nil {
		return nil
	}
	repository = strings.ToLower(repository)
	slices.SortStableFunc(tips, func(a, b store.Tip) int { // the one they kept comes first
		switch {
		case a.Kept == b.Kept:
			return 0
		case a.Kept:
			return -1
		}
		return 1
	})
	for _, t := range tips {
		view := s.tipView(t)
		if t.Repository != repository || !t.AtStart() || view == nil {
			continue
		}
		if ok, err := s.Advice.ActOnTip(ctx, p.ID, repository, t.Entry, "shown"); err != nil || !ok {
			return nil
		}
		s.Metrics.AdviceTip(ctx, t.Entry, "shown")
		return view
	}
	return nil
}
```

Add `Tip *adviceTip` with the tag `json:"tip,omitempty"` to `handoffChecked`. Set it from `startTip(ctx, p, checked.Repository)` in the HTTP route and in `handoff_check`, after the check succeeded. In `internal/maku/client.go`, add to `HandoffCheckResponse`:

```go
// Tip is one thing to try, from the last task that went badly on this repository.
Tip *struct {
	Pain string `json:"pain"`
	Line string `json:"line"`
} `json:"tip,omitempty"`
```

and beside `HandoffCard`:

```go
var painWords = map[string]string{
	"off_course": "went off course", "not_done": "was not really done",
	"hard_to_review": "was hard to review", "stopped": "stopped before the end",
}

// HandoffTip is the tip's one line for a terminal or a form, "" without one.
func HandoffTip(checked HandoffCheckResponse) string {
	if checked.Tip == nil || painWords[checked.Tip.Pain] == "" {
		return ""
	}
	return fmt.Sprintf("Last time this %s. %s", painWords[checked.Tip.Pain], SafeText(checked.Tip.Line))
}
```

`maku start` prints it on its own line after the plan. The relay's start form puts it at the end of the form's message. Test both: the line is there with a tip, and the output is unchanged without one.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/humanapi ./internal/maku ./internal/app`
Expected: `ok` three times

- [ ] **Step 5: Document, commit, and open pull request B**

Add the six routes to `reference/api.md`, the setting to `reference/config.md`, the counters to `reference/metrics.md`, and what is stored and for how long to `concepts/security.md`, with the sentence "An operator with database access can read these rows".

```bash
task check
git add internal charts website
git commit -m "feat: one tip when the next task starts"
```

---

## Pull request C: the page

### Task 6: The question and the tip in the room

**Files:**

- Create: `web/src/advice-api.ts`, `web/src/advice.ts`
- Modify: `web/src/ended.ts`, `web/src/room.ts`, `web/src/app.css`
- Test: `web/test/advice.test.ts`

**Interfaces:**

- Consumes: the routes of Task 4, `api()` from `api.ts`, `el` and `button` from `controls.ts`.
- Produces: `Tip`, `RoomAdvice`, `fetchRoomAdvice`, `answerRoom`, `actOnTip`, `markTipsSeen`, `fetchAdvice`, `setSwitches`; `mountAdvice(roomID, get): { el: HTMLElement; load(): void }`.

- [ ] **Step 1: Write the failing test**

```ts
// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { expect, test } from "vitest";
import { mountAdvice } from "../src/advice";

const tip = { repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.",
  insert: "Leave alone: ", source: "https://maku.build/docs/", state: "open", kept: false, new: true, at: "2027-04-02T10:00:00Z" };
const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { "Content-Type": "application/json" } });
const settle = () => new Promise((r) => setTimeout(r));

function page(first: unknown, after: unknown = { ask: false, answer: "off_course", tip }) {
  const sent: { url: string; body: unknown }[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    if (!init?.method || init.method === "GET") return json(first);
    sent.push({ url: String(url), body: JSON.parse(String(init.body)) });
    return String(url).endsWith("/tips") ? new Response(null, { status: 204 }) : json(after);
  }) as typeof fetch;
  const a = mountAdvice("k3f7a2qz", get);
  document.body.replaceChildren(a.el);
  a.load();
  return { a, sent };
}
const press = (name: string) => [...document.querySelectorAll("button")].find((b) => (b.getAttribute("aria-label") ?? b.textContent) === name)!.click();

test("a task that went well shows nothing", async () => {
  const { a } = page({ ask: false });
  await settle();
  expect(a.el.hidden).toBe(true);
});

test("one tap answers, and the tip takes the question's place", async () => {
  const { a, sent } = page({ ask: true });
  await settle();
  expect(a.el.textContent).toContain("What went wrong?");
  press("Off course");
  await settle();
  expect(sent[0]).toEqual({ url: "/api/rooms/k3f7a2qz/advice", body: { answer: "off_course" } });
  expect(a.el.textContent).toContain(tip.line);
  expect(a.el.textContent).not.toContain("What went wrong?");
});

test("closing the question leaves nothing", async () => {
  const { a, sent } = page({ ask: true }, { ask: false, answer: "closed" });
  await settle();
  press("Close the question");
  await settle();
  expect(sent[0].body).toEqual({ answer: "closed" });
  expect(a.el.hidden).toBe(true);
});

test("a tip is kept or dismissed, with a Change link when answered", async () => {
  const { a, sent } = page({ ask: false, answer: "off_course", tip });
  await settle();
  press("Add to my next task");
  await settle();
  expect(sent[0].body).toEqual({ repository: "acme/web", entry: "scope", act: "kept", room: "k3f7a2qz" });
  expect(a.el.textContent).toContain("It will be in your next request on acme/web.");
  expect(a.el.textContent).toContain("Change");
  press("Change");
  expect(a.el.textContent).toContain("What went wrong?");
  press("Cancel changing the answer");
  expect(a.el.textContent).toContain("It will be in your next request on acme/web.");
});

test("something else shows Noted. with a Change link", async () => {
  const { a, sent } = page({ ask: false, answer: "other" }, { ask: false, answer: "not_done", tip });
  await settle();
  expect(a.el.textContent).toContain("Noted.");
  press("Change");
  expect(a.el.textContent).toContain("What went wrong?");
  press("Not really done");
  await settle();
  expect(sent[0].body).toEqual({ answer: "not_done" });
  expect(a.el.textContent).toContain(tip.line);
});

test("a stopped tip offers no Change link", async () => {
  const { a } = page({ ask: false, answer: "stopped", tip: { ...tip, pain: "stopped" } });
  await settle();
  expect(a.el.textContent).toContain(tip.line);
  expect(a.el.textContent).not.toContain("Change");
});

test("a broker that fails shows nothing", async () => {
  const a = mountAdvice("k3f7a2qz", (async () => new Response("", { status: 503 })) as typeof fetch);
  a.load();
  await settle();
  expect(a.el.hidden).toBe(true);
});
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd web && npx vitest run advice`
Expected: FAIL, no module `../src/advice`

- [ ] **Step 3: Write the client**

```ts
// SPDX-License-Identifier: Apache-2.0

// The person's own recommendations: what a finished task asks them, and their tips.

import { api } from "./api";

export interface Tip {
  repository: string; entry: string; pain: string; line: string; insert?: string; source: string;
  room?: string; state: "open" | "used" | "dismissed"; kept: boolean; new: boolean; at: string;
}
export interface RoomAdvice { ask: boolean; answer?: string; tip?: Tip }
export interface Advice { tips: Tip[]; ask: boolean; start: boolean }

const send = (method: string, body: unknown): RequestInit =>
  ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

async function read<T>(r: Response): Promise<T> {
  if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
  return r.json() as Promise<T>;
}
async function done(r: Response): Promise<void> {
  if (!r.ok) throw new Error(`Recommendations are unavailable (${r.status}).`);
}

const roomPath = (id: string) => `/api/rooms/${encodeURIComponent(id)}/advice`;
export const fetchRoomAdvice = async (id: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), {}, get));
export const answerRoom = async (id: string, answer: string, get: typeof fetch) => read<RoomAdvice>(await api(roomPath(id), send("POST", { answer }), get));
export const fetchAdvice = async (get: typeof fetch) => read<Advice>(await api("/api/advice", {}, get));
export const actOnTip = async (t: Pick<Tip, "repository" | "entry" | "room">, act: "kept" | "used" | "dismissed", get: typeof fetch) =>
  done(await api("/api/advice/tips", send("POST", { repository: t.repository, entry: t.entry, act, ...(t.room ? { room: t.room } : {}) }), get));
export const markTipsSeen = async (get: typeof fetch) => done(await api("/api/advice/seen", { method: "POST" }, get));
export const setSwitches = async (v: { ask: boolean; start: boolean }, get: typeof fetch) => done(await api("/api/advice/switches", send("PUT", v), get));
```

- [ ] **Step 4: Write the line**

```ts
// SPDX-License-Identifier: Apache-2.0

// One line under a finished task's outcome, for the person who started it: what went wrong, then one thing
// to try next time. It is a bonus: on any failure it is not there.

import { actOnTip, answerRoom, fetchRoomAdvice, type RoomAdvice, type Tip } from "./advice-api";
import { button, el } from "./controls";
import { icon } from "./icons";

const ANSWERS: [string, string][] = [
  ["off_course", "Off course"], ["not_done", "Not really done"], ["hard_to_review", "Hard to review"], ["other", "Something else"],
];

export function mountAdvice(roomID: string, get: typeof fetch = fetch): { el: HTMLElement; load(): void } {
  const root = el("aside", { className: "advice", hidden: true });
  root.setAttribute("aria-label", "A tip for next time");
  root.setAttribute("aria-live", "polite");
  let loaded = false;
  let current: RoomAdvice | undefined;

  const canChange = (a?: RoomAdvice) => !!a?.answer && a.answer !== "closed" && a.answer !== "stopped";
  const changeBtn = () => button("Change", "advice-change", () => question(true));
  const show = (...kids: Node[]) => { root.replaceChildren(...kids); root.hidden = kids.length === 0; };
  const attempt = async (work: () => Promise<void>) => {
    root.querySelectorAll("button").forEach((b) => { b.disabled = true; });
    try { await work(); } catch { show(); }
  };
  const question = (editing = false) => {
    const close = editing && current
      ? button("", "advice-cancel", () => paint(current!))
      : button("", "advice-close", () => void attempt(async () => paint(await answerRoom(roomID, "closed", get))));
    close.setAttribute("aria-label", editing ? "Cancel changing the answer" : "Close the question");
    close.append(icon("x"));
    show(el("span", { className: "advice-text", textContent: "What went wrong?" }),
      ...ANSWERS.map(([id, label]) => button(label, "advice-answer", () => void attempt(async () => paint(await answerRoom(roomID, id, get))))), close);
  };
  const offer = (t: Tip, changeable: boolean) => {
    if (t.state !== "open") return show();
    const extra = changeable ? [changeBtn()] : [];
    if (t.kept) return show(el("span", { className: "advice-text", textContent: `It will be in your next request on ${t.repository}.` }), ...extra);
    show(el("span", { className: "advice-text", textContent: t.line }),
      button("Add to my next task", "advice-keep", () => void attempt(async () => {
        await actOnTip(t, "kept", get);
        const kept = { ...t, kept: true };
        if (current) current = { ...current, tip: kept };
        offer(kept, changeable);
      })),
      button("Dismiss", "advice-dismiss", () => void attempt(async () => { await actOnTip(t, "dismissed", get); show(); })),
      ...extra);
  };
  const paint = (a: RoomAdvice) => {
    current = a;
    if (a.ask) question(false);
    else if (a.tip) offer(a.tip, canChange(a));
    else if (a.answer === "other") show(el("span", { className: "advice-text", textContent: "Noted." }), changeBtn());
    else show();
  };

  return {
    el: root,
    load() {
      if (loaded) return;
      loaded = true;
      fetchRoomAdvice(roomID, get).then(paint, () => show());
    },
  };
}
```

In `ended.ts`, take an option `below?: HTMLElement` and append it between `outcome` and `list.el`. In `room.ts`, when the install's `capabilities.recommendations` is true, pass `mountAdvice(id, o.get).el` as `below`, and call `load()` where the summary is applied and `isEnded(sum)` holds. An install that is off makes no request.

```css
.advice { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); padding-block: var(--space-2); color: var(--muted-foreground); font-size: var(--text-small); }
.advice[hidden] { display: none; }
.advice-text { flex: 1 1 16rem; }
```

The tokens are those at the top of `app.css`.

- [ ] **Step 5: Run the tests**

Run: `cd web && npx tsc --noEmit && npx vitest run`
Expected: no type error, every test passes

- [ ] **Step 6: Look at it, and commit**

In `web/preview`, at 390 and 1280 px in both themes: the question, each answer, the kept tip. It is one line on a wide screen, and quieter than the outcome above it.

```bash
(cd web && npm run build)
git add web internal/humanapi/ui/dist
git commit -m "feat(web): ask what went wrong, under a finished task"
```

### Task 7: The start form

**Files:**

- Modify: `web/src/newtask.ts`, the type of the check's answer it reads
- Test: `web/test/newtask.test.ts`

**Interfaces:**

- Consumes: `tip` on the check's answer (Task 5); `fetchAdvice`, `actOnTip` (Task 6).

- [ ] **Step 1: Write the failing tests**

Use the file's own helper that answers a plan and its check.

```ts
test("the plan shows the tip, and Add completes the request", async () => {
  const { form, calls } = await planned({ tip: { repository: "acme/web", entry: "scope", pain: "off_course", line: "Next time, say what to leave alone: a path or a feature.", insert: "Leave alone: " } });
  expect(form.querySelector(".new-task-tip")!.textContent).toContain("Last time this went off course.");
  form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
  const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
  expect(text.value.endsWith("\nLeave alone: ")).toBe(true);
  expect(document.activeElement).toBe(text);
  expect(calls.at(-1)!.body).toMatchObject({ act: "used", entry: "scope" });
});

test("no tip, no line", async () => {
  const { form } = await planned({});
  expect(form.querySelector(".new-task-tip")).toBeNull();
});

test("a kept tip prefills only the matching selected repository, with no leading newline, and is marked used on submit", async () => {
  const { form, calls } = await opened({ advice: { ask: true, start: true, tips: [{ repository: "acme/web", entry: "scope", pain: "off_course", line: "…", insert: "Leave alone: ", state: "open", kept: true }] }, repos: ["acme/api", "acme/web"] });
  const repo = form.querySelector<HTMLSelectElement>("select[name=repository]")!;
  const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
  expect(repo.value).toBe("");
  expect(text.value).toBe("");
  repo.value = "acme/web";
  repo.dispatchEvent(new Event("change"));
  expect(repo.value).toBe("acme/web");
  expect(text.value).toBe("Leave alone: ");
  expect(calls.filter((c) => c.url === "/api/advice/tips")).toHaveLength(0);
  repo.value = "acme/api";
  repo.dispatchEvent(new Event("change"));
  expect(text.value).toBe("");
  repo.value = "acme/web";
  repo.dispatchEvent(new Event("change"));
  text.value = "Leave alone: billing\nFix login";
  text.dispatchEvent(new Event("input"));
  form.querySelector("form")!.requestSubmit();
  await settle();
  expect(calls.find((c) => c.url === "/api/advice/tips")?.body).toMatchObject({ act: "used", entry: "scope" });
});

test("Add into an empty textarea inserts no leading newline", async () => {
  const { form } = await planned({ tip: { repository: "acme/web", entry: "scope", pain: "off_course", line: "…", insert: "Leave alone: " } });
  const text = form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!;
  text.value = "";
  form.querySelector<HTMLButtonElement>("[data-act=tip-add]")!.click();
  expect(text.value).toBe("Leave alone: ");
});

test("a draft is never overwritten by a kept tip", async () => {
  const form = await opened({ draft: "Fix the footer", advice: { ask: true, start: true, tips: [{ repository: "acme/web", entry: "scope", insert: "Leave alone: ", state: "open", kept: true }] } });
  expect(form.querySelector<HTMLTextAreaElement>("textarea[name=text]")!.value).toBe("Fix the footer");
});
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx vitest run newtask`
Expected: FAIL, no `.new-task-tip`

- [ ] **Step 3: Write it**

```ts
const PAINS: Record<string, string> = {
  off_course: "went off course", not_done: "was not really done", hard_to_review: "was hard to review", stopped: "stopped before the end",
};

// tipLine is one thing to try, from the last task that went badly on this repository.
function tipLine(tip: Tip, add: (insert: string) => void, get: typeof fetch): HTMLElement {
  const line = el("p", { className: "hint new-task-tip" });
  line.append(`Last time this ${PAINS[tip.pain] ?? "went badly"}. ${tip.line} `);
  const act = (what: "used" | "dismissed") => { line.remove(); void actOnTip(tip, what, get).catch(() => {}); };
  if (tip.insert) line.append(button("Add", "tip-add", () => { act("used"); add(tip.insert!); }));
  const close = button("", "tip-dismiss", () => act("dismissed"));
  close.setAttribute("aria-label", "Dismiss the tip");
  close.append(icon("x"));
  line.append(close);
  return line;
}

// complete puts a tip's words on their own line at the end of the request, the cursor after them.
const complete = (insert: string) => {
  const base = text.value.trimEnd();
  text.value = base ? `${base}\n${insert}` : insert;
  text.focus();
  text.setSelectionRange(text.value.length, text.value.length);
};
```

In `renderChecked`, after `renderPlanCard(checked)`, push `tipLine(checked.tip, complete, get)` when there is a tip. When the form is built with no draft and the install has recommendations, read `fetchAdvice(get)` once and hold `keptTips = res.tips.filter((t) => t.kept && t.insert)`. Never overwrite `repository.value`:

```ts
let keptTips: Tip[] = [];
let appliedTip: Tip | undefined;
const canPrefill = () => !text.value || (!!appliedTip && text.value === appliedTip.insert);
const syncKeptTip = () => {
  if (!canPrefill()) return;
  const repo = repository.value.toLowerCase();
  const match = repo ? keptTips.find((t) => t.repository.toLowerCase() === repo && t.insert) : undefined;
  if (match) {
    appliedTip = match;
    text.value = match.insert!; // no leading newline
  } else if (appliedTip) {
    text.value = "";
    appliedTip = undefined;
  }
};
```

Call `syncKeptTip()` when `fetchAdvice(get)` resolves and on `repository`'s `change` event. Do **not** call `actOnTip(tip, "used", get)` when the form opens: abandoning New Task must not burn the tip. On `form.onsubmit`, if `appliedTip?.insert && text.value.includes(appliedTip.insert)`, capture `const usedTip = appliedTip; appliedTip = undefined;` and `await actOnTip(usedTip, "used", get).catch(() => {})` before calling `/api/handoffs/{id}/check` (inside `continueHandoff`), so `startTip` sees `state = "used"` and does not re-show it on the plan card. If the user deleted the prefilled text before submitting, clear `appliedTip` without marking it `used`. A failure changes nothing. A kept tip with no `insert` waits for the plan, which shows its line.

- [ ] **Step 4: Run the tests, and commit**

Run: `cd web && npx tsc --noEmit && npx vitest run`
Expected: every test passes

```bash
(cd web && npm run build)
git add web internal/humanapi/ui/dist
git commit -m "feat(web): one tip when the next task starts"
```

### Task 8: The bell

**Files:**

- Create: `web/src/bell.ts`
- Modify: `web/src/{icons,shell,room,bottombar,settings,install-banner}.ts`, `web/src/app.css`
- Test: `web/test/bell.test.ts`

**Interfaces:**

- Consumes: `fetchAdvice`, `actOnTip`, `markTipsSeen`, `setSwitches` (Task 6), `disclosure(btn, panel)`.
- Produces: `mountBell(host: HTMLElement, get: typeof fetch): void` (adds nothing when the install is off or when `tips.length === 0`); `renderAdviceSwitches(a, flip)` (shared between the bell panel and `/system` in `settings.ts`).

- [ ] **Step 1: Write the failing test**

```ts
// SPDX-License-Identifier: Apache-2.0
// @vitest-environment jsdom
import { expect, test } from "vitest";
import { mountBell } from "../src/bell";

const settle = () => new Promise((r) => setTimeout(r));
const tip = (over: object) => ({ repository: "acme/web", entry: "scope", pain: "off_course", line: "Say what to leave alone.", source: "https://maku.build/docs/", state: "open", kept: false, new: false, at: "2027-04-02T10:00:00Z", ...over });
async function bell(tips: object[], on = true) {
  const sent: { url: string; body?: unknown }[] = [];
  const get = (async (url: string, init?: RequestInit) => {
    if (init?.method === "PUT" || init?.method === "POST") {
      sent.push({ url: String(url), body: init.body ? JSON.parse(String(init.body)) : undefined });
      return new Response(null, { status: 204 });
    }
    const body = String(url).includes("/api/install") ? { unsafe: [], version: "t", capabilities: { recommendations: on } } : { tips, ask: true, start: true };
    return new Response(JSON.stringify(body), { status: 200 });
  }) as typeof fetch;
  const host = document.createElement("div");
  document.body.replaceChildren(host);
  mountBell(host, get);
  await settle(); await settle();
  return { host, sent, btn: host.querySelector<HTMLButtonElement>("[data-act=bell]") };
}

test("an install that is off shows no bell", async () => {
  expect((await bell([], false)).btn).toBeNull();
});

test("no tips hides the bell", async () => {
  expect((await bell([])).btn).toBeNull();
});

test("opening the bell clears the unread dot via POST /api/advice/seen", async () => {
  const { btn, sent } = await bell([tip({ new: true }), tip({ entry: "split", new: true })]);
  expect(btn!.hasAttribute("data-new")).toBe(true);
  expect(btn!.getAttribute("aria-label")).toBe("Recommendations, something new");
  expect(btn!.textContent).toBe("");
  btn!.click();
  await settle();
  expect(sent[0].url).toBe("/api/advice/seen");
  expect(btn!.hasAttribute("data-new")).toBe(false);
  expect(btn!.getAttribute("aria-label")).toBe("Recommendations");
});

test("open and past tips, by repository", async () => {
  const { host, btn } = await bell([tip({ room: "k3f7a2qz" }), tip({ entry: "split", line: "Hand over one part.", state: "used" }), tip({ repository: "acme/api", entry: "why", line: "Ask for the why." })]);
  btn!.click();
  expect([...host.querySelectorAll("h2")].map((h) => h.textContent)).toEqual(["Open", "History"]);
  expect([...host.querySelectorAll("h3")].map((h) => h.textContent)).toEqual(["acme/web", "acme/api", "acme/web"]);
  expect(host.querySelector<HTMLAnchorElement>("a[href='/r/k3f7a2qz']")).not.toBeNull();
});

test("a switch is saved with the other one's value", async () => {
  const { host, btn, sent } = await bell([tip({})]);
  btn!.click();
  host.querySelector<HTMLInputElement>("input[name=ask]")!.click();
  await settle();
  expect(sent.at(-1)).toEqual({ url: "/api/advice/switches", body: { ask: false, start: true } });
});
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd web && npx vitest run bell`
Expected: FAIL, no module `../src/bell`

- [ ] **Step 3: Write it**

In `icons.ts`: `bell: ["M4 11.25V7a4 4 0 0 1 8 0v4.25l1 1.25H3z", "M6.75 14h2.5"],`

```ts
// SPDX-License-Identifier: Apache-2.0

// The bell: the person's own tips, open and past, and two switches. Hidden until at least one tip exists;
// a dot says an open tip has not been seen, and opening the panel clears it. Nothing in it is urgent, so
// there is no number. It adds nothing when the install has recommendations off.

import { actOnTip, type Advice, fetchAdvice, markTipsSeen, setSwitches, type Tip } from "./advice-api";
import { button, el } from "./controls";
import { disclosure } from "./disclosure";
import { icon } from "./icons";
import { fetchInstall } from "./install-banner";

const DID = { open: "", used: "Used", dismissed: "Dismissed" } as const;

export function mountBell(host: HTMLElement, get: typeof fetch = fetch): void {
  const slot = el("div", { className: "bell" });
  slot.hidden = true;
  host.append(slot);
  void (async () => {
    const install = await fetchInstall(get);
    if (!install?.capabilities?.recommendations) { slot.remove(); return; }
    let advice = await fetchAdvice(get);
    if (!advice.tips.length) { slot.remove(); return; }
    const btn = button("", "bell", () => {});
    btn.append(icon("bell"));
    const panel = el("div", { className: "bell-panel" });
    const mark = () => {
      const fresh = advice.tips.some((t) => t.new);
      btn.toggleAttribute("data-new", fresh);
      btn.setAttribute("aria-label", fresh ? "Recommendations, something new" : "Recommendations");
    };
    const paint = () => { mark(); panel.replaceChildren(...contents(advice, act, flip)); };
    const act = (t: Tip, what: "kept" | "dismissed") => {
      void actOnTip(t, what, get).then(async () => { advice = await fetchAdvice(get); paint(); }).catch(() => {});
    };
    const flip = (v: { ask: boolean; start: boolean }) => {
      const before = advice;
      advice = { ...advice, ...v };
      void setSwitches(v, get).catch(() => { advice = before; paint(); });
    };
    paint();
    disclosure(btn, panel);
    btn.addEventListener("click", () => {
      if (panel.hidden || !advice.tips.some((t) => t.new)) return;
      advice = { ...advice, tips: advice.tips.map((t) => ({ ...t, new: false })) };
      mark();
      void markTipsSeen(get).catch(() => {});
    });
    slot.append(btn, panel);
    slot.hidden = false;
  })().catch(() => slot.remove());
}

function contents(a: Advice, act: (t: Tip, what: "kept" | "dismissed") => void, flip: (v: { ask: boolean; start: boolean }) => void): HTMLElement[] {
  const out: HTMLElement[] = [];
  for (const [title, tips] of [["Open", a.tips.filter((t) => t.state === "open")], ["History", a.tips.filter((t) => t.state !== "open")]] as const) {
    if (!tips.length) continue;
    const section = el("section");
    section.append(el("h2", { textContent: title }));
    for (const repository of new Set(tips.map((t) => t.repository))) {
      const list = el("ul");
      for (const t of tips.filter((x) => x.repository === repository)) list.append(row(t, act));
      section.append(el("h3", { textContent: repository }), list);
    }
    out.push(section);
  }
  out.push(renderAdviceSwitches(a, flip));
  return out;
}

// renderAdviceSwitches is shared by the bell panel and /system so users can turn recommendations off
// before any tip exists.
export function renderAdviceSwitches(a: Pick<Advice, "ask" | "start">, flip: (v: { ask: boolean; start: boolean }) => void, cls = "bell-switches"): HTMLElement {
  const ask = check("ask", "Ask me what went wrong", a.ask);
  const start = check("start", "Show a tip when I start a task", a.start);
  const changed = () => flip({ ask: ask.input.checked, start: start.input.checked });
  ask.input.onchange = changed;
  start.input.onchange = changed;
  const switches = el("div", { className: cls });
  switches.append(ask.label, start.label);
  return switches;
}

function row(t: Tip, act: (t: Tip, what: "kept" | "dismissed") => void): HTMLElement {
  const li = el("li");
  li.append(el("span", { textContent: t.line }));
  if (t.room) li.append(el("a", { href: `/r/${t.room}`, textContent: "Task" }));
  if (t.state !== "open") li.append(el("span", { className: "hint", textContent: DID[t.state] }));
  else {
    if (!t.kept) li.append(button("Add to my next task", "bell-keep", () => act(t, "kept")));
    li.append(button("Dismiss", "bell-dismiss", () => act(t, "dismissed")));
  }
  return li;
}

function check(name: string, text: string, on: boolean): { label: HTMLElement; input: HTMLInputElement } {
  const input = el("input", { type: "checkbox", name, checked: on });
  const label = el("label");
  label.append(input, ` ${text}`);
  return { label, input };
}
```

Add `recommendations?: boolean` to the capabilities type in `install-banner.ts`. Call `mountBell(headerActions, opts.get)` in `shell.ts` and `mountBell(headerActions, o.get)` in `room.ts`, just before the theme button. On a phone, `bottombar.ts` calls it on the **More** panel: there the panel opens in place, in the flow, not over the panel.

In `web/src/settings.ts` (`systemPage`), when `install?.capabilities?.recommendations` is true, read `fetchAdvice(get)` and append a small **Recommendations** `<section>` carrying `renderAdviceSwitches(advice, flip, "settings-switches")` so a user can always turn off `"Ask me what went wrong"` and `"Show a tip when I start a task"` before any tip exists (when the bell is hidden). If `recommendations` is off or `fetchAdvice` fails, render nothing. Add a test verifying `/system` renders the switches when on and omits them when off.

- [ ] **Step 4: Run the tests**

Run: `cd web && npx tsc --noEmit && npx vitest run`
Expected: every test passes. Tests that count a page's requests learn the new address.

- [ ] **Step 5: Look at it**

In `web/preview`, at 390 and 1280 px in both themes: no tip (bell hidden; switches on `/system`), one new tip (opening clears the dot), ten tips in three repositories, and the header with the install off, which must look as it does today. Use the keyboard alone: open, act, Escape.

- [ ] **Step 6: Document, commit, and open pull request C**

Write `use/recommendations.md`: when Maku asks, who sees it, the eight tips, the two switches, how an install turns it off, and what is stored. Link it from `use/_index.md` and from `use/workflow/when-things-go-wrong.md`. Add the bell to `use/interfaces/web-ui.md`, the entry to `status.md` as experimental, and the bell to `web/DESIGN.md`.

```bash
(cd web && npm run build)
task check
git add web internal/humanapi/ui/dist website
git commit -m "feat(web): a bell with your tips"
```

---

## The gate before stage 2

After 30 days of real use:

```promql
sum(increase(maku_rooms_advice_answers_total{answer!="closed"}[30d])) / sum(increase(maku_rooms_advice_questions_total[30d]))
sum(increase(maku_rooms_advice_tips_total{result="used"}[30d])) / sum(increase(maku_rooms_advice_tips_total{result="offered"}[30d]))
```

| Result | Then |
|---|---|
| At least a quarter answered, and a third used | The owner decides on stage 2, and it gets its plan: fixes sent to maintainers, before and after, the day-one check, trusted skills |
| Less | Stage 2 does not start. Read which answers and entries people reject, then change stage 1 or remove it |
| Under 20 questions in 30 days | Too few to tell. Wait, or ask people directly |

An answer that is changed counts twice, so the first number is a little high. The second divides tips used (from the room or at the start) by tips offered in a room (`OfferTip` returning `changed = true`, including a `stopped` tip materialized on keep/dismiss), so room-only dismissals and keeps cannot skew the denominator the way `shown` did.

Stage 3 (Slack, the digest, the model pass, the link to public skills) waits for stage 2's own numbers.
