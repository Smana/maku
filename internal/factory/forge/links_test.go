// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/httpx"
)

// One token over every repository of the links, for issues and nothing else. The links go to the
// repository of the issue that has them, and name the other issue by its database id.
func TestConnectLinksUsesOneTokenForEveryRepository(t *testing.T) {
	_, pemKey := newKey(t)
	dir := t.TempDir()
	o := Options{AppIDFile: filepath.Join(dir, "app_id"), PrivateKeyFile: filepath.Join(dir, "private_key"), UserAgent: "agent-factory/test", Now: time.Now}
	for file, content := range map[string][]byte{o.AppIDFile: []byte("123\n"), o.PrivateKeyFile: pemKey} {
		if err := os.WriteFile(file, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var writes []string
	var asked struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}
	mints := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/platform/installation", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9}`) })
	mux.HandleFunc("POST /app/installations/9/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		mints++
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"ghs_links","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	})
	mux.HandleFunc("GET /repos/acme/web/issues/7", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9007,"number":7}`) })
	mux.HandleFunc("GET /repos/acme/platform/issues/412/sub_issues", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"id":9413,"number":413,"repository_url":"https://api.github.com/repos/acme/platform"}]`)
	})
	mux.HandleFunc("GET /repos/acme/web/issues/7/dependencies/blocked_by", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
		}
		_, _ = io.WriteString(w, `[{"id":5001,"number":1}]`)
	})
	write := func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		writes = append(writes, r.Header.Get("Authorization")+" "+strings.TrimPrefix(r.URL.Path, "/repos/acme/")+" "+strings.TrimSpace(string(b)))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{}`)
	}
	mux.HandleFunc("POST /repos/acme/platform/issues/412/sub_issues", write)
	mux.HandleFunc("POST /repos/acme/web/issues/7/dependencies/blocked_by", write)
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	o.APIURL, o.HTTP = srv.URL+"/", httpx.New(5*time.Second, roots)

	l, err := ConnectLinks(t.Context(), o, []string{"acme/platform", "Acme/Platform", "acme/web"})
	if err != nil {
		t.Fatal(err)
	}
	umbrella, claim, login := IssueRef{"acme/platform", 412}, IssueRef{"acme/platform", 413}, IssueRef{"acme/web", 7}
	if err := l.SubIssues(t.Context(), umbrella, []IssueRef{claim, login}); err != nil {
		t.Fatal(err)
	}
	if err := l.BlockedBy(t.Context(), login, []IssueRef{claim}); err != nil {
		t.Fatal(err)
	}
	if mints != 1 || !slices.Equal(asked.Repositories, []string{"platform", "web"}) || !maps.Equal(asked.Permissions, map[string]string{"issues": "write", "metadata": "read"}) {
		t.Errorf("mints %d, asked %+v", mints, asked)
	}
	want := []string{
		`Bearer ghs_links platform/issues/412/sub_issues {"sub_issue_id":9007}`,
		`Bearer ghs_links web/issues/7/dependencies/blocked_by {"issue_id":9413}`,
	}
	if !slices.Equal(writes, want) {
		t.Errorf("writes:\n got %q\nwant %q", writes, want)
	}

	if _, err := ConnectLinks(t.Context(), o, []string{"acme/platform", "globex/web"}); err == nil || mints != 1 {
		t.Errorf("two owners: err %v, mints %d, want a refusal before any mint", err, mints)
	}
	if _, err := ConnectLinks(t.Context(), o, nil); err == nil || mints != 1 {
		t.Errorf("no repositories: err %v, mints %d, want a refusal before any mint", err, mints)
	}
}
