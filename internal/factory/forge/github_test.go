// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/httpx"
)

const prJSON = `{"data":{"repository":{"pullRequest":{
 "id":"PR_kwDO1","number":12,"url":"https://github.com/Smana/demo/pull/12","title":"docs: fix a link","state":"OPEN","isDraft":false,"additions":18,"deletions":7,
 "baseRefName":"main","headRefName":"agent/3buqdlot","headRefOid":"abc123","isCrossRepository":false,
 "author":{"__typename":"Bot","login":"ogenki-agents"},
 "mergedBy":null,"mergeCommit":null,"autoMergeRequest":null,
 "labels":{"nodes":[{"name":"factory/class:docs-links"}]},
 "reviews":{"nodes":[{"databaseId":901,"state":"CHANGES_REQUESTED","body":"Use the relative link.","submittedAt":"2026-09-27T10:00:00Z",
   "author":{"__typename":"User","login":"Smana"},"comments":{"nodes":[{"path":"docs/a.md","line":3,"body":"here"}]}}]},
 "comments":{"nodes":[{"databaseId":55,"body":"/factory retry","createdAt":"2026-09-27T10:05:00Z","lastEditedAt":null,"author":{"__typename":"User","login":"Smana"}},
   {"databaseId":56,"body":"/factory retry","createdAt":"2026-09-27T10:06:00Z","lastEditedAt":"2026-09-27T10:07:00Z","author":{"__typename":"User","login":"Smana"}}]},
 "commits":{"nodes":[{"commit":{"message":"docs: fix a link\n\nAgent-Run: 7f3cq2xz","committedDate":"2026-09-27T09:58:00Z"}}]}}}}}`

const issueJSON = `{"data":{"repository":{"issue":{"number":7,"url":"https://github.com/Smana/demo/issues/7",
 "title":"Fix the link","body":"The link in docs/a.md is broken.","state":"OPEN","lastEditedAt":null,
 "author":{"__typename":"User","login":"dev1"},"authorAssociation":"CONTRIBUTOR",
 "labels":{"nodes":[{"name":"factory/ready"}]},
 "timelineItems":{"nodes":[{"createdAt":"2026-09-27T09:04:00Z"}]}}}}}`

// The two sides of docs/a.md the Files test reads (task 7.2, R52).
const (
	aBase = "see [the guide](docs/old.md).\n"
	aHead = "see [the guide](docs/new.md).\n"
)

// cloud-native-ref#2515: the PR retargets one link in docs/b.md; after its branch was cut, main
// took another PR's change to the same file. Main's tip is not what the PR changes.
const (
	bFork = "see [the guide](docs/old.md).\n\n    url: http://a\n"
	bTip  = "see [the guide](docs/old.md).\n\n    url: http://b\n"
	bHead = "see [the guide](docs/new.md).\n\n    url: http://a\n"
)

// R51's orphan scan: the newest-100 window GitHub returns, a mix of `agent/` and other heads.
// The connection takes no headRefPrefix, so the filtering is client-side; `agents/` and
// `my-agent/` must not slip through a loose match.
const agentPullsJSON = `{"data":{"repository":{"pullRequests":{"nodes":[
 {"number":34,"headRefName":"main","headRepository":{"owner":{"login":"Smana"},"name":"demo"},
  "labels":{"nodes":[{"name":"bug"}]}},
 {"number":31,"headRefName":"agent/3buqdlot","headRepository":{"owner":{"login":"Smana"},"name":"demo"},
  "labels":{"nodes":[{"name":"factory/class:docs-links"}]}},
 {"number":35,"headRefName":"agents/not-mine","headRepository":{"owner":{"login":"Smana"},"name":"demo"}},
 {"number":32,"headRefName":"agent/forkedit","headRepository":{"owner":{"login":"someone"},"name":"demo"}},
 {"number":36,"headRefName":"my-agent/looks-close","headRepository":{"owner":{"login":"Smana"},"name":"demo"}},
 {"number":33,"headRefName":"agent/gonesome","headRepository":null,
  "labels":{"nodes":[{"name":"factory/class:review"}]}}]}}}}`

// The breaker's ledger read (v2 D1): pull requests carrying one label, newest first.
const labelledJSON = `{"data":{"repository":{"pullRequests":{"nodes":[
 {"number":41,"state":"MERGED","mergedAt":"2026-10-15T09:00:00Z","labels":{"nodes":[{"name":"factory/revert-of:#9"},{"name":"factory/drill"}]}},
 {"number":40,"state":"OPEN","mergedAt":null}]}}}}`

// The follow-up reads: merged pull requests found by search, a bot author without its suffix.
const mergedJSON = `{"data":{"search":{"nodes":[
 {"number":51,"author":{"__typename":"Bot","login":"renovate"},"headRefName":"renovate/x","title":"chore(deps): bump x",
  "mergedAt":"2026-10-17T08:00:00Z","commits":{"totalCount":3},
  "mergeCommit":{"oid":"m51","parents":{"nodes":[{"associatedPullRequests":{"nodes":[{"number":51}]}}]}},"labels":{"nodes":[{"name":"factory/merged:deps-patch"},{"name":"dependencies"}]}},
 {"number":52,"author":{"__typename":"User","login":"Smana"},"headRefName":"fix/y","title":"fix: y",
  "mergedAt":"2026-10-18T08:00:00Z","commits":{"totalCount":1},"mergeCommit":null,"labels":{"nodes":[]}}]}}}`

const blameJSON = `{"data":{"repository":{"object":{"parents":{"nodes":[{"blame":{"ranges":[
 {"startingLine":1,"endingLine":9,"commit":{"oid":"aaa"}},{"startingLine":10,"endingLine":12,"commit":{"oid":"bbb"}}]}}]}}}}}`

const eventsJSON = `[
 {"event":"labeled","label":{"name":"factory/ready"},"actor":{"login":"someone"},"created_at":"2026-09-27T09:00:00Z"},
 {"event":"labeled","label":{"name":"bug"},"actor":{"login":"Smana"},"created_at":"2026-09-27T09:01:00Z"},
 {"event":"unlabeled","label":{"name":"factory/ready"},"actor":{"login":"ogenki-agent-factory[bot]"},"created_at":"2026-09-27T09:02:00Z"},
 {"event":"labeled","label":{"name":"factory/ready"},"actor":{"login":"Smana"},"created_at":"2026-09-27T09:03:00Z"}]`

const appID = "123456"

// rollupJSON is the merger's one-query read of a head commit (task 7.1, R16): three check runs
// in three states and one policy-bot commit status whose creator is a Bot.
const rollupJSON = `{"data":{"repository":{"pullRequest":{"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[
   {"__typename":"CheckRun","name":"Pre-commit checks","status":"COMPLETED","conclusion":"SUCCESS","completedAt":"2026-09-27T09:30:00Z","checkSuite":{"app":{"databaseId":15368}}},
   {"__typename":"CheckRun","name":"Kubernetes validation","status":"IN_PROGRESS","conclusion":null},
   {"__typename":"CheckRun","name":"Security scanning","status":"COMPLETED","conclusion":"FAILURE","title":"  2 high findings in   go.sum "},
   {"__typename":"CheckRun","name":"External links","status":"COMPLETED","conclusion":"SKIPPED","checkSuite":{"app":{"databaseId":15368}}},
   {"__typename":"StatusContext","context":"policy-bot: main","state":"PENDING","creator":{"__typename":"Bot","login":"ogenki-merge-gate"}}
 ]}}}}]}}}}}`

// fakeGitHub is GitHub for one App installed on Smana/demo: it verifies the App JWT with the
// current public key, mints installation tokens, and serves the REST and GraphQL calls only to
// a request carrying the current token.
type fakeGitHub struct {
	t         *testing.T
	srv       *httptest.Server
	mu        sync.Mutex
	pub       *rsa.PublicKey
	token     string
	mints     int
	repoReply string // the repository document GET /repos/Smana/demo answers; "500" fails
	ttl       time.Duration
	now       func() time.Time
	calls     []string
	bodies    []string // the POST /graphql bodies, in order
	// records answers the promotion-evidence searches (records.go) by query and cursor.
	records func(q string, after any) string
	// older is how many comments a pull request has before the ones a search returns.
	older int
	// mergeReply: every mergePullRequest answers 200 with it (F-1).
	mergeReply string
	open       []string                         // the open pull requests GET /pulls lists (state=open, no head filter)
	openPages  int                              // above 0: GET /pulls answers full pages, with a next link through page openPages
	openListed int                              // GET /pulls (state=open) calls
	revertN    int                              // revertPullRequest calls
	loseRevert bool                             // the next revertPullRequest opens the revert, then answers 502
	revertHead string                           // the branch revertPullRequest opens; "" opens none in the list
	mint       func(w http.ResponseWriter) bool // overrides the mint reply when it returns true
	// TW4: the scope the next mint must request; every other request gets GitHub's refusal.
	// perms records each minted body's scope, in order, so a test can pin it per connection.
	wantPerms map[string]string
	perms     []map[string]string
	head      string            // the default branch's head commit, "" a 404
	steer     map[string]string // default-branch steering notes by path; "!" fails the read
	// atCommit is a file at an exact commit, keyed "<sha>:<path>", in steer's body shapes.
	atCommit map[string]string
	// extra is more REST GETs than the snapshot serves, one read's test at a time: the body by
	// path. A path no test added is GitHub's 404; extraQueries records their query strings.
	extra        map[string]string
	extraQueries []string
}

// serveContents answers a contents read of p with body's shape: "big", "dir", "symlink",
// "submodule", "linked", "denied", "!" and absent are the unreadable or failing shapes; any other
// body is the file.
func serveContents(w http.ResponseWriter, p, body string, ok bool) {
	switch {
	case body == "big":
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "x.md", "path": p, "type": "file", "sha": "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			"encoding": "none", "size": 2 << 20, "content": ""})
	case body == "dir":
		_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "x.md", "path": p + "/x.md", "type": "file"}})
	case strings.HasPrefix(body, "tree:"): // a directory's entries, by path
		entries := []map[string]any{}
		for _, e := range strings.Fields(strings.TrimPrefix(body, "tree:")) {
			entries = append(entries, map[string]any{"name": filepath.Base(e), "path": e, "type": "file"})
		}
		_ = json.NewEncoder(w).Encode(entries)
	case body == "cut": // fewer bytes than the size says
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "x.yaml", "path": p, "type": "file", "sha": "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			"encoding": "base64", "size": 80, "content": base64.StdEncoding.EncodeToString([]byte("factory: aws-0\n"))})
	case body == "symlink" || body == "submodule":
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "x.md", "path": p, "type": body, "sha": "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			"size": 12, "target": "../elsewhere.md"})
	case body == "linked":
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "other.md", "path": "docs/other.md", "type": "file", "sha": "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			"encoding": "base64", "size": 2, "content": base64.StdEncoding.EncodeToString([]byte("x\n"))})
	case body == "denied":
		http.Error(w, `{"message":"Forbidden"}`, http.StatusForbidden)
	case !ok:
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	case body == "!":
		http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "x.md", "path": p, "type": "file", "sha": "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f",
			"encoding": "base64", "size": len(body), "content": base64.StdEncoding.EncodeToString([]byte(body))})
	}
}

// openPull is one open pull request as GET /pulls lists it, on this repository.
func openPull(n int, nodeID, author, head string) string {
	return fmt.Sprintf(`{"number":%d,"node_id":%q,"html_url":"https://github.com/Smana/demo/pull/%d","user":{"login":%q},`+
		`"head":{"ref":%q,"sha":"h%d","repo":{"full_name":"Smana/demo"}},"base":{"ref":"main","repo":{"full_name":"Smana/demo"}}}`,
		n, nodeID, n, author, head, n)
}

// openPullLabelled is openPull with the labels GET /pulls carries.
func openPullLabelled(n int, nodeID, author, head string, labels ...string) string {
	ls := make([]string, 0, len(labels))
	for _, l := range labels {
		ls = append(ls, fmt.Sprintf(`{"name":%q}`, l))
	}
	p := openPull(n, nodeID, author, head)
	return strings.TrimSuffix(p, "}") + `,"labels":[` + strings.Join(ls, ",") + `]}`
}

func (g *fakeGitHub) addOpen(p string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.open = append(g.open, p)
}

// loseRevertAnswer makes the next revertPullRequest open its pull request on head, then fail (F-11).
func (g *fakeGitHub) loseRevertAnswer(head string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loseRevert, g.revertHead = true, head
}

func (g *fakeGitHub) revertCalls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.revertN
}

func (g *fakeGitHub) setWantPerms(p map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.wantPerms = p
}

// mintedPerms are the permission maps of the mints served so far, in order.
func (g *fakeGitHub) mintedPerms() []map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.perms)
}

func newFakeGitHub(t *testing.T, pub *rsa.PublicKey, now func() time.Time) *fakeGitHub {
	g := &fakeGitHub{t: t, pub: pub, ttl: time.Hour, now: now, wantPerms: permissions()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/Smana/demo/installation", func(w http.ResponseWriter, r *http.Request) {
		if !g.appJWT(r) {
			http.Error(w, "bad JWT", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"id":42}`)
	})
	mux.HandleFunc("GET /repos/Smana/other/installation", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	mux.HandleFunc("GET /repos/Smana/zero/installation", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":0}`)
	})
	mux.HandleFunc("POST /app/installations/42/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		if !g.appJWT(r) {
			http.Error(w, "bad JWT", http.StatusUnauthorized)
			return
		}
		var in struct {
			Repositories []string          `json:"repositories"`
			Permissions  map[string]string `json:"permissions"`
		}
		g.mu.Lock()
		want := g.wantPerms
		g.mu.Unlock()
		// GitHub 422s a token asking beyond the App's installation scope; so does this.
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Repositories) != 1 || in.Repositories[0] != "demo" ||
			!maps.Equal(in.Permissions, want) {
			http.Error(w, `{"message":"Unprocessable Entity"}`, http.StatusUnprocessableEntity)
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.mint != nil && g.mint(w) {
			return
		}
		g.perms = append(g.perms, maps.Clone(in.Permissions))
		g.mints++
		g.token = "ghs_" + strings.Repeat("x", g.mints)
		_ = json.NewEncoder(w).Encode(map[string]any{"token": g.token, "expires_at": g.now().Add(g.ttl).Format(time.RFC3339)})
	})
	mux.HandleFunc("POST /graphql", g.authed(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.bodies = append(g.bodies, string(b))
		g.mu.Unlock()
		// The merger's rollup and mutations (task 7.1), routed before the snapshot tests:
		// the rollup query also selects pullRequest(number: $number).
		switch {
		case strings.Contains(string(b), "statusCheckRollup"):
			_, _ = io.WriteString(w, rollupJSON)
			return
		case strings.Contains(string(b), "mergePullRequest(input"):
			g.mu.Lock()
			reply := g.mergeReply
			g.mu.Unlock()
			if reply != "" {
				_, _ = io.WriteString(w, reply)
				return
			}
			switch {
			case strings.Contains(string(b), `"expectedHeadOid":"def456"`):
				w.WriteHeader(http.StatusConflict) // GitHub checks the head at merge time (R52)
				_, _ = io.WriteString(w, `{"errors":[{"message":"Head sha does not match expected"}]}`)
			case strings.Contains(string(b), `"expectedHeadOid":"text409"`):
				// 200 with GraphQL errors whose text mentions a status: not a conflict.
				_, _ = io.WriteString(w, `{"errors":[{"message":"build 4095 of 405 failed with 409 files"}]}`)
			case strings.Contains(string(b), `"expectedHeadOid":"blocked"`):
				w.WriteHeader(http.StatusMethodNotAllowed)
				_, _ = io.WriteString(w, `{"errors":[{"message":"Merge pull request not allowed"}]}`)
			default:
				_, _ = io.WriteString(w, `{"data":{"mergePullRequest":{"clientMutationId":null}}}`)
			}
			return
		case strings.Contains(string(b), "revertPullRequest"):
			g.mu.Lock()
			g.revertN++
			lose := g.loseRevert
			g.loseRevert = false
			if g.revertHead != "" { // GitHub opened it, whatever becomes of the answer
				g.open = append(g.open, openPull(13, "PR_rev", "ogenki-agent-merger[bot]", g.revertHead))
			}
			g.mu.Unlock()
			if lose {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = io.WriteString(w, `{"data":{"revertPullRequest":{"revertPullRequest":{"id":"PR_rev","number":13,"url":"https://github.com/Smana/demo/pull/13"}}}}`)
			return
		case strings.Contains(string(b), "enablePullRequestAutoMerge"):
			_, _ = io.WriteString(w, `{"data":{"enablePullRequestAutoMerge":{"clientMutationId":null}}}`)
			return
		case strings.Contains(string(b), "disablePullRequestAutoMerge"):
			_, _ = io.WriteString(w, `{"data":{"disablePullRequestAutoMerge":{"clientMutationId":null}}}`)
			return
		}
		switch {
		case strings.Contains(string(b), "timeline: timelineItems") && strings.Contains(string(b), "pullRequest(number: $number)"):
			_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"number":40,"state":"MERGED","mergedAt":"2026-10-04T00:00:00Z","timeline":{"nodes":[`+
				`{"__typename":"LabeledEvent","createdAt":"2026-10-04T00:00:00Z","actor":{"__typename":"Bot","login":"ogenki-agent-merger"},"label":{"name":"factory/follow-up-of:#9"}},`+
				`{"__typename":"UnlabeledEvent","createdAt":"2026-10-05T00:00:00Z","actor":{"__typename":"User","login":"someone"},"label":{"name":"factory/follow-up-of:#9"}}]}}}}}`)
		case strings.Contains(string(b), "comments(last: 100, before: $before)"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			cursor, _ := in.Variables["before"].(string)
			end, _ := strconv.Atoi(cursor) // the comments up to end
			var cs []string
			first := max(end-99, 1)
			for id := first; id <= end; id++ {
				cs = append(cs, fmt.Sprintf(`{"id":"IC_%d","author":{"__typename":"User","login":"Smana"},"createdAt":"2026-10-01T00:00:00Z","body":"c%d",`+
					`"lastEditedAt":"2026-10-02T00:00:00Z","editor":{"__typename":"User","login":"Smana"}}`, id, id))
			}
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"pullRequest":{"comments":{"nodes":[%s],"pageInfo":{"hasPreviousPage":%t,"startCursor":"%d"}}}}}}`,
				strings.Join(cs, ","), first > 1, first-1)
		case strings.Contains(string(b), "... on IssueComment"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			switch in.Variables["id"] {
			case "IC_forged":
				if !strings.Contains(string(b), "userContentEdits") {
					_, _ = io.WriteString(w, `{"data":{"node":{"lastEditedAt":"2026-10-02T00:00:00Z","editor":{"__typename":"User","login":"mallory"}}}}`)
					return
				}
				_, _ = io.WriteString(w, `{"data":{"node":{"userContentEdits":{"nodes":[`+
					`{"editedAt":"2026-10-02T00:00:00Z","editor":{"__typename":"User","login":"mallory"},"diff":"forged"},`+
					`{"editedAt":"2026-10-01T00:00:00Z","editor":{"__typename":"Bot","login":"ogenki-agent-factory"},"diff":"posted"}]}}}}`)
			case "IC_never":
				_, _ = io.WriteString(w, `{"data":{"node":{"lastEditedAt":null,"editor":null}}}`)
			default:
				_, _ = io.WriteString(w, `{"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a node"}]}`)
			}
		case strings.Contains(string(b), "userContentEdits(first: 100){"):
			_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"userContentEdits":{"nodes":[`+
				`{"editedAt":"2026-10-03T00:00:00Z","editor":{"__typename":"Bot","login":"ogenki-agents"},"diff":""},`+
				`{"editedAt":"2026-10-02T00:00:00Z","editor":null,"diff":null},`+
				`{"editedAt":"2026-10-01T00:00:00Z","editor":{"__typename":"User","login":"Smana"},"diff":"Reverts Smana/demo#21"}]}}}}}`)
		case strings.Contains(string(b), "... on Comment"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			page := func(next bool, cursor string, edits ...string) string {
				return fmt.Sprintf(`{"data":{"node":{"userContentEdits":{"pageInfo":{"hasNextPage":%t,"endCursor":%q},"nodes":[%s]}}}}`,
					next, cursor, strings.Join(edits, ","))
			}
			edit := func(at, typ, login string) string {
				if typ == "" { // an account since deleted: GitHub names no editor
					return fmt.Sprintf(`{"editedAt":%q,"editor":null}`, at)
				}
				return fmt.Sprintf(`{"editedAt":%q,"editor":{"__typename":%q,"login":%q}}`, at, typ, login)
			}
			switch after, _ := in.Variables["after"].(string); in.Variables["id"] {
			case "PR_paged": // two pages, newest first
				if after == "" {
					_, _ = io.WriteString(w, page(true, "c1", edit("2026-10-16T10:02:00Z", "User", "smana")))
				} else {
					_, _ = io.WriteString(w, page(false, "c2", edit("2026-10-16T10:01:00Z", "Bot", "ogenki-agents"),
						edit("2026-10-16T10:00:00Z", "", "")))
				}
			case "IC_endless": // more pages than the cap
				_, _ = io.WriteString(w, page(true, after+"x", edit("2026-10-16T10:00:00Z", "User", "smana")))
			case "IC_never":
				_, _ = io.WriteString(w, page(false, ""))
			default:
				_, _ = io.WriteString(w, `{"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a node"}]}`)
			}
			return
		case g.records != nil && strings.Contains(string(b), "search(type: $type"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			q, _ := in.Variables["q"].(string)
			_, _ = io.WriteString(w, g.records(q, in.Variables["after"]))
			return
		case strings.Contains(string(b), "search(type: ISSUE"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			q, _ := in.Variables["q"].(string)
			if strings.Contains(q, "merged:>=2020-01-01") || strings.Contains(q, "merged:2020-01-01") { // a window of 100: the search may hold more
				var ns []string
				for i := range 100 {
					ns = append(ns, fmt.Sprintf(`{"number":%d,"headRefName":"x","title":"t","mergedAt":"2026-10-16T10:00:00Z"}`, i+1))
				}
				_, _ = io.WriteString(w, `{"data":{"search":{"nodes":[`+strings.Join(ns, ",")+`]}}}`)
				return
			}
			if strings.Contains(q, "merged:>=2021-01-01") { // a pull request with more labels than were read
				_, _ = io.WriteString(w, `{"data":{"search":{"nodes":[{"number":9,"headRefName":"x","title":"t",`+
					`"labels":{"nodes":[{"name":"a"}],"pageInfo":{"hasNextPage":true}}}]}}}`)
				return
			}
			_, _ = io.WriteString(w, mergedJSON)
			return
		case strings.Contains(string(b), "blame(path:"):
			var in struct{ Variables map[string]any }
			_ = json.Unmarshal(b, &in)
			switch in.Variables["path"] {
			case "gone.yaml": // blame null
				_, _ = io.WriteString(w, `{"data":{"repository":{"object":{"parents":{"nodes":[{"blame":null}]}}}}}`)
			case "boom.yaml":
				_, _ = io.WriteString(w, `{"errors":[{"message":"Something went wrong"}]}`)
			case "missing.yaml":
				_, _ = io.WriteString(w, `{"errors":[{"type":"NOT_FOUND","message":"No such path in tree: missing.yaml"}]}`)
			default:
				_, _ = io.WriteString(w, blameJSON)
			}
			return
		}
		if strings.Contains(string(b), "pullRequests(labels: $labels") {
			_, _ = io.WriteString(w, labelledJSON)
			return
		}
		if strings.Contains(string(b), "pullRequests(") {
			if strings.Contains(string(b), "headRefPrefix") || !strings.Contains(string(b), "states: [OPEN]") {
				g.t.Errorf("the orphan scan must not send headRefPrefix (GitHub rejects it on the pullRequests connection) and must keep states: [OPEN]: %s", b)
			}
			_, _ = io.WriteString(w, agentPullsJSON)
			return
		}
		if strings.Contains(string(b), "pullRequest(") {
			if strings.Contains(string(b), `"number":13`) {
				_, _ = io.WriteString(w, strings.Replace(prJSON, `"isCrossRepository":false`, `"isCrossRepository":true`, 1))
				return
			}
			if strings.Contains(string(b), `"number":15`) { // forge_read: a description edited after a vouch
				_, _ = io.WriteString(w, strings.Replace(prJSON, `"state":"OPEN",`, `"state":"OPEN","lastEditedAt":"2026-09-27T11:00:00Z",`, 1))
				return
			}
			if strings.Contains(string(b), `"number":14`) {
				_, _ = io.WriteString(w, strings.Replace(prJSON, `"reviews":{"nodes"`, `"reviews":{"pageInfo":{"hasPreviousPage":true},"nodes"`, 1))
				return
			}
			if strings.Contains(string(b), `"number":16`) { // SEC-H3: a PR targeting a non-main branch
				_, _ = io.WriteString(w, strings.Replace(prJSON, `"baseRefName":"main"`, `"baseRefName":"release-1"`, 1))
				return
			}
			if strings.Contains(string(b), `"number":17`) {
				_, _ = io.WriteString(w, strings.Replace(prJSON, `"isDraft":false`, `"isDraft":true`, 1))
				return
			}
			_, _ = io.WriteString(w, prJSON)
			return
		}
		if strings.Contains(string(b), `"number":18`) {
			_, _ = io.WriteString(w, `{"data":{"repository":{"issue":{"number":18,"url":"https://github.com/Smana/demo/issues/18",`+
				`"title":"Completed proposal","body":"body","state":"CLOSED","stateReason":"COMPLETED",`+
				`"createdAt":"2026-09-27T08:00:00Z","closedAt":"2026-09-28T10:00:00Z","lastEditedAt":null,`+
				`"author":{"__typename":"User","login":"dev1"},"authorAssociation":"MEMBER",`+
				`"labels":{"nodes":[{"name":"factory/proposed"}]},"timelineItems":{"nodes":[]}}}}}`)
			return
		}
		if strings.Contains(string(b), `"number":19`) { // edited since it was opened: its body by a person, its title by the App
			_, _ = io.WriteString(w, strings.NewReplacer(
				`"lastEditedAt":null`, `"lastEditedAt":"2026-09-27T10:00:00Z","editor":{"__typename":"User","login":"dev1"}`,
				`{"createdAt":"2026-09-27T09:04:00Z"}`, `{"createdAt":"2026-09-27T09:04:00Z","actor":{"__typename":"Bot","login":"ogenki-agent-factory"}}`,
			).Replace(issueJSON))
			return
		}
		_, _ = io.WriteString(w, issueJSON)
	}))
	// #644: an issue read for its deletion, a branch deleted, an issue closed as not planned.
	mux.HandleFunc("GET /repos/Smana/demo/issues/{n}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("n") {
		case "41":
			_, _ = io.WriteString(w, `{"number":41,"state":"open"}`)
		case "42":
			http.Error(w, `{"message":"This issue was deleted"}`, http.StatusGone)
		case "43":
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		case "45":
			_, _ = io.WriteString(w, `{"number":45,"state":"closed","state_reason":"not_planned","closed_by":{"login":"Smana"}}`)
		default:
			http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
		}
	}))
	mux.HandleFunc("DELETE /repos/Smana/demo/git/refs/heads/agent/{task}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("task") {
		case "live":
			w.WriteHeader(http.StatusNoContent)
		case "gone":
			http.Error(w, `{"message":"Reference does not exist"}`, http.StatusUnprocessableEntity)
		default:
			http.Error(w, `{"message":"Resource not accessible by integration"}`, http.StatusForbidden)
		}
	}))
	// v2 D4/D5: a login's permission on the repository, and a user id's current login.
	mux.HandleFunc("GET /repos/Smana/demo/collaborators/{login}/permission", g.authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("login") {
		case "writer":
			_, _ = io.WriteString(w, `{"permission":"write","user":{"login":"writer"}}`)
		case "flaky":
			http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
		case "empty":
			_, _ = io.WriteString(w, `{"permission":""}`)
		default:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		}
	}))
	// Demo mode: the repository's visibility, from the repository document's private flag.
	mux.HandleFunc("GET /repos/Smana/demo", g.authed(func(w http.ResponseWriter, _ *http.Request) {
		g.mu.Lock()
		reply := g.repoReply
		g.mu.Unlock()
		if reply == "" {
			reply = `{"name":"demo","private":false}`
		}
		if reply == "500" {
			http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, reply)
	}))
	mux.HandleFunc("GET /user/{id}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "583231" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"login":"octocat","id":583231}`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/issues/7/events", g.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, eventsJSON)
	}))
	// Issue 8 has more events than the forge reads: every page links to a next one.
	mux.HandleFunc("GET /repos/Smana/demo/issues/8/events", g.authed(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/issues/8/events?page=%d>; rel="next"`, g.srv.URL, page+1))
		_, _ = io.WriteString(w, eventsJSON)
	}))
	mux.HandleFunc("DELETE /repos/Smana/demo/issues/7/labels/{name}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("name") == "gone" {
			w.WriteHeader(http.StatusNotFound) // already gone: not an error
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/issues", g.authed(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if c := q.Get("creator"); c != "" { // HR1: what one login opened, newest first
			serveCreated(t, g.srv.URL, w, q)
			return
		}
		if l := q.Get("labels"); l == "factory/revert" || l == "factory/wrong" {
			if q.Get("state") != "all" {
				t.Errorf("%s must list closed pull requests too: %v", l, q)
			}
			_, _ = io.WriteString(w, `[{"number":901,"pull_request":{"url":"x"}}]`)
			return
		}
		if q.Get("labels") == "factory/child-of:#9" { // a list longer than one page
			w.Header().Set("Link", `<https://api.github.com/repos/Smana/demo/issues?page=2>; rel="next"`)
			_, _ = io.WriteString(w, `[{"number":41,"id":4101,"state":"open"}]`)
			return
		}
		if q.Get("labels") == "factory/proposed" { // a label that accumulates: read since a time, over pages
			if q.Get("since") != "2026-10-01T00:00:00Z" || q.Get("state") != "all" {
				t.Errorf("the adoption lookup is bounded by since and reads closed issues: %v", q)
			}
			if q.Get("page") == "" {
				w.Header().Set("Link", `<https://api.github.com/repos/Smana/demo/issues?page=2>; rel="next"`)
				_, _ = io.WriteString(w, `[{"number":70,"state":"closed","state_reason":"not_planned","created_at":"2026-10-01T00:00:00Z","closed_at":"2026-10-05T12:00:00Z"}]`)
				return
			}
			_, _ = io.WriteString(w, `[{"number":77,"state":"open","body":"<!-- agent-factory follow-up=3buqdlot -->"},{"number":78,"pull_request":{"url":"x"}}]`)
			return
		}
		if q.Get("labels") == "factory/child-of:#7" {
			if q.Get("state") != "all" {
				t.Errorf("a split's parts are read open or closed: %v", q)
			}
			_, _ = io.WriteString(w, `[{"number":31,"id":3101,"state":"open","title":"Part 1 of 2 of #7",`+
				`"body":"…\n<!-- agent-factory split=3buqdlot/1 -->","user":{"login":"ogenki-agent-factory[bot]"},`+
				`"labels":[{"name":"factory/child-of:#7"}],"html_url":"https://github.com/Smana/demo/issues/31"},`+
				`{"number":12,"pull_request":{"url":"x"}}]`)
			return
		}
		if q.Get("labels") != "factory/ready" || q.Get("state") != "open" {
			t.Errorf("query %v", q)
		}
		_, _ = io.WriteString(w, `[{"number":7},{"number":12,"pull_request":{"url":"x"}}]`)
	}))
	// Main's check runs: one green run for any commit, but "paged" lists 100 green runs and a
	// failure on page 2, and "endless" lists full pages of green runs past any cap (D3).
	mux.HandleFunc("GET /repos/Smana/demo/commits/{sha}/check-runs", g.authed(func(w http.ResponseWriter, r *http.Request) {
		sha := r.PathValue("sha")
		if sha != "paged" && sha != "endless" && sha != "endlessred" {
			_, _ = io.WriteString(w, `{"total_count":1,"check_runs":[{"name":"Pre-commit checks","status":"completed","conclusion":"success"}]}`)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		if sha == "endless" || sha == "endlessred" || page == 1 {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/commits/%s/check-runs?per_page=100&page=%d>; rel="next"`, g.srv.URL, sha, page+1))
		}
		n, conclusion := 100, "success"
		if (sha == "paged" || sha == "endlessred") && page == 2 {
			n, conclusion = 1, "failure"
		}
		runs := make([]string, 0, n)
		for i := range n {
			runs = append(runs, fmt.Sprintf(`{"id":%d,"name":"job %d-%d","status":"completed","conclusion":%q}`, page*1000+i, page, i, conclusion))
		}
		_, _ = fmt.Fprintf(w, `{"total_count":5000,"check_runs":[%s]}`, strings.Join(runs, ","))
	}))
	mux.HandleFunc("GET /repos/Smana/demo/pulls", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("head") == "" && q.Get("state") == "open" {
			page, _ := strconv.Atoi(q.Get("page"))
			page = max(page, 1)
			g.mu.Lock()
			open := g.open
			if g.openPages > 0 { // every page full, openPages of them and one more behind the last
				open = nil
				for i := range 100 {
					open = append(open, openPull(page*1000+i, "PR_x", "Smana", "b"))
				}
				if page <= g.openPages {
					w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/pulls?state=open&per_page=100&page=%d>; rel="next"`, g.srv.URL, page+1))
				}
			}
			g.openListed++
			body := "[" + strings.Join(open, ",") + "]"
			g.mu.Unlock()
			_, _ = io.WriteString(w, body)
			return
		}
		if r.URL.Query().Get("head") == "Smana:agent/release-only" {
			// Simulate a PR targeting release-1: only returned if caller failed to filter base=main,
			// or even if returned with base=release-1, client-side check must reject it.
			_, _ = io.WriteString(w, `[{"number":99,"base":{"ref":"release-1"}}]`)
			return
		}
		if r.URL.Query().Get("head") != "Smana:agent/3buqdlot" || r.URL.Query().Get("base") != "main" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		_, _ = io.WriteString(w, `[{"number":12,"base":{"ref":"main"}},{"number":3,"base":{"ref":"main"}}]`)
	}))
	// Issue 15's comments are mutable: the identity and edit test reads back exactly what it wrote.
	type editableComment struct {
		ID        int64             `json:"id"`
		Body      string            `json:"body"`
		User      map[string]string `json:"user"`
		CreatedAt time.Time         `json:"created_at"`
		UpdatedAt time.Time         `json:"updated_at"`
	}
	var editable []editableComment
	commentAt := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	mux.HandleFunc("POST /repos/Smana/demo/issues/15/comments", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Body string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		g.mu.Lock()
		id := int64(len(editable) + 1)
		editable = append(editable, editableComment{ID: id, Body: in.Body, User: map[string]string{"login": "Smana"},
			CreatedAt: commentAt, UpdatedAt: commentAt})
		g.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":%d}`, id)
	}))
	mux.HandleFunc("PATCH /repos/Smana/demo/issues/comments/{id}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var in struct{ Body string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		g.mu.Lock()
		defer g.mu.Unlock()
		for i := range editable {
			if editable[i].ID == id {
				editable[i].Body = in.Body
				editable[i].UpdatedAt = editable[i].CreatedAt.Add(time.Hour)
				_, _ = fmt.Fprintf(w, `{"id":%d,"body":%q}`, id, in.Body)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"Not Found"}`)
	}))
	mux.HandleFunc("POST /repos/Smana/demo/issues/7/comments", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["body"] != "hello" {
			t.Errorf("comment %v", in)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":1}`)
	}))
	// An issue's comments as GitHub serves them: ascending id, paged, sort and direction ignored
	// (review R1). Issue 7 has one comment; 9, 10 and 11 have 130, 180 and 60; 13 has two, the
	// second edited after it was posted.
	mux.HandleFunc("POST /markdown", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text, Mode, Context string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Text == "refused" {
			http.Error(w, `{"message":"You have exceeded a secondary rate limit"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html;charset=utf-8")
		_, _ = fmt.Fprintf(w, "<p>%s %s %s</p>", in.Text, in.Mode, in.Context)
	}))
	mux.HandleFunc("POST /repos/Smana/demo/issues", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Title, Body string
			Labels      []string
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Title == "refused" {
			http.Error(w, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
			return
		}
		if in.Title != "Part 1 of 2 of #7" || !slices.Equal(in.Labels, []string{"factory/child-of:#7", "class:docs"}) {
			t.Errorf("create %+v", in)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"number": 31, "id": 3101, "state": "open", "title": in.Title, "body": in.Body,
			"user": map[string]any{"login": "ogenki-agent-factory[bot]"}, "html_url": "https://github.com/Smana/demo/issues/31",
			"labels": []map[string]string{{"name": in.Labels[0]}, {"name": in.Labels[1]}}})
	}))
	mux.HandleFunc("POST /repos/Smana/demo/issues/{n}/sub_issues", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SubIssueID int64 `json:"sub_issue_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.PathValue("n") == "8" {
			http.Error(w, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
			return
		}
		if r.PathValue("n") != "7" || in.SubIssueID != 3101 {
			t.Errorf("sub-issue %s %+v", r.PathValue("n"), in)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":3101,"number":31}`)
	}))
	// GitHub's refusals of a comment: for good (deleted, issues off, locked) or not (403 otherwise, 5xx).
	mux.HandleFunc("POST /repos/Smana/demo/issues/{n}/comments", g.authed(func(w http.ResponseWriter, r *http.Request) {
		refusal := map[string]struct {
			code    int
			message string
		}{
			"404": {http.StatusNotFound, "Not Found"},
			"410": {http.StatusGone, "Issues are disabled for this repo"},
			"423": {http.StatusForbidden, "Unable to create comment because issue is locked."},
			"403": {http.StatusForbidden, "Resource not accessible by integration"},
			"502": {http.StatusBadGateway, "Server Error"},
		}[r.PathValue("n")]
		if refusal.code == 0 {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":2}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(refusal.code)
		_, _ = fmt.Fprintf(w, `{"message":%q}`, refusal.message)
	}))
	mux.HandleFunc("PATCH /repos/Smana/demo/issues/{n}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.PathValue("n") == "8" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		switch { // #644: a discard closes its issue as not planned; a deleted one answers 410
		case r.PathValue("n") == "42":
			http.Error(w, `{"message":"This issue was deleted"}`, http.StatusGone)
			return
		case r.PathValue("n") == "41" && in["state"] == "closed" && in["state_reason"] == "not_planned":
			_, _ = io.WriteString(w, `{"number":41,"state":"closed"}`)
			return
		}
		if r.PathValue("n") != "7" || in["state"] != "closed" || in["state_reason"] != "completed" {
			t.Errorf("close %s %v", r.PathValue("n"), in)
		}
		_, _ = io.WriteString(w, `{"number":7,"state":"closed"}`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/issues/{n}/comments", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("n") == "404" { // a deleted issue
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"Not Found"}`)
			return
		}
		if r.PathValue("n") == "15" {
			g.mu.Lock()
			cs := append([]editableComment(nil), editable...)
			g.mu.Unlock()
			_ = json.NewEncoder(w).Encode(cs)
			return
		}
		total := map[string]int{"7": 1, "9": 130, "10": 180, "11": 60, "13": 2, "19": 2001}[r.PathValue("n")]
		q := r.URL.Query()
		per, _ := strconv.Atoi(q.Get("per_page"))
		page, _ := strconv.Atoi(q.Get("page"))
		if per == 0 {
			per = 30
		}
		page = max(page, 1)
		last := max((total+per-1)/per, 1)
		link := func(p int, rel string) string {
			return fmt.Sprintf(`<%s/repos/Smana/demo/issues/%s/comments?per_page=%d&page=%d>; rel="%s"`, g.srv.URL, r.PathValue("n"), per, p, rel)
		}
		var rels []string
		if page < last {
			rels = append(rels, link(page+1, "next"), link(last, "last"))
		}
		if page > 1 {
			rels = append(rels, link(1, "first"), link(page-1, "prev"))
		}
		if len(rels) > 0 {
			w.Header().Set("Link", strings.Join(rels, ", "))
		}
		var cs []string
		for id := (page-1)*per + 1; id <= min(page*per, total); id++ {
			updated := "2026-09-27T10:00:00Z"
			if r.PathValue("n") == "13" && id == 2 {
				updated = "2026-09-27T11:00:00Z"
			}
			// UH6: odd ids are a member's, even ids an outsider's.
			assoc := map[bool]string{true: "MEMBER", false: "NONE"}[id%2 == 1]
			cs = append(cs, fmt.Sprintf(`{"id":%d,"body":"c%d","user":{"login":"Smana"},"author_association":%q,"created_at":"2026-09-27T10:00:00Z","updated_at":%q}`,
				id, id, assoc, updated))
		}
		_, _ = io.WriteString(w, "["+strings.Join(cs, ",")+"]")
	}))
	mux.HandleFunc("PATCH /repos/Smana/demo/pulls/{n}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if len(in) != 1 || in["state"] != "closed" {
			t.Errorf("a close changes the state only: %v", in)
		}
		if r.PathValue("n") != "12" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"number":12,"state":"closed"}`)
	}))
	// #76: a branch's activity, newest first, cursor-paged. agent/3buqdlot was created, pushed 119
	// times, and an older life of the branch lies past its creation on page 2; agent/ghost has an
	// actor GitHub no longer names; agent/endless never reaches a creation; agent/broken fails.
	mux.HandleFunc("GET /repos/Smana/demo/activity", g.authed(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("per_page") != "100" || q.Get("direction") == "asc" {
			t.Errorf("activity is read newest first, 100 a page: %s", r.URL.RawQuery)
		}
		next := func(cursor string) {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repositories/1/activity?per_page=100&ref=%s&after=%s>; rel="next"`,
				g.srv.URL, url.QueryEscape(q.Get("ref")), cursor))
		}
		ev := func(i int, typ, actor string) string {
			before, a := fmt.Sprintf("c%03d", i-1), fmt.Sprintf(`{"login":%q,"type":"Bot"}`, actor)
			if typ == "branch_creation" {
				before = "0000000000000000000000000000000000000000"
			}
			if actor == "" {
				a = "null"
			}
			return fmt.Sprintf(`{"id":%d,"activity_type":%q,"ref":%q,"before":%q,"after":"c%03d","timestamp":"2026-10-07T19:%02d:00Z","actor":%s}`,
				i, typ, q.Get("ref"), before, i, i%60, a)
		}
		var evs []string
		switch q.Get("ref") + "@" + q.Get("after") {
		case "refs/heads/agent/3buqdlot@":
			for i := 119; i >= 20; i-- {
				evs = append(evs, ev(i, "push", "ogenki-agents[bot]"))
			}
			next("p2")
		case "refs/heads/agent/3buqdlot@p2":
			for i := 19; i >= 1; i-- {
				evs = append(evs, ev(i, "push", "ogenki-agents[bot]"))
			}
			evs = append(evs, ev(0, "branch_creation", "ogenki-agents[bot]"), ev(900, "branch_deletion", "Smana"))
			next("p3")
		case "refs/heads/agent/ghost@":
			evs = append(evs, ev(1, "force_push", ""), ev(0, "branch_creation", "ogenki-agents[bot]"))
		case "refs/heads/agent/broken@":
			http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
			return
		default:
			if !strings.HasPrefix(q.Get("ref"), "refs/heads/agent/endless") {
				t.Errorf("read past the branch's creation: %s", r.URL.RawQuery)
			}
			for i := 100; i >= 1; i-- {
				evs = append(evs, ev(i, "push", "ogenki-agents[bot]"))
			}
			next(q.Get("after") + "n")
		}
		_, _ = io.WriteString(w, "["+strings.Join(evs, ",")+"]")
	}))
	// A pull request's commits, oldest first, paged, and never past GitHub's 250: PR 12 has 130,
	// PR 14 has 300, of which GitHub serves only the first 250.
	mux.HandleFunc("GET /repos/Smana/demo/pulls/{n}/commits", g.authed(func(w http.ResponseWriter, r *http.Request) {
		total := min(map[string]int{"12": 130, "14": 300}[r.PathValue("n")], 250)
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if per == 0 {
			per = 30
		}
		page = max(page, 1)
		if page*per < total {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/pulls/%s/commits?per_page=%d&page=%d>; rel="next"`,
				g.srv.URL, r.PathValue("n"), per, page+1))
		}
		var cs []string
		for i := (page-1)*per + 1; i <= min(page*per, total); i++ {
			cs = append(cs, fmt.Sprintf(`{"sha":"c%03d","author":{"login":"ogenki-agents[bot]"},"commit":{"message":"fix %d\n\nAgent-Run: 7f3cq2xz"}}`, i, i))
		}
		_, _ = io.WriteString(w, "["+strings.Join(cs, ",")+"]")
	}))
	// A pull request's files, 100 a page: #20 has two, #21 has GitHub's 3,000 and more unlisted.
	mux.HandleFunc("GET /repos/Smana/demo/pulls/{n}/files", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("n") == "20" {
			_, _ = io.WriteString(w, `[{"filename":"a.yaml","status":"modified","changes":2,"patch":"@@ -1 +1 @@\n-a\n+b"},`+
				`{"filename":"new.yaml","previous_filename":"old.yaml","status":"renamed"},`+
				`{"filename":"big.yaml","status":"modified","changes":9000},{"filename":"img.png","status":"modified"},`+
				`{"filename":"empty.yaml","status":"added"}]`)
			return
		}
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		if page*per < 3000 {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/pulls/21/files?per_page=%d&page=%d>; rel="next"`, g.srv.URL, per, page+1))
		}
		var fs []string
		for i := (page-1)*per + 1; i <= min(page*per, 3000); i++ {
			fs = append(fs, fmt.Sprintf(`{"filename":"f%04d.yaml","status":"modified"}`, i))
		}
		_, _ = io.WriteString(w, "["+strings.Join(fs, ",")+"]")
	}))
	mux.HandleFunc("GET /repos/Smana/demo/commits/HEAD", g.authed(func(w http.ResponseWriter, _ *http.Request) {
		g.mu.Lock()
		head := g.head
		g.mu.Unlock()
		if head == "" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, head)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/commits/{sha}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("sha") != "c1" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"sha":"c1","author":{"login":"ogenki-agents[bot]"},"parents":[{"sha":"p1"}],"files":[{"filename":"a.py","status":"added"},{"filename":"new.py","previous_filename":"old.py","status":"renamed"}],"commit":{"message":"test: pin it\n\nAgent-Run: r1"}}`)
	}))
	mux.HandleFunc("POST /repos/Smana/demo/issues/7/labels", g.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	}))
	mux.HandleFunc("GET /repos/Smana/demo/compare/{basehead}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("basehead") {
		case "old...new": // one modified file: both sides have content.
			_, _ = io.WriteString(w, `{"merge_base_commit":{"sha":"old"},"files":[{"filename":"docs/a.md","status":"modified","additions":2,"deletions":1}]}`)
		case "old...mid": // a file over the contents API's megabyte: GitHub lists it without content.
			_, _ = io.WriteString(w, `{"merge_base_commit":{"sha":"old"},"files":[{"filename":"docs/big.png","status":"modified"}]}`)
		case "main...behind": // a branch cut at "fork", before main moved on: three-dot lists its own change.
			_, _ = io.WriteString(w, `{"merge_base_commit":{"sha":"fork"},"files":[{"filename":"docs/b.md","status":"modified"}]}`)
		case "c1...three": // the tester's commit against the head: ahead, three files and a rename.
			_, _ = io.WriteString(w, `{"status":"ahead","files":[{"filename":"a.py"},{"filename":"b.py"},{"filename":"new.py","previous_filename":"old.py"}]}`)
		case "c1...many": // two pages of commits: the files are on the last, so this first page lists none
			_, _ = io.WriteString(w, `{"status":"ahead","total_commits":150,"files":[]}`)
		case "c1...diverged":
			_, _ = io.WriteString(w, `{"status":"diverged","files":[{"filename":"a.py"}]}`)
		case "c1...wide": // one under GitHub's cap: the whole list, and no merge base, so Diff stops there
			var fs []string
			for i := range 299 {
				fs = append(fs, fmt.Sprintf(`{"filename":"f%03d.py"}`, i))
			}
			_, _ = io.WriteString(w, `{"status":"ahead","files":[`+strings.Join(fs, ",")+`]}`)
		case "c1...big":
			var fs []string
			for i := range 300 {
				fs = append(fs, fmt.Sprintf(`{"filename":"f%03d.py"}`, i))
			}
			_, _ = io.WriteString(w, `{"status":"ahead","files":[`+strings.Join(fs, ",")+`]}`)
		case "anc...ahead", "anc...identical", "anc...behind", "anc...diverged": // IsAncestor reads only the status.
			_, _ = io.WriteString(w, `{"status":"`+strings.TrimPrefix(r.PathValue("basehead"), "anc...")+`","files":[]}`)
		case "anc...boom":
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		case "anc...weird":
			_, _ = io.WriteString(w, `{"status":"weird","files":[]}`)
		case "anc...empty":
			_, _ = io.WriteString(w, `{"files":[]}`)
		case "main...1a2b3c4d5e6f00000000000000000000000000aa": // CompareFiles: a diverged pull request head
			_, _ = io.WriteString(w, `{"status":"diverged","total_commits":2,"files":[{"filename":".agents/skills/a/SKILL.md","status":"added"},{"filename":"b.md","previous_filename":"a.md","status":"renamed"}]}`)
		case "main...nobase": // a compare without a merge base cannot say which side is the PR's.
			_, _ = io.WriteString(w, `{"files":[{"filename":"docs/b.md","status":"modified"}]}`)
		default: // mid...new: GitHub's cap of 300 files, so more changed files are unread.
			var fs []string
			for i := range 300 {
				fs = append(fs, fmt.Sprintf(`{"filename":"f%03d.md","status":"modified"}`, i))
			}
			_, _ = io.WriteString(w, `{"files":[`+strings.Join(fs, `,`)+`]}`)
		}
	}))
	mux.HandleFunc("GET /repos/Smana/demo/contents/{path...}", g.authed(func(w http.ResponseWriter, r *http.Request) {
		p, ref := r.PathValue("path"), r.URL.Query().Get("ref")
		g.mu.Lock()
		atBody, atOK := g.atCommit[ref+":"+p]
		g.mu.Unlock()
		switch {
		case p == "docs/a.md" && (ref == "old" || ref == "new"):
			text := aBase
			if ref == "new" {
				text = aHead
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "a.md", "path": p, "type": "file",
				"encoding": "base64", "size": len(text), "content": base64.StdEncoding.EncodeToString([]byte(text))})
		case p == "docs/b.md" && (ref == "fork" || ref == "main" || ref == "behind"):
			text := map[string]string{"fork": bFork, "main": bTip, "behind": bHead}[ref]
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "b.md", "path": p, "type": "file",
				"encoding": "base64", "size": len(text), "content": base64.StdEncoding.EncodeToString([]byte(text))})
		case strings.HasPrefix(p, ".github/agent-factory/steering/") && ref == "":
			g.mu.Lock()
			body, ok := g.steer[p]
			g.mu.Unlock()
			serveContents(w, p, body, ok)
		case atOK:
			serveContents(w, p, atBody, true)
		case p == "docs/big.png":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "big.png", "path": p, "type": "file", "size": 2_000_000})
		default:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		}
	}))
	mux.HandleFunc("POST /repos/Smana/demo/actions/jobs/{id}/rerun", g.authed(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "403" {
			http.Error(w, `{"message":"Workflow run is still in progress"}`, http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{}`)
	}))
	mux.HandleFunc("GET /rate_limit", g.authed(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"resources":{}}`)
	}))
	// The extra reads a single test adds (ghFake): the body by path, behind the installation token
	// as every other call is, and GitHub's 404 for a path no test served.
	mux.HandleFunc("GET /", g.authed(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		body, ok := g.extra[r.URL.Path]
		g.extraQueries = append(g.extraQueries, r.URL.RawQuery)
		g.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	g.srv = httptest.NewTLSServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

// appJWT is GitHub's check of an App JWT: RS256, signed by the App's key, issued by its id,
// valid for at most ten minutes.
func (g *fakeGitHub) appJWT(r *http.Request) bool {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	g.mu.Lock()
	pub := g.pub
	g.mu.Unlock()
	var c jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return pub, nil },
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(appID), jwt.WithTimeFunc(g.now))
	return err == nil && c.ExpiresAt != nil && c.IssuedAt != nil && c.ExpiresAt.Sub(c.IssuedAt.Time) <= 10*time.Minute
}

func (g *fakeGitHub) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		ok := g.token != "" && r.Header.Get("Authorization") == "Bearer "+g.token
		g.calls = append(g.calls, r.Method+" "+r.URL.Path)
		g.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		if r.Header.Get("User-Agent") != "agent-factory/test" {
			g.t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		h(w, r)
	}
}

// graphqlBodies are the bodies of the GraphQL calls so far, in order, for tests that assert on
// what was actually sent.
func (g *fakeGitHub) graphqlBodies() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.bodies)
}

func newKey(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type rig struct {
	g     *GitHub
	gh    *fakeGitHub
	clk   *clock
	opts  Options
	keyTo string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	k, pemKey := newKey(t)
	clk := &clock{t: time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)}
	gh := newFakeGitHub(t, &k.PublicKey, clk.now)
	dir := t.TempDir()
	idFile, keyFile := filepath.Join(dir, "app_id"), filepath.Join(dir, "private_key")
	if err := os.WriteFile(idFile, []byte(appID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pemKey, 0o600); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(gh.srv.Certificate())
	o := Options{Repository: "Smana/demo", AppIDFile: idFile, PrivateKeyFile: keyFile, APIURL: gh.srv.URL + "/",
		UserAgent: "agent-factory/test", HTTP: httpx.New(5*time.Second, roots), Now: clk.now}
	g, err := Connect(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return &rig{g: g, gh: gh, clk: clk, opts: o, keyTo: keyFile}
}

// forge_read (UH6): the description's last edit is read, so a vouch given before it does not cover
// it; a description never edited reads zero.
func TestPullRequestBodyEditedAt(t *testing.T) {
	r := newRig(t)
	if pr, err := r.g.PullRequest(t.Context(), 12); err != nil || !pr.BodyEditedAt.IsZero() {
		t.Fatalf("never edited: %v %v", pr.BodyEditedAt, err)
	}
	pr, err := r.g.PullRequest(t.Context(), 15)
	if err != nil || !pr.BodyEditedAt.Equal(time.Date(2026, 9, 27, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("edited: %v %v", pr.BodyEditedAt, err)
	}
}

// A pull request from a fork says so: the adopted author mode refuses it by this field.
func TestPullRequestReadsAFork(t *testing.T) {
	r := newRig(t)
	pr, err := r.g.PullRequest(t.Context(), 12)
	if err != nil || pr.CrossRepository {
		t.Fatalf("the own repository's: %+v %v", pr, err)
	}
	if pr, err = r.g.PullRequest(t.Context(), 13); err != nil || !pr.CrossRepository {
		t.Fatalf("a fork's: %+v %v", pr, err)
	}
}

// The tracer tells a maintainer's edit of an applied body from the agents App's by every edit's
// editor, which only GraphQL names: every page, a bot's login with "[bot]" and its type, a deleted
// account's as none, and a list past the page cap as truncated.
func TestContentEdits(t *testing.T) {
	r := newRig(t)
	at := func(m int) time.Time { return time.Date(2026, 10, 16, 10, m, 0, 0, time.UTC) }
	got, err := r.g.ContentEdits(t.Context(), "PR_paged")
	want := []ContentEdit{{Editor: "smana", EditorType: "User", At: at(2)}, {Editor: "ogenki-agents[bot]", EditorType: "Bot", At: at(1)},
		{At: at(0)}}
	if err != nil || !slices.EqualFunc(got, want, func(a, b ContentEdit) bool {
		return a.Editor == b.Editor && a.EditorType == b.EditorType && a.At.Equal(b.At)
	}) {
		t.Fatalf("paged: %+v %v, want %+v", got, err, want)
	}
	if got, err := r.g.ContentEdits(t.Context(), "IC_never"); err != nil || len(got) != 0 {
		t.Fatalf("never edited: %+v %v", got, err)
	}
	if got, err := r.g.ContentEdits(t.Context(), "IC_endless"); !errors.Is(err, ErrEditsTruncated) || len(got) != editPages {
		t.Fatalf("past the cap: %d edits, %v", len(got), err)
	}
	if _, err := r.g.ContentEdits(t.Context(), "IC_unknown"); err == nil || errors.Is(err, ErrEditsTruncated) {
		t.Errorf("a node GitHub cannot resolve is an error, never an answer: %v", err)
	}
}

// N1: a review list GitHub cut at its page is reported, so a veto outside it is not read as none.
func TestPullRequestReportsACutReviewList(t *testing.T) {
	r := newRig(t)
	pr, err := r.g.PullRequest(t.Context(), 12)
	if err != nil || pr.ReviewsTruncated {
		t.Fatalf("whole: %+v %v", pr.ReviewsTruncated, err)
	}
	if pr, err = r.g.PullRequest(t.Context(), 14); err != nil || !pr.ReviewsTruncated {
		t.Fatalf("cut: %+v %v", pr.ReviewsTruncated, err)
	}
}

func TestPullRequestSnapshot(t *testing.T) {
	r := newRig(t)
	pr, err := r.g.PullRequest(t.Context(), 12)
	if err != nil {
		t.Fatal(err)
	}
	if pr.Author != "ogenki-agents[bot]" || pr.BaseRef != "main" || pr.HeadRef != "agent/3buqdlot" || pr.NodeID != "PR_kwDO1" || pr.HeadSHA != "abc123" ||
		pr.State != "OPEN" || pr.AutoMerge || pr.MergedBy != "" || len(pr.Labels) != 1 {
		t.Fatalf("identity: %+v", pr)
	}
	if other, err := r.g.PullRequest(t.Context(), 16); err != nil || other.BaseRef != "release-1" {
		t.Fatalf("non-main baseRefName: %+v %v", other.BaseRef, err)
	}
	if pr.Trailer("Agent-Run") != "7f3cq2xz" || !pr.HeadCommittedAt.Equal(time.Date(2026, 9, 27, 9, 58, 0, 0, time.UTC)) {
		t.Fatal("the head commit's Agent-Run trailer and date")
	}
	if len(pr.Reviews) != 1 || pr.Reviews[0].Author != "Smana" || pr.Reviews[0].ID != 901 || pr.Reviews[0].Comments[0].Path != "docs/a.md" ||
		pr.Reviews[0].Comments[0].Line != 3 || pr.Reviews[0].At.IsZero() {
		t.Fatalf("reviews %+v", pr.Reviews)
	}
	if len(pr.Comments) != 2 || pr.Comments[0].ID != 55 || pr.Comments[0].Author != "Smana" || pr.Comments[0].Edited || !pr.Comments[1].Edited {
		t.Fatalf("comments, and which were edited: %+v", pr.Comments)
	}
	if pr.Additions != 18 || pr.Deletions != 7 || pr.ChangedLines() != 25 {
		t.Fatalf("diff size: +%d -%d (changed %d)", pr.Additions, pr.Deletions, pr.ChangedLines())
	}
}

// R51: the orphan scan's list is the open agent-branch pull requests of this repository, with
// their labels; a fork's branch and a deleted head repository are never the factory's. The stub
// window mixes in non-agent heads (main, agents/, my-agent/) because GitHub's connection cannot
// filter them; none may reach the caller.
func TestAgentPullsAreTheOwnOnes(t *testing.T) {
	r := newRig(t)
	ps, err := r.g.AgentPulls(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 {
		t.Fatalf("%+v", ps)
	}
	for _, p := range ps {
		if !strings.HasPrefix(p.HeadRef, "agent/") {
			t.Fatalf("a non-agent head survived the client-side filter: %+v", p)
		}
	}
	if ps[0].Number != 31 || ps[0].HeadRef != "agent/3buqdlot" || ps[0].Fork || len(ps[0].Labels) != 1 ||
		ps[0].Labels[0] != "factory/class:docs-links" {
		t.Fatalf("the own one, with its labels: %+v", ps[0])
	}
	if !ps[1].Fork || !ps[2].Fork {
		t.Fatalf("a fork's and a deleted head's are marked: %+v %+v", ps[1], ps[2])
	}
}

func TestPullsWithLabelReadsEveryStateWithItsMergeTime(t *testing.T) {
	r := newRig(t)
	ps, err := r.g.PullsWithLabel(t.Context(), "factory/auto-merged:docs-links")
	if err != nil {
		t.Fatal(err)
	}
	want := []LabelledPull{{Number: 41, State: "MERGED", MergedAt: time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC),
		Labels: []string{"factory/revert-of:#9", "factory/drill"}}, {Number: 40, State: "OPEN"}} // its labels: a drill (AM6)
	if !reflect.DeepEqual(ps, want) {
		t.Fatalf("%+v", ps)
	}
	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], `"labels":["factory/auto-merged:docs-links"]`) {
		t.Fatalf("the label is a variable, never spliced into the query: %s", b[len(b)-1])
	}
}

func TestLabelEventsKeepOnlyTheLabelsAdditions(t *testing.T) {
	r := newRig(t)
	evs, err := r.g.LabelEvents(t.Context(), 7, "factory/ready")
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Actor != "someone" || evs[1].Actor != "Smana" || evs[1].Label != "factory/ready" {
		t.Fatalf("%+v", evs)
	}
	history, err := r.g.LabelHistory(t.Context(), 7, "factory/ready")
	if err != nil || len(history) != 3 || !history[1].Removed || history[1].Actor != "ogenki-agent-factory[bot]" {
		t.Fatalf("history %+v, %v", history, err)
	}
}

// Past the forge's page cap the newest events are unread: the caller is told, not handed a
// silently partial list (review M4).
func TestLabelEventsPastThePageCapAreTruncated(t *testing.T) {
	r := newRig(t)
	evs, err := r.g.LabelEvents(t.Context(), 8, "factory/ready")
	if !errors.Is(err, ErrEventsTruncated) || len(evs) != 20 {
		t.Fatalf("%d %v", len(evs), err)
	}
}

// Review R1: GitHub lists an issue's comments oldest first and ignores sort and direction, so the
// newest 50 are on the last pages. A marker posted after the 50th comment must still be found.
func TestRecentCommentsAreTheNewest(t *testing.T) {
	r := newRig(t)
	// A short last page, a full one, and one page of more than 50.
	for issue, total := range map[int]int64{9: 130, 10: 180, 11: 60} {
		cs, err := r.g.RecentComments(t.Context(), issue)
		if err != nil || len(cs) != 50 {
			t.Fatalf("#%d: %d %v", issue, len(cs), err)
		}
		for i, c := range cs {
			if want := total - int64(i); c.ID != want {
				t.Fatalf("#%d: comment %d is id %d, want %d (newest first)", issue, i, c.ID, want)
			}
		}
	}
}

func TestCommentIdentityAndEdit(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	first, err := r.g.CommentWithID(ctx, 15, "first")
	if err != nil || first == 0 {
		t.Fatalf("first id %d, %v", first, err)
	}
	second, err := r.g.CommentWithID(ctx, 15, "second")
	if err != nil || second == 0 || second == first {
		t.Fatalf("second id %d after %d, %v", second, first, err)
	}
	if err := r.g.EditComment(ctx, first, "first edited"); err != nil {
		t.Fatal(err)
	}
	cs, err := r.g.RecentComments(ctx, 15)
	if err != nil || len(cs) != 2 {
		t.Fatalf("%+v, %v", cs, err)
	}
	if cs[0].ID != second || cs[0].Body != "second" || cs[0].Edited {
		t.Fatalf("the other comment changed: %+v", cs[0])
	}
	if cs[1].ID != first || cs[1].Body != "first edited" || !cs[1].Edited {
		t.Fatalf("the edited comment: %+v", cs[1])
	}
	var pe *PermanentError
	if err := r.g.EditComment(ctx, 999, "absent"); !errors.As(err, &pe) || pe.Status != http.StatusNotFound {
		t.Fatalf("editing an absent comment: %v", err)
	}
}

func TestAllCommentsPaginates(t *testing.T) {
	r := newRig(t)
	cs, err := r.g.AllComments(t.Context(), 9)
	if err != nil || len(cs) != 130 {
		t.Fatalf("%d comments, %v", len(cs), err)
	}
	for i, c := range cs {
		want := int64(130 - i)
		if c.ID != want || c.Body != fmt.Sprintf("c%d", want) {
			t.Fatalf("comment %d: %+v, want id and body %d", i, c, want)
		}
	}
	var pe *PermanentError
	if _, err := r.g.AllComments(t.Context(), 404); !errors.As(err, &pe) || pe.Status != http.StatusNotFound {
		t.Fatalf("listing an absent issue's comments: %v", err)
	}
}

// #74: every commit of the pull request, across pages, with its author's login and message.
func TestPullRequestCommitsReadsEveryPage(t *testing.T) {
	r := newRig(t)
	cs, err := r.g.PullRequestCommits(t.Context(), 12)
	if err != nil || len(cs) != 130 {
		t.Fatalf("%d %v", len(cs), err)
	}
	if c := cs[129]; c.SHA != "c130" || c.Author != "ogenki-agents[bot]" || c.Trailer("Agent-Run") != "7f3cq2xz" {
		t.Fatalf("%+v", c)
	}
}

// GitHub serves at most 250 of a pull request's commits: a list that reaches the cap may be
// partial, so the caller is told rather than handed it as the whole.
func TestPullRequestCommitsAtGitHubsCapAreTruncated(t *testing.T) {
	r := newRig(t)
	cs, err := r.g.PullRequestCommits(t.Context(), 14)
	if !errors.Is(err, ErrCommitsTruncated) || len(cs) != 250 {
		t.Fatalf("%d %v", len(cs), err)
	}
}

// #76: a branch's activity, newest first, across cursor pages, back to its latest creation and no
// further: what came before is an earlier branch of the same name.
func TestBranchActivityReadsBackToTheCreation(t *testing.T) {
	r := newRig(t)
	ps, err := r.g.BranchActivity(t.Context(), "agent/3buqdlot")
	if err != nil || len(ps) != 120 {
		t.Fatalf("%d %v", len(ps), err)
	}
	if p := ps[0]; p.Type != "push" || p.Actor != "ogenki-agents[bot]" || p.Before != "c118" || p.After != "c119" ||
		!p.At.Equal(time.Date(2026, 10, 7, 19, 59, 0, 0, time.UTC)) {
		t.Fatalf("%+v", p)
	}
	if p := ps[119]; p.Type != "branch_creation" || p.After != "c000" {
		t.Fatalf("the creation is the last read: %+v", p)
	}
	if ps, err = r.g.BranchActivity(t.Context(), "agent/ghost"); err != nil || ps[0].Actor != "" || ps[0].Type != "force_push" {
		t.Fatalf("an actor GitHub does not name reads as none: %+v %v", ps, err)
	}
}

// A branch whose creation is past the page cap, or a read GitHub refuses, is never a whole history.
func TestBranchActivityPastTheCapOrRefusedIsNotWhole(t *testing.T) {
	r := newRig(t)
	if _, err := r.g.BranchActivity(t.Context(), "agent/endless"); !errors.Is(err, ErrActivityTruncated) {
		t.Fatalf("%v", err)
	}
	if _, err := r.g.BranchActivity(t.Context(), "agent/broken"); err == nil || errors.Is(err, ErrActivityTruncated) {
		t.Fatalf("%v", err)
	}
}

// The issue's author is a login, for the room list's "mine" filter.
func TestIssueAuthorIsItsLogin(t *testing.T) {
	r := newRig(t)
	if iss, err := r.g.Issue(t.Context(), 7); err != nil || iss.Author != "dev1" {
		t.Fatalf("author %q %v", iss.Author, err)
	}
}

// The body and the title of an issue are edited apart, and GitHub names who last changed each.
func TestWhoEditedAnIssue(t *testing.T) {
	iss, err := newRig(t).g.Issue(t.Context(), 19)
	if err != nil {
		t.Fatal(err)
	}
	const app = "ogenki-agent-factory[bot]"
	for name, tc := range map[string]struct {
		since time.Time
		want  []string
	}{
		"both changed since":             {iss.TitleEditedAt.Add(-time.Minute), []string{"dev1", app}},
		"only the body changed since":    {iss.TitleEditedAt, []string{"dev1"}},
		"nothing changed since the last": {iss.LastEditedAt, nil},
	} {
		if got := iss.EditedSince(tc.since); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	iss.EditedBy = "" // the account is gone
	if got := iss.EditedSince(iss.TitleEditedAt); !slices.Equal(got, []string{""}) {
		t.Errorf("an edit by nobody GitHub names is still an edit: %q", got)
	}
}

func TestIssueAndLabels(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	iss, err := r.g.Issue(ctx, 7)
	if err != nil || iss.Title != "Fix the link" || !iss.LastEditedAt.IsZero() || iss.Labels[0] != "factory/ready" ||
		!iss.TitleEditedAt.Equal(time.Date(2026, 9, 27, 9, 4, 0, 0, time.UTC)) {
		t.Fatalf("a body edit and a title rename are both visible: %+v %v", iss, err)
	}
	if err := r.g.RemoveLabel(ctx, 7, "gone"); err != nil {
		t.Fatalf("a 404 on removal means the label is already gone: %v", err)
	}
	if err := r.g.RemoveLabel(ctx, 7, "locked"); err == nil {
		t.Fatal("any other refusal is an error")
	}
	items, err := r.g.Labeled(ctx, "factory/ready")
	if err != nil || len(items) != 2 || items[0].PullRequest || !items[1].PullRequest {
		t.Fatalf("%+v %v", items, err)
	}
	if n, err := r.g.PullRequestForBranch(ctx, "agent/3buqdlot"); err != nil || n != 12 {
		t.Fatalf("the newest PR of the branch: %d %v", n, err)
	}
	if n, err := r.g.PullRequestForBranch(ctx, "agent/release-only"); err != nil || n != 0 {
		t.Fatalf("a PR targeting a non-main branch must not match: %d %v", n, err)
	}
	if n, err := r.g.PullRequestForBranch(ctx, "agent/none"); err != nil || n != 0 {
		t.Fatalf("no PR: %d %v", n, err)
	}
	if _, err := r.g.PullRequestForBranch(ctx, ""); err == nil {
		t.Fatal("an empty head filter would match every pull request")
	}
	if n, err := r.g.PullRequestForBranchInto(ctx, "agent/release-only", "release-1"); err != nil || n != 99 {
		t.Fatalf("a PR into the named base: %d %v", n, err)
	}
	if _, err := r.g.PullRequestForBranchInto(ctx, "agent/release-only", ""); err == nil {
		t.Fatal("an empty base reads every base")
	}
	for _, n := range []int{0, -1, 1 << 31} {
		if _, err := r.g.Issue(ctx, n); err == nil {
			t.Fatalf("issue %d", n)
		}
		if _, err := r.g.PullRequest(ctx, n); err == nil {
			t.Fatalf("pull request %d", n)
		}
	}
	if err := r.g.Comment(ctx, 7, "hello"); err != nil {
		t.Fatal(err)
	}
	cs, err := r.g.RecentComments(ctx, 7)
	if err != nil || len(cs) != 1 || cs[0].ID != 1 || cs[0].Author != "Smana" || cs[0].Body != "c1" || cs[0].Edited {
		t.Fatalf("%+v %v", cs, err)
	}
	if cs, err = r.g.RecentComments(ctx, 13); err != nil || len(cs) != 2 || !cs[0].Edited || cs[1].Edited {
		t.Fatalf("an edit shows: %+v %v", cs, err)
	}
	if err := r.g.ClosePR(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if err := r.g.ClosePR(ctx, 13); err == nil {
		t.Fatal("a refused close is an error")
	}
	if err := r.g.AddLabels(ctx, 7, "factory/class:docs-links"); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

// Task 7.1 (R16): the merger reads the head rollup and a commit's check runs, arms squash
// auto-merge pinned to the decided head, and opens reverts.
func TestChecksAndMutations(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()

	c, err := r.g.PullRequestChecks(ctx, 12)
	if err != nil {
		t.Fatal(err)
	}
	// Conclusion is the raw word: a skipped job reads State SUCCESS but is not a pass (holdoutChecks).
	// A run still going, or whose time GitHub leaves out, has none.
	done := time.Date(2026, 9, 27, 9, 30, 0, 0, time.UTC)
	want := []Check{{Name: "Pre-commit checks", State: "SUCCESS", App: ActionsApp, Conclusion: "SUCCESS", CompletedAt: done}, {Name: "Kubernetes validation", State: "PENDING"},
		{Name: "Security scanning", State: "FAILURE", Conclusion: "FAILURE", Summary: "2 high findings in go.sum"}, {Name: "External links", State: "SUCCESS", App: ActionsApp, Conclusion: "SKIPPED"}}
	if len(c.Runs) != 4 || c.Runs[0] != want[0] || c.Runs[1] != want[1] || c.Runs[2] != want[2] || c.Runs[3] != want[3] {
		t.Fatalf("%+v", c.Runs)
	}
	// I3: the hot rollup reads a run's title at most, never its summary, which may be 64 KiB.
	if q := r.gh.graphqlBodies()[0]; !strings.Contains(q, "title") || strings.Contains(q, "summary") {
		t.Fatalf("rollup query: %s", q)
	}
	if st, by := c.StatusOf("policy-bot: main"); st != "PENDING" || by != "ogenki-merge-gate[bot]" {
		t.Fatalf("%s %s", st, by)
	}
	// Arming stays for the revert path (R52): expectedHeadOid still pins it when a caller gives one.
	if err := r.g.EnableAutoMerge(ctx, "PR_1", "abc123"); err != nil {
		t.Fatal(err)
	}
	bodies := r.gh.graphqlBodies()
	if len(bodies) != 2 { // the rollup query, then the arm
		t.Fatalf("%d graphql calls", len(bodies))
	}
	if !strings.Contains(bodies[1], "SQUASH") || !strings.Contains(bodies[1], `"expectedHeadOid":"abc123"`) {
		t.Fatalf("squash auto-merge of the decided head only: %s", bodies[1])
	}
	rv, err := r.g.RevertPR(ctx, RevertOf{Number: 12, NodeID: "PR_1", Title: `Revert "docs: fix a link"`, Body: "reverts #12",
		By: "ogenki-agent-merger[bot]"})
	if err != nil || rv.Number != 13 || rv.NodeID != "PR_rev" {
		t.Fatalf("%+v %v", rv, err)
	}
	runs, err := r.g.CommitChecks(ctx, "abc123")
	if err != nil || len(runs) != 1 || runs[0].State != "SUCCESS" {
		t.Fatalf("%+v %v", runs, err)
	}
}

// F-11: revertPullRequest's answer lost after GitHub opened the revert (a timeout, a 502): the
// retry finds the merger's open pull request on GitHub's revert-<n>- branch, as recorded live in
// testdata/revert-naming.json, and returns it; no second revert is opened. A maintainer's own
// revert of the same pull request (GitHub's button, same branch name) is not the merger's.
func TestARevertWhoseAnswerWasLostIsNotOpenedTwice(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "revert-naming.json"))
	if err != nil {
		t.Fatal(err)
	}
	var named struct {
		Reverted    int    `json:"reverted"`
		HeadRefName string `json:"headRefName"`
	}
	if err := json.Unmarshal(raw, &named); err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.gh.addOpen(openPull(14, "PR_14", "Smana", named.HeadRefName))
	r.gh.loseRevertAnswer(named.HeadRefName)
	of := RevertOf{Number: named.Reverted, NodeID: "PR_1", Title: `Revert "docs: fix a link"`, Body: "reverts", By: "ogenki-agent-merger[bot]"}
	if _, err := r.g.RevertPR(t.Context(), of); err == nil {
		t.Fatal("a lost answer is an error")
	}
	rv, err := r.g.RevertPR(t.Context(), of)
	if err != nil || rv.Number != 13 || rv.NodeID != "PR_rev" || rv.URL != "https://github.com/Smana/demo/pull/13" {
		t.Fatalf("%+v %v", rv, err)
	}
	if n := r.gh.revertCalls(); n != 1 {
		t.Fatalf("%d revertPullRequest calls: the retry opened a second revert", n)
	}
}

// R52: the decision merges now, with expectedHeadOid — GitHub checks the head at merge time, so
// a 409 is the head moving and a 405 a merge it will not allow as it stands.
func TestMergeChecksTheHeadAtMergeTime(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	if err := r.g.Merge(ctx, "PR_1", "abc123"); err != nil {
		t.Fatal(err)
	}
	bodies := r.gh.graphqlBodies()
	if len(bodies) != 1 {
		t.Fatalf("%d graphql calls", len(bodies))
	}
	if !strings.Contains(bodies[0], "mergePullRequest(input") || !strings.Contains(bodies[0], "SQUASH") ||
		!strings.Contains(bodies[0], `"expectedHeadOid":"abc123"`) {
		t.Fatalf("squash merge of the decided head only: %s", bodies[0])
	}
	if err := r.g.Merge(ctx, "PR_1", "def456"); !errors.Is(err, ErrHeadMoved) {
		t.Fatalf("a moved head: %v", err)
	}
	if err := r.g.Merge(ctx, "PR_1", "blocked"); !errors.Is(err, ErrNotMergeable) {
		t.Fatalf("a refused merge: %v", err)
	}
	err := r.g.Merge(ctx, "PR_1", "text409")
	if err == nil || errors.Is(err, ErrHeadMoved) || errors.Is(err, ErrNotMergeable) {
		t.Fatalf("a 409 in the error text is not a conflict: %v", err)
	}
	if err := r.g.Merge(ctx, "PR_1", ""); err == nil {
		t.Fatal("a merge without the decided head would merge whatever landed since")
	}
}

// setMergeReply makes every mergePullRequest answer 200 with body, as GitHub answers a refusal (F-1).
func (g *fakeGitHub) setMergeReply(body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.mergeReply = body
}

// F-1: mergePullRequest answers its refusals 200 with errors[], recorded live in testdata: each
// reads as its sentinel. A message that is not one of GitHub's refusals stays a plain error.
func TestMergeRefusalsInGraphQLErrorsAreTheSentinels(t *testing.T) {
	for file, want := range map[string]error{
		"merge-head-moved.json":    ErrHeadMoved,
		"merge-not-mergeable.json": ErrMergeConflict,
		"merge-unknown.json":       nil,
	} {
		t.Run(file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", file))
			if err != nil {
				t.Fatal(err)
			}
			r := newRig(t)
			r.gh.setMergeReply(string(body))
			err = r.g.Merge(t.Context(), "PR_1", "abc123")
			sentinel := errors.Is(err, ErrHeadMoved) || errors.Is(err, ErrNotMergeable)
			switch {
			case want == nil && (err == nil || sentinel):
				t.Fatalf("an unknown refusal is a plain error: %v", err)
			case want != nil && !errors.Is(err, want):
				t.Fatalf("want %v, got %v", want, err)
			}
		})
	}
}

// §6.4, CS6: a maintainer's factory/revert and factory/wrong land on merged pull requests, which are
// closed, so the forge lists those two labels in every state.
func TestRevertAndWrongLabelsListClosedPullRequests(t *testing.T) {
	r := newRig(t)
	for _, l := range []string{"factory/revert", "factory/wrong"} {
		items, err := r.g.Labeled(t.Context(), l)
		if err != nil || len(items) != 1 || !items[0].PullRequest || items[0].Number != 901 {
			t.Fatalf("%s: %+v %v", l, items, err)
		}
	}
}

// Task 7.2 (R52): Files reads both sides of a changed diff, and refuses a comparison it
// cannot see whole — a file too large for the contents API, a diff past one page.
func TestFilesReadsBothSidesOfADiff(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	d, err := r.g.Diff(ctx, "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if d.Base["docs/a.md"] != aBase || d.Head["docs/a.md"] != aHead {
		t.Fatalf("base %q head %q", d.Base["docs/a.md"], d.Head["docs/a.md"])
	}
	if want := (FileStat{Path: "docs/a.md", Status: "modified", Additions: 2, Deletions: 1}); len(d.Files) != 1 || d.Files[0] != want {
		t.Fatalf("files %+v, want [%+v]: GitHub's own counts, which policy-bot's modified_lines sums", d.Files, want)
	}
	if _, err := r.g.Diff(ctx, "old", "mid"); err == nil || !strings.Contains(err.Error(), "big.png") {
		t.Errorf("an unfetchable file must be an error, not a skip: %v", err)
	}
	if _, err := r.g.Diff(ctx, "mid", "new"); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("a truncated compare must be ErrDiffTooLarge: %v", err)
	}
}

func TestFileAtRefusesNonRegularFiles(t *testing.T) {
	const path = "docs/x.md"
	for name, body := range map[string]string{
		"a directory": "dir", "a symlink": "symlink", "a submodule": "submodule",
		"a symlink resolved to its target": "linked", "a withheld body": "big",
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.atCommit = map[string]string{"head:" + path: body}
			if _, err := r.g.fileAt(t.Context(), path, "head"); !errors.Is(err, ErrNotAFile) {
				t.Fatalf("err %v, want ErrNotAFile", err)
			}
		})
	}
}

// IsAncestor: the merge commit is a descendant of the ancestor (ahead) or the same commit
// (identical); behind and diverged are not.
func TestIsAncestor(t *testing.T) {
	r := newRig(t)
	for sha, want := range map[string]bool{"ahead": true, "identical": true, "behind": false, "diverged": false} {
		got, err := r.g.IsAncestor(t.Context(), "anc", sha)
		if err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", sha, got, err, want)
		}
	}
	// An API error, an unknown status and an absent one are errors, never "not an ancestor".
	for _, sha := range []string{"boom", "weird", "empty"} {
		if got, err := r.g.IsAncestor(t.Context(), "anc", sha); err == nil || got {
			t.Errorf("%s: %v %v, want an error", sha, got, err)
		}
	}
}

// cloud-native-ref#2515: compare's file list is three-dot — changed since the merge base — so the
// base side is read there too. Read at main's tip, another PR's change to the same file lands in
// the diff and the links-only test fails a pure link retarget as class_mismatch.
func TestFilesReadsTheBaseAtTheMergeBase(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	d, err := r.g.Diff(ctx, "main", "behind")
	if err != nil {
		t.Fatal(err)
	}
	if d.Base["docs/b.md"] != bFork || d.Head["docs/b.md"] != bHead {
		t.Fatalf("base %q head %q: the base must be the merge base, not main's tip", d.Base["docs/b.md"], d.Head["docs/b.md"])
	}
	if _, err := r.g.Diff(ctx, "main", "nobase"); err == nil || !strings.Contains(err.Error(), "merge base") {
		t.Errorf("a compare without a merge base must be an error: %v", err)
	}
}

// The installation token is minted once and reused until five minutes before it expires; the
// key and the App id are read at each mint, so a rotated key needs no restart.
func TestInstallationTokenIsCachedRefreshedAndReadsTheKeyAtUse(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	for range 3 {
		if _, err := r.g.Issue(ctx, 7); err != nil {
			t.Fatal(err)
		}
	}
	if r.gh.mints != 1 {
		t.Fatalf("minted %d tokens", r.gh.mints)
	}
	r.clk.add(54 * time.Minute) // six minutes left: still fresh
	if _, err := r.g.Issue(ctx, 7); err != nil || r.gh.mints != 1 {
		t.Fatalf("%d %v", r.gh.mints, err)
	}
	k, pemKey := newKey(t) // the owner rotates the App's key
	if err := os.WriteFile(r.keyTo, pemKey, 0o600); err != nil {
		t.Fatal(err)
	}
	r.gh.mu.Lock()
	r.gh.pub = &k.PublicKey
	r.gh.mu.Unlock()
	r.clk.add(2 * time.Minute) // four minutes left: refreshed with the new key
	if _, err := r.g.Issue(ctx, 7); err != nil || r.gh.mints != 2 {
		t.Fatalf("%d %v", r.gh.mints, err)
	}
}

// /readyz's "App token fresh" (§6.5): a call succeeded in the last three minutes.
func TestHealthyFollowsTheLastSuccess(t *testing.T) {
	r := newRig(t)
	if !r.g.Healthy(r.clk.now()) {
		t.Fatal("Connect's mint is a success")
	}
	r.clk.add(3 * time.Minute)
	if r.g.Healthy(r.clk.now()) {
		t.Fatal("three minutes without a success is stale")
	}
	if err := r.g.RemoveLabel(t.Context(), 7, "locked"); err == nil {
		t.Fatal("refused")
	}
	if r.g.Healthy(r.clk.now()) {
		t.Fatal("a failed call is not a success")
	}
	if err := r.g.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !r.g.Healthy(r.clk.now()) {
		t.Fatal("a successful ping")
	}
	if r.g.Healthy(r.clk.now().Add(-time.Second)) {
		t.Fatal("a success in the future of now is not trusted")
	}
}

func TestConnectRefuses(t *testing.T) {
	base := newRig(t)
	_, otherKey := newKey(t)
	for name, c := range map[string]struct {
		edit func(t *testing.T, o *Options)
		why  string
	}{
		"an http API":         {func(_ *testing.T, o *Options) { o.APIURL = strings.Replace(o.APIURL, "https://", "http://", 1) }, "must be https://<host>/"},
		"an API with no host": {func(_ *testing.T, o *Options) { o.APIURL = "https:///" }, "must be https://<host>/"},
		"userinfo in the API": {func(_ *testing.T, o *Options) { o.APIURL = strings.Replace(o.APIURL, "https://", "https://u:p@", 1) }, "must be https://<host>/"},
		"a repository path":   {func(_ *testing.T, o *Options) { o.Repository = "Smana/demo/x" }, "owner/name"},
		"no owner":            {func(_ *testing.T, o *Options) { o.Repository = "/demo" }, "owner/name"},
		"no HTTP client":      {func(_ *testing.T, o *Options) { o.HTTP = nil }, "HTTP"},
		"no clock":            {func(_ *testing.T, o *Options) { o.Now = nil }, "clock"},
		"no user agent":       {func(_ *testing.T, o *Options) { o.UserAgent = "" }, "user agent"},
		"a non-numeric id":    {func(t *testing.T, o *Options) { o.AppIDFile = write(t, "abc") }, "app id"},
		"a zero id":           {func(t *testing.T, o *Options) { o.AppIDFile = write(t, "0") }, "app id"},
		"a missing id":        {func(_ *testing.T, o *Options) { o.AppIDFile = "/nonexistent/app_id" }, "app id"},
		"not a key":           {func(t *testing.T, o *Options) { o.PrivateKeyFile = write(t, "not a key") }, "private key"},
		"another App's key":   {func(t *testing.T, o *Options) { o.PrivateKeyFile = write(t, string(otherKey)) }, "401"},
		"not installed":       {func(_ *testing.T, o *Options) { o.Repository = "Smana/other" }, "not installed"},
		"no installation id":  {func(_ *testing.T, o *Options) { o.Repository = "Smana/zero" }, "no id"},
	} {
		t.Run(name, func(t *testing.T) {
			o := base.opts
			c.edit(t, &o)
			_, err := Connect(t.Context(), o)
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Fatalf("err = %v, want one naming %q", err, c.why)
			}
		})
	}
}

// A mint reply GitHub never sends is refused, and never logged: the error names the status only.
func TestConnectRefusesABadMint(t *testing.T) {
	for name, reply := range map[string]string{
		"no token":      `{"expires_at":"2026-09-30T11:00:00Z"}`,
		"no expiry":     `{"token":"ghs_secret"}`,
		"already spent": `{"token":"ghs_secret","expires_at":"2026-09-30T09:00:00Z"}`,
		"not JSON":      `ghs_secret`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.mint = func(w http.ResponseWriter) bool { _, _ = io.WriteString(w, reply); return true }
			r.gh.mu.Unlock()
			_, err := Connect(t.Context(), r.opts)
			if err == nil || strings.Contains(err.Error(), "ghs_secret") {
				t.Fatalf("err = %v", err)
			}
		})
	}
	r := newRig(t)
	r.gh.mu.Lock()
	r.gh.mint = func(w http.ResponseWriter) bool {
		http.Error(w, "ghs_secret", http.StatusInternalServerError)
		return true
	}
	r.gh.mu.Unlock()
	if _, err := Connect(t.Context(), r.opts); err == nil || strings.Contains(err.Error(), "ghs_secret") {
		t.Fatalf("err = %v", err)
	}
}

// The installation token goes to the API host only: a request anywhere else, a redirect's
// target included, never carries it.
func TestTheTokenGoesToTheAPIHostOnly(t *testing.T) {
	r := newRig(t)
	var got string
	other := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		got = req.Header.Get("Authorization")
	}))
	defer other.Close()
	roots := x509.NewCertPool()
	roots.AddCert(other.Certificate())
	hc := r.g.authed(httpx.New(5*time.Second, roots))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, other.URL+"/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "" {
		t.Fatalf("another host got %q", got)
	}
}

type recorder struct{ got *http.Request }

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.got = req
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
}

// Plain http to the API host never carries the token either: it would cross the wire in clear.
func TestTheTokenNeverGoesOverPlainHTTP(t *testing.T) {
	r := newRig(t)
	for scheme, want := range map[string]bool{"http": false, "https": true} {
		rec := &recorder{}
		a := &auth{base: rec, host: r.g.api.Host, agent: "agent-factory/test", tokens: r.g.tokens}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, scheme+"://"+r.g.api.Host+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := a.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := rec.got.Header.Get("Authorization") != ""; got != want {
			t.Errorf("%s: token sent = %v", scheme, got)
		}
		if req.Header.Get("Authorization") != "" {
			t.Error("the caller's request is never modified")
		}
	}
}

func TestHealthyIsFalseBeforeAnyCall(t *testing.T) {
	now := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	if (&GitHub{now: func() time.Time { return now }}).Healthy(now) {
		t.Fatal("no call yet, no fresh token")
	}
}

// Checked tells a connection never tried from one that failed: false until the first call,
// whatever it answers, then true for good.
func TestCheckedAfterTheFirstCall(t *testing.T) {
	now := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	g := &GitHub{now: func() time.Time { return now }}
	if g.Checked() {
		t.Fatal("no call yet")
	}
	g.mark(errors.New("refused"))
	if !g.Checked() || g.Healthy(now) {
		t.Fatal("a failed call is a check, and no success")
	}
	if r := newRig(t); !r.g.Checked() {
		t.Fatal("Connect's mint is a call")
	}
}

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TW4 (the 7.4 review): the mint body is pinned per connection. The factory connection keeps
// its App's scope; the merger connection carries the merger profile — checks and statuses read,
// contents and pull requests write — and a mint asking beyond the App's scope fails, as GitHub
// refuses it (the fail-loud contract of app.go's permissions()).
func TestEachConnectionMintsItsOwnScope(t *testing.T) {
	r := newRig(t) // the factory connection: its mint pins the factory scope
	r.gh.setWantPerms(MergerPermissions(false, false, false))
	o := r.opts
	o.Permissions = MergerPermissions(false, false, false)
	if _, err := Connect(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	got := r.gh.mintedPerms()
	if len(got) != 2 {
		t.Fatalf("two connections, two mints: %d", len(got))
	}
	if !maps.Equal(got[0], permissions()) {
		t.Fatalf("the factory connection mints its App's scope: %v", got[0])
	}
	if !maps.Equal(got[1], MergerPermissions(false, false, false)) {
		t.Fatalf("the merger connection mints the merger profile: %v", got[1])
	}
}

func TestATokenBeyondTheAppsScopeFailsToMint(t *testing.T) {
	r := newRig(t)
	o := r.opts
	o.Permissions = MergerPermissions(false, false, false) // checks:read is beyond the factory App
	if _, err := Connect(t.Context(), o); err == nil || !strings.Contains(err.Error(), "mint an installation token") {
		t.Fatalf("a token beyond the App's scope must fail the mint: %v", err)
	}
}

// RerunCheck re-runs the Actions job of the check run id; a refusal (the run is still going) is an error.
func TestRerunCheckPostsTheJobRerun(t *testing.T) {
	r := newRig(t)
	if err := r.g.RerunCheck(t.Context(), 4242); err != nil {
		t.Fatal(err)
	}
	if err := r.g.RerunCheck(t.Context(), 403); err == nil {
		t.Fatal("a refused re-run must be an error")
	}
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	if !slices.Contains(r.gh.calls, "POST /repos/Smana/demo/actions/jobs/4242/rerun") {
		t.Fatalf("calls: %v", r.gh.calls)
	}
}

// ghFake is a rig whose GitHub serves the REST reads the snapshot's routes do not: each path
// answers its body to a request carrying the installation token, and a path no test gave is
// GitHub's 404.
func ghFake(t *testing.T, routes map[string]string) *rig {
	t.Helper()
	r := newRig(t)
	r.gh.mu.Lock()
	r.gh.extra = maps.Clone(routes)
	r.gh.mu.Unlock()
	return r
}

// CD12: a failing check's annotations are what the revision brief quotes, and a merge App that cannot read them
// says so instead of failing the pass.
func TestCheckAnnotations(t *testing.T) {
	srv := ghFake(t, map[string]string{
		"/repos/Smana/demo/check-runs/9001/annotations": `[{"path":"docs/install.md","start_line":14,"annotation_level":"failure","message":"dead link"}]`,
	})
	got, err := srv.g.CheckAnnotations(t.Context(), 9001)
	if err != nil || len(got) != 1 || got[0].Path != "docs/install.md" || got[0].StartLine != 14 {
		t.Fatalf("%+v %v", got, err)
	}
}

// The brief quotes evidence, so the read is bounded: one page of 50 annotations, and 500 runes of a
// message a check may otherwise make as long as it likes, cut on a rune boundary and marked as cut.
func TestCheckAnnotationsBoundsItsEvidence(t *testing.T) {
	long := strings.Repeat("\u00e9", 600)
	as := make([]string, 60)
	for i := range as {
		as[i] = fmt.Sprintf(`{"path":"docs/a.md","start_line":%d,"annotation_level":"failure","message":%q}`, i+1, long)
	}
	srv := ghFake(t, map[string]string{
		"/repos/Smana/demo/check-runs/9002/annotations": `[` + strings.Join(as, ",") + `]`,
	})
	got, err := srv.g.CheckAnnotations(t.Context(), 9002)
	if err != nil || len(got) != maxAnnotations {
		t.Fatalf("%d annotations %v", len(got), err)
	}
	if m := got[0].Message; utf8.RuneCountInString(m) != maxAnnotationMessage || !strings.HasSuffix(m, "\u2026") ||
		!utf8.ValidString(m) || !strings.HasPrefix(m, "\u00e9") {
		t.Fatalf("%d bytes, cut where: %q", len(m), m)
	}
	// The page is what bounds the read at GitHub's end, so the request asks for one.
	if q := strings.Join(srv.gh.queries(), " "); !strings.Contains(q, "per_page=50") {
		t.Fatalf("per_page: %q", q)
	}
	// A short message is quoted as the check wrote it: no marker, no reshaping.
	short := ghFake(t, map[string]string{
		"/repos/Smana/demo/check-runs/9003/annotations": `[{"path":"a.md","start_line":3,"annotation_level":"warning","message":"ok"}]`,
	})
	if got, err := short.g.CheckAnnotations(t.Context(), 9003); err != nil || len(got) != 1 || got[0].Message != "ok" ||
		got[0].Level != "warning" || got[0].StartLine != 3 {
		t.Fatalf("%+v %v", got, err)
	}
}

// I3: a failing run's summary is read on its own, by id: the output title, else the summary's first line.
func TestCheckRunSummary(t *testing.T) {
	srv := ghFake(t, map[string]string{
		"/repos/Smana/demo/check-runs/9101": `{"id":9101,"output":{"title":"","summary":"\n\n  3 issues:   unused\n` + strings.Repeat("x", 70000) + `"}}`,
		"/repos/Smana/demo/check-runs/9102": `{"id":9102,"output":{"title":"tflint failed","summary":"ignored"}}`,
	})
	if got, err := srv.g.CheckRunSummary(t.Context(), 9101); err != nil || got != "3 issues: unused" {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := srv.g.CheckRunSummary(t.Context(), 9102); err != nil || got != "tflint failed" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := srv.g.CheckRunSummary(t.Context(), 9103); err == nil {
		t.Fatal("an unknown run read")
	}
}

// queries are the query strings of the extra reads served so far, in order.
func (g *fakeGitHub) queries() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.extraQueries)
}

// A check run GitHub refuses to serve — a merger App without checks: read, a run it cannot see —
// is an error, never an empty list that would read as "the check annotated nothing".
func TestCheckAnnotationsReportsARefusal(t *testing.T) {
	r := newRig(t) // no route serves it: the fake answers GitHub's 404
	if as, err := r.g.CheckAnnotations(t.Context(), 9005); err == nil || as != nil {
		t.Fatalf("%+v %v", as, err)
	}
}

func TestMergerPermissionsAskForActionsOnlyToRerun(t *testing.T) {
	if _, ok := MergerPermissions(false, false, false)["actions"]; ok {
		t.Fatal("re-run off must not ask for actions")
	}
	if got := MergerPermissions(true, false, false)["actions"]; got != "write" {
		t.Fatalf("actions: %q", got)
	}
}

// v2 D1: the breaker's labels are written only once a class is live, so a shadow-only App that
// was never granted issues: write keeps minting.
func TestMergerPermissionsAskForIssuesOnlyToLabel(t *testing.T) {
	if _, ok := MergerPermissions(false, false, false)["issues"]; ok {
		t.Fatal("no live class must not ask for issues")
	}
	if got := MergerPermissions(false, true, false)["issues"]; got != "write" {
		t.Fatalf("issues: %q", got)
	}
}

type closeSpy struct {
	io.Reader
	closed *bool
}

func (c closeSpy) Close() error { *c.closed = true; return nil }

type spyRT struct {
	base   http.RoundTripper
	closed bool
}

func (s *spyRT) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := s.base.RoundTrip(r)
	if err == nil {
		resp.Body = closeSpy{Reader: resp.Body, closed: &s.closed}
	}
	return resp, err
}

func TestStatusRTErrorsOn4xxAndFollowsRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/ok", http.StatusTemporaryRedirect)
		case "/ok":
			_, _ = io.WriteString(w, `{"data":{}}`)
		default:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, "secret body")
		}
	}))
	defer srv.Close()
	spy := &spyRT{base: srv.Client().Transport}
	hc := &http.Client{Transport: statusRT{base: spy}}

	resp, err := hc.Do(mustReq(t, srv.URL+"/start"))
	if err != nil {
		t.Fatalf("a redirect must be followed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("redirect ended at %d", resp.StatusCode)
	}

	spy.closed = false
	_, err = hc.Do(mustReq(t, srv.URL+"/conflict")) //nolint:bodyclose // the error path has no response
	var se *statusError
	if !errors.As(err, &se) || se.code != http.StatusConflict {
		t.Fatalf("a 409 is a statusError: %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("the body must not reach the error: %v", err)
	}
	if !spy.closed {
		t.Fatal("the body must be closed")
	}
}

func mustReq(t *testing.T, u string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// v2 D4/D5: GitHub's collaborator permission, 404 meaning none; anything else unanswered is an
// error, never an answer, and a login is checked before it reaches the path.
func TestPermissionIsGitHubsAnswer(t *testing.T) {
	r := newRig(t)
	for login, want := range map[string]string{"writer": "write", "stranger": "none"} {
		if got, err := r.g.Permission(t.Context(), login); got != want || err != nil {
			t.Errorf("%s: %q %v", login, got, err)
		}
	}
	for _, login := range []string{"flaky", "empty", "../../x", ""} {
		if got, err := r.g.Permission(t.Context(), login); err == nil {
			t.Errorf("%q: %q answered", login, got)
		}
	}
}

func TestUserLoginReadsTheCurrentLogin(t *testing.T) {
	r := newRig(t)
	if got, err := r.g.UserLogin(t.Context(), 583231); got != "octocat" || err != nil {
		t.Fatalf("%q %v", got, err)
	}
	for _, id := range []int64{7, 0, -1} {
		if got, err := r.g.UserLogin(t.Context(), id); err == nil {
			t.Errorf("%d: %q", id, got)
		}
	}
	if r.g.Repository() != "Smana/demo" {
		t.Fatal(r.g.Repository())
	}
}

// v2 D7, N3: the fence file on the default branch, under the one name it has there; absent is an
// answer, a failure is not, and both names together are refused. Both are read at one commit.
func TestFenceFileReadsTheDefaultBranch(t *testing.T) {
	const head, is, was = "0123456789abcdef0123456789abcdef01234567", ".github/maku.yaml", ".github/agent-factory.yaml"
	for name, c := range map[string]struct {
		files map[string]string // "!" fails the read
		path  string
		found bool
		err   error // nil, or any error when it is errAny
	}{
		"neither":           {files: map[string]string{"": "tree:.github README.md", ".github": "tree:.github/CODEOWNERS"}, path: is},
		"no .github at all": {files: map[string]string{"": "tree:README.md"}, path: is},
		// A 404 also answers an access lost since the head was read, and a commit one of GitHub's
		// replicas has not received: neither says the file is gone.
		"404 for the whole commit":        {path: is, err: errAny},
		"404 for a file the commit holds": {files: map[string]string{"": "tree:.github", ".github": "tree:" + is}, path: is, err: errAny},
		"the commit's tree not read":      {files: map[string]string{"": "tree:.github", ".github": "!"}, path: is, err: errAny},
		"a truncated body":                {files: map[string]string{is: "cut"}, path: is, err: errAny},
		"the old name":                    {files: map[string]string{was: "factory: aws-0\n"}, path: was, found: true},
		"the new name":                    {files: map[string]string{is: "factory: aws-0\n"}, path: is, found: true},
		"both names":                      {files: map[string]string{was: "factory: aws-0\n", is: "factory: aws-0\n"}, path: is, err: repopath.ErrBoth},
		"the new read fails":              {files: map[string]string{was: "factory: aws-0\n", is: "!"}, path: is, err: errAny},
		"the old read fails":              {files: map[string]string{was: "!", is: "factory: aws-0\n"}, path: was, err: errAny},
		"a symlink is no file":            {files: map[string]string{is: "symlink"}, path: is, err: ErrNotAFile},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.head = head
			r.gh.atCommit = map[string]string{}
			for p, body := range c.files {
				r.gh.atCommit[head+":"+p] = body
			}
			r.gh.mu.Unlock()
			path, body, found, err := r.g.FenceFile(t.Context())
			if path != c.path || found != c.found || (err != nil) != (c.err != nil) || (c.err != nil && c.err != errAny && !errors.Is(err, c.err)) { //nolint:errorlint // the table's own marker
				t.Fatalf("%q %q %v %v", path, body, found, err)
			}
			if c.found && string(body) != "factory: aws-0\n" {
				t.Fatalf("body %q", body)
			}
		})
	}
	if _, _, _, err := newRig(t).g.FenceFile(t.Context()); err == nil {
		t.Fatal("no head commit read is an error, never an absent file")
	}
}

// errAny marks a table row that wants some error, whichever.
var errAny = errors.New("any error")

// Scoper design SC3: a steering note on the default branch, with its blob sha; absent is an
// answer, a failure is not.
func TestDefaultBranchFileReadsASteeringNote(t *testing.T) {
	r := newRig(t)
	const p = ".github/agent-factory/steering/docs.md"
	if _, _, found, err := r.g.DefaultBranchFile(t.Context(), p); found || err != nil {
		t.Fatalf("absent: %v %v", found, err)
	}
	r.gh.mu.Lock()
	r.gh.steer = map[string]string{p: "## Verify\n- x\n"}
	r.gh.mu.Unlock()
	text, sha, found, err := r.g.DefaultBranchFile(t.Context(), p)
	if !found || err != nil || text != "## Verify\n- x\n" || sha != "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f" {
		t.Fatalf("present: %q %q %v %v", text, sha, found, err)
	}
	r.gh.mu.Lock()
	r.gh.steer[p] = "!"
	r.gh.mu.Unlock()
	if _, _, _, err := r.g.DefaultBranchFile(t.Context(), p); err == nil {
		t.Fatal("a failed read is an error")
	}
}

// A path that is never a readable note (a directory, a file over 1 MB, a symlink, a submodule) is
// ErrNotAFile: retrying cannot change it, so the caller proceeds unsteered.
func TestDefaultBranchFileNeverReadable(t *testing.T) {
	const p = ".github/agent-factory/steering/docs.md"
	for name, body := range map[string]string{"an oversized file": "big", "a directory": "dir", "a symlink": "symlink", "a submodule": "submodule", "a symlink resolved to its target": "linked"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.steer = map[string]string{p: body}
			r.gh.mu.Unlock()
			if _, _, found, err := r.g.DefaultBranchFile(t.Context(), p); !errors.Is(err, ErrNotAFile) || found {
				t.Fatalf("found %v err %v, want ErrNotAFile", found, err)
			}
		})
	}
}

// A 403, a 5xx or a network failure is retryable: an error that is not ErrNotAFile, never "no note" (SC4).
func TestDefaultBranchFileFailsClosed(t *testing.T) {
	const p = ".github/agent-factory/steering/docs.md"
	for name, body := range map[string]string{"a 403": "denied", "a 500": "!"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.steer = map[string]string{p: body}
			r.gh.mu.Unlock()
			if _, _, found, err := r.g.DefaultBranchFile(t.Context(), p); err == nil || found || errors.Is(err, ErrNotAFile) {
				t.Fatalf("found %v err %v, want a retryable error", found, err)
			}
		})
	}
}

// Splitter design SL8, SL12: a part's issue is created with its labels and read back with the
// numeric id the sub-issues API takes; the link posts that id; a parent closes as completed; the
// parts are listed open or closed, pull requests left out.
func TestIssuesAreOpenedLinkedAndClosed(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	iss, err := r.g.CreateIssue(ctx, "Part 1 of 2 of #7", "body", []string{"factory/child-of:#7", "class:docs"})
	if err != nil || iss.Number != 31 || iss.ID != 3101 || iss.State != "OPEN" || iss.Author != "ogenki-agent-factory[bot]" ||
		!slices.Equal(iss.Labels, []string{"factory/child-of:#7", "class:docs"}) {
		t.Fatalf("%+v %v", iss, err)
	}
	if err := r.g.AddSubIssue(ctx, 7, iss.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.g.CloseIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	all, err := r.g.IssuesLabelled(ctx, "factory/child-of:#7")
	if err != nil || len(all) != 1 || all[0].Number != 31 || all[0].ID != 3101 || !strings.Contains(all[0].Body, "split=3buqdlot/1") {
		t.Fatalf("%+v %v", all, err)
	}
}

// The render gate asks GitHub with this repository as the context, as an issue here would be read,
// and a refusal, a rate limit among them, is an error and never an empty page.
func TestRenderMarkdown(t *testing.T) {
	r := newRig(t)
	html, err := r.g.RenderMarkdown(t.Context(), "hello")
	if err != nil || html != "<p>hello gfm Smana/demo</p>" {
		t.Fatalf("%q %v", html, err)
	}
	if html, err := r.g.RenderMarkdown(t.Context(), "refused"); err == nil || html != "" {
		t.Fatalf("a 403 was swallowed: %q %v", html, err)
	}
}

// A list that does not fit one page is an error, never a short list read as a missing part (a
// duplicate child); a refused create, link or close returns the forge's error.
func TestIssueCallsFailLoudly(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	if _, err := r.g.IssuesLabelled(ctx, "factory/child-of:#9"); err == nil {
		t.Error("a second page was ignored")
	}
	if _, err := r.g.CreateIssue(ctx, "refused", "b", nil); err == nil {
		t.Error("a 422 on create was swallowed")
	}
	if err := r.g.AddSubIssue(ctx, 8, 1); err == nil {
		t.Error("a 422 on the link was swallowed")
	}
	if err := r.g.CloseIssue(ctx, 8); err == nil {
		t.Error("a 404 on close was swallowed")
	}
}

func TestMergedSinceSearchesMergedPullRequestsSince(t *testing.T) {
	r := newRig(t)
	since := time.Date(2026, 10, 16, 10, 0, 0, 0, time.UTC)
	ps, err := r.g.MergedSince(t.Context(), since)
	if err != nil {
		t.Fatal(err)
	}
	b := r.gh.graphqlBodies()
	var in struct{ Variables map[string]any }
	if err := json.Unmarshal([]byte(b[len(b)-1]), &in); err != nil || in.Variables["q"] != "repo:Smana/demo is:pr is:merged merged:>=2026-10-16T10:00:00Z" {
		t.Fatalf("the search sent: %v %s", err, b[len(b)-1])
	}
	want := []MergedPull{
		{Number: 51, Author: "renovate[bot]", HeadRef: "renovate/x", MergeCommitSHA: "m51", Title: "chore(deps): bump x", Commits: 3, ParentPulls: []int{51},
			MergedAt: time.Date(2026, 10, 17, 8, 0, 0, 0, time.UTC), Labels: []string{"factory/merged:deps-patch", "dependencies"}},
		{Number: 52, Author: "Smana", HeadRef: "fix/y", Title: "fix: y", Commits: 1, MergedAt: time.Date(2026, 10, 18, 8, 0, 0, 0, time.UTC)},
	}
	if len(ps) != 2 || !reflect.DeepEqual(ps, want) {
		t.Fatalf("%+v", ps)
	}
}

// A closed window searches both ends, in UTC.
func TestMergedBetweenSearchesTheWindow(t *testing.T) {
	r := newRig(t)
	from := time.Date(2026, 10, 16, 12, 0, 0, 0, time.FixedZone("CEST", 7200))
	if _, err := r.g.MergedBetween(t.Context(), from, from.Add(168*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b := r.gh.graphqlBodies()
	var in struct{ Variables map[string]any }
	want := "repo:Smana/demo is:pr is:merged merged:2026-10-16T10:00:00Z..2026-10-23T10:00:00Z"
	if err := json.Unmarshal([]byte(b[len(b)-1]), &in); err != nil || in.Variables["q"] != want {
		t.Fatalf("the search sent: %v %s", err, b[len(b)-1])
	}
}

// A hundred results may be the first hundred of more: the caller narrows since, it is never
// handed a window that looks whole.
func TestMergedSinceAtTheWindowIsTruncated(t *testing.T) {
	r := newRig(t)
	_, err := r.g.MergedSince(t.Context(), time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, ErrMergedTruncated) {
		t.Fatalf("%v", err)
	}
}

// A closed window that fills the page is as truncated as an open one.
func TestMergedBetweenAtTheWindowIsTruncated(t *testing.T) {
	r := newRig(t)
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	ps, err := r.g.MergedBetween(t.Context(), from, from.Add(168*time.Hour))
	if !errors.Is(err, ErrMergedTruncated) || ps != nil {
		t.Fatalf("%v %v", ps, err)
	}
}

func TestPullFilesMapsThePatchAndTheRename(t *testing.T) {
	r := newRig(t)
	fs, err := r.g.PullFiles(t.Context(), 20)
	if err != nil {
		t.Fatal(err)
	}
	want := []FilePatch{{Path: "a.yaml", Status: "modified", Patch: "@@ -1 +1 @@\n-a\n+b"},
		{Path: "new.yaml", Previous: "old.yaml", Status: "renamed"},
		{Path: "big.yaml", Status: "modified", PatchMissing: true}, {Path: "img.png", Status: "modified", PatchMissing: true},
		{Path: "empty.yaml", Status: "added"}}
	if !reflect.DeepEqual(fs, want) {
		t.Fatalf("%+v", fs)
	}
}

// GitHub lists 3,000 files at most: a list that reaches it may be missing some, so it is an error.
func TestPullFilesAtGitHubsCapIsAnError(t *testing.T) {
	r := newRig(t)
	if fs, err := r.g.PullFiles(t.Context(), 21); err == nil || fs != nil {
		t.Fatalf("%d files, %v", len(fs), err)
	}
}

func TestBlameAtParentMapsTheRanges(t *testing.T) {
	r := newRig(t)
	rs, err := r.g.BlameAtParent(t.Context(), "m51", "a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rs, []BlameRange{{Start: 1, End: 9, Commit: "aaa"}, {Start: 10, End: 12, Commit: "bbb"}}) {
		t.Fatalf("%+v", rs)
	}
	b := r.gh.graphqlBodies()
	if last := b[len(b)-1]; !strings.Contains(last, "parents(first: 1)") || !strings.Contains(last, "blame(path:") {
		t.Fatalf("the query: %s", last)
	}
}

// A file the parent does not have, and a null blame, are ErrNoBlame: "nothing blamed" is never
// told apart from "no overlap" by an empty answer. Any other failure is a plain error.
func TestBlameAtParentOfAMissingFileIsErrNoBlameAndOtherFailuresAreErrors(t *testing.T) {
	r := newRig(t)
	for _, p := range []string{"gone.yaml", "missing.yaml"} {
		if rs, err := r.g.BlameAtParent(t.Context(), "m51", p); !errors.Is(err, ErrNoBlame) || rs != nil {
			t.Fatalf("%s: %+v %v", p, rs, err)
		}
	}
	if rs, err := r.g.BlameAtParent(t.Context(), "m51", "boom.yaml"); err == nil || errors.Is(err, ErrNoBlame) || rs != nil {
		t.Fatalf("%+v %v", rs, err)
	}
}

// More labels than the 20 read: a label may be unseen, so the read is truncated.
func TestMergedSinceWithUnreadLabelsIsTruncated(t *testing.T) {
	r := newRig(t)
	if ps, err := r.g.MergedSince(t.Context(), time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)); !errors.Is(err, ErrMergedTruncated) || ps != nil {
		t.Fatalf("%+v %v", ps, err)
	}
}

func TestMultiCommitRebase(t *testing.T) {
	for name, c := range map[string]struct {
		p    MergedPull
		want bool
	}{
		"squash of three":          {MergedPull{Number: 5, Commits: 3, ParentPulls: []int{4}}, false},
		"rebase of three":          {MergedPull{Number: 5, Commits: 3, ParentPulls: []int{5}}, true},
		"rebase of one":            {MergedPull{Number: 5, Commits: 1, ParentPulls: []int{5}}, false},
		"parent unassociated":      {MergedPull{Number: 5, Commits: 3}, true}, // GitHub may lag: unread, not a squash
		"one commit, unassociated": {MergedPull{Number: 5, Commits: 1}, false},
	} {
		if got := c.p.MultiCommitRebase(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A label that accumulates is read since a time and across pages, so the follow-up lookup does not
// stop at the first 100 issues of the repository's life.
func TestIssuesLabelledSinceReadsEveryPage(t *testing.T) {
	r := newRig(t)
	got, err := r.g.IssuesLabelledSince(t.Context(), "factory/proposed", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(got) != 2 || got[1].Number != 77 {
		t.Fatalf("%+v %v", got, err)
	}
	wantClosed := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	if !got[0].ClosedAt.Equal(wantClosed) || got[0].StateReason != "not_planned" {
		t.Fatalf("restIssue ClosedAt/StateReason = %+v, want ClosedAt=%v StateReason=not_planned", got[0], wantClosed)
	}

	gqlIss, err := r.g.Issue(t.Context(), 18)
	if err != nil {
		t.Fatal(err)
	}
	wantGQLCreated := time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)
	wantGQLClosed := time.Date(2026, 9, 28, 10, 0, 0, 0, time.UTC)
	if gqlIss.StateReason != "completed" || !gqlIss.CreatedAt.Equal(wantGQLCreated) || !gqlIss.ClosedAt.Equal(wantGQLClosed) {
		t.Fatalf("GraphQL Issue ClosedAt/CreatedAt/StateReason = %+v", gqlIss)
	}
}

func TestCommitReadsOneCommitsMessage(t *testing.T) {
	r := newRig(t)
	c, err := r.g.Commit(t.Context(), "c1")
	if err != nil || c.SHA != "c1" || c.Author != "ogenki-agents[bot]" || c.Trailer("Agent-Run") != "r1" {
		t.Fatalf("%+v %v", c, err)
	}
	if !slices.Equal(c.Parents, []string{"p1"}) || len(c.Stats) != 2 || c.Stats[1].Previous != "old.py" || c.Stats[1].Status != "renamed" || c.Subject() != "test: pin it" {
		t.Fatalf("parents %v stats %v subject %q", c.Parents, c.Stats, c.Subject())
	}
	if _, err := r.g.Commit(t.Context(), "nope"); err == nil {
		t.Fatal("an unknown sha must be an error")
	}
}

func TestTrailersReadsEveryValueOfTheLastParagraph(t *testing.T) {
	c := Commit{Message: "test: pin it\n\nAgent-Contract-File: x\n\nbody\n\nAgent-Contract-File: tests/a.py\nAgent-Contract-Id: a::t1\nAgent-Contract-File: tests/b.py\n"}
	if got := c.Trailers("Agent-Contract-File"); !slices.Equal(got, []string{"tests/a.py", "tests/b.py"}) {
		t.Fatalf("%v", got)
	}
	if got := (Commit{Message: "subject only"}).Trailers("Agent-Contract-File"); got != nil {
		t.Fatalf("%v", got)
	}
}

func TestChangedFilesListsTheCompare(t *testing.T) {
	r := newRig(t)
	fs, err := r.g.ChangedFiles(t.Context(), "c1", "three")
	if err != nil || !slices.Equal(fs, []string{"a.py", "b.py", "new.py", "old.py"}) {
		t.Fatalf("%v %v", fs, err)
	}
	if _, err := r.g.ChangedFiles(t.Context(), "c1", "diverged"); !errors.Is(err, ErrNotDescendant) {
		t.Fatalf("diverged: %v", err)
	}
	if _, err := r.g.ChangedFiles(t.Context(), "c1", "big"); !errors.Is(err, ErrDiffTooLarge) {
		t.Fatalf("a full page must fail closed: %v", err)
	}
	// More commits than a page: GitHub puts the files on the last page, so an empty list is no answer.
	if fs, err := r.g.ChangedFiles(t.Context(), "c1", "many"); !errors.Is(err, ErrDiffTooLarge) || fs != nil {
		t.Fatalf("two pages of commits must fail closed: %v %v", fs, err)
	}
	if _, err := r.g.Diff(t.Context(), "c1", "many"); !errors.Is(err, ErrDiffTooLarge) {
		t.Fatalf("Diff reads the same compare: %v", err)
	}
}

// H-3: a compare lists at most maxChangedFiles (300) files, so a listing that long may hide more,
// whatever the class's maxPatchFiles allows: Diff refuses it, as ChangedFiles does. One fewer is
// the whole list, and Diff goes on to read it.
func TestDiffRefusesAListingAtGitHubsFileCap(t *testing.T) {
	r := newRig(t)
	if _, err := r.g.Diff(t.Context(), "c1", "big"); !errors.Is(err, ErrDiffTooLarge) {
		t.Fatalf("300 files: %v, want ErrDiffTooLarge", err)
	}
	// c1...wide carries no merge base: reaching that check proves the count let 299 files through.
	if _, err := r.g.Diff(t.Context(), "c1", "wide"); errors.Is(err, ErrDiffTooLarge) || err == nil || !strings.Contains(err.Error(), "merge base") {
		t.Fatalf("299 files: %v, want the merge-base check, not ErrDiffTooLarge", err)
	}
}

// D3 (H-2): main's checks are read to the last page, up to ten pages of 100: a failure on page 2
// is seen, and a listing still going at the cap reads as running, never as green.
func TestCommitChecksReadsEveryPageUpToTheCap(t *testing.T) {
	r := newRig(t)
	runs, err := r.g.CommitChecks(t.Context(), "paged")
	if err != nil || len(runs) != 101 || runs[100].State != "FAILURE" {
		t.Fatalf("%d runs, %v: the failure on page 2 is read", len(runs), err)
	}
	if runs, err = r.g.CommitChecks(t.Context(), "endless"); err != nil || len(runs) != 1001 {
		t.Fatalf("%d runs, %v: ten pages, then the cap", len(runs), err)
	}
	for _, c := range runs[:len(runs)-1] {
		if c.State != "PENDING" {
			t.Fatalf("a capped listing is never green: %+v", c)
		}
	}
}

// D3: the cap adds the CheckListTruncated marker (PENDING), so the unread tail cannot read green
// through a watched name; a failure read before the cap stays a failure.
func TestCommitChecksCapMarksTheListingAndKeepsFailures(t *testing.T) {
	r := newRig(t)
	runs, err := r.g.CommitChecks(t.Context(), "endless")
	if err != nil || len(runs) != 1001 || runs[1000].Name != CheckListTruncated || runs[1000].State != "PENDING" {
		t.Fatalf("%d runs, %v: the capped listing ends with the marker", len(runs), err)
	}
	if runs, err = r.g.CommitChecks(t.Context(), "endlessred"); err != nil || len(runs) != 902 { // page 2 holds the one failure
		t.Fatalf("%d runs, %v", len(runs), err)
	}
	if runs[901].Name != CheckListTruncated || runs[100].State != "FAILURE" {
		t.Fatalf("a failure on a capped listing stays FAILURE: %+v", runs[100])
	}
}

// F-3: GitHub refusing a comment for good (the issue deleted, issues turned off, the issue locked)
// is a *PermanentError, on the marker read as on the post; a 403 that is no lock, or a 5xx, is not.
func TestACommentRefusedForGoodIsPermanent(t *testing.T) {
	r := newRig(t)
	for name, c := range map[string]struct {
		n         int
		permanent bool
	}{
		"deleted": {404, true}, "issues off": {410, true}, "locked": {423, true},
		"forbidden otherwise": {403, false}, "a server error": {502, false},
	} {
		t.Run(name, func(t *testing.T) {
			var pe *PermanentError
			if err := r.g.Comment(t.Context(), c.n, "hello"); err == nil || errors.As(err, &pe) != c.permanent {
				t.Fatalf("%v", err)
			}
		})
	}
	var pe *PermanentError
	if _, err := r.g.RecentComments(t.Context(), 404); !errors.As(err, &pe) || pe.Status != http.StatusNotFound {
		t.Fatalf("the marker read of a deleted issue: %v", err)
	}
}

// K11: the poller reads each open pull request's labels from the list, in the order GitHub gives them.
func TestOpenPullRequestsCarryTheirLabels(t *testing.T) {
	r := newRig(t)
	r.gh.addOpen(openPullLabelled(21, "PR_21", "runlore[bot]", "runlore/kb-x-1", "ready-to-merge", "kb"))
	r.gh.addOpen(openPull(22, "PR_22", "runlore[bot]", "runlore/kb-y-1"))
	prs, err := r.g.OpenPullRequests(t.Context())
	if err != nil || len(prs) != 2 {
		t.Fatalf("%+v %v", prs, err)
	}
	if !slices.Equal(prs[0].Labels, []string{"ready-to-merge", "kb"}) || len(prs[1].Labels) != 0 {
		t.Fatalf("labels %v, %v", prs[0].Labels, prs[1].Labels)
	}
}

// The list is read past its first page, to a bound: ten pages, however many more GitHub has.
func TestOpenPullRequestsReadsEveryPageToItsBound(t *testing.T) {
	for name, c := range map[string]struct{ pages, want, calls int }{
		"three pages":         {pages: 2, want: 300, calls: 3},
		"more than the bound": {pages: 50, want: MaxOpenPullRequests, calls: 10},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.openPages = c.pages
			r.gh.mu.Unlock()
			prs, err := r.g.OpenPullRequests(t.Context())
			r.gh.mu.Lock()
			calls := r.gh.openListed
			r.gh.mu.Unlock()
			if err != nil || len(prs) != c.want || calls != c.calls {
				t.Fatalf("%d pull requests in %d calls (%v), want %d in %d", len(prs), calls, err, c.want, c.calls)
			}
		})
	}
}

func (g *fakeGitHub) setRepoReply(r string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.repoReply = r
}

// Public is the repository's private flag read live; a failed or malformed read is an error,
// never "public".
func TestPublicReadsTheRepositoryVisibility(t *testing.T) {
	r := newRig(t)
	for reply, want := range map[string]bool{`{"private":false}`: true, `{"private":true}`: false} {
		r.gh.setRepoReply(reply)
		if got, err := r.g.Public(t.Context()); got != want || err != nil {
			t.Errorf("%s: %v %v, want %v", reply, got, err, want)
		}
	}
	for _, reply := range []string{"500", `{"name":"demo"}`} {
		r.gh.setRepoReply(reply)
		if got, err := r.g.Public(t.Context()); got || err == nil {
			t.Errorf("%s: %v %v, want an error and not public", reply, got, err)
		}
	}
}

func TestMergerPermissionsAskForStatusesWriteOnlyForTheGateStatus(t *testing.T) {
	if got := MergerPermissions(false, false, false)["statuses"]; got != "read" {
		t.Fatalf("statuses = %q, want read", got)
	}
	if got := MergerPermissions(false, false, true)["statuses"]; got != "write" {
		t.Fatalf("statuses = %q, want write", got)
	}
}

// RepositoryInfo is the repository document as GitHub states it; a failed read or one missing its
// full name or private flag is an error, never an answer (v4 MR6's installation check).
func TestRepositoryInfoReadsTheRepositoryDocument(t *testing.T) {
	r := newRig(t)
	r.gh.setRepoReply(`{"full_name":"Smana/demo","default_branch":"main","private":true}`)
	if got, err := r.g.RepositoryInfo(t.Context()); err != nil || got != (RepositoryInfo{FullName: "Smana/demo", DefaultBranch: "main", Private: true, Visibility: "private"}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, reply := range []string{"500", `{"full_name":"Smana/demo"}`, `{"private":false}`} {
		r.gh.setRepoReply(reply)
		if _, err := r.g.RepositoryInfo(t.Context()); err == nil {
			t.Errorf("%s: no error", reply)
		}
	}
}

// v4 D3: the visibility as GitHub states it, from the private flag when the reply has none (an
// older GHES); internal is private code, as private is.
func TestRepositoryInfoVisibility(t *testing.T) {
	r := newRig(t)
	for reply, want := range map[string]struct {
		visibility string
		private    bool
	}{
		`{"full_name":"o/r","private":false,"visibility":"public"}`:   {"public", false},
		`{"full_name":"o/r","private":true,"visibility":"private"}`:   {"private", true},
		`{"full_name":"o/r","private":true,"visibility":"internal"}`:  {"internal", true},
		`{"full_name":"o/r","private":false,"visibility":"internal"}`: {"internal", true},
		`{"full_name":"o/r","private":true}`:                          {"private", true},
		`{"full_name":"o/r","private":false}`:                         {"public", false},
		`{"full_name":"o/r","private":false,"visibility":"Public"}`:   {"public", false},
	} {
		r.gh.setRepoReply(reply)
		got, err := r.g.RepositoryInfo(t.Context())
		if err != nil || got.Visibility != want.visibility || got.PrivateCode() != want.private {
			t.Errorf("%s: %+v %v, want %+v", reply, got, err, want)
		}
	}
}

// v4 MR7: a file at an exact 40-hex commit, with its bytes, blob sha and size. The ref is that
// commit, never a branch; anything that is not a commit is refused before any call.
func TestFileAtCommitReadsTheExactCommit(t *testing.T) {
	const (
		p      = "schemas/consumer-v1.json"
		merge  = "a1b2c3d4e5f60718293a4b5c6d7e8f9011223344"
		head   = "2222222222222222222222222222222222222222"
		schema = `{"type":"object"}`
	)
	r := newRig(t)
	r.gh.mu.Lock()
	r.gh.atCommit = map[string]string{merge + ":" + p: schema, head + ":" + p: `{"type":"array"}`}
	r.gh.steer = map[string]string{p: "newer default-branch bytes"}
	r.gh.mu.Unlock()
	fc, found, err := r.g.FileAtCommit(t.Context(), merge, p)
	if !found || err != nil || string(fc.Bytes) != schema || fc.Path != p || fc.SizeBytes != int64(len(schema)) ||
		fc.BlobSHA != "5e1f0c2a9b8d7e6f5a4b3c2d1e0f9a8b7c6d5e4f" {
		t.Fatalf("at the merge commit: %+v %v %v", fc, found, err)
	}
	if _, found, err := r.g.FileAtCommit(t.Context(), "3333333333333333333333333333333333333333", p); found || err != nil {
		t.Fatalf("absent at another commit: %v %v", found, err)
	}
	for _, ref := range []string{"main", "agent/x", merge[:39], strings.ToUpper(merge), merge + "0", ""} {
		if _, found, err := r.g.FileAtCommit(t.Context(), ref, p); err == nil || found {
			t.Errorf("ref %q was read: %v %v", ref, found, err)
		}
	}
}

// A directory, symlink, submodule or withheld body at the commit is ErrNotAFile, as on the
// default branch; a 403 or 5xx is a retryable error, never "absent".
func TestFileAtCommitNeverReadable(t *testing.T) {
	const (
		p   = "schemas/consumer-v1.json"
		sha = "1111111111111111111111111111111111111111"
	)
	for name, tc := range map[string]struct {
		body     string
		notAFile bool
	}{
		"a withheld body": {"big", true}, "a directory": {"dir", true}, "a symlink": {"symlink", true},
		"a submodule": {"submodule", true}, "a symlink resolved to its target": {"linked", true},
		"a 403": {"denied", false}, "a 500": {"!", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.mu.Lock()
			r.gh.atCommit = map[string]string{sha + ":" + p: tc.body}
			r.gh.mu.Unlock()
			_, found, err := r.g.FileAtCommit(t.Context(), sha, p)
			if found || err == nil || errors.Is(err, ErrNotAFile) != tc.notAFile {
				t.Fatalf("found %v err %v, want ErrNotAFile %v", found, err, tc.notAFile)
			}
		})
	}
}

// serveCreated answers GitHub's issue list filtered by creator, newest created first (HR1).
// "agents[bot]" opened issues 90 and 88 since 10:00 and a pull request between them, then older
// issues on page 2; "busy[bot]" opened more since then than two pages hold.
func serveCreated(t *testing.T, base string, w http.ResponseWriter, q url.Values) {
	if q.Get("state") != "all" || q.Get("sort") != "created" || q.Get("direction") != "desc" || q.Get("since") != "2026-10-01T10:00:00Z" {
		t.Errorf("an author's issues are read open or closed, newest created first, bounded by since: %v", q)
	}
	page := max(1, atoi(q.Get("page")))
	w.Header().Set("Link", fmt.Sprintf(`<%s/repos/Smana/demo/issues?page=%d>; rel="next"`, base, page+1))
	issue := func(n int, at string) string {
		return fmt.Sprintf(`{"number":%d,"id":%d,"state":"open","title":"t%d","user":{"login":%q},"author_association":"NONE","created_at":%q}`,
			n, 1000+n, n, q.Get("creator"), at)
	}
	switch {
	case q.Get("creator") == "busy[bot]":
		_, _ = io.WriteString(w, "["+issue(100+page, "2026-10-01T11:00:00Z")+"]")
	case page == 1:
		_, _ = io.WriteString(w, "["+issue(90, "2026-10-01T10:30:00Z")+
			`,{"number":89,"pull_request":{"url":"x"},"created_at":"2026-10-01T10:20:00Z"},`+issue(88, "2026-10-01T10:00:00Z")+"]")
	default:
		_, _ = io.WriteString(w, "["+issue(87, "2026-10-01T09:50:00Z")+","+issue(86, "2026-10-01T09:40:00Z")+"]")
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// UH6: a comment carries its author's association, which author trust reads.
func TestCommentAssociation(t *testing.T) {
	r := newRig(t)
	recent, err := r.g.RecentComments(t.Context(), 9)
	if err != nil || len(recent) < 2 || recent[0].Association != "NONE" || recent[1].Association != "MEMBER" {
		t.Fatalf("recent %+v %v", recent[:min(2, len(recent))], err)
	}
	all, err := r.g.AllComments(t.Context(), 7)
	if err != nil || len(all) != 1 || all[0].Association != "MEMBER" {
		t.Fatalf("all %+v %v", all, err)
	}
}

// UH6: an issue read through GraphQL carries its author's association.
func TestIssueAssociation(t *testing.T) {
	r := newRig(t)
	if iss, err := r.g.Issue(t.Context(), 7); err != nil || iss.Association != "CONTRIBUTOR" {
		t.Fatalf("%+v %v", iss, err)
	}
}

// HR1: the shadow pass reads the labels one actor added since a run started, whatever the label.
func TestLabelEventsBy(t *testing.T) {
	at := func(hm string) time.Time { tm, _ := time.Parse(time.RFC3339, "2026-09-27T"+hm+":00Z"); return tm }
	for _, tc := range []struct {
		name   string
		number int
		actor  string
		since  time.Time
		want   []string
		cut    bool
	}{
		{"every label the actor added, oldest first", 7, "Smana", at("09:00"), []string{"bug", "factory/ready"}, false},
		{"since is inclusive", 7, "Smana", at("09:01"), []string{"bug", "factory/ready"}, false},
		{"before since is left out", 7, "Smana", at("09:02"), []string{"factory/ready"}, false},
		{"another actor's additions are left out", 7, "nobody", at("09:00"), nil, false},
		{"a removal is not an addition", 7, "ogenki-agent-factory[bot]", at("09:00"), nil, false},
		{"past the page cap", 8, "Smana", at("09:00"), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evs, err := newRig(t).g.LabelEventsBy(t.Context(), tc.number, tc.actor, tc.since)
			if tc.cut {
				if !errors.Is(err, ErrEventsTruncated) || len(evs) != 20 {
					t.Fatalf("%d %v", len(evs), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range evs {
				if e.Actor != tc.actor {
					t.Fatalf("actor %q", e.Actor)
				}
				got = append(got, e.Label)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("labels %v, want %v", got, tc.want)
			}
		})
	}
}

// HR1: the issues a login opened since a time, pull requests left out, oldest first; past two
// pages the caller is told, not handed a silently partial list.
func TestIssuesByAuthorSince(t *testing.T) {
	since := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	r := newRig(t)
	iss, err := r.g.IssuesByAuthorSince(t.Context(), "agents[bot]", since)
	if err != nil || len(iss) != 2 || iss[0].Number != 88 || iss[1].Number != 90 {
		t.Fatalf("%+v %v", iss, err)
	}
	if i := iss[1]; i.Author != "agents[bot]" || i.Association != "NONE" || !i.CreatedAt.Equal(since.Add(30*time.Minute)) {
		t.Fatalf("%+v", i)
	}
	iss, err = r.g.IssuesByAuthorSince(t.Context(), "busy[bot]", since)
	if !errors.Is(err, ErrIssuesTruncated) || len(iss) != 2 {
		t.Fatalf("%d %v", len(iss), err)
	}
	if _, err := r.g.IssuesByAuthorSince(t.Context(), "not a login", since); err == nil {
		t.Fatal("a malformed login reached the query")
	}
}

// #644: a deleted issue reads gone (410 or 404), a branch already gone is no error, and a discard
// closes its issue as not planned, a deleted one refused for good.
func TestDiscardCalls(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	for n, want := range map[int]IssueStatus{
		41: {},
		42: {Gone: true},
		43: {Gone: true},
		45: {Closed: true, Reason: "not_planned", ClosedBy: "Smana"},
	} {
		if got, err := r.g.IssueState(ctx, n); got != want || err != nil {
			t.Errorf("issue %d: got %+v err %v, want %+v", n, got, err, want)
		}
	}
	if _, err := r.g.IssueState(ctx, 44); err == nil {
		t.Error("a 500 is no answer")
	}
	for _, b := range []string{"agent/live", "agent/gone"} {
		if err := r.g.DeleteBranch(ctx, b); err != nil {
			t.Errorf("%s: %v", b, err)
		}
	}
	if err := r.g.DeleteBranch(ctx, "agent/locked"); err == nil {
		t.Error("a 403 is an error")
	}
	if err := r.g.CloseIssueNotPlanned(ctx, 41); err != nil {
		t.Error(err)
	}
	var pe *PermanentError
	if err := r.g.CloseIssueNotPlanned(ctx, 42); !errors.As(err, &pe) {
		t.Errorf("a deleted issue: %v", err)
	}
}

// REL-M11: Connect's *tokens implements Invalidate() so a 401 drops the cached token and mints a
// fresh one on the next call, and repeated 401s also re-discover the installation id.
func TestTokensInvalidateOn401(t *testing.T) {
	_, pemKey := newKey(t)
	dir := t.TempDir()
	idFile, keyFile := filepath.Join(dir, "app_id"), filepath.Join(dir, "private_key")
	if err := os.WriteFile(idFile, []byte("42\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pemKey, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	installs, mints := 0, 0
	var bearers []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/installation", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		installs++
		id := 100 + installs
		mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"id":%d}`, id)
	})
	mux.HandleFunc("POST /app/installations/{id}/access_tokens", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		mints++
		tok := fmt.Sprintf("ghs_%d", mints)
		mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"token":%q,"expires_at":%q}`, tok, now.Add(time.Hour).Format(time.RFC3339))
	})
	mux.HandleFunc("GET /rate_limit", func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		bearers = append(bearers, auth)
		mu.Unlock()
		if auth == "Bearer ghs_1" || auth == "Bearer ghs_2" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"resources":{}}`)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := Connect(t.Context(), Options{
		Repository: "owner/repo", AppIDFile: idFile, PrivateKeyFile: keyFile,
		APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	// First 401 invalidates ghs_1 -> next call mints ghs_2 without re-fetching installation.
	if err := g.Ping(t.Context()); err == nil {
		t.Fatal("expected 401 on ghs_1")
	}
	// Second 401 invalidates ghs_2 and clears installation -> next call re-fetches installation and mints ghs_3.
	if err := g.Ping(t.Context()); err == nil {
		t.Fatal("expected 401 on ghs_2")
	}
	if err := g.Ping(t.Context()); err != nil {
		t.Fatalf("expected ghs_3 to succeed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if installs != 2 || mints != 3 {
		t.Fatalf("installs=%d mints=%d, want 2 and 3 (bearers=%q)", installs, mints, bearers)
	}
	if !slices.Equal(bearers, []string{"Bearer ghs_1", "Bearer ghs_2", "Bearer ghs_3"}) {
		t.Fatalf("bearers=%q", bearers)
	}
}

// SEC-M2: PullRequest and PullsWithLabel surface labels.pageInfo.hasNextPage as LabelsTruncated.
func TestPullRequestAndPullsWithLabelReportLabelsTruncated(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !strings.Contains(body.Query, "pageInfo") || !strings.Contains(body.Query, "hasNextPage") {
			t.Errorf("GraphQL query missing labels pageInfo.hasNextPage: %s", body.Query)
		}
		if strings.Contains(body.Query, "pullRequests(labels:") {
			_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequests":{"nodes":[
				{"number":1,"state":"MERGED","mergedAt":"2026-09-30T09:00:00Z","labels":{"pageInfo":{"hasNextPage":true},"nodes":[{"name":"factory/auto-merged:docs"}]}},
				{"number":2,"state":"MERGED","mergedAt":"2026-09-30T09:00:00Z","labels":{"pageInfo":{"hasNextPage":false},"nodes":[{"name":"factory/auto-merged:docs"}]}}
			]}}}}`)
			return
		}
		truncated := body.Variables["number"] == float64(10)
		_, _ = fmt.Fprintf(w, `{"data":{"repository":{"pullRequest":{
			"id":"PR_10","number":10,"url":"https://github.com/owner/repo/pull/10","title":"t","body":"b",
			"state":"OPEN","baseRefName":"main","headRefName":"agent/x","headRefOid":"h1","isCrossRepository":false,
			"labels":{"pageInfo":{"hasNextPage":%t},"nodes":[{"name":"docs"}]},
			"reviews":{"pageInfo":{"hasPreviousPage":false},"nodes":[]},
			"comments":{"nodes":[]},"commits":{"nodes":[]}
		}}}}`, truncated)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := ConnectTokens(t.Context(), Options{
		Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: time.Now,
	}, staticToken("ghs_ok"))
	if err != nil {
		t.Fatal(err)
	}
	pr10, err := g.PullRequest(t.Context(), 10)
	if err != nil || !pr10.LabelsTruncated {
		t.Fatalf("PR #10: truncated=%v err=%v", pr10.LabelsTruncated, err)
	}
	pr11, err := g.PullRequest(t.Context(), 11)
	if err != nil || pr11.LabelsTruncated {
		t.Fatalf("PR #11: truncated=%v err=%v", pr11.LabelsTruncated, err)
	}
	lps, err := g.PullsWithLabel(t.Context(), "factory/auto-merged:docs")
	if err != nil || len(lps) != 2 || !lps[0].LabelsTruncated || lps[1].LabelsTruncated {
		t.Fatalf("PullsWithLabel: %+v err=%v", lps, err)
	}
}

// SEC-M4: RevertPR returns HeadSHA from the created GraphQL revert and from an adopted open revert,
// ignoring open reverts whose base is not main.
func TestRevertPRReturnsHeadSHA(t *testing.T) {
	var mode string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/pulls", func(w http.ResponseWriter, _ *http.Request) {
		if mode == "adopt" {
			_, _ = io.WriteString(w, `[
				{"number":50,"node_id":"PR_50","html_url":"https://github.com/owner/repo/pull/50","user":{"login":"merger[bot]"},
				 "head":{"ref":"revert-12-bad","sha":"badsha","repo":{"full_name":"owner/repo"}},"base":{"ref":"develop","repo":{"full_name":"owner/repo"}}},
				{"number":51,"node_id":"PR_51","html_url":"https://github.com/owner/repo/pull/51","user":{"login":"merger[bot]"},
				 "head":{"ref":"revert-12-good","sha":"adoptsha","repo":{"full_name":"owner/repo"}},"base":{"ref":"main","repo":{"full_name":"owner/repo"}}}
			]`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"revertPullRequest":{"revertPullRequest":{"id":"PR_99","number":99,"url":"https://github.com/owner/repo/pull/99","headRefOid":"createdsha"}}}}`)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := ConnectTokens(t.Context(), Options{
		Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: time.Now,
	}, staticToken("ghs_ok"))
	if err != nil {
		t.Fatal(err)
	}
	mode = "create"
	rv, err := g.RevertPR(t.Context(), RevertOf{Number: 12, NodeID: "PR_12", Title: "Revert", By: "merger[bot]"})
	if err != nil || rv.Number != 99 || rv.HeadSHA != "createdsha" {
		t.Fatalf("created revert: %+v err=%v", rv, err)
	}
	mode = "adopt"
	rv, err = g.RevertPR(t.Context(), RevertOf{Number: 12, NodeID: "PR_12", Title: "Revert", By: "merger[bot]"})
	if err != nil || rv.Number != 51 || rv.HeadSHA != "adoptsha" {
		t.Fatalf("adopted revert: %+v err=%v", rv, err)
	}
}

// REL-M12: AllComments caps pagination at maxCommentPages so a huge thread cannot loop indefinitely.
func TestAllCommentsCapsPages(t *testing.T) {
	pages := 0
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/9/comments", func(w http.ResponseWriter, _ *http.Request) {
		pages++
		w.Header().Set("Link", fmt.Sprintf(`<%s/repos/owner/repo/issues/9/comments?page=%d>; rel="next"`, srv.URL, pages+1))
		_, _ = fmt.Fprintf(w, `[{"id":%d,"body":"p%d","user":{"login":"a"},"created_at":"2026-09-30T10:00:00Z","updated_at":"2026-09-30T10:00:00Z"}]`, pages, pages)
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := ConnectTokens(t.Context(), Options{
		Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: time.Now,
	}, staticToken("ghs_ok"))
	if err != nil {
		t.Fatal(err)
	}
	cs, err := g.AllComments(t.Context(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if pages != maxCommentPages || len(cs) != maxCommentPages {
		t.Fatalf("pages=%d len=%d, want %d", pages, len(cs), maxCommentPages)
	}
}

type staticToken string

func (s staticToken) Token(context.Context) (string, error) { return string(s), nil }

// Developer review gap 7: a merge refused for conflicts is ErrMergeConflict, which is still
// ErrNotMergeable for every caller that does not tell them apart.
func TestAConflictIsNotMergeable(t *testing.T) {
	if !errors.Is(ErrMergeConflict, ErrNotMergeable) || errors.Is(ErrNotMergeable, ErrMergeConflict) {
		t.Fatal("ErrMergeConflict wraps ErrNotMergeable, not the other way round")
	}
}

func TestPullRequestReadsDraftAndCreatePRSetsDraft(t *testing.T) {
	r := newRig(t)
	pr, err := r.g.PullRequest(t.Context(), 12)
	if err != nil || pr.Draft {
		t.Fatalf("PR #12: draft=%v err=%v", pr.Draft, err)
	}
	draftPR, err := r.g.PullRequest(t.Context(), 17)
	if err != nil || !draftPR.Draft {
		t.Fatalf("PR #17: draft=%v err=%v", draftPR.Draft, err)
	}
	if !strings.Contains(r.gh.bodies[len(r.gh.bodies)-1], "isDraft") {
		t.Fatalf("GraphQL query missing isDraft: %s", r.gh.bodies[len(r.gh.bodies)-1])
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /repos/owner/repo/pulls", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		draft, _ := in["draft"].(bool)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number":   21,
			"node_id":  "PR_21",
			"html_url": "https://github.com/owner/repo/pull/21",
			"title":    in["title"],
			"body":     in["body"],
			"state":    "open",
			"draft":    draft,
			"user":     map[string]any{"login": "ogenki-agents[bot]"},
			"base":     map[string]any{"ref": in["base"]},
			"head":     map[string]any{"ref": in["head"], "sha": "abc"},
		})
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	g, err := ConnectTokens(t.Context(), Options{
		Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: time.Now,
	}, staticToken("ghs_ok"))
	if err != nil {
		t.Fatal(err)
	}
	created, err := g.CreatePR(t.Context(), "main", "agent/abc", "title", "body", true)
	if err != nil || !created.Draft {
		t.Fatalf("CreatePR draft=true: %+v err=%v", created, err)
	}
}

// D48: Other reads another repository with the same client, never writes, and refuses a name that
// is not owner/name.
func TestOtherReadsAnotherRepositoryAndNeverWrites(t *testing.T) {
	sha := strings.Repeat("a", 40)
	r := ghFake(t, map[string]string{"/repos/Acme/skills/commits/main": sha})
	o, err := r.g.Other("Acme/skills")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := o.ResolveRef(t.Context(), "main"); err != nil || got != sha {
		t.Fatalf("ResolveRef = %q, %v", got, err)
	}
	r.gh.mu.Lock()
	r.gh.calls = nil
	r.gh.mu.Unlock()
	writes := map[string]error{
		"AddLabels":  o.AddLabels(t.Context(), 1, "x"),
		"Comment":    o.Comment(t.Context(), 1, "x"),
		"CloseIssue": o.CloseIssue(t.Context(), 1),
		"ClosePR":    o.ClosePR(t.Context(), 1),
	}
	for name, err := range writes {
		if !errors.Is(err, errReadOnly) {
			t.Errorf("%s through Other: %v, want the read-only refusal", name, err)
		}
	}
	r.gh.mu.Lock()
	defer r.gh.mu.Unlock()
	for _, c := range r.gh.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("a non-read reached GitHub: %s", c)
		}
	}
}

func TestOtherRefusesWhatIsNotOwnerName(t *testing.T) {
	r := newRig(t)
	for _, repo := range []string{"", "skills", "a/b/c", "../x", "Acme/..", "Acme/.", "a b/c", "Acme/sk ills", "/skills"} {
		if _, err := r.g.Other(repo); err == nil {
			t.Errorf("Other(%q) accepted", repo)
		}
	}
}

func TestResolveRefRefusesAStrayRef(t *testing.T) {
	r := newRig(t)
	for _, ref := range []string{"a/../b", "a//b", "/a", "a/", "..", "a..b", "-x", "a b", strings.Repeat("a", 200)} {
		if _, err := r.g.ResolveRef(t.Context(), ref); err == nil {
			t.Errorf("ResolveRef(%q) accepted", ref)
		}
	}
}

func TestResolveRefAcceptsASlashedRef(t *testing.T) {
	sha := strings.Repeat("b", 40)
	r := ghFake(t, map[string]string{"/repos/Smana/demo/commits/release/v1": sha})
	if got, err := r.g.ResolveRef(t.Context(), "release/v1"); err != nil || got != sha {
		t.Fatalf("%q %v", got, err)
	}
}

func TestCheckSummary(t *testing.T) {
	for name, c := range map[string]struct{ title, summary, want string }{
		"the title wins":                {"3 issues", "ignored", "3 issues"},
		"else the first non-empty line": {"", "\n\n  first   line \nsecond", "first line"},
		"neither":                       {"", "", ""},
		"cut at a rune boundary":        {strings.Repeat("é", 150), "", strings.Repeat("é", 100)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := checkSummary(c.title, c.summary); got != c.want {
				t.Fatalf("checkSummary = %q, want %q", got, c.want)
			}
		})
	}
}

// CS6: the wrong calls are read whole, up to ten pages, by both readers; past them it is an error.
func TestTheWrongCallsAreReadInPages(t *testing.T) {
	for _, pages := range []int{3, 11} {
		var url string
		mux := http.NewServeMux()
		mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, r *http.Request) {
			page := max(1, atoi(r.URL.Query().Get("page")))
			if page < pages {
				w.Header().Set("Link", fmt.Sprintf(`<%s/repos/owner/repo/issues?page=%d>; rel="next"`, url, page+1))
			}
			_, _ = fmt.Fprintf(w, `[{"number":%d,"pull_request":{"url":"x"}}]`, page)
		})
		mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Variables map[string]any `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			after, _ := body.Variables["after"].(string)
			page := 1 + atoi(after)
			_, _ = fmt.Fprintf(w, `{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":%t,"endCursor":"%d"},"nodes":[
				{"number":%d,"state":"MERGED","updatedAt":"2026-09-30T09:00:00Z","labels":{"nodes":[{"name":"factory/wrong"}]}}]}}}}`, page < pages, page, page)
		})
		srv := httptest.NewTLSServer(mux)
		t.Cleanup(srv.Close)
		url = srv.URL
		roots := x509.NewCertPool()
		roots.AddCert(srv.Certificate())
		g, err := ConnectTokens(t.Context(), Options{Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
			HTTP: httpx.New(5*time.Second, roots), Now: time.Now}, staticToken("ghs_ok"))
		if err != nil {
			t.Fatal(err)
		}
		items, ierr := g.Labeled(t.Context(), "factory/wrong")
		ps, perr := g.PullsWithLabel(t.Context(), "factory/wrong")
		if pages > 10 {
			if !errors.Is(ierr, ErrPagesTruncated) || !errors.Is(perr, ErrPagesTruncated) {
				t.Fatal(ierr, perr)
			}
			continue
		}
		if ierr != nil || perr != nil || len(items) != pages || len(ps) != pages || ps[0].UpdatedAt.IsZero() {
			t.Fatal(len(items), len(ps), ierr, perr)
		}
	}
}
