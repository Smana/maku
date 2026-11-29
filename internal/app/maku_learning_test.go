// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/store"
)

func TestMakuLearningSubcommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/learning":
			_ = json.NewEncoder(w).Encode(humanapi.LearningHomeResponse{
				Repository: "Smana/maku", Mode: "assist",
				Claims: []store.LearningClaim{{ID: "les_1", Status: "active", Kind: "implementer_prevention", Stage: "verify", Lesson: "Run task chart:check"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/learning/lessons/les_1":
			_ = json.NewEncoder(w).Encode(humanapi.LearningExplainResponse{
				Claim:    store.LearningClaim{ID: "les_1", Status: "active", Kind: "implementer_prevention", Stage: "verify", Lesson: "Run task chart:check"},
				Evidence: []humanapi.LearningEvidenceItem{{EpisodeID: "ep_1", Relation: "supports", ActorStanding: "maintainer", Summary: "sync schema"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/learning/actions":
			var req humanapi.LearningActionRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(humanapi.LearningActionResponse{
				Action: req.Action, Repository: req.Repository, TargetID: req.TargetID,
				DisputeID: "disp_1", ResultStatus: "disputed", ContainmentApplied: "immediate",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := maku.Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}

	var out bytes.Buffer
	mr := Maku{Out: &out}

	if err := mr.learning(t.Context(), cl, []string{"list", "--repo", "Smana/maku", "--json"}); err != nil {
		t.Fatalf("learning list: %v", err)
	}
	if !strings.Contains(out.String(), `"les_1"`) {
		t.Fatalf("list output = %s", out.String())
	}

	out.Reset()
	if err := mr.learning(t.Context(), cl, []string{"explain", "les_1", "--repo", "Smana/maku"}); err != nil {
		t.Fatalf("learning explain: %v", err)
	}
	if !strings.Contains(out.String(), "ep_1") {
		t.Fatalf("explain output = %s", out.String())
	}

	// Rollback requires --yes confirmation.
	if err := mr.learning(t.Context(), cl, []string{"rollback", "Smana/maku|charts|implementer", "--repo", "Smana/maku"}); err == nil {
		t.Fatal("rollback without --yes must fail")
	}
	out.Reset()
	if err := mr.learning(t.Context(), cl, []string{"rollback", "Smana/maku|charts|implementer", "--repo", "Smana/maku", "--yes"}); err != nil {
		t.Fatalf("rollback --yes: %v", err)
	}
	if !strings.Contains(out.String(), "disp_1") {
		t.Fatalf("rollback output = %s", out.String())
	}
}
