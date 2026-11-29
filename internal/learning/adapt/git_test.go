// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func initTestGitRepo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# maku\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("-c", "user.name=test", "-c", "user.email=test@maku.local", "-c", "commit.gpgsign=false", "commit", "-m", "init")
	head := run("rev-parse", "HEAD")
	return dir, head
}

func TestGitRegistryAndArtifactStoreIsolation(t *testing.T) {
	dir, mainHead := initTestGitRepo(t)
	reg := &GitRegistry{RepoDir: dir}
	fakeStore := learningtest.NewFakeStore(store.RoleLearningReflect)
	artStore := &ArtifactStore{
		Git:    reg,
		Writer: fakeStore.As(store.RoleLearningReflect),
		Reader: fakeStore.As(store.RoleLearningPromote),
	}

	b := Bundle{
		ID:                   "cand-charts-01",
		Repository:           "Smana/maku",
		Kind:                 KindPrompt,
		DataClass:            "public",
		ScopeKey:             "Smana/maku|charts|implementer",
		BaseCommit:           mainHead,
		ExperimentPolicyHash: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		ValidityEpoch:        "ep-1",
		SourceLessonIDs:      []string{"les_chart_1"},
		Files: []FileChange{
			{Path: ".maku/learning/prompts/charts.md", Content: "# Verification\nRun task chart:check.\n"},
		},
	}

	// Stale base fails closed.
	if _, _, err := artStore.RecordCandidate(t.Context(), b, testAllowList, strings.Repeat("a", 40)); !errors.Is(err, ErrStaleBaseCommit) {
		t.Fatalf("stale base: got %v, want ErrStaleBaseCommit", err)
	}

	cc, row, err := artStore.RecordCandidate(t.Context(), b, testAllowList, mainHead)
	if err != nil {
		t.Fatalf("RecordCandidate: %v", err)
	}
	if cc.Branch != "learning/candidates/cand-charts-01" || !IsExactCommitSHA(cc.CommitSHA) {
		t.Fatalf("unexpected candidate commit: %+v", cc)
	}
	if !strings.Contains(cc.Unified, "Run task chart:check.") {
		t.Fatalf("unified diff missing added line:\n%s", cc.Unified)
	}

	// Production main branch must remain completely untouched.
	cmd := exec.CommandContext(t.Context(), "git", "rev-parse", "refs/heads/main")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != mainHead {
		t.Fatalf("main moved: got %q err=%v, want %q", strings.TrimSpace(string(out)), err, mainHead)
	}

	// Promoter read-only view verifies Git bytes against PostgreSQL metadata by exact SHA.
	prom := artStore.PromoterView()
	gotBundle, gotRow, err := prom.VerifyAdaptation(t.Context(), "Smana/maku", cc.ContentSHA, testAllowList)
	if err != nil {
		t.Fatalf("VerifyAdaptation: %v", err)
	}
	if gotRow.ID != row.ID || gotBundle.CommitSHA != cc.CommitSHA {
		t.Fatalf("verified bundle mismatch: bundle=%+v row=%+v", gotBundle, gotRow)
	}

	// Reading by mutable branch name fails closed.
	if _, err := prom.ReadByCommit(t.Context(), cc.Branch, ".maku/learning/prompts/charts.md"); !errors.Is(err, ErrMutableRefRefused) {
		t.Fatalf("ReadByCommit with branch name: got %v, want ErrMutableRefRefused", err)
	}

	// Database / Git hash mismatch fails closed.
	_, err = fakeStore.As(store.RoleLearningReflect).InsertAdaptation(t.Context(), "Smana/maku", store.LearningAdaptation{
		ID:                   "cand-mismatch",
		Repository:           "Smana/maku",
		Kind:                 KindPrompt,
		DataClass:            "public",
		BaseCommit:           mainHead,
		CommitSHA:            cc.CommitSHA,
		ContentSHA:           "sha256:0000000000000000000000000000000000000000000000000000000000000000",
		ExperimentPolicyHash: b.ExperimentPolicyHash,
		ValidityEpoch:        b.ValidityEpoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prom.VerifyAdaptation(t.Context(), "Smana/maku", "sha256:0000000000000000000000000000000000000000000000000000000000000000", testAllowList); !errors.Is(err, ErrArtifactHashMismatch) {
		t.Fatalf("hash mismatch: got %v, want ErrArtifactHashMismatch", err)
	}

	// Missing Git artifact fails closed.
	_, err = fakeStore.As(store.RoleLearningReflect).InsertAdaptation(t.Context(), "Smana/maku", store.LearningAdaptation{
		ID:                   "cand-missing",
		Repository:           "Smana/maku",
		Kind:                 KindPrompt,
		DataClass:            "public",
		BaseCommit:           mainHead,
		CommitSHA:            strings.Repeat("f", 40),
		ContentSHA:           "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		ExperimentPolicyHash: b.ExperimentPolicyHash,
		ValidityEpoch:        b.ValidityEpoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prom.VerifyAdaptation(t.Context(), "Smana/maku", "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", testAllowList); !errors.Is(err, ErrArtifactMissing) {
		t.Fatalf("missing git commit: got %v, want ErrArtifactMissing", err)
	}
}
