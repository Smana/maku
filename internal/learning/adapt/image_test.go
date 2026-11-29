// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"strings"
	"testing"
)

func TestImageProvenanceAndExactDigestPinning(t *testing.T) {
	shaA := "sha256:" + strings.Repeat("a", 64)
	shaB := "sha256:" + strings.Repeat("b", 64)
	shaImg1 := "ghcr.io/smana/maku-harness-candidates@sha256:" + strings.Repeat("1", 64)
	shaImg2 := "ghcr.io/smana/maku-harness-candidates@sha256:" + strings.Repeat("2", 64)

	pol := ImageBuildPolicy{
		ProductionRegistry: "ghcr.io/smana/maku-harness",
		CandidateRegistry:  "ghcr.io/smana/maku-harness-candidates",
		PinnedBaseImage:    "ghcr.io/smana/maku-harness@sha256:" + strings.Repeat("0", 64),
		BaseDockerfileSHA:  shaA,
		DependencyLockSHA:  shaB,
		BuilderSecretName:  "learning-candidate-registry-push",
		ProductionSecret:   "release-registry-push",
	}

	b := Bundle{
		ID: "cand-img-1", Repository: "Smana/maku", Kind: KindHarnessCode, DataClass: "public",
		BaseCommit: strings.Repeat("c", 40), CommitSHA: strings.Repeat("d", 40),
		ExperimentPolicyHash: shaA, ValidityEpoch: "ep-1",
		Reproducer:      &ReproducerRef{Path: "images/maku-harness/tests/test_x.py", TestName: "test_x"},
		SourceLessonIDs: []string{"les_1"},
		Files:           []FileChange{{Path: "images/maku-harness/fix.py", Content: "x = 1\n"}},
	}
	b.ContentSHA = b.CanonicalContentSHA()

	prov := ImageProvenance{
		CandidateID:       b.ID,
		SourceCommit:      b.CommitSHA,
		BundleContentSHA:  b.ContentSHA,
		ReproducerEvalID:  "eval_code_1",
		BaseImageDigest:   pol.PinnedBaseImage,
		BaseDockerfileSHA: pol.BaseDockerfileSHA,
		DependencyLockSHA: pol.DependencyLockSHA,
		ImageDigest:       shaImg1,
		BuildNetwork:      []string{"ghcr.io/smana/maku-harness", "ghcr.io/smana/maku-harness-candidates"},
	}

	if err := pol.VerifyProvenance(prov, b); err != nil {
		t.Fatalf("VerifyProvenance valid: %v", err)
	}
	h1 := prov.ManifestBindingHash()

	// Substituting another image digest changes manifest binding and fails exact pointer check.
	prov2 := prov
	prov2.ImageDigest = shaImg2
	if prov2.ManifestBindingHash() == h1 {
		t.Fatal("manifest binding hash did not change on substituted image digest")
	}
	if err := VerifyPinnedRunImage(shaImg2, shaImg1, true); !errors.Is(err, ErrImageDigestMismatch) {
		t.Fatalf("substituted digest: got %v, want ErrImageDigestMismatch", err)
	}
	if err := VerifyPinnedRunImage("ghcr.io/smana/maku-harness-candidates:latest", shaImg1, true); !errors.Is(err, ErrImageNotDigestPinned) {
		t.Fatalf("mutable tag: got %v, want ErrImageNotDigestPinned", err)
	}
	if err := VerifyPinnedRunImage(shaImg1, shaImg1, false); !errors.Is(err, ErrHarnessCodeNotEnabled) {
		t.Fatalf("Q2 gate: got %v, want ErrHarnessCodeNotEnabled", err)
	}
	if err := VerifyPinnedRunImage(shaImg1, shaImg1, true); err != nil {
		t.Fatalf("exact pointer match: %v", err)
	}

	// Production registry reuse or frozen Dockerfile drift refused.
	badPol := pol
	badPol.CandidateRegistry = pol.ProductionRegistry
	if err := badPol.VerifyProvenance(prov, b); !errors.Is(err, ErrImageRegistryViolation) {
		t.Fatalf("shared prod registry: got %v, want ErrImageRegistryViolation", err)
	}
	drift := prov
	drift.BaseDockerfileSHA = shaB
	if err := pol.VerifyProvenance(drift, b); !errors.Is(err, ErrImageInputsDrift) {
		t.Fatalf("Dockerfile drift: got %v, want ErrImageInputsDrift", err)
	}

	// Rollback refuses :latest and restores exact @sha256 digest.
	if _, err := RollbackImageDigest("ghcr.io/smana/maku-harness:latest"); !errors.Is(err, ErrImageNotDigestPinned) {
		t.Fatalf("rollback :latest: got %v, want ErrImageNotDigestPinned", err)
	}
	if got, err := RollbackImageDigest(pol.PinnedBaseImage); err != nil || got != pol.PinnedBaseImage {
		t.Fatalf("RollbackImageDigest: (%q, %v)", got, err)
	}
}
