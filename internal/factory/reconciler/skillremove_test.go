// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/skillremove"
)

type fakeRemover struct {
	res      skillremove.Result
	err      error
	calls    int
	got      string
	evidence string
}

func (f *fakeRemover) RemoveSkill(_ context.Context, repository, name string, issue int, evidence string) (skillremove.Result, error) {
	f.calls++
	f.got = repository + " " + name
	f.evidence = evidence
	if issue != 7 {
		f.got = "wrong issue"
	}
	return f.res, f.err
}

func removalTask() *v1alpha1.Task {
	t := issueTask("3buqdlot", 7, "# Remove idle\n\nskill: remove idle\n\n## Evidence\n\n- loaded in 0 runs")
	t.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{Kind: v1alpha1.SkillRequestRemove, Name: "idle"}
	return t
}

func TestSkillRemoval(t *testing.T) {
	opened := skillremove.Result{Number: 77, URL: "https://github.com/Smana/cloud-native-ref/pull/77", Created: true}
	for _, tc := range []struct {
		name          string
		remover       *fakeRemover // nil: no remover wired
		gated         bool         // overlap enforced and the daily cap reached
		phase, reason string
		comment       string // a comment carrying this text, "" for none expected
		wantErr       bool
	}{
		{name: "an opened pull request", remover: &fakeRemover{res: opened},
			phase: v1alpha1.PhaseDone, reason: "skill_pr_opened", comment: opened.URL},
		{name: "a skill not on the default branch", remover: &fakeRemover{err: skillremove.ErrNotFound},
			phase: v1alpha1.PhaseRejected, reason: "skill_not_found", comment: "`idle`"},
		{name: "a leftover branch", remover: &fakeRemover{err: skillremove.ErrBranchExists},
			phase: v1alpha1.PhaseRejected, reason: "skill_removal_branch_exists", comment: "maku/skill-remove-idle"},
		{name: "a directory a removal commit is not built for", remover: &fakeRemover{err: &skillremove.UnsupportedError{Why: "it holds a submodule"}},
			phase: v1alpha1.PhaseRejected, reason: skillremove.ReasonUnsupported, comment: "cannot be removed this way: it holds a submodule"},
		{name: "no remover wired", phase: v1alpha1.PhaseRejected, reason: "skill_removal_off"},
		{name: "no connection for the repository", remover: &fakeRemover{err: skillremove.ErrOff},
			phase: v1alpha1.PhaseRejected, reason: "skill_removal_off"},
		{name: "a transient error stays received", remover: &fakeRemover{err: errors.New("github down")}, wantErr: true},
		{name: "runs before overlap and the daily cap", remover: &fakeRemover{res: opened}, gated: true,
			phase: v1alpha1.PhaseDone, reason: "skill_pr_opened", comment: opened.URL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			objs := []client.Object{removalTask()}
			if tc.gated {
				done := issueTask("aaaaaaaa", 1, "x")
				done.Status.Phase = v1alpha1.PhaseDone
				done.CreationTimestamp = metav1.NewTime(now.Add(-30 * time.Minute))
				objs = append(objs, done)
			}
			g := newRig(t, objs...)
			if tc.gated {
				g.r.Cfg.Current().Caps.TasksPerDay = 1
				g.r.Cfg.Current().Intake.Overlap.Mode = config.OverlapEnforce
			}
			if tc.remover != nil {
				g.r.SkillRemover = tc.remover
			}
			_, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}})
			if tc.wantErr {
				if err == nil {
					t.Fatal("a transient error must be returned for a retry")
				}
				if tk := g.reconcile(t, "3buqdlot", 0); tk.Status.Phase != "" && tk.Status.Phase != v1alpha1.PhaseReceived {
					t.Fatalf("phase %s, want Received", tk.Status.Phase)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tk := g.reconcile(t, "3buqdlot", 0)
			if tk.Status.Phase != tc.phase || tk.Status.Reason != tc.reason {
				t.Fatalf("phase %s reason %s, want %s %s", tk.Status.Phase, tk.Status.Reason, tc.phase, tc.reason)
			}
			if len(g.runs.specs) != 0 || len(tk.Status.Runs) != 0 {
				t.Fatalf("a removal starts no run: %d claims", len(g.runs.specs))
			}
			if tc.remover == nil {
				return
			}
			if tc.comment == "" {
				return
			}
			if tc.remover.calls != 1 || tc.remover.got != "Smana/cloud-native-ref idle" || tc.remover.evidence != "- loaded in 0 runs" {
				t.Fatalf("calls %d got %q evidence %q", tc.remover.calls, tc.remover.got, tc.remover.evidence)
			}
			n := 0
			for _, c := range g.f.Comments(7) {
				if strings.Contains(c, tc.comment) && !strings.Contains(c, "Agent factory task") {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("%d comments carrying %q, want one: %q", n, tc.comment, g.f.Comments(7))
			}
		})
	}
}
