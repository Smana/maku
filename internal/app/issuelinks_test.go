// SPDX-License-Identifier: Apache-2.0

package app

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/github"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/humanapi"
)

// issueStarterOn is the broker's App on a GitHub that answers as mux does, each token counted by the repositories it
// was asked for.
func issueStarterOn(t *testing.T, mux *http.ServeMux) (g githubIssueStarter, scopes *[][]string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for file, content := range map[string][]byte{"app_id": []byte("42\n"),
		"private_key": pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})} {
		if err := os.WriteFile(filepath.Join(dir, file), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scopes = &[][]string{}
	mux.HandleFunc("GET /repos/{owner}/{repo}/installation", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"id":9}`) })
	mux.HandleFunc("POST /app/installations/9/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Repositories []string `json:"repositories"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		*scopes = append(*scopes, in.Repositories)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"ghs_links","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return githubIssueStarter{app: &github.App{Dir: dir, API: srv.URL, HC: httpx.New(5*time.Second, roots), Now: time.Now}}, scopes
}

// The broker links a started plan through one token over its repositories and the umbrella's, once each.
func TestTheIssueStarterLinksAcrossRepositories(t *testing.T) {
	var writes []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/{owner}/{repo}/issues/{n}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%d%s}`, len(r.PathValue("repo")), r.PathValue("n")) // app#2 is 32, web#1 is 31
	})
	mux.HandleFunc("GET /repos/{owner}/{repo}/issues/{n}/{links...}", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) })
	mux.HandleFunc("POST /repos/{owner}/{repo}/issues/{n}/{links...}", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		writes = append(writes, strings.TrimPrefix(strings.ToLower(r.URL.Path), "/repos/acme/")+" "+strings.TrimSpace(string(raw)))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{}`)
	})
	g, scopes := issueStarterOn(t, mux)

	first, second := humanapi.IssueRef{Repository: "acme/app", Number: 2}, humanapi.IssueRef{Repository: "acme/web", Number: 1}
	if err := g.LinkIssues(t.Context(), humanapi.IssueRef{Repository: "Acme/app", Number: 1},
		[]humanapi.IssueLinks{{IssueRef: first}, {IssueRef: second, BlockedBy: []humanapi.IssueRef{first}}}); err != nil {
		t.Fatal(err)
	}
	if len(*scopes) != 1 || !slices.Equal((*scopes)[0], []string{"app", "web"}) {
		t.Errorf("tokens minted over %q, want one over app and web", *scopes)
	}
	if want := []string{`app/issues/1/sub_issues {"sub_issue_id":32}`, `app/issues/1/sub_issues {"sub_issue_id":31}`,
		`web/issues/1/dependencies/blocked_by {"issue_id":32}`}; !slices.Equal(writes, want) {
		t.Errorf("links:\n got %q\nwant %q", writes, want)
	}
}

// An issue's text is the one that was filed until someone edits its body or renames it.
func TestTheIssueStarterSaysWhichIssueWasEdited(t *testing.T) {
	filed := `"createdAt":"2027-01-01T08:00:00Z"`
	for _, tc := range []struct {
		name, web string // what GitHub says of acme/web#1
		want      bool
	}{
		{"never edited", filed, false},
		{"its body was edited", filed + `,"lastEditedAt":"2027-01-01T09:00:00Z"`, true},
		{"it was renamed", filed + `,"timelineItems":{"nodes":[{"createdAt":"2027-01-01T09:00:00Z"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Variables struct{ Name string }
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				_, _ = fmt.Fprintf(w, `{"data":{"repository":{"issue":{%s}}}}`, map[string]string{"app": filed, "web": tc.web}[strings.ToLower(in.Variables.Name)])
			})
			g, _ := issueStarterOn(t, mux)
			web := humanapi.IssueRef{Repository: "acme/web", Number: 1}
			got, edited, err := g.EditedIssue(t.Context(), []humanapi.IssueRef{{Repository: "acme/app", Number: 2}, {Repository: "Acme/App", Number: 3}, web})
			if err != nil || edited != tc.want || edited && got != web {
				t.Fatalf("edited = %v %s, %v", edited, got, err)
			}
		})
	}
}
