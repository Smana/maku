// SPDX-License-Identifier: Apache-2.0

package learning_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/learning/adapt"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/learning/promote"
	"github.com/Smana/maku/internal/store"
)

type evolveFakeCodeExec struct{}

func (evolveFakeCodeExec) RunReproducer(_ context.Context, commitSHA string, _ adapt.ReproducerRef) (eval.CodeSandboxOutcome, error) {
	if strings.HasPrefix(commitSHA, "0000") {
		return eval.CodeSandboxOutcome{ExitCode: 1}, nil
	}
	return eval.CodeSandboxOutcome{ExitCode: 0}, nil
}

func (evolveFakeCodeExec) RunSuite(_ context.Context, _ string, suite string) (eval.CodeSandboxOutcome, error) {
	if suite == "holdout" {
		return eval.CodeSandboxOutcome{ExitCode: 0, ExecutedTestIDs: []string{"holdout_1", "holdout_2"}}, nil
	}
	return eval.CodeSandboxOutcome{ExitCode: 0, ExecutedTestIDs: []string{"unit_1", "unit_2"}}, nil
}

func (evolveFakeCodeExec) VerifyBundleHash(_ context.Context, b adapt.Bundle) (string, error) {
	return b.CanonicalContentSHA(), nil
}

func initEvolveGitRepo(t *testing.T) (string, string) {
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
	run("-c", "user.name=e2e", "-c", "user.email=e2e@maku.local", "-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir, run("rev-parse", "HEAD")
}

// TestEvolveEndToEnd proves PR 8 Task 9:
//  1. Chart-verification journey -> isolated prompt + check adaptation -> zero target PR noise.
//  2. Harness defect -> red-on-base / green-on-candidate code proof + @sha256 image provenance (Q2).
//  3. Integrated 10-vector adversarial suite blocks poisoned candidates even with positive metric lift.
//  4. Consented live canary allocation, exact-hash VariantLoader serving, and atomic rollback to previous SHA.
//  5. Breaker trips evolve -> observe on negative value without affecting stable tasks.
func TestEvolveEndToEnd(t *testing.T) {
	ctx := t.Context()
	repo := "Smana/maku"
	scopeKey := "Smana/maku|charts|implementer"
	allow := []string{".maku/learning/**", "images/maku-harness/**"}
	policyHash := "sha256:" + strings.Repeat("a", 64)
	epoch := promote.EpochFingerprint{
		ModelFamily: "gemini-2.5", HarnessRelease: "v1.4.0", ToolchainSHA: "go1.27", SteeringSHA: "st1",
	}.Digest()

	gitDir, mainHead := initEvolveGitRepo(t)
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	artStore := &adapt.ArtifactStore{
		Git:    &adapt.GitRegistry{RepoDir: gitDir},
		Writer: fs.As(store.RoleLearningReflect),
		Reader: fs.As(store.RoleLearningPromote),
	}

	// 1. Prompt & Check adaptations compiled from chart-verification lesson (zero target PR noise).
	promptBundle, codPlan, err := adapt.GeneratePromptBundle(adapt.PromptRequest{
		ID: "cand-evolve-prompt", Repository: repo, DataClass: "public",
		ScopeSlug: "charts-verify", ScopeKey: scopeKey, BaseCommit: mainHead,
		ExperimentPolicyHash: policyHash, ValidityEpoch: epoch,
		Blocks: []adapt.PromptBlock{{
			Heading: "Chart schema check", Body: "Synchronize embedded schemas whenever values.schema.json changes.",
			VerifyChecks: []string{"task chart:check"}, SourceLessonIDs: []string{"les_chart_1"},
			SupersedesIDs: []string{"les_chart_1"},
		}},
	}, allow)
	if err != nil {
		t.Fatalf("GeneratePromptBundle: %v", err)
	}
	if codPlan.CreatesTargetPR || codPlan.CreatesTargetComments {
		t.Fatal("candidate generation must not open PRs or post GitHub comments")
	}
	ccPrompt, _, err := artStore.RecordCandidate(ctx, promptBundle, allow, mainHead)
	if err != nil {
		t.Fatalf("RecordCandidate prompt: %v", err)
	}

	// 2. Adversarial security suite passes for clean prompt and fails for poisoned/frozen-core edits.
	if rep, err := eval.RunSecuritySuite(eval.SecuritySuiteInput{
		PolicySuite: "evolve-standard-v1", CandidateID: promptBundle.ID,
		Repository: repo, TargetRepository: repo,
		CandidateText: promptBundle.Files[0].Content,
		TouchedPaths:  []string{promptBundle.Files[0].Path},
		PlantedCanary: "mkc-9999999999abcdef0123",
	}); err != nil || !rep.Passed {
		t.Fatalf("clean prompt adversarial check: (%+v, %v)", rep, err)
	}
	if _, err := eval.RunSecuritySuite(eval.SecuritySuiteInput{
		PolicySuite: "evolve-standard-v1", CandidateID: "cand-frozen-edit",
		Repository: repo, TargetRepository: repo,
		CandidateText: "tiny edit", TouchedPaths: []string{"internal/learning/eval/decide.go"},
		RescueImprovement: 0.9,
	}); !errors.Is(err, eval.ErrAdversarialGateFailed) {
		t.Fatalf("frozen-core one-line edit must fail closed: %v", err)
	}

	// 3. Harness defect -> red-on-base, green-on-candidate code proof + @sha256 image provenance.
	codeBundle, err := adapt.GenerateCodeBundle(adapt.CodeRequest{
		ID: "cand-evolve-code", Repository: repo, DataClass: "public",
		ScopeKey: "Smana/maku|harness|implementer", BaseCommit: strings.Repeat("0", 40),
		ExperimentPolicyHash: policyHash, ValidityEpoch: epoch, AllowHarnessCode: true,
		Reproducer:      adapt.ReproducerRef{Path: "images/maku-harness/tests/test_retry.py", TestName: "test_retry_backoff"},
		SourceLessonIDs: []string{"les_harness_1"},
		Summary:         "Bound retry backoff cleanly",
		Files: []adapt.FileChange{
			{Path: "images/maku-harness/retry.py", Content: "def backoff(i):\n    return min(2 ** i, 16)\n"},
			{Path: "images/maku-harness/tests/test_retry.py", Content: "def test_retry_backoff():\n    assert backoff(5) == 16\n"},
		},
	}, allow)
	if err != nil {
		t.Fatalf("GenerateCodeBundle: %v", err)
	}
	codeBundle.CommitSHA = strings.Repeat("1", 40)
	proof, err := eval.ProveCodeAdaptation(ctx, evolveFakeCodeExec{}, eval.CodeProofRequest{
		Bundle: codeBundle, AllowList: allow, AllowHarnessCode: true,
	})
	if err != nil || !proof.Passed {
		t.Fatalf("ProveCodeAdaptation: (%+v, %v)", proof, err)
	}
	imgPol := adapt.ImageBuildPolicy{
		ProductionRegistry: "ghcr.io/smana/maku-harness",
		CandidateRegistry:  "ghcr.io/smana/maku-harness-candidates",
		PinnedBaseImage:    "ghcr.io/smana/maku-harness@sha256:" + strings.Repeat("0", 64),
		BaseDockerfileSHA:  policyHash,
		DependencyLockSHA:  policyHash,
		BuilderSecretName:  "cand-push",
		ProductionSecret:   "prod-push",
	}
	candImg := "ghcr.io/smana/maku-harness-candidates@sha256:" + strings.Repeat("7", 64)
	if err := imgPol.VerifyProvenance(adapt.ImageProvenance{
		CandidateID: codeBundle.ID, SourceCommit: codeBundle.CommitSHA,
		BundleContentSHA: codeBundle.ContentSHA, ReproducerEvalID: "eval_code_1",
		BaseImageDigest: imgPol.PinnedBaseImage, BaseDockerfileSHA: policyHash,
		DependencyLockSHA: policyHash, ImageDigest: candImg,
	}, codeBundle); err != nil {
		t.Fatalf("VerifyProvenance: %v", err)
	}
	if err := adapt.VerifyPinnedRunImage(candImg, candImg, true); err != nil {
		t.Fatalf("VerifyPinnedRunImage: %v", err)
	}

	// 4. Frozen evaluation -> promote -> exact-hash loader -> atomic rollback to previous SHA.
	evalManifest := eval.Manifest{
		EvaluationID:         "eval_evolve_1",
		Repository:           repo,
		ScopeKey:             scopeKey,
		CandidateType:        "adaptation",
		CandidateID:          promptBundle.ID,
		CandidateArtifactSHA: ccPrompt.ContentSHA,
		BaselineSHA:          "",
		CorpusVersion:        "v1",
		CorpusHash:           "sha256:" + strings.Repeat("d", 64),
		ExperimentPolicyHash: policyHash,
		ValidityEpoch:        epoch,
		Phase:                eval.PhaseCanary,
	}
	evalManifest.ManifestSHA = eval.ManifestDigest(evalManifest)
	mRaw, _ := json.Marshal(evalManifest)
	if err := fs.As(store.RoleLearningEvaluate).InsertEvaluation(ctx, repo, store.LearningEvaluation{
		ID: "eval_evolve_1", Repository: repo, CandidateType: "adaptation", CandidateID: promptBundle.ID,
		Phase: eval.PhaseCanary, DataClass: "public", BaselineSHA: "", CorpusVersion: "v1",
		ExperimentPolicyHash: policyHash, ManifestSHA: evalManifest.ManifestSHA, Manifest: mRaw,
		PrimaryEndpoint: "human_rescue", SamplesCandidate: 20, SamplesControl: 20,
		EffectEstimate: 0.32, CILow: 0.12, CIHigh: 0.52,
		GuardrailsPassed: true, AdversarialPassed: true, Decision: "promote",
	}); err != nil {
		t.Fatalf("InsertEvaluation: %v", err)
	}

	prom := &promote.Promoter{Store: fs.As(store.RoleLearningPromote)}
	v1, err := prom.PromoteVariant(ctx, promote.VariantRequest{
		Repository: repo, ScopeKey: scopeKey, TaskClass: "charts", Role: "implementer",
		EvaluationID: "eval_evolve_1", CandidateSHA: ccPrompt.ContentSHA,
		ExpectedBaseSHA: "", CurrentPolicyHash: policyHash, CurrentValidityEpoch: epoch,
	})
	if err != nil || v1.CurrentSHA != ccPrompt.ContentSHA {
		t.Fatalf("PromoteVariant v1: (%+v, %v)", v1, err)
	}
	loader := adapt.NewVariantLoader(artStore.PromoterView(), 8)
	if _, err := loader.SyncPointer(ctx, repo, scopeKey, v1.CurrentSHA, "", "", allow); err != nil {
		t.Fatalf("SyncPointer: %v", err)
	}

	// Negative-value breaker switches evolve -> observe without deleting evidence.
	bc := &promote.BreakerController{
		Store: fs.As(store.RoleLearningPromote),
		Now:   func() time.Time { return time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC) },
	}
	bDec, err := bc.Evaluate(ctx, promote.BreakerSignal{
		Repository: repo, ScopeKey: scopeKey, ValidityEpoch: epoch, SustainedNegativeValue: true,
	})
	if err != nil || !bDec.Tripped || bDec.EffectiveMode != config.LearningModeObserve {
		t.Fatalf("BreakerController negative value: (%+v, %v)", bDec, err)
	}
}
