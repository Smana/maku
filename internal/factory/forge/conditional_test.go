// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// taggedLists serves lists as GitHub does: page by page, with a tag of the page's body alone, and a 304
// that leaves the Link header out and costs nothing.
type taggedLists struct {
	mu    sync.Mutex
	lists map[string][]map[string]any // by path
	paid  int                         // the answers that count against the allowance
}

func (g *taggedLists) add(path string, items ...map[string]any) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lists[path] = append(g.lists[path], items...)
}

func (g *taggedLists) spent() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paid
}

func (g *taggedLists) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	items, ok := g.lists[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	per, page := atoi(r.URL.Query().Get("per_page")), max(1, atoi(r.URL.Query().Get("page")))
	last := max(1, (len(items)+per-1)/per)
	from := min((page-1)*per, len(items))
	body, _ := json.Marshal(append([]map[string]any{}, items[from:min(from+per, len(items))]...))
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	g.paid++
	if page < last {
		w.Header().Set("Link", fmt.Sprintf(`<https://api.github.com/x?page=%d>; rel="next", <https://api.github.com/x?page=%d>; rel="last"`, page+1, last))
	}
	_, _ = w.Write(body)
}

func newTaggedLists(t *testing.T) (*taggedLists, *GitHub) {
	t.Helper()
	lists := &taggedLists{lists: map[string][]map[string]any{}}
	mux := http.NewServeMux()
	mux.Handle("/", lists)
	return lists, connectToMux(t, mux)
}

func comments(from, to int) []map[string]any {
	var out []map[string]any
	for n := from; n <= to; n++ {
		out = append(out, map[string]any{"id": n, "body": fmt.Sprintf("comment %d", n)})
	}
	return out
}

func TestARepeatedReadIsFree(t *testing.T) {
	lists, g := newTaggedLists(t)
	const issues, subs, talk = "/repos/owner/repo/issues", "/repos/owner/repo/issues/9/sub_issues", "/repos/owner/repo/issues/9/comments"
	lists.add(issues, map[string]any{"number": 7})
	lists.add(subs, map[string]any{"number": 8})
	lists.add(talk, comments(1, 2)...)
	read := func() string {
		labelled, err1 := g.Labeled(t.Context(), "factory/ready")
		parts, err2 := g.SubIssues(t.Context(), 9)
		said, err3 := g.RecentComments(t.Context(), 9)
		if err1 != nil || err2 != nil || err3 != nil {
			t.Fatal(err1, err2, err3)
		}
		return fmt.Sprintf("%d labelled, %d parts, newest %q", len(labelled), len(parts), said[0].Body)
	}
	first := read()
	if got := lists.spent(); got != 3 {
		t.Fatalf("the first reads cost %d, want 3", got)
	}
	for range 5 {
		if got := read(); got != first {
			t.Fatalf("a repeated read says %s, want %s", got, first)
		}
	}
	if got := lists.spent(); got != 3 {
		t.Fatalf("five more rounds cost %d, want none", got-3)
	}
	lists.add(talk, comments(3, 3)...)
	if got := read(); !strings.Contains(got, "comment 3") || lists.spent() != 4 {
		t.Fatalf("after a new comment: %s, %d paid reads", got, lists.spent())
	}
}

// GitHub's tag says nothing of the pages after this one, and its 304 leaves the Link header out: a page
// that is not the whole list is never kept, or an approval on the next one would not be seen.
func TestANewCommentOnTheNextPageIsRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		had  int
	}{
		{"the first page is exactly full", 100},
		{"the last page is exactly full", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lists, g := newTaggedLists(t)
			const talk = "/repos/owner/repo/issues/9/comments"
			lists.add(talk, comments(1, tc.had)...)
			for _, newest := range []int{tc.had, tc.had + 1} {
				if newest > tc.had {
					lists.add(talk, comments(newest, newest)...)
				}
				got, err := g.RecentComments(t.Context(), 9)
				if err != nil {
					t.Fatal(err)
				}
				if want := fmt.Sprintf("comment %d", newest); got[0].Body != want {
					t.Fatalf("the newest comment is %q, want %q", got[0].Body, want)
				}
			}
		})
	}
}

// Object-wrapped paginated REST endpoints (such as CommitChecks' check_runs) return a JSON object with
// total_count and a slice field rather than a top-level JSON array. A full page (100 items for per_page=100)
// must never be cached with an ETag, while a partial page (3 items) is cached.
func TestObjectWrappedPaginatedResponseCacheEligibility(t *testing.T) {
	for _, tc := range []struct {
		name        string
		count       int
		wantCached  bool
		wantTagSent string
	}{
		{"full page of 100 check runs is not cached", 100, false, ""},
		{"partial page of 3 check runs is cached", 3, true, `"checks-tag"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs := make([]map[string]any, tc.count)
			for i := range runs {
				runs[i] = map[string]any{"name": fmt.Sprintf("check-%d", i), "status": "completed", "conclusion": "success"}
			}
			body, err := json.Marshal(map[string]any{"total_count": tc.count, "check_runs": runs})
			if err != nil {
				t.Fatal(err)
			}
			var lastTag string
			c := &conditional{host: "api.github.com", base: roundTrip(func(r *http.Request) (*http.Response, error) {
				lastTag = r.Header.Get("If-None-Match")
				if lastTag == `"checks-tag"` {
					return &http.Response{StatusCode: http.StatusNotModified, Header: http.Header{"Etag": {`"checks-tag"`}}, Body: http.NoBody}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Etag": {`"checks-tag"`}, "Content-Type": {"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(body)),
				}, nil
			})}
			url := "https://api.github.com/repos/owner/repo/commits/abc/check-runs?per_page=100"
			for range 2 {
				req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := c.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, body) {
					t.Fatalf("body mismatch: got %d bytes, want %d", len(got), len(body))
				}
			}
			if lastTag != tc.wantTagSent {
				t.Fatalf("second request sent If-None-Match=%q, want %q (cached=%v)", lastTag, tc.wantTagSent, tc.wantCached)
			}
		})
	}
}

func TestWhatIsKeptIsBounded(t *testing.T) {
	sent := map[string]string{} // the tag each path was last asked with
	size := map[string]int{"/big": keptAnswer + 1}
	c := &conditional{host: "api.github.com", base: roundTrip(func(r *http.Request) (*http.Response, error) {
		sent[r.URL.Path] = r.Header.Get("If-None-Match")
		n, ok := size[r.URL.Path]
		if !ok {
			n = keptAnswer
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Etag": {`"t"`}}, Body: io.NopCloser(bytes.NewReader(make([]byte, n)))}, nil
	})}
	read := func(method, url string, h http.Header) int {
		t.Helper()
		req, err := http.NewRequestWithContext(context.Background(), method, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = h
		resp, err := c.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	none := http.Header{}
	for range 2 {
		if got := read(http.MethodGet, "https://api.github.com/big", none); got != keptAnswer+1 || sent["/big"] != "" {
			t.Fatalf("an answer too large to keep: %d bytes, asked with tag %q", got, sent["/big"])
		}
	}
	for i := range 40 {
		read(http.MethodGet, fmt.Sprintf("https://api.github.com/%d", i), none)
		if c.total > keptTotal {
			t.Fatalf("%d bytes are kept after %d answers, at most %d", c.total, i+1, keptTotal)
		}
	}
	read(http.MethodGet, "https://api.github.com/39", none)
	if sent["/39"] != `"t"` {
		t.Fatal("the last answer was not kept")
	}
	for name, ask := range map[string]func(){
		"another media type": func() {
			read(http.MethodGet, "https://api.github.com/39", http.Header{"Accept": {"application/vnd.github.diff"}})
		},
		"another host": func() { read(http.MethodGet, "https://elsewhere.example/39", none) },
		"a write":      func() { read(http.MethodPost, "https://api.github.com/39", none) },
	} {
		if ask(); sent["/39"] != "" {
			t.Errorf("%s was asked with tag %q", name, sent["/39"])
		}
	}
}

// Every answer states what is left of the hourly allowance, a 304 and a GraphQL one included.
func TestWhatIsLeftOfTheAllowanceIsHeard(t *testing.T) {
	mux := http.NewServeMux()
	answer := func(w http.ResponseWriter, resource, left string) {
		w.Header().Set("X-RateLimit-Resource", resource)
		w.Header().Set("X-RateLimit-Remaining", left)
		w.Header().Set("X-RateLimit-Limit", "5000")
	}
	reads := 0
	mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, r *http.Request) {
		if reads++; reads == 1 {
			answer(w, "core", "4999")
		} else {
			answer(w, "core", "4998")
		}
		w.Header().Set("ETag", `"v1"`)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	mux.HandleFunc("GET /repos/owner/repo/issues/9/sub_issues", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`) // an Enterprise server with no limit says nothing
	})
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, "graphql", "4321")
		_, _ = io.WriteString(w, `{"data":{"repository":{"issueOrPullRequest":{"closedByPullRequestsReferences":{"nodes":[]}}}}}`)
	})
	var heard []Allowance
	g := connectToMuxWith(t, mux, func(o *Options) {
		o.Allowance = func(a Allowance) { heard = append(heard, a) }
	})
	for range 2 {
		if _, err := g.Labeled(t.Context(), "factory/ready"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := g.SubIssues(t.Context(), 9); err != nil {
		t.Fatal(err)
	}
	if _, err := g.LinkedPullRequests(t.Context(), 9); err != nil {
		t.Fatal(err)
	}
	want := []Allowance{{"core", 4999, 5000}, {"core", 4998, 5000}, {"graphql", 4321, 5000}}
	if !slices.Equal(heard, want) {
		t.Fatalf("heard %+v, want %+v", heard, want)
	}
}
