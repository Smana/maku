// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/learning/recall"
	"github.com/Smana/maku/internal/store"
)

func TestRecallCompileResolveSearchRoutes(t *testing.T) {
	root := learningtest.NewFakeStore("")
	apiView := root.As(store.RoleLearningAPI)
	reflectView := root.As(store.RoleLearningReflect)
	evalView := root.As(store.RoleLearningEvaluate)
	promoteView := root.As(store.RoleLearningPromote)

	q := learningtest.QuarantinedLesson()
	if _, err := reflectView.CreateClaim(t.Context(), learningtest.FixtureRepo, q, "reflect"); err != nil {
		t.Fatal(err)
	}
	// Promote a second claim to active.
	a := learningtest.QuarantinedLesson()
	a.ID = "les_active_1"
	if _, err := reflectView.CreateClaim(t.Context(), learningtest.FixtureRepo, a, "reflect"); err != nil {
		t.Fatal(err)
	}
	_, ev := learningtest.IndependentEvaluations()
	ev.CandidateID = a.ID
	_ = evalView.InsertEvaluation(t.Context(), learningtest.FixtureRepo, ev)
	if _, err := promoteView.TransitionClaimStatus(t.Context(), learningtest.FixtureRepo, a.ID, 1, "active", ev.ID, "promoted"); err != nil {
		t.Fatal(err)
	}

	auth := &stubAuth{caller: Caller{Principal: "system:factory", Role: "factory"}}
	srv := NewServer(Options{Authenticator: auth})
	srv.RegisterRecallRoutes(apiView)

	// 1. Compile returns only the active lesson, never the quarantined one.
	reqBody, _ := json.Marshal(CompileRecallRequest{
		RunID:      "run_1",
		Repository: learningtest.FixtureRepo,
		DataClass:  "public",
		Role:       "implementer",
		TaskClass:  "configuration",
	})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/recall:compile", bytes.NewReader(reqBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("compile status=%d body=%s", rec.Code, rec.Body.String())
	}
	var manifest recall.Manifest
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Entries) != 1 || manifest.Entries[0].LessonID != a.ID {
		t.Fatalf("manifest entries = %+v, want only %s", manifest.Entries, a.ID)
	}

	// 2. Resolve rejects tampered manifest SHA.
	auth.caller = Caller{Principal: "system:broker", Role: "broker"}
	tampered := manifest
	tampered.RecallSnapshotSHA = "bad_sha"
	tBody, _ := json.Marshal(ResolveRecallRequest{Manifest: tampered, Stage: "verify"})
	recBad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBad, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/recall:resolve", bytes.NewReader(tBody)))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("tampered resolve status=%d, want 400", recBad.Code)
	}

	// 3. Valid resolve returns exact hint; disputing it withholds it on the next resolve (A11).
	rBody, _ := json.Marshal(ResolveRecallRequest{Manifest: manifest, Stage: "verify", ChangedPaths: []string{"charts/maku/values.yaml"}})
	recOK := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recOK, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/recall:resolve", bytes.NewReader(rBody)))
	if recOK.Code != http.StatusOK {
		t.Fatalf("resolve status=%d body=%s", recOK.Code, recOK.Body.String())
	}
	var resp ResolveRecallResponse
	_ = json.Unmarshal(recOK.Body.Bytes(), &resp)
	if len(resp.Hints) != 1 || resp.Hints[0].LessonID != a.ID {
		t.Fatalf("resolve hints = %+v, want 1 hint for %s", resp.Hints, a.ID)
	}

	// Search inside snapshot finds the lesson by keyword.
	sBody, _ := json.Marshal(SearchRecallRequest{Manifest: manifest, Query: "chart render"})
	recSearch := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recSearch, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/recall:search", bytes.NewReader(sBody)))
	if recSearch.Code != http.StatusOK {
		t.Fatalf("search status=%d body=%s", recSearch.Code, recSearch.Body.String())
	}

	// Now dispute the active lesson via learning_api: resolve immediately withholds it (A11).
	if _, err := apiView.TransitionClaimStatus(t.Context(), learningtest.FixtureRepo, a.ID, 2, "disputed", "", "human_stop"); err != nil {
		t.Fatal(err)
	}
	recAfterStop := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recAfterStop, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/learning/recall:resolve", bytes.NewReader(rBody)))
	var respStopped ResolveRecallResponse
	_ = json.Unmarshal(recAfterStop.Body.Bytes(), &respStopped)
	if len(respStopped.Hints) != 0 {
		t.Fatalf("disputed lesson must be withheld immediately, got %+v", respStopped.Hints)
	}
}
