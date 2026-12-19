// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPolicyClientReadsRecentAndTimeline(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		paths = append(paths, r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/policy/repositories/Smana/a/decisions":
			_, _ = w.Write([]byte(`{"repository":"Smana/a","since":"2026-11-01","decisions":[]}`))
		case "/api/policy/repositories/Smana/a/decisions/42":
			_, _ = w.Write([]byte(`{"repository":"Smana/a","pullRequest":42,"decisions":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}
	recent, err := c.PolicyRecent(t.Context(), "Smana/a", "2026-11-01")
	if err != nil || recent.Repository != "Smana/a" || recent.Since != "2026-11-01" {
		t.Fatalf("%+v %v", recent, err)
	}
	timeline, err := c.PolicyTimeline(t.Context(), "Smana/a", 42)
	if err != nil || timeline.PullRequest != 42 {
		t.Fatalf("%+v %v", timeline, err)
	}
	want := []string{"/api/policy/repositories/Smana/a/decisions?since=2026-11-01", "/api/policy/repositories/Smana/a/decisions/42"}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths %q, want %q", paths, want)
		}
	}
}

// RP12: the broker answers a promotion 201 Created with its record, kind and head; a refusal
// carries its code and, for not_eligible, its blockers as bounded codes only.
func TestPolicyPromoteReadsTheBrokersReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Class string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch in.Class {
		case "docs":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","repository":"Smana/a","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91","branch":"factory/promote-docs-ba5e000"},"proposal":{"path":".github/agent-factory.yaml","line":6,"file":"x\n"},"kind":"raise","head":"c0ffee0000000000000000000000000000000000"}`))
		case "again":
			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91"}}`))
		default:
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"not_eligible","blockers":["no_drill","Bad Code!","below_minimum"]}`))
		}
	}))
	defer srv.Close()
	c := Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}
	got, err := c.PolicyPromote(t.Context(), "Smana/a", "docs", "")
	if err != nil {
		t.Fatal(err)
	}
	want := PromotionReply{Promotion: PromotionRecord{ID: "p1", State: "pr_opened", PullRequest: 91,
		PullRequestURL: "https://github.com/Smana/a/pull/91", Branch: "factory/promote-docs-ba5e000"},
		Kind: "raise", Head: "c0ffee0000000000000000000000000000000000"}
	if got.Promotion != want.Promotion || got.Kind != want.Kind || got.Head != want.Head || got.Proposal.Line != 6 {
		t.Fatalf("reply %+v", got)
	}
	if got, err := c.PolicyPromote(t.Context(), "Smana/a", "again", ""); err != nil || got.Promotion.PullRequest != 91 {
		t.Fatalf("an existing record answered 200: %+v %v", got, err)
	}
	_, err = c.PolicyPromote(t.Context(), "Smana/a", "blocked", "")
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Refused != "not_eligible" || !slices.Equal(ref.Blockers, []string{"no_drill", "below_minimum"}) {
		t.Fatalf("refusal %#v", err)
	}
}
