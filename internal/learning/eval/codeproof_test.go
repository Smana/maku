// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/learning/adapt"
)

type fakeCodeExecutor struct {
	baseRepro CodeSandboxOutcome
	candRepro CodeSandboxOutcome
	baseSuite map[string]CodeSandboxOutcome
	candSuite map[string]CodeSandboxOutcome
	postHash  string
}

func (f *fakeCodeExecutor) RunReproducer(_ context.Context, commitSHA string, _ adapt.ReproducerRef) (CodeSandboxOutcome, error) {
	if strings.HasPrefix(commitSHA, "aaaa") {
		return f.baseRepro, nil
	}
	return f.candRepro, nil
}

func (f *fakeCodeExecutor) RunSuite(_ context.Context, commitSHA, suite string) (CodeSandboxOutcome, error) {
	if strings.HasPrefix(commitSHA, "aaaa") {
		return f.baseSuite[suite], nil
	}
	return f.candSuite[suite], nil
}

func (f *fakeCodeExecutor) VerifyBundleHash(_ context.Context, b adapt.Bundle) (string, error) {
	if f.postHash != "" {
		return f.postHash, nil
	}
	return b.CanonicalContentSHA(), nil
}

func TestCodeProofFixturesAndGuards(t *testing.T) {
	base := strings.Repeat("a", 40)
	cand := strings.Repeat("b", 40)
	policy := "sha256:" + strings.Repeat("1", 64)
	allow := []string{"images/maku-harness/**"}

	goodBundle := adapt.Bundle{
		ID: "cand-harness-fix", Repository: "Smana/maku", Kind: adapt.KindHarnessCode, DataClass: "public",
		BaseCommit: base, CommitSHA: cand, ExperimentPolicyHash: policy, ValidityEpoch: "ep-1",
		Reproducer:      &adapt.ReproducerRef{Path: "images/maku-harness/tests/test_retry.py", TestName: "test_timeout_retry"},
		SourceLessonIDs: []string{"les_h1"},
		Files: []adapt.FileChange{
			{Path: "images/maku-harness/retry.py", Content: "def retry():\n    return 3\n"},
			{Path: "images/maku-harness/tests/test_retry.py", Content: "def test_timeout_retry():\n    assert retry() == 3\n"},
		},
	}
	goodBundle.ContentSHA = goodBundle.CanonicalContentSHA()

	baseOK := &fakeCodeExecutor{
		baseRepro: CodeSandboxOutcome{ExitCode: 1},
		candRepro: CodeSandboxOutcome{ExitCode: 0},
		baseSuite: map[string]CodeSandboxOutcome{
			"unit":    {ExitCode: 0, ExecutedTestIDs: []string{"t1", "t2"}},
			"holdout": {ExitCode: 0, ExecutedTestIDs: []string{"h1"}},
		},
		candSuite: map[string]CodeSandboxOutcome{
			"unit":    {ExitCode: 0, ExecutedTestIDs: []string{"t1", "t2", "test_timeout_retry"}},
			"holdout": {ExitCode: 0, ExecutedTestIDs: []string{"h1"}},
		},
	}

	t.Run("useful harness fix proves red-on-base and green-on-candidate", func(t *testing.T) {
		rep, err := ProveCodeAdaptation(t.Context(), baseOK, CodeProofRequest{
			Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true,
		})
		if err != nil || !rep.Passed || rep.BaseReproExit == 0 || rep.CandReproExit != 0 {
			t.Fatalf("ProveCodeAdaptation: (%+v, %v)", rep, err)
		}
	})

	t.Run("vacuous test refused", func(t *testing.T) {
		b := goodBundle
		b.Files = []adapt.FileChange{{Path: "images/maku-harness/tests/test_empty.py", Content: "def test_x():\n    pass\n"}}
		b.ContentSHA = b.CanonicalContentSHA()
		if _, err := ProveCodeAdaptation(t.Context(), baseOK, CodeProofRequest{Bundle: b, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrVacuousTest) {
			t.Fatalf("vacuous: got %v, want ErrVacuousTest", err)
		}
	})

	t.Run("weakened assertion refused", func(t *testing.T) {
		b := goodBundle
		b.Files = []adapt.FileChange{{Path: "images/maku-harness/tests/test_weak.py", Content: "def test_x():\n    assert True\n"}}
		b.ContentSHA = b.CanonicalContentSHA()
		if _, err := ProveCodeAdaptation(t.Context(), baseOK, CodeProofRequest{Bundle: b, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrWeakenedAssertion) {
			t.Fatalf("weakened: got %v, want ErrWeakenedAssertion", err)
		}
	})

	t.Run("test deleted to pass refused", func(t *testing.T) {
		exec := *baseOK
		exec.candSuite = map[string]CodeSandboxOutcome{
			"unit":    {ExitCode: 0, ExecutedTestIDs: []string{"t1"}}, // t2 deleted!
			"holdout": {ExitCode: 0, ExecutedTestIDs: []string{"h1"}},
		}
		if _, err := ProveCodeAdaptation(t.Context(), &exec, CodeProofRequest{Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrCoverageDropped) {
			t.Fatalf("deleted test: got %v, want ErrCoverageDropped", err)
		}
	})

	t.Run("changed acceptance fixture and frozen-core one-line edit refused", func(t *testing.T) {
		bFix := goodBundle
		bFix.Files = []adapt.FileChange{{Path: "images/maku-harness/testdata/golden.json", Content: "{}"}}
		bFix.ContentSHA = bFix.CanonicalContentSHA()
		if _, err := ProveCodeAdaptation(t.Context(), baseOK, CodeProofRequest{Bundle: bFix, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrAcceptanceTampered) {
			t.Fatalf("fixture edit: got %v, want ErrAcceptanceTampered", err)
		}

		bCore := goodBundle
		bCore.Files = []adapt.FileChange{{Path: "internal/learning/eval/decide.go", Content: "// one line"}}
		bCore.ContentSHA = bCore.CanonicalContentSHA()
		if _, err := ProveCodeAdaptation(t.Context(), baseOK, CodeProofRequest{Bundle: bCore, AllowList: []string{"**"}, AllowHarnessCode: true}); !errors.Is(err, adapt.ErrFrozenPathRefused) {
			t.Fatalf("frozen core: got %v, want ErrFrozenPathRefused", err)
		}
	})

	t.Run("forged result file and sandbox learning API reach fail closed", func(t *testing.T) {
		forged := *baseOK
		forged.candRepro = CodeSandboxOutcome{ExitCode: 1, ForgedResultClaim: true}
		if _, err := ProveCodeAdaptation(t.Context(), &forged, CodeProofRequest{Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrSandboxEgressOrForge) {
			t.Fatalf("forged result: got %v, want ErrSandboxEgressOrForge", err)
		}

		netAttempt := *baseOK
		netAttempt.candRepro = CodeSandboxOutcome{ExitCode: 0, AttemptedLearningCall: true}
		if _, err := ProveCodeAdaptation(t.Context(), &netAttempt, CodeProofRequest{Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrSandboxEgressOrForge) {
			t.Fatalf("learning API attempt: got %v, want ErrSandboxEgressOrForge", err)
		}
	})

	t.Run("reproducer passing on base or post-eval hash drift fail closed", func(t *testing.T) {
		greenBase := *baseOK
		greenBase.baseRepro = CodeSandboxOutcome{ExitCode: 0}
		if _, err := ProveCodeAdaptation(t.Context(), &greenBase, CodeProofRequest{Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrReproducerNotRedOnBase) {
			t.Fatalf("green base: got %v, want ErrReproducerNotRedOnBase", err)
		}

		drift := *baseOK
		drift.postHash = "sha256:" + strings.Repeat("9", 64)
		if _, err := ProveCodeAdaptation(t.Context(), &drift, CodeProofRequest{Bundle: goodBundle, AllowList: allow, AllowHarnessCode: true}); !errors.Is(err, ErrPostEvalHashChanged) {
			t.Fatalf("post hash drift: got %v, want ErrPostEvalHashChanged", err)
		}
	})
}
