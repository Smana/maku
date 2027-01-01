# More Repositories Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One factory serves 20 repositories. A new one past the limit is refused and never pushes out one already served, and what GitHub still allows is measured.

**Architecture:** One HTTP transport in the forge client keeps GitHub's answers with their tags, so a read that changed nothing is free. The layer that adds the token also reports what each answer says is left, and that becomes two gauges and an alert. The config assembler blames the newest `Repository` first when the whole set does not fit.

**Tech Stack:** Go, go-github, OpenTelemetry metrics with the Prometheus exporter, Helm, promtool, controller-runtime.

**Spec:** [2026-12-31-workflow-fixes-and-settings-design.md](../specs/2026-12-31-workflow-fixes-and-settings-design.md), section 7, faults F10 and F11. This is pull request 3 of 7.

**How to read the diffs:** they were applied and tested in a throwaway copy of `f206a52d` with plans 1 to 2 of this series applied, in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Tests use the standard `testing` package and hand-written fakes. The failing test comes first.
- A metric label is bounded: an owner of a listed repository or `other`, and a resource from a fixed list or `other`.
- An instrument is created under the old prefix (`agent_factory_…`) in Go, and served as `maku_factory_…`.
- Lint through `task lint`, never a bare `golangci-lint run`. Never run a command with `HOME=...` or `env -i`.
- One heavy command at a time: Go suites, chart tests, `task check`.
- Commit messages and pull request text are in English, with no co-author line.
- Copy, exactly: "this factory serves 20 repositories, its limit: 21 are listed".

## One read

```mermaid
flowchart TD
  read["The factory reads a URL"] --> kept{"Is an answer kept?"}
  kept -->|no| ask["Ask GitHub"]
  kept -->|yes| tag["Ask GitHub, with the answer's tag"]
  tag -->|"304: nothing changed, not counted"| old["Give the kept answer"]
  tag -->|200| whole
  ask -->|200| whole{"Is it the whole list?"}
  whole -->|yes| keep["Keep it, and give it"]
  whole -->|"no: a page of a longer list"| give["Give it, keep nothing"]
```

The last branch matters. GitHub's tag covers one page only, and a 304 leaves out the header that names the other pages. If a full
page were kept, a comment that starts the next page would never be seen, and an approval can be that comment.

## File map

| File | Responsible for |
|---|---|
| `internal/factory/forge/conditional.go` (new) | Keeping answers with their tags, within bounds, and only whole ones |
| `internal/factory/forge/github.go`, `subissues.go` | Lose their own two caches; the client goes through the new transport |
| `internal/factory/forge/app.go` | Reports what each answer says is left |
| `internal/factory/fmetrics/fmetrics.go` | Two gauges, by owner and resource |
| `internal/app/factory_repos.go`, `internal/app/factory.go` | Join the two: a connection's report reaches the gauges |
| `charts/agent-factory/files/rules/factory.yaml` | The alert `AgentFactoryGitHubAllowanceLow` |
| `charts/agent-factory/files/dashboards/agent-factory.json` | The share left, beside GitHub's reachability |
| `internal/factory/config/config.go` | The limit, and what it says |
| `internal/factory/configsource/source.go` | Gives the assembler each object's creation time |
| `internal/factory/resources/assemble.go` | Which object is refused when the set does not fit |

## Task 1: A repeated read is free

**Files:**
- Create: `internal/factory/forge/conditional.go`
- Modify: `internal/factory/forge/github.go`, `internal/factory/forge/subissues.go`
- Test: `internal/factory/forge/conditional_test.go` (new)

**Interfaces:**
- Consumes: `(*GitHub).authed`, `connectToMux` (test helper in `issuesprobe_test.go`)
- Produces: `type conditional struct{ base http.RoundTripper; host string; … }`, an `http.RoundTripper`; the bounds `keptAnswer` (1 MiB for one answer) and `keptTotal` (4 MiB for one connection)

- [ ] **Step 1: Write the failing tests**

`TestANewCommentOnTheNextPageIsRead` is the important one: it is what a simpler cache gets wrong.

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/conditional_test.go
@@ -0,0 +1,198 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forge
+
+import (
+	"bytes"
+	"context"
+	"crypto/sha256"
+	"encoding/json"
+	"fmt"
+	"io"
+	"net/http"
+	"strings"
+	"sync"
+	"testing"
+)
+
+// taggedLists serves lists as GitHub does: page by page, with a tag of the page's body alone, and a 304
+// that leaves the Link header out and costs nothing.
+type taggedLists struct {
+	mu    sync.Mutex
+	lists map[string][]map[string]any // by path
+	paid  int                         // the answers that count against the allowance
+}
+
+func (g *taggedLists) add(path string, items ...map[string]any) {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	g.lists[path] = append(g.lists[path], items...)
+}
+
+func (g *taggedLists) spent() int {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	return g.paid
+}
+
+func (g *taggedLists) ServeHTTP(w http.ResponseWriter, r *http.Request) {
+	g.mu.Lock()
+	defer g.mu.Unlock()
+	items, ok := g.lists[r.URL.Path]
+	if !ok {
+		http.NotFound(w, r)
+		return
+	}
+	per, page := atoi(r.URL.Query().Get("per_page")), max(1, atoi(r.URL.Query().Get("page")))
+	last := max(1, (len(items)+per-1)/per)
+	from := min((page-1)*per, len(items))
+	body, _ := json.Marshal(append([]map[string]any{}, items[from:min(from+per, len(items))]...))
+	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
+	w.Header().Set("ETag", tag)
+	if r.Header.Get("If-None-Match") == tag {
+		w.WriteHeader(http.StatusNotModified)
+		return
+	}
+	g.paid++
+	if page < last {
+		w.Header().Set("Link", fmt.Sprintf(`<https://api.github.com/x?page=%d>; rel="next", <https://api.github.com/x?page=%d>; rel="last"`, page+1, last))
+	}
+	_, _ = w.Write(body)
+}
+
+func newTaggedLists(t *testing.T) (*taggedLists, *GitHub) {
+	t.Helper()
+	lists := &taggedLists{lists: map[string][]map[string]any{}}
+	mux := http.NewServeMux()
+	mux.Handle("/", lists)
+	return lists, connectToMux(t, mux)
+}
+
+func comments(from, to int) []map[string]any {
+	var out []map[string]any
+	for n := from; n <= to; n++ {
+		out = append(out, map[string]any{"id": n, "body": fmt.Sprintf("comment %d", n)})
+	}
+	return out
+}
+
+func TestARepeatedReadIsFree(t *testing.T) {
+	lists, g := newTaggedLists(t)
+	const issues, subs, talk = "/repos/owner/repo/issues", "/repos/owner/repo/issues/9/sub_issues", "/repos/owner/repo/issues/9/comments"
+	lists.add(issues, map[string]any{"number": 7})
+	lists.add(subs, map[string]any{"number": 8})
+	lists.add(talk, comments(1, 2)...)
+	read := func() string {
+		labelled, err1 := g.Labeled(t.Context(), "factory/ready")
+		parts, err2 := g.SubIssues(t.Context(), 9)
+		said, err3 := g.RecentComments(t.Context(), 9)
+		if err1 != nil || err2 != nil || err3 != nil {
+			t.Fatal(err1, err2, err3)
+		}
+		return fmt.Sprintf("%d labelled, %d parts, newest %q", len(labelled), len(parts), said[0].Body)
+	}
+	first := read()
+	if got := lists.spent(); got != 3 {
+		t.Fatalf("the first reads cost %d, want 3", got)
+	}
+	for range 5 {
+		if got := read(); got != first {
+			t.Fatalf("a repeated read says %s, want %s", got, first)
+		}
+	}
+	if got := lists.spent(); got != 3 {
+		t.Fatalf("five more rounds cost %d, want none", got-3)
+	}
+	lists.add(talk, comments(3, 3)...)
+	if got := read(); !strings.Contains(got, "comment 3") || lists.spent() != 4 {
+		t.Fatalf("after a new comment: %s, %d paid reads", got, lists.spent())
+	}
+}
+
+// GitHub's tag says nothing of the pages after this one, and its 304 leaves the Link header out: a page
+// that is not the whole list is never kept, or an approval on the next one would not be seen.
+func TestANewCommentOnTheNextPageIsRead(t *testing.T) {
+	for _, tc := range []struct {
+		name string
+		had  int
+	}{
+		{"the first page is exactly full", 100},
+		{"the last page is exactly full", 200},
+	} {
+		t.Run(tc.name, func(t *testing.T) {
+			lists, g := newTaggedLists(t)
+			const talk = "/repos/owner/repo/issues/9/comments"
+			lists.add(talk, comments(1, tc.had)...)
+			for _, newest := range []int{tc.had, tc.had + 1} {
+				if newest > tc.had {
+					lists.add(talk, comments(newest, newest)...)
+				}
+				got, err := g.RecentComments(t.Context(), 9)
+				if err != nil {
+					t.Fatal(err)
+				}
+				if want := fmt.Sprintf("comment %d", newest); got[0].Body != want {
+					t.Fatalf("the newest comment is %q, want %q", got[0].Body, want)
+				}
+			}
+		})
+	}
+}
+
+func TestWhatIsKeptIsBounded(t *testing.T) {
+	sent := map[string]string{} // the tag each path was last asked with
+	size := map[string]int{"/big": keptAnswer + 1}
+	c := &conditional{host: "api.github.com", base: roundTrip(func(r *http.Request) (*http.Response, error) {
+		sent[r.URL.Path] = r.Header.Get("If-None-Match")
+		n, ok := size[r.URL.Path]
+		if !ok {
+			n = keptAnswer
+		}
+		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Etag": {`"t"`}}, Body: io.NopCloser(bytes.NewReader(make([]byte, n)))}, nil
+	})}
+	read := func(method, url string, h http.Header) int {
+		t.Helper()
+		req, err := http.NewRequestWithContext(context.Background(), method, url, nil)
+		if err != nil {
+			t.Fatal(err)
+		}
+		req.Header = h
+		resp, err := c.RoundTrip(req)
+		if err != nil {
+			t.Fatal(err)
+		}
+		defer func() { _ = resp.Body.Close() }()
+		b, err := io.ReadAll(resp.Body)
+		if err != nil {
+			t.Fatal(err)
+		}
+		return len(b)
+	}
+	none := http.Header{}
+	for range 2 {
+		if got := read(http.MethodGet, "https://api.github.com/big", none); got != keptAnswer+1 || sent["/big"] != "" {
+			t.Fatalf("an answer too large to keep: %d bytes, asked with tag %q", got, sent["/big"])
+		}
+	}
+	for i := range 40 {
+		read(http.MethodGet, fmt.Sprintf("https://api.github.com/%d", i), none)
+		if c.total > keptTotal {
+			t.Fatalf("%d bytes are kept after %d answers, at most %d", c.total, i+1, keptTotal)
+		}
+	}
+	read(http.MethodGet, "https://api.github.com/39", none)
+	if sent["/39"] != `"t"` {
+		t.Fatal("the last answer was not kept")
+	}
+	for name, ask := range map[string]func(){
+		"another media type": func() {
+			read(http.MethodGet, "https://api.github.com/39", http.Header{"Accept": {"application/vnd.github.diff"}})
+		},
+		"another host": func() { read(http.MethodGet, "https://elsewhere.example/39", none) },
+		"a write":      func() { read(http.MethodPost, "https://api.github.com/39", none) },
+	} {
+		if ask(); sent["/39"] != "" {
+			t.Errorf("%s was asked with tag %q", name, sent["/39"])
+		}
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge -run 'TestARepeatedReadIsFree|TestANewCommentOnTheNextPageIsRead|TestWhatIsKeptIsBounded' -count=1
```

Expected: the build fails with `undefined: keptAnswer` and `undefined: conditional`.

- [ ] **Step 3: Write the transport**

````diff
new file mode 100644
--- /dev/null
+++ b/internal/factory/forge/conditional.go
@@ -0,0 +1,122 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package forge
+
+import (
+	"bytes"
+	"encoding/json"
+	"io"
+	"net/http"
+	"strconv"
+	"strings"
+	"sync"
+)
+
+// The bounds of what one connection keeps. A larger answer is read whole each time; past keptTotal
+// everything kept is dropped, and the next reads are whole ones.
+const (
+	keptAnswer = 1 << 20
+	keptTotal  = 4 << 20
+)
+
+// conditional makes a repeated REST read free. It keeps an answer with the tag GitHub gave it, sends the
+// tag with the next read, and gives the kept answer when GitHub says 304 Not Modified, which does not
+// count against the App's hourly allowance.
+type conditional struct {
+	base http.RoundTripper
+	host string // the API's
+
+	mu    sync.Mutex
+	kept  map[string]keptRead // by media type and URL
+	total int                 // bytes of kept's bodies
+}
+
+type keptRead struct {
+	tag, mime string
+	body      []byte
+}
+
+// RoundTrip implements http.RoundTripper.
+func (c *conditional) RoundTrip(req *http.Request) (*http.Response, error) {
+	if req.Method != http.MethodGet || !strings.EqualFold(req.URL.Host, c.host) {
+		return c.base.RoundTrip(req)
+	}
+	key := req.Header.Get("Accept") + " " + req.URL.String()
+	last, had := c.take(key)
+	if had {
+		req = req.Clone(req.Context())
+		req.Header.Set("If-None-Match", last.tag)
+	}
+	resp, err := c.base.RoundTrip(req)
+	if err != nil {
+		return nil, err
+	}
+	if had && resp.StatusCode == http.StatusNotModified {
+		_ = resp.Body.Close()
+		c.keep(key, last)
+		resp.StatusCode, resp.Status = http.StatusOK, "200 OK"
+		resp.Header.Set("Content-Type", last.mime)
+		resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(last.body)), int64(len(last.body))
+		return resp, nil
+	}
+	tag := resp.Header.Get("ETag")
+	if resp.StatusCode != http.StatusOK || tag == "" || resp.ContentLength > keptAnswer {
+		return resp, nil
+	}
+	body, err := io.ReadAll(io.LimitReader(resp.Body, keptAnswer+1))
+	if err != nil {
+		_ = resp.Body.Close()
+		return nil, err
+	}
+	if len(body) <= keptAnswer && whole(req, resp, body) {
+		c.keep(key, keptRead{tag: tag, mime: resp.Header.Get("Content-Type"), body: body})
+	}
+	resp.Body = struct {
+		io.Reader
+		io.Closer
+	}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
+	return resp, nil
+}
+
+// take gives what is kept for key and forgets it: a read that fails leaves nothing behind.
+func (c *conditional) take(key string) (keptRead, bool) {
+	c.mu.Lock()
+	defer c.mu.Unlock()
+	r, ok := c.kept[key]
+	if ok {
+		delete(c.kept, key)
+		c.total -= len(r.body)
+	}
+	return r, ok
+}
+
+func (c *conditional) keep(key string, r keptRead) {
+	c.mu.Lock()
+	defer c.mu.Unlock()
+	if old, ok := c.kept[key]; ok { // another reader of the same URL was faster
+		c.total -= len(old.body)
+	}
+	if c.kept == nil || c.total+len(r.body) > keptTotal {
+		c.kept, c.total = map[string]keptRead{}, 0
+	}
+	c.kept[key] = r
+	c.total += len(r.body)
+}
+
+// whole is whether body is all of the list that req names. GitHub's tag covers the body alone, and its 304
+// leaves the Link header out: when a full page gets a next one, or a list a new last page, the tag stays
+// and nothing says so. Such a page is never kept.
+func whole(req *http.Request, resp *http.Response, body []byte) bool {
+	if resp.Header.Get("Link") != "" {
+		return false
+	}
+	page := 30 // GitHub's own, when the URL names none
+	if n, err := strconv.Atoi(req.URL.Query().Get("per_page")); err == nil && n > 0 {
+		page = n
+	}
+	var items []json.RawMessage
+	if json.Unmarshal(body, &items) == nil {
+		return len(items) < page
+	}
+	// Object-wrapped paginated endpoints (e.g. CommitChecks' {"total_count":100,"check_runs":[...]}):
+	// never cache when total_count is at least a full page.
+	var wrapped struct {
+		TotalCount *int `json:"total_count"`
+	}
+	if json.Unmarshal(body, &wrapped) == nil && wrapped.TotalCount != nil {
+		return *wrapped.TotalCount < page
+	}
+	return true // no list
+}
````

- [ ] **Step 4: Use it, and remove the two caches it replaces**

The label list and the sub-issue list each had their own `ETag` code. Their tests stay as they are and must still pass.

````diff
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -16,7 +16,6 @@ import (
 	"sort"
 	"strconv"
 	"strings"
-	"sync"
 	"sync/atomic"
 	"time"
 	"unicode/utf8"
@@ -48,17 +47,6 @@ type Options struct {
 	Permissions map[string]string
 }
 
-// labelKey identifies one conditional Labeled list query (D2).
-type labelKey struct {
-	label string
-	state string
-}
-
-type labelCacheEntry struct {
-	etag  string
-	items []Item
-}
-
 // GitHub is the forge on one repository, as one App installation.
 type GitHub struct {
 	rest        *github.Client
@@ -71,10 +59,6 @@ type GitHub struct {
 	now         func() time.Time
 	last        atomic.Int64 // unix nanoseconds of the last successful call; 0 before any
 	called      atomic.Bool  // a call was made, whatever it answered
-	labeledMu   sync.Mutex
-	labeled     map[labelKey]labelCacheEntry
-	subMu       sync.Mutex
-	subs        map[int]subCacheEntry // SubIssues' ETag cache, by issue number
 }
 
 // Connect authenticates as the App, finds its installation on the repository and mints the first
@@ -145,14 +129,15 @@ func connect(ctx context.Context, o Options, api *url.URL, src TokenSource) (*Gi
 	return g, nil
 }
 
-// authed is base with the installation token added on requests to the API host only.
+// authed is base with the installation token added on requests to the API host only, and with repeated
+// reads made free (conditional).
 func (g *GitHub) authed(base *http.Client) *http.Client {
 	rt := base.Transport
 	if rt == nil {
 		rt = http.DefaultTransport // never in the binary: Connect requires httpx's transport
 	}
 	return &http.Client{Timeout: base.Timeout, CheckRedirect: base.CheckRedirect, Jar: base.Jar,
-		Transport: &auth{base: rt, host: g.api.Host, agent: g.agent, tokens: g.tokens}}
+		Transport: &conditional{host: g.api.Host, base: &auth{base: rt, host: g.api.Host, agent: g.agent, tokens: g.tokens}}}
 }
 
 func (g *GitHub) mark(err error) {
@@ -184,89 +169,43 @@ func (g *GitHub) Ping(ctx context.Context) error {
 }
 
 // Labeled lists the issues and pull requests carrying label: one page of 100, since the
-// factory removes the trigger label on every decision (R4). It caches the last ETag per
-// (label, state) and sends If-None-Match so unchanged polls answer 304 without spending
-// primary rate-limit quota.
+// factory removes the trigger label on every decision (R4). The wrong calls only ever grow, so they
+// are read whole (CS6).
 func (g *GitHub) Labeled(ctx context.Context, label string) ([]Item, error) {
 	state := "open"
 	if label == "factory/revert" || label == "factory/wrong" { // both land on merged pull requests, which are closed (§6.4, CS6)
 		state = "all"
 	}
-	key := labelKey{label: label, state: state}
-	g.labeledMu.Lock()
-	cached, hasCache := g.labeled[key]
-	g.labeledMu.Unlock()
-
 	q := url.Values{
 		"state":    {state},
 		"labels":   {label},
 		"per_page": {"100"},
 	}
-	u := fmt.Sprintf("repos/%s/%s/issues?%s", g.owner, g.name, q.Encode())
-	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
-	if err != nil {
-		return nil, wrap("list labelled issues", err)
-	}
-	if hasCache && cached.etag != "" {
-		req.Header.Set("If-None-Match", cached.etag)
-	}
-
 	var iss []*github.Issue
-	resp, err := g.rest.Do(req, &iss)
-	if resp != nil && resp.StatusCode == http.StatusNotModified && hasCache {
-		g.mark(nil)
-		out := make([]Item, len(cached.items))
-		copy(out, cached.items)
-		return out, nil
-	}
-	g.mark(err)
-	if err != nil {
-		g.labeledMu.Lock()
-		delete(g.labeled, key)
-		g.labeledMu.Unlock()
-		return nil, wrap("list labelled issues", err)
-	}
-	var etag string
-	if resp != nil {
-		etag = resp.Header.Get("ETag")
-	}
-	// The wrong calls only ever grow, so they are read whole (CS6). A first page's ETag says nothing
-	// of the others: such a listing is not cached.
-	for page := 1; label == "factory/wrong" && resp != nil && resp.NextPage != 0; page++ {
-		etag = ""
-		if page == labelledPages {
-			return nil, ErrPagesTruncated
-		}
-		q.Set("page", strconv.Itoa(resp.NextPage))
+	for page := 1; ; page++ {
 		req, err := g.rest.NewRequest(ctx, http.MethodGet, fmt.Sprintf("repos/%s/%s/issues?%s", g.owner, g.name, q.Encode()), nil)
 		if err != nil {
 			return nil, wrap("list labelled issues", err)
 		}
 		var more []*github.Issue
-		resp, err = g.rest.Do(req, &more)
+		resp, err := g.rest.Do(req, &more)
 		g.mark(err)
 		if err != nil {
 			return nil, wrap("list labelled issues", err)
 		}
 		iss = append(iss, more...)
-	}
-	if label == "factory/wrong" && len(iss) >= 100 {
-		etag = "" // a full page: the next label lands on a second one, and this one would not change
+		if label != "factory/wrong" || resp.NextPage == 0 {
+			break
+		}
+		if page == labelledPages {
+			return nil, ErrPagesTruncated
+		}
+		q.Set("page", strconv.Itoa(resp.NextPage))
 	}
 	out := make([]Item, 0, len(iss))
 	for _, i := range iss {
 		out = append(out, Item{Number: i.GetNumber(), PullRequest: i.IsPullRequest(), Title: i.GetTitle(), URL: i.GetHTMLURL()})
 	}
-	g.labeledMu.Lock()
-	if etag != "" {
-		if g.labeled == nil {
-			g.labeled = make(map[labelKey]labelCacheEntry)
-		}
-		g.labeled[key] = labelCacheEntry{etag: etag, items: slices.Clone(out)}
-	} else {
-		delete(g.labeled, key)
-	}
-	g.labeledMu.Unlock()
 	return out, nil
 }
 
--- a/internal/factory/forge/subissues.go
+++ b/internal/factory/forge/subissues.go
@@ -6,7 +6,6 @@ import (
 	"context"
 	"fmt"
 	"net/http"
-	"slices"
 	"strings"
 	"time"
 
@@ -14,10 +13,6 @@ import (
 	"github.com/shurcooL/githubv4"
 )
 
-// maxSubIssueCache bounds the sub-issue ETag cache: past it the cache is dropped whole, and the
-// next reads are plain 200s.
-const maxSubIssueCache = 4096
-
 // SubIssue is one direct sub-issue of an issue, as REST lists it.
 type SubIssue struct {
 	// Repository is the sub-issue's own owner/name, which may differ from its parent's.
@@ -44,42 +39,21 @@ type LinkedPR struct {
 	MergedAt   time.Time // zero while it has not merged
 }
 
-type subCacheEntry struct {
-	etag  string
-	items []SubIssue
-}
-
-// SubIssues lists issue number's direct sub-issues: one page of 100, a pull request left out. It
-// keeps the last ETag per issue and sends If-None-Match, so an unchanged list answers 304 and
-// spends no primary rate-limit quota, as Labeled does.
+// SubIssues lists issue number's direct sub-issues: one page of 100, a pull request left out.
 func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error) {
 	const doing = "list sub-issues"
 	if number < 1 {
 		return nil, fmt.Errorf("forge: %d is not an issue number", number)
 	}
-	g.subMu.Lock()
-	cached, hasCache := g.subs[number]
-	g.subMu.Unlock()
-
 	u := fmt.Sprintf("repos/%s/%s/issues/%d/sub_issues?per_page=100", g.owner, g.name, number)
 	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
 	if err != nil {
 		return nil, wrap(doing, err)
 	}
-	if hasCache && cached.etag != "" {
-		req.Header.Set("If-None-Match", cached.etag)
-	}
 	var iss []*github.Issue
-	resp, err := g.rest.Do(req, &iss)
-	if resp != nil && resp.StatusCode == http.StatusNotModified && hasCache {
-		g.mark(nil)
-		return cloneSubIssues(cached.items), nil
-	}
+	_, err = g.rest.Do(req, &iss)
 	g.mark(err)
 	if err != nil {
-		g.subMu.Lock()
-		delete(g.subs, number)
-		g.subMu.Unlock()
 		return nil, wrap(doing, err)
 	}
 	out := make([]SubIssue, 0, len(iss))
@@ -105,33 +79,9 @@ func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error)
 		}
 		out = append(out, s)
 	}
-	var etag string
-	if resp != nil {
-		etag = resp.Header.Get("ETag")
-	}
-	g.subMu.Lock()
-	switch etag {
-	case "":
-		delete(g.subs, number)
-	default:
-		if g.subs == nil || len(g.subs) >= maxSubIssueCache {
-			g.subs = make(map[int]subCacheEntry)
-		}
-		g.subs[number] = subCacheEntry{etag: etag, items: cloneSubIssues(out)}
-	}
-	g.subMu.Unlock()
 	return out, nil
 }
 
-func cloneSubIssues(in []SubIssue) []SubIssue {
-	out := make([]SubIssue, len(in))
-	for i, s := range in {
-		s.Labels = slices.Clone(s.Labels)
-		out[i] = s
-	}
-	return out
-}
-
 // repositoryOf is the owner/name at the end of a REST repository_url
 // (https://api.github.com/repos/<owner>/<name>), or fallback when the URL is not one.
 func repositoryOf(repositoryURL, fallback string) string {
````

- [ ] **Step 5: See the whole package pass**

```bash
go test ./internal/factory/forge -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/forge
git commit -m "fix(factory): a repeated read of GitHub is free"
```

## Task 2: What is left is measured

`maku_factory_github_rate_remaining` is in the reference today, but nothing ever set it.

**Files:**
- Modify: `internal/factory/forge/github.go`, `internal/factory/forge/app.go`, `internal/factory/fmetrics/fmetrics.go`, `internal/app/factory_repos.go`, `internal/app/factory.go`
- Modify: `charts/agent-factory/files/rules/factory.yaml`, `charts/agent-factory/files/dashboards/agent-factory.json`, `charts/agent-factory/tests/golden/production-cnref-like.yaml` (generated)
- Modify: `website/content/docs/reference/metrics.md`, `website/content/docs/reference/alerts.md`, `website/content/docs/operate/failures.md`
- Test: `internal/factory/forge/conditional_test.go`, `internal/factory/forge/issuesprobe_test.go`, `internal/factory/fmetrics/fmetrics_test.go`, `internal/app/factory_repos_test.go`, `charts/agent-factory/tests/monitoring/factory.test.yaml`

**Interfaces:**
- Consumes: `forge.Options`, `forge.Connect`, `(*repoConns).connectGH`
- Produces:
  - `type forge.Allowance struct{ Resource string; Remaining, Limit int64 }`
  - `forge.Options.Allowance func(Allowance)`: nil hears nothing
  - `(*fmetrics.Set).GitHubAllowance(owner, resource string, remaining, limit int64)`, in place of `GitHubRemaining`
  - `(*repoConns).options(cfg *config.Config, repository string) forge.Options`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/app/factory_repos_test.go
+++ b/internal/app/factory_repos_test.go
@@ -5,9 +5,11 @@ package app
 import (
 	"bytes"
 	"errors"
+	"fmt"
 	"log/slog"
 	"os"
 	"path/filepath"
+	"slices"
 	"strings"
 	"testing"
 
@@ -169,3 +171,18 @@ func TestAConnectionErrorNamesItsApp(t *testing.T) {
 		t.Errorf("connectMerger: %v", err)
 	}
 }
+
+// The metric was documented and never set: what a connection hears reaches it, by the repository's owner.
+func TestAConnectionsAllowanceIsMeasured(t *testing.T) {
+	c := newRepoConns(slog.New(slog.DiscardHandler))
+	hear := c.options(&config.Config{}, "acme/api").Allowance
+	hear(forge.Allowance{Resource: "core", Remaining: 1, Limit: 2}) // before the metrics exist
+	var got []string
+	c.allowance = func(owner, resource string, remaining, limit int64) {
+		got = append(got, fmt.Sprintf("%s %s %d/%d", owner, resource, remaining, limit))
+	}
+	hear(forge.Allowance{Resource: "core", Remaining: 900, Limit: 5000})
+	if !slices.Equal(got, []string{"acme core 900/5000"}) {
+		t.Fatalf("measured %q", got)
+	}
+}
--- a/internal/factory/fmetrics/fmetrics_test.go
+++ b/internal/factory/fmetrics/fmetrics_test.go
@@ -134,7 +134,6 @@ func TestEverySection7MetricIsExposed(t *testing.T) {
 	s.IntakeError(ctx, "issue")
 	s.LabelEventsTruncated(ctx, "factory/ready")
 	s.Revoked(ctx, "budget-run")
-	s.GitHubRemaining(ctx, 4990)
 	s.GitHubUp(ctx, true)
 	s.TraceExportAbandoned(ctx)
 	s.Resumed(ctx, "Disrupted")
@@ -170,7 +169,6 @@ func TestEverySection7MetricIsExposed(t *testing.T) {
 		`maku_factory_tier_fit_total{classifier="static",control="false",fit="fit",tier="standard"} 1`,
 		`maku_factory_intake_errors_total{repository="other",source="issue"} 1`,
 		`maku_factory_run_revocations_total{principal="other",reason="budget-run"} 1`,
-		`maku_factory_github_rate_remaining 4990`,
 		`maku_factory_github_up 1`,
 		`maku_factory_trace_export_abandoned_total 1`,
 		`maku_factory_skill_reads_total{outcome="pinned",repository="other"} 1`,
@@ -815,3 +813,32 @@ func TestAProvidersModelNameIsALabelValue(t *testing.T) {
 		t.Errorf("missing %s\n%s", want, body)
 	}
 }
+
+// The allowance is one installation's: it is told by the owner of a listed repository, and by GitHub's own
+// name for what it limits. An owner whose last repository leaves the list leaves the scrape, so its alert clears.
+func TestTheAllowanceIsToldByOwnerAndResource(t *testing.T) {
+	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
+	s.ListRepositories("Smana/maku", "acme/api")
+	s.GitHubAllowance("smana", "core", 900, 5000)
+	s.GitHubAllowance("acme", "graphql", 4000, 5000)
+	s.GitHubAllowance("acme", "a_new_one", 1, 2)
+	s.GitHubAllowance("stranger", "core", 1, 2)
+	body := scrape()
+	for _, want := range []string{
+		`maku_factory_github_rate_remaining{owner="Smana",resource="core"} 900`,
+		`maku_factory_github_rate_limit{owner="Smana",resource="core"} 5000`,
+		`maku_factory_github_rate_remaining{owner="acme",resource="graphql"} 4000`,
+		`maku_factory_github_rate_remaining{owner="acme",resource="other"} 1`,
+	} {
+		if !strings.Contains(body, want) {
+			t.Errorf("no %s in the scrape", want)
+		}
+	}
+	if strings.Contains(body, `owner="other"`) {
+		t.Error("an owner of no listed repository is in the scrape")
+	}
+	s.ListRepositories("acme/api")
+	if body := scrape(); strings.Contains(body, `owner="Smana"`) || !strings.Contains(body, `owner="acme",resource="graphql"`) {
+		t.Error("the allowance does not follow the list")
+	}
+}
--- a/internal/factory/forge/conditional_test.go
+++ b/internal/factory/forge/conditional_test.go
@@ -10,6 +10,7 @@ import (
 	"fmt"
 	"io"
 	"net/http"
+	"slices"
 	"strings"
 	"sync"
 	"testing"
@@ -196,3 +197,53 @@ func TestWhatIsKeptIsBounded(t *testing.T) {
 		}
 	}
 }
+
+// Every answer states what is left of the hourly allowance, a 304 and a GraphQL one included.
+// Note: the GraphQL stub below uses issueOrPullRequest, which depends on PR2's query in subissues.go.
+func TestWhatIsLeftOfTheAllowanceIsHeard(t *testing.T) {
+	mux := http.NewServeMux()
+	answer := func(w http.ResponseWriter, resource, left string) {
+		w.Header().Set("X-RateLimit-Resource", resource)
+		w.Header().Set("X-RateLimit-Remaining", left)
+		w.Header().Set("X-RateLimit-Limit", "5000")
+	}
+	reads := 0
+	mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, r *http.Request) {
+		if reads++; reads == 1 {
+			answer(w, "core", "4999")
+		} else {
+			answer(w, "core", "4998")
+		}
+		w.Header().Set("ETag", `"v1"`)
+		if r.Header.Get("If-None-Match") == `"v1"` {
+			w.WriteHeader(http.StatusNotModified)
+			return
+		}
+		_, _ = io.WriteString(w, `[]`)
+	})
+	mux.HandleFunc("GET /repos/owner/repo/issues/9/sub_issues", func(w http.ResponseWriter, _ *http.Request) {
+		_, _ = io.WriteString(w, `[]`) // an Enterprise server with no limit says nothing
+	})
+	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
+		answer(w, "graphql", "4321")
+		_, _ = io.WriteString(w, `{"data":{"repository":{"issueOrPullRequest":{"closedByPullRequestsReferences":{"nodes":[]}}}}}`)
+	})
+	var heard []Allowance
+	g := connectToMuxWith(t, mux, func(o *Options) {
+		o.Allowance = func(a Allowance) { heard = append(heard, a) }
+	})
+	for range 2 {
+		if _, err := g.Labeled(t.Context(), "factory/ready"); err != nil {
+			t.Fatal(err)
+		}
+	}
+	if _, err := g.SubIssues(t.Context(), 9); err != nil {
+		t.Fatal(err)
+	}
+	if _, err := g.LinkedPullRequests(t.Context(), 9); err != nil {
+		t.Fatal(err)
+	}
+	want := []Allowance{{"core", 4999, 5000}, {"core", 4998, 5000}, {"graphql", 4321, 5000}}
+	if !slices.Equal(heard, want) {
+		t.Fatalf("heard %+v, want %+v", heard, want)
+	}
+}
--- a/internal/factory/forge/issuesprobe_test.go
+++ b/internal/factory/forge/issuesprobe_test.go
@@ -19,13 +19,20 @@ import (
 
 // connectToMux is a connection to mux over TLS whose every call carries a static token.
 func connectToMux(t *testing.T, mux *http.ServeMux) *GitHub {
+	t.Helper()
+	return connectToMuxWith(t, mux, func(*Options) {})
+}
+
+func connectToMuxWith(t *testing.T, mux *http.ServeMux, with func(*Options)) *GitHub {
 	t.Helper()
 	srv := httptest.NewTLSServer(mux)
 	t.Cleanup(srv.Close)
 	roots := x509.NewCertPool()
 	roots.AddCert(srv.Certificate())
-	g, err := ConnectTokens(t.Context(), Options{Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
-		HTTP: httpx.New(5*time.Second, roots), Now: time.Now}, staticToken("ghs_ok"))
+	o := Options{Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
+		HTTP: httpx.New(5*time.Second, roots), Now: time.Now}
+	with(&o)
+	g, err := ConnectTokens(t.Context(), o, staticToken("ghs_ok"))
 	if err != nil {
 		t.Fatal(err)
 	}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/forge ./internal/factory/fmetrics ./internal/app -run 'TestWhatIsLeft|TestTheAllowance|TestAConnectionsAllowance' -count=1
```

Expected: three builds fail, with `undefined: Allowance`, `s.GitHubAllowance undefined` and `c.options undefined`.

- [ ] **Step 3: Report it from the client**

GitHub states it on every answer, a 304 and a GraphQL one included. An Enterprise server without a limit states nothing, and nothing is reported.

````diff
--- a/internal/factory/forge/app.go
+++ b/internal/factory/forge/app.go
@@ -339,12 +339,13 @@ func hasNextPage(link string) bool {
 }
 
 // auth puts the installation token on requests to the API host, and only there: anything else,
-// a redirect's target included, goes out without it.
+// a redirect's target included, goes out without it. It says what each answer leaves of the allowance.
 type auth struct {
-	base   http.RoundTripper
-	host   string
-	agent  string
-	tokens TokenSource
+	base      http.RoundTripper
+	host      string
+	agent     string
+	tokens    TokenSource
+	allowance func(Allowance) // nil: nobody listens
 }
 
 // RoundTrip implements http.RoundTripper.
@@ -363,6 +364,13 @@ func (a *auth) RoundTrip(req *http.Request) (*http.Response, error) {
 	if inv, ok := a.tokens.(invalidator); ok && err == nil && resp.StatusCode == http.StatusUnauthorized {
 		inv.Invalidate() // GitHub refused the token: the next call mints another
 	}
+	if err == nil && a.allowance != nil {
+		left, lerr := strconv.ParseInt(resp.Header.Get("X-RateLimit-Remaining"), 10, 64)
+		limit, merr := strconv.ParseInt(resp.Header.Get("X-RateLimit-Limit"), 10, 64)
+		if lerr == nil && merr == nil && limit > 0 {
+			a.allowance(Allowance{Resource: resp.Header.Get("X-RateLimit-Resource"), Remaining: left, Limit: limit})
+		}
+	}
 	return resp, err
 }
 
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -45,6 +45,14 @@ type Options struct {
 	// ever asks for checks:read the factory App does not hold — a mint beyond the App's
 	// scope fails, which would break the factory with it.
 	Permissions map[string]string
+	// Allowance hears what each of GitHub's answers says is left; nil hears nothing.
+	Allowance func(Allowance)
+}
+
+// Allowance is what is left of an App installation's allowance, as one answer states it.
+type Allowance struct {
+	Resource         string // GitHub's name for what it limits: core is REST, by the hour
+	Remaining, Limit int64
 }
 
 // GitHub is the forge on one repository, as one App installation.
@@ -52,6 +60,7 @@ type GitHub struct {
 	rest        *github.Client
 	v4          *githubv4.Client
 	tokens      TokenSource
+	allowance   func(Allowance)
 	api         *url.URL
 	plain       *http.Client // o.HTTP, never carrying the token: artifact downloads off the API host
 	agent       string
@@ -111,7 +120,7 @@ func checkOptions(o Options) (*url.URL, error) {
 
 func connect(ctx context.Context, o Options, api *url.URL, src TokenSource) (*GitHub, error) {
 	owner, name, _ := strings.Cut(o.Repository, "/")
-	g := &GitHub{api: api, plain: o.HTTP, agent: o.UserAgent, owner: owner, name: name, now: o.Now, tokens: src}
+	g := &GitHub{api: api, plain: o.HTTP, agent: o.UserAgent, owner: owner, name: name, now: o.Now, tokens: src, allowance: o.Allowance}
 	hc := g.authed(o.HTTP)
 	base := api.String()
 	var err error
@@ -137,7 +146,7 @@ func (g *GitHub) authed(base *http.Client) *http.Client {
 		rt = http.DefaultTransport // never in the binary: Connect requires httpx's transport
 	}
 	return &http.Client{Timeout: base.Timeout, CheckRedirect: base.CheckRedirect, Jar: base.Jar,
-		Transport: &conditional{host: g.api.Host, base: &auth{base: rt, host: g.api.Host, agent: g.agent, tokens: g.tokens}}}
+		Transport: &conditional{host: g.api.Host, base: &auth{base: rt, host: g.api.Host, agent: g.agent, tokens: g.tokens, allowance: g.allowance}}}
 }
 
 func (g *GitHub) mark(err error) {
@@ -2054,7 +2063,7 @@ func (g *GitHub) Other(repo string) (*GitHub, error) {
 	if !repoRE.MatchString(repo) || name == "." || name == ".." {
 		return nil, fmt.Errorf("forge: repository %q is not owner/name", repo)
 	}
-	o := &GitHub{api: g.api, plain: g.plain, agent: g.agent, owner: owner, name: name, now: g.now, tokens: g.tokens}
+	o := &GitHub{api: g.api, plain: g.plain, agent: g.agent, owner: owner, name: name, now: g.now, tokens: g.tokens, allowance: g.allowance}
 	hc := o.authed(g.plain)
 	hc.Transport = readOnly{base: hc.Transport}
 	base := o.api.String()
````

- [ ] **Step 4: Measure it**

The two gauges are read at each scrape, and only for the owners of the repositories the factory serves. An owner leaves them with its last repository. A gauge that is set and kept would show its last value until the next restart, and the alert below would go on firing for an owner that is gone.

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -482,6 +482,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	configFiles.OnInvalidGauge = m.ConfigInvalid
 	configFiles.OnFallback = m.ConfigFallback
 	conns.failed = m.ConfigWireError
+	conns.allowance = m.GitHubAllowance
 	m.ListRepositories(conns.names()...)
 	m.SetRoutines(routinesByRepo(cfg))
 	m.BudgetDay(ctx, config.PrincipalUpkeep, 0, cfg.Budgets.DailyMicroUSD(config.PrincipalUpkeep))
--- a/internal/app/factory_repos.go
+++ b/internal/app/factory_repos.go
@@ -65,6 +65,9 @@ type repoConns struct {
 	connectMerger func(ctx context.Context, cfg *config.Config, repository string) (forge.Merger, error)
 	// failed hears each repository a sync could not wire; nil hears nothing.
 	failed func(ctx context.Context, repository string)
+	// allowance hears what GitHub says is left to the factory App on an owner's installation. It is set
+	// once, when the metrics exist and before anything polls; nil hears nothing.
+	allowance func(owner, resource string, remaining, limit int64)
 
 	syncMu sync.Mutex // serializes sync and retry
 
@@ -83,9 +86,7 @@ type repoConns struct {
 func newRepoConns(log *slog.Logger) *repoConns {
 	c := &repoConns{log: log, by: map[string]repoConn{}}
 	c.connectGH = func(ctx context.Context, cfg *config.Config, repository string) (*forge.GitHub, error) {
-		gh, err := forge.Connect(ctx, forge.Options{Repository: repository, AppIDFile: cfg.GitHub.AppIDFile,
-			PrivateKeyFile: cfg.GitHub.PrivateKeyFile, APIURL: githubAPIURL(), UserAgent: "agent-factory/" + version.Version,
-			HTTP: httpx.New(githubTimeout, nil), Now: time.Now})
+		gh, err := forge.Connect(ctx, c.options(cfg, repository))
 		if err != nil {
 			return gh, appErr("factory", cfg.GitHub.AppIDFile, err)
 		}
@@ -106,6 +107,18 @@ func newRepoConns(log *slog.Logger) *repoConns {
 	return c
 }
 
+// options connects the factory App to repository.
+func (c *repoConns) options(cfg *config.Config, repository string) forge.Options {
+	owner, _, _ := strings.Cut(repository, "/")
+	return forge.Options{Repository: repository, AppIDFile: cfg.GitHub.AppIDFile, PrivateKeyFile: cfg.GitHub.PrivateKeyFile,
+		APIURL: githubAPIURL(), UserAgent: "agent-factory/" + version.Version, HTTP: httpx.New(githubTimeout, nil), Now: time.Now,
+		Allowance: func(a forge.Allowance) {
+			if c.allowance != nil {
+				c.allowance(owner, a.Resource, a.Remaining, a.Limit)
+			}
+		}}
+}
+
 // appErr is err naming the App it came from, by role and by the id in idFile when that file holds one
 // (#939): an App that is not installed reads the same for every App otherwise.
 func appErr(role, idFile string, err error) error {
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -266,7 +266,6 @@ type Set struct {
 	configWireErrors       metric.Int64Counter
 	eventsTruncated        metric.Int64Counter
 	revocations            metric.Int64Counter
-	githubRemaining        metric.Int64Gauge
 	githubUp               metric.Int64Gauge
 	traceAbandoned         metric.Int64Counter
 	resumes                metric.Int64Counter
@@ -372,6 +371,11 @@ type Set struct {
 	routinePaused    map[[2]string]int64
 	routineMergeRate map[[2]string]float64
 
+	// allowance is what GitHub's last answer left of an installation's allowance, and the whole of it, by the
+	// lowercased owner and what GitHub limits (GitHubAllowance).
+	allowanceMu sync.Mutex
+	allowance   map[[2]string][2]int64
+
 	configInvalidMu sync.Mutex
 	configInvalid   map[[2]string]int64
 
@@ -467,6 +471,18 @@ func (s *Set) repository(name string) string {
 	return other
 }
 
+// ownerOf is owner as the listed repositories spell it, "" when none is theirs.
+func (s *Set) ownerOf(owner string) string {
+	s.mu.RLock()
+	defer s.mu.RUnlock()
+	for _, r := range s.repos {
+		if o, _, _ := strings.Cut(r, "/"); strings.EqualFold(o, owner) {
+			return o
+		}
+	}
+	return ""
+}
+
 type repositoryKey struct{}
 
 // WithRepository names the repository the series recorded under ctx belong to: the reconciler
@@ -595,9 +611,7 @@ func New(meter metric.Meter, tasks client.Reader, ns string, leader func() bool)
 	s.revocations, err = meter.Int64Counter("agent_factory_run_revocations_total",
 		metric.WithDescription("Runs the factory revoked, by reason."))
 	check(err)
-	s.githubRemaining, err = meter.Int64Gauge("agent_factory_github_rate_remaining",
-		metric.WithDescription("The factory App's remaining REST rate limit."))
-	check(err)
+	check(s.registerAllowance(meter))
 	s.githubUp, err = meter.Int64Gauge("agent_factory_github_up",
 		metric.WithDescription("1 while a GitHub call succeeded in the last 3 minutes, else 0. Readiness ignores GitHub, so this is the outage signal (FactoryGitHubUnreachable)."))
 	check(err)
@@ -2020,9 +2034,45 @@ func (s *Set) GitHubUp(ctx context.Context, up bool) {
 	s.githubUp.Record(ctx, v)
 }
 
-// GitHubRemaining sets the factory App's remaining REST rate limit.
-func (s *Set) GitHubRemaining(ctx context.Context, remaining int64) {
-	s.githubRemaining.Record(ctx, remaining)
+// GitHubAllowance sets what is left of the factory App's allowance on owner's installation, and the whole
+// of it, for one of the resources GitHub limits apart.
+func (s *Set) GitHubAllowance(owner, resource string, remaining, limit int64) {
+	s.allowanceMu.Lock()
+	defer s.allowanceMu.Unlock()
+	if s.allowance == nil {
+		s.allowance = map[[2]string][2]int64{}
+	}
+	s.allowance[[2]string{strings.ToLower(owner), oneOf(resource, []string{"core", "graphql", "search"})}] = [2]int64{remaining, limit}
+}
+
+// registerAllowance exposes what GitHubAllowance keeps, read at each scrape: an owner whose last repository leaves
+// the list leaves the scrape with it, so an alert on it clears.
+func (s *Set) registerAllowance(meter metric.Meter) error {
+	left, err := meter.Int64ObservableGauge("agent_factory_github_rate_remaining",
+		metric.WithDescription("What is left of the factory App's GitHub allowance on one owner's installation, as GitHub's last answer said, by resource (core is REST, by the hour)."))
+	if err != nil {
+		return err
+	}
+	whole, err := meter.Int64ObservableGauge("agent_factory_github_rate_limit",
+		metric.WithDescription("The factory App's whole GitHub allowance on one owner's installation, by resource."))
+	if err != nil {
+		return err
+	}
+	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
+		s.allowanceMu.Lock()
+		defer s.allowanceMu.Unlock()
+		for k, v := range s.allowance {
+			owner := s.ownerOf(k[0])
+			if owner == "" {
+				continue
+			}
+			set := metric.WithAttributes(attribute.String("owner", owner), attribute.String("resource", k[1]))
+			o.ObserveInt64(left, v[0], set)
+			o.ObserveInt64(whole, v[1], set)
+		}
+		return nil
+	}, left, whole)
+	return err
 }
 
 // MeterUsageReadError counts a meter tick whose usage read failed (#54).
````

- [ ] **Step 5: See them pass**

```bash
go test ./internal/factory/forge ./internal/factory/fmetrics ./internal/app -run 'TestWhatIsLeft|TestTheAllowance|TestAConnectionsAllowance|Section7' -count=1
```

- [ ] **Step 6: Write the alert's failing test**

````diff
--- a/charts/agent-factory/tests/monitoring/factory.test.yaml
+++ b/charts/agent-factory/tests/monitoring/factory.test.yaml
@@ -134,6 +134,20 @@ tests:
     alert_rule_test:
       - {eval_time: 14m, alertname: FactoryGitHubUnreachable, exp_alerts: []}
       - {eval_time: 17m, alertname: FactoryGitHubUnreachable, exp_alerts: [{exp_labels: {severity: warning, pod: agent-factory-0}}]}
+  # AgentFactoryGitHubAllowanceLow: by owner and resource, the lowest replica; search is left out.
+  - interval: 1m
+    input_series:
+      - {series: 'maku_factory_github_rate_remaining{pod="agent-factory-0", owner="acme", resource="core"}', values: '3000x5 900x20'}
+      - {series: 'maku_factory_github_rate_limit{pod="agent-factory-0", owner="acme", resource="core"}', values: '5000x25'}
+      - {series: 'maku_factory_github_rate_remaining{pod="agent-factory-1", owner="acme", resource="core"}', values: '4000x25'}
+      - {series: 'maku_factory_github_rate_limit{pod="agent-factory-1", owner="acme", resource="core"}', values: '5000x25'}
+      - {series: 'maku_factory_github_rate_remaining{pod="agent-factory-0", owner="globex", resource="core"}', values: '1000x25'}
+      - {series: 'maku_factory_github_rate_limit{pod="agent-factory-0", owner="globex", resource="core"}', values: '5000x25'}
+      - {series: 'maku_factory_github_rate_remaining{pod="agent-factory-0", owner="acme", resource="search"}', values: '1x25'}
+      - {series: 'maku_factory_github_rate_limit{pod="agent-factory-0", owner="acme", resource="search"}', values: '30x25'}
+    alert_rule_test:
+      - {eval_time: 9m, alertname: AgentFactoryGitHubAllowanceLow, exp_alerts: []}
+      - {eval_time: 12m, alertname: AgentFactoryGitHubAllowanceLow, exp_alerts: [{exp_labels: {severity: warning, owner: acme, resource: core}}]}
   # AgentFactoryMeterBlind: a fresh heartbeat is silent; a stale one fires a minute past 5 minutes;
   # no heartbeat at all fires too.
   - interval: 1m
````

```bash
bash charts/agent-factory/tests/monitoring.sh
```

Expected: promtool fails on `AgentFactoryGitHubAllowanceLow`: it expects one alert at 12 minutes and gets none.

- [ ] **Step 7: Write the alert and the dashboard's line**

````diff
--- a/charts/agent-factory/files/dashboards/agent-factory.json
+++ b/charts/agent-factory/files/dashboards/agent-factory.json
@@ -1208,7 +1208,7 @@
           "id": 45,
           "type": "timeseries",
           "title": "GitHub and repository ownership",
-          "description": "1 = reachable, and 1 = the repository names this factory (FactoryGitHubUnreachable, AgentFactoryRepositoryNotOwned).",
+          "description": "1 = reachable, and 1 = the repository names this factory (FactoryGitHubUnreachable, AgentFactoryRepositoryNotOwned). The other lines are the share left of GitHub's hourly allowance (AgentFactoryGitHubAllowanceLow).",
           "gridPos": {
             "x": 8,
             "y": 122,
@@ -1231,6 +1231,11 @@
               "refId": "A",
               "legendFormat": "github up",
               "expr": "min(maku_factory_github_up)"
+            },
+            {
+              "refId": "B",
+              "legendFormat": "allowance left, {{owner}} {{resource}}",
+              "expr": "min by (owner, resource) (maku_factory_github_rate_remaining{resource=~\"core|graphql\"} / maku_factory_github_rate_limit)"
             }
           ]
         },
--- a/charts/agent-factory/files/rules/factory.yaml
+++ b/charts/agent-factory/files/rules/factory.yaml
@@ -123,6 +123,18 @@ rules:
       description: "No task advances while GitHub is unreachable, and the replicas stay Ready. Check githubstatus.com, then the App key: kubectl logs -n __NAMESPACE__ -l app.kubernetes.io/name=agent-factory --prefix | grep -i github. The loops recover by themselves when GitHub returns."
       runbook_url: "__DOCS__/operate/failures/#factory-failures"
       dashboard: "/d/agent-factory?viewPanel=45"
+  # Each owner's installation of the App has its own allowance, REST and GraphQL apart. Search's is a
+  # few requests a minute and empties by design.
+  - alert: AgentFactoryGitHubAllowanceLow
+    expr: min by (owner, resource) (maku_factory_github_rate_remaining{resource=~"core|graphql"} / maku_factory_github_rate_limit) < 0.2
+    for: 5m
+    labels:
+      severity: warning
+    annotations:
+      summary: "Under 20% of GitHub's hourly allowance is left for {{ $labels.owner }} ({{ $labels.resource }})"
+      description: "At zero, GitHub refuses the factory until the hour turns, and nothing advances on {{ $labels.owner }}'s repositories. Look for what reads more than usual: a new repository, many open pull requests, or another tool that uses the same App."
+      runbook_url: "__DOCS__/operate/failures/#factory-failures"
+      dashboard: "/d/agent-factory?viewPanel=45"
   # Leader-only gauge, hence max() and absent(). for: 1m because enforced admission already refuses
   # (503 meter_blind) once the heartbeat is 5 minutes old.
   - alert: AgentFactoryMeterBlind
````

The golden file is generated. Make it, then run the alert's test again:

```bash
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
bash charts/agent-factory/tests/monitoring.sh
```

- [ ] **Step 8: Say it in the reference**

````diff
--- a/website/content/docs/operate/failures.md
+++ b/website/content/docs/operate/failures.md
@@ -158,7 +158,8 @@ result; one that may cure itself right after install is retried from 10 s, doubl
 
 | Symptom | Cause | Fix |
 |---|---|---|
-| `maku_factory_github_up` is 0; factory loops log GitHub errors and no task advances, while the replicas stay `Ready` | GitHub is down, or the App key is refused. Readiness ignores GitHub on purpose: unready replicas would serve nothing more, and the PDB's `unhealthyPodEvictionPolicy: AlwaysAllow` (Kubernetes 1.27+) never blocks a drain either way. The gauge is 1 while any GitHub call succeeded in the last 3 minutes, on each replica, and `FactoryGitHubUnreachable` (`maku_factory_github_up == 0` for 10m) pages on it | Check GitHub's status and the App key (`agent-factory-github`); the loops recover by themselves when GitHub returns |
+| `FactoryGitHubUnreachable` fires; factory loops log GitHub errors and no task advances, while the replicas stay `Ready` | GitHub is down, or the App key is refused. Readiness ignores GitHub on purpose: unready replicas would serve nothing more, and the PDB's `unhealthyPodEvictionPolicy: AlwaysAllow` (Kubernetes 1.27+) never blocks a drain | Check GitHub's status and the App key (`agent-factory-github`); the loops recover when GitHub returns |
+| `AgentFactoryGitHubAllowanceLow` fires | Little is left of this hour's requests: a new repository, many open pull requests, or another tool on the same App | At zero, everything waits until the hour turns. If it returns, serve fewer repositories |
 | Factory `CrashLoopBackOff`; the log says `merger App key ... is missing` | The Secrets are hard prerequisites whenever any merge policy is `live` or `shadow` (deciding it reads checks through the merger): the optional mount lets the pod start, and the binary then refuses, so a missing key is a crash loop with a clear log line, no longer `ContainerCreating` | Create the `agent-factory-merger` Secret (keys `app_id`, `private_key`), or turn every class off: with none live or in shadow the key is optional and the merger fails closed. A task at the merge gate then waits for a maintainer (`merge_gate_off`) |
 | `maku_factory_intake_errors_total{source="dead-links"}` rises and no dead-links task starts | The detector's `findings.json` was malformed, out of shape (a path or URL the task may not hold, an archive that is no snapshot of its URL), or over 1 MiB and up to 4 MiB: the run pair is refused once, logged and counted. An artifact over 4 MiB is a plain read error instead: retried every minute and not counted | Fix the detector workflow; the next run pair is weighed. A run pair is weighed once, so a maintainer's re-run of a run (a new attempt) also forces a new look |
 | The factory logs `holds no "findings"` every minute for the dead-links schedule | The detector run uploaded no `findings` artifact, or it expired, or the merger App lacks `actions: read` or egress to `productionresultssa*.blob.core.windows.net` | The workflow must upload `findings.json` on every run, `[]` when clean; grant the merger App `actions: read`; allow the egress host |
--- a/website/content/docs/reference/alerts.md
+++ b/website/content/docs/reference/alerts.md
@@ -43,6 +43,7 @@ Alert rules shipped in the umbrella chart's `PrometheusRule` `maku` ([Alerts]({{
 | `AgentFactoryTaskStuck` | A task has been in a working phase over 2 h | 5 min | `kubectl get task <task> -o yaml`; the logs carry `task.id` |
 | `AgentFactoryKillSwitchEngaged` | The stop is engaged (info) | — | [The kill switch]({{< relref "/docs/operate/failures.md#escalated-tasks-and-the-kill-switch" >}}) |
 | `FactoryGitHubUnreachable` | `maku_factory_github_up == 0` | 10 min | GitHub's status and the App key (`agent-factory-github`): [below]({{< relref "/docs/operate/failures.md#factory-failures" >}}) |
+| `AgentFactoryGitHubAllowanceLow` | Under 20 % of GitHub's hourly allowance is left for an owner, REST or GraphQL | 5 min | [Factory failures]({{< relref "/docs/operate/failures.md#factory-failures" >}}) |
 | `AgentFactoryMeterBlind` | The meter has not read usage for 5 min, or never | 1 min | [Budget signals]({{< relref "/docs/operate/failures.md#budget-signals" >}}) |
 | `AgentFactoryRepositoryNotOwned` | `max by (repository) (maku_factory_repository_owned) == 0` | 20 min | The repository's `.github/maku.yaml` on its default branch: absent, unparsable, or naming another factory. A read that fails turns the gauge 0 after 15 min |
 | `AgentFactoryCoordinationRecoveryRequired` | A family has waited on its recovery over 15 min | — | [Coordination]({{< relref "/docs/operate/factory.md#coordination" >}}): act on the parent's one proposed action |
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -213,7 +213,8 @@ Exported by `maku-slack` on its ops port (`:9090`). Labels are closed sets only;
 | `maku_factory_split_children_total` | counter | `class`, `outcome`, `repository` | Parts of a split, once each when their parent ends: `landed`, `dropped`, `reverted` |
 | `maku_factory_rooms_closed_at_cap_total` | counter | `reason` | Rooms closed at the cap (below): `human_driver`, `facts_due`, `drill_unscored` (a drill task the drill runner never scored) |
 | `maku_factory_github_up` | gauge | — | 1 while any GitHub call succeeded in the last 3 minutes, per replica |
-| `maku_factory_github_rate_remaining` | gauge | — | The factory App's remaining REST rate limit |
+| `maku_factory_github_rate_remaining` | gauge | `owner`, `resource` | What is left of the factory App's GitHub allowance on one owner's installation, as GitHub's last answer said. `resource` is GitHub's name for what it limits: `core` (REST, by the hour), `graphql`, `search`, or `other`. An owner leaves it with its last repository |
+| `maku_factory_github_rate_limit` | gauge | `owner`, `resource` | The whole of that allowance |
 | `maku_factory_trace_export_abandoned_total` | counter | — | Task spans given up after the collector refused them for a day |
 | `maku_factory_repository_owned` | gauge | `repository` | 1 while the repository's `.github/maku.yaml` names this factory (`factory` in the config), per replica; 0 means no intake, schedules, API runs or merges there. A repository a config publish removes keeps its last value until the pod restarts |
 | `maku_factory_policy_load_errors_total` | counter | `repository`, `reason` | Reads of a repository's merge policy (`mergePolicies` in its `.github/maku.yaml`) that failed: `invalid`, counted at every read, so a rate shows it is still bad (a binding over a guardrail is refused alone, `GuardrailMismatch`, never the file); and, for a cut-over repository only, `unreadable` (no read yet) or `stale` (older than the fence's 15-minute window), counted at each gate pass that pauses on it |
````

- [ ] **Step 9: Commit**

```bash
git add internal/factory/forge internal/factory/fmetrics internal/app charts/agent-factory website/content/docs
git commit -m "fix(factory): measure what is left of GitHub's allowance"
```

## Task 3: Twenty repositories, and the newest is refused past them

Today the first `Repository` by name is refused when there is one too many. So adding `z-new` to a full factory drops `a-old`, which was working.

**Files:**
- Modify: `internal/factory/config/config.go`, `internal/factory/configsource/source.go`, `internal/factory/resources/assemble.go`, `internal/factory/resources/testdata/anr.yaml`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/reference/merge-policies.md`
- Test: `internal/factory/config/repositories_test.go`, `internal/factory/configsource/source_test.go`, `internal/factory/resources/assemble_test.go`

**Interfaces:**
- Consumes: `resources.Assemble`, `resources.Object`
- Produces: `config.MaxRepositories = 20`; `resources.Object.Created time.Time`, zero for an object read from a manifest

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/config/repositories_test.go
+++ b/internal/factory/config/repositories_test.go
@@ -92,15 +92,15 @@ func TestOneEntryGovernsOnlyTheUnnamed(t *testing.T) {
 }
 
 func TestBadRepositoriesFail(t *testing.T) {
-	nine := good
+	tooMany := good
 	for i := range MaxRepositories {
-		nine += entry(fmt.Sprintf("Smana/r%d", i), "Smana")
+		tooMany += entry(fmt.Sprintf("Smana/r%d", i), "Smana")
 	}
 	emptyList, _, _ := strings.Cut(good, "repositories:")
 	emptyList += "repositories: []\n"
 	sched := "    schedules: [{name: a, cron: \"0 6 * * 1\", class: review, text: fix}]\n"
 	for name, c := range map[string]struct{ raw, err string }{
-		"more than eight":  {nine, "repositories holds 9 entries, at most 8"},
+		"past the limit":   {tooMany, "this factory serves 20 repositories, its limit: 21 are listed"},
 		"a duplicate":      {twoRepos(t) + entry("smana/AI-native-ref", "Smana"), "repository smana/AI-native-ref is listed twice"},
 		"an entry unnamed": {strings.Replace(twoRepos(t), "name: Smana/ai-native-ref", "name: ''", 1), `repository "" is not owner/name`},
 		"no maintainers":   {strings.Replace(twoRepos(t), "maintainers: [Other]", "maintainers: []", 1), "Smana/ai-native-ref: maintainers is empty"},
--- a/internal/factory/configsource/source_test.go
+++ b/internal/factory/configsource/source_test.go
@@ -5,11 +5,13 @@ package configsource
 import (
 	"context"
 	"encoding/json"
+	"fmt"
 	"log/slog"
 	"os"
 	"slices"
 	"strings"
 	"testing"
+	"time"
 
 	corev1 "k8s.io/api/core/v1"
 	"k8s.io/apimachinery/pkg/api/meta"
@@ -144,6 +146,42 @@ func TestSyncAddsARepository(t *testing.T) {
 	}
 }
 
+// A repository added past the limit is refused, and every one that was served stays.
+func TestSyncPastTheLimitKeepsWhatIsServed(t *testing.T) {
+	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
+	objs := servedObjs(t, "m00", "Smana/m00", 1, 1)
+	objs[0].SetCreationTimestamp(metav1.NewTime(first))
+	for i := range config.MaxRepositories - 2 { // the file holds one, and m00 is there
+		r := servedObjs(t, fmt.Sprintf("m%02d", i+1), fmt.Sprintf("Smana/m%02d", i+1), 1, 1)[0]
+		r.SetCreationTimestamp(metav1.NewTime(first))
+		objs = append(objs, r)
+	}
+	s, c := source(t, objs...)
+	if err := s.Sync(t.Context()); err != nil {
+		t.Fatal(err)
+	}
+	served := s.Live.Current().Repos()
+	if len(served) != config.MaxRepositories {
+		t.Fatalf("%d repositories are served, want %d", len(served), config.MaxRepositories)
+	}
+	added := servedObjs(t, "z-new", "Smana/z-new", 1, 1)[0]
+	added.SetCreationTimestamp(metav1.NewTime(first.AddDate(0, 0, 9)))
+	if err := c.Create(t.Context(), added); err != nil {
+		t.Fatal(err)
+	}
+	for range 2 {
+		if err := s.Sync(t.Context()); err != nil {
+			t.Fatal(err)
+		}
+		if o := outcome(t, s, resources.KindRepository, "z-new"); o.Accepted || !strings.Contains(o.Message, "its limit") {
+			t.Fatalf("the new repository: %+v", o)
+		}
+		if got := s.Live.Current().Repos(); len(got) != len(served) || s.Live.Current().RepositoryFor("Smana/m00") == nil {
+			t.Fatalf("%d repositories are served after the new one, want the %d of before", len(got), len(served))
+		}
+	}
+}
+
 func TestSyncKeepsTheLastGoodVersion(t *testing.T) {
 	ctx := t.Context()
 	s, c := source(t, servedObjs(t, "other", "Smana/Other", 1, 1)...)
--- a/internal/factory/resources/assemble_test.go
+++ b/internal/factory/resources/assemble_test.go
@@ -4,9 +4,11 @@ package resources
 
 import (
 	"errors"
+	"fmt"
 	"os"
 	"strings"
 	"testing"
+	"time"
 
 	"sigs.k8s.io/yaml"
 
@@ -572,3 +574,32 @@ spec:
 		})
 	})
 }
+
+// A factory serves config.MaxRepositories. Past them the ones added last are refused, whatever their
+// names: a repository already served never pays for a new one.
+func TestAssemblePastTheLimitRefusesTheNewestRepositories(t *testing.T) {
+	var objs []Object
+	add := func(name string, day int) {
+		o := served(t, name, "Smana/"+name)
+		o.Created = time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)
+		objs = append(objs, o)
+	}
+	add("a-latest", 21)
+	add("z-late", 20)
+	for i := range config.MaxRepositories - 1 { // the file holds one
+		add(fmt.Sprintf("m%02d", i), 1)
+	}
+	r, err := Assemble(file(t), with(t, objs...))
+	if err != nil {
+		t.Fatal(err)
+	}
+	if len(r.Refused) != 2 || len(r.Config.Repos()) != config.MaxRepositories {
+		t.Fatalf("%d repositories are served, and refused are %+v", len(r.Config.Repos()), r.Refused)
+	}
+	for _, name := range []string{"a-latest", "z-late"} {
+		x := refusal(r, KindRepository, name)
+		if want := fmt.Sprintf("this factory serves %d repositories, its limit", config.MaxRepositories); x == nil || x.Reason != v1alpha1.ReasonInvalid || !strings.Contains(x.Message, want) {
+			t.Fatalf("%s is refused with %+v, want %q", name, x, want)
+		}
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
go test ./internal/factory/config ./internal/factory/configsource ./internal/factory/resources -run 'PastTheLimit|TestBadRepositoriesFail' -count=1
```

Expected: `config` fails with `repositories holds 9 entries, at most 8 (v2 D1), want one naming "this factory serves 20 repositories, its limit: 21 are listed"`, and `resources` does not build (`o.Created undefined`).

- [ ] **Step 3: Raise the limit, and blame the newest first**

````diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -426,7 +426,7 @@ func (c *Config) validateRunTokens(bad func(string, ...any)) {
 
 // MaxRepositories bounds repositories (v2 D1): a repository metric label keeps at most this many
 // values, and every entry is polled on the GitHub budget the whole factory shares.
-const MaxRepositories = 8
+const MaxRepositories = 20
 
 // Repository is one repository the factory works on, with the settings that are its own (v2 D2).
 type Repository struct {
@@ -2349,7 +2349,7 @@ func (c *Config) Validate() error {
 	case len(rs) == 0:
 		bad("repositories is empty: the factory has no repository to work on")
 	case len(rs) > MaxRepositories:
-		bad("repositories holds %d entries, at most %d (v2 D1)", len(rs), MaxRepositories)
+		bad("this factory serves %d repositories, its limit: %d are listed", MaxRepositories, len(rs))
 	}
 	seenRepo, seenSchedule := map[string]bool{}, map[string]bool{}
 	for i := range rs {
--- a/internal/factory/configsource/source.go
+++ b/internal/factory/configsource/source.go
@@ -626,7 +626,8 @@ func (s *Source) list(ctx context.Context) ([]resources.Object, error) {
 			if spec == nil {
 				spec = map[string]any{}
 			}
-			objs = append(objs, resources.Object{Kind: kind, Name: u.GetName(), Namespace: s.Namespace, Generation: u.GetGeneration(), Spec: spec,
+			objs = append(objs, resources.Object{Kind: kind, Name: u.GetName(), Namespace: s.Namespace, Generation: u.GetGeneration(),
+				Created: u.GetCreationTimestamp().Time, Spec: spec,
 				Catalog: (kind == resources.KindMergePolicy || kind == resources.KindRoutine) && u.GetLabels()[v1alpha1.LabelCatalog] == "true"})
 		}
 	}
--- a/internal/factory/resources/assemble.go
+++ b/internal/factory/resources/assemble.go
@@ -17,6 +17,7 @@ import (
 	"regexp"
 	"slices"
 	"strings"
+	"time"
 
 	"sigs.k8s.io/yaml"
 
@@ -44,7 +45,9 @@ type Object struct {
 	// the factory's namespace (plan 2), so every object it passes is in that namespace.
 	Namespace  string
 	Generation int64
-	Spec       map[string]any
+	// Created is when the cluster got the object; zero for one read from a manifest.
+	Created time.Time
+	Spec    map[string]any
 	// Catalog is a MergePolicy or Routine labelled v1alpha1.LabelCatalog "true": an unbound
 	// catalog MergePolicy evaluates in shadow (MR2); an unbound catalog Routine stays inert (UP2).
 	Catalog bool
@@ -97,8 +100,8 @@ func (c candidate) object() Object {
 // Assemble builds the factory's config from the file and the objects (factory resources D5, D8, D15).
 //
 // When the file and the candidate set do not parse together, culprits are removed greedily: the
-// first candidate (Repositories by name, then the Factory) whose removal makes the rest parse is
-// refused Invalid with the current error; when none does, the first whose removal changes Parse's
+// first candidate (Repositories from the one added last, then the Factory) whose removal makes the rest
+// parse is refused Invalid with the current error; when none does, the first whose removal changes Parse's
 // error is (two culprits). The search starts again on what is left, at most once per candidate.
 // When no removal changes anything, the whole set is refused. An error whose every line names, as
 // not listed, a repository whose Repository was refused before Parse blames no candidate: it
@@ -177,7 +180,7 @@ func Assemble(file []byte, objs []Object, opts ...Options) (Result, error) {
 		// every old one, so it is never blamed for a bad Factory (#448).
 		culprit, dropped, changed := -1, -1, -1
 		curLines := errLines(cur)
-		for i := range set {
+		for _, i := range newestFirst(set) {
 			_, _, _, e := tryParse(slices.Concat(set[:i:i], set[i+1:]))
 			if e == nil {
 				culprit = i
@@ -253,6 +256,24 @@ func Assemble(file []byte, objs []Object, opts ...Options) (Result, error) {
 	return res, err
 }
 
+// newestFirst is the order set's candidates are blamed in: the Repositories from the one added last, so
+// that one already served never pays for one just added, then the Factory. Those with no creation time,
+// read from manifests, go by name.
+func newestFirst(set []candidate) []int {
+	order := make([]int, len(set))
+	for i := range order {
+		order[i] = i
+	}
+	slices.SortStableFunc(order, func(a, b int) int {
+		x, y := set[a].repo, set[b].repo
+		if x == nil || y == nil {
+			return boolInt(x == nil) - boolInt(y == nil)
+		}
+		return y.Created.Compare(x.Created)
+	})
+	return order
+}
+
 // errLines are the lines of Parse's joined error, the "config: " prefix of the first one removed:
 // it is on whichever line comes first, so it would make one error's line differ from itself.
 func errLines(msg string) []string {
````

- [ ] **Step 4: Say it in the reference**

````diff
--- a/internal/factory/resources/testdata/anr.yaml
+++ b/internal/factory/resources/testdata/anr.yaml
@@ -15,7 +15,7 @@ workflows:
   plain: {}
   checked: {checks: true}
   adopted-none: {template: none}
-# One entry per repository (at most 8); api.repositories is derived from the names.
+# One entry per repository (at most 20); api.repositories is derived from the names.
 repositories:
   - name: Smana/cloud-native-ref
     maintainers: [Smana]
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -29,7 +29,7 @@ human-authored pull request changes it. Source: `internal/factory/config/config.
 | Key | Holds | Default |
 |---|---|---|
 | `factory` | This factory's name, a DNS label such as `prod`: a repository is acted on only while its `.github/maku.yaml` gives it | Required |
-| `repositories` | At most 8 entries, one per repository, names unique (case-insensitive); see the entry table below | Required |
+| `repositories` | At most 20 entries, one per repository, names unique (case-insensitive); see the entry table below | Required |
 | `control` | `{repository, issue}`: the issue whose `factory/stop` is the global stop, on a listed repository | `issue` 0: none |
 | `intake.overlap` | `{mode, scoperEnforcement}`: [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}}) for issue, sponsored API and scheduled Tasks. `mode` is `off`, `shadow` or `enforce` (a bare YAML `off` reads as the string); `scoperEnforcement` independently selects scoper-confirmed refusal in `enforce` only. Unknown or duplicated keys are refused | `mode: off`, `scoperEnforcement: false` |
 | `factoryLogin`, `agentsLogin` | The factory App's login (narration) and the agents App's (pull requests) | Required |
--- a/website/content/docs/reference/merge-policies.md
+++ b/website/content/docs/reference/merge-policies.md
@@ -1411,6 +1411,7 @@ after a restart no refused binding serves a last resolved policy. A repository's
 | `Unbounded` | a binding | Bound `live` or `shadow`, the policy resolved with it has neither `allowedFiles` nor a `diffShape` (`docs-links` has its shape built in) | Set `allowedFiles` on the policy or the binding, or a `diffShape` |
 | `AmbiguousAdoption` | a binding | Two adopted bindings of one shape share a login and an overlapping branch prefix; the later in the list is refused and keeps no last policy | Narrow or unbind one |
 | `Invalid` | a binding, a policy | The resolved policy, or the policy alone, fails the class rules. One of them: a `live` policy's name has at most 30 characters | The message names the rule |
+| `Invalid` | a `Repository` | The message says "this factory serves 20 repositories, its limit". The one whose object is the newest is refused, and the others stay. When a cluster is rebuilt from Git, every object is new, so it can be a repository you added long ago | Remove a repository, or give this one to a second factory |
 | `DefinedTwice` | a `Repository` | The config file also defines the repository | Remove it from one of the two |
 
 The per-repository shape (`spec.repositoryRef`, `classes` and `merge` on one `MergePolicy` per
````

- [ ] **Step 5: See the three packages pass**

```bash
go test ./internal/factory/config ./internal/factory/configsource ./internal/factory/resources -count=1
```

- [ ] **Step 6: Commit**

```bash
git add internal/factory/config internal/factory/configsource internal/factory/resources website/content/docs/reference
git commit -m "fix(factory): serve twenty repositories, and refuse the newest past them"
```

## Task 4: The gate and the pull request

- [ ] **Step 1: Run the gate**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0. Docker must run, for the store tests.

- [ ] **Step 2: Open the pull request**

Title: `fix: serve twenty repositories, and never drop one for a new one`

Description:

> A factory served at most 8 repositories. Adding a ninth could stop one that was working, because the one refused was the first by name.
>
> - The newest one is now refused, and it says "this factory serves 20 repositories, its limit". Those already served stay.
> - The limit goes from 8 to 20. To make room for it, a read of GitHub that finds nothing new no longer counts against the App's hourly allowance.
> - `maku_factory_github_rate_remaining` was documented and never set. It is now set, with the labels `owner` and `resource`, and with `maku_factory_github_rate_limit` beside it. The alert `AgentFactoryGitHubAllowanceLow` fires under 20 %.

- [ ] **Step 3: Read it back on a live factory**

After the deploy, compare one hour before and one hour after:

```promql
min by (owner, resource) (maku_factory_github_rate_remaining / maku_factory_github_rate_limit)
```

The numbers in the spec (252 requests an hour for an idle repository) are an estimate from the code. This query gives the real ones. Do it before you add a ninth repository.

## Deviations and choices

| Point | What the plan does |
|---|---|
| A list of several pages | It is never kept, so it costs what it costs today. Only an issue with 100 comments or more is in that case |
| What one connection keeps | 1 MiB for one answer and 4 MiB in all. Past that, everything is dropped and read again. Twenty repositories keep at most 80 MiB, and the reference platform gives the factory 2 GiB |
| The merger's App and the publisher's | Not measured: each has its own allowance and makes few requests |
| `search` in the alert | Left out. GitHub allows a few searches a minute, and that empties by design. The gauge has it |
| The labels of `maku_factory_github_rate_remaining` | `owner` and `resource` are new. No dashboard or alert used the metric, since it had no value |
| Repositories in the config file | They have no creation time. The file itself is refused when it lists too many, as today |
| Two repositories added in the same second | The first by name is refused, as today |
| A cluster rebuilt from Git | Each `Repository` is a new object there, so past the limit the newest can be one you added long ago. The reference says so. Nothing in a manifest says when a repository was first added |
| All routines share one ConfigMap (1 MiB) | A routine with a full history takes 14 KiB, so it holds about 70 of them. That bound is there today and does not move. Three routines with a full history in each of 20 repositories still fit |
