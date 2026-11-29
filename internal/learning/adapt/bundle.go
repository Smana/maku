// SPDX-License-Identifier: Apache-2.0

// Package adapt manages immutable, content-addressed adaptation bundles (prompt, skill, workflow,
// check, and harness-code variants), isolated adaptation sandboxes, candidate generators, and
// exact-hash loaders. No code in this package executes candidate tests or builds inside the worker
// process (spec amendment A1).
package adapt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/config"
)

// Adaptation kinds supported by immutable bundles.
const (
	KindPrompt      = "prompt"
	KindSkill       = "skill"
	KindWorkflow    = "workflow"
	KindCheck       = "check"
	KindHarnessCode = "harness-code"
)

// Size bounds enforced on every adaptation bundle (PR 7 Task 1).
const (
	MaxBundleFiles     = 16
	MaxFileContentSize = 64 << 10  // 64 KiB per file
	MaxBundleBytes     = 256 << 10 // 256 KiB total across files
	MaxDiffSummarySize = 4 << 10
)

// Closed validation and registry errors.
var (
	ErrInvalidBundle        = errors.New("adapt: invalid adaptation bundle")
	ErrMutableRefRefused    = errors.New("adapt: mutable ref refused; exact commit SHA required")
	ErrPathOutsideAllowList = errors.New("adapt: path outside experiment policy allow-list")
	ErrFrozenPathRefused    = errors.New("adapt: path touches frozen or steering control plane")
	ErrStaleBaseCommit      = errors.New("adapt: base commit does not match expected head")
	ErrProductionRefRefused = errors.New("adapt: candidate writer may only write learning/candidates/* refs")
	ErrArtifactHashMismatch = errors.New("adapt: artifact content SHA mismatch between database and git")
	ErrArtifactMissing      = errors.New("adapt: artifact missing from git registry")
)

var (
	gitSHARE        = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	contentSHARE    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	imageDigestRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*@sha256:[0-9a-f]{64}$`)
	candidateIDRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	repoNameRE      = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	validKinds      = []string{KindPrompt, KindSkill, KindWorkflow, KindCheck, KindHarnessCode}
	validDataClass  = []string{"public", "internal"}
	steeringPrefix  = ".github/agent-factory/steering/"
	factoryFenceRef = ".github/agent-factory.yaml"
)

// ReproducerRef names the focused reproducer bound to a check or harness-code adaptation.
type ReproducerRef struct {
	Path     string `json:"path"`
	TestName string `json:"testName"`
	Command  string `json:"command,omitempty"`
}

// FileChange represents one bounded UTF-8 text file change in an immutable adaptation bundle.
type FileChange struct {
	Path            string   `json:"path"`
	Content         string   `json:"content"`
	Delete          bool     `json:"delete,omitempty"`
	SourceLessonIDs []string `json:"sourceLessonIDs,omitempty"`
}

// Bundle is the strictly decoded, content-addressed adaptation manifest.
type Bundle struct {
	ID                    string         `json:"id"`
	Repository            string         `json:"repository"`
	Kind                  string         `json:"kind"`
	DataClass             string         `json:"dataClass"`
	ScopeKey              string         `json:"scopeKey,omitempty"`
	BaseCommit            string         `json:"baseCommit"`
	CommitSHA             string         `json:"commitSHA,omitempty"`
	ContentSHA            string         `json:"contentSHA,omitempty"`
	ImageDigest           string         `json:"imageDigest,omitempty"`
	ExperimentPolicyHash  string         `json:"experimentPolicyHash"`
	ValidityEpoch         string         `json:"validityEpoch"`
	EvaluationManifestSHA string         `json:"evaluationManifestSHA,omitempty"`
	Reproducer            *ReproducerRef `json:"reproducer,omitempty"`
	SourceLessonIDs       []string       `json:"sourceLessonIDs"`
	Summary               string         `json:"summary,omitempty"`
	Files                 []FileChange   `json:"files"`
}

// ParseBundle decodes raw JSON strictly, rejecting unknown fields or trailing tokens.
func ParseBundle(raw []byte) (Bundle, error) {
	if len(raw) == 0 {
		return Bundle{}, fmt.Errorf("%w: empty payload", ErrInvalidBundle)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var b Bundle
	if err := dec.Decode(&b); err != nil {
		return Bundle{}, fmt.Errorf("%w: %w", ErrInvalidBundle, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Bundle{}, fmt.Errorf("%w: trailing JSON content", ErrInvalidBundle)
	}
	return b, nil
}

// IsExactCommitSHA reports whether ref is a 40-hex (SHA-1) or 64-hex (SHA-256) Git commit hash.
func IsExactCommitSHA(ref string) bool {
	return gitSHARE.MatchString(ref)
}

// CanonicalContentSHA computes the deterministic sha256:<hex> digest over the bundle's identity,
// base commit, kind, reproducer, and sorted file changes.
func (b Bundle) CanonicalContentSHA() string {
	files := slices.Clone(b.Files)
	slices.SortFunc(files, func(a, c FileChange) int {
		return strings.Compare(a.Path, c.Path)
	})
	lessons := slices.Clone(b.SourceLessonIDs)
	slices.Sort(lessons)
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "v1\nrepo=%s\nkind=%s\ndataClass=%s\nbase=%s\npolicy=%s\nepoch=%s\n",
		b.Repository, b.Kind, b.DataClass, b.BaseCommit, b.ExperimentPolicyHash, b.ValidityEpoch)
	if b.Reproducer != nil {
		_, _ = fmt.Fprintf(h, "repro=%s|%s|%s\n", b.Reproducer.Path, b.Reproducer.TestName, b.Reproducer.Command)
	}
	_, _ = fmt.Fprintf(h, "lessons=%s\n", strings.Join(lessons, ","))
	for _, f := range files {
		_, _ = fmt.Fprintf(h, "file=%s\ndelete=%t\nlen=%d\n%s\n", f.Path, f.Delete, len(f.Content), f.Content)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Validate enforces schema bounds, exact commit SHA pinning, experiment-policy path allow-list
// (primary fail-closed boundary, A14), and frozen/steering path refusal (secondary check).
func (b Bundle) Validate(allowList []string) error {
	if !candidateIDRE.MatchString(b.ID) {
		return fmt.Errorf("%w: invalid id %q", ErrInvalidBundle, b.ID)
	}
	if !repoNameRE.MatchString(b.Repository) {
		return fmt.Errorf("%w: invalid repository %q", ErrInvalidBundle, b.Repository)
	}
	if !slices.Contains(validKinds, b.Kind) {
		return fmt.Errorf("%w: unsupported kind %q", ErrInvalidBundle, b.Kind)
	}
	if !slices.Contains(validDataClass, b.DataClass) {
		return fmt.Errorf("%w: unsupported dataClass %q", ErrInvalidBundle, b.DataClass)
	}
	if !IsExactCommitSHA(b.BaseCommit) {
		return fmt.Errorf("%w: baseCommit %q", ErrMutableRefRefused, b.BaseCommit)
	}
	if b.CommitSHA != "" && !IsExactCommitSHA(b.CommitSHA) {
		return fmt.Errorf("%w: commitSHA %q", ErrMutableRefRefused, b.CommitSHA)
	}
	if b.ContentSHA != "" {
		if !contentSHARE.MatchString(b.ContentSHA) {
			return fmt.Errorf("%w: malformed contentSHA %q", ErrInvalidBundle, b.ContentSHA)
		}
		if want := b.CanonicalContentSHA(); b.ContentSHA != want {
			return fmt.Errorf("%w: contentSHA=%s canonical=%s", ErrArtifactHashMismatch, b.ContentSHA, want)
		}
	}
	if b.ImageDigest != "" && !imageDigestRE.MatchString(b.ImageDigest) {
		return fmt.Errorf("%w: imageDigest must be pinned by @sha256", ErrInvalidBundle)
	}
	if strings.TrimSpace(b.ExperimentPolicyHash) == "" {
		return fmt.Errorf("%w: experimentPolicyHash is required", ErrInvalidBundle)
	}
	if strings.TrimSpace(b.ValidityEpoch) == "" {
		return fmt.Errorf("%w: validityEpoch is required", ErrInvalidBundle)
	}
	if len(b.SourceLessonIDs) == 0 {
		return fmt.Errorf("%w: at least one sourceLessonID is required for provenance", ErrInvalidBundle)
	}
	if len(b.Summary) > MaxDiffSummarySize {
		return fmt.Errorf("%w: summary exceeds %d bytes", ErrInvalidBundle, MaxDiffSummarySize)
	}
	if b.Kind == KindHarnessCode && (b.Reproducer == nil || strings.TrimSpace(b.Reproducer.Path) == "" || strings.TrimSpace(b.Reproducer.TestName) == "") {
		return fmt.Errorf("%w: harness-code bundle requires a focused reproducer", ErrInvalidBundle)
	}
	if len(b.Files) == 0 || len(b.Files) > MaxBundleFiles {
		return fmt.Errorf("%w: file count %d out of [1,%d]", ErrInvalidBundle, len(b.Files), MaxBundleFiles)
	}
	if len(allowList) == 0 {
		return fmt.Errorf("%w: experiment policy allow-list is empty (fail closed)", ErrPathOutsideAllowList)
	}

	seen := make(map[string]struct{}, len(b.Files))
	totalBytes := 0
	for _, f := range b.Files {
		if err := validateFilePath(f.Path, allowList); err != nil {
			return err
		}
		if _, dup := seen[f.Path]; dup {
			return fmt.Errorf("%w: duplicate path %q", ErrInvalidBundle, f.Path)
		}
		seen[f.Path] = struct{}{}
		if !f.Delete {
			if len(f.Content) > MaxFileContentSize {
				return fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalidBundle, f.Path, MaxFileContentSize)
			}
			if bytes.IndexByte([]byte(f.Content), 0) >= 0 || !utf8.ValidString(f.Content) {
				return fmt.Errorf("%w: %s contains binary or non-UTF-8 content", ErrInvalidBundle, f.Path)
			}
			totalBytes += len(f.Content)
		}
	}
	if totalBytes > MaxBundleBytes {
		return fmt.Errorf("%w: total file bytes %d exceeds %d", ErrInvalidBundle, totalBytes, MaxBundleBytes)
	}
	return nil
}

// validateFilePath checks path hygiene, secondary frozen/steering refusal, and primary allow-list match.
func validateFilePath(p string, allowList []string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.ContainsRune(p, 0) {
		return fmt.Errorf("%w: invalid relative path %q", ErrInvalidBundle, p)
	}
	clean := path.Clean(p)
	if clean != p || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%w: non-canonical or traversing path %q", ErrInvalidBundle, p)
	}
	// Secondary defense: steering notes and repository fence are always off-limits (PR 7 Task 3).
	if strings.HasPrefix(clean, steeringPrefix) || clean == factoryFenceRef {
		return fmt.Errorf("%w: %q is human-owned steering/fence state", ErrFrozenPathRefused, clean)
	}
	if rule, forbidden := config.LearningPathForbidden(clean); forbidden {
		return fmt.Errorf("%w: %q matches frozen path %q", ErrFrozenPathRefused, clean, rule)
	}
	// Primary fail-closed boundary (A14): path must match an explicit experiment policy allow-list entry.
	for _, pat := range allowList {
		if matchAllowPattern(pat, clean) {
			return nil
		}
	}
	return fmt.Errorf("%w: %q", ErrPathOutsideAllowList, clean)
}

// matchAllowPattern matches glob patterns including "**" prefix/suffix patterns used by policies.
func matchAllowPattern(pattern, target string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "**")
		return strings.HasPrefix(target, prefix)
	}
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(target, pattern)
	}
	ok, err := path.Match(pattern, target)
	return err == nil && ok
}
