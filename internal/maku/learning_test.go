// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/store"
)

func TestClientLearningParity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/learning":
			_ = json.NewEncoder(w).Encode(lclient.HomeResponse{
				Repository: "Smana/maku", Mode: "assist",
				Claims: []store.LearningClaim{
					{ID: "les_1", Repository: "Smana/maku", Kind: "implementer_prevention", Lesson: "Run task chart:check", Status: "active"},
					{ID: "les_2", Repository: "Smana/maku", Kind: "reviewer_precision", Lesson: "Avoid helper false positives", Status: "active"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/learning/lessons/les_1":
			_ = json.NewEncoder(w).Encode(lclient.ExplainResponse{
				Claim:    store.LearningClaim{ID: "les_1", Status: "active", Lesson: "Run task chart:check"},
				Evidence: []lclient.EvidenceItem{{EpisodeID: "ep_1"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/learning/actions":
			var req lclient.HumanActionRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(lclient.HumanActionResponse{
				Action: req.Action, Repository: req.Repository, TargetID: req.TargetID,
				DisputeID: "disp_cli1", ResultStatus: "disputed", ContainmentApplied: "immediate",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}

	list, err := cl.LearningSearch(t.Context(), "Smana/maku", "chart:check")
	if err != nil || len(list.Claims) != 1 || list.Claims[0].ID != "les_1" {
		t.Fatalf("LearningSearch = %+v err=%v", list.Claims, err)
	}
	exp, err := cl.LearningExplain(t.Context(), "Smana/maku", "les_1")
	if err != nil || exp.Claim.ID != "les_1" || len(exp.Evidence) != 1 {
		t.Fatalf("LearningExplain = %+v err=%v", exp, err)
	}
	act, err := cl.LearningAct(t.Context(), lclient.HumanActionRequest{
		Action: lclient.ActionStopLesson, Repository: "Smana/maku", TargetID: "les_1",
	})
	if err != nil || act.DisputeID != "disp_cli1" {
		t.Fatalf("LearningAct = %+v err=%v", act, err)
	}
}
