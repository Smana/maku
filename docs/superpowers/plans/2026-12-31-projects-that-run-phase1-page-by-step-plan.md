# A Project Reads by Step Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A project written by hand on GitHub shows its steps, across two repositories, and each of its issues says why it stands where it does.

**Architecture:** Each minute the factory reads the issues of a project, as today, and now what blocks each one. It keeps that in the `Project` object, with what became of each issue. One pure package, `internal/projectorder`, gives each issue its step and says what holds it back. The broker puts that into words for one viewer and hides what they may not read. The web page, `maku project` and the MCP `project` tool all show that same answer. Nothing starts or stops because of it: that is phase 2.

**Tech Stack:** Go, GitHub's REST and GraphQL APIs as a GitHub App, a Kubernetes custom resource, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 1: the section "The page", and the reasons of "When an issue starts" that need no Start. Decisions PJ2 and PJ7. It comes after the seven plans of [workflow fixes and settings](../specs/2026-12-31-workflow-fixes-and-settings-design.md).

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- This phase starts nothing, writes nothing to GitHub, and adds no permission and no setting.
- The order is computed once, in Go, by `projectorder.Order`. No page, command or tool computes its own.
- Of an issue the viewer may not read, no number, title or repository leaves `internal/projectview`: it is only counted.
- Text from GitHub is set as text, never as markup.
- A `Project` stored by an older factory must still show, and an older `maku` must still read the answer.
- Logs hold ids, never a title or a body.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - "Waits for #1232 and #1233", "Waits for #1, #2, #3 and 2 more", "Waits for an issue you can't see", "Waits for another issue"
  - "Waits for #14: its change was reverted", "Waits for #14: it was closed without being done"
  - "#12 and #14 wait for each other", "#12 waits for itself", "Waits for an issue Maku can't see"
  - "Merged in #431", "Closed as completed", "Closed as not planned", "Closed as a duplicate", "Done"
  - "Not started", "A project of its own", "Its last task ended", "Its change was reverted"
  - On the page: "Step 2 · now", "2 issues done" ("2 issues closed" when one was dropped), "1 issue you can't see", "2 issues wait for it"

## From GitHub to the page

```mermaid
flowchart LR
  github["GitHub: the issues and what blocks them"] -->|"each minute, tasks 1 and 2"| project["The Project object: each issue, its blockers, what became of them"]
  project -->|"task 3"| order["The order: a step, and what holds the issue back"]
  order -->|"task 4"| view["What one viewer may read, in words"]
  rooms["The live rooms: status, and what they ask"] --> view
  view -->|"task 5"| text["maku project and the project tool"]
  view -->|"task 6"| page["The web page"]
```

An issue's step is one more than the highest step among the issues that block it. Finished ones count, so a step keeps its number while the work goes on. Issues that wait for each other share a step.

## Where an issue stands

The first row that holds is the issue's reason. The code goes on the wire as `reason`, and the words as `status.text`. The list is closed: `internal/projectwire/reason.go`.

| Code | It holds when | The words |
|---|---|---|
| `done` | Its change merged and was not reverted since, or it was closed as completed. Not once it is open again with a new task | "Merged in #431" or "Closed as completed" |
| `dropped` | It was closed as not planned, or as a duplicate | "Closed as not planned" |
| `needs_you` | One of its rooms asks the viewer for something | The room's status line |
| `running` | A task works on it | The room's status line |
| `circle` | Its links lead back to it | "#12 and #14 wait for each other" |
| `hidden` | GitHub counts a blocker that it does not list, or a blocker is in a repository the factory does not serve and is not closed as completed | "Waits for an issue Maku can't see" |
| `blocked` | A blocker is not done | "Waits for #1232 and #1233" |
| `nested` | It is a project of its own | "A project of its own" |
| `stopped` | Its last task ended or its change was reverted, and nothing holds it back | The room's status line, or "Its change was reverted" |
| `not_started` | Nothing holds it back, and no task has started | "Not started" |

A blocker that was dropped or reverted still holds what comes after it, as it does for a waiting task since the workflow fixes. Both read the same rule, `WorkOf` (task 2). An issue that merged and was reopened counts as to do again from the moment a new task begins on it.

## File map

| File | Responsible for |
|---|---|
| `internal/factory/forge/subissues.go` | Reading what blocks an issue, and how many blockers GitHub counts |
| `internal/factory/forge/forgetest/` | The same on the fake GitHub |
| `api/factory/v1alpha1/work.go` (new) | One rule for what became of an issue, for the reconciler and the project |
| `api/factory/v1alpha1/project_types.go` | `Project.status` keeps each issue's blockers and what became of it |
| `internal/factory/reconciler/depends.go`, `split.go` | A waiting task reads that same rule |
| `internal/factory/project/blockers.go` (new) | Filling the blockers of a project's issues, each pass |
| `internal/factory/project/tree.go`, `join.go`, `poller.go`, `doc.go` | The walk keeps what GitHub said of each issue; a task that waits says so |
| `internal/projectorder/order.go` (new) | The step of each issue and what holds it back: pure, no viewer |
| `internal/projectwire/reason.go`, `words.go` (new), `wire.go` | The reason codes, how an issue is named, and the JSON of a step |
| `internal/projectview/steps.go` (new), `filter.go` | The steps for one viewer, and the words of each reason |
| `internal/summary/needs.go` | What a room asks for, in a few words, with the word for its button |
| `internal/humanapi/projects.go`, `chatprojects.go` | The access check covers every repository the page may name |
| `internal/roomview/projects.go`, `internal/humanapi/mcpproject.go` | The project as text, for the terminal and the coding agent |
| `web/src/projects.ts`, `app.css`, `icons.ts` | The page by step |
| `web/src/rooms-table.ts` | Loses the status cell that only the old page used |

## Task 1: Read what blocks an issue

> **Phase 0 check:** Before implementing Task 1, verify Phase 0's `counted, listed` probe result on GitHub (especially for cross-repository private blockers where the App's token covers one repository at a time) so `SubIssue.Blockers` vs `Blockers(...)` matches GitHub's observed behavior.

GitHub already counts an issue's blockers in the answer that lists the sub-issues. One query then names them, for all the issues of one repository at once.

**Files:**
- Modify: `internal/factory/forge/subissues.go`, `internal/factory/forge/forgetest/fake.go`, `internal/factory/forge/forgetest/subissues.go`
- Test: `internal/factory/forge/subissues_test.go`, `internal/factory/forge/forgetest/fake_test.go`, `internal/factory/forge/forgetest/subissues_test.go`

**Interfaces:**
- Consumes: `(*GitHub).SubIssues(ctx context.Context, number int) ([]SubIssue, error)`
- Produces:
  - `SubIssue` gains `ClosedAt time.Time`, `NodeID string` and `Blockers int`, GitHub's own count: closed blockers too, and those it does not list
  - `type Blocker struct{ Repository string; Number int; State, StateReason string; ClosedAt time.Time }`
  - `(*GitHub).Blockers(ctx context.Context, ids []string) (map[string][]Blocker, error)`, by node id
  - On the fake: `SetBlockers(id string, by ...forge.Blocker)`, `FailBlockers(err error)`, and the call `blockers <id> <id>`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/forge/forgetest/fake_test.go
+++ b/internal/factory/forge/forgetest/fake_test.go
@@ -33,6 +33,7 @@ type api interface {
 	EditPR(ctx context.Context, number int, title, body string) (forge.PR, error)
 	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
 	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
+	Blockers(ctx context.Context, ids []string) (map[string][]forge.Blocker, error)
 	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 }
 
--- a/internal/factory/forge/forgetest/subissues_test.go
+++ b/internal/factory/forge/forgetest/subissues_test.go
@@ -16,6 +16,7 @@ func TestFakeSubIssuesAndLinkedPRs(t *testing.T) {
 	f := NewFake()
 	f.SetSubIssues(412, forge.SubIssue{Repository: "acme/platform", Number: 413, State: "open"})
 	f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "merged"})
+	f.SetBlockers("I_413", forge.Blocker{Repository: "acme/web", Number: 7, State: "open"})
 
 	subs, err := f.SubIssues(ctx, 412)
 	if err != nil || len(subs) != 1 || subs[0].Number != 413 {
@@ -28,13 +29,18 @@ func TestFakeSubIssuesAndLinkedPRs(t *testing.T) {
 	if err != nil || len(prs) != 1 || prs[0].State != "merged" {
 		t.Fatalf("LinkedPullRequests = %+v, %v", prs, err)
 	}
-	if want := []string{"sub-issues 412", "sub-issues 999", "linked-prs 413"}; !slices.Equal(f.Calls(), want) {
+	by, err := f.Blockers(ctx, []string{"I_413", "I_414"})
+	if err != nil || len(by) != 1 || by["I_413"][0].Number != 7 {
+		t.Fatalf("Blockers = %+v, %v", by, err)
+	}
+	if want := []string{"sub-issues 412", "sub-issues 999", "linked-prs 413", "blockers I_413 I_414"}; !slices.Equal(f.Calls(), want) {
 		t.Fatalf("Calls = %q, want %q", f.Calls(), want)
 	}
 
 	down := errors.New("github is down")
 	f.FailSubIssueLists(down)
 	f.FailLinkedPRs(down)
+	f.FailBlockers(down)
 	f.FailLabeled(down)
 	if _, err := f.SubIssues(ctx, 412); !errors.Is(err, down) {
 		t.Fatalf("SubIssues err = %v", err)
@@ -42,6 +48,9 @@ func TestFakeSubIssuesAndLinkedPRs(t *testing.T) {
 	if _, err := f.LinkedPullRequests(ctx, 413); !errors.Is(err, down) {
 		t.Fatalf("LinkedPullRequests err = %v", err)
 	}
+	if _, err := f.Blockers(ctx, []string{"I_413"}); !errors.Is(err, down) {
+		t.Fatalf("Blockers err = %v", err)
+	}
 	if _, err := f.Labeled(ctx, "maku/project"); !errors.Is(err, down) {
 		t.Fatalf("Labeled err = %v", err)
 	}
--- a/internal/factory/forge/subissues_test.go
+++ b/internal/factory/forge/subissues_test.go
@@ -16,9 +16,10 @@ import (
 const subIssuesPage = `[
  {"number": 413, "title": "Add the claim", "html_url": "https://github.com/owner/repo/issues/413", "state": "open",
   "repository_url": "https://api.github.com/repos/owner/repo", "updated_at": "2026-12-01T10:00:00Z",
-  "labels": [{"name": "maku/project"}], "sub_issues_summary": {"total": 2, "completed": 1, "percent_completed": 50}},
+  "labels": [{"name": "maku/project"}], "sub_issues_summary": {"total": 2, "completed": 1, "percent_completed": 50},
+  "node_id": "I_413", "issue_dependencies_summary": {"blocked_by": 1, "blocking": 0, "total_blocked_by": 3, "total_blocking": 0}},
  {"number": 7, "title": "Tenant login", "html_url": "https://github.com/owner/web/issues/7", "state": "closed", "state_reason": "COMPLETED",
-  "repository_url": "https://api.github.com/repos/owner/web", "updated_at": "2026-12-02T10:00:00Z"},
+  "repository_url": "https://api.github.com/repos/owner/web", "updated_at": "2026-12-02T10:00:00Z", "closed_at": "2026-12-02T09:00:00Z"},
  {"number": 9, "title": "A pull request", "state": "open", "pull_request": {"url": "https://api.github.com/repos/owner/repo/pulls/9"}},
  {"number": 10, "title": "No repository_url", "state": "open", "sub_issues_summary": {"total": 0}}
 ]`
@@ -47,9 +48,9 @@ func TestSubIssuesListsOnceThenRevalidates(t *testing.T) {
 
 	want := []SubIssue{
 		{Repository: "owner/repo", Number: 413, Title: "Add the claim", URL: "https://github.com/owner/repo/issues/413", State: "open",
-			Labels: []string{"maku/project"}, Children: 2, UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
+			Labels: []string{"maku/project"}, Children: 2, UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), NodeID: "I_413", Blockers: 3},
 		{Repository: "owner/web", Number: 7, Title: "Tenant login", URL: "https://github.com/owner/web/issues/7", State: "closed",
-			StateReason: "completed", Children: -1, UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
+			StateReason: "completed", Children: -1, UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), ClosedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)},
 		{Repository: "owner/repo", Number: 10, Title: "No repository_url", State: "open", Children: 0},
 	}
 	for pass := 1; pass <= 2; pass++ {
@@ -58,7 +59,7 @@ func TestSubIssuesListsOnceThenRevalidates(t *testing.T) {
 			t.Fatalf("pass %d: %v", pass, err)
 		}
 		for i := range got {
-			got[i].UpdatedAt = got[i].UpdatedAt.UTC()
+			got[i].UpdatedAt, got[i].ClosedAt = got[i].UpdatedAt.UTC(), got[i].ClosedAt.UTC()
 		}
 		if !reflect.DeepEqual(got, want) {
 			t.Fatalf("pass %d:\n got %+v\nwant %+v", pass, got, want)
@@ -160,6 +161,47 @@ func TestLinkedPullRequests(t *testing.T) {
 	}
 }
 
+// One read answers for many issues, at any depth of a tree: what their "blocked by" links name, in the links'
+// order, and what became of each. An issue that nothing blocks is left out.
+func TestBlockers(t *testing.T) {
+	var body string
+	by := func(repo string, number int, state string, reason, closedAt any) map[string]any {
+		return map[string]any{"number": number, "state": state, "stateReason": reason, "closedAt": closedAt, "repository": map[string]any{"nameWithOwner": repo}}
+	}
+	mux := http.NewServeMux()
+	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
+		b, _ := io.ReadAll(r.Body)
+		body = string(b)
+		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"nodes": []any{
+			map[string]any{"id": "I_7", "blockedBy": map[string]any{"nodes": []any{
+				by("owner/repo", 413, "OPEN", nil, nil), by("owner/web", 12, "CLOSED", "NOT_PLANNED", "2026-12-02T10:00:00Z"),
+			}}},
+			map[string]any{"id": "I_8", "blockedBy": map[string]any{"nodes": []any{}}},
+		}}})
+	})
+	g := connectToMux(t, mux)
+	got, err := g.Blockers(t.Context(), []string{"I_7", "I_8"})
+	if err != nil {
+		t.Fatal(err)
+	}
+	want := map[string][]Blocker{"I_7": {
+		{Repository: "owner/repo", Number: 413, State: "open"},
+		{Repository: "owner/web", Number: 12, State: "closed", StateReason: "not_planned", ClosedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
+	}}
+	if !reflect.DeepEqual(got, want) {
+		t.Fatalf("got %+v\nwant %+v", got, want)
+	}
+	for _, part := range []string{"$ids:[ID!]!", "nodes(ids: $ids)", "... on Issue", "blockedBy(first: 50)", `"ids":["I_7","I_8"]`} {
+		if !strings.Contains(body, part) {
+			t.Errorf("the query lacks %q: %s", part, body)
+		}
+	}
+	body = ""
+	if got, err := g.Blockers(t.Context(), nil); err != nil || got != nil || body != "" {
+		t.Errorf("no issue asks GitHub nothing: %v, %v, %q", got, err, body)
+	}
+}
+
 // A moved issue answers with another number once GitHub's 301 is followed, and a pull request has no
 // state_reason: its merge says how it ended.
 func TestIssueStateOfAMovedIssueAndOfAPullRequest(t *testing.T) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge ./internal/factory/forge/forgetest -run 'TestSubIssue|TestBlockers|TestFakeSubIssues' -count=1
```

Expected: both builds fail, with `g.Blockers undefined (type *GitHub has no field or method Blockers)` and `undefined: forge.Blocker`.

- [ ] **Step 3: Write the query, and the fake**

A blocker in a repository that the App's token cannot read is missing from the list. Only `SubIssue.Blockers`, GitHub's count, tells.

````diff
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -38,6 +38,8 @@ type Fake struct {
 	labeledErr      error
 	subIssues       map[int][]forge.SubIssue
 	subListErr      error
+	blockers        map[string][]forge.Blocker
+	blockersErr     error
 	linked          map[int][]forge.LinkedPR
 	linkedErr       error
 	events          map[int][]forge.LabelEvent
--- a/internal/factory/forge/forgetest/subissues.go
+++ b/internal/factory/forge/forgetest/subissues.go
@@ -6,6 +6,7 @@ import (
 	"context"
 	"fmt"
 	"slices"
+	"strings"
 
 	"github.com/Smana/maku/internal/factory/forge"
 )
@@ -39,6 +40,41 @@ func (f *Fake) FailSubIssueLists(err error) {
 	f.subListErr = err
 }
 
+// SetBlockers sets what Blockers returns for the issue whose node id is id.
+func (f *Fake) SetBlockers(id string, by ...forge.Blocker) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	if f.blockers == nil {
+		f.blockers = map[string][]forge.Blocker{}
+	}
+	f.blockers[id] = slices.Clone(by)
+}
+
+// Blockers implements the forge's Blockers, recorded in Calls as "blockers <id> <id>...": what
+// SetBlockers stored for each id, or FailBlockers' error.
+func (f *Fake) Blockers(_ context.Context, ids []string) (map[string][]forge.Blocker, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.calls = append(f.calls, "blockers "+strings.Join(ids, " "))
+	if f.blockersErr != nil {
+		return nil, f.blockersErr
+	}
+	out := map[string][]forge.Blocker{}
+	for _, id := range ids {
+		if by := f.blockers[id]; len(by) > 0 {
+			out[id] = slices.Clone(by)
+		}
+	}
+	return out, nil
+}
+
+// FailBlockers makes every Blockers fail with err; nil heals it.
+func (f *Fake) FailBlockers(err error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.blockersErr = err
+}
+
 // SetLinkedPRs sets the pull requests LinkedPullRequests returns for issue n.
 func (f *Fake) SetLinkedPRs(n int, prs ...forge.LinkedPR) {
 	f.mu.Lock()
--- a/internal/factory/forge/subissues.go
+++ b/internal/factory/forge/subissues.go
@@ -28,6 +28,22 @@ type SubIssue struct {
 	Children int
 	// UpdatedAt is GitHub's updated_at: the caller's cue that the issue changed.
 	UpdatedAt time.Time
+	// ClosedAt is when it closed, zero while it is open.
+	ClosedAt time.Time
+	// NodeID is GitHub's id for it, what Blockers asks with.
+	NodeID string
+	// Blockers is how many issues block it as GitHub counts them: closed ones too, and those it does not
+	// list to this factory.
+	Blockers int
+}
+
+// Blocker is an issue that another one's "blocked by" link names.
+type Blocker struct {
+	Repository  string // owner/name
+	Number      int
+	State       string    // open | closed
+	StateReason string    // as SubIssue's
+	ClosedAt    time.Time // zero while it is open
 }
 
 // LinkedPR is a pull request GitHub links to an issue as closing it.
@@ -70,6 +86,9 @@ func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error)
 			StateReason: strings.ToLower(i.GetStateReason()),
 			Children:    -1,
 			UpdatedAt:   i.GetUpdatedAt().Time,
+			ClosedAt:    i.GetClosedAt().Time,
+			NodeID:      i.GetNodeID(),
+			Blockers:    i.IssueDependenciesSummary.GetTotalBlockedBy(),
 		}
 		if i.SubIssuesSummary != nil {
 			s.Children = i.SubIssuesSummary.GetTotal()
@@ -82,6 +101,53 @@ func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error)
 	return out, nil
 }
 
+// Blockers are the issues that block each of ids (SubIssue.NodeID, 100 at most), by that id and in the links'
+// order: one point of GitHub's hourly GraphQL allowance, however many there are. One this factory may not
+// read is left out, and only SubIssue.Blockers tells.
+func (g *GitHub) Blockers(ctx context.Context, ids []string) (map[string][]Blocker, error) {
+	if len(ids) == 0 {
+		return nil, nil
+	}
+	var q struct {
+		Nodes []struct {
+			Issue struct {
+				ID        string `graphql:"id"`
+				BlockedBy struct {
+					Nodes []struct {
+						Number      int
+						State       string
+						StateReason string `graphql:"stateReason"`
+						ClosedAt    *githubv4.DateTime
+						Repository  struct {
+							NameWithOwner string `graphql:"nameWithOwner"`
+						}
+					}
+				} `graphql:"blockedBy(first: 50)"`
+			} `graphql:"... on Issue"`
+		} `graphql:"nodes(ids: $ids)"`
+	}
+	nodes := make([]githubv4.ID, 0, len(ids))
+	for _, id := range ids {
+		nodes = append(nodes, id)
+	}
+	err := g.v4.Query(ctx, &q, map[string]any{"ids": nodes})
+	g.mark(err)
+	if err != nil {
+		return nil, wrap("read what blocks the issues", err)
+	}
+	out := map[string][]Blocker{}
+	for _, n := range q.Nodes {
+		for _, by := range n.Issue.BlockedBy.Nodes {
+			b := Blocker{Repository: by.Repository.NameWithOwner, Number: by.Number, State: strings.ToLower(by.State), StateReason: strings.ToLower(by.StateReason)}
+			if by.ClosedAt != nil {
+				b.ClosedAt = by.ClosedAt.Time
+			}
+			out[n.Issue.ID] = append(out[n.Issue.ID], b)
+		}
+	}
+	return out, nil
+}
+
 // repositoryOf is the owner/name at the end of a REST repository_url
 // (https://api.github.com/repos/<owner>/<name>), or fallback when the URL is not one.
 func repositoryOf(repositoryURL, fallback string) string {
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/forge ./internal/factory/forge/forgetest -run 'TestSubIssue|TestBlockers|TestFakeSubIssues' -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): read what blocks an issue"
```

## Task 2: Keep what blocks each issue of a project

The reconciler already decides what became of an issue that a task waits for. That rule moves to `api/factory/v1alpha1`, so a project and a waiting task can never disagree.

**Files:**
- Create: `api/factory/v1alpha1/work.go`, `internal/factory/project/blockers.go`
- Modify: `api/factory/v1alpha1/project_types.go`, `internal/factory/reconciler/depends.go`, `internal/factory/reconciler/split.go`, `internal/factory/project/tree.go`, `internal/factory/project/join.go`, `internal/factory/project/poller.go`, `internal/factory/project/doc.go`, `AGENTS.md`, `website/content/docs/reference/components.md`, `website/content/docs/reference/project-crd.md`
- Generated: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_projects.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_projects.yaml`
- Test: `api/factory/v1alpha1/work_test.go` (new), `api/factory/v1alpha1/project_crd_test.go`, `internal/factory/project/blockers_test.go` (new), `internal/factory/project/tree_test.go`, `internal/factory/project/join_test.go`, `internal/factory/reconciler/depends_test.go`

**Interfaces:**
- Consumes: task 1's `SubIssue.{ClosedAt,NodeID,Blockers}`, `Blocker` and `Blockers`
- Produces, in `v1alpha1`:
  - `WorkDone = "done"`, `WorkDropped = "dropped"`, `WorkReverted = "reverted"`; an empty word means still to do
  - `WorkOf(merged, reverted, begun time.Time, closed bool, closedAt time.Time, reason string) string`, `begun` being when the last of its tasks without a merge began
  - `MergedAt(t *Task, now time.Time) time.Time`, `RevertedAt(t *Task, now time.Time) time.Time`
  - `ProjectMember` gains `Work string`, `BlockedBy []ProjectBlocker` (50 at most) and `HiddenBlockers int32`
  - `type ProjectBlocker struct{ Repository string; Issue int32; Work string }`, and `ProjectTask.Waiting bool`
- Produces, in `internal/factory/project`: the interface `Forge` gains `Blockers`; `(p *Poller) blockers(ctx context.Context, t tree) (map[string][]forge.Blocker, error)`; `settle(t tree, by map[string][]forge.Blocker, ps *pass)`; `(ps *pass) work(k key, st, reason string, closedAt time.Time) string`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/api/factory/v1alpha1/project_crd_test.go
+++ b/api/factory/v1alpha1/project_crd_test.go
@@ -47,8 +47,8 @@ func TestProjectCRDCarriesTheDesignRules(t *testing.T) {
 	}
 }
 
-// etcd stores the object: every string has a maxLength and every list a maxItems, and the three
-// lists carry the design's bounds.
+// etcd stores the object: every string has a maxLength and every list a maxItems, and the lists carry
+// the design's bounds.
 func TestProjectCRDBoundsEveryStringAndList(t *testing.T) {
 	_, crd := readCRD(t, "projects")
 	v := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
@@ -59,8 +59,9 @@ func TestProjectCRDBoundsEveryStringAndList(t *testing.T) {
 	member := members.Items.Schema.Properties
 	for name, got := range map[string]*int64{
 		"members": members.MaxItems, "members[].tasks": member["tasks"].MaxItems, "members[].pullRequests": member["pullRequests"].MaxItems,
+		"members[].blockedBy": member["blockedBy"].MaxItems,
 	} {
-		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5}[name]
+		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5, "members[].blockedBy": 50}[name]
 		if got == nil || *got != want {
 			t.Errorf("status.%s maxItems = %v, want %d", name, got, want)
 		}
@@ -104,6 +105,25 @@ func TestProjectAdmission(t *testing.T) {
 			t.Fatalf("got %v, want the spec refused", err)
 		}
 	})
+	t.Run("what became of an issue is one of three words, or nothing", func(t *testing.T) {
+		for _, tc := range []struct {
+			work string
+			ok   bool
+		}{{"", true}, {WorkDone, true}, {WorkDropped, true}, {WorkReverted, true}, {"open", false}} {
+			blocker := map[string]any{"repository": "acme/web", "issue": int64(7)}
+			row := map[string]any{"repository": "acme/platform", "issue": int64(413), "state": "open", "blockedBy": []any{blocker}}
+			if tc.work != "" {
+				row["work"], blocker["work"] = tc.work, tc.work
+			}
+			u := get()
+			if err := unstructured.SetNestedSlice(u.Object, []any{row}, "status", "members"); err != nil {
+				t.Fatal(err)
+			}
+			if err := a.c.Status().Update(ctx, u); (err == nil) != tc.ok {
+				t.Errorf("work %q: %v, want it stored: %v", tc.work, err, tc.ok)
+			}
+		}
+	})
 	t.Run("the status keeps at most 100 members", func(t *testing.T) {
 		row := func(n int) any {
 			return map[string]any{"repository": "acme/platform", "issue": int64(n), "state": "open"}
new file mode 100644
--- /dev/null
+++ b/api/factory/v1alpha1/work_test.go
@@ -0,0 +1,83 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package v1alpha1
+
+import (
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+)
+
+// When a task's change merged, and when Maku took it back, as the Task alone tells it.
+func TestMergedAtAndRevertedAt(t *testing.T) {
+	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
+	merged, since := now.Add(-3*time.Hour), now.Add(-time.Hour)
+	at := func(ts time.Time) *metav1.Time { return &metav1.Time{Time: ts} }
+	none := time.Time{}
+	for name, tc := range map[string]struct {
+		status           TaskStatus
+		merged, reverted time.Time
+	}{
+		"at work, with an open pull request": {TaskStatus{Phase: PhaseReviewing, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, none, none},
+		"its pull request says when":         {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, none},
+		"verifying what merged":              {TaskStatus{Phase: PhaseVerifying, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, since, none},
+		"done with a pull request":           {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, since, none},
+		"done with no time recorded":         {TaskStatus{Phase: PhaseDone, PullRequest: &PullRequestRef{Number: 9}}, now, none},
+		"every part of a split task merged":  {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), Reason: ReasonChildrenMerged}, since, none},
+		"done with no change":                {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), Reason: "answered"}, none, none},
+		"closed":                             {TaskStatus{Phase: PhaseClosed, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, none, none},
+		"reverted by Maku":                   {TaskStatus{Phase: PhaseReverted, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, since},
+		"its revert was closed, so the change stays": {TaskStatus{Phase: PhaseReverted, PhaseSince: at(since), Narrated: []string{"merged", NarratedRevertClosed},
+			PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, none},
+	} {
+		t.Run(name, func(t *testing.T) {
+			task := &Task{Status: tc.status}
+			if got := MergedAt(task, now); !got.Equal(tc.merged) {
+				t.Errorf("merged %v, want %v", got, tc.merged)
+			}
+			if got := RevertedAt(task, now); !got.Equal(tc.reverted) {
+				t.Errorf("reverted %v, want %v", got, tc.reverted)
+			}
+		})
+	}
+}
+
+// What became of an issue: a merge after the last revert, unless it is open again with a task begun since, else how it was
+// closed since that revert.
+func TestWorkOf(t *testing.T) {
+	first := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
+	second, third := first.Add(time.Hour), first.Add(2*time.Hour)
+	none := time.Time{}
+	for name, tc := range map[string]struct {
+		merged, reverted time.Time
+		begun            time.Time // its last task without a merge
+		closedAt         time.Time // zero: open
+		reason           string
+		want             string
+	}{
+		"open":                                {want: ""},
+		"reopened":                            {reason: "reopened", want: ""},
+		"merged, the issue still open":        {merged: first, want: WorkDone},
+		"merged, reopened and taken up again": {merged: second, begun: third, reason: "reopened", want: ""},
+		"merged since that task began":        {merged: third, begun: second, reason: "reopened", want: WorkDone},
+		"merged, a later task, closed again":  {merged: first, begun: second, closedAt: third, reason: "not_planned", want: WorkDone},
+		"closed as completed":                 {closedAt: first, reason: "completed", want: WorkDone},
+		"closed with no reason given":         {closedAt: first, want: WorkDone},
+		"closed as not planned":               {closedAt: first, reason: "not_planned", want: WorkDropped},
+		"closed as a duplicate":               {closedAt: first, reason: "duplicate", want: WorkDropped},
+		"merged, then closed as not planned":  {merged: first, closedAt: second, reason: "not_planned", want: WorkDone},
+		"reverted, still closed by its merge": {merged: first, reverted: second, closedAt: first, reason: "completed", want: WorkReverted},
+		"reverted and reopened":               {merged: first, reverted: second, reason: "reopened", want: WorkReverted},
+		"reverted, then merged again":         {merged: third, reverted: second, closedAt: first, reason: "completed", want: WorkDone},
+		"reverted, its new task at work":      {merged: first, reverted: second, begun: third, reason: "reopened", want: WorkReverted},
+		"reverted, closed as completed since": {merged: first, reverted: second, closedAt: third, reason: "completed", want: WorkDone},
+		"reverted, given up since":            {merged: first, reverted: second, closedAt: third, reason: "not_planned", want: WorkDropped},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := WorkOf(tc.merged, tc.reverted, tc.begun, tc.closedAt != none, tc.closedAt, tc.reason); got != tc.want {
+				t.Errorf("got %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/blockers_test.go
@@ -0,0 +1,198 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"cmp"
+	"errors"
+	"fmt"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+// told is what a pass stored of a member's place: "#7 to do, after acme/platform#413 done, 1 hidden".
+func told(m v1alpha1.ProjectMember) string {
+	out := fmt.Sprintf("#%d %s", m.Issue, cmp.Or(m.Work, "to do"))
+	for _, b := range m.BlockedBy {
+		out += fmt.Sprintf(", after %s#%d %s", b.Repository, b.Issue, cmp.Or(b.Work, "to do"))
+	}
+	if m.HiddenBlockers > 0 {
+		out += fmt.Sprintf(", %d hidden", m.HiddenBlockers)
+	}
+	return out
+}
+
+func toldAll(members []v1alpha1.ProjectMember) []string {
+	out := make([]string, 0, len(members))
+	for _, m := range members {
+		out = append(out, told(m))
+	}
+	return out
+}
+
+// ended is an issue closed at t0 for reason, as GitHub lists it.
+func ended(s forge.SubIssue, reason string) forge.SubIssue {
+	s.State, s.StateReason, s.ClosedAt = "closed", reason, t0
+	return s
+}
+
+// blockedSub is an issue that n others block, as GitHub counts them.
+func blockedSub(repo string, number, n int) forge.SubIssue {
+	s := sub(repo, number, 0)
+	s.Blockers = n
+	return s
+}
+
+// blocker is an issue a "blocked by" link names: open with no reason, else closed at t0 for it.
+func blocker(repo string, n int, reason string) forge.Blocker {
+	if reason == "" {
+		return forge.Blocker{Repository: repo, Number: n, State: "open"}
+	}
+	return forge.Blocker{Repository: repo, Number: n, State: "closed", StateReason: reason, ClosedAt: t0}
+}
+
+func since(age time.Duration) func(*v1alpha1.Task) {
+	return func(t *v1alpha1.Task) { at := metav1.NewTime(t0.Add(age)); t.Status.PhaseSince = &at }
+}
+
+func comesAfter(issues ...int32) func(*v1alpha1.Task) {
+	return func(t *v1alpha1.Task) { t.Spec.DependsOn = issues }
+}
+
+func TestSettle(t *testing.T) {
+	for name, tc := range map[string]struct {
+		subs  []forge.SubIssue
+		by    map[string][]forge.Blocker // by node id
+		tasks []v1alpha1.Task
+		want  []string
+	}{
+		"nothing blocks anything": {
+			subs: []forge.SubIssue{sub("acme/platform", 413, 0), ended(sub("acme/web", 7, 0), "completed")},
+			want: []string{"#413 to do", "#7 done"},
+		},
+		"a link to another member, whose data it takes": {
+			subs: []forge.SubIssue{ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/web", 7, 1)},
+			by:   map[string][]forge.Blocker{"acme/web#7": {blocker("Acme/Platform", 413, "")}}, // read a moment before it closed
+			want: []string{"#413 done", "#7 to do, after acme/platform#413 done"},
+		},
+		"a blocker outside the project, in a served repository": {
+			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 4)},
+			by: map[string][]forge.Blocker{"acme/platform#413": {
+				blocker("acme/web", 90, ""), blocker("acme/web", 91, "completed"), blocker("acme/web", 92, "not_planned"), blocker("acme/web", 93, ""),
+			}},
+			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/web", 93, 0, phase(v1alpha1.PhaseVerifying), pull(431))},
+			want:  []string{"#413 to do, after acme/web#90 to do, after acme/web#91 done, after acme/web#92 dropped, after acme/web#93 done"},
+		},
+		"one in a repository this factory does not serve is named nowhere, and holds unless it was completed": {
+			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 3)},
+			by: map[string][]forge.Blocker{"acme/platform#413": {
+				blocker("acme/secret", 1, ""), blocker("acme/secret", 2, "completed"), blocker("acme/secret", 3, "not_planned"),
+			}},
+			want: []string{"#413 to do, 2 hidden"},
+		},
+		"GitHub counts more than it lists": {
+			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 3), blockedSub("acme/platform", 414, 1)},
+			by:   map[string][]forge.Blocker{"acme/platform#413": {blocker("acme/web", 7, "completed")}},
+			want: []string{"#413 to do, after acme/web#7 done, 2 hidden", "#414 to do, 1 hidden"},
+		},
+		"GitHub lists more than it counted: a link made between the two answers": {
+			subs: []forge.SubIssue{blockedSub("acme/platform", 413, 1)},
+			by:   map[string][]forge.Blocker{"acme/platform#413": {blocker("acme/web", 7, "completed"), blocker("acme/secret", 1, "")}},
+			want: []string{"#413 to do, after acme/web#7 done, 1 hidden"},
+		},
+		"the order a handoff wrote, once with GitHub's": {
+			subs: []forge.SubIssue{sub("acme/platform", 413, 0), sub("acme/platform", 414, 0), blockedSub("acme/platform", 415, 1)},
+			by:   map[string][]forge.Blocker{"acme/platform#415": {blocker("acme/platform", 414, "")}},
+			tasks: []v1alpha1.Task{
+				task("aaaaaaa2", "acme/platform", 414, 0, comesAfter(413, 999)), // #999 is not in the project
+				task("aaaaaaa3", "acme/platform", 415, 0, comesAfter(414, 413)),
+			},
+			want: []string{"#413 to do", "#414 to do, after acme/platform#413 to do", "#415 to do, after acme/platform#414 to do, after acme/platform#413 to do"},
+		},
+		"a change that Maku reverted, its issue still closed": {
+			subs:  []forge.SubIssue{ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/platform", 414, 1)},
+			by:    map[string][]forge.Blocker{"acme/platform#414": {blocker("acme/platform", 413, "completed")}},
+			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseReverted), pull(431), since(time.Hour))},
+			want:  []string{"#413 reverted", "#414 to do, after acme/platform#413 reverted"},
+		},
+		"merged, then reopened with a task of its own again": {
+			subs: []forge.SubIssue{sub("acme/platform", 413, 0), blockedSub("acme/platform", 414, 1)},
+			by:   map[string][]forge.Blocker{"acme/platform#414": {blocker("acme/platform", 413, "")}},
+			tasks: []v1alpha1.Task{
+				task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), pull(431), since(time.Second)),
+				task("aaaaaaa3", "acme/platform", 413, 5),
+			},
+			want: []string{"#413 to do", "#414 to do, after acme/platform#413 to do"},
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := newForest()
+			f.add("acme/platform", 412, tc.subs...)
+			got, err := f.walker("acme/platform", "acme/web").walk(t.Context(), "acme/platform", 412)
+			if err != nil {
+				t.Fatal(err)
+			}
+			settle(got, tc.by, &pass{now: t0, live: byIssue(tc.tasks), served: map[string]string{"acme/platform": "acme/platform", "acme/web": "acme/web"}})
+			if told := toldAll(got.members); !slices.Equal(told, tc.want) {
+				t.Errorf("got  %s\nwant %s", strings.Join(told, "; "), strings.Join(tc.want, "; "))
+			}
+		})
+	}
+}
+
+// blockerReads are the reads of what blocks the members, one for each repository that has a blocked one.
+func blockerReads(r *rig) []string {
+	var out []string
+	for _, repo := range []string{"acme/platform", "acme/web"} {
+		for _, c := range r.gh[repo].Calls() {
+			if strings.HasPrefix(c, "blockers ") {
+				out = append(out, repo+": "+c)
+			}
+		}
+	}
+	return out
+}
+
+func TestPollKeepsWhatBlocksAMember(t *testing.T) {
+	r := sso(t)
+	r.poll()
+	if got := blockerReads(r); len(got) != 0 {
+		t.Fatalf("a project with no link costs no read: %q", got)
+	}
+
+	platform, web := r.gh["acme/platform"], r.gh["acme/web"]
+	platform.SetSubIssues(412, sub("acme/platform", 413, 0), blockedSub("acme/web", 7, 1), blockedSub("acme/platform", 414, 2), blockedSub("acme/platform", 415, 1))
+	web.SetBlockers("acme/web#7", blocker("acme/platform", 413, ""))
+	platform.SetBlockers("acme/platform#414", blocker("acme/platform", 413, ""), blocker("acme/web", 7, ""))
+	r.after(time.Minute)
+	members := func() string { return strings.Join(toldAll(r.must("acme/platform", 412).Status.Members), "; ") }
+	want := "#413 to do; #7 to do, after acme/platform#413 to do; #414 to do, after acme/platform#413 to do, after acme/web#7 to do; #415 to do, 1 hidden"
+	if members() != want {
+		t.Fatalf("got  %s\nwant %s", members(), want)
+	}
+	if got, want := blockerReads(r), []string{"acme/platform: blockers acme/platform#414 acme/platform#415", "acme/web: blockers acme/web#7"}; !slices.Equal(got, want) {
+		t.Fatalf("one read for each repository with a blocked member: %q, want %q", got, want)
+	}
+
+	written := r.must("acme/platform", 412).ResourceVersion
+	platform.SetSubIssues(412, ended(sub("acme/platform", 413, 0), "completed"), blockedSub("acme/web", 7, 1), blockedSub("acme/platform", 414, 2), blockedSub("acme/platform", 415, 1))
+	r.after(time.Second)
+	if got := r.must("acme/platform", 412); got.ResourceVersion == written || !strings.HasPrefix(members(), "#413 done; #7 to do, after acme/platform#413 done; ") {
+		t.Fatalf("a blocker that is done is written at once: %s", members())
+	}
+
+	platform.FailBlockers(errors.New("boom"))
+	last := members()
+	platform.SetSubIssues(412, blockedSub("acme/platform", 414, 2))
+	r.after(time.Minute)
+	if c := r.synced(r.must("acme/platform", 412)); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable || members() != last {
+		t.Fatalf("a failed read keeps the last mirror: %+v, %s", c, members())
+	}
+}
--- a/internal/factory/project/join_test.go
+++ b/internal/factory/project/join_test.go
@@ -39,6 +39,10 @@ func pull(n int) func(*v1alpha1.Task) {
 	}
 }
 
+func waits(issue int32) func(*v1alpha1.Task) {
+	return func(t *v1alpha1.Task) { t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: issue, Why: v1alpha1.WaitOpen} }
+}
+
 // review is a review task of repo's pull request pr.
 func review(name, repo string, pr, age int) v1alpha1.Task {
 	return task(name, repo, 0, age, func(t *v1alpha1.Task) {
@@ -65,6 +69,13 @@ func TestJoinTasks(t *testing.T) {
 			},
 			want: []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 50}, {Name: "aaaaaaa4"}, {Name: "aaaaaaa2", CostMicroUSD: 100, Ended: true}},
 		},
+		"a task that waits for another issue has not started": {
+			tasks: []v1alpha1.Task{
+				task("aaaaaaa2", "acme/platform", 413, 5, phase(v1alpha1.PhaseTriaged), waits(412)),
+				task("aaaaaaa3", "acme/platform", 413, 0, phase(v1alpha1.PhaseNoOp), waits(412)), // it ended waiting
+			},
+			want: []v1alpha1.ProjectTask{{Name: "aaaaaaa2", Waiting: true}, {Name: "aaaaaaa3", Ended: true}},
+		},
 		"a fix task carries its issue, so it counts under it": {
 			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone)), task("fixfixf2", "acme/platform", 413, 9)},
 			want:  []v1alpha1.ProjectTask{{Name: "fixfixf2"}, {Name: "aaaaaaa2", Ended: true}},
--- a/internal/factory/project/tree_test.go
+++ b/internal/factory/project/tree_test.go
@@ -51,7 +51,7 @@ func (f *forest) walker(served ...string) walker {
 
 func sub(repo string, n, children int, labels ...string) forge.SubIssue {
 	return forge.SubIssue{Repository: repo, Number: n, Title: fmt.Sprintf("issue %d", n), State: "open",
-		URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), Children: children, Labels: labels}
+		URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), Children: children, Labels: labels, NodeID: fmt.Sprintf("%s#%d", repo, n)}
 }
 
 func issues(members []v1alpha1.ProjectMember) []string {
@@ -186,8 +186,8 @@ func TestWalkBoundsGitHubsText(t *testing.T) {
 	if m.URL != "" || m.State != "closed" || len(m.StateReason) != maxStateReason {
 		t.Errorf("member = %+v", m)
 	}
-	if !got.updated[keyOf("acme/platform", 413)].Equal(time.Unix(1700000000, 0)) {
-		t.Errorf("updated = %v", got.updated)
+	if !got.subs[keyOf("acme/platform", 413)].UpdatedAt.Equal(time.Unix(1700000000, 0)) {
+		t.Errorf("subs = %v", got.subs)
 	}
 }
 
--- a/internal/factory/reconciler/depends_test.go
+++ b/internal/factory/reconciler/depends_test.go
@@ -54,6 +54,16 @@ func depended(t *testing.T, g *rig, phase string, at time.Time, mergedAt *time.T
 	}
 }
 
+// triedAgain is a second task on #12, begun at at, whose pull request did not merge.
+func triedAgain(t *testing.T, g *rig, at time.Time) {
+	t.Helper()
+	again := issueTask("dep33333", 12, "# Base change, again\n\n## Acceptance check\n- tests pass")
+	again.CreationTimestamp = metav1.NewTime(at)
+	if err := g.c.Create(t.Context(), again); err != nil {
+		t.Fatal(err)
+	}
+}
+
 // What became of #12 decides what the task that waits for it does. A revert is read first: Maku's own
 // leaves the issue closed as completed.
 func TestWhatBecameOfADependency(t *testing.T) {
@@ -80,6 +90,10 @@ func TestWhatBecameOfADependency(t *testing.T) {
 		"deleted":                        {func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, v1alpha1.WaitMissing},
 		"moved to another repository":    {func(_ *testing.T, g *rig) { g.f.MoveIssue(12) }, v1alpha1.WaitMissing},
 		"its task's pull request merged": {func(t *testing.T, g *rig) { depended(t, g, v1alpha1.PhaseDone, merged, &merged) }, ""},
+		"merged, then reopened with another task": {func(t *testing.T, g *rig) {
+			depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+			triedAgain(t, g, since)
+		}, v1alpha1.WaitOpen},
 		"merged by a person after its task ended": {func(t *testing.T, g *rig) {
 			depended(t, g, v1alpha1.PhaseClosed, merged, nil)
 			g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: merged})
@@ -308,6 +322,22 @@ func TestATaskThatStartsSaysWhoDidTheWork(t *testing.T) {
 	}
 }
 
+// Its merge did the work when what began since was dropped: nobody closed it as completed.
+func TestAMergeDidTheWorkWhenTheNextTryIsDropped(t *testing.T) {
+	g, merged := dependentRig(t), now.Add(-3*time.Hour)
+	depended(t, g, v1alpha1.PhaseDone, merged, &merged)
+	triedAgain(t, g, now.Add(-2*time.Hour))
+	g.f.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "NOT_PLANNED", ClosedAt: now.Add(-time.Hour)})
+	if got := g.reconcile(t, "chld2222", 4); got.Status.Phase != v1alpha1.PhaseImplementing {
+		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
+	}
+	for _, said := range g.log.states {
+		if strings.Contains(said, "closed as completed") {
+			t.Fatalf("its room says %q", said)
+		}
+	}
+}
+
 // Each look at a dependency a person reverted searches GitHub for reverts, so it comes every five minutes.
 func TestARevertedDependencyIsReadSlowly(t *testing.T) {
 	g := dependentRig(t)
````

- [ ] **Step 2: See them fail**

```bash
go test ./api/factory/v1alpha1 ./internal/factory/project ./internal/factory/reconciler -run 'TestMergedAt|TestWorkOf|TestProject|TestSettle|TestPoll|TestJoin|TestWalk|TestWhatBecameOfADependency' -count=1
```

Expected: the first two builds fail, with `undefined: MergedAt` and `undefined: settle`. In the third package, `merged, then reopened with another task` starts at once, and the test wants it to wait for #12.

- [ ] **Step 3: One rule for what became of an issue**

It changes one thing for a waiting task. A merge settled the question for good, also when somebody reopened the issue and a new task worked on it. Now that issue is to do until its new task merges. A task of its own that merged never counts as a new one. When the new task is given up and the issue closes as not planned, the first merge is still what did the work.

````diff
--- a/api/factory/v1alpha1/project_types.go
+++ b/api/factory/v1alpha1/project_types.go
@@ -115,10 +115,26 @@ type ProjectMember struct {
 	URL string `json:"url,omitempty"`
 	// +kubebuilder:validation:Enum=open;closed
 	State string `json:"state"`
-	// StateReason is GitHub's state_reason: completed, not_planned, reopened or empty.
+	// StateReason is GitHub's state_reason: completed, not_planned, duplicate, reopened or empty.
 	// +kubebuilder:validation:MaxLength=32
 	// +optional
 	StateReason string `json:"stateReason,omitempty"`
+	// Work is what became of the issue: done once its change merged or it was closed as completed, dropped
+	// once it was closed as not planned or as a duplicate, reverted once its change was taken back. Empty
+	// while it is still to do, and again once it is reopened and gets a new task.
+	// +kubebuilder:validation:Enum=done;dropped;reverted
+	// +optional
+	Work string `json:"work,omitempty"`
+	// BlockedBy are the issues this one comes after, in repositories this factory serves: GitHub's
+	// "blocked by" links, then those its task waits for. The project's steps come from them.
+	// +kubebuilder:validation:MaxItems=50
+	// +optional
+	BlockedBy []ProjectBlocker `json:"blockedBy,omitempty"`
+	// HiddenBlockers counts the issues that block this one without being named here: GitHub does not show
+	// them to this factory, or this factory does not serve their repository and they are not completed.
+	// +kubebuilder:validation:Minimum=0
+	// +optional
+	HiddenBlockers int32 `json:"hiddenBlockers,omitempty"`
 	// Project is the id of the nested project when this member is itself an umbrella: it is one
 	// row here, and its own members are that project's.
 	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
@@ -134,6 +150,19 @@ type ProjectMember struct {
 	PullRequests []ProjectPullRequest `json:"pullRequests,omitempty"`
 }
 
+// ProjectBlocker is an issue that another one comes after.
+type ProjectBlocker struct {
+	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
+	// +kubebuilder:validation:MaxLength=140
+	Repository string `json:"repository"`
+	// +kubebuilder:validation:Minimum=1
+	Issue int32 `json:"issue"`
+	// Work is what became of it, as a member's: anything but done holds the other one back.
+	// +kubebuilder:validation:Enum=done;dropped;reverted
+	// +optional
+	Work string `json:"work,omitempty"`
+}
+
 // ProjectTask is one Task of a member, kept after the Task is gone.
 type ProjectTask struct {
 	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
@@ -146,6 +175,9 @@ type ProjectTask struct {
 	// Ended: the Task reached a terminal phase, or is gone.
 	// +optional
 	Ended bool `json:"ended,omitempty"`
+	// Waiting: the Task has not started, because an issue it depends on is not done.
+	// +optional
+	Waiting bool `json:"waiting,omitempty"`
 }
 
 // ProjectPullRequest is a pull request that carries a member.
new file mode 100644
--- /dev/null
+++ b/api/factory/v1alpha1/work.go
@@ -0,0 +1,73 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package v1alpha1
+
+import (
+	"slices"
+	"time"
+)
+
+// What became of the work on an issue, for whatever comes after it. Empty: it is still to do.
+const (
+	WorkDone     = "done"       // merged, or closed as completed, and not reverted since
+	WorkDropped  = WaitDropped  // closed as not planned, or as a duplicate
+	WorkReverted = WaitReverted // done, then its change was reverted
+)
+
+const (
+	// ReasonChildrenMerged ends a split task whose parts all merged.
+	ReasonChildrenMerged = "children_merged"
+	// NarratedRevertClosed is in status.narrated once a task's revert pull request was closed without
+	// merging: its change stays.
+	NarratedRevertClosed = "revert-end-closed"
+)
+
+// MergedAt is when t's change last merged, zero when t records no merge: its pull request's own time, else
+// since when t is in a phase that only follows one. now stands in for a time t does not record.
+func MergedAt(t *Task, now time.Time) time.Time {
+	ref := t.Status.PullRequest
+	switch p := t.Status.Phase; {
+	case ref != nil && ref.MergedAt != nil:
+		return ref.MergedAt.Time
+	case p == PhaseMerged, p == PhaseVerifying, p == PhaseDone && (ref != nil || t.Status.Reason == ReasonChildrenMerged):
+		return phaseSince(t, now)
+	}
+	return time.Time{}
+}
+
+// RevertedAt is when Maku took t's change back, zero when it did not.
+func RevertedAt(t *Task, now time.Time) time.Time {
+	if t.Status.Phase != PhaseReverted || slices.Contains(t.Status.Narrated, NarratedRevertClosed) {
+		return time.Time{}
+	}
+	return phaseSince(t, now)
+}
+
+func phaseSince(t *Task, now time.Time) time.Time {
+	if t.Status.PhaseSince == nil {
+		return now
+	}
+	return t.Status.PhaseSince.Time
+}
+
+// WorkOf is what became of an issue, from when a change of it last merged and was last reverted, when the last
+// of its tasks without a merge began (each zero for never), and how GitHub says it was closed. A merge no longer
+// counts once the issue is open again with such a task begun since. A revert leaves the issue closed as completed,
+// so a close counts only when it came after. A dependency's wait and a project's steps both read this rule.
+func WorkOf(merged, reverted, begun time.Time, closed bool, closedAt time.Time, reason string) string {
+	again := !closed && begun.After(merged)
+	closed = closed && (reverted.IsZero() || closedAt.After(reverted))
+	switch {
+	case merged.After(reverted) && again:
+		return ""
+	case merged.After(reverted):
+		return WorkDone
+	case closed && (reason == "not_planned" || reason == "duplicate"):
+		return WorkDropped
+	case closed:
+		return WorkDone
+	case !reverted.IsZero():
+		return WorkReverted
+	}
+	return ""
+}
--- a/internal/factory/reconciler/depends.go
+++ b/internal/factory/reconciler/depends.go
@@ -3,7 +3,6 @@
 package reconciler
 
 import (
-	"cmp"
 	"context"
 	"fmt"
 	"slices"
@@ -11,7 +10,6 @@ import (
 	"strings"
 	"time"
 
-	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
 	"sigs.k8s.io/controller-runtime/pkg/client"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
@@ -27,9 +25,6 @@ const (
 	ReasonDependencyDropped = "dependency_dropped"
 )
 
-// revertEndClosed marks a task whose revert pull request was closed without merging (revertWatch).
-const revertEndClosed = "revert-end-closed"
-
 // dependency is one issue a task's work comes after, as this pass read it.
 type dependency struct {
 	issue    int
@@ -37,6 +32,7 @@ type dependency struct {
 	done     time.Time // when its work was last done
 	merged   time.Time // when one of its pull requests last merged, zero for none known
 	reverted time.Time // when one of them was last reverted, zero for never
+	begun    time.Time // when the last of its tasks without a merge began, zero for none
 	pulls    []int     // its pull requests, as far as they are known
 	closed   string    // who closed it as completed, in words, when no merge Maku knows of did the work
 	open     bool      // its issue is open, as this pass read it
@@ -264,38 +260,35 @@ func (r *Reconciler) readDependencies(ctx context.Context, repository string, is
 	return deps, nil
 }
 
-// readTask adds to d what dt, a task on its issue, says: when its pull request merged and when Maku reverted it.
+// readTask adds to d what dt, a task on its issue, says: when its pull request merged, else when the task began,
+// and when Maku reverted it.
 func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *dependency) error {
-	ref, since := dt.Status.PullRequest, cmp.Or(dt.Status.PhaseSince, &metav1.Time{Time: r.Now()}).Time
-	if dt.Status.Phase == v1alpha1.PhaseReverted && !slices.Contains(dt.Status.Narrated, revertEndClosed) {
-		d.reverted = latest(d.reverted, since)
-	}
+	ref, merged := dt.Status.PullRequest, v1alpha1.MergedAt(dt, r.Now())
 	if ref != nil && ref.Number > 0 {
 		d.pulls = append(d.pulls, ref.Number)
-	}
-	switch {
-	case ref != nil && ref.MergedAt != nil:
-		d.merged = latest(d.merged, ref.MergedAt.Time)
-	case dt.Status.Phase == v1alpha1.PhaseMerged, dt.Status.Phase == v1alpha1.PhaseVerifying,
-		dt.Status.Phase == v1alpha1.PhaseDone && (ref != nil || dt.Status.Reason == ReasonChildrenMerged):
-		d.merged = latest(d.merged, since)
-	case ref != nil && ref.Number > 0: // a person may merge it after its task ended
-		pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
-		if err != nil {
-			return fmt.Errorf("read the pull request a task waits for: %w", err)
-		}
-		if pr.State == "MERGED" {
-			d.merged = latest(d.merged, pr.MergedAt)
+		if merged.IsZero() { // a person may merge it after its task ended
+			pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
+			if err != nil {
+				return fmt.Errorf("read the pull request a task waits for: %w", err)
+			}
+			if pr.State == "MERGED" {
+				merged = pr.MergedAt
+			}
 		}
 	}
+	if merged.IsZero() {
+		d.begun = latest(d.begun, dt.CreationTimestamp.Time)
+	}
+	d.merged, d.reverted = latest(d.merged, merged), latest(d.reverted, v1alpha1.RevertedAt(dt, r.Now()))
 	return nil
 }
 
 // settleDependency says from what d holds, and from its issue unless a merge already settles it, whether
-// its work is done. A revert comes first: Maku's own leaves the issue closed as completed.
+// its work is done. A revert comes first: Maku's own leaves the issue closed as completed. A merge with a
+// later task settles nothing by itself: the issue may be open again.
 func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
 	d.why, d.closed, d.open, d.done = "", "", false, d.merged
-	if d.merged.After(d.reverted) {
+	if d.merged.After(d.reverted) && !d.begun.After(d.merged) {
 		return nil
 	}
 	st, err := r.gh(ctx).IssueState(ctx, d.issue)
@@ -303,21 +296,19 @@ func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error
 		return fmt.Errorf("read the issue a task waits for: %w", err)
 	}
 	d.open = !st.Closed && !st.Gone && !st.Moved
-	closed := st.Closed && (d.reverted.IsZero() || st.ClosedAt.After(d.reverted))
-	switch {
+	switch work := v1alpha1.WorkOf(d.merged, d.reverted, d.begun, st.Closed, st.ClosedAt, st.Reason); {
 	case st.Gone, st.Moved:
 		d.why = v1alpha1.WaitMissing
-	case closed && (st.Reason == "not_planned" || st.Reason == "duplicate"):
-		d.why = v1alpha1.WaitDropped
-	case closed:
+	case work == v1alpha1.WorkDone && d.merged.After(d.reverted) && st.Reason != "completed": // what began since was dropped
+	case work == v1alpha1.WorkDone:
 		d.done, d.closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", d.issue)
 		if st.ClosedBy != "" {
 			d.closed += " by @" + st.ClosedBy
 		}
-	case !d.reverted.IsZero():
-		d.why = v1alpha1.WaitReverted
-	default:
+	case work == "":
 		d.why = v1alpha1.WaitOpen
+	default: // dropped or reverted: the wait has the same word
+		d.why = work
 	}
 	return nil
 }
--- a/internal/factory/reconciler/split.go
+++ b/internal/factory/reconciler/split.go
@@ -49,7 +49,7 @@ func (r *Reconciler) splitAtTriage(cfg *config.Config, t *v1alpha1.Task, row str
 // The split's reasons, label and verb (splitter design SL4, SL10, SL12; plan SR18).
 const (
 	ReasonSplitProposed  = "split_proposed"
-	ReasonChildrenMerged = "children_merged"
+	ReasonChildrenMerged = v1alpha1.ReasonChildrenMerged
 	ReasonChildDropped   = "child_dropped"
 	ReasonBudgetFamily   = "budget-family"
 	LabelSplitProposed   = "factory/split-proposed"
````

Then make the CRD, its copy in the chart, and the deepcopy:

```bash
task crd:gen
```

- [ ] **Step 4: Fill the blockers, each pass**

A failed read fails the pass, and the last mirror stays: a page that forgot a link would say that an issue is ready. A blocker in a repository the factory does not serve is counted and not named, until it is closed as completed.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/blockers.go
@@ -0,0 +1,112 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"context"
+	"maps"
+	"slices"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+// maxBlockers is how many blockers a member keeps, the Project CRD's bound and GitHub's page.
+const maxBlockers = 50
+
+// blockers reads what blocks t's members, by the member's node id. Each repository that has a blocked member
+// costs one point of its hourly GraphQL allowance a pass, and a project with no link costs nothing. A failed
+// read fails the pass, as in the walk: a page that forgot a link would say an issue is ready.
+func (p *Poller) blockers(ctx context.Context, t tree) (map[string][]forge.Blocker, error) {
+	ids := map[string][]string{}
+	for _, m := range t.members {
+		if s := t.subs[keyOf(m.Repository, int(m.Issue))]; s.Blockers > 0 {
+			ids[m.Repository] = append(ids[m.Repository], s.NodeID)
+		}
+	}
+	out := map[string][]forge.Blocker{}
+	for _, repo := range slices.Sorted(maps.Keys(ids)) {
+		f, ok := p.Forges(repo)
+		if !ok {
+			return nil, errNoForge
+		}
+		by, err := f.Blockers(ctx, ids[repo])
+		if err != nil {
+			return nil, err
+		}
+		maps.Copy(out, by)
+	}
+	return out, nil
+}
+
+// settle fills what became of each member of t and what it comes after: by, GitHub's links, then the members
+// its task waits for (spec.dependsOn), the order a handoff wrote. A blocker in a repository this factory does
+// not serve is counted, never named, unless it was closed as completed; so is one GitHub counts and does not
+// list.
+func settle(t tree, by map[string][]forge.Blocker, ps *pass) {
+	at := map[key]int{}
+	for i := range t.members {
+		m := &t.members[i]
+		k := keyOf(m.Repository, int(m.Issue))
+		at[k] = i
+		m.Work = ps.work(k, m.State, m.StateReason, t.subs[k].ClosedAt)
+	}
+	for i := range t.members {
+		m := &t.members[i]
+		k := keyOf(m.Repository, int(m.Issue))
+		listed := by[t.subs[k].NodeID]
+		hidden := max(t.subs[k].Blockers-len(listed), 0)
+		seen := map[key]bool{}
+		add := func(repo string, number int, work string) {
+			b := keyOf(repo, number)
+			if j, ok := at[b]; ok {
+				work = t.members[j].Work
+			}
+			switch {
+			case seen[b]:
+			case len(m.BlockedBy) == maxBlockers:
+				hidden++
+			default:
+				m.BlockedBy = append(m.BlockedBy, v1alpha1.ProjectBlocker{Repository: repo, Issue: int32(number), Work: work}) //nolint:gosec // an issue number, GitHub's int32
+			}
+			seen[b] = true
+		}
+		for _, b := range listed {
+			work := ps.work(keyOf(b.Repository, b.Number), b.State, b.StateReason, b.ClosedAt)
+			if repo, ok := ps.servedName(b.Repository); ok {
+				add(repo, b.Number, work)
+			} else if work != v1alpha1.WorkDone {
+				hidden++
+			}
+		}
+		for _, task := range ps.live[k] {
+			for _, n := range task.Spec.DependsOn {
+				if _, ok := at[keyOf(m.Repository, int(n))]; ok {
+					add(m.Repository, int(n), "")
+				}
+			}
+		}
+		m.HiddenBlockers = int32(hidden) //nolint:gosec // at most what GitHub counts and lists
+	}
+}
+
+// work is what became of the issue k, from its tasks and from how GitHub says it was closed. A revert that a
+// person made with GitHub's button is in neither, so it does not show here.
+func (ps *pass) work(k key, st, reason string, closedAt time.Time) string {
+	var merged, reverted, begun time.Time
+	last := func(at *time.Time, t time.Time) {
+		if t.After(*at) {
+			*at = t
+		}
+	}
+	for _, t := range ps.live[k] {
+		at := v1alpha1.MergedAt(t, ps.now)
+		if at.IsZero() {
+			last(&begun, t.CreationTimestamp.Time)
+		}
+		last(&merged, at)
+		last(&reverted, v1alpha1.RevertedAt(t, ps.now))
+	}
+	return v1alpha1.WorkOf(merged, reverted, begun, state(st) == v1alpha1.ProjectClosed, closedAt, reason)
+}
--- a/internal/factory/project/doc.go
+++ b/internal/factory/project/doc.go
@@ -5,8 +5,10 @@
 // An issue carrying projects.label in a served, owned repository is a project. The leader's
 // Poller walks its sub-issue tree, joins each member to the Tasks that work on it and writes the
 // result to a Project's status: one object the broker later reads instead of GitHub. A project
-// groups and reports. Nothing here starts, stops, orders or budgets a task, and no Task or Room
-// carries a project field: membership is this join, made every pass.
+// groups, orders and reports: each member keeps what became of it and the issues it comes after, from
+// GitHub's "blocked by" links (blockers.go), and internal/projectorder makes the steps from them.
+// Nothing here starts, stops or budgets a task, and no Task or Room carries a project field:
+// membership is this join, made every pass.
 //
 // The walk (tree.go), the join (join.go) and the status rule (status.go) are pure; the Poller
 // (poller.go) does the reads and the writes. Titles and URLs are GitHub's untrusted text, stored
--- a/internal/factory/project/join.go
+++ b/internal/factory/project/join.go
@@ -91,7 +91,8 @@ func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1
 		}
 		var rows []v1alpha1.ProjectTask
 		for _, t := range working[i] {
-			rows = append(rows, v1alpha1.ProjectTask{Name: t.Name, Ended: v1alpha1.TerminalPhase(t.Status.Phase),
+			ended := v1alpha1.TerminalPhase(t.Status.Phase)
+			rows = append(rows, v1alpha1.ProjectTask{Name: t.Name, Ended: ended, Waiting: !ended && t.Status.WaitsFor != nil,
 				CostMicroUSD: max(cost[t.Name], t.Status.Usage.CostMicroUSD)})
 		}
 		for _, pt := range before[k] {
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -44,6 +44,7 @@ type Forge interface {
 	Labeled(ctx context.Context, label string) ([]forge.Item, error)
 	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
 	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
+	Blockers(ctx context.Context, ids []string) (map[string][]forge.Blocker, error)
 	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 }
 
@@ -325,7 +326,7 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 	return resultOK
 }
 
-// members reads pr's members: the sub-issue tree, then each member's tasks and pull requests.
+// members reads pr's members: the sub-issue tree, what blocks each, then its tasks and pull requests.
 func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (tree, error) {
 	w := walker{label: ps.label, served: ps.servedName, list: func(ctx context.Context, repo string, issue int) ([]forge.SubIssue, error) {
 		f, ok := p.Forges(repo)
@@ -338,11 +339,16 @@ func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (t
 	if err != nil {
 		return tree{}, err
 	}
+	by, err := p.blockers(ctx, t)
+	if err != nil {
+		return tree{}, err
+	}
+	settle(t, by, ps)
 	linked := map[key][]v1alpha1.ProjectPullRequest{}
 	for _, m := range t.members {
 		k := keyOf(m.Repository, int(m.Issue))
 		if len(ps.live[k]) == 0 && m.Project == "" {
-			linked[k] = p.linkedFor(ctx, ps, m, t.updated[k], pr.Status.Members)
+			linked[k] = p.linkedFor(ctx, ps, m, t.subs[k].UpdatedAt, pr.Status.Members)
 		}
 	}
 	t.members = join(t.members, ps.tasks, pr.Status.Members, linked)
--- a/internal/factory/project/tree.go
+++ b/internal/factory/project/tree.go
@@ -5,7 +5,6 @@ package project
 import (
 	"context"
 	"strings"
-	"time"
 	"unicode"
 	"unicode/utf8"
 
@@ -37,8 +36,8 @@ type walker struct {
 // tree is what a walk found.
 type tree struct {
 	members []v1alpha1.ProjectMember
-	// updated is each member's updated_at, the cue to read its linked pull requests again.
-	updated   map[key]time.Time
+	// subs is each member as GitHub listed it.
+	subs      map[key]forge.SubIssue
 	unserved  int32
 	truncated int32
 }
@@ -55,7 +54,7 @@ type node struct {
 // and at MaxMembers (the rest counted in truncated, a lower bound since they are not descended).
 // A failed read fails the walk: a half tree is never a mirror.
 func (w walker) walk(ctx context.Context, repository string, issue int) (tree, error) {
-	out := tree{updated: map[key]time.Time{}}
+	out := tree{subs: map[key]forge.SubIssue{}}
 	seen := map[key]bool{keyOf(repository, issue): true}
 	queue := []node{{repo: repository, issue: issue}}
 	for len(queue) > 0 {
@@ -93,7 +92,7 @@ func (w walker) walk(ctx context.Context, repository string, issue int) (tree, e
 				m.Project = taskid.Name(taskid.ProjectKey(repo, s.Number))
 			}
 			out.members = append(out.members, m)
-			out.updated[k] = s.UpdatedAt
+			out.subs[k] = s
 			if !nested && s.Children != 0 && at.depth+1 < MaxDepth {
 				queue = append(queue, node{repo: repo, issue: s.Number, depth: at.depth + 1})
 			}
````

- [ ] **Step 5: Say it in the reference**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -225,7 +225,7 @@ The factory (SP3), by the same stages. Its wiring is `internal/app/factory.go`;
 | Tasks | `internal/factory/runs`, `internal/factory/killswitch` | the `AgentRun` claim; the stop object |
 | Tasks | `internal/factory/steering` | a task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
 | Tasks | `internal/factory/ledger` | the budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
-| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them; groups and reports only, leader-only, bounded (20 open projects, 100 members, depth 8); the walk, the join and the write rule are pure |
+| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links); starts nothing, leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | a class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
 | Gate | `internal/factory/skillref` | the paths and `task`/`make` targets a skill cites, found or missing at a pull request's head; informs, never blocks |
 | Gate | `internal/factory/skillpin` | the run skills a role is offered on the default branch: head commit, each skill validated once per git tree, at most 20 by name |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -201,7 +201,7 @@ The factory, by the same stages. Its wiring is `internal/app/factory.go`.
 | Tasks | `internal/factory/runs`, `internal/factory/killswitch` | The `AgentRun` claim; the stop object |
 | Tasks | `internal/factory/steering` | A task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
 | Tasks | `internal/factory/ledger` | The budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
-| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them; groups and reports only, leader-only, bounded |
+| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them, each with what became of it and the issues it comes after; starts nothing, leader-only, bounded |
 | Tasks | `internal/factory/stages` | Ended tasks' per-stage costs and effects folded into the report `maku stages` prints, and a workflow's dry-run |
 | Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | A class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
 | Gate | `internal/factory/skillpin` | Default-branch run skills offered to a role: head commit, each skill validated once per git tree, at most 20 by name |
--- a/website/content/docs/reference/project-crd.md
+++ b/website/content/docs/reference/project-crd.md
@@ -11,9 +11,10 @@ one `Project` for each open issue that carries `projects.label`
 refreshes it every `poll.projects`, and deletes it. Nobody else writes it. Source:
 `api/factory/v1alpha1/project_types.go`.
 
-A project groups and reports. It starts, stops, orders and budgets nothing: each sub-issue becomes
+A project groups, orders and reports. It starts, stops and budgets nothing: each sub-issue becomes
 a task the usual way, when a maintainer labels it. A `Task` or a `Room` carries no project field;
-membership is read from GitHub's sub-issues on every pass.
+membership is read from GitHub's sub-issues, and the order from their "blocked by" links, on every
+pass.
 
 ![Project Crd. GitHub: umbrella issue, + sub-issue tree; factory project poller; Tasks working, on the members; Project, (spec + status); broker; /projects, maku projects, --project, MCP rooms_list / inbox; GitHub: umbrella issue, + sub-issue tree to factory project poller: leader, every poll.projects; Tasks working, on the members to factory project poller: joined; and 2 more](/images/diagrams/docs-reference-project-crd-project-crd.svg)
 
@@ -37,6 +38,7 @@ status:
       url: https://github.com/acme/platform/issues/413
       state: closed
       stateReason: completed
+      work: done
       tasks:
         - {name: 3kq7x2ma, costMicroUSD: 1200000, ended: true}
       pullRequests:
@@ -46,6 +48,8 @@ status:
       title: Tenant login page
       url: https://github.com/acme/web/issues/7
       state: open
+      blockedBy:
+        - {repository: acme/platform, issue: 413, work: done}
   unserved: 1
   conditions:
     - {type: Synced, status: "True", reason: synced, message: "The last pass read GitHub.", lastTransitionTime: "2026-12-16T09:00:00Z"}
@@ -82,9 +86,12 @@ Fixed at creation: another issue is another `Project`.
 |---|---|
 | `repository`, `issue` | The member issue. It may live in another repository than the umbrella, under the same GitHub owner: linking an issue in another owner's repository through `maku start --project` is refused `project_other_owner` |
 | `title`, `url` | As for the umbrella |
-| `state`, `stateReason` | `open` or `closed`, and GitHub's reason (`completed`, `not_planned`, `reopened`) |
+| `state`, `stateReason` | `open` or `closed`, and GitHub's reason (`completed`, `not_planned`, `duplicate`, `reopened`) |
+| `work` | What became of the issue. `done`: its change merged, or it was closed as completed, and nothing took it back since. `dropped`: closed as not planned or as a duplicate. `reverted`: Maku reverted its change. Absent: still to do, or reopened with a new task on it |
+| `blockedBy` | The issues this one comes after, each with its `repository`, `issue` and `work`, at most 50: GitHub's "blocked by" links, then the issues its task waits for. Anything but `done` holds it back. The project's steps come from here |
+| `hiddenBlockers` | How many more issues hold it back without being named: GitHub counts them without showing them to this factory, or they sit in a repository it does not serve and were not closed as completed |
 | `project` | Set when the member is itself an umbrella: the id of its own `Project`. It is one row here, and its sub-issues are that project's |
-| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD` and `ended`. A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
+| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD`, `ended`, and `waiting` when it has not started because an issue it depends on is not done. A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
 | `pullRequests` | At most 5, each `repository`, `number`, `state` (`open`, `closed`, `merged`) and `url`. For a member with a task: its tasks' pull requests. For a member without one: the pull requests GitHub links to the issue as closing it |
 
 ## Lifecycle
@@ -108,9 +115,12 @@ as they were until an operator deletes them.
 | Members per project | 100 | The rest are counted in `status.truncated` |
 | Depth under the umbrella | 8 | Deeper sub-issues are not read |
 | Linked pull request reads | 60 per pass | The rest are read on the next passes |
+| Blockers per member | 50 | The rest are counted in its `hiddenBlockers` |
 
 A member's linked pull requests are read again when the member changes on GitHub and, while it is
-open, every 10 minutes.
+open, every 10 minutes. What blocks the members is read every pass, once for each repository that
+has a blocked one: one point of GitHub's hourly GraphQL allowance. A project with no link costs
+nothing.
 
 ## Conditions
 
@@ -120,7 +130,7 @@ says how old it is. The message is fixed text per reason; it never quotes GitHub
 | Reason | Meaning |
 |---|---|
 | `synced` | The last pass read GitHub |
-| `github_unavailable` | The labelled list, the umbrella or a sub-issue list could not be read |
+| `github_unavailable` | The labelled list, the umbrella, a sub-issue list or what blocks the members could not be read |
 | `repository_unserved` | The factory no longer serves or owns the umbrella's repository |
 | `over_limit` | More than 20 projects are open and this one is past the bound, or its repository has 100 or more labelled issues and the factory cannot tell whether it still carries the label |
 
````

- [ ] **Step 6: See them pass, with the tests of waiting tasks and of the real API server**

```bash
export KUBEBUILDER_ASSETS=$(go tool setup-envtest use -p path 1.36.x)
go test ./api/factory/v1alpha1 ./internal/factory/project -run 'TestMergedAt|TestWorkOf|TestProject|TestSettle|TestPoll|TestJoin|TestWalk' -count=1
go test ./internal/factory/reconciler -run 'Depend|Split|Wait|Drop' -count=1
```

- [ ] **Step 7: Commit**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds internal/factory AGENTS.md website/content/docs/reference
git commit -m "feat(factory): keep what blocks each issue of a project"
```

## Task 3: The step of each issue

**Files:**
- Create: `internal/projectorder/order.go`, `internal/projectwire/reason.go`
- Modify: `AGENTS.md`, `website/content/docs/reference/components.md`
- Test: `internal/projectorder/order_test.go` (new)

**Interfaces:**
- Consumes: task 2's `ProjectMember.{Work,BlockedBy,HiddenBlockers}` and `ProjectBlocker`
- Produces:
  - `Order(members []v1alpha1.ProjectMember) []Place`, by index
  - `type Place struct{ Step int; Why string; By []v1alpha1.ProjectBlocker; Holds []int }`: `Why` is `circle`, `hidden`, `blocked` or empty, `By` the issues to name, `Holds` the members that come right after this one and are not finished
  - `projectwire.ReasonDone`, `ReasonDropped`, `ReasonNeedsYou`, `ReasonRunning`, `ReasonCircle`, `ReasonHidden`, `ReasonBlocked`, `ReasonNested`, `ReasonStopped`, `ReasonNotStarted`: the codes of the table above

- [ ] **Step 1: Write the failing test**

It has circles of one, two and three issues, a circle with a tail, and a blocker that is not in the project.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/projectorder/order_test.go
@@ -0,0 +1,159 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectorder
+
+import (
+	"fmt"
+	"strconv"
+	"strings"
+	"testing"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+)
+
+const home = "acme/platform"
+
+// issue is a member of the project; its links take their work from the member they name, as a mirror's do.
+func issue(n int32, work string, after ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
+	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, Work: work, BlockedBy: after}
+}
+
+func on(n int32) v1alpha1.ProjectBlocker { return v1alpha1.ProjectBlocker{Repository: home, Issue: n} }
+
+func outside(n int32, work string) v1alpha1.ProjectBlocker {
+	return v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: n, Work: work}
+}
+
+func hidden(m v1alpha1.ProjectMember, n int32) v1alpha1.ProjectMember {
+	m.HiddenBlockers = n
+	return m
+}
+
+// told is every member's place: "3 in step 2 blocked by 1, 2", with "holds 4" when others wait for it.
+func told(members []v1alpha1.ProjectMember) string {
+	work := map[int32]string{}
+	for _, m := range members {
+		work[m.Issue] = m.Work
+	}
+	for i := range members {
+		for j, b := range members[i].BlockedBy {
+			if b.Repository != "acme/web" {
+				members[i].BlockedBy[j].Work = work[b.Issue]
+			}
+		}
+	}
+	var out []string
+	for i, p := range Order(members) {
+		line := fmt.Sprintf("%d in step %d", members[i].Issue, p.Step)
+		if p.Why != "" {
+			line += " " + p.Why
+		}
+		by := make([]string, 0, len(p.By))
+		for _, b := range p.By {
+			by = append(by, fmt.Sprintf("%d%s", b.Issue, strings.TrimSuffix(" "+b.Work, " ")))
+		}
+		if len(by) > 0 {
+			line += " by " + strings.Join(by, ", ")
+		}
+		holds := make([]string, 0, len(p.Holds))
+		for _, j := range p.Holds {
+			holds = append(holds, strconv.Itoa(int(members[j].Issue)))
+		}
+		if len(holds) > 0 {
+			line += " holds " + strings.Join(holds, ", ")
+		}
+		out = append(out, line)
+	}
+	return strings.Join(out, "; ")
+}
+
+func TestOrder(t *testing.T) {
+	const done, dropped, reverted = v1alpha1.WorkDone, v1alpha1.WorkDropped, v1alpha1.WorkReverted
+	elsewhere := on(1)
+	elsewhere.Repository = "Acme/Platform"
+	for name, tc := range map[string]struct {
+		members []v1alpha1.ProjectMember
+		want    string
+	}{
+		"no issue": {nil, ""},
+		"no link, as in a mirror from before links": {
+			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, done)},
+			"1 in step 1; 2 in step 1",
+		},
+		"one more than the highest step among its blockers": {
+			[]v1alpha1.ProjectMember{issue(4, "", on(1), on(3)), issue(3, "", on(2)), issue(2, "", on(1)), issue(1, "")},
+			"4 in step 4 blocked by 1, 3; 3 in step 3 blocked by 2 holds 4; 2 in step 2 blocked by 1 holds 3; 1 in step 1 holds 4, 2",
+		},
+		"a blocker that is done keeps its step and holds nothing back": {
+			[]v1alpha1.ProjectMember{issue(1, done), issue(2, "", on(1)), issue(3, "", on(1), on(2))},
+			"1 in step 1; 2 in step 2 holds 3; 3 in step 3 blocked by 2",
+		},
+		"a dropped and a reverted blocker hold": {
+			[]v1alpha1.ProjectMember{issue(1, dropped), issue(2, reverted), issue(3, "", on(1), on(2))},
+			"1 in step 1 holds 3; 2 in step 1 holds 3; 3 in step 2 blocked by 1 dropped, 2 reverted",
+		},
+		"nothing holds back an issue that is done, or dropped": {
+			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, done, on(1)), hidden(issue(3, dropped, on(1)), 1)},
+			"1 in step 1; 2 in step 2; 3 in step 2",
+		},
+		"a blocker outside the project makes no step": {
+			[]v1alpha1.ProjectMember{issue(1, "", outside(90, "")), issue(2, "", outside(91, done))},
+			"1 in step 1 blocked by 90; 2 in step 1",
+		},
+		"a blocker Maku cannot see comes before those it waits for": {
+			[]v1alpha1.ProjectMember{issue(1, ""), hidden(issue(2, "", on(1)), 2)},
+			"1 in step 1 holds 2; 2 in step 2 hidden",
+		},
+		"two issues that wait for each other share a step, and the next waits for them": {
+			[]v1alpha1.ProjectMember{issue(1, ""), issue(2, "", on(1), on(3)), issue(3, "", on(2)), issue(4, "", on(3))},
+			"1 in step 1 holds 2; 2 in step 2 circle by 2, 3 holds 3; 3 in step 2 circle by 2, 3 holds 2, 4; 4 in step 3 blocked by 3",
+		},
+		"an issue that waits for itself": {
+			[]v1alpha1.ProjectMember{issue(1, "", on(1))},
+			"1 in step 1 circle by 1 holds 1",
+		},
+		"a circle comes before a blocker Maku cannot see": {
+			[]v1alpha1.ProjectMember{hidden(issue(1, "", on(2)), 1), issue(2, "", on(1))},
+			"1 in step 1 circle by 1, 2 holds 2; 2 in step 1 circle by 1, 2 holds 1",
+		},
+		"a circle ends once one of its issues is done": {
+			[]v1alpha1.ProjectMember{issue(1, done, on(2)), issue(2, "", on(1))},
+			"1 in step 1; 2 in step 1",
+		},
+		"an issue that was dropped waits for nothing, so it makes no circle": {
+			[]v1alpha1.ProjectMember{issue(1, dropped, on(2)), issue(2, "", on(1))},
+			"1 in step 1 holds 2; 2 in step 1 blocked by 1 dropped",
+		},
+		"GitHub compares repository names without case": {
+			[]v1alpha1.ProjectMember{issue(1, ""), {Repository: "acme/web", Issue: 7, BlockedBy: []v1alpha1.ProjectBlocker{elsewhere}}},
+			"1 in step 1 holds 7; 7 in step 2 blocked by 1",
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			if got := told(tc.members); got != tc.want {
+				t.Errorf("got  %s\nwant %s", got, tc.want)
+			}
+		})
+	}
+}
+
+// A project holds a hundred issues: in one line, the last is in step 100; all waiting for each other, they
+// share one step.
+func TestOrderAtTheProjectsBound(t *testing.T) {
+	line, ring := make([]v1alpha1.ProjectMember, 100), make([]v1alpha1.ProjectMember, 100)
+	for i := range line {
+		n := int32(i + 1)
+		line[i], ring[i] = issue(n, ""), issue(n, "", on(n%100+1))
+		if i > 0 {
+			line[i].BlockedBy = []v1alpha1.ProjectBlocker{on(n - 1)}
+		}
+	}
+	if p := Order(line)[99]; p.Step != 100 || len(p.By) != 1 {
+		t.Errorf("the last of the line = %+v", p)
+	}
+	for _, p := range Order(ring) {
+		if p.Step != 1 || len(p.By) != 100 {
+			t.Fatalf("one of the ring = step %d, with %d", p.Step, len(p.By))
+		}
+	}
+}
````

- [ ] **Step 2: See it fail**

```bash
go test ./internal/projectorder -count=1
```

Expected: the build fails with `undefined: Order`.

- [ ] **Step 3: Write the order**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/projectorder/order.go
@@ -0,0 +1,109 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Package projectorder is the order of a project's issues: the step each one is in, and what its links say holds
+// it back. It is pure and reads the Project's members only, whoever looks, so the web page, `maku project`, the
+// MCP tool and the factory tell one story. What a viewer may read of it is internal/projectview's.
+package projectorder
+
+import (
+	"fmt"
+	"slices"
+	"strings"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// Place is where one issue stands.
+type Place struct {
+	// Step is one more than the highest step among the issues it comes after, 1 for one that comes after none.
+	// Finished ones count, so a step keeps its number. Issues that wait for each other share theirs.
+	Step int
+	// Why is what holds it back: projectwire.ReasonCircle, ReasonHidden or ReasonBlocked, the first that holds.
+	// Empty when nothing does, and for an issue that is finished.
+	Why string
+	// By are the issues to name: for a circle those on it, this one included, in the members' order; for
+	// ReasonBlocked those that are not done, in the links' order.
+	By []v1alpha1.ProjectBlocker
+	// Holds are the members it holds back, by index: those that come right after it.
+	Holds []int
+}
+
+// Order is each member's place, by index.
+func Order(members []v1alpha1.ProjectMember) []Place {
+	at := map[string]int{}
+	for i, m := range members {
+		at[name(m.Repository, m.Issue)] = i
+	}
+	out := make([]Place, len(members))
+	links, waits := make([][]int, len(members)), make([][]int, len(members)) // all of them, and those not done yet
+	for i, m := range members {
+		finished := m.Work == v1alpha1.WorkDone || m.Work == v1alpha1.WorkDropped
+		for _, b := range m.BlockedBy {
+			j, member := at[name(b.Repository, b.Issue)]
+			holds := !finished && b.Work != v1alpha1.WorkDone
+			if member {
+				links[i] = append(links[i], j)
+			}
+			if member && holds {
+				waits[i], out[j].Holds = append(waits[i], j), append(out[j].Holds, i)
+			}
+			if holds {
+				out[i].Why, out[i].By = projectwire.ReasonBlocked, append(out[i].By, b)
+			}
+		}
+		if !finished && m.HiddenBlockers > 0 {
+			out[i].Why, out[i].By = projectwire.ReasonHidden, nil
+		}
+	}
+
+	after := reach(links)
+	var step func(i int) int
+	step = func(i int) int {
+		if out[i].Step == 0 {
+			out[i].Step = 1
+			for j := range members {
+				if after[i][j] && !after[j][i] { // not on a circle with it: this ends
+					out[i].Step = max(out[i].Step, step(j)+1)
+				}
+			}
+		}
+		return out[i].Step
+	}
+	behind := reach(waits)
+	for i := range members {
+		step(i)
+		if !behind[i][i] {
+			continue
+		}
+		out[i].Why, out[i].By = projectwire.ReasonCircle, nil
+		for j, m := range members {
+			if behind[i][j] && behind[j][i] {
+				out[i].By = append(out[i].By, v1alpha1.ProjectBlocker{Repository: m.Repository, Issue: m.Issue, Work: m.Work})
+			}
+		}
+	}
+	return out
+}
+
+// reach is, for each i, every j its links lead to, directly or through others: itself only on a circle.
+func reach(links [][]int) [][]bool {
+	out := make([][]bool, len(links))
+	for i := range links {
+		out[i] = make([]bool, len(links))
+		for next := slices.Clone(links[i]); len(next) > 0; {
+			j := next[len(next)-1]
+			next = next[:len(next)-1]
+			if !out[i][j] {
+				out[i][j] = true
+				next = append(next, links[j]...)
+			}
+		}
+	}
+	return out
+}
+
+// name is an issue across repositories; GitHub compares their names without case.
+func name(repository string, issue int32) string {
+	return fmt.Sprintf("%s#%d", strings.ToLower(repository), issue)
+}
new file mode 100644
--- /dev/null
+++ b/internal/projectwire/reason.go
@@ -0,0 +1,18 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectwire
+
+// Why an issue of a project stands where it stands: a closed list. The first that holds, in this order, is the
+// member's reason, and its status says it in words, so a reader that does not know a later one shows the words.
+const (
+	ReasonDone       = "done"        // its change merged, or it was closed as completed
+	ReasonDropped    = "dropped"     // it was closed as not planned, or as a duplicate
+	ReasonNeedsYou   = "needs_you"   // its task waits for the viewer
+	ReasonRunning    = "running"     // a task works on it
+	ReasonCircle     = "circle"      // it and other issues wait for each other
+	ReasonHidden     = "hidden"      // an issue Maku cannot see blocks it
+	ReasonBlocked    = "blocked"     // an issue it comes after is not done
+	ReasonNested     = "nested"      // it is a project of its own, whose page says where it stands
+	ReasonStopped    = "stopped"     // its last task ended or its change was reverted, and nothing holds it back
+	ReasonNotStarted = "not_started" // nothing holds it back, and no task has started
+)
````

- [ ] **Step 4: Name the package in the two maps**

````diff
--- a/AGENTS.md
+++ b/AGENTS.md
@@ -200,6 +200,7 @@ flowchart LR
 | Viewers | `internal/skillrec` | skill recommendations: the rules, each task's outcome as the outcome line reads it, the drafted issue and copy prompt, and Find more's one bounded model call; Kubernetes-free, pure but for the call |
 | Viewers | `internal/roomview` | the factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
 | Viewers | `internal/projectwire` | a maku project's filtered view as its JSON reads: `project/v1`, an index row and the reference a room row and `summary/v1` carry; standard library only, so the CLI and the MCP relay share it; `ParseSelector`, the three spellings of a project a caller may use, and `SameOwner`, the limit on a project's members |
+| Viewers | `internal/projectorder` | the order of a project's issues: each one's step and what its links say holds it back (a circle, a blocker Maku cannot see, one that is not done); pure, over the Project's members, the same whoever looks |
 | Viewers | `internal/projectview` | the factory's `Project` objects read live (uncached, get and list) and the pure per-viewer `Filter`: the umbrella's repository gates the project, each member gates on its own, and the unfiltered object never leaves the broker |
 | Viewers | `internal/ghidentity`, `internal/repoaccess` | a member's GitHub login from their GitHub account link; whether it may read a room's repository, cached, failing closed |
 | Viewers | `internal/humanapi` + `ui/dist/` | `:8080` WebSocket, room list, the Projects view, actions, embedded UI; `POST /mcp`, the humans' MCP server, which also serves the maku-handoff skill (skills over MCP) |
--- a/website/content/docs/reference/components.md
+++ b/website/content/docs/reference/components.md
@@ -176,6 +176,7 @@ Broker, bridge and CLI, by pipeline stage:
 | `internal/skills` | The Agent Skills rules shared by the factory and the broker: the `maku-roles` marker, limits, refusal codes and pin validation; Kubernetes-free |
 | `internal/skillrec` | Skill recommendations: deterministic rules, task outcomes for the 30-day/60-day lines, drafted issues and copy prompts, and **Find more**'s bounded model call; Kubernetes-free |
 | `internal/roomview` | The factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
+| `internal/projectorder` | The order of a project's issues: each one's step, and what its "blocked by" links say holds it back; pure, the same whoever looks |
 | `internal/projectwire`, `internal/projectview` | A project's filtered view as its JSON reads (`project/v1`), and the broker's live read of `Project` objects with the per-viewer filter |
 | `internal/ghidentity`, `internal/repoaccess` | A member's GitHub login from their IdP link; whether it may read a room's repository, cached, failing closed |
 | `internal/humanapi` + `ui/dist/` | `:8080` WebSocket, room list, the Projects view, actions, embedded UI; `POST /mcp`, the humans' MCP server, which also serves the maku-handoff skill |
````

- [ ] **Step 5: See it pass**

```bash
go test ./internal/projectorder ./internal/projectwire -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/projectorder internal/projectwire AGENTS.md website/content/docs/reference/components.md
git commit -m "feat(projects): give each issue of a project its step"
```

## Task 4: Say where each issue stands

The steps come from every issue of the project, so their numbers are the same for everyone. Then the filter takes out what this viewer may not read, and leaves a count in the step.

**Files:**
- Create: `internal/projectwire/words.go`, `internal/projectview/steps.go`
- Modify: `internal/projectwire/wire.go`, `internal/projectview/filter.go`, `internal/summary/needs.go`, `internal/humanapi/projects.go`, `internal/humanapi/chatprojects.go`, `website/content/docs/reference/api.md`
- Test: `internal/projectwire/wire_test.go`, `internal/projectwire/words_test.go` (new), `internal/projectview/filter_test.go`, `internal/projectview/steps_test.go` (new), `internal/summary/needs_test.go`, `internal/humanapi/projects_test.go`, `internal/humanapi/chatprojects_test.go`

**Interfaces:**
- Consumes: task 2's `WorkOf` and `ProjectTask.Waiting`; task 3's `Order`, `Place` and the reason codes
- Produces, in `project/v1`, the answer of `GET /api/projects/{id}`:
  - `steps`: `View.Steps []Step`. `groups` stays, for an older `maku` and for the Slack card
  - `type Step struct{ Number int; State string; Members []Member; Restricted int }`, in JSON `{number, state, members, restricted?}`; the state is `StepDone = "done"`, `StepNow = "now"` or `StepLater = "later"`
  - `Member` gains `repository`, `reason`, `need?` and `waitedBy?`, and its `status` is there for every issue
  - `type Need struct{ Room, Kind, ID, Label, Text string }`, in JSON `{room, kind, id, label, text}`
- Produces, in Go:
  - `projectwire.IssueName(home, repository string, number int) string`, `projectwire.AndList(names []string) string`
  - `projectview.Viewer.Hides func(repository string, issue int32) bool`, `projectview.Live.Need *projectwire.Need`
  - `(n summary.Need) Ask() (label, text string)`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/chatprojects_test.go
+++ b/internal/humanapi/chatprojects_test.go
@@ -94,9 +94,12 @@ func TestChatProjectGet(t *testing.T) {
 	)
 	mixedProject.Status.Members[1].Title = "SECRET PRIVATE TITLE"
 
+	waits := testMember("Smana/pub", 415, "open")
+	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/pub", Issue: 414}, {Repository: "Smana/priv", Issue: 8}}
 	internalRoomProject := testProject("p234567c", "Smana/pub", 420, factoryv1.ProjectOpen,
 		testMember("Smana/pub", 413, "open", roomID),
 		testMember("Smana/pub", 414, "open", roomC),
+		waits,
 	)
 	internalRoomProject.Status.Members[1].Title = "INTERNAL ROOM SECRET"
 
@@ -217,8 +220,13 @@ func TestChatProjectGet(t *testing.T) {
 			t.Fatalf("status = %d, out = %v", code, out)
 		}
 		raw, _ := json.Marshal(out)
-		if strings.Contains(string(raw), "INTERNAL ROOM SECRET") {
-			t.Fatalf("internal room member leaked: %s", raw)
+		for _, leak := range []string{"INTERNAL ROOM SECRET", "#414", "Smana/priv", "priv#8"} {
+			if strings.Contains(string(raw), leak) {
+				t.Fatalf("internal room member or private blocker leaked %q: %s", leak, raw)
+			}
+		}
+		if !strings.Contains(string(raw), "Waits for 2 issues you can't see") {
+			t.Fatalf("the member that waits for them must say so: %s", raw)
 		}
 		if out["restricted"] != float64(1) {
 			t.Fatalf("restricted = %v, want 1", out["restricted"])
@@ -242,8 +250,8 @@ func TestChatProjectGet(t *testing.T) {
 			out["url"] != "https://maku.example/projects/"+projectOld || out["title"] != "" || out["repository"] != "" {
 			t.Fatalf("unexpected restricted umbrella stub: %v", out)
 		}
-		if groups, ok := out["groups"].([]any); !ok || len(groups) != 0 {
-			t.Fatalf("restricted umbrella must have empty groups, got %v", out["groups"])
+		if steps, ok := out["steps"].([]any); !ok || len(steps) != 0 || out["groups"] != nil {
+			t.Fatalf("restricted umbrella must have no step and no group, got %v and %v", out["steps"], out["groups"])
 		}
 	})
 
--- a/internal/humanapi/projects_test.go
+++ b/internal/humanapi/projects_test.go
@@ -234,6 +234,20 @@ func projectPage(t *testing.T, e env, id string, h http.Header) (projectwire.Vie
 	return view, keys, code
 }
 
+// issueOf is view's member repo#issue, as its steps list it.
+func issueOf(t *testing.T, view projectwire.View, repo string, issue int) projectwire.Member {
+	t.Helper()
+	for _, s := range view.Steps {
+		for _, m := range s.Members {
+			if m.Repository == repo && m.Issue == issue {
+				return m
+			}
+		}
+	}
+	t.Fatalf("no step lists %s#%d: %+v", repo, issue, view.Steps)
+	return projectwire.Member{}
+}
+
 func groupNames(v projectwire.View) string {
 	names := []string{}
 	for _, g := range v.Groups {
@@ -284,13 +298,13 @@ func TestProjectPageFiltersPerViewer(t *testing.T) {
 // A member's status is the room list's row status for the same caller, never a second computation.
 func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
 	e, _ := ssoEnv(t, ssoProjects(), func(s *Server, _ *fanout.Hub, _ *hubView) {
-		a := repoRoom(roomID, "Smana/a")
-		a.Status.Task = &v1alpha1.TaskStatus{Phase: "Queued", Issue: 413}
-		s.Rooms = roomClient(t, a, repoRoom(roomB, "Smana/b"))
+		b := repoRoom(roomB, "Smana/b")
+		b.Status.Task = &v1alpha1.TaskStatus{Phase: "Queued", Issue: 7}
+		s.Rooms = roomClient(t, repoRoom(roomID, "Smana/a"), b)
 	})
 	var want *rowStatus
 	for _, r := range rowsFor(t, e, "", admin("boss")) {
-		if r.ID == roomID {
+		if r.ID == roomB {
 			want = r.Status
 		}
 	}
@@ -301,7 +315,7 @@ func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
 	if code != http.StatusOK {
 		t.Fatalf("%d", code)
 	}
-	got := view.Groups[0].Members[0].Status
+	got := issueOf(t, view, "Smana/b", 7).Status
 	if got == nil || got.Kind != want.Kind || got.Icon != want.Icon || got.Text != want.Text {
 		t.Fatalf("member status %+v, the row's is %+v", got, want)
 	}
@@ -309,15 +323,18 @@ func TestProjectMembersCarryTheRoomRowsStatus(t *testing.T) {
 
 // F7: a member whose task waits links to its room, which exists from the start, and says what it waits for.
 func TestAProjectMemberThatWaitsLinksToItsRoom(t *testing.T) {
-	e, _ := ssoEnv(t, ssoProjects(), func(s *Server, _ *fanout.Hub, v *hubView) {
-		s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a"), repoRoom(roomB, "Smana/b"))
+	waits := testMember("Smana/a", 413, "open", roomID)
+	waits.Tasks[0].Waiting = true
+	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, waits)}}
+	e, _ := ssoEnv(t, f, func(s *Server, _ *fanout.Hub, v *hubView) {
+		s.Rooms = roomClient(t, waitingRoom(v, roomID, "Smana/a"))
 	})
 	view, _, code := projectPage(t, e, projectSSO, admin("boss"))
 	if code != http.StatusOK {
 		t.Fatalf("%d", code)
 	}
-	m := view.Groups[0].Members[0]
-	if m.Room != roomID || m.Status == nil || m.Status.Text != "Waits for #12" || m.Status.Kind != summary.KindWaiting {
+	m := issueOf(t, view, "Smana/a", 413)
+	if m.Reason != projectwire.ReasonBlocked || m.Room != roomID || m.Status == nil || m.Status.Text != "Waits for #12" || m.Status.Kind != summary.KindWaiting {
 		t.Fatalf("room %q, status %+v", m.Room, m.Status)
 	}
 	if code, body := get(t, e, "/api/rooms/"+m.Room+"/summary", admin("boss")); code != http.StatusOK || !strings.Contains(body, `"waitsFor":{"issue":12`) {
@@ -325,6 +342,48 @@ func TestAProjectMemberThatWaitsLinksToItsRoom(t *testing.T) {
 	}
 }
 
+// What a member asks of the caller is the room list's: the split proposal on splitRoom waits on a maintainer.
+func TestAProjectMembersNeedIsItsRoomRows(t *testing.T) {
+	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
+		testMember("Smana/a", 2238, "open", splitRoom))}}
+	e := setup(t, needsWorld(t, nil), projectsOn(f))
+	view, _, _ := projectPage(t, e, projectSSO, admin("dev"))
+	m := issueOf(t, view, "Smana/a", 2238)
+	want := projectwire.Need{Room: splitRoom, Kind: summary.NeedPlanConfirmation, ID: "2238", Label: "Review", Text: "Say whether to split the task"}
+	if m.Reason != projectwire.ReasonNeedsYou || m.Need == nil || *m.Need != want {
+		t.Fatalf("%s, %+v, want %+v", m.Reason, m.Need, want)
+	}
+}
+
+// A blocker outside the project, and the pull request that did the work in another repository, are named to a
+// viewer who reads their repository and to nobody else.
+func TestProjectPageNamesOnlyWhatTheViewerReads(t *testing.T) {
+	done, waits := testMember("Smana/a", 413, "closed"), testMember("Smana/a", 414, "open")
+	done.Work = factoryv1.WorkDone
+	done.PullRequests = []factoryv1.ProjectPullRequest{{Repository: "Smana/b", Number: 91, State: "merged", URL: "https://github.com/Smana/b/pull/91"}}
+	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "Smana/b", Issue: 90}}
+	w := world(map[string][]string{"Smana/a": {"dev1", "dev2"}, "Smana/b": {"dev2"}})
+	e := setup(t, abc(t), w.option(), projectsOn(&fakeProjects{items: []factoryv1.Project{
+		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen, done, waits)}}))
+	for name, tc := range map[string]struct {
+		h             http.Header
+		merged, waits string
+		links         int
+	}{
+		"who reads both":             {header("dev2"), "Merged in b#91", "Waits for b#90", 1},
+		"who reads the umbrella's":   {header("dev1"), "Closed as completed", "Waits for an issue you can't see", 0},
+		"an admin, who is not asked": {admin("boss"), "Merged in b#91", "Waits for b#90", 1},
+	} {
+		t.Run(name, func(t *testing.T) {
+			view, _, _ := projectPage(t, e, projectSSO, tc.h)
+			d, m := issueOf(t, view, "Smana/a", 413), issueOf(t, view, "Smana/a", 414)
+			if d.Status.Text != tc.merged || m.Status.Text != tc.waits || len(d.PullRequests) != tc.links {
+				t.Errorf("%q, %q, links %+v", d.Status.Text, m.Status.Text, d.PullRequests)
+			}
+		})
+	}
+}
+
 func TestProjectPageFailsClosed(t *testing.T) {
 	t.Run("an access check that cannot run is a 503 naming no repository", func(t *testing.T) {
 		e, w := ssoEnv(t, ssoProjects())
--- a/internal/projectview/filter_test.go
+++ b/internal/projectview/filter_test.go
@@ -124,14 +124,14 @@ func TestFilterCopiesTheUmbrellaAndItsMembers(t *testing.T) {
 		t.Fatalf("umbrella: %+v", view)
 	}
 	oidc := view.Groups[0].Members[0]
-	want := projectwire.Member{Issue: 413, Title: "issue 413", URL: "https://github.com/acme/platform/issues/413", State: "open",
+	want := projectwire.Member{Repository: "acme/platform", Reason: projectwire.ReasonNeedsYou, Issue: 413, Title: "issue 413", URL: "https://github.com/acme/platform/issues/413", State: "open",
 		Room: "h2k9x4mb", Author: "alice", Status: status, NeedsYou: true, CostMicroUSD: 2_410_000,
 		PullRequests: []projectwire.PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}}}
 	if !reflect.DeepEqual(oidc, want) {
 		t.Fatalf("member\n got %+v\nwant %+v", oidc, want)
 	}
 	infra := view.Groups[1].Members[0]
-	if infra.Room != "" || infra.Status != nil || infra.NeedsYou || infra.Project != "n5h7c4sb" {
+	if infra.Room != "" || infra.Reason != projectwire.ReasonNested || infra.NeedsYou || infra.Project != "n5h7c4sb" {
 		t.Fatalf("a member without a task: %+v", infra)
 	}
 }
@@ -140,7 +140,7 @@ func TestFilterDefaultsBeforeTheFirstSync(t *testing.T) {
 	p := v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: "k3f7a2qz"}, Spec: v1alpha1.ProjectSpec{Repository: "acme/platform", Issue: 412}}
 	view, ok := Filter(p, Viewer{Admin: true}, nil)
 	if !ok || view.Title != "acme/platform#412" || view.State != "open" || view.ObservedAt != nil ||
-		view.Groups == nil || len(view.Groups) != 0 || view.CostMicroUSD == nil || *view.CostMicroUSD != 0 {
+		view.Steps == nil || len(view.Steps) != 0 || view.Groups == nil || len(view.Groups) != 0 || view.CostMicroUSD == nil || *view.CostMicroUSD != 0 {
 		t.Fatalf("%+v", view)
 	}
 }
new file mode 100644
--- /dev/null
+++ b/internal/projectview/steps_test.go
@@ -0,0 +1,220 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"encoding/json"
+	"fmt"
+	"slices"
+	"strings"
+	"testing"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+const platform, web = "acme/platform", "acme/web"
+
+func after(m v1alpha1.ProjectMember, by ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
+	m.BlockedBy = by
+	return m
+}
+
+func on(repo string, issue int32, work string) v1alpha1.ProjectBlocker {
+	return v1alpha1.ProjectBlocker{Repository: repo, Issue: issue, Work: work}
+}
+
+// became is m, closed for reason when there is one, with what became of its work.
+func became(m v1alpha1.ProjectMember, work, reason string, prs ...v1alpha1.ProjectPullRequest) v1alpha1.ProjectMember {
+	m.Work, m.StateReason, m.PullRequests = work, reason, prs
+	if reason != "" {
+		m.State = v1alpha1.ProjectClosed
+	}
+	return m
+}
+
+func merged(repo string, n int32) v1alpha1.ProjectPullRequest {
+	return v1alpha1.ProjectPullRequest{Repository: repo, Number: n, State: "merged"}
+}
+
+// The first member's reason and its words, for a viewer who reads every repository but those named.
+func TestReasonsAndTheirWords(t *testing.T) {
+	const done, dropped, reverted = v1alpha1.WorkDone, v1alpha1.WorkDropped, v1alpha1.WorkReverted
+	it := func(tasks ...v1alpha1.ProjectTask) v1alpha1.ProjectMember { return mem(platform, 12, "open", tasks...) }
+	ended, waits := v1alpha1.ProjectTask{Name: "h2k9x4mb", Ended: true}, v1alpha1.ProjectTask{Name: "h2k9x4mb", Waiting: true}
+	hidden := func(n int32) v1alpha1.ProjectMember { m := it(); m.HiddenBlockers = n; return m }
+	nested := it()
+	nested.Project = "n5h7c4sb"
+	line := func(kind, icon, text string) map[string]Live {
+		return map[string]Live{"h2k9x4mb": {Status: &projectwire.Status{Kind: kind, Icon: icon, Text: text}}}
+	}
+	asks := line("waiting-pr", "⏳", "Waiting — review and approve PR #91")
+	asks["h2k9x4mb"] = Live{Status: asks["h2k9x4mb"].Status, NeedsYou: true}
+	for name, tc := range map[string]struct {
+		members []v1alpha1.ProjectMember
+		live    map[string]Live
+		unread  string // a repository the viewer may not read
+		want    string // the reason, the status's kind, its icon and its words
+	}{
+		"merged":                                {members: one(became(it(ended), done, "completed", merged(platform, 431))), want: "done done ✓ Merged in #431"},
+		"merged, its issue still open":          {members: one(became(it(ended), done, "", merged(platform, 431))), want: "done done ✓ Merged in #431"},
+		"merged from another repository":        {members: one(became(it(), done, "completed", merged(web, 5))), want: "done done ✓ Merged in web#5"},
+		"merged where the viewer may not read":  {members: one(became(it(), done, "completed", merged(web, 5))), unread: web, want: "done done ✓ Closed as completed"},
+		"closed by hand, its pull request open": {members: one(became(it(), done, "completed", v1alpha1.ProjectPullRequest{Repository: platform, Number: 9, State: "open"})), want: "done done ✓ Closed as completed"},
+		"every part of a split task merged":     {members: one(became(it(ended), done, "")), want: "done done ✓ Done"},
+		"closed as not planned":                 {members: one(became(it(), dropped, "not_planned")), want: "dropped stopped ■ Closed as not planned"},
+		"closed as a duplicate":                 {members: one(became(it(), dropped, "duplicate")), want: "dropped stopped ■ Closed as a duplicate"},
+		"closed, in a mirror from before links": {members: one(mem(platform, 12, "closed")), want: "done done ✓ Closed as completed"},
+		"it needs the viewer":                   {members: one(it(task("h2k9x4mb", 0))), live: asks, want: "needs_you waiting-pr ⏳ Waiting — review and approve PR #91"},
+		"a task is at work, though it should have waited": {
+			members: []v1alpha1.ProjectMember{after(it(task("h2k9x4mb", 0)), on(platform, 14, "")), mem(platform, 14, "open")},
+			live:    line("running", "●", "Running — implementer, 12 min"), want: "running running ● Running — implementer, 12 min"},
+		"a task whose room cannot be read": {members: one(it(task("h2k9x4mb", 0))), want: "running running ● Running"},
+		"it waits for one":                 {members: one(after(it(), on(platform, 14, ""))), want: "blocked waiting ⏳ Waits for #14"},
+		"it waits for two":                 {members: one(after(it(waits), on(platform, 14, ""), on(platform, 15, done), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3"},
+		"it waits for another owner's":     {members: one(after(it(), on("octo/lib", 3, ""))), want: "blocked waiting ⏳ Waits for octo/lib#3"},
+		"it waits for five": {members: one(after(it(), on(platform, 1, ""), on(platform, 2, ""), on(platform, 3, ""), on(platform, 4, ""), on(platform, 5, ""))),
+			want: "blocked waiting ⏳ Waits for #1, #2, #3 and 2 more"},
+		"it waits for one the viewer may not read":        {members: one(after(it(), on(web, 3, reverted))), unread: web, want: "blocked waiting ⏳ Waits for an issue you can't see"},
+		"it waits for some the viewer may not read":       {members: one(after(it(), on(web, 3, ""), on(platform, 14, ""), on(web, 4, ""))), unread: web, want: "blocked waiting ⏳ Waits for #14 and 2 issues you can't see"},
+		"what it waits for was reverted":                  {members: one(after(it(), on(platform, 14, reverted))), want: "blocked waiting ⏳ Waits for #14: its change was reverted"},
+		"what it waits for was dropped":                   {members: one(after(it(), on(platform, 14, dropped))), want: "blocked waiting ⏳ Waits for #14: it was closed without being done"},
+		"one of those it waits for was reverted":          {members: one(after(it(), on(platform, 14, ""), on(web, 3, reverted))), want: "blocked waiting ⏳ Waits for #14 and web#3: the change of web#3 was reverted"},
+		"one of those it waits for was dropped":           {members: one(after(it(), on(platform, 14, dropped), on(web, 3, ""))), want: "blocked waiting ⏳ Waits for #14 and web#3: #14 was closed without being done"},
+		"its task waits for an issue outside the project": {members: one(it(waits)), live: line("waiting", "⏳", "Waits for #90"), want: "blocked waiting ⏳ Waits for #90"},
+		"and the task's room cannot be read":              {members: one(it(waits)), want: "blocked waiting ⏳ Waits for another issue"},
+		"a blocker Maku cannot see":                       {members: one(hidden(1)), want: "hidden waiting ⏳ Waits for an issue Maku can't see"},
+		"blockers Maku cannot see":                        {members: one(hidden(2)), want: "hidden waiting ⏳ Waits for 2 issues Maku can't see"},
+		"two that wait for each other": {
+			members: []v1alpha1.ProjectMember{after(it(), on(platform, 14, "")), after(mem(platform, 14, "open"), on(platform, 12, ""))},
+			want:    "circle waiting ⏳ #12 and #14 wait for each other"},
+		"two that wait for each other, one of them unread": {
+			members: []v1alpha1.ProjectMember{after(it(), on(web, 14, "")), after(mem(web, 14, "open"), on(platform, 12, ""))}, unread: web,
+			want: "circle waiting ⏳ #12 and an issue you can't see wait for each other"},
+		"one that waits for itself":                 {members: one(after(it(), on(platform, 12, ""))), want: "circle waiting ⏳ #12 waits for itself"},
+		"a project of its own":                      {members: one(nested), want: "nested not-started ○ A project of its own"},
+		"its last task ended":                       {members: one(it(ended)), live: line("stopped", "■", "Stopped — cancelled"), want: "stopped stopped ■ Stopped — cancelled"},
+		"its last task ended, and its room is gone": {members: one(it(ended)), want: "stopped stopped ■ Its last task ended"},
+		"its change was reverted":                   {members: one(became(it(ended), reverted, "completed", merged(platform, 431))), want: "stopped failed ✗ Its change was reverted"},
+		"nothing holds it back":                     {members: one(after(it(), on(platform, 14, done))), want: "not_started not-started ○ Not started"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			p := feature()
+			p.Status.Members = tc.members
+			view, ok := Filter(p, Viewer{CanRead: func(repo string) bool { return repo != tc.unread }}, tc.live)
+			if !ok {
+				t.Fatal("the project must be visible")
+			}
+			for _, s := range view.Steps {
+				for _, m := range s.Members {
+					if m.Issue != 12 {
+						continue
+					}
+					if got := fmt.Sprintf("%s %s %s %s", m.Reason, m.Status.Kind, m.Status.Icon, m.Status.Text); got != tc.want {
+						t.Errorf("got  %s\nwant %s", got, tc.want)
+					}
+					return
+				}
+			}
+			t.Fatal("the issue is in no step")
+		})
+	}
+}
+
+func one(m v1alpha1.ProjectMember) []v1alpha1.ProjectMember { return []v1alpha1.ProjectMember{m} }
+
+// ordered is a project over two repositories: #1 is done, web#7 comes after it, and #3, #4 and a second issue
+// of #1's step come where their links say.
+func ordered() v1alpha1.Project {
+	p := feature()
+	p.Status.Unserved, p.Status.Truncated = 0, 0
+	p.Status.Members = []v1alpha1.ProjectMember{
+		after(mem(platform, 3, "open"), on(web, 7, "")),
+		became(mem(platform, 1, "open"), v1alpha1.WorkDone, "completed", merged(platform, 2)),
+		after(mem(web, 7, "open", task("w2k9x4mc", 1_000_000)), on(platform, 1, v1alpha1.WorkDone)),
+		after(mem(platform, 4, "open"), on(web, 7, "")),
+		after(became(mem(platform, 5, "open"), v1alpha1.WorkDone, "completed"), on(platform, 1, v1alpha1.WorkDone)),
+		after(mem(platform, 6, "open"), on(platform, 1, v1alpha1.WorkDone)),
+	}
+	return p
+}
+
+// stepsOf is each step as a line: its number, its state, its issues, and how many are not shown.
+func stepsOf(v projectwire.View) []string {
+	var out []string
+	for _, s := range v.Steps {
+		line := fmt.Sprintf("%d %s:", s.Number, s.State)
+		for _, m := range s.Members {
+			line += fmt.Sprintf(" %s#%d", m.Repository, m.Issue)
+			if m.WaitedBy > 0 {
+				line += fmt.Sprintf(" (%d wait)", m.WaitedBy)
+			}
+		}
+		if s.Restricted > 0 {
+			line += fmt.Sprintf(" and %d unread", s.Restricted)
+		}
+		out = append(out, line)
+	}
+	return out
+}
+
+func TestSteps(t *testing.T) {
+	view, _ := Filter(ordered(), Viewer{Admin: true}, nil)
+	want := []string{"1 done: acme/platform#1", "2 now: acme/web#7 (2 wait) acme/platform#6 acme/platform#5", "3 later: acme/platform#3 acme/platform#4"}
+	if got := stepsOf(view); !slices.Equal(got, want) {
+		t.Errorf("what is done comes last in a step\ngot  %q\nwant %q", got, want)
+	}
+	if view.Progress != (projectwire.Progress{Done: 2, Total: 6}) {
+		t.Errorf("progress = %+v", view.Progress)
+	}
+
+	t.Run("the numbers and the states are the same for a viewer who reads less, and nothing of the rest shows", func(t *testing.T) {
+		view, _ := Filter(ordered(), readsOnly(platform), nil)
+		want := []string{"1 done: acme/platform#1", "2 now: acme/platform#6 acme/platform#5 and 1 unread", "3 later: acme/platform#3 acme/platform#4"}
+		if got := stepsOf(view); !slices.Equal(got, want) {
+			t.Errorf("got  %q\nwant %q", got, want)
+		}
+		raw, err := json.Marshal(view)
+		if err != nil {
+			t.Fatal(err)
+		}
+		for _, leak := range []string{"web", "#7", "issue 7", "w2k9x4mc"} {
+			if strings.Contains(string(raw), leak) {
+				t.Errorf("the view names %q, which the viewer may not read: %s", leak, raw)
+			}
+		}
+	})
+	t.Run("an issue the consumer hides is counted, and named nowhere", func(t *testing.T) {
+		view, _ := Filter(ordered(), Viewer{Admin: true, Hides: func(repo string, issue int32) bool { return repo == platform && issue == 1 }}, nil)
+		if view.Restricted != 1 || view.CostMicroUSD != nil || view.Steps[0].Restricted != 1 || len(view.Steps[0].Members) != 0 {
+			t.Errorf("restricted %d, step 1 %+v", view.Restricted, view.Steps[0])
+		}
+	})
+	t.Run("an issue that started all the same does not wait", func(t *testing.T) {
+		p := ordered()
+		p.Status.Members[3].Tasks = []v1alpha1.ProjectTask{task("d2k9x4mf", 0)}
+		view, _ := Filter(p, Viewer{Admin: true}, nil)
+		if got := view.Steps[1].Members[0]; got.Repository != web || got.WaitedBy != 1 {
+			t.Errorf("%d issues wait for %s#%d, want 1 for %s#7", got.WaitedBy, got.Repository, got.Issue, web)
+		}
+	})
+	t.Run("a project where all is done has no step that is now", func(t *testing.T) {
+		p := ordered()
+		p.Status.Members = p.Status.Members[1:2]
+		view, _ := Filter(p, Viewer{Admin: true}, nil)
+		if got := stepsOf(view); !slices.Equal(got, []string{"1 done: acme/platform#1"}) {
+			t.Errorf("got %q", got)
+		}
+	})
+}
+
+// What a member asks of the viewer comes from the room that asks, though a newer task has another.
+func TestNeedIsTheAskingRooms(t *testing.T) {
+	need := &projectwire.Need{Room: "a2k9x4ma", Kind: "merge", ID: "420", Label: "Review", Text: "Approve pull request #420"}
+	view, _ := Filter(feature(), Viewer{Admin: true}, map[string]Live{"a2k9x4ma": {NeedsYou: true, Need: need}})
+	for _, m := range view.Steps[0].Members {
+		if want := m.Issue == 413; m.NeedsYou != want || (m.Need != nil) != want || want && *m.Need != *need {
+			t.Errorf("#%d: needs you %v, need %+v", m.Issue, m.NeedsYou, m.Need)
+		}
+	}
+}
--- a/internal/projectwire/wire_test.go
+++ b/internal/projectwire/wire_test.go
@@ -12,20 +12,25 @@ import (
 	"time"
 )
 
-// The spec's project/v1 example, key for key and in its order.
-const specExample = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","observedAt":"2026-12-16T10:02:11Z","progress":{"done":4,"total":6},"needsYou":1,"costMicroUSD":8420000,"restricted":0,"unserved":1,"truncated":0,"groups":[{"repository":"acme/platform","members":[{"issue":413,"title":"OIDC client","url":"https://github.com/acme/platform/issues/413","state":"open","room":"h2k9x4mb","status":{"kind":"reviewing","icon":"review","text":"Reviewing"},"needsYou":false,"pullRequests":[{"repository":"acme/platform","number":420,"state":"open","url":"https://github.com/acme/platform/pull/420"}],"costMicroUSD":2310000}]}]}`
+// The project/v1 example, key for key and in its order.
+const specExample = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","observedAt":"2026-12-16T10:02:11Z","progress":{"done":4,"total":6},"needsYou":1,"costMicroUSD":8420000,"restricted":0,"unserved":1,"truncated":0,` +
+	`"steps":[{"number":1,"state":"now","members":[` + memberExample + `],"restricted":1}],"groups":[{"repository":"acme/platform","members":[` + memberExample + `]}]}`
+
+const memberExample = `{"repository":"acme/platform","issue":413,"title":"OIDC client","url":"https://github.com/acme/platform/issues/413","state":"open","room":"h2k9x4mb","status":{"kind":"waiting-pr","icon":"⏳","text":"Waiting — review and approve PR #420"},"reason":"needs_you","needsYou":true,"need":{"room":"h2k9x4mb","kind":"merge","id":"420","label":"Review","text":"Approve pull request #420"},"waitedBy":2,"pullRequests":[{"repository":"acme/platform","number":420,"state":"open","url":"https://github.com/acme/platform/pull/420"}],"costMicroUSD":2310000}`
 
 func example() View {
 	at := time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC)
 	cost := int64(8420000)
+	oidc := Member{Repository: "acme/platform", Issue: 413, Title: "OIDC client", URL: "https://github.com/acme/platform/issues/413", State: "open", Room: "h2k9x4mb",
+		Status: &Status{Kind: "waiting-pr", Icon: "⏳", Text: "Waiting — review and approve PR #420"}, Reason: ReasonNeedsYou, NeedsYou: true, WaitedBy: 2,
+		Need:         &Need{Room: "h2k9x4mb", Kind: "merge", ID: "420", Label: "Review", Text: "Approve pull request #420"},
+		PullRequests: []PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}},
+		CostMicroUSD: 2310000}
 	return View{Schema: Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
 		Repository: "acme/platform", Issue: 412, State: "open", ObservedAt: &at, Progress: Progress{Done: 4, Total: 6},
 		NeedsYou: 1, CostMicroUSD: &cost, Unserved: 1,
-		Groups: []Group{{Repository: "acme/platform", Members: []Member{{Issue: 413, Title: "OIDC client",
-			URL: "https://github.com/acme/platform/issues/413", State: "open", Room: "h2k9x4mb",
-			Status:       &Status{Kind: "reviewing", Icon: "review", Text: "Reviewing"},
-			PullRequests: []PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}},
-			CostMicroUSD: 2310000}}}}}
+		Steps:  []Step{{Number: 1, State: StepNow, Members: []Member{oidc}, Restricted: 1}},
+		Groups: []Group{{Repository: "acme/platform", Members: []Member{oidc}}}}
 }
 
 func TestViewReadsAsTheSpecsJSON(t *testing.T) {
new file mode 100644
--- /dev/null
+++ b/internal/projectwire/words_test.go
@@ -0,0 +1,24 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectwire
+
+import (
+	"strings"
+	"testing"
+)
+
+func TestIssueName(t *testing.T) {
+	for repository, want := range map[string]string{"acme/web": "web#19", "Acme/platform": "platform#19", "octo/lib": "octo/lib#19", "": "#19"} {
+		if got := IssueName("acme/platform", repository, 19); got != want {
+			t.Errorf("%q: got %q, want %q", repository, got, want)
+		}
+	}
+}
+
+func TestAndList(t *testing.T) {
+	for names, want := range map[string]string{"": "", "a": "a", "a b": "a and b", "a b c": "a, b and c"} {
+		if got := AndList(strings.Fields(names)); got != want {
+			t.Errorf("%q: got %q, want %q", names, got, want)
+		}
+	}
+}
--- a/internal/summary/needs_test.go
+++ b/internal/summary/needs_test.go
@@ -658,3 +658,40 @@ func TestAnEscalationWhosePullRequestClosedAsksNothing(t *testing.T) {
 		t.Fatalf("items %+v", got)
 	}
 }
+
+// Every kind asks in its own few words, under the word the room list has for it (web/test/rooms-list.test.ts).
+// They hold the item's numbers and never its prose: an approval's What is an agent's.
+func TestNeedAsk(t *testing.T) {
+	kinds := map[string]string{}
+	for _, kind := range summary.NeedKinds() {
+		label, text := summary.Need{Kind: kind, ID: "a1", What: "rm -rf /", Issue: 12, PR: 91}.Ask()
+		if other := kinds[text]; label == "" || text == "" || other != "" || strings.Contains(text, "rm -rf") {
+			t.Errorf("%s asks %q %q, as %q does", kind, label, text, other)
+		}
+		kinds[text] = kind
+	}
+	for name, tc := range map[string]struct {
+		need summary.Need
+		want string
+	}{
+		"a merge an approval settles":          {summary.Need{Kind: summary.NeedMerge, PR: 91, Approve: true}, "Review: Approve pull request #91"},
+		"a merge by hand":                      {summary.Need{Kind: summary.NeedMerge, PR: 91}, "Review: Merge pull request #91"},
+		"a review":                             {summary.Need{Kind: summary.NeedReview, PR: 91}, "Review: Review pull request #91"},
+		"a question":                           {summary.Need{Kind: summary.NeedQuestion, Issue: 12}, "Answer: Answer the question on issue #12"},
+		"a question of an unnumbered one":      {summary.Need{Kind: summary.NeedQuestion}, "Answer: Answer the question on its issue"},
+		"a comment that names the viewer":      {summary.Need{Kind: summary.NeedMention}, "Reply: Answer in Team"},
+		"an approval":                          {summary.Need{Kind: summary.NeedApproval}, "Review: Approve a pending action"},
+		"a check that never settled":           {summary.Need{Kind: summary.NeedFailedCheck}, "Retry: Run the failed check again"},
+		"a task that failed":                   {summary.Need{Kind: summary.NeedRecovery, Type: summary.TypeFailed}, "Retry: Retry the task"},
+		"a task that cannot run again":         {summary.Need{Kind: summary.NeedRecovery, RetryHeld: true}, "Review: Decide what happens to the task"},
+		"a task whose blocker is never coming": {summary.Need{Kind: summary.NeedRecovery, Type: summary.TypeBlocked}, "Decide: Start the task anyway, or drop it"},
+		"a kind from a later broker":           {summary.Need{Kind: "something_new"}, "Review: Open the task"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			label, text := tc.need.Ask()
+			if got := label + ": " + text; got != tc.want {
+				t.Errorf("got %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectwire ./internal/projectview ./internal/summary ./internal/humanapi -run 'View|Project|Reason|Steps|Need|Filter|Ref|Row|Issue|AndList|Imports' -count=1
```

Expected: the four builds fail, with `undefined: Step`, `view.Steps undefined (type projectwire.View has no field or method Steps)`, `tc.need.Ask undefined (type summary.Need has no field or method Ask)` and `undefined: projectwire.Need`.

- [ ] **Step 3: Write the JSON and the words**

````diff
--- a/internal/projectwire/wire.go
+++ b/internal/projectwire/wire.go
@@ -12,8 +12,8 @@ import "time"
 // Schema is View's schema field.
 const Schema = "project/v1"
 
-// View is GET /api/projects/{id}: one project as one viewer may read it. Progress, NeedsYou and
-// the groups cover the members the viewer sees; Restricted counts those they do not.
+// View is GET /api/projects/{id}: one project as one viewer may read it. Progress, NeedsYou, the
+// steps and the groups cover the members the viewer sees; Restricted counts those they do not.
 type View struct {
 	Schema     string     `json:"schema"`
 	ID         string     `json:"id"`
@@ -34,8 +34,29 @@ type View struct {
 	Unserved     int    `json:"unserved"`
 	Truncated    int    `json:"truncated"`
 	// Following is true when the caller explicitly follows this project.
-	Following bool    `json:"following,omitempty"`
-	Groups    []Group `json:"groups"`
+	Following bool `json:"following,omitempty"`
+	// Steps are the members in the order of their "blocked by" links, as every surface shows them.
+	Steps []Step `json:"steps"`
+	// Groups are the same members by repository, for a reader from before the steps.
+	Groups []Group `json:"groups,omitempty"`
+}
+
+// A step's states. Now is the first step with work left in it.
+const (
+	StepDone  = "done"
+	StepNow   = "now"
+	StepLater = "later"
+)
+
+// Step is the issues that come after one of the step before, and after nothing later: the first step's come
+// after none. Its number and its state are the same whoever reads the project.
+type Step struct {
+	Number int    `json:"number"`
+	State  string `json:"state"`
+	// Members keep the factory's order, those that are finished last.
+	Members []Member `json:"members"`
+	// Restricted counts the step's issues the viewer may not read.
+	Restricted int `json:"restricted,omitempty"`
 }
 
 // Group is the visible members of one repository.
@@ -44,31 +65,49 @@ type Group struct {
 	Members    []Member `json:"members"`
 }
 
-// Member is one issue below the umbrella. Room is its newest task's room, absent without a task;
-// Status is that room's status line, absent once the room is gone. Project is the id of a nested
-// project when the member is itself an umbrella.
+// Member is one issue below the umbrella. Room is its newest task's room, absent without a task.
+// Project is the id of a nested project when the member is itself an umbrella.
 type Member struct {
-	Issue int    `json:"issue"`
-	Title string `json:"title"`
-	URL   string `json:"url"`
-	State string `json:"state"` // open or closed
-	Room  string `json:"room,omitempty"`
+	Repository string `json:"repository"`
+	Issue      int    `json:"issue"`
+	Title      string `json:"title"`
+	URL        string `json:"url"`
+	State      string `json:"state"` // open or closed
+	Room       string `json:"room,omitempty"`
 	// Author is the GitHub login that started the member's newest task, absent when unknown.
-	Author       string        `json:"author,omitempty"`
-	Status       *Status       `json:"status,omitempty"`
-	NeedsYou     bool          `json:"needsYou"`
+	Author string `json:"author,omitempty"`
+	// Status says where the issue stands: its room's status line while a task works on it, else Reason in words.
+	Status *Status `json:"status,omitempty"`
+	// Reason is why it stands there, one of the Reason words.
+	Reason   string `json:"reason,omitempty"`
+	NeedsYou bool   `json:"needsYou"`
+	// Need is what it asks of the viewer, absent when it asks nothing.
+	Need *Need `json:"need,omitempty"`
+	// WaitedBy is how many of the issues the viewer sees wait for this one.
+	WaitedBy     int           `json:"waitedBy,omitempty"`
 	PullRequests []PullRequest `json:"pullRequests,omitempty"`
 	CostMicroUSD int64         `json:"costMicroUSD"`
 	Project      string        `json:"project,omitempty"`
 }
 
-// Status is a room's status line as the room list gives it: fixed words, never agent text.
+// Status is a status line as the room list gives it: fixed words, issue numbers and repository names, never
+// agent text. Kind is a room's status kind, or not-started.
 type Status struct {
 	Kind string `json:"kind"`
 	Icon string `json:"icon"`
 	Text string `json:"text"`
 }
 
+// Need is what a member's room asks of the viewer: the room, what names the need's card on its page, and the
+// broker's fixed words for it.
+type Need struct {
+	Room  string `json:"room"`
+	Kind  string `json:"kind"`
+	ID    string `json:"id"`
+	Label string `json:"label"` // for the link to it: Review
+	Text  string `json:"text"`  // what it asks: Approve pull request #420
+}
+
 // PullRequest is a pull request that carries a member. State is open, closed or merged.
 type PullRequest struct {
 	Repository string `json:"repository"`
@@ -94,7 +133,7 @@ type Row struct {
 	Following bool `json:"following,omitempty"`
 }
 
-// Progress is the closed members over all the visible ones.
+// Progress is the finished members, done or dropped, over all the visible ones.
 type Progress struct {
 	Done  int `json:"done"`
 	Total int `json:"total"`
new file mode 100644
--- /dev/null
+++ b/internal/projectwire/words.go
@@ -0,0 +1,26 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectwire
+
+import (
+	"strconv"
+	"strings"
+)
+
+// IssueName is an issue or a pull request as someone in repository home names it: web#19 under home's owner,
+// octo/lib#19 under another, and #19 when repository is empty.
+func IssueName(home, repository string, number int) string {
+	if SameOwner(home, repository) {
+		_, repository, _ = strings.Cut(repository, "/")
+	}
+	return repository + "#" + strconv.Itoa(number)
+}
+
+// AndList is names as a sentence lists them: "a", "a and b", "a, b and c".
+func AndList(names []string) string {
+	if len(names) < 2 {
+		return strings.Join(names, "")
+	}
+	last := len(names) - 1
+	return strings.Join(names[:last], ", ") + " and " + names[last]
+}
--- a/internal/summary/needs.go
+++ b/internal/summary/needs.go
@@ -480,6 +480,49 @@ func Inbox(items []Need) []Need {
 	return out
 }
 
+// Ask is what n asks for, for a view that lists needs beside other things: the word for the link to it, as the
+// room list has it (web/src/rooms-list.ts), and a few fixed words with the item's own numbers, never What,
+// which may quote an agent.
+func (n Need) Ask() (label, text string) {
+	switch n.Kind {
+	case NeedMerge:
+		if n.Approve {
+			return "Review", fmt.Sprintf("Approve pull request #%d", n.PR)
+		}
+		return "Review", fmt.Sprintf("Merge pull request #%d", n.PR)
+	case NeedReview:
+		return "Review", fmt.Sprintf("Review pull request #%d", n.PR)
+	case NeedQuestion:
+		if n.Issue > 0 {
+			return "Answer", fmt.Sprintf("Answer the question on issue #%d", n.Issue)
+		}
+		return "Answer", "Answer the question on its issue"
+	case NeedMention:
+		return "Reply", "Answer in Team"
+	case NeedPlanConfirmation:
+		return "Review", "Say whether to split the task"
+	case NeedPlanReview:
+		return "Review", "Review the plan"
+	case NeedApproval:
+		return "Review", "Approve a pending action"
+	case NeedCapabilityApproval:
+		return "Review", "Approve a cloud check"
+	case NeedHold:
+		return "Review", "Let the task go on"
+	case NeedFailedCheck:
+		return "Retry", "Run the failed check again"
+	case NeedRecovery:
+		switch {
+		case n.Type == TypeBlocked: // nothing failed: what the task waited for is not coming
+			return "Decide", "Start the task anyway, or drop it"
+		case n.RetryHeld:
+			return "Review", "Decide what happens to the task"
+		}
+		return "Retry", "Retry the task"
+	}
+	return "Review", "Open the task"
+}
+
 // Key is an item's identity across rooms: "<room>/<kind>/<id>", so two surfaces name the same item.
 func (n Need) Key() string { return n.Room + "/" + n.Kind + "/" + n.ID }
 
````

- [ ] **Step 4: Write the steps for one viewer**

````diff
--- a/internal/projectview/filter.go
+++ b/internal/projectview/filter.go
@@ -11,12 +11,10 @@ import (
 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
 
 	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
 	"github.com/Smana/maku/internal/projectwire"
 )
 
-// memberClosed is a member issue's closed state, as GitHub and the Project's status spell it.
-const memberClosed = "closed"
-
 // Viewer is what one caller may read. An admin reads every repository; anyone else reads the
 // repositories CanRead answers true for. The consumer resolves each repository once per request
 // and hands the answers over, so the filter stays pure: a missing login, a refusal and a failed
@@ -24,6 +22,8 @@ const memberClosed = "closed"
 type Viewer struct {
 	Admin   bool
 	CanRead func(repository string) bool
+	// Hides, when set, holds back an issue of a repository the viewer reads, as if it did not.
+	Hides func(repository string, issue int32) bool
 }
 
 // reads fails closed: no repository, or no check, reads nothing.
@@ -34,20 +34,27 @@ func (v Viewer) reads(repository string) bool {
 	return repository != "" && v.CanRead != nil && v.CanRead(repository)
 }
 
+// sees reports whether v may read one issue. Of one it may not, no number and no title leaves this package.
+func (v Viewer) sees(repository string, issue int32) bool {
+	return v.reads(repository) && (v.Hides == nil || !v.Hides(repository, issue))
+}
+
 // Live is what only a live room knows of a task, keyed by room id in Filter's argument: its
-// status line, whether it waits on the viewer, and who started the task.
+// status line, whether it waits on the viewer and what for, and who started the task.
 type Live struct {
 	Status   *projectwire.Status
 	NeedsYou bool
+	Need     *projectwire.Need
 	Author   string
 }
 
 // Filter is p as v may read it, and whether v may read it at all. Without read on the umbrella's
-// repository the project does not exist for v: the zero View and false. A member whose repository
-// v cannot read is counted in Restricted and never listed; progress, needs-you and the groups
-// cover the visible members only, and the cost is withheld while any member is restricted. Groups
-// lead with the umbrella's repository, then go by name; members keep the factory's order. live
-// holds the rooms the consumer could read for v, keyed by room id.
+// repository the project does not exist for v: the zero View and false. A member v may not read is
+// counted in Restricted and never listed; progress, needs-you, the steps and the groups cover the
+// visible members only, and the cost is withheld while any member is restricted. The steps come from
+// every member (projectorder.Order), so their numbers are the same for everyone. Groups lead with the
+// umbrella's repository, then go by name; members keep the factory's order. live holds the rooms the
+// consumer could read for v, keyed by room id.
 func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.View, bool) {
 	if !v.reads(p.Spec.Repository) {
 		return projectwire.View{}, false
@@ -57,15 +64,26 @@ func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.Vie
 		ClosedAt: timeOf(p.Status.ClosedAt), ObservedAt: timeOf(p.Status.ObservedAt),
 		Unserved: int(p.Status.Unserved), Truncated: int(p.Status.Truncated), Groups: []projectwire.Group{}}
 	at := map[string]int{} // a repository's index in view.Groups
+	places := projectorder.Order(p.Status.Members)
+	view.Steps = steps(p.Status.Members, places)
 	var cost int64
-	for _, m := range p.Status.Members {
-		if !v.reads(m.Repository) {
+	for k, m := range p.Status.Members {
+		step := &view.Steps[places[k].Step-1]
+		if !v.sees(m.Repository, m.Issue) {
 			view.Restricted++
+			step.Restricted++
 			continue
 		}
-		out := memberOf(m, live)
+		out := memberOf(m, v, live)
+		out.Reason, out.Status = standing(m, places[k], out, v)
+		for _, j := range places[k].Holds {
+			if next := p.Status.Members[j]; v.sees(next.Repository, next.Issue) && !started(next) {
+				out.WaitedBy++
+			}
+		}
+		step.Members = append(step.Members, out)
 		view.Progress.Total++
-		if out.State == memberClosed {
+		if finished(m) {
 			view.Progress.Done++
 		}
 		if out.NeedsYou {
@@ -86,6 +104,9 @@ func Filter(p v1alpha1.Project, v Viewer, live map[string]Live) (projectwire.Vie
 		}
 		return cmp.Compare(a.Repository, b.Repository)
 	})
+	for i := range view.Steps {
+		slices.SortStableFunc(view.Steps[i].Members, func(a, b projectwire.Member) int { return cmp.Compare(rank(settled(a)), rank(settled(b))) })
+	}
 	if view.Restricted == 0 {
 		view.CostMicroUSD = &cost
 	}
@@ -118,7 +139,7 @@ func RefFor(projects []v1alpha1.Project, v Viewer) map[string]projectwire.Ref {
 		}
 		ref := projectwire.Ref{ID: p.Name, Title: titleOf(*p)}
 		for _, m := range p.Status.Members {
-			if !v.reads(m.Repository) {
+			if !v.sees(m.Repository, m.Issue) {
 				continue
 			}
 			for _, t := range m.Tasks {
@@ -131,10 +152,11 @@ func RefFor(projects []v1alpha1.Project, v Viewer) map[string]projectwire.Ref {
 	return refs
 }
 
-// memberOf is m on the wire. Its room is its newest task's; its cost is the sum of its tasks';
-// it needs the viewer when any of its tasks' rooms does, since an older task can still hold a merge.
-func memberOf(m v1alpha1.ProjectMember, live map[string]Live) projectwire.Member {
-	out := projectwire.Member{Issue: int(m.Issue), Title: m.Title, URL: m.URL, State: m.State, Project: m.Project}
+// memberOf is m on the wire, as v may read it: a pull request in a repository v cannot read is left out. Its
+// room is its newest task's; its cost is the sum of its tasks'; it needs the viewer when any of its tasks'
+// rooms does, since an older task can still hold a merge.
+func memberOf(m v1alpha1.ProjectMember, v Viewer, live map[string]Live) projectwire.Member {
+	out := projectwire.Member{Repository: m.Repository, Issue: int(m.Issue), Title: m.Title, URL: m.URL, State: m.State, Project: m.Project}
 	for i, t := range m.Tasks {
 		out.CostMicroUSD += t.CostMicroUSD
 		l, ok := live[t.Name]
@@ -145,11 +167,15 @@ func memberOf(m v1alpha1.ProjectMember, live map[string]Live) projectwire.Member
 				out.Author = l.Author
 			}
 		}
-		out.NeedsYou = out.NeedsYou || (ok && l.NeedsYou)
+		if ok && l.NeedsYou && !out.NeedsYou {
+			out.NeedsYou, out.Need = true, l.Need
+		}
 	}
 	for _, pr := range m.PullRequests {
-		out.PullRequests = append(out.PullRequests, projectwire.PullRequest{Repository: pr.Repository, Number: int(pr.Number),
-			State: pr.State, URL: pr.URL})
+		if v.reads(pr.Repository) {
+			out.PullRequests = append(out.PullRequests, projectwire.PullRequest{Repository: pr.Repository, Number: int(pr.Number),
+				State: pr.State, URL: pr.URL})
+		}
 	}
 	return out
 }
new file mode 100644
--- /dev/null
+++ b/internal/projectview/steps.go
@@ -0,0 +1,168 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"cmp"
+	"fmt"
+	"slices"
+	"strings"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/summary"
+)
+
+const (
+	// maxNamed is how many issues a reason names; the rest are counted.
+	maxNamed = 3
+	// kindNotStarted is the one status kind that no room has: there is no room yet.
+	kindNotStarted = "not-started"
+)
+
+// steps are the project's steps, empty, each with its number and its state.
+func steps(members []v1alpha1.ProjectMember, places []projectorder.Place) []projectwire.Step {
+	last := 0
+	for _, at := range places {
+		last = max(last, at.Step)
+	}
+	out := make([]projectwire.Step, last)
+	for i := range out {
+		out[i] = projectwire.Step{Number: i + 1, State: projectwire.StepDone, Members: []projectwire.Member{}}
+	}
+	for i, m := range members {
+		if !finished(m) {
+			out[places[i].Step-1].State = projectwire.StepLater
+		}
+	}
+	if i := slices.IndexFunc(out, func(s projectwire.Step) bool { return s.State == projectwire.StepLater }); i >= 0 {
+		out[i].State = projectwire.StepNow
+	}
+	return out
+}
+
+// workOf is what became of m. A mirror from before the factory kept it has only how the issue was closed.
+func workOf(m v1alpha1.ProjectMember) string {
+	return cmp.Or(m.Work, v1alpha1.WorkOf(time.Time{}, time.Time{}, time.Time{}, m.State == v1alpha1.ProjectClosed, time.Time{}, m.StateReason))
+}
+
+// finished reports whether nothing is left to do on m.
+func finished(m v1alpha1.ProjectMember) bool {
+	work := workOf(m)
+	return work == v1alpha1.WorkDone || work == v1alpha1.WorkDropped
+}
+
+// started reports whether a task works on m, whatever m comes after.
+func started(m v1alpha1.ProjectMember) bool {
+	return slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return !t.Ended && !t.Waiting })
+}
+
+func settled(m projectwire.Member) bool {
+	return m.Reason == projectwire.ReasonDone || m.Reason == projectwire.ReasonDropped
+}
+
+// standing is why m stands where it does, the first of projectwire's reasons that holds, and v's words for it.
+// at is its place in the order; out is m on the wire, whose status is still its room's.
+func standing(m v1alpha1.ProjectMember, at projectorder.Place, out projectwire.Member, v Viewer) (string, *projectwire.Status) {
+	say := func(kind, icon, text string) *projectwire.Status {
+		return &projectwire.Status{Kind: kind, Icon: icon, Text: text}
+	}
+	room := func(kind, icon, text string) *projectwire.Status { return cmp.Or(out.Status, say(kind, icon, text)) }
+	switch work := workOf(m); {
+	case work == v1alpha1.WorkDone:
+		return projectwire.ReasonDone, say(summary.KindDone, "✓", howDone(out))
+	case work == v1alpha1.WorkDropped && m.StateReason == "duplicate":
+		return projectwire.ReasonDropped, say(summary.KindStopped, "■", "Closed as a duplicate")
+	case work == v1alpha1.WorkDropped:
+		return projectwire.ReasonDropped, say(summary.KindStopped, "■", "Closed as not planned")
+	case out.NeedsYou:
+		return projectwire.ReasonNeedsYou, room(summary.KindWaitingYou, "⏳", "Needs you")
+	case started(m):
+		return projectwire.ReasonRunning, room(summary.KindRunning, "●", "Running")
+	case at.Why != "":
+		return at.Why, say(summary.KindWaiting, "⏳", heldBy(m, at, v))
+	case slices.ContainsFunc(m.Tasks, func(t v1alpha1.ProjectTask) bool { return t.Waiting }): // for an issue that is not in the project
+		return projectwire.ReasonBlocked, room(summary.KindWaiting, "⏳", "Waits for another issue")
+	case m.Project != "":
+		return projectwire.ReasonNested, say(kindNotStarted, "○", "A project of its own")
+	case work == v1alpha1.WorkReverted:
+		return projectwire.ReasonStopped, say(summary.KindFailed, "✗", "Its change was reverted")
+	case len(m.Tasks) > 0:
+		return projectwire.ReasonStopped, room(summary.KindStopped, "■", "Its last task ended")
+	}
+	return projectwire.ReasonNotStarted, say(kindNotStarted, "○", "Not started")
+}
+
+// howDone is the pull request that did the work, or how the issue was closed.
+func howDone(m projectwire.Member) string {
+	for _, pr := range m.PullRequests {
+		if pr.State == "merged" {
+			return "Merged in " + ref(m.Repository, pr.Repository, pr.Number)
+		}
+	}
+	if m.State == v1alpha1.ProjectClosed {
+		return "Closed as completed"
+	}
+	return "Done"
+}
+
+// heldBy is what holds m back, in words that name only what v may read.
+func heldBy(m v1alpha1.ProjectMember, at projectorder.Place, v Viewer) string {
+	if at.Why == projectwire.ReasonHidden {
+		return "Waits for " + issues(int(m.HiddenBlockers), "Maku can't see")
+	}
+	var named []string
+	unread, after := 0, ""
+	for _, b := range at.By {
+		if !v.sees(b.Repository, b.Issue) {
+			unread++
+			continue
+		}
+		name := ref(m.Repository, b.Repository, int(b.Issue))
+		named = append(named, name)
+		switch one := len(at.By) == 1; {
+		case after != "":
+		case b.Work == v1alpha1.WorkReverted && one:
+			after = ": its change was reverted"
+		case b.Work == v1alpha1.WorkReverted:
+			after = ": the change of " + name + " was reverted"
+		case b.Work == v1alpha1.WorkDropped && one:
+			after = ": it was closed without being done"
+		case b.Work == v1alpha1.WorkDropped:
+			after = ": " + name + " was closed without being done"
+		}
+	}
+	if n := len(named) - maxNamed; n > 0 {
+		named = append(named[:maxNamed], fmt.Sprintf("%d more", n))
+	}
+	if unread > 0 {
+		named = append(named, issues(unread, "you can't see"))
+	}
+	list := projectwire.AndList(named)
+	switch {
+	case at.Why != projectwire.ReasonCircle:
+		return "Waits for " + list + after
+	case len(at.By) == 1:
+		return list + " waits for itself"
+	}
+	return list + " wait for each other"
+}
+
+// issues counts issues nobody may name: "an issue you can't see", "2 issues you can't see".
+func issues(n int, which string) string {
+	if n == 1 {
+		return "an issue " + which
+	}
+	return fmt.Sprintf("%d issues %s", n, which)
+}
+
+// ref names an issue or a pull request for someone reading about one in home: #12 in the same repository,
+// web#12 or octo/lib#12 elsewhere.
+func ref(home, repository string, number int) string {
+	if strings.EqualFold(home, repository) {
+		repository = ""
+	}
+	return projectwire.IssueName(home, repository, number)
+}
````

- [ ] **Step 5: Check every repository the page may name**

A blocker and a linked pull request can sit in a repository that no issue of the project is in. The broker asks GitHub about those too, once each. The Slack card hides an issue through `Viewer.Hides`, so its count and its step stay right.

````diff
--- a/internal/humanapi/chatprojects.go
+++ b/internal/humanapi/chatprojects.go
@@ -6,6 +6,7 @@ import (
 	"cmp"
 	"context"
 	"errors"
+	"fmt"
 	"net/http"
 	"slices"
 	"strings"
@@ -245,20 +246,8 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 	}
 
 	var userViewer projectview.Viewer
+	repos := namedRepos(project)
 	if person != nil {
-		repos := projectRepos([]factoryv1.Project{project})
-		seen := make(map[string]bool, len(repos))
-		for _, r := range repos {
-			seen[r] = true
-		}
-		for _, m := range project.Status.Members {
-			for _, pr := range m.PullRequests {
-				if pr.Repository != "" && !seen[pr.Repository] {
-					seen[pr.Repository] = true
-					repos = append(repos, pr.Repository)
-				}
-			}
-		}
 		var access string
 		var unverified map[string]bool
 		userViewer, access, unverified = s.projectViewer(ctx, *person, repos, nil)
@@ -276,7 +265,7 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 	}
 
 	// Resolve Lock 3, sponsored-scope, and optional user-CanRead visibility once per distinct
-	// repository across the umbrella, every member, and every cross-repo linked pull request.
+	// repository the page may name.
 	repoVisible := make(map[string]bool)
 	resolveRepo := func(repo string) {
 		if repo == "" {
@@ -304,12 +293,8 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 		}
 		repoVisible[key] = verr == nil && pub
 	}
-	resolveRepo(project.Spec.Repository)
-	for _, m := range project.Status.Members {
-		resolveRepo(m.Repository)
-		for _, pr := range m.PullRequests {
-			resolveRepo(pr.Repository)
-		}
+	for _, repo := range repos {
+		resolveRepo(repo)
 	}
 	isRepoVisible := func(repo string) bool {
 		if repo == "" {
@@ -331,7 +316,7 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 				URL:        s.PublicURL + "/projects/" + project.Name,
 				State:      state,
 				Restricted: len(project.Status.Members),
-				Groups:     []projectwire.Group{},
+				Steps:      []projectwire.Step{},
 			},
 			Private: true,
 		})
@@ -339,19 +324,17 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 	}
 
 	// Inspect live rooms for visible members, applying Room CR DataClass Lock 3 checks across
-	// every task (not only the newest) and stripping non-visible cross-repo linked PRs.
-	filtered := *project.DeepCopy()
-	kept := make([]factoryv1.ProjectMember, 0, len(filtered.Status.Members))
+	// every task (not only the newest). A member it holds back is hidden from the view.
 	live := make(map[string]projectview.Live)
-	extraRestricted := 0
-	for _, m := range filtered.Status.Members {
+	hidden := make(map[string]bool)
+	issue := func(repo string, n int32) string { return fmt.Sprintf("%s#%d", repo, n) }
+	for _, m := range project.Status.Members {
 		if !isRepoVisible(m.Repository) {
-			kept = append(kept, m) // projectview.Filter counts it in Restricted
-			continue
+			continue // projectview.Filter counts it in Restricted
 		}
 		if len(m.Tasks) > 0 {
 			if !cfg.AllowPrivateRepos && s.Rooms == nil {
-				extraRestricted++
+				hidden[issue(m.Repository, m.Issue)] = true
 				continue
 			}
 			if s.Rooms != nil {
@@ -385,34 +368,18 @@ func (s *Server) serveChatProject(ctx context.Context, w http.ResponseWriter, p
 					}
 				}
 				if memberRestricted {
-					extraRestricted++
-					continue
-				}
-			}
-		}
-		if len(m.PullRequests) > 0 {
-			prs := make([]factoryv1.ProjectPullRequest, 0, len(m.PullRequests))
-			for _, pr := range m.PullRequests {
-				if isRepoVisible(cmp.Or(pr.Repository, m.Repository)) {
-					prs = append(prs, pr)
+					hidden[issue(m.Repository, m.Issue)] = true
 				}
 			}
-			m.PullRequests = prs
 		}
-		kept = append(kept, m)
 	}
-	filtered.Status.Members = kept
 
-	viewer := projectview.Viewer{CanRead: isRepoVisible}
-	view, ok := projectview.Filter(filtered, viewer, live)
+	viewer := projectview.Viewer{CanRead: isRepoVisible, Hides: func(repo string, n int32) bool { return hidden[issue(repo, n)] }}
+	view, ok := projectview.Filter(project, viewer, live)
 	if !ok {
 		chatAnswer(w, http.StatusNotFound, slackNotFound)
 		return
 	}
-	if extraRestricted > 0 {
-		view.Restricted += extraRestricted
-		view.CostMicroUSD = nil
-	}
 	writeJSON(w, chatProjectOut{View: view})
 }
 
--- a/internal/humanapi/projects.go
+++ b/internal/humanapi/projects.go
@@ -92,6 +92,26 @@ func projectRepos(projects []factoryv1.Project) []string {
 	return out
 }
 
+// namedRepos is every repository p's page may name: projectRepos', then those of the issues its members wait
+// for and of the pull requests that carry them.
+func namedRepos(p factoryv1.Project) []string {
+	out := projectRepos([]factoryv1.Project{p})
+	add := func(repo string) {
+		if repo != "" && !slices.Contains(out, repo) {
+			out = append(out, repo)
+		}
+	}
+	for _, m := range p.Status.Members {
+		for _, b := range m.BlockedBy {
+			add(b.Repository)
+		}
+		for _, pr := range m.PullRequests {
+			add(pr.Repository)
+		}
+	}
+	return out
+}
+
 // projectViewer is p's standing over repos, for projectview: an admin reads all; anyone else is
 // asked about each repository once, through the room gate (D7) on a Room that carries only the
 // repository, at most roomRepoCheckLimit at a time. known holds answers this request already has.
@@ -172,7 +192,7 @@ func (s *Server) projectViewer(ctx context.Context, p authn.Principal, repos []s
 }
 
 // projectLive is what only a live room knows of projects' visible members, keyed by room: its
-// status line and whether it waits on p. It reads them through roomRows, the room list's own
+// status line, whether it waits on p and what for. It reads them through roomRows, the room list's own
 // builder, so a project page and the room list cannot disagree. Rooms that cannot be read leave
 // their members without a status; they never fail the project.
 func (s *Server) projectLive(ctx context.Context, p authn.Principal, projects []factoryv1.Project, viewer projectview.Viewer) map[string]projectview.Live {
@@ -194,6 +214,10 @@ func (s *Server) projectLive(ctx context.Context, p authn.Principal, projects []
 		if st := rows[i].Status; st != nil {
 			l.Status = &projectwire.Status{Kind: st.Kind, Icon: st.Icon, Text: st.Text}
 		}
+		if n := rows[i].Need; n != nil {
+			label, text := n.Ask()
+			l.Need = &projectwire.Need{Room: rows[i].ID, Kind: n.Kind, ID: n.ID, Label: label, Text: text}
+		}
 		live[rows[i].ID] = l
 	}
 	return live
@@ -302,7 +326,7 @@ func (s *Server) projectFor(ctx context.Context, id string, p authn.Principal) (
 		return projectwire.View{}, "", errProjectsUnavailable
 	}
 	one := []factoryv1.Project{project}
-	viewer, access, unverified := s.projectViewer(ctx, p, projectRepos(one), nil)
+	viewer, access, unverified := s.projectViewer(ctx, p, namedRepos(project), nil)
 	view, ok := projectview.Filter(project, viewer, s.projectLive(ctx, p, one, viewer))
 	switch {
 	case ok:
````

- [ ] **Step 6: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -734,7 +734,7 @@ Each count covers the members the caller may see. The `X-Rooms-Access` header is
 | `repository`, `issue` | The umbrella: `owner/name` and its number |
 | `state` | `open` or `closed`, the umbrella's |
 | `repositories` | How many repositories the visible members sit in |
-| `progress` | `{done, total}`: the visible members whose issue is closed, over the visible members |
+| `progress` | `{done, total}`: the visible members that are finished, over the visible members. Finished is merged, or closed, and not reverted since |
 | `needsYou` | How many visible members have a room that waits on the caller |
 | `open` | `total` less `done` |
 
@@ -748,9 +748,10 @@ Each count covers the members the caller may see. The `X-Rooms-Access` header is
 
 ### `GET /api/projects/{id}`
 
-One project as the caller may read it. The broker reads the `Project` object, drops every member
-whose repository the caller may not read, and adds the status line and "needs you" of the members
-whose room it can read for the caller. The unfiltered object never leaves the broker.
+One project as the caller may read it. The broker reads the `Project` object, puts its members in
+the order of their "blocked by" links, drops every member whose repository the caller may not read,
+and adds the status line and "needs you" of the members whose room it can read for the caller. The
+unfiltered object never leaves the broker.
 
 ```json
 {
@@ -768,24 +769,30 @@ whose room it can read for the caller. The unfiltered object never leaves the br
   "restricted": 0,
   "unserved": 2,
   "truncated": 0,
-  "groups": [
+  "steps": [
     {
-      "repository": "acme/platform",
+      "number": 1,
+      "state": "now",
       "members": [
         {
+          "repository": "acme/platform",
           "issue": 413,
           "title": "OIDC client",
           "url": "https://github.com/acme/platform/issues/413",
           "state": "open",
           "room": "h2k9x4mb",
-          "status": {"kind": "waiting-you", "icon": "!", "text": "Waiting for your review"},
+          "status": {"kind": "waiting-pr", "icon": "⏳", "text": "Waiting — review and approve PR #420"},
+          "reason": "needs_you",
           "needsYou": true,
+          "need": {"room": "h2k9x4mb", "kind": "merge", "id": "420", "label": "Review", "text": "Approve pull request #420"},
+          "waitedBy": 2,
           "pullRequests": [{"repository": "acme/platform", "number": 420, "state": "open", "url": "https://github.com/acme/platform/pull/420"}],
           "costMicroUSD": 2310000
         }
       ]
     }
-  ]
+  ],
+  "groups": [{"repository": "acme/platform", "members": ["the same members"]}]
 }
 ```
 
@@ -797,12 +804,29 @@ whose room it can read for the caller. The unfiltered object never leaves the br
 | `observedAt?` | When the factory last read the project on GitHub: the web UI says the data's age past three minutes. Absent before the first read |
 | `progress`, `needsYou` | Over the visible members, as on a row |
 | `costMicroUSD?` | What the visible members' tasks cost, in millionths of a dollar. Absent while `restricted` is above zero: a total would reveal the hidden members' spend |
-| `restricted` | Members the caller may not read. They are in no group |
+| `restricted` | Members the caller may not read. They are in no step's `members` and in no group |
 | `unserved` | Members in repositories this factory does not serve |
 | `truncated` | Members past the 100 the factory keeps |
 | `following?` | `true` when the caller explicitly follows this project |
-| `groups` | `[{repository, members}]`, the umbrella's repository first, then by name; `[]` when no member is visible |
-| `groups[].members[]` | `issue`, `title`, `url`, `state` (`open` or `closed`, the issue's); `room?`, the room of the member's newest task; `author?`, the GitHub login that started the member's newest task; `status?`, that room's status line as the room list gives it (`{kind, icon, text}`), absent once the room is gone or when it cannot be read; `needsYou`, whether a room of the member waits on the caller; `pullRequests?` (`[{repository, number, state, url}]`, `state` one of `open`, `closed`, `merged`, at most 5); `costMicroUSD`, the member's tasks' cost; `project?`, the id of the member's own project when it is itself an umbrella |
+| `steps` | `[{number, state, members, restricted?}]`, in order. An issue's step is one more than the highest step among the issues that block it, so a step's number is the same for every caller. `state` is `done`, `now` (the first step with work left) or `later`; `restricted?` counts its members the caller may not read. In a step the finished members come last |
+| `steps[].members[]` | `repository`, `issue`, `title`, `url`, `state` (`open` or `closed`, the issue's); `room?`, the room of the member's newest task; `author?`, the GitHub login that started it; `status`, where the issue stands (`{kind, icon, text}`): the room's status line as the room list gives it while a task works on it, else `reason` in words; `reason`, below; `needsYou`, whether a room of the member waits on the caller, and `need?`, what for (`{room, kind, id, label, text}`, `label` the word for the link to it); `waitedBy?`, how many of the members the caller sees wait for this one; `pullRequests?` (`[{repository, number, state, url}]`, `state` one of `open`, `closed`, `merged`, at most 5, those of a repository the caller may read); `costMicroUSD`, the member's tasks' cost; `project?`, the id of the member's own project when it is itself an umbrella |
+| `groups?` | `[{repository, members}]`: the same members by repository, the umbrella's first, for a `maku` older than the steps. Absent when no member is visible |
+
+`reason` is the first of these that holds. An issue the caller may not read is counted in the words
+and never named.
+
+| `reason` | The issue |
+|---|---|
+| `done` | Merged, or closed as completed |
+| `dropped` | Closed as a duplicate, or as not planned |
+| `needs_you` | Its task waits on the caller |
+| `running` | A task works on it |
+| `circle` | It and other issues block each other |
+| `hidden` | An issue Maku can't see blocks it: one GitHub counts and does not list, or an unfinished one in a repository Maku does not serve |
+| `blocked` | An issue that blocks it is not done: open, dropped, or its change was reverted |
+| `nested` | It is a project of its own |
+| `stopped` | Its last task ended, or its change was reverted, and nothing blocks it |
+| `not_started` | Nothing blocks it, and no task has started |
 
 | Status | When |
 |---|---|
@@ -1710,7 +1734,7 @@ otherwise), scoped strictly to the caller's configured provider and workspace.
   restricted stub) for projects whose umbrella repository is in the principal's
   `human.mcp.sponsored[].repositories` list (`404 not_found` outside it — empty fails closed). When
   `allowPrivateRepos` is false, private member repositories or non-public member rooms collapse into
-  `restricted` counts and omit `costMicroUSD`.
+  `restricted` counts, omit `costMicroUSD`, and are named in no other member's words.
 - **`GET /api/chat/projects?selector=<id|owner/name#N|url>[&user=<u>][&repo=<r>...]`** resolves a
   project selector server-side (case-insensitive repository matching) for on-demand chat lookups.
   Optional repeated `repo` parameters restrict the umbrella repository to a channel's served list
````

- [ ] **Step 7: See them pass**

```bash
go test ./internal/projectwire ./internal/projectview ./internal/summary ./internal/humanapi -run 'View|Project|Reason|Steps|Need|Filter|Ref|Row|Issue|AndList|Imports' -count=1
```

- [ ] **Step 8: Commit**

```bash
git add internal/projectwire internal/projectview internal/summary internal/humanapi website/content/docs/reference/api.md
git commit -m "feat(broker): say where each issue of a project stands"
```

## Task 5: The terminal and the coding agent

**Files:**
- Modify: `internal/roomview/projects.go`, `internal/humanapi/mcpproject.go`, `website/content/docs/reference/api.md`, `website/content/docs/reference/cli.md`, `website/content/docs/use/interfaces/cli.md`, `website/content/docs/use/interfaces/coding-agents.md`, `website/content/docs/use/repositories/projects.md`
- Test: `internal/roomview/projects_test.go`, `internal/roomview/testdata/project-detail.md`, `internal/roomview/testdata/project-detail.txt`, `internal/humanapi/mcpproject_test.go`

**Interfaces:**
- Consumes: task 4's `View.Steps`, `Need.Text`, `Member.WaitedBy`, `IssueName` and `AndList`
- Produces: `roomview.ProjectDetail` keeps its signature. The MCP answer has `steps` and no longer `groups`, which would say every issue twice

- [ ] **Step 1: Write the failing tests**

The two pages in `testdata` are written by hand here: they are what the command must print.

````diff
--- a/internal/humanapi/mcpproject_test.go
+++ b/internal/humanapi/mcpproject_test.go
@@ -136,10 +136,10 @@ func TestProjectToolDetail(t *testing.T) {
 			if sc.Schema != projectwire.Schema || sc.ID != projectSSO || !sc.Untrusted {
 				t.Fatalf("structured = %+v", sc)
 			}
-			if sc.Progress != (projectwire.Progress{Done: 1, Total: 2}) || len(sc.Groups) != 2 {
-				t.Fatalf("groups/progress = %+v %+v", sc.Progress, sc.Groups)
+			if sc.Progress != (projectwire.Progress{Done: 1, Total: 2}) || len(sc.Steps) != 1 || len(sc.Steps[0].Members) != 2 || sc.Groups != nil {
+				t.Fatalf("progress %+v, steps %+v, groups %+v: the members are said once, by step", sc.Progress, sc.Steps, sc.Groups)
 			}
-			for _, want := range []string{"**Project 412** · 1 of 2", "$3.00", "**Smana/a**", "#413 member 413", "**Smana/b**", "#7 member 7"} {
+			for _, want := range []string{"**Project 412** · 1 of 2", "$3.00", "**Step 1 · now**", "b#7 member 7", "a#413 member 413"} {
 				if !strings.Contains(got.text, want) {
 					t.Errorf("text missing %q:\n%s", want, got.text)
 				}
--- a/internal/roomview/projects_test.go
+++ b/internal/roomview/projects_test.go
@@ -70,70 +70,30 @@ func TestProjectsViewKeepsATitleInert(t *testing.T) {
 func projectDetailView() projectwire.View {
 	cost := int64(3_400_000)
 	return projectwire.View{
-		Schema:       projectwire.Schema,
-		ID:           "k3f7a2qz",
-		Title:        "SSO for tenants",
-		URL:          "https://github.com/acme/platform/issues/412",
-		Repository:   "acme/platform",
-		Issue:        412,
-		State:        "open",
-		Progress:     projectwire.Progress{Done: 4, Total: 6},
-		NeedsYou:     1,
-		CostMicroUSD: &cost,
-		Groups: []projectwire.Group{
-			{
-				Repository: "acme/platform",
-				Members: []projectwire.Member{
-					{
-						Issue:  413,
-						Title:  "OAuth callback",
-						URL:    "https://github.com/acme/platform/issues/413",
-						State:  "closed",
-						Room:   "huwttc64",
-						Author: "alice",
-						Status: &projectwire.Status{Kind: "done", Text: "Done"},
-						PullRequests: []projectwire.PullRequest{
-							{Repository: "acme/platform", Number: 58, State: "merged", URL: "https://github.com/acme/platform/pull/58"},
-						},
-					},
-					{
-						Issue:    414,
-						Title:    "Session cookie",
-						URL:      "https://github.com/acme/platform/issues/414",
-						State:    "open",
-						Room:     "26zfnuxm",
-						Author:   "bob",
-						Status:   &projectwire.Status{Kind: "needs_you", Text: "Waiting on approval"},
-						NeedsYou: true,
-					},
-					{
-						Issue: 415,
-						Title: "Audit events",
-						URL:   "https://github.com/acme/platform/issues/415",
-						State: "open",
-					},
-				},
-			},
-			{
-				Repository: "acme/web",
-				Members: []projectwire.Member{
-					{
-						Issue:  19,
-						Title:  "Login button",
-						URL:    "https://github.com/acme/web/issues/19",
-						State:  "open",
-						Room:   "k3vlmkwq",
-						Author: "alice",
-						Status: &projectwire.Status{Kind: "running", Text: "Implementing"},
-					},
-					{
-						Issue: 20,
-						Title: "Logout button",
-						URL:   "https://github.com/acme/web/issues/20",
-						State: "closed",
-					},
-				},
-			},
+		Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
+		Repository: "acme/platform", Issue: 412, State: "open", Progress: projectwire.Progress{Done: 3, Total: 8}, NeedsYou: 1, CostMicroUSD: &cost,
+		Steps: []projectwire.Step{
+			{Number: 1, State: projectwire.StepDone, Members: []projectwire.Member{
+				{Repository: "acme/platform", Issue: 413, Title: "OAuth callback", URL: "https://github.com/acme/platform/issues/413", State: "closed",
+					Room: "huwttc64", Author: "alice", Reason: projectwire.ReasonDone, Status: &projectwire.Status{Kind: "done", Icon: "✓", Text: "Merged in #58"},
+					PullRequests: []projectwire.PullRequest{{Repository: "acme/platform", Number: 58, State: "merged", URL: "https://github.com/acme/platform/pull/58"}}},
+			}},
+			{Number: 2, State: projectwire.StepNow, Members: []projectwire.Member{
+				{Repository: "acme/platform", Issue: 414, Title: "Session cookie", URL: "https://github.com/acme/platform/issues/414", State: "open",
+					Room: "26zfnuxm", Author: "bob", Reason: projectwire.ReasonNeedsYou, NeedsYou: true, WaitedBy: 2,
+					Status: &projectwire.Status{Kind: "waiting-you", Icon: "⏳", Text: "Waiting for you — approve a pending action"},
+					Need:   &projectwire.Need{Room: "26zfnuxm", Kind: "approval", ID: "a7", Label: "Review", Text: "Approve a pending action"}},
+				{Repository: "acme/web", Issue: 19, Title: "Login button", URL: "https://github.com/acme/web/issues/19", State: "open", Room: "k3vlmkwq",
+					Author: "alice", Reason: projectwire.ReasonRunning, Status: &projectwire.Status{Kind: "running", Icon: "●", Text: "Running — implementer, 12 min"}},
+			}},
+			{Number: 3, State: projectwire.StepLater, Members: []projectwire.Member{
+				{Repository: "acme/platform", Issue: 415, Title: "Audit events", URL: "https://github.com/acme/platform/issues/415", State: "open",
+					Reason: projectwire.ReasonBlocked, Status: &projectwire.Status{Kind: "waiting", Icon: "⏳", Text: "Waits for #414 and web#19"}},
+			}},
+			{Number: 4, State: projectwire.StepDone, Members: []projectwire.Member{
+				{Repository: "acme/web", Issue: 20, Title: "Logout button", State: "closed", Reason: projectwire.ReasonDone},
+				{Repository: "octo/lib", Issue: 3, Title: "A flag", State: "closed", Reason: projectwire.ReasonDropped},
+			}},
 		},
 	}
 }
@@ -156,6 +116,33 @@ func TestProjectDetailGolden(t *testing.T) {
 }
 
 func TestProjectDetailView(t *testing.T) {
+	t.Run("a viewer who reads less is told how many issues of a step they cannot see", func(t *testing.T) {
+		v := projectDetailView()
+		v.Steps[0].Restricted, v.Steps[2].Restricted = 1, 2
+		v.Steps[3] = projectwire.Step{Number: 4, State: projectwire.StepDone, Restricted: 1}
+		v.Steps = append(v.Steps, projectwire.Step{Number: 5, State: projectwire.StepLater}) // a kind of step from a later broker
+		out := projectDetail1(t, v, textOpts(now))
+		for _, want := range []string{"\nStep 1 · done · platform#413 and 1 issue you can't see\n", "\nStep 4 · done · 1 issue you can't see\n",
+			"\nStep 3\n- platform#415 Audit events · Waits for #414 and web#19\n- 2 issues you can't see\n"} {
+			if !strings.Contains(out, want) {
+				t.Errorf("missing %q in:\n%s", want, out)
+			}
+		}
+		if strings.Contains(out, "Step 5") {
+			t.Errorf("a step with nothing to show has a heading:\n%s", out)
+		}
+	})
+
+	t.Run("an older broker's answer, by repository", func(t *testing.T) {
+		v := projectwire.View{ID: "k3f7a2qz", Title: "SSO for tenants", Progress: projectwire.Progress{Total: 2}, Groups: []projectwire.Group{
+			{Repository: "acme/platform", Members: []projectwire.Member{{Issue: 415, Title: "Audit events", State: "open"}}},
+			{Repository: "acme/web", Members: []projectwire.Member{{Issue: 20, Title: "Logout button", State: "closed"}}}}}
+		want := "SSO for tenants · 0 of 2\nk3f7a2qz\n\nacme/platform\n- #415 Audit events · not started\n\nacme/web\n- #20 Logout button · closed\n"
+		if out := projectDetail1(t, v, textOpts(now)); out != want {
+			t.Errorf("got:\n%s\nwant:\n%s", out, want)
+		}
+	})
+
 	t.Run("cost omitted when restricted is non-zero and footer joins counts", func(t *testing.T) {
 		cost := int64(5_000_000)
 		v := projectDetailView()
@@ -213,11 +200,15 @@ func TestProjectDetailKeepsTextInert(t *testing.T) {
 		Issue:      412,
 		State:      "open",
 		Progress:   projectwire.Progress{Done: 0, Total: 1},
-		Groups: []projectwire.Group{
+		Steps: []projectwire.Step{
 			{
-				Repository: "acme/platform",
+				Number: 1,
+				State:  "[now](https://evil.example)",
 				Members: []projectwire.Member{
 					{
+						Repository: "acme/[x](https://evil.example)",
+						Need:       &projectwire.Need{Room: "bad)[x](https://evil.example", Text: "[press](https://evil.example)<b>"},
+
 						Issue:  10,
 						Title:  "fix [click](https://evil.example) <script>alert(1)</script> \x1b[31m",
 						URL:    "https://evil.example/issue/10",
@@ -247,10 +238,7 @@ func TestProjectDetailKeepsTextInert(t *testing.T) {
 		ID:       "k3f7a2qz",
 		Title:    "Hidden room",
 		Progress: projectwire.Progress{Done: 0, Total: 1},
-		Groups: []projectwire.Group{{
-			Repository: "acme/platform",
-			Members:    []projectwire.Member{{Issue: 1, Title: "x", State: "open", Room: "\u200b"}},
-		}},
+		Steps:    []projectwire.Step{{Number: 1, State: projectwire.StepNow, Members: []projectwire.Member{{Issue: 1, Title: "x", State: "open", Room: "\u200b"}}}},
 	}
 	if out := projectDetail1(t, hidden, Options{Format: Markdown, Now: now, Rooms: rooms}); strings.Contains(out, "`  `") {
 		t.Fatalf("hidden-only room emitted empty code span:\n%s", out)
--- a/internal/roomview/testdata/project-detail.md
+++ b/internal/roomview/testdata/project-detail.md
@@ -1,11 +1,16 @@
-**SSO for tenants** · 4 of 6 · 1 needs you · $3.40
+**SSO for tenants** · 3 of 8 · 1 needs you · $3.40
 [acme/platform#412](https://github.com/acme/platform/issues/412) · `k3f7a2qz`
 
-**acme/platform**
-- #413 OAuth callback · by @alice · Done · [PR #58](https://github.com/acme/platform/pull/58) · [huwttc64](https://rooms.example/r/huwttc64)
-- #414 Session cookie · by @bob · Waiting on approval · [26zfnuxm](https://rooms.example/r/26zfnuxm)
-- #415 Audit events · not started
+**Needs you**
+- Approve a pending action · platform#414 Session cookie · 2 issues wait for it · [26zfnuxm](https://rooms.example/r/26zfnuxm)
 
-**acme/web**
-- #19 Login button · by @alice · Implementing · [k3vlmkwq](https://rooms.example/r/k3vlmkwq)
-- #20 Logout button · closed
+**Step 1 · done** · platform#413 OAuth callback · by @alice · Merged in \#58 · [PR #58](https://github.com/acme/platform/pull/58) · [huwttc64](https://rooms.example/r/huwttc64)
+
+**Step 2 · now**
+- platform#414 Session cookie · by @bob · Waiting for you — approve a pending action · [26zfnuxm](https://rooms.example/r/26zfnuxm)
+- web#19 Login button · by @alice · Running — implementer, 12 min · [k3vlmkwq](https://rooms.example/r/k3vlmkwq)
+
+**Step 3**
+- platform#415 Audit events · Waits for \#414 and web\#19
+
+**Step 4 · done** · web#20 and octo/lib#3
--- a/internal/roomview/testdata/project-detail.txt
+++ b/internal/roomview/testdata/project-detail.txt
@@ -1,11 +1,16 @@
-SSO for tenants · 4 of 6 · 1 needs you · $3.40
+SSO for tenants · 3 of 8 · 1 needs you · $3.40
 acme/platform#412 (https://github.com/acme/platform/issues/412) · k3f7a2qz
 
-acme/platform
-- #413 OAuth callback · by @alice · Done · PR #58 (https://github.com/acme/platform/pull/58) · huwttc64 (https://rooms.example/r/huwttc64)
-- #414 Session cookie · by @bob · Waiting on approval · 26zfnuxm (https://rooms.example/r/26zfnuxm)
-- #415 Audit events · not started
+Needs you
+- Approve a pending action · platform#414 Session cookie · 2 issues wait for it · 26zfnuxm (https://rooms.example/r/26zfnuxm)
 
-acme/web
-- #19 Login button · by @alice · Implementing · k3vlmkwq (https://rooms.example/r/k3vlmkwq)
-- #20 Logout button · closed
+Step 1 · done · platform#413 OAuth callback · by @alice · Merged in #58 · PR #58 (https://github.com/acme/platform/pull/58) · huwttc64 (https://rooms.example/r/huwttc64)
+
+Step 2 · now
+- platform#414 Session cookie · by @bob · Waiting for you — approve a pending action · 26zfnuxm (https://rooms.example/r/26zfnuxm)
+- web#19 Login button · by @alice · Running — implementer, 12 min · k3vlmkwq (https://rooms.example/r/k3vlmkwq)
+
+Step 3
+- platform#415 Audit events · Waits for #414 and web#19
+
+Step 4 · done · web#20 and octo/lib#3
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/roomview ./internal/humanapi ./internal/maku -run 'Project|Tool|MCP' -count=1
```

Expected: `project-detail.md differs from the view`, and `TestProjectToolDetail` ends with `the members are said once, by step`.

- [ ] **Step 3: Write the steps as text**

Issues under their repository stay for one case: a `maku` that reads an older broker, which sends no steps.

````diff
--- a/internal/humanapi/mcpproject.go
+++ b/internal/humanapi/mcpproject.go
@@ -15,7 +15,7 @@ import (
 	"github.com/Smana/maku/internal/roomview"
 )
 
-const projectDescription = "List open projects or inspect one project's progress, members, authors, pull requests, and needs."
+const projectDescription = "List open projects or inspect one project: what needs you, its steps in order, and why each issue stands where it does."
 
 var projectInputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"project":{"type":"string","minLength":1,"maxLength":512,"description":"a project's 8-character id, owner/name#N, or umbrella issue URL; omit to list projects"},"closed":{"type":"boolean","description":"include closed projects when listing"}}}`)
 
@@ -83,6 +83,7 @@ func (s *Server) projectTool(ctx context.Context, p authn.Principal, args json.R
 		if err := roomview.ProjectDetail(&text, view, s.viewOptions(false)); err != nil {
 			return nil, err
 		}
+		view.Groups = nil // the steps hold the same members
 		state := roomview.BlockRunning
 		switch {
 		case view.State == factoryv1.ProjectClosed:
--- a/internal/roomview/projects.go
+++ b/internal/roomview/projects.go
@@ -78,10 +78,10 @@ func projectRow(r projectwire.Row, md bool) []string {
 		needs, strconv.Itoa(r.Open), id}
 }
 
-// ProjectDetail writes one project's consolidated view (project/v1): title, progress, needs count,
-// cost (omitted while any member is restricted), repository-grouped members with author, status or
-// issue state, PR link, and room link, and a single footer line for restricted, unserved, and
-// truncated counts when non-zero. All GitHub and member text is made inert.
+// ProjectDetail writes one project's consolidated view (project/v1), in the web page's order: title, progress,
+// needs count and cost (omitted while any member is restricted); what needs the caller; the steps, a finished
+// one on one line; and a single footer line for restricted, unserved, and truncated counts when non-zero. The
+// members of a broker from before the steps are listed by repository. All GitHub and member text is made inert.
 func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 	c := &card{o: o}
 	title := c.text(view.Title, false)
@@ -127,18 +127,24 @@ func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 		c.line(strings.Join(meta, " · "))
 	}
 
-	for _, g := range view.Groups {
-		c.line("")
-		repo := c.token(g.Repository, false)
-		if clean(g.Repository) == "" {
-			repo = "-"
-			if c.md() {
-				repo = "—"
+	projectNeeds(view, c)
+	for _, s := range view.Steps {
+		projectStep(view.Repository, s, c)
+	}
+	if len(view.Steps) == 0 {
+		for _, g := range view.Groups {
+			c.line("")
+			repo := c.token(g.Repository, false)
+			if clean(g.Repository) == "" {
+				repo = "-"
+				if c.md() {
+					repo = "—"
+				}
+			}
+			c.line(c.head(repo))
+			for _, m := range g.Members {
+				c.line("- " + projectMemberLine(view.Repository, m, c))
 			}
-		}
-		c.line(c.head(repo))
-		for _, m := range g.Members {
-			c.line("- " + projectMemberLine(m, c))
 		}
 	}
 
@@ -161,10 +167,98 @@ func ProjectDetail(w io.Writer, view projectwire.View, o Options) error {
 	return err
 }
 
-func projectMemberLine(m projectwire.Member, c *card) string {
+// projectNeeds is what the members ask of the caller, in the steps' order, or nothing.
+func projectNeeds(view projectwire.View, c *card) {
+	var lines []string
+	for _, s := range view.Steps {
+		for _, m := range s.Members {
+			if m.Need == nil {
+				continue
+			}
+			line := "- " + c.text(m.Need.Text, false) + " · " + projectMemberName(view.Repository, m, c)
+			if clean(m.Title) != "" {
+				line += " " + c.text(m.Title, false)
+			}
+			if m.WaitedBy > 0 {
+				line += " · " + plural(m.WaitedBy, "issue waits for it", "issues wait for it")
+			}
+			lines = append(lines, line+projectRoom(m.Need.Room, c))
+		}
+	}
+	if len(lines) == 0 {
+		return
+	}
+	c.line("")
+	c.line(c.head("Needs you"))
+	for _, l := range lines {
+		c.line(l)
+	}
+}
+
+// projectStep is one step: a heading and a line for each issue, or one line when it is finished.
+func projectStep(home string, s projectwire.Step, c *card) {
+	if len(s.Members) == 0 && s.Restricted == 0 {
+		return
+	}
+	head := "Step " + strconv.Itoa(s.Number)
+	if s.State == projectwire.StepDone || s.State == projectwire.StepNow {
+		head += " · " + s.State
+	}
+	unread := ""
+	if s.Restricted > 0 {
+		unread = plural(s.Restricted, "issue you can't see", "issues you can't see")
+	}
+	c.line("")
+	if s.State == projectwire.StepDone {
+		var names []string
+		for _, m := range s.Members {
+			names = append(names, projectMemberName(home, m, c))
+		}
+		if unread != "" {
+			names = append(names, unread)
+		}
+		if len(s.Members) == 1 && unread == "" {
+			names = []string{projectMemberLine(home, s.Members[0], c)}
+		}
+		c.line(c.head(head) + " · " + projectwire.AndList(names))
+		return
+	}
+	c.line(c.head(head))
+	for _, m := range s.Members {
+		c.line("- " + projectMemberLine(home, m, c))
+	}
+	if unread != "" {
+		c.line("- " + unread)
+	}
+}
+
+// projectMemberName is m's issue on a page that spans repositories, as the web page names it: platform#413. A
+// broker from before the steps names no repository: the member stands below its own.
+func projectMemberName(home string, m projectwire.Member, c *card) string {
+	name := projectwire.IssueName(home, m.Repository, m.Issue)
+	at := strings.LastIndex(name, "#")
+	if at == 0 {
+		return name
+	}
+	return c.token(name[:at], false) + name[at:]
+}
+
+// projectRoom is a room's id and its page after what came before, or nothing for no room.
+func projectRoom(room string, c *card) string {
+	if clean(room) == "" {
+		return ""
+	}
+	id := c.token(room, false)
+	if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
+		id = c.url(id, base+"/r/"+room)
+	}
+	return " · " + id
+}
+
+func projectMemberLine(home string, m projectwire.Member, c *card) string {
 	var subject []string
 	if m.Issue > 0 {
-		subject = append(subject, "#"+strconv.Itoa(m.Issue))
+		subject = append(subject, projectMemberName(home, m, c))
 	}
 	if clean(m.Title) != "" {
 		subject = append(subject, c.text(m.Title, false))
@@ -188,15 +282,7 @@ func projectMemberLine(m projectwire.Member, c *card) string {
 	if len(prs) > 0 {
 		parts = append(parts, strings.Join(prs, ", "))
 	}
-	if clean(m.Room) != "" {
-		id := c.token(m.Room, false)
-		if base := strings.TrimRight(c.o.Rooms, "/"); base != "" {
-			parts = append(parts, c.url(id, base+"/r/"+m.Room))
-		} else {
-			parts = append(parts, id)
-		}
-	}
-	return strings.Join(parts, " · ")
+	return strings.Join(parts, " · ") + projectRoom(m.Room, c)
 }
 
 // formatAuthor formats a GitHub login as "@login", inert-escaping hostile or non-human values in
````

- [ ] **Step 4: Say it in the pages**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1066,7 +1066,7 @@ disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve
 | `handoff` | any member; a sponsored principal | `text` to begin with the broker planner (with `repository?`, `candidates?`, `context?`, `evidence?`), `issues` (1 to 5 locally compiled Default Spec slices, with `repository?`, `context?`) for deterministic $0-LLM validation, or `id` with `answer` or `acceptRest: true` to continue; `project?` on the first call, to [file into a project](#filing-into-a-project); a sponsored principal's `on_behalf_of` and `ceiling` | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as the text (to show as it is), the one question to ask with its recommendation, `ready` once no gap is left, the workflow the plan names and its budget in USD. The broker stores the plan under `id` for 24 hours, bound to the caller, and files nothing ([the planner](#the-planner-on-mcp)). With LLM planning off, `{text}` is refused `planning_unavailable` (a sponsored principal reads `Planning is not available here; file on GitHub.`) while `{issues}` still validates whenever the handoff store and catalogue are wired |
 | `inbox` | any member; a sponsored principal, the rooms it watches | `since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?`, `project?` (a project, [named in one of three ways](#filing-into-a-project)), `scope?` (`"mine"` default or `"team"`) | The caller's needs across the rooms they may read (including unread Team `@mentions`), as `needs/v1`, as the text and as `structuredContent`: [`GET /api/needs`](#get-apineeds)'s `{apiVersion, scope?, items, teamItems?, cursor, access, unread?}`, item for item and in the same order. With `scope: "team"`, appends open actionable teammate needs under **Team needs you can unblock**. It decides nothing: each item's `action` is a link — a merge on GitHub, an approval on the room page. When `human.needs.enabled` is off, or nothing waits, the text is instead the table of the caller's own tasks (the rows of `GET /api/rooms` for issues they filed or labelled and pull requests they authored or review) and `items` is empty |
 | `task` | a reader of the room; a sponsored principal, its own task's room | `task` (the 8-character room id), `since?` (`seq:N`, the `cursor` of the last call, or an RFC 3339 instant) | Where one task stands, as the text (Markdown) and as `structuredContent`, `task/v1`: `{apiVersion, room, url?, since?, text, cursor, author?, teamComments?, status, runs?, needsYou?, question?, items?, more?, canStart, canStartWhy?, untrusted: true}`. It is the room's [summary](#get-apiroomsidsummary) card (state, `By @login`, budget, the merge gate's decision once the pull request has been evaluated), what needs you, the scoper's `question` (`{text, recommended}`) when one is open, up to 3 newest read-only `team_comment` entries in `teamComments` (each clipped to 200 UTF-8 runes, inert-escaped, `via`-tagged, always under `untrusted: true`; omitted on restricted stubs), and the milestones since `since` (without one, the last 24 hours; at most 2,000 events scanned, `more > 0` says there is more to read). Pass `cursor` back as `since`: a cursor past the room's last event is clamped to it. `canStart` is true when `human.mcp.start` offers start for the task's repository (with a planner, one it serves: the factory catalog's repositories, narrowed by `human.intake.plan.repositories` when set) and the caller writes to it on GitHub; else `canStartWhy` is `repository_not_offered`, `access_unwired` (no `human.access` check wired), `sponsored` (a sponsored caller), `not_linked`, `no_write` (read only, or the GitHub App cannot see the repository) or `unverified` (the check or the catalog read failed). The broker logs a refused start once per caller and repository. A fork's copied events are not its own milestones. No MCP tool writes `team_comment` |
-| `project` | any human member (sponsored principals receive `project_unknown`) | `project?` (8-character id, `owner/name#N` or umbrella issue URL; omit to list projects), `closed?` (boolean, include closed projects when listing) | Read-only project view. Without `project`, renders open visible projects and returns `{projects, access, untrusted: true}`. With `project`, resolves the selector and renders the consolidated detail block (progress, members by repository with `By @login`, room-less issues, pull requests, needs, cost when `restricted == 0`, and restricted/unserved/truncated counts) alongside `project/v1` fields (`{...View, access, untrusted: true}`). Missing, unreadable or switched-off projects all answer `project_unknown` |
+| `project` | any human member (sponsored principals receive `project_unknown`) | `project?` (8-character id, `owner/name#N` or umbrella issue URL; omit to list projects), `closed?` (boolean, include closed projects when listing) | Read-only project view. Without `project`, renders open visible projects and returns `{projects, access, untrusted: true}`. With `project`, resolves the selector and renders the project as its page does (progress, cost when `restricted == 0`, what needs the caller, the steps with why each issue stands where it does, and restricted/unserved/truncated counts) alongside `project/v1` fields without `groups` (`{...View, access, untrusted: true}`). Missing, unreadable or switched-off projects all answer `project_unknown` |
 | `rooms_list` | any member | `repo?`, `project?`, `mine?`, `needsMe?`, `all?` | The rooms the caller may read as a Markdown overview table (with `By` author column) and `{rooms, access}` in `structuredContent` (including `author` and `following` on each row) |
 | `room_tail` | a reader of the room | `room`, `cursor?` (`seq:N`), `kinds?` (at most 10 event types) | `{room, state, events: {untrusted: true, items}, cursor, more}`: at most 100 events and 256 KiB of payload past the first, at most 2,000 scanned for `kinds`; without a cursor, the last 50. Pass `cursor` back; `more` says the log held more when it was read |
 | `room_fork` | as the `fork` action | `room`, `at`, `role?`, `prUrl?`, `egress?`, `note?` | `{room, url, run?, runError?}`. The note is machine-sent |
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -101,8 +101,8 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `status <room> [--json] [--after seq:N] [--format md\|text]` | Where a room stands. It leads with the [brief]({{< relref "/docs/reference/api.md#get-apiroomsidbrief" >}})'s head — the `Resume:` line, what was asked, the plan, what changed in the last 24 hours, what blocks it and the one `Next:` step — then the room card (below): the title, the state, the facts (run, spend, PR, folded PR evidence and last verdict, next, why), what needs you, the runs line, the agents' notes and what you can do, then a `cursor: seq:N` line. The head is a read of its own and takes no cursor: it is always the brief's default window, the last day, whatever `--after` asks of the notes. `--json` prints the broker's summary as is; `--after` shows only the notes after a cursor (the output prints it as `seq:N`). The card's `Project` line names the project the room's issue belongs to and its id, when you may see it |
 | `why <room>` | Why the room's task stopped, in one line, then what to do next: for the common reasons, a step a developer or a maintainer takes on GitHub, in the room or with `maku`. Then its last run's outcome, the completion judge's verdict and up to five lines of its evidence, the pull request and the room. It reads the room's summary only |
 | `rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--following] [--all] [--format md\|text] [--json]` | The rooms you can read, as a table that leads with the task and ends with the room id: TASK (`#issue title`), REPO (when several), BY (`@login`), STATE, WHERE IT IS, PR, UPDATED, ROOM. `--mine`: tasks of issues you filed or labelled, PRs you authored or review. `--needs-me`: an approval you could decide, a task held on your room, a PR waiting for your merge, or an Escalated task waiting for its issue's author when you own the room. `--following`: only rooms you follow directly or through a followed project. `--all`: the rooms that ended over a week ago too. `--json`: the broker's rows as is. `--project`: only the rooms of a [project]({{< relref "/docs/concepts/projects.md" >}})'s issues, named by its id, `owner/name#N` or its umbrella issue's URL; a value that is none of the three is refused before any request |
-| `projects [--closed] [--format md\|text] [--json]` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) you can see, as a table: PROJECT (its title, `(closed)` after a closed one), REPOSITORIES, PROGRESS (closed issues over the ones you see), NEEDS YOU, OPEN and ID, the id `--project` takes. `--closed` adds the projects closed in the last 30 days; `--json` prints the broker's rows ([`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}})) as sent. When the broker has the Projects view off, it says so |
-| `project <project> [--format md\|text] [--json]` | One [project]({{< relref "/docs/concepts/projects.md" >}})'s consolidated view: progress, needs count, cost (omitted while any member is restricted), repository-grouped members with authors (`by @login`), unstarted GitHub issues, pull requests and room links, and restricted/unserved/truncated footer counts. `<project>` is an 8-character id, `owner/name#N` or the umbrella issue's URL; `--json` prints [`GET /api/projects/{id}`]({{< relref "/docs/reference/api.md#get-apiprojectsid" >}}) verbatim |
+| `projects [--closed] [--format md\|text] [--json]` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) you can see, as a table: PROJECT (its title, `(closed)` after a closed one), REPOSITORIES, PROGRESS (finished issues over the ones you see), NEEDS YOU, OPEN and ID, the id `--project` takes. `--closed` adds the projects closed in the last 30 days; `--json` prints the broker's rows ([`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}})) as sent. When the broker has the Projects view off, it says so |
+| `project <project> [--format md\|text] [--json]` | One [project]({{< relref "/docs/concepts/projects.md" >}})'s page as text: progress, needs count and cost (omitted while any member is restricted); what needs you, first; its steps, a finished one on one line, each issue with its author, where it stands and why, its pull requests and its room; and restricted/unserved/truncated footer counts. `<project>` is an 8-character id, `owner/name#N` or the umbrella issue's URL; `--json` prints [`GET /api/projects/{id}`]({{< relref "/docs/reference/api.md#get-apiprojectsid" >}}) verbatim |
 | `needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--team] [--format md\|text] [--json]` | What needs you across every room you can read (including unread `@mentions` in Team), grouped by the five inbox types (`question`, `plan`, `review`, `blocked`, `failed`) with one entry per task (its most urgent type); stale entries for ended tasks are dropped. Each item shows its kind, what it asks, the one action and where it happens, and decides nothing. `--team` (`scope=team`) appends a **Team needs you can unblock** section listing open actionable teammate needs you have standing to act on. `--since`: only what moved after that instant, RFC 3339 as the answer's own cursor is; anything else is refused before any request, since it is neither everything nor nothing. Without it, the cursor the last call stored in `cursors.json`, which each call moves on. `--room` and `--repo` narrow the list; `--json` is the broker's answer as is (keeping `kind`, adding `type`, `scope` and `teamItems`). An empty list says so in one line, and a room whose state could not be read is named rather than passed off as quiet. Needs a broker whose `human.needs.enabled` serves `GET /api/needs`. `--project` keeps what waits in one project's rooms, named as for `rooms` |
 | `changes <room> [--cursor seq:N] [--format md\|text] [--json]` | What changed in a room since the cursor of your last call (the first call: 24 hours). The cursor is kept in `cursors.json` beside the config. Reads the broker's `task` tool |
 | `checkout <room>` | Checks the room's branch, `agent/<room>`, out into a new git worktree beside the repository you are in, `<repo>.<room>`, and prints its path. It never touches your current checkout, so a dirty tree or your branch is safe, and a second call prints the same path. It refuses outside a checkout of the room's repository, and prints the `gh repo clone` command. When the branch changes files that run code on open or on commit, it lists them and asks `y/N`, and refuses without a terminal ([below](#checking-out-an-agents-branch)) |
@@ -254,7 +254,7 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 | `wait` | broker | `{task?, project?, timeout?}` | Follows a task, your open tasks, or all open visible rooms in a project (`project`, mutually exclusive with `task`, capped at 20 rooms including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends (300 s by default, at most 1800 s): a native MCP task where supported, else a bounded wait within 50 s |
 | `answer` | broker | `{task, text?}` | Replies to an open question on the task's issue (and restarts the task when you may start work there) or leaves a note for its next run, behind the developer's form or text confirmation |
 | `cancel` | broker | `{task, discard?}` | Stops the task, or discards it (its pull request, its `agent/<task>` branch and its issue closed as not planned), behind the developer's confirmation; without confirmation it stops nothing |
-| `project` | broker | `{project?, closed?}` | Read-only project view: with no `project`, lists open visible projects (or open + closed when `closed: true`); with `project` (8-character id, `owner/name#N` or umbrella issue URL), returns the consolidated `project/v1` detail block (progress, members by repository with `By @login`, room-less issues, pull requests, needs and cost) under `untrusted: true`. Missing, unreadable or sponsored callers receive `project_unknown` |
+| `project` | broker | `{project?, closed?}` | Read-only project view: with no `project`, lists open visible projects (or open + closed when `closed: true`); with `project` (8-character id, `owner/name#N` or umbrella issue URL), returns the project as its page shows it (progress and cost, what needs you, then its steps and what each issue waits for) with its `project/v1` fields, without `groups`, under `untrusted: true`. Missing, unreadable or sponsored callers receive `project_unknown` |
 | `notes` | broker | `{room, action, ref?, text?}` | Lists, edits or withdraws (`action`: `list`, `edit`, `withdraw`) the notes queued for the room's next run, as `maku queue` does |
 | `steer` | broker | `{task, text}` | Drafts a steer for you to send: it writes nothing to the room. It keeps the draft for 10 minutes, readable by you alone, and returns the room page's link with the composer filled in (`/r/<room>?steer=<draft>`). A client that supports URL prompts opens it for you; you read the note and press **Steer now** in the browser ([steer link drafts](#steer-link-drafts)) |
 
--- a/website/content/docs/use/interfaces/cli.md
+++ b/website/content/docs/use/interfaces/cli.md
@@ -64,7 +64,7 @@ and asks `File and start? [y/N]`. On yes it files the issue with your `gh` and l
 | `maku needs [--since …] [--repo …] [--project …] [--team]` | Everything waiting for you (including unread `@mentions`), in one order, each with its one action and where it happens; `--team` adds open teammate needs you can unblock |
 | `maku rooms [--mine] [--needs-me] [--following] [--all] [--project …]` | The rooms you can read, with each task's issue, author (`By`), phase and pull request; `--following` keeps rooms you follow directly or through a followed project |
 | `maku projects [--closed]` | The [projects]({{< relref "/docs/use/repositories/projects.md" >}}) you can see |
-| `maku project <project>` | One project's consolidated view: progress, members by repository with authors, PRs, needs and cost |
+| `maku project <project>` | One project as its page shows it: progress and cost, what needs you, then its steps and what each issue waits for |
 | `maku status <room>` | Where a room stands, what needs you, the agents' notes |
 | `maku why <room>` | Why the task stopped, in words, then what to do next |
 | `maku changes <room>` | What changed since your last call (the first call: 24 hours) |
--- a/website/content/docs/use/interfaces/coding-agents.md
+++ b/website/content/docs/use/interfaces/coding-agents.md
@@ -85,7 +85,7 @@ confirms the same stored plan from your terminal.
 
 | Tool | Does |
 |---|---|
-| `project` | Lists open projects, or inspects one project's progress, members by repository with authors (`By @login`), unstarted GitHub issues, pull requests, needs and cost |
+| `project` | Lists open projects, or shows one as its page does: progress and cost, what needs you, then its steps and what each issue waits for |
 | `wait` | Follows a task or a whole project (`project`, up to 20 open tasks including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends. Where the agent can run it in the background, it does so right after `start`, unasked |
 | `task` | Where one task stands, who started it (`By @login`), what it needs, what changed since you last asked, its spend, the gate's decision and the latest three read-only `Team` comments |
 | `inbox` | Everything waiting for you across your tasks, including unread `@mentions`; `scope: "team"` adds open teammate blockers you can unblock |
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -84,7 +84,7 @@ From a terminal or your coding agent:
 | You want | Terminal | Coding agent |
 |---|---|---|
 | The projects you can see | `maku projects` (`--closed` adds the closed ones) | `project` with no arguments (or `{closed: true}`) |
-| One project's consolidated view (progress, authors, PRs, needs, cost) | `maku project acme/platform#412` | `project` with `project: "acme/platform#412"` |
+| One project's steps, what needs you and what each issue waits for | `maku project acme/platform#412` | `project` with `project: "acme/platform#412"` |
 | Follow live across the project's open rooms | `maku watch --project acme/platform#412` | `wait` with `project: "acme/platform#412"` (watches up to 20 open tasks, including teammates', and wakes on needs, PRs, endings or `@mentions`) |
 | Follow or unfollow the project | `maku follow acme/platform#412` · `maku unfollow acme/platform#412` | — |
 | A project's rooms (or followed rooms) | `maku rooms --project acme/platform#412` · `maku rooms --following` | `rooms_list` with `project` (includes `By @login` and `following`) |
````

- [ ] **Step 5: See them pass**

```bash
go test ./internal/roomview ./internal/humanapi ./internal/maku -run 'Project|Tool|MCP' -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/roomview internal/humanapi website/content/docs
git commit -m "feat(cli): read a project by step"
```

## Task 6: The web page

The layout is the one of the spec's picture, [project-by-step.png](../specs/assets/2026-12-31-workflows-and-projects/project-by-step.png).

**Files:**
- Modify: `web/src/projects.ts`, `web/src/app.css`, `web/src/icons.ts`, `web/src/rooms-table.ts`, `web/DESIGN.md`, `website/content/docs/concepts/projects.md`, `website/content/docs/use/interfaces/web-ui.md`, `website/content/docs/use/repositories/projects.md`
- Generated: `internal/humanapi/ui/dist/assets/app.js`, `internal/humanapi/ui/dist/assets/app.css`
- Test: `web/test/projects.test.ts`, `web/test/icons.test.ts`, `web/test/layout.test.ts`, `web/test/contrast.test.ts`, `web/test/rooms-table.test.ts`

**Interfaces:**
- Consumes: task 4's `steps`, `reason`, `need`, `waitedBy` and `status`; `cardLink(room: string, need?: { kind: string; id: string }): string` of `web/src/rooms-list.ts`, as it is
- Produces:
  - `interface ProjectStep { number: number; state: "done" | "now" | "later"; members: ProjectMember[]; restricted?: number }`
  - `interface ProjectNeed { room: string; kind: string; id: string; label: string; text: string }`
  - `projectBody(v: ProjectView): Node[]`, whose first line, `.project-summary`, is where phase 2 puts the amount, Start and Pause
  - `memberCard(m: ProjectMember, home: string): HTMLLIElement`, where phase 2 puts the button of one issue, after its status line

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/contrast.test.ts
+++ b/web/test/contrast.test.ts
@@ -141,6 +141,7 @@ const pairs = (t: Tokens) => [
   // Unified primary nav active tint, semantic state pills and failed decision rows.
   ["the active primary nav label on its tint", t["--brand-header-foreground"], mix(t["--primary"], t["--brand-header"], 0.16), 4.5],
   ["the warning state pill text on its 12% tint", t["--warning-foreground"], mix(t["--warning"], t["--card"], 0.12), 4.5],
+  ["a project need's second line on the 12% warning tint", t["--muted-foreground"], mix(t["--warning"], t["--card"], 0.12), 4.5],
   ["body text on a failed timeline row", t["--card-foreground"], mix(t["--destructive"], t["--card"], 0.08), 4.5],
   ["muted text on a failed timeline row", t["--muted-foreground"], mix(t["--destructive"], t["--card"], 0.08), 4.5],
   ["link text on a failed timeline row", t["--link"], mix(t["--destructive"], t["--card"], 0.08), 4.5],
--- a/web/test/icons.test.ts
+++ b/web/test/icons.test.ts
@@ -23,8 +23,8 @@ describe("icon", () => {
       for (const a of n.attributes) expect(a.name === "style" || a.name.startsWith("on"), a.name).toBe(false);
     }
   });
-  it("provides gear, shield, rooms, play and pause on the same 16×16 1.5 px outline grid", () => {
-    for (const name of ["gear", "shield", "rooms", "folder", "play", "pause"] as const) {
+  it("provides gear, shield, rooms, play, pause and hourglass on the same 16×16 1.5 px outline grid", () => {
+    for (const name of ["gear", "shield", "rooms", "folder", "play", "pause", "hourglass"] as const) {
       const svg = icon(name);
       expect(svg.getAttribute("viewBox")).toBe("0 0 16 16");
       expect([svg.getAttribute("fill"), svg.getAttribute("stroke"), svg.getAttribute("stroke-width")]).toEqual(["none", "currentColor", "1.5"]);
@@ -38,7 +38,7 @@ describe("statusIcon", () => {
   it("draws one glyph per run-status kind, decorative, and none for an unknown kind", () => {
     const want: Record<string, string> = {
       running: "dot", queued: "circle", "waiting-you": "clock", "waiting-other": "clock", "waiting-pr": "clock",
-      waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square",
+      waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square", "not-started": "circle",
     };
     for (const [kind, name] of Object.entries(want)) {
       const svg = statusIcon(kind)!;
--- a/web/test/layout.test.ts
+++ b/web/test/layout.test.ts
@@ -78,7 +78,12 @@ describe("every column can be reached", () => {
   it("stacks a project's row on a phone and hides none of its cells", () => {
     const phone = media("(max-width: 600px)");
     expect(decl(phone, ".project-table tr")).toMatch(/display:\s*flex;\s*flex-wrap:\s*wrap/);
-    expect(phone).not.toMatch(/\.project-(index|members) td[^{]*{\s*display:\s*none/);
+    expect(phone).not.toMatch(/\.project-index td[^{]*{\s*display:\s*none/);
+  });
+  it("keeps a project's cards as wide as the page allows, and each one's link inside its card", () => {
+    expect(decl(css, ".project-cards")).toMatch(/grid-template-columns:\s*repeat\(auto-fill, minmax\(min\(100%, 20rem\), 1fr\)\)/);
+    expect(decl(css, ":is(.project-card, .project-finished)")).toMatch(/position:\s*relative/);
+    expect(decl(css, ".project :is(.project-need p, .project-ref, .project-title, .row-status-words, .project-how)")).toMatch(/overflow-wrap:\s*anywhere/);
   });
   it("wraps a repository's name and a table's words instead of pushing columns out", () => {
     expect(decl(css, ".rooms td.repo")).toMatch(/overflow-wrap:\s*anywhere/);
--- a/web/test/projects.test.ts
+++ b/web/test/projects.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { afterEach, describe, expect, it, vi } from "vitest";
-import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectRow, type ProjectView } from "../src/projects";
+import { mountProject, mountProjects, progressWords, projectRoute, staleWords, type ProjectMember, type ProjectRow, type ProjectView } from "../src/projects";
 
 const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
 
@@ -27,26 +27,39 @@ const row = (over: Partial<ProjectRow> = {}): ProjectRow => ({
   issue: 412, state: "open", repositories: 2, progress: { done: 4, total: 6 }, needsYou: 1, open: 2, ...over,
 });
 
+const member = (issue: number, title: string, over: Partial<ProjectMember> = {}): ProjectMember => {
+  const repository = over.repository ?? "acme/platform";
+  return { repository, issue, title, url: `https://github.com/${repository}/issues/${issue}`, state: "open", needsYou: false, costMicroUSD: 0,
+    status: { kind: "not-started", icon: "○", text: "Not started" }, reason: "not_started", ...over };
+};
+const merged = (issue: number, pr: number, costMicroUSD = 0) => member(issue, `Part ${issue}`,
+  { state: "closed", reason: "done", status: { kind: "done", icon: "✓", text: `Merged in #${pr}` }, costMicroUSD, room: `h2k9x4m${issue % 7 + 2}` });
+
 const view = (over: Partial<ProjectView> = {}): ProjectView => ({
   schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412",
   repository: "acme/platform", issue: 412, state: "open", observedAt: "2026-12-16T10:02:11Z",
-  progress: { done: 1, total: 3 }, needsYou: 1, costMicroUSD: 8420000, restricted: 0, unserved: 0, truncated: 0,
-  groups: [
-    { repository: "acme/platform", members: [
-      { issue: 413, title: "OIDC client", url: "https://github.com/acme/platform/issues/413", state: "open", room: "h2k9x4mb",
-        status: { kind: "running", icon: "●", text: "Implementing" }, needsYou: true, costMicroUSD: 2310000,
+  progress: { done: 1, total: 5 }, needsYou: 1, costMicroUSD: 8420000, restricted: 0, unserved: 0, truncated: 0,
+  steps: [
+    { number: 1, state: "done", members: [merged(413, 420, 3_100_000)] },
+    { number: 2, state: "now", members: [
+      member(414, "<b>Docs</b>", { room: "c3k9x4md", author: "alice", needsYou: true, waitedBy: 2, reason: "needs_you", costMicroUSD: 2_310_000,
+        status: { kind: "waiting-pr", icon: "⏳", text: "Waiting — review and approve PR #421" },
+        need: { room: "c3k9x4md", kind: "merge", id: "421", label: "Review", text: "Approve pull request #421" },
         pullRequests: [
-          { repository: "acme/platform", number: 420, state: "open", url: "https://github.com/acme/platform/pull/420" },
+          { repository: "acme/platform", number: 421, state: "open", url: "https://github.com/acme/platform/pull/421" },
           { repository: "acme/web", number: 77, state: "merged", url: "https://github.com/acme/web/pull/77" },
-        ] },
-      { issue: 414, title: "<b>Docs</b>", url: "https://github.com/acme/platform/issues/414", state: "closed", needsYou: false, costMicroUSD: 0 },
+        ] }),
+      member(9, "Tenant picker", { repository: "acme/web", room: "d4k7x4me", reason: "running", status: { kind: "running", icon: "●", text: "Running — implementer, 12 min" } }),
     ] },
-    { repository: "acme/web", members: [
-      { issue: 9, title: "Tenant picker", url: "https://github.com/acme/web/issues/9", state: "open", needsYou: false, costMicroUSD: 0, project: "n5h7c4sb" },
+    { number: 3, state: "later", members: [
+      member(415, "Audit events", { reason: "blocked", status: { kind: "waiting", icon: "⏳", text: "Waits for #414 and web#9" } }),
+      member(10, "Billing export", { repository: "octo/billing", project: "n5h7c4sb", reason: "nested", status: { kind: "not-started", icon: "○", text: "A project of its own" } }),
     ] },
   ],
   ...over,
 });
+const text = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, " ").trim();
+const cardOf = (app: HTMLElement, name: string) => app.querySelector<HTMLElement>(`.project-card[data-keep="${name}"]`)!;
 
 const NOW = Date.parse("2026-12-16T10:03:00Z"); // 49 s after the fixture's observedAt
 
@@ -207,7 +220,7 @@ describe("mountProject", () => {
   it("heads the page with progress, what needs you, the cost and the umbrella issue", async () => {
     const app = await page(view());
     const line = app.querySelector(".project-summary")!;
-    expect(line.querySelector(".project-progress")?.textContent).toBe("1 of 3 done");
+    expect(line.querySelector(".project-progress")?.textContent).toBe("1 of 5 done");
     expect(line.querySelector(".needs-pill")?.textContent).toBe("1 needs you");
     expect(line.querySelector(".project-cost")?.textContent).toBe("Cost $8.42");
     const umbrella = line.querySelector<HTMLAnchorElement>(".project-umbrella a")!;
@@ -219,53 +232,80 @@ describe("mountProject", () => {
     expect(two.querySelector(".project-summary .chip")?.textContent).toBe("Closed");
   });
 
-  it("groups the members by repository, one table each", async () => {
+  it("reads by step: what is finished on one line, what runs now, then what comes later", async () => {
     const app = await page(view());
-    expect([...app.querySelectorAll(".project-group h2")].map((h) => h.textContent)).toEqual(["acme/platform", "acme/web"]);
-    const tables = [...app.querySelectorAll("table.project-members")];
-    expect(tables.map((t) => t.getAttribute("aria-label"))).toEqual(["Members in acme/platform", "Members in acme/web"]);
-    expect([...tables[0].querySelectorAll("thead th")].map((th) => th.textContent)).toEqual(["Issue", "Status", "Pull requests", "Cost"]);
-    expect(tables[0].querySelectorAll("tbody tr")).toHaveLength(2);
+    const steps = [...app.querySelectorAll<HTMLElement>("ol.project-steps > li")];
+    expect(steps.map((s) => [s.dataset.state, text(s.querySelector("h2")), s.getAttribute("aria-current")])).toEqual([
+      ["done", "Step 1 · done", null], ["now", "Step 2 · now", "step"], ["later", "Step 3", null]]);
+    // The mark repeats the heading for the eye: a check, then the numbers.
+    expect(steps.map((s) => [s.querySelector(".project-mark")?.getAttribute("aria-hidden"), text(s.querySelector(".project-mark"))])).toEqual([["true", ""], ["true", "2"], ["true", "3"]]);
+    expect(text(steps[0].querySelector(".project-finished"))).toBe("platform#413 ↗ Part 413 Merged in #420 · $3.10");
+    expect(steps[0].querySelector(".project-card")).toBeNull();
+    expect(steps[1].querySelectorAll(".project-card")).toHaveLength(2);
   });
 
-  it("links a member with a task to its room, with the room's status, pull requests and cost", async () => {
+  it("puts what needs you on top, with the act and the card it leads to", async () => {
     const app = await page(view());
-    const tr = app.querySelector("table.project-members tbody tr")!;
-    expect(tr.className).toBe("room-row");
-    const link = tr.querySelector<HTMLAnchorElement>("a.task-link")!;
-    expect([link.getAttribute("href"), link.textContent]).toEqual(["/r/h2k9x4mb", "#413 OIDC client"]);
-    expect(tr.querySelector(".needs-pill")?.textContent).toBe("Needs you");
-    expect(tr.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
-    expect(tr.querySelector(".row-status-words")?.textContent).toBe("Implementing");
-    const prs = [...tr.querySelectorAll(".pr-link")];
-    expect(prs.map((p) => [p.querySelector("a")?.textContent, p.querySelector("a")?.getAttribute("href"), p.querySelector(".pr-state")?.textContent])).toEqual([
-      ["#420 ↗", "https://github.com/acme/platform/pull/420", "open"],
-      ["acme/web#77 ↗", "https://github.com/acme/web/pull/77", "merged"],
-    ]);
-    // A pull request link is not the row's stretched link: it stays clickable above it.
-    expect(prs[0].querySelector("a")?.classList.contains("task-link")).toBe(false);
-    expect(tr.lastElementChild?.textContent).toBe("$2.31");
+    const list = app.querySelector(".project-needs")!;
+    expect(list.getAttribute("aria-label")).toBe("Needs you");
+    expect(list.compareDocumentPosition(app.querySelector(".project-steps")!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
+    expect(text(list.querySelector(".project-need-ask"))).toBe("Approve pull request #421");
+    expect(text(list.querySelector(".project-need-why"))).toBe("platform#414 <b>Docs</b> · 2 issues wait for it"); // GitHub's text, never markup
+    const act = list.querySelector<HTMLAnchorElement>("a")!;
+    expect([act.textContent, act.getAttribute("href"), act.getAttribute("aria-label")]).toEqual(["Review", "/r/c3k9x4md#needs-title", "Review: <b>Docs</b>"]);
+    const none = await page(view({ needsYou: 0, steps: view().steps.slice(2) }));
+    expect(none.querySelector(".project-needs")).toBeNull();
   });
 
-  it("links a member without a task to GitHub, with the issue's state", async () => {
-    const app = await page(view());
-    const tr = app.querySelectorAll("table.project-members tbody tr")[1];
-    expect(tr.className).toBe("");
-    const link = tr.querySelector<HTMLAnchorElement>("a")!;
-    expect([link.getAttribute("href"), link.textContent, link.target]).toEqual(["https://github.com/acme/platform/issues/414", "#414 <b>Docs</b> ↗", "_blank"]);
-    expect(app.querySelector("b")).toBeNull();
-    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Closed");
-    expect(tr.lastElementChild?.textContent).toBe("—");
+  it("gives a card its issue, its title to the task, where it stands, who asked and its pull requests", async () => {
+    const card = cardOf(await page(view()), "acme/platform#414");
+    expect(card.dataset.reason).toBe("needs_you");
+    const issue = card.querySelector<HTMLAnchorElement>("a.project-ref")!;
+    expect([issue.textContent, issue.getAttribute("href"), issue.target]).toEqual(["platform#414 ↗", "https://github.com/acme/platform/issues/414", "_blank"]);
+    const task = card.querySelector<HTMLAnchorElement>("a.task-link")!;
+    expect([task.textContent, task.getAttribute("href")]).toEqual(["<b>Docs</b>", "/r/c3k9x4md"]);
+    expect(text(card.querySelector(".project-card-cost"))).toBe("$2.31");
+    expect(text(card.querySelector(".row-status-words"))).toBe("Waiting — review and approve PR #421");
+    expect(text(card.querySelector(".chip-author"))).toBe("by @alice");
+    expect([...card.querySelectorAll(".pr-link")].map((p) => [text(p.querySelector("a")), p.querySelector("a")?.getAttribute("href"), text(p.querySelector(".pr-state"))])).toEqual([
+      ["#421 ↗", "https://github.com/acme/platform/pull/421", "open"], ["web#77 ↗", "https://github.com/acme/web/pull/77", "merged"]]);
   });
 
-  it("links a member that is itself a project to that project", async () => {
-    const app = await page(view());
-    const tr = app.querySelectorAll("table.project-members")[1].querySelector("tbody tr")!;
-    expect(tr.querySelector("a.task-link")?.getAttribute("href")).toBe("/projects/n5h7c4sb");
-    expect(tr.querySelector(".chip-phase")?.textContent).toBe("Open");
+  it("says why an issue waits, and links one without a task to GitHub alone", async () => {
+    const card = cardOf(await page(view()), "acme/platform#415");
+    expect([card.dataset.reason, text(card.querySelector(".row-status-words"))]).toEqual(["blocked", "Waits for #414 and web#9"]);
+    expect(card.querySelector(".icon-hourglass")).not.toBeNull();
+    expect(text(card.querySelector(".project-title"))).toBe("Audit events");
+    expect([...card.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["https://github.com/acme/platform/issues/415"]);
+    expect(card.querySelector(".project-card-cost, .project-card-more")).toBeNull();
+  });
+
+  it("links a member that is itself a project to that project, and names another owner's in full", async () => {
+    const card = cardOf(await page(view()), "octo/billing#10");
+    expect(card.querySelector("a.task-link")?.getAttribute("href")).toBe("/projects/n5h7c4sb");
+    expect(text(card.querySelector(".project-ref"))).toBe("octo/billing#10 ↗");
+  });
+
+  it("folds several finished issues, in a finished step and below the cards of one with work left", async () => {
+    const app = await page(view({ steps: [
+      { number: 1, state: "done", members: [merged(413, 420, 3_100_000), merged(414, 421, 1_000_000), merged(416, 422)] },
+      { number: 2, state: "now", members: [member(415, "Audit events"), merged(417, 423), merged(418, 424)] },
+      { number: 3, state: "done", members: [merged(425, 426), member(427, "Old docs",
+        { state: "closed", reason: "dropped", status: { kind: "stopped", icon: "■", text: "Closed as not planned" } })] }] }));
+    const folds = [...app.querySelectorAll<HTMLDetailsElement>("details.project-fold")];
+    expect(folds.map((d) => [d.open, text(d.querySelector("summary")), d.querySelectorAll(".project-finished").length])).toEqual([
+      [false, "3 issues done · $4.10", 3], [false, "2 issues done", 2], [false, "2 issues closed", 2]]);
+    const last = app.querySelectorAll(".project-step")[1];
+    expect(last.querySelector(".project-cards")!.compareDocumentPosition(folds[1])).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
+  });
+
+  it("counts in each step the issues the viewer cannot see", async () => {
+    const app = await page(view({ steps: [{ number: 1, state: "now", members: [], restricted: 1 }, { number: 2, state: "later", members: [member(415, "Audit events")], restricted: 2 }] }));
+    expect([...app.querySelectorAll(".project-step")].map((s) => text(s.querySelector(".project-unread")))).toEqual(["1 issue you can't see", "2 issues you can't see"]);
+    expect(app.querySelectorAll(".project-cards")).toHaveLength(1);
   });
 
-  it("counts below the groups what the viewer cannot see, in singular and plural", async () => {
+  it("counts below the steps what is not listed, in singular and plural", async () => {
     for (const [counts, want] of [
       [{ restricted: 0, unserved: 0, truncated: 0 }, null],
       [{ restricted: 1, unserved: 0, truncated: 0 }, "1 member you cannot see (the cost total is withheld)"],
@@ -283,9 +323,9 @@ describe("mountProject", () => {
     expect(old.querySelector(".project-stale")?.textContent).toBe("The factory has stopped refreshing this project: what follows may be out of date.");
     expect(old.querySelector(".project-synced")?.textContent).toBe("Last synced 5 min ago");
     expect(old.querySelector(".project-stale")?.getAttribute("role")).toBe("status");
-    const empty = await page(view({ groups: [], progress: { done: 0, total: 0 }, needsYou: 0 }));
+    const empty = await page(view({ steps: [], progress: { done: 0, total: 0 }, needsYou: 0 }));
     expect(empty.querySelector(".project-empty")?.textContent).toMatch(/^No members you can see yet/);
-    expect(empty.querySelector("table")).toBeNull();
+    expect(empty.querySelector(".project-steps")).toBeNull();
   });
 
   it("draws the page's shell before the project is read", async () => {
@@ -328,15 +368,15 @@ describe("mountProject", () => {
     const m = manual();
     let answer: () => Response = () => json(view());
     const app = await page(() => answer(), NOW, m.refresh);
-    answer = () => json(view({ title: "SSO for every tenant", progress: { done: 2, total: 3 } }));
+    answer = () => json(view({ title: "SSO for every tenant", progress: { done: 2, total: 5 } }));
     m.fires.at(-1)!();
     await vi.waitFor(() => expect(app.querySelector("h1")?.textContent).toBe("SSO for every tenant"));
-    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done");
+    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 5 done");
     expect(app.querySelector('.breadcrumb [aria-current="page"]')?.textContent).toBe("SSO for every tenant");
     answer = () => new Response("", { status: 503 });
     m.fires.at(-1)!();
     await vi.waitFor(() => expect(app.querySelector(".list-tools .notice")?.textContent).toBe("This project is unavailable (503)."));
-    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 3 done"); // the last view stays
+    expect(app.querySelector(".project-progress")?.textContent).toBe("2 of 5 done"); // the last view stays
   });
 
   it("changes only the age when a refresh brings nothing new, and keeps the focus when it does", async () => {
@@ -349,18 +389,17 @@ describe("mountProject", () => {
     const synced = app.querySelector(".project-synced")!;
     expect(synced.textContent).toBe("Last synced just now");
     expect(synced.closest("[role=status], [aria-live]")).toBeNull();
-    const link = app.querySelector<HTMLElement>("table.project-members a")!;
+    const link = app.querySelector<HTMLElement>('.project-card[data-keep="acme/web#9"] a.task-link')!;
     link.focus();
     now += 120_000;
     v = view({ observedAt: "2026-12-16T10:03:11Z" });
     m.fires.at(-1)!();
     await vi.waitFor(() => expect(synced.textContent).toBe("Last synced 1 min ago"));
     expect(link.isConnected).toBe(true);
-    const [first, ...rest] = v.groups[0].members;
-    v = view({ groups: [{ repository: "acme/platform", members: [{ ...rest[0], issue: 400 }, first, ...rest] }] });
+    v = view({ steps: [{ number: 1, state: "now", members: [member(400, "First"), ...view().steps[1].members] }] });
     m.fires.at(-1)!();
     await vi.waitFor(() => expect(link.isConnected).toBe(false));
-    expect(document.activeElement?.textContent).toBe("#413 OIDC client");
+    expect(document.activeElement?.textContent).toBe("Tenant picker");
     app.remove();
   });
 
@@ -378,24 +417,10 @@ describe("mountProject", () => {
     expect((root.querySelector("a.project-new-task") as HTMLAnchorElement).hidden).toBe(true);
   });
 
-  it("renders a by @login author chip on project member rows via textContent", async () => {
-    const v = view({
-      groups: [
-        { repository: "acme/platform", members: [
-          { issue: 413, title: "OIDC client", url: "https://github.com/acme/platform/issues/413", state: "open", room: "h2k9x4mb",
-            author: "alice", status: { kind: "running", icon: "●", text: "Implementing" }, needsYou: false, costMicroUSD: 0 },
-          { issue: 414, title: "Untrusted", url: "https://github.com/acme/platform/issues/414", state: "open", room: "j3k9x4mc",
-            author: "<img src=x onerror=alert(1)>", needsYou: false, costMicroUSD: 0 },
-          { issue: 415, title: "No task yet", url: "https://github.com/acme/platform/issues/415", state: "open", needsYou: false, costMicroUSD: 0 },
-        ] },
-      ],
-    });
-    const app = await page(v);
-    const trs = [...app.querySelectorAll("table.project-members tbody tr")];
-    expect(trs[0].querySelector(".chip-author")?.textContent).toBe("by @alice");
-    expect(trs[1].querySelector(".chip-author")?.textContent).toBe("by @<img src=x onerror=alert(1)>");
-    expect(app.querySelector("table.project-members img")).toBeNull();
-    expect(trs[2].querySelector(".chip-author")).toBeNull();
+  it("sets an author's login as text", async () => {
+    const app = await page(view({ steps: [{ number: 1, state: "now", members: [member(413, "OIDC client", { author: "<img src=x onerror=alert(1)>" }), member(415, "No task yet")] }] }));
+    expect([...app.querySelectorAll(".project-card")].map((c) => text(c.querySelector(".chip-author")))).toEqual(["by @<img src=x onerror=alert(1)>", undefined]);
+    expect(app.querySelector(".project-steps img")).toBeNull();
   });
 
   it("toggles Notify me / Notifying you in the project header via PUT and DELETE /api/subscriptions/project/{id}", async () => {
--- a/web/test/rooms-table.test.ts
+++ b/web/test/rooms-table.test.ts
@@ -3,7 +3,7 @@
 import { readFileSync } from "node:fs";
 import { join } from "node:path";
 import { describe, expect, it } from "vitest";
-import { rowCells, sortRooms, statusCell, type RoomRow } from "../src/rooms-table";
+import { rowCells, sortRooms, statusLineOf, type RoomRow } from "../src/rooms-table";
 
 const base = { owner: "", driver: "", dataClass: "internal", lastSeq: 1, phase: "Active" };
 const rows: RoomRow[] = [
@@ -20,16 +20,13 @@ describe("rooms-table.ts", () => {
   });
 });
 
-describe("statusCell", () => {
+describe("statusLineOf", () => {
   it("shows the status words with the raw phase as the tooltip, and the phase chip without a status", () => {
-    const td = statusCell({ kind: "running", icon: "●", text: "Running — implementer, 20 s" }, "Implementing");
-    expect(td.className).toBe("status");
-    expect(td.title).toBe("Implementing");
-    expect(td.querySelector(".row-status")?.getAttribute("data-kind")).toBe("running");
-    expect(td.querySelector(".row-status-words")?.textContent).toBe("Running — implementer");
-    const chip = statusCell(undefined, "Open");
-    expect(chip.querySelector("span.chip.chip-phase")?.textContent).toBe("Open");
-    expect(chip.title).toBe("");
+    const line = statusLineOf({ kind: "running", icon: "●", text: "Running — implementer, 20 s" }, "Implementing");
+    expect([line.className, line.dataset.kind, line.title]).toEqual(["row-status", "running", "Implementing"]);
+    expect(line.querySelector(".row-status-words")?.textContent).toBe("Running — implementer");
+    const chip = statusLineOf(undefined, "Open");
+    expect([chip.className, chip.textContent, chip.title]).toEqual(["chip chip-phase", "Open", ""]);
   });
 });
 
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/projects.test.ts test/icons.test.ts test/layout.test.ts test/rooms-table.test.ts test/contrast.test.ts
```

Expected: 23 tests fail, in three files. Most say `Cannot read properties of undefined (reading 'length')`: the page looks for `groups`.

- [ ] **Step 3: Write the page**

````diff
--- a/web/src/icons.ts
+++ b/web/src/icons.ts
@@ -32,6 +32,7 @@ const paths = {
   dot: ["M8 4.5a3.5 3.5 0 1 0 0 7a3.5 3.5 0 1 0 0-7z"],
   circle: ["M8 3.25a4.75 4.75 0 1 0 0 9.5a4.75 4.75 0 1 0 0-9.5z"],
   square: ["M4.25 4.25h7.5v7.5h-7.5z"],
+  hourglass: ["M4.5 2.5h7M4.5 13.5h7", "M5.3 2.7c0 3 5.4 3.4 5.4 5.3s-5.4 2.3-5.4 5.3", "M10.7 2.7c0 3-5.4 3.4-5.4 5.3s5.4 2.3 5.4 5.3"],
 } as const;
 
 export type IconName = keyof typeof paths;
@@ -62,7 +63,7 @@ export function icon(name: IconName, label?: string): SVGSVGElement {
 // internal/summary mirrors it); the page draws this instead, so the line matches the icon set.
 const STATUS: Record<string, IconName> = {
   running: "dot", queued: "circle", "waiting-you": "clock", "waiting-other": "clock", "waiting-pr": "clock",
-  waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square",
+  waiting: "clock", finished: "check", done: "check", failed: "x", stopped: "square", "not-started": "circle",
 };
 
 // statusIcon is the decorative glyph for a run-status kind, null for a kind it does not know.
--- a/web/src/projects.ts
+++ b/web/src/projects.ts
@@ -2,7 +2,7 @@
 
 // The Projects view: the index of the maku projects the viewer may read (/projects) and one
 // project's page (/projects/{id}), both on the shared shell. A project is a GitHub umbrella issue
-// and its sub-issues as the broker filtered them for this viewer: the pages group and report, and
+// and its sub-issues as the broker filtered them for this viewer, by step: the pages report, and
 // start nothing. Titles come from GitHub and are set as text, never as markup.
 
 import { copyButton } from "./copy";
@@ -14,9 +14,11 @@ import { plural, usd } from "./format";
 import { api, SignInRequired } from "./api";
 import { mountAutoRefresh, type AutoRefreshOptions } from "./autorefresh";
 import { el } from "./controls";
+import { icon } from "./icons";
 import { INTROS } from "./intros";
 import { emptyState, loadingSkeleton, renderFetchError } from "./states";
-import { authorChip, cell, statusCell, type RowStatus } from "./rooms-table";
+import { cardLink } from "./rooms-list";
+import { authorChip, cell, statusLineOf, type RowStatus } from "./rooms-table";
 import { mountShell, tabTitle } from "./shell";
 import { mountFollowButton } from "./subscription";
 import { ago } from "./summary";
@@ -32,20 +34,26 @@ export interface ProjectRow {
 
 export interface ProjectPullRequest { repository: string; number: number; state: string; url: string }
 
-// A member of a project: room is its newest task's room, status that room's status line (absent
-// once the room is gone), project the id of a nested project when the member is itself an umbrella.
+// What a member needs from the viewer: the card in room it leads to, and the broker's words for the act.
+export interface ProjectNeed { room: string; kind: string; id: string; label: string; text: string }
+
+// A member of a project: status says where it stands and reason is the same as one closed word, which
+// picks its look. room is its newest task's room, waitedBy how many issues wait for it, project the id
+// of a nested project when the member is itself an umbrella.
 export interface ProjectMember {
-  issue: number; title: string; url: string; state: string; room?: string; author?: string; status?: RowStatus; needsYou: boolean;
+  repository: string; issue: number; title: string; url: string; state: string; room?: string; author?: string;
+  status: RowStatus; reason: string; needsYou: boolean; need?: ProjectNeed; waitedBy?: number;
   pullRequests?: ProjectPullRequest[]; costMicroUSD: number; project?: string;
 }
 
-export interface ProjectGroup { repository: string; members: ProjectMember[] }
+// One step: issues that wait for nothing but earlier steps. restricted counts those the viewer cannot see.
+export interface ProjectStep { number: number; state: "done" | "now" | "later"; members: ProjectMember[]; restricted?: number }
 
 // project/v1, GET /api/projects/{id}. costMicroUSD is absent while restricted is above zero.
 export interface ProjectView {
   schema: "project/v1"; id: string; title: string; url: string; repository: string; issue: number; state: string;
   closedAt?: string; observedAt?: string; progress: ProjectProgress; needsYou: number; costMicroUSD?: number;
-  restricted: number; unserved: number; truncated: number; following?: boolean; groups: ProjectGroup[];
+  restricted: number; unserved: number; truncated: number; following?: boolean; steps: ProjectStep[];
 }
 
 // A project's id, as the broker names it.
@@ -63,7 +71,7 @@ export function projectRoute(pathname: string): { id?: string } | null {
   return m ? { id: m[1] } : null;
 }
 
-// progressWords is the closed members over the visible ones, in words: no bar to misread.
+// progressWords is the finished members over the visible ones, in words: no bar to misread.
 export function progressWords(p: ProjectProgress): string {
   return `${p.done} of ${p.total}`;
 }
@@ -201,7 +209,7 @@ export async function mountProjects(app: HTMLElement, get: typeof fetch = fetch,
   await refetch();
 }
 
-// footerWords is the line below the groups: the members the viewer cannot see, those outside this
+// footerWords is the line below the steps: the members the viewer cannot see, those outside this
 // factory and those beyond the cap. Empty when all three are zero.
 function footerWords(v: ProjectView): string {
   const parts: string[] = [];
@@ -211,56 +219,109 @@ function footerWords(v: ProjectView): string {
   return parts.join(" · ");
 }
 
-const MEMBER_COLUMNS = ["Issue", "Status", "Pull requests", "Cost"];
-
-function memberRow(m: ProjectMember, repository: string): HTMLTableRowElement {
-  const text = [`#${m.issue}`, m.title].filter(Boolean).join(" ");
-  const tr = document.createElement("tr");
-  tr.dataset.keep = `${repository}#${m.issue}`;
-  const name = cell("td");
-  // A nested project opens its own page and a member with a task its room, through the row's
-  // stretched link; any other member is the issue on GitHub.
-  const inside = m.project ? `/projects/${encodeURIComponent(m.project)}` : m.room ? `/r/${encodeURIComponent(m.room)}` : "";
-  if (inside) {
-    tr.className = "room-row";
-    name.append(el("a", { className: "task-link", href: inside, textContent: text }));
-  } else {
-    name.append(outLink(text, m.url));
-  }
-  if (m.needsYou) name.append(" ", el("span", { className: "needs-pill", textContent: "Needs you" }));
+// repoIn is a repository's name for someone reading about home: without the owner when they share it.
+function repoIn(home: string, repository: string): string {
+  const [owner, name] = repository.split("/");
+  return owner.toLowerCase() === home.split("/")[0].toLowerCase() ? name : repository;
+}
+
+const keyOf = (m: ProjectMember): string => `${m.repository}#${m.issue}`;
+// dotted joins facts on one line; the dot stays with the fact before it, so no line starts with one.
+const dotted = (...facts: (string | false)[]): string => facts.filter(Boolean).join("\u00a0· ");
+
+const nameOf = (m: ProjectMember, home: string): string => `${repoIn(home, m.repository)}#${m.issue}`;
+const issueLink = (m: ProjectMember, home: string): Node => outLink(nameOf(m, home), m.url, "project-ref");
+
+// issueTitle leads to the issue's own project, else to its task's room, from anywhere on its card or line
+// (.task-link); an issue with neither is text.
+function issueTitle(m: ProjectMember): HTMLElement {
+  const href = m.project ? `/projects/${encodeURIComponent(m.project)}` : m.room ? `/r/${encodeURIComponent(m.room)}` : "";
+  const textContent = m.title || `#${m.issue}`;
+  return href ? el("a", { className: "project-title task-link", href, textContent }) : el("span", { className: "project-title", textContent });
+}
+
+// What waits for another issue, and for nobody, draws an hourglass: the clock is for what waits for a person.
+const HELD = ["circle", "hidden", "blocked"];
+
+function memberCard(m: ProjectMember, home: string): HTMLLIElement {
+  const li = el("li", { className: "project-card" });
+  li.dataset.keep = keyOf(m);
+  li.dataset.reason = m.reason;
+  li.append(issueLink(m, home));
+  if (m.costMicroUSD > 0) li.append(el("span", { className: "project-card-cost", textContent: usd(m.costMicroUSD) }));
+  const status = statusLineOf(m.status, "");
+  if (HELD.includes(m.reason)) status.querySelector(".row-status-icon")?.replaceChildren(icon("hourglass"));
+  li.append(issueTitle(m), status);
+  const more = el("p", { className: "project-card-more" });
   const by = authorChip(m.author);
-  if (by) name.append(" ", by);
-  const prs = cell("td");
-  const links = el("span", { className: "pr-links" });
+  if (by) more.append(by);
   for (const pr of m.pullRequests ?? []) {
     const one = el("span", { className: "pr-link" });
-    one.append(outLink(pr.repository === repository ? `#${pr.number}` : `${pr.repository}#${pr.number}`, pr.url), " ",
-      el("span", { className: "pr-state", textContent: pr.state }));
-    links.append(one);
+    const repo = pr.repository === m.repository ? "" : repoIn(m.repository, pr.repository);
+    one.append(outLink(`${repo}#${pr.number}`, pr.url), " ", el("span", { className: "pr-state", textContent: pr.state }));
+    more.append(one);
   }
-  if (links.childElementCount > 0) prs.append(links);
-  // The room's status line when it has one, else the issue's own state as a chip.
-  tr.append(name, statusCell(m.status, m.state === "closed" ? "Closed" : "Open"), prs, cell("td", m.costMicroUSD > 0 ? usd(m.costMicroUSD) : "—"));
-  return labelCells(tr, MEMBER_COLUMNS);
+  if (more.childElementCount > 0) li.append(more);
+  return li;
 }
 
-function groupSection(g: ProjectGroup): HTMLElement {
-  const table = el("table", { className: "rooms project-table project-members" });
-  table.setAttribute("aria-label", `Members in ${g.repository}`);
-  const head = document.createElement("tr");
-  head.append(...MEMBER_COLUMNS.map((h) => cell("th", h)));
-  const thead = document.createElement("thead");
-  thead.append(head);
-  const tbody = document.createElement("tbody");
-  tbody.append(...g.members.map((m) => memberRow(m, g.repository)));
-  table.append(thead, tbody);
-  const section = el("section", { className: "project-group" });
-  section.append(el("h2", { textContent: g.repository }), table);
-  return section;
+function finishedLine(m: ProjectMember, home: string): HTMLElement {
+  const p = el("p", { className: "project-finished" });
+  p.dataset.keep = keyOf(m);
+  p.append(issueLink(m, home), " ", issueTitle(m), " ",
+    el("span", { className: "project-how", textContent: dotted(m.status.text, m.costMicroUSD > 0 && usd(m.costMicroUSD)) }));
+  return p;
+}
+
+// finishedPart is what a step finished, on one line: the issue, or how many there are, which opens. One that was
+// dropped is closed, not done.
+function finishedPart(members: ProjectMember[], home: string): HTMLElement[] {
+  const lines = members.map((m) => finishedLine(m, home));
+  if (lines.length < 2) return lines;
+  const fold = el("details", { className: "project-fold" });
+  const cost = members.reduce((sum, m) => sum + m.costMicroUSD, 0);
+  const how = members.some((m) => m.reason === "dropped") ? "closed" : "done";
+  fold.append(el("summary", { textContent: dotted(`${lines.length} issues ${how}`, cost > 0 && usd(cost)) }), ...lines);
+  return [fold];
+}
+
+function stepItem(s: ProjectStep, home: string): HTMLLIElement {
+  const li = el("li", { className: "project-step" });
+  li.dataset.keep = `step ${s.number}`;
+  li.dataset.state = s.state;
+  if (s.state === "now") li.setAttribute("aria-current", "step");
+  // The mark is the heading for the eye; a finished step shows it alone, beside its one line.
+  const mark = el("span", { className: "project-mark" });
+  mark.setAttribute("aria-hidden", "true");
+  mark.append(s.state === "done" ? icon("check") : String(s.number));
+  const name = el("h2", { className: s.state === "done" ? "sr-only" : "project-step-name",
+    textContent: dotted(`Step ${s.number}`, s.state !== "later" && s.state) });
+  li.append(mark, name);
+  const over = (m: ProjectMember) => m.reason === "done" || m.reason === "dropped";
+  const left = s.members.filter((m) => !over(m));
+  if (left.length > 0) {
+    const cards = el("ul", { className: "project-cards" });
+    cards.append(...left.map((m) => memberCard(m, home)));
+    li.append(cards);
+  }
+  li.append(...finishedPart(s.members.filter(over), home));
+  if (s.restricted) li.append(el("p", { className: "project-unread", textContent: `${plural(s.restricted, "issue", "issues")} you can't see` }));
+  return li;
+}
+
+// needItem is one thing the project waits on the viewer for: the act, the issue, and what it holds back.
+function needItem(m: ProjectMember, need: ProjectNeed, home: string): HTMLLIElement {
+  const li = el("li", { className: "project-need" });
+  li.dataset.keep = `need ${keyOf(m)}`;
+  const act = el("a", { className: "primary", href: cardLink(need.room, need), textContent: need.label });
+  act.setAttribute("aria-label", `${need.label}: ${m.title}`);
+  li.append(icon("clock"), el("p", { className: "project-need-ask", textContent: need.text }),
+    el("p", { className: "project-need-why", textContent: dotted(`${nameOf(m, home)} ${m.title}`, !!m.waitedBy && plural(m.waitedBy, "issue waits for it", "issues wait for it")) }), act);
+  return li;
 }
 
-// projectBody is the page under its header: the totals, one section per repository, and the counts of
-// what is not listed.
+// projectBody is the page under its header: the totals, what needs the viewer, the steps in order, and the
+// counts of what is not listed.
 function projectBody(v: ProjectView): Node[] {
   const summary = el("p", { className: "project-summary" });
   summary.append(el("span", { className: "project-progress", textContent: `${progressWords(v.progress)} done` }));
@@ -275,17 +336,27 @@ function projectBody(v: ProjectView): Node[] {
   umbrella.append(outLink(`${v.repository}#${v.issue}`, v.url));
   summary.append(umbrella);
   const out: Node[] = [summary];
-  if (v.groups.length === 0) {
+  const needs = v.steps.flatMap((s) => s.members).flatMap((m) => (m.need ? [needItem(m, m.need, v.repository)] : []));
+  if (needs.length > 0) {
+    const list = el("ul", { className: "project-needs" });
+    list.setAttribute("aria-label", "Needs you");
+    list.append(...needs);
+    out.push(list);
+  }
+  if (v.steps.length === 0) {
     out.push(el("p", { className: "project-empty", textContent: "No members you can see yet. Add sub-issues to the umbrella issue on GitHub." }));
+  } else {
+    const steps = el("ol", { className: "rooms project-steps" });
+    steps.append(...v.steps.map((s) => stepItem(s, v.repository)));
+    out.push(steps);
   }
-  out.push(...v.groups.map(groupSection));
   const foot = footerWords(v);
   if (foot) out.push(el("p", { className: "project-footer", textContent: foot }));
   return out;
 }
 
 // mountProject renders /projects/{id}: the shell with a breadcrumb back to the index, the totals,
-// and the members grouped by repository. The project is read before the shell is mounted, so the
+// what needs the viewer and the members by step. The project is read before the shell is mounted, so the
 // header carries its title from the first paint. A project that is missing, or that the viewer may
 // not read, is one message; one that cannot be read is an error beside Retry. It refreshes on its
 // own (refresh carries that control's clock and storage, and now the page's clock, for tests).
--- a/web/src/rooms-table.ts
+++ b/web/src/rooms-table.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 // One row of GET /api/rooms as data: its order, its search and its words. The Rooms list
-// (rooms-list.ts) and the project pages' tables (projects.ts) draw it.
+// (rooms-list.ts) and the project pages (projects.ts) draw it.
 
 import { statusIcon } from "./icons";
 import { needType, needTypeRank } from "./needs";
@@ -202,16 +202,6 @@ export function statusLineOf(st: RowStatus | undefined, phase: string): HTMLElem
   return line;
 }
 
-// statusCell is that line in a table's cell.
-export function statusCell(st: RowStatus | undefined, phase: string): HTMLElement {
-  const line = statusLineOf(st, phase);
-  const td = cell("td", line);
-  td.className = "status";
-  td.title = line.title;
-  line.removeAttribute("title");
-  return td;
-}
-
 // authorChip renders a task author's GitHub login as untrusted text ("by @login"), or undefined when empty.
 export function authorChip(author?: string): HTMLSpanElement | undefined {
   const login = author?.trim().replace(/^@/, "");
````

- [ ] **Step 4: Write its style**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -348,7 +348,8 @@ Borders are 1 px, with the side stripes listed under Don't as the only exception
 - **Background:** Panel (`--card`).
 - **Shadow Strategy:** none (see Elevation & Depth).
 - **Border:** 1 px hairline. A refused call tones its border `--warning-border`, a failed call
-  `--destructive`. A pending approval or need keeps a 3 px `--warning-border` bar on its left
+  `--destructive`. On a project's page an issue that needs you wears `--warning-border` and a running
+  one `--primary`, each beside the words that say so. A pending approval or need keeps a 3 px `--warning-border` bar on its left
   edge (the owner's choice, #345), drawn straight between the 16 px corners, never bent round
   them. An expired approval (`data-state="expired"`) greys that bar to `--border` and sets
   `Expired` in bold `--warning-foreground`: a word plus a tone, never the tone alone.
@@ -435,6 +436,21 @@ the status, the repository, the pull request and the age at the small size. A ro
 with an outlined link that names the act; the list links to the card and never acts. The page's one
 primary act (`ShellOptions.action`) stands in the title row at every width.
 
+### Project page
+A project reads from top to bottom (`projectBody`, `projects.ts`): the summary line, what needs you, then the
+steps.
+- **What needs you** is one amber banner per act: the act in words, then the issue and how many wait for it,
+  and the page's blue answer at its end. So **New task** is a plain button here.
+- **The steps** are an `<ol>` with one 28 px mark per step on a 2 px line: a green check once the step is
+  finished, a blue disc for the first step with work left (`aria-current="step"`), a plain number after it. The
+  mark is decorative; the step's `h2`, set as an eyebrow, says the same.
+- **A finished step is one line:** its issue, or "3 issues done · $9.20", a fold that opens on them. Finished
+  issues of a step with work left go the same way, under its cards.
+- **Every other issue is a card** (`memberCard`): its number (GitHub) and cost, its title (its task, from
+  anywhere on the card), then the line that says where it stands. `data-reason` picks the look. An issue that
+  waits for another has no fill and an hourglass; the clock is for what waits for a person.
+- The order and every word come from the broker: the page sorts nothing and explains nothing of its own.
+
 ### Options
 An **Options** button opens a panel (`disclosure.ts`) for what is set once or rarely; its accessible name
 lists what is inside. "More" is the bottom bar's word alone. It is no ARIA menu: it
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -247,7 +247,7 @@ summary { padding-block: max(0px, (var(--hit) - 1lh) / 2); }
    kicker. The rules below keep each one's colour. The settings dt keeps the body's leading, so it
    sits on its value's line. */
 .rooms th, .page-header .fact-label, .policy-header dt, .workflow-label, .brief-kind, .t-sec,
-.controls h2, .controls .group-room > summary, .controls .group-label, .shots-head {
+.project-step-name, .controls h2, .controls .group-room > summary, .controls .group-label, .shots-head {
   font: 500 var(--text-eyebrow)/var(--leading-eyebrow) var(--font-mono); text-transform: uppercase; letter-spacing: 0.08em;
 }
 .waiting, .closed, .mark-text, .sys, .hint, .approval-meta, .run-status-words { text-wrap: pretty; }
@@ -1337,14 +1337,13 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .rooms a.chip-project { display: inline-block; max-width: 24ch; margin-left: 6px; overflow: hidden; text-overflow: ellipsis; vertical-align: bottom; color: var(--link); text-decoration: none; }
 .rooms a.chip-project:hover { text-decoration: underline; }
 .rooms a.chip-project:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
-/* Task author attribution on room rows and project member rows. */
+/* Task author attribution on room rows and a project's cards. */
 .rooms .chip-author {
   display: inline-block; max-width: 24ch; margin-left: 6px; overflow: hidden;
   text-overflow: ellipsis; vertical-align: bottom;
   color: var(--muted-foreground); background: transparent; border-color: var(--border);
 }
-/* Follow / Following toggle button on project and room headers. On the project page, Following
-   uses a bordered primary tint so it stays distinct from the solid-primary New task CTA beside it. */
+/* Follow / Following toggle button on project and room headers. */
 .follow-sub {
   display: inline-flex; align-items: center; gap: 6px; min-height: var(--hit); padding: 0 12px;
   border: 1px solid var(--border); border-radius: var(--radius-control);
@@ -1386,8 +1385,8 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 /* An ordinary owner/name reads on one or two lines; one as long as GitHub allows breaks anywhere, so it
    never pushes the columns after it out of the window. */
 .rooms td.repo { min-width: 14ch; overflow-wrap: anywhere; }
-/* Projects (projects.ts). The index and a project's member tables are rooms tables: the same
-   card, the same stretched row link, the same status line. Their first column is the name. */
+/* Projects (projects.ts). The index is a rooms table: the same card, the same stretched row link.
+   Its first column is the name. */
 .rooms.project-table th:first-child, .rooms.project-table .room-row td:first-child { width: auto; white-space: normal; }
 .project-index .project-issue { color: var(--muted-foreground); font-size: var(--text-small); overflow-wrap: anywhere; }
 .project { padding-bottom: var(--space-8); }
@@ -1401,12 +1400,71 @@ table.rooms { width: calc(100% - 32px); margin: 0 16px; border-collapse: collaps
 .projects-make p { margin: 0; }
 .projects-make button { min-height: var(--hit); }
 .project-stale { margin: 0; padding: 0 16px 8px; color: var(--warning-foreground); font-size: var(--text-small); }
-.project-group h2 { margin: var(--space-6) 16px var(--space-2); font-size: var(--text-body); line-height: var(--leading-body); font-weight: 700; }
-.project-members .needs-pill { margin-left: 8px; }
-.project-members .pr-links { display: inline-flex; flex-wrap: wrap; gap: 4px 12px; }
-.project-members .pr-state { color: var(--muted-foreground); font-size: var(--text-small); }
+/* A project's page by step: what needs the viewer, then one mark per step on a line, each with its cards.
+   The steps are .rooms for the status line, the author's chip and the stretched link. */
+:is(.project-needs, .project-steps, .project-cards) { list-style: none; margin: 0; padding: 0; }
+.project .project-needs { display: grid; gap: 12px; margin: 12px 16px 0; }
+.project-need {
+  display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 0 8px; align-items: center; padding: 16px;
+  border: 1px solid var(--warning-border); border-radius: var(--radius-md); background: color-mix(in srgb, var(--warning) 12%, var(--card));
+}
+.project-need > .icon { color: var(--warning-border); }
+.project-need p { margin: 0; }
+.project-need-ask { color: var(--warning-foreground); font-weight: 700; }
+.project-need .project-need-why { grid-column: 2; grid-row: 2; color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); }
+.project-need > a { grid-column: 3; grid-row: 1 / span 2; margin-left: 8px; }
+.project .project-steps { margin: 24px 16px 0; }
+.project-step { position: relative; display: grid; grid-template-columns: 28px minmax(0, 1fr); gap: 6px 16px; padding-bottom: 24px; }
+.project-step:not(:last-child)::before { content: ""; position: absolute; left: 13px; top: 32px; bottom: 4px; width: 2px; background: var(--border); }
+.project-step > :not(.project-mark) { grid-column: 2; min-width: 0; margin-block: 0; }
+.project-mark {
+  display: grid; place-items: center; box-sizing: border-box; width: 28px; height: 28px; border: 1px solid var(--muted-foreground); border-radius: var(--radius-pill);
+  background: var(--card); color: var(--muted-foreground); font: 500 var(--text-small)/var(--leading-small) var(--font-mono);
+}
+[data-state="done"] > .project-mark { border-color: var(--success); color: var(--success); }
+[data-state="now"] > .project-mark { border-color: var(--primary); background: var(--primary); color: var(--primary-foreground); }
+.project-step-name { align-self: center; color: var(--muted-foreground); }
+.project-cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr)); gap: 12px; }
+.project-card {
+  display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 2px 12px; align-content: start; padding: 16px;
+  border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card);
+}
+.project-card > :not(.project-ref, .project-card-cost) { grid-column: 1 / -1; }
+.project-card[data-reason="needs_you"] { border-color: var(--warning-border); }
+.project-card[data-reason="running"] { border-color: var(--primary); }
+.project-card:is([data-reason="circle"], [data-reason="hidden"], [data-reason="blocked"]) { background: transparent; }
+.project-card:has(.task-link):is(:hover, :focus-within) { background: color-mix(in srgb, var(--primary) 6%, var(--card)); }
+.project-card .row-status { align-items: start; font-size: var(--text-small); line-height: var(--leading-small); }
+.project-card .row-status-icon { padding-top: 3px; }
+.project-card[data-reason="needs_you"] .row-status { color: var(--warning-foreground); }
+.project-card:is([data-reason="circle"], [data-reason="hidden"], [data-reason="blocked"]) :is(.row-status, .row-status .row-status-icon) { color: var(--muted-foreground); }
+.project-card-cost { color: var(--muted-foreground); font-size: var(--text-small); line-height: var(--leading-small); font-variant-numeric: tabular-nums; }
+.project-card-more { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; margin: 6px 0 0; font-size: var(--text-small); line-height: var(--leading-small); }
+.project-card-more .chip-author { margin-left: 0; }
+.project-card-more .pr-state { color: var(--muted-foreground); }
+.project-ref { justify-self: start; font: 500 var(--text-small)/var(--leading-small) var(--font-mono); text-decoration: none; }
+.project-ref:hover { text-decoration: underline; }
+.project-title { color: inherit; font-weight: 700; }
+.project-how { color: var(--muted-foreground); }
+.project :is(.project-need p, .project-ref, .project-title, .row-status-words, .project-how) { overflow-wrap: anywhere; }
+/* The title's link covers its card or its line; any other link sits above it, and reaches the target height
+   over the card's own padding. */
+:is(.project-card, .project-finished) { position: relative; }
+:is(.project-card, .project-finished) a:not(.task-link) { position: relative; z-index: 1; }
+.project-card .project-ref::after { content: ""; position: absolute; inset: calc(24px - var(--hit)) -8px -4px -16px; }
+.project-card-more a::after { content: ""; position: absolute; inset: calc((100% - var(--hit)) / 2) -4px; }
+/* A finished step is one line beside its mark: the issue, or the fold that counts them. */
+.project-step[data-state="done"] > .project-finished { padding-top: 1px; }
+.project-step[data-state="done"] > .project-fold { margin-top: -6px; }
+.project-fold > .project-finished { margin: 0 0 6px 17px; }
+.project-unread { color: var(--muted-foreground); font-size: var(--text-small); line-height: 28px; }
 .project-footer, .project-empty { margin: 0; padding: 12px 16px 0; color: var(--muted-foreground); font-size: var(--text-small); }
 .project-empty a { color: var(--link); }
+@media (max-width: 640px) {
+  .project-need { grid-template-columns: auto minmax(0, 1fr); }
+  .project-need .project-need-why { grid-column: 1 / -1; margin-top: 2px; }
+  .project-need > a { grid-column: 1 / -1; grid-row: auto; justify-self: start; margin: 12px 0 0; }
+}
 @media (max-width: 600px) {
   /* A phone stacks a project's cells under its name, each with its column's word. */
   .project-table, .project-table tbody { display: block; }
@@ -2268,8 +2326,8 @@ button.copy-command { min-height: 0; padding: 0 8px; font-size: var(--text-small
 .new-task-project { margin: 0; display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; font-size: var(--text-small); }
 .new-task-project-name { font-weight: 700; }
 .new-task-filed-project { margin: 0; font-size: var(--text-small); }
-/* New task on a project's page: a link drawn as the Rooms page's New task button. */
-.project-new-task { display: inline-flex; align-items: center; min-height: var(--hit); box-sizing: border-box; border: 1px solid var(--primary); border-radius: var(--radius-control); padding: 0 12px; background: var(--primary); color: var(--primary-foreground); text-decoration: none; font-weight: 700; }
+/* New task on a project's page: a link drawn as a plain button. The page's blue answer is what needs you. */
+.project-new-task { display: inline-flex; align-items: center; min-height: var(--hit); box-sizing: border-box; border: 1px solid var(--border); border-radius: var(--radius-control); padding: 0 12px; background: var(--card); color: var(--card-foreground); text-decoration: none; font-size: var(--text-small); font-weight: 500; }
 .project-new-task:hover { box-shadow: var(--shadow-border-hover); }
 .project-new-task:focus-visible { outline: 2px solid var(--ring); outline-offset: 2px; }
 .new-task-preview { display: grid; gap: 10px; border-top: 1px solid var(--border); padding-top: 12px; }
````

- [ ] **Step 5: See them pass, and build the bundle**

```bash
cd web && npx tsc --noEmit && npx vitest run test/projects.test.ts test/icons.test.ts test/layout.test.ts test/rooms-table.test.ts test/contrast.test.ts && npm run build
```

- [ ] **Step 6: Say it in the reader pages**

The how-to has a ceiling of 1500 words and is close to it, so the table of reasons is in the concept page.

````diff
--- a/website/content/docs/concepts/projects.md
+++ b/website/content/docs/concepts/projects.md
@@ -8,8 +8,8 @@ diataxis: explanation
 A **maku project** is one GitHub issue, the **umbrella**, and every issue below it in GitHub's
 sub-issue tree. GitHub stays the source of truth for the project's name, its members and whether
 it is open. Maku mirrors that tree, joins each member to the task that works on it, and shows the
-whole feature on one page: what is done, what needs you, which pull requests are open and what it
-has cost.
+whole feature on one page, step by step: what is done, what needs you, what waits for what, which
+pull requests are open and what it has cost.
 
 A project groups work. It starts no run, holds no plan and has no budget: a member becomes a task
 only when a maintainer puts the trigger label on that member, as for any other issue.
@@ -22,7 +22,7 @@ only when a maintainer puts the trigger label on that member, as for any other i
    label is the factory's `projects.label`; with no label configured the feature is off.
 2. The factory's project poller finds the labelled issue, walks its sub-issues and writes a
    `Project` object: the umbrella's title and state, each member's issue, state, tasks and pull
-   requests. Nobody edits that object by hand.
+   requests, and the issues that block it. Nobody edits that object by hand.
 3. The broker reads the object, drops what the viewer may not see, and adds what only a live
    room knows: the member's status line and whether it waits on the viewer.
 4. The web UI renders the answer on `/projects` and `/projects/<id>`.
@@ -30,6 +30,33 @@ only when a maintainer puts the trigger label on that member, as for any other i
 Maku never writes to the umbrella. Closing the issue on GitHub closes the project; reopening it
 brings the project back.
 
+## The order of the steps {#the-order-of-the-steps}
+
+The order is GitHub's: the **blocked by** links between the issues. A member that nothing blocks is in
+step 1. Any other member comes one step after the last of those that block it. The web page,
+`maku project` and a coding agent's `project` tool read the same order.
+
+What blocks a member is done once its work is merged, or once its issue is closed as completed. An
+issue closed for another reason still holds what comes after it, and so does a change reverted since.
+An issue in a repository the factory does not serve is done only when it is closed as completed.
+
+The links are for reading. They start nothing and stop nothing: an issue given the trigger label runs
+at once, whatever blocks it. Only the parts of one split or handoff wait for each other.
+
+Each issue that is not finished says where it stands. With a task at work, that is the task's status.
+Otherwise:
+
+| The page says | What it means, and what to do |
+|---|---|
+| **Waits for #413 and web#88** | They come first. Nothing to do |
+| **Waits for #413: its change was reverted** | #413 was merged, then undone. Finish it, or remove the link on GitHub |
+| **Waits for #413: it was closed without being done** | #413 was closed as a duplicate, or as not planned. Reopen it, or remove the link |
+| **#12 and #14 wait for each other** | The links make a circle. Remove one |
+| **Waits for an issue Maku can't see** | GitHub counts a blocker it does not show to Maku, or one in a repository the factory does not serve is still open. Open the issue on GitHub to see which |
+| **Waits for an issue you can't see** | It is in a repository your GitHub account cannot read |
+| **A project of its own** | The issue is itself an umbrella: its card opens that project |
+| **Not started** | Nothing holds it back. Give it the trigger label when you want it |
+
 ## Who sees what
 
 A project follows the rule of the room list: what GitHub lets you read is what maku shows you.
@@ -40,7 +67,9 @@ A project follows the rule of the room list: what GitHub lets you read is what m
 | The umbrella's repository, not a member's | A count of members you cannot see; the project's cost total is withheld, since it would reveal their spend |
 | Not the umbrella's repository | No project: it is absent from the index, its page is `404`, and no room names it |
 
-Progress and "needs you" count only the members you see. An admin sees every project in full.
+Progress and "needs you" count only the members you see. A member you cannot read keeps its place in
+the order, as a count in its step, so the steps have the same numbers for everyone. An admin sees every
+project in full.
 A check that cannot run hides the member or the project rather than showing it.
 
 ## Limits
@@ -54,7 +83,7 @@ A check that cannot run hides the member or the project rather than showing it.
 | A closed project | Kept 30 days after its issue closes, then removed |
 | Freshness | One poll period, a minute by default; up to 10 minutes for the pull requests GitHub links to a member with no task |
 
-A labelled issue below another umbrella is its own project: it shows as one row in its parent and
+A labelled issue below another umbrella is its own project: it shows as one card in its parent and
 keeps its own members. Members in a repository the factory does not serve are counted, not
 listed. When GitHub cannot be read, the page keeps the last answer and says how old it is.
 
--- a/website/content/docs/use/interfaces/web-ui.md
+++ b/website/content/docs/use/interfaces/web-ui.md
@@ -106,8 +106,9 @@ and a no-install entry for Claude Code and OpenCode ([CLI]({{< relref "/docs/use
 
 `/projects` lists the projects you can see, each with its repositories, progress, what needs you
 and how many issues are open; tick **Closed** for those closed in the last 30 days. A project's page
-groups its members by repository, each row linking to its room or, with no task yet, to its issue.
-Its **New task** files straight into the project. How to make and use one:
+puts what needs you on top, then its issues step by step: a finished step on one line, then a card
+per issue, which opens its room and says where it stands or what it waits for. **New task** files
+straight into the project. How to make and use one:
 [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
 
 ## Routines {#routines}
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -11,15 +11,12 @@ aliases:
 description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, hand each one to the factory, and follow the whole feature on one page."
 ---
 
-A project shows one feature on one page: every issue under a GitHub umbrella issue, with the task
-that works on each. It groups and reports; it never starts a run. For what a project is and who may
-see it, read [Projects]({{< relref "/docs/concepts/projects.md" >}}).
+A project shows one feature on one page: every issue under a GitHub umbrella issue, step by step,
+with the task that works on each. It never starts a run. For what a project is and who may see it,
+read [Projects]({{< relref "/docs/concepts/projects.md" >}}).
 
 ![Projects. Umbrella issue, labelled maku/project; #413 API; #414 docs; #88 UI; #89 UI tests; Task and room; Project page: progress, needs you, cost; Umbrella issue, labelled maku/project to #413 API: sub-issue; Umbrella issue, labelled maku/project to #414 docs: sub-issue; Umbrella issue, labelled maku/project to #88 UI: sub-issue, other repo, same owner; and 4 more](/images/diagrams/docs-use-repositories-projects-projects.svg)
 
-Each viewer sees only the members in repositories their GitHub account can read; the page counts
-the rest without naming them.
-
 ## Before you start
 
 - Your operator turned the feature on: `projects.label` in the factory's configuration and
@@ -40,7 +37,7 @@ gh issue edit 412 --repo acme/platform --add-label maku/project
 Within a minute the project appears on `/projects`, with no member yet. A project can exist
 before its first task.
 
-## 2. Add sub-issues
+## 2. Add sub-issues, and their order
 
 Add each piece of work as a sub-issue of the umbrella, on GitHub
 ([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).
@@ -48,7 +45,14 @@ A sub-issue may sit in another repository of the same owner, and may have sub-is
 every issue below the umbrella is a member, eight levels deep at most. A factory follows up to 20
 open projects, 100 members each.
 
-Members show as plain rows that link to GitHub until a task works on them.
+Then say what waits for what: on the issue's page, **Relationships**, then **Mark as blocked by**, or
+with `gh` 2.94 or later:
+
+```bash
+gh issue edit 414 --repo acme/platform --add-blocked-by 413
+```
+
+The links set the steps you read. They hold nothing back: an issue you hand over starts at once.
 
 ## 3. Hand each sub-issue to the factory
 
@@ -59,21 +63,20 @@ would on any issue:
 gh issue edit 413 --repo acme/platform --add-label factory/ready
 ```
 
-The member's row now links to its room and shows the room's status line. Do not put the trigger
-label on the umbrella itself: the factory removes it and comments that the sub-issues are the way
-in.
+The issue's card now opens its room and shows its status. Do not put the trigger label on the
+umbrella itself: the factory removes it and comments that the sub-issues are the way in.
 
 ## 4. Follow the project
 
 Open **Projects**, then the project ([web UI]({{< relref "/docs/use/interfaces/web-ui.md#projects" >}})):
 
-- The header line gives the progress (closed members over the members you see), what needs you,
-  and the cost so far.
+- The first line gives the progress (finished members over those you see) and the cost. What needs
+  you comes next, each with its button.
+- Then the steps: a finished one on one line, the others as cards that open the room and say
+  [where each issue stands]({{< relref "/docs/concepts/projects.md#the-order-of-the-steps" >}}).
 - **Last synced** says when the factory last read the project from GitHub, and a line warns you
   when it has stopped.
-- Members are grouped by repository. A row opens its room, or the issue on GitHub when it has no
-  task.
-- A line under the groups counts what is not listed: members you cannot read, members in
+- A line under the steps counts what is not listed: members you cannot read, members in
   repositories the factory does not serve, and members past the first 100.
 
 In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 7: Look at it**

`web/preview` has no page for a project, so make a throwaway one with canned answers. Do not commit it.

`web/preview/steps.ts`:

```ts
import { mountProject, type ProjectMember, type ProjectView } from "../src/projects";
import { initTheme } from "../src/theme";

const issue = (number: number, title: string, reason: string, [kind, icon, text]: string[], over: Partial<ProjectMember> = {}): ProjectMember => {
  const repository = over.repository ?? "acme/platform";
  return { repository, issue: number, title, url: `https://github.com/${repository}/issues/${number}`, state: reason === "done" ? "closed" : "open",
    needsYou: false, costMicroUSD: 0, reason, status: { kind, icon, text }, ...over };
};
const waits = (text: string) => ["waiting", "⏳", text];
const view: ProjectView = {
  schema: "project/v1", id: "k3f7a2qz", title: "SSO for tenants", url: "https://github.com/acme/platform/issues/412", repository: "acme/platform", issue: 412,
  state: "open", observedAt: new Date().toISOString(), progress: { done: 2, total: 8 }, needsYou: 1, restricted: 1, unserved: 0, truncated: 0,
  steps: [
    { number: 1, state: "done", members: [
      issue(413, "OAuth callback", "done", ["done", "✓", "Merged in #420"], { room: "huwttc64", costMicroUSD: 3_100_000 }),
      issue(19, "Login page", "done", ["done", "✓", "Merged in #21"], { repository: "acme/web", room: "h2k9x4mb", costMicroUSD: 2_310_000 }),
    ] },
    { number: 2, state: "now", restricted: 1, members: [
      issue(414, "Session cookie <b>for tenants</b>", "needs_you", ["waiting-you", "⏳", "Waiting for you — approve a pending action"], { room: "26zfnuxm", author: "alice",
        needsYou: true, waitedBy: 2, need: { room: "26zfnuxm", kind: "approval", id: "a7", label: "Review", text: "Approve a pending action" } }),
      issue(20, "Tenant picker", "running", ["running", "●", "Running — implementer, 12 min"], { repository: "acme/web", room: "k3vlmkwq", costMicroUSD: 1_200_000 }),
    ] },
    { number: 3, state: "later", members: [
      issue(415, "Audit events", "blocked", waits("Waits for #414 and web#20")),
      issue(416, "Roles", "circle", waits("#416 and #417 wait for each other")),
      issue(417, "Groups", "circle", waits("#416 and #417 wait for each other")),
      issue(418, "Billing export", "hidden", waits("Waits for an issue Maku can't see")),
    ] },
  ],
};
const get = (async (url: RequestInfo | URL) => String(url).startsWith("/api/projects/")
  ? new Response(JSON.stringify(view)) : new Response("{}", { status: 404 })) as typeof fetch;
void mountProject(document.getElementById("app")!, "k3f7a2qz", get, initTheme());
```

```bash
cd web
cat > preview/steps.html <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/src/app.css">
<body><div id="app"></div><script type="module" src="/preview/steps.js"></script></body>
</html>
HTML
npx esbuild preview/steps.ts --bundle --format=esm --target=es2022 --outdir=preview
node preview/serve.mjs   # then open http://127.0.0.1:4180/preview/steps.html
```

Check in light, in dark and at 390 px: what needs you is on top with its button, step 1 is one line that opens, each waiting issue has an hourglass and its reason, `<b>` shows as text, and nothing scrolls sideways. A click on a card with a room opens the room; a click on an issue's number opens GitHub. Then stop the server and remove the three files:

```bash
rm web/preview/steps.ts web/preview/steps.html web/preview/steps.js
```

- [ ] **Step 8: Commit**

```bash
git add web internal/humanapi/ui/dist website/content/docs
git commit -m "feat(web): show a project by step"
```

## Task 7: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat(projects): show a project by step, and why each issue waits`

Description:

> A project's page listed its issues by repository. It did not say what comes first, nor why an issue had not started.
>
> The page now reads in the order of the work. Maku reads the "blocked by" links between the issues on GitHub and gives each issue a step: one more than the last of the issues that block it. What needs you is on top. A finished step is one line. Every other issue says where it stands: "Waits for #1232 and #1233", "#12 and #14 wait for each other", "Waits for an issue Maku can't see".
>
> `maku project` and the coding agent's `project` tool show the same order, because it is computed once, in the broker.
>
> - An issue that is reopened and gets a new task is to do again, on the page and for a task that waits for it. Until now its first merge counted for good.
> - The project card in Slack shows the same words, such as "Waits for web#20". It names only issues in repositories that its channel may read, as before.
> - Nothing starts or stops because of a link yet. An issue you hand to Maku still starts at once, whatever blocks it on GitHub.
> - Each repository with a blocked issue costs one more point of GitHub's hourly allowance, each minute.
> - `Project` has new optional fields. Upgrade the CRDs with the factory, as for every release.
> - `GET /api/projects/{id}` has `steps`. `groups` stays, for an older `maku`.
> - The page showed a linked pull request even when you could not read its repository. It no longer does.

- [ ] **Step 3: Try it on a real project, once it runs**

Ask the owner first: this writes four issues on GitHub. It needs a factory that serves two repositories, both here named `acme/...`, and `gh` 2.94 or later. `maku/project` stands for the factory's `projects.label`.

```bash
gh issue create --repo acme/platform --label maku/project --title "Try the project page" --body "A test."
gh issue create --repo acme/platform --parent 500 --title "First" --body "A test."
gh issue create --repo acme/web --parent https://github.com/acme/platform/issues/500 \
  --blocked-by https://github.com/acme/platform/issues/501 --title "Second" --body "A test."
gh issue create --repo acme/platform --parent 500 \
  --blocked-by https://github.com/acme/web/issues/30 --title "Third" --body "A test."
```

Put the real numbers in place of 500, 501 and 30. Expected, within a minute:

- Step 1, now: "First", "Not started".
- Step 2: "Second", "Waits for platform#501".
- Step 3: "Third", "Waits for web#30".

Close "First" as completed. A minute later step 1 is one line, and "Second" reads "Not started". If `acme/web` is private and "Third" reads "Waits for an issue Maku can't see", that is the limit described below: note it in the spec, beside phase 0. Then close the four issues as not planned.

## Where the later phases plug in

| Phase | Where |
|---|---|
| 2: Start, the amount, pause | **The record** goes in `Project.status`. `synced` (`internal/factory/project/status.go`) keeps only the conditions and `observedAt` of the stored status, so it must carry the record over. **The decision** asks `projectorder.Order` about the links, and computes no order of its own: an empty `Why` means that no link holds the issue back. **The reasons** join the closed list as `paused`, `amount`, `tomorrow` and `next`; `not_started` is then checked first, as in the spec's table. **The page** has one place at the top for the amount, Start and Pause, the summary line, and one place per issue for a button, after the status line of its card. The list of issues added later goes between the steps and the last line (`projectBody`) |
| 3: releases, the handover | A release is a step of its own: `Step` gains a kind. A blocker that is merged and not yet in a version gets a fourth word beside `done`, `dropped` and `reverted`, so `Order` holds what comes after it without a change. `maku project` already passes over a step with nothing to show |
| 4: one handoff for several repositories | The approval page gives its planned issues to `projectorder.Order`, and so shows the same steps before anything is filed |

## Deviations and choices

| Point | What the plan does |
|---|---|
| The query in the spec's facts reads two levels of a project | A project can be eight levels deep. The walk stays as it is, and one query asks for the blockers of all the issues of one repository by their ids. It costs one point each pass, and nothing when no issue is blocked |
| A blocker in a repository the factory does not serve | It is counted and not named, as such an issue already is on the page. It is done once it is closed as completed |
| A private repository | The App's token covers one repository at a time, so GitHub may not list a blocker that is in another private one. It then counts as an issue Maku can't see, also once it is closed: Maku can't tell whether the work was done. This was not checked on GitHub: phase 0 is where to look |
| A revert that a person made with GitHub's button | The page does not see it, and the issue stays done. A start must look for it, as a waiting task does (`readReverts`): that is for phase 2 |
| The hidden marker that orders the issues of a plan today | It counts as a link when both issues are in the project, so an older plan keeps its order on the page |
| A `Project` from an older factory | It has no links and no record of what became of an issue. All its issues are in step 1 until the next pass, and how GitHub closed each one says whether it is done |
| "3 of 8 done" | Counts the finished issues: also one whose change merged while its issue is still open. It counted only the closed ones |
| What someone learns of an issue they cannot read | That it exists, and whether its step is finished. Never its number, its title or its repository |
| The project card in Slack | It takes each issue's words from the same place, so it can name a blocker in another repository. The broker filters those words for what the channel may read, as it does the card's own lines |
| "2 issues wait for it" | Counts the issues that come right after and have not started. A maintainer can start a waiting task anyway, and that one no longer waits |
| The word on the button | It comes from the broker, with the sentence beside it, and is the one the room list uses. So a task whose blocker was dropped says "Decide" in both |
| New task | It is now a plain button. The only filled one is the answer to what needs you, until Start joins it in phase 2 |
| The picture of the layout | At 1280 px three cards fit in a row, not two. A card keeps the author and the pull requests, which the picture leaves out. Finished issues of a step with work left sit under its cards, on one line |
