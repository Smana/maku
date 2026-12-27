# Better Defaults Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every task gets a smaller change, runs the checks its repository declares, and tells the person who reviews it where to look.

**Architecture:** Three changes to text the factory already writes (the implementer's brief, the reviewer's brief, the hand-off comment) and one change of default (`checks` is on unless `false`, and only for a repository that declares checks). The hand-off facts are pure functions over the diff the merge gate has already read, in one new file. No new field in a Task, no new route, no migration.

**Tech Stack:** Go 1.27 (stdlib `testing`), controller-gen for one CRD description.

**Spec:** [Better defaults for every task](../specs/2026-12-27-better-defaults-design.md)

## Global Constraints

- Nothing here blocks a merge, sends a pull request back, or changes a decision of the merge gate.
- A brief stays within AgentRun's 16,384 bytes, a resumed one included.
- Repository checks run on public tasks only.
- At most five files per line in the hand-off block, then "and N more". No fact, no block.
- New Go files start with `// SPDX-License-Identifier: Apache-2.0`.
- `task check` passes before every pull request. It needs Docker for `internal/store`.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

Built as one commit per task on `d764b906`. The diffs below come from those commits. Apply them in order.

| Checked | Result |
|---|---|
| `go test ./internal/factory/reconciler`, after Task 4 | Pass |
| The brief, reviewer and hand-off tests, after each of Tasks 1 to 3 | Pass |
| `go vet ./internal/factory/... ./internal/app/...`, after Task 4 | Clean |
| `config`, `catalogue`, `evidence`, `mergepolicy`, `resources`, `forge`, `narrate`, with this change and the rules plan's together | Pass |
| Each task's tests on the code before it | Fail, as each Step 2 shows |
| `task docs`, after Task 5 | Pass |
| **Not run** | `task check` as a whole, `internal/store`, envtest, the image tests, any cluster, any real run |

Two things found while building it, already in the diffs and the spec:

- A resumed run of the longest issue allowed was 35 bytes over the limit with the first wording. The sentence is shorter, and `fit` now replaces the issue's text with a pointer to the room when a resumed brief would not fit.
- A repository without declared checks used to be told "checks are off for this workflow". It is now told that it declares none.

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| A | `feat/smaller-changes` | `feat(factory): ask for the smallest change, and say where to look first` | 1, 2, 3 | #1184 merged |
| B | `feat/declared-checks` | `feat(factory)!: declared checks run in every workflow` | 4, 5 | A |

The rules plan also changes `text.go` and `reconciler.go`. Merge it first, or rebase its remaining pull requests.

## Requirements → Task

| Spec | Task |
|---|---|
| B1 | 1 |
| B2 | 2 |
| B3 | 3 |
| B4 | 4 |
| B5 | 5 |
| "How we know it works" 1 to 5 | The tests of 1 to 4 |
| "How we know it works" 6 | After the release, below |

---

### Task 1: The brief asks for the smallest change

**Files:**

- Modify: `internal/factory/reconciler/text.go`
- Create: `internal/factory/reconciler/smallest_test.go`
- Test: `internal/factory/reconciler/steering_brief_test.go`
- Regenerate: `internal/factory/reconciler/testdata/{first_brief,first_brief_big,revise_brief}.golden`, `images/maku-harness/tests/testdata/split_child_brief.txt`

**Interfaces:**

- Consumes: `firstBriefWithRoutine`, `reviseBrief`, `skillRevisionBlock`, `ResumeNotice`, `taskTextCap`, all in `text.go` or beside it.
- Produces: `smallestChange(that string) string`.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/factory/reconciler/smallest_test.go b/internal/factory/reconciler/smallest_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/smallest_test.go
@@ -0,0 +1,24 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"strings"
+	"testing"
+)
+
+// Better defaults B1: every implementer brief asks for the smallest change; a skill request does not.
+func TestImplementerBriefsAskForTheSmallestChange(t *testing.T) {
+	const rest = "No other refactor, rename, reformat or fix: list it under \"What was left out\".\n"
+	tk := issueTask("3buqdlot", 7, "# Fix the link")
+	if b := FirstBrief(tk, "n0nce234"); !strings.Contains(b, "Make the smallest change that passes the acceptance checks. "+rest) {
+		t.Errorf("first brief:\n%s", b)
+	}
+	if b := smallestChange("that answers the messages below"); b != "Make the smallest change that answers the messages below. "+rest {
+		t.Errorf("revision: %q", b)
+	}
+	skill := firstBriefWithRoutine(tk, "n0nce234", nil, RoutinePrompt{}, nil, nil, &SkillRequestContext{})
+	if strings.Contains(skill, "smallest change") {
+		t.Errorf("a skill request asks for the smallest change:\n%s", skill)
+	}
+}
diff --git a/internal/factory/reconciler/steering_brief_test.go b/internal/factory/reconciler/steering_brief_test.go
--- a/internal/factory/reconciler/steering_brief_test.go
+++ b/internal/factory/reconciler/steering_brief_test.go
@@ -21,10 +21,15 @@ func steered(tk *v1alpha1.Task) *v1alpha1.Task {
 	return tk
 }
 
-// "Briefs per mode", off: today's brief, byte for byte. The goldens are origin/main's output (before
-// steering existed) for the same fixed tasks; a scope-off task must still equal them.
+// "Briefs per mode", off: the plain brief, byte for byte, for the same fixed tasks; a scope-off task must
+// equal them. After a wanted change to a brief: UPDATE_GOLDEN=1 go test -run TestOffBriefsAreTodays.
 func TestOffBriefsAreTodays(t *testing.T) {
-	golden := func(name string) string {
+	golden := func(name, got string) string {
+		if os.Getenv("UPDATE_GOLDEN") != "" {
+			if err := os.WriteFile("testdata/"+name, []byte(got), 0o600); err != nil {
+				t.Fatal(err)
+			}
+		}
 		b, err := os.ReadFile("testdata/" + name)
 		if err != nil {
 			t.Fatal(err)
@@ -34,17 +39,17 @@ func TestOffBriefsAreTodays(t *testing.T) {
 	for _, mode := range []string{"", "off"} {
 		first := issueTask("3buqdlot", 7, "# Fix the link")
 		first.Spec.ScopeMode = mode
-		if FirstBrief(first, "n0nce234") != golden("first_brief.golden") {
+		if b := FirstBrief(first, "n0nce234"); b != golden("first_brief.golden", b) {
 			t.Errorf("mode %q changed the first brief", mode)
 		}
 		big := issueTask("3buqdlot", 7, strings.Repeat("s", 14336))
 		big.Spec.ScopeMode = mode
-		if FirstBrief(big, "n0nce234") != golden("first_brief_big.golden") {
+		if b := FirstBrief(big, "n0nce234"); b != golden("first_brief_big.golden", b) {
 			t.Errorf("mode %q changed the big first brief", mode)
 		}
 		rev := reviseTask()
 		rev.Spec.ScopeMode = mode
-		if b, _ := ReviseBrief(rev, worstLog(), nil, "n0nce234"); b != golden("revise_brief.golden") {
+		if b, _ := ReviseBrief(rev, worstLog(), nil, "n0nce234"); b != golden("revise_brief.golden", b) {
 			t.Errorf("mode %q changed the revision brief", mode)
 		}
 	}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/factory/reconciler -run 'SmallestChange|OffBriefs'`
Expected: build failure, `undefined: smallestChange`.

- [ ] **Step 3: Write the sentence**

```diff
diff --git a/internal/factory/reconciler/text.go b/internal/factory/reconciler/text.go
--- a/internal/factory/reconciler/text.go
+++ b/internal/factory/reconciler/text.go
@@ -153,6 +153,9 @@ func firstBriefWithRoutine(t *v1alpha1.Task, nonce string, sc *Scoped, rp Routin
 		fmt.Fprintf(&b, "Source: %s %s.\n", t.Spec.Source.Kind, t.Spec.Source.Ref)
 	}
 	fmt.Fprintf(&b, "%s\n", brief.ProgressInstruction)
+	if sr == nil { // a skill request writes one new file: its own rules bound it
+		b.WriteString(smallestChange("that passes the acceptance checks"))
+	}
 	b.WriteString(prBodyFor(t, sr))
 	steer, lessonsB, scope := steeringBlock(t, nonce), lessonsBlock(ls, nonce), scopeBlock(sc, nonce)
 	issueScope := ""
@@ -172,17 +175,24 @@ func firstBriefWithRoutine(t *v1alpha1.Task, nonce string, sc *Scoped, rp Routin
 	return fit(b.String(), extra, snapshotBlock(t, fence), t)
 }
 
+// smallestChange bounds a change to what was asked (better defaults B1): what else the agent notices
+// goes to the pull request body's last section.
+func smallestChange(that string) string {
+	return "Make the smallest change " + that + ". No other refactor, rename, reformat or fix: list it under \"What was left out\".\n"
+}
+
 // prBodyInstruction is the pull request body's contract (developer review gap 6): four headings a
 // tech lead reads in a fixed order. The factory appends how to try the change (applier.prBody).
 const prBodyInstruction = "Write the pull request body under four headings, in this order: \"## What changed\", \"## Why\", " +
-	"\"## How it was verified\" (the commands you ran and their result, and which checks you could not run and why), " +
-	"\"## What was left out\". The factory adds how to try the change below them.\n"
+	"\"## How it was verified\" (the commands you ran, their result, and the checks you could not run and why), " +
+	"\"## What was left out\". The factory adds how to try it.\n"
 
 // fit is a first brief: head, then extra (the steering note, the scope), then the snapshot, which
-// becomes a pointer to the room's copy when the three exceed firstCap. With no extra it is today's
-// brief, whatever its length (scoper plan S8).
+// becomes a pointer to the room's copy when the three exceed firstCap. With no extra it may be longer
+// (scoper plan S8), up to what a resumed run's notice leaves of taskTextCap.
 func fit(head, extra, snap string, t *v1alpha1.Task) string {
-	if extra != "" && len(head)+len(extra)+len(snap) > firstCap {
+	n := len(head) + len(extra) + len(snap)
+	if n > firstCap && extra != "" || n+len(ResumeNotice(t)) > taskTextCap {
 		snap = snapshotPointer(t)
 	}
 	return head + extra + snap
@@ -999,6 +1009,9 @@ func reviseBrief(t *v1alpha1.Task, evs []envelope.Event, queued []rooms.Queued,
 	fmt.Fprintf(&b, "The original task is the factory's first task_state message in this room (snapshot sha256 %s): "+
 		"call room_read with sinceSeq 0 to read it. Do not read the live issue: edits and comments made after "+
 		"the task was accepted are not part of it.\n", t.Spec.Source.ContentSHA256)
+	if skillRevisionBlock(t) == "" {
+		b.WriteString(smallestChange("that answers the messages below"))
+	}
 	if len(queued) > 0 {
 		b.WriteString("The messages queued for this run, maintainers' review requests among them, follow the room's log " +
 			queuedHow(fence))
```

- [ ] **Step 4: Rewrite the sample briefs, then read the change**

Run: `UPDATE_GOLDEN=1 go test ./internal/factory/reconciler -run 'TestOffBriefsAreTodays|TestAPartsFirstBrief' && git diff --stat`
Expected: four files changed. Each brief gains the sentence. In `first_brief_big.golden` the issue's text becomes the line "The original task did not fit in this brief", because that sample is the longest issue allowed.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/factory/reconciler`
Expected: `ok`. `TestAResumedFirstBriefFitsTheTaskText` is the one that guards the 16,384 bytes.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/reconciler images/maku-harness/tests/testdata/split_child_brief.txt
git commit -m "feat(factory): ask every implementer for the smallest change"
```

### Task 2: The reviewer says where to look, and what was not asked for

**Files:**

- Modify: `internal/factory/reconciler/text.go`
- Test: `internal/factory/reconciler/smallest_test.go`, `reviewer_brief_test.go`, `text_test.go`

**Interfaces:**

- Consumes: `reviewerRules`, used by every reviewer brief.
- Produces: nothing new. The two lines are text in the verdict's summary, which the verdict comment already quotes.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/factory/reconciler/reviewer_brief_test.go b/internal/factory/reconciler/reviewer_brief_test.go
--- a/internal/factory/reconciler/reviewer_brief_test.go
+++ b/internal/factory/reconciler/reviewer_brief_test.go
@@ -36,8 +36,8 @@ func TestTheReviewerBriefJudgesTheDiffNotTheStory(t *testing.T) {
 		"write one to three lines naming the acceptance checks you verified and the tests you ran or read",
 		"Leave commit out: the platform records the head above as the commit you reviewed.",
 		"Report only defects that affect correctness",
-		"Style, naming, and scope the task did not ask for are not findings.",
-		"an approval with no comment is a complete answer",
+		"never answer changes for them",
+		"Look first:",
 		"cite the command you ran and its output",
 		"Do not read or quote the implementer's handoff: judge the diff, not the story.",
 		"TASK-DATA-n0nce234",
diff --git a/internal/factory/reconciler/smallest_test.go b/internal/factory/reconciler/smallest_test.go
--- a/internal/factory/reconciler/smallest_test.go
+++ b/internal/factory/reconciler/smallest_test.go
@@ -22,3 +22,15 @@ func TestImplementerBriefsAskForTheSmallestChange(t *testing.T) {
 		t.Errorf("a skill request asks for the smallest change:\n%s", skill)
 	}
 }
+
+// Better defaults B2: both lines are asked for, and unasked work is no reason for changes.
+func TestTheReviewerIsAskedWhereToLook(t *testing.T) {
+	for _, want := range []string{"\"Look first:\"", "\"Not asked for:\"", "never answer changes for them"} {
+		if !strings.Contains(reviewerRules, want) {
+			t.Errorf("missing %q in:\n%s", want, reviewerRules)
+		}
+	}
+	if strings.Contains(reviewerRules, "an approval with no comment is a complete") {
+		t.Error("an approval without a comment is still called complete")
+	}
+}
diff --git a/internal/factory/reconciler/text_test.go b/internal/factory/reconciler/text_test.go
--- a/internal/factory/reconciler/text_test.go
+++ b/internal/factory/reconciler/text_test.go
@@ -737,8 +737,8 @@ func TestTheReviewersBriefAsksForCorrectnessOnly(t *testing.T) {
 	got := ReviewerBrief(tk, "n0nce234", nil, testHead)
 	for _, want := range []string{
 		"Report only defects that affect correctness",
-		"Style, naming, and scope the task did not ask for are not findings.",
-		"an approval with no comment is a complete answer",
+		"never answer changes for them",
+		"Look first:",
 		"`task docs` passes.",
 	} {
 		if !strings.Contains(got, want) {
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler -run 'WhereToLook|ReviewerBriefJudges|ReviewersBrief'`
Expected: FAIL, `missing "\"Look first:\""` and `an approval without a comment is still called complete`.

- [ ] **Step 3: Change the reviewer's rules**

```diff
diff --git a/internal/factory/reconciler/text.go b/internal/factory/reconciler/text.go
--- a/internal/factory/reconciler/text.go
+++ b/internal/factory/reconciler/text.go
@@ -1475,18 +1475,19 @@ func ForeignReviewerBrief(t *v1alpha1.Task, pr forge.PR, nonce string) string {
 	return fit(head, reviewerChecks(t, nonce, nil)+foreignChecks+steeringBlock(t, nonce), snapshotBlock(t, "TASK-DATA-"+nonce), t)
 }
 
-// reviewerRules is the reviewer's charge (HR4, WR6). An approve needs no comment, but one to three
-// lines on what it checked cost the run little and tell the next reader what the approval covers.
+// reviewerRules is the reviewer's charge (HR4, WR6, better defaults B2). Every verdict says where to look
+// first; unasked work is named for the person who merges, and blocks nothing.
 // The head is in the brief in full, and room_verdict records it, so the agent never types one.
 const reviewerRules = "Review the diff of the pull request against the acceptance checks. Report only defects that affect " +
-	"correctness: a check that would fail, broken behaviour, or a file outside the scope's touches or inside its leave-alone paths. Style, naming, and scope " +
-	"the task did not ask for are not findings. When you find no defect, approve: an approval with no comment is a complete " +
-	"answer. The sandbox result below and the pull request's CI runs are your check evidence; do not re-run the repository's check suite. " +
+	"correctness: a check that would fail, broken behaviour, or a file outside the scope's touches or inside its leave-alone paths. Style, naming and work " +
+	"the task did not ask for are not defects: never answer changes for them. When you find no defect, approve. The sandbox result below and the pull request's CI runs are your check evidence; do not re-run the repository's check suite. " +
 	"For every finding, cite the command you ran and its output, or the check run you read. Do not read or quote the " +
 	"implementer's handoff: judge the diff, not the story. " +
 	"Skills and scripts named in the pull request are the implementer's; run only skills offered to you.\nEnd with one room_verdict call: verdict approve or changes, and a " +
 	"summary. On approve, write one to three lines naming the acceptance checks you verified and the tests you ran or read; " +
-	"on changes, list the defects and the checks you read. Leave commit out: the platform records the head above as the " +
+	"on changes, list the defects and the checks you read. On both, add one line that starts with \"Look first:\", naming the file or function " +
+	"where a mistake would cost the most, and why. When the diff does something the task did not ask for, add one line that starts with " +
+	"\"Not asked for:\" and names it. Leave commit out: the platform records the head above as the " +
 	"commit you reviewed. Never shorten or extend a commit id.\n"
 
 // reviewChecks is what a reviewer run was asked to check, as the claim's AnnReviewChecks carries
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/factory/reconciler -run 'Brief|Reviewer|WhereToLook'`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler
git commit -m "feat(factory): the reviewer says where to look first and what was not asked for"
```

### Task 3: The hand-off lists what the diff shows

**Files:**

- Create: `internal/factory/reconciler/lookfirst.go`, `lookfirst_test.go`
- Modify: `internal/factory/reconciler/merge.go` (the `human` and `shadow` hand-offs, `listedFiles`)
- Modify: `internal/factory/forge/forge.go`, `internal/factory/forge/github.go` (`FilePatch` gains its line counts)

**Interfaces:**

- Consumes: `in.Stats []forge.FileStat` and `in.DiffRead bool`, which the gate has already read; `narrate.Event.Body`.
- Produces: `(r *Reconciler) lookFirst(ctx, t, number, stats, read) string`, "" when there is no fact; `withLookFirst(ev narrate.Event, block string) narrate.Event`.

An adopted pull request has no issue scope, so it gets no block.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/factory/reconciler/lookfirst_test.go b/internal/factory/reconciler/lookfirst_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/lookfirst_test.go
@@ -0,0 +1,85 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"strings"
+	"testing"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/issuebody"
+)
+
+func changedFiles(paths ...string) []forge.FileStat {
+	var out []forge.FileStat
+	for i, p := range paths {
+		out = append(out, forge.FileStat{Path: p, Status: "modified", Additions: 10 * (i + 1), Deletions: i})
+	}
+	return out
+}
+
+func TestLookFirstBlock(t *testing.T) {
+	const title = "**Where to look first**\n\n"
+	for name, tc := range map[string]struct {
+		stats []forge.FileStat
+		scope issuebody.IssueScope
+		tests []string
+		want  string
+	}{
+		"nothing to say": {stats: changedFiles("docs/a.md"), want: ""},
+		"outside a scope of paths": {
+			stats: changedFiles("internal/store/a_test.go", "internal/store/a.go", "go.mod"),
+			scope: issuebody.IssueScope{Touches: []string{"`internal/store/`"}},
+			want:  title + "- Outside the issue's scope: `go.mod`\n- Largest change: `go.mod` (+30 −2)",
+		},
+		"a scope in words says nothing about paths": {
+			stats: changedFiles("a_test.go"), scope: issuebody.IssueScope{Touches: []string{"internal/", "the login page"}}, want: "",
+		},
+		"a leave-alone path": {
+			stats: changedFiles("web/a.test.ts"), scope: issuebody.IssueScope{Leave: []string{"web", "web/**"}},
+			want: title + "- In a path the issue says to leave alone: `web/a.test.ts`",
+		},
+		"code and no test":         {stats: changedFiles("cmd/main.go"), want: title + "- Code changed and no test did"},
+		"a manifest needs no test": {stats: changedFiles("deploy/app.yaml"), want: ""},
+		"declared test paths decide": {
+			stats: changedFiles("main.go", "checks/a.go"), tests: []string{"checks/"}, want: title + "- Largest change: `checks/a.go` (+20 −1)",
+		},
+		"the largest skips what a machine wrote": {
+			stats: changedFiles("a_test.go", "a.go", "go.sum", "vendor/x/y.go", "zz_generated.deepcopy.go"), want: title + "- Largest change: `a.go` (+20 −1)",
+		},
+		"five files, then a count": {
+			stats: changedFiles("a.md", "b.md", "c.md", "d.md", "e.md", "f.md", "g.md"), scope: issuebody.IssueScope{Touches: []string{"docs/"}},
+			want: title + "- Outside the issue's scope: `a.md`, `b.md`, `c.md`, `d.md`, `e.md` and 2 more\n- Largest change: `g.md` (+70 −6)",
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := lookFirstBlock(tc.stats, tc.scope, tc.tests); got != tc.want {
+				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
+			}
+		})
+	}
+}
+
+func TestLookFirstCannotWriteMarkdown(t *testing.T) {
+	got := lookFirstBlock(changedFiles("a.go", "x`\n[click](https://evil.example) .go"), issuebody.IssueScope{}, nil)
+	if strings.Count(got, "`") != 2 || strings.Contains(got, "\n[") {
+		t.Fatalf("got %q", got)
+	}
+}
+
+// The hand-off of an agent's pull request says where to look, once, under its own words.
+func TestTheHandOffSaysWhereToLookFirst(t *testing.T) {
+	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
+	g.f.SetChecks(12, green("PENDING"))
+	g.f.SetPullFiles(12, forge.FilePatch{Path: "cmd/main.go", Status: "modified", Additions: 12, Deletions: 3},
+		forge.FilePatch{Path: "README.md", Status: "modified", Additions: 1})
+	if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman {
+		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
+	}
+	body := strings.Join(append(eventCommentBodies(g.f, 7), eventCommentBodies(g.f, 12)...), "\n")
+	want := "**Where to look first**\n\n- Code changed and no test did\n- Largest change: `cmd/main.go` (+12 −3)"
+	if strings.Count(body, want) != 1 {
+		t.Fatalf("want once:\n%s\nin:\n%s", want, body)
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler -run 'LookFirst|WhereToLook'`
Expected: build failure, `undefined: lookFirstBlock` and `unknown field Additions`.

- [ ] **Step 3: Carry the line counts**

```diff
diff --git a/internal/factory/forge/forge.go b/internal/factory/forge/forge.go
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -503,6 +503,8 @@ type FilePatch struct {
 	Previous string
 	Status   string
 	Patch    string
+	// Additions and Deletions are GitHub's line counts.
+	Additions, Deletions int
 	// PatchMissing: GitHub omitted the patch although the file changed (a large or binary diff),
 	// so BaseLines is unknown.
 	PatchMissing bool
diff --git a/internal/factory/forge/github.go b/internal/factory/forge/github.go
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -1103,7 +1103,7 @@ func (g *GitHub) PullFiles(ctx context.Context, number int) ([]FilePatch, error)
 		}
 		for _, f := range fs {
 			out = append(out, FilePatch{Path: f.GetFilename(), Previous: f.GetPreviousFilename(), Status: f.GetStatus(), Patch: f.GetPatch(),
-				PatchMissing: patchMissing(f)})
+				Additions: f.GetAdditions(), Deletions: f.GetDeletions(), PatchMissing: patchMissing(f)})
 		}
 		if len(out) >= filesCap {
 			break
```

- [ ] **Step 4: Compute the facts**

```diff
diff --git a/internal/factory/reconciler/lookfirst.go b/internal/factory/reconciler/lookfirst.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/lookfirst.go
@@ -0,0 +1,147 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"cmp"
+	"context"
+	"fmt"
+	"path"
+	"slices"
+	"strings"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/issuebody"
+	"github.com/Smana/maku/internal/factory/narrate"
+)
+
+// lookFirstFiles is how many files one line of the block names.
+const lookFirstFiles = 5
+
+// lookFirst is what the hand-off of an agent's pull request says about its diff, "" when there is
+// nothing to say. stats are the changed files; unread, they are listed here. It never fails a hand-off:
+// a diff or a declaration that cannot be read says nothing.
+func (r *Reconciler) lookFirst(ctx context.Context, t *v1alpha1.Task, number int, stats []forge.FileStat, read bool) string {
+	if !read {
+		var err error
+		if stats, err = r.listedFiles(ctx, number); err != nil {
+			r.log().Warn("pull request files unreadable: the hand-off says nothing about them", "task.id", t.Name, "pr", number, "err", err)
+			return ""
+		}
+	}
+	tests, err := r.testPaths(ctx, t)
+	if err != nil {
+		tests = nil // the common names below still tell a test
+	}
+	return lookFirstBlock(stats, issuebody.ParseScope(t.Spec.Text), tests)
+}
+
+// withLookFirst adds block under the hand-off's own words.
+func withLookFirst(ev narrate.Event, block string) narrate.Event {
+	if block != "" {
+		ev.Body += "\n\n" + block
+	}
+	return ev
+}
+
+// lookFirstBlock is the block for one diff: only what the file list proves, never a guess.
+func lookFirstBlock(stats []forge.FileStat, scope issuebody.IssueScope, tests []string) string {
+	var lines []string
+	paths := make([]string, 0, len(stats))
+	for _, f := range stats {
+		paths = append(paths, f.Path)
+	}
+	if len(scope.Touches) > 0 && !slices.ContainsFunc(scope.Touches, func(s string) bool { return !scopePath(s) }) {
+		outside := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return inScope(scope.Touches, p) })
+		if len(outside) > 0 {
+			lines = append(lines, "Outside the issue's scope: "+fileList(outside))
+		}
+	}
+	if left := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !inScope(scope.Leave, p) }); len(left) > 0 {
+		lines = append(lines, "In a path the issue says to leave alone: "+fileList(left))
+	}
+	isTest := func(p string) bool {
+		if len(tests) > 0 {
+			return underPath(p, tests)
+		}
+		return testName(p)
+	}
+	isCode := func(p string) bool { return !config.ProsePath(p) && codeName(p) && !isTest(p) }
+	if slices.ContainsFunc(paths, isCode) && !slices.ContainsFunc(paths, isTest) {
+		lines = append(lines, "Code changed and no test did")
+	}
+	if len(stats) > 1 {
+		own := slices.DeleteFunc(slices.Clone(stats), func(f forge.FileStat) bool { return machineWritten(f.Path) || f.Additions+f.Deletions == 0 })
+		if len(own) > 0 {
+			f := slices.MaxFunc(own, func(a, b forge.FileStat) int { return cmp.Compare(a.Additions+a.Deletions, b.Additions+b.Deletions) })
+			lines = append(lines, fmt.Sprintf("Largest change: %s (+%d −%d)", codeSpan(f.Path), f.Additions, f.Deletions))
+		}
+	}
+	if len(lines) == 0 {
+		return ""
+	}
+	return "**Where to look first**\n\n- " + strings.Join(lines, "\n- ")
+}
+
+// scopePath: a scope entry is a path or a pattern, not words such as "the login page".
+func scopePath(s string) bool {
+	s = strings.Trim(s, "`")
+	return s != "" && !strings.ContainsAny(s, " \t") && strings.ContainsAny(s, "/.*")
+}
+
+// inScope: file is one of the entries that are paths, or below one.
+func inScope(entries []string, file string) bool {
+	return slices.ContainsFunc(entries, func(s string) bool {
+		s = strings.Trim(s, "`")
+		return scopePath(s) && (globMatch(s, file) || globMatch(strings.TrimSuffix(s, "/")+"/**", file))
+	})
+}
+
+// testName: the common names of a test file, for a repository that declares no tests.paths.
+func testName(p string) bool {
+	base := path.Base(p)
+	stem := strings.TrimSuffix(base, path.Ext(base))
+	for _, dir := range strings.Split(path.Dir(p), "/") {
+		if slices.Contains([]string{"test", "tests", "__tests__", "testdata", "spec"}, dir) {
+			return true
+		}
+	}
+	return strings.HasPrefix(base, "test_") || slices.ContainsFunc([]string{"_test", ".test", ".spec", "_spec", "Test", "Tests"},
+		func(s string) bool { return strings.HasSuffix(stem, s) })
+}
+
+// codeExts are the files a test is expected beside; configuration and manifests are not among them.
+var codeExts = []string{".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".rs", ".java", ".kt", ".rb", ".php", ".cs", ".c", ".cc", ".cpp", ".swift", ".scala", ".sh"}
+
+func codeName(p string) bool { return slices.Contains(codeExts, path.Ext(p)) && !machineWritten(p) }
+
+// machineWritten: a lock file, vendored code, or a generated or built file by its usual name.
+func machineWritten(p string) bool {
+	base := path.Base(p)
+	if slices.Contains([]string{"go.sum", "package-lock.json", "pnpm-lock.yaml", "npm-shrinkwrap.json", "bun.lockb"}, base) || strings.HasSuffix(base, ".lock") ||
+		strings.HasPrefix(base, "zz_generated") || strings.Contains(base, ".pb.") || strings.Contains(base, ".gen.") || strings.Contains(base, ".min.") {
+		return true
+	}
+	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(d string) bool { return slices.Contains([]string{"vendor", "node_modules", "dist"}, d) })
+}
+
+// fileList names at most lookFirstFiles files, and counts the rest.
+func fileList(paths []string) string {
+	shown := paths[:min(len(paths), lookFirstFiles)]
+	out := make([]string, 0, len(shown))
+	for _, p := range shown {
+		out = append(out, codeSpan(p))
+	}
+	s := strings.Join(out, ", ")
+	if more := len(paths) - len(shown); more > 0 {
+		s += fmt.Sprintf(" and %d more", more)
+	}
+	return s
+}
+
+// codeSpan is a file name as code: a name cannot close the span, so it cannot write Markdown.
+func codeSpan(p string) string {
+	return "`" + strings.Join(strings.Fields(strings.ReplaceAll(p, "`", "'")), " ") + "`"
+}
```

- [ ] **Step 5: Add the block to the two hand-offs**

```diff
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -427,6 +427,9 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 		if d.Reason == reasonAuditSample {
 			ev = narrate.Audit(t, d.Matched, cfg.MergeGuardrails.Audit(), !adopted && r.approvalMerges(cfg, t, d.Reason))
 		}
+		if !adopted {
+			ev = withLookFirst(ev, r.lookFirst(ctx, t, pr.Number, in.Stats, in.DiffRead))
+		}
 		narrateOn(t, pr.Number, r.withRecord(cfg, ev, t, d, pr.HeadSHA))
 		return nil
 	case "shadow": // R32: the decision is recorded and narrated; a maintainer merges or closes
@@ -440,7 +443,11 @@ func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1al
 			narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WouldArmAdopted(t, cl, r.sentence(cfg, t, d.Matched), d.Matched, pr.HeadSHA, d.Paused, d.Capped, d.Rows.Clean, d.Rows.Minimum), t, d, pr.HeadSHA))
 			return nil
 		}
-		narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WouldArm(t, r.sentence(cfg, t, d.Matched), d.Matched, pr.HeadSHA, d.Paused, d.Capped, d.Rows.Clean, d.Rows.Minimum), t, d, pr.HeadSHA))
+		ev := narrate.WouldArm(t, r.sentence(cfg, t, d.Matched), d.Matched, pr.HeadSHA, d.Paused, d.Capped, d.Rows.Clean, d.Rows.Minimum)
+		if !adopted {
+			ev = withLookFirst(ev, r.lookFirst(ctx, t, pr.Number, in.Stats, in.DiffRead))
+		}
+		narrateOn(t, pr.Number, r.withRecord(cfg, ev, t, d, pr.HeadSHA))
 		return nil
 	}
 	if held, err := r.integrationRecheck(ctx, t, pr.HeadSHA, &d); held || err != nil { // MR9: the decision-to-call race
@@ -1819,7 +1826,7 @@ func (r *Reconciler) listedFiles(ctx context.Context, number int) ([]forge.FileS
 	}
 	out := make([]forge.FileStat, 0, len(fs))
 	for _, f := range fs {
-		out = append(out, forge.FileStat{Path: f.Path, Previous: f.Previous, Status: f.Status})
+		out = append(out, forge.FileStat{Path: f.Path, Previous: f.Previous, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions})
 	}
 	return out, nil
 }
```

- [ ] **Step 6: Run the tests**

Run: `go test ./internal/factory/forge ./internal/factory/reconciler`
Expected: `ok` twice

- [ ] **Step 7: Commit, and open pull request A**

```bash
git add internal/factory/reconciler internal/factory/forge
git commit -m "feat(factory): the hand-off says where to look first"
```

### Task 4: Declared checks run in every workflow

**Files:**

- Modify: `internal/factory/config/{mergepolicy,definition,stages}.go`
- Modify: `internal/factory/reconciler/{implement,checks_brief,evidence,stepup,tester}.go`
- Create: `internal/factory/reconciler/declared_checks_test.go`
- Test: the files of Step 1
- Regenerate: `internal/factory/config/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_factories.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_factories.yaml`

**Interfaces:**

- Consumes: `repofiles.Tracker.LastValid(repository, path) (LastValid, bool)`, nil-safe. The factory fills it on each fence pass and restores it after a restart.
- Produces: `StageDef.Checks` and `HarnessProfile.Checks` are `*bool`; `HarnessProfile.EffectiveChecks() bool` is true unless `false` is set; `(r *Reconciler) runsChecks(cfg, t) bool`, the one rule for a run's checks, its install network and the Evidence comment. In tests, `declares(g *rig, repository string)`.

`Task.status.profile.checks` stays a plain bool: a task already running keeps what was decided when it started.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/factory/reconciler/declared_checks_test.go b/internal/factory/reconciler/declared_checks_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/declared_checks_test.go
@@ -0,0 +1,48 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/runs"
+)
+
+// Better defaults B4, row by row, for the three shipped workflows.
+func TestDeclaredChecksRunInEveryWorkflow(t *testing.T) {
+	on, off := new(true), new(false)
+	for _, workflow := range []string{config.WorkflowQuick, config.WorkflowStandard, config.WorkflowCareful} {
+		for _, tc := range []struct {
+			set      *bool
+			declared bool
+			class    string
+			want     bool
+		}{
+			{nil, true, "public", true}, {nil, false, "public", false}, {on, true, "public", true}, {on, false, "public", false},
+			{off, true, "public", false}, {off, false, "public", false}, {nil, true, "internal", false},
+		} {
+			tk := issueTask("3buqdlot", 7, "fix")
+			tk.Spec.DataClass = tc.class
+			g := newRig(t, tk)
+			cfg := g.r.Cfg.Current()
+			profiles, _, _ := config.ShippedWorkflows()
+			p := profiles[workflow]
+			for i := range p.Stages {
+				if p.Stages[i].Role == "implementer" {
+					p.Stages[i].Checks = tc.set
+				}
+			}
+			cfg.HarnessProfiles = map[string]config.HarnessProfile{workflow: p}
+			cfg.Repositories[0].Workflow.Default = workflow
+			if tc.declared {
+				declares(g, tk.Spec.Repository)
+			}
+			s := runs.Spec{Role: "implementer"}
+			g.r.withChecks(cfg, &s, tk)
+			if s.Checks != tc.want || !tc.want && s.EgressProfiles != nil {
+				t.Errorf("%s, checks %v, declared %v, %s: on %v, egress %v", workflow, tc.set, tc.declared, tc.class, s.Checks, s.EgressProfiles)
+			}
+		}
+	}
+}
diff --git a/internal/factory/reconciler/sandboxnote_test.go b/internal/factory/reconciler/sandboxnote_test.go
--- a/internal/factory/reconciler/sandboxnote_test.go
+++ b/internal/factory/reconciler/sandboxnote_test.go
@@ -3,18 +3,21 @@
 package reconciler
 
 import (
+	"context"
 	"slices"
 	"strings"
 	"testing"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/repofiles"
 )
 
 // Developer review gap 3, "say it": the first implementer run's start comment says what the sandbox
 // does not run and names CI as the judge; later runs' comments do not repeat it.
 func TestTheFirstRunSaysWhatTheSandboxSkips(t *testing.T) {
 	g := newRig(t, issueTask("3buqdlot", 7, "x"))
+	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"standard": {Checks: new(false)}}
 	start(t, g)
 	c := startComments(g)
 	if len(c) != 1 || !strings.Contains(c[0], "started the implementer's run") || !strings.Contains(c[0], "does not run the repository's agent checks") ||
@@ -60,11 +63,19 @@ func TestAnUndeclaredRepositoryGetsTheOnboardingNote(t *testing.T) {
 // checkedRig serves a repository whose default workflow runs the agent checks.
 func checkedRig(t *testing.T) *rig {
 	g := newRig(t, issueTask("3buqdlot", 7, "x"))
-	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: true}, "standard": {}}
+	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: new(true)}, "standard": {}}
 	g.r.Cfg.Current().Repositories[0].Workflow.Default = "checked"
 	return g
 }
 
+// declares records that repository's default branch declares agent checks, as the fence pass does.
+func declares(g *rig, repository string) {
+	if g.r.ConfigFiles == nil {
+		g.r.ConfigFiles = &repofiles.Tracker{}
+	}
+	g.r.ConfigFiles.RecordValid(context.Background(), repository, repofiles.FileChecks, repofiles.ChecksPath, strings.Repeat("f", 40), strings.Repeat("e", 40))
+}
+
 // start reconciles until the first implementer run started.
 func start(t *testing.T, g *rig) {
 	t.Helper()
```

- [ ] **Step 2: Move the existing tests to the new default**

Three kinds of change: a literal becomes `new(true)`; a test that expects checks declares them first; the metric lists start with `checks_skipped undeclared`, because a repository that declares none is now counted.

```diff
diff --git a/internal/factory/catalogue/catalogue_test.go b/internal/factory/catalogue/catalogue_test.go
--- a/internal/factory/catalogue/catalogue_test.go
+++ b/internal/factory/catalogue/catalogue_test.go
@@ -22,8 +22,8 @@ func live() *config.Config {
 		},
 		HarnessProfiles: map[string]config.HarnessProfile{
 			"quick":    {Template: "solo", Tier: "light", Description: "One implementer"},
-			"standard": {Checks: true, Description: "The default: triage picks the template"},
-			"careful": {Template: "pair", Tier: "frontier", Checks: true, Description: "Changes across several files",
+			"standard": {Checks: new(true), Description: "The default: triage picks the template"},
+			"careful": {Template: "pair", Tier: "frontier", Checks: new(true), Description: "Changes across several files",
 				Escalation: &config.Escalation{NotConverged: "standard"}},
 			"none": {Template: config.TemplateNone},
 		},
diff --git a/internal/factory/config/binding_test.go b/internal/factory/config/binding_test.go
--- a/internal/factory/config/binding_test.go
+++ b/internal/factory/config/binding_test.go
@@ -45,7 +45,7 @@ func provenBinding(name, mode string) Binding {
 	return Binding{Name: name, Mode: mode, ProofCheck: "Rendered manifest proof", ProofWorkflow: ".github/workflows/rendered-proof.yaml"}
 }
 
-var testProfiles = map[string]HarnessProfile{"solo": {Template: "solo", Tier: "standard"}, "tf": {Checks: true}}
+var testProfiles = map[string]HarnessProfile{"solo": {Template: "solo", Tier: "standard"}, "tf": {Checks: new(true)}}
 
 // A policy that leaves the proof's check and workflow to its bindings is valid alone, and resolving
 // one binding never writes into the policy another shares.
diff --git a/internal/factory/config/mergepolicy_test.go b/internal/factory/config/mergepolicy_test.go
--- a/internal/factory/config/mergepolicy_test.go
+++ b/internal/factory/config/mergepolicy_test.go
@@ -50,7 +50,7 @@ func TestHarnessProfilesAndGuardrailsValidate(t *testing.T) {
 	}{
 		"none is fine":     {Config{}, ""},
 		"a plain profile":  {Config{HarnessProfiles: map[string]HarnessProfile{"plain": {}}}, ""},
-		"a full profile":   {Config{Loops: loops, HarnessProfiles: map[string]HarnessProfile{"p": {Template: "solo", Tier: "light", Checks: true, Loop: "docs"}}}, ""},
+		"a full profile":   {Config{Loops: loops, HarnessProfiles: map[string]HarnessProfile{"p": {Template: "solo", Tier: "light", Checks: new(true), Loop: "docs"}}}, ""},
 		"adopted":          {Config{HarnessProfiles: map[string]HarnessProfile{"a": {Template: TemplateNone}}}, ""},
 		"bad name":         {Config{HarnessProfiles: map[string]HarnessProfile{"Not_A_Name": {}}}, "is not a workflow name"},
 		"bad template":     {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Template: "duo"}}}, "template"},
@@ -59,7 +59,7 @@ func TestHarnessProfilesAndGuardrailsValidate(t *testing.T) {
 		"escalation":       {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Escalation: &Escalation{NotConverged: "q"}}, "q": {}}}, ""},
 		"bad escalation":   {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Escalation: &Escalation{OutOfBudget: "q"}}}}, `escalation outOfBudget "q" is not a workflow`},
 		"none escalates":   {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Template: TemplateNone, Escalation: &Escalation{NotConverged: "q"}}, "q": {}}}, "runs nothing"},
-		"none with checks": {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Template: TemplateNone, Checks: true}}}, "runs nothing"},
+		"none with checks": {Config{HarnessProfiles: map[string]HarnessProfile{"p": {Template: TemplateNone, Checks: new(true)}}}, "runs nothing"},
 		"negative cap":     {Config{MergeGuardrails: MergeGuardrails{MaxPerDay: -1}}, "maxPerDay"},
 		"bad protected":    {Config{MergeGuardrails: MergeGuardrails{ProtectedFiles: []string{"("}}}, "protectedFiles"},
 		"blank check":      {Config{MergeGuardrails: MergeGuardrails{MandatoryChecks: []string{""}}}, "mandatoryChecks"},
diff --git a/internal/factory/config/workflows_test.go b/internal/factory/config/workflows_test.go
--- a/internal/factory/config/workflows_test.go
+++ b/internal/factory/config/workflows_test.go
@@ -70,7 +70,7 @@ func TestShippedWorkflowsNeverOverride(t *testing.T) {
 loops: {careful: {scope: steering}}
 templates: {solo: {roles: [implementer, reviewer], maxReviewRounds: 2}}
 caps:`, 1))
-	if p := c.HarnessProfiles["standard"]; p.Template != "solo" || !p.Checks || p.Description != "" {
+	if p := c.HarnessProfiles["standard"]; p.Template != "solo" || !p.EffectiveChecks() || p.Description != "" {
 		t.Fatalf("the platform's standard was touched: %+v", p)
 	}
 	if c.ScopeFor("careful") != ScopeSteering || c.Loops["careful"].Judge != "" || c.LoopFor("careful").JudgeModel != "" || c.SearchFor("careful") || c.Loops["careful"].Split != nil {
diff --git a/internal/factory/evidence/service_test.go b/internal/factory/evidence/service_test.go
--- a/internal/factory/evidence/service_test.go
+++ b/internal/factory/evidence/service_test.go
@@ -409,7 +409,7 @@ func TestServiceFallsBackToTheCentralClasses(t *testing.T) {
 // nothing, which only an adopted class takes.
 func TestServiceNamesTheProfilesAnAdoptedClassTakes(t *testing.T) {
 	cfg := serviceCfg()
-	cfg.HarnessProfiles = map[string]config.HarnessProfile{"plain": {}, "checked": {Checks: true}, "adopted-none": {Template: config.TemplateNone}}
+	cfg.HarnessProfiles = map[string]config.HarnessProfile{"plain": {}, "checked": {Checks: new(true)}, "adopted-none": {Template: config.TemplateNone}}
 	src := &fakeSource{file: policyFile, found: true}
 	s := &Service{Cfg: cfg, Sources: func(string) (Source, bool) { return src, true }, Now: time.Now}
 	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
diff --git a/internal/factory/mergepolicy/resolve_test.go b/internal/factory/mergepolicy/resolve_test.go
--- a/internal/factory/mergepolicy/resolve_test.go
+++ b/internal/factory/mergepolicy/resolve_test.go
@@ -14,7 +14,7 @@ import (
 func central() *config.Config {
 	return &config.Config{HarnessProfiles: map[string]config.HarnessProfile{
 		"plain":        {},
-		"checked":      {Checks: true},
+		"checked":      {Checks: new(true)},
 		"adopted-none": {Template: config.TemplateNone},
 	}, Policies: map[string]config.ServedPolicy{"docs-links": {Generation: 1}, "revert": {Generation: 1}}}
 }
diff --git a/internal/factory/reconciler/checks_test.go b/internal/factory/reconciler/checks_test.go
--- a/internal/factory/reconciler/checks_test.go
+++ b/internal/factory/reconciler/checks_test.go
@@ -21,20 +21,22 @@ import (
 // default's.
 func TestASwitchedOnClassChecksItsPublicImplementerAndTester(t *testing.T) {
 	g := newRig(t)
+	declares(g, "Smana/cloud-native-ref")
 	repo := g.r.Cfg.Current().Repos()[0]
 	repo.Checks = config.Checks{Egress: []string{"golang", "pypi"}}
 	g.r.Cfg.Current().Repositories = []config.Repository{repo}
-	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: true}, "standard": {}}
+	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: new(true)}, "standard": {}, "off": {Checks: new(false)}}
 	task := func(workflow, dataClass string) *v1alpha1.Task {
 		tk := issueTask("3buqdlot", 7, "fix")
 		tk.Spec.PredictedClass, tk.Spec.DataClass = "review", dataClass
 		if workflow != "" {
-			tk.Status.Profile = &v1alpha1.ProfileStatus{Name: workflow, Checks: g.r.Cfg.Current().HarnessProfiles[workflow].Checks}
+			tk.Status.Profile = &v1alpha1.ProfileStatus{Name: workflow, Checks: g.r.Cfg.Current().HarnessProfiles[workflow].EffectiveChecks()}
 		}
 		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12"}
 		return tk
 	}
 	on := []runs.Spec{g.r.implementerSpec(g.r.Cfg.Current(), task("checked", "public"), "brief"),
+		g.r.implementerSpec(g.r.Cfg.Current(), task("standard", "public"), "brief"), g.r.implementerSpec(g.r.Cfg.Current(), task("", "public"), "brief"),
 		g.r.testerSpec(g.r.Cfg.Current(), task("checked", "public"), "brief")}
 	for _, s := range on {
 		if !s.Checks || !reflect.DeepEqual(s.EgressProfiles, []string{"golang", "pypi"}) {
@@ -43,7 +45,7 @@ func TestASwitchedOnClassChecksItsPublicImplementerAndTester(t *testing.T) {
 	}
 	off := []runs.Spec{g.r.verifierSpec(g.r.Cfg.Current(), task("checked", "public"), "reviewer"),
 		g.r.testerSpec(g.r.Cfg.Current(), task("checked", "internal"), "brief"), g.r.implementerSpec(g.r.Cfg.Current(), task("checked", "internal"), "brief"),
-		g.r.implementerSpec(g.r.Cfg.Current(), task("standard", "public"), "brief"), g.r.implementerSpec(g.r.Cfg.Current(), task("", "public"), "brief")}
+		g.r.implementerSpec(g.r.Cfg.Current(), task("off", "public"), "brief")}
 	for _, s := range off {
 		u := runs.Build(runwatch.DefaultKind, s)
 		for _, key := range []string{"loop", "egress"} {
diff --git a/internal/factory/reconciler/evidence_test.go b/internal/factory/reconciler/evidence_test.go
--- a/internal/factory/reconciler/evidence_test.go
+++ b/internal/factory/reconciler/evidence_test.go
@@ -314,7 +314,7 @@ func TestSyncPREvidencePostsEditsAndSkipsUnchanged(t *testing.T) {
 		FactoryLogin:    "ogenki-agent-factory[bot]",
 		RoomsURL:        "https://rooms.example",
 		Repositories:    []config.Repository{{Name: "Smana/cloud-native-ref"}},
-		HarnessProfiles: map[string]config.HarnessProfile{"checked": {Checks: true}},
+		HarnessProfiles: map[string]config.HarnessProfile{"checked": {Checks: new(true)}},
 	}
 
 	r := &Reconciler{
@@ -322,6 +322,7 @@ func TestSyncPREvidencePostsEditsAndSkipsUnchanged(t *testing.T) {
 		Rooms:   log,
 		Metrics: m,
 	}
+	declares(&rig{r: r}, "Smana/cloud-native-ref")
 	tk := &v1alpha1.Task{
 		ObjectMeta: metav1.ObjectMeta{Name: "3buqdlot"},
 		Spec: v1alpha1.TaskSpec{
diff --git a/internal/factory/reconciler/history_routine_test.go b/internal/factory/reconciler/history_routine_test.go
--- a/internal/factory/reconciler/history_routine_test.go
+++ b/internal/factory/reconciler/history_routine_test.go
@@ -197,7 +197,6 @@ func TestReconcilerHydratesRoutineHistoryImplementerAndPropose(t *testing.T) {
 		// TaskList error in hydrateRoutineHistory must not block a run.
 		cur2 := routineTask("cur2345c", "dead-code", "system:scheduler")
 		g2 := newRig(t, cur2)
-		g2.r.Merger = nil
 		baseClient := g2.c.(client.WithWatch)
 		var failedHydrate bool
 		g2.r.Client = interceptor.NewClient(baseClient, interceptor.Funcs{
diff --git a/internal/factory/reconciler/lastvalid_test.go b/internal/factory/reconciler/lastvalid_test.go
--- a/internal/factory/reconciler/lastvalid_test.go
+++ b/internal/factory/reconciler/lastvalid_test.go
@@ -146,7 +146,7 @@ func TestChecksCommitStampedOnClaim(t *testing.T) {
 	tr.RecordValid(t.Context(), repo, repofiles.FileChecks, repofiles.ChecksPath, strings.Repeat("f", 40), commit)
 	g.r.ConfigFiles = tr
 
-	cfg.HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: true}}
+	cfg.HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: new(true)}}
 	tk := &v1alpha1.Task{
 		ObjectMeta: metav1.ObjectMeta{Name: "t-checks"},
 		Spec:       v1alpha1.TaskSpec{Repository: repo, DataClass: "public"},
diff --git a/internal/factory/reconciler/outbox_test.go b/internal/factory/reconciler/outbox_test.go
--- a/internal/factory/reconciler/outbox_test.go
+++ b/internal/factory/reconciler/outbox_test.go
@@ -112,7 +112,7 @@ func TestTheEndIsPostedOnceAfterAnOutage(t *testing.T) {
 	}
 	// The stop revoked the task's one run, counted once through the outage (F30); the task has no
 	// profile and counts once on the none labels (CP3).
-	if strings.Join(g.metrics.recorded, "|") != "revoked manual|intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
+	if strings.Join(g.metrics.recorded, "|") != "checks_skipped undeclared change 1|revoked manual|intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
 		t.Fatalf("an ended task is drained, then settled once: %q", g.metrics.recorded)
 	}
 }
diff --git a/internal/factory/reconciler/pin_test.go b/internal/factory/reconciler/pin_test.go
--- a/internal/factory/reconciler/pin_test.go
+++ b/internal/factory/reconciler/pin_test.go
@@ -50,7 +50,7 @@ func TestPinHonouredInObserveAndApply(t *testing.T) {
 		t.Run(mode, func(t *testing.T) {
 			g := pinRig(t, resolveCfg(mode, 0), issueTask("3buqdlot", 7, "fix it"), "Smana", "workflow:review-search")
 			tk := g.reconcile(t, "3buqdlot", 1)
-			want := v1alpha1.ProfileStatus{Name: "review-search", Source: "label", Cohort: triage.CohortLabeled, Harness: "openhands", HarnessSource: "default", Checks: false,
+			want := v1alpha1.ProfileStatus{Name: "review-search", Source: "label", Cohort: triage.CohortLabeled, Harness: "openhands", HarnessSource: "default", Checks: true,
 				Requested: "review-search"}
 			if p := tk.Status.Profile; p == nil || !reflect.DeepEqual(*p, want) {
 				t.Fatalf("%+v, want %+v", p, want)
diff --git a/internal/factory/reconciler/profile_resolve_test.go b/internal/factory/reconciler/profile_resolve_test.go
--- a/internal/factory/reconciler/profile_resolve_test.go
+++ b/internal/factory/reconciler/profile_resolve_test.go
@@ -239,6 +239,7 @@ func countProfile(ms []string) int {
 func TestADeletedProfileKeepsTheFrozenOne(t *testing.T) {
 	cf := resolveCfg("apply", 0)
 	g, tk := triagedRig(t, cf, "", testsDecl)
+	declares(g, tk.Spec.Repository)
 	sc := readyScope()
 	sc.Profile = "careful"
 	if err := g.r.resolveProfile(t.Context(), g.r.Cfg.Current(), tk, &sc); err != nil {
@@ -282,7 +283,7 @@ func TestASplitChildKeepsToday(t *testing.T) {
 
 // harnessed gives c's repository a default workflow and one other, applied.
 func harnessed(c *config.Config) {
-	c.HarnessProfiles = map[string]config.HarnessProfile{"review-floor": {}, "review-wide": {Checks: true, Description: "wide"}}
+	c.HarnessProfiles = map[string]config.HarnessProfile{"review-floor": {}, "review-wide": {Checks: new(true), Description: "wide"}}
 	c.Repositories[0].Workflow.Default = "review-floor"
 	c.Evaluation.Mode = config.EvaluationApply
 }
diff --git a/internal/factory/reconciler/profile_test.go b/internal/factory/reconciler/profile_test.go
--- a/internal/factory/reconciler/profile_test.go
+++ b/internal/factory/reconciler/profile_test.go
@@ -24,7 +24,7 @@ func profileCfg(harness bool) *config.Config {
 	c := cfg()
 	steps := int32(40)
 	c.Loops = map[string]config.Loop{"review-floor": {StallSteps: &steps, Search: true, Scope: config.ScopeScoper}}
-	c.HarnessProfiles = map[string]config.HarnessProfile{"review-floor": {Template: "pair", Checks: true}}
+	c.HarnessProfiles = map[string]config.HarnessProfile{"review-floor": {Template: "pair", Checks: new(true)}}
 	if harness {
 		c.Repositories[0].Workflow.Default = "review-floor"
 	}
@@ -333,13 +333,14 @@ func TestRunsReadTheFrozenProfile(t *testing.T) {
 	} {
 		t.Run(name, func(t *testing.T) {
 			g := newRig(t)
+			declares(g, "Smana/cloud-native-ref")
 			cfg := g.r.Cfg.Current()
 			repo := cfg.Repos()[0]
 			repo.Classes = map[string]config.Class{"docs-links": {}, "docs": {}}
 			repo.Checks = config.Checks{Egress: []string{"golang"}}
 			repo.Workflow = config.RepositoryWorkflow{Default: config.WorkflowCareful, TestFirst: tc.live}
 			cfg.Repositories = []config.Repository{repo}
-			cfg.HarnessProfiles = map[string]config.HarnessProfile{config.WorkflowCareful: {Checks: tc.live}}
+			cfg.HarnessProfiles = map[string]config.HarnessProfile{config.WorkflowCareful: {Checks: &tc.live}}
 			cfg.Loops = map[string]config.Loop{config.WorkflowCareful: {Tests: true}}
 			cfg.Templates["solo"] = config.Template{Roles: []string{"implementer"}}
 			tk := issueTask("3buqdlot", 7, "fix")
diff --git a/internal/factory/reconciler/reconciler_test.go b/internal/factory/reconciler/reconciler_test.go
--- a/internal/factory/reconciler/reconciler_test.go
+++ b/internal/factory/reconciler/reconciler_test.go
@@ -675,7 +675,7 @@ func TestLabelToNarratedRun(t *testing.T) {
 	if tk = g.reconcile(t, "3buqdlot", 1); !tk.Status.UsageSettled || !strings.Contains(eventCommentBodies(g.f, 7)[2], "Merged by @Smana") {
 		t.Fatalf("settled: %+v %q", tk.Status, eventCommentBodies(g.f, 7))
 	}
-	want := []string{"time_to_pr issue standard solo", "run_duration implementer initial 0", "pr review bypass_merged",
+	want := []string{"checks_skipped undeclared change 1", "time_to_pr issue standard solo", "run_duration implementer initial 0", "pr review bypass_merged",
 		"time_to_merge standard le50 human 60", "tier_fit static standard over false",
 		"task_tokens 0 standard solo review", "task_outcome review none none floor none accepted 0"} // no profile: counted on the none labels (CP3); the merge's provenance is not read (R39)
 	if strings.Join(g.metrics.recorded, "|") != strings.Join(want, "|") {
@@ -985,7 +985,7 @@ func TestStopAnnotation(t *testing.T) {
 			// none on the profile labels (CP3).
 			g.r.Now = func() time.Time { return now.Add(g.r.settleWindow(g.r.Cfg.Current())) }
 			g.reconcile(t, "3buqdlot", 1)
-			if strings.Join(g.metrics.recorded, "|") != "intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
+			if strings.Join(g.metrics.recorded, "|") != "checks_skipped undeclared change 1|intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
 				t.Fatalf("%q", g.metrics.recorded)
 			}
 		})
@@ -1119,7 +1119,7 @@ func TestAStopIsCountedOnceThroughAConflict(t *testing.T) {
 	// The revoke is counted with the claim's annotation, not the status write: the replay finds the
 	// run already gone, so a deferred count would be lost (F30). The task has no profile, and
 	// counts once on the none labels when it settles (CP3).
-	if strings.Join(g.metrics.recorded, "|") != "revoked manual|intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
+	if strings.Join(g.metrics.recorded, "|") != "checks_skipped undeclared change 1|revoked manual|intervention stop none none none|task_tokens 0 standard solo review|task_outcome review none none floor none stopped 0" {
 		t.Fatalf("%q", g.metrics.recorded)
 	}
 }
diff --git a/internal/factory/reconciler/reviewer_brief_test.go b/internal/factory/reconciler/reviewer_brief_test.go
--- a/internal/factory/reconciler/reviewer_brief_test.go
+++ b/internal/factory/reconciler/reviewer_brief_test.go
@@ -225,7 +225,8 @@ func TestSandboxChecksBlockRendering(t *testing.T) {
 
 func TestSandboxChecksForReadsOnlyNewestImplementerChain(t *testing.T) {
 	g := newRig(t)
-	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: true}}
+	declares(g, "Smana/cloud-native-ref")
+	g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: new(true)}}
 	sha := testHead
 	otherSHA := strings.Repeat("9", 40)
 	tree := strings.Repeat("b", 40)
diff --git a/internal/factory/reconciler/routines_test.go b/internal/factory/reconciler/routines_test.go
--- a/internal/factory/reconciler/routines_test.go
+++ b/internal/factory/reconciler/routines_test.go
@@ -315,11 +315,12 @@ func TestRoutineEgressSubsetAndScoperCeiling(t *testing.T) {
 	rt := routineTask("bbbbbbb3", "doc-drift", "system:scheduler")
 	rt.Spec.MaxMicroUSD = 600_000
 	g := newRig(t, rt)
+	declares(g, rt.Spec.Repository)
 	profiles, _, _ := config.ShippedWorkflows()
 	careful := profiles[config.WorkflowCareful]
 	for i := range careful.Stages {
 		if careful.Stages[i].Role == "implementer" {
-			careful.Stages[i].Checks = true
+			careful.Stages[i].Checks = new(true)
 		}
 	}
 	profiles[config.WorkflowCareful] = careful
diff --git a/internal/factory/reconciler/team_test.go b/internal/factory/reconciler/team_test.go
--- a/internal/factory/reconciler/team_test.go
+++ b/internal/factory/reconciler/team_test.go
@@ -1086,7 +1086,7 @@ func reviewerRefusingRig(t *testing.T, urlOnlyRefused bool) (*rig, *int) {
 	creates := 0
 	g := teamRigFor(t, "pair", issueTask("3buqdlot", 7, "x"), func(g *rig) {
 		// The repository's default workflow runs the checks (WF7): a task without one reads it.
-		g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"standard": {Checks: true}}
+		g.r.Cfg.Current().HarnessProfiles = map[string]config.HarnessProfile{"standard": {Checks: new(true)}}
 		g.runs.refuse = func(s runs.Spec) error {
 			if s.Role != "reviewer" {
 				return nil
diff --git a/internal/factory/reconciler/tester_test.go b/internal/factory/reconciler/tester_test.go
--- a/internal/factory/reconciler/tester_test.go
+++ b/internal/factory/reconciler/tester_test.go
@@ -32,6 +32,7 @@ func testerRigCfg(t *testing.T, edit func(*v1alpha1.Task), cfgEdit func(*config.
 		edit(tk)
 	}
 	g := newRig(t, tk)
+	declares(g, tk.Spec.Repository)
 	g.r.Cfg.Current().Repositories[0].Classes["scripts"] = config.Class{}
 	testFirstCareful(g.r.Cfg.Current())
 	g.r.Cfg.Current().Repositories[0].Merge.ContractCheck = "Test contract 🧪"
@@ -53,7 +54,7 @@ func testFirstCareful(c *config.Config) {
 	if c.Loops == nil {
 		c.Loops = map[string]config.Loop{}
 	}
-	c.HarnessProfiles["careful"] = config.HarnessProfile{Template: "solo", Checks: true}
+	c.HarnessProfiles["careful"] = config.HarnessProfile{Template: "solo", Checks: new(true)}
 	c.Loops["careful"] = config.Loop{Tests: true}
 	c.Repositories[0].Workflow = config.RepositoryWorkflow{Default: "careful", TestFirst: true}
 }
diff --git a/internal/factory/resources/migrate_test.go b/internal/factory/resources/migrate_test.go
--- a/internal/factory/resources/migrate_test.go
+++ b/internal/factory/resources/migrate_test.go
@@ -340,7 +340,7 @@ func TestMigrateRewritesEveryRemovedField(t *testing.T) {
 	if repo.DefaultWorkflow() != "careful" || !repo.Workflow.TestFirst {
 		t.Fatalf("Repository.Workflow = %+v, want default=careful testFirst=true", repo.Workflow)
 	}
-	if p := got2.Config.HarnessProfiles["plain"]; !p.Checks || p.Escalation == nil || p.Escalation.NotConverged != "careful" {
+	if p := got2.Config.HarnessProfiles["plain"]; !p.EffectiveChecks() || p.Escalation == nil || p.Escalation.NotConverged != "careful" {
 		t.Fatalf("workflows.plain = %+v, want checks=true and escalation.notConverged=careful", p)
 	}
 	if repo.Merge.MaxPerDay != 4 || got2.Config.MergeDefaults == nil || got2.Config.MergeDefaults.MaxPerDay != 3 {
```

- [ ] **Step 3: Run them to see them fail**

Run: `go test ./internal/factory/config ./internal/factory/reconciler`
Expected: build failure, `cannot use new(true) (value of type *bool) as bool value in struct literal`.

- [ ] **Step 4: Make the key a switch that is on unless `false`**

```diff
diff --git a/internal/factory/config/definition.go b/internal/factory/config/definition.go
--- a/internal/factory/config/definition.go
+++ b/internal/factory/config/definition.go
@@ -67,7 +67,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 	if p.Loop != "" {
 		oldKeys = append(oldKeys, "loop")
 	}
-	if p.Checks {
+	if p.Checks != nil {
 		oldKeys = append(oldKeys, "checks")
 	}
 	if len(oldKeys) > 0 {
@@ -124,7 +124,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 
 		switch {
 		case s.Role == "scoper":
-			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 {
+			if s.When != "" || s.Checks != nil || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 {
 				bad("stages[%d] (scoper): accepts split and gate only", i)
 			}
 			st.Plan = true
@@ -157,7 +157,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 			if s.When != "" && s.When != TestWhenRepositoryTestFirst {
 				bad("stages[%d] (tester): when %q is %s or empty", i, s.When, TestWhenRepositoryTestFirst)
 			}
-			if s.Checks || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 || s.Split != nil || s.Gate != nil {
+			if s.Checks != nil || s.Search || s.Stall || s.Judge != "" || s.MaxRounds != 0 || s.Split != nil || s.Gate != nil {
 				bad("stages[%d] (tester): accepts when only", i)
 			}
 			st.Tests = true
@@ -167,7 +167,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 			if s.When != "" || s.Split != nil || s.Gate != nil {
 				bad("stages[%d] (implementer): does not accept when, split or gate", i)
 			}
-			st.Checks = s.Checks
+			st.Checks = on(s.Checks)
 			st.Search = s.Search
 			st.Stall = s.Stall
 			if s.MaxRounds < 0 || s.MaxRounds > MaxContinuations {
@@ -186,7 +186,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 			}
 
 		case s.Role == "reviewer":
-			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
+			if s.When != "" || s.Checks != nil || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
 				bad("stages[%d] (reviewer): accepts maxRounds only", i)
 			}
 			if s.MaxRounds < 0 || s.MaxRounds > MaxStageReviewRounds {
@@ -197,7 +197,7 @@ func (c *Config) compile(name string, p HarnessProfile) (Stages, Template, error
 			tmpl.MaxReviewRounds = s.MaxRounds
 
 		case isCustomRead:
-			if s.When != "" || s.Checks || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
+			if s.When != "" || s.Checks != nil || s.Search || s.Stall || s.Judge != "" || s.Split != nil || s.Gate != nil {
 				bad("stages[%d] (%s): accepts maxRounds only", i, s.Role)
 			}
 			if s.MaxRounds < 0 || s.MaxRounds > MaxStageReviewRounds {
diff --git a/internal/factory/config/mergepolicy.go b/internal/factory/config/mergepolicy.go
--- a/internal/factory/config/mergepolicy.go
+++ b/internal/factory/config/mergepolicy.go
@@ -49,10 +49,11 @@ type StageDef struct {
 	Role string `json:"role"`
 	// When is an optional condition on the stage (e.g. repository.testFirst).
 	// +kubebuilder:validation:MaxLength=63
-	When   string `json:"when,omitempty"`
-	Checks bool   `json:"checks,omitempty"`
-	Search bool   `json:"search,omitempty"`
-	Stall  bool   `json:"stall,omitempty"`
+	When string `json:"when,omitempty"`
+	// Checks runs the repository's declared checks before the run says it is done: on unless false.
+	Checks *bool `json:"checks,omitempty"`
+	Search bool  `json:"search,omitempty"`
+	Stall  bool  `json:"stall,omitempty"`
 	// Judge is evidence (the default completion judge) or a model alias.
 	// +kubebuilder:validation:MaxLength=253
 	Judge string `json:"judge,omitempty"`
@@ -100,8 +101,9 @@ type HarnessProfile struct {
 	// Stages is the workflow's ordered stage list (WR11): mutually exclusive with template, tier and loop.
 	// +kubebuilder:validation:MaxItems=8
 	Stages []StageDef `json:"stages,omitempty"`
-	Checks bool       `json:"checks,omitempty"`
-	Loop   LoopRef    `json:"loop,omitempty"`
+	// Checks runs the repository's declared checks before a run says it is done: on unless false.
+	Checks *bool   `json:"checks,omitempty"`
+	Loop   LoopRef `json:"loop,omitempty"`
 	// Description is the line the scoper's brief shows: when to choose the workflow.
 	// +kubebuilder:validation:MaxLength=120
 	Description string `json:"description,omitempty"`
@@ -131,19 +133,23 @@ func (p HarnessProfile) EffectiveTier() string {
 	return p.Tier
 }
 
-// EffectiveChecks reports whether the workflow runs repository checks.
+// EffectiveChecks reports whether the workflow runs the checks a repository declares: unless its
+// implementer turned them off (better defaults B4).
 func (p HarnessProfile) EffectiveChecks() bool {
 	if len(p.Stages) > 0 {
 		for _, s := range p.Stages {
 			if s.Role == "implementer" {
-				return s.Checks
+				return on(s.Checks)
 			}
 		}
 		return false
 	}
-	return p.Checks
+	return on(p.Checks)
 }
 
+// on is a switch that is on unless it is set to false.
+func on(b *bool) bool { return b == nil || *b }
+
 // Escalation maps a signal group to a workflow; an absent group goes to the human.
 // +kubebuilder:object:generate=true
 type Escalation struct {
@@ -286,7 +292,7 @@ func (c *Config) validateMergePolicy(bad func(string, ...any)) {
 		if len(p.Description) > MaxDescription {
 			bad("workflows.%s: description is %d bytes at most", name, MaxDescription)
 		}
-		if p.Template == TemplateNone && (p.Checks || p.Tier != "" || p.Budget != "" || len(p.Stages) > 0 || p.Loop != "" || p.Escalation != nil || p.StepUp != "" || len(p.Effort) > 0 || len(p.Models) > 0) {
+		if p.Template == TemplateNone && (p.Checks != nil || p.Tier != "" || p.Budget != "" || len(p.Stages) > 0 || p.Loop != "" || p.Escalation != nil || p.StepUp != "" || len(p.Effort) > 0 || len(p.Models) > 0) {
 			bad("workflows.%s: template none runs nothing, so it takes no other key", name)
 		}
 		if len(p.Stages) > 0 {
diff --git a/internal/factory/config/stages.go b/internal/factory/config/stages.go
--- a/internal/factory/config/stages.go
+++ b/internal/factory/config/stages.go
@@ -133,7 +133,7 @@ func (c *Config) StagesFor(r *Repository, workflow, class string) Stages {
 		Plan:   plan,
 		Tests:  tests,
 		Search: row.Search,
-		Checks: p.Checks,
+		Checks: on(p.Checks),
 		Stall:  stall,
 		Judge:  judge,
 		Review: review,
```

- [ ] **Step 5: Ask one question everywhere: does this task run checks?**

```diff
diff --git a/internal/factory/reconciler/checks_brief.go b/internal/factory/reconciler/checks_brief.go
--- a/internal/factory/reconciler/checks_brief.go
+++ b/internal/factory/reconciler/checks_brief.go
@@ -24,7 +24,7 @@ type SandboxChecks struct {
 // chain whose head equals headSHA. It ignores forged, human, or older-chain messages, matching the
 // filter lastJudgeMessage uses.
 func (r *Reconciler) sandboxChecksFor(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, headSHA string) SandboxChecks {
-	if !r.checksOn(cfg, t) || t.Spec.DataClass != "public" {
+	if !r.runsChecks(cfg, t) {
 		return SandboxChecks{Cause: "checks are off for this task"}
 	}
 	i := len(t.Status.Runs) - 1
diff --git a/internal/factory/reconciler/evidence.go b/internal/factory/reconciler/evidence.go
--- a/internal/factory/reconciler/evidence.go
+++ b/internal/factory/reconciler/evidence.go
@@ -221,7 +221,7 @@ func (r *Reconciler) prEvidenceEnabled(cfg *config.Config, t *v1alpha1.Task) boo
 	if r.prEvidence.inactive(t.Name) {
 		return false
 	}
-	if r.checksOn(cfg, t) && t.Spec.DataClass == "public" {
+	if r.runsChecks(cfg, t) {
 		return true
 	}
 	if t.Status.Profile != nil && t.Status.Profile.Screenshots != nil && t.Status.Profile.Screenshots.Enabled {
@@ -242,7 +242,7 @@ func (r *Reconciler) prEvidenceInput(ctx context.Context, cfg *config.Config, t
 		RoomRef:   t.Status.RoomRef,
 		RoomsURL:  cfg.RoomsURL,
 	}
-	checksActive := r.checksOn(cfg, t) && t.Spec.DataClass == "public"
+	checksActive := r.runsChecks(cfg, t)
 
 	i := len(t.Status.Runs) - 1
 	for i >= 0 && t.Status.Runs[i].Role != "implementer" {
diff --git a/internal/factory/reconciler/implement.go b/internal/factory/reconciler/implement.go
--- a/internal/factory/reconciler/implement.go
+++ b/internal/factory/reconciler/implement.go
@@ -27,6 +27,7 @@ import (
 	"github.com/Smana/maku/internal/factory/intake"
 	"github.com/Smana/maku/internal/factory/ledger"
 	"github.com/Smana/maku/internal/factory/narrate"
+	"github.com/Smana/maku/internal/factory/repofiles"
 	"github.com/Smana/maku/internal/factory/rooms"
 	"github.com/Smana/maku/internal/factory/runs"
 	"github.com/Smana/maku/internal/factory/sanitize"
@@ -322,7 +323,7 @@ func (r *Reconciler) withRuntime(cfg *config.Config, s *runs.Spec, t *v1alpha1.T
 // checks.egress. Reviewer runs and any other run, an internal one included, carry neither.
 func (r *Reconciler) withChecks(cfg *config.Config, s *runs.Spec, t *v1alpha1.Task) {
 	r.withRuntime(cfg, s, t)
-	if !r.checksOn(cfg, t) || t.Spec.DataClass != "public" || (s.Role != "implementer" && s.Role != "tester") {
+	if !r.runsChecks(cfg, t) || (s.Role != "implementer" && s.Role != "tester") {
 		s.Checks, s.ChecksCommit, s.EgressProfiles = false, "", nil
 		return
 	}
@@ -339,6 +340,13 @@ func (r *Reconciler) withChecks(cfg *config.Config, s *runs.Spec, t *v1alpha1.Ta
 	}
 }
 
+// runsChecks: t's implementer and tester runs run the repository's checks: its workflow did not turn
+// them off, it is public, and it declares some on its default branch (better defaults B4).
+func (r *Reconciler) runsChecks(cfg *config.Config, t *v1alpha1.Task) bool {
+	_, declared := r.ConfigFiles.LastValid(t.Spec.Repository, repofiles.ChecksPath)
+	return declared && r.checksOn(cfg, t) && t.Spec.DataClass == "public"
+}
+
 // checksOn: a decision frozen at triage survives later config changes; a task without one (a split
 // part, a RunLore task) reads its repository's default workflow's, live (WF7).
 func (r *Reconciler) checksOn(cfg *config.Config, t *v1alpha1.Task) bool {
diff --git a/internal/factory/reconciler/stepup.go b/internal/factory/reconciler/stepup.go
--- a/internal/factory/reconciler/stepup.go
+++ b/internal/factory/reconciler/stepup.go
@@ -192,7 +192,7 @@ func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1
 		Mode:            "auto",
 		CeilingMicroUSD: ceiling,
 	}
-	d := profileDecision{Name: target, Source: "escalation", Reason: g, Checks: p.Checks || v.Checks, TestFirst: p.TestFirst,
+	d := profileDecision{Name: target, Source: "escalation", Reason: g, Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
 		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
 	// The spec is written before any status change, so a refused write replays the whole step.
 	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
@@ -229,7 +229,7 @@ func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alph
 		By:              by,
 		CeilingMicroUSD: ceiling,
 	}
-	d := profileDecision{Name: target, Source: "escalation", Reason: "manual", Checks: p.Checks || v.Checks, TestFirst: p.TestFirst,
+	d := profileDecision{Name: target, Source: "escalation", Reason: "manual", Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
 		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
 	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
 		return err
diff --git a/internal/factory/reconciler/tester.go b/internal/factory/reconciler/tester.go
--- a/internal/factory/reconciler/tester.go
+++ b/internal/factory/reconciler/tester.go
@@ -263,8 +263,9 @@ func (r *Reconciler) sandboxNote(ctx context.Context, t *v1alpha1.Task, s runs.S
 	if s.Role != "implementer" || slices.ContainsFunc(t.Status.Runs, func(rec v1alpha1.RunRecord) bool { return rec.Role == "implementer" }) {
 		return ""
 	}
-	l := narrate.Limits{Checks: s.Checks}
-	if s.Checks {
+	// A repository that declares none is told so, not that its workflow has them off.
+	l := narrate.Limits{Checks: r.checksOn(r.Cfg.Current(), t) && t.Spec.DataClass == "public"}
+	if l.Checks {
 		raw, err := r.merger(ctx).FileAt(ctx, ".github/agent-checks.yaml", defaultBranch)
 		if err != nil {
 			r.log().Info("checks declaration unread: the start comment leaves the sandbox note out", "task.id", t.Name, "err", err)
```

- [ ] **Step 6: Regenerate the CRD and the deepcopy**

Run: `task crd:gen && git diff --stat -- config/crd charts internal/factory/config`
Expected: the three generated files of the list above, with the two descriptions and the pointer copies.

- [ ] **Step 7: Run the tests**

Run: `go vet ./internal/factory/... ./internal/app/... && go test ./internal/factory/...`
Expected: `ok` for every package

- [ ] **Step 8: Commit**

```bash
git add internal/factory config/crd charts/agent-factory-crds
git commit -m "feat(factory)!: declared checks run in every workflow"
```

### Task 5: The docs say what happens

**Files:**

- Modify: `website/content/docs/concepts/{roles,factory}.md`, `reference/{config,merge-policies}.md`, `use/workflow/{writing-a-good-task,your-first-task}.md`, `operate/upgrading.md`

- [ ] **Step 1: Make the changes**

````diff
diff --git a/website/content/docs/concepts/factory.md b/website/content/docs/concepts/factory.md
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -92,7 +92,7 @@ The factory trusts GitHub's branch history rather than room notes: it adopts the
 
 ### Sandbox checks
 
-On a check-enabled public task, the harness owns the repository's sandbox check suite (`.github/agent-checks.yaml` read from the default branch). When an implementer finishes, the harness runs only the steps selected by the diff (or every step if a `definedBy` file changed) on the resulting `HEAD`, never trusting a result file written by the agent. If any step fails or times out and a continuation box remains, the harness hands the failed steps' output back to the implementer once in the same pod and re-runs once if `HEAD` moves. It then publishes the structured result to the room through a harness-only MCP tool so the room shows one summary event.
+When a public repository declares checks in `.github/agent-checks.yaml` on its default branch, the harness runs them, in every workflow unless its implementer stage says `checks: false`. When an implementer finishes, the harness runs only the steps selected by the diff (or every step if a `definedBy` file changed) on the resulting `HEAD`, never trusting a result file written by the agent. If any step fails or times out and a continuation box remains, the harness hands the failed steps' output back to the implementer once in the same pod and re-runs once if `HEAD` moves. It then publishes the structured result to the room through a harness-only MCP tool so the room shows one summary event.
 
 Before a reviewer run starts, the factory reads the newest check result from the latest implementer chain whose `head` matches the pull request's head and quotes it as fenced data (`CHECKS-DATA-<nonce>`) in the reviewer's brief. If no result matches (the head moved, checks are off, or the pull request was not written by the factory), the brief names the cause and points at CI. Reviewer runs install no check toolchain and receive no check egress; CI remains the only judge of a merge.
 
@@ -150,7 +150,7 @@ workflows:
 
 `quick` and `standard` end a run that commits nothing in 80 steps; only `careful` runs the completion judge (`judge: evidence`, which compiles to `tier-light`). The shipped `careful` workflow splits tasks into up to 4 parts whenever the factory meters USD costs (`meter.prices` and `runs.gatewayIdentity`). Existing workflows written with `template`, `tier` and `loops` rows continue to load, and `maku install --print` writes the list form directly. On a verified failure (`budget-run`, `budget-task`, `stalled`, `not_met`, `review_rounds_exhausted`, `ci_red`), an unpinned task steps up once along `quick` → `standard` → `careful` (`Repository.spec.workflow.stepUp`: `auto`, `ask`, or `off`); pinned tasks, confirmed plans that did not show the stepped-up figure, tasks in an arm of the workflow evaluation, and failures of a run whose role the trigger does not step escalate with an offer (`/factory retry deeper`) and the reason instead. A task whose confirmed cost is below the deeper workflow's escalates with the way to confirm more: start it again with that workflow. Two cases escalate without an offer: `stepUp: off`, and a deeper workflow whose cap, or the repository's lower `workflow.budget`, leaves less than one run. `budget-task` steps up whichever role ran last.
 
-Reviewers run on the opposite tier (`standard` after `frontier`, `frontier` otherwise, unless `reviewerModel` overrides it) and receive fenced acceptance checks plus the PR URL without the implementer's handoff. The reviewer brief asks for correctness defects against the diff and acceptance checks only (style, naming, and unasked scope are not findings), and an `approve` verdict with no comment is a complete answer. The brief still asks for one to three lines on approve, naming the acceptance checks the reviewer verified and the tests it ran or read: they cost no extra run, and the verdict comment quotes them as an inert code block. When an approve carries no text, the comment says so and quotes the acceptance the reviewer was asked to check instead (the scope's checks, else the issue's acceptance, at most 2 KiB, carried on the claim as `agents.ogenki.io/review-checks`), so a developer sees what the approval covers. A private room's comment quotes neither. The brief names the pull request head in full, and `room_verdict` records that head itself (the claim's `agents.ogenki.io/head`): the reviewer leaves `commit` out. A commit it does pass counts as the head when it is a prefix of at least 7 digits or shares the head's first 12, so a reviewer that extends a 12-digit short sha by guessing costs no second review run. On a foreign pull request (`outcome: review`, template `review`), the reviewer runs alone with a read-only token, starts from the pull request's head branch (`baseRef`) on its own `agent/<task>` branch (a person's branch is no agent branch, and it pushes to neither), posts one verdict comment (`Done` `review_posted`), and never pushes or merges; the merge gate ignores verdicts on pull requests not authored by the agents App. `investigate` runs a read-only `triager`: RunLore and internal API sources force `internal` data class, whereas a public `report` task keeps its `public` data class, posts its findings on the issue (`Done` `findings_posted`), and offers `/factory fix` to file a `change` task with those findings.
+Reviewers run on the opposite tier (`standard` after `frontier`, `frontier` otherwise, unless `reviewerModel` overrides it) and receive fenced acceptance checks plus the PR URL without the implementer's handoff. The reviewer brief asks for correctness defects against the diff and acceptance checks only (style, naming and unasked work never earn `changes`). On approve it asks for one to three lines naming the acceptance checks the reviewer verified and the tests it ran or read. Every verdict also carries a `Look first:` line, where a mistake would cost the most, and a `Not asked for:` line when the diff does more than the task. The verdict comment quotes them as an inert code block. When a person has to decide, the factory's own comment adds what it can compute from the diff: files outside the issue's scope, code changed with no test, and the largest change. When an approve carries no text, the comment says so and quotes the acceptance the reviewer was asked to check instead (the scope's checks, else the issue's acceptance, at most 2 KiB, carried on the claim as `agents.ogenki.io/review-checks`), so a developer sees what the approval covers. A private room's comment quotes neither. The brief names the pull request head in full, and `room_verdict` records that head itself (the claim's `agents.ogenki.io/head`): the reviewer leaves `commit` out. A commit it does pass counts as the head when it is a prefix of at least 7 digits or shares the head's first 12, so a reviewer that extends a 12-digit short sha by guessing costs no second review run. On a foreign pull request (`outcome: review`, template `review`), the reviewer runs alone with a read-only token, starts from the pull request's head branch (`baseRef`) on its own `agent/<task>` branch (a person's branch is no agent branch, and it pushes to neither), posts one verdict comment (`Done` `review_posted`), and never pushes or merges; the merge gate ignores verdicts on pull requests not authored by the agents App. `investigate` runs a read-only `triager`: RunLore and internal API sources force `internal` data class, whereas a public `report` task keeps its `public` data class, posts its findings on the issue (`Done` `findings_posted`), and offers `/factory fix` to file a `change` task with those findings.
 
 When a workflow enables `ask` (on by default in `quick`, `standard`, and `careful`), triage checks deterministically before starting any run that an issue states an acceptance check (`## Acceptance`, or an `Acceptance:` label, plain or bold, with text on its line or a list or paragraph on the lines after it). Issues without one bounce immediately to `Escalated` (`needs_author`) with `factory/needs-author` and zero runs started. The task's room is made at that bounce, so the question is listed by `maku needs` and the web inbox, and `maku answer` and `maku cancel` reach it as well as the issue; upkeep routines and confirmed intake plans that already settled acceptance proceed unasked, and `/factory retry` proceeds as assumed without re-asking (a `plan-first` task shows a plan for approval first).
 
diff --git a/website/content/docs/concepts/roles.md b/website/content/docs/concepts/roles.md
--- a/website/content/docs/concepts/roles.md
+++ b/website/content/docs/concepts/roles.md
@@ -16,7 +16,7 @@ The factory's [merge gate]({{< relref "/docs/use/automation/merge-policies.md" >
 
 {{< hero-video clip="agent-factory-v3" width="720" height="854" alt="Animation: a workflow picks the roles. quick runs the implementer alone; standard adds a reviewer; careful adds a scoper that bounds the task or asks the author one question, the repository search, and a judge call. The merge gate then reads the diff: a live policy merges alone, a shadow one only records, otherwise one approval merges." >}}
 
-Five roles run in a task. The task's **workflow** (`quick`, `standard`, or `careful`) decides which of them run: `quick` runs the implementer alone; `standard` runs the implementer, with its repository checks, then the reviewer; `careful` adds the scoper before them (including a split proposal when an issue is too big for one pull request), the implementer's repository search tool, and the completion judge.
+Five roles run in a task. The task's **workflow** (`quick`, `standard`, or `careful`) decides which of them run: `quick` runs the implementer alone; `standard` runs the implementer, then the reviewer; `careful` adds the scoper before them (including a split proposal when an issue is too big for one pull request), the implementer's repository search tool, and the completion judge. In all three, the implementer runs the checks the repository declares in `.github/agent-checks.yaml` before it says it is done.
 
 A repository switches the **tester** on, for `careful` tasks, with `Repository.spec.workflow.testFirst: true`. For RunLore's incident role, which investigates an alert and proposes an issue, see [RunLore]({{< relref "/docs/concepts/runlore.md" >}}).
 
diff --git a/website/content/docs/operate/upgrading.md b/website/content/docs/operate/upgrading.md
--- a/website/content/docs/operate/upgrading.md
+++ b/website/content/docs/operate/upgrading.md
@@ -43,6 +43,7 @@ a cluster.
 
 - [Stable releases](#stable-releases)
 - [How an upgrade runs](#upgrade-flow)
+- [Declared checks run in every workflow](#declared-checks)
 - [Runs read failed CI job logs](#ci-job-logs)
 - [An ended task's cost settles by default](#final-spend)
 - [The preflight checks RunLore's verification](#verification-preflight)
@@ -122,6 +123,26 @@ a cluster.
 - [The run path (v0.46.0)](#the-run-path-v0460)
 - [The chart contract (v0.46.0)](#the-chart-contract-v0460)
 
+## Declared checks run in every workflow {#declared-checks}
+
+A public repository that has `.github/agent-checks.yaml` on its default branch now gets those checks in every
+workflow, `quick` included. Before, a maintainer had to set `checks: true`. Implementer runs of such a
+repository take longer, by the time its checks take. To keep them off, set `checks: false` on the
+implementer stage of the workflow, for example `quick`:
+
+```yaml
+workflows:
+  quick:
+    description: One implementer. For changes a check can verify.
+    budget: standard
+    stepUp: standard
+    stages:
+      - {role: implementer, stall: true, checks: false}
+```
+
+A repository without the file sees one change: with `checks: true`, its runs no longer open the install
+network for nothing.
+
 ## Runs read failed CI job logs {#ci-job-logs}
 
 A run cannot reach the storage GitHub keeps Actions job logs on. `forge_read` with target `checks` now
diff --git a/website/content/docs/reference/config.md b/website/content/docs/reference/config.md
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -82,7 +82,7 @@ Each `repositories` entry:
 | `access` | `{start: maintainers \| write}`: who may start a task. `write` lets anyone GitHub lets write start one, from a label, a hand-off or Slack, and charges it to them; it takes effect only with `budgets.perPerson.enabled` and `budgets.enforcePrincipal`, and until then a writer's label is answered `access_start_inactive`. Approving a plan, merging, `/factory retry` and the settings stay with `maintainers` | `maintainers` |
 | `runtime` | `{image, size}`: the implementer, tester and reviewer runs' image and size. `image` replaces the OpenHands harness image: built `FROM` it, pinned by digest (`name@sha256:<64 hex>`), and under the run-controller's `runtime.allowedImages` (chart `runController.runtime.allowedImages`), or the run is refused; an OpenCode run takes none. `size` is `small`, `medium` or `large` (2, 4 or 8 CPU; 4, 8 or 16 GiB). `services` (`postgres`, `redis`) are loopback-only sidecars, empty at each run's start, that the checks reach through `DATABASE_URL` (`postgres://maku@127.0.0.1:5432/maku`) and `REDIS_URL`; each needs its image on the run-controller (chart `runController.images.postgres`, `.redis`). The network stays `checks.egress`'s named profiles | The harness image, `small`, no services |
 | `classes` | `<name>: {live, shadow, author: {adopt: {logins, branches}}, releaseAgeCheck, allowedFiles, protectedFiles, modifyOnly, maxPatchFiles, maxModifiedLines, diffShape, proof: {kind: rendered, check, workflow, allow}, holdoutChecks, requires, oracle: {probe: dead-links, workflow, maxFindings ≤ 16}, maxPerDay, monitor: {oracleRuns, flux: {source, within}, followUpWindow}}`; `requires` names up to 4 stages (`plan`, `tests`, `judge`, `review`) added to any workflow touching the class's paths and never removes a stage (`tests` requires `tests.paths` and `merge.contractCheck`, else the gate hands off as `required_stage_missing`); `oracle` needs `holdoutChecks`, `diffShape: links-only`, `modifyOnly: true`, a non-empty `allowedFiles`, and, when `maxModifiedLines` is set, `maxModifiedLines >= 2 x oracle.maxFindings` (a retarget changes two lines); `live` and `shadow` never both; every `live` or `shadow` class needs `allowedFiles` or `diffShape`; `allowedFiles` patterns anchored `^…$`; `author.adopt` and the semver shapes: see [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}); `docs-links` holds `diffShape: links-only` built in; class names `review` and `skill` (reserved for skill requests) and workflow fields (`checks`, `testFirst`, `harness`, `harnessAllowed`, `escalation`) are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})); see [merge policies]({{< relref "/docs/reference/merge-policies.md#a-binding" >}}) | Required when not served from a `Repository` |
-| `checks` | `{egress: [profiles]}`: what a check-enabled run requests beyond `github`, at most 4 of `pypi`, `npm`, `golang`, `crates`, `maven` (Maven Central and Gradle's plugin portal and distributions, for the Maven and Gradle wrappers), plus `mise-java.jdx.dev` during the install only, `node` (`nodejs.org` and `unofficial-builds.nodejs.org`, where `mise` installs precompiled glibc and musl Node binaries). The repository's `.github/agent-checks.yaml` never names egress | None: github only |
+| `checks` | `{egress: [profiles]}`: what a run of a repository that declares checks requests beyond `github`, at most 4 of `pypi`, `npm`, `golang`, `crates`, `maven` (Maven Central and Gradle's plugin portal and distributions, for the Maven and Gradle wrappers), plus `mise-java.jdx.dev` during the install only, `node` (`nodejs.org` and `unofficial-builds.nodejs.org`, where `mise` installs precompiled glibc and musl Node binaries). The repository's `.github/agent-checks.yaml` never names egress | None: github only |
 | `merge` | `requiredChecks`, `verifyChecks`, `leakScanCheck` (in both lists), `contractCheck` (the job that runs a task's test contract: not one of `requiredChecks`, and set whenever the repository sets `workflow.testFirst`), `policyBotLogin` (required with `policyBot: true`), `policyBot` (true routes the gate through policy-bot, an opt-in; unset is false, so `maku/merge-gate` is the status branch protection requires, which needs `gateStatus`), `gateStatus` (posts the gate's verdict as the commit status `maku/merge-gate` on the pull request; unset is true; `demo` requires it), `configCheck` (controls the `maku/config` commit status on pull requests: `advisory`, the default when unset, posts only when a factory configuration file changes; `required` posts on every pull request head so a repository ruleset can require it), `mergerLogin` (bots), `autoRevert` (optional, false: on, the merger merges a green revert only at the head GitHub created), `paused` (optional `{reason}`: every automatic policy decision waits `paused`, approve-to-merge still works; remove it to resume), `maxPerDay` (the repository's auto-merges a day; unset inherits the guardrail's cap; `autoMergesPerDay` is refused), `fixRuns`, `checkReruns`, `verifyFor`, `revertWindow`, `awaitingCIFor`, `breaker: {window, maxReverts, maxFollowUps, recoverAfter}`, `approvalReuse` (`{sameFiles, ciFixPaths, maxLines, maxPushes}`, needs `approveToMerge`: carries a maintainer's approval of head A to a descendant head B when `sameFiles: true` and every path changed in A..B was already changed in base..A, or when a CI-fix run changed only paths matching a `ciFixPaths` RE2 pattern (a pattern that matches a gate path is refused); `maxLines` 1–400 caps the lines added and deleted in A..B, `maxPushes` 1–5 how often one approval carries; see [approval reuse]({{< relref "/docs/reference/merge-policies.md" >}})), `approveToMerge` (`awaitingCIFor` optional, 24h when omitted, `0s` for no bound; `maxFollowUps` and `recoverAfter` optional, 0 is off; `recoverAfter` below `window`; `approveToMerge` optional, false is off: on, a maintainer's `APPROVED` review of an agents pull request's current head arms the merger. It acts only when a class of any configured repository is live, shadow or monitored (factory-wide, as the merger key is): with none, the task hands off `merge_gate_off` before the approval is read) | Required |
 | `workflow` | `{default, testFirst, stepUp}`: `default` is the workflow a task runs when no label and no source names one (`standard` when unset; `none` is refused); `testFirst: true` starts every public task whose workflow's row sets `tests` with the tester and needs `merge.contractCheck`; `stepUp` (`auto`, `ask`, `off`; default `auto`) controls whether a failed task steps up automatically, waits with a deeper-run offer, or skips step-up | `standard`; no tester; `stepUp: auto` |
 | `routines` | `[{name, mode, paused?, cron?, on?, repoPrompt?, skill?, workflow?, dataClass?, probeWorkflow?, probeArtifact?, probeFile?, probeAuthor?, oracleClass?, protectedPaths?, egress?, maxOpenPRs?, maxCostUSD?, cooldown?, maxFindings?, breaker?}]`; `mode` is `propose`, `draft`, `pr`, or `disabled`; binds a `Routine` ([The Routine CRD](#the-routine-crd)), tightening bounds only (`OverRoutine`, `MissingRef`, `DefinedTwice` against `schedules[]` or `agent-factory-routine-bindings`) | None; `repoPrompt` `true` |
diff --git a/website/content/docs/reference/merge-policies.md b/website/content/docs/reference/merge-policies.md
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -441,7 +441,7 @@ All three blocks live at the top level of the factory's config (or `Factory.spec
 
 | Key | Type | Default | Constraint |
 |---|---|---|---|
-| `workflows.<name>` | `{template, tier, checks, loop, escalation, effort, models, description}` | the shipped `quick`, `standard`, `careful`, `none` | Name like a policy name. `template`: `solo`, `pair`, `investigate` or `none`; `tier`: a tier; `loop`: `off` or a `loops` row; `escalation`: `{outOfBudget, notConverged}`, each a workflow; `effort` and `models` map non-implementer roles to `low`/`medium`/`high` and a model alias (internal runs: tier aliases only); `none` takes no other key; `description` ≤ 120 bytes |
+| `workflows.<name>` | `{template, tier, checks, loop, escalation, effort, models, description}` | the shipped `quick`, `standard`, `careful`, `none` | Name like a policy name. `template`: `solo`, `pair`, `investigate` or `none`; `tier`: a tier; `loop`: `off` or a `loops` row; `escalation`: `{outOfBudget, notConverged}`, each a workflow; `checks`: on unless `false`, and only for a public repository that declares them in `.github/agent-checks.yaml`; `effort` and `models` map non-implementer roles to `low`/`medium`/`high` and a model alias (internal runs: tier aliases only); `none` takes no other key; `description` ≤ 120 bytes |
 | `mergeGuardrails.protectedFiles` | list of regexp | `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`, always first | Appended to every bound policy's `protectedFiles` |
 | `mergeGuardrails.mandatoryChecks` | list of check names | none | Appended to every bound policy's `holdoutChecks` |
 | `mergeGuardrails.maxPatchFiles`, `maxModifiedLines`, `maxPerDay` | int | 0, read as `10`, `300` and `5` | A policy cap above it is clamped; an explicit binding cap above it is `GuardrailMismatch`; one without it inherits it |
diff --git a/website/content/docs/use/workflow/writing-a-good-task.md b/website/content/docs/use/workflow/writing-a-good-task.md
--- a/website/content/docs/use/workflow/writing-a-good-task.md
+++ b/website/content/docs/use/workflow/writing-a-good-task.md
@@ -145,9 +145,11 @@ Two choices stay separate: the **workflow** decides which roles run, and the **m
 
 | Workflow label on the issue | Roles that run |
 |---|---|
-| *(none)* (`standard`, default) | Implementer (with repo checks and stall detection), then reviewer |
+| *(none)* (`standard`, default) | Implementer (with stall detection), then reviewer |
 | `workflow:quick` | Implementer alone, for mechanical fixes and scheduled runs |
-| `workflow:careful` | Scoper, optional tester (when `testFirst` is set), implementer (with repo search, checks, and completion judge), then reviewer |
+| `workflow:careful` | Scoper, optional tester (when `testFirst` is set), implementer (with repo search and completion judge), then reviewer |
+
+Every implementer also runs the [checks your repository declares]({{< relref "/docs/concepts/factory.md#sandbox-checks" >}}).
 
 The planner picks the workflow from the factory’s live catalogue, or a maintainer adds `workflow:quick` / `workflow:careful` before `factory/ready` (the issue’s first comment shows the chosen workflow, what will run and its cost). A failed run can step up the ladder once, and `plan-first` or `model:<alias>` labels change how it runs ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md" >}})). Pre-specced issues with `## Scope` usually stay on `standard`: the factory forwards `Touches` and `Leave alone` to both implementer and reviewer without paying for a scoper run.
 
diff --git a/website/content/docs/use/workflow/your-first-task.md b/website/content/docs/use/workflow/your-first-task.md
--- a/website/content/docs/use/workflow/your-first-task.md
+++ b/website/content/docs/use/workflow/your-first-task.md
@@ -176,7 +176,7 @@ Whichever path you took, the factory:
 
 1. **Snapshotted the issue** when labelled (later edits need `factory/ready` again).
 2. **Triaged it** into a workflow and a budget ([chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md#classes" >}})).
-3. **Ran the implementer** on `agent/<task>`: it ran your repository's checks in the sandbox before it pushed.
+3. **Ran the implementer** on `agent/<task>`: it ran the checks your repository declares in `.github/agent-checks.yaml`, if any, in the sandbox before it pushed.
 4. **Ran the reviewer**, which checked the pull request against your acceptance check.
 5. **Handed it to you** for the final approval, unless a live merge policy let it merge on its own.
 
````

- [ ] **Step 2: Check them**

Run: `task docs`
Expected: exit 0. `writing-a-good-task.md` is close to its 1,500-word ceiling: cut a word elsewhere if a rebase pushes it over.

- [ ] **Step 3: Run the gate, commit, and open pull request B**

```bash
task check
git add website
git commit -m "docs: declared checks run in every workflow"
```

The pull request's title carries the `!`, because runs of a repository with declared checks take longer after the upgrade.

---

## After the release

Compare the four weeks before the upgrade with the four weeks after, on public tasks. These numbers decide whether B1 and B4 stay.

| Number | How |
|---|---|
| Median number of changed files | `gh pr list --repo OWNER/NAME --author app/AGENTS_APP --state all --search 'created:FROM..TO' --limit 200 --json changedFiles --jq '[.[].changedFiles] \| sort \| .[length/2\|floor]'` |
| Tasks a person steers or sends back | `sum by (kind) (increase(maku_factory_human_interventions_total{kind=~"steer\|request_changes\|human_commit"}[4w]))` over `sum(increase(maku_factory_task_outcomes_total[4w]))` |
| Median run time | `histogram_quantile(0.5, sum by (le) (increase(maku_factory_run_duration_seconds_bucket{role="implementer"}[4w])))` |

If the run time grows by more than the checks' own time (the `checks` phase in a room's timings), look for the cause before keeping B4.
