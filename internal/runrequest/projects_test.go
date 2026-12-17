// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLinkProjectMemberForwardsTheCallersToken(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		switch {
		case strings.Contains(string(body), `"issue":8`):
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"link_failed"}`))
		case strings.Contains(string(body), `"issue":9`):
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"see https://evil.example now"}`))
		case strings.Contains(string(body), `"issue":10`):
			_, _ = w.Write([]byte(`{"result":"queued"}`))
		default:
			_, _ = w.Write([]byte(`{"result":"linked"}`))
		}
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	m := ProjectMember{Project: "k3f7a2qz", UmbrellaRepository: "acme/platform", UmbrellaIssue: 412, Repository: "acme/web", Issue: 7}

	if err := f.LinkProjectMember(t.Context(), "", m); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	if len(seen) != 0 {
		t.Fatalf("a call without a token reached the factory: %v", seen)
	}
	if err := f.LinkProjectMember(t.Context(), "tok", m); err != nil {
		t.Fatal(err)
	}
	want := `POST /v1/projects/k3f7a2qz/members Bearer tok {"umbrellaRepository":"acme/platform","umbrellaIssue":412,"repository":"acme/web","issue":7}`
	if seen[0] != want {
		t.Fatalf("sent %s\nwant %s", seen[0], want)
	}
	var ref ErrRefused
	m.Issue = 8
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "link_failed" || ref.Status != http.StatusBadGateway {
		t.Fatalf("a failed link: %v", err)
	}
	m.Issue = 9
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "refused" {
		t.Fatalf("free text passed through: %v", err)
	}
	m.Issue = 10
	if err := f.LinkProjectMember(t.Context(), "tok", m); !errors.As(err, &ref) || ref.Reason != "refused" {
		t.Fatalf("a 200 that is not linked: %v", err)
	}
	m.Project = "../x"
	if err := f.LinkProjectMember(t.Context(), "tok", m); err == nil {
		t.Fatal("a hostile project id reached a URL")
	}
}
