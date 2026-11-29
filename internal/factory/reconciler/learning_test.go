// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/runs"
	learningapi "github.com/Smana/maku/internal/learning/api"
	"github.com/Smana/maku/internal/learning/recall"
)

type fakeLearningCompiler struct {
	calls int
	last  learningapi.CompileRecallRequest
	resp  recall.Manifest
	err   error
}

func (f *fakeLearningCompiler) CompileRecall(_ context.Context, req learningapi.CompileRecallRequest) (recall.Manifest, error) {
	f.calls++
	f.last = req
	if f.err != nil {
		return recall.Manifest{}, f.err
	}
	return f.resp, nil
}

func sampleLearningConfig(enabled bool, repoMode string) *config.Config {
	return &config.Config{
		Learning: config.FactoryLearning{
			Enabled: &enabled,
			ExperimentPolicies: map[string]config.ExperimentPolicy{
				"lesson-v1": {
					Kind: config.AdaptationLessonRetrieval,
				},
			},
		},
		Repositories: []config.Repository{
			{
				Name: "Smana/maku",
				Learning: &config.RepositoryLearning{
					Mode: repoMode,
					ExperimentPolicies: map[string]config.PolicyName{
						config.AdaptationLessonRetrieval: "lesson-v1",
					},
				},
			},
		},
	}
}

func sampleLearningTask(withoutRecall bool) *v1alpha1.Task {
	t := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "abc23456"},
		Spec: v1alpha1.TaskSpec{
			Repository:     "Smana/maku",
			DataClass:      "public",
			PredictedClass: "charts",
		},
	}
	if withoutRecall {
		t.Spec.Learning = &v1alpha1.TaskLearning{WithoutRecall: true}
	}
	return t
}

func TestPrepareRunLearningModesAndOutageFallback(t *testing.T) {
	t.Run("disabled factory makes zero learning calls", func(t *testing.T) {
		fc := &fakeLearningCompiler{}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(false, config.LearningModeAssist), sampleLearningTask(false), "implementer", "run23456", "implement", nil)
		if fc.calls != 0 {
			t.Fatalf("expected 0 calls when disabled, got %d", fc.calls)
		}
		if got.VariantSHA != recall.BuiltInBaselineSHA || got.ManifestSHA != "" {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("repo mode off makes zero learning calls", func(t *testing.T) {
		fc := &fakeLearningCompiler{}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(true, config.LearningModeOff), sampleLearningTask(false), "implementer", "run23456", "implement", nil)
		if fc.calls != 0 {
			t.Fatalf("expected 0 calls in mode off, got %d", fc.calls)
		}
		if got.Mode != config.LearningModeOff || got.VariantSHA != recall.BuiltInBaselineSHA {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("repo mode observe makes zero recall compile calls", func(t *testing.T) {
		fc := &fakeLearningCompiler{}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(true, config.LearningModeObserve), sampleLearningTask(false), "implementer", "run23456", "implement", nil)
		if fc.calls != 0 {
			t.Fatalf("expected 0 recall calls in observe mode, got %d", fc.calls)
		}
		if got.Mode != config.LearningModeObserve || got.ManifestSHA != "" {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("assist mode pins compiled manifest and variant onto AgentRun", func(t *testing.T) {
		fc := &fakeLearningCompiler{
			resp: recall.Manifest{
				SchemaVersion:     recall.SchemaVersion,
				Repository:        "Smana/maku",
				DataClass:         "public",
				StableVariantSHA:  "sha256:variant123",
				RecallSnapshotSHA: "sha256:snap456",
			},
		}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(true, config.LearningModeAssist), sampleLearningTask(false), "implementer", "run23456", "implement", []string{"charts/maku/values.yaml"})
		if fc.calls != 1 {
			t.Fatalf("expected 1 compile call, got %d", fc.calls)
		}
		if fc.last.ExperimentPolicySHA == "" {
			t.Fatal("expected resolved experimentPolicySHA to be forwarded to CompileRecall")
		}
		if got.ManifestSHA != "sha256:snap456" || got.VariantSHA != "sha256:variant123" || got.FallbackBaseline {
			t.Fatalf("got = %+v", got)
		}
		spec := runs.Spec{RunID: "run23456", Repository: "Smana/maku", DataClass: "public", Role: "implementer"}
		got.ApplyToRunSpec(&spec)
		if spec.LearningManifestSHA != "sha256:snap456" || spec.LearningVariantSHA != "sha256:variant123" {
			t.Fatalf("spec provenance not pinned: %+v", spec)
		}
	})

	t.Run("without_recall skips direct lessons while preserving current variant", func(t *testing.T) {
		fc := &fakeLearningCompiler{
			resp: recall.Manifest{
				SchemaVersion:     recall.SchemaVersion,
				Repository:        "Smana/maku",
				StableVariantSHA:  "sha256:promoted789",
				RecallSnapshotSHA: "sha256:emptyrecall",
				WithoutRecall:     true,
				AbstentionReason:  recall.AbstainWithoutRecall,
			},
		}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(true, config.LearningModeAssist), sampleLearningTask(true), "implementer", "run23456", "implement", nil)
		if !fc.last.WithoutRecall {
			t.Fatal("expected WithoutRecall=true to reach CompileRecall")
		}
		if !got.WithoutRecall || got.VariantSHA != "sha256:promoted789" {
			t.Fatalf("without_recall should preserve current variant, got %+v", got)
		}
	})

	t.Run("outage falls back to built-in baseline with no cached pointer", func(t *testing.T) {
		fc := &fakeLearningCompiler{err: errors.New("connection refused")}
		r := &Reconciler{Learning: fc}
		got := r.PrepareRunLearning(t.Context(), sampleLearningConfig(true, config.LearningModeAssist), sampleLearningTask(false), "implementer", "run23456", "implement", nil)
		if !got.FallbackBaseline {
			t.Fatal("expected FallbackBaseline=true on learning outage")
		}
		if got.VariantSHA != recall.BuiltInBaselineSHA {
			t.Fatalf("VariantSHA = %q, want built-in baseline %q", got.VariantSHA, recall.BuiltInBaselineSHA)
		}
		if got.Manifest.AbstentionReason != recall.AbstainServiceUnavail || got.ManifestSHA == "" {
			t.Fatalf("manifest = %+v", got.Manifest)
		}
	})
}

func TestRenderLearningHintBlockSanitizesUntrustedText(t *testing.T) {
	if got := RenderLearningHintBlock(nil); got != "" {
		t.Fatalf("empty hints = %q, want empty", got)
	}
	block := RenderLearningHintBlock([]recall.StageHint{
		{
			LessonID:     "les_1",
			Kind:         "verification_command",
			Lesson:       "Run chart check\u200b after schema edits.",
			Verification: "task chart:check",
			ContentSHA:   "sha256:abc",
		},
	})
	if !strings.Contains(block, "maku-learning-advisory") {
		t.Fatalf("missing untrusted advisory fence: %s", block)
	}
	if strings.Contains(block, "\u200b") {
		t.Fatalf("zero-width character not sanitized: %q", block)
	}
	if !strings.Contains(block, "verify: task chart:check") {
		t.Fatalf("missing verification text: %s", block)
	}
}
