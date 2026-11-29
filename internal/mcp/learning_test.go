// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Smana/maku/internal/learning/api"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/learning/recall"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/store"
)

type fakeLearningClient struct {
	claims map[string]store.LearningClaim
}

func (f *fakeLearningClient) ResolveRecall(_ context.Context, req api.ResolveRecallRequest) (api.ResolveRecallResponse, error) {
	return api.ResolveRecallResponse{
		RecallSnapshotSHA: req.Manifest.RecallSnapshotSHA,
		Hints: recall.ResolveStage(recall.ResolveInput{
			Manifest:     req.Manifest,
			Stage:        req.Stage,
			ChangedPaths: req.ChangedPaths,
		}, f.claims),
	}, nil
}

func (f *fakeLearningClient) SearchRecall(_ context.Context, req api.SearchRecallRequest) (api.ResolveRecallResponse, error) {
	return api.ResolveRecallResponse{
		RecallSnapshotSHA: req.Manifest.RecallSnapshotSHA,
		Hints:             recall.SearchSnapshot(req.Manifest, req.Query, req.Limit, nil, f.claims),
	}, nil
}

func TestLearningToolsReadOnlyAndSnapshotBound(t *testing.T) {
	c1 := learningtest.ActiveLesson()
	manifest := recall.Compile(recall.CompileInput{
		Repository:    learningtest.FixtureRepo,
		DataClass:     "public",
		Role:          "implementer",
		ValidityEpoch: "ep_2026_11",
	}, []store.LearningClaim{c1}).Manifest

	cl := &fakeLearningClient{claims: map[string]store.LearningClaim{c1.ID: c1}}
	tools := LearningTools(LearningConfig{
		Enabled: true,
		ManifestForRun: func(_ context.Context, runID string) (recall.Manifest, bool, error) {
			if runID == "run-1" {
				return manifest, true, nil
			}
			return recall.Manifest{}, false, nil
		},
	}, cl)

	byName := map[string]Tool{}
	for _, tl := range tools {
		if tl.Action != policy.Read {
			t.Fatalf("learning tool %s must be policy.Read, got %v", tl.Name, tl.Action)
		}
		if tl.Name == "learning_write" {
			t.Fatal("learning_write must never exist")
		}
		byName[tl.Name] = tl
	}
	if len(byName) != 3 {
		t.Fatalf("expected 3 read-only tools, got %d", len(byName))
	}
	if !byName["learning_resolve"].HarnessOnly {
		t.Fatal("learning_resolve must be HarnessOnly so models cannot call it directly")
	}
	if byName["learning_search"].HarnessOnly || byName["learning_get"].HarnessOnly {
		t.Fatal("learning_search and learning_get must be callable by permitted roles")
	}

	caller := Caller{Run: runwatch.Run{ID: "run-1", Role: "implementer"}}

	// learning_get verifies exact contentSHA and refuses lessons outside the snapshot.
	got, err := byName["learning_get"].Call(t.Context(), caller, json.RawMessage(`{"lessonID":"`+c1.ID+`"}`))
	if err != nil {
		t.Fatalf("learning_get active pinned: %v", err)
	}
	hint, ok := got.(recall.StageHint)
	if !ok || hint.ContentSHA != c1.ContentSHA {
		t.Fatalf("learning_get = %+v", got)
	}
	if _, err := byName["learning_get"].Call(t.Context(), caller, json.RawMessage(`{"lessonID":"les_unpinned"}`)); err == nil {
		t.Fatal("learning_get must refuse unpinned lesson")
	}

	// learning_resolve refuses mismatched manifestSHA.
	if _, err := byName["learning_resolve"].Call(t.Context(), caller, json.RawMessage(`{"stage":"verify","manifestSHA":"wrong"}`)); err == nil {
		t.Fatal("learning_resolve must refuse wrong manifestSHA")
	}
	if _, err := byName["learning_resolve"].Call(t.Context(), caller, json.RawMessage(`{"stage":"verify","manifestSHA":"`+manifest.RecallSnapshotSHA+`","changedPaths":["charts/maku/values.yaml"]}`)); err != nil {
		t.Fatalf("learning_resolve valid: %v", err)
	}
}
