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
	"github.com/Smana/maku/internal/factory/skillimport"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

const testImportCommit = "0123456789abcdef0123456789abcdef01234567"

type fakeImporter struct {
	res   skillimport.Result
	err   error
	calls int
	repo  string
	req   skillimport.Request
	issue int
}

func (f *fakeImporter) ImportSkill(_ context.Context, repository string, _ []config.TrustedSource, req skillimport.Request, issue int) (skillimport.Result, error) {
	f.calls++
	f.repo = repository
	f.req = req
	f.issue = issue
	return f.res, f.err
}

func importTask(repo, skillPath, ref string) *v1alpha1.Task {
	t := issueTask("3buqdlot", 7, "# Import skill\n\nskill: import "+repo+" "+skillPath+"\nroles: implementer")
	t.Spec.SkillRequest = &v1alpha1.TaskSkillRequest{
		Kind: v1alpha1.SkillRequestImport,
		Source: &v1alpha1.TaskSkillSource{
			Repository: repo,
			Path:       skillPath,
			Ref:        ref,
		},
		Roles: []string{"implementer"},
	}
	return t
}

func TestSkillImport(t *testing.T) {
	opened := skillimport.Result{
		Number:  88,
		URL:     "https://github.com/Smana/cloud-native-ref/pull/88",
		Commit:  testImportCommit,
		Name:    "terraform-lint",
		Created: true,
	}
	trusted := []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills"}}

	for _, tc := range []struct {
		name          string
		task          *v1alpha1.Task
		sources       []config.TrustedSource
		importer      *fakeImporter
		gated         bool
		phase, reason string
		comment       string
		wantErr       bool
	}{
		{
			name:     "trusted import happy path pinned to commit SHA",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{res: opened},
			phase:    v1alpha1.PhaseDone,
			reason:   "skill_pr_opened",
			comment:  testImportCommit,
		},
		{
			name:     "untrusted repository refused before calling importer",
			task:     importTask("evil/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{res: opened},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_source_untrusted",
			comment:  "trustedSources",
		},
		{
			name:     "invalid skill rejected with refusal code",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: &skillsource.InvalidError{Refusal: skills.RefusedType}},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_import_invalid",
			comment:  skills.RefusedType,
		},
		{
			name:     "private trusted source refused",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: skillsource.ErrNotPublic},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_source_not_public",
			comment:  "not a public repository",
		},
		{
			name:     "unresolved ref refused",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v99"),
			sources:  trusted,
			importer: &fakeImporter{err: skillsource.ErrRefUnresolved},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_source_ref_unresolved",
			comment:  "commit SHA",
		},
		{
			name:     "missing skill directory refused",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: skillsource.ErrNotFound},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_source_not_found",
			comment:  "no skill directory",
		},
		{
			name:     "existing skill on default branch refused",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: skillimport.ErrAlreadyExists},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_already_exists",
			comment:  "already exists",
		},
		{
			name:     "leftover import branch refused",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: skillimport.ErrBranchExists},
			phase:    v1alpha1.PhaseRejected,
			reason:   "skill_import_branch_exists",
			comment:  "maku/skill-import-terraform-lint",
		},
		{
			name:    "no importer wired",
			task:    importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources: trusted,
			phase:   v1alpha1.PhaseRejected,
			reason:  "skill_import_off",
		},
		{
			name:     "transient error stays received for retry",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{err: errors.New("github down")},
			wantErr:  true,
		},
		{
			name:     "runs before overlap and daily cap with no agent run",
			task:     importTask("anthropics/skills", "skills/terraform-lint", "v1.0"),
			sources:  trusted,
			importer: &fakeImporter{res: opened},
			gated:    true,
			phase:    v1alpha1.PhaseDone,
			reason:   "skill_pr_opened",
			comment:  opened.URL,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			objs := []client.Object{tc.task}
			if tc.gated {
				done := issueTask("aaaaaaaa", 1, "x")
				done.Status.Phase = v1alpha1.PhaseDone
				done.CreationTimestamp = metav1.NewTime(now.Add(-30 * time.Minute))
				objs = append(objs, done)
			}
			g := newRig(t, objs...)
			g.r.Cfg.Current().Skills.TrustedSources = tc.sources
			if tc.gated {
				g.r.Cfg.Current().Caps.TasksPerDay = 1
				g.r.Cfg.Current().Intake.Overlap.Mode = config.OverlapEnforce
			}
			if tc.importer != nil {
				g.r.SkillImporter = tc.importer
			}
			_, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: "3buqdlot"}})
			if tc.wantErr {
				if err == nil {
					t.Fatal("a transient error must be returned for retry")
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
				t.Fatalf("an import starts no agent run: %d claims", len(g.runs.specs))
			}
			if tc.reason == "skill_source_untrusted" && tc.importer != nil && tc.importer.calls != 0 {
				t.Fatalf("untrusted source called importer %d times, want 0", tc.importer.calls)
			}
			if tc.comment != "" {
				found := false
				for _, c := range g.f.Comments(7) {
					if strings.Contains(c, tc.comment) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("comments %q missing %q", g.f.Comments(7), tc.comment)
				}
			}
		})
	}
}
