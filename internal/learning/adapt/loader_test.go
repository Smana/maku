// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestVariantLoaderExactHashRollbackAndFaultIsolation(t *testing.T) {
	dir, mainHead := initTestGitRepo(t)
	reg := &GitRegistry{RepoDir: dir}
	fakeStore := learningtest.NewFakeStore(store.RoleLearningReflect)
	artStore := &ArtifactStore{
		Git:    reg,
		Writer: fakeStore.As(store.RoleLearningReflect),
		Reader: fakeStore.As(store.RoleLearningPromote),
	}
	allow := []string{".maku/learning/**"}
	policy := "sha256:" + strings.Repeat("c", 64)
	scopeKey := "Smana/maku|charts|implementer"

	b1, _, err := GeneratePromptBundle(PromptRequest{
		ID: "cand-v1", Repository: "Smana/maku", DataClass: "public", ScopeSlug: "charts",
		ScopeKey: scopeKey, BaseCommit: mainHead, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
		Blocks: []PromptBlock{{
			Heading: "V1", Body: "Verify schema copy v1.", VerifyChecks: []string{"task chart:check"},
			SourceLessonIDs: []string{"les_1"},
		}},
	}, allow)
	if err != nil {
		t.Fatal(err)
	}
	cc1, _, err := artStore.RecordCandidate(t.Context(), b1, allow, mainHead)
	if err != nil {
		t.Fatal(err)
	}

	b2, _, err := GeneratePromptBundle(PromptRequest{
		ID: "cand-v2", Repository: "Smana/maku", DataClass: "public", ScopeSlug: "charts",
		ScopeKey: scopeKey, BaseCommit: mainHead, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
		Blocks: []PromptBlock{{
			Heading: "V2", Body: "Verify schema copy v2.", VerifyChecks: []string{"task chart:check"},
			SourceLessonIDs: []string{"les_2"},
		}},
	}, allow)
	if err != nil {
		t.Fatal(err)
	}
	cc2, _, err := artStore.RecordCandidate(t.Context(), b2, allow, mainHead)
	if err != nil {
		t.Fatal(err)
	}

	loader := NewVariantLoader(artStore.PromoterView(), 8)

	// Load stable v1.
	v1, err := loader.SyncPointer(t.Context(), "Smana/maku", scopeKey, cc1.ContentSHA, "", "", allow)
	if err != nil || v1.CommitSHA != cc1.CommitSHA {
		t.Fatalf("SyncPointer v1: (%+v, %v)", v1, err)
	}

	// Promote to v2 with v1 as previous and verify old run still loads v1 by exact SHA.
	if _, err := loader.SyncPointer(t.Context(), "Smana/maku", scopeKey, cc2.ContentSHA, cc1.ContentSHA, "", allow); err != nil {
		t.Fatalf("SyncPointer v2: %v", err)
	}
	oldRun, err := loader.LoadBySHA(t.Context(), "Smana/maku", cc1.ContentSHA, allow)
	if err != nil || !strings.Contains(oldRun.Bundle.Files[0].Content, "v1") {
		t.Fatalf("old run pin broken: (%+v, %v)", oldRun, err)
	}

	// Malformed candidate SHA fails BEFORE pointer movement and preserves v2 intact!
	if _, err := loader.SyncPointer(t.Context(), "Smana/maku", scopeKey, "learning/candidates/cand-v2", cc2.ContentSHA, "", allow); !errors.Is(err, ErrMutableRefRefused) {
		t.Fatalf("mutable ref: got %v, want ErrMutableRefRefused", err)
	}
	if _, err := loader.SyncPointer(t.Context(), "Smana/maku", scopeKey, "sha256:"+strings.Repeat("0", 64), cc2.ContentSHA, "", allow); err == nil {
		t.Fatal("missing sha should fail closed")
	}
	cur, ok := loader.Active("Smana/maku", scopeKey)
	if !ok || cur.ContentSHA != cc2.ContentSHA {
		t.Fatalf("bad pointer degraded active variant: ok=%t cur=%+v", ok, cur)
	}

	// Atomic rollback restores exact previous SHA (v1).
	rb, err := loader.Rollback(t.Context(), "Smana/maku", scopeKey, allow)
	if err != nil || rb.ContentSHA != cc1.ContentSHA {
		t.Fatalf("Rollback: (%+v, %v)", rb, err)
	}
}
