// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/factory/upkeep"
)

func TestSteeringFallbackUsesLastValidBlobAndNamesItInRoom(t *testing.T) {
	g := newRig(t)
	var fallbacks []string
	tr := &repofiles.Tracker{
		OnFallback: func(_ context.Context, file string) { fallbacks = append(fallbacks, file) },
	}
	g.r.ConfigFiles = tr

	path := steering.Path("docs-links")
	validNote := "## Verify\n- Run `task docs`.\n"
	g.f.SetFile(path, validNote)

	t1 := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "t1"},
		Spec: v1alpha1.TaskSpec{
			Repository:     "Smana/maku",
			PredictedClass: "docs-links",
			ScopeMode:      string(config.ScopeScoper),
		},
	}
	ctx := t.Context()
	if err := g.r.scopeAtTriage(ctx, t1); err != nil {
		t.Fatalf("scopeAtTriage valid: %v", err)
	}
	if t1.Spec.Steering == nil || t1.Spec.Steering.Fallback || t1.Spec.Steering.Text != validNote {
		t.Fatalf("valid steering = %+v, want non-fallback valid note", t1.Spec.Steering)
	}
	goodSHA := t1.Spec.Steering.SHA

	// Replace with an invalid steering note (empty / whitespace only fails steering.Validate).
	g.f.SetFile(path, "   \n")
	t2 := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "t2"},
		Spec: v1alpha1.TaskSpec{
			Repository:     "Smana/maku",
			PredictedClass: "docs-links",
			ScopeMode:      string(config.ScopeScoper),
		},
	}
	if err := g.r.scopeAtTriage(ctx, t2); err != nil {
		t.Fatalf("scopeAtTriage invalid: %v", err)
	}
	if t2.Spec.Steering == nil || !t2.Spec.Steering.Fallback || t2.Spec.Steering.SHA != goodSHA || t2.Spec.Steering.Text != validNote {
		t.Fatalf("fallback steering = %+v, want fallback sha %s", t2.Spec.Steering, goodSHA)
	}
	if len(fallbacks) != 1 || fallbacks[0] != repofiles.FileSteering {
		t.Fatalf("fallbacks = %v, want [steering]", fallbacks)
	}
	if inv := tr.Invalid("Smana/maku"); len(inv) != 1 || inv[0].Path != path {
		t.Fatalf("Invalid = %+v, want %s", inv, path)
	}
	msg := SteeringMessage(t2)
	if !strings.Contains(msg, "falling back to the last valid blob "+goodSHA) {
		t.Fatalf("SteeringMessage must name fallback blob %s, got: %s", goodSHA, msg)
	}

	// Task span records steering.fallback when Steering.Fallback is true.
	sink := &fakeSink{}
	g.r.Trace = sink
	t2.CreationTimestamp = metav1.NewTime(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC))
	t2.Status.Phase = v1alpha1.PhaseStopped
	t2.Status.Reason = "done"
	t2.Status.Trace = &v1alpha1.TraceRef{TraceID: strings.Repeat("a", 32), SpanID: strings.Repeat("b", 16)}
	g.r.endTrace(ctx, t2)
	if len(sink.got) != 1 || !sink.got[0].SteeringFallback {
		t.Fatalf("exported span = %+v, want SteeringFallback=true", sink.got)
	}
}

func TestUpkeepPromptFallbackUsesLastValidBlob(t *testing.T) {
	g := newRig(t)
	var fallbacks []string
	tr := &repofiles.Tracker{
		OnFallback: func(_ context.Context, file string) { fallbacks = append(fallbacks, file) },
	}
	g.r.ConfigFiles = tr

	path := upkeep.PromptPath("deps-refresh")
	validPrompt := "# Deps refresh\n\n## Verify\n- Run `go test ./...`\n"
	g.f.SetFile(path, validPrompt)

	tk := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "rt1"},
		Spec: v1alpha1.TaskSpec{
			Repository: "Smana/maku",
			Routine: &v1alpha1.TaskRoutine{
				Name:         "deps-refresh",
				PromptSource: "repo",
				PromptPath:   path,
			},
		},
	}
	ctx := t.Context()
	rp1, err := g.r.hydrateRoutinePrompt(ctx, tk)
	if err != nil {
		t.Fatalf("hydrateRoutinePrompt valid: %v", err)
	}
	if rp1.PromptFallback || rp1.PromptText != validPrompt {
		t.Fatalf("valid prompt = %+v", rp1)
	}

	// Corrupt the prompt on the default branch (over max length or empty fails ValidatePrompt).
	g.f.SetFile(path, "   \n")
	rp2, err := g.r.hydrateRoutinePrompt(ctx, tk)
	if err != nil {
		t.Fatalf("hydrateRoutinePrompt fallback: %v", err)
	}
	if !rp2.PromptFallback || rp2.PromptSHA != rp1.PromptSHA || rp2.PromptText != validPrompt {
		t.Fatalf("fallback prompt = %+v, want sha %s", rp2, rp1.PromptSHA)
	}
	if len(fallbacks) != 1 || fallbacks[0] != repofiles.FileUpkeep {
		t.Fatalf("fallbacks = %v, want [upkeep]", fallbacks)
	}
	msg := RoutinePromptMessage(tk, rp2)
	if !strings.Contains(msg, "falling back to the last valid blob "+rp1.PromptSHA) {
		t.Fatalf("RoutinePromptMessage must name fallback blob %s, got: %s", rp1.PromptSHA, msg)
	}
}

func TestChecksCommitStampedOnClaim(t *testing.T) {
	g := newRig(t)
	cfg := g.r.Cfg.Current()
	repo := cfg.Repositories[0].Name
	tr := &repofiles.Tracker{}
	commit := strings.Repeat("e", 40)
	tr.RecordValid(t.Context(), repo, repofiles.FileChecks, repofiles.ChecksPath, strings.Repeat("f", 40), commit)
	g.r.ConfigFiles = tr

	cfg.HarnessProfiles = map[string]config.HarnessProfile{"checked": {Checks: new(true)}}
	tk := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "t-checks"},
		Spec:       v1alpha1.TaskSpec{Repository: repo, DataClass: "public"},
		Status:     v1alpha1.TaskStatus{Profile: &v1alpha1.ProfileStatus{Name: "checked", Checks: true}},
	}
	spec := runs.Spec{Role: "implementer"}
	g.r.withChecks(cfg, &spec, tk)
	if !spec.Checks || spec.ChecksCommit != commit {
		t.Fatalf("spec.Checks=%v spec.ChecksCommit=%q, want true and %q", spec.Checks, spec.ChecksCommit, commit)
	}
}
