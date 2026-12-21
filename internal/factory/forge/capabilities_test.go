// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-github/v92/github"
)

func testCapGitHub(t *testing.T, h http.HandlerFunc) *GitHub {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	base := u.String()
	rest, err := github.NewClient(github.WithHTTPClient(srv.Client()), github.WithURLs(&base, &base))
	if err != nil {
		t.Fatal(err)
	}
	return &GitHub{
		api:   u,
		plain: srv.Client(),
		owner: "acme",
		name:  "payments-api",
		rest:  rest,
		now:   time.Now,
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestReviewedCapabilities(t *testing.T) {
	const (
		shaParent = "0000000000000000000000000000000000000001"
		shaMerge  = "0000000000000000000000000000000000000002"
		shaPRHead = "0000000000000000000000000000000000000003"
		shaPolicy = "0000000000000000000000000000000000000004"
		shaMoved  = "0000000000000000000000000000000000000099"
	)

	fenceBefore := "factory: production\n"
	fenceOptIn := "factory: production\ncapabilities:\n  - payments-health-v1\n"
	fenceLaterPolicy := "factory: production\nmergePolicies:\n  - name: docs-links\n    mode: shadow\ncapabilities:\n  - payments-health-v1\n"

	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}

	t.Run("reviewed PR on protected default branch succeeds even after unrelated mergePolicies edit", func(t *testing.T) {
		files := map[string]string{
			shaParent: fenceBefore,
			shaPRHead: fenceOptIn,
			shaMerge:  fenceOptIn,
			shaPolicy: fenceLaterPolicy,
		}
		gh := testCapGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/acme/payments-api":
				writeJSON(w, map[string]any{"default_branch": "main"})
			case "/repos/acme/payments-api/branches/main":
				writeJSON(w, map[string]any{"protected": true, "commit": map[string]any{"sha": shaPolicy}})
			case "/repos/acme/payments-api/contents/.github/agent-factory.yaml":
				ref := r.URL.Query().Get("ref")
				content, ok := files[ref]
				if !ok {
					http.NotFound(w, r)
					return
				}
				writeJSON(w, map[string]any{"type": "file", "path": ".github/agent-factory.yaml", "encoding": "base64", "sha": "blob-" + ref[39:], "content": b64(content)})
			case "/repos/acme/payments-api/commits":
				writeJSON(w, []map[string]any{
					{"sha": shaPolicy, "parents": []map[string]any{{"sha": shaMerge}}},
					{"sha": shaMerge, "parents": []map[string]any{{"sha": shaParent}}},
				})
			case "/repos/acme/payments-api/commits/" + shaMerge + "/pulls":
				writeJSON(w, []map[string]any{{
					"number":           42,
					"state":            "closed",
					"merged_at":        "2026-12-21T10:00:00Z",
					"merge_commit_sha": shaMerge,
					"user":             map[string]any{"login": "alice", "type": "User"},
					"base":             map[string]any{"ref": "main"},
					"head":             map[string]any{"sha": shaPRHead},
				}})
			case "/repos/acme/payments-api/pulls/42/reviews":
				writeJSON(w, []map[string]any{{
					"state":        "APPROVED",
					"commit_id":    shaPRHead,
					"submitted_at": "2026-12-21T09:55:00Z",
					"user":         map[string]any{"login": "carol", "type": "User"},
				}})
			case "/repos/acme/payments-api/commits/HEAD":
				w.Header().Set("Content-Type", "application/vnd.github.sha")
				_, _ = w.Write([]byte(shaPolicy))
			default:
				http.NotFound(w, r)
			}
		})

		proof, err := gh.ReviewedCapabilities(context.Background(), []string{"alice", "carol"})
		if err != nil {
			t.Fatalf("ReviewedCapabilities error: %v", err)
		}
		if proof.Factory != "production" || proof.Head != shaPolicy || proof.Merge != shaMerge {
			t.Fatalf("unexpected proof: %+v", proof)
		}
		if !slices.Equal(proof.IDs, []string{"payments-health-v1"}) {
			t.Fatalf("IDs = %v", proof.IDs)
		}
	})

	t.Run("single-maintainer repo allowed via merged PR on protected branch", func(t *testing.T) {
		gh := testCapGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/acme/payments-api":
				writeJSON(w, map[string]any{"default_branch": "main"})
			case "/repos/acme/payments-api/branches/main":
				writeJSON(w, map[string]any{"protected": true, "commit": map[string]any{"sha": shaMerge}})
			case "/repos/acme/payments-api/contents/.github/agent-factory.yaml":
				if r.URL.Query().Get("ref") == shaParent {
					writeJSON(w, map[string]any{"type": "file", "path": ".github/agent-factory.yaml", "encoding": "base64", "sha": "b1", "content": b64(fenceBefore)})
					return
				}
				writeJSON(w, map[string]any{"type": "file", "path": ".github/agent-factory.yaml", "encoding": "base64", "sha": "b2", "content": b64(fenceOptIn)})
			case "/repos/acme/payments-api/commits":
				writeJSON(w, []map[string]any{{"sha": shaMerge, "parents": []map[string]any{{"sha": shaParent}}}})
			case "/repos/acme/payments-api/commits/" + shaMerge + "/pulls":
				writeJSON(w, []map[string]any{{
					"number": 7, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": shaMerge,
					"user": map[string]any{"login": "smana", "type": "User"},
					"base": map[string]any{"ref": "main"}, "head": map[string]any{"sha": shaPRHead},
				}})
			case "/repos/acme/payments-api/pulls/7/reviews":
				writeJSON(w, []map[string]any{})
			case "/repos/acme/payments-api/commits/HEAD":
				_, _ = w.Write([]byte(shaMerge))
			default:
				http.NotFound(w, r)
			}
		})
		proof, err := gh.ReviewedCapabilities(context.Background(), []string{"smana"})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(proof.IDs) != 1 {
			t.Fatalf("proof = %+v", proof)
		}
	})

	rejectCases := map[string]struct {
		protected bool
		prs       []map[string]any
		reviews   []map[string]any
		finalHead string
	}{
		"unprotected branch": {
			protected: false,
			finalHead: shaMerge,
		},
		"direct push with no PR": {
			protected: true,
			prs:       []map[string]any{},
			finalHead: shaMerge,
		},
		"bot-only review": {
			protected: true,
			prs: []map[string]any{{
				"number": 9, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": shaMerge,
				"user": map[string]any{"login": "alice", "type": "User"},
				"base": map[string]any{"ref": "main"}, "head": map[string]any{"sha": shaPRHead},
			}},
			reviews: []map[string]any{{
				"state": "APPROVED", "commit_id": shaPRHead, "submitted_at": "2026-12-21T09:55:00Z",
				"user": map[string]any{"login": "carol", "type": "Bot"},
			}},
			finalHead: shaMerge,
		},
		"stale approval on older commit": {
			protected: true,
			prs: []map[string]any{{
				"number": 9, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": shaMerge,
				"user": map[string]any{"login": "alice", "type": "User"},
				"base": map[string]any{"ref": "main"}, "head": map[string]any{"sha": shaPRHead},
			}},
			reviews: []map[string]any{{
				"state": "APPROVED", "commit_id": shaParent, "submitted_at": "2026-12-21T09:55:00Z",
				"user": map[string]any{"login": "carol", "type": "User"},
			}},
			finalHead: shaMerge,
		},
		"dismissed approval": {
			protected: true,
			prs: []map[string]any{{
				"number": 9, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": shaMerge,
				"user": map[string]any{"login": "alice", "type": "User"},
				"base": map[string]any{"ref": "main"}, "head": map[string]any{"sha": shaPRHead},
			}},
			reviews: []map[string]any{
				{"state": "APPROVED", "commit_id": shaPRHead, "submitted_at": "2026-12-21T09:50:00Z", "user": map[string]any{"login": "carol", "type": "User"}},
				{"state": "DISMISSED", "commit_id": shaPRHead, "submitted_at": "2026-12-21T09:55:00Z", "user": map[string]any{"login": "carol", "type": "User"}},
			},
			finalHead: shaMerge,
		},
		"moved default branch head": {
			protected: true,
			prs: []map[string]any{{
				"number": 9, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": shaMerge,
				"user": map[string]any{"login": "alice", "type": "User"},
				"base": map[string]any{"ref": "main"}, "head": map[string]any{"sha": shaPRHead},
			}},
			reviews: []map[string]any{{
				"state": "APPROVED", "commit_id": shaPRHead, "submitted_at": "2026-12-21T09:55:00Z",
				"user": map[string]any{"login": "carol", "type": "User"},
			}},
			finalHead: shaMoved,
		},
	}

	for name, tc := range rejectCases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			gh := testCapGitHub(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch {
				case r.URL.Path == "/repos/acme/payments-api":
					writeJSON(w, map[string]any{"default_branch": "main"})
				case r.URL.Path == "/repos/acme/payments-api/branches/main":
					writeJSON(w, map[string]any{"protected": tc.protected, "commit": map[string]any{"sha": shaMerge}})
				case r.URL.Path == "/repos/acme/payments-api/contents/.github/agent-factory.yaml":
					if r.URL.Query().Get("ref") == shaParent {
						writeJSON(w, map[string]any{"type": "file", "path": ".github/agent-factory.yaml", "encoding": "base64", "sha": "b1", "content": b64(fenceBefore)})
						return
					}
					writeJSON(w, map[string]any{"type": "file", "path": ".github/agent-factory.yaml", "encoding": "base64", "sha": "b2", "content": b64(fenceOptIn)})
				case r.URL.Path == "/repos/acme/payments-api/commits":
					writeJSON(w, []map[string]any{{"sha": shaMerge, "parents": []map[string]any{{"sha": shaParent}}}})
				case r.URL.Path == "/repos/acme/payments-api/commits/"+shaMerge+"/pulls":
					writeJSON(w, tc.prs)
				case strings.HasSuffix(r.URL.Path, "/reviews"):
					writeJSON(w, tc.reviews)
				case r.URL.Path == "/repos/acme/payments-api/commits/HEAD":
					_, _ = w.Write([]byte(tc.finalHead))
				default:
					http.NotFound(w, r)
				}
			})
			_, err := gh.ReviewedCapabilities(context.Background(), []string{"alice", "carol"})
			if !errors.Is(err, ErrCapabilityUnreviewed) {
				t.Fatalf("err = %v, want ErrCapabilityUnreviewed", err)
			}
		})
	}
}
