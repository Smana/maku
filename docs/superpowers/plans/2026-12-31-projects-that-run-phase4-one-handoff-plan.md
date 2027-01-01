# One Handoff for Several Repositories Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A coding agent hands over up to 20 issues in several repositories at once, and one Start files them, links them and runs them in order, up to the amount that the person approved.

**Architecture:** The plan that a handoff stores gets a repository for each issue and, when there is none yet, the project they go into. The broker prices each issue and turns the plan into the steps of its project's page, with the functions that draw a project that runs. Start files the umbrella issue and the issues, links them on GitHub, then asks the factory to record the Start. The factory reads the new umbrella issue at once, makes its `Project` object, and writes the same record as a Start pressed on the project's page. From there phase 2 runs the project. Each step reads what is already there, so a second press goes on where the first one ended.

**Tech Stack:** Go, PostgreSQL with Atlas migrations, controller-runtime, GitHub's REST API as a GitHub App, MCP.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 4: "One handoff for several repositories" and "How it goes, on a real case". Decisions PJ4, PJ9, PJ11 and PJ13. It comes after the seven plans of [workflow fixes and settings](../specs/2026-12-31-workflow-fixes-and-settings-design.md), [phase 1](2026-12-31-projects-that-run-phase1-page-by-step-plan.md), phase 2's two plans ([the factory](2026-12-31-projects-that-run-phase2-start-and-amount-plan.md) and [the page](2026-12-31-projects-that-run-phase2-on-the-page-plan.md)) and [phase 3](2026-12-31-projects-that-run-phase3-releases-plan.md).

**The second half of this phase** is [the approval page](2026-12-31-projects-that-run-phase4-approval-page-plan.md). Merge both before a release: the answers of this plan link to the page that the other one makes. The first real use is there too.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with the seven workflow fixes and phases 1 to 3 of the projects applied, in this order. This plan starts on 1 April 2027 or later: check it against the code of that day first, keep the intent and adjust the lines. Save a diff to a file and use `git apply`, or type it.

## Global Constraints

- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- **A plan of today still works, word for word**: one repository, one to five issues, with or without a project. Outside a project, Start files and labels as it does now.
- The hidden marker that orders today's plans stays readable. An issue filed in a project carries none: GitHub's own links order it.
- **No task starts before its order is on GitHub.** The factory records the Start last.
- The factory starts only an issue that the broker filed itself. A number that a caller names is linked, and never started.
- The token that links two repositories is for the repositories of one plan, with `issues: write` and `metadata: read`, and is used for nothing else. An agent's run still gets one repository.
- The broker's database role may only select and insert on `handoff_starts`. The migration grants nothing, and touches no row-level security.
- A title and a text come from a coding agent: they are shown as text, never as markup. Logs hold ids, never a title, a text or a token.
- Workflow names in tests, examples and pages are the shipped ones: `quick`, `standard` and `careful`.
- Upgrade the factory before the broker: the broker's Start calls a route that an older factory does not have.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, `task check`, image builds. The store's tests need Docker.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly:
  - A new project: "Maku files an umbrella issue and 7 issues in 3 repositories, links them in this order, and starts each one when its turn comes."
  - A project that exists: "Maku files 3 issues in 2 repositories under this project, links them in this order, adds $15.30 to the project's amount, and starts each one when its turn comes."
  - The button and the question: "Start 7 issues, up to $35.70"
  - A repository where the person may not start tasks: "You can't start tasks in lib: its issue waits until @sam or @kim starts it from the project's page."
  - While it files: "2 of 4 filed", then "4 of 4 filed. Linking them."
  - Once started: "Started: Ship the importer", "3 issues, up to $23.80. Each one starts when its turn comes: follow the project"
  - An older `maku`: refused with `update_maku`

## From one handoff to a project that runs

```mermaid
flowchart TD
  agent["Your coding agent:<br/>up to 20 issues"] -->|"task 2"| plan[("The stored plan:<br/>repositories, order, project")]
  plan -->|"task 4"| view["The plan by step,<br/>with each issue's amount"]
  view -->|"task 6"| read["The coding agent<br/>and maku start"]
  view -->|"the second plan"| page["The approval page"]
  read --> start{{"One Start"}}
  page --> start
  start -->|"task 5"| file["File the umbrella<br/>and the issues"]
  file -->|"tasks 1 and 5"| link["Link them:<br/>sub-issue, blocked by"]
  link -->|"task 3"| record["The factory records the Start:<br/>who, which issues, how much"]
  record -->|"phase 2"| run["Each issue starts<br/>when its turn comes"]
  file -.->|"GitHub fails, or time is up"| start
  link -.-> start
```

## What one press does

| Step | It reads first | If it stops there, the next press |
|---|---|---|
| File the umbrella issue, when the plan makes the project | The plan's record of what is filed | Files it, or finds it on GitHub when only the record was lost |
| File each issue, in the plan's order | The same | Files the ones that are missing |
| Link them: under the umbrella, then "blocked by" | The links that GitHub has | Adds the links that are missing |
| Check that nobody changed an issue since it was filed | Each issue's last edit | Checks again |
| The factory records the Start | The project's Starts | Adds nothing when they cover these issues already, and has the same answer |

## File map

| File | Responsible for |
|---|---|
| `internal/factory/forge/links.go` (new) | Linking issues of several repositories with one token: what is there stays, what is missing is added |
| `internal/factory/forge/forgetest/links.go` (new) | The same links on the fake GitHub |
| `internal/intake/` | The plan: a repository and an amount for each issue, the project to make, and both in the plan's hash |
| `internal/factory/sanitize/draft.go` | The check of an umbrella issue's text |
| `internal/humanapi/handoff.go` | The `handoff` input, and the check of a stored plan |
| `internal/maku/skill/maku-handoff/`, `internal/humanapi/mcpprompts.go` | The words that teach a coding agent |
| `internal/factory/project/mirror.go` (new), `poller.go` | The `Project` of an umbrella issue that no pass has seen yet |
| `internal/factory/api/project_plan.go` (new), `project_acts.go` | The route that records a plan's Start |
| `internal/runrequest/projects.go` | The broker's call of that route |
| `internal/factory/catalogue/`, `internal/factory/api/catalogue.go` | Who may start tasks in a repository, and whether it publishes releases |
| `internal/projectwire/plan.go` (new), `internal/projectview/plan.go` (new) | A plan as its project's page will show it: the steps, the amounts and the words |
| `internal/store/handoffslices.go`, a migration (new) | What of a plan is filed, and what is still to start |
| `internal/humanapi/handoffprojectstart.go` (new), `handofffiled.go` | One press of Start on a plan in a project |
| `internal/humanapi/handoffapproval.go` (new) | The price of each issue, one issue's change, and who may start what |
| `internal/app/access.go` | GitHub, for Start: the links, and whether an issue was edited |
| `internal/humanapi/mcpplan.go` (new), `mcpstart.go` | What the coding agent shows, its form, and its answer |
| `internal/roomview/projectplan.go` (new) | The same plan in Markdown and in a terminal |
| `internal/app/maku_start_project.go` (new), `internal/maku/client.go` | `maku start` for such a plan |

## Task 0: Read what phase 0 found

Nobody had tried, when this plan was written, whether Maku's GitHub App can link two issues of two repositories. [Phase 0](2026-12-31-projects-that-run-phase0-app-links-plan.md) asks GitHub.

- [ ] **Step 1: Read the answer**

It is in the [spec](../specs/2026-12-31-projects-that-run-design.md): the row of phase 0 in **Phases**, and the row about links in **Evidence**. If that row still says "Not tested", do phase 0 first.

- [ ] **Step 2: Know which task it changes**

| Phase 0 found | What you do |
|---|---|
| A token for both repositories adds both kinds of link | Nothing changes. `forge.ConnectLinks` of Task 1 mints one token for the plan's repositories |
| A token for one repository adds them too | Nothing changes either. The token for all of them also reads the links that exist, which Task 1 needs |
| A link to a private repository reads as counted and not listed with a token for one | Phase 1's reader has changed by then, as phase 0's table says. Nothing changes here |
| No token of the App adds them | Tasks 1, 5 and 6 change, as below. Tell the owner before you start |

- [ ] **Step 3: Only if the App cannot add them**

The coding agent then makes the links between two repositories with the developer's own account. The App still makes those inside one repository. Write this into the tasks before you build them:

1. **Task 1.** `(*Links).SubIssues` and `(*Links).BlockedBy` add a link only when both issues are in one repository. They return the others that are missing, as `[]IssueLink{Issue, Parent, BlockedBy IssueRef}`.
2. **Task 5.** `LinkIssues` passes them on. When some are missing, `linkFiled` stops before the Start with `409 links_missing`. Its message has one command for each:

   ```bash
   gh issue edit https://github.com/acme/web/issues/1 --parent https://github.com/acme/app/issues/101
   gh issue edit https://github.com/acme/web/issues/1 --add-blocked-by https://github.com/acme/app/issues/102
   ```

   The next press reads the links, finds them, and records the Start.
3. **Task 6.** The `start` tool tells the coding agent to run these commands, then to call `start` again. `maku start` runs them with the developer's `gh`, and goes on.
4. **The approval page** says above its button: "Your coding agent links the issues with your GitHub account." Pressed on the page, Start shows the commands.

## Task 1: Link issues between two repositories

Somebody may have linked two issues by hand, and an earlier press may have linked half of them. GitHub's reference does not say what it answers to a link that exists, so the code reads first and adds only what is missing.

**Files:**
- Create: `internal/factory/forge/links.go`, `internal/factory/forge/forgetest/links.go`
- Modify: `internal/factory/forge/subissues.go`, `internal/factory/forge/forgetest/fake.go`
- Test: `internal/factory/forge/links_test.go` (new), `internal/factory/forge/forgetest/links_test.go` (new), `internal/factory/forge/forgetest/fake_test.go`

**Interfaces:**
- Consumes: `forge.Mint`, `forge.Options`, `(*GitHub).IssueID`, `(*GitHub).AddSubIssue`
- Produces:
  - `type forge.IssueRef struct { Repository string; Number int }`
  - `forge.LinkPermissions() map[string]string`: `issues: write`, `metadata: read`
  - `forge.ConnectLinks(ctx context.Context, o Options, repositories []string) (*Links, error)`: one token for these repositories
  - `(*Links).SubIssues(ctx context.Context, parent IssueRef, children []IssueRef) error`
  - `(*Links).BlockedBy(ctx context.Context, issue IssueRef, blockers []IssueRef) error`
  - `(*GitHub).BlockedBy(ctx context.Context, number int) ([]int64, error)` and `(*GitHub).AddBlockedBy(ctx context.Context, number int, blockerID int64) error`, with the same two on the fake

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/forge/forgetest/fake_test.go
+++ b/internal/factory/forge/forgetest/fake_test.go
@@ -37,7 +37,11 @@ type api interface {
 	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 }
 
-var _ api = (*Fake)(nil)
+var (
+	_ api            = (*Fake)(nil)
+	_ forge.LinkRepo = (*Fake)(nil)
+	_ forge.LinkRepo = (*forge.GitHub)(nil)
+)
 
 func TestFakeRecordsWhatTheFactoryDid(t *testing.T) {
 	ctx := t.Context()
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/forgetest/links_test.go
@@ -0,0 +1,62 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forgetest
+
+import (
+	"errors"
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+// A link that is there is never added again, and a failure keeps what was added before it: the second
+// call finishes the first.
+func TestLinksAddsOnlyWhatIsMissing(t *testing.T) {
+	platform, web := NewFake(), NewFake()
+	platform.SetIssue(forge.Issue{Number: 412, ID: 9412})
+	platform.SetIssue(forge.Issue{Number: 413, ID: 9413})
+	web.SetIssue(forge.Issue{Number: 7, ID: 9007})
+	web.SetIssue(forge.Issue{Number: 8, ID: 9008})
+	umbrella, claim := forge.IssueRef{Repository: "acme/platform", Number: 412}, forge.IssueRef{Repository: "acme/platform", Number: 413}
+	login, logout := forge.IssueRef{Repository: "acme/web", Number: 7}, forge.IssueRef{Repository: "Acme/Web", Number: 8}
+	link := func() error {
+		l := forge.NewLinks(map[string]forge.LinkRepo{"acme/platform": platform, "acme/web": web})
+		if err := l.SubIssues(t.Context(), umbrella, []forge.IssueRef{claim, login, logout}); err != nil {
+			return err
+		}
+		return l.BlockedBy(t.Context(), logout, []forge.IssueRef{claim, login})
+	}
+	added := func(f *Fake, prefix string) []string {
+		return slices.DeleteFunc(f.Calls(), func(c string) bool { return !strings.HasPrefix(c, prefix) })
+	}
+
+	platform.SetSubIssues(412, forge.SubIssue{ID: 9413, Repository: "acme/platform", Number: 413})
+	down := errors.New("github is down")
+	web.FailBlockedBy(down)
+	if err := link(); !errors.Is(err, down) {
+		t.Fatalf("err = %v, want GitHub's", err)
+	}
+	if got, want := added(platform, "sub-issue "), []string{"sub-issue 412 9007", "sub-issue 412 9008"}; !slices.Equal(got, want) {
+		t.Fatalf("sub-issues added %q, want %q: 413 was there", got, want)
+	}
+
+	web.FailBlockedBy(nil)
+	for range 2 {
+		if err := link(); err != nil {
+			t.Fatal(err)
+		}
+	}
+	if got := added(platform, "sub-issue "); len(got) != 2 {
+		t.Fatalf("sub-issues added %q: a second call adds none", got)
+	}
+	if got, want := added(web, "add-blocked-by "), []string{"add-blocked-by 8 9413", "add-blocked-by 8 9413", "add-blocked-by 8 9007"}; !slices.Equal(got, want) {
+		t.Fatalf("blockers added %q, want %q: the first one failed", got, want)
+	}
+
+	l := forge.NewLinks(map[string]forge.LinkRepo{"acme/platform": platform})
+	if err := l.BlockedBy(t.Context(), login, []forge.IssueRef{claim}); !errors.Is(err, forge.ErrNoConnection) {
+		t.Fatalf("an issue of a repository without a connection: %v", err)
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/links_test.go
@@ -0,0 +1,103 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forge
+
+import (
+	"crypto/x509"
+	"encoding/json"
+	"fmt"
+	"io"
+	"maps"
+	"net/http"
+	"net/http/httptest"
+	"os"
+	"path/filepath"
+	"slices"
+	"strings"
+	"sync"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/httpx"
+)
+
+// One token over every repository of the links, for issues and nothing else. The links go to the
+// repository of the issue that has them, and name the other issue by its database id.
+func TestConnectLinksUsesOneTokenForEveryRepository(t *testing.T) {
+	_, pemKey := newKey(t)
+	dir := t.TempDir()
+	o := Options{AppIDFile: filepath.Join(dir, "app_id"), PrivateKeyFile: filepath.Join(dir, "private_key"), UserAgent: "agent-factory/test", Now: time.Now}
+	for file, content := range map[string][]byte{o.AppIDFile: []byte("123\n"), o.PrivateKeyFile: pemKey} {
+		if err := os.WriteFile(file, content, 0o600); err != nil {
+			t.Fatal(err)
+		}
+	}
+	var mu sync.Mutex
+	var writes []string
+	var asked struct {
+		Repositories []string          `json:"repositories"`
+		Permissions  map[string]string `json:"permissions"`
+	}
+	mints := 0
+	mux := http.NewServeMux()
+	mux.HandleFunc("GET /repos/acme/platform/installation", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9}`) })
+	mux.HandleFunc("POST /app/installations/9/access_tokens", func(w http.ResponseWriter, r *http.Request) {
+		mints++
+		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
+			t.Error(err)
+		}
+		w.WriteHeader(http.StatusCreated)
+		_, _ = fmt.Fprintf(w, `{"token":"ghs_links","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
+	})
+	mux.HandleFunc("GET /repos/acme/web/issues/7", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9007,"number":7}`) })
+	mux.HandleFunc("GET /repos/acme/platform/issues/412/sub_issues", func(w http.ResponseWriter, _ *http.Request) {
+		_, _ = io.WriteString(w, `[{"id":9413,"number":413,"repository_url":"https://api.github.com/repos/acme/platform"}]`)
+	})
+	mux.HandleFunc("GET /repos/acme/web/issues/7/dependencies/blocked_by", func(w http.ResponseWriter, r *http.Request) {
+		if r.URL.Query().Get("per_page") != "100" {
+			t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
+		}
+		_, _ = io.WriteString(w, `[{"id":5001,"number":1}]`)
+	})
+	write := func(w http.ResponseWriter, r *http.Request) {
+		b, _ := io.ReadAll(r.Body)
+		mu.Lock()
+		defer mu.Unlock()
+		writes = append(writes, r.Header.Get("Authorization")+" "+strings.TrimPrefix(r.URL.Path, "/repos/acme/")+" "+strings.TrimSpace(string(b)))
+		w.WriteHeader(http.StatusCreated)
+		_, _ = io.WriteString(w, `{}`)
+	}
+	mux.HandleFunc("POST /repos/acme/platform/issues/412/sub_issues", write)
+	mux.HandleFunc("POST /repos/acme/web/issues/7/dependencies/blocked_by", write)
+	srv := httptest.NewTLSServer(mux)
+	t.Cleanup(srv.Close)
+	roots := x509.NewCertPool()
+	roots.AddCert(srv.Certificate())
+	o.APIURL, o.HTTP = srv.URL+"/", httpx.New(5*time.Second, roots)
+
+	l, err := ConnectLinks(t.Context(), o, []string{"acme/platform", "acme/web"})
+	if err != nil {
+		t.Fatal(err)
+	}
+	umbrella, claim, login := IssueRef{"acme/platform", 412}, IssueRef{"acme/platform", 413}, IssueRef{"acme/web", 7}
+	if err := l.SubIssues(t.Context(), umbrella, []IssueRef{claim, login}); err != nil {
+		t.Fatal(err)
+	}
+	if err := l.BlockedBy(t.Context(), login, []IssueRef{claim}); err != nil {
+		t.Fatal(err)
+	}
+	if mints != 1 || !slices.Equal(asked.Repositories, []string{"platform", "web"}) || !maps.Equal(asked.Permissions, map[string]string{"issues": "write", "metadata": "read"}) {
+		t.Errorf("mints %d, asked %+v", mints, asked)
+	}
+	want := []string{
+		`Bearer ghs_links platform/issues/412/sub_issues {"sub_issue_id":9007}`,
+		`Bearer ghs_links web/issues/7/dependencies/blocked_by {"issue_id":9413}`,
+	}
+	if !slices.Equal(writes, want) {
+		t.Errorf("writes:\n got %q\nwant %q", writes, want)
+	}
+
+	if _, err := ConnectLinks(t.Context(), o, []string{"acme/platform", "globex/web"}); err == nil || mints != 1 {
+		t.Errorf("two owners: err %v, mints %d, want a refusal before any mint", err, mints)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge ./internal/factory/forge/forgetest -count=1
```

Expected: neither package builds, with `undefined: ConnectLinks` and `undefined: forge.LinkRepo`.

- [ ] **Step 3: Write the links**

````diff
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -41,6 +41,8 @@ type Fake struct {
 	blockers        map[string][]forge.Blocker
 	blockersErr     error
 	tagged          tagged
+	blockedBy       map[int][]int64
+	blockedByErr    error
 	linked          map[int][]forge.LinkedPR
 	linkedErr       error
 	events          map[int][]forge.LabelEvent
@@ -692,12 +694,26 @@ func (f *Fake) FailLists(err error) {
 	f.listErr = err
 }
 
-// AddSubIssue implements the forge's AddSubIssue: "sub-issue <parent> <id>" in Calls, or FailSubIssues' error.
+// AddSubIssue implements the forge's AddSubIssue: "sub-issue <parent> <id>" in Calls, or FailSubIssues'
+// error. SubIssues then lists the child, by its id alone when this repository does not have it.
 func (f *Fake) AddSubIssue(_ context.Context, parent int, id int64) error {
 	f.mu.Lock()
 	defer f.mu.Unlock()
 	f.calls = append(f.calls, fmt.Sprintf("sub-issue %d %d", parent, id))
-	return f.subErr
+	if f.subErr != nil {
+		return f.subErr
+	}
+	child := forge.SubIssue{ID: id, State: "open", Children: -1}
+	for _, i := range f.issues {
+		if i.ID == id {
+			child.Number, child.Title = i.Number, i.Title
+		}
+	}
+	if f.subIssues == nil {
+		f.subIssues = map[int][]forge.SubIssue{}
+	}
+	f.subIssues[parent] = append(f.subIssues[parent], child)
+	return nil
 }
 
 // FailSubIssues makes every AddSubIssue fail with err.
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/forgetest/links.go
@@ -0,0 +1,41 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forgetest
+
+import (
+	"context"
+	"fmt"
+	"slices"
+)
+
+// BlockedBy implements the forge's BlockedBy, recorded in Calls as "blocked-by <n>": the ids AddBlockedBy
+// took for issue n.
+func (f *Fake) BlockedBy(_ context.Context, n int) ([]int64, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.calls = append(f.calls, fmt.Sprintf("blocked-by %d", n))
+	return slices.Clone(f.blockedBy[n]), nil
+}
+
+// AddBlockedBy implements the forge's AddBlockedBy: "add-blocked-by <n> <id>" in Calls, then BlockedBy
+// has the id. FailBlockedBy's error keeps it out.
+func (f *Fake) AddBlockedBy(_ context.Context, n int, id int64) error {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.calls = append(f.calls, fmt.Sprintf("add-blocked-by %d %d", n, id))
+	if f.blockedByErr != nil {
+		return f.blockedByErr
+	}
+	if f.blockedBy == nil {
+		f.blockedBy = map[int][]int64{}
+	}
+	f.blockedBy[n] = append(f.blockedBy[n], id)
+	return nil
+}
+
+// FailBlockedBy makes every AddBlockedBy fail with err; nil heals it.
+func (f *Fake) FailBlockedBy(err error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.blockedByErr = err
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/links.go
@@ -0,0 +1,201 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forge
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"slices"
+	"strings"
+
+	"github.com/google/go-github/v92/github"
+)
+
+// IssueRef names one issue of one repository.
+type IssueRef struct {
+	Repository string // owner/name
+	Number     int
+}
+
+// String is the reference as GitHub writes it: owner/name#12.
+func (r IssueRef) String() string { return fmt.Sprintf("%s#%d", r.Repository, r.Number) }
+
+func (r IssueRef) key() IssueRef {
+	return IssueRef{Repository: strings.ToLower(r.Repository), Number: r.Number}
+}
+
+// LinkPermissions is all that a token linking issues holds: GitHub asks for issues: write, and gives
+// every token metadata: read.
+func LinkPermissions() map[string]string {
+	return map[string]string{"issues": "write", "metadata": "read"}
+}
+
+// BlockedBy are the database ids of the issues that block issue number, closed ones and those of other
+// repositories too: one page of 100. One that this connection's token may not read is left out.
+func (g *GitHub) BlockedBy(ctx context.Context, number int) ([]int64, error) {
+	iss, _, err := g.rest.Issues.ListBlockedBy(ctx, g.owner, g.name, int64(number), &github.ListOptions{PerPage: 100})
+	g.mark(err)
+	if err != nil {
+		return nil, wrap("list what blocks an issue", err)
+	}
+	ids := make([]int64, 0, len(iss))
+	for _, i := range iss {
+		ids = append(ids, i.GetID())
+	}
+	return ids, nil
+}
+
+// AddBlockedBy marks issue number as blocked by the issue whose database id is blockerID, which may be
+// in another repository.
+func (g *GitHub) AddBlockedBy(ctx context.Context, number int, blockerID int64) error {
+	_, _, err := g.rest.Issues.AddBlockedBy(ctx, g.owner, g.name, int64(number), github.IssueDependencyRequest{IssueID: blockerID})
+	g.mark(err)
+	return wrap("mark an issue as blocked", err)
+}
+
+// LinkRepo is what a link needs of one repository's connection; *GitHub has it.
+type LinkRepo interface {
+	IssueID(ctx context.Context, number int) (int64, error)
+	SubIssues(ctx context.Context, number int) ([]SubIssue, error)
+	AddSubIssue(ctx context.Context, parent int, childID int64) error
+	BlockedBy(ctx context.Context, number int) ([]int64, error)
+	AddBlockedBy(ctx context.Context, number int, blockerID int64) error
+}
+
+// Links links the issues of one owner's repositories to one another. It reads the links an issue has and
+// adds only what is missing, so a call after a failure finishes the first one. For one goroutine.
+type Links struct {
+	repos map[string]LinkRepo // by lowercased owner/name
+	ids   map[IssueRef]int64  // database ids read so far, by key
+}
+
+// NewLinks links through repos, a connection by owner/name.
+func NewLinks(repos map[string]LinkRepo) *Links {
+	l := &Links{repos: make(map[string]LinkRepo, len(repos)), ids: map[IssueRef]int64{}}
+	for name, r := range repos {
+		l.repos[strings.ToLower(name)] = r
+	}
+	return l
+}
+
+// ConnectLinks mints one token over repositories (owner/name, all of one owner) with LinkPermissions, as
+// the App of o, and links through it. One token for all of them: a link is listed only to a token that
+// may read both of its issues. o's Repository and Permissions are unused.
+func ConnectLinks(ctx context.Context, o Options, repositories []string) (*Links, error) {
+	var owner string
+	names := make([]string, 0, len(repositories))
+	for i, r := range repositories {
+		own, name, _ := strings.Cut(r, "/")
+		if i == 0 {
+			owner = own
+		}
+		if !repoRE.MatchString(r) || !strings.EqualFold(own, owner) {
+			return nil, errors.New("forge: only repositories of one owner can be linked")
+		}
+		names = append(names, name)
+	}
+	tok, err := Mint(ctx, o.HTTP, o.APIURL, MintOptions{AppIDFile: o.AppIDFile, KeyFile: o.PrivateKeyFile, Owner: owner,
+		Repositories: names, Permissions: LinkPermissions()})
+	if err != nil {
+		return nil, err
+	}
+	repos := make(map[string]LinkRepo, len(repositories))
+	for _, r := range repositories {
+		o.Repository = r
+		g, err := ConnectTokens(ctx, o, fixedToken(tok.Value))
+		if err != nil {
+			return nil, err
+		}
+		repos[r] = g
+	}
+	return NewLinks(repos), nil
+}
+
+// fixedToken is one token already minted, for a connection that ends before it expires.
+type fixedToken string
+
+// Token implements TokenSource.
+func (t fixedToken) Token(context.Context) (string, error) { return string(t), nil }
+
+// SubIssues puts under parent each of children that is not there yet, in their order.
+func (l *Links) SubIssues(ctx context.Context, parent IssueRef, children []IssueRef) error {
+	repo, err := l.repo(parent)
+	if err != nil {
+		return err
+	}
+	have, err := repo.SubIssues(ctx, parent.Number)
+	if err != nil {
+		return fmt.Errorf("%s: %w", parent, err)
+	}
+	for _, s := range have {
+		if s.ID != 0 {
+			l.ids[IssueRef{Repository: s.Repository, Number: s.Number}.key()] = s.ID
+		}
+	}
+	for _, c := range children {
+		id, err := l.id(ctx, c)
+		if err != nil {
+			return err
+		}
+		if slices.ContainsFunc(have, func(s SubIssue) bool { return s.ID == id }) {
+			continue
+		}
+		if err := repo.AddSubIssue(ctx, parent.Number, id); err != nil {
+			return fmt.Errorf("%s under %s: %w", c, parent, err)
+		}
+	}
+	return nil
+}
+
+// BlockedBy marks issue as blocked by each of blockers that does not block it yet.
+func (l *Links) BlockedBy(ctx context.Context, issue IssueRef, blockers []IssueRef) error {
+	if len(blockers) == 0 {
+		return nil
+	}
+	repo, err := l.repo(issue)
+	if err != nil {
+		return err
+	}
+	have, err := repo.BlockedBy(ctx, issue.Number)
+	if err != nil {
+		return fmt.Errorf("%s: %w", issue, err)
+	}
+	for _, b := range blockers {
+		id, err := l.id(ctx, b)
+		if err != nil {
+			return err
+		}
+		if slices.Contains(have, id) {
+			continue
+		}
+		if err := repo.AddBlockedBy(ctx, issue.Number, id); err != nil {
+			return fmt.Errorf("%s blocked by %s: %w", issue, b, err)
+		}
+	}
+	return nil
+}
+
+// id is an issue's database id, read once.
+func (l *Links) id(ctx context.Context, ref IssueRef) (int64, error) {
+	if id, ok := l.ids[ref.key()]; ok {
+		return id, nil
+	}
+	repo, err := l.repo(ref)
+	if err != nil {
+		return 0, err
+	}
+	id, err := repo.IssueID(ctx, ref.Number)
+	if err != nil {
+		return 0, fmt.Errorf("%s: %w", ref, err)
+	}
+	l.ids[ref.key()] = id
+	return id, nil
+}
+
+func (l *Links) repo(ref IssueRef) (LinkRepo, error) {
+	if r, ok := l.repos[strings.ToLower(ref.Repository)]; ok {
+		return r, nil
+	}
+	return nil, fmt.Errorf("%s: %w", ref, ErrNoConnection)
+}
--- a/internal/factory/forge/subissues.go
+++ b/internal/factory/forge/subissues.go
@@ -18,9 +18,11 @@ type SubIssue struct {
 	// Repository is the sub-issue's own owner/name, which may differ from its parent's.
 	Repository string
 	Number     int
-	Title      string
-	URL        string
-	State      string // open | closed
+	// ID is its database id, which AddSubIssue takes.
+	ID    int64
+	Title string
+	URL   string
+	State string // open | closed
 	// StateReason is GitHub's state_reason (completed | not_planned | reopened | ""), lowercased.
 	StateReason string
 	Labels      []string
@@ -82,6 +84,7 @@ func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error)
 		s := SubIssue{
 			Repository:  repositoryOf(i.GetRepositoryURL(), g.owner+"/"+g.name),
 			Number:      i.GetNumber(),
+			ID:          i.GetID(),
 			Title:       i.GetTitle(),
 			URL:         i.GetHTMLURL(),
 			State:       strings.ToLower(i.GetState()),
````

- [ ] **Step 4: See them pass**

```bash
go test ./internal/factory/forge ./internal/factory/forge/forgetest -count=1
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): link issues across the repositories of one owner"
```

## Task 2: One handoff takes the issues of several repositories

Two things are new in the input: `repository` on an issue, and `newProject` beside `project`. Everything else of today stays as it is. A coding agent reads the refusals, so each one names the issue that it is about.

Until Task 5, Start files every issue of a plan in the plan's own repository. Do not release between the two.

| A plan over several repositories | |
|---|---|
| Needs | `project` or `newProject`, and one GitHub owner |
| The person needs | Write access to each repository |
| The top `repository` is | The default of its issues, and the home of the new umbrella issue |
| An issue may depend on | Any issue before it. Outside a project, four at most, as today |

**Files:**
- Modify: `internal/intake/plan.go`, `internal/intake/model.go`, `internal/intake/outcome.go`, `internal/intake/refusal.go`, `internal/intake/revise.go`, `internal/intake/reviseprofile.go`, `internal/intake/suggest.go`, `internal/factory/sanitize/draft.go`, `internal/roomview/plan.go`, `internal/humanapi/handoff.go`, `internal/humanapi/handoffproject.go`, `internal/humanapi/intake.go`, `internal/humanapi/mcp.go`, `internal/humanapi/mcpprompts.go`, `internal/humanapi/pins.go`, `internal/humanapi/refusals.go`, `internal/humanapi/runcreate.go`, `internal/maku/skill/maku-handoff/SKILL.md`, `internal/maku/skill/maku-handoff/references/issue-template.md`, and eight pages under `website/content/docs`
- Test: `internal/intake/repositories_test.go` (new), `internal/humanapi/handoffacross_test.go` (new), `internal/intake/plan_test.go`, `internal/intake/revise_test.go`, `internal/intake/reviseprofile_test.go`, `internal/factory/sanitize/draft_test.go`, `internal/roomview/plan_test.go`, `internal/humanapi/handoff_draft_test.go`, `internal/humanapi/mcpprompts_test.go`, `internal/humanapi/runcreate_test.go`

**Interfaces:**
- Consumes: `(*Server).handoffProjectFor`, which reads the project that a handoff names
- Produces:
  - `intake.MaxIssues = 20`; `type intake.NewProject struct { Title, Body string }`; `Plan.NewProject`; `Issue.Repository`, lower case and absent when it is the plan's own
  - `(Plan).Home(is Issue) string` and `(Plan).Repositories() []string`
  - `intake.WithClasses(classes map[string]Class, repository string, others map[string]Class) map[string]Class`
  - `sanitize.CheckProject(title, body string) (Draft, error)`
  - In the input of `handoff` and of `POST /api/handoffs`: `issues[].repository`, `newProject: {title, body}`, and `dependsOn` across repositories
  - The refusal `projects_off`: this Maku makes no new project

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/sanitize/draft_test.go
+++ b/internal/factory/sanitize/draft_test.go
@@ -50,3 +50,22 @@ func TestCheckDraftStripped(t *testing.T) {
 		t.Fatalf("%+v %v", d, err)
 	}
 }
+
+// A new project's umbrella issue follows no template, and is held to the same bounds as a draft.
+func TestCheckProject(t *testing.T) {
+	d, err := CheckProject(" Ship the\u200b importer ", "One importer.\u0007\n")
+	if err != nil || d != (Draft{Title: "Ship the importer", Body: "One importer.", Stripped: 2}) {
+		t.Fatalf("%+v %v", d, err)
+	}
+	for name, c := range map[string]struct{ title, body string }{
+		"no title":   {" ", "x"},
+		"two lines":  {"a\nb", "x"},
+		"long title": {strings.Repeat("a", maxDraftTitle+1), "x"},
+		"no body":    {"a", "\u200b"},
+		"long body":  {"a", strings.Repeat("a", MaxDraftText)},
+	} {
+		if _, err := CheckProject(c.title, c.body); err == nil || !strings.HasPrefix(err.Error(), "invalid_draft: newProject needs") {
+			t.Errorf("%s: %v", name, err)
+		}
+	}
+}
--- a/internal/humanapi/handoff_draft_test.go
+++ b/internal/humanapi/handoff_draft_test.go
@@ -158,19 +158,12 @@ func TestHandoffDraftSubmitDeterministic(t *testing.T) {
 				args: map[string]any{"text": "hi", "issues": []map[string]any{{"title": "docs: a", "body": featureDraftBody}}},
 				want: "invalid_arguments:",
 			},
-			"six slices refused": {
+			"twenty-one slices refused": {
 				args: map[string]any{
 					"repository": "smana/ai-native-ref",
-					"issues": []map[string]any{
-						{"title": "docs: a", "body": featureDraftBody},
-						{"title": "docs: b", "body": featureDraftBody},
-						{"title": "docs: c", "body": featureDraftBody},
-						{"title": "docs: d", "body": featureDraftBody},
-						{"title": "docs: e", "body": featureDraftBody},
-						{"title": "docs: f", "body": featureDraftBody},
-					},
+					"issues":     slices.Repeat([]map[string]any{{"title": "docs: a", "body": featureDraftBody}}, 21),
 				},
-				want: "invalid_arguments:",
+				want: "invalid_arguments: issues accepts 1 to 20 slices",
 			},
 			"bad heading names issue index": {
 				args: map[string]any{
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handoffacross_test.go
@@ -0,0 +1,222 @@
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
+	"strconv"
+	"strings"
+	"testing"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/intake"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// acmeCatalogue is a factory that serves four repositories of acme, where a task costs 8, 5, 2 and 1
+// dollars at most, and one of another owner.
+type acmeCatalogue struct{}
+
+func (acmeCatalogue) Catalogue(_ context.Context, _, repository, _ string) (catalogue.Catalogue, error) {
+	cat := aiNativeRef(true)
+	cat.Repository = repository
+	for i := range cat.Classes {
+		cat.Classes[i].CeilingUSD = map[string]float64{"acme/app": 8, "acme/web": 5, "acme/docs": 2}[repository]
+	}
+	return cat, nil
+}
+
+func (acmeCatalogue) Repositories(context.Context, string) ([]string, error) {
+	return []string{"Acme/app", "acme/web", "acme/docs", "acme/read", "other/x"}, nil
+}
+
+// acrossEnv is a broker for acme: dev writes its repositories but acme/read, and sees the open project
+// of Acme/app#412. Its factory has projects on.
+func acrossEnv(t *testing.T, opts ...option) (env, *memHandoffStore) {
+	t.Helper()
+	st := newMemHandoffStore()
+	dev := []string{"dev"}
+	w := world(map[string][]string{"Acme/app": dev})
+	w.set(func() {
+		w.writes = map[string][]string{"acme/app": dev, "Acme/app": dev, "acme/web": dev, "acme/docs": dev, "other/x": dev}
+	})
+	base := []option{mcpDirectOn, actorOn(&actLog{}), withCatalogue(acmeCatalogue{}), withHandoffs(st), w.option(),
+		projectsOn(&fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Acme/app", 412, factoryv1.ProjectOpen)}}),
+		func(s *Server, _ *fanout.Hub, _ *hubView) {
+			s.StartDefault, s.ProjectLinks = true, &fakeProjectLinker{}
+			s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) {
+				return runrequest.InstallInfo{ProjectsLabel: "maku:project"}, nil
+			}
+		}}
+	return setup(t, append(base, opts...)...), st
+}
+
+// acrossPlan is a handoff of acme/app that makes a project over three repositories.
+func acrossPlan() map[string]any {
+	return map[string]any{
+		"repository": "acme/app",
+		"newProject": map[string]any{"title": "Ship the importer", "body": "One importer, its page and its guide."},
+		"issues": []map[string]any{
+			{"title": "importer: read a file", "body": featureDraftBody, "repository": "Acme/App"},
+			{"title": "pages: a page to import", "body": featureDraftBody, "repository": "Acme/web", "dependsOn": []int{1}},
+			{"title": "docs: a guide to import", "body": featureDraftBody, "repository": "acme/docs", "dependsOn": []int{1, 2}},
+		},
+	}
+}
+
+func TestAHandoffTakesIssuesOfSeveralRepositories(t *testing.T) {
+	e, _ := acrossEnv(t)
+	got := call(t, e, asUser("dev"), "handoff", acrossPlan())
+	var out handoffResult
+	if got.isError || json.Unmarshal(got.structured, &out) != nil || !out.Ready {
+		t.Fatalf("handoff: %+v", got)
+	}
+	if out.Budget != 8+5+2 {
+		t.Fatalf("budget = %v, want each repository's own ceiling", out.Budget)
+	}
+	for _, want := range []string{"New project `Ship the importer`, an umbrella issue in acme/app", "One importer, its page and its guide.",
+		"2. `pages: a page to import` · in acme/web · waits for #1"} {
+		if !strings.Contains(got.text, want) {
+			t.Errorf("the plan does not say %q:\n%s", want, got.text)
+		}
+	}
+
+	check := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": out.ID})
+	var checked handoffChecked
+	if check.isError || json.Unmarshal(check.structured, &checked) != nil || !checked.CanStart {
+		t.Fatalf("check: %+v", check)
+	}
+	if got := checked.Plan.Repositories(); !slices.Equal(got, []string{"acme/app", "acme/web", "acme/docs"}) {
+		t.Fatalf("the plan files in %q", got)
+	}
+	if got := []string{checked.Issues[0].Repository, checked.Issues[1].Repository, checked.Issues[2].Repository}; !slices.Equal(got, []string{"", "acme/web", "acme/docs"}) {
+		t.Fatalf("the view's repositories = %q, want the plan's own left out", got)
+	}
+	if want := (intake.NewProject{Title: "Ship the importer", Body: "One importer, its page and its guide."}); checked.Plan.NewProject != want || checked.Project != nil {
+		t.Fatalf("new project = %+v, project = %+v", checked.Plan.NewProject, checked.Project)
+	}
+}
+
+// What a handoff of today sends gives the plan it gave: its repository, said again on an issue, adds nothing.
+func TestAPlanOfOneRepositoryKeepsItsHash(t *testing.T) {
+	e, st := acrossEnv(t)
+	hashes := map[string]bool{}
+	for _, again := range []string{"", "acme/app", "ACME/app"} {
+		issue := map[string]any{"title": "importer: read a file", "body": featureDraftBody}
+		if again != "" {
+			issue["repository"] = again
+		}
+		if got := call(t, e, asUser("dev"), "handoff", map[string]any{"repository": "acme/app", "issues": []any{issue}}); got.isError {
+			t.Fatalf("handoff: %+v", got)
+		}
+	}
+	for _, row := range st.all() {
+		hashes[row.Hash] = true
+	}
+	if len(hashes) != 1 {
+		t.Fatalf("three spellings of one plan have %d hashes", len(hashes))
+	}
+}
+
+func TestAHandoffOverSeveralRepositoriesSaysWhatToChange(t *testing.T) {
+	issue := func(args map[string]any, i int) map[string]any { return args["issues"].([]map[string]any)[i] }
+	noLabel := func(s *Server, _ *fanout.Hub, _ *hubView) {
+		s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) { return runrequest.InstallInfo{}, nil }
+	}
+	for _, tc := range []struct {
+		name   string
+		change func(args map[string]any)
+		opt    option
+		h      http.Header
+		code   string
+		detail string // what the coding agent is told
+	}{
+		{name: "no project", change: func(a map[string]any) { delete(a, "newProject") }, code: "invalid_arguments",
+			detail: "issues in several repositories are one project's: pass project, or newProject {title, body}"},
+		{name: "a project twice", change: func(a map[string]any) { a["project"] = projectSSO }, code: "invalid_arguments",
+			detail: "pass project or newProject, not both"},
+		{name: "a new project for a request in words", change: func(a map[string]any) { delete(a, "issues"); a["text"] = "the link is dead" }, code: "invalid_arguments",
+			detail: "newProject goes with issues"},
+		{name: "a new project that says nothing", change: func(a map[string]any) { a["newProject"] = map[string]any{"title": "Importer", "body": " "} }, code: "plan_invalid",
+			detail: "newProject needs a title of one line, at most 256 characters, and a body that says what it is for, at most 14 KiB with the title"},
+		{name: "a name that is no repository", change: func(a map[string]any) { issue(a, 1)["repository"] = "web" }, code: "invalid_arguments",
+			detail: "issue 2: repository is owner/name"},
+		{name: "another owner", change: func(a map[string]any) { issue(a, 1)["repository"] = "other/x" }, code: "invalid_arguments",
+			detail: "issue 2: a project's issues share one GitHub owner, and other/x is not acme's: hand its issues off on their own"},
+		{name: "a repository Maku does not serve", change: func(a map[string]any) { issue(a, 2)["repository"] = "acme/none" }, code: "repository_not_allowed",
+			detail: "issue 3: Maku does not work on acme/none"},
+		{name: "a repository the person cannot write", change: func(a map[string]any) { issue(a, 2)["repository"] = "acme/read" }, code: "no_write",
+			detail: "issue 3: you cannot write to acme/read"},
+		{name: "a dependency on a later issue", change: func(a map[string]any) { issue(a, 1)["dependsOn"] = []int{3} }, code: "plan_invalid",
+			detail: "issue 2: dependsOn 3 must name an earlier issue"},
+		{name: "projects are off at the factory", opt: noLabel, code: "projects_off"},
+		{name: "projects are off at the broker", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = nil }, code: "projects_off"},
+		{name: "one issue a plan", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.WholePlans = new(bool) }, code: "projects_off"},
+		{name: "the factory does not answer", opt: func(s *Server, _ *fanout.Hub, _ *hubView) {
+			s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) {
+				return runrequest.InstallInfo{}, errors.New("down")
+			}
+		}, code: "project_unavailable"},
+		{name: "a caller with no token of their own", h: viaRoomctl("dev"), code: "project_unavailable"},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			opts := []option{}
+			if tc.opt != nil {
+				opts = append(opts, tc.opt)
+			}
+			e, st := acrossEnv(t, opts...)
+			args := acrossPlan()
+			if tc.change != nil {
+				tc.change(args)
+			}
+			h := tc.h
+			if h == nil {
+				h = asUser("dev")
+			}
+			got := call(t, e, h, "handoff", args)
+			if !got.isError || got.code != tc.code || !strings.Contains(got.agent, tc.detail) {
+				t.Fatalf("got %s %q, want %s %q", got.code, got.agent, tc.code, tc.detail)
+			}
+			if rows := st.all(); len(rows) != 0 {
+				t.Fatalf("a refused handoff is stored: %d", len(rows))
+			}
+		})
+	}
+}
+
+// A plan holds 20 issues of 14 KiB, through both doors. Outside a project the order is a marker that
+// names at most 4 issues; in one it is GitHub's own links.
+func TestAPlanHoldsTwentyIssues(t *testing.T) {
+	plan := func(n int, project bool) map[string]any {
+		body := featureDraftBody + "\n" + strings.Repeat("A \"long\" line of text.\n", 590)
+		issues := make([]map[string]any, n)
+		for i := range issues {
+			issues[i] = map[string]any{"title": "importer: step " + strconv.Itoa(i+1), "body": body}
+		}
+		issues[5]["dependsOn"] = []int{1, 2, 3, 4, 5}
+		args := map[string]any{"repository": "acme/app", "issues": issues}
+		if project {
+			args["project"] = projectSSO
+		}
+		return args
+	}
+	e, _ := acrossEnv(t)
+	if got := call(t, e, asUser("dev"), "handoff", plan(20, true)); got.isError {
+		t.Fatalf("20 issues: %+v", got)
+	}
+	if code, body := sendJSON(t, e, http.MethodPost, "/api/handoffs", header("dev", "X-Test-Token", "tok-dev"), plan(20, true)); code != http.StatusOK {
+		t.Fatalf("20 issues on the page's route = %d %s", code, body)
+	}
+	if got := call(t, e, asUser("dev"), "handoff", plan(21, true)); got.code != "invalid_arguments" || !strings.Contains(got.agent, "issues accepts 1 to 20 slices") {
+		t.Fatalf("21 issues: %+v", got)
+	}
+	if got := call(t, e, asUser("dev"), "handoff", plan(20, false)); got.code != "plan_invalid" || !strings.Contains(got.agent, "issue 6: dependsOn holds at most 4 entries") {
+		t.Fatalf("five dependencies outside a project: %+v", got)
+	}
+}
--- a/internal/humanapi/mcpprompts_test.go
+++ b/internal/humanapi/mcpprompts_test.go
@@ -254,8 +254,9 @@ func TestThePromptsSayTheSkillsSentences(t *testing.T) {
 		"word for word, as `text`. never reword or shorten them.",
 		"read no file first. also pass `repository` (`owner/name`): the one the developer named, else the one `git remote get-url origin` prints.",
 		"never write the plan yourself.",
-		"read the spec or the relevant files, settle blocking gaps one question at a time, compile 1 to 5 ci-green pr slices in",
+		"read the spec or the relevant files, settle blocking gaps one question at a time, compile 1 to 20 ci-green pr slices in",
 		"and call `handoff` with `issues`",
+		"in several repositories of one github owner: one handoff. give each issue its `repository`, and pass `project`, or `newproject` (`title`, `body`) to make one in the handoff's own `repository`.",
 		"it returns a question: ask the developer that one question with its recommendation, and show nothing else of the draft.",
 		"if your client has a tool for asking the developer a multiple-choice question, use it with two options, the recommendation and \"accept the rest\"; they can always type their own. otherwise ask in plain text.",
 		"do not answer it yourself and do not add questions of your own.",
--- a/internal/humanapi/runcreate_test.go
+++ b/internal/humanapi/runcreate_test.go
@@ -267,11 +267,24 @@ func TestRunCreateHoldsTheTaskToItsPlan(t *testing.T) {
 		got.Text != plan.Issues[0].Body || got.MaxCostUSD != plan.Budget.CeilingUSD || got.Class != plan.Issues[0].Class || got.Suggested != "" {
 		t.Fatalf("%+v", got)
 	}
+	// A chat files a plan in one repository, a few issues at a time: a project starts from Maku's page.
+	project := func(change func(*intake.Plan)) func(map[string]any) {
+		return func(m map[string]any) {
+			p := plan
+			p.Issues = slices.Clone(plan.Issues)
+			change(&p)
+			m["plan"], m["plan_hash"] = p, intake.Hash(p)
+		}
+	}
+	const elsewhere = "invalid_arguments: a plan over several repositories, one that makes a project"
 	for _, c := range []struct {
 		name   string
 		mutate func(map[string]any)
 		want   string
 	}{
+		{"an issue of another repository", project(func(p *intake.Plan) { p.Issues[0].Repository = "smana/web" }), elsewhere},
+		{"a plan that makes a project", project(func(p *intake.Plan) { p.NewProject = intake.NewProject{Title: "a", Body: "b"} }), elsewhere},
+		{"six issues", project(func(p *intake.Plan) { p.Issues = slices.Repeat(p.Issues, 6) }), elsewhere},
 		{"a hash that moved", func(m map[string]any) { m["plan_hash"] = "sha256:" + strings.Repeat("0", 64) }, "plan_changed"},
 		{"another repository", func(m map[string]any) { m["repo"] = "Smana/cloud-native-ref" }, "plan_changed"},
 		{"a body changed", func(m map[string]any) { m["text"] = plan.Issues[0].Body + "\nand more" }, "plan_changed"},
--- a/internal/intake/plan_test.go
+++ b/internal/intake/plan_test.go
@@ -46,6 +46,10 @@ func TestPlanHashCoversTheMaterialSetOnly(t *testing.T) {
 		"apiVersion": func(p *intake.Plan) { p.APIVersion = "plan/v3" },
 		"profile":    func(p *intake.Plan) { p.Issues[0].Profile = "links-solo" },
 		"repository": func(p *intake.Plan) { p.Repository = "owner/other" },
+		"home":       func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" },
+		"new project": func(p *intake.Plan) {
+			p.NewProject = intake.NewProject{Title: "Ship the importer", Body: "What it is for."}
+		},
 		"ceiling":    func(p *intake.Plan) { p.Budget.CeilingUSD = 2.5 },
 		"budget src": func(p *intake.Plan) { p.Budget.Source = "channel:C1.maxCostUSD" },
 		"index":      func(p *intake.Plan) { p.Issues[0].Index = 2 },
@@ -176,11 +180,11 @@ func TestCheckRefusesEachRule(t *testing.T) {
 			want:   intake.ReasonPlannerInvalid, detail: `apiVersion "plan/v0", the contract's is plan/v2`},
 		{name: "no issues",
 			change: func(p *intake.Plan) { p.Issues = nil },
-			want:   intake.ReasonPlannerInvalid, detail: "issues: 0, the contract asks for 1 to 5"},
-		{name: "five issues accepted",
+			want:   intake.ReasonPlannerInvalid, detail: "issues: 0, the contract asks for 1 to 20"},
+		{name: "twenty issues accepted",
 			change: func(p *intake.Plan) {
 				base := p.Issues[0]
-				p.Issues = make([]intake.Issue, 5)
+				p.Issues = make([]intake.Issue, 20)
 				for i := range p.Issues {
 					is := base
 					is.Index = i + 1
@@ -190,11 +194,9 @@ func TestCheckRefusesEachRule(t *testing.T) {
 					p.Issues[i] = is
 				}
 			}},
-		{name: "six issues",
-			change: func(p *intake.Plan) {
-				p.Issues = append(slices.Clone(p.Issues), p.Issues[0], p.Issues[0], p.Issues[0], p.Issues[0], p.Issues[0])
-			},
-			want: intake.ReasonPlannerInvalid, detail: "issues: 6, the contract asks for 1 to 5"},
+		{name: "twenty-one issues",
+			change: func(p *intake.Plan) { p.Issues = slices.Repeat(p.Issues, 21) },
+			want:   intake.ReasonPlannerInvalid, detail: "issues: 21, the contract asks for 1 to 20"},
 		{name: "a draft CheckDraft refuses, verbatim",
 			change: func(p *intake.Plan) { p.Issues[0].Title = "no area prefix" },
 			want:   intake.ReasonInvalidDraft, detail: "invalid_draft: the title is one line"},
new file mode 100644
--- /dev/null
+++ b/internal/intake/repositories_test.go
@@ -0,0 +1,58 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package intake_test
+
+import (
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/intake"
+)
+
+// acrossPlan is a plan on owner/repository whose second issue is filed in owner/web, and the class
+// table that holds it: owner/web's one class is site, live, with a workflow of its own.
+func acrossPlan() (intake.Plan, map[string]intake.Class) {
+	p := finalBase()
+	p.Issues[1].Repository, p.Issues[1].Class = "owner/web", "site"
+	p.Hash = intake.Hash(p)
+	web := intake.ClassesFromCatalogue(catalogue.Catalogue{Repository: "owner/web", DefaultWorkflow: "site-solo",
+		Classes:  []catalogue.Class{{Name: "site", Mode: catalogue.ModeLive, CeilingUSD: 5}},
+		Profiles: map[string]catalogue.Profile{"site-solo": {Roles: []string{"designer"}, Offered: true}}})
+	own := intake.ClassesFromCatalogue(docsCatalogue("owner/repository", false))
+	return p, intake.WithClasses(own, "Owner/web", web)
+}
+
+func TestAPlanOverSeveralRepositories(t *testing.T) {
+	p, classes := acrossPlan()
+	both := []string{"owner/repository", "owner/web"}
+	if got := p.Repositories(); !slices.Equal(got, both) {
+		t.Fatalf("repositories = %q, want %q", got, both)
+	}
+	if p.Home(p.Issues[0]) != both[0] || p.Home(p.Issues[1]) != both[1] {
+		t.Fatalf("homes = %q, %q", p.Home(p.Issues[0]), p.Home(p.Issues[1]))
+	}
+	if r := intake.Check(p, both, classes); r != nil {
+		t.Fatalf("the plan does not hold: %v", r)
+	}
+	if r := intake.Check(p, both[:1], classes); r == nil || r.Reason != intake.ReasonRepositoryNotInCandidates || strings.Contains(r.Sentence, "web") {
+		t.Fatalf("an issue outside the candidates: %+v", r)
+	}
+
+	// Each issue is held to its own repository's classes, and takes its roles and outcome from them.
+	for i, class := range []string{"site", "review"} {
+		moved := cloneRevisionPlan(p)
+		moved.Issues[i].Class = class
+		if r := intake.Check(moved, both, classes); r == nil || r.Reason != intake.ReasonInvalidClass {
+			t.Fatalf("issue %d takes the other repository's class %s: %+v", i+1, class, r)
+		}
+	}
+	got := intake.Resuggest(intake.MaterialRoles(p, classes), classes)
+	if !slices.Equal(got.Issues[0].Roles, []string{"implementer"}) || !slices.Equal(got.Issues[1].Roles, []string{"designer"}) {
+		t.Fatalf("roles = %q, %q", got.Issues[0].Roles, got.Issues[1].Roles)
+	}
+	if a, b := got.Issues[0].Suggestion.Merge.Outcome, got.Issues[1].Suggestion.Merge.Outcome; a != catalogue.OutcomeMaintainer || b != catalogue.OutcomeAuto {
+		t.Fatalf("merge outcomes = %s, %s", a, b)
+	}
+}
--- a/internal/intake/revise_test.go
+++ b/internal/intake/revise_test.go
@@ -144,9 +144,11 @@ func TestReviseRejects(t *testing.T) {
 		{name: "api version", mutate: func(p *intake.Plan) { p.APIVersion = "plan/v3" }},
 		{name: "profile", mutate: func(p *intake.Plan) { p.Issues[0].Profile = "links-solo" }},
 		{name: "repository", mutate: func(p *intake.Plan) { p.Repository = "owner/other" }},
+		{name: "new project", mutate: func(p *intake.Plan) { p.NewProject.Title = "Another project" }},
 		{name: "budget", mutate: func(p *intake.Plan) { p.Budget.CeilingUSD++ }},
 		{name: "issue index", mutate: func(p *intake.Plan) { p.Issues[0].Index = 2 }},
 		{name: "issue title", mutate: func(p *intake.Plan) { p.Issues[0].Title = "docs: rewritten" }},
+		{name: "issue repository", mutate: func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" }},
 		{name: "issue class", mutate: func(p *intake.Plan) { p.Issues[0].Class = "other" }},
 		{name: "issue roles", mutate: func(p *intake.Plan) { p.Issues[0].Roles = []string{"admin"} }},
 		{name: "dependencies", mutate: func(p *intake.Plan) { p.Issues[1].DependsOn = nil }},
--- a/internal/intake/reviseprofile_test.go
+++ b/internal/intake/reviseprofile_test.go
@@ -88,6 +88,8 @@ func TestReviseProfileOnly(t *testing.T) {
 func TestReviseProfileRejectsOtherEdits(t *testing.T) {
 	for name, mutate := range map[string]func(*intake.Plan){
 		"title":    func(p *intake.Plan) { p.Issues[0].Title = "docs: rewritten" },
+		"home":     func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" },
+		"project":  func(p *intake.Plan) { p.NewProject.Body = "For something else." },
 		"body":     func(p *intake.Plan) { p.Issues[0].Body += "\nD3: sneaked in" },
 		"class":    func(p *intake.Plan) { p.Issues[0].Class = "docs-links" },
 		"roles":    func(p *intake.Plan) { p.Issues[0].Roles = []string{"implementer"} },
--- a/internal/roomview/plan_test.go
+++ b/internal/roomview/plan_test.go
@@ -110,6 +110,38 @@ func TestPlanShowsThePin(t *testing.T) {
 	}
 }
 
+// A plan over several repositories says where each issue goes, and shows the project it makes: the
+// umbrella issue is filed with the rest, so its words are confirmed with the rest.
+func TestPlanShowsTheProjectItMakes(t *testing.T) {
+	p := hostilePlan()
+	render := func(f Format) string {
+		t.Helper()
+		var b bytes.Buffer
+		if err := Plan(&b, p, "", Options{Format: f, Now: time.Now()}); err != nil {
+			t.Fatal(err)
+		}
+		return b.String()
+	}
+	if out := render(Text); strings.Contains(out, "· in ") || strings.Contains(out, "New project") {
+		t.Fatalf("a plan of one repository says more than it did:\n%s", out)
+	}
+	p.Issues[1].Repository = "smana/web"
+	p.NewProject = intake.NewProject{Title: "# Ship [it](https://evil.example)", Body: "# Why\n[click](https://evil.example)"}
+	for _, want := range []string{
+		"New project \"# Ship [it](https://evil.example)\", an umbrella issue in smana/ai-native-ref",
+		"1. \"# the install link [is dead](https://evil.example)\" · in smana/ai-native-ref",
+		"2. \"docs: the guide names `v1`\" · in smana/web",
+	} {
+		if out := render(Text); !strings.Contains(out, want) {
+			t.Errorf("the plan does not say %q:\n%s", want, out)
+		}
+	}
+	md := render(Markdown)
+	if !strings.Contains(md, "New project `# Ship [it](https://evil.example)`, an umbrella issue in") || !strings.Contains(md, "```\n# Why\n[click](https://evil.example)\n```") {
+		t.Fatalf("the project's words have structure of their own:\n%s", md)
+	}
+}
+
 // Legacy plans keep their own Question and hash; ranked plans expose only the first gap through
 // that same compatibility view rather than making older renderers understand a second question list.
 func TestLegacyPlanCompatibility(t *testing.T) {
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/intake ./internal/factory/sanitize ./internal/roomview ./internal/humanapi -run 'Repositor|Plan|Revis|Project|Handoff|Draft|Skill|Prompt|Run' -count=1
```

Expected: no package builds, with `p.Issues[0].Repository undefined`, `p.NewProject undefined`, `undefined: CheckProject` and `checked.Issues[0].Repository undefined`.

- [ ] **Step 3: Give the plan a repository for each issue, and a project to make**

Both are part of the plan's hash, and absent from it when they are empty. So the hash of a plan stored before the upgrade does not change.

````diff
--- a/internal/factory/sanitize/draft.go
+++ b/internal/factory/sanitize/draft.go
@@ -45,6 +45,19 @@ func CheckDraft(title, body string) (Draft, error) {
 	return Draft{Title: t, Body: b, Stripped: tr.Invisible + tr.Control + br.Invisible + br.Control}, nil
 }
 
+// CheckProject holds a new project's umbrella issue to its rules: a title of one line and a body, in
+// CheckDraft's bounds, with no template. Like CheckDraft, it does not look for secrets.
+func CheckProject(title, body string) (Draft, error) {
+	t, tr := Hidden(strings.TrimSpace(title))
+	b, br := Hidden(strings.TrimSpace(body))
+	t, b = strings.TrimSpace(t), strings.TrimSpace(b)
+	if t == "" || b == "" || strings.Contains(t, "\n") || utf8.RuneCountInString(t) > maxDraftTitle ||
+		len("# ")+len(t)+len("\n\n")+len(b) > MaxDraftText {
+		return Draft{}, errors.New("invalid_draft: newProject needs a title of one line, at most 256 characters, and a body that says what it is for, at most 14 KiB with the title")
+	}
+	return Draft{Title: t, Body: b, Stripped: tr.Invisible + tr.Control + br.Invisible + br.Control}, nil
+}
+
 const (
 	slotIntent     = 0 // ## What is wrong | ## Goal (required)
 	slotRequire    = 1 // ## What it should be | ## Requirements (required)
--- a/internal/intake/model.go
+++ b/internal/intake/model.go
@@ -376,8 +376,8 @@ func (d Draft) invalid() string {
 	if strings.TrimSpace(d.Repository) == "" {
 		return "repository: empty, the reply names the one repository it chose"
 	}
-	if n := len(d.Issues); n < 1 || n > maxIssues {
-		return fmt.Sprintf("issues: %d, the contract asks for 1 to %d", n, maxIssues)
+	if n := len(d.Issues); n < 1 || n > maxPlanned {
+		return fmt.Sprintf("issues: %d, the contract asks for 1 to %d", n, maxPlanned)
 	}
 	for i, is := range d.Issues {
 		if line := strings.TrimSpace(is.Title); line == "" || strings.Contains(is.Title, "\n") ||
--- a/internal/intake/outcome.go
+++ b/internal/intake/outcome.go
@@ -128,6 +128,7 @@ func ResolveOutcome(text, modelChoice string, offered []string) (outcome string,
 // IsOutcomeRevision reports whether candidate is base with only issues' outcomes changed.
 func IsOutcomeRevision(base, candidate Plan) bool {
 	if candidate.APIVersion != base.APIVersion || candidate.Repository != base.Repository || candidate.Budget != base.Budget ||
+		candidate.NewProject != base.NewProject ||
 		len(candidate.Issues) != len(base.Issues) {
 		return false
 	}
@@ -135,7 +136,7 @@ func IsOutcomeRevision(base, candidate Plan) bool {
 	for i := range base.Issues {
 		b, c := base.Issues[i], candidate.Issues[i]
 		changed = changed || NormalizeOutcome(c.Outcome) != NormalizeOutcome(b.Outcome)
-		if c.Index != b.Index || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
+		if c.Index != b.Index || c.Repository != b.Repository || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
 			c.Profile != b.Profile || !slices.Equal(c.Roles, b.Roles) || !slices.Equal(c.DependsOn, b.DependsOn) {
 			return false
 		}
--- a/internal/intake/plan.go
+++ b/internal/intake/plan.go
@@ -7,6 +7,7 @@
 package intake
 
 import (
+	"cmp"
 	"crypto/sha256"
 	"encoding/hex"
 	"encoding/json"
@@ -52,8 +53,8 @@ type Plan struct {
 	Round      int     `json:"round"`
 	RoundsLeft int     `json:"roundsLeft"`
 	Planner    Planner `json:"planner"`
-	// Repository is the one repository the plan files into. It is material: a plan for another
-	// repository is another plan.
+	// Repository is the repository the plan files into, for every issue that names no other. It is
+	// material: a plan for another repository is another plan.
 	Repository string `json:"repository"`
 	// RepositoryEvidence is why this repository, in the planner's words. Untrusted text, shown and
 	// never followed; the URLs are the broker's, never the model's.
@@ -62,7 +63,10 @@ type Plan struct {
 	// only: a plan names one repository to file into, and the alternatives are the question's
 	// context.
 	Alternatives []Alternative `json:"alternatives"`
-	Issues       []Issue       `json:"issues"`
+	// NewProject is the project this plan makes, zero for a plan that makes none. It is material: it
+	// is filed with the issues.
+	NewProject NewProject `json:"newProject,omitzero"`
+	Issues     []Issue    `json:"issues"`
 	// Budget is the ceiling the broker charges this plan's work against, from config (CD17).
 	Budget Budget `json:"budget"`
 	// Gaps are the ranked clarifications left in the issue bodies' markers. They are display only:
@@ -76,6 +80,13 @@ type Plan struct {
 	Hash string `json:"hash"`
 }
 
+// NewProject is a project that does not exist yet: the title and the body of its umbrella issue, filed
+// in the plan's repository before the plan's issues.
+type NewProject struct {
+	Title string `json:"title"`
+	Body  string `json:"body"`
+}
+
 // Planner is who composed a plan, on which surface, when. Display: the model and the surface are
 // audited beside the hash, and a person reading a proposal is told what wrote it.
 type Planner struct {
@@ -107,9 +118,12 @@ type Alternative struct {
 // Issue is one defect's draft, as `sanitize.CheckDraft` holds it, with the class it belongs to and
 // the roles and order the broker derives. It is material in every field.
 type Issue struct {
-	Index int    `json:"index"`
-	Title string `json:"title"`
-	Body  string `json:"body"`
+	Index int `json:"index"`
+	// Repository is where this issue is filed when that is not the plan's own repository, in lower
+	// case: only an issue of a project has one.
+	Repository string `json:"repository,omitempty"`
+	Title      string `json:"title"`
+	Body       string `json:"body"`
 	// Class is the model's one sourced choice, checked against the config's class table: a class
 	// the config does not define is refused (`invalid_class`), never guessed (CD17).
 	Class string `json:"class"`
@@ -198,6 +212,20 @@ type Answer struct {
 	Why    string `json:"why"`
 }
 
+// Home is the repository is is filed in: its own when it names one, else the plan's.
+func (p Plan) Home(is Issue) string { return cmp.Or(is.Repository, p.Repository) }
+
+// Repositories are the repositories the plan files in, each once: its own, then the others in issue order.
+func (p Plan) Repositories() []string {
+	out := []string{p.Repository}
+	for _, is := range p.Issues {
+		if r := p.Home(is); !slices.Contains(out, r) {
+			out = append(out, r)
+		}
+	}
+	return out
+}
+
 // Class is one row of the broker's class table: the roles a plan of that class carries and the
 // ceiling its work is charged against, from config or, per repository, from the factory's
 // catalogue. `Compose` reads it and `Check` refuses a class that is not in the table.
@@ -223,10 +251,13 @@ type material struct {
 	Repository string          `json:"repository"`
 	Budget     materialBudget  `json:"budget"`
 	Issues     []materialIssue `json:"issues"`
+	// NewProject is absent from a plan that makes none, which keeps the hash it always had.
+	NewProject NewProject `json:"newProject,omitzero"`
 }
 
 // materialIssue is one issue as the hash sees it: the field order below is the contract. Profile
-// is plan/v2's; a plan/v1 is hashed without it, so it keeps the hash it was shown with.
+// is plan/v2's; a plan/v1 is hashed without it, so it keeps the hash it was shown with. So does a
+// plan of one repository, whose issues name none.
 type materialIssue struct {
 	Index     int      `json:"index"`
 	Title     string   `json:"title"`
@@ -236,6 +267,8 @@ type materialIssue struct {
 	Outcome   string   `json:"outcome,omitempty"`
 	Roles     []string `json:"roles"`
 	DependsOn []int    `json:"dependsOn"`
+	// Repository is the issue's own, absent when it is the plan's.
+	Repository string `json:"repository,omitempty"`
 }
 
 // The ceiling is hashed in micro-dollars: two processes formatting a float64 the same way is a
@@ -257,16 +290,18 @@ func Material(p Plan) ([]byte, error) {
 			CeilingMicroUSD: microUSD(p.Budget.CeilingUSD),
 			Source:          p.Budget.Source,
 		},
-		Issues: make([]materialIssue, 0, len(p.Issues)),
+		Issues:     make([]materialIssue, 0, len(p.Issues)),
+		NewProject: p.NewProject,
 	}
 	for _, is := range p.Issues {
 		mi := materialIssue{
-			Index:     is.Index,
-			Title:     is.Title,
-			Body:      is.Body,
-			Class:     is.Class,
-			Roles:     list(is.Roles),
-			DependsOn: list(is.DependsOn),
+			Index:      is.Index,
+			Title:      is.Title,
+			Body:       is.Body,
+			Class:      is.Class,
+			Roles:      list(is.Roles),
+			DependsOn:  list(is.DependsOn),
+			Repository: is.Repository,
 		}
 		if p.APIVersion != APIVersionV1 {
 			mi.Profile = &is.Profile // "" is hashed too: the factory's choice is a promise
--- a/internal/intake/refusal.go
+++ b/internal/intake/refusal.go
@@ -89,10 +89,13 @@ var sentences = map[string]string{
 	ReasonPlanTooLarge:              "the plan is longer than a bound the contract sets (%s); nothing was truncated",
 }
 
-// The contract's bounds that Check applies. A draft's title and body are `sanitize.CheckDraft`'s
-// bounds, and they are refused with its own sentence.
+// MaxIssues is the most issues a plan holds.
+const MaxIssues = 20
+
+// The contract's other bounds. A draft's title and body are `sanitize.CheckDraft`'s bounds, and they
+// are refused with its own sentence. maxPlanned is the most issues the model may plan in one reply.
 const (
-	maxIssues        = 5
+	maxPlanned       = 5
 	maxEvidence      = 5
 	maxEvidenceRunes = 280
 )
@@ -187,8 +190,8 @@ func diagnostic(err error) string {
 
 // Check holds a plan to the contract's closed rules before anything is filed, in this order: the
 // version, the issue count, the numbering and the dependency order, each draft through
-// `sanitize.CheckDraft`, the repository and every alternative against the candidate set, each class
-// against the config's table, the evidence bounds and the one question.
+// `sanitize.CheckDraft`, every repository and alternative against the candidate set, each class
+// against its issue's repository's table (WithClasses), the evidence bounds and the one question.
 // It returns nil when the plan holds. It is the re-validation every consumer runs — `issue_file` and
 // `run_create` alike — so a plan that changed after it was shown is refused here and nowhere else.
 //
@@ -205,8 +208,8 @@ func Check(p Plan, candidates []string, classes map[string]Class) *Refusal {
 	if p.APIVersion != APIVersion {
 		return refuse(ReasonPlannerInvalid, "apiVersion "+strconv.Quote(p.APIVersion)+", the contract's is "+APIVersion)
 	}
-	if n := len(p.Issues); n < 1 || n > maxIssues {
-		return refuse(ReasonPlannerInvalid, fmt.Sprintf("issues: %d, the contract asks for 1 to %d", n, maxIssues))
+	if n := len(p.Issues); n < 1 || n > MaxIssues {
+		return refuse(ReasonPlannerInvalid, fmt.Sprintf("issues: %d, the contract asks for 1 to %d", n, MaxIssues))
 	}
 	for i, is := range p.Issues {
 		if is.Index != i+1 {
@@ -225,8 +228,10 @@ func Check(p Plan, candidates []string, classes map[string]Class) *Refusal {
 			return &Refusal{Reason: ReasonInvalidDraft, Sentence: err.Error()}
 		}
 	}
-	if !isCandidate(candidates, p.Repository) {
-		return refuse(ReasonRepositoryNotInCandidates, "")
+	for _, r := range p.Repositories() {
+		if !isCandidate(candidates, r) {
+			return refuse(ReasonRepositoryNotInCandidates, "")
+		}
 	}
 	for _, a := range p.Alternatives {
 		// An alternative is display, and display is shown: naming an outsider as "also fits" would
@@ -236,7 +241,7 @@ func Check(p Plan, candidates []string, classes map[string]Class) *Refusal {
 		}
 	}
 	for _, is := range p.Issues {
-		if _, ok := classes[is.Class]; !ok {
+		if _, ok := classes[classKey(is.Repository, is.Class)]; !ok {
 			return invalidClass(is.Index, is.Class)
 		}
 		if is.Profile != "" && !profileNameRE.MatchString(is.Profile) {
--- a/internal/intake/revise.go
+++ b/internal/intake/revise.go
@@ -187,6 +187,9 @@ func revisionMaterialChanged(base, candidate Plan) string {
 	if candidate.Repository != base.Repository {
 		return "candidate repository differs from the verified base"
 	}
+	if candidate.NewProject != base.NewProject {
+		return "candidate project differs from the verified base"
+	}
 	if candidate.Budget != base.Budget {
 		return "candidate budget differs from the verified base"
 	}
@@ -195,7 +198,7 @@ func revisionMaterialChanged(base, candidate Plan) string {
 	}
 	for i := range base.Issues {
 		before, after := base.Issues[i], candidate.Issues[i]
-		if after.Index != before.Index || after.Title != before.Title || after.Class != before.Class || after.Profile != before.Profile ||
+		if after.Index != before.Index || after.Repository != before.Repository || after.Title != before.Title || after.Class != before.Class || after.Profile != before.Profile ||
 			NormalizeOutcome(after.Outcome) != NormalizeOutcome(before.Outcome) ||
 			!slices.Equal(after.Roles, before.Roles) || !slices.Equal(after.DependsOn, before.DependsOn) {
 			return fmt.Sprintf("candidate issue %d changed protected material", i+1)
--- a/internal/intake/reviseprofile.go
+++ b/internal/intake/reviseprofile.go
@@ -19,6 +19,7 @@ var profileNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
 // a pin is (P4, P5). Every other material field and every body is base's, byte for byte.
 func IsProfileRevision(base, candidate Plan) bool {
 	if candidate.APIVersion != base.APIVersion || candidate.Repository != base.Repository || candidate.Budget != base.Budget ||
+		candidate.NewProject != base.NewProject ||
 		len(candidate.Issues) != len(base.Issues) {
 		return false
 	}
@@ -27,7 +28,7 @@ func IsProfileRevision(base, candidate Plan) bool {
 		b, c := base.Issues[i], candidate.Issues[i]
 		changed = changed || c.Profile != b.Profile
 		c.Profile, c.Suggestion = b.Profile, b.Suggestion
-		if c.Index != b.Index || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
+		if c.Index != b.Index || c.Repository != b.Repository || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
 			NormalizeOutcome(c.Outcome) != NormalizeOutcome(b.Outcome) ||
 			!slices.Equal(c.Roles, b.Roles) || !slices.Equal(c.DependsOn, b.DependsOn) {
 			return false
@@ -133,14 +134,14 @@ func PinRecorded(body, profile string) bool {
 	return false
 }
 
-// MaterialRoles writes each issue's material roles from the plan repository's catalogue classes
+// MaterialRoles writes each issue's material roles from its repository's catalogue classes
 // (G3): the pinned profile's template roles, else the floor's (none for a floor without a template).
 // A class from the config table is left as Compose wrote it. The hash is renewed when a role changed.
 func MaterialRoles(p Plan, classes map[string]Class) Plan {
 	out := cloneRevision(p)
 	changed := false
 	for i, is := range p.Issues {
-		class, ok := classes[is.Class]
+		class, ok := classes[classKey(is.Repository, is.Class)]
 		if !ok || !class.fromCatalogue() {
 			continue
 		}
--- a/internal/intake/suggest.go
+++ b/internal/intake/suggest.go
@@ -4,6 +4,7 @@ package intake
 
 import (
 	"fmt"
+	"maps"
 	"slices"
 	"strings"
 
@@ -47,6 +48,27 @@ func ClassesFor(offers map[string]map[string]Class, fallback map[string]Class, r
 	return fallback
 }
 
+// WithClasses is classes, the table of a plan's own repository, with another repository's added, for a
+// plan that files there too: Check, MaterialRoles and Resuggest then read each issue's class from the
+// repository it is filed in.
+func WithClasses(classes map[string]Class, repository string, others map[string]Class) map[string]Class {
+	out := make(map[string]Class, len(classes)+len(others))
+	maps.Copy(out, classes)
+	for name, c := range others {
+		out[classKey(strings.ToLower(repository), name)] = c
+	}
+	return out
+}
+
+// classKey is a class's key in such a table: its name, after its repository when that is not the plan's.
+// No class name holds a slash.
+func classKey(repository, class string) string {
+	if repository == "" {
+		return class
+	}
+	return repository + "/" + class
+}
+
 // fromCatalogue is whether the class came from the factory's catalogue: only such a class carries a
 // suggestion, since a config row knows no profiles and no merge mode.
 func (c Class) fromCatalogue() bool { return c.Mode != "" }
@@ -79,8 +101,8 @@ func suggest(class Class, ds *DraftSuggestion, index int, dropped *[]string) *Su
 	return s
 }
 
-// Resuggest is p with every issue's suggestion rebuilt from classes, the plan repository's table
-// (ClassesFor): a suggestion read back from a client is the client's, so a consumer never shows,
+// Resuggest is p with every issue's suggestion rebuilt from classes, its repository's table
+// (ClassesFor, WithClasses): a suggestion read back from a client is the client's, so a consumer never shows,
 // stores or files one the broker did not derive. An offered profile and its why are kept, the roles
 // and the merge outcome recomputed; anything else is the factory's choice, and a class from the
 // config table carries none. The suggestion is display: the hash is unchanged.
@@ -92,7 +114,7 @@ func Resuggest(p Plan, classes map[string]Class) Plan {
 		if s := is.Suggestion; s != nil {
 			ds = &DraftSuggestion{Profile: s.Profile, Why: s.Why}
 		}
-		class, ok := classes[is.Class]
+		class, ok := classes[classKey(is.Repository, is.Class)]
 		is.Suggestion = nil
 		if ok {
 			is.Suggestion = suggest(class, ds, is.Index, &dropped)
--- a/internal/roomview/plan.go
+++ b/internal/roomview/plan.go
@@ -13,8 +13,9 @@ import (
 )
 
 // Plan writes plan/v2 as the view a person reads before anything is filed: the repository the plan
-// files into, the ceiling its work is charged against and where that number came from, one line per
-// issue, each issue's draft in a block of its own, and the question the broker must ask first.
+// files into, the ceiling its work is charged against and where that number came from, the project it
+// makes, one line per issue, with its repository in a plan over several, each issue's draft in a block
+// of its own, and the question the broker must ask first.
 //
 // This is the one escaper applied to a model's text (CD18): a title is a code span, so it can never
 // become a heading, a list item of its own or a link; a body is a block whose fence outruns every
@@ -63,13 +64,27 @@ func Plan(w io.Writer, p intake.Plan, label string, o Options) error {
 		b.WriteString(line + "\n")
 	}
 
+	draft := func(body string) {
+		if md {
+			body = block(body)
+		}
+		b.WriteString(body + "\n")
+	}
+	if np := p.NewProject; np != (intake.NewProject{}) {
+		b.WriteString("\nNew project " + untrusted(np.Title, md) + ", an umbrella issue in " + brokerLine(p.Repository, md, true) + "\n")
+		draft(cleanBlock(np.Body))
+	}
 	if len(p.Issues) > 0 {
 		b.WriteString("\n")
 	}
+	several := len(p.Repositories()) > 1
 	for _, is := range p.Issues {
 		// The title is the model's: a code span, so that a "# " or a "](…)" in it is the text it
 		// wrote and not the structure this view is made of.
 		line := strconv.Itoa(is.Index) + ". " + untrusted(is.Title, md)
+		if several {
+			line += " · in " + brokerLine(p.Home(is), md, true)
+		}
 		if is.Class != "" {
 			line += " · class " + brokerLine(is.Class, md, true)
 		}
@@ -102,11 +117,7 @@ func Plan(w io.Writer, p intake.Plan, label string, o Options) error {
 			continue
 		}
 		b.WriteString("\nIssue " + strconv.Itoa(is.Index) + "\n")
-		if md {
-			b.WriteString(block(body) + "\n")
-		} else {
-			b.WriteString(body + "\n")
-		}
+		draft(body)
 	}
 
 	if q := p.Question; q != nil {
````

- [ ] **Step 4: Take them in the handoff**

The body of a request to `/mcp` may now be 512 KiB: 20 issues of 14 KiB did not fit. A plan from a chat message keeps its limit of five issues and one repository.

````diff
--- a/internal/humanapi/handoff.go
+++ b/internal/humanapi/handoff.go
@@ -22,6 +22,7 @@ import (
 	"github.com/Smana/maku/internal/factory/sanitize"
 	"github.com/Smana/maku/internal/intake"
 	"github.com/Smana/maku/internal/mcpwire"
+	"github.com/Smana/maku/internal/projectwire"
 	"github.com/Smana/maku/internal/repoaccess"
 	"github.com/Smana/maku/internal/roomview"
 	"github.com/Smana/maku/internal/sponsored"
@@ -36,7 +37,7 @@ const (
 	errHandoffExpired = toolError("handoff_expired: start a new handoff")
 )
 
-const handoffDescription = "Use when the developer wants Maku to do a piece of work. Returns a plan to show as it is and, when something is unclear, one question to ask."
+const handoffDescription = "Use when the developer wants Maku to do a piece of work, in one repository or several. Returns a plan to show as it is and, when something is unclear, one question to ask."
 
 // HandoffStore stores and reads in-progress handoff plans on the broker.
 // *store.Store implements it.
@@ -48,11 +49,12 @@ type HandoffStore interface {
 // handoffDraftIssue is one locally compiled Default Spec slice submitted to handoff({issues})
 // for deterministic readiness validation without a broker LLM call.
 type handoffDraftIssue struct {
-	Title     string `json:"title"`
-	Body      string `json:"body"`
-	DependsOn []int  `json:"dependsOn,omitempty"`
-	Outcome   string `json:"outcome,omitempty"`
-	Workflow  string `json:"workflow,omitempty"`
+	Repository string `json:"repository,omitempty"`
+	Title      string `json:"title"`
+	Body       string `json:"body"`
+	DependsOn  []int  `json:"dependsOn,omitempty"`
+	Outcome    string `json:"outcome,omitempty"`
+	Workflow   string `json:"workflow,omitempty"`
 }
 
 type handoffArgs struct {
@@ -66,6 +68,7 @@ type handoffArgs struct {
 	Evidence   []string            `json:"evidence"`
 	Issues     []handoffDraftIssue `json:"issues,omitempty"`
 	Project    string              `json:"project"`
+	NewProject *intake.NewProject  `json:"newProject,omitempty"`
 	OnBehalfOf string              `json:"on_behalf_of"`
 	Ceiling    float64             `json:"ceiling"`
 }
@@ -84,16 +87,28 @@ func (a handoffArgs) toIntakeArgs() intakeArgs {
 }
 
 func (a handoffArgs) check(p authn.Principal) error {
+	switch {
+	case a.NewProject == nil:
+	case a.Project != "":
+		return toolError("invalid_arguments: pass project or newProject, not both")
+	case len(a.Issues) == 0:
+		return toolError("invalid_arguments: newProject goes with issues")
+	}
 	if len(a.Issues) > 0 {
 		if a.ID != "" || a.Text != "" || a.Answer != "" || a.AcceptRest || len(a.Candidates) > 0 || len(a.Evidence) > 0 {
 			return toolError("invalid_arguments: issues cannot be combined with text, id, answer, acceptRest, candidates or evidence")
 		}
-		if len(a.Issues) > 5 {
-			return toolError("invalid_arguments: issues accepts 1 to 5 slices")
+		if len(a.Issues) > intake.MaxIssues {
+			return toolError("invalid_arguments: issues accepts 1 to " + strconv.Itoa(intake.MaxIssues) + " slices")
 		}
 		if a.Repository != "" && !repositoryRE.MatchString(a.Repository) {
 			return toolError("invalid_arguments: repository is owner/name")
 		}
+		for i, is := range a.Issues {
+			if is.Repository != "" && !repositoryRE.MatchString(is.Repository) {
+				return toolError(fmt.Sprintf("invalid_arguments: issue %d: repository is owner/name", i+1))
+			}
+		}
 		if len(a.Context) > maxPlanContext {
 			return toolError("invalid_arguments: context is at most " + strconv.Itoa(maxPlanContext>>10) + " KiB")
 		}
@@ -147,10 +162,12 @@ type WorkflowChoice struct {
 }
 
 type handoffIssue struct {
-	Index     int    `json:"index"`
-	Title     string `json:"title"`
-	Body      string `json:"body"`
-	DependsOn []int  `json:"dependsOn,omitempty"`
+	Index int `json:"index"`
+	// Repository is where the issue is filed when that is not the plan's own repository.
+	Repository string `json:"repository,omitempty"`
+	Title      string `json:"title"`
+	Body       string `json:"body"`
+	DependsOn  []int  `json:"dependsOn,omitempty"`
 }
 
 type handoffDraft struct {
@@ -238,13 +255,17 @@ var handoffSchema = json.RawMessage(`{"type":"object","additionalProperties":fal
 	`"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},` +
 	`"context":{"type":"string","maxLength":4096},` +
 	`"project":{"type":"string","minLength":1,"maxLength":512},` +
+	`"newProject":{"type":"object","additionalProperties":false,"required":["title","body"],"properties":{` +
+	`"title":{"type":"string","minLength":1,"maxLength":256},` +
+	`"body":{"type":"string","minLength":1,"maxLength":14336}}},` +
 	`"candidates":{"type":"array","maxItems":20,"items":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"}},` +
 	`"evidence":{"type":"array","maxItems":5,"items":{"type":"string","maxLength":280}},` +
-	`"issues":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"object","additionalProperties":false,` +
+	`"issues":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","additionalProperties":false,` +
 	`"required":["title","body"],"properties":{` +
+	`"repository":{"type":"string","pattern":"^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$"},` +
 	`"title":{"type":"string","minLength":1,"maxLength":256},` +
 	`"body":{"type":"string","minLength":1,"maxLength":14336},` +
-	`"dependsOn":{"type":"array","maxItems":4,"items":{"type":"integer","minimum":1,"maximum":4}},` +
+	`"dependsOn":{"type":"array","maxItems":19,"items":{"type":"integer","minimum":1,"maximum":19}},` +
 	`"outcome":{"type":"string","enum":["change","plan-first","review","report"]},` +
 	`"workflow":{"type":"string","minLength":1,"maxLength":64}}}},` +
 	`"on_behalf_of":{"type":"string","pattern":"` + onBehalfPattern + `"},` +
@@ -294,6 +315,11 @@ func (s *Server) handoffTool(ctx context.Context, p authn.Principal, args json.R
 		}
 		a.Project = id
 	}
+	if a.NewProject != nil {
+		if err := s.makesProjects(ctx, p); err != nil {
+			return nil, err
+		}
+	}
 	out, err := s.handoffPlan(ctx, p, a)
 	if err != nil {
 		return nil, err
@@ -456,15 +482,27 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 	} else if !slices.Contains(candidates, repo) {
 		return nil, s.planCheckRefused(ctx, surface, intake.ReasonRefusal(intake.ReasonRepositoryNotAllowed))
 	}
-
-	classes := s.planClasses(ctx, p, a.OnBehalfOf, repo)
-	className, class, ok := defaultDraftClass(classes)
-	if !ok {
-		return nil, s.planCheckRefused(ctx, surface, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal())
+	plan, err := s.compiledPlan(ctx, a, repo)
+	if err != nil {
+		return nil, s.planCheckRefused(ctx, surface, err)
+	}
+	if candidates, ref = s.planCandidates(ctx, p, a.OnBehalfOf, plan, candidates); ref != nil {
+		return nil, s.planCheckRefused(ctx, surface, ref)
+	}
+	classes := s.classesOf(ctx, p, a.OnBehalfOf, plan)
+	homes := map[string]draftHome{}
+	for _, r := range plan.Repositories() {
+		name, class, ok := defaultDraftClass(s.planClasses(ctx, p, a.OnBehalfOf, r))
+		if !ok {
+			return nil, s.planCheckRefused(ctx, surface, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal())
+		}
+		homes[r] = draftHome{name: name, class: class, outcomes: s.planOutcomes(ctx, p, a.OnBehalfOf, []string{r})}
+	}
+	maxDeps := 4 // what the marker of an issue outside a project holds
+	if a.Project != "" || a.NewProject != nil {
+		maxDeps = intake.MaxIssues
 	}
-	offeredOutcomes := s.planOutcomes(ctx, p, a.OnBehalfOf, []string{repo})
 
-	issues := make([]intake.Issue, 0, len(a.Issues))
 	var floorReq strings.Builder
 	if strings.TrimSpace(a.Context) != "" {
 		floorReq.WriteString(strings.TrimSpace(a.Context))
@@ -499,10 +537,11 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 			}
 			return nil, err
 		}
-		deps, derr := validateDraftDependsOn(idx, raw.DependsOn)
+		deps, derr := validateDraftDependsOn(idx, raw.DependsOn, maxDeps)
 		if derr != nil {
 			return nil, s.planCheckRefused(ctx, surface, derr)
 		}
+		home := homes[plan.Home(plan.Issues[i])]
 		var storedOutcome string
 		if o := strings.TrimSpace(raw.Outcome); o != "" {
 			norm := intake.NormalizeOutcome(o)
@@ -510,7 +549,7 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 				return nil, toolError(fmt.Sprintf("invalid_arguments: issue %d outcome is change, plan-first, review or report", idx))
 			}
 			if norm != intake.OutcomeChange {
-				if len(offeredOutcomes) > 0 && !slices.Contains(offeredOutcomes, norm) {
+				if len(home.outcomes) > 0 && !slices.Contains(home.outcomes, norm) {
 					return nil, toolError(fmt.Sprintf("invalid_arguments: issue %d outcome %q is not offered on this repository", idx, norm))
 				}
 				storedOutcome = norm
@@ -518,23 +557,24 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 		}
 		var sug *intake.Suggestion
 		if wf := strings.TrimSpace(raw.Workflow); wf != "" {
-			if slices.Contains(class.Offered, wf) {
-				sug = &intake.Suggestion{Profile: wf, Roles: slices.Clone(class.Roles)}
+			if slices.Contains(home.class.Offered, wf) {
+				sug = &intake.Suggestion{Profile: wf, Roles: slices.Clone(home.class.Roles)}
 			}
 		}
-		issues = append(issues, intake.Issue{
+		plan.Issues[i] = intake.Issue{
 			Index:      idx,
+			Repository: plan.Issues[i].Repository,
 			Title:      checked.Title,
 			Body:       checked.Body,
-			Class:      className,
+			Class:      home.name,
 			Outcome:    storedOutcome,
-			Roles:      slices.Clone(class.Roles),
+			Roles:      slices.Clone(home.class.Roles),
 			DependsOn:  deps,
 			Suggestion: sug,
-		})
-		ceiling += class.CeilingUSD
-		if class.Source != "" && !slices.Contains(sources, class.Source) {
-			sources = append(sources, class.Source)
+		}
+		ceiling += home.class.CeilingUSD
+		if home.class.Source != "" && !slices.Contains(sources, home.class.Source) {
+			sources = append(sources, home.class.Source)
 		}
 		// Give ApplyFloor the slice's non-answer sections (title, intent, scope) so concrete file
 		// references count without making requirements trivially self-match.
@@ -550,16 +590,9 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 	if a.Ceiling > 0 && a.Ceiling < ceiling {
 		ceiling, budgetSource = a.Ceiling, ceilingSource
 	}
-	plan := intake.Plan{
-		APIVersion: intake.APIVersion,
-		Rev:        planRev,
-		Round:      1,
-		RoundsLeft: s.handoffMaxRounds() - 1,
-		Planner:    intake.Planner{Model: "draft", Surface: string(surface), At: now},
-		Repository: repo,
-		Issues:     issues,
-		Budget:     intake.Budget{CeilingUSD: ceiling, Source: budgetSource},
-	}
+	plan.APIVersion, plan.Rev, plan.Round, plan.RoundsLeft = intake.APIVersion, planRev, 1, s.handoffMaxRounds()-1
+	plan.Planner = intake.Planner{Model: "draft", Surface: string(surface), At: now}
+	plan.Budget = intake.Budget{CeilingUSD: ceiling, Source: budgetSource}
 	plan.Hash = intake.Hash(plan)
 	plan = intake.ApplyFloor(plan, floorReq.String())
 	if ref := intake.Check(plan, candidates, classes); ref != nil {
@@ -580,6 +613,76 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 	return s.handoffAnswer(ctx, p, ia.OnBehalfOf, id, *planPtr, false)
 }
 
+// compiledPlan is the skeleton of the plan a asks for: repo, the project it makes, and where each of its
+// issues is filed. Issues of several repositories are one project's, and a project's issues share its
+// owner.
+func (s *Server) compiledPlan(ctx context.Context, a handoffArgs, repo string) (intake.Plan, error) {
+	plan := intake.Plan{Repository: repo, Issues: make([]intake.Issue, len(a.Issues))}
+	if np := a.NewProject; np != nil {
+		d, err := s.checkDraftWith(ctx, np.Title, np.Body, sanitize.CheckProject)
+		if err != nil {
+			return intake.Plan{}, draftRefusal(err)
+		}
+		plan.NewProject = intake.NewProject{Title: d.Title, Body: d.Body}
+	}
+	for i, raw := range a.Issues {
+		plan.Issues[i].Index = i + 1
+		other := strings.ToLower(raw.Repository)
+		switch {
+		case other == "" || other == repo:
+			continue
+		case a.Project == "" && a.NewProject == nil:
+			return intake.Plan{}, toolError("invalid_arguments: issues in several repositories are one project's: pass project, or newProject {title, body}")
+		case !projectwire.SameOwner(repo, other):
+			owner, _, _ := strings.Cut(repo, "/")
+			return intake.Plan{}, toolError(fmt.Sprintf("invalid_arguments: issue %d: a project's issues share one GitHub owner, and %s is not %s's: hand its issues off on their own", i+1, other, owner))
+		}
+		plan.Issues[i].Repository = other
+	}
+	return plan, nil
+}
+
+// planCandidates is candidates, the repositories p may name for plan's own, with every other
+// repository plan files an issue in, held to the same rules: Maku serves it and p writes it on GitHub.
+// Its refusal names the first issue that breaks one.
+func (s *Server) planCandidates(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan, candidates []string) ([]string, *intake.Refusal) {
+	for _, is := range plan.Issues {
+		if is.Repository == "" || slices.Contains(candidates, is.Repository) {
+			continue
+		}
+		_, one, ref := s.draftRequester(ctx, p, intakeArgs{Repository: is.Repository, OnBehalfOf: onBehalfOf, Draft: true})
+		if ref == nil {
+			candidates = append(candidates, one...)
+			continue
+		}
+		switch ref.Reason {
+		case intake.ReasonRepositoryNotAllowed:
+			ref = draftSliceRefusal(is.Index, len(plan.Issues), ref.Reason, "Maku does not work on "+is.Repository)
+		case intake.ReasonNoWrite:
+			ref = draftSliceRefusal(is.Index, len(plan.Issues), ref.Reason, "you cannot write to "+is.Repository)
+		}
+		return nil, ref
+	}
+	return candidates, nil
+}
+
+// classesOf is the class table of every repository plan files in, as one (intake.WithClasses).
+func (s *Server) classesOf(ctx context.Context, p authn.Principal, onBehalfOf string, plan intake.Plan) map[string]intake.Class {
+	classes := s.planClasses(ctx, p, onBehalfOf, plan.Repository)
+	for _, r := range plan.Repositories()[1:] {
+		classes = intake.WithClasses(classes, r, s.planClasses(ctx, p, onBehalfOf, r))
+	}
+	return classes
+}
+
+// draftHome is what a compiled issue takes from the repository it is filed in: its default class, and
+// the outcomes it offers.
+type draftHome struct {
+	name     string
+	class    intake.Class
+	outcomes []string
+}
+
 func (s *Server) continueDraftHandoff(ctx context.Context, p authn.Principal, row store.Handoff, storedArgs intakeArgs, base intake.Plan, cleanAnswer string, surface intake.Surface, now time.Time) (any, error) {
 	if len(base.Gaps) == 0 {
 		return s.handoffAnswer(ctx, p, storedArgs.OnBehalfOf, row.ID, base, false)
@@ -598,8 +701,10 @@ func (s *Server) continueDraftHandoff(ctx context.Context, p authn.Principal, ro
 	if ref != nil {
 		return nil, s.planCheckRefused(ctx, surface, ref)
 	}
-	classes := s.planClasses(ctx, p, storedArgs.OnBehalfOf, revised.Repository)
-	if ref := intake.Check(revised, candidates, classes); ref != nil {
+	if candidates, ref = s.planCandidates(ctx, p, storedArgs.OnBehalfOf, revised, candidates); ref != nil {
+		return nil, s.planCheckRefused(ctx, surface, ref)
+	}
+	if ref := intake.Check(revised, candidates, s.classesOf(ctx, p, storedArgs.OnBehalfOf, revised)); ref != nil {
 		return nil, s.planCheckRefused(ctx, surface, ref)
 	}
 	if err := s.checkPlanDrafts(ctx, revised); err != nil {
@@ -719,7 +824,7 @@ func draftSliceRefusal(index, total int, reason, msg string) *intake.Refusal {
 	return &intake.Refusal{Reason: reason, Sentence: reason + ": " + clean}
 }
 
-func validateDraftDependsOn(index int, raw []int) ([]int, *intake.Refusal) {
+func validateDraftDependsOn(index int, raw []int, most int) ([]int, *intake.Refusal) {
 	if len(raw) == 0 {
 		return nil, nil
 	}
@@ -735,10 +840,10 @@ func validateDraftDependsOn(index int, raw []int) ([]int, *intake.Refusal) {
 			out = append(out, dep)
 		}
 	}
-	if len(out) > 4 {
+	if len(out) > most {
 		return nil, &intake.Refusal{
 			Reason:   intake.ReasonInvalidDraft,
-			Sentence: fmt.Sprintf("invalid_draft: issue %d: dependsOn holds at most 4 entries", index),
+			Sentence: fmt.Sprintf("invalid_draft: issue %d: dependsOn holds at most %d entries", index, most),
 		}
 	}
 	return out, nil
@@ -1226,7 +1331,10 @@ func (s *Server) validateStoredPlanFor(ctx context.Context, p authn.Principal, o
 	if ref != nil {
 		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
 	}
-	classes := s.planClasses(ctx, p, onBehalfOf, plan.Repository)
+	if candidates, ref = s.planCandidates(ctx, p, onBehalfOf, plan, candidates); ref != nil {
+		return intake.Plan{}, s.planCheckRefused(ctx, surface, ref)
+	}
+	classes := s.classesOf(ctx, p, onBehalfOf, plan)
 	if profileRev {
 		plan = intake.MaterialRoles(plan, classes)
 	}
@@ -1416,7 +1524,11 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 
 	canStart, why := false, startSponsored
 	if !p.Sponsored {
-		canStart, why = s.canStart(ctx, p, plan.Repository)
+		for _, r := range plan.Repositories() {
+			if canStart, why = s.canStart(ctx, p, r); !canStart {
+				break
+			}
+		}
 	}
 	checked := planChecked{
 		Plan:        plan,
@@ -1451,10 +1563,11 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 				idx = i + 1
 			}
 			draft.Issues = append(draft.Issues, handoffIssue{
-				Index:     idx,
-				Title:     is.Title,
-				Body:      is.Body,
-				DependsOn: slices.Clone(is.DependsOn),
+				Index:      idx,
+				Repository: is.Repository,
+				Title:      is.Title,
+				Body:       is.Body,
+				DependsOn:  slices.Clone(is.DependsOn),
 			})
 		}
 	}
--- a/internal/humanapi/handoffproject.go
+++ b/internal/humanapi/handoffproject.go
@@ -45,6 +45,7 @@ const (
 	errProjectClosed      = toolError("project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project")
 	errProjectOtherOwner  = toolError("project_other_owner: a project's issues share its umbrella's GitHub owner; hand off without project, or name a project of that owner")
 	errProjectUnavailable = toolError("project_unavailable: projects cannot be read or linked right now; try again, or hand off without project")
+	errProjectsOff        = toolError("projects_off: Maku makes no project here: projects are off, or a plan files one issue only")
 )
 
 // errProjectReadOnly refuses a caller who sees the project and may not add to it: adding changes
@@ -100,6 +101,25 @@ func (s *Server) handoffProjectID(ctx context.Context, p authn.Principal, spelle
 	return "", errProjectUnknown
 }
 
+// makesProjects is whether a handoff of p may make a project: the factory mirrors umbrella issues
+// (projects.label), the broker reads what it mirrors, and a plan is filed whole.
+func (s *Server) makesProjects(ctx context.Context, p authn.Principal) error {
+	switch {
+	case p.Sponsored, s.Projects == nil, s.FactoryInstall == nil, !s.wholePlans():
+		return errProjectsOff
+	case s.ProjectLinks == nil, p.AccessToken == "":
+		return errProjectUnavailable
+	}
+	info, ok := s.factoryInstallInfo(ctx, p.AccessToken)
+	switch {
+	case !ok:
+		return errProjectUnavailable
+	case info.ProjectsLabel == "":
+		return errProjectsOff
+	}
+	return nil
+}
+
 // handoffProjectFor is project id as a handoff of p may file into it, nil for no id. It must be
 // an open project p may see and whose umbrella repository p writes on GitHub (writesRepository:
 // no admin shortcut, so an admin without that write is refused as anyone is), in the GitHub
--- a/internal/humanapi/intake.go
+++ b/internal/humanapi/intake.go
@@ -18,6 +18,7 @@ import (
 	"unicode/utf8"
 
 	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/factory/sanitize"
 	"github.com/Smana/maku/internal/intake"
 	"github.com/Smana/maku/internal/mcpwire"
 	"github.com/Smana/maku/internal/repoaccess"
@@ -608,9 +609,15 @@ func alternativeRepos(p intake.Plan) []string {
 	return out
 }
 
-// checkPlanDrafts applies the same issue template and redactor to every issue, on both the final
-// plan_check door and a verified revision before it is shown or sent back to the model.
+// checkPlanDrafts applies the same issue template and redactor to every issue, and its own rules to the
+// project the plan makes, on both the final plan_check door and a verified revision before it is shown
+// or sent back to the model.
 func (s *Server) checkPlanDrafts(ctx context.Context, plan intake.Plan) error {
+	if np := plan.NewProject; np != (intake.NewProject{}) {
+		if _, err := s.checkDraftWith(ctx, np.Title, np.Body, sanitize.CheckProject); err != nil {
+			return draftRefusal(err)
+		}
+	}
 	for _, is := range plan.Issues {
 		if _, err := s.checkDraft(ctx, is.Title, is.Body); err != nil {
 			return draftRefusal(err)
--- a/internal/humanapi/mcp.go
+++ b/internal/humanapi/mcp.go
@@ -29,8 +29,8 @@ import (
 // maku's standing: they read, queue, fork and draft; none labels, approves, steers or stops.
 // It keeps no session: each request stands alone, so either replica answers any of them.
 
-// mcpBody bounds a request: a 16 KiB text escaped as <… is 96 KiB of JSON, as on :8090.
-const mcpBody = 128 << 10
+// mcpBody bounds a request: a handoff of 20 issues of 14 KiB is 280 KiB, and more as JSON.
+const mcpBody = 512 << 10
 
 // mcpProtocols are the initialize-based MCP revisions /mcp serves, oldest first.
 var mcpProtocols = []string{"2025-06-18", mcpTasks}
--- a/internal/humanapi/pins.go
+++ b/internal/humanapi/pins.go
@@ -13,8 +13,8 @@ import (
 	"github.com/Smana/maku/internal/metrics"
 )
 
-// checkPins is intake's early check of every pinned profile in plan (P6), against the plan
-// repository's catalogue as the caller reads it: its maintainer flag is the caller's (P5). A plan
+// checkPins is intake's early check of every pinned profile in plan (P6), against the catalogue of the
+// issue's repository as the caller reads it: its maintainer flag is the caller's (P5). A plan
 // that pins nothing reads no catalogue; one that pins while the catalogue cannot be read is refused
 // `catalogue_unavailable`, since nothing could say the pin holds. The plan's repository is public by
 // the planner's own route, so a tests-first pin is checked as on public data; triage checks it again
@@ -25,7 +25,7 @@ func (s *Server) checkPins(ctx context.Context, p authn.Principal, onBehalfOf st
 		if is.Profile == "" {
 			continue
 		}
-		c, err := s.Catalogue.Get(ctx, p, plan.Repository, onBehalfOf)
+		c, err := s.Catalogue.Get(ctx, p, plan.Home(is), onBehalfOf)
 		if err != nil {
 			refused = &intake.ProfileRefusal{Code: intake.CatalogueUnavailable}
 			break
--- a/internal/humanapi/refusals.go
+++ b/internal/humanapi/refusals.go
@@ -113,8 +113,9 @@ var refusalCatalogue = map[string]refusalEntry{
 			"Maku cannot work on that repository.",
 			"It is not in the allowed repository list for this deployment.",
 		},
-		Next:  "ask whoever runs Maku to add the repository.",
-		Agent: agentStop,
+		Next:   "ask whoever runs Maku to add the repository.",
+		Agent:  agentStop,
+		Detail: true, // names an issue's repository, which the caller typed
 	},
 	"invalid_arguments": {
 		Lines: []string{
@@ -224,8 +225,9 @@ var refusalCatalogue = map[string]refusalEntry{
 		Lines: []string{
 			"You cannot write to that repository on GitHub.",
 		},
-		Next:  "ask for write access, or ask someone who has it to start the task.",
-		Agent: agentStop,
+		Next:   "ask for write access, or ask someone who has it to start the task.",
+		Agent:  agentStop,
+		Detail: true, // names an issue's repository, which the caller typed
 	},
 	"not_maintainer": {
 		Lines: []string{
@@ -278,6 +280,14 @@ var refusalCatalogue = map[string]refusalEntry{
 		Next:  "try again in a moment, or hand the work off without a project.",
 		Agent: agentRetry,
 	},
+	"projects_off": {
+		Lines: []string{
+			"Maku does not make projects on this deployment.",
+			"Nothing was filed.",
+		},
+		Next:  "ask whoever runs Maku to turn projects on (setting: `projects.label`).",
+		Agent: "Show this block. If the developer agrees, hand off each repository's issues on their own, without newProject.",
+	},
 	"project_read_only": {
 		Lines: []string{
 			"You can see this project but cannot add to it.",
--- a/internal/humanapi/runcreate.go
+++ b/internal/humanapi/runcreate.go
@@ -85,6 +85,10 @@ type runCreateArgs struct {
 // one").
 const slackFiles = 1
 
+// chatIssues is the most issues of a plan filed from a chat: a chat makes the tasks of one repository,
+// one after the other, and their order is a marker. A project starts from Maku's page.
+const chatIssues = 5
+
 // checkPlan holds a run_create call to the plan it was confirmed from, and the plan itself to the
 // broker that made it (CD19, CD27): the hash is recomputed over the plan the call carries, the four
 // fields the App still sends are checked against the plan's own, and the plan is re-validated through
@@ -116,6 +120,10 @@ func (s *Server) checkPlan(ctx context.Context, a runCreateArgs, p authn.Princip
 	if intake.Hash(plan) != a.PlanHash {
 		return intake.ReasonRefusal(intake.ReasonPlanChanged)
 	}
+	if len(plan.Repositories()) > 1 || plan.NewProject != (intake.NewProject{}) || len(plan.Issues) > chatIssues {
+		return argRefusal("a plan over several repositories, one that makes a project, or one of more than " +
+			strconv.Itoa(chatIssues) + " issues is started from Maku's page")
+	}
 	if !s.wholePlans() && len(plan.Issues) != slackFiles {
 		return argRefusal("Slack files exactly one issue: the plan carries " + strconv.Itoa(len(plan.Issues)))
 	}
````

- [ ] **Step 5: Teach it to the coding agent**

````diff
--- a/internal/humanapi/mcpprompts.go
+++ b/internal/humanapi/mcpprompts.go
@@ -63,7 +63,9 @@ func handoffText(what string) string {
 		", word for word, as `text`. Never reword or shorten them. " +
 		"Read no file first. Also pass `repository` (`owner/name`): the one the developer named, else the one `git remote get-url origin` prints. Never write the plan yourself. " +
 		"An existing spec or design, or a multi-file feature: read the spec or the relevant files, settle blocking gaps one question at a time, " +
-		"compile 1 to 5 CI-green PR slices in the Default Spec format, and call `" + mcpwire.Handoff + "` with `issues`. " +
+		"compile 1 to 20 CI-green PR slices in the Default Spec format, and call `" + mcpwire.Handoff + "` with `issues`. " +
+		"In several repositories of one GitHub owner: one handoff. Give each issue its `repository`, and pass `project`, " +
+		"or `newProject` (`title`, `body`) to make one in the handoff's own `repository`. " +
 		promptVoice + " " +
 		"It returns a question: ask the developer that one question with its recommendation, and show nothing else of the draft. " +
 		"If your client has a tool for asking the developer a multiple-choice question, use it with two options, the recommendation and \"Accept the rest\"; " +
--- a/internal/maku/skill/maku-handoff/SKILL.md
+++ b/internal/maku/skill/maku-handoff/SKILL.md
@@ -1,7 +1,7 @@
 ---
 name: maku-handoff
 description: >-
-  Hand a piece of work to Maku and follow it. Use whenever the user says "hand this to Maku", "let Maku do it", "file this for Maku", "what is Maku doing on #N", "how is my task going", or "anything waiting on me in Maku?", in any language. For a small side task, call handoff at once with no design detour; for an existing spec or a multi-file feature, compile 1 to 5 Default Spec PR slices and submit them through handoff.
+  Hand a piece of work to Maku and follow it. Use whenever the user says "hand this to Maku", "let Maku do it", "file this for Maku", "what is Maku doing on #N", "how is my task going", or "anything waiting on me in Maku?", in any language. For a small side task, call handoff at once with no design detour; for an existing spec or a multi-file feature, compile 1 to 20 Default Spec PR slices and submit them through handoff.
 compatibility: Requires the maku MCP server (the broker itself, or maku mcp). No maku binary is needed.
 allowed-tools: Bash(maku doctor:*)
 metadata:
@@ -58,7 +58,7 @@ Every Maku tool answers with a block written for the developer.
    Never write the plan yourself.
    **An existing spec or design** (a file, a folder, or a design in this conversation) **or a
    multi-file feature:** read the spec or the relevant files, settle blocking gaps one question at
-   a time, compile 1 to 5 CI-green PR slices in
+   a time, compile 1 to 20 CI-green PR slices in
    [the Default Spec format](references/issue-template.md) (one PR by default; commit steps in
    `## Checklist`; 14 KiB at most; keep git clean unless asked to save a file), and call `handoff`
    with `issues` (and `repository` only when it is outside this workspace).
@@ -80,7 +80,8 @@ Every Maku tool answers with a block written for the developer.
 Never apply a label, and never file anything without the developer answering the form.
 
 **Into a project:** only when the developer names a maku project, pass `project` (id, `owner/name#N` or umbrella URL) on the first `handoff` call.
-`start` links each filed issue under it. On `project_link_failed` the issue is filed: show the line.
+**In several repositories** of one GitHub owner: one handoff. Give each issue its `repository`, and pass `project`, or `newProject` (`title`, `body`) to make one in the handoff's own `repository`.
+`start` links each filed issue under the project. On `project_link_failed` the issue is filed: show the line.
 
 ## Follow it
 
--- a/internal/maku/skill/maku-handoff/references/issue-template.md
+++ b/internal/maku/skill/maku-handoff/references/issue-template.md
@@ -30,8 +30,8 @@ A2 [g2]: assumed <answer>, because <why>
 ```
 
 **Granularity:** One Maku Task equals one independently CI-green PR targeting `main`. Default to
-one issue (keeping commit-sized steps in `## Checklist`); only split into 2 to 5 `dependsOn`-linked
-issues when each slice compiles, passes CI, and merges on its own.
+one issue (keeping commit-sized steps in `## Checklist`); only split into 2 to 20 `dependsOn`-linked
+issues when each slice compiles, passes CI, and merges on its own. An issue changes one repository.
 
 `## Decisions` is optional when there were no clarification gaps. Record IDs ascend and stay unique
 within the issue; split issues repeat only the records they need, so numeric gaps are allowed. Never
````

- [ ] **Step 6: Say it in the pages**

````diff
--- a/website/content/docs/concepts/security.md
+++ b/website/content/docs/concepts/security.md
@@ -135,7 +135,7 @@ The humans' MCP server (`POST /mcp`, via `maku mcp` or direct connection) is bou
 
 - **Callers:** `maku` CLI or direct OAuth tokens (`mcp_needs_maku` otherwise), plus sponsored principals scoped to their repositories and caps.
 - **No decisions:** no tool approves, steers a live run, or moves the driver token (`steer` returns a one-time web link).
-- **Limits:** 128 KiB JSON-RPC messages, 10 req/s (burst 20) per principal; refusals return a [BlockResult]({{< relref "/docs/concepts/glossary.md#blockresult" >}}).
+- **Limits:** 512 KiB JSON-RPC messages, 10 req/s (burst 20) per principal; refusals return a [BlockResult]({{< relref "/docs/concepts/glossary.md#blockresult" >}}).
 - **Observed:** one span and count per call (`maku_mcp_*`), tool and outcome only, never arguments.
 
 ## The opt-in browser
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1064,7 +1064,7 @@ and a person presses **Send** in **Guide agent** to send it (`DELETE …/steer-d
 
 It keeps no session: each `POST` holds one JSON-RPC message and gets its answer as JSON, so either
 replica answers any request. No `GET` stream and no `DELETE` (`405`), no batch, a body of at most
-128 KiB (`413`). A notification is `202`. Each person makes 10 requests a second, burst 20, per
+512 KiB (`413`). A notification is `202`. Each person makes 10 requests a second, burst 20, per
 replica; past it, `tools/call` answers with a `refused` block (`code: "rate_limited"`, `isError: true`) while non-tool methods return `-32603 rate_limited`. `tools/list` comes in one fixed order on every request:
 `start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `handoff`, `project`, then the other tools as listed below.
 
@@ -1093,7 +1093,7 @@ disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve
 
 | Tool | Standing | Arguments | Result |
 |---|---|---|---|
-| `handoff` | any member; a sponsored principal | `text` to begin with the broker planner (with `repository?`, `candidates?`, `context?`, `evidence?`), `issues` (1 to 5 locally compiled Default Spec slices, with `repository?`, `context?`) for deterministic $0-LLM validation, or `id` with `answer` or `acceptRest: true` to continue; `project?` on the first call, to [file into a project](#filing-into-a-project); a sponsored principal's `on_behalf_of` and `ceiling` | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as the text (to show as it is), the one question to ask with its recommendation, `ready` once no gap is left, the workflow the plan names and its budget in USD. The broker stores the plan under `id` for 24 hours, bound to the caller, and files nothing ([the planner](#the-planner-on-mcp)). With LLM planning off, `{text}` is refused `planning_unavailable` (a sponsored principal reads `Planning is not available here; file on GitHub.`) while `{issues}` still validates whenever the handoff store and catalogue are wired |
+| `handoff` | any member; a sponsored principal | `text` to begin with the broker planner (with `repository?`, `candidates?`, `context?`, `evidence?`), `issues` (1 to 20 locally compiled Default Spec slices, with `repository?`, `context?`, `newProject?`) for deterministic $0-LLM validation, or `id` with `answer` or `acceptRest: true` to continue; `project?` on the first call, to [file into a project](#filing-into-a-project); a sponsored principal's `on_behalf_of` and `ceiling` | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as the text (to show as it is), the one question to ask with its recommendation, `ready` once no gap is left, the workflow the plan names and its budget in USD. The broker stores the plan under `id` for 24 hours, bound to the caller, and files nothing ([the planner](#the-planner-on-mcp)). With LLM planning off, `{text}` is refused `planning_unavailable` (a sponsored principal reads `Planning is not available here; file on GitHub.`) while `{issues}` still validates whenever the handoff store and catalogue are wired |
 | `inbox` | any member; a sponsored principal, the rooms it watches | `since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?`, `project?` (a project, [named in one of three ways](#filing-into-a-project)), `scope?` (`"mine"` default or `"team"`) | The caller's needs across the rooms they may read (including unread Team `@mentions`), as `needs/v1`, as the text and as `structuredContent`: [`GET /api/needs`](#get-apineeds)'s `{apiVersion, scope?, items, teamItems?, cursor, access, unread?}`, item for item and in the same order. With `scope: "team"`, appends open actionable teammate needs under **Team needs you can unblock**. It decides nothing: each item's `action` is a link — a merge on GitHub, an approval on the room page. When `human.needs.enabled` is off, or nothing waits, the text is instead the table of the caller's own tasks (the rows of `GET /api/rooms` for issues they filed or labelled and pull requests they authored or review) and `items` is empty |
 | `task` | a reader of the room; a sponsored principal, its own task's room | `task` (the 8-character room id), `since?` (`seq:N`, the `cursor` of the last call, or an RFC 3339 instant) | Where one task stands, as the text (Markdown) and as `structuredContent`, `task/v1`: `{apiVersion, room, url?, since?, text, cursor, author?, teamComments?, status, runs?, needsYou?, question?, items?, more?, canStart, canStartWhy?, untrusted: true}`. It is the room's [summary](#get-apiroomsidsummary) card (state, `By @login`, budget, the merge gate's decision once the pull request has been evaluated), what needs you, the scoper's `question` (`{text, recommended}`) when one is open, up to 3 newest read-only `team_comment` entries in `teamComments` (each clipped to 200 UTF-8 runes, inert-escaped, `via`-tagged, always under `untrusted: true`; omitted on restricted stubs), and the milestones since `since` (without one, the last 24 hours; at most 2,000 events scanned, `more > 0` says there is more to read). Pass `cursor` back as `since`: a cursor past the room's last event is clamped to it. `canStart` is true when `human.mcp.start` offers start for the task's repository (with a planner, one it serves: the factory catalog's repositories, narrowed by `human.intake.plan.repositories` when set) and the caller writes to it on GitHub; else `canStartWhy` is `repository_not_offered`, `access_unwired` (no `human.access` check wired), `sponsored` (a sponsored caller), `not_linked`, `no_write` (read only, or the GitHub App cannot see the repository) or `unverified` (the check or the catalog read failed). The broker logs a refused start once per caller and repository. A fork's copied events are not its own milestones. No MCP tool writes `team_comment` |
 | `project` | any human member (sponsored principals receive `project_unknown`) | `project?` (8-character id, `owner/name#N` or umbrella issue URL; omit to list projects), `closed?` (boolean, include closed projects when listing) | Read-only project view. Without `project`, renders open visible projects and returns `{projects, access, untrusted: true}`. With `project`, resolves the selector and renders the project as its page does (progress, cost when `restricted == 0`, what needs the caller, the steps with why each issue stands where it does, and restricted/unserved/truncated counts) alongside `project/v1` fields without `groups` (`{...View, access, untrusted: true}`). Missing, unreadable or switched-off projects all answer `project_unknown` |
@@ -1106,7 +1106,7 @@ disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve
 
 The view tools (`inbox`, `task`) return their text as `content` and their JSON as `structuredContent`, with an `outputSchema`; the JSON is not repeated in the text. `run_create`'s and `room_tail`'s task results stay JSON text, as `tasks/result` returns them.
 
-`prompts/list` and `prompts/get` serve three prompts, canned messages the client offers as slash commands: `handoff` (`what`), `task` (`task`) and `inbox`. A sponsored principal's list is empty. `handoff` tells the model to pass a short, concrete request word for word as `text` to `handoff` with zero local file reads, or — for an existing spec/design or cold multi-file feature — read the spec/repo, resolve blocking gaps, compile 1 to 5 Default Spec PR slices, and submit them via `handoff({issues})`; then show the plan as it is, ask only the one question with its recommendation (offering "accept the rest" at every question), answer with `{id, answer}` or `{id, acceptRest: true}`, and call `start` when `ready` is true. The same short contract is in `initialize`'s server instructions, so a client that declares no prompts capability follows the identical loop. `task` is one call for where a task stands, or, with none named, `inbox` and then `task` for the first task that needs the developer, so a session starts from the task's text rather than from a search of the log and never claims a task exists before a tool shows it. `inbox` is one `inbox` call: when nothing needs the developer it says so in one line.
+`prompts/list` and `prompts/get` serve three prompts, canned messages the client offers as slash commands: `handoff` (`what`), `task` (`task`) and `inbox`. A sponsored principal's list is empty. `handoff` tells the model to pass a short, concrete request word for word as `text` to `handoff` with zero local file reads, or — for an existing spec/design or cold multi-file feature — read the spec/repo, resolve blocking gaps, compile 1 to 20 Default Spec PR slices, in one repository or several, and submit them via `handoff({issues})`; then show the plan as it is, ask only the one question with its recommendation (offering "accept the rest" at every question), answer with `{id, answer}` or `{id, acceptRest: true}`, and call `start` when `ready` is true. The same short contract is in `initialize`'s server instructions, so a client that declares no prompts capability follows the identical loop. `task` is one call for where a task stands, or, with none named, `inbox` and then `task` for the first task that needs the developer, so a session starts from the task's text rather than from a search of the log and never claims a task exists before a tool shows it. `inbox` is one `inbox` call: when nothing needs the developer it says so in one line.
 
 No tool approves, steers or stops, and none labels or starts factory work by itself: only the developer's answer to `start`'s form, which the broker offers where `handoff`'s re-validation says `canStart`, starts work; `answer` and `cancel` similarly require the developer's confirmation. The tools that write act through
 the CLI's client (`human.roomctlClientIDFile`): the [actions](#actions)' rules, limits and rejections apply. Arguments are
@@ -1137,9 +1137,9 @@ its adapter reads by code.
 | `planner_unavailable` | The planner is down or did not answer in time |
 | `plan_changed`, `plan_invalid` *(detail)*, `secret_in_request` | The plan was superseded; a plan or draft breaks the contract; a draft holds what looks like a secret |
 | `daily_limit`, `too_large` | The caller's plans for the day are used; a request or plan over a bound |
-| `repository_mismatch` *(detail)*, `repository_elsewhere` *(detail)*, `not_watching` *(detail)*, `repository_not_allowed` | The plan files elsewhere than the session's repository; the request names a repository outside its candidates; one Maku does not serve; one outside the allowlist |
-| `github_not_linked`, `no_write`, `not_maintainer`, `start_not_offered`, `access_off`, `access_unverified` | Start's and the planner's GitHub checks |
-| `project_unknown`, `project_closed`, `project_other_owner`, `project_unavailable`, `project_read_only` *(detail)* | [Filing into a project](#filing-into-a-project) refused |
+| `repository_mismatch` *(detail)*, `repository_elsewhere` *(detail)*, `not_watching` *(detail)*, `repository_not_allowed` *(detail)* | The plan files elsewhere than the session's repository; the request names a repository outside its candidates; one Maku does not serve; one outside the allowlist |
+| `github_not_linked`, `no_write` *(detail)*, `not_maintainer`, `start_not_offered`, `access_off`, `access_unverified` | Start's and the planner's GitHub checks |
+| `project_unknown`, `project_closed`, `project_other_owner`, `project_unavailable`, `projects_off`, `project_read_only` *(detail)* | [Filing into a project](#filing-into-a-project) refused |
 | `task_ended`, `issue_changed`, `no_run`, `note_gone`, `act_off` | An act's `sealed`; `stale_epoch`, `conflict`, `already_decided` or `approval_expired`; `no_running_run`; `not_queued`; `act_not_enabled` |
 | `rate_limited`, `unavailable` | Over the rate limit, or an act's `room_busy` or `steer_cap`; any failure that is not a refusal (a room read, the log, the factory) |
 | `refused` *(detail)* | A refusal no entry above names |
@@ -1210,15 +1210,15 @@ visibility can be read, so the guard would refuse every plan) or without an `Act
 | Part | Holds |
 |---|---|
 | Begin (`text`) | `text` (one sentence about what is wrong, required, at most 16 KiB); `repository?` and `candidates?` (owner/name, at most 20 candidates); `context?` (at most 4 KiB) and `evidence?` (at most 5 items of at most 280 characters, counted against the same 4 KiB); `on_behalf_of?` (`slack:<team>/<user>`) and `ceiling?` (USD, 0 or absent means the class's), both a sponsored principal's alone |
-| Begin (`issues`) | Mutually exclusive with `text`, `id`, `answer`, `acceptRest`, `candidates`, and `evidence`. `issues`: 1 to 5 locally compiled Default Spec slices (`{title, body, dependsOn?, outcome?, workflow?}`, each combined `# title\n\nbody` ≤ 14 KiB, acyclic 1-based `dependsOn` of at most 4 earlier indices), plus optional `repository?` and `context?` (at most 4 KiB). Validated deterministically (`CheckDraft`, `ApplyFloor`, redaction, live workflow catalogue) with zero broker LLM calls, zero `dailyPlans` spend, and full private-repository support. `POST /api/handoffs` accepts the same `issues` payload |
+| Begin (`issues`) | Mutually exclusive with `text`, `id`, `answer`, `acceptRest`, `candidates`, and `evidence`. `issues`: 1 to 20 locally compiled Default Spec slices (`{title, body, repository?, dependsOn?, outcome?, workflow?}`, each combined `# title\n\nbody` ≤ 14 KiB, acyclic 1-based `dependsOn` of at most 4 earlier indices, or of any number of them in a project), plus optional `repository?`, `context?` (at most 4 KiB) and `newProject?` ([a handoff over several repositories](#several-repositories)). Validated deterministically (`CheckDraft`, `ApplyFloor`, redaction, live workflow catalogue) with zero broker LLM calls, zero `dailyPlans` spend, and full private-repository support. `POST /api/handoffs` accepts the same `issues` payload |
 | Continue | `id` with either `answer` (at most 16 KiB, no clarification marker) or `acceptRest: true`; nothing else but a sponsored principal's `on_behalf_of` (which must match the one that began it) and `ceiling?`. An expired, unknown or another caller's id is `handoff_expired: start a new handoff` |
 | Result | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as text to show as it is, the first ranked gap as `question` (`{text, recommended}`), `ready` once no gap is left, the workflow it names and its budget in USD. The merge and the policy are not named: none exists before a pull request does. A template rather than the planner wrote the text when it says so (`human.intake.plan.fallback: composer`) |
 | Re-validation | `start` (through `maku mcp`), `POST /api/handoffs/{id}/check`, and `run_create` have the broker re-validate the stored plan with the hash recomputed, and read `canStart`, the caller's `maintainer` flag, `wholePlans` (default `true`; set `human.intake.wholePlans: false` to restrict filing to issue #1), and the workflows the repository's catalogue offers. It files nothing, calls no model, spends no daily plan and writes no record. A `plan/v1` is answered `{status: "replanned", plan, hash, canStart: false}` with the same issues as `plan/v2` (see below). `POST /api/handoffs/{id}/start` files all slices in dependency order when `wholePlans` is true and populates `issues[]` alongside top-level issue #1 fields |
 
 `plan/v2` is `{apiVersion: "plan/v2", rev, round, roundsLeft, planner: {model, surface, at}, repository,
-repositoryEvidence, alternatives, issues, budget: {ceilingUSD, source}, gaps, question, hash}`; each issue
-is `{index, title, body, class, profile, roles, dependsOn, suggestion?}`, numbered 1..n in order, one to
-five per plan, with `sanitize`'s Default Spec draft bounds (`## What is wrong` or `## Goal`, `## What it should be` or `## Requirements`, optional `## Scope` and `## Checklist`, `## Acceptance check`, optional `## Decisions`; combined `# title\n\nbody` ≤ 14 KiB). `profile` is material: `""` is the factory's choice, and
+repositoryEvidence, alternatives, newProject?, issues, budget: {ceilingUSD, source}, gaps, question, hash}`; each issue
+is `{index, repository?, title, body, class, profile, roles, dependsOn, suggestion?}`, numbered 1..n in order, one to
+twenty per plan (at most five from the planner), with `sanitize`'s Default Spec draft bounds (`## What is wrong` or `## Goal`, `## What it should be` or `## Requirements`, optional `## Scope` and `## Checklist`, `## Acceptance check`, optional `## Decisions`; combined `# title\n\nbody` ≤ 14 KiB). `profile` is material: `""` is the factory's choice, and
 a pin is refused until pins ship. `suggestion` is display: `{profile, roles, merge: {outcome,
 approveToMerge}, why}`, where `profile` is one the class offers (or `""`), `roles` are its template's,
 `merge.outcome` is `auto`, `shadow`, `approval` or `maintainer` (computed by the broker from the class's
@@ -1237,7 +1237,7 @@ and the Slack App redraws the proposal with it. A class the repository no longer
 `invalid_class`. Each ranked gap is `{id, section, text, recommended: {answer, why}}`;
 `question` is only its first gap for Slack, room views and older clients. `repositoryEvidence` (at most
 5 items of at most 280 characters), `alternatives`, `planner`, `gaps`, `question`, `round` and
-`roundsLeft` are display and untrusted; the hashed set is `{apiVersion, repository, budget, issues}`
+`roundsLeft` are display and untrusted; the hashed set is `{apiVersion, repository, budget, issues, newProject}`
 (CD27), so `hash` — computed by the broker, never by a caller — is what a plan *is*.
 
 **A continuation applies to the stored plan.** The caller sends `id` with an `answer` or `acceptRest: true`,
@@ -1367,6 +1367,7 @@ handoff's result, `POST /api/handoffs/{id}/check` and `handoff_check` carry
 | `project_closed` | `409` | the umbrella issue is closed; reopen it on GitHub, or hand off without `project` |
 | `project_read_only` | `403` | the caller sees the project and cannot add to it: `you need write access to <umbrella repository>` |
 | `project_other_owner` | `400` | the plan's repository has another GitHub owner than the umbrella's |
+| `projects_off` | `400` | `newProject`, where the factory has no `projects.label`, `human.projects.enabled` is off, or `human.intake.wholePlans` is `false` |
 | `project_unavailable` | `503` | projects cannot be read or linked right now, or the caller carries no token of their own to pass to the factory (`human.mode: local`) |
 | `invalid_arguments` | `400` | `project` is none of the three spellings |
 
@@ -1393,6 +1394,18 @@ The broker asks the factory for each link with the caller's own token. The facto
 project again, and links only for a caller who can write the umbrella's repository and the
 issue's.
 
+#### A handoff over several repositories {#several-repositories}
+
+Each of `issues` may name its `repository`; without one it is filed in the handoff's own. Issues of
+several repositories go into one project: `project`, or `newProject: {title, body}` for a project that
+does not exist yet, whose umbrella issue is filed in the handoff's own repository. `title` is one line of
+at most 256 characters, and the two together are at most 14 KiB. The repositories share one GitHub owner,
+Maku serves each of them, and the caller has write access to each. A refusal names the issue it is about,
+such as `no_write: issue 3: you cannot write to acme/web`.
+
+The plan keeps `issues[].repository`, absent on an issue of its own repository, and `newProject: {title,
+body}`. Each issue takes its class, its roles and its ceiling from its own repository's catalogue.
+
 ### A plan is filed once {#filed-once}
 
 The broker keeps which issues of a handoff are filed, for as long as the handoff itself.
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -247,7 +247,7 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 
 | Tool | Where | Input | What it does |
 |---|---|---|---|
-| `handoff` | broker | `{text, repository?, candidates?, context?, evidence?}` to plan with the broker LLM, `{issues, repository?, context?}` to validate 1–5 locally compiled Default Spec slices deterministically ($0 broker LLM), or `{id, answer}` / `{id, acceptRest: true}` to continue | Plans or validates the work, holds the plan on the broker for 24 hours bound to you, and returns the plan text as it is plus at most one question with its recommendation and why ([below](#the-plan)). With LLM planning off, `{text}` returns `Planning is not available here; file on GitHub.` (`{issues}` still works whenever the handoff store and catalogue are wired) |
+| `handoff` | broker | `{text, repository?, candidates?, context?, evidence?}` to plan with the broker LLM, `{issues, repository?, context?, project?, newProject?}` to validate 1–20 locally compiled Default Spec slices deterministically ($0 broker LLM), or `{id, answer}` / `{id, acceptRest: true}` to continue | Plans or validates the work, holds the plan on the broker for 24 hours bound to you, and returns the plan text as it is plus at most one question with its recommendation and why ([below](#the-plan)). With LLM planning off, `{text}` returns `Planning is not available here; file on GitHub.` (`{issues}` still works whenever the handoff store and catalogue are wired) |
 | `start` | broker | `{id, workflow?}` | Re-validates the stored plan on the broker and asks the developer to confirm (in a form, or via `maku start --plan <id>` on clients without forms); only the developer's confirmation files the issue and starts the work |
 | `inbox` | broker | `{since?, room?, repo?, project?, scope?}` | What needs you across your tasks (including unread `@mentions` in Team) as a Markdown block (`**Waiting on you**` or `**Nothing is waiting on you.**`); `scope: "team"` appends **Team needs you can unblock** for open actionable teammate blockers |
 | `task` | broker | `{task, since?}` | Where one task stands as a Markdown block (headline, `By @login`, state, elapsed time and spend when held, need, next step, links, up to 3 latest read-only `Team` comments under `untrusted: true`, and other-waiting count), with full `task/v1` fields and cursor in `structuredContent` |
@@ -321,7 +321,7 @@ each storing a plan on the broker for 24 hours under a random `id` bound to your
 - **Broker LLM planner (`{text}`, when `human.intake.plan.enabled` is on):** your own sentence about
   what is wrong (plus optional `repository`, `candidates`, `context`, or `evidence`) becomes a plan.
   With the planner off, `{text}` returns `Planning is not available here; file on GitHub.`
-- **Deterministic draft submission (`{issues}`):** 1 to 5 locally compiled Default Spec PR slices
+- **Deterministic draft submission (`{issues}`):** 1 to 20 locally compiled Default Spec PR slices
   (`title`, `body`, optional `dependsOn`, `outcome`, `workflow`), validated through `CheckDraft`,
   `ApplyFloor`, the 14 KiB combined `# title\n\nbody` cap, secret redaction, and the repository's
   live workflow catalogue — with **$0 broker LLM cost**, zero `dailyPlans` spend, and full support
@@ -394,7 +394,7 @@ Why this repository (unverified: model claim)
 Its sections, in the order they are read:
 
 - **The repository, handoff id, workflow and budget.** The head names the repository, the handoff `id`, the default `Workflow` (its roles come from the workflow config, never from the model) and the `Budget` (from the broker's config). No merge policy is named before a pull request exists. `Why this repository` is the planner's own reading — one quoted item per line and never a link (`kind: model_claim`, marked unverified). The head also names the model the model gateway reported answering (`served by …`) when it differs from the alias. A repository outside the ones this request may use refuses the plan whole, and is not named back.
-- **The issue.** One numbered line per issue (one to five, linked with `dependsOn` when a feature spans multiple independently mergeable PRs), then `Issue 1`, `Issue 2` … with each draft as it will be filed in the elastic Default Spec (`## What is wrong` or `## Goal`, `## What it should be` or `## Requirements`, optional `## Scope` and `## Checklist`, `## Acceptance check`, plus optional `## Decisions` with `D<n>` answers and `A<n>` assumptions; combined `# title\n\nbody` at most 14 KiB). By default (`human.intake.wholePlans: true`), confirming `start` files every slice in dependency order; when `wholePlans` is explicitly set to `false`, one `start` call files the **first** and says plainly that the others are not filed.
+- **The issue.** One numbered line per issue (one to twenty, linked with `dependsOn` when a feature spans multiple independently mergeable PRs, each with its repository when the plan covers several), then `Issue 1`, `Issue 2` … with each draft as it will be filed in the elastic Default Spec (`## What is wrong` or `## Goal`, `## What it should be` or `## Requirements`, optional `## Scope` and `## Checklist`, `## Acceptance check`, plus optional `## Decisions` with `D<n>` answers and `A<n>` assumptions; combined `# title\n\nbody` at most 14 KiB). By default (`human.intake.wholePlans: true`), confirming `start` files every slice in dependency order; when `wholePlans` is explicitly set to `false`, one `start` call files the **first** and says plainly that the others are not filed.
 - **At most one question.** The broker keeps one gap and assumes the rest (template gaps, the acceptance check and the observable behaviour, are never asked); `Question` shows it with its recommendation and why. Reply with `{id, answer}` or accept the recommendation with `{id, acceptRest: true}`; a re-plan after an answer asks nothing more. Once no gaps remain, `handoff` marks the plan `ready: true` for `start {id}`. A plan marked `degraded` came from the broker's deterministic composer (`human.intake.plan.fallback: composer`) rather than the model, and says so on its first line.
 
 The initial `{text}` plan and every `handoff {id, answer}` round below the cap cost one of your day's plans
@@ -459,7 +459,7 @@ tools:
 
 | Type | Does |
 |---|---|
-| `/maku handoff [what]` | for a short cold fix, calls `handoff({text})` at once with your words; for an existing spec or multi-file feature, compiles 1–5 Default Spec slices and submits `handoff({issues})`; then asks any single question (or `acceptRest: true`) and calls `start` so its form confirms and starts the work |
+| `/maku handoff [what]` | for a short cold fix, calls `handoff({text})` at once with your words; for an existing spec or multi-file feature, compiles 1–20 Default Spec slices and submits `handoff({issues})`; then asks any single question (or `acceptRest: true`) and calls `start` so its form confirms and starts the work |
 | `/maku task [#issue]` | calls `task` (or `inbox` first when no task is named, then `task` on the first item waiting on you) and shows the result |
 | `/maku inbox` | calls `inbox` once and shows what needs you across your tasks |
 | `/maku cancel <task> [discard]` | calls `cancel` with the task (and `discard: true` when asked); its form is the confirmation |
@@ -543,7 +543,7 @@ It works MCP first. With the `maku` MCP server registered, it uses the broker's
 
 It does:
 
-- Run the `handoff` prompt (or call `handoff` directly when the client has no prompts): pass short, concrete cold fixes straight to `handoff({text})`, or compile an existing spec/design or multi-file feature into 1–5 Default Spec PR slices via `handoff({issues})`. Show the plan as it is, ask one question at a time or accept the rest with `acceptRest: true`, and finish with `start` so your answer to the form files and starts every slice (in dependency order when `wholePlans` is on, the default). With LLM planning off, `handoff({text})` answers one fixed line; in a shell with no MCP server, the skill writes one issue per PR using the Default Spec template and says the broker planned nothing.
+- Run the `handoff` prompt (or call `handoff` directly when the client has no prompts): pass short, concrete cold fixes straight to `handoff({text})`, or compile an existing spec/design or multi-file feature into 1–20 Default Spec PR slices via `handoff({issues})`. Show the plan as it is, ask one question at a time or accept the rest with `acceptRest: true`, and finish with `start` so your answer to the form files and starts every slice (in dependency order when `wholePlans` is on, the default). With LLM planning off, `handoff({text})` answers one fixed line; in a shell with no MCP server, the skill writes one issue per PR using the Default Spec template and says the broker planned nothing.
 - Follow a task with `task`: report state, budget, merge decision, what needs you and the newest milestones.
 - Say "needs you" first when something waits on you, giving the link: approvals stay on the room page.
 - Answer "anything waiting on me?" with `inbox`.
--- a/website/content/docs/use/cheat-sheet.md
+++ b/website/content/docs/use/cheat-sheet.md
@@ -117,7 +117,7 @@ The tools behind them ([Coding agents]({{< relref "/docs/use/interfaces/coding-a
 
 | Tool | Does |
 |---|---|
-| `handoff` | Plans work from your words (`{text}`) or validates 1 to 5 locally compiled Default Spec slices (`{issues}`), with an optional `project`; stores the plan on the broker |
+| `handoff` | Plans work from your words (`{text}`) or validates 1 to 20 locally compiled Default Spec slices (`{issues}`), each in its own `repository` when the plan goes into a `project` or makes one (`newProject`); stores the plan on the broker |
 | `start` | A form with the issues, workflow and cost; **File and start** files them for your GitHub login, all slices in `dependsOn` order, and starts the task |
 | `wait` | Waits, in the background, until a task needs you, opens a pull request or ends |
 | `task`, `inbox` | One task's state, needs, changes and budget; everything waiting for you |
--- a/website/content/docs/use/interfaces/coding-agents.md
+++ b/website/content/docs/use/interfaces/coding-agents.md
@@ -66,7 +66,7 @@ Spot a bug mid-session and say so:
 | You hand off | Your agent calls | Cost on the broker |
 |---|---|---|
 | A short, concrete fix | `handoff` with your words: the broker's planner drafts the issue without reading the repository | One small planner call |
-| A spec, a plan or a multi-file feature | `handoff` with 1 to 5 issues your agent compiled from the spec and the code, in the [Default Spec]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}}) | None: the broker only validates them |
+| A spec, a plan or a multi-file feature | `handoff` with 1 to 20 issues your agent compiled from the spec and the code, in the [Default Spec]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}}) | None: the broker only validates them |
 
 Either way `handoff` stores the plan, asks at most one question, and shows the drafted issue, the
 workflow and the cost ceiling. Read it: the agents see nothing else.
@@ -121,7 +121,7 @@ open it for you. The room page loads with the composer filled in, and you press
 ## The maku-handoff skill {#skill}
 
 `maku-handoff` teaches your agent when and how to use these tools: hand off at once for a small side
-task, compile 1 to 5 slices for a spec. The same text serves every agent.
+task, compile 1 to 20 slices for a spec. The same text serves every agent.
 
 | Where it comes from | When |
 |---|---|
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -127,21 +127,22 @@ its id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or b
 | The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it |
 | A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |
 
-Maku checks the project before it plans anything. It must be open, you must be able to see it,
-and the repository the work lands in must have the same GitHub owner as the umbrella's. To add
-to a project you also need write access on GitHub to the repository of its umbrella issue;
-reading that repository is enough to see the project, not to add to it. Each
-issue is filed as usual, then added under the umbrella; within a minute it shows on the page.
+Maku checks the project before it plans. It must be open, you must be able to see it, and the
+repositories the work lands in must have the same owner as the umbrella's. You need write
+access on GitHub to each of them and to the umbrella issue's repository. Each issue is filed, then
+added under the umbrella as a sub-issue.
 
-One handoff plans work for one repository. A feature that spans two repositories takes one
-handoff per repository, each naming the same project.
+One handoff holds up to 20 issues, in several repositories of one owner: your coding agent names
+each issue's `repository`. Ask it for a new project when there is none yet: it passes `newProject`,
+and the umbrella issue is filed in the handoff's own repository.
 
 | Refusal | What it means | What to do |
 |---|---|---|
 | `project_unknown` | No project has that name, or you may not see it. The answer is the same for both | Check the name with `maku projects`. If the project is someone else's, ask for read access to the umbrella's repository |
 | `project_closed` | The umbrella issue is closed | Reopen it on GitHub, or hand the work over without a project |
-| `project_read_only` | You can see the project and cannot add to it: you lack write access to the umbrella issue's repository, which the refusal names. Being a Maku admin does not change it | Ask for write access to that repository, ask someone who has it to hand the work over, or hand it over without a project |
+| `project_read_only` | You can see the project and cannot add to it: you lack write access to the umbrella issue's repository, which the refusal names. Being a Maku admin does not change it | Ask for write access to that repository, or hand the work over without a project |
 | `project_other_owner` | The work would land in a repository of another GitHub owner | Hand it over without a project, or name a project of that owner |
+| `projects_off` | Maku makes no new project here | Ask your operator for `projects.label` |
 | `project_unavailable` | Maku cannot read or link projects right now, or your session cannot be passed on to the factory | Try again. From a broker in local mode, file without a project and add the sub-issue on GitHub |
 
 ### When an issue is filed but not linked
--- a/website/content/docs/use/workflow/plans-and-splits.md
+++ b/website/content/docs/use/workflow/plans-and-splits.md
@@ -14,7 +14,8 @@ workflow or model.
 
 | You want | Use |
 |---|---|
-| A feature in 2 to 5 pull requests you can describe now | [A whole plan](#whole-plans) |
+| A feature in 2 to 20 pull requests you can describe now | [A whole plan](#whole-plans) |
+| A feature in several repositories | [A handoff into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}) |
 | A plan you approve before any change | [Plan first](#plan-first) |
 | The factory to cut a wide issue into parts | [A split](#splits) |
 | A failed or shallow run tried again, harder | [Run again deeper](#step-up) |
@@ -23,9 +24,10 @@ workflow or model.
 
 ## Whole plans and dependencies {#whole-plans}
 
-A plan is 2 to 5 issues, each a pull request that compiles, passes CI and merges on its own. Your
-coding agent compiles one from a spec, the **New task** form drafts one from a request, and each
-slice names the slices it waits for (at most 4).
+A plan is 2 to 20 issues, each a pull request that compiles, passes CI and merges on its own. Your
+coding agent compiles one from a spec. The **New task** form drafts one of at most 5 issues from a
+request. Each slice names the slices it waits for: at most 4, or as many as it needs when the plan
+goes into a project.
 
 Confirming files every slice in order (**Start all N** in the web UI) and starts them all. A slice
 that depends on another has its room at once, in the list's **Waiting** group: it says "Waits for
--- a/website/content/docs/use/workflow/writing-a-good-task.md
+++ b/website/content/docs/use/workflow/writing-a-good-task.md
@@ -31,7 +31,7 @@ Keep headings in order without duplicates. The acceptance check matters most: th
 The scoper reads only the `## Acceptance check` heading: an inline `Acceptance check:` line does not count.
 
 <div class="maku-note">
-<strong>One task equals one independently CI-green PR targeting <code>main</code>.</strong> Default to one issue with commit-sized steps in <code>## Checklist</code>; split into <strong>2–5</strong> <code>dependsOn</code>-linked issues only when each slice compiles, passes CI, and merges on its own (<a href="../plans-and-splits/#whole-plans">whole plans</a>).
+<strong>One task equals one independently CI-green PR targeting <code>main</code>.</strong> Default to one issue with commit-sized steps in <code>## Checklist</code>; split into <strong>2–20</strong> <code>dependsOn</code>-linked issues only when each slice compiles, passes CI, and merges on its own (<a href="../plans-and-splits/#whole-plans">whole plans</a>).
 </div>
 
 ## Good and bad issues {#examples}
@@ -102,10 +102,10 @@ Paste exact errors, and set `## Scope` (`Touches:` / `Leave alone:`) whenever ad
 
 Two intake paths converge on the same broker readiness gate and confirmation form:
 
-![Requests in Slack, the web UI, and your coding agent. Slack, Web UI, or short /maku handoff; handoff({text}), broker planner · 0 repo reads; Spec file or multi-file feature (/maku handoff); Local coding agent, reads spec/repo · compiles 1–5 PRs; handoff({issues}), deterministic · $0 broker LLM; Broker readiness gate, schema · floor · 14 KiB · redaction; and 1 more](/images/diagrams/docs-use-workflow-writing-a-good-task-requests-in-slack-the-web-ui-and-your-coding-agent.svg)
+![Requests in Slack, the web UI, and your coding agent. Slack, Web UI, or short /maku handoff; handoff({text}), broker planner · 0 repo reads; Spec file or multi-file feature (/maku handoff); Local coding agent, reads spec/repo · compiles 1–20 PRs; handoff({issues}), deterministic · $0 broker LLM; Broker readiness gate, schema · floor · 14 KiB · redaction; and 1 more](/images/diagrams/docs-use-workflow-writing-a-good-task-requests-in-slack-the-web-ui-and-your-coding-agent.svg)
 
 - **Text path (`handoff({text})`):** used by Slack, the web UI’s **New task** form, and short `/maku handoff` requests. **It does not read the repository** — verify facts before confirming.
-- **Draft path (`handoff({issues})`):** point `/maku handoff` at a local spec/plan (Superpowers, Spec Kit, OpenSpec, Kiro, RFC, or chat design) or multi-file feature; your coding agent compiles **1–5** Default Spec PR slices deterministically at **$0 broker LLM cost** (private-repo safe).
+- **Draft path (`handoff({issues})`):** point `/maku handoff` at a local spec/plan (Superpowers, Spec Kit, OpenSpec, Kiro, RFC, or chat design) or multi-file feature; your coding agent compiles **1–20** Default Spec PR slices deterministically at **$0 broker LLM cost** (private-repo safe).
 
 On the text path, open the file first so the planner has facts to copy rather than a guess:
 
@@ -130,7 +130,7 @@ If the guide already has a Flux section, the planner still proposes an issue cla
 {{< /tab >}}
 {{< /tabs >}}
 
-For a plan of **2–5** slices, confirming files every slice in dependency order (**Start all N** in the web UI), and each slice waits, marked `Waits for #N`, until the work it depends on is done ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}})).
+For a plan of **2–20** slices, confirming files every slice in dependency order (**Start all N** in the web UI), and each slice waits, marked `Waits for #N`, until the work it depends on is done ([Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md#whole-plans" >}})).
 
 Before you press **Confirm**, **Start**, or answer **File: yes**:
 
````

One diagram says "1–5 PRs". Change its two files:

```bash
sed -i 's/compiles 1–5 PRs/compiles 1–20 PRs/' website/static/images/diagrams/docs-use-workflow-writing-a-good-task-requests-in-slack-the-web-ui-and-your-coding-agent.svg website/static/images/diagrams/docs-use-workflow-writing-a-good-task-requests-in-slack-the-web-ui-and-your-coding-agent.drawio
bash hack/vocabulary.sh
bash hack/claims.sh
```

- [ ] **Step 7: See them pass**

```bash
go test ./internal/intake ./internal/factory/sanitize ./internal/roomview ./internal/maku/skill ./internal/humanapi -run 'Repositor|Plan|Revis|Project|Handoff|Draft|Skill|Prompt|Run' -count=1
```

- [ ] **Step 8: Commit**

```bash
git add internal website
git commit -m "feat(handoff): take the issues of several repositories, into a project"
```

## Task 3: The factory records a plan's Start

Phase 2's route needs the project's id, and the project poller has not seen an umbrella issue that was filed seconds ago. This route takes the umbrella issue instead. It reads the issue and its sub-issues at once, as a pass of the poller would, and makes the `Project`. Then it writes the same record as phase 2's Start. The labels and the comment stay the leader's, on its next pass.

GitHub's list of labelled issues can be some seconds late. The poller deleted a project whose umbrella was missing from that list. It now reads the issue itself first, and keeps the project while the label is on it.

| Phase 2's `/start` | This route |
|---|---|
| Names a project | Names an umbrella issue |
| Covers everything that is left to start in the repositories named | Covers the issues named |
| Refuses another amount than the one it finds | Records the amount approved, and never more than what these issues may cost now |

**Files:**
- Create: `internal/factory/project/mirror.go`, `internal/factory/api/project_plan.go`
- Modify: `internal/factory/project/poller.go`, `internal/factory/api/project_acts.go`, `internal/factory/api/server.go`, `internal/runrequest/projects.go`, `internal/app/factory.go`, `website/content/docs/reference/api.md`
- Test: `internal/factory/project/mirror_test.go` (new), `internal/factory/api/project_plan_test.go` (new), `internal/runrequest/planstart_test.go` (new)

**Interfaces:**
- Consumes, from phase 2: `projectstart.Begin`, `projectstart.Started`, `projectstart.Startable`, `project.Change`, `(*Server).mayStart`, and the poller's `create` and `sync`
- Produces:
  - `(*project.Poller).Mirror(ctx context.Context, repository string, issue int) (*v1alpha1.Project, error)`, with `project.ErrNoUmbrella`, `ErrUmbrellaClosed`, `ErrTooManyProjects` and `ErrNotMirrored`
  - `POST /v1/projects` with `{umbrella: {repository, issue}, issues: [{repository, issue}], amountMicroUSD}`, which answers `200 {project}`; the refusal `projects_full`
  - `type runrequest.PlanStart struct { Umbrella projectwire.StartIssue; ProjectStart }`
  - `(runrequest.Factory).StartPlan(ctx context.Context, accessToken string, start PlanStart) (project string, err error)`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/project_plan_test.go
@@ -0,0 +1,120 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api_test
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"net/http"
+	"strings"
+	"testing"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/project"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// plan is a Start of issues of startEnv's project, by its umbrella.
+func plan(microUSD int64, issues ...string) string {
+	return fmt.Sprintf(`{"umbrella":{"repository":%q,"issue":412},"issues":[%s],"amountMicroUSD":%d}`, actRepo, strings.Join(issues, ","), microUSD)
+}
+
+const (
+	auth = `{"repository":"` + actRepo + `","issue":413}`
+	web  = `{"repository":"` + linkMember + `","issue":7}`
+)
+
+// planEnv is startEnv whose umbrella mirror reads from GitHub, or refuses with err.
+func planEnv(t *testing.T, err error) *actEnv {
+	t.Helper()
+	e := startEnv(t)
+	e.srv.Mirror = func(_ context.Context, repository string, issue int) (*factoryv1.Project, error) {
+		if !strings.EqualFold(repository, actRepo) || issue != 412 {
+			t.Errorf("mirrored %s#%d", repository, issue)
+		}
+		if err != nil {
+			return nil, err
+		}
+		return e.project(t), nil
+	}
+	return e
+}
+
+func TestAPlansStartIsRecordedOnItsProject(t *testing.T) {
+	const samsPair = "sam $20 " + actRepo + "#413 " + linkMember + "#7"
+	for name, tc := range map[string]struct {
+		who, body string
+		given     func(t *testing.T, e *actEnv)
+		mirror    error
+		code      int
+		refused   string
+		want      string // the record
+	}{
+		"its issues, and no other of the project":     {"sam", plan(20*dollar, web, auth), nil, nil, 200, "", samsPair},
+		"an amount below what they may cost now":      {"sam", plan(18*dollar, web, auth), nil, nil, 200, "", strings.Replace(samsPair, "$20", "$18", 1)},
+		"never more than they may cost":               {"sam", plan(90*dollar, web, auth), nil, nil, 200, "", samsPair},
+		"who may start in the one repository of them": {"ana", plan(15*dollar, web), nil, nil, 200, "", "ana $15 " + linkMember + "#7"},
+		"a repository where they may not start tasks": {"ana", plan(20*dollar, web, auth), nil, nil, 403, "may_not_start", ""},
+		"who cannot read the umbrella's repository":   {"outsider", plan(20*dollar, web, auth), nil, nil, 404, "project_unknown", ""},
+		"no human":                      {"slack", plan(20*dollar, web), nil, nil, 403, "human_only", ""},
+		"no umbrella":                   {"sam", strings.Replace(plan(20*dollar, web), "412", "0", 1), nil, nil, 400, "bad_start", ""},
+		"no issue":                      {"sam", plan(20 * dollar), nil, nil, 400, "bad_start", ""},
+		"no amount":                     {"sam", plan(0, web), nil, nil, 400, "bad_start", ""},
+		"an issue that is not in it":    {"sam", plan(20*dollar, web, `{"repository":"`+actRepo+`","issue":999}`), nil, nil, 409, "project_changed", ""},
+		"an umbrella without its label": {"sam", plan(20*dollar, web), nil, project.ErrNoUmbrella, 404, "project_unknown", ""},
+		"a closed umbrella":             {"sam", plan(20*dollar, web), nil, project.ErrUmbrellaClosed, 409, "project_closed", ""},
+		"too many projects":             {"sam", plan(20*dollar, web), nil, project.ErrTooManyProjects, 409, "projects_full", ""},
+		"GitHub is down":                {"sam", plan(20*dollar, web), nil, errors.New("down"), 503, "projects_unavailable", ""},
+		"more issues than a project shows": {"sam", plan(20*dollar, web, `{"repository":"`+actRepo+`","issue":999}`), func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { p.Status.Truncated = 1 })
+		}, nil, 409, "project_full", ""},
+		"a paused project": {"sam", plan(20*dollar, web), func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) { projectstart.Pause(p, "ana", actNow) })
+		}, nil, 409, "project_paused", "paused by ana"},
+		"private code nobody agreed to send to a model": {"sam", plan(20*dollar, web), func(_ *testing.T, e *actEnv) {
+			e.srv.PrivateRefused = func(r string) bool { return r == linkMember }
+		}, nil, 403, "private_code_unacknowledged", ""},
+		"a factory that knows no price": {"sam", plan(20*dollar, web), func(_ *testing.T, e *actEnv) { e.srv.Cfg.(*config.Config).Meter.Prices = nil }, nil, 503, "meter_unpriced", ""},
+		"one of them was started from the project's page": {"sam", plan(20*dollar, web, auth), func(t *testing.T, e *actEnv) {
+			e.edit(t, func(p *factoryv1.Project) {
+				projectstart.Begin(p, "ana", actNow, []factoryv1.ProjectStartIssue{{Repository: linkMember, Issue: 7}}, 15*dollar)
+			})
+		}, nil, 200, "", "ana $15 " + linkMember + "#7; sam $5 " + actRepo + "#413"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			e := planEnv(t, tc.mirror)
+			if tc.given != nil {
+				tc.given(t, e)
+			}
+			for range 2 { // an answer that was lost is asked for again: it is the same, and adds nothing
+				rec := postAct(t, e.srv, tc.who, "/v1/projects", tc.body)
+				want := tc.refused
+				if tc.code == http.StatusOK {
+					want = `{"project":"` + linkOpen + `"}`
+				}
+				if rec.Code != tc.code || !strings.Contains(rec.Body.String(), want) {
+					t.Fatalf("%d %s, want %d %q", rec.Code, rec.Body, tc.code, want)
+				}
+			}
+			if got := record(e.project(t)); got != tc.want {
+				t.Fatalf("the record is %q, want %q", got, tc.want)
+			}
+		})
+	}
+}
+
+// Nobody makes this factory follow a project, or read GitHub for one, without a right to start tasks there.
+func TestAPlanIsMirroredForWhoMayStartItOnly(t *testing.T) {
+	e := startEnv(t)
+	e.srv.Mirror = func(context.Context, string, int) (*factoryv1.Project, error) {
+		t.Error("mirrored")
+		return nil, errors.New("down")
+	}
+	for _, who := range []string{"ana", "reader", "nowrite", "nolink", "outsider", "slack"} {
+		if rec := postAct(t, e.srv, who, "/v1/projects", plan(20*dollar, web, auth)); rec.Code == http.StatusOK {
+			t.Errorf("%s: %d", who, rec.Code)
+		}
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/mirror_test.go
@@ -0,0 +1,141 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package project
+
+import (
+	"errors"
+	"fmt"
+	"strings"
+	"testing"
+
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+var umbrellaIssue = forge.Issue{Number: 412, State: "OPEN", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412", Labels: []string{projectLabel}}
+
+// justFiled is sso's rig when Start filed the umbrella a second ago: GitHub's list by label does not show it yet.
+func justFiled(t *testing.T, objs ...client.Object) *rig {
+	t.Helper()
+	r := sso(t, objs...)
+	r.gh["acme/platform"].SetLabeled(projectLabel)
+	r.gh["acme/platform"].SetIssue(umbrellaIssue)
+	return r
+}
+
+func TestMirrorReadsAnUmbrellaBeforeAnyPassDid(t *testing.T) {
+	r := justFiled(t)
+	pr, err := r.p.Mirror(t.Context(), "Acme/Platform", 412)
+	if err != nil {
+		t.Fatal(err)
+	}
+	if pr.Name != id("acme/platform", 412) || pr.Spec.Repository != "acme/platform" || fmt.Sprint(issues(pr.Status.Members)) != "[acme/platform#413 acme/web#7]" ||
+		pr.Status.Title != "SSO for tenants" || pr.Status.State != v1alpha1.ProjectOpen {
+		t.Fatalf("project %s: %+v %+v", pr.Name, pr.Spec, pr.Status)
+	}
+	if got := r.must("acme/platform", 412); got.Status.Title != pr.Status.Title || len(got.Status.Members) != 2 {
+		t.Fatalf("stored: %+v", got.Status)
+	}
+	r.poll()
+	r.must("acme/platform", 412) // the label is on the issue, whatever the list says
+	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN"})
+	r.poll()
+	if r.project("acme/platform", 412) != nil {
+		t.Fatal("a project whose umbrella lost its label is kept")
+	}
+}
+
+// The labels and the comment are the leader's to write, on its next pass.
+func TestMirrorWritesNothingOnGitHub(t *testing.T) {
+	r := startable(t)
+	r.gh["acme/platform"].SetIssue(umbrellaIssue)
+	r.press(issue("acme/platform", 413))
+	if _, err := r.p.Mirror(t.Context(), "acme/platform", 412); err != nil {
+		t.Fatal(err)
+	}
+	if got := r.wrote(); got != "" {
+		t.Fatalf("GitHub took %s", got)
+	}
+	r.poll()
+	if got := r.wrote(); !strings.Contains(got, "acme/platform: factory/ready") {
+		t.Fatalf("the leader's pass wrote %q", got)
+	}
+}
+
+func TestMirrorRefuses(t *testing.T) {
+	full := func(t *testing.T) *rig {
+		objs := make([]client.Object, MaxOpenProjects)
+		for i := range objs {
+			objs[i] = existing("acme/web", 100+i, v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen})
+		}
+		return justFiled(t, objs...)
+	}
+	for name, tc := range map[string]struct {
+		given func(t *testing.T) *rig
+		repo  string
+		want  error
+	}{
+		"an issue without the projects label": {func(t *testing.T) *rig {
+			r := justFiled(t)
+			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN", Labels: []string{"bug"}})
+			return r
+		}, "acme/platform", ErrNoUmbrella},
+		"a closed umbrella": {func(t *testing.T) *rig {
+			r := justFiled(t)
+			r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", Labels: []string{projectLabel}})
+			return r
+		}, "acme/platform", ErrUmbrellaClosed},
+		"a repository that it does not serve": {func(t *testing.T) *rig { return justFiled(t) }, "acme/secret", ErrNoUmbrella},
+		"another factory's repository": {func(t *testing.T) *rig {
+			r := justFiled(t)
+			r.unowned["acme/platform"] = true
+			return r
+		}, "acme/platform", ErrNoUmbrella},
+		"as many open projects as it follows": {full, "acme/platform", ErrTooManyProjects},
+		"a tree that GitHub does not give": {func(t *testing.T) *rig {
+			r := justFiled(t)
+			r.gh["acme/platform"].FailSubIssueLists(errors.New("down"))
+			return r
+		}, "acme/platform", ErrNotMirrored},
+	} {
+		t.Run(name, func(t *testing.T) {
+			r := tc.given(t)
+			if _, err := r.p.Mirror(t.Context(), tc.repo, 412); !errors.Is(err, tc.want) {
+				t.Fatalf("%v, want %v", err, tc.want)
+			}
+		})
+	}
+	r := full(t)
+	if err := r.c.Create(t.Context(), existing("acme/platform", 412, v1alpha1.ProjectStatus{})); err != nil {
+		t.Fatal(err)
+	}
+	if _, err := r.p.Mirror(t.Context(), "acme/platform", 412); err != nil {
+		t.Fatalf("a project that it follows already: %v", err)
+	}
+}
+
+// The amount that a person approves for a plan comes from the catalogue, and a Start records the members' ceilings.
+// The two are one rule, in a repository that picks its workflow and in one that caps its budget too.
+func TestACeilingIsWhatTheCatalogueShows(t *testing.T) {
+	workflows, templates, loops := config.ShippedWorkflows()
+	cfg := &config.Config{HarnessProfiles: workflows, Templates: templates, Loops: loops,
+		Tiers: map[string]config.Tier{"light": {TaskUSD: 2.55}, "standard": {TaskUSD: 5.1}, "frontier": {TaskUSD: 13.6}},
+		Repositories: []config.Repository{{Name: "acme/app"}, {Name: "acme/docs", Workflow: config.RepositoryWorkflow{Default: "careful"}},
+			{Name: "acme/web", Workflow: config.RepositoryWorkflow{Default: "careful", Budget: "standard"}}}}
+	for _, rc := range cfg.Repositories {
+		cat, _ := catalogue.Build(cfg, rc.Name, true)
+		want := map[string]float64{"": cat.Profiles[cat.DefaultWorkflow].CeilingUSD}
+		for _, w := range []string{"quick", "standard", "careful"} {
+			want["workflow:"+w] = cat.Profiles[w].CeilingUSD
+		}
+		for label, usd := range want {
+			if got := ceiling(cfg, rc.Name, []string{label}); usd == 0 || got != config.MicroUSD(usd) {
+				t.Errorf("%s %q: a Start records %d, the page shows $%.2f", rc.Name, label, got, usd)
+			}
+		}
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/runrequest/planstart_test.go
@@ -0,0 +1,47 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package runrequest
+
+import (
+	"errors"
+	"io"
+	"net/http"
+	"net/http/httptest"
+	"testing"
+
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+func TestStartPlanAnswersItsProject(t *testing.T) {
+	var seen, answer string
+	code := http.StatusOK
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		body, _ := io.ReadAll(r.Body)
+		seen = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization") + " " + string(body)
+		w.WriteHeader(code)
+		_, _ = io.WriteString(w, answer)
+	}))
+	defer srv.Close()
+	f := Factory{URL: srv.URL, HC: srv.Client()}
+	start := PlanStart{Umbrella: projectwire.StartIssue{Repository: "acme/app", Issue: 101},
+		ProjectStart: ProjectStart{Issues: []projectwire.StartIssue{{Repository: "acme/web", Issue: 1}}, AmountMicroUSD: 5_100_000}}
+
+	if _, err := f.StartPlan(t.Context(), "", start); !errors.Is(err, ErrForbidden) || seen != "" {
+		t.Fatalf("no token: %v, sent %s", err, seen)
+	}
+	answer = `{"project":"n3w2pr7j"}`
+	id, err := f.StartPlan(t.Context(), "tok", start)
+	want := `POST /v1/projects Bearer tok {"umbrella":{"repository":"acme/app","issue":101},"issues":[{"repository":"acme/web","issue":1}],"amountMicroUSD":5100000}`
+	if err != nil || id != "n3w2pr7j" || seen != want {
+		t.Fatalf("%q, %v, sent %s\nwant %s", id, err, seen, want)
+	}
+	answer = `{"project":"../tasks"}`
+	if id, err := f.StartPlan(t.Context(), "tok", start); err == nil {
+		t.Fatalf("an id that is none: %q", id)
+	}
+	code, answer = http.StatusConflict, `{"error":"projects_full"}`
+	var ref ErrRefused
+	if _, err := f.StartPlan(t.Context(), "tok", start); !errors.As(err, &ref) || ref.Status != code || ref.Reason != "projects_full" {
+		t.Fatalf("a refusal: %v", err)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/project ./internal/factory/api ./internal/runrequest -run 'TestMirror|TestACeiling|TestAPlan|TestStartPlan' -count=1
```

Expected: no package builds, with `r.p.Mirror undefined`, `e.srv.Mirror undefined` and `f.StartPlan undefined`.

- [ ] **Step 3: Read one umbrella issue at once**

A poller's caches are for one goroutine, so each request gets a poller of its own.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/project/mirror.go
@@ -0,0 +1,109 @@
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
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/taskid"
+)
+
+// Why Mirror has no project to give.
+var (
+	ErrNoUmbrella      = errors.New("project: no open issue with the projects label in a repository this factory serves")
+	ErrUmbrellaClosed  = errors.New("project: the umbrella issue is closed")
+	ErrTooManyProjects = errors.New("project: this factory follows as many open projects as it can")
+	ErrNotMirrored     = errors.New("project: the umbrella could not be mirrored")
+)
+
+// Mirror is the Project of one umbrella issue as GitHub has it now, created when no pass has seen that issue yet: what
+// starts a plan's issues seconds after it filed them. It writes nothing on GitHub, which is the leader's, and it uses
+// p's caches: give each call a Poller of its own.
+func (p *Poller) Mirror(ctx context.Context, repository string, issue int) (*v1alpha1.Project, error) {
+	ps, err := p.newPass(ctx, p.Cfg.Current())
+	if err != nil {
+		return nil, err
+	}
+	ps.asked, ps.reads = true, maxReadsPerPass // linked pull requests and release checks (p.released) are for the next pass; guard p.released in sync() with if !ps.asked
+	for _, repo := range p.Repositories() {
+		p.serves(ps, repo)
+	}
+	repo, ok := ps.servedName(repository)
+	if !ok {
+		return nil, ErrNoUmbrella
+	}
+	f, _ := p.Forges(repo)
+	is, err := f.Issue(ctx, issue)
+	switch {
+	case err != nil:
+		return nil, fmt.Errorf("read the umbrella: %w", err)
+	case !labelled(is, ps.label):
+		return nil, ErrNoUmbrella
+	case !strings.EqualFold(is.State, "open"):
+		return nil, ErrUmbrellaClosed
+	}
+	pr, err := p.projectOf(ctx, umbrella{repo: repo, item: forge.Item{Number: issue}})
+	if err != nil {
+		return nil, err
+	}
+	if p.sync(ctx, ps, pr, is.Title, is.URL, v1alpha1.ProjectOpen, nil) == resultError {
+		return nil, ErrNotMirrored // sync logged why
+	}
+	return pr, nil
+}
+
+// projectOf is the stored Project of u, or a new one while this factory follows fewer than MaxOpenProjects.
+func (p *Poller) projectOf(ctx context.Context, u umbrella) (*v1alpha1.Project, error) {
+	var stored v1alpha1.ProjectList
+	if err := p.Projects.List(ctx, &stored, client.InNamespace(p.Namespace)); err != nil {
+		return nil, fmt.Errorf("list projects: %w", err)
+	}
+	name, open := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number)), 0
+	for i := range stored.Items {
+		if stored.Items[i].Name == name {
+			return &stored.Items[i], nil
+		}
+		if stored.Items[i].Status.State != v1alpha1.ProjectClosed {
+			open++
+		}
+	}
+	if open >= MaxOpenProjects {
+		return nil, ErrTooManyProjects
+	}
+	return p.create(ctx, name, u)
+}
+
+// newPass is a pass that serves no repository yet.
+func (p *Poller) newPass(ctx context.Context, cfg *config.Config) (*pass, error) {
+	var tasks v1alpha1.TaskList
+	if err := p.Tasks.List(ctx, &tasks, client.InNamespace(p.Namespace)); err != nil {
+		return nil, fmt.Errorf("list tasks: %w", err)
+	}
+	return &pass{cfg: cfg, label: cfg.Projects.Label, now: p.now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{}, unread: map[string]bool{},
+		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}}, nil
+}
+
+// serves notes in ps whether this factory serves repo, and answers it.
+func (p *Poller) serves(ps *pass, repo string) bool {
+	_, ok := p.Forges(repo)
+	lower := strings.ToLower(repo)
+	if !ok || !p.Owned(repo) {
+		ps.unread[lower] = !ok || p.Unread(repo)
+		return false
+	}
+	ps.served[lower] = repo
+	return true
+}
+
+func labelled(is forge.Issue, label string) bool {
+	return slices.ContainsFunc(is.Labels, func(l string) bool { return strings.EqualFold(l, label) })
+}
--- a/internal/factory/project/poller.go
+++ b/internal/factory/project/poller.go
@@ -46,6 +46,7 @@ var errNoForge = errors.New("project: no forge for the repository")
 type Forge interface {
 	dependency.Forge
 	Labeled(ctx context.Context, label string) ([]forge.Item, error)
+	Issue(ctx context.Context, number int) (forge.Issue, error)
 	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
 	Blockers(ctx context.Context, ids []string) (map[string][]forge.Blocker, error)
 	// What a Start takes to GitHub (starts.go).
@@ -123,9 +124,10 @@ type pass struct {
 	tasks  []v1alpha1.Task
 	live   map[key][]*v1alpha1.Task
 	linked map[key]linkedRead
-	reads  int // GraphQL reads so far
-	failed int // GraphQL reads that failed
-	labels int // start labels put on so far
+	reads  int  // GraphQL reads so far
+	failed int  // GraphQL reads that failed
+	labels int  // start labels put on so far
+	asked  bool // one project that someone waits for (Mirror): nothing goes to GitHub
 }
 
 func (ps *pass) servedName(repository string) (string, bool) {
@@ -162,6 +164,13 @@ func (p *Poller) Start(ctx context.Context) error {
 	}
 }
 
+func (p *Poller) now() time.Time {
+	if p.Now == nil {
+		return time.Now()
+	}
+	return p.Now()
+}
+
 func (p *Poller) log() *slog.Logger {
 	if p.Log == nil {
 		return slog.New(slog.DiscardHandler)
@@ -190,31 +199,23 @@ func (p *Poller) Poll(ctx context.Context) error {
 	if !cfg.Projects.Enabled() {
 		return nil
 	}
-	now := time.Now
-	if p.Now != nil {
-		now = p.Now
-	}
 	var stored v1alpha1.ProjectList
 	if err := p.Projects.List(ctx, &stored, client.InNamespace(p.Namespace)); err != nil {
 		return fmt.Errorf("list projects: %w", err)
 	}
-	var tasks v1alpha1.TaskList
-	if err := p.Tasks.List(ctx, &tasks, client.InNamespace(p.Namespace)); err != nil {
-		return fmt.Errorf("list tasks: %w", err)
+	ps, err := p.newPass(ctx, cfg)
+	if err != nil {
+		return err
 	}
-	ps := &pass{cfg: cfg, label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{}, unread: map[string]bool{},
-		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}}
 
 	var found []umbrella
 	unread, full := map[string]bool{}, map[string]bool{}
 	for _, repo := range p.Repositories() {
-		f, ok := p.Forges(repo)
-		lower := strings.ToLower(repo)
-		if !ok || !p.Owned(repo) {
-			ps.unread[lower] = !ok || p.Unread(repo)
+		if !p.serves(ps, repo) {
 			continue
 		}
-		ps.served[lower] = repo
+		f, _ := p.Forges(repo)
+		lower := strings.ToLower(repo)
 		items, err := f.Labeled(ctx, ps.label)
 		if err != nil {
 			unread[lower] = true
@@ -349,6 +350,9 @@ func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title
 			p.log().Warn("project updated notification failed", "project", pr.Name, "repository", pr.Spec.Repository, "err", err)
 		}
 	}
+	if ps.asked {
+		return resultOK
+	}
 	if err := p.carry(ctx, ps, pr); err != nil {
 		p.log().Warn("a project's start is not all on GitHub yet", "project", pr.Name, "err", err)
 		return resultError
@@ -437,8 +441,8 @@ func find(members []v1alpha1.ProjectMember, k key) (v1alpha1.ProjectMember, bool
 
 // retire handles a stored Project whose umbrella is in no labelled list this pass, and reports
 // whether the Project was deleted. A closed one waits for ClosedRetention. An open one costs one
-// read of its umbrella: gone or its label removed, the Project is deleted at once; closed, it is
-// mirrored a last time and marked closed.
+// read of its umbrella, two when it is still open: gone or its label removed, the Project is deleted at
+// once; closed, it is mirrored a last time and marked closed.
 func (p *Poller) retire(ctx context.Context, ps *pass, pr *v1alpha1.Project, unread, full map[string]bool) bool {
 	if pr.Status.State == v1alpha1.ProjectClosed {
 		if at := pr.Status.ClosedAt; at != nil && !ps.now.Before(at.Add(ClosedRetention)) {
@@ -477,9 +481,14 @@ func (p *Poller) retire(ctx context.Context, ps *pass, pr *v1alpha1.Project, unr
 		// The list's one page is full: the umbrella may still carry the label, unseen.
 		p.mark(ctx, pr, v1alpha1.ReasonProjectOverLimit, ps.now)
 		return false
-	default:
-		return p.remove(ctx, pr) // open, and its label is gone
 	}
+	// The list may be older than an umbrella that Start has just filed: the issue says whether its label is gone.
+	is, err := f.Issue(ctx, int(pr.Spec.Issue))
+	if err != nil {
+		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
+		return false
+	}
+	return !labelled(is, ps.label) && p.remove(ctx, pr)
 }
 
 // mark records that pr was not refreshed and why, keeping its last mirror.
````

- [ ] **Step 4: Write the route**

What the two Starts share moves into functions: who may act, what refuses a Start now, and the write.

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -60,6 +60,7 @@ import (
 	"github.com/Smana/maku/internal/factory/meter"
 	"github.com/Smana/maku/internal/factory/minter"
 	"github.com/Smana/maku/internal/factory/policyview"
+	"github.com/Smana/maku/internal/factory/project"
 	"github.com/Smana/maku/internal/factory/promote"
 	"github.com/Smana/maku/internal/factory/reconciler"
 	"github.com/Smana/maku/internal/factory/repofiles"
@@ -767,6 +768,16 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 			}
 			return c.gh
 		}}
+	var notifyProjectUpdated func(ctx context.Context, project, repository, state string) error
+	if broker != nil {
+		notifyProjectUpdated = broker.ProjectUpdated
+	}
+	projects := func() *project.Poller {
+		return projectPoller(live, conns, choices, fenced, stopped, mgr.GetClient(), ledgers, ns, notifyProjectUpdated, m, log)
+	}
+	apiSrv.Mirror = func(ctx context.Context, repository string, issue int) (*factoryv1.Project, error) {
+		return projects().Mirror(ctx, repository, issue) // a Poller of its own: two people may start at once
+	}
 	if hardened != nil {
 		apiSrv.Trust = hardened.Policies
 	}
@@ -934,11 +945,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	runnables = append(runnables, pollers)
 	// Projects: the leader mirrors each umbrella issue into a Project. projects.label is read every
 	// pass, so the poller is always added: with the label unset a pass reads nothing.
-	var notifyProjectUpdated func(ctx context.Context, project, repository, state string) error
-	if broker != nil {
-		notifyProjectUpdated = broker.ProjectUpdated
-	}
-	runnables = append(runnables, projectPoller(live, conns, choices, fenced, stopped, mgr.GetClient(), ledgers, ns, notifyProjectUpdated, m, log))
+	runnables = append(runnables, projects())
 	// #784 (D11): leader-only poller answering factory/ready once on unserved or fence-missing repositories.
 	runnables = append(runnables, &intake.Unserved{
 		App: &forge.AppClient{API: githubAPIURL(), HTTP: httpx.New(githubTimeout, nil),
--- a/internal/factory/api/project_acts.go
+++ b/internal/factory/api/project_acts.go
@@ -61,6 +61,7 @@ var (
 	errMayNotStart    = refusal{http.StatusForbidden, "may_not_start"}
 	errProjectChanged = refusal{http.StatusConflict, "project_changed"} // the page is older than the project
 	errProjectFull    = refusal{http.StatusConflict, "project_full"}
+	errProjectClosed  = refusal{http.StatusConflict, "project_closed"}
 )
 
 // startProject records one Start: who, when, which issues and how much.
@@ -80,15 +81,9 @@ func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
 			return nil
 		}
 		next, ok := agreed(pr, asked, in.AmountMicroUSD)
-		switch {
-		case pr.Status.State == factoryv1.ProjectClosed:
-			return refusal{http.StatusConflict, "project_closed"}
-		case projectstart.Paused(pr):
-			return refusal{http.StatusConflict, "project_paused"}
-		case slices.ContainsFunc(repositories, s.privateRefused): // v4 D3
-			return refusal{http.StatusForbidden, "private_code_unacknowledged"}
-		case len(s.Cfg.Current().Meter.Prices) == 0:
-			return refusal{http.StatusServiceUnavailable, "meter_unpriced"} // an amount could not be counted
+		switch err := s.notNow(pr, repositories); {
+		case err != nil:
+			return err
 		case !ok:
 			return errProjectChanged
 		case full(pr):
@@ -99,6 +94,21 @@ func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
 	})
 }
 
+// notNow is why no Start of pr in repositories is taken now, nil when one is.
+func (s *Server) notNow(pr *factoryv1.Project, repositories []string) error {
+	switch {
+	case pr.Status.State == factoryv1.ProjectClosed:
+		return errProjectClosed
+	case projectstart.Paused(pr):
+		return refusal{http.StatusConflict, "project_paused"}
+	case slices.ContainsFunc(repositories, s.privateRefused): // v4 D3
+		return refusal{http.StatusForbidden, "private_code_unacknowledged"}
+	case len(s.Cfg.Current().Meter.Prices) == 0:
+		return refusal{http.StatusServiceUnavailable, "meter_unpriced"} // an amount could not be counted
+	}
+	return nil
+}
+
 // asked is the issues a Start names, none when one of them is no issue of a page, and their repositories, each once.
 func (in ProjectStartRequest) asked() (issues []factoryv1.ProjectStartIssue, repositories []string) {
 	for _, i := range in.Issues {
@@ -205,25 +215,39 @@ func (s *Server) actOnProject(w http.ResponseWriter, r *http.Request, p authn.Pr
 	if !ok {
 		return
 	}
-	login, code, reason := s.linkedLogin(ctx, p, pr.Spec.Repository)
-	if reason != "" {
-		refuse(w, code, reason)
-		return
-	}
 	if len(repositories) == 0 {
 		repositories = []string{pr.Spec.Repository}
 	}
+	if login, ok := s.mayAct(ctx, w, p, pr.Spec.Repository, repositories); ok && s.changeProject(ctx, w, p, act, pr, login, change) {
+		w.WriteHeader(http.StatusOK)
+	}
+}
+
+// mayAct is p's GitHub login, read on umbrella's connection, when they may start tasks in each of repositories.
+// Otherwise it has answered.
+func (s *Server) mayAct(ctx context.Context, w http.ResponseWriter, p authn.Principal, umbrella string, repositories []string) (string, bool) {
+	login, code, reason := s.linkedLogin(ctx, p, umbrella)
+	if reason != "" {
+		refuse(w, code, reason)
+		return "", false
+	}
 	for _, repository := range repositories {
 		may, err := s.mayStart(ctx, s.Cfg.Current(), repository, login)
 		if err != nil {
 			s.failAct(ctx, w, p.ID, "access_unverified", err)
-			return
+			return "", false
 		}
 		if !may {
 			refuse(w, errMayNotStart.code, errMayNotStart.reason)
-			return
+			return "", false
 		}
 	}
+	return login, true
+}
+
+// changeProject writes change to pr for login, and reports whether it did. Otherwise it has answered.
+func (s *Server) changeProject(ctx context.Context, w http.ResponseWriter, p authn.Principal, act string, pr *factoryv1.Project, login string,
+	change func(pr *factoryv1.Project, by string) error) bool {
 	err := project.Change(ctx, s.Rooms, pr, func(pr *factoryv1.Project) error { return change(pr, login) })
 	var no refusal
 	switch {
@@ -233,8 +257,9 @@ func (s *Server) actOnProject(w http.ResponseWriter, r *http.Request, p authn.Pr
 		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
 	default:
 		s.log().InfoContext(ctx, "project act", "project", pr.Name, "act", act, "principal", p.ID)
-		w.WriteHeader(http.StatusOK)
+		return true
 	}
+	return false
 }
 
 // mayStart is whether login may start tasks in repository (PJ13): one this factory serves and owns, whose rule lets
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/project_plan.go
@@ -0,0 +1,97 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"errors"
+	"net/http"
+	"slices"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/project"
+	"github.com/Smana/maku/internal/projectstart"
+)
+
+// PlanStartRoute starts the issues of a plan that the broker has just filed, by their umbrella issue: no pass of the
+// project poller may have seen that one yet, so the route reads the umbrella itself. It answers the project's id, and
+// the same one again when the same Start is sent twice.
+const PlanStartRoute = "POST /v1/projects"
+
+// PlanStartRequest is a plan's Start as the person approved it.
+type PlanStartRequest struct {
+	Umbrella ProjectIssue `json:"umbrella"`
+	ProjectStartRequest
+}
+
+// startPlan records the Start of a plan's issues on their project. What it records is at most what the issues it newly
+// covers may cost now, whatever amount the plan had.
+func (s *Server) startPlan(w http.ResponseWriter, r *http.Request) {
+	ctx := r.Context()
+	var in PlanStartRequest
+	p, ok := s.humanAct(w, r, &in)
+	if !ok {
+		return
+	}
+	asked, repositories := in.asked()
+	if !projectRepository.MatchString(in.Umbrella.Repository) || in.Umbrella.Issue <= 0 || len(asked) == 0 || in.AmountMicroUSD <= 0 {
+		refuse(w, http.StatusBadRequest, "bad_start")
+		return
+	}
+	if reads, err := s.reads(ctx, p, in.Umbrella.Repository); err != nil || !reads {
+		refuse(w, http.StatusNotFound, reasonProjectUnknown)
+		return
+	}
+	login, ok := s.mayAct(ctx, w, p, in.Umbrella.Repository, repositories)
+	if !ok {
+		return
+	}
+	if s.Mirror == nil {
+		refuse(w, http.StatusServiceUnavailable, "projects_unavailable")
+		return
+	}
+	pr, err := s.Mirror(ctx, in.Umbrella.Repository, int(in.Umbrella.Issue))
+	switch {
+	case errors.Is(err, project.ErrNoUmbrella):
+		refuse(w, http.StatusNotFound, reasonProjectUnknown)
+	case errors.Is(err, project.ErrUmbrellaClosed):
+		refuse(w, errProjectClosed.code, errProjectClosed.reason)
+	case errors.Is(err, project.ErrTooManyProjects):
+		refuse(w, http.StatusConflict, "projects_full")
+	case err != nil:
+		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
+	case s.changeProject(ctx, w, p, "start", pr, login, func(pr *factoryv1.Project, by string) error {
+		if projectstart.Started(pr, asked) {
+			return nil
+		}
+		next, most, listed := newly(pr, asked)
+		switch err := s.notNow(pr, repositories); {
+		case err != nil:
+			return err
+		case !listed && pr.Status.Truncated > 0, full(pr):
+			return errProjectFull
+		case !listed:
+			return errProjectChanged
+		case len(next) > 0: // none: each one is done, or someone works on it
+			projectstart.Begin(pr, by, s.nowTime(), next, min(in.AmountMicroUSD, most))
+		}
+		return nil
+	}):
+		reply(w, http.StatusOK, map[string]string{"project": pr.Name})
+	}
+}
+
+// newly is those of asked that a Start of pr would cover now, in the project's order, and the most they may cost.
+// listed is whether pr has every one of asked.
+func newly(pr *factoryv1.Project, asked []factoryv1.ProjectStartIssue) (next []factoryv1.ProjectStartIssue, microUSD int64, listed bool) {
+	missing := map[string]bool{}
+	for _, i := range asked {
+		missing[issueKey(i)] = true
+	}
+	for i, m := range pr.Status.Members {
+		is := factoryv1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue}
+		if !slices.ContainsFunc(asked, func(a factoryv1.ProjectStartIssue) bool { return issueKey(a) == issueKey(is) }) {
+			continue
+		}
+		delete(missing, issueKey(is))
+		if projectstart.Startable(pr, i) {
+			next, microUSD = append(next, is), microUSD+m.CeilingMicroUSD
+		}
+	}
+	return next, microUSD, len(missing) == 0
+}
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -138,6 +138,8 @@ type Server struct {
 	// is read on the member's repository, the sub-issue is added on the umbrella's. nil, or a nil
 	// forge for either repository, links nothing (forge_unavailable).
 	ProjectForges func(repository string) SubIssueForge
+	// Mirror is the Project of an umbrella issue as GitHub has it now: project.Poller's Mirror.
+	Mirror func(ctx context.Context, repository string, issue int) (*factoryv1.Project, error)
 	// Answers reads and edits an issue's body for POST /v1/tasks/{task}/answers (SI24); when nil,
 	// Forges or Readers is used when it implements AnswerForge.
 	Answers func(repository string) AnswerForge
@@ -299,6 +301,7 @@ func (s *Server) Handler() http.Handler {
 	// turned off refuses at once even though its Project objects are still in the cluster.
 	projectsOn := func(c *config.Config) bool { return c.Projects.Enabled() }
 	mux.HandleFunc(ProjectMemberRoute, gate(projectsOn, s.linkProjectMember))
+	mux.HandleFunc(PlanStartRoute, gate(projectsOn, s.startPlan))
 	mux.HandleFunc(ProjectStartRoute, gate(projectsOn, s.startProject))
 	mux.HandleFunc(ProjectAddRoute, gate(projectsOn, s.addToProject))
 	mux.HandleFunc(ProjectPauseRoute, gate(projectsOn, s.controlProject("pause", projectstart.Pause)))
````

- [ ] **Step 5: Call it from the broker's side**

````diff
--- a/internal/runrequest/projects.go
+++ b/internal/runrequest/projects.go
@@ -61,6 +61,13 @@ type ProjectStart struct {
 	AmountMicroUSD int64                    `json:"amountMicroUSD"`
 }
 
+// PlanStart is the Start of a plan's issues, by the umbrella issue of the project they are in: the factory may not know
+// that project yet.
+type PlanStart struct {
+	Umbrella projectwire.StartIssue `json:"umbrella"`
+	ProjectStart
+}
+
 // ProjectAdd adds to a project's amount, on top of the amount that the person saw approved.
 type ProjectAdd struct {
 	AmountMicroUSD   int64 `json:"amountMicroUSD"`
@@ -80,3 +87,23 @@ func (f Factory) ActOnProject(ctx context.Context, accessToken, project, act str
 	}
 	return f.call(ctx, http.MethodPost, accessToken, "/v1/projects/"+project+"/"+act, bytes.NewReader(raw), nil)
 }
+
+// StartPlan is POST /v1/projects with the caller's own token: the factory reads the umbrella issue, records the Start
+// on its project and answers that project's id. The same Start sent again adds nothing and has the same answer; a
+// refusal is an ErrRefused.
+func (f Factory) StartPlan(ctx context.Context, accessToken string, start PlanStart) (project string, err error) {
+	raw, err := json.Marshal(start)
+	if err != nil {
+		return "", fmt.Errorf("runrequest: %w", err)
+	}
+	var out struct {
+		Project string `json:"project"`
+	}
+	if err := f.call(ctx, http.MethodPost, accessToken, "/v1/projects", bytes.NewReader(raw), &out); err != nil {
+		return "", err
+	}
+	if !envelope.ValidID(out.Project) {
+		return "", fmt.Errorf("runrequest: the factory answers %q, no project id", out.Project)
+	}
+	return out.Project, nil
+}
````

- [ ] **Step 6: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1975,6 +1975,20 @@ issue. When the task asks about a dropped issue, a discard also discards the tas
 never takes a person's own token. A task whose issue is deleted on GitHub (`404` or `410` on a
 probe at most every 5 minutes) ends on its own, reason `issue_deleted`.
 
+### `POST /v1/projects` {#post-v1projects}
+
+Starts the issues of a [handoff's plan](#several-repositories) in their project, which the broker filed seconds before.
+It is the `/start` of [the routes below](#post-v1projectsprojectstart) for an umbrella issue that the factory may not
+have read yet: same callers, same record, same refusals. The body is `{umbrella: {repository, issue}, issues:
+[{repository, issue}], amountMicroUSD}`, and the answer is `200 {project}`, the project's id.
+
+- The factory reads the umbrella issue at once. It must be open and carry `projects.label`, else `404 project_unknown`
+  or `409 project_closed`. An umbrella that would be the twenty-first open project is `409 projects_full`.
+- It records the issues named that are still to start, for `amountMicroUSD`, and never for more than these issues may
+  cost now. The project's other issues are left alone.
+- The same request sent again adds nothing and has the same answer. `409 project_changed` means that GitHub does not list
+  one of the issues under the umbrella yet.
+
 ### `POST /v1/projects/{project}/start`, `/add`, `/pause`, `/resume` and `/stop` {#post-v1projectsprojectstart}
 
 What a person does with a [project]({{< relref "/docs/concepts/projects.md" >}}) that runs. Served on the same port while
````

- [ ] **Step 7: See them pass, phase 2's Start with them**

```bash
go test ./internal/factory/project ./internal/runrequest -count=1
go test ./internal/factory/api -run 'TestAPlan|Start|Project|TwoPeople' -count=1
go vet ./internal/app
```

- [ ] **Step 8: Commit**

```bash
git add internal website/content/docs
git commit -m "feat(factory): record a plan's start on a project no pass has seen"
```

## Task 4: A plan reads as its project's page will

The page, the terminal and the coding agent must show one order, one amount and one sentence. So the broker writes all of it, with the functions of phases 1 and 3: an issue that is not filed yet has its place in the plan for a number.

An issue's amount is the ceiling of its workflow in its own repository, which is what the factory records for it. The test of Task 3, `TestACeilingIsWhatTheCatalogueShows`, holds the two together.

**Files:**
- Create: `internal/projectwire/plan.go`, `internal/projectview/plan.go`
- Modify: `internal/projectview/filter.go`, `internal/projectview/releases.go`, `internal/projectview/steps.go`, `internal/intake/plan.go`, `internal/intake/outcome.go`, `internal/intake/revise.go`, `internal/intake/reviseprofile.go`, `internal/factory/catalogue/catalogue.go`, `internal/factory/catalogue/offer/offer.go`, `internal/factory/api/catalogue.go`, `internal/factory/api/server.go`, `internal/app/factory.go`, `internal/app/factory_projects.go`, `website/content/docs/reference/api.md`
- Test: `internal/projectview/plan_test.go` (new), `internal/intake/plan_test.go`, `internal/intake/repositories_test.go`, `internal/intake/revise_test.go`, `internal/intake/reviseprofile_test.go`, `internal/factory/api/catalogue_test.go`, `internal/app/factory_projects_test.go`

**Interfaces:**
- Consumes: `projectorder.Order` and `projectorder.Releases`; phase 3's words for a release
- Produces:
  - `projectwire.Plan` with `PlanProject`, `PlanStep`, `PlanIssue`, `PlanFiled`, `PlanRepository` and `PlanWorkflow`; `projectwire.NotMaintainer`
  - `type projectview.Planned struct { projectwire.PlanIssue; After []int; ToStart bool }`
  - `projectview.PlanOf(p projectwire.Plan, issues []Planned, releases func(repository string) string) projectwire.Plan`
  - `Issue.CeilingUSD`; `intake.Priced(p Plan, usd []float64) Plan`: each issue's amount, and their sum as the plan's
  - In the catalogue: `Starters []string`, who may start tasks there, for someone who may not; `Releases string`, which is `catalogue.ReleasesSeen`, `catalogue.ReleasesUnseen` or empty

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/app/factory_projects_test.go
+++ b/internal/app/factory_projects_test.go
@@ -7,9 +7,12 @@ import (
 	"testing"
 	"time"
 
+	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/project"
+	"github.com/Smana/maku/internal/factory/releases"
 )
 
 // The project poller is the leader's, reads only the repositories this factory has a connection
@@ -62,3 +65,17 @@ func TestProjectPollerReadsReleasesAsTheMerger(t *testing.T) {
 		}
 	}
 }
+
+// A plan shows a release before its first issue is filed: the catalogue says what the poller will ask for.
+func TestTheCatalogueSaysWhatThePollerWaitsFor(t *testing.T) {
+	sees := map[string]bool{"o/seen": true, "o/none": true}
+	p := &project.Poller{
+		Publishes: func(repo string) (config.Releases, bool) { return "", repo != "o/none" },
+		Versions:  func(repo string) (releases.Forge, bool) { return nil, sees[repo] },
+	}
+	for repo, want := range map[string]string{"o/seen": catalogue.ReleasesSeen, "o/unseen": catalogue.ReleasesUnseen, "o/none": ""} {
+		if got := releasesOf(p)(repo); got != want {
+			t.Errorf("%s: %q, want %q", repo, got, want)
+		}
+	}
+}
--- a/internal/factory/api/catalogue_test.go
+++ b/internal/factory/api/catalogue_test.go
@@ -222,6 +222,33 @@ func TestTheCatalogueSaysWhoStarts(t *testing.T) {
 	}
 }
 
+// A plan over several repositories shows who can start the part that its author may not, and where a release comes
+// before the next repository: both are the catalogue's to say.
+func TestTheCatalogueSaysWhoElseStartsAndWhatIsReleased(t *testing.T) {
+	path := "/v1/catalogue/" + coordPrimary
+	s := catalogueServer(true)
+	s.Releases = func(repository string) string {
+		if repository != coordPrimary {
+			t.Errorf("asked of %s", repository)
+		}
+		return catalogue.ReleasesSeen
+	}
+	for token, want := range map[string][]string{"human": nil, "nonmaint": {"smana"}, "slack": nil} {
+		at := path
+		if token == "slack" {
+			at += "?onBehalfOf=slack:T01ABC/U03GHI" // a colleague who may not start: a chat is not told who may
+		}
+		w := getAs(s.Handler(), token, at)
+		var c catalogue.Catalogue
+		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &c) != nil {
+			t.Fatalf("%s: %d %s", token, w.Code, w.Body)
+		}
+		if !slices.Equal(c.Starters, want) || c.Releases != catalogue.ReleasesSeen {
+			t.Errorf("%s: starters %q, releases %q, want %q", token, c.Starters, c.Releases, want)
+		}
+	}
+}
+
 // D33, extended: the broker lists the served repositories with its own system token for a
 // local-mode human. It sees every repository this factory serves and owns, without the per-human
 // GitHub read check (the broker has none to make for a local human), and never an unacknowledged
--- a/internal/intake/plan_test.go
+++ b/internal/intake/plan_test.go
@@ -51,6 +51,7 @@ func TestPlanHashCoversTheMaterialSetOnly(t *testing.T) {
 			p.NewProject = intake.NewProject{Title: "Ship the importer", Body: "What it is for."}
 		},
 		"ceiling":    func(p *intake.Plan) { p.Budget.CeilingUSD = 2.5 },
+		"its share":  func(p *intake.Plan) { p.Issues[0].CeilingUSD = 2.5 },
 		"budget src": func(p *intake.Plan) { p.Budget.Source = "channel:C1.maxCostUSD" },
 		"index":      func(p *intake.Plan) { p.Issues[0].Index = 2 },
 		"title":      func(p *intake.Plan) { p.Issues[0].Title = "docs: another" },
--- a/internal/intake/repositories_test.go
+++ b/internal/intake/repositories_test.go
@@ -17,9 +17,9 @@ func acrossPlan() (intake.Plan, map[string]intake.Class) {
 	p := finalBase()
 	p.Issues[1].Repository, p.Issues[1].Class = "owner/web", "site"
 	p.Hash = intake.Hash(p)
-	web := intake.ClassesFromCatalogue(catalogue.Catalogue{Repository: "owner/web", DefaultWorkflow: "site-solo",
+	web := intake.ClassesFromCatalogue(catalogue.Catalogue{Repository: "owner/web", DefaultWorkflow: "careful",
 		Classes:  []catalogue.Class{{Name: "site", Mode: catalogue.ModeLive, CeilingUSD: 5}},
-		Profiles: map[string]catalogue.Profile{"site-solo": {Roles: []string{"designer"}, Offered: true}}})
+		Profiles: map[string]catalogue.Profile{"careful": {Roles: []string{"planner", "implementer"}, Offered: true}}})
 	own := intake.ClassesFromCatalogue(docsCatalogue("owner/repository", false))
 	return p, intake.WithClasses(own, "Owner/web", web)
 }
@@ -49,10 +49,23 @@ func TestAPlanOverSeveralRepositories(t *testing.T) {
 		}
 	}
 	got := intake.Resuggest(intake.MaterialRoles(p, classes), classes)
-	if !slices.Equal(got.Issues[0].Roles, []string{"implementer"}) || !slices.Equal(got.Issues[1].Roles, []string{"designer"}) {
+	if !slices.Equal(got.Issues[0].Roles, []string{"implementer"}) || !slices.Equal(got.Issues[1].Roles, []string{"planner", "implementer"}) {
 		t.Fatalf("roles = %q, %q", got.Issues[0].Roles, got.Issues[1].Roles)
 	}
 	if a, b := got.Issues[0].Suggestion.Merge.Outcome, got.Issues[1].Suggestion.Merge.Outcome; a != catalogue.OutcomeMaintainer || b != catalogue.OutcomeAuto {
 		t.Fatalf("merge outcomes = %s, %s", a, b)
 	}
 }
+
+// Each issue of a plan in a project has an amount of its own, and the plan's is their sum, to the cent.
+func TestPriced(t *testing.T) {
+	p, _ := acrossPlan()
+	p.Budget.StepUpCeilingUSD = 12
+	got := intake.Priced(p, []float64{5.1, 10.2})
+	if got.Issues[0].CeilingUSD != 5.1 || got.Issues[1].CeilingUSD != 10.2 || got.Budget.CeilingUSD != 15.3 || got.Budget.StepUpCeilingUSD != 0 {
+		t.Fatalf("issues = %v and %v, budget = %+v", got.Issues[0].CeilingUSD, got.Issues[1].CeilingUSD, got.Budget)
+	}
+	if got.Hash != intake.Hash(got) || got.Hash == p.Hash || p.Issues[0].CeilingUSD != 0 {
+		t.Fatalf("hash = %s, of a plan whose hash was %s", got.Hash, p.Hash)
+	}
+}
--- a/internal/intake/revise_test.go
+++ b/internal/intake/revise_test.go
@@ -149,6 +149,7 @@ func TestReviseRejects(t *testing.T) {
 		{name: "issue index", mutate: func(p *intake.Plan) { p.Issues[0].Index = 2 }},
 		{name: "issue title", mutate: func(p *intake.Plan) { p.Issues[0].Title = "docs: rewritten" }},
 		{name: "issue repository", mutate: func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" }},
+		{name: "issue ceiling", mutate: func(p *intake.Plan) { p.Issues[0].CeilingUSD = 9 }},
 		{name: "issue class", mutate: func(p *intake.Plan) { p.Issues[0].Class = "other" }},
 		{name: "issue roles", mutate: func(p *intake.Plan) { p.Issues[0].Roles = []string{"admin"} }},
 		{name: "dependencies", mutate: func(p *intake.Plan) { p.Issues[1].DependsOn = nil }},
--- a/internal/intake/reviseprofile_test.go
+++ b/internal/intake/reviseprofile_test.go
@@ -90,6 +90,7 @@ func TestReviseProfileRejectsOtherEdits(t *testing.T) {
 		"title":    func(p *intake.Plan) { p.Issues[0].Title = "docs: rewritten" },
 		"home":     func(p *intake.Plan) { p.Issues[0].Repository = "owner/other" },
 		"project":  func(p *intake.Plan) { p.NewProject.Body = "For something else." },
+		"ceiling":  func(p *intake.Plan) { p.Issues[0].CeilingUSD = 9 },
 		"body":     func(p *intake.Plan) { p.Issues[0].Body += "\nD3: sneaked in" },
 		"class":    func(p *intake.Plan) { p.Issues[0].Class = "docs-links" },
 		"roles":    func(p *intake.Plan) { p.Issues[0].Roles = []string{"implementer"} },
new file mode 100644
--- /dev/null
+++ b/internal/projectview/plan_test.go
@@ -0,0 +1,177 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"fmt"
+	"slices"
+	"strings"
+	"testing"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// spotNodes is a plan of seven issues in three repositories, $5.10 each: four in platform, two in web that need
+// what two of the four bring, and one in lib that needs the first of web's. platform and web publish versions.
+func spotNodes() (projectwire.Plan, []Planned) {
+	issue := func(n int, repository, title string, after ...int) Planned {
+		return Planned{PlanIssue: projectwire.PlanIssue{Index: n, Repository: repository, Title: title, Workflow: "standard", MicroUSD: 5_100_000}, After: after, ToStart: true}
+	}
+	return projectwire.Plan{
+		Project: projectwire.PlanProject{Title: "Runs on spot nodes", Repository: platform},
+		Repositories: []projectwire.PlanRepository{{Repository: platform, CanStart: true}, {Repository: web, CanStart: true},
+			{Repository: lib, CanStart: true}},
+	}, []Planned{
+		issue(1, platform, "runs: the pool"), issue(2, platform, "factory: read the pool", 1), issue(3, platform, "page: show the node", 1),
+		issue(4, platform, "cli: maku run --pool", 1), issue(5, web, "factory: light tasks", 2), issue(6, web, "dashboards: cost by pool", 3),
+		issue(7, lib, "nodes: a spot pool", 5),
+	}
+}
+
+func publishes(repository string) string {
+	return map[string]string{platform: v1alpha1.ReleaseWaiting, web: v1alpha1.ReleaseUnseen}[repository]
+}
+
+// planText is a plan as its page reads: a line for each release, and for each issue with what it waits for.
+func planText(p projectwire.Plan) string {
+	var out []string
+	for _, s := range p.Steps {
+		for _, r := range s.Releases {
+			out = append(out, fmt.Sprintf("%d %s %s: %s %s (%d)", s.Number, r.Repository, r.State, r.Title, r.Text, r.WaitedBy))
+		}
+		for _, is := range s.Issues {
+			out = append(out, strings.TrimSpace(fmt.Sprintf("%d #%d %s", s.Number, is.Index, is.Waits)))
+		}
+	}
+	return strings.Join(out, "\n")
+}
+
+func TestAPlanHasTheStepsItsProjectWill(t *testing.T) {
+	plan, issues := spotNodes()
+	got := PlanOf(plan, issues, publishes)
+	if want := strings.Join([]string{
+		"1 #1",
+		"2 #2 Waits for “runs: the pool”",
+		"2 #3 Waits for “runs: the pool”",
+		"2 #4 Waits for “runs: the pool”",
+		"3 acme/platform waiting: You release platform once 2 of its 4 issues are merged. Maku sees the new version by itself. (2)",
+		"3 #5 Waits for a platform release with “factory: read the pool”",
+		"3 #6 Waits for a platform release with “page: show the node”",
+		"4 acme/web unseen: You release web once 1 of its 2 issues is merged. (1)",
+		"4 #7 Waits for a web release",
+	}, "\n"); planText(got) != want {
+		t.Errorf("got\n%s\nwant\n%s", planText(got), want)
+	}
+	if first := got.Steps[1].Issues[0]; first.Title != "factory: read the pool" || first.Workflow != "standard" || first.MicroUSD != 5_100_000 {
+		t.Errorf("issue 2 = %+v", first)
+	}
+
+	// Without a version to wait for, a merge is enough, and no release stands between the steps.
+	merged := PlanOf(plan, issues, func(string) string { return "" })
+	for _, s := range merged.Steps {
+		if len(s.Releases) != 0 {
+			t.Errorf("step %d has a release: %+v", s.Number, s.Releases)
+		}
+	}
+	if w := merged.Steps[3].Issues[0].Waits; w != "Waits for “factory: light tasks”" {
+		t.Errorf("issue 7 %q", w)
+	}
+}
+
+func TestAReleaseOfAPlanCountsWhatItNeeds(t *testing.T) {
+	plan, issues := spotNodes()
+	for name, tc := range map[string]struct {
+		issues []Planned
+		want   string
+	}{
+		"its only issue": {issues: []Planned{issues[0], {PlanIssue: projectwire.PlanIssue{Index: 2, Repository: web}, After: []int{1}}},
+			want: "once its issue is merged. Maku sees the new version by itself."},
+		"both of them": {issues: []Planned{issues[0], issues[1], {PlanIssue: projectwire.PlanIssue{Index: 3, Repository: web}, After: []int{1, 2}}},
+			want: "once its 2 issues are merged. Maku sees the new version by itself."},
+	} {
+		got := PlanOf(plan, tc.issues, publishes)
+		if r := got.Steps[len(got.Steps)-1].Releases[0]; r.Text != tc.want {
+			t.Errorf("%s: %q, want %q", name, r.Text, tc.want)
+		}
+	}
+}
+
+// The words above the button, and the button's.
+func TestWhatAStartDoes(t *testing.T) {
+	const starts = ", links them in this order, and starts each one when its turn comes."
+	others := func(repository string, starters ...string) projectwire.PlanRepository {
+		return projectwire.PlanRepository{Repository: repository, CanStartWhy: projectwire.NotMaintainer, Starters: starters}
+	}
+	for name, tc := range map[string]struct {
+		change func(p *projectwire.Plan, issues *[]Planned)
+		label  string
+		usd    float64
+		does   []string
+	}{
+		"a new project": {label: "Start 7 issues, up to $35.70", usd: 35.7,
+			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts}},
+		"of one repository": {change: func(_ *projectwire.Plan, is *[]Planned) { *is = (*is)[:4] }, label: "Start 4 issues, up to $20.40", usd: 20.4,
+			does: []string{"Maku files an umbrella issue and 4 issues in platform" + starts}},
+		"of one issue": {change: func(_ *projectwire.Plan, is *[]Planned) { *is = (*is)[:1] }, label: "Start 1 issue, up to $5.10", usd: 5.1,
+			does: []string{"Maku files an umbrella issue and 1 issue in platform" + starts}},
+		"a project that exists": {change: func(p *projectwire.Plan, is *[]Planned) {
+			p.Project.ID, p.Project.Issue, *is = "zrhrt6hq", 412, (*is)[4:]
+		},
+			label: "Start 3 issues, up to $15.30", usd: 15.3,
+			does: []string{"Maku files 3 issues in 2 repositories under this project, links them in this order, adds $15.30 to the project's amount, and starts each one when its turn comes."}},
+		"one repository is not theirs to start": {change: func(p *projectwire.Plan, _ *[]Planned) { p.Repositories[2] = others(lib, "sam", "kim") },
+			label: "Start 6 issues, up to $30.60", usd: 30.6,
+			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts,
+				"You can't start tasks in lib: its issue waits until @sam or @kim starts it from the project's page."}},
+		"two issues are not theirs, and nobody is named": {change: func(p *projectwire.Plan, _ *[]Planned) { p.Repositories[1] = others(web) },
+			label: "Start 5 issues, up to $25.50", usd: 25.5,
+			does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts,
+				"You can't start tasks in web: its 2 issues wait until a maintainer starts them from the project's page."}},
+		"none is theirs to start": {change: func(p *projectwire.Plan, _ *[]Planned) {
+			p.Repositories = []projectwire.PlanRepository{others(platform, "ann", "bo", "cy", "di", "ed"), others(web), others(lib, "sam")}
+		}, does: []string{"You can't start tasks in platform: ask @ann, @bo, @cy or 2 more.", "You can't start tasks in web: ask a maintainer.",
+			"You can't start tasks in lib: ask @sam."}},
+		"their GitHub account is not linked": {change: func(p *projectwire.Plan, _ *[]Planned) {
+			for i := range p.Repositories {
+				p.Repositories[i].CanStart, p.Repositories[i].CanStartWhy = false, "not_linked"
+			}
+		}, does: []string{"Maku files an umbrella issue and 7 issues in 3 repositories" + starts}},
+		"a start that was cut": {change: func(p *projectwire.Plan, is *[]Planned) {
+			p.Project.Issue = 1230
+			for i := range 2 {
+				(*is)[i].Filed = &projectwire.PlanFiled{Issue: 1231 + i}
+			}
+		}, label: "Start 7 issues, up to $35.70", usd: 35.7,
+			does: []string{"3 of 8 are filed already. Start files the rest" + starts}},
+		"a start that was cut before its end": {change: func(p *projectwire.Plan, is *[]Planned) {
+			p.Project.Issue = 1230
+			for i := range *is {
+				(*is)[i].Filed = &projectwire.PlanFiled{Issue: 1231 + i}
+			}
+		}, label: "Start 7 issues, up to $35.70", usd: 35.7,
+			does: []string{"All 8 are filed already. Start links them in this order, and starts each one when its turn comes."}},
+		"one that the developer filed by hand": {change: func(p *projectwire.Plan, is *[]Planned) {
+			p.Project.ID, p.Project.Issue, *is = "zrhrt6hq", 412, (*is)[:2]
+			(*is)[0].ToStart, (*is)[0].Filed = false, &projectwire.PlanFiled{Issue: 42}
+		}, label: "Start 1 issue, up to $5.10", usd: 5.1,
+			does: []string{"1 of 2 is filed already. Start files the rest, links them in this order, adds $5.10 to the project's amount, and starts each one when its turn comes."}},
+		"it is started": {change: func(p *projectwire.Plan, is *[]Planned) {
+			p.Started = true
+			for i := range *is {
+				(*is)[i].ToStart = false
+			}
+		}},
+	} {
+		t.Run(name, func(t *testing.T) {
+			plan, issues := spotNodes()
+			if tc.change != nil {
+				tc.change(&plan, &issues)
+			}
+			got := PlanOf(plan, issues, publishes)
+			if got.Label != tc.label || got.MicroUSD != int64(tc.usd*1e6+0.5) || !slices.Equal(got.Does, tc.does) {
+				t.Errorf("label %q, $%d, does\n%s\nwant %q and\n%s", got.Label, got.MicroUSD, strings.Join(got.Does, "\n"), tc.label, strings.Join(tc.does, "\n"))
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/projectview ./internal/intake ./internal/factory/api ./internal/app -run 'Plan|Priced|Revis|Catalogue|Releases' -count=1
```

Expected: no package builds, with `undefined: Planned`, `undefined: intake.Priced`, `s.Releases undefined` and `undefined: releasesOf`.

- [ ] **Step 3: Give each issue an amount**

`intake.Revise` still refuses an edit that changes a price. Only `Priced` writes one.

````diff
--- a/internal/intake/outcome.go
+++ b/internal/intake/outcome.go
@@ -137,7 +137,7 @@ func IsOutcomeRevision(base, candidate Plan) bool {
 		b, c := base.Issues[i], candidate.Issues[i]
 		changed = changed || NormalizeOutcome(c.Outcome) != NormalizeOutcome(b.Outcome)
 		if c.Index != b.Index || c.Repository != b.Repository || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
-			c.Profile != b.Profile || !slices.Equal(c.Roles, b.Roles) || !slices.Equal(c.DependsOn, b.DependsOn) {
+			c.Profile != b.Profile || c.CeilingUSD != b.CeilingUSD || !slices.Equal(c.Roles, b.Roles) || !slices.Equal(c.DependsOn, b.DependsOn) {
 			return false
 		}
 	}
--- a/internal/intake/plan.go
+++ b/internal/intake/plan.go
@@ -143,6 +143,9 @@ type Issue struct {
 	// DependsOn is the indices of the earlier issues this one waits for; `Compose` keeps only the
 	// values that name an earlier index, so a plan can be ordered but never circular.
 	DependsOn []int `json:"dependsOn"`
+	// CeilingUSD is the most this issue's task may cost, in a plan whose issues go into a project (Priced). It
+	// is 0 elsewhere: there the plan's budget says what one task may cost.
+	CeilingUSD float64 `json:"ceilingUSD,omitempty"`
 	// Suggestion is the planner's suggested profile and the merge outcome the broker computed:
 	// display, so a person sees it and confirms nothing by it. Nil when the plan was made without
 	// the factory's catalogue.
@@ -226,6 +229,20 @@ func (p Plan) Repositories() []string {
 	return out
 }
 
+// Priced is p with the most that each of its issues may cost, in dollars and in their order, and their sum as its
+// budget. The hash is renewed: an amount is part of what the person approves.
+func Priced(p Plan, usd []float64) Plan {
+	out := cloneRevision(p)
+	var total int64
+	for i := range out.Issues {
+		out.Issues[i].CeilingUSD = usd[i]
+		total += microUSD(usd[i])
+	}
+	out.Budget.CeilingUSD, out.Budget.StepUpCeilingUSD = float64(total)/1e6, 0
+	out.Hash = Hash(out)
+	return out
+}
+
 // Class is one row of the broker's class table: the roles a plan of that class carries and the
 // ceiling its work is charged against, from config or, per repository, from the factory's
 // catalogue. `Compose` reads it and `Check` refuses a class that is not in the table.
@@ -269,6 +286,8 @@ type materialIssue struct {
 	DependsOn []int    `json:"dependsOn"`
 	// Repository is the issue's own, absent when it is the plan's.
 	Repository string `json:"repository,omitempty"`
+	// CeilingMicroUSD is absent for an issue that has no amount of its own.
+	CeilingMicroUSD int64 `json:"ceilingMicroUSD,omitempty"`
 }
 
 // The ceiling is hashed in micro-dollars: two processes formatting a float64 the same way is a
@@ -302,6 +321,8 @@ func Material(p Plan) ([]byte, error) {
 			Roles:      list(is.Roles),
 			DependsOn:  list(is.DependsOn),
 			Repository: is.Repository,
+
+			CeilingMicroUSD: microUSD(is.CeilingUSD),
 		}
 		if p.APIVersion != APIVersionV1 {
 			mi.Profile = &is.Profile // "" is hashed too: the factory's choice is a promise
--- a/internal/intake/revise.go
+++ b/internal/intake/revise.go
@@ -199,7 +199,7 @@ func revisionMaterialChanged(base, candidate Plan) string {
 	for i := range base.Issues {
 		before, after := base.Issues[i], candidate.Issues[i]
 		if after.Index != before.Index || after.Repository != before.Repository || after.Title != before.Title || after.Class != before.Class || after.Profile != before.Profile ||
-			NormalizeOutcome(after.Outcome) != NormalizeOutcome(before.Outcome) ||
+			NormalizeOutcome(after.Outcome) != NormalizeOutcome(before.Outcome) || after.CeilingUSD != before.CeilingUSD ||
 			!slices.Equal(after.Roles, before.Roles) || !slices.Equal(after.DependsOn, before.DependsOn) {
 			return fmt.Sprintf("candidate issue %d changed protected material", i+1)
 		}
--- a/internal/intake/reviseprofile.go
+++ b/internal/intake/reviseprofile.go
@@ -29,7 +29,7 @@ func IsProfileRevision(base, candidate Plan) bool {
 		changed = changed || c.Profile != b.Profile
 		c.Profile, c.Suggestion = b.Profile, b.Suggestion
 		if c.Index != b.Index || c.Repository != b.Repository || c.Title != b.Title || c.Body != b.Body || c.Class != b.Class ||
-			NormalizeOutcome(c.Outcome) != NormalizeOutcome(b.Outcome) ||
+			NormalizeOutcome(c.Outcome) != NormalizeOutcome(b.Outcome) || c.CeilingUSD != b.CeilingUSD ||
 			!slices.Equal(c.Roles, b.Roles) || !slices.Equal(c.DependsOn, b.DependsOn) {
 			return false
 		}
````

- [ ] **Step 4: Let the catalogue say who may start, and what publishes**

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -775,6 +775,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	projects := func() *project.Poller {
 		return projectPoller(live, conns, choices, fenced, stopped, mgr.GetClient(), ledgers, ns, notifyProjectUpdated, m, log)
 	}
+	apiSrv.Releases = releasesOf(projects())
 	apiSrv.Mirror = func(ctx context.Context, repository string, issue int) (*factoryv1.Project, error) {
 		return projects().Mirror(ctx, repository, issue) // a Poller of its own: two people may start at once
 	}
--- a/internal/app/factory_projects.go
+++ b/internal/app/factory_projects.go
@@ -9,6 +9,7 @@ import (
 
 	"sigs.k8s.io/controller-runtime/pkg/client"
 
+	"github.com/Smana/maku/internal/factory/catalogue"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/fmetrics"
@@ -42,3 +43,16 @@ func projectPoller(cfg config.Source, conns *repoConns, choices *ownChoices, fen
 		NotifyProjectUpdated: notify,
 		Log:                  log.With("poller", "projects")}
 }
+
+// releasesOf is the catalogue's answer on what a repository publishes, from what p asks before it waits for a version.
+func releasesOf(p *project.Poller) func(repository string) string {
+	return func(repository string) string {
+		if _, publishes := p.Publishes(repository); !publishes {
+			return ""
+		}
+		if _, seen := p.Versions(repository); !seen {
+			return catalogue.ReleasesUnseen
+		}
+		return catalogue.ReleasesSeen
+	}
+}
--- a/internal/factory/api/catalogue.go
+++ b/internal/factory/api/catalogue.go
@@ -153,6 +153,12 @@ func (s *Server) catalogue(w http.ResponseWriter, r *http.Request) {
 		return
 	}
 	c.Starter = login != "" && rc.MayStart(login, cfg.Budgets)
+	if !c.Starter && !p.Sponsored {
+		c.Starters = rc.Maintainers
+	}
+	if s.Releases != nil {
+		c.Releases = s.Releases(rc.Name)
+	}
 	if p.Sponsored {
 		if sp := cfg.SponsoredBy(p.ID); sp != nil {
 			c.Principal = &catalogue.PrincipalCaps{MaxCostUSD: sp.MaxCostUSD, DailyUSD: sp.DailyUSD}
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -183,6 +183,8 @@ type Server struct {
 	Writers func(ctx context.Context, repository, login string) (bool, error)
 	// InstallUnsafe is the factory's banner codes (GET /v1/install, v4 D3); nil lists none.
 	InstallUnsafe func() []string
+	// Releases is the catalogue's answer on what a repository publishes; nil says nothing of it.
+	Releases func(repository string) string
 	// StagesCache holds each repository's folded stage report for the catalogue's typical cost (WR5).
 	StagesCache *stages.Cache
 	// RoutineState reads and updates operational pause flags and skip diagnostics for upkeep routines.
--- a/internal/factory/catalogue/catalogue.go
+++ b/internal/factory/catalogue/catalogue.go
@@ -36,6 +36,12 @@ const (
 // NoTemplate is Profile.NotOffered for a profile that sets no template (P15).
 const NoTemplate = offer.NoTemplate
 
+// A Catalogue's Releases.
+const (
+	ReleasesSeen   = offer.ReleasesSeen
+	ReleasesUnseen = offer.ReleasesUnseen
+)
+
 // Catalogue is one repository's offer, as one caller sees it.
 type Catalogue = offer.Catalogue
 
--- a/internal/factory/catalogue/offer/offer.go
+++ b/internal/factory/catalogue/offer/offer.go
@@ -34,6 +34,13 @@ const NoTemplate = "no_template"
 // FromPlatform is a Catalogue's DefaultFrom when the platform chose the default workflow.
 const FromPlatform = "platform"
 
+// A Catalogue's Releases, for a repository that publishes versions: the factory sees them, or it has no merger App
+// to read their checks with.
+const (
+	ReleasesSeen   = "seen"
+	ReleasesUnseen = "unseen"
+)
+
 // Catalogue is one repository's offer, as one caller sees it. Since the workflow left the class
 // (WF4), every class offers the same workflows: Profiles, DefaultWorkflow first.
 type Catalogue struct {
@@ -44,8 +51,13 @@ type Catalogue struct {
 	Maintainer     bool        `json:"maintainer"`
 	// Starter is whether the caller may start a task here: a maintainer, or anyone with write
 	// access where access.start: write is in effect (developer review gap 1). The factory sets it.
-	Starter bool    `json:"starter,omitempty"`
-	Classes []Class `json:"classes"`
+	Starter bool `json:"starter,omitempty"`
+	// Starters are the repository's maintainers, for a person who may not start a task here: whom to ask.
+	Starters []string `json:"starters,omitempty"`
+	// Releases says that another repository's issue waits for a version of this one and not for a merge, and how the
+	// factory learns of it: ReleasesSeen or ReleasesUnseen. Empty where a merge is enough.
+	Releases string  `json:"releases,omitempty"`
+	Classes  []Class `json:"classes"`
 	// DefaultWorkflow is the workflow a task runs when no label names one: the repository's
 	// workflow.default (WF3).
 	DefaultWorkflow string `json:"defaultWorkflow"`
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -2106,7 +2106,8 @@ it is mounted whenever the API is. Callers:
 - A human token reads it as themselves: `maintainer` is whether their linked GitHub login is in the
   repository's `maintainers`, and `false` for a login that is not linked. `starter` is whether they
   may start a task: a maintainer, or anyone where the repository's `access.start: write` is in
-  effect; the web **Start** is offered on it, and GitHub's write check still applies.
+  effect; the web **Start** is offered on it, and GitHub's write check still applies. For a person who may not,
+  `starters` are the maintainers' logins.
 - A sponsored principal names the Slack user it reads for in `?onBehalfOf=slack:<team>/<user>`,
   resolved exactly as [`POST /v1/tasks`](#post-v1tasks) resolves it (the config's map, else the
   self-serve link); `maintainer` is that login's. Without `onBehalfOf`, `403 human_only`; for a user
@@ -2140,6 +2141,9 @@ caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:
 
 - **The default workflow:** what a task runs when no label names one. `defaultFrom` is the repository's own file when
   it [picked it]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}}), else `platform`.
+- **Releases:** `releases` is there when the repository's own file says that it publishes versions: an issue of another
+  repository then waits for one, not for a merge. `seen` when the factory can read their checks, `unseen` without a
+  merger App.
 - **Classes offered:** every class of the repository except `revert` (the factory's own), adopted
   classes (`author.adopt`: another author's pull requests) and oracle classes (their tasks come from a
   detector). `review` is always offered, from the factory default when the repository omits it.
````

- [ ] **Step 5: Write the plan by step**

````diff
--- a/internal/projectview/filter.go
+++ b/internal/projectview/filter.go
@@ -30,6 +30,8 @@ type Viewer struct {
 	// CanRelease answers true for a repository where the viewer may push a tag, and so make a release. Nil, or
 	// false when nobody can tell, makes a release a fact and not something to do.
 	CanRelease func(repository string) bool
+	// title, when set, is the name of an issue that has no number yet: one of a plan.
+	title func(issue int32) string
 }
 
 // reads fails closed: no repository, or no check, reads nothing.
@@ -45,6 +47,14 @@ func (v Viewer) sees(repository string, issue int32) bool {
 	return v.reads(repository) && (v.Hides == nil || !v.Hides(repository, issue))
 }
 
+// name is how the words for v name b in a sentence about home's issues.
+func (v Viewer) name(home string, b v1alpha1.ProjectBlocker) string {
+	if v.title != nil {
+		return "“" + v.title(b.Issue) + "”"
+	}
+	return ref(home, b.Repository, int(b.Issue))
+}
+
 // Live is what only a live room knows of a task, keyed by room id in Filter's argument: its
 // status line, whether it waits on the viewer and what for, and who started the task.
 type Live struct {
new file mode 100644
--- /dev/null
+++ b/internal/projectview/plan.go
@@ -0,0 +1,167 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectview
+
+import (
+	"fmt"
+	"strings"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/projectorder"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// Planned is an issue of a plan, with what its page does not show of it.
+type Planned struct {
+	projectwire.PlanIssue
+	After   []int // the issues that it comes after, by index
+	ToStart bool  // its start is still to come, and a Start may do it: not for one that someone filed by hand
+}
+
+// PlanOf is p with the steps of issues and the words around its Start. The steps and what stands between them are
+// those its project will have, by the same rules and in the same words: only an issue's name is its title, for it
+// has no number yet. releases is how a version of a repository is heard of, v1alpha1.ReleaseWaiting or
+// ReleaseUnseen, and empty where merged is enough.
+func PlanOf(p projectwire.Plan, issues []Planned, releases func(repository string) string) projectwire.Plan {
+	members := make([]v1alpha1.ProjectMember, len(issues))
+	at, in := map[int]Planned{}, map[string]int{}
+	for i, is := range issues {
+		at[is.Index] = is
+		in[strings.ToLower(is.Repository)]++
+		members[i] = v1alpha1.ProjectMember{Repository: is.Repository, Issue: int32(is.Index)} // #nosec G115 -- a plan has 20 issues at most
+		for _, n := range is.After {
+			b := v1alpha1.ProjectBlocker{Repository: at[n].Repository, Issue: int32(n)} // #nosec G115 -- as above
+			if state := releases(b.Repository); state != "" && !strings.EqualFold(b.Repository, is.Repository) {
+				b.Release = &v1alpha1.ProjectRelease{State: state}
+			}
+			members[i].BlockedBy = append(members[i].BlockedBy, b)
+		}
+	}
+	all := func(string) bool { return true } // the person wrote the plan, and writes every repository in it
+	author := Viewer{CanRead: all, CanRelease: all, title: func(issue int32) string { return at[int(issue)].Title }}
+	for i, place := range projectorder.Order(members) {
+		for len(p.Steps) < place.Step {
+			p.Steps = append(p.Steps, projectwire.PlanStep{Number: len(p.Steps) + 1})
+		}
+		is := issues[i].PlanIssue
+		if place.Why != "" {
+			is.Waits = heldBy(members[i], place, author)
+		}
+		p.Steps[place.Step-1].Issues = append(p.Steps[place.Step-1].Issues, is)
+	}
+	for i, r := range projectorder.Releases(members) {
+		out, how := releaseOf(r, p.Project.Repository, author, false)
+		out.Text, out.WaitedBy = onceMerged(len(r.Gathers), in[strings.ToLower(r.Repository)]), len(r.Holds)
+		if i == 0 { // once on a page is enough
+			out.Text += " " + how
+		}
+		p.Steps[r.Step-1].Releases = append(p.Steps[r.Step-1].Releases, out)
+	}
+	addStart(&p, issues, in)
+	return p
+}
+
+// onceMerged says what a release needs, n of a repository's issues in the plan, which the steps above it name.
+func onceMerged(n, of int) string {
+	switch {
+	case of == 1:
+		return "once its issue is merged."
+	case n == of:
+		return fmt.Sprintf("once its %d issues are merged.", of)
+	case n == 1:
+		return fmt.Sprintf("once 1 of its %d issues is merged.", of)
+	}
+	return fmt.Sprintf("once %d of its %d issues are merged.", n, of)
+}
+
+// addStart counts what p's Start starts, and says what it does. in is how many issues each repository has.
+func addStart(p *projectwire.Plan, issues []Planned, in map[string]int) {
+	may, filed := map[string]bool{}, 0
+	for _, r := range p.Repositories {
+		may[strings.ToLower(r.Repository)] = r.CanStart
+	}
+	for _, is := range issues {
+		if is.Filed != nil {
+			filed++
+		}
+		if is.ToStart && may[strings.ToLower(is.Repository)] {
+			p.Issues, p.MicroUSD = p.Issues+1, p.MicroUSD+is.MicroUSD
+		}
+	}
+	if p.Started {
+		return
+	}
+	var others []string // what each repository that is not the person's to start waits for
+	for _, r := range p.Repositories {
+		if r.CanStart || r.CanStartWhy != projectwire.NotMaintainer {
+			continue
+		}
+		name, who := projectwire.RepositoryName(p.Project.Repository, r.Repository), starters(r.Starters)
+		switch n := in[strings.ToLower(r.Repository)]; {
+		case p.Issues == 0:
+			others = append(others, "You can't start tasks in "+name+": ask "+who+".")
+		case n == 1:
+			others = append(others, "You can't start tasks in "+name+": its issue waits until "+who+" starts it from the project's page.")
+		default:
+			others = append(others, fmt.Sprintf("You can't start tasks in %s: its %d issues wait until %s starts them from the project's page.", name, n, who))
+		}
+	}
+	if p.Issues == 0 && len(others) > 0 {
+		p.Does = others
+		return
+	}
+	amount := ""
+	if p.Project.ID != "" {
+		amount = ", adds " + usd(p.MicroUSD) + " to the project's amount"
+	}
+	p.Does = append([]string{whatIsFiled(p, issues, filed, len(in)) + "links them in this order" + amount + ", and starts each one when its turn comes."}, others...)
+	if p.Issues > 0 {
+		p.Label = "Start " + counted(p.Issues) + ", up to " + usd(p.MicroUSD)
+	}
+}
+
+// whatIsFiled is how the sentence about a Start begins: what it files or, after one that was cut short, the rest.
+func whatIsFiled(p *projectwire.Plan, issues []Planned, filed, repositories int) string {
+	where := fmt.Sprintf("in %d repositories", repositories)
+	if repositories == 1 {
+		where = "in " + projectwire.RepositoryName(p.Project.Repository, issues[0].Repository)
+	}
+	all, makes := len(issues), p.Project.ID == ""
+	if makes { // its umbrella issue is filed first
+		if all++; p.Project.Issue > 0 {
+			filed++
+		}
+	}
+	switch {
+	case filed == all:
+		return fmt.Sprintf("All %d are filed already. Start ", all)
+	case filed == 1:
+		return fmt.Sprintf("1 of %d is filed already. Start files the rest, ", all)
+	case filed > 0:
+		return fmt.Sprintf("%d of %d are filed already. Start files the rest, ", filed, all)
+	case makes:
+		return "Maku files an umbrella issue and " + counted(len(issues)) + " " + where + ", "
+	}
+	return "Maku files " + counted(len(issues)) + " " + where + " under this project, "
+}
+
+// starters names who may start a repository's tasks.
+func starters(logins []string) string {
+	if len(logins) == 0 {
+		return "a maintainer"
+	}
+	var names []string
+	for _, l := range logins {
+		names = append(names, "@"+l)
+	}
+	names = few(names, 0)
+	last := len(names) - 1
+	return strings.TrimPrefix(strings.Join(names[:last], ", ")+" or "+names[last], " or ")
+}
+
+func counted(issues int) string {
+	if issues == 1 {
+		return "1 issue"
+	}
+	return fmt.Sprintf("%d issues", issues)
+}
--- a/internal/projectview/releases.go
+++ b/internal/projectview/releases.go
@@ -138,7 +138,7 @@ func whenMerged(r projectorder.Release, v Viewer) (words string, all bool) {
 
 // awaited is the release that has to hold by, issues of one repository, as an issue of home waits for it, and what
 // to add when that is all it waits for. shared is whether the release holds others too: then it names its own.
-func awaited(home string, by []v1alpha1.ProjectBlocker, shared bool) (name, howFar string) {
+func awaited(home string, by []v1alpha1.ProjectBlocker, shared bool, v Viewer) (name, howFar string) {
 	far := furthest(by)
 	name = projectwire.RepositoryName(home, by[0].Repository)
 	switch far.State {
@@ -157,7 +157,7 @@ func awaited(home string, by []v1alpha1.ProjectBlocker, shared bool) (name, howF
 	if shared {
 		var with []string
 		for _, b := range by {
-			with = append(with, ref(b.Repository, b.Repository, int(b.Issue)))
+			with = append(with, v.name(b.Repository, b))
 		}
 		name += " with " + projectwire.AndList(few(with, 0))
 	}
--- a/internal/projectview/steps.go
+++ b/internal/projectview/steps.go
@@ -157,7 +157,7 @@ func heldBy(m v1alpha1.ProjectMember, at projectorder.Place, v Viewer) string {
 			releases[i] = append(releases[i], b)
 			continue
 		}
-		name := ref(m.Repository, b.Repository, int(b.Issue))
+		name := v.name(m.Repository, b)
 		named = append(named, name)
 		switch one := len(at.By) == 1; {
 		case after != "":
@@ -173,7 +173,7 @@ func heldBy(m v1alpha1.ProjectMember, at projectorder.Place, v Viewer) string {
 	}
 	named = few(named, unread)
 	for _, of := range releases {
-		name, howFar := awaited(m.Repository, of, at.Shared)
+		name, howFar := awaited(m.Repository, of, at.Shared, v)
 		if named = append(named, name); len(at.By) == len(of) { // it waits for nothing else
 			after = howFar
 		}
new file mode 100644
--- /dev/null
+++ b/internal/projectwire/plan.go
@@ -0,0 +1,83 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package projectwire
+
+// NotMaintainer is a PlanRepository's CanStartWhy when its tasks are someone else's to start: its Starters'.
+const NotMaintainer = "not_maintainer"
+
+// Plan is a project before it starts, as the person who approves it reads it: the steps of its page, from the plan
+// alone. An issue has its place in the plan for a number until it is filed, and its text is the plan's. The steps,
+// the amounts and the words are the broker's, so the page, the terminal and the coding agent say one thing.
+type Plan struct {
+	Project PlanProject `json:"project"`
+	Steps   []PlanStep  `json:"steps"`
+	// Repositories are those the plan files in, in its order.
+	Repositories []PlanRepository `json:"repositories"`
+	// Issues and MicroUSD are what Start starts, and the most that may cost: an issue that is not the person's to
+	// start is filed and not counted.
+	Issues   int   `json:"issues"`
+	MicroUSD int64 `json:"microUSD"`
+	// Does says what Start does, a sentence each. Label is the button's, absent when there is nothing to press.
+	Does  []string `json:"does,omitempty"`
+	Label string   `json:"label,omitempty"`
+	// Started: nothing of it is left for the person to start, and the project has a page of its own.
+	Started bool `json:"started,omitempty"`
+}
+
+// PlanProject is the project that the issues go into: one that exists has its ID, and one that the plan makes its
+// Body, then its umbrella issue once that is filed.
+type PlanProject struct {
+	ID         string `json:"id,omitempty"`
+	Title      string `json:"title"`
+	Body       string `json:"body,omitempty"`
+	Repository string `json:"repository"`
+	URL        string `json:"url,omitempty"`
+	Issue      int    `json:"issue,omitempty"`
+}
+
+// PlanStep is the issues that come after one of the step before, and what other repositories release before them.
+type PlanStep struct {
+	Number   int         `json:"number"`
+	Releases []Release   `json:"releases,omitempty"`
+	Issues   []PlanIssue `json:"issues"`
+}
+
+// PlanIssue is an issue of a plan, by its place there.
+type PlanIssue struct {
+	Index      int    `json:"index"`
+	Repository string `json:"repository"`
+	Title      string `json:"title"`
+	// Workflow is the one that runs, its repository's default included. MicroUSD is the most it may cost.
+	Workflow string `json:"workflow"`
+	MicroUSD int64  `json:"microUSD"`
+	// Outcome is what the issue asks for, absent for a change.
+	Outcome string `json:"outcome,omitempty"`
+	// Waits is what has to happen before it starts, absent for an issue that starts at once.
+	Waits string     `json:"waits,omitempty"`
+	Filed *PlanFiled `json:"filed,omitempty"`
+}
+
+// PlanFiled is the issue on GitHub.
+type PlanFiled struct {
+	Issue int    `json:"issue"`
+	URL   string `json:"url"`
+}
+
+// PlanRepository is what the person may do with the plan's issues in one repository.
+type PlanRepository struct {
+	Repository string `json:"repository"`
+	CanStart   bool   `json:"canStart"`
+	// CanStartWhy is why not, and Starters are the GitHub logins of those who may when it is NotMaintainer.
+	CanStartWhy string   `json:"canStartWhy,omitempty"`
+	Starters    []string `json:"starters,omitempty"`
+	// Workflows are those the person may give an issue, the repository's default first. Empty: it is a maintainer's
+	// choice.
+	Workflows []PlanWorkflow `json:"workflows,omitempty"`
+}
+
+// PlanWorkflow is a workflow, and the most an issue may cost with it.
+type PlanWorkflow struct {
+	Name        string `json:"name"`
+	Description string `json:"description,omitempty"`
+	MicroUSD    int64  `json:"microUSD"`
+}
````

- [ ] **Step 6: See them pass**

```bash
go test ./internal/projectview ./internal/projectwire ./internal/intake -count=1
go test ./internal/factory/api ./internal/app -run 'Plan|Catalogue|Releases' -count=1
```

- [ ] **Step 7: Commit**

```bash
git add internal website/content/docs
git commit -m "feat(projects): show a plan as its project's page will"
```

## Task 5: One press files, links and starts

This is the largest task, because the check and the Start read one thing: what the person approved.

| Question | Answer |
|---|---|
| How long is one press? | It files for about 3 seconds from a page and 15 from a coding agent, then answers `more`, with how far it is. The caller presses again by itself |
| What does it start? | The issues of the repositories where the person may start tasks, when the App filed them. The others are linked, and wait on the project's page |
| What if the amount changed since it was shown? | `409 plan_changed`. The person approves the new one |
| What if somebody edited an issue before it was started? | `409 edited_issue`, with its name. Nothing is started |
| What if the answer is lost? | The next press asks the factory for the same Start, which adds nothing |
| What about an older `maku`? | It would file everything in one repository. A client says `?projects=1` when it can start such a plan. Without it, the check is `409 update_maku` |

The migration's file takes the day's date. Its name must sort after every other one.

**Files:**
- Create: `internal/humanapi/handoffprojectstart.go`, `internal/humanapi/handoffapproval.go`, `internal/store/migrations/20270101120000_handoff_project.sql`
- Modify: `internal/store/handoffs.go`, `internal/store/handoffslices.go`, `internal/store/migrations/kustomization.yaml`, `internal/humanapi/handoff.go`, `internal/humanapi/handofffiled.go`, `internal/humanapi/handoffproject.go`, `internal/humanapi/mcpstart.go`, `internal/humanapi/refusals.go`, `internal/humanapi/runcreate.go`, `internal/humanapi/server.go`, `internal/app/access.go`, `internal/app/broker.go`, `website/content/docs/reference/api.md`, `website/content/docs/reference/room-log.md`
- Generated: `internal/store/migrations/atlas.sum`
- Test: `internal/humanapi/handoffprojectstart_test.go` (new), `internal/humanapi/handoffapproval_test.go` (new), `internal/app/issuelinks_test.go` (new), `internal/store/handoffslices_test.go`, `internal/store/migrations/embed_test.go`, `internal/humanapi/handoff_test.go`, `internal/humanapi/handoffacross_test.go`, `internal/humanapi/handofffiled_test.go`, `internal/humanapi/projects_test.go`, `internal/humanapi/refusals_test.go`

**Interfaces:**
- Consumes: `forge.ConnectLinks`, `runrequest.PlanStart`, `(runrequest.Factory).StartPlan`, `intake.Priced`, `projectview.PlanOf`; from the workflow fixes, `HandoffStarts` and `RecordHandoffSlice`
- Produces:
  - `store.UmbrellaSlice = 100`; `type store.FiledSlice struct { Slice, Issue int; ToStart bool }`; `(*Store).RecordHandoffSlice(ctx context.Context, handoff string, f FiledSlice, now time.Time) error`; `(*Store).RecordSlicesStarted(ctx context.Context, handoff string, slices []int) error`
  - `humanapi.IssueStarter` gains `LinkIssues(ctx context.Context, umbrella IssueRef, issues []IssueLinks) error` and `EditedIssue(ctx context.Context, issues []IssueRef) (issue IssueRef, edited bool, err error)`
  - `type humanapi.ProjectStarter interface { StartPlan(ctx context.Context, accessToken string, start runrequest.PlanStart) (project string, err error) }` and `Server.ProjectStarts`
  - On the wire: `approval` in the answer of `POST /api/handoffs/{id}/check`, which takes `issue`; `more` and `text` in the answer of `/start`
  - `GET /plans/{id}`, the address of the approval page

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/app/issuelinks_test.go
@@ -0,0 +1,118 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"crypto/rand"
+	"crypto/rsa"
+	"crypto/x509"
+	"encoding/json"
+	"encoding/pem"
+	"fmt"
+	"io"
+	"net/http"
+	"net/http/httptest"
+	"os"
+	"path/filepath"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/github"
+	"github.com/Smana/maku/internal/httpx"
+	"github.com/Smana/maku/internal/humanapi"
+)
+
+// issueStarterOn is the broker's App on a GitHub that answers as mux does, each token counted by the repositories it
+// was asked for.
+func issueStarterOn(t *testing.T, mux *http.ServeMux) (g githubIssueStarter, scopes *[][]string) {
+	t.Helper()
+	key, err := rsa.GenerateKey(rand.Reader, 2048)
+	if err != nil {
+		t.Fatal(err)
+	}
+	dir := t.TempDir()
+	for file, content := range map[string][]byte{"app_id": []byte("42\n"),
+		"private_key": pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})} {
+		if err := os.WriteFile(filepath.Join(dir, file), content, 0o600); err != nil {
+			t.Fatal(err)
+		}
+	}
+	scopes = &[][]string{}
+	mux.HandleFunc("GET /repos/{owner}/{repo}/installation", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9}`) })
+	mux.HandleFunc("POST /app/installations/9/access_tokens", func(w http.ResponseWriter, r *http.Request) {
+		var in struct {
+			Repositories []string `json:"repositories"`
+		}
+		_ = json.NewDecoder(r.Body).Decode(&in)
+		*scopes = append(*scopes, in.Repositories)
+		w.WriteHeader(http.StatusCreated)
+		_, _ = fmt.Fprintf(w, `{"token":"ghs_links","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
+	})
+	srv := httptest.NewTLSServer(mux)
+	t.Cleanup(srv.Close)
+	roots := x509.NewCertPool()
+	roots.AddCert(srv.Certificate())
+	return githubIssueStarter{app: &github.App{Dir: dir, API: srv.URL, HC: httpx.New(5*time.Second, roots), Now: time.Now}}, scopes
+}
+
+// The broker links a started plan through one token over its repositories and the umbrella's, once each.
+func TestTheIssueStarterLinksAcrossRepositories(t *testing.T) {
+	var writes []string
+	mux := http.NewServeMux()
+	mux.HandleFunc("GET /repos/{owner}/{repo}/issues/{n}", func(w http.ResponseWriter, r *http.Request) {
+		_, _ = fmt.Fprintf(w, `{"id":%d%s}`, len(r.PathValue("repo")), r.PathValue("n")) // app#2 is 32, web#1 is 31
+	})
+	mux.HandleFunc("GET /repos/{owner}/{repo}/issues/{n}/{links...}", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) })
+	mux.HandleFunc("POST /repos/{owner}/{repo}/issues/{n}/{links...}", func(w http.ResponseWriter, r *http.Request) {
+		raw, _ := io.ReadAll(r.Body)
+		writes = append(writes, strings.TrimPrefix(strings.ToLower(r.URL.Path), "/repos/acme/")+" "+strings.TrimSpace(string(raw)))
+		w.WriteHeader(http.StatusCreated)
+		_, _ = io.WriteString(w, `{}`)
+	})
+	g, scopes := issueStarterOn(t, mux)
+
+	first, second := humanapi.IssueRef{Repository: "acme/app", Number: 2}, humanapi.IssueRef{Repository: "acme/web", Number: 1}
+	if err := g.LinkIssues(t.Context(), humanapi.IssueRef{Repository: "Acme/app", Number: 1},
+		[]humanapi.IssueLinks{{IssueRef: first}, {IssueRef: second, BlockedBy: []humanapi.IssueRef{first}}}); err != nil {
+		t.Fatal(err)
+	}
+	if len(*scopes) != 1 || !slices.Equal((*scopes)[0], []string{"app", "web"}) {
+		t.Errorf("tokens minted over %q, want one over app and web", *scopes)
+	}
+	if want := []string{`app/issues/1/sub_issues {"sub_issue_id":32}`, `app/issues/1/sub_issues {"sub_issue_id":31}`,
+		`web/issues/1/dependencies/blocked_by {"issue_id":32}`}; !slices.Equal(writes, want) {
+		t.Errorf("links:\n got %q\nwant %q", writes, want)
+	}
+}
+
+// An issue's text is the one that was filed until someone edits its body or renames it.
+func TestTheIssueStarterSaysWhichIssueWasEdited(t *testing.T) {
+	filed := `"createdAt":"2027-01-01T08:00:00Z"`
+	for _, tc := range []struct {
+		name, web string // what GitHub says of acme/web#1
+		want      bool
+	}{
+		{"never edited", filed, false},
+		{"its body was edited", filed + `,"lastEditedAt":"2027-01-01T09:00:00Z"`, true},
+		{"it was renamed", filed + `,"timelineItems":{"nodes":[{"createdAt":"2027-01-01T09:00:00Z"}]}`, true},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			mux := http.NewServeMux()
+			mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
+				var in struct {
+					Variables struct{ Name string }
+				}
+				_ = json.NewDecoder(r.Body).Decode(&in)
+				_, _ = fmt.Fprintf(w, `{"data":{"repository":{"issue":{%s}}}}`, map[string]string{"app": filed, "web": tc.web}[in.Variables.Name])
+			})
+			g, _ := issueStarterOn(t, mux)
+			web := humanapi.IssueRef{Repository: "acme/web", Number: 1}
+			got, edited, err := g.EditedIssue(t.Context(), []humanapi.IssueRef{{Repository: "acme/app", Number: 2}, {Repository: "acme/app", Number: 3}, web})
+			if err != nil || edited != tc.want || edited && got != web {
+				t.Fatalf("edited = %v %s, %v", edited, got, err)
+			}
+		})
+	}
+}
--- a/internal/humanapi/handoff_test.go
+++ b/internal/humanapi/handoff_test.go
@@ -498,6 +498,7 @@ type fakeHandoffStarts struct {
 // fakeSlice is one handoff_slices row, by the rules of *store.Store's statements.
 type fakeSlice struct {
 	issue        int
+	toStart      bool
 	tried, until time.Time
 }
 
@@ -517,7 +518,7 @@ func (f *fakeHandoffStarts) FiledSlices(_ context.Context, handoff string) ([]st
 	var out []store.FiledSlice
 	for _, n := range slices.Sorted(maps.Keys(f.slices[handoff])) {
 		if s := f.slices[handoff][n]; s.issue > 0 {
-			out = append(out, store.FiledSlice{Slice: n, Issue: s.issue})
+			out = append(out, store.FiledSlice{Slice: n, Issue: s.issue, ToStart: s.toStart})
 		}
 	}
 	return out, nil
@@ -538,14 +539,14 @@ func (f *fakeHandoffStarts) ClaimHandoffSlice(_ context.Context, handoff string,
 	return s.tried, true, nil
 }
 
-func (f *fakeHandoffStarts) RecordHandoffSlice(_ context.Context, handoff string, n, issue int, now time.Time) error {
+func (f *fakeHandoffStarts) RecordHandoffSlice(_ context.Context, handoff string, rec store.FiledSlice, now time.Time) error {
 	f.mu.Lock()
 	defer f.mu.Unlock()
-	if f.slice(handoff, n) == nil {
-		f.slices[handoff][n] = &fakeSlice{tried: now, until: now}
+	if f.slice(handoff, rec.Slice) == nil {
+		f.slices[handoff][rec.Slice] = &fakeSlice{tried: now, until: now}
 	}
-	if s := f.slices[handoff][n]; s.issue == 0 {
-		s.issue = issue
+	if s := f.slices[handoff][rec.Slice]; s.issue == 0 {
+		s.issue, s.toStart = rec.Issue, rec.ToStart
 	}
 	return nil
 }
@@ -572,10 +573,25 @@ func (f *fakeHandoffStarts) RecordHandoffStart(_ context.Context, h store.Handof
 	return nil
 }
 
+func (f *fakeHandoffStarts) RecordSlicesStarted(_ context.Context, handoff string, slices []int) error {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	for _, n := range slices {
+		f.slice(handoff, n).toStart = f.err != nil
+	}
+	return f.err
+}
+
 func (f *fakeIssueStarter) FindIssue(context.Context, string, string, time.Time) (StartIssueResult, bool, error) {
 	return StartIssueResult{}, false, nil
 }
 
+func (f *fakeIssueStarter) LinkIssues(context.Context, IssueRef, []IssueLinks) error { return nil }
+
+func (f *fakeIssueStarter) EditedIssue(context.Context, []IssueRef) (IssueRef, bool, error) {
+	return IssueRef{}, false, nil
+}
+
 func (f *fakeIssueStarter) StartIssue(_ context.Context, req StartIssueRequest) (StartIssueResult, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
--- a/internal/humanapi/handoffacross_test.go
+++ b/internal/humanapi/handoffacross_test.go
@@ -19,16 +19,26 @@ import (
 	"github.com/Smana/maku/internal/runrequest"
 )
 
-// acmeCatalogue is a factory that serves four repositories of acme, where a task costs 8, 5, 2 and 1
-// dollars at most, and one of another owner.
-type acmeCatalogue struct{}
+// acmeCatalogue is a factory that serves four repositories of acme, with the workflows that Maku ships and the
+// amount of each, and one of another owner. acme/docs has chosen careful for its own. change is what a test makes of
+// an answer.
+type acmeCatalogue struct{ change func(*catalogue.Catalogue) }
 
-func (acmeCatalogue) Catalogue(_ context.Context, _, repository, _ string) (catalogue.Catalogue, error) {
+func (f acmeCatalogue) Catalogue(_ context.Context, _, repository, _ string) (catalogue.Catalogue, error) {
 	cat := aiNativeRef(true)
-	cat.Repository = repository
+	cat.Repository = strings.Replace(repository, "acme/app", "Acme/app", 1) // as the factory spells it
+	cat.Profiles = map[string]catalogue.Profile{
+		"quick":    {Offered: true, CeilingUSD: 5.1, Description: "One implementer. For changes a check can verify."},
+		"standard": {Offered: true, CeilingUSD: 5.1, Description: "An implementer and a reviewer. The default."},
+		"careful":  {Offered: true, CeilingUSD: 13.6, Description: "Planned first, judged before review. For wide or unclear tasks."},
+	}
+	cat.DefaultWorkflow = map[bool]string{true: "careful", false: "standard"}[repository == "acme/docs"]
 	for i := range cat.Classes {
 		cat.Classes[i].CeilingUSD = map[string]float64{"acme/app": 8, "acme/web": 5, "acme/docs": 2}[repository]
 	}
+	if f.change != nil {
+		f.change(&cat)
+	}
 	return cat, nil
 }
 
@@ -77,8 +87,8 @@ func TestAHandoffTakesIssuesOfSeveralRepositories(t *testing.T) {
 	if got.isError || json.Unmarshal(got.structured, &out) != nil || !out.Ready {
 		t.Fatalf("handoff: %+v", got)
 	}
-	if out.Budget != 8+5+2 {
-		t.Fatalf("budget = %v, want each repository's own ceiling", out.Budget)
+	if out.Budget != 23.8 {
+		t.Fatalf("budget = %v, want what each issue may cost with its repository's own workflow", out.Budget)
 	}
 	for _, want := range []string{"New project `Ship the importer`, an umbrella issue in acme/app", "One importer, its page and its guide.",
 		"2. `pages: a page to import` · in acme/web · waits for #1"} {
@@ -87,10 +97,10 @@ func TestAHandoffTakesIssuesOfSeveralRepositories(t *testing.T) {
 		}
 	}
 
-	check := call(t, e, asUser("dev"), "handoff_check", map[string]any{"id": out.ID})
-	var checked handoffChecked
-	if check.isError || json.Unmarshal(check.structured, &checked) != nil || !checked.CanStart {
-		t.Fatalf("check: %+v", check)
+	code, body := sendJSON(t, e, http.MethodPost, "/api/handoffs/"+out.ID+"/check?projects=1", header("dev", "X-Test-Token", "tok-dev"), `{}`)
+	var checked handoffCheckResponse
+	if code != http.StatusOK || json.Unmarshal([]byte(body), &checked) != nil || !checked.CanStart {
+		t.Fatalf("check = %d %s", code, body)
 	}
 	if got := checked.Plan.Repositories(); !slices.Equal(got, []string{"acme/app", "acme/web", "acme/docs"}) {
 		t.Fatalf("the plan files in %q", got)
@@ -158,6 +168,7 @@ func TestAHandoffOverSeveralRepositoriesSaysWhatToChange(t *testing.T) {
 		{name: "projects are off at the factory", opt: noLabel, code: "projects_off"},
 		{name: "projects are off at the broker", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.Projects = nil }, code: "projects_off"},
 		{name: "one issue a plan", opt: func(s *Server, _ *fanout.Hub, _ *hubView) { s.WholePlans = new(bool) }, code: "projects_off"},
+		{name: "a factory without model prices", opt: acmeWith(func(c *catalogue.Catalogue) { c.Profiles = nil }), code: "meter_unpriced"},
 		{name: "the factory does not answer", opt: func(s *Server, _ *fanout.Hub, _ *hubView) {
 			s.FactoryInstall = func(context.Context, string) (runrequest.InstallInfo, error) {
 				return runrequest.InstallInfo{}, errors.New("down")
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handoffapproval_test.go
@@ -0,0 +1,241 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"fmt"
+	"net/http"
+	"slices"
+	"strings"
+	"testing"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/taskid"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// acmeWith is acme's factory with its answers changed.
+func acmeWith(change func(*catalogue.Catalogue)) option {
+	return withCatalogue(acmeCatalogue{change: change})
+}
+
+// stepRows is a plan's steps as a test reads them: what is released before each, then its issues with their workflow,
+// their amount and what they wait for.
+func stepRows(a *projectwire.Plan) []string {
+	var out []string
+	for _, step := range a.Steps {
+		for _, r := range step.Releases {
+			out = append(out, fmt.Sprintf("%d %s %s", step.Number, r.Title, r.Text))
+		}
+		for _, is := range step.Issues {
+			row := fmt.Sprintf("%d %s %s: %s, $%.2f", step.Number, is.Repository, is.Title, is.Workflow, float64(is.MicroUSD)/1e6)
+			for _, more := range []string{is.Outcome, is.Waits} {
+				if more != "" {
+					row += ", " + more
+				}
+			}
+			out = append(out, row)
+		}
+	}
+	return out
+}
+
+func TestACheckShowsThePlanAsItsProjectWill(t *testing.T) {
+	r := newProjectRig(t, outcomePlan(), acmeWith(func(c *catalogue.Catalogue) {
+		if c.Repository == "Acme/app" {
+			c.Releases = catalogue.ReleasesSeen
+		}
+	}))
+	var got handoffCheckResponse
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &got)
+	a := got.Approval
+	if a == nil || !got.CanStart {
+		t.Fatalf("the check = %+v", got)
+	}
+	want := []string{
+		"1 Acme/app importer: read a file: standard, $5.10, plan-first",
+		"2 You release app once its issue is merged. Maku sees the new version by itself.",
+		"2 acme/web pages: a page to import: standard, $5.10, Waits for an app release",
+		"3 acme/docs docs: a guide to import: careful, $13.60, Waits for “pages: a page to import” and an app release",
+	}
+	if rows := stepRows(a); !slices.Equal(rows, want) {
+		t.Errorf("the steps are\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
+	}
+	if want := "Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes."; !slices.Equal(a.Does, []string{want}) {
+		t.Errorf("Start does %q, want %q", a.Does, want)
+	}
+	if a.Label != "Start 3 issues, up to $23.80" || a.Issues != 3 || a.MicroUSD != 23_800_000 || got.Plan.Budget.CeilingUSD != 23.8 {
+		t.Errorf("the button says %q for %d issues and %d, and the plan %+v", a.Label, a.Issues, a.MicroUSD, got.Plan.Budget)
+	}
+	if want := (projectwire.PlanProject{Title: "Ship the importer", Body: "One importer, its page and its guide.", Repository: "Acme/app"}); a.Project != want {
+		t.Errorf("project = %+v, want %+v", a.Project, want)
+	}
+	var names []string
+	for _, w := range a.Repositories[2].Workflows {
+		names = append(names, fmt.Sprintf("%s $%.2f", w.Name, float64(w.MicroUSD)/1e6))
+	}
+	if want := []string{"careful $13.60", "quick $5.10", "standard $5.10"}; a.Repositories[2].Repository != "acme/docs" || !a.Repositories[2].CanStart || !slices.Equal(names, want) {
+		t.Errorf("acme/docs = %+v, want the workflows %q, its own first", a.Repositories[2], want)
+	}
+}
+
+// A workflow is one issue's: its amount and the total follow, and nothing else. An empty one is the repository's own.
+func TestACheckChangesOneIssue(t *testing.T) {
+	r := newProjectRig(t, acrossPlan())
+	for _, step := range []struct{ body, rows, label string }{
+		{`{"issue":2,"workflow":"careful"}`, "standard careful careful", "Start 3 issues, up to $32.30"},
+		{`{"issue":3,"workflow":"quick"}`, "standard careful quick", "Start 3 issues, up to $23.80"},
+		{`{"issue":2,"workflow":""}`, "standard standard quick", "Start 3 issues, up to $15.30"},
+		{`{"issue":3,"outcome":"plan-first"}`, "standard standard quick plan-first", "Start 3 issues, up to $15.30"},
+		{`{"workflow":"careful"}`, "careful careful careful plan-first", "Start 3 issues, up to $40.80"},
+		{`{}`, "careful careful careful plan-first", "Start 3 issues, up to $40.80"},
+	} {
+		var got handoffCheckResponse
+		r.post(t, "/check?projects=1", step.body, http.StatusOK, &got)
+		var rows []string
+		for _, s := range got.Approval.Steps {
+			for _, is := range s.Issues {
+				rows = append(rows, strings.TrimSpace(is.Workflow+" "+is.Outcome))
+			}
+		}
+		if strings.Join(rows, " ") != step.rows || got.Approval.Label != step.label {
+			t.Fatalf("after %s the workflows are %q and the button says %q, want %q and %q", step.body, rows, got.Approval.Label, step.rows, step.label)
+		}
+	}
+	for _, body := range []string{`{"issue":4,"workflow":"quick"}`, `{"issue":-1,"workflow":"quick"}`} {
+		var no refusalBody
+		r.post(t, "/check?projects=1", body, http.StatusBadRequest, &no)
+		if no.Error != "invalid_arguments" || no.Message != "invalid_arguments: issue is one of the plan's 3, in a project" {
+			t.Errorf("%s: %+v", body, no)
+		}
+	}
+}
+
+// PJ13: a repository where someone else starts the tasks is filed and linked with the rest. It waits, out of the
+// amount, and the page says who can start it.
+func TestAStartCoversTheRepositoriesWhereThePersonMayStart(t *testing.T) {
+	r := newProjectRig(t, outcomePlan(), acmeWith(func(c *catalogue.Catalogue) {
+		if c.Repository == "acme/docs" {
+			c.Maintainer, c.Starters = false, []string{"sam", "kim"}
+		}
+	}))
+	var checked handoffCheckResponse
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
+	a := checked.Approval
+	if want := "You can't start tasks in docs: its issue waits until @sam or @kim starts it from the project's page."; !checked.CanStart || a.Label != "Start 2 issues, up to $10.20" || len(a.Does) != 2 || a.Does[1] != want {
+		t.Fatalf("the check: can start %v, %q, %q", checked.CanStart, a.Label, a.Does)
+	}
+	if docs := a.Repositories[2]; docs.CanStart || docs.CanStartWhy != projectwire.NotMaintainer || docs.Workflows != nil {
+		t.Fatalf("acme/docs = %+v", docs)
+	}
+	want := slices.Clone(wholeStart)
+	want[5] = "start acme/app#101: [acme/app#102 acme/web#1], up to $10.20, as tok-dev"
+	for range 2 { // the second press finds its part done
+		var got handoffStartResponse
+		r.post(t, "/start", `{}`, http.StatusCreated, &got)
+		if !slices.Equal(r.github.took, want) || len(got.Issues) != 3 {
+			t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
+		}
+	}
+	var after handoffCheckResponse
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &after)
+	if a := after.Approval; !a.Started || a.Label != "" || a.Project.ID != taskid.Name(taskid.ProjectKey("Acme/app", 101)) || a.Steps[0].Issues[0].Filed == nil {
+		t.Fatalf("once started, the plan is %+v", a)
+	}
+}
+
+func TestAPlanWithNothingOfThePersonsToStart(t *testing.T) {
+	ask := "You can't start tasks in app: ask @sam. You can't start tasks in web: ask @sam. You can't start tasks in docs: ask @sam."
+	for _, tc := range []struct {
+		name      string
+		notHere   bool // the operator offers no Start from a handoff
+		why, says string
+	}{
+		{"someone else starts every task", false, startNotMaintainer, ask},
+		{"no handoff starts tasks here", true, startNotOffered, "Starting tasks from here is not offered on this repository."},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			r := newProjectRig(t, acrossPlan(), acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} }))
+			r.srv.StartDefault = !tc.notHere
+			var checked handoffCheckResponse
+			r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
+			if a := checked.Approval; checked.CanStart || checked.CanStartWhy != tc.why || a.Label != "" || a.Issues != 0 || strings.Join(a.Does, " ") != ask {
+				t.Fatalf("the check: can start %v, %s, %+v", checked.CanStart, checked.CanStartWhy, a)
+			}
+			var no refusalBody
+			r.post(t, "/start", `{}`, http.StatusForbidden, &no)
+			if no.Error != tc.why || no.Message != tc.says || len(r.github.took) != 0 {
+				t.Fatalf("the start: %+v, GitHub took %q", no, r.github.took)
+			}
+		})
+	}
+}
+
+// What is recorded is what the person saw: a price that changed since they read the plan stops the press, and the new
+// one is theirs to approve.
+func TestAnAmountThatChangedIsApprovedAgain(t *testing.T) {
+	r := newProjectRig(t, acrossPlan())
+	var read, again handoffCheckResponse
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &read)
+	acmeWith(func(c *catalogue.Catalogue) {
+		c.Profiles["careful"] = catalogue.Profile{Offered: true, CeilingUSD: 20}
+	})(r.srv, nil, nil)
+	var no refusalBody
+	r.post(t, "/start", `{"hash":"`+read.Hash+`"}`, http.StatusConflict, &no)
+	if no.Error != "plan_changed" || len(r.github.took) != 0 {
+		t.Fatalf("a press on the old amount: %+v, GitHub took %q", no, r.github.took)
+	}
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &again)
+	if want := "Start 3 issues, up to $30.20"; again.Approval.Label != want {
+		t.Fatalf("the button says %q, want %q", again.Approval.Label, want)
+	}
+	var got handoffStartResponse
+	r.post(t, "/start", `{"hash":"`+again.Hash+`"}`, http.StatusCreated, &got)
+	if last := r.github.took[len(r.github.took)-1]; !strings.Contains(last, "up to $30.20") {
+		t.Fatalf("the factory was asked to %s", last)
+	}
+}
+
+func TestAPausedProjectTakesNoPlan(t *testing.T) {
+	plan := acrossPlan()
+	delete(plan, "newProject")
+	plan["project"] = projectSSO
+	sso := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Acme/app", 412, factoryv1.ProjectOpen)}}
+	r := newProjectRig(t, plan, projectsOn(sso))
+	sso.items[0].Status.Record = &factoryv1.ProjectRecord{Paused: &factoryv1.ProjectAct{By: "sam", At: metav1.Now()}}
+	for _, route := range []string{"/check?projects=1", "/start"} {
+		var no refusalBody
+		r.post(t, route, `{}`, http.StatusConflict, &no)
+		if no.Error != "project_paused" || len(r.github.took) != 0 {
+			t.Errorf("%s: %+v, GitHub took %q", route, no, r.github.took)
+		}
+	}
+}
+
+// An older maku reads one repository for the whole plan, and would file every issue there with the developer's gh.
+func TestAnOlderMakuIsRefusedAProjectsPlan(t *testing.T) {
+	r := newProjectRig(t, acrossPlan())
+	want := "update_maku: this plan makes a project or spans repositories, and this maku is too old to start it: update maku, or start it on " + r.srv.PublicURL + "/plans/" + r.id
+	var no refusalBody
+	r.post(t, "/check", `{}`, http.StatusConflict, &no)
+	if no.Error != "update_maku" || no.Message != want {
+		t.Errorf("the terminal's check: %+v, want %q", no, want)
+	}
+	if got := call(t, r.env, asUser("dev"), "handoff_check", map[string]any{"id": r.id}); !got.isError || got.code != "update_maku" {
+		t.Errorf("the relay's check: %+v", got)
+	}
+
+	// Into a project that exists, a plan of one repository starts with an older maku as it did.
+	args := acrossPlan()
+	args["issues"] = args["issues"].([]map[string]any)[:1]
+	delete(args, "newProject")
+	args["project"] = projectSSO
+	var checked handoffCheckResponse
+	newProjectRig(t, args).post(t, "/check", `{}`, http.StatusOK, &checked)
+	if checked.Approval == nil || checked.Approval.Label != "Start 1 issue, up to $5.10" {
+		t.Errorf("one repository into a project: %+v", checked.Approval)
+	}
+}
--- a/internal/humanapi/handofffiled_test.go
+++ b/internal/humanapi/handofffiled_test.go
@@ -150,7 +150,7 @@ func TestAPlanIsFiledOnceHoweverOftenItIsStarted(t *testing.T) {
 		t.Fatalf("a start GitHub stopped says %+v, want %q", no, want)
 	}
 	checked := answer[handoffCheckResponse](t, r.post(t, "dev", "/check", `{}`), http.StatusOK)
-	if want := []handoffFiled{{1, 101, "https://github.com/smana/ai-native-ref/issues/101"}, {2, 102, "https://github.com/smana/ai-native-ref/issues/102"}}; !slices.Equal(checked.Filed, want) {
+	if want := []handoffFiled{{Index: 1, Issue: 101, URL: "https://github.com/smana/ai-native-ref/issues/101"}, {Index: 2, Issue: 102, URL: "https://github.com/smana/ai-native-ref/issues/102"}}; !slices.Equal(checked.Filed, want) {
 		t.Fatalf("the check says %+v is filed, want %+v", checked.Filed, want)
 	}
 
@@ -346,7 +346,7 @@ func TestAnAgentIsAskedAboutTheRestOfAPlan(t *testing.T) {
 func TestWhatTheTerminalFiledIsNotFiledAgain(t *testing.T) {
 	r := newPlanRig(t, threeSlices...)
 	told := answer[handoffCheckResponse](t, r.post(t, "dev", "/filed", `{"slice":1,"issue":42}`), http.StatusOK)
-	if want := []handoffFiled{{1, 42, "https://github.com/smana/ai-native-ref/issues/42"}}; !slices.Equal(told.Filed, want) {
+	if want := []handoffFiled{{Index: 1, Issue: 42, URL: "https://github.com/smana/ai-native-ref/issues/42"}}; !slices.Equal(told.Filed, want) {
 		t.Fatalf("filed = %+v, want %+v", told.Filed, want)
 	}
 	if got, _ := r.start(t, http.StatusCreated); !slices.Equal(got, []int{42, 101, 102}) {
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handoffprojectstart_test.go
@@ -0,0 +1,476 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"fmt"
+	"net/http"
+	"slices"
+	"strings"
+	"sync"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// projectGitHub is GitHub, and the factory, as the Start of a plan in a project uses them. It writes down each call
+// it took, in order, and every repository counts its own issues.
+type projectGitHub struct {
+	mu     sync.Mutex
+	took   []string
+	last   map[string]int // each repository's newest issue
+	issues []StartIssueRequest
+	found  []StartIssueResult      // as issues, by index
+	before func(call string) error // asked about each call: an error keeps it out
+	lost   string                  // the beginning of a call that is taken and never answered, once
+	edited string                  // an issue that someone changed after it was filed
+	deaf   error                   // what GitHub answers when it is asked for those
+}
+
+func (g *projectGitHub) take(call string, do func()) error {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	if g.before != nil {
+		if err := g.before(call); err != nil {
+			return err
+		}
+	}
+	g.took = append(g.took, call)
+	do()
+	if g.lost != "" && strings.HasPrefix(call, g.lost) {
+		g.lost = ""
+		return errors.New("no answer")
+	}
+	return nil
+}
+
+func (g *projectGitHub) StartIssue(_ context.Context, req StartIssueRequest) (res StartIssueResult, err error) {
+	g.mu.Lock()
+	n := g.last[req.Repository] + 1
+	g.mu.Unlock()
+	err = g.take(fmt.Sprintf("file %s#%d %s %v", req.Repository, n, req.Title, req.Labels), func() {
+		g.last[req.Repository] = n
+		res = StartIssueResult{Number: n, URL: issueURL(req.Repository, n)}
+		g.issues, g.found = append(g.issues, req), append(g.found, res)
+	})
+	if err != nil {
+		return StartIssueResult{}, err
+	}
+	return res, nil
+}
+
+func (g *projectGitHub) FindIssue(_ context.Context, repository, title string, _ time.Time) (StartIssueResult, bool, error) {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	for i, is := range slices.Backward(g.issues) {
+		if is.Repository == repository && is.Title == title {
+			return g.found[i], true, nil
+		}
+	}
+	return StartIssueResult{}, false, nil
+}
+
+func (g *projectGitHub) LinkIssues(ctx context.Context, umbrella IssueRef, issues []IssueLinks) error {
+	parts := make([]string, len(issues))
+	for i, is := range issues {
+		parts[i] = is.String()
+		for j, b := range is.BlockedBy {
+			parts[i] += []string{" after ", ", "}[min(j, 1)] + b.String()
+		}
+	}
+	return errors.Join(g.take("link "+umbrella.String()+": "+strings.Join(parts, "; "), func() {}), ctx.Err())
+}
+
+func (g *projectGitHub) EditedIssue(_ context.Context, issues []IssueRef) (IssueRef, bool, error) {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	for _, is := range issues {
+		if is.String() == g.edited {
+			return is, true, nil
+		}
+	}
+	return IssueRef{}, false, g.deaf
+}
+
+func (g *projectGitHub) StartPlan(_ context.Context, token string, start runrequest.PlanStart) (string, error) {
+	refs := make([]string, len(start.Issues))
+	for i, is := range start.Issues {
+		refs[i] = IssueRef{Repository: is.Repository, Number: is.Issue}.String()
+	}
+	umbrella := IssueRef{Repository: start.Umbrella.Repository, Number: start.Umbrella.Issue}
+	return projectNew, g.take(fmt.Sprintf("start %s: %v, up to $%.2f, as %s", umbrella, refs, float64(start.AmountMicroUSD)/1e6, token), func() {})
+}
+
+// projectNew is the id that the factory gives the project of acrossPlan.
+const projectNew = "n3w2pr7j"
+
+// wholeStart is what GitHub and the factory take of acrossPlan, in order: acme/web and acme/docs each give their
+// first number.
+var wholeStart = []string{
+	"file acme/app#101 Ship the importer [maku:project]",
+	"file acme/app#102 importer: read a file [plan-first]",
+	"file acme/web#1 pages: a page to import []",
+	"file acme/docs#1 docs: a guide to import []",
+	"link acme/app#101: acme/app#102; acme/web#1 after acme/app#102; acme/docs#1 after acme/app#102, acme/web#1",
+	"start acme/app#101: [acme/app#102 acme/web#1 acme/docs#1], up to $23.80, as tok-dev",
+}
+
+// projectRig is a broker that holds dev's handoff of a plan in a project.
+type projectRig struct {
+	env
+	id     string
+	github *projectGitHub
+	starts *fakeHandoffStarts
+	now    time.Time // the broker's clock
+}
+
+func newProjectRig(t *testing.T, plan map[string]any, opts ...option) *projectRig {
+	t.Helper()
+	r := &projectRig{github: &projectGitHub{last: map[string]int{"acme/app": 100}}, starts: &fakeHandoffStarts{}, now: time.Now()}
+	r.env, _ = acrossEnv(t, append(opts, func(s *Server, _ *fanout.Hub, _ *hubView) {
+		s.IssueStarter, s.ProjectStarts, s.HandoffStarts, s.Now = r.github, r.github, r.starts, func() time.Time { return r.now }
+	})...)
+	got := call(t, r.env, asUser("dev"), "handoff", plan)
+	var out handoffResult
+	if got.isError || json.Unmarshal(got.structured, &out) != nil {
+		t.Fatalf("handoff: %+v", got)
+	}
+	r.id = out.ID
+	return r
+}
+
+// post asks for the handoff's route as dev and reads the answer into out.
+func (r *projectRig) post(t *testing.T, route, body string, status int, out any) {
+	t.Helper()
+	code, raw := sendJSON(t, r.env, http.MethodPost, "/api/handoffs/"+r.id+route, header("dev", "X-Test-Token", "tok-dev"), body)
+	if code != status || json.Unmarshal([]byte(raw), out) != nil {
+		t.Fatalf("%s = %d %s, want %d", route, code, raw, status)
+	}
+}
+
+// agent calls the start tool as dev's coding agent, which shows forms. confirmed is dev's answer to one.
+func (r *projectRig) agent(t *testing.T, confirmed bool) (res, data map[string]any, text string) {
+	t.Helper()
+	params := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "acme/app"}}
+	if confirmed {
+		params["inputResponses"] = map[string]any{formConfirm: map[string]any{"action": "accept", "content": map[string]any{"start": true}}}
+	}
+	_, out := rpc28(t, r.env, viaMCP("dev", "X-Test-Token", "tok-dev"), "tools/call", params, formCaps)
+	return result28(out)
+}
+
+// outcomePlan is acrossPlan with a plan first for its first issue: a label that the issue is filed with.
+func outcomePlan() map[string]any {
+	args := acrossPlan()
+	args["issues"].([]map[string]any)[0]["outcome"] = "plan-first"
+	return args
+}
+
+// once keeps one copy of each call, in order: a press that goes on reads the links again.
+func once(calls []string) []string {
+	var out []string
+	for _, c := range calls {
+		if !slices.Contains(out, c) {
+			out = append(out, c)
+		}
+	}
+	return out
+}
+
+func TestAStartMakesTheProjectAndStartsItsIssuesLast(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	var got handoffStartResponse
+	r.post(t, "/start", `{}`, http.StatusCreated, &got)
+	if !slices.Equal(r.github.took, wholeStart) {
+		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(wholeStart, "\n"))
+	}
+	if want := (handoffProject{ID: projectNew, Title: "Ship the importer", URL: "https://github.com/acme/app/issues/101", Repository: "acme/app", Issue: 101}); got.Project == nil || *got.Project != want || got.More {
+		t.Fatalf("project = %+v, more = %v, want %+v", got.Project, got.More, want)
+	}
+	want := []handoffStartIssue{
+		{Index: 1, Issue: 102, URL: "https://github.com/acme/app/issues/102", Labels: []string{"plan-first"}, Link: "linked"},
+		{Index: 2, Repository: "acme/web", Issue: 1, URL: "https://github.com/acme/web/issues/1", Labels: []string{}, Link: "linked"},
+		{Index: 3, Repository: "acme/docs", Issue: 1, URL: "https://github.com/acme/docs/issues/1", Labels: []string{}, Link: "linked"},
+	}
+	if !slices.EqualFunc(got.Issues, want, func(a, b handoffStartIssue) bool { return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b) }) || got.Issue != 102 {
+		t.Fatalf("issues = %+v, want %+v", got.Issues, want)
+	}
+	// The project's Start is the only one: with a record of its own, an issue would start beside the amount.
+	if len(r.starts.recs) != 0 {
+		t.Fatalf("start records = %+v", r.starts.recs)
+	}
+	if body := r.github.issues[0].Body; body != "One importer, its page and its guide." {
+		t.Fatalf("the umbrella issue says %q", body)
+	}
+	// The links hold the order, and someone may change them on GitHub: the issue's text says nothing of it.
+	for _, is := range r.github.issues[1:] {
+		if strings.Contains(is.Body, "depends-on") || strings.Contains(is.Body, "Waits for") {
+			t.Fatalf("%s says its order in its text:\n%s", is.Title, is.Body)
+		}
+	}
+}
+
+func TestAStartOfAProjectGoesOnWhereGitHubStopped(t *testing.T) {
+	for i, want := range []string{
+		"GitHub did not take the project's umbrella issue, so nothing is filed. Start again.",
+		"Could not file the issue on GitHub right now.",
+		"1 of 3 issues are filed: #102. GitHub did not take the next one. Start again to file the rest.",
+		"2 of 3 issues are filed: #102 and web#1. GitHub did not take the next one. Start again to file the rest.",
+		"Every issue is filed. GitHub did not take a link between them. Start again to link and start them.",
+		"Every issue is filed and linked, and nothing is started: the factory did not answer. Start again.",
+	} {
+		t.Run(wholeStart[i], func(t *testing.T) {
+			r := newProjectRig(t, outcomePlan())
+			r.github.before = func(call string) error {
+				if call == wholeStart[i] {
+					return errors.New("github is down")
+				}
+				return nil
+			}
+			var no refusalBody
+			r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
+			if no.Error != "start_failed" || no.Message != want {
+				t.Fatalf("the press that GitHub stopped says %+v, want %q", no, want)
+			}
+			if !slices.Equal(r.github.took, wholeStart[:i]) {
+				t.Fatalf("GitHub took %q before it stopped", r.github.took)
+			}
+			r.github.before = nil
+			for _, press := range []string{"after the failure", "after the success"} {
+				var got handoffStartResponse
+				r.post(t, "/start", `{}`, http.StatusCreated, &got)
+				if took := once(r.github.took); !slices.Equal(took, wholeStart) || len(got.Issues) != 3 {
+					t.Fatalf("a press %s: GitHub took\n%s", press, strings.Join(r.github.took, "\n"))
+				}
+			}
+			if rest := slices.DeleteFunc(slices.Clone(r.github.took), func(c string) bool { return strings.HasPrefix(c, "link ") }); len(rest) != 5 {
+				t.Fatalf("a call was made twice: %q", r.github.took)
+			}
+		})
+	}
+}
+
+// An answer can be lost. The issue that was filed is found, though two issues of one plan may have one number,
+// each in its repository. The Start is asked for again, the same: the factory knows it.
+func TestAStartOfAProjectGoesOnAfterALostAnswer(t *testing.T) {
+	for _, lost := range []string{"file acme/app#101", "file acme/docs#1", "start "} {
+		t.Run(lost, func(t *testing.T) {
+			r := newProjectRig(t, outcomePlan())
+			r.github.lost = lost
+			var no refusalBody
+			r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
+			r.now = r.now.Add(time.Hour) // an issue that is not started waits as long as it takes
+			var got handoffStartResponse
+			r.post(t, "/start", `{}`, http.StatusCreated, &got)
+			if !slices.Equal(once(r.github.took), wholeStart) || len(r.github.issues) != 4 {
+				t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
+			}
+		})
+	}
+}
+
+// The factory has the Start, and the broker could not note it: the developer hears that it is started, and the next
+// press asks for the same Start.
+func TestAStartOfAProjectThatWasNotNotedIsAskedForAgain(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	r.starts.err = errors.New("the database is down")
+	for range 2 {
+		var got handoffStartResponse
+		r.post(t, "/start", `{}`, http.StatusCreated, &got)
+		r.starts.err = nil
+	}
+	if last := len(wholeStart) - 1; !slices.Equal(once(r.github.took), wholeStart) || len(r.github.issues) != 4 || r.github.took[len(r.github.took)-1] != wholeStart[last] {
+		t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
+	}
+}
+
+func TestNothingOfAProjectIsFiledWhenItCannotStart(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	r.srv.ProjectStarts = nil
+	var no refusalBody
+	r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
+	if no.Error != "start_unavailable" || len(r.github.took) != 0 {
+		t.Fatalf("a broker that starts no project says %+v, GitHub took %q", no, r.github.took)
+	}
+}
+
+// Someone looks at the page while it files: a press answers after a few seconds, says how far it is, and the next
+// one goes on.
+func TestAStartOfAProjectGoesOnPressAfterPress(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	r.github.before = func(string) error { r.now = r.now.Add(2 * time.Second); return nil }
+	for press, want := range []struct {
+		filed int
+		text  string
+	}{{1, "2 of 4 filed"}, {3, "4 of 4 filed. Linking them."}, {3, ""}} {
+		var got handoffStartResponse
+		r.post(t, "/start", `{}`, http.StatusCreated, &got)
+		if got.More != (want.text != "") || got.Text != want.text || len(got.Issues) != want.filed {
+			t.Fatalf("press %d says more = %v, %q, issues %+v, want %q and %d", press+1, got.More, got.Text, got.Issues, want.text, want.filed)
+		}
+	}
+	if !slices.Equal(r.github.took, wholeStart) {
+		t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
+	}
+}
+
+// One request has 25 seconds: links that need more are cut short, and the next call adds the rest.
+func TestAStartOfAProjectCutsItsLinksShort(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	r.github.before = func(call string) error {
+		if strings.HasPrefix(call, "link ") {
+			r.now = r.now.Add(time.Hour)
+			time.Sleep(20 * time.Millisecond)
+		} else if strings.HasPrefix(call, "file acme/docs") {
+			r.now = r.now.Add(startWork - 10*time.Millisecond)
+		}
+		return nil
+	}
+	if _, data, text := r.agent(t, true); data["more"] != true || !slices.Equal(r.github.took, wholeStart[:5]) {
+		t.Fatalf("links cut short by the time say %v\n%s\nGitHub took %q", data, text, r.github.took)
+	}
+}
+
+func TestAStartIntoAnExistingProjectFilesNoUmbrella(t *testing.T) {
+	plan := outcomePlan()
+	delete(plan, "newProject")
+	plan["project"] = projectSSO
+	r := newProjectRig(t, plan)
+	r.github.last["acme/app"] = 101
+	var got handoffStartResponse
+	r.post(t, "/start", `{}`, http.StatusCreated, &got)
+	want := slices.Clone(wholeStart[1:])
+	for i := 3; i < len(want); i++ {
+		want[i] = strings.Replace(want[i], "acme/app#101", "Acme/app#412", 1)
+	}
+	if !slices.Equal(r.github.took, want) {
+		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
+	}
+	if got.Project == nil || got.Project.Issue != 412 {
+		t.Fatalf("project = %+v", got.Project)
+	}
+}
+
+// What the developer's own gh filed is linked with the rest. The broker never starts it: a number that a caller
+// names says nothing of the issue's text.
+func TestAStartOfAProjectLinksWhatTheTerminalFiled(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	var told handoffCheckResponse
+	r.post(t, "/filed", `{"slice":1,"issue":42}`, http.StatusOK, &told)
+	r.github.last["acme/app"] = 100
+	var got handoffStartResponse
+	r.post(t, "/start", `{}`, http.StatusCreated, &got)
+	want := slices.Delete(slices.Clone(wholeStart), 1, 2)
+	want[3] = strings.ReplaceAll(want[3], "acme/app#102", "acme/app#42")
+	want[4] = "start acme/app#101: [acme/web#1 acme/docs#1], up to $18.70, as tok-dev"
+	if !slices.Equal(r.github.took, want) {
+		t.Fatalf("GitHub took\n%s\nwant\n%s", strings.Join(r.github.took, "\n"), strings.Join(want, "\n"))
+	}
+}
+
+func TestAHalfStartedProjectSaysSo(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	r.github.before = func(call string) error {
+		if call == wholeStart[5] {
+			return errors.New("the factory is down")
+		}
+		return nil
+	}
+	var no refusalBody
+	r.post(t, "/start", `{}`, http.StatusServiceUnavailable, &no)
+	var checked handoffCheckResponse
+	r.post(t, "/check?projects=1", `{}`, http.StatusOK, &checked)
+	want := []handoffFiled{
+		{Index: 1, Issue: 102, URL: "https://github.com/acme/app/issues/102", ToStart: true},
+		{Index: 2, Repository: "acme/web", Issue: 1, URL: "https://github.com/acme/web/issues/1", ToStart: true},
+		{Index: 3, Repository: "acme/docs", Issue: 1, URL: "https://github.com/acme/docs/issues/1", ToStart: true},
+	}
+	if !slices.Equal(checked.Filed, want) || checked.Project == nil || checked.Project.Issue != 101 {
+		t.Fatalf("the check says %+v is filed in %+v, want %+v", checked.Filed, checked.Project, want)
+	}
+	var changed refusalBody
+	r.post(t, "/check?projects=1", `{"outcome":"report"}`, http.StatusConflict, &changed)
+	if want := "plan_filed: this plan is filed as #102, web#1 and docs#1 and can no longer change: send a new one"; changed.Message != want {
+		t.Fatalf("a change says %q, want %q", changed.Message, want)
+	}
+}
+
+// A coding agent asks its developer once: when one call is not enough, the next ones go on without a form.
+func TestAnAgentGoesOnWithAStartItsDeveloperConfirmed(t *testing.T) {
+	r := newProjectRig(t, outcomePlan())
+	if res, _, _ := r.agent(t, false); res["resultType"] != "input_required" || len(r.github.took) != 0 {
+		t.Fatalf("the first call = %v, GitHub took %q", res, r.github.took)
+	}
+	r.github.before = func(string) error { r.now = r.now.Add(6 * time.Second); return nil }
+	_, data, text := r.agent(t, true)
+	if data["more"] != true || data["started"] != false || !strings.Contains(text, "2 of 3 issues are filed: #102 and web#1.") {
+		t.Fatalf("a call that ran out of time = %v\n%s", data, text)
+	}
+	if _, data, text = r.agent(t, false); data["started"] != true || data["more"] != nil || !slices.Equal(once(r.github.took), wholeStart) {
+		t.Fatalf("the last call = %v\n%s\nGitHub took %q", data, text, r.github.took)
+	}
+	if _, _, text = r.agent(t, false); !strings.Contains(text, "This plan is filed already: #102, web#1 and docs#1. Nothing was filed again.") {
+		t.Fatalf("on a started plan: %s", text)
+	}
+}
+
+// The factory starts an issue on the text that it has on GitHub, and the person approved the plan's. Whoever changed
+// one between the two stops the Start, and the project's page is where its new text is approved.
+func TestAnIssueChangedBeforeItsStartStopsIt(t *testing.T) {
+	for _, tc := range []struct {
+		name       string
+		edited     string
+		deaf       error
+		status     int
+		code, says string
+	}{
+		{"changed", "acme/web#1", nil, http.StatusConflict, "edited_issue",
+			"web#1 was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page."},
+		{"GitHub does not say", "", errors.New("github is down"), http.StatusServiceUnavailable, "start_failed", "GitHub did not answer. Start again."},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			r := newProjectRig(t, outcomePlan())
+			r.github.edited, r.github.deaf = tc.edited, tc.deaf
+			var no refusalBody
+			r.post(t, "/start", `{}`, tc.status, &no)
+			if no.Error != tc.code || no.Message != "Every issue is filed and linked, and nothing is started: "+tc.says {
+				t.Fatalf("the start says %+v", no)
+			}
+			if !slices.Equal(r.github.took, wholeStart[:5]) {
+				t.Fatalf("GitHub took\n%s", strings.Join(r.github.took, "\n"))
+			}
+		})
+	}
+}
+
+func TestAStartThatTheFactoryRefusesSaysWhy(t *testing.T) {
+	for reason, want := range map[string]struct {
+		status int
+		code   string
+		says   string
+	}{
+		"project_paused": {http.StatusConflict, "project_paused", "someone paused the project. Resume it on its page, then start again."},
+		"projects_full":  {http.StatusConflict, "projects_full", "this factory follows 20 open projects at most, and has them. Close one, then start again."},
+		"brand_new":      {http.StatusServiceUnavailable, "start_failed", "the factory refused it (brand_new). Start again."},
+	} {
+		t.Run(reason, func(t *testing.T) {
+			r := newProjectRig(t, outcomePlan())
+			r.github.before = func(call string) error {
+				if strings.HasPrefix(call, "start ") {
+					return runrequest.ErrRefused{Status: http.StatusConflict, Reason: reason}
+				}
+				return nil
+			}
+			var no refusalBody
+			r.post(t, "/start", `{}`, want.status, &no)
+			if no.Error != want.code || no.Message != "Every issue is filed and linked, and nothing is started: "+want.says {
+				t.Fatalf("the start says %+v", no)
+			}
+		})
+	}
+}
--- a/internal/humanapi/projects_test.go
+++ b/internal/humanapi/projects_test.go
@@ -181,7 +181,7 @@ func TestProjectsAreServedOnlyWhileOn(t *testing.T) {
 	if !projectsCapability(t, on) || projectsCapability(t, off) {
 		t.Fatal("capabilities.projects must follow the wired source")
 	}
-	for _, path := range []string{"/projects", "/projects/" + projectSSO} {
+	for _, path := range []string{"/projects", "/projects/" + projectSSO, "/plans/mfrggzdfmztwq2lknnwg23tpoa"} {
 		if code, _, body := getUI(t, on.ts, path); code != http.StatusOK || body != "<html>" {
 			t.Errorf("on, %s: %d %q", path, code, body)
 		}
--- a/internal/humanapi/refusals_test.go
+++ b/internal/humanapi/refusals_test.go
@@ -200,6 +200,10 @@ func TestRefusalCodeOf(t *testing.T) {
 		{"project other owner", errProjectOtherOwner, "project_other_owner"},
 		{"project unavailable", errProjectUnavailable, "project_unavailable"},
 		{"project read only", errProjectReadOnly("Smana/maku"), "project_read_only"},
+		{"project paused", errProjectPaused, "project_paused"},
+		{"a project without prices", errMeterUnpriced, "meter_unpriced"},
+		{"an old maku", errUpdateMaku("https://maku.example.com/plans/abc"), "update_maku"},
+		{"an edited issue", toolError("edited_issue: web#1 was changed on GitHub after it was filed"), "edited_issue"},
 		{"act not permitted", toolError("rejected: " + rejectNotPermitted), "not_permitted"},
 		{"act sealed", toolError("rejected: " + rejectSealed), "task_ended"},
 		{"act stale", toolError("rejected: " + rejectStaleEpoch), "issue_changed"},
--- a/internal/store/handoffslices_test.go
+++ b/internal/store/handoffslices_test.go
@@ -62,7 +62,7 @@ func TestHandoffSlicesAreFiledOnce(t *testing.T) {
 	}
 	// Filed by the developer's own gh, and told twice: the first issue stays.
 	for _, issue := range []int{102, 999} {
-		if err := s.RecordHandoffSlice(ctx, id, 2, issue, later); err != nil {
+		if err := s.RecordHandoffSlice(ctx, id, FiledSlice{Slice: 2, Issue: issue}, later); err != nil {
 			t.Fatal(err)
 		}
 	}
@@ -81,7 +81,7 @@ func TestHandoffSlicesAreFiledOnce(t *testing.T) {
 	if err != nil {
 		t.Fatal(err)
 	}
-	if want := []FiledSlice{{1, 101}, {2, 102}}; !slices.Equal(got, want) {
+	if want := []FiledSlice{{Slice: 1, Issue: 101}, {Slice: 2, Issue: 102}}; !slices.Equal(got, want) {
 		t.Fatalf("filed = %+v, want %+v", got, want)
 	}
 	if none, err := s.FiledSlices(ctx, "another"); err != nil || len(none) != 0 {
@@ -101,3 +101,42 @@ func TestHandoffSlicesAreFiledOnce(t *testing.T) {
 		t.Fatalf("a pruned handoff left slices %v, %v", left, err)
 	}
 }
+
+// A plan in a project keeps the umbrella issue that it made, and which of its issues wait for their start: the
+// App files all of them first.
+func TestHandoffSlicesOfAProjectAreStartedLast(t *testing.T) {
+	ctx := t.Context()
+	s, _, _, _ := open(t)
+	now := time.Now().UTC().Truncate(time.Microsecond)
+	const id = "abcdefghijklmnopqrstuvwx27"
+	if err := s.PutHandoff(ctx, Handoff{ID: id, Principal: "human:alice", Args: json.RawMessage(`{}`), Plan: json.RawMessage(`{}`),
+		Hash: "sha256:7777777777777777777777777777777777777777777777777777777777777777", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
+		t.Fatal(err)
+	}
+	filed := func(want ...FiledSlice) {
+		t.Helper()
+		got, err := s.FiledSlices(ctx, id)
+		if err != nil || !slices.Equal(got, want) {
+			t.Fatalf("filed = %+v, %v, want %+v", got, err, want)
+		}
+	}
+	first, byHand, third := FiledSlice{Slice: 1, Issue: 101, ToStart: true}, FiledSlice{Slice: 2, Issue: 42}, FiledSlice{Slice: 3, Issue: 7, ToStart: true}
+	umbrella := FiledSlice{Slice: UmbrellaSlice, Issue: 100}
+	for _, f := range []FiledSlice{umbrella, first, byHand, third} {
+		if _, ok, err := s.ClaimHandoffSlice(ctx, id, f.Slice, now, now.Add(time.Minute)); !ok || err != nil {
+			t.Fatalf("slice %d is not free: %v", f.Slice, err)
+		}
+		if err := s.RecordHandoffSlice(ctx, id, f, now); err != nil {
+			t.Fatal(err)
+		}
+	}
+	filed(first, byHand, third, umbrella)
+	if _, ok, err := s.ClaimHandoffSlice(ctx, id, 1, now.Add(time.Hour), now.Add(2*time.Hour)); ok || err != nil {
+		t.Fatalf("an issue that is filed is filed again: %v %v", ok, err)
+	}
+	if err := s.RecordSlicesStarted(ctx, id, []int{1}); err != nil {
+		t.Fatal(err)
+	}
+	first.ToStart = false
+	filed(first, byHand, third, umbrella)
+}
--- a/internal/store/migrations/embed_test.go
+++ b/internal/store/migrations/embed_test.go
@@ -68,12 +68,13 @@ func TestEmbeddedMigrationCatalog(t *testing.T) {
 		"20261229120000_advice_dm.sql",
 		"20261231120000_handoff_slices.sql",
 		"20270101100000_handoff_starts_step_up_shown.sql",
+		"20270101120000_handoff_project.sql",
 	}
 	if !slices.Equal(names, wantNames) {
 		t.Fatalf("files = %q, want %q", names, wantNames)
 	}
-	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20270101100000" {
-		t.Fatalf("versions = %q, want sorted 20260927120000 through 20270101100000", versions)
+	if !slices.IsSorted(versions) || versions[0] != "20260927120000" || versions[len(versions)-1] != "20270101120000" {
+		t.Fatalf("versions = %q, want sorted 20260927120000 through 20270101120000", versions)
 	}
 	// The txmode-none files are the ones with CREATE INDEX CONCURRENTLY; a change here changes how
 	// they are applied.
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/store ./internal/store/migrations ./internal/app ./internal/humanapi -run 'HandoffSlice|EmbeddedMigration|TheIssueStarter|Handoff|AStart|Plan|Amount|Approv|Check' -count=1
```

Expected: three packages do not build, with `undefined: UmbrellaSlice`, `g.LinkIssues undefined` and `undefined: IssueRef`. In the fourth, `TestEmbeddedMigrationCatalog` lists the files that it found: the new one is missing.

- [ ] **Step 3: Record what is still to start**

`handoff_slices` says which issues of a plan are filed. One column more says which of them wait for the Start, and the umbrella issue has a place of its own there.

````diff
--- a/internal/store/handoffs.go
+++ b/internal/store/handoffs.go
@@ -113,7 +113,7 @@ func (s *Store) RecordHandoffStart(ctx context.Context, h HandoffStart) error {
 		return fmt.Errorf("store: record handoff start: %w", err)
 	}
 	if h.Slice > 0 {
-		if err := recordSlice(ctx, tx, h.Handoff, h.Slice, h.Issue, h.StartedAt); err != nil {
+		if err := recordSlice(ctx, tx, h.Handoff, FiledSlice{Slice: h.Slice, Issue: h.Issue}, h.StartedAt); err != nil {
 			return fmt.Errorf("store: record handoff start: %w", err)
 		}
 	}
--- a/internal/store/handoffslices.go
+++ b/internal/store/handoffslices.go
@@ -12,13 +12,20 @@ import (
 	"github.com/jackc/pgx/v5/pgconn"
 )
 
-// FiledSlice is one slice of a stored handoff and the GitHub issue it was filed as. It goes with the
-// handoff.
-type FiledSlice struct{ Slice, Issue int }
+// UmbrellaSlice is the slice of a handoff that is no issue of its plan: the umbrella issue of the project that the
+// plan makes.
+const UmbrellaSlice = 100
+
+// FiledSlice is one slice of a stored handoff and the GitHub issue it was filed as. ToStart: the App filed it in a
+// project, and its start is still to come. It goes with the handoff.
+type FiledSlice struct {
+	Slice, Issue int
+	ToStart      bool
+}
 
 // FiledSlices are the slices of handoff that are filed, in order.
 func (s *Store) FiledSlices(ctx context.Context, handoff string) ([]FiledSlice, error) {
-	rows, err := s.pool.Query(ctx, `SELECT slice, issue FROM handoff_slices WHERE handoff = $1 AND issue IS NOT NULL ORDER BY slice`, handoff)
+	rows, err := s.pool.Query(ctx, `SELECT slice, issue, to_start FROM handoff_slices WHERE handoff = $1 AND issue IS NOT NULL ORDER BY slice`, handoff)
 	if err != nil {
 		return nil, fmt.Errorf("store: filed slices: %w", err)
 	}
@@ -59,9 +66,9 @@ func (s *Store) ReleaseHandoffSlice(ctx context.Context, handoff string, slice i
 	return nil
 }
 
-// RecordHandoffSlice gives slice its issue, whoever filed it. A slice keeps its first issue.
-func (s *Store) RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error {
-	if err := recordSlice(ctx, s.pool, handoff, slice, issue, now); err != nil {
+// RecordHandoffSlice keeps which issue a slice was filed as, whoever filed it. A slice keeps its first issue.
+func (s *Store) RecordHandoffSlice(ctx context.Context, handoff string, f FiledSlice, now time.Time) error {
+	if err := recordSlice(ctx, s.pool, handoff, f, now); err != nil {
 		return fmt.Errorf("store: record handoff slice: %w", err)
 	}
 	return nil
@@ -72,10 +79,18 @@ type execer interface {
 	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
 }
 
-func recordSlice(ctx context.Context, db execer, handoff string, slice, issue int, now time.Time) error {
-	_, err := db.Exec(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, issue, tried_at, claimed_until)
-		VALUES ($1, $2, $3, $4, $4)
-		ON CONFLICT (handoff, slice) DO UPDATE SET issue = EXCLUDED.issue WHERE h.issue IS NULL`,
-		handoff, slice, issue, now.UTC())
+func recordSlice(ctx context.Context, db execer, handoff string, f FiledSlice, now time.Time) error {
+	_, err := db.Exec(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, issue, to_start, tried_at, claimed_until)
+		VALUES ($1, $2, $3, $4, $5, $5)
+		ON CONFLICT (handoff, slice) DO UPDATE SET issue = EXCLUDED.issue, to_start = EXCLUDED.to_start WHERE h.issue IS NULL`,
+		handoff, f.Slice, f.Issue, f.ToStart, now.UTC())
 	return err
 }
+
+// RecordSlicesStarted notes that slices of handoff have been started.
+func (s *Store) RecordSlicesStarted(ctx context.Context, handoff string, slices []int) error {
+	if _, err := s.pool.Exec(ctx, `UPDATE handoff_slices SET to_start = false WHERE handoff = $1 AND slice = ANY($2)`, handoff, slices); err != nil {
+		return fmt.Errorf("store: record slices started: %w", err)
+	}
+	return nil
+}
new file mode 100644
--- /dev/null
+++ b/internal/store/migrations/20270101120000_handoff_project.sql
@@ -0,0 +1,3 @@
+-- A plan in a project is filed first and started last. to_start: the App filed the issue, and its start is
+-- still to come. Slice 100, past any plan's own, is the umbrella issue of the project that the plan makes.
+ALTER TABLE handoff_slices ADD COLUMN to_start boolean NOT NULL DEFAULT false;
--- a/internal/store/migrations/kustomization.yaml
+++ b/internal/store/migrations/kustomization.yaml
@@ -56,6 +56,7 @@ configMapGenerator:
       - ./20261229120000_advice_dm.sql
       - ./20261231120000_handoff_slices.sql
       - ./20270101100000_handoff_starts_step_up_shown.sql
+      - ./20270101120000_handoff_project.sql
       - atlas.sum
     options:
       disableNameSuffixHash: true
````

```bash
atlas migrate hash --dir file://internal/store/migrations
atlas migrate validate --dir file://internal/store/migrations
```

- [ ] **Step 4: Price the plan, and say who may start what**

````diff
--- a/internal/humanapi/handoff.go
+++ b/internal/humanapi/handoff.go
@@ -182,6 +182,8 @@ type handoffDraft struct {
 	ActiveChoice    *WorkflowChoice  `json:"activeChoice,omitempty"`
 	Project         *handoffProject  `json:"project,omitempty"`
 	Filed           []handoffFiled   `json:"filed,omitempty"`
+	// Approval is a plan in a project as the person approves it.
+	Approval *projectwire.Plan `json:"approval,omitempty"`
 }
 
 type handoffChecked struct {
@@ -199,6 +201,8 @@ type handoffChecked struct {
 	// Filed are the plan's issues that are filed already: a start files only the others.
 	Filed []handoffFiled `json:"filed,omitempty"`
 	Tip   *adviceTip     `json:"tip,omitempty"`
+	// Approval is a plan in a project as the person approves it: the page of its project, before it runs.
+	Approval *projectwire.Plan `json:"approval,omitempty"`
 }
 
 // newHandoffChecked is the one checked view both handoff_check (MCP) and POST
@@ -220,6 +224,7 @@ func newHandoffChecked(checked planChecked, draft handoffDraft) handoffChecked {
 		Issues:          draft.Issues,
 		Project:         draft.Project,
 		Filed:           draft.Filed,
+		Approval:        draft.Approval,
 	}
 }
 
@@ -382,7 +387,7 @@ func (s *Server) handoffPlan(ctx context.Context, p authn.Principal, a handoffAr
 	if !storedArgs.Draft && s.Intake == nil {
 		return nil, toolError(noPlannerLine)
 	}
-	filed, err := s.filedIssues(ctx, row.ID, base.Repository)
+	filed, _, err := s.filedIssues(ctx, row.ID, base)
 	if err != nil {
 		return nil, err
 	}
@@ -598,6 +603,11 @@ func (s *Server) executeDraftHandoff(ctx context.Context, p authn.Principal, a h
 	if ref := intake.Check(plan, candidates, classes); ref != nil {
 		return nil, s.planCheckRefused(ctx, surface, ref)
 	}
+	if a.Project != "" || a.NewProject != nil {
+		if plan, err = s.priced(ctx, p, plan); err != nil {
+			return nil, s.planCheckRefused(ctx, surface, err)
+		}
+	}
 	planPtr, err := s.oneQuestion(ctx, surface, plan, ia, false, nil)
 	if err != nil {
 		return nil, err
@@ -1055,8 +1065,12 @@ func (s *Server) planWorkflow(ctx context.Context, p authn.Principal, onBehalfOf
 	return WorkflowChoice{Name: cmp.Or(picked, suggested, "default")}
 }
 
-// planCost is what a start of plan may spend on workflow wf, and what it may once its tasks have stepped up.
+// planCost is what a start of plan may spend on workflow wf, and what it may once its tasks have stepped up. In a
+// project each issue has an amount of its own, and their sum holds whatever a stronger try costs.
 func (s *Server) planCost(plan intake.Plan, wf WorkflowChoice) (ceilingUSD, stepUpUSD float64) {
+	if slices.ContainsFunc(plan.Issues, func(is intake.Issue) bool { return is.CeilingUSD > 0 }) {
+		return plan.Budget.CeilingUSD, 0
+	}
 	files := len(slicesToFile(handoffDraft{WholePlans: s.wholePlans()}, plan))
 	ceilingUSD = roomview.PlanCeilingUSD(plan.Budget.CeilingUSD, wf.CeilingUSD, files)
 	if plan.Budget.Source == ceilingSource { // a channel's own ceiling holds on every workflow
@@ -1359,7 +1373,7 @@ func (s *Server) handoffCheck(ctx context.Context, p authn.Principal, id, workfl
 	if workflow != "" {
 		wf = &workflow
 	}
-	return s.handoffCheckFor(ctx, p, id, wf, nil, "")
+	return s.handoffCheckFor(ctx, p, id, handoffChange{Workflow: wf}, "")
 }
 
 func (s *Server) handoffCheckTool(ctx context.Context, p authn.Principal, args json.RawMessage) (any, error) {
@@ -1382,10 +1396,13 @@ func (s *Server) handoffCheckTool(ctx context.Context, p authn.Principal, args j
 		}
 		checked, draft, err = s.handoffCheck(ctx, p, a.ID, wf)
 	} else {
-		checked, draft, err = s.handoffCheckFor(ctx, p, a.ID, a.Workflow, a.Outcome, a.OnBehalfOf)
+		checked, draft, err = s.handoffCheckFor(ctx, p, a.ID, handoffChange{Workflow: a.Workflow, Outcome: a.Outcome}, a.OnBehalfOf)
 	}
-	if err != nil {
+	switch {
+	case err != nil:
 		return nil, err
+	case inProject(nil, checked.Plan): // only a maku from before the start tool asks here
+		return nil, errUpdateMaku(s.planPage(a.ID))
 	}
 	text, _, err := s.planText(ctx, p, a.OnBehalfOf, checked.Plan, false)
 	if err != nil {
@@ -1399,7 +1416,7 @@ func (s *Server) handoffCheckTool(ctx context.Context, p authn.Principal, args j
 	}, nil
 }
 
-func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id string, workflow, outcome *string, onBehalfOf string) (planChecked, handoffDraft, error) {
+func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id string, change handoffChange, onBehalfOf string) (planChecked, handoffDraft, error) {
 	if s.Intake == nil && s.Catalogue == nil {
 		return planChecked{}, handoffDraft{}, toolError(noPlannerLine)
 	}
@@ -1423,16 +1440,23 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 	if !storedArgs.Draft && s.Intake == nil {
 		return planChecked{}, handoffDraft{}, toolError(noPlannerLine)
 	}
-	filed, err := s.filedIssues(ctx, row.ID, base.Repository)
+	filed, umbrella, err := s.filedIssues(ctx, row.ID, base)
 	if err != nil {
 		return planChecked{}, handoffDraft{}, err
 	}
+	if umbrella > 0 {
+		project = madeProject(base, umbrella)
+	}
+	goesInProject := project != nil || makesProject(base)
+	if change.Issue != 0 && (!goesInProject || change.Issue < 0 || change.Issue > len(base.Issues)) {
+		return planChecked{}, handoffDraft{}, toolError(fmt.Sprintf("invalid_arguments: issue is one of the plan's %d, in a project", len(base.Issues)))
+	}
+	at := max(change.Issue, 1) - 1 // the issue that says whether a change changes anything
 
 	var workflows []string
 	var workflowChoices []WorkflowChoice
 	var defaultChoice, activeChoice *WorkflowChoice
 	var maintainer, starter *bool
-	defaultNotOffered := ""
 	var catProfiles map[string]catalogue.Profile
 	var catDefault string
 	if s.Catalogue != nil {
@@ -1441,9 +1465,6 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 			maintainer, starter = &m, &st
 			catProfiles = cat.Profiles
 			catDefault = cat.DefaultWorkflow
-			if cat.DefaultWorkflow != "" && !cat.Profiles[cat.DefaultWorkflow].Offered {
-				defaultNotOffered = cat.DefaultWorkflow
-			}
 			if cat.DefaultWorkflow != "" {
 				dc := workflowChoice(cat.DefaultWorkflow, cat.Profiles[cat.DefaultWorkflow])
 				defaultChoice = &dc
@@ -1466,21 +1487,18 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 
 	var cand *intake.Plan
 	profileRev := false
-	if workflow != nil && len(base.Issues) > 0 {
-		want := *workflow
-		if want != "" && want == defaultNotOffered {
-			want = ""
+	if change.Workflow != nil && len(base.Issues) > 0 {
+		pin := func(is *intake.Issue) { // a default that its repository does not offer runs unpinned
+			is.Profile = *change.Workflow
+			if s.Catalogue != nil {
+				if cat, err := s.Catalogue.Get(ctx, p, base.Home(*is), onBehalfOf); err == nil && is.Profile == cat.DefaultWorkflow && !cat.Profiles[is.Profile].Offered {
+					is.Profile = ""
+				}
+			}
 		}
-		if base.Issues[0].Profile != want {
+		edited := change.edit(base, pin)
+		changed := false
+		for i := range base.Issues {
+			if base.Issues[i].Profile != edited.Issues[i].Profile {
+				changed = true
+				break
+			}
+		}
+		if changed {
 			if len(filed) > 0 || umbrella > 0 {
 				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
 			}
-			edited := clonePlanForEdit(base)
-			for i := range edited.Issues {
-				edited.Issues[i].Profile = want
-			}
-			cand = &edited
-			profileRev = true
+			cand, profileRev = edited, true
 		}
 	}
 
@@ -1488,25 +1506,27 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 	if err != nil {
 		return planChecked{}, handoffDraft{}, err
 	}
-	if outcome != nil && len(plan.Issues) > 0 {
-		want := intake.NormalizeOutcome(strings.TrimSpace(*outcome))
+	if change.Outcome != nil && len(plan.Issues) > 0 {
+		want := intake.NormalizeOutcome(strings.TrimSpace(*change.Outcome))
 		if !intake.ValidOutcome(want) {
 			return planChecked{}, handoffDraft{}, toolError("invalid_arguments: outcome is change, plan-first, review or report")
 		}
-		if intake.NormalizeOutcome(plan.Issues[0].Outcome) != want {
+		edited := change.edit(plan, func(is *intake.Issue) { is.Outcome = want })
+		changed := false
+		for i := range plan.Issues {
+			if intake.NormalizeOutcome(plan.Issues[i].Outcome) != intake.NormalizeOutcome(edited.Issues[i].Outcome) {
+				changed = true
+				break
+			}
+		}
+		if changed {
 			if len(filed) > 0 || umbrella > 0 {
 				return planChecked{}, handoffDraft{}, s.errPlanFiled(base, filed)
 			}
-			edited := clonePlanForEdit(plan)
-			for i := range edited.Issues {
-				edited.Issues[i].Outcome = want
-			}
-			plan, err = s.validateStoredPlanFor(ctx, p, onBehalfOf, plan, plan.Hash, &edited, false, storedArgs.Draft, surface)
+			plan, err = s.validateStoredPlanFor(ctx, p, onBehalfOf, plan, plan.Hash, edited, false, storedArgs.Draft, surface)
 			if err != nil {
 				return planChecked{}, handoffDraft{}, err
 			}
 		}
 	}
+	if goesInProject && len(filed) == 0 && umbrella == 0 { // once filed (or umbrella created), what the person approved stays
+		if plan, err = s.priced(ctx, p, plan); err != nil {
+			return planChecked{}, handoffDraft{}, err
+		}
+	}
 	if len(catProfiles) > 0 {
 		activeName := catDefault
 		if len(plan.Issues) > 0 && plan.Issues[0].Profile != "" {
@@ -1523,12 +1543,17 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 	}
 
 	canStart, why := false, startSponsored
-	if !p.Sponsored {
-		for _, r := range plan.Repositories() {
-			if canStart, why = s.canStart(ctx, p, r); !canStart {
-				break
-			}
+	var approval *projectwire.Plan
+	switch {
+	case p.Sponsored:
+	case inProject(project, plan):
+		a, no, err := s.approval(ctx, p, plan, project, filed)
+		if err != nil {
+			return planChecked{}, handoffDraft{}, err
 		}
+		approval, canStart, why, starter = &a, no == "", no, nil // each repository of it says who may start its issues
+	default:
+		canStart, why = s.canStart(ctx, p, plan.Repository)
 	}
 	checked := planChecked{
 		Plan:        plan,
@@ -1550,6 +1575,7 @@ func (s *Server) handoffCheckFor(ctx context.Context, p authn.Principal, id stri
 		ActiveChoice:    activeChoice,
 		Project:         project,
 		Filed:           filed,
+		Approval:        approval,
 	}
 	if len(plan.Issues) > 0 {
 		draft.Title = plan.Issues[0].Title
@@ -1591,12 +1617,34 @@ type StartIssueResult struct {
 	CreatedAt time.Time `json:"-"`
 }
 
+// IssueRef names one issue of one repository.
+type IssueRef struct {
+	Repository string // owner/name
+	Number     int
+}
+
+// String is the reference as GitHub writes it: owner/name#12.
+func (r IssueRef) String() string { return fmt.Sprintf("%s#%d", r.Repository, r.Number) }
+
+// IssueLinks is an issue of a project, and the issues it waits for.
+type IssueLinks struct {
+	IssueRef
+	BlockedBy []IssueRef
+}
+
 // IssueStarter files a handoff's issue on GitHub and applies its labels for a linked viewer. FindIssue is
 // the newest issue titled title that it filed on repository since since: GitHub can take an issue, and its
 // answer never arrive.
+//
+// LinkIssues puts issues, all of one GitHub owner, under umbrella, and marks each as blocked by those it waits
+// for. It adds only the links that are missing, so a call that failed or was cut short is made again.
+//
+// EditedIssue is the first of issues whose title or text someone changed after it was filed.
 type IssueStarter interface {
 	StartIssue(ctx context.Context, req StartIssueRequest) (StartIssueResult, error)
 	FindIssue(ctx context.Context, repository, title string, since time.Time) (issue StartIssueResult, ok bool, err error)
+	LinkIssues(ctx context.Context, umbrella IssueRef, issues []IssueLinks) error
+	EditedIssue(ctx context.Context, issues []IssueRef) (issue IssueRef, edited bool, err error)
 }
 
 // HandoffStartRecorder records a web start, so the factory can confirm the App's factory/ready on the
@@ -1607,7 +1655,8 @@ type HandoffStartRecorder interface {
 	FiledSlices(ctx context.Context, handoff string) ([]store.FiledSlice, error)
 	ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error)
 	ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error
-	RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error
+	RecordHandoffSlice(ctx context.Context, handoff string, f store.FiledSlice, now time.Time) error
+	RecordSlicesStarted(ctx context.Context, handoff string, slices []int) error
 }
 
 type handoffCreateResponse struct {
@@ -1626,10 +1675,12 @@ type handoffCheckResponse struct {
 }
 
 type handoffStartIssue struct {
-	Index  int      `json:"index"`
-	Issue  int      `json:"issue"`
-	URL    string   `json:"url"`
-	Labels []string `json:"labels"`
+	Index int `json:"index"`
+	// Repository is where it is filed when that is not the plan's own repository.
+	Repository string   `json:"repository,omitempty"`
+	Issue      int      `json:"issue"`
+	URL        string   `json:"url"`
+	Labels     []string `json:"labels"`
 	// Link is the issue's link under the handoff's project: linked or project_link_failed.
 	// Absent when the handoff names no project.
 	Link string `json:"link,omitempty"`
@@ -1646,6 +1697,10 @@ type handoffStartResponse struct {
 	// to link an issue under it by hand. Both absent when the handoff names none.
 	Link    string          `json:"link,omitempty"`
 	Project *handoffProject `json:"project,omitempty"`
+	// More: the start of a plan in a project needs more time than one request has. The same call, made
+	// again, goes on. Issues are those filed so far, and Text says how far it is.
+	More bool   `json:"more,omitempty"`
+	Text string `json:"text,omitempty"`
 }
 
 // writeHandoffRefusal writes a JSON refusal {"error": code, "message": message} for the HTTP handoff routes.
@@ -1807,7 +1862,8 @@ func (s *Server) handoffCreateRoute(w http.ResponseWriter, r *http.Request) {
 }
 
 // handoffCheckRoute is POST /api/handoffs/{id}/check: re-validates a stored handoff with optional
-// workflow pin and outcome (plan-first / change).
+// workflow pin and outcome (plan-first / change), of every issue or, in a project, of one. ?projects=1 says that
+// the caller knows a plan that makes a project or spans repositories.
 func (s *Server) handoffCheckRoute(w http.ResponseWriter, r *http.Request) {
 	p, ok := s.principal(w, r)
 	if !ok {
@@ -1828,19 +1884,19 @@ func (s *Server) handoffCheckRoute(w http.ResponseWriter, r *http.Request) {
 		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: request body is unreadable or too large")
 		return
 	}
-	var in struct {
-		Workflow *string `json:"workflow,omitempty"`
-		Outcome  *string `json:"outcome,omitempty"`
-	}
+	var in handoffChange
 	if len(strings.TrimSpace(string(raw))) > 0 {
 		if mcpwire.DecodeArgs(raw, &in) != nil {
-			writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: only {workflow, outcome} are taken")
+			writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: only {issue, workflow, outcome} are taken")
 			return
 		}
 	}
 	ctx, cancel := mcpContext(r)
 	defer cancel()
-	checked, draft, err := s.handoffCheckFor(ctx, p, id, in.Workflow, in.Outcome, "")
+	checked, draft, err := s.handoffCheckFor(ctx, p, id, in, "")
+	if err == nil && r.URL.Query().Get("projects") == "" && inProject(nil, checked.Plan) {
+		err = errUpdateMaku(s.planPage(id))
+	}
 	if err != nil {
 		s.writeHandoffError(w, err)
 		return
@@ -1887,9 +1943,10 @@ func webStartable(c planChecked) planChecked {
 // factory/ready labels, and records the start, which the factory's intake confirms the App's label
 // against (broker-confirmed handoff).
 type handoffStartIn struct {
-	Hash     string  `json:"hash,omitempty"`
-	Workflow *string `json:"workflow,omitempty"`
-	Outcome  *string `json:"outcome,omitempty"`
+	Hash     string        `json:"hash,omitempty"`
+	Workflow *string       `json:"workflow,omitempty"`
+	Outcome  *string       `json:"outcome,omitempty"`
+	work     time.Duration // how long this press files the issues of a project, startWork when zero
 }
 type startRefusal struct {
 	err           error
@@ -1926,6 +1983,7 @@ func (s *Server) handoffStartRoute(w http.ResponseWriter, r *http.Request) {
 		writeHandoffRefusal(w, http.StatusBadRequest, "invalid_arguments", "invalid_arguments: only {hash, workflow, outcome} are taken")
 		return
 	}
+	in.work = pageWork
 	ctx, cancel := mcpContext(r)
 	defer cancel()
 	resp, no := s.startHandoff(ctx, p, id, in)
@@ -1941,7 +1999,7 @@ func (s *Server) handoffStartRoute(w http.ResponseWriter, r *http.Request) {
 }
 
 func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string, in handoffStartIn) (handoffStartResponse, *startRefusal) {
-	checked, draft, err := s.handoffCheckFor(ctx, p, id, in.Workflow, in.Outcome, "")
+	checked, draft, err := s.handoffCheckFor(ctx, p, id, handoffChange{Workflow: in.Workflow, Outcome: in.Outcome}, "")
 	if err != nil {
 		return handoffStartResponse{}, &startRefusal{err: err}
 	}
@@ -1971,13 +2029,17 @@ func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string,
 		case startAccessUnwired, startUnverified:
 			return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, checked.CanStartWhy, "GitHub access could not be verified right now.")
 		case startNotMaintainer:
-			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotMaintainer, notMaintainerStart)
+			text := notMaintainerStart
+			if draft.Approval != nil {
+				text = strings.Join(draft.Approval.Does, " ")
+			}
+			return handoffStartResponse{}, startRefused(http.StatusForbidden, startNotMaintainer, text)
 		default:
 			return handoffStartResponse{}, startRefused(http.StatusForbidden, checked.CanStartWhy, "Starting tasks from here is not allowed.")
 		}
 	}
-	st := &planStart{id: id, by: p, login: login, stepUpShown: stepUpShown(checked.Plan, 0), draft: draft,
-		toFile: slicesToFile(draft, checked.Plan), filed: map[int]int{}}
+	st := &planStart{id: id, by: p, login: login, stepUpShown: stepUpShown(checked.Plan, 0), plan: checked.Plan, draft: draft,
+		toFile: slicesToFile(draft, checked.Plan), filed: map[int]int{}, toStart: map[int]bool{}, work: cmp.Or(in.work, startWork)}
 	for i, is := range st.toFile {
 		d, err := s.checkFinalDraft(ctx, is.Title, is.Body)
 		if err != nil {
@@ -1989,7 +2051,10 @@ func (s *Server) startHandoff(ctx context.Context, p authn.Principal, id string,
 		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "Starting tasks from the web UI is not configured on this broker.")
 	}
 	for _, f := range draft.Filed {
-		st.filed[f.Index] = f.Issue
+		st.filed[f.Index], st.toStart[f.Index] = f.Issue, f.ToStart
+	}
+	if draft.Approval != nil {
+		return s.startInProject(ctx, st)
 	}
 	results := make([]handoffStartIssue, 0, len(st.toFile))
 	for _, is := range st.toFile {
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handoffapproval.go
@@ -0,0 +1,158 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"cmp"
+	"context"
+	"slices"
+	"strings"
+
+	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/factory/catalogue"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/taskid"
+	"github.com/Smana/maku/internal/intake"
+	"github.com/Smana/maku/internal/projectview"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// handoffChange is what a check changes of a stored plan: one of its issues, or every one when Issue is 0.
+type handoffChange struct {
+	Issue    int     `json:"issue,omitempty"`
+	Workflow *string `json:"workflow,omitempty"`
+	Outcome  *string `json:"outcome,omitempty"`
+}
+
+// edit is plan with set done to each issue that c changes.
+func (c handoffChange) edit(plan intake.Plan, set func(*intake.Issue)) *intake.Plan {
+	out := clonePlanForEdit(plan)
+	for i := range out.Issues {
+		if c.Issue == 0 || c.Issue == i+1 {
+			set(&out.Issues[i])
+		}
+	}
+	return &out
+}
+
+// inProject reports whether plan is started as a project is (startInProject): its issues have an amount each, and the
+// factory counts them. A factory with no model prices counts none: there, a plan of one repository into a project
+// that exists starts as it does outside one, and its issues are linked as they are filed.
+func inProject(project *handoffProject, plan intake.Plan) bool {
+	return makesProject(plan) || len(plan.Repositories()) > 1 ||
+		project != nil && slices.ContainsFunc(plan.Issues, func(is intake.Issue) bool { return is.CeilingUSD > 0 })
+}
+
+// planPage is where a person reads a plan that is started as a project is, and starts it.
+func (s *Server) planPage(id string) string {
+	return strings.TrimRight(s.PublicURL, "/") + "/plans/" + id
+}
+
+// priced is plan with the amount of each issue: the most that one may cost with its workflow, as the factory counts
+// it. A plan that only runs as a project is refused where the factory has no model prices.
+func (s *Server) priced(ctx context.Context, p authn.Principal, plan intake.Plan) (intake.Plan, error) {
+	if s.Catalogue == nil {
+		return plan, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
+	}
+	usd := make([]float64, len(plan.Issues))
+	for i, is := range plan.Issues {
+		cat, err := s.Catalogue.Get(ctx, p, plan.Home(is), "")
+		if err != nil {
+			return plan, (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
+		}
+		usd[i] = cat.Profiles[workflowOf(is, cat)].CeilingUSD
+	}
+	switch {
+	case !slices.Contains(usd, 0):
+		return intake.Priced(plan, usd), nil
+	case inProject(nil, plan):
+		return plan, errMeterUnpriced
+	}
+	return plan, nil
+}
+
+// workflowOf is the workflow that is runs in the repository of cat: its own, or that repository's default.
+func workflowOf(is intake.Issue, cat catalogue.Catalogue) string {
+	return cmp.Or(is.Profile, cat.DefaultWorkflow)
+}
+
+// approval is plan as the person approves it: the page of its project, before that runs. why is what keeps them from
+// starting any of it, empty when they may start some.
+func (s *Server) approval(ctx context.Context, p authn.Principal, plan intake.Plan, project *handoffProject, filed []handoffFiled) (out projectwire.Plan, why string, err error) {
+	if s.Catalogue == nil {
+		return out, "", (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
+	}
+	cats, may := map[string]catalogue.Catalogue{}, map[string]bool{}
+	for _, name := range plan.Repositories() {
+		cat, err := s.Catalogue.Get(ctx, p, name, "")
+		if err != nil {
+			return out, "", (&intake.ProfileRefusal{Code: intake.CatalogueUnavailable}).Refusal()
+		}
+		cats[name] = cat
+		r := projectwire.PlanRepository{Repository: cat.Repository}
+		switch ok, no := s.canStart(ctx, p, name); {
+		case ok && (cat.Maintainer || cat.Starter):
+			r.CanStart, may[name] = true, true
+		case no == startNotOffered: // keep startNotOffered distinct from NotMaintainer
+			r.CanStartWhy, why = startNotOffered, cmp.Or(why, startNotOffered)
+		case ok: // someone else starts it
+			r.CanStartWhy, r.Starters, why = projectwire.NotMaintainer, cat.Starters, cmp.Or(why, startNotMaintainer)
+		default: // what a Start leaves out must be known
+			return out, "", intake.ReasonRefusal(intake.ReasonRepositoryUnverified)
+		}
+		if cat.Maintainer {
+			r.Workflows = planWorkflows(cat)
+		}
+		out.Repositories = append(out.Repositories, r)
+	}
+	if len(may) > 0 {
+		why = ""
+	}
+
+	on := map[int]handoffFiled{}
+	for _, f := range filed {
+		on[f.Index] = f
+	}
+	issues := make([]projectview.Planned, len(plan.Issues))
+	left := len(filed) < len(plan.Issues)
+	for i, is := range plan.Issues {
+		cat := cats[plan.Home(is)]
+		row := projectwire.PlanIssue{Index: i + 1, Repository: cat.Repository, Title: is.Title, Workflow: workflowOf(is, cat), MicroUSD: config.MicroUSD(is.CeilingUSD)}
+		if o := intake.NormalizeOutcome(is.Outcome); o != intake.OutcomeChange {
+			row.Outcome = o
+		}
+		f, done := on[i+1]
+		if done {
+			row.Filed = &projectwire.PlanFiled{Issue: f.Issue, URL: f.URL}
+		}
+		issues[i] = projectview.Planned{PlanIssue: row, After: is.DependsOn, ToStart: !done || f.ToStart}
+		left = left || f.ToStart && may[plan.Home(is)]
+	}
+
+	own := cats[plan.Repository].Repository
+	if project != nil {
+		out.Project = projectwire.PlanProject{ID: project.ID, Title: project.Title, Repository: project.Repository, URL: project.URL, Issue: project.Issue}
+	}
+	if makesProject(plan) {
+		out.Project.Title, out.Project.Body, out.Project.Repository = plan.NewProject.Title, plan.NewProject.Body, own
+	}
+	if out.Started = !left; out.Started && project != nil && project.ID == "" { // its Start made it, under the name that the factory gives an umbrella issue's
+		project.ID = taskid.Name(taskid.ProjectKey(own, project.Issue))
+		out.Project.ID = project.ID
+	}
+	return projectview.PlanOf(out, issues, func(repository string) string {
+		for _, cat := range cats {
+			if cat.Repository == repository {
+				return map[string]string{catalogue.ReleasesSeen: factoryv1.ReleaseWaiting, catalogue.ReleasesUnseen: factoryv1.ReleaseUnseen}[cat.Releases]
+			}
+		}
+		return ""
+	}), why, nil
+}
+
+// planWorkflows are the workflows that an issue may be given in the repository of cat, its default first.
+func planWorkflows(cat catalogue.Catalogue) []projectwire.PlanWorkflow {
+	names := cat.Workflows()
+	if !slices.Contains(names, cat.DefaultWorkflow) {
+		names = append([]string{cat.DefaultWorkflow}, names...)
+	}
+	out := make([]projectwire.PlanWorkflow, len(names))
+	for i, name := range names {
+		pr := cat.Profiles[name]
+		out[i] = projectwire.PlanWorkflow{Name: name, Description: pr.Description, MicroUSD: config.MicroUSD(pr.CeilingUSD)}
+	}
+	return out
+}
--- a/internal/humanapi/handoffproject.go
+++ b/internal/humanapi/handoffproject.go
@@ -43,11 +43,19 @@ type handoffProject struct {
 const (
 	errProjectUnknown     = toolError("project_unknown: there is no such project, or you may not see it; maku projects lists the ones you may")
 	errProjectClosed      = toolError("project_closed: the project's umbrella issue is closed; reopen it on GitHub, or hand off without project")
+	errProjectPaused      = toolError("project_paused: someone paused this project: resume it on its page, then try again")
 	errProjectOtherOwner  = toolError("project_other_owner: a project's issues share its umbrella's GitHub owner; hand off without project, or name a project of that owner")
 	errProjectUnavailable = toolError("project_unavailable: projects cannot be read or linked right now; try again, or hand off without project")
 	errProjectsOff        = toolError("projects_off: Maku makes no project here: projects are off, or a plan files one issue only")
+	errMeterUnpriced      = toolError("meter_unpriced: a project starts within an amount, and this factory has no model prices to count one with: ask whoever runs Maku to set them, or hand off the issues of one repository at a time without newProject")
 )
 
+// errUpdateMaku refuses an older client a plan that makes a project or spans repositories: it files with the
+// developer's own gh, and knows one repository. page is where the plan starts without it.
+func errUpdateMaku(page string) toolError {
+	return toolError("update_maku: this plan makes a project or spans repositories, and this maku is too old to start it: update maku, or start it on " + page)
+}
+
 // errProjectReadOnly refuses a caller who sees the project and may not add to it: adding changes
 // the umbrella issue, for which GitHub asks triage on its repository, and write is the nearest
 // level the check knows at or above it. It names the umbrella's repository, which the caller
@@ -63,13 +71,13 @@ func handoffProjectStatus(e toolError) int {
 	switch code {
 	case "project_unknown":
 		return http.StatusNotFound
-	case "project_closed":
+	case "project_closed", "project_paused", "update_maku":
 		return http.StatusConflict
 	case "project_other_owner":
 		return http.StatusBadRequest
 	case "project_read_only":
 		return http.StatusForbidden
-	case "project_unavailable":
+	case "project_unavailable", "meter_unpriced":
 		return http.StatusServiceUnavailable
 	}
 	return 0
@@ -145,6 +153,8 @@ func (s *Server) handoffProjectFor(ctx context.Context, p authn.Principal, id, r
 		return nil, errProjectUnknown
 	case view.State != factoryv1.ProjectOpen:
 		return nil, errProjectClosed
+	case view.Paused != nil:
+		return nil, errProjectPaused
 	}
 	adds, err := s.writesRepository(ctx, view.Repository, p)
 	switch {
--- a/internal/humanapi/refusals.go
+++ b/internal/humanapi/refusals.go
@@ -266,6 +266,40 @@ var refusalCatalogue = map[string]refusalEntry{
 		Next:  "reopen it on GitHub, or hand the work off without a project.",
 		Agent: agentStop,
 	},
+	"project_paused": {
+		Lines: []string{
+			"That project is paused.",
+			"Nothing new starts in it until someone resumes it.",
+		},
+		Next:  "resume it on its page, then ask again.",
+		Agent: agentStop,
+	},
+	"meter_unpriced": {
+		Lines: []string{
+			"Maku cannot start a project here.",
+			"A project starts within an amount, and this deployment has no model prices to count one with.",
+		},
+		Next:  "ask whoever runs Maku to set them (setting: `meter.prices`), or hand off one repository's issues at a time.",
+		Agent: "Show this block. If the developer agrees, hand off each repository's issues on their own, without newProject.",
+	},
+	"edited_issue": {
+		Lines: []string{
+			"An issue of this plan was changed on GitHub after it was filed.",
+			"Every issue is filed, and nothing is started.",
+		},
+		Next:   "read it on GitHub, then start the project from its page.",
+		Agent:  agentStop,
+		Detail: true, // names the issue
+	},
+	"update_maku": {
+		Lines: []string{
+			"This plan needs a newer `maku`.",
+			"It makes a project or spans repositories, and this one would file it all in one.",
+		},
+		Next:   "update `maku`, then ask again.",
+		Agent:  agentStop,
+		Detail: true, // the plan's page, where it starts without maku
+	},
 	"project_other_owner": {
 		Lines: []string{
 			"That project belongs to a different GitHub owner.",
--- a/internal/humanapi/runcreate.go
+++ b/internal/humanapi/runcreate.go
@@ -515,7 +515,7 @@ func (s *Server) fromHandoff(ctx context.Context, p authn.Principal, a *runCreat
 	case a.PlanHash != "" && !hashRE.MatchString(a.PlanHash):
 		return toolError("invalid_arguments: plan_hash is the sha256: value the plan was shown with")
 	}
-	checked, _, err := s.handoffCheckFor(ctx, p, a.Handoff, nil, nil, a.OnBehalfOf)
+	checked, _, err := s.handoffCheckFor(ctx, p, a.Handoff, handoffChange{}, a.OnBehalfOf)
 	if err != nil {
 		return err
 	}
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -261,6 +261,9 @@ type Server struct {
 	// ProjectActs takes the buttons of a project's page to the factory. nil refuses them (projects_unavailable).
 	// Only beside Projects.
 	ProjectActs ProjectActor
+	// ProjectStarts has the factory record the Start of a plan in a project. nil refuses such a start as
+	// unavailable.
+	ProjectStarts ProjectStarter
 	// HandoffStarts records each web start (broker-confirmed handoff): the factory accepts the App's
 	// factory/ready on the filed issue only against that record. Nil refuses web start as unavailable.
 	HandoffStarts HandoffStartRecorder
@@ -437,6 +440,7 @@ func (s *Server) Routes() http.Handler {
 	if s.Projects != nil { // human.projects.enabled: off, the pages and the API are a 404
 		mux.Handle("GET /projects", withCSP(index))
 		mux.Handle("GET /projects/{id}", withCSP(index))
+		mux.Handle("GET /plans/{id}", withCSP(index)) // a plan is approved as the page of its project
 		mux.HandleFunc("GET /api/projects", s.listProjects)
 		mux.HandleFunc("GET /api/projects/{id}", s.projectRoute)
 		s.projectActRoutes(mux)
````

- [ ] **Step 5: File, link and start**

````diff
--- a/internal/humanapi/handofffiled.go
+++ b/internal/humanapi/handofffiled.go
@@ -7,7 +7,6 @@ import (
 	"errors"
 	"fmt"
 	"io"
-	"maps"
 	"math"
 	"net/http"
 	"slices"
@@ -36,41 +35,69 @@ const (
 	startFailed     = "start_failed"     // GitHub did not take an issue
 	startUnrecorded = "start_unrecorded" // an issue is filed, and the factory does not know its start
 	startRunning    = "start_running"    // another press is filing this plan
+	editedIssue     = "edited_issue"     // someone changed an issue between its filing and its start
 	planFiled       = "plan_filed"
 )
 
+const planRunning = "This plan is already being started. Open it again in a moment."
+
 // handoffFiled is one issue of a plan that is filed already, by the App or by the developer's own gh.
 type handoffFiled struct {
-	Index int    `json:"index"`
-	Issue int    `json:"issue"`
-	URL   string `json:"url"`
+	Index int `json:"index"`
+	// Repository is where it is filed when that is not the plan's own repository.
+	Repository string `json:"repository,omitempty"`
+	Issue      int    `json:"issue"`
+	URL        string `json:"url"`
+	// ToStart: the App filed it in a project, and its start is still to come.
+	ToStart bool `json:"toStart,omitempty"`
+}
+
+// ref is the issue as a sentence about its plan names it: #101, or web#7 in another repository.
+func (f handoffFiled) ref() string {
+	_, name, _ := strings.Cut(f.Repository, "/")
+	return fmt.Sprintf("%s#%d", name, f.Issue)
 }
 
-// filedIssues are the issues of handoff id that are filed already, in the plan's order.
-func (s *Server) filedIssues(ctx context.Context, id, repository string) ([]handoffFiled, error) {
+// filedIssues are the issues of handoff id that are filed already, in the plan's order, and the umbrella
+// issue of the project it makes, 0 until that is filed.
+func (s *Server) filedIssues(ctx context.Context, id string, plan intake.Plan) (out []handoffFiled, umbrella int, err error) {
 	if s.HandoffStarts == nil {
-		return nil, nil
+		return nil, 0, nil
 	}
 	filed, err := s.HandoffStarts.FiledSlices(ctx, id)
 	if err != nil {
-		return nil, err
+		return nil, 0, err
 	}
-	out := make([]handoffFiled, len(filed))
-	for i, f := range filed {
-		out[i] = handoffFiled{Index: f.Slice, Issue: f.Issue, URL: issueURL(repository, f.Issue)}
+	for _, f := range filed {
+		if f.Slice == store.UmbrellaSlice {
+			umbrella = f.Issue
+			continue
+		}
+		is := planIssue(plan, f.Slice)
+		out = append(out, handoffFiled{Index: f.Slice, Repository: is.Repository, Issue: f.Issue,
+			URL: issueURL(plan.Home(is), f.Issue), ToStart: f.ToStart})
 	}
-	return out, nil
+	return out, umbrella, nil
+}
+
+// planIssue is the plan's nth issue, from 1. For any other n, as the umbrella issue's, it is one that says nothing,
+// whose home is the plan's own repository.
+func planIssue(plan intake.Plan, n int) intake.Issue {
+	if n < 1 || n > len(plan.Issues) {
+		return intake.Issue{}
+	}
+	return plan.Issues[n-1]
 }
 
 func issueURL(repository string, n int) string {
 	return fmt.Sprintf("https://github.com/%s/issues/%d", repository, n)
 }
 
-// issueRefs names issues as a sentence does: "#101", "#101 and #102", "#101, #102 and #103".
+// issueRefs names issues as a sentence does: "#101", "#101 and #102", "#101, #102 and web#7".
 func issueRefs(filed []handoffFiled) string {
 	refs := make([]string, len(filed))
 	for i, f := range filed {
-		refs[i] = fmt.Sprintf("#%d", f.Issue)
+		refs[i] = f.ref()
 	}
 	if len(refs) < 2 {
 		return strings.Join(refs, "")
@@ -115,9 +142,22 @@ type planStart struct {
 	by          authn.Principal
 	login       string // by's, on GitHub
 	stepUpShown bool
+	plan        intake.Plan
 	draft       handoffDraft
 	toFile      []intake.Issue
-	filed       map[int]int // slice to issue
+	filed       map[int]int   // slice to issue, the umbrella issue that the plan makes included
+	toStart     map[int]bool  // the slices that the App filed in a project, and that are not started yet
+	work        time.Duration // how long this press files issues, in a project
+}
+
+// takes reports whether issue n of repository is filed for a slice of this plan.
+func (st *planStart) takes(repository string, n int) bool {
+	for i, issue := range st.filed {
+		if issue == n && strings.EqualFold(st.plan.Home(planIssue(st.plan, i)), repository) {
+			return true
+		}
+	}
+	return false
 }
 
 // already is slice's result when it was filed before this press.
@@ -130,7 +170,7 @@ func (st *planStart) failedText() string {
 	var filed []handoffFiled
 	for _, is := range st.toFile {
 		if n := st.filed[is.Index]; n > 0 {
-			filed = append(filed, handoffFiled{Issue: n})
+			filed = append(filed, handoffFiled{Repository: is.Repository, Issue: n})
 		}
 	}
 	if len(filed) == 0 {
@@ -151,41 +191,61 @@ func (st *planStart) dependsOn(is intake.Issue) []int32 {
 }
 
 // startLabels are the labels is is filed with: factory/ready, last, starts the task.
-func startLabels(is intake.Issue) []string {
-	var labels []string
+func startLabels(is intake.Issue) []string { return append(planLabels(is), "factory/ready") }
+
+// planLabels are the labels that say what is asks for. In a project an issue is filed with these alone.
+func planLabels(is intake.Issue) []string {
+	labels := []string{}
 	if is.Profile != "" {
 		labels = append(labels, "workflow:"+is.Profile)
 	}
 	if is.Outcome == intake.OutcomePlanFirst || is.Outcome == intake.OutcomeReport {
 		labels = append(labels, is.Outcome)
 	}
-	return append(labels, "factory/ready")
+	return labels
 }
 
-// takeIssue files is on GitHub with labels. A slice that was tried since since may be filed all the same: its
-// issue is looked for first, and late says that the factory no longer waits for the start of the one found.
-func (s *Server) takeIssue(ctx context.Context, st *planStart, is intake.Issue, labels []string, since time.Time) (issue StartIssueResult, late bool, err error) {
+// takeIssue files req for the plan's slice on GitHub. A slice that was tried since since may be filed all the
+// same: its issue is looked for first, and late says that the factory no longer waits for the start of the one
+// found.
+func (s *Server) takeIssue(ctx context.Context, st *planStart, req StartIssueRequest, since time.Time) (issue StartIssueResult, late bool, err error) {
 	if !since.IsZero() {
-		found, ok, err := s.IssueStarter.FindIssue(ctx, st.draft.Repository, is.Title, since)
+		found, ok, err := s.IssueStarter.FindIssue(ctx, req.Repository, req.Title, since)
 		if err != nil {
 			return StartIssueResult{}, false, err
 		}
 		// Two slices may have one title: the issue of another slice is not this one's.
-		if ok && !slices.Contains(slices.Collect(maps.Values(st.filed)), found.Number) {
+		if ok && !st.takes(req.Repository, found.Number) {
 			return found, s.handoffNow().Sub(found.CreatedAt) >= recordGrace, nil
 		}
 	}
-	issue, err = s.IssueStarter.StartIssue(ctx, StartIssueRequest{
-		Repository: st.draft.Repository,
-		Title:      is.Title,
-		Body:       appendDependsOn(is.Body, st.dependsOn(is)),
-		Labels:     labels,
-		Viewer:     st.login,
-		Principal:  st.by.ID,
-	})
+	req.Viewer, req.Principal = st.login, st.by.ID
+	issue, err = s.IssueStarter.StartIssue(ctx, req)
 	return issue, false, err
 }
 
+// claimSlice takes a slice for this press alone. since is when an earlier press tried it, zero before. issue is
+// the one that another press filed for it since this one read the plan: then nothing is taken.
+func (s *Server) claimSlice(ctx context.Context, st *planStart, n int) (since time.Time, issue int, no *startRefusal) {
+	now := s.handoffNow()
+	since, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, n, now, now.Add(startLease))
+	switch {
+	case err != nil:
+		s.log().Error("handoff slice not claimed", "handoff", st.id, "slice", n, "err", err)
+		return time.Time{}, 0, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
+	case ok:
+		return since, 0, nil
+	}
+	if filed, err := s.HandoffStarts.FiledSlices(ctx, st.id); err == nil {
+		for _, f := range filed {
+			if f.Slice == n {
+				return time.Time{}, f.Issue, nil
+			}
+		}
+	}
+	return time.Time{}, 0, startRefused(http.StatusConflict, startRunning, planRunning)
+}
+
 // fileSlice files one issue of the plan through the factory App, with its labels, and records it. A slice
 // that is filed already is answered as it is. One press at a time files a slice.
 func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue) (handoffStartIssue, *startRefusal) {
@@ -193,30 +253,23 @@ func (s *Server) fileSlice(ctx context.Context, st *planStart, is intake.Issue)
 		return st.already(is.Index, n), nil
 	}
 	now := s.handoffNow()
-	since, ok, err := s.HandoffStarts.ClaimHandoffSlice(ctx, st.id, is.Index, now, now.Add(startLease))
-	if err != nil {
-		s.log().Error("handoff slice not claimed", "handoff", st.id, "slice", is.Index, "err", err)
-		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "This plan cannot be started right now.")
-	}
-	if !ok { // another press holds the slice, or has filed it since this one read the plan
-		if filed, err := s.filedIssues(ctx, st.id, st.draft.Repository); err == nil {
-			for _, f := range filed {
-				if f.Index == is.Index {
-					return st.already(f.Index, f.Issue), nil
-				}
-			}
-		}
-		return handoffStartIssue{}, startRefused(http.StatusConflict, startRunning, "This plan is already being started. Open it again in a moment.")
+	since, filed, no := s.claimSlice(ctx, st, is.Index)
+	switch {
+	case no != nil:
+		return handoffStartIssue{}, no
+	case filed > 0:
+		return st.already(is.Index, filed), nil
 	}
 	labels := startLabels(is)
-	issue, late, err := s.takeIssue(ctx, st, is, labels, since)
+	issue, late, err := s.takeIssue(ctx, st, StartIssueRequest{Repository: st.draft.Repository, Title: is.Title,
+		Body: appendDependsOn(is.Body, st.dependsOn(is)), Labels: labels}, since)
 	if err != nil {
 		s.log().Warn("handoff start failed", "handoff", st.id, "repository", st.draft.Repository, "err", err)
 		s.releaseSlice(ctx, st.id, is.Index)
 		return handoffStartIssue{}, startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
 	}
 	if late {
-		if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, is.Index, issue.Number, now); err != nil {
+		if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, store.FiledSlice{Slice: is.Index, Issue: issue.Number}, now); err != nil {
 			s.log().Error("handoff slice not recorded", "handoff", st.id, "slice", is.Index, "issue", issue.Number, "err", err)
 			s.releaseSlice(ctx, st.id, is.Index)
 		}
@@ -285,8 +338,8 @@ func (s *Server) handoffFiledRoute(w http.ResponseWriter, r *http.Request) {
 	writeJSON(w, map[string]any{"filed": filed})
 }
 
-// recordFiled records issue as slice of p's handoff id, and answers what is filed of it.
-func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string, slice, issue int) ([]handoffFiled, error) {
+// recordFiled records issue as slice n of p's handoff id, and answers what is filed of it.
+func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string, n, issue int) ([]handoffFiled, error) {
 	if s.Handoffs == nil || s.HandoffStarts == nil {
 		return nil, errors.New("humanapi: no handoff store wired")
 	}
@@ -294,11 +347,12 @@ func (s *Server) recordFiled(ctx context.Context, p authn.Principal, id string,
 	if err != nil {
 		return nil, err
 	}
-	if !slices.ContainsFunc(slicesToFile(handoffDraft{WholePlans: true}, plan), func(is intake.Issue) bool { return is.Index == slice }) {
+	if !slices.ContainsFunc(slicesToFile(handoffDraft{WholePlans: true}, plan), func(is intake.Issue) bool { return is.Index == n }) {
 		return nil, toolError(badFiledArgs)
 	}
-	if err := s.HandoffStarts.RecordHandoffSlice(ctx, id, slice, issue, s.handoffNow()); err != nil {
+	if err := s.HandoffStarts.RecordHandoffSlice(ctx, id, store.FiledSlice{Slice: n, Issue: issue}, s.handoffNow()); err != nil {
 		return nil, err
 	}
-	return s.filedIssues(ctx, id, plan.Repository)
+	filed, _, err := s.filedIssues(ctx, id, plan)
+	return filed, err
 }
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/handoffprojectstart.go
@@ -0,0 +1,258 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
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
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/sanitize"
+	"github.com/Smana/maku/internal/intake"
+	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/runrequest"
+	"github.com/Smana/maku/internal/store"
+)
+
+// startWork is how long one press of Start files and links a plan in a project before it answers that there is more
+// to do. The call that runs by then still has time to end within the request (mcpTimeout).
+const startWork = 15 * time.Second
+
+// pageWork is how long a press from a page or a terminal files issues before it says how far it is: someone looks
+// at it. A coding agent's call takes startWork, since each one costs it a turn.
+const pageWork = 3 * time.Second
+
+// ProjectStarter has the factory record the Start of a plan's issues, made by the person whose token it is, and
+// answers their project's id. The factory makes the project when it has not seen the umbrella issue yet, and then
+// starts the issues itself. An issue that a Start covers already adds nothing, its amount neither: the same Start can
+// be asked for again when its answer was lost. runrequest.Factory implements it.
+type ProjectStarter interface {
+	StartPlan(ctx context.Context, accessToken string, start runrequest.PlanStart) (project string, err error)
+}
+
+// makesProject reports whether a plan makes the project that its issues go into.
+func makesProject(plan intake.Plan) bool { return plan.NewProject != (intake.NewProject{}) }
+
+// madeProject is the project that plan made, once its umbrella issue is filed. Its id comes with its Start.
+func madeProject(plan intake.Plan, umbrella int) *handoffProject {
+	return &handoffProject{Title: plan.NewProject.Title, URL: issueURL(plan.Repository, umbrella), Repository: plan.Repository, Issue: umbrella}
+}
+
+// startInProject is one press of Start on a plan whose issues go into a project. It files the umbrella issue when
+// the plan makes the project, then the issues, links them, and has the factory start them last: no task starts
+// before its order is on GitHub. Each step reads what an earlier press did and adds the rest, so a press goes on
+// where GitHub, or the time of one request, stopped the last one.
+func (s *Server) startInProject(ctx context.Context, st *planStart) (handoffStartResponse, *startRefusal) {
+	if s.ProjectStarts == nil {
+		return handoffStartResponse{}, startRefused(http.StatusServiceUnavailable, "start_unavailable", "Starting a plan in a project is not configured on this broker.")
+	}
+	stop, until := s.handoffNow().Add(st.work), s.handoffNow().Add(startWork)
+	if no := s.fileUmbrella(ctx, st); no != nil {
+		return handoffStartResponse{}, no
+	}
+	for _, is := range st.toFile {
+		if s.handoffNow().After(stop) {
+			return st.answer("", true), nil
+		}
+		if no := s.fileToStart(ctx, st, is.Index, StartIssueRequest{Repository: st.plan.Home(is), Title: is.Title, Body: is.Body, Labels: planLabels(is)}); no != nil {
+			return handoffStartResponse{}, no
+		}
+	}
+	// One that the developer's own gh filed is linked with the rest and not started: a number that a caller names
+	// says nothing of the issue's text. Nor is one that is someone else's to start (PJ13).
+	// Always run linkFiled even when len(begin) == 0 so filed issues are linked under the umbrella and to blockers.
+	begin := slices.DeleteFunc(slices.Clone(st.toFile), func(is intake.Issue) bool { return !st.toStart[is.Index] || !st.mayStart(is) })
+	if s.handoffNow().After(stop) {
+		return st.answer("", true), nil
+	}
+	if no, more := s.linkFiled(ctx, st, until); no != nil || more {
+		return st.answer("", more), no
+	}
+	if len(begin) == 0 {
+		return st.answer(projectLinked, false), nil
+	}
+	if no := s.startFiled(ctx, st, begin); no != nil {
+		return handoffStartResponse{}, no
+	}
+	return st.answer(projectLinked, false), nil
+}
+
+// fileUmbrella files the umbrella issue of the project that the plan makes, with the label by which the factory
+// knows a project.
+func (s *Server) fileUmbrella(ctx context.Context, st *planStart) *startRefusal {
+	if st.draft.Project != nil {
+		return nil
+	}
+	if err := s.makesProjects(ctx, st.by); err != nil {
+		return &startRefusal{err: err}
+	}
+	info, _ := s.factoryInstallInfo(ctx, st.by.AccessToken)
+	d, err := s.checkDraftWith(ctx, st.plan.NewProject.Title, st.plan.NewProject.Body, sanitize.CheckProject)
+	if err != nil {
+		return &startRefusal{err: err}
+	}
+	if no := s.fileToStart(ctx, st, store.UmbrellaSlice, StartIssueRequest{Repository: st.plan.Repository, Title: d.Title, Body: d.Body, Labels: []string{info.ProjectsLabel}}); no != nil {
+		return no
+	}
+	st.draft.Project = madeProject(st.plan, st.filed[store.UmbrellaSlice])
+	return nil
+}
+
+// fileToStart files one slice of a plan in a project, and records that its start is still to come. The umbrella
+// issue never starts.
+func (s *Server) fileToStart(ctx context.Context, st *planStart, n int, req StartIssueRequest) *startRefusal {
+	if st.filed[n] > 0 {
+		return nil
+	}
+	since, filed, no := s.claimSlice(ctx, st, n)
+	switch {
+	case no != nil:
+		return no
+	case filed > 0: // since this press read the plan
+		return startRefused(http.StatusConflict, startRunning, planRunning)
+	}
+	umbrella := n == store.UmbrellaSlice
+	issue, _, err := s.takeIssue(ctx, st, req, since)
+	if err != nil {
+		s.log().Warn("handoff start failed", "handoff", st.id, "repository", req.Repository, "slice", n, "err", err)
+		s.releaseSlice(ctx, st.id, n)
+		if umbrella {
+			return startRefused(http.StatusServiceUnavailable, startFailed, "GitHub did not take the project's umbrella issue, so nothing is filed. Start again.")
+		}
+		return startRefused(http.StatusServiceUnavailable, startFailed, st.failedText())
+	}
+	if err := s.HandoffStarts.RecordHandoffSlice(ctx, st.id, store.FiledSlice{Slice: n, Issue: issue.Number, ToStart: !umbrella}, s.handoffNow()); err != nil {
+		s.log().Error("handoff slice not recorded", "handoff", st.id, "repository", req.Repository, "slice", n, "issue", issue.Number, "err", err)
+		s.releaseSlice(ctx, st.id, n)
+		return startRefused(http.StatusServiceUnavailable, startUnrecorded, "The issue was filed at "+issue.URL+
+			", but Maku could not note it. Start again: it is not filed twice.")
+	}
+	st.filed[n], st.toStart[n] = issue.Number, !umbrella
+	return nil
+}
+
+// linkFiled puts the plan's issues under the project's umbrella issue and marks what each one waits for. more:
+// until came first.
+func (s *Server) linkFiled(ctx context.Context, st *planStart, until time.Time) (no *startRefusal, more bool) {
+	links := make([]IssueLinks, len(st.toFile))
+	for i, is := range st.toFile {
+		links[i].IssueRef = st.ref(is.Index)
+		for _, dep := range is.DependsOn {
+			links[i].BlockedBy = append(links[i].BlockedBy, st.ref(dep))
+		}
+	}
+	lctx, cancel := context.WithTimeout(ctx, until.Sub(s.handoffNow()))
+	defer cancel()
+	umbrella := st.umbrella()
+	err := s.IssueStarter.LinkIssues(lctx, umbrella, links)
+	switch {
+	case err == nil:
+		return nil, false
+	case lctx.Err() != nil && ctx.Err() == nil:
+		return nil, true
+	}
+	s.log().Warn("handoff links failed", "handoff", st.id, "repository", umbrella.Repository, "issue", umbrella.Number, "err", err)
+	return startRefused(http.StatusServiceUnavailable, startFailed, "Every issue is filed. GitHub did not take a link between them. Start again to link and start them."), false
+}
+
+// notStarted says why the factory started none of a plan's issues, by its refusal.
+var notStarted = map[string]string{
+	"may_not_start":               "you may not start tasks in one of these repositories.",
+	"meter_unpriced":              "this factory has no model prices any more. Whoever runs Maku sets them.",
+	"private_code_unacknowledged": "one of these repositories is private, and whoever runs Maku has not allowed private code there.",
+	"project_changed":             "GitHub does not list every one of them under the project yet. Start again in a moment.",
+	"project_closed":              "the project's umbrella issue is closed. Reopen it on GitHub, then start again.",
+	"project_full":                "the project has no room for more.",
+	"project_paused":              "someone paused the project. Resume it on its page, then start again.",
+	"projects_full":               "this factory follows 20 open projects at most, and has them. Close one, then start again.",
+}
+
+// startFiled has the factory start the issues begin, for the most that they may cost together. Their text must be
+// what the person approved: one that someone changed since it was filed stops the Start.
+func (s *Server) startFiled(ctx context.Context, st *planStart, begin []intake.Issue) *startRefusal {
+	const nothing = "Every issue is filed and linked, and nothing is started: "
+	umbrella := st.umbrella()
+	start := runrequest.PlanStart{Umbrella: projectwire.StartIssue{Repository: umbrella.Repository, Issue: umbrella.Number}}
+	indexes, refs := make([]int, len(begin)), make([]IssueRef, len(begin))
+	for i, is := range begin {
+		indexes[i], refs[i] = is.Index, st.ref(is.Index)
+		start.Issues = append(start.Issues, projectwire.StartIssue{Repository: refs[i].Repository, Issue: refs[i].Number})
+		start.AmountMicroUSD += config.MicroUSD(is.CeilingUSD)
+	}
+	failed := func(err error, what string) *startRefusal {
+		s.log().Warn("handoff start failed", "handoff", st.id, "repository", umbrella.Repository, "issue", umbrella.Number, "err", err)
+		return startRefused(http.StatusServiceUnavailable, startFailed, nothing+what+". Start again.")
+	}
+	switch changed, ok, err := s.IssueStarter.EditedIssue(ctx, refs); {
+	case err != nil:
+		return failed(err, "GitHub did not answer")
+	case ok:
+		name := handoffFiled{Repository: begin[slices.Index(refs, changed)].Repository, Issue: changed.Number}.ref()
+		return startRefused(http.StatusConflict, editedIssue, nothing+name+
+			" was changed on GitHub after it was filed, so it is not what you approved. Read it there, then start the project from its page.")
+	}
+	id, err := s.ProjectStarts.StartPlan(ctx, st.by.AccessToken, start)
+	var refused runrequest.ErrRefused
+	switch {
+	case errors.As(err, &refused) && notStarted[refused.Reason] != "":
+		return startRefused(refused.Status, refused.Reason, nothing+notStarted[refused.Reason])
+	case refused.Reason != "":
+		return failed(err, "the factory refused it ("+refused.Reason+")")
+	case err != nil:
+		return failed(err, "the factory did not answer")
+	}
+	st.draft.Project.ID = id
+	if err := s.HandoffStarts.RecordSlicesStarted(ctx, st.id, indexes); err != nil { // they are started: a press that asks again adds nothing
+		s.log().Warn("handoff start not noted", "handoff", st.id, "err", err)
+	}
+	return nil
+}
+
+// mayStart reports whether the person may start is, as the plan that they approved says.
+func (st *planStart) mayStart(is intake.Issue) bool {
+	return slices.ContainsFunc(st.draft.Approval.Repositories, func(r projectwire.PlanRepository) bool {
+		return r.CanStart && strings.EqualFold(r.Repository, st.plan.Home(is))
+	})
+}
+
+// ref is the issue that slice n is filed as.
+func (st *planStart) ref(n int) IssueRef {
+	return IssueRef{Repository: st.plan.Home(planIssue(st.plan, n)), Number: st.filed[n]}
+}
+
+// umbrella is the umbrella issue of the project that the plan's issues go into.
+func (st *planStart) umbrella() IssueRef {
+	return IssueRef{Repository: st.draft.Project.Repository, Number: st.draft.Project.Issue}
+}
+
+// answer is a press's answer: the issues filed so far.
+func (st *planStart) answer(link string, more bool) handoffStartResponse {
+	resp := handoffStartResponse{Repository: st.draft.Repository, Labels: []string{}, Viewer: st.login, Link: link, Project: st.draft.Project, More: more}
+	for _, is := range st.toFile {
+		if st.filed[is.Index] == 0 {
+			continue
+		}
+		ref := st.ref(is.Index)
+		resp.Issues = append(resp.Issues, handoffStartIssue{Index: is.Index, Repository: is.Repository, Issue: ref.Number,
+			URL: issueURL(ref.Repository, ref.Number), Labels: planLabels(is), Link: link})
+	}
+	if len(resp.Issues) > 0 {
+		first := resp.Issues[0]
+		resp.Issue, resp.URL, resp.Labels = first.Issue, first.URL, first.Labels
+	}
+	if more {
+		done, all := len(resp.Issues), len(st.toFile)
+		if makesProject(st.plan) { // its umbrella issue is the first to be filed
+			done, all = done+1, all+1
+		}
+		resp.Text = fmt.Sprintf("%d of %d filed", done, all)
+		if done == all {
+			resp.Text += ". Linking them."
+		}
+	}
+	return resp
+}
--- a/internal/humanapi/mcpstart.go
+++ b/internal/humanapi/mcpstart.go
@@ -5,6 +5,7 @@ package humanapi
 import (
 	"context"
 	"encoding/json"
+	"slices"
 	"strings"
 	"time"
 
@@ -36,18 +37,22 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	if w := strings.TrimSpace(a.Workflow); w != "" {
 		wf = &w
 	}
-	checked, draft, err := s.handoffCheckFor(ctx, p, a.ID, wf, nil, "")
+	checked, draft, err := s.handoffCheckFor(ctx, p, a.ID, handoffChange{Workflow: wf}, "")
 	if err != nil {
 		return nil, err
 	}
 	if !strings.EqualFold(draft.Repository, a.Repository) {
 		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository)
 	}
-	if len(draft.Filed) > 0 && len(draft.Filed) >= len(slicesToFile(draft, checked.Plan)) {
+	begun, left := startBegun(draft, checked.Plan)
+	if len(draft.Filed) > 0 && !left {
 		return s.startedResult(ctx, p, draft, filedResponse(draft), roomview.BlockIn{
 			Lines: []string{"This plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."},
 		}), nil
 	}
+	if begun { // the developer confirmed it once, and the plan cannot change: the rest needs no second form
+		return s.startConfirmed(ctx, p, a.ID, draft, handoffStartIn{})
+	}
 	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
 	ans, answered := c.form(formConfirm)
 	if !answered {
@@ -101,12 +106,31 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 			in.Outcome, in.Hash = &outcome, ""
 		}
 	}
-	resp, no := s.startHandoff(ctx, p, a.ID, in)
+	return s.startConfirmed(ctx, p, a.ID, draft, in)
+}
+
+// startBegun is how far an earlier start of a plan went. left is whether a start has something to do, and begun
+// whether it goes on with one in a project: the App filed its umbrella issue, or an issue of it.
+func startBegun(draft handoffDraft, plan intake.Plan) (begun, left bool) {
+	if draft.Approval == nil {
+		return false, len(draft.Filed) < len(slicesToFile(draft, plan))
+	}
+	left = !draft.Approval.Started
+	return left && (makesProject(plan) && draft.Project != nil ||
+		slices.ContainsFunc(draft.Filed, func(f handoffFiled) bool { return f.ToStart })), left
+}
+
+// startConfirmed starts the plan that the developer confirmed. One call may not have time for a plan in a
+// project: the answer then tells the agent to call again.
+func (s *Server) startConfirmed(ctx context.Context, p authn.Principal, id string, draft handoffDraft, in handoffStartIn) (any, error) {
+	resp, no := s.startHandoff(ctx, p, id, in)
 	switch {
 	case no != nil && no.err != nil:
 		return nil, no.err
 	case no != nil:
 		return nil, toolError(no.code + ": " + no.message)
+	case resp.More:
+		return startGoesOn(draft, resp), nil
 	}
 	return s.startedResult(ctx, p, draft, resp, roomview.BlockIn{
 		Status:  "Planning",
@@ -115,11 +139,30 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 	}), nil
 }
 
+// startGoesOn is start's answer while there is more to file, link or start.
+func startGoesOn(draft handoffDraft, resp handoffStartResponse) blockResult {
+	filed := make([]handoffFiled, len(resp.Issues))
+	for i, is := range resp.Issues {
+		filed[i] = handoffFiled{Repository: is.Repository, Issue: is.Issue}
+	}
+	said := "The project's umbrella issue is filed."
+	if len(filed) > 0 {
+		said = filedCount(filed, len(draft.Issues))
+	}
+	return blockResult{
+		state: roomview.BlockStarted,
+		block: roomview.Block(roomview.BlockIn{State: roomview.BlockStarted, Status: "Filing the plan", Title: draft.Title, Lines: []string{said}}),
+		agent: "This start is not over: call start again now, with the same id and repository. The developer is not asked again.",
+		data: map[string]any{"state": string(roomview.BlockStarted), "filed": false, "started": false, "more": true,
+			"repository": resp.Repository, "issues": resp.Issues, "project": resp.Project},
+	}
+}
+
 // filedResponse is a start's answer for a plan whose every issue is filed already.
 func filedResponse(draft handoffDraft) handoffStartResponse {
 	resp := handoffStartResponse{Repository: draft.Repository, Issue: draft.Filed[0].Issue, URL: draft.Filed[0].URL, Project: draft.Project}
 	for _, f := range draft.Filed {
-		resp.Issues = append(resp.Issues, handoffStartIssue{Index: f.Index, Issue: f.Issue, URL: f.URL, Labels: []string{}})
+		resp.Issues = append(resp.Issues, handoffStartIssue{Index: f.Index, Repository: f.Repository, Issue: f.Issue, URL: f.URL, Labels: []string{}})
 	}
 	return resp
 }
````

- [ ] **Step 6: Connect GitHub and the factory**

````diff
--- a/internal/app/access.go
+++ b/internal/app/access.go
@@ -6,14 +6,18 @@ import (
 	"context"
 	"errors"
 	"fmt"
+	"path/filepath"
+	"slices"
 	"strings"
 	"sync"
 	"time"
 
+	"golang.org/x/sync/errgroup"
 	"golang.org/x/sync/singleflight"
 
 	"github.com/Smana/maku/internal/advice"
 	"github.com/Smana/maku/internal/config"
+	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/ghidentity"
 	"github.com/Smana/maku/internal/github"
 	"github.com/Smana/maku/internal/httpx"
@@ -21,6 +25,7 @@ import (
 	"github.com/Smana/maku/internal/intake"
 	"github.com/Smana/maku/internal/repoaccess"
 	"github.com/Smana/maku/internal/store"
+	"github.com/Smana/maku/internal/version"
 )
 
 // gitHubUsers is what D7 asks the factory App; *github.App has it.
@@ -130,6 +135,77 @@ func (g githubIssueStarter) FindIssue(ctx context.Context, repository, title str
 	return humanapi.StartIssueResult{Number: iss.Number, URL: iss.HTMLURL, CreatedAt: iss.CreatedAt}, found, err
 }
 
+// LinkIssues links through one token over the repositories of umbrella and issues, minted for this call.
+func (g githubIssueStarter) LinkIssues(ctx context.Context, umbrella humanapi.IssueRef, issues []humanapi.IssueLinks) error {
+	repositories, children := []string{umbrella.Repository}, make([]forge.IssueRef, len(issues))
+	for i, is := range issues {
+		children[i] = forge.IssueRef(is.IssueRef)
+		if !slices.ContainsFunc(repositories, func(r string) bool { return strings.EqualFold(r, is.Repository) }) {
+			repositories = append(repositories, is.Repository)
+		}
+	}
+	links, err := forge.ConnectLinks(ctx, g.options(), repositories)
+	if err != nil {
+		return err
+	}
+	if err := links.SubIssues(ctx, forge.IssueRef(umbrella), children); err != nil {
+		return err
+	}
+	for i, is := range issues {
+		blockers := make([]forge.IssueRef, len(is.BlockedBy))
+		for j, b := range is.BlockedBy {
+			blockers[j] = forge.IssueRef(b)
+		}
+		if err := links.BlockedBy(ctx, children[i], blockers); err != nil {
+			return err
+		}
+	}
+	return nil
+}
+
+// options is how the forge connects as the broker's App.
+func (g githubIssueStarter) options() forge.Options {
+	return forge.Options{AppIDFile: filepath.Join(g.app.Dir, "app_id"), PrivateKeyFile: filepath.Join(g.app.Dir, "private_key"),
+		APIURL: g.app.API, UserAgent: "maku-broker/" + version.Version, HTTP: g.app.HC, Now: g.app.Now}
+}
+
+// editedReads is how many issues EditedIssue reads at a time.
+const editedReads = 5
+
+// EditedIssue reads each issue through a token of its own repository that only reads issues.
+func (g githubIssueStarter) EditedIssue(ctx context.Context, issues []humanapi.IssueRef) (humanapi.IssueRef, bool, error) {
+	forges := map[string]*forge.GitHub{}
+	for _, is := range issues {
+		if forges[is.Repository] != nil {
+			continue
+		}
+		o := g.options()
+		o.Repository, o.Permissions = is.Repository, map[string]string{"issues": "read", "metadata": "read"}
+		f, err := forge.Connect(ctx, o)
+		if err != nil {
+			return humanapi.IssueRef{}, false, err
+		}
+		forges[is.Repository] = f
+	}
+	edited := make([]bool, len(issues))
+	group, ctx := errgroup.WithContext(ctx)
+	group.SetLimit(editedReads)
+	for i, is := range issues {
+		group.Go(func() error {
+			got, err := forges[is.Repository].Issue(ctx, is.Number)
+			edited[i] = len(got.EditedSince(got.CreatedAt)) > 0
+			return err
+		})
+	}
+	if err := group.Wait(); err != nil {
+		return humanapi.IssueRef{}, false, err
+	}
+	if i := slices.Index(edited, true); i >= 0 {
+		return issues[i], true, nil
+	}
+	return humanapi.IssueRef{}, false, nil
+}
+
 // accessTTL is the window a GitHub answer is trusted: human.access's TTL, which config.Load defaults
 // to MaxAccessTTL. The planner's visibility cache reads through the same window, so a repository gone
 // private and a permission revoked lapse together.
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -456,7 +456,7 @@ func serveBroker(ctx context.Context, log *slog.Logger, getenv func(string) stri
 		// The factory links a filed issue under its project's umbrella and keeps what people decide about the
 		// project, asked with the caller's own token. The URL is the config's, never a request's.
 		factory := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
-		humans.ProjectLinks, humans.ProjectActs = factory, factory
+		humans.ProjectLinks, humans.ProjectActs, humans.ProjectStarts = factory, factory, factory
 	}
 	if humans.IssueStarter != nil { // broker-confirmed handoff: the factory reads the record of a web start
 		api.HandoffStarts, api.LinkReader = st, fconfig.PrincipalFactory
````

- [ ] **Step 7: Say it in the reference**

````diff
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -1379,9 +1379,10 @@ result carries `link`:
 | `linked` | the issue is a sub-issue of the umbrella issue |
 | `project_link_failed` | the issue is filed, and is not linked: GitHub or the factory refused, or the issue already has a parent. Add it under the umbrella issue by hand |
 
-`link` is absent when the handoff names no project. It is on
-`POST /api/handoffs/{id}/start`'s answer (beside `project`, and on each entry of `issues` for a
-whole plan) and on `maku mcp`'s `start` result in the same places.
+`link` is absent when the handoff has no project. It is on
+`POST /api/handoffs/{id}/start`'s answer (beside `project`, and on each entry of `issues`) and on
+`maku mcp`'s `start` result in the same places. Only an issue that the developer's own `gh` filed can be
+`project_link_failed`: the broker [links before it starts](#several-repositories).
 
 `POST /api/handoffs/{id}/links` links issues that the developer's own `gh` filed. Its body is
 `{"issues": [n, ...]}`, 1 to 5 distinct issue numbers of the handoff's repository; the project and
@@ -1406,19 +1407,63 @@ such as `no_write: issue 3: you cannot write to acme/web`.
 The plan keeps `issues[].repository`, absent on an issue of its own repository, and `newProject: {title,
 body}`. Each issue takes its class, its roles and its ceiling from its own repository's catalogue.
 
+A start of a plan in a project, new or not, works in this order: the new project's umbrella issue, the
+issues, their links, and last the [project's Start](#post-v1projects), which the factory records with who
+pressed it, the issues and what they may cost together as their amount. It covers the repositories where
+the caller may start tasks. The issues of another repository are filed and linked, and wait until someone
+who may starts them from the project's page. The links are GitHub's own: each
+issue becomes a sub-issue of the umbrella issue, and is marked as blocked by the issues it depends on. Its
+text carries no marker of that order, so you can change the order on GitHub. Each start looks at what
+exists and adds the rest. An issue that the developer's own `gh` filed is linked, and not started.
+
+One request files for about 3 seconds, or 15 on `/mcp`. When more is left, the answer carries `more: true`,
+`text` (`2 of 4 filed`) and the issues filed so far: send the same request again. `start` on `/mcp` tells the
+agent to, and asks the developer nothing a second time.
+
+| Reason | HTTP on `/api/handoffs` | One line |
+|---|---|---|
+| `edited_issue` | `409` | someone changed an issue on GitHub after it was filed, and before it was started. Nothing is started: read it, then start the project from its page |
+| `plan_changed` | `409` | the amount or the plan is no longer the one that was approved: check it again |
+| `project_changed`, `project_closed`, `project_full`, `project_paused`, `projects_full`, `may_not_start`, `private_code_unacknowledged`, `meter_unpriced` | the [factory's](#post-v1projects) | every issue is filed, and the factory started none. The message says what to do |
+
+#### A plan before it runs {#plan-approval}
+
+`POST /api/handoffs/{id}/check` of a plan in a project carries `approval`, which is the project's page before it
+runs. The broker writes the steps, the amounts and the words, so the web page, `maku start` and the coding
+agent say the same.
+
+| Field | Meaning |
+|---|---|
+| `project` | `{id?, title, body?, repository, url?, issue?}`: `id` once the project exists, `body` when the plan makes it |
+| `steps` | `[{number, releases?, issues}]`. An issue is `{index, repository, title, workflow, microUSD, outcome?, waits?, filed?}`; its text is in the check's own `issues`, by `index` |
+| `repositories` | `[{repository, canStart, canStartWhy?, starters?, workflows?}]`: where the caller may start tasks, who may when they may not, and the workflows they may give an issue, each with its amount |
+| `issues`, `microUSD` | What Start starts, and the most that may cost |
+| `does`, `label` | What Start does, a sentence each, and the button's words. Without `label` there is nothing to press |
+| `started` | Nothing of it is left for the caller to start |
+
+- **One issue.** `{"issue": 3, "workflow": "careful"}` or `{"issue": 3, "outcome": "plan-first"}` changes that issue and
+  answers the whole plan again, with its new amount. `"workflow": ""` is its repository's default. Without `issue`, every
+  issue changes. Nothing changes once an issue is filed.
+- **`?projects=1`** says that the caller understands such a plan. Without it the answer is `409 update_maku`: an older
+  `maku` would file every issue in one repository.
+- **Prices.** A factory without `meter.prices` counts no amount: a plan that makes a project or covers several
+  repositories is refused there with `503 meter_unpriced`.
+- A plan into a paused project is `409 project_paused`.
+
 ### A plan is filed once {#filed-once}
 
 The broker keeps which issues of a handoff are filed, for as long as the handoff itself.
-`POST /api/handoffs/{id}/check` lists them as `filed: [{index, issue, url}]`, and
+`POST /api/handoffs/{id}/check` lists them as `filed: [{index, repository, issue, url, toStart}]`
+(`repository` when it is not the plan's own; `toStart` when its start is still to come), and
 `POST /api/handoffs/{id}/start` files only the others, whoever filed the first ones. Pressed again on a
 plan that is filed, it files nothing and answers with the same issues. A handoff with a filed issue no
 longer changes: an answer, another workflow or another outcome is refused.
 
 | Reason | HTTP on `/api/handoffs` | One line |
 |---|---|---|
-| `start_failed` | `503` | GitHub did not take an issue. The message names the issues that are filed; start again to file the rest |
+| `start_failed` | `503` | GitHub did not take an issue or a link, or the factory did not answer. The message says what is done; start again for the rest |
 | `start_running` | `409` | another start is filing this plan now |
-| `start_unrecorded` | `503` | an issue is filed and the factory does not know its start. The message says what to do |
+| `start_unrecorded` | `503` | an issue is filed, and Maku could not record it or its start. The message says what to do |
 | `plan_filed` | `409` | the plan has a filed issue: send a new one to change it |
 
 `POST /api/handoffs/{id}/filed` with `{"slice": n, "issue": n}` records the issue that the developer's own
--- a/website/content/docs/reference/room-log.md
+++ b/website/content/docs/reference/room-log.md
@@ -245,6 +245,7 @@ and applies only if `UPDATE rooms … WHERE driver_epoch = $epoch` matches.
 | `20261229120000_advice_dm.sql` | Adds `advice_prefs.dm_at` to rate-limit recommendation Slack DMs to at most once a day per person |
 | `20261231120000_handoff_slices.sql` | Adds `handoff_slices`: which issues of a stored handoff are filed, so a plan is filed once however often it is started. A row goes with its handoff |
 | `20270101100000_handoff_starts_step_up_shown.sql` | Adds `handoff_starts.step_up_shown`: whether the start showed what a task may cost once it has stepped up |
+| `20270101120000_handoff_project.sql` | Adds `handoff_slices.to_start`: an issue of a plan in a project is filed, and not started yet |
 
 **`atlas.sum` must match the directory.** It is a checksum of every migration file and of their
 order. Atlas refuses to apply a directory whose files do not match it, which catches a migration
````

- [ ] **Step 8: See them pass**

```bash
go test ./internal/store ./internal/store/migrations ./internal/app ./internal/humanapi -run 'HandoffSlice|EmbeddedMigration|TheIssueStarter|Handoff|AStart|Plan|Amount|Approv|Check' -count=1
```

- [ ] **Step 9: Commit**

```bash
git add internal website/content/docs
git commit -m "feat(handoff): file a plan in its project, link it and start it with one press"
```

## Task 6: The coding agent and the terminal say the same

```text
Ship the importer · a new project in acme/app

Step 1
- importer: read a file · app · standard · $5.10

Step 2
- docs: a guide to import · docs · careful · $13.60

Maku files an umbrella issue and 2 issues in 2 repositories, links them in this order, and starts each one when its turn comes.

Start 2 issues, up to $18.70 · Read each issue, or change its workflow (https://maku.example/plans/…)
```

The coding agent's form asks for one yes, and no workflow: a choice there would change the amount that the form shows. The plan's hash goes out with the form and comes back with the answer, so a yes starts the plan that the form showed, or nothing.

`maku start` leaves the filing to Maku, because the developer's `gh` and today's commands know one repository at a time.

**Files:**
- Create: `internal/roomview/projectplan.go`, `internal/humanapi/mcpplan.go`, `internal/app/maku_start_project.go`
- Modify: `internal/roomview/inert.go`, `internal/humanapi/handoffproject.go`, `internal/humanapi/mcpstart.go`, `internal/maku/client.go`, `internal/app/maku.go`, `website/content/docs/reference/cli.md`, `website/content/docs/use/interfaces/coding-agents.md`, `website/content/docs/use/repositories/projects.md`
- Test: `internal/roomview/projectplan_test.go` (new) with two goldens, `internal/humanapi/mcpplan_test.go` (new), `internal/app/maku_start_project_test.go` (new), `internal/humanapi/handoffacross_test.go`, `internal/humanapi/handoffprojectstart_test.go`

**Interfaces:**
- Consumes: `projectwire.Plan`; `approval`, `more` and `text` of Task 5
- Produces:
  - `roomview.ProjectPlan(w io.Writer, p projectwire.Plan, page string, o Options) error`
  - `roomview.ProjectStarted(w io.Writer, p projectwire.Plan, page string, o Options) error`
  - `maku.HandoffCheckResponse.Approval`, `maku.HandoffStartResponse.More` and `.Text`; `(Client).HandoffCheck` sends `?projects=1`

- [ ] **Step 1: Write the failing tests**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_start_project_test.go
@@ -0,0 +1,137 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"context"
+	"encoding/json"
+	"fmt"
+	"io"
+	"net/http"
+	"net/http/httptest"
+	"path/filepath"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	"golang.org/x/oauth2"
+
+	"github.com/Smana/maku/internal/maku"
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+const importerPlan = "mfrggzdfmztwq2lknnwg23tpoa"
+
+// importer is a plan over two repositories, as the broker answers a check of it.
+func importer() *projectwire.Plan {
+	return &projectwire.Plan{
+		Project: projectwire.PlanProject{Title: "Ship the importer", Repository: "acme/app"},
+		Steps: []projectwire.PlanStep{
+			{Number: 1, Issues: []projectwire.PlanIssue{{Index: 1, Repository: "acme/app", Title: "importer: read a file", Workflow: "standard", MicroUSD: 5_100_000}}},
+			{Number: 2, Issues: []projectwire.PlanIssue{{Index: 2, Repository: "acme/docs", Title: "docs: a guide to import", Workflow: "careful", MicroUSD: 13_600_000}}},
+		},
+		Repositories: []projectwire.PlanRepository{{Repository: "acme/app", CanStart: true}, {Repository: "acme/docs", CanStart: true}},
+		Issues:       2, MicroUSD: 18_700_000, Label: "Start 2 issues, up to $18.70",
+		Does: []string{"Maku files an umbrella issue and 2 issues in 2 repositories, links them in this order, and starts each one when its turn comes."},
+	}
+}
+
+// startImporter runs maku start on importerPlan. plan is what the broker's check says of it, and presses what its start
+// answers, one after the other. yes is the developer's answer.
+func startImporter(t *testing.T, plan *projectwire.Plan, yes bool, presses ...string) (out string, asked []string, started int, err error) {
+	t.Helper()
+	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		w.Header().Set("Content-Type", "application/json")
+		body, _ := io.ReadAll(r.Body)
+		switch r.URL.RequestURI() {
+		case "/api/handoffs/" + importerPlan + "/check?projects=1":
+			_ = json.NewEncoder(w).Encode(map[string]any{"id": importerPlan, "hash": "h1", "canStart": plan.Label != "", "repository": "acme/app", "approval": plan})
+		case "/api/handoffs/" + importerPlan + "/start":
+			if string(body) != `{"hash":"h1"}` || started >= len(presses) {
+				t.Errorf("press %d sends %s", started+1, body)
+			}
+			if strings.HasPrefix(presses[started], `{"error"`) {
+				w.WriteHeader(http.StatusServiceUnavailable)
+			}
+			_, _ = io.WriteString(w, presses[started])
+			started++
+		default:
+			t.Errorf("asked for %s", r.URL)
+			http.NotFound(w, r)
+		}
+	}))
+	t.Cleanup(srv.Close)
+	said := &strings.Builder{}
+	r := Maku{Dir: t.TempDir(), HC: srv.Client(), Out: said, Err: io.Discard,
+		Ask: func(q string) (bool, error) { asked = append(asked, q); return yes, nil },
+		FileIssue: func(context.Context, string, string, string) (string, error) {
+			t.Error("the developer's gh filed an issue")
+			return "", nil
+		}}
+	if err := r.Run(t.Context(), []string{"configure", "--url", srv.URL, "--issuer", srv.URL, "--client-id", "cli", "--project-id", "1"}); err != nil {
+		t.Fatal(err)
+	}
+	if err := maku.SaveToken(filepath.Join(r.Dir, "token.json"), &oauth2.Token{AccessToken: "tok-test", TokenType: "Bearer", Expiry: time.Now().Add(time.Hour)}); err != nil {
+		t.Fatal(err)
+	}
+	said.Reset()
+	err = r.Run(t.Context(), []string{"start", "--plan", importerPlan})
+	return strings.ReplaceAll(said.String(), srv.URL, "https://maku.test"), asked, started, err
+}
+
+const importerDone = `{"repository":"acme/app","link":"linked","project":{"id":"n3w2pr7j","title":"Ship the importer","repository":"acme/app","issue":101}}`
+
+// The terminal shows what the page shows, asks once, and leaves the filing to Maku: gh knows one repository.
+func TestMakuStartsAPlanOverSeveralRepositories(t *testing.T) {
+	out, asked, started, err := startImporter(t, importer(), true,
+		`{"more":true,"text":"2 of 3 filed"}`, `{"more":true,"text":"3 of 3 filed. Linking them."}`, importerDone)
+	want := `Ship the importer · a new project in acme/app
+
+Step 1
+- importer: read a file · app · standard · $5.10
+
+Step 2
+- docs: a guide to import · docs · careful · $13.60
+
+Maku files an umbrella issue and 2 issues in 2 repositories, links them in this order, and starts each one when its turn comes.
+
+Start 2 issues, up to $18.70 · Read each issue, or change its workflow (https://maku.test/plans/` + importerPlan + `)
+2 of 3 filed
+3 of 3 filed. Linking them.
+Started: Ship the importer
+2 issues, up to $18.70. Each one starts when its turn comes: follow the project (https://maku.test/projects/n3w2pr7j).
+`
+	if err != nil || out != want || started != 3 || !slices.Equal(asked, []string{"Start 2 issues, up to $18.70? [y/N] "}) {
+		t.Fatalf("asked %q, started %d times, %v\n%s\nwant\n%s", asked, started, err, out, want)
+	}
+}
+
+func TestMakuStartsNothingThatTheDeveloperDidNotSayYesTo(t *testing.T) {
+	out, _, started, err := startImporter(t, importer(), false)
+	if err != nil || started != 0 || !strings.HasSuffix(out, "\nNothing filed.\n") {
+		t.Errorf("after a no: started %d times, %v\n%s", started, err, out)
+	}
+
+	theirs := importer()
+	theirs.Label, theirs.Does = "", []string{"You can't start tasks in app: ask @sam.", "You can't start tasks in docs: ask @sam."}
+	out, asked, started, err := startImporter(t, theirs, true)
+	if err == nil || err.Error() != "start: you may start none of these tasks, so nothing was filed" || started != 0 || len(asked) != 0 || !strings.Contains(out, "ask @sam.") {
+		t.Errorf("a plan that is someone else's to start: asked %q, started %d times, %v\n%s", asked, started, err, out)
+	}
+
+	done := importer()
+	done.Started, done.Label, done.Does, done.Project.ID = true, "", nil, "n3w2pr7j"
+	out, asked, started, err = startImporter(t, done, true)
+	if err != nil || started != 0 || len(asked) != 0 || !strings.HasSuffix(out, "\nThis plan is filed and started already: https://maku.test/projects/n3w2pr7j\n") {
+		t.Errorf("a plan that is started: asked %q, started %d times, %v\n%s", asked, started, err, out)
+	}
+}
+
+func TestMakuSaysHowToGoOnAfterAFailure(t *testing.T) {
+	said := "1 of 2 issues are filed: #102. GitHub did not take the next one. Start again to file the rest."
+	_, _, started, err := startImporter(t, importer(), true, `{"more":true,"text":"2 of 3 filed"}`, fmt.Sprintf(`{"error":"start_failed","message":%q}`, said))
+	if want := "start: " + said + " (run maku start --plan " + importerPlan + " to go on)"; err == nil || err.Error() != want || started != 2 {
+		t.Fatalf("started %d times, %v, want %q", started, err, want)
+	}
+}
--- a/internal/humanapi/handoffacross_test.go
+++ b/internal/humanapi/handoffacross_test.go
@@ -90,8 +90,7 @@ func TestAHandoffTakesIssuesOfSeveralRepositories(t *testing.T) {
 	if out.Budget != 23.8 {
 		t.Fatalf("budget = %v, want what each issue may cost with its repository's own workflow", out.Budget)
 	}
-	for _, want := range []string{"New project `Ship the importer`, an umbrella issue in acme/app", "One importer, its page and its guide.",
-		"2. `pages: a page to import` · in acme/web · waits for #1"} {
+	for _, want := range []string{"**Ship the importer** · a new project in Acme/app", "- pages: a page to import · web · standard · $5.10"} {
 		if !strings.Contains(got.text, want) {
 			t.Errorf("the plan does not say %q:\n%s", want, got.text)
 		}
--- a/internal/humanapi/handoffprojectstart_test.go
+++ b/internal/humanapi/handoffprojectstart_test.go
@@ -127,6 +127,7 @@ type projectRig struct {
 	github *projectGitHub
 	starts *fakeHandoffStarts
 	now    time.Time // the broker's clock
+	state  any       // what the last form asked the agent to send back
 }
 
 func newProjectRig(t *testing.T, plan map[string]any, opts ...option) *projectRig {
@@ -153,15 +154,18 @@ func (r *projectRig) post(t *testing.T, route, body string, status int, out any)
 	}
 }
 
-// agent calls the start tool as dev's coding agent, which shows forms. confirmed is dev's answer to one.
+// agent calls the start tool as dev's coding agent, which shows forms. confirmed is dev's answer to the last one.
 func (r *projectRig) agent(t *testing.T, confirmed bool) (res, data map[string]any, text string) {
 	t.Helper()
 	params := map[string]any{"name": "start", "arguments": map[string]any{"id": r.id, "repository": "acme/app"}}
 	if confirmed {
 		params["inputResponses"] = map[string]any{formConfirm: map[string]any{"action": "accept", "content": map[string]any{"start": true}}}
+		params["requestState"] = r.state
 	}
 	_, out := rpc28(t, r.env, viaMCP("dev", "X-Test-Token", "tok-dev"), "tools/call", params, formCaps)
-	return result28(out)
+	res, data, text = result28(out)
+	r.state = res["requestState"]
+	return res, data, text
 }
 
 // outcomePlan is acrossPlan with a plan first for its first issue: a label that the issue is filed with.
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/mcpplan_test.go
@@ -0,0 +1,114 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"encoding/json"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/catalogue"
+)
+
+// importerSteps is acrossPlan as a coding agent shows it, after its first line and before its last.
+const importerSteps = `
+**Step 1**
+- importer: read a file · app · standard · $5.10
+
+**Step 2**
+- pages: a page to import · web · standard · $5.10
+
+**Step 3**
+- docs: a guide to import · docs · careful · $13.60
+
+Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes.
+
+`
+
+func TestAnAgentHearsAPlanByStep(t *testing.T) {
+	for _, tc := range []struct {
+		name string
+		into string // the project, or none for a new one
+		opts []option
+		want func(page string) string
+		next string // what the agent does
+	}{
+		{"a new project", "", nil, func(page string) string {
+			return "**Plan ready**\nNext: confirm the plan to start it.\n\n**Ship the importer** · a new project in Acme/app\n" + importerSteps +
+				"**Start 3 issues, up to $23.80** · [Read each issue, or change its workflow](" + page + ")"
+		}, "Call start with the id %s now."},
+		{"a project that exists", projectSSO, nil, func(page string) string {
+			return "**Plan ready**\nNext: confirm the plan to start it.\n\n**Project 412** · [Acme/app#412](https://github.com/Acme/app/issues/412)\n" +
+				strings.Replace(importerSteps, "an umbrella issue and 3 issues in 3 repositories, links them in this order", "3 issues in 3 repositories under this project, links them in this order, adds $23.80 to the project's amount", 1) +
+				"**Start 3 issues, up to $23.80** · [Read each issue, or change its workflow](" + page + ")"
+		}, "Call start with the id %s now."},
+		{"nothing of it is the developer's to start", "", []option{acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} })}, func(page string) string {
+			return "**Plan ready**\nNext: ask someone who may start its tasks.\n\n**Ship the importer** · a new project in Acme/app\n" +
+				strings.Replace(importerSteps, "Maku files an umbrella issue and 3 issues in 3 repositories, links them in this order, and starts each one when its turn comes.",
+					"You can't start tasks in app: ask @sam.\nYou can't start tasks in web: ask @sam.\nYou can't start tasks in docs: ask @sam.", 1) +
+				"[Read each issue](" + page + ")"
+		}, "Show this block and stop: the developer may start none of these tasks."},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			e, _ := acrossEnv(t, tc.opts...)
+			args := acrossPlan()
+			if tc.into != "" {
+				delete(args, "newProject")
+				args["project"] = tc.into
+			}
+			got := call(t, e, asUser("dev"), "handoff", args)
+			var out handoffResult
+			if got.isError || json.Unmarshal(got.structured, &out) != nil || !out.Ready || out.Budget != 23.8 {
+				t.Fatalf("handoff: %+v", got)
+			}
+			if want := tc.want(e.srv.PublicURL + "/plans/" + out.ID); strings.TrimSpace(got.text) != want || got.agent != strings.Replace(tc.next, "%s", out.ID, 1) {
+				t.Errorf("the developer reads\n%s\nwant\n%s\nand the agent %q", got.text, want, got.agent)
+			}
+			if (out.Project != nil) != (tc.into != "") {
+				t.Errorf("project = %+v", out.Project)
+			}
+		})
+	}
+}
+
+// The form shows the plan that it starts, and its answer starts that one: after a price that changed, nothing.
+func TestAnAgentStartsThePlanThatItsFormShowed(t *testing.T) {
+	r := newProjectRig(t, acrossPlan())
+	res, _, _ := r.agent(t, false)
+	raw, _ := json.Marshal(res["inputRequests"])
+	form := string(raw)
+	for _, want := range []string{`**Step 3**\n- docs: a guide to import · docs · careful · $13.60`, `"start":{"default":false,"title":"Start 3 issues, up to $23.80","type":"boolean"}`, "/plans/" + r.id} {
+		if !strings.Contains(form, want) {
+			t.Errorf("the form lacks %s:\n%s", want, form)
+		}
+	}
+	for _, not := range []string{"plan_first", `"workflow"`} {
+		if strings.Contains(form, not) {
+			t.Errorf("the form asks for %s, which would change the amount unseen", not)
+		}
+	}
+	acmeWith(func(c *catalogue.Catalogue) {
+		c.Profiles["careful"] = catalogue.Profile{Offered: true, CeilingUSD: 20}
+	})(r.srv, nil, nil)
+	if _, data, text := r.agent(t, true); data["code"] != "plan_changed" || len(r.github.took) != 0 {
+		t.Fatalf("an answer about the old amount = %v\n%s\nGitHub took %q", data, text, r.github.took)
+	}
+	r.agent(t, false)
+	_, data, text := r.agent(t, true)
+	page := r.srv.PublicURL + "/projects/" + projectNew
+	if want := "**Started: Ship the importer**\n3 issues, up to $30.20. Each one starts when its turn comes: [follow the project](" + page + ")."; data["started"] != true || text != want {
+		t.Fatalf("once confirmed = %v\n%q\nwant\n%q", data, text, want)
+	}
+	if _, _, text = r.agent(t, false); !strings.Contains(text, "This plan is filed already: #102, web#1 and docs#1. Nothing was filed again.") || !strings.Contains(text, page[:len(page)-len(projectNew)]) {
+		t.Fatalf("on a started plan: %s", text)
+	}
+}
+
+// Nothing of the plan is the developer's to start: no form asks them to, and nothing is filed.
+func TestAnAgentOffersNoStartThatIsNotTheDevelopers(t *testing.T) {
+	r := newProjectRig(t, acrossPlan(), acmeWith(func(c *catalogue.Catalogue) { c.Maintainer, c.Starters = false, []string{"sam"} }))
+	res, data, text := r.agent(t, false)
+	if res["resultType"] == "input_required" || data["code"] != "not_maintainer" || len(r.github.took) != 0 {
+		t.Fatalf("start = %v\n%s\nGitHub took %q", res, text, r.github.took)
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/roomview/projectplan_test.go
@@ -0,0 +1,91 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package roomview
+
+import (
+	"bytes"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+const planPage = rooms + "/plans/mfrggzdfmztwq2lknnwg23tpoa"
+
+func projectPlan() projectwire.Plan {
+	issue := func(index int, repository, title, workflow string, microUSD int64) projectwire.PlanIssue {
+		return projectwire.PlanIssue{Index: index, Repository: repository, Title: title, Workflow: workflow, MicroUSD: microUSD}
+	}
+	first := issue(2, "acme/platform", "login: a button for each provider", "standard", 5_100_000)
+	first.Outcome = "plan-first"
+	return projectwire.Plan{
+		Project: projectwire.PlanProject{Title: "SSO for tenants", Body: "Each tenant signs in with its own provider.", Repository: "acme/platform"},
+		Steps: []projectwire.PlanStep{
+			{Number: 1, Issues: []projectwire.PlanIssue{issue(1, "acme/platform", "OAuth callback", "careful", 13_600_000), first}},
+			{Number: 2,
+				Releases: []projectwire.Release{{Repository: "acme/platform", Title: "You release platform", Text: "once its 2 issues are merged. Maku sees the new version by itself."}},
+				Issues:   []projectwire.PlanIssue{issue(3, "octo/lib", "client: read the tenant's provider", "quick", 5_100_000)}},
+		},
+		Repositories: []projectwire.PlanRepository{{Repository: "acme/platform", CanStart: true}, {Repository: "octo/lib"}},
+		Issues:       2, MicroUSD: 18_700_000,
+		Does: []string{"Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.",
+			"You can't start tasks in octo/lib: its issue waits until @sam starts it from the project's page."},
+		Label: "Start 2 issues, up to $18.70",
+	}
+}
+
+func planText(t *testing.T, p projectwire.Plan, o Options) string {
+	t.Helper()
+	var b bytes.Buffer
+	if err := ProjectPlan(&b, p, planPage, o); err != nil {
+		t.Fatal(err)
+	}
+	return b.String()
+}
+
+func TestProjectPlanGolden(t *testing.T) {
+	md := planText(t, projectPlan(), Options{Format: Markdown, Now: now, Rooms: rooms})
+	golden(t, "project-plan.md", md)
+	golden(t, "project-plan.txt", planText(t, projectPlan(), textOpts(now)))
+	assertInert(t, md, rooms, nil)
+}
+
+// What is filed already has its number and its link, and a plan with nothing to press names no amount.
+func TestProjectPlanOnceFiled(t *testing.T) {
+	p := projectPlan()
+	p.Project.Issue, p.Project.URL = 1230, "https://github.com/acme/platform/issues/1230"
+	p.Steps[0].Issues[0].Filed = &projectwire.PlanFiled{Issue: 1231, URL: "https://github.com/acme/platform/issues/1231"}
+	p.Steps[1].Issues[0].Filed = &projectwire.PlanFiled{Issue: 7, URL: "https://github.com/octo/lib/issues/7"}
+	p.Label = ""
+	got := planText(t, p, Options{Format: Markdown, Now: now, Rooms: rooms})
+	for _, want := range []string{
+		"**SSO for tenants** · a new project, [acme/platform#1230](https://github.com/acme/platform/issues/1230)\n",
+		"- [platform#1231](https://github.com/acme/platform/issues/1231) OAuth callback · careful · $13.60\n",
+		"- [octo/lib#7](https://github.com/octo/lib/issues/7) client: read the tenant's provider · quick · $5.10\n",
+		"\n[Read each issue](" + planPage + ")\n",
+	} {
+		if !strings.Contains(got, want) {
+			t.Errorf("the plan lacks %q:\n%s", want, got)
+		}
+	}
+	p.Project.ID = "k3f7a2qz"
+	if got, want := planText(t, p, textOpts(now)), "SSO for tenants · acme/platform#1230 (https://github.com/acme/platform/issues/1230)\n"; !strings.HasPrefix(got, want) {
+		t.Errorf("a project that exists begins with\n%s\nwant %q", got, want)
+	}
+}
+
+// A title is a coding agent's text: it makes no link, no heading and no step of its own.
+func TestProjectPlanKeepsATitleInert(t *testing.T) {
+	p := projectPlan()
+	hostile := "a\n\n**Step 9** [x](https://evil.example) \x1b[2J<b>"
+	p.Project.Title, p.Steps[0].Issues[0].Title = hostile, hostile
+	md := planText(t, p, Options{Format: Markdown, Now: now, Rooms: rooms})
+	assertInert(t, md, rooms, nil)
+	text := planText(t, p, textOpts(now))
+	if strings.ContainsRune(text, '\x1b') {
+		t.Fatalf("the text view carries an escape sequence: %q", text)
+	}
+	if a, b := strings.Count(md, "\n"), strings.Count(planText(t, projectPlan(), Options{Format: Markdown, Now: now, Rooms: rooms}), "\n"); a != b {
+		t.Fatalf("a hostile title changed the number of lines: %d, want %d\n%s", a, b, md)
+	}
+}
new file mode 100644
--- /dev/null
+++ b/internal/roomview/testdata/project-plan.md
@@ -0,0 +1,15 @@
+**SSO for tenants** · a new project in acme/platform
+
+**Step 1**
+- OAuth callback · platform · careful · $13.60
+- login: a button for each provider · platform · standard, plan first · $5.10
+
+**You release platform** once its 2 issues are merged\. Maku sees the new version by itself\.
+
+**Step 2**
+- client: read the tenant's provider · octo/lib · quick · $5.10
+
+Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.
+You can't start tasks in octo/lib: its issue waits until @sam starts it from the project's page.
+
+**Start 2 issues, up to $18.70** · [Read each issue, or change its workflow](https://rooms.example/plans/mfrggzdfmztwq2lknnwg23tpoa)
new file mode 100644
--- /dev/null
+++ b/internal/roomview/testdata/project-plan.txt
@@ -0,0 +1,15 @@
+SSO for tenants · a new project in acme/platform
+
+Step 1
+- OAuth callback · platform · careful · $13.60
+- login: a button for each provider · platform · standard, plan first · $5.10
+
+You release platform once its 2 issues are merged. Maku sees the new version by itself.
+
+Step 2
+- client: read the tenant's provider · octo/lib · quick · $5.10
+
+Maku files an umbrella issue and 3 issues in 2 repositories, links them in this order, and starts each one when its turn comes.
+You can't start tasks in octo/lib: its issue waits until @sam starts it from the project's page.
+
+Start 2 issues, up to $18.70 · Read each issue, or change its workflow (https://rooms.example/plans/mfrggzdfmztwq2lknnwg23tpoa)
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/roomview ./internal/humanapi ./internal/app -run 'ProjectPlan|TestAnAgent|SeveralRepositories|TestMakuStarts|TestMakuSays' -count=1
```

Expected: `internal/roomview` does not build, with `undefined: ProjectPlan`. The coding agent still reads "Plan ready: importer: read a file" and each issue's whole text. `maku start` asks for `/check` without `?projects=1`.

- [ ] **Step 3: Write the plan in Markdown and for a terminal**

Titles go through the functions that make text inert, as in every other view.

````diff
--- a/internal/roomview/inert.go
+++ b/internal/roomview/inert.go
@@ -143,8 +143,8 @@ func quote(s string) string {
 	return `"` + s + `"`
 }
 
-// pagePath is what follows the rooms base in a link: a room, then an optional fragment, or a project.
-var pagePath = regexp.MustCompile(`^/(r/[a-z0-9]{1,32}(#[A-Za-z0-9_-]{1,64})?|projects/[a-z2-7]{8})$`)
+// pagePath is what follows the rooms base in a link: a room, then an optional fragment, a project, or a plan.
+var pagePath = regexp.MustCompile(`^/(r/[a-z0-9]{1,32}(#[A-Za-z0-9_-]{1,64})?|projects/[a-z2-7]{8}|plans/[a-z2-7]{26})$`)
 
 // allowed reports whether url is one the broker builds: a room's or a project's page on the rooms
 // base, or an issue or pull request on GitHub.
new file mode 100644
--- /dev/null
+++ b/internal/roomview/projectplan.go
@@ -0,0 +1,84 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package roomview
+
+import (
+	"io"
+	"strconv"
+	"strings"
+
+	"github.com/Smana/maku/internal/projectwire"
+)
+
+// ProjectPlan writes a plan as the project that it will be, in its page's order: the steps, what is released between
+// them, each issue with its repository, its workflow and the most it may cost, then what Start does and for how much.
+// page is where a person reads each issue and starts the plan. A title is a coding agent's text and is made inert.
+func ProjectPlan(w io.Writer, p projectwire.Plan, page string, o Options) error {
+	c := &card{o: o}
+	where := c.token(p.Project.Repository, false)
+	if p.Project.Issue > 0 {
+		where = c.url(where+"#"+strconv.Itoa(p.Project.Issue), p.Project.URL)
+	}
+	switch {
+	case p.Project.ID != "":
+	case p.Project.Issue > 0:
+		where = "a new project, " + where
+	default:
+		where = "a new project in " + where
+	}
+	c.line(c.bold(c.text(p.Project.Title, false)) + " · " + where)
+	for _, s := range p.Steps {
+		for _, r := range s.Releases {
+			c.line("")
+			c.line(c.bold(c.text(r.Title, false)) + " " + c.text(r.Text, false))
+		}
+		c.line("")
+		c.line(c.head("Step " + strconv.Itoa(s.Number)))
+		for _, is := range s.Issues {
+			c.line("- " + planIssueLine(p, is, c))
+		}
+	}
+	if len(p.Does) > 0 {
+		c.line("")
+	}
+	for _, d := range p.Does {
+		c.line(strip(d)) // the broker's own words, and longer than a title
+	}
+	c.line("")
+	if p.Label == "" {
+		c.line(c.url("Read each issue", page))
+	} else {
+		c.line(c.bold(strip(p.Label)) + " · " + c.url("Read each issue, or change its workflow", page))
+	}
+	_, err := io.WriteString(w, c.b.String())
+	return err
+}
+
+func planIssueLine(p projectwire.Plan, is projectwire.PlanIssue, c *card) string {
+	parts := []string{c.text(is.Title, false)}
+	switch f := is.Filed; {
+	case f != nil: // its name says its repository
+		parts[0] = c.url(projectwire.IssueName(p.Project.Repository, is.Repository, f.Issue), f.URL) + " " + parts[0]
+	case len(p.Repositories) > 1:
+		parts = append(parts, c.token(projectwire.RepositoryName(p.Project.Repository, is.Repository), false))
+	}
+	workflow := c.token(is.Workflow, false)
+	if is.Outcome != "" {
+		workflow += ", " + c.text(strings.ReplaceAll(is.Outcome, "-", " "), false)
+	}
+	return strings.Join(append(parts, workflow, dollars(is.MicroUSD)), " · ")
+}
+
+// ProjectStarted says what a plan's Start began, what waits for someone else, and where its project is followed: page.
+func ProjectStarted(w io.Writer, p projectwire.Plan, page string, o Options) error {
+	c := &card{o: o}
+	c.line(c.bold("Started: " + c.text(p.Project.Title, false)))
+	c.line(plural(p.Issues, "issue", "issues") + ", up to " + dollars(p.MicroUSD) + ". Each one starts when its turn comes: " + c.url("follow the project", page) + ".")
+	for i, d := range p.Does {
+		if i > 0 { // the first is what Start did
+			c.line(strip(d))
+		}
+	}
+	_, err := io.WriteString(w, c.b.String())
+	return err
+}
````

- [ ] **Step 4: Show it in the coding agent**

````diff
--- a/internal/humanapi/handoffproject.go
+++ b/internal/humanapi/handoffproject.go
@@ -171,9 +171,10 @@ func (s *Server) handoffProjectFor(ctx context.Context, p authn.Principal, id, r
 // handoffWithProject names the project in handoff's answer, once the plan and so its repository
 // exist: the stored project is resolved again against it, so a plan that landed in another owner
 // is refused here as it will be at every later check. A handoff that names no project is
-// returned as it is. The line added to the text carries ids only.
+// returned as it is. The line added to the text carries ids only. A plan that is ready, and that is
+// started as a project is, is answered by step (planAnswer).
 func (s *Server) handoffWithProject(ctx context.Context, p authn.Principal, a handoffArgs, out any) (any, error) {
-	if a.ID == "" && a.Project == "" {
+	if a.ID == "" && a.Project == "" && a.NewProject == nil {
 		return out, nil
 	}
 	var (
@@ -206,6 +207,16 @@ func (s *Server) handoffWithProject(ctx context.Context, p authn.Principal, a ha
 	if err != nil {
 		return nil, err
 	}
+	if stored.Project == "" && !makesProject(plan) {
+		return out, nil
+	}
+	if res.Ready {
+		if _, draft, err := s.handoffCheckFor(ctx, p, res.ID, handoffChange{}, a.OnBehalfOf); err != nil {
+			return nil, err
+		} else if draft.Approval != nil {
+			return s.planAnswer(res, draft)
+		}
+	}
 	if stored.Project == "" {
 		return out, nil
 	}
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/mcpplan.go
@@ -0,0 +1,72 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"cmp"
+	"strings"
+
+	"github.com/Smana/maku/internal/projectwire"
+	"github.com/Smana/maku/internal/roomview"
+)
+
+// What a coding agent shows of a plan that is started as a project is (inProject). Its page shows the same steps and
+// the same amount.
+
+// agentText is what write writes, for a coding agent to show.
+func (s *Server) agentText(write func(*strings.Builder, roomview.Options) error) (string, error) {
+	var b strings.Builder
+	err := write(&b, roomview.Options{Format: roomview.Markdown, Now: s.handoffNow(), Rooms: s.PublicURL})
+	return strings.TrimRight(b.String(), "\n"), err
+}
+
+// planAnswer is handoff's answer for such a plan, once it is ready.
+func (s *Server) planAnswer(res handoffResult, draft handoffDraft) (any, error) {
+	text, err := s.planSteps(res.ID, *draft.Approval)
+	if err != nil {
+		return nil, err
+	}
+	next, agent := "confirm the plan to start it.", "Call start with the id "+res.ID+" now."
+	if draft.Approval.Label == "" {
+		next, agent = "ask someone who may start its tasks.", "Show this block and stop: the developer may start none of these tasks."
+	}
+	res.Project = draft.Project
+	res.Text = roomview.Block(roomview.BlockIn{State: roomview.BlockPlanReady, Next: next}) + "\n\n" + text
+	return blockResult{state: roomview.BlockPlanReady, block: res.Text, agent: agent, data: res}, nil
+}
+
+// planSteps is the plan by step, what its Start does, and its page.
+func (s *Server) planSteps(id string, plan projectwire.Plan) (string, error) {
+	return s.agentText(func(b *strings.Builder, o roomview.Options) error {
+		return roomview.ProjectPlan(b, plan, s.planPage(id), o)
+	})
+}
+
+// planForm asks the developer to start such a plan. It asks for nothing else: a workflow chosen here would change the
+// amount that the form shows. The answer comes back with hash, so it starts that plan or none.
+func (s *Server) planForm(id, hash, tip string, plan projectwire.Plan) (any, error) {
+	text, err := s.planSteps(id, plan)
+	if err != nil {
+		return nil, err
+	}
+	start := map[string]any{"start": map[string]any{"type": "boolean", "title": plan.Label, "default": false}}
+	return inputRequired{requests: map[string]any{formConfirm: formRequest(text+tip, []string{"start"}, start)}, state: hash}, nil
+}
+
+// planStarted is start's answer once such a plan is started. again: an earlier call did it.
+func (s *Server) planStarted(draft handoffDraft, resp handoffStartResponse, again bool) (any, error) {
+	page := strings.TrimRight(s.PublicURL, "/") + "/projects/" + resp.Project.ID
+	text, err := s.agentText(func(b *strings.Builder, o roomview.Options) error {
+		return roomview.ProjectStarted(b, *draft.Approval, page, o)
+	})
+	if err != nil {
+		return nil, err
+	}
+	if again {
+		text += "\nThis plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."
+	}
+	return blockResult{state: roomview.BlockStarted, block: text,
+		agent: "Show this block and stop. Call project with " + resp.Project.ID + " when the developer asks where it stands.",
+		data: map[string]any{"state": string(roomview.BlockStarted), "filed": true, "started": true, "repository": resp.Repository,
+			"issues": resp.Issues, "project": resp.Project, "url": cmp.Or(resp.Project.URL, resp.URL)}}, nil
+}
--- a/internal/humanapi/mcpstart.go
+++ b/internal/humanapi/mcpstart.go
@@ -3,6 +3,7 @@
 package humanapi
 
 import (
+	"cmp"
 	"context"
 	"encoding/json"
 	"slices"
@@ -45,13 +46,17 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 		return nil, toolError("repository_mismatch: the plan files into " + draft.Repository + ", and this session is in " + a.Repository)
 	}
 	begun, left := startBegun(draft, checked.Plan)
-	if len(draft.Filed) > 0 && !left {
+	switch plan := draft.Approval; {
+	case len(draft.Filed) > 0 && !left && plan != nil:
+		return s.planStarted(draft, filedResponse(draft), true)
+	case len(draft.Filed) > 0 && !left:
 		return s.startedResult(ctx, p, draft, filedResponse(draft), roomview.BlockIn{
 			Lines: []string{"This plan is filed already: " + issueRefs(draft.Filed) + ". Nothing was filed again."},
 		}), nil
-	}
-	if begun { // the developer confirmed it once, and the plan cannot change: the rest needs no second form
+	case begun: // the developer confirmed it once, and the plan cannot change: the rest needs no second form
 		return s.startConfirmed(ctx, p, a.ID, draft, handoffStartIn{})
+	case plan != nil && plan.Label == "": // there is nothing to confirm
+		return nil, toolError(cmp.Or(checked.CanStartWhy, startNotMaintainer) + ": " + strings.Join(plan.Does, " "))
 	}
 	c, key := mcpClientFrom(ctx), formKey(p, mcpwire.Start, a.ID)
 	ans, answered := c.form(formConfirm)
@@ -72,6 +77,9 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 				data:  map[string]any{"state": string(roomview.BlockUnchanged), "code": "needs_confirmation", "filed": false, "command": cmd},
 			}, nil
 		}
+		if draft.Approval != nil {
+			return s.planForm(a.ID, checked.Hash, startTipLine(s.startTip(ctx, p, draft.Repository)), *draft.Approval)
+		}
 		return s.startForm(ctx, p, checked, draft)
 	}
 	s.settleForm(key)
@@ -92,6 +100,9 @@ func (s *Server) startTool(ctx context.Context, p authn.Principal, args json.Raw
 			data:  map[string]any{"state": string(roomview.BlockUnchanged), "filed": false, "why": why},
 		}, nil
 	}
+	if draft.Approval != nil {
+		return s.startConfirmed(ctx, p, a.ID, draft, handoffStartIn{Hash: cmp.Or(c.state, checked.Hash)})
+	}
 	in := handoffStartIn{Hash: checked.Hash, Workflow: wf}
 	if chosen := formString(ans.Content["workflow"]); chosen != "" {
 		in.Workflow, in.Hash = &chosen, ""
@@ -131,6 +142,8 @@ func (s *Server) startConfirmed(ctx context.Context, p authn.Principal, id strin
 		return nil, toolError(no.code + ": " + no.message)
 	case resp.More:
 		return startGoesOn(draft, resp), nil
+	case draft.Approval != nil:
+		return s.planStarted(draft, resp, false)
 	}
 	return s.startedResult(ctx, p, draft, resp, roomview.BlockIn{
 		Status:  "Planning",
@@ -151,7 +164,7 @@ func startGoesOn(draft handoffDraft, resp handoffStartResponse) blockResult {
 	}
 	return blockResult{
 		state: roomview.BlockStarted,
-		block: roomview.Block(roomview.BlockIn{State: roomview.BlockStarted, Status: "Filing the plan", Title: draft.Title, Lines: []string{said}}),
+		block: roomview.Block(roomview.BlockIn{State: roomview.BlockStarted, Status: "Filing the plan", Title: draft.Approval.Project.Title, Lines: []string{said}}),
 		agent: "This start is not over: call start again now, with the same id and repository. The developer is not asked again.",
 		data: map[string]any{"state": string(roomview.BlockStarted), "filed": false, "started": false, "more": true,
 			"repository": resp.Repository, "issues": resp.Issues, "project": resp.Project},
````

- [ ] **Step 5: Show it in the terminal**

````diff
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -1421,7 +1421,8 @@ func (r Maku) cancel(ctx context.Context, c maku.Client, args []string) error {
 }
 
 // start plans a request through the broker's /api/handoffs routes, prints the workflow card and
-// issue draft, asks "File and start? [y/N] ", and files + labels with the developer's gh on yes.
+// issue draft, asks "File and start? [y/N] ", and files + labels with the developer's gh on yes. A plan
+// whose issues go into a project is filed by Maku instead (startProject).
 func (r Maku) start(ctx context.Context, c maku.Client, args []string) error {
 	fs := flag.NewFlagSet("start", flag.ContinueOnError)
 	plan := fs.String("plan", "", "stored handoff plan id to confirm and start without planning again")
@@ -1501,6 +1502,10 @@ func (r Maku) start(ctx context.Context, c maku.Client, args []string) error {
 		}
 	}
 
+	if checked.Approval != nil {
+		return r.startProject(ctx, c, planID, checked)
+	}
+
 	card, outcomeNote := maku.HandoffCard(checked)
 	if err := roomview.WorkflowCardText(r.Out, card, roomview.Options{Format: textFormat(r.Out)}); err != nil {
 		return err
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_start_project.go
@@ -0,0 +1,57 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"strings"
+	"time"
+
+	"github.com/Smana/maku/internal/maku"
+	"github.com/Smana/maku/internal/roomview"
+)
+
+// maxPresses bounds how often startProject asks for more: each press files one issue at least, and a plan has 20.
+const maxPresses = 60
+
+// startProject starts a plan whose issues go into a project (checked.Approval). It shows the plan by step, asks once,
+// and has Maku file the issues, link them and start them: the developer's gh is not used, and each press of the
+// broker's start goes on where the last one ended.
+func (r Maku) startProject(ctx context.Context, c maku.Client, planID string, checked maku.HandoffCheckResponse) error {
+	plan := *checked.Approval
+	base := strings.TrimRight(c.URL, "/")
+	o := roomview.Options{Format: textFormat(r.Out), Now: time.Now(), Rooms: base}
+	if err := roomview.ProjectPlan(r.Out, plan, base+"/plans/"+planID, o); err != nil {
+		return err
+	}
+	if tip := maku.HandoffTip(checked); tip != "" {
+		_, _ = fmt.Fprintln(r.Out, tip)
+	}
+	switch {
+	case plan.Started:
+		_, err := fmt.Fprintf(r.Out, "This plan is filed and started already: %s/projects/%s\n", base, maku.SafeText(plan.Project.ID))
+		return err
+	case plan.Label == "":
+		return errors.New("start: you may start none of these tasks, so nothing was filed")
+	}
+	if ok, err := r.confirmStart(maku.SafeText(plan.Label) + "? [y/N] "); err != nil || !ok {
+		return err
+	}
+	again := "(run maku start --plan " + planID + " to go on)"
+	for range maxPresses {
+		got, err := c.HandoffStart(ctx, planID, maku.HandoffStartRequest{Hash: checked.Hash})
+		switch {
+		case err != nil:
+			return fmt.Errorf("start: %w %s", err, again)
+		case got.More:
+			_, _ = fmt.Fprintln(r.Out, maku.SafeText(got.Text))
+			continue
+		case got.Project == nil:
+			return errors.New("start: the broker names no project " + again)
+		}
+		return roomview.ProjectStarted(r.Out, plan, base+"/projects/"+got.Project.ID, o)
+	}
+	return errors.New("start: Maku still files this plan " + again)
+}
--- a/internal/maku/client.go
+++ b/internal/maku/client.go
@@ -26,6 +26,7 @@ import (
 	"github.com/Smana/maku/internal/factory/stages"
 	"github.com/Smana/maku/internal/httpx"
 	"github.com/Smana/maku/internal/mcpwire"
+	"github.com/Smana/maku/internal/projectwire"
 	"github.com/Smana/maku/internal/roomview"
 	"github.com/Smana/maku/internal/wire"
 )
@@ -952,6 +953,8 @@ type HandoffCheckResponse struct {
 	Filed []FiledIssue `json:"filed,omitempty"`
 	// Project is the maku project the handoff files into; absent when it names none.
 	Project *HandoffProject `json:"project,omitempty"`
+	// Approval is a plan whose issues go into a project, as the developer approves it: HandoffStart starts it.
+	Approval *projectwire.Plan `json:"approval,omitempty"`
 	// Tip is one thing to try, from the last task that went badly on this repository.
 	Tip *struct {
 		StartLine string `json:"startLine"`
@@ -984,6 +987,9 @@ type HandoffStartResponse struct {
 	Issues     []HandoffStartIssue `json:"issues,omitempty"`
 	Link       string              `json:"link,omitempty"`
 	Project    *HandoffProject     `json:"project,omitempty"`
+	// More: the same call, made again, goes on, and Text says how far it is.
+	More bool   `json:"more,omitempty"`
+	Text string `json:"text,omitempty"`
 }
 
 // HandoffRefusal is a structured refusal from one of the three /api/handoffs routes.
@@ -1058,15 +1064,15 @@ func (c Client) Handoff(ctx context.Context, req HandoffRequest) (HandoffRespons
 }
 
 // HandoffCheck is POST /api/handoffs/{id}/check: re-validate a stored handoff plan with optional
-// workflow pin and outcome.
+// workflow pin and outcome. projects=1 tells the broker that this client starts a plan in a project.
 func (c Client) HandoffCheck(ctx context.Context, id string, req HandoffCheckRequest) (HandoffCheckResponse, error) {
 	var out HandoffCheckResponse
-	err := c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/check", req, &out)
+	err := c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/check?projects=1", req, &out)
 	return out, err
 }
 
 // HandoffStart is POST /api/handoffs/{id}/start: file the checked handoff's issue on GitHub as the
-// linked viewer and apply its labels.
+// linked viewer and apply its labels or, in a project, have the factory start it.
 func (c Client) HandoffStart(ctx context.Context, id string, req HandoffStartRequest) (HandoffStartResponse, error) {
 	var out HandoffStartResponse
 	err := c.postHandoff(ctx, "start", "/api/handoffs/"+url.PathEscape(id)+"/start", req, &out)
````

- [ ] **Step 6: Say it in the pages**

The page on projects has a ceiling of 1,500 words, so it leaves the detail of each refusal to the reference.

````diff
--- a/website/content/docs/reference/cli.md
+++ b/website/content/docs/reference/cli.md
@@ -112,7 +112,7 @@ maku completion fish > ~/.config/fish/completions/maku.fish
 | `comment <room> <text>` | Posts a human-only `team_comment` (`via: "cli"`) to the room's Team panel and prints its `seq`. `@login` tokens notify teammates; Team comments are never delivered to agents or counted toward four-eyes |
 | `post <room> [--queue] <text>` | Posts a chat message and prints its `seq`. With `--queue` the text is kept for the next run's brief instead: in a factory task's room, the task's very next planner, triager or implementer run quotes it, whatever started that run (see [queued notes]({{< relref "/docs/concepts/factory.md#queued-notes" >}})). The broker stores it labelled as [machine-sent]({{< relref "/docs/reference/api.md#machine-sent-text" >}}), as any text from maku |
 | `queue ls\|edit\|rm <room> [ref] [text]` | Lists (`queue ls <room> [--json]`), edits (`queue edit <room> <ref> <text>`), or withdraws (`queue rm <room> <ref>`) queued notes waiting for the room's next run before delivery |
-| `start [--repository owner/name] [--project <project>] [--workflow <name>] [--plan-first] "<request>"` | Plans a task through the broker's `/api/handoffs` routes, prints the workflow card and drafted issue, asks `File and start? [y/N]`, and on yes files and labels the issue with your `gh`. `--workflow` is a maintainer's; anyone else sees the refusal's sentence and the default. `--project` files the issues into a [project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}): the broker checks the project before it plans, `Project: <title> (owner/name#N)` is printed above the question, and after each issue is filed it prints `Linked <url> under owner/name#N`, or `Not linked (project_link_failed)` with the umbrella issue to add it under by hand |
+| `start [--repository owner/name] [--project <project>] [--workflow <name>] [--plan-first] "<request>"` | Plans a task through the broker's `/api/handoffs` routes, prints the workflow card and drafted issue, asks `File and start? [y/N]`, and on yes files and labels the issue with your `gh`. `--workflow` is a maintainer's; anyone else sees the refusal's sentence and the default. `--project` files the issues into a [project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}): the broker checks the project before it plans, prints the plan by step with each issue's amount, asks once (`Start 2 issues, up to $18.70? [y/N]`), and Maku files, links and starts the issues itself. Where the factory has no model prices, your `gh` files them, and each is then said to be linked or not |
 | `teach <text> [--repo owner/name] [--json]` | Proposes a rule for `AGENTS.md` in a pull request on `maku/rules` ([teach a rule]({{< relref "/docs/use/learning/lessons.md" >}})); `--repo` defaults to `origin`, `--json` prints the broker's JSON. Also available as `maku learning teach` |
 | `skills [--repo owner/name] [--json]` | Lists the repository's run skills: state, runs offered, runs loaded, last load, and a `never loaded` flag ([run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}})). Also available as `maku learning skills` |
 | `skill <name> [stop --reason R \| resume] [--repo owner/name] [--json]` | Shows one run skill with its files and stop history, or stops it (a reason is required) or resumes it. Stop and resume need write access to the repository. Also available as `maku learning skill` |
@@ -203,7 +203,7 @@ Each command sends its room act over the room's connection, prints one line sayi
 next, and prints the refusal's sentence on a refusal (such as `act_not_enabled` when the broker's
 `human.roomActs` does not include the act):
 
-- `maku start --plan <id>` — opens the stored handoff plan `<id>`, prompts to confirm on a terminal, and files and starts it with your own `gh`. Also printed by `start` when a coding agent cannot show confirmation forms. Run again after a failure, it files only the issues that are not filed yet and labels only those that are not started.
+- `maku start --plan <id>` — opens the stored handoff plan `<id>`, prompts to confirm on a terminal, and files and starts it with your own `gh`. Also printed by `start` when a coding agent cannot show confirmation forms. Run again after a failure, it files only the issues that are not filed yet and labels only those that are not started. A plan in a project is filed by Maku instead, in each issue's repository.
 - `maku answer <task> "<one line>"` — answers a task's open question. Multi-line answers are refused locally before sending; the factory appends the decision record to `## Decisions` on the issue (an answer to the intake acceptance question also becomes the issue's `## Acceptance check` section, so the restarted task does not ask it again) and restarts the task for a maintainer (or waits for a maintainer for an issue author).
 - `maku split accept|decline <task>` — accepts a proposed split (parts open one at a time, charged to you) or declines it to run the task whole (maintainers with write only).
 - `maku plan approve|split <task>` — approves a proposed plan to start implementation, or splits it into parts (issue author or maintainer with write).
@@ -248,7 +248,7 @@ For OpenCode, add a remote `mcp.servers.maku` entry with that URL and `oauth: {c
 | Tool | Where | Input | What it does |
 |---|---|---|---|
 | `handoff` | broker | `{text, repository?, candidates?, context?, evidence?}` to plan with the broker LLM, `{issues, repository?, context?, project?, newProject?}` to validate 1–20 locally compiled Default Spec slices deterministically ($0 broker LLM), or `{id, answer}` / `{id, acceptRest: true}` to continue | Plans or validates the work, holds the plan on the broker for 24 hours bound to you, and returns the plan text as it is plus at most one question with its recommendation and why ([below](#the-plan)). With LLM planning off, `{text}` returns `Planning is not available here; file on GitHub.` (`{issues}` still works whenever the handoff store and catalogue are wired) |
-| `start` | broker | `{id, workflow?}` | Re-validates the stored plan on the broker and asks the developer to confirm (in a form, or via `maku start --plan <id>` on clients without forms); only the developer's confirmation files the issue and starts the work |
+| `start` | broker | `{id, workflow?}` | Re-validates the stored plan on the broker and asks the developer to confirm (in a form, or via `maku start --plan <id>` on clients without forms); only the developer's confirmation files the issue and starts the work. A plan in a project is shown by step with its amount, and `workflow` is not read: the developer changes each issue's on the plan's page |
 | `inbox` | broker | `{since?, room?, repo?, project?, scope?}` | What needs you across your tasks (including unread `@mentions` in Team) as a Markdown block (`**Waiting on you**` or `**Nothing is waiting on you.**`); `scope: "team"` appends **Team needs you can unblock** for open actionable teammate blockers |
 | `task` | broker | `{task, since?}` | Where one task stands as a Markdown block (headline, `By @login`, state, elapsed time and spend when held, need, next step, links, up to 3 latest read-only `Team` comments under `untrusted: true`, and other-waiting count), with full `task/v1` fields and cursor in `structuredContent` |
 | `wait` | broker | `{task?, project?, timeout?}` | Follows a task, your open tasks, or all open visible rooms in a project (`project`, mutually exclusive with `task`, capped at 20 rooms including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends (300 s by default, at most 1800 s): a native MCP task where supported, else a bounded wait within 50 s |
--- a/website/content/docs/use/interfaces/coding-agents.md
+++ b/website/content/docs/use/interfaces/coding-agents.md
@@ -76,7 +76,9 @@ pick. Tick **File and start** (off by default); **Plan first** and the workflow
 too. The broker files each issue in dependency order through the factory App, for your linked GitHub
 login, and labels it `factory/ready`. To put the work under a
 [project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}), name it
-in your request.
+in your request. Your agent then shows the plan by step, with each issue's repository, workflow and amount,
+and a link to its page, where you read each issue and change its workflow. One yes files every issue,
+links them and starts them.
 
 An agent that cannot show forms files nothing: it answers with `maku start --plan <id>`, which
 confirms the same stored plan from your terminal.
--- a/website/content/docs/use/repositories/projects.md
+++ b/website/content/docs/use/repositories/projects.md
@@ -127,34 +127,25 @@ its id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or b
 | The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it |
 | A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |
 
-Maku checks the project before it plans. It must be open, you must be able to see it, and the
-repositories the work lands in must have the same owner as the umbrella's. You need write
-access on GitHub to each of them and to the umbrella issue's repository. Each issue is filed, then
-added under the umbrella as a sub-issue.
+One handoff holds up to 20 issues, in several repositories of one GitHub owner. Ask for a new project
+when there is none yet: its umbrella issue is filed in the handoff's own repository. Before anything is
+filed you see the plan by step, with each issue's repository, workflow and amount. One press then files
+every issue, links it under the umbrella with what it waits for, and starts those of the repositories
+where you may start tasks. The others wait for someone who may.
 
-One handoff holds up to 20 issues, in several repositories of one owner: your coding agent names
-each issue's `repository`. Ask it for a new project when there is none yet: it passes `newProject`,
-and the umbrella issue is filed in the handoff's own repository.
+You need write access on GitHub to each of these repositories and to the umbrella issue's.
 
-| Refusal | What it means | What to do |
-|---|---|---|
-| `project_unknown` | No project has that name, or you may not see it. The answer is the same for both | Check the name with `maku projects`. If the project is someone else's, ask for read access to the umbrella's repository |
-| `project_closed` | The umbrella issue is closed | Reopen it on GitHub, or hand the work over without a project |
-| `project_read_only` | You can see the project and cannot add to it: you lack write access to the umbrella issue's repository, which the refusal names. Being a Maku admin does not change it | Ask for write access to that repository, or hand the work over without a project |
-| `project_other_owner` | The work would land in a repository of another GitHub owner | Hand it over without a project, or name a project of that owner |
-| `projects_off` | Maku makes no new project here | Ask your operator for `projects.label` |
-| `project_unavailable` | Maku cannot read or link projects right now, or your session cannot be passed on to the factory | Try again. From a broker in local mode, file without a project and add the sub-issue on GitHub |
+| Refusal | What to do |
+|---|---|
+| `project_unknown` | No project has that name, or you may not see it. Check it with `maku projects`, or ask for read access |
+| `project_closed` | Reopen the umbrella issue on GitHub |
+| `project_read_only` | Ask for write access to the umbrella issue's repository |
+| `project_other_owner` | Name a project of the same GitHub owner as the work |
+| `projects_off` | Ask your operator for `projects.label` |
+| `project_unavailable` | Try again. With a broker in local mode, file without a project |
 
 ### When an issue is filed but not linked
 
-If Maku cannot link an issue it filed, the issue stays filed and the result
-says `project_link_failed` beside it: the task runs as usual, and only its place under the
-umbrella is missing. Add it by hand:
-
-1. Open the umbrella issue on GitHub. If the issue is already listed among its sub-issues, there
-   is nothing to do: GitHub refuses to add an issue that already has a parent.
-2. Otherwise choose **Create sub-issue**, then **Add existing issue**, and pick the filed issue
-   ([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).
-
-Maku links an issue for you only when you could add it yourself on GitHub: you need write
-access to the umbrella's repository and to the repository the issue is in.
+Press Start again: Maku adds what is missing, and starts nothing before it is linked. Where the factory
+has no model prices, each issue starts as it is filed, and one may say `project_link_failed`. Add it by
+hand: open the umbrella issue, choose **Create sub-issue**, then **Add existing issue**.
````

```bash
bash hack/docs.sh
bash hack/vocabulary.sh
bash hack/claims.sh
bash hack/names.sh
```

- [ ] **Step 7: See them pass**

```bash
go test ./internal/roomview ./internal/humanapi ./internal/app -run 'ProjectPlan|TestAnAgent|SeveralRepositories|TestMaku|Handoff' -count=1
```

- [ ] **Step 8: Commit**

```bash
git add internal website/content/docs
git commit -m "feat(handoff): show a plan by step in the coding agent and in maku start"
```

## Task 7: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `feat(handoff): hand over work for several repositories at once`

Description:

> A feature that touched two repositories took one handoff for each, and nobody saw its whole order or its whole cost before it began.
>
> Now your coding agent hands over up to 20 issues at once, each with its repository, into a project that exists or a new one. You see them by step, each with its workflow and the most it may cost. One Start files the umbrella issue and the issues, links them on GitHub, and starts each one when its turn comes, up to the amount you approved.
>
> - Start covers the repositories where you may start tasks. The other issues are filed and linked, and wait for someone who may.
> - If GitHub fails halfway, start again: Maku adds only what is missing, and never files an issue twice. No task starts before its order is on GitHub.
> - If someone edits an issue before it is started, nothing starts and the message names it.
> - `maku start` shows the same plan. In a project, Maku files the issues instead of your `gh`. An older `maku` is asked to update.
> - A handoff for one repository, outside a project, works as before.
> - It needs `projects.label` and `meter.prices` on the factory. Without prices, a plan over several repositories is refused.
> - One token for the plan's repositories makes the links between them, with `issues: write` only. An agent's run still gets one repository.
> - One migration adds a column. Upgrade the factory before the broker.
>
> The plan's page comes in the next pull request. Merge both before a release.

- [ ] **Step 3: Go on with the approval page**

The [second plan](2026-12-31-projects-that-run-phase4-approval-page-plan.md) starts from this branch. The first real use, which is what "done" means for this phase, is its last task.

## Deviations and choices

**The handoff**
- A new project's title and text are part of the plan and of its hash: what you approve is what is filed.
- The top `repository` is the default of the issues and the home of the new umbrella issue. So a plan of today needs no change.
- The planner that writes a plan from one sentence keeps its limit of five issues and one repository. So does a plan from a chat message.
- A workflow that the coding agent names stays a suggestion, as today. The issue's text records it, and the person picks it on the page.

**Start**
- The factory records the Start, and its next pass puts the labels on. The spec says "Start ... records the Start, and the factory puts the start labels on": there is one way in, phase 2's.
- An issue that the developer's own `gh` filed is linked and not started, and is not in the amount. Nobody has checked that its text is what the person approved.
- An edit is looked for once, after the links and before the Start. After the Start, phase 2's rule for an edited issue applies.
- The amount is fixed once an issue is filed. Before that, a changed price asks for a new approval.
- The factory records the amount approved or what the issues may cost now, whichever is less. A part that someone started meanwhile from the project's page is not counted twice.
- A paused project takes no plan: resume it first.

**Who may start**
- The broker reads it in each repository's catalogue, and the factory checks it again with the person's own login.
- When a repository's answer cannot be read, its issues are filed and wait, and the plan says that it could not be checked.

**Without model prices**
- A factory without `meter.prices` counts no amount. A plan of one repository into a project that exists then starts as it does today, each issue as it is filed. A plan that makes a project, or that covers several repositories, is refused with `meter_unpriced`.

**Known limits**
- The repositories share one GitHub owner, and one factory serves them all.
- A project shows 100 issues and a factory follows 20 open projects. A plan that would pass either limit is filed, and then not started: the message says why.
- A project that no pass has seen yet shows its releases and its pull requests on the next pass, within a minute.
- GitHub limits how many issues an account creates in a minute and in an hour. A press that meets that limit says what is filed, and a later one goes on.
