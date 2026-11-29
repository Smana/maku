// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Closed candidate image provenance errors (PR 8 Task 6, Q2, A23).
var (
	ErrImageNotDigestPinned   = errors.New("adapt: image must be pinned by @sha256:<64-hex>")
	ErrImageRegistryViolation = errors.New("adapt: candidate registry must be isolated from production release registry")
	ErrImageInputsDrift       = errors.New("adapt: frozen Dockerfile, base image, or lockfile inputs changed")
	ErrImageDigestMismatch    = errors.New("adapt: requested image digest does not match evaluated variant pointer")
)

// ImageBuildPolicy declares the frozen base build inputs and isolated candidate registry bounds.
type ImageBuildPolicy struct {
	ProductionRegistry  string // e.g. ghcr.io/smana/maku-harness
	CandidateRegistry   string // separate candidate repo, e.g. ghcr.io/smana/maku-harness-candidates
	PinnedBaseImage     string // repo@sha256:<64-hex>
	BaseDockerfileSHA   string // sha256:<64-hex> from base commit (frozen)
	DependencyLockSHA   string // sha256:<64-hex> from base commit (frozen)
	BuilderSecretName   string // separate candidate push credential; must differ from ProductionSecret
	ProductionSecret    string
}

// ImageProvenance binds candidate source commit, frozen build inputs, reproducer proof, and the
// resulting immutable @sha256 digest into the evaluation manifest.
type ImageProvenance struct {
	CandidateID       string `json:"candidateID"`
	SourceCommit      string `json:"sourceCommit"`
	BundleContentSHA  string `json:"bundleContentSHA"`
	ReproducerEvalID  string `json:"reproducerEvalID"`
	BaseImageDigest   string `json:"baseImageDigest"`
	BaseDockerfileSHA string `json:"baseDockerfileSHA"`
	DependencyLockSHA string `json:"dependencyLockSHA"`
	ImageDigest       string `json:"imageDigest"`
	BuildNetwork      []string `json:"buildNetwork"` // strictly [baseRegistry, candidateRegistry]
}

// ValidateBuildPolicy checks registry/credential isolation and frozen @sha256 base inputs.
func (p ImageBuildPolicy) Validate() error {
	if strings.TrimSpace(p.CandidateRegistry) == "" || strings.TrimSpace(p.ProductionRegistry) == "" {
		return fmt.Errorf("%w: production and candidate registries are required", ErrImageRegistryViolation)
	}
	if strings.EqualFold(strings.TrimSpace(p.CandidateRegistry), strings.TrimSpace(p.ProductionRegistry)) {
		return fmt.Errorf("%w: candidate registry cannot equal production registry", ErrImageRegistryViolation)
	}
	if strings.TrimSpace(p.BuilderSecretName) == "" || p.BuilderSecretName == p.ProductionSecret {
		return fmt.Errorf("%w: candidate builder credential must be separate from production release credential", ErrImageRegistryViolation)
	}
	if !imageDigestRE.MatchString(p.PinnedBaseImage) {
		return fmt.Errorf("%w: base image %q", ErrImageNotDigestPinned, p.PinnedBaseImage)
	}
	if !contentSHARE.MatchString(p.BaseDockerfileSHA) || !contentSHARE.MatchString(p.DependencyLockSHA) {
		return fmt.Errorf("%w: frozen Dockerfile and lockfile SHAs required", ErrImageInputsDrift)
	}
	return nil
}

// VerifyProvenance proves that prov was built strictly from policy's frozen base inputs, uses the
// isolated candidate registry, and pins an immutable @sha256 digest bound to sourceCommit and bundle.
func (p ImageBuildPolicy) VerifyProvenance(prov ImageProvenance, b Bundle) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if !IsExactCommitSHA(prov.SourceCommit) || prov.SourceCommit != b.CommitSHA {
		return fmt.Errorf("%w: sourceCommit mismatch", ErrImageDigestMismatch)
	}
	if prov.BundleContentSHA != b.CanonicalContentSHA() {
		return fmt.Errorf("%w: bundleContentSHA mismatch", ErrArtifactHashMismatch)
	}
	if strings.TrimSpace(prov.ReproducerEvalID) == "" {
		return fmt.Errorf("%w: reproducerEvalID is required", ErrInvalidBundle)
	}
	if prov.BaseImageDigest != p.PinnedBaseImage ||
		prov.BaseDockerfileSHA != p.BaseDockerfileSHA ||
		prov.DependencyLockSHA != p.DependencyLockSHA {
		return ErrImageInputsDrift
	}
	if !imageDigestRE.MatchString(prov.ImageDigest) {
		return fmt.Errorf("%w: %q", ErrImageNotDigestPinned, prov.ImageDigest)
	}
	if !strings.HasPrefix(prov.ImageDigest, p.CandidateRegistry+"@sha256:") {
		return fmt.Errorf("%w: digest %q outside candidate registry %q", ErrImageRegistryViolation, prov.ImageDigest, p.CandidateRegistry)
	}
	return nil
}

// ManifestBindingHash computes the immutable digest binding build inputs, source commit, and
// output image digest so rebuilding or substituting any tag/digest invalidates promotion.
func (prov ImageProvenance) ManifestBindingHash() string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s|%s|%s|%s",
		prov.CandidateID, prov.SourceCommit, prov.BundleContentSHA, prov.ReproducerEvalID,
		prov.BaseImageDigest, prov.BaseDockerfileSHA, prov.DependencyLockSHA, prov.ImageDigest)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// VerifyPinnedRunImage enforces that a run accepts a learning candidate image ONLY in @sha256:
// form, ONLY when allowHarnessCode is true (Q2), and ONLY when the digest matches the exact
// digest named by the variant pointer (prefix allow-listing alone is never sufficient).
func VerifyPinnedRunImage(requestedImage, variantPointerDigest string, allowHarnessCode bool) error {
	if !allowHarnessCode {
		return ErrHarnessCodeNotEnabled
	}
	if !imageDigestRE.MatchString(requestedImage) {
		return fmt.Errorf("%w: requested %q", ErrImageNotDigestPinned, requestedImage)
	}
	if !imageDigestRE.MatchString(variantPointerDigest) {
		return fmt.Errorf("%w: pointer %q", ErrImageNotDigestPinned, variantPointerDigest)
	}
	if requestedImage != variantPointerDigest {
		return fmt.Errorf("%w: requested=%s pointer=%s", ErrImageDigestMismatch, requestedImage, variantPointerDigest)
	}
	return nil
}

// RollbackImageDigest returns the exact previous @sha256 digest (refusing mutable tags like :latest).
func RollbackImageDigest(previousDigest string) (string, error) {
	if !imageDigestRE.MatchString(previousDigest) {
		return "", fmt.Errorf("%w: rollback target %q must be @sha256 pinned", ErrImageNotDigestPinned, previousDigest)
	}
	return previousDigest, nil
}
