// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

// connectToMux is a connection to mux over TLS whose every call carries a static token.
func connectToMux(t *testing.T, mux *http.ServeMux) *GitHub {
	t.Helper()
	return connectToMuxWith(t, mux, func(*Options) {})
}

func connectToMuxWith(t *testing.T, mux *http.ServeMux, with func(*Options)) *GitHub {
	t.Helper()
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	o := Options{Repository: "owner/repo", APIURL: srv.URL + "/", UserAgent: "agent-factory/test",
		HTTP: httpx.New(5*time.Second, roots), Now: time.Now}
	with(&o)
	g, err := ConnectTokens(t.Context(), o, staticToken("ghs_ok"))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// The issues probe (kb-gaps): one login's open issues, oldest created first, over pages, pull
// requests left out; past the page cap, what was read and ErrIssuesTruncated.
func TestOpenIssuesBy(t *testing.T) {
	var mu sync.Mutex
	var queries []url.Values
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		queries = append(queries, q)
		mu.Unlock()
		page := max(1, atoi(q.Get("page")))
		switch {
		case q.Get("creator") == "busy[bot]":
			w.Header().Set("Link", fmt.Sprintf(`<https://api.github.com/repos/owner/repo/issues?page=%d>; rel="next"`, page+1))
			_, _ = fmt.Fprintf(w, `[{"number":%d,"state":"open","title":"t","user":{"login":"busy[bot]"}}]`, page)
		case page == 1:
			w.Header().Set("Link", `<https://api.github.com/repos/owner/repo/issues?page=2>; rel="next"`)
			_, _ = io.WriteString(w, `[{"number":172,"state":"open","title":"knowledge-gap: apps/a","user":{"login":"runlore[bot]"},"created_at":"2026-10-01T10:00:00Z"},`+
				`{"number":173,"pull_request":{"url":"x"}}]`)
		default:
			_, _ = io.WriteString(w, `[{"number":194,"state":"open","title":"knowledge-gap: apps/image-gallery","user":{"login":"runlore[bot]"},`+
				`"labels":[{"name":"factory/skip"}],"created_at":"2026-10-02T10:00:00Z"}]`)
		}
	})
	g := connectToMux(t, mux)

	iss, err := g.OpenIssuesBy(t.Context(), "runlore[bot]")
	if err != nil || len(iss) != 2 || iss[0].Number != 172 || iss[1].Number != 194 || iss[1].Labels[0] != "factory/skip" || iss[0].Author != "runlore[bot]" {
		t.Fatalf("%+v %v", iss, err)
	}
	mu.Lock()
	first := queries[0]
	mu.Unlock()
	if first.Get("state") != "open" || first.Get("creator") != "runlore[bot]" || first.Get("sort") != "created" || first.Get("direction") != "asc" {
		t.Fatalf("query %v: open issues, by creator, oldest created first", first)
	}

	iss, err = g.OpenIssuesBy(t.Context(), "busy[bot]")
	if !errors.Is(err, ErrIssuesTruncated) || len(iss) != openIssuesPages {
		t.Fatalf("%d issues, %v: want the first %d pages and ErrIssuesTruncated", len(iss), err, openIssuesPages)
	}

	mu.Lock()
	before := len(queries)
	mu.Unlock()
	if _, err := g.OpenIssuesBy(t.Context(), "not a login"); err == nil {
		t.Fatal("a malformed login was accepted")
	}
	mu.Lock()
	after := len(queries)
	mu.Unlock()
	if after != before {
		t.Fatal("a malformed login reached the query")
	}
}

// A directory of the default branch: its entries; absent, found false; a file, an error.
func TestDefaultBranchDir(t *testing.T) {
	mux := http.NewServeMux()
	root := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ref") != "" {
			t.Errorf("the default branch is read without a ref: %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `[{"name":"apps-image-gallery.md","path":"apps-image-gallery.md","type":"file"},{"name":"incidents","path":"incidents","type":"dir"}]`)
	}
	mux.HandleFunc("GET /repos/owner/repo/contents/{$}", root)
	mux.HandleFunc("GET /repos/owner/repo/contents/{path...}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("path") {
		case "":
			root(w, r)
		case "README.md":
			_, _ = io.WriteString(w, `{"name":"README.md","path":"README.md","type":"file","encoding":"base64","content":"eA=="}`)
		default:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		}
	})
	g := connectToMux(t, mux)

	entries, found, err := g.DefaultBranchDir(t.Context(), "")
	if err != nil || !found || len(entries) != 2 || entries[0] != (DirEntry{Path: "apps-image-gallery.md", Type: "file"}) || entries[1] != (DirEntry{Path: "incidents", Type: "dir"}) {
		t.Fatalf("%+v %v %v", entries, found, err)
	}
	if entries, found, err := g.DefaultBranchDir(t.Context(), "missing"); err != nil || found || entries != nil {
		t.Fatalf("absent: %+v %v %v", entries, found, err)
	}
	if _, _, err := g.DefaultBranchDir(t.Context(), "README.md"); err == nil {
		t.Fatal("a file read as a directory")
	}
}

// The issues probe keys its "all covered" cache on the default branch's head: one commits read of
// HEAD as a bare sha; anything but a full sha is an error.
func TestDefaultBranchHead(t *testing.T) {
	head := "0123456789abcdef0123456789abcdef01234567"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/commits/HEAD", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github.v3.sha" {
			http.Error(w, "accept", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, head)
	})
	g := connectToMux(t, mux)
	if got, err := g.DefaultBranchHead(t.Context()); err != nil || got != head {
		t.Fatalf("head %q, err %v", got, err)
	}

	bad := http.NewServeMux()
	bad.HandleFunc("GET /repos/owner/repo/commits/HEAD", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<html>not a sha</html>")
	})
	if got, err := connectToMux(t, bad).DefaultBranchHead(t.Context()); err == nil {
		t.Fatalf("a non-sha body read as %q", got)
	}
}
