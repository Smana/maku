// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/httpx"
)

// Stage 6: the evidence is read with the caller's own token, never without one, and a refusal
// keeps its bounded reason.
func TestPolicyReadsForwardTheCallersToken(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/policy/preview":
			_, _ = w.Write([]byte(`{"valid":true,"simulation":{"enabled":false}}`))
		case "/v1/policy/decisions":
			_, _ = w.Write([]byte(`{"repository":"Smana/cloud-native-ref","pullRequest":12,"decisions":[]}`))
		case "/v1/policy/repositories":
			_, _ = w.Write([]byte(`{"repositories":["Smana/cloud-native-ref"]}`))
		case "/v1/policy/evidence":
			if r.URL.Query().Get("repository") != "Smana/cloud-native-ref" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"not_found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"repository":"Smana/cloud-native-ref","minimum":20,"classes":[{"class":"docs-links","mode":"shadow"}]}`))
		}
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	if _, err := f.PolicyEvidence(t.Context(), "", "Smana/cloud-native-ref"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	r, err := f.PolicyEvidence(t.Context(), "tok", "Smana/cloud-native-ref")
	if err != nil || r.Minimum != 20 || r.Classes[0].Class != "docs-links" || seen[0] != "GET /v1/policy/evidence?repository=Smana%2Fcloud-native-ref Bearer tok" {
		t.Fatalf("%+v %v %q", r, err, seen)
	}
	var ref ErrRefused
	if _, err := f.PolicyEvidence(t.Context(), "tok", "Smana/other"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound || ref.Reason != "not_found" {
		t.Fatalf("%v", err)
	}
	if rs, err := f.PolicyRepositories(t.Context(), "tok"); err != nil || len(rs.Repositories) != 1 {
		t.Fatalf("%q %v", rs, err)
	}
	if pv, err := f.PolicyPreview(t.Context(), "tok", "Smana/cloud-native-ref", "factory: aws-0\n"); err != nil || !pv.Valid {
		t.Fatalf("%+v %v", pv, err)
	}
	if tl, err := f.PolicyDecisions(t.Context(), "tok", "Smana/cloud-native-ref", 12); err != nil || tl.PullRequest != 12 ||
		seen[len(seen)-1] != "GET /v1/policy/decisions?pr=12&repository=Smana%2Fcloud-native-ref Bearer tok" {
		t.Fatalf("%+v %v %q", tl, err, seen)
	}
	if recent, err := f.PolicyRecentDecisions(t.Context(), "tok", "Smana/cloud-native-ref", "2026-11-01"); err != nil || len(recent.Decisions) != 0 ||
		seen[len(seen)-1] != "GET /v1/policy/decisions?repository=Smana%2Fcloud-native-ref&since=2026-11-01 Bearer tok" {
		t.Fatalf("%+v %v %q", recent, err, seen)
	}
}

// v4 D3: the factory's banner codes and environment metadata, read with the caller's own token,
// never without one. An older factory sending only unsafe still decodes cleanly.
func TestInstallReadsTheFactorysCodes(t *testing.T) {
	var seen string
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	if _, err := f.Install(t.Context(), ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	body = `{"unsafe":["private_code_unacknowledged"],"version":"v0.58.0","factory":"gcp-0","namespace":"agent-system","defaultHarness":"opencode","policyStage":"manage","hardening":"enforce","routinesUIWrite":true,"projectsLabel":"maku:project","demo":false}`
	got, err := f.Install(t.Context(), "tok")
	if err != nil || len(got.Unsafe) != 1 || got.Unsafe[0] != "private_code_unacknowledged" ||
		got.Version != "v0.58.0" || got.Factory != "gcp-0" || got.Namespace != "agent-system" ||
		got.DefaultHarness != "opencode" || got.PolicyStage != "manage" || got.Hardening != "enforce" ||
		got.RoutinesUIWrite == nil || !*got.RoutinesUIWrite || got.Demo || got.ProjectsLabel != "maku:project" ||
		seen != "GET /v1/install Bearer tok" {
		t.Fatalf("%+v %v %q", got, err, seen)
	}
	// Backward compatibility: an older factory only sends {"unsafe":[...]}.
	body = `{"unsafe":["private_code_unacknowledged"]}`
	legacy, err := f.Install(t.Context(), "tok")
	if err != nil || len(legacy.Unsafe) != 1 || legacy.Unsafe[0] != "private_code_unacknowledged" ||
		legacy.Version != "" || legacy.Factory != "" || legacy.RoutinesUIWrite != nil {
		t.Fatalf("legacy: %+v %v", legacy, err)
	}
}

// RP5: a promotion refusal keeps the factory's blockers, codes only and bounded, so a forwarded
// not_eligible still names what blocks it; free text and overflow never pass.
func TestPolicyPromoteRefusalKeepsBoundedBlockers(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"the evidence's codes, in order", `{"error":"not_eligible","blockers":["below_minimum","no_drill"]}`,
			[]string{"below_minimum", "no_drill"}},
		{"none when the refusal names none", `{"error":"policy_moving"}`, nil},
		{"free text, an over-long code and a non-string are dropped",
			`{"error":"not_eligible","blockers":["Below minimum!","` + strings.Repeat("a", 49) + `",7,"bad_outcome"]}`, []string{"bad_outcome"}},
		{"at most maxBlockers are kept",
			`{"error":"not_eligible","blockers":["a","b","c","d","e","f","g","h","i","j"]}`, []string{"a", "b", "c", "d", "e", "f", "g", "h"}},
		{"a refusal with an unreadable code keeps no blockers", `{"error":"Not Eligible","blockers":["no_drill"]}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, err := Factory{URL: srv.URL, HC: srv.Client()}.PolicyPromote(t.Context(), "tok", "Smana/maku", "docs-links", 0)
			var ref ErrRefused
			if !errors.As(err, &ref) || ref.Status != http.StatusConflict || !slices.Equal(ref.Blockers, tc.want) {
				t.Fatalf("%v: %+v (want blockers %q)", err, ref, tc.want)
			}
		})
	}
}

// Regression test for v0.66.0-rc.3: GET /v1/policy/evidence on Smana/cloud-native-ref returned
// 74,692 bytes, exceeding the generic 64 KiB maxResponse cap.
func TestPolicyEvidenceReadsOver64KiB(t *testing.T) {
	classes := make([]map[string]any, 0, 200)
	pad := strings.Repeat("x", 350)
	for i := range 200 {
		classes = append(classes, map[string]any{
			"class": fmt.Sprintf("policy-%03d", i),
			"mode":  "shadow",
			"note":  pad,
		})
	}
	payload, err := json.Marshal(map[string]any{
		"repository": "Smana/cloud-native-ref",
		"minimum":    20,
		"classes":    classes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) <= maxResponse {
		t.Fatalf("test payload %d bytes must exceed maxResponse %d", len(payload), maxResponse)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/policy/evidence" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	rep, err := f.PolicyEvidence(t.Context(), "tok", "Smana/cloud-native-ref")
	if err != nil {
		t.Fatalf("PolicyEvidence(%d bytes): %v", len(payload), err)
	}
	if rep.Repository != "Smana/cloud-native-ref" || len(rep.Classes) != 200 {
		t.Fatalf("unexpected report: repo=%q classes=%d", rep.Repository, len(rep.Classes))
	}

	// Still refuses bodies over maxPolicyResponse.
	tooBig := strings.Repeat("a", maxPolicyResponse+1)
	bigSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(tooBig))
	}))
	defer bigSrv.Close()
	if _, err := (Factory{URL: bigSrv.URL, HC: bigSrv.Client()}).PolicyEvidence(t.Context(), "tok", "Smana/cloud-native-ref"); !errors.Is(err, httpx.ErrBodyTooLarge) {
		t.Fatalf("expected ErrBodyTooLarge over %d bytes, got %v", maxPolicyResponse, err)
	}
}
