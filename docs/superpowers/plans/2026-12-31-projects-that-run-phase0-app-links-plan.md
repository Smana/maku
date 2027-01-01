# What the App May Do Between Two Repositories Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Know what Maku's GitHub App may do between two repositories, before phases 3 and 4 depend on it.

**Architecture:** A throwaway program signs in as the factory's App, with the factory's own code and its own permissions. It tries each link with a token for one repository, which is what the factory asks for today, and with a token for both. Nothing of it is committed: only the answer is, in the spec.

**Tech Stack:** Go, GitHub's REST and GraphQL APIs.

**Spec:** [2026-12-31-projects-that-run-design.md](../specs/2026-12-31-projects-that-run-design.md), phase 0. It changes nothing in Maku, so it can run at any time, during the feature pause too.

**How to read the diff:** it was compiled and run in a throwaway copy of `f206a52d`, against a fake GitHub. It has never been run against the real one: that is this plan.

## Global Constraints

- Use two repositories made for this test, one public and one private, with one owner. Never a real one: the program opens and closes issues in them.
- The App's key stays in a file that only you can read. No token or key on a command line, in a log or in the spec.
- The program is not committed.
- Never run a command with `HOME=...` or `env -i`.

## Task 1: Two repositories to test with

Only the App's owner can do this.

- [ ] **Step 1: Create them**

```bash
gh repo create maku-links-private --private --add-readme
gh repo create maku-links-public --public --add-readme
```

- [ ] **Step 2: Give the App access to both**

On GitHub, open the settings of the factory's App, then **Install App**, the gear beside your account, and **Only select repositories**. Add the two.

- [ ] **Step 3: Put the App's id and key in two files**

They are the two files that the factory mounts.

```bash
umask 077
export APP_ID_FILE=$(mktemp) APP_KEY_FILE=$(mktemp)
```

Write the App's id in the first and its private key, in PEM, in the second.

## Task 2: Ask GitHub

**Files:**
- Create: `cmd/linkprobe/main.go` (not committed)

**Interfaces:**
- Consumes: `forge.Mint(ctx context.Context, c *http.Client, apiURL string, o MintOptions) (Token, error)`, `forge.FactoryPermissions() map[string]string`, `httpx.New(timeout time.Duration, roots *x509.CertPool) *http.Client`

- [ ] **Step 1: Write the program**

````diff
new file mode 100644
--- /dev/null
+++ b/cmd/linkprobe/main.go
@@ -0,0 +1,202 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// linkprobe asks GitHub what the factory's App may do between two repositories of one owner: link an issue to
+// the one that blocks it, and add a sub-issue. It opens one issue in each, tries every link with a token for one
+// repository and with a token for both, reads each link back, and closes the two issues. Throwaway: do not commit
+// it.
+package main
+
+import (
+	"bytes"
+	"cmp"
+	"context"
+	"encoding/json"
+	"errors"
+	"fmt"
+	"io"
+	"net/http"
+	"os"
+	"strings"
+	"time"
+
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/httpx"
+)
+
+func main() {
+	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
+		fmt.Fprintln(os.Stderr, "linkprobe:", err)
+		os.Exit(1)
+	}
+}
+
+type issue struct {
+	ID     int64 `json:"id"`
+	Number int   `json:"number"`
+}
+
+type probe struct {
+	ctx        context.Context
+	hc         *http.Client
+	api, owner string
+}
+
+func run(ctx context.Context, args []string, out io.Writer) error {
+	if len(args) != 2 {
+		return errors.New("usage: linkprobe OWNER/WAITS OWNER/BLOCKS")
+	}
+	owner, waits, _ := strings.Cut(args[0], "/")
+	other, blocks, _ := strings.Cut(args[1], "/")
+	if waits == "" || blocks == "" || owner != other {
+		return errors.New("both repositories need the form owner/name, and one owner")
+	}
+	p := probe{ctx: ctx, hc: httpx.New(30*time.Second, nil), owner: owner,
+		api: cmp.Or(os.Getenv("GITHUB_API_URL"), "https://api.github.com/")}
+
+	one, err := p.token(waits)
+	if err != nil {
+		return fmt.Errorf("a token for %s: %w", waits, err)
+	}
+	both, err := p.token(waits, blocks)
+	if err != nil {
+		return fmt.Errorf("a token for both: %w", err)
+	}
+	a, err := p.open(both, waits, "Maku link test: this issue waits")
+	if err != nil {
+		return err
+	}
+	defer p.close(both, waits, a)
+	b, err := p.open(both, blocks, "Maku link test: this issue blocks")
+	if err != nil {
+		return err
+	}
+	defer p.close(both, blocks, b)
+
+	fmt.Fprintf(out, "%s waits for %s\n\n| Link | Token for | Add | Add again | Read with one: counted, listed |\n|---|---|---|---|---|\n", args[0], args[1])
+	for _, link := range []struct{ name, add, remove, field string }{
+		{"blocked by", "dependencies/blocked_by", fmt.Sprintf("dependencies/blocked_by/%d", b.ID), "issue_id"},
+		{"sub-issue", "sub_issues", "sub_issue", "sub_issue_id"},
+	} {
+		at := fmt.Sprintf("repos/%s/%s/issues/%d/", owner, waits, a.Number)
+		body := map[string]int64{link.field: b.ID}
+		for _, tok := range []struct{ name, value string }{{"one", one}, {"both", both}} {
+			first := p.call(tok.value, http.MethodPost, at+link.add, body, nil)
+			if first != nil {
+				fmt.Fprintf(out, "| %s | %s | %v | | |\n", link.name, tok.name, first)
+				continue
+			}
+			again := p.call(tok.value, http.MethodPost, at+link.add, body, nil)
+			fmt.Fprintf(out, "| %s | %s | yes | %s | %s |\n", link.name, tok.name, said(again), p.read(one, waits, a.Number, link.field))
+			if err := p.call(both, http.MethodDelete, at+link.remove, body, nil); err != nil {
+				return fmt.Errorf("remove the link: %w", err)
+			}
+		}
+	}
+	return nil
+}
+
+// token is the factory App's own scope, over these repositories.
+func (p probe) token(repositories ...string) (string, error) {
+	t, err := forge.Mint(p.ctx, p.hc, p.api, forge.MintOptions{AppIDFile: os.Getenv("APP_ID_FILE"), KeyFile: os.Getenv("APP_KEY_FILE"),
+		Owner: p.owner, Repositories: repositories, Permissions: forge.FactoryPermissions()})
+	return t.Value, err
+}
+
+func (p probe) open(token, repository, title string) (issue, error) {
+	var i issue
+	err := p.call(token, http.MethodPost, fmt.Sprintf("repos/%s/%s/issues", p.owner, repository),
+		map[string]string{"title": title, "body": "Opened by a test of Maku's GitHub App. It is closed at the end of the test."}, &i)
+	if err != nil {
+		return issue{}, fmt.Errorf("open an issue in %s: %w", repository, err)
+	}
+	return i, nil
+}
+
+func (p probe) close(token, repository string, i issue) {
+	if err := p.call(token, http.MethodPatch, fmt.Sprintf("repos/%s/%s/issues/%d", p.owner, repository, i.Number), map[string]string{"state": "closed"}, nil); err != nil {
+		fmt.Fprintf(os.Stderr, "close %s#%d by hand: %v\n", repository, i.Number, err)
+	}
+}
+
+// read says what the issue's own repository can see of the link: how many GitHub counts, and how many it lists.
+func (p probe) read(token, repository string, number int, field string) string {
+	type list struct {
+		TotalCount int
+		Nodes      []*struct{ Number int }
+	}
+	var got struct {
+		Errors []struct{ Message string }
+		Data   struct {
+			Repository struct {
+				Issue struct {
+					IssueDependenciesSummary struct{ TotalBlockedBy int }
+					BlockedBy, SubIssues     list
+				}
+			}
+		}
+	}
+	const q = `query($o:String!,$r:String!,$n:Int!){repository(owner:$o,name:$r){issue(number:$n){
+		issueDependenciesSummary{totalBlockedBy} blockedBy(first:5){totalCount nodes{number}} subIssues(first:5){totalCount nodes{number}}}}}`
+	err := p.call(token, http.MethodPost, "graphql", map[string]any{"query": q, "variables": map[string]any{"o": p.owner, "r": repository, "n": number}}, &got)
+	if err != nil {
+		return err.Error()
+	}
+	if len(got.Errors) > 0 {
+		return got.Errors[0].Message
+	}
+	i := got.Data.Repository.Issue
+	links, counted := i.SubIssues, i.SubIssues.TotalCount
+	if field == "issue_id" {
+		links, counted = i.BlockedBy, i.IssueDependenciesSummary.TotalBlockedBy
+	}
+	listed := 0
+	for _, n := range links.Nodes {
+		if n != nil {
+			listed++
+		}
+	}
+	return fmt.Sprintf("%d, %d", counted, listed)
+}
+
+func said(err error) string {
+	if err == nil {
+		return "yes"
+	}
+	return err.Error()
+}
+
+// call is one request to GitHub. Its error is GitHub's status and message.
+func (p probe) call(token, method, path string, in, out any) error {
+	var body io.Reader
+	if in != nil {
+		raw, err := json.Marshal(in)
+		if err != nil {
+			return err
+		}
+		body = bytes.NewReader(raw)
+	}
+	req, err := http.NewRequestWithContext(p.ctx, method, p.api+path, body)
+	if err != nil {
+		return err
+	}
+	req.Header.Set("Authorization", "Bearer "+token)
+	req.Header.Set("Accept", "application/vnd.github+json")
+	resp, err := p.hc.Do(req)
+	if err != nil {
+		return err
+	}
+	defer func() { _ = resp.Body.Close() }()
+	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
+	if err != nil {
+		return err
+	}
+	if resp.StatusCode/100 != 2 {
+		var said struct{ Message string }
+		_ = json.Unmarshal(raw, &said)
+		return fmt.Errorf("%d %s", resp.StatusCode, said.Message)
+	}
+	if out == nil {
+		return nil
+	}
+	return json.Unmarshal(raw, out)
+}
````

- [ ] **Step 2: Run it both ways**

```bash
owner=$(gh api user --jq .login)
go run ./cmd/linkprobe "$owner/maku-links-private" "$owner/maku-links-public"
go run ./cmd/linkprobe "$owner/maku-links-public" "$owner/maku-links-private"
```

Expected: a table of four rows each time. This one comes from the fake GitHub, with a rule that refuses the narrow token:

```text
acme/waits waits for acme/blocks

| Link | Token for | Add | Add again | Read with one: counted, listed |
|---|---|---|---|---|
| blocked by | one | 404 Not Found | | |
| blocked by | both | yes | 422 Validation Failed | 1, 0 |
| sub-issue | one | 404 Not Found | | |
| sub-issue | both | yes | 422 Validation Failed | 1, 0 |
```

- **Add again** is what GitHub answers when the link is already there. Phase 4 meets it when someone presses Start again after a failure.
- **Counted, listed** is what the factory sees with the token it has today. `1, 0` means that GitHub counts a blocker and hides which one.

If it stops with "close … by hand", close that issue on GitHub.

## Task 3: Write the answer down

**Files:**
- Modify: `docs/superpowers/specs/2026-12-31-projects-that-run-design.md`

- [ ] **Step 1: Find what the answer changes**

| The answer | What it changes |
|---|---|
| "both" adds both links, in both directions | Nothing. Phase 4 mints one token for the repositories of a plan (`forge.ConnectLinks`), and uses it for the links only. An agent's run still gets one repository |
| "one" adds them too | Nothing either: phase 4 also reads each link back, which needs the token for both |
| Neither adds them | Your coding agent creates the links with your account, and phase 4 says so on the approval page |
| A link reads as `1, 0` with "one" | An issue with such a blocker waits with "Waits for an issue Maku can't see". The factory must then read links with a token for all the repositories it serves for that owner. Add it to phase 1's reader before phase 2 starts anything |

- [ ] **Step 2: Put it in the spec**

In **Evidence**, replace the row "**Not tested:** Maku's GitHub App creating a link between two repositories" with what you read and its date. In **Phases**, write the answer in the row of phase 0. Paste no token and no private repository's name.

- [ ] **Step 3: Check the page and commit**

```bash
bash hack/docs.sh
git add docs/superpowers/specs/2026-12-31-projects-that-run-design.md
git commit -m "docs: what the App may do between two repositories"
```

## Task 4: Leave nothing behind

- [ ] **Step 1: Remove the program and the two files**

```bash
rm cmd/linkprobe/main.go && rmdir cmd/linkprobe
rm "$APP_ID_FILE" "$APP_KEY_FILE"
git status --short
```

Expected: `git status` names nothing of this plan.

- [ ] **Step 2: Remove the two repositories**

Take them out of the App's installation, then delete both on GitHub, in each repository's settings. Only their owner can.

## Deviations and choices

| Point | What the plan does |
|---|---|
| Reading a link, which the spec did not ask | The factory reads an issue's links with a token for that issue's repository. So the program reads each link back with that token, in both directions |
| The checks of a version | Not tried: phase 3 reads them with the merger App, which has that right today |
| Sub-issues | The umbrella takes issues of other repositories, so both kinds of link are tried |
| Two owners | Not tried: the spec leaves projects across owners out |
