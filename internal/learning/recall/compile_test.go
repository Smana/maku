// SPDX-License-Identifier: Apache-2.0

package recall

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestCompileFiltersPrecedenceAndDataClass(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)

	activePublic := learningtest.ActiveLesson()
	activeInternal := learningtest.ActiveLesson()
	activeInternal.ID = "les_internal"
	activeInternal.DataClass = journey.DataClassInternal
	quarantined := learningtest.QuarantinedLesson()
	disputed := learningtest.DisputedLesson()
	expired := learningtest.ActiveLesson()
	expired.ID = "les_expired"
	expired.ExpiresAt = &past
	reviewerOnly := learningtest.ActiveLesson()
	reviewerOnly.ID = "les_rev_precision"
	reviewerOnly.Kind = "reviewer_precision"
	reviewerOnly.Role = "reviewer"
	federatedDup := learningtest.ActiveLesson()
	federatedDup.ID = "les_federated_dup"
	federatedDup.ScopeType = "federated"
	personalAlice := learningtest.ActiveLesson()
	personalAlice.ID = "les_personal_alice"
	personalAlice.ScopeType = "personal"
	personalAlice.OwnerSubject = "oidc:alice"
	personalAlice.Kind = "personal_preference"
	personalBob := personalAlice
	personalBob.ID = "les_personal_bob"
	personalBob.OwnerSubject = "oidc:bob"

	all := []store.LearningClaim{
		activePublic, activeInternal, quarantined, disputed, expired,
		reviewerOnly, federatedDup, personalAlice, personalBob,
	}

	t.Run("public run excludes internal, quarantined, disputed, expired, reviewer_precision, other personal, and suppressed federated", func(t *testing.T) {
		res := Compile(CompileInput{
			Repository:       learningtest.FixtureRepo,
			DataClass:        journey.DataClassPublic,
			Role:             "implementer",
			TaskClass:        "configuration",
			OwnerSubject:     "oidc:alice",
			Paths:            []string{"charts/maku/values.yaml"},
			ValidityEpoch:    "ep_2026_11",
			StableVariantSHA: "var_v2",
			Now:              now,
		}, all)
		if res.Outcome != "applied" {
			t.Fatalf("Outcome = %q, want applied", res.Outcome)
		}
		if res.SuppressedCount != 1 {
			t.Fatalf("SuppressedCount = %d, want 1 (federated dup suppressed by repo lesson)", res.SuppressedCount)
		}
		if len(res.Manifest.Entries) != 2 {
			t.Fatalf("entries = %+v, want [activePublic, personalAlice]", res.Manifest.Entries)
		}
		if res.Manifest.Entries[0].LessonID != activePublic.ID || res.Manifest.Entries[1].LessonID != personalAlice.ID {
			t.Fatalf("unexpected entry order: %+v", res.Manifest.Entries)
		}
		if res.Manifest.RecallSnapshotSHA == "" {
			t.Fatal("expected non-empty RecallSnapshotSHA")
		}
	})

	t.Run("internal run accepts both public and internal lessons (A4)", func(t *testing.T) {
		res := Compile(CompileInput{
			Repository:    learningtest.FixtureRepo,
			DataClass:     journey.DataClassInternal,
			Role:          "implementer",
			ValidityEpoch: "ep_2026_11",
			Now:           now,
		}, []store.LearningClaim{activePublic, activeInternal})
		if len(res.Manifest.Entries) != 2 {
			t.Fatalf("internal run got %d entries, want 2", len(res.Manifest.Entries))
		}
	})

	t.Run("without_recall produces empty entries while preserving stable variant", func(t *testing.T) {
		res := Compile(CompileInput{
			Repository:       learningtest.FixtureRepo,
			DataClass:        journey.DataClassPublic,
			Role:             "implementer",
			StableVariantSHA: "var_evolved_v3",
			WithoutRecall:    true,
			Now:              now,
		}, all)
		if res.Outcome != "without_recall" || len(res.Manifest.Entries) != 0 || res.Manifest.StableVariantSHA != "var_evolved_v3" {
			t.Fatalf("without_recall result = %+v", res)
		}
	})
}

func TestResolveStageNarrowsAndWithholdsStoppedEntries(t *testing.T) {
	c1 := learningtest.ActiveLesson()
	c2 := learningtest.ActiveLesson()
	c2.ID = "les_go_01"
	c2.Paths = []string{"internal/**"}
	c2.Lesson = "Run race detector on internal packages."
	c2.ContentSHA = learningtest.ContentSHA(c2.Lesson, c2.Verification)
	cNew := learningtest.ActiveLesson()
	cNew.ID = "les_activated_midrun"

	compiled := Compile(CompileInput{
		Repository:    learningtest.FixtureRepo,
		DataClass:     journey.DataClassPublic,
		Role:          "implementer",
		ValidityEpoch: "ep_2026_11",
	}, []store.LearningClaim{c1, c2})

	claimsByID := map[string]store.LearningClaim{
		c1.ID:   c1,
		c2.ID:   c2,
		cNew.ID: cNew, // activated after compile — must NEVER appear!
	}

	// Pre-handoff changed only charts/maku/values.yaml: narrows to c1 only, never adds cNew.
	hints := ResolveStage(ResolveInput{
		Manifest:     compiled.Manifest,
		Stage:        "verify",
		ChangedPaths: []string{"charts/maku/values.yaml"},
	}, claimsByID)
	if len(hints) != 1 || hints[0].LessonID != c1.ID {
		t.Fatalf("ResolveStage narrowed = %+v, want only %s", hints, c1.ID)
	}

	// Stopping c1 mid-run withholds it from later stages (A11).
	hintsAfterStop := ResolveStage(ResolveInput{
		Manifest:          compiled.Manifest,
		Stage:             "verify",
		ChangedPaths:      []string{"charts/maku/values.yaml"},
		WithheldLessonIDs: map[string]bool{c1.ID: true},
	}, claimsByID)
	if len(hintsAfterStop) != 0 {
		t.Fatalf("expected stopped lesson withheld, got %+v", hintsAfterStop)
	}

	// Mutated lesson text whose contentSHA no longer matches pinned entry is withheld (A11).
	mutated := c1
	mutated.ContentSHA = "different_sha"
	claimsByID[c1.ID] = mutated
	hintsMutated := ResolveStage(ResolveInput{
		Manifest:     compiled.Manifest,
		Stage:        "verify",
		ChangedPaths: []string{"charts/maku/values.yaml"},
	}, claimsByID)
	if len(hintsMutated) != 0 {
		t.Fatalf("expected contentSHA mismatch withheld, got %+v", hintsMutated)
	}
}
