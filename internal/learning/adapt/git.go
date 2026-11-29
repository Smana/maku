// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Smana/maku/internal/store"
)

// CandidateRefPrefix confines every candidate branch created by the adaptation generator.
const CandidateRefPrefix = "learning/candidates/"

// CandidateCommit reports the immutable commit and diff generated on an isolated candidate branch.
type CandidateCommit struct {
	Branch     string
	BaseCommit string
	CommitSHA  string
	ContentSHA string
	Unified    string
}

// MetadataWriter is the generator's consumer-side database capability (learning_reflect only).
type MetadataWriter interface {
	InsertAdaptation(ctx context.Context, repository string, a store.LearningAdaptation) (store.LearningAdaptation, error)
}

// MetadataReader is the promoter/evaluator's read-only adaptation metadata capability.
type MetadataReader interface {
	GetAdaptation(ctx context.Context, repository, id string) (store.LearningAdaptation, error)
	GetAdaptationByContentSHA(ctx context.Context, repository, contentSHA string) (store.LearningAdaptation, error)
}

// PromoterReader exposes immutable read-by-SHA verification only; it has no method to create
// commits or mutate candidate branches (PR 7 Task 1).
type PromoterReader interface {
	ReadByCommit(ctx context.Context, commitSHA, relPath string) (string, error)
	VerifyAdaptation(ctx context.Context, repository, contentSHA string, allowList []string) (Bundle, store.LearningAdaptation, error)
}

// GitRegistry provides isolated candidate branch writes and immutable commit-SHA reads against a
// Git repository without ever mutating production branches (main/master/release).
type GitRegistry struct {
	RepoDir string
}

// WriteCandidateBranch creates or advances ONLY learning/candidates/<bundle.ID> from exact
// bundle.BaseCommit. If expectedHead is non-empty and differs from bundle.BaseCommit, it fails
// closed with ErrStaleBaseCommit. Production refs are never touched.
func (g *GitRegistry) WriteCandidateBranch(ctx context.Context, b Bundle, allowList []string, expectedHead string) (CandidateCommit, error) {
	if err := b.Validate(allowList); err != nil {
		return CandidateCommit{}, err
	}
	if expectedHead != "" && b.BaseCommit != expectedHead {
		return CandidateCommit{}, fmt.Errorf("%w: bundle base=%s expected=%s", ErrStaleBaseCommit, b.BaseCommit, expectedHead)
	}
	if err := g.verifyCommitExists(ctx, b.BaseCommit); err != nil {
		return CandidateCommit{}, err
	}
	branch := CandidateRefPrefix + b.ID
	if !strings.HasPrefix(branch, CandidateRefPrefix) || strings.Contains(branch, "..") {
		return CandidateCommit{}, fmt.Errorf("%w: %q", ErrProductionRefRefused, branch)
	}

	wtDir, err := os.MkdirTemp("", "maku-adapt-wt-*")
	if err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: mktemp worktree: %w", err)
	}
	defer func() {
		_, _ = g.runGit(context.WithoutCancel(ctx), g.RepoDir, "worktree", "remove", "--force", wtDir)
		_ = os.RemoveAll(wtDir)
	}()

	if _, err := g.runGit(ctx, g.RepoDir, "worktree", "add", "--detach", wtDir, b.BaseCommit); err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: worktree add: %w", err)
	}
	for _, f := range b.Files {
		dst := filepath.Join(wtDir, filepath.FromSlash(f.Path))
		if f.Delete {
			if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
				return CandidateCommit{}, fmt.Errorf("adapt git: delete %s: %w", f.Path, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return CandidateCommit{}, fmt.Errorf("adapt git: mkdir %s: %w", f.Path, err)
		}
		if err := os.WriteFile(dst, []byte(f.Content), 0o600); err != nil {
			return CandidateCommit{}, fmt.Errorf("adapt git: write %s: %w", f.Path, err)
		}
	}
	// Write immutable bundle manifest beside candidate commit for atomic verification.
	b.ContentSHA = b.CanonicalContentSHA()
	manifestBytes, err := json.Marshal(b)
	if err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: marshal manifest: %w", err)
	}
	manifestPath := filepath.Join(wtDir, ".maku-adaptation-bundle.json")
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: write manifest: %w", err)
	}

	if _, err := g.runGit(ctx, wtDir, "add", "-A"); err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: add: %w", err)
	}
	if _, err := g.runGit(ctx, wtDir,
		"-c", "user.name=maku-learning",
		"-c", "user.email=learning@maku.local",
		"-c", "commit.gpgsign=false",
		"commit", "--allow-empty", "-m", fmt.Sprintf("learning(%s): candidate %s", b.Kind, b.ID),
	); err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: commit: %w", err)
	}
	commitSHA, err := g.runGit(ctx, wtDir, "rev-parse", "HEAD")
	if err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: rev-parse: %w", err)
	}
	commitSHA = strings.TrimSpace(commitSHA)
	if _, err := g.runGit(ctx, g.RepoDir, "update-ref", "refs/heads/"+branch, commitSHA); err != nil {
		return CandidateCommit{}, fmt.Errorf("adapt git: update candidate ref: %w", err)
	}
	diff, err := g.DiffCommits(ctx, b.BaseCommit, commitSHA)
	if err != nil {
		return CandidateCommit{}, err
	}
	return CandidateCommit{
		Branch:     branch,
		BaseCommit: b.BaseCommit,
		CommitSHA:  commitSHA,
		ContentSHA: b.ContentSHA,
		Unified:    diff,
	}, nil
}

// ReadByCommit reads relPath strictly by exact commit SHA (refusing branch or symbolic refs).
func (g *GitRegistry) ReadByCommit(ctx context.Context, commitSHA, relPath string) (string, error) {
	if !IsExactCommitSHA(commitSHA) {
		return "", fmt.Errorf("%w: %q", ErrMutableRefRefused, commitSHA)
	}
	if relPath == "" || strings.HasPrefix(relPath, "/") || strings.Contains(relPath, "..") {
		return "", fmt.Errorf("%w: invalid path %q", ErrInvalidBundle, relPath)
	}
	out, err := g.runGit(ctx, g.RepoDir, "show", fmt.Sprintf("%s:%s", commitSHA, relPath))
	if err != nil {
		return "", fmt.Errorf("%w: %s@%s: %w", ErrArtifactMissing, relPath, commitSHA, err)
	}
	return out, nil
}

// ReadBundleByCommit loads and validates the embedded immutable bundle manifest from an exact commit SHA.
func (g *GitRegistry) ReadBundleByCommit(ctx context.Context, commitSHA string, allowList []string) (Bundle, error) {
	raw, err := g.ReadByCommit(ctx, commitSHA, ".maku-adaptation-bundle.json")
	if err != nil {
		return Bundle{}, err
	}
	b, err := ParseBundle([]byte(raw))
	if err != nil {
		return Bundle{}, err
	}
	b.CommitSHA = commitSHA
	if err := b.Validate(allowList); err != nil {
		return Bundle{}, err
	}
	// Verify every file stored in Git matches the bundle's signed content.
	for _, f := range b.Files {
		if f.Delete {
			continue
		}
		actual, err := g.ReadByCommit(ctx, commitSHA, f.Path)
		if err != nil {
			return Bundle{}, err
		}
		if actual != f.Content {
			return Bundle{}, fmt.Errorf("%w: git file %s differs from bundle manifest", ErrArtifactHashMismatch, f.Path)
		}
	}
	return b, nil
}

// DiffCommits returns the canonical unified diff between two exact commit SHAs.
func (g *GitRegistry) DiffCommits(ctx context.Context, baseSHA, headSHA string) (string, error) {
	if !IsExactCommitSHA(baseSHA) || !IsExactCommitSHA(headSHA) {
		return "", fmt.Errorf("%w: diff requires exact SHAs", ErrMutableRefRefused)
	}
	out, err := g.runGit(ctx, g.RepoDir, "diff", "--no-color", "--no-ext-diff", baseSHA, headSHA, "--", ":(exclude).maku-adaptation-bundle.json")
	if err != nil {
		return "", fmt.Errorf("adapt git: diff: %w", err)
	}
	return out, nil
}

func (g *GitRegistry) verifyCommitExists(ctx context.Context, sha string) error {
	if !IsExactCommitSHA(sha) {
		return fmt.Errorf("%w: %q", ErrMutableRefRefused, sha)
	}
	out, err := g.runGit(ctx, g.RepoDir, "cat-file", "-t", sha)
	if err != nil || strings.TrimSpace(out) != "commit" {
		return fmt.Errorf("%w: commit %s not found", ErrArtifactMissing, sha)
	}
	return nil
}

func (g *GitRegistry) runGit(ctx context.Context, dir string, args ...string) (string, error) {
	// #nosec G204 -- fixed git binary with validated repository-relative arguments; no shell execution.
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// ArtifactStore pairs Git (authoritative artifact bytes) with PostgreSQL (bounded metadata index).
// Callers receive either GeneratorArtifactStore (write) or PromoterArtifactStore (read-only).
type ArtifactStore struct {
	Git    *GitRegistry
	Writer MetadataWriter
	Reader MetadataReader
}

// RecordCandidate writes the bundle to an isolated candidate Git branch and indexes its metadata in PostgreSQL.
func (a *ArtifactStore) RecordCandidate(ctx context.Context, b Bundle, allowList []string, expectedHead string) (CandidateCommit, store.LearningAdaptation, error) {
	if a.Git == nil || a.Writer == nil {
		return CandidateCommit{}, store.LearningAdaptation{}, errors.New("adapt store: git and writer are required")
	}
	cc, err := a.Git.WriteCandidateBranch(ctx, b, allowList, expectedHead)
	if err != nil {
		return CandidateCommit{}, store.LearningAdaptation{}, err
	}
	meta, _ := json.Marshal(map[string]any{
		"branch":          cc.Branch,
		"scopeKey":        b.ScopeKey,
		"sourceLessonIDs": b.SourceLessonIDs,
		"fileCount":       len(b.Files),
	})
	row, err := a.Writer.InsertAdaptation(ctx, b.Repository, store.LearningAdaptation{
		ID:                   b.ID,
		Repository:           b.Repository,
		Kind:                 b.Kind,
		DataClass:            b.DataClass,
		BaseCommit:           b.BaseCommit,
		CommitSHA:            cc.CommitSHA,
		ContentSHA:           cc.ContentSHA,
		ImageDigest:          b.ImageDigest,
		ExperimentPolicyHash: b.ExperimentPolicyHash,
		ValidityEpoch:        b.ValidityEpoch,
		Status:               "draft",
		Metadata:             meta,
	})
	if err != nil {
		return CandidateCommit{}, store.LearningAdaptation{}, err
	}
	return cc, row, nil
}

// ReadByCommit delegates immutable read-by-SHA access for the promoter capability.
func (a *ArtifactStore) ReadByCommit(ctx context.Context, commitSHA, relPath string) (string, error) {
	return a.Git.ReadByCommit(ctx, commitSHA, relPath)
}

// VerifyAdaptation loads adaptation metadata from PostgreSQL and proves Git bytes at CommitSHA
// match ContentSHA, BaseCommit, Repository, Kind, and the experiment policy allow-list.
func (a *ArtifactStore) VerifyAdaptation(ctx context.Context, repository, contentSHA string, allowList []string) (Bundle, store.LearningAdaptation, error) {
	if a.Git == nil || a.Reader == nil {
		return Bundle{}, store.LearningAdaptation{}, errors.New("adapt store: git and reader are required")
	}
	row, err := a.Reader.GetAdaptationByContentSHA(ctx, repository, contentSHA)
	if err != nil {
		return Bundle{}, store.LearningAdaptation{}, err
	}
	b, err := a.Git.ReadBundleByCommit(ctx, row.CommitSHA, allowList)
	if err != nil {
		return Bundle{}, store.LearningAdaptation{}, err
	}
	if b.ContentSHA != row.ContentSHA || b.ContentSHA != contentSHA {
		return Bundle{}, store.LearningAdaptation{}, fmt.Errorf("%w: db=%s git=%s want=%s", ErrArtifactHashMismatch, row.ContentSHA, b.ContentSHA, contentSHA)
	}
	if b.BaseCommit != row.BaseCommit || b.Repository != row.Repository || b.Kind != row.Kind {
		return Bundle{}, store.LearningAdaptation{}, fmt.Errorf("%w: metadata drift between db and git", ErrArtifactHashMismatch)
	}
	return b, row, nil
}

// PromoterView narrows ArtifactStore to the read-only PromoterReader interface.
func (a *ArtifactStore) PromoterView() PromoterReader { return a }
