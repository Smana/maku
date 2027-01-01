// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const subIssuesPage = `[
 {"number": 413, "title": "Add the claim", "html_url": "https://github.com/owner/repo/issues/413", "state": "open",
  "repository_url": "https://api.github.com/repos/owner/repo", "updated_at": "2026-12-01T10:00:00Z",
  "labels": [{"name": "maku/project"}], "sub_issues_summary": {"total": 2, "completed": 1, "percent_completed": 50},
  "node_id": "I_413", "issue_dependencies_summary": {"blocked_by": 1, "blocking": 0, "total_blocked_by": 3, "total_blocking": 0}},
 {"number": 7, "title": "Tenant login", "html_url": "https://github.com/owner/web/issues/7", "state": "closed", "state_reason": "COMPLETED",
  "repository_url": "https://api.github.com/repos/owner/web", "updated_at": "2026-12-02T10:00:00Z", "closed_at": "2026-12-02T09:00:00Z"},
 {"number": 9, "title": "A pull request", "state": "open", "pull_request": {"url": "https://api.github.com/repos/owner/repo/pulls/9"}},
 {"number": 10, "title": "No repository_url", "state": "open", "sub_issues_summary": {"total": 0}}
]`

// One conditional read per issue: the first lists, the second sends the ETag and reads the cache
// on 304; a member of another repository carries that repository's name.
func TestSubIssuesListsOnceThenRevalidates(t *testing.T) {
	var mu sync.Mutex
	var conditional []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/412/sub_issues", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		conditional = append(conditional, r.Header.Get("If-None-Match"))
		mu.Unlock()
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, subIssuesPage)
	})
	g := connectToMux(t, mux)

	want := []SubIssue{
		{Repository: "owner/repo", Number: 413, Title: "Add the claim", URL: "https://github.com/owner/repo/issues/413", State: "open",
			Labels: []string{"maku/project"}, Children: 2, UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), NodeID: "I_413", Blockers: 3},
		{Repository: "owner/web", Number: 7, Title: "Tenant login", URL: "https://github.com/owner/web/issues/7", State: "closed",
			StateReason: "completed", Children: -1, UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), ClosedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)},
		{Repository: "owner/repo", Number: 10, Title: "No repository_url", State: "open", Children: 0},
	}
	for pass := 1; pass <= 2; pass++ {
		got, err := g.SubIssues(t.Context(), 412)
		if err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		for i := range got {
			got[i].UpdatedAt, got[i].ClosedAt = got[i].UpdatedAt.UTC(), got[i].ClosedAt.UTC()
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pass %d:\n got %+v\nwant %+v", pass, got, want)
		}
		got[0].Labels[0] = "changed by the caller" // the cache is the forge's own copy
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(conditional, []string{"", `"v1"`}) {
		t.Fatalf("If-None-Match per request = %q, want none then the ETag", conditional)
	}
}

// A failed read drops the cached ETag, so the next one is a plain 200 and never a stale 304.
func TestSubIssuesFailureDropsTheETag(t *testing.T) {
	var mu sync.Mutex
	var conditional []string
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/412/sub_issues", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		conditional = append(conditional, r.Header.Get("If-None-Match"))
		if calls == 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `[]`)
	})
	g := connectToMux(t, mux)
	if _, err := g.SubIssues(t.Context(), 412); err != nil {
		t.Fatal(err)
	}
	if _, err := g.SubIssues(t.Context(), 412); err == nil {
		t.Fatal("a 404 is an error, never an empty tree")
	}
	if got, err := g.SubIssues(t.Context(), 412); err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(conditional, []string{"", `"v1"`, ""}) {
		t.Fatalf("If-None-Match per request = %q", conditional)
	}
	if _, err := g.SubIssues(t.Context(), 0); err == nil {
		t.Fatal("issue 0 is refused before any request")
	}
}

func TestRepositoryOf(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"github.com":                {"https://api.github.com/repos/acme/web", "acme/web"},
		"an enterprise server":      {"https://ghe.example/api/v3/repos/acme/web", "acme/web"},
		"absent":                    {"", "owner/repo"},
		"not a repository URL":      {"https://api.github.com/users/acme", "owner/repo"},
		"a path under a repository": {"https://api.github.com/repos/acme/web/issues", "owner/repo"},
		"an owner without a name":   {"https://api.github.com/repos/acme", "owner/repo"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := repositoryOf(tc.in, "owner/repo"); got != tc.want {
				t.Fatalf("repositoryOf(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// The linked pull requests are GitHub's closing references, closed and merged ones included.
func TestLinkedPullRequests(t *testing.T) {
	var body string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{"issueOrPullRequest": map[string]any{
			"closedByPullRequestsReferences": map[string]any{"nodes": []map[string]any{
				{"number": 431, "state": "MERGED", "url": "https://github.com/owner/repo/pull/431", "mergedAt": "2026-12-02T10:00:00Z", "mergeCommit": map[string]any{"oid": "m431"}, "repository": map[string]any{"nameWithOwner": "owner/repo"}},
				{"number": 12, "state": "OPEN", "url": "https://github.com/owner/web/pull/12", "mergeCommit": nil, "repository": map[string]any{"nameWithOwner": "owner/web"}},
			}}}}}})
	})
	g := connectToMux(t, mux)
	got, err := g.LinkedPullRequests(t.Context(), 413)
	if err != nil {
		t.Fatal(err)
	}
	want := []LinkedPR{
		{Repository: "owner/repo", Number: 431, State: "merged", URL: "https://github.com/owner/repo/pull/431", MergedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), MergeCommitSHA: "m431"},
		{Repository: "owner/web", Number: 12, State: "open", URL: "https://github.com/owner/web/pull/12"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !strings.Contains(body, "closedByPullRequestsReferences(first: 5, includeClosedPrs: true)") || !strings.Contains(body, `"number":413`) {
		t.Fatalf("query = %s", body)
	}
	if _, err := g.LinkedPullRequests(t.Context(), 0); err == nil {
		t.Fatal("issue 0 is refused before any request")
	}
}

// One read answers for many issues, at any depth of a tree: what their "blocked by" links name, in the links'
// order, and what became of each. An issue that nothing blocks is left out.
func TestBlockers(t *testing.T) {
	var body string
	by := func(repo string, number int, state string, reason, closedAt any) map[string]any {
		return map[string]any{"number": number, "state": state, "stateReason": reason, "closedAt": closedAt, "repository": map[string]any{"nameWithOwner": repo}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"nodes": []any{
			map[string]any{"id": "I_7", "blockedBy": map[string]any{"nodes": []any{
				by("owner/repo", 413, "OPEN", nil, nil), by("owner/web", 12, "CLOSED", "NOT_PLANNED", "2026-12-02T10:00:00Z"),
			}}},
			map[string]any{"id": "I_8", "blockedBy": map[string]any{"nodes": []any{}}},
		}}})
	})
	g := connectToMux(t, mux)
	got, err := g.Blockers(t.Context(), []string{"I_7", "I_8"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]Blocker{"I_7": {
		{Repository: "owner/repo", Number: 413, State: "open"},
		{Repository: "owner/web", Number: 12, State: "closed", StateReason: "not_planned", ClosedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	for _, part := range []string{"$ids:[ID!]!", "nodes(ids: $ids)", "... on Issue", "blockedBy(first: 50)", `"ids":["I_7","I_8"]`} {
		if !strings.Contains(body, part) {
			t.Errorf("the query lacks %q: %s", part, body)
		}
	}
	body = ""
	if got, err := g.Blockers(t.Context(), nil); err != nil || got != nil || body != "" {
		t.Errorf("no issue asks GitHub nothing: %v, %v, %q", got, err, body)
	}
}

// A moved issue answers with another number or another repository once GitHub's 301 is followed, and
// a pull request has no state_reason: its merge says how it ended.
func TestIssueStateOfAMovedIssueAndOfAPullRequest(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/12", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repos/owner/other/issues/3", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /repos/owner/repo/issues/16", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repos/owner/other/issues/16", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /repos/owner/repo/issues/17", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/repos/owner/other/issues/17", http.StatusMovedPermanently)
	})
	for path, body := range map[string]string{
		"/repos/owner/other/issues/3":  `{"number": 3, "state": "open"}`,
		"/repos/owner/other/issues/16": `{"number": 16, "state": "open", "repository_url": "https://api.github.com/repos/owner/other"}`,
		"/repos/owner/other/issues/17": `{"number": 17, "state": "open"}`,
		"/repos/owner/repo/issues/13":  `{"number": 13, "state": "closed", "state_reason": null, "closed_at": "2026-12-03T09:00:00Z", "pull_request": {"merged_at": "2026-12-03T09:00:00Z"}}`,
		"/repos/owner/repo/issues/14":  `{"number": 14, "state": "closed", "pull_request": {"merged_at": null}}`,
		"/repos/owner/repo/issues/15":  `{"number": 15, "state": "open", "pull_request": {"merged_at": null}}`,
		"/repos/owner/repo/issues/18":  `{"number": 18, "state": "open", "repository_url": "https://api.github.com/repos/OWNER/REPO"}`,
	} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
	}
	g := connectToMux(t, mux)
	for n, want := range map[int]IssueStatus{
		12: {Moved: true},
		13: {Closed: true, Reason: "completed", ClosedAt: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)},
		14: {Closed: true, Reason: "not_planned"},
		15: {},
		16: {Moved: true},
		17: {Moved: true},
		18: {},
	} {
		if got, err := g.IssueState(t.Context(), n); err != nil || got != want {
			t.Errorf("#%d: got %+v, %v, want %+v", n, got, err, want)
		}
	}
}

// The labelled list carries each item's title and URL, and IssueState its closing time: the
// project poller reads an umbrella from them without another call.
func TestLabeledCarriesTitleAndIssueStateClosedAt(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"number": 412, "title": "SSO for tenants", "html_url": "https://github.com/owner/repo/issues/412"}]`)
	})
	mux.HandleFunc("GET /repos/owner/repo/issues/412", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"number": 412, "state": "closed", "state_reason": "completed", "closed_at": "2026-12-03T09:00:00Z"}`)
	})
	g := connectToMux(t, mux)
	items, err := g.Labeled(t.Context(), "maku/project")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Item{{Number: 412, Title: "SSO for tenants", URL: "https://github.com/owner/repo/issues/412"}}; !reflect.DeepEqual(items, want) {
		t.Fatalf("Labeled = %+v, want %+v", items, want)
	}
	st, err := g.IssueState(t.Context(), 412)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Closed || st.Reason != "completed" || !st.ClosedAt.Equal(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("IssueState = %+v", st)
	}
}
