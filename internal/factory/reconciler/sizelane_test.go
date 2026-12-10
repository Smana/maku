// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/triage"
)

const smallTaskBody = "## Files\n- `docs/a.md`\n- `docs/b.md`\n\n## Acceptance check\nRun lint.\n"

func countSizeLane(m *fakeMetrics, want string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sizeLane {
		if s == want {
			n++
		}
	}
	return n
}

func TestRecordSizeDecision(t *testing.T) {
	t.Run("shadow records verdict and metric", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{Metrics: fm}
		cfg := &config.Config{
			Repositories: []config.Repository{{Name: "Smana/demo"}},
		}
		tk := &v1alpha1.Task{
			Spec: v1alpha1.TaskSpec{
				Repository: "Smana/demo",
				Source:     v1alpha1.Source{Kind: "issue", Ref: "1"},
				Text:       smallTaskBody,
			},
			Status: v1alpha1.TaskStatus{
				Classification: &v1alpha1.Classification{Tier: "standard", Classifier: "static", Fallback: "none"},
			},
		}
		r.recordSizeDecision(t.Context(), cfg, tk, triage.Pin{})
		sz := tk.Status.Classification.Size
		if sz == nil || sz.Mode != config.SmallModeShadow || !sz.Small || sz.Reason != triage.SizeReasonSmall {
			t.Fatalf("Classification.Size = %+v, want shadow/small", sz)
		}
		if got := countSizeLane(fm, "size_decision shadow small"); got != 1 {
			t.Fatalf("size_decision shadow small = %d, want 1", got)
		}
	})

	t.Run("off skips verdict and metric", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{Metrics: fm}
		cfg := &config.Config{
			Repositories: []config.Repository{{
				Name:     "Smana/demo",
				Workflow: config.RepositoryWorkflow{Small: &config.RepositoryWorkflowSmall{Mode: config.SmallModeOff}},
			}},
		}
		tk := &v1alpha1.Task{
			Spec: v1alpha1.TaskSpec{
				Repository: "Smana/demo",
				Source:     v1alpha1.Source{Kind: "issue", Ref: "1"},
				Text:       smallTaskBody,
			},
			Status: v1alpha1.TaskStatus{
				Classification: &v1alpha1.Classification{Tier: "standard", Classifier: "static", Fallback: "none"},
			},
		}
		r.recordSizeDecision(t.Context(), cfg, tk, triage.Pin{})
		if tk.Status.Classification.Size != nil {
			t.Fatalf("expected nil Size when mode=off, got %+v", tk.Status.Classification.Size)
		}
		if got := len(fm.sizeLane); got != 0 {
			t.Fatalf("expected no size_decision metric when mode=off, got %v", fm.sizeLane)
		}
	})
}

func TestCheckSizeDiff(t *testing.T) {
	cfg := &config.Config{
		Repositories: []config.Repository{{Name: "Smana/demo"}},
	}
	newTask := func(small bool) *v1alpha1.Task {
		return &v1alpha1.Task{
			Spec: v1alpha1.TaskSpec{
				Repository: "Smana/demo",
				Text:       smallTaskBody,
			},
			Status: v1alpha1.TaskStatus{
				PullRequest: &v1alpha1.PullRequestRef{Number: 12, HeadSHA: "abc123"},
				Classification: &v1alpha1.Classification{
					Tier: "standard",
					Size: &v1alpha1.SizeVerdict{Mode: config.SmallModeShadow, Small: small, Reason: triage.SizeReasonSmall},
				},
			},
		}
	}
	mergerWith := func(stats ...forge.FileStat) *forgetest.Fake {
		f := forgetest.NewFake()
		f.SetFileStats(stats...)
		return f
	}

	t.Run("nil merger returns nil cleanly", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{Metrics: fm}
		tk := newTask(true)
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("checkSizeDiff with nil merger: %v", err)
		}
		if tk.Status.Classification.Size.DiffOutcome != "" {
			t.Fatalf("expected unlatched DiffOutcome, got %q", tk.Status.Classification.Size.DiffOutcome)
		}
	})

	t.Run("held within maxLines and declared files, replay counts once", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{
			Metrics: fm,
			Merger:  mergerWith(forge.FileStat{Path: "docs/a.md", Additions: 20, Deletions: 10}),
		}
		tk := newTask(true)
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("first checkSizeDiff: %v", err)
		}
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("replay checkSizeDiff: %v", err)
		}
		if got := tk.Status.Classification.Size.DiffOutcome; got != sizeOutcomeHeld {
			t.Fatalf("DiffOutcome = %q, want held", got)
		}
		if got := countSizeLane(fm, "size_outcome shadow diff held"); got != 1 {
			t.Fatalf("size_outcome shadow diff held = %d, want 1", got)
		}
	})

	t.Run("outgrew over maxLines", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{
			Metrics: fm,
			Merger:  mergerWith(forge.FileStat{Path: "docs/a.md", Additions: 40, Deletions: 11}),
		}
		tk := newTask(true)
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("checkSizeDiff: %v", err)
		}
		if got := tk.Status.Classification.Size.DiffOutcome; got != sizeOutcomeOutgrew {
			t.Fatalf("DiffOutcome = %q, want outgrew", got)
		}
		if got := countSizeLane(fm, "size_outcome shadow diff outgrew"); got != 1 {
			t.Fatalf("size_outcome shadow diff outgrew = %d, want 1", got)
		}
	})

	t.Run("outgrew outside declared files", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{
			Metrics: fm,
			Merger:  mergerWith(forge.FileStat{Path: "docs/c.md", Additions: 2, Deletions: 1}),
		}
		tk := newTask(true)
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("checkSizeDiff: %v", err)
		}
		if got := tk.Status.Classification.Size.DiffOutcome; got != sizeOutcomeOutgrew {
			t.Fatalf("DiffOutcome = %q, want outgrew", got)
		}
	})

	t.Run("non-small task skipped", func(t *testing.T) {
		fm := &fakeMetrics{}
		r := &Reconciler{
			Metrics: fm,
			Merger:  mergerWith(forge.FileStat{Path: "docs/a.md", Additions: 5}),
		}
		tk := newTask(false)
		if err := r.checkSizeDiff(t.Context(), cfg, tk); err != nil {
			t.Fatalf("checkSizeDiff: %v", err)
		}
		if got := tk.Status.Classification.Size.DiffOutcome; got != "" {
			t.Fatalf("expected empty DiffOutcome for non-small task, got %q", got)
		}
	})
}

func TestRecordSizeBudgetOutcome(t *testing.T) {
	t0 := metav1.NewTime(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	t10m := metav1.NewTime(t0.Add(10 * time.Minute))
	t20m := metav1.NewTime(t0.Add(20 * time.Minute))

	cfg := &config.Config{
		Tiers: map[string]config.Tier{
			"light": {Model: "m", RunTokens: 100_000, RunMinutes: 15},
		},
	}

	cases := map[string]struct {
		runs    []v1alpha1.RunRecord
		want    string
		wantCnt int
	}{
		"fits within tokens and minutes": {
			runs: []v1alpha1.RunRecord{
				{Role: "implementer", Tokens: 50_000, Started: &t0, Finished: &t10m},
				{Role: "reviewer", Tokens: 999_999, Started: &t0, Finished: &t20m}, // ignored
			},
			want:    sizeOutcomeFits,
			wantCnt: 1,
		},
		"exceeds run tokens": {
			runs: []v1alpha1.RunRecord{
				{Role: "implementer", Tokens: 100_001, Started: &t0, Finished: &t10m},
			},
			want:    sizeOutcomeExceeds,
			wantCnt: 1,
		},
		"exceeds run minutes": {
			runs: []v1alpha1.RunRecord{
				{Role: "implementer", Tokens: 10_000, Started: &t0, Finished: &t20m},
			},
			want:    sizeOutcomeExceeds,
			wantCnt: 1,
		},
		"no implementer runs records nothing": {
			runs: []v1alpha1.RunRecord{
				{Role: "reviewer", Tokens: 10_000, Started: &t0, Finished: &t10m},
			},
			want:    "",
			wantCnt: 0,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fm := &fakeMetrics{}
			r := &Reconciler{Metrics: fm}
			tk := &v1alpha1.Task{
				Status: v1alpha1.TaskStatus{
					Runs: tc.runs,
					Classification: &v1alpha1.Classification{
						Tier: "standard",
						Size: &v1alpha1.SizeVerdict{Mode: config.SmallModeShadow, Small: true, Reason: triage.SizeReasonSmall},
					},
				},
			}
			r.recordSizeBudgetOutcome(t.Context(), cfg, tk)
			r.recordSizeBudgetOutcome(t.Context(), cfg, tk) // replay counts at most once
			if got := tk.Status.Classification.Size.BudgetOutcome; got != tc.want {
				t.Fatalf("BudgetOutcome = %q, want %q", got, tc.want)
			}
			if tc.want != "" {
				if got := countSizeLane(fm, "size_outcome shadow budget "+tc.want); got != tc.wantCnt {
					t.Fatalf("metric count = %d, want %d", got, tc.wantCnt)
				}
			}
		})
	}
}
