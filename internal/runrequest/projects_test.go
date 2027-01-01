// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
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

func TestActOnProjectSendsWhatThePersonSaw(t *testing.T) {
	var seen []string
	answers := func(w http.ResponseWriter) { w.WriteHeader(http.StatusOK) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		answers(w)
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	start := ProjectStart{Issues: []projectwire.StartIssue{{Repository: "acme/web", Issue: 12}}, AmountMicroUSD: 5_100_000}

	if err := f.ActOnProject(t.Context(), "", "k3f7a2qz", "start", start); !errors.Is(err, ErrForbidden) || len(seen) != 0 {
		t.Fatalf("no token: %v, sent %v", err, seen)
	}
	if err := f.ActOnProject(t.Context(), "tok", "../tasks", "start", start); err == nil || len(seen) != 0 {
		t.Fatalf("an id that is none: %v, sent %v", err, seen)
	}
	for _, tc := range []struct {
		act  string
		body any
		want string
	}{
		{"start", start, `{"issues":[{"repository":"acme/web","issue":12}],"amountMicroUSD":5100000}`},
		{"add", ProjectAdd{AmountMicroUSD: 15_300_000, ApprovedMicroUSD: 35_700_000}, `{"amountMicroUSD":15300000,"approvedMicroUSD":35700000}`},
		{"stop", struct{}{}, `{}`},
	} {
		if err := f.ActOnProject(t.Context(), "tok", "k3f7a2qz", tc.act, tc.body); err != nil {
			t.Fatal(err)
		}
		if want := "POST /v1/projects/k3f7a2qz/" + tc.act + " Bearer tok " + tc.want; seen[len(seen)-1] != want {
			t.Errorf("sent %s\nwant %s", seen[len(seen)-1], want)
		}
	}
	answers = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"project_changed"}`))
	}
	var ref ErrRefused
	if err := f.ActOnProject(t.Context(), "tok", "k3f7a2qz", "start", start); !errors.As(err, &ref) || ref.Status != http.StatusConflict || ref.Reason != "project_changed" {
		t.Errorf("a refusal: %v", err)
	}
}
