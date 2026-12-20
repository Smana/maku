// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/runwatch"
)

func TestSnapshotTagRecordedAndSupersedesOlderRun(t *testing.T) {
	g := newRig(t)
	cfg := g.r.Cfg.Current()
	tk := issueTask("3buqdlot", 7, "fix the bug")
	tk.Spec.DataClass = "public"
	tk.Spec.Template = "solo"
	tk.Status.RoomRef = tk.Name
	tk.Status.Phase = v1alpha1.PhaseImplementing
	tk.Status.PullRequest = &v1alpha1.PullRequestRef{
		Number: 12,
		URL:    "https://github.com/Smana/cloud-native-ref/pull/12",
	}

	// First implementer run succeeds with a SnapshotTag.
	r1 := runID(tk.Name, 0)
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: r1, Role: "implementer", Trigger: "initial", Phase: "Running"}}
	g.runs.runs[r1] = runs.Run{
		ID:          r1,
		TaskID:      tk.Name,
		Role:        "implementer",
		Phase:       "Succeeded",
		SnapshotTag: "tag-" + r1,
		Atespace:    runwatch.DefaultPublicAtespace,
	}
	g.log.end(r1, "Succeeded", "completed")

	if err := g.r.implementing(t.Context(), cfg, tk); err != nil {
		t.Fatalf("first implementing: %v", err)
	}
	if tk.Status.LatestSnapshotTag == nil {
		t.Fatal("LatestSnapshotTag = nil, want recorded tag")
	}
	if got := tk.Status.LatestSnapshotTag; got.Tag != "tag-"+r1 || got.Atespace != runwatch.DefaultPublicAtespace || got.RunID != r1 || got.CreatedAt.IsZero() {
		t.Fatalf("LatestSnapshotTag = %+v, want tag-%s in %s", got, r1, runwatch.DefaultPublicAtespace)
	}
	if g.runs.patches[r1][runwatch.ReleaseTagAnnotation] != "" {
		t.Fatalf("first run should not be released yet: %v", g.runs.patches[r1])
	}

	// Second implementer run (revision) succeeds with a newer SnapshotTag; first run's Tag is released.
	r2 := runID(tk.Name, 1)
	tk.Status.Phase = v1alpha1.PhaseImplementing
	tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: r2, Role: "implementer", Trigger: "review", Phase: "Running"})
	g.runs.runs[r2] = runs.Run{
		ID:          r2,
		TaskID:      tk.Name,
		Role:        "implementer",
		Phase:       "Succeeded",
		SnapshotTag: "tag-" + r2,
		Atespace:    runwatch.DefaultPublicAtespace,
	}
	g.log.end(r2, "Succeeded", "completed")

	if err := g.r.implementing(t.Context(), cfg, tk); err != nil {
		t.Fatalf("second implementing: %v", err)
	}
	if got := tk.Status.LatestSnapshotTag; got == nil || got.Tag != "tag-"+r2 || got.RunID != r2 {
		t.Fatalf("LatestSnapshotTag = %+v, want tag-%s", got, r2)
	}
	if g.runs.patches[r1][runwatch.ReleaseTagAnnotation] != "true" {
		t.Fatalf("older run %s patches = %v, want %s=true", r1, g.runs.patches[r1], runwatch.ReleaseTagAnnotation)
	}
	if g.runs.patches[r2][runwatch.ReleaseTagAnnotation] != "" {
		t.Fatalf("newer run %s should not be released: %v", r2, g.runs.patches[r2])
	}
}

func TestSnapshotTagPassedOnRevisionImplementer(t *testing.T) {
	cases := []struct {
		name      string
		dataClass string
		role      string
		tag       *v1alpha1.SnapshotTagRef
		wantTag   string
	}{
		{
			name:      "matching public Atespace passes SourceTag to implementer",
			dataClass: "public",
			role:      "implementer",
			tag:       &v1alpha1.SnapshotTagRef{Tag: "tag-abc23456", Atespace: runwatch.DefaultPublicAtespace, RunID: "abc23456"},
			wantTag:   "tag-abc23456",
		},
		{
			name:      "matching internal Atespace passes SourceTag to implementer",
			dataClass: "internal",
			role:      "implementer",
			tag:       &v1alpha1.SnapshotTagRef{Tag: "tag-def23456", Atespace: runwatch.DefaultInternalAtespace, RunID: "def23456"},
			wantTag:   "tag-def23456",
		},
		{
			name:      "cross-Atespace tag is never passed (public tag on internal task)",
			dataClass: "internal",
			role:      "implementer",
			tag:       &v1alpha1.SnapshotTagRef{Tag: "tag-abc23456", Atespace: runwatch.DefaultPublicAtespace, RunID: "abc23456"},
			wantTag:   "",
		},
		{
			name:      "cross-Atespace tag is never passed (internal tag on public task)",
			dataClass: "public",
			role:      "implementer",
			tag:       &v1alpha1.SnapshotTagRef{Tag: "tag-def23456", Atespace: runwatch.DefaultInternalAtespace, RunID: "def23456"},
			wantTag:   "",
		},
		{
			name:      "non-implementer role never receives SourceTag",
			dataClass: "public",
			role:      "reviewer",
			tag:       &v1alpha1.SnapshotTagRef{Tag: "tag-abc23456", Atespace: runwatch.DefaultPublicAtespace, RunID: "abc23456"},
			wantTag:   "",
		},
		{
			name:      "nil LatestSnapshotTag leaves SourceTag empty",
			dataClass: "public",
			role:      "implementer",
			tag:       nil,
			wantTag:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t)
			cfg := g.r.Cfg.Current()
			tk := issueTask("3buqdlot", 7, "x")
			tk.Spec.DataClass = tc.dataClass
			tk.Status.RoomRef = tk.Name
			tk.Status.LatestSnapshotTag = tc.tag
			s := g.r.implementerSpec(cfg, tk, "brief")
			s.Role = tc.role
			if err := g.r.startRun(t.Context(), cfg, tk, s, "review"); err != nil {
				t.Fatal(err)
			}
			got := g.runs.specs[runID(tk.Name, len(tk.Status.Runs)-1)]
			if got.SourceTag != tc.wantTag {
				t.Fatalf("SourceTag = %q, want %q", got.SourceTag, tc.wantTag)
			}
		})
	}
}

func TestSnapshotTagReleasedOnTerminalPhase(t *testing.T) {
	terminalPhases := []string{
		v1alpha1.PhaseDone,
		v1alpha1.PhaseClosed,
		v1alpha1.PhaseStopped,
		v1alpha1.PhaseNoOp,
		v1alpha1.PhaseRejected,
		v1alpha1.PhaseReverted,
	}

	for _, phase := range terminalPhases {
		t.Run("terminal "+phase+" releases and clears tag", func(t *testing.T) {
			g := newRig(t)
			cfg := g.r.Cfg.Current()
			tk := issueTask("3buqdlot", 7, "x")
			tk.Status.RoomRef = tk.Name
			tk.Status.LatestSnapshotTag = &v1alpha1.SnapshotTagRef{
				Tag:       "tag-abc23456",
				Atespace:  runwatch.DefaultPublicAtespace,
				RunID:     "abc23456",
				CreatedAt: metav1.NewTime(g.r.Now()),
			}

			g.r.finish(t.Context(), cfg, tk, phase, "done", narrate.Event{})

			if tk.Status.LatestSnapshotTag != nil {
				t.Fatalf("LatestSnapshotTag = %+v, want nil on terminal phase %s", tk.Status.LatestSnapshotTag, phase)
			}
			if g.runs.patches["abc23456"][runwatch.ReleaseTagAnnotation] != "true" {
				t.Fatalf("run patches = %v, want %s=true", g.runs.patches["abc23456"], runwatch.ReleaseTagAnnotation)
			}
		})
	}

	t.Run("non-terminal Escalated retains tag for retry", func(t *testing.T) {
		g := newRig(t)
		cfg := g.r.Cfg.Current()
		tk := issueTask("3buqdlot", 7, "x")
		tk.Status.RoomRef = tk.Name
		tk.Status.LatestSnapshotTag = &v1alpha1.SnapshotTagRef{
			Tag:       "tag-abc23456",
			Atespace:  runwatch.DefaultPublicAtespace,
			RunID:     "abc23456",
			CreatedAt: metav1.NewTime(g.r.Now()),
		}

		g.r.finish(t.Context(), cfg, tk, v1alpha1.PhaseEscalated, "needs_human", narrate.Event{})

		if tk.Status.LatestSnapshotTag == nil || tk.Status.LatestSnapshotTag.Tag != "tag-abc23456" {
			t.Fatalf("LatestSnapshotTag = %+v, want retained on Escalated", tk.Status.LatestSnapshotTag)
		}
		if g.runs.patches["abc23456"][runwatch.ReleaseTagAnnotation] != "" {
			t.Fatalf("Escalated should not release tag: %v", g.runs.patches["abc23456"])
		}
	})
}
