// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"path"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/skillimport"
	"github.com/Smana/maku/internal/factory/skillsource"
)

// SkillImporter opens a verbatim skill import pull request on a repository (recommendations R14).
type SkillImporter interface {
	ImportSkill(ctx context.Context, repository string, srcs []config.TrustedSource, req skillimport.Request, issue int) (skillimport.Result, error)
}

// receivedSkillImport acts on a `skill: import` task at Received, before admission, overlap and
// triage: no room, no run, no model, and no daily task budget spent. It verifies the source against
// cfg.Skills.TrustedSources, resolves the ref to an exact commit SHA, validates the skill directory
// unchanged, and opens a pull request adding `.agents/skills/<name>/` (which SkillSpector scans
// automatically). The factory never merges the pull request: a human reviews and merges it.
func (r *Reconciler) receivedSkillImport(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	sr := t.Spec.SkillRequest
	if sr == nil || sr.Source == nil || len(sr.Roles) == 0 {
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_request_invalid",
			"The `skill: import` request is missing its source repository, path or roles.")
	}
	if _, ok := skillsource.MatchTrusted(cfg.Skills.TrustedSources, sr.Source.Repository, sr.Source.Path); !ok {
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_source_untrusted",
			fmt.Sprintf("`%s` (`%s`) is not on this factory's configured `skills.trustedSources` list, so nothing was imported.",
				sr.Source.Repository, sr.Source.Path))
	}
	if r.SkillImporter == nil {
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_import_off")
	}
	req := skillimport.Request{
		Repository: sr.Source.Repository,
		Path:       sr.Source.Path,
		Ref:        sr.Source.Ref,
		Roles:      sr.Roles,
	}
	res, err := r.SkillImporter.ImportSkill(ctx, t.Spec.Repository, cfg.Skills.TrustedSources, req, t.Spec.Issue)
	name := path.Base(sr.Source.Path)
	var inv *skillsource.InvalidError
	switch {
	case errors.Is(err, skillimport.ErrOff), errors.Is(err, skillsource.ErrNotSupported):
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_import_off")
	case errors.Is(err, skillsource.ErrUntrusted):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_source_untrusted",
			fmt.Sprintf("`%s` (`%s`) is not on this factory's configured `skills.trustedSources` list, so nothing was imported.",
				sr.Source.Repository, sr.Source.Path))
	case errors.Is(err, skillsource.ErrNotPublic):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_source_not_public",
			fmt.Sprintf("`%s` is not a public repository, so Maku refused to import from it.", sr.Source.Repository))
	case errors.Is(err, skillsource.ErrRefUnresolved):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_source_ref_unresolved",
			fmt.Sprintf("Could not resolve the ref for `%s` to a commit SHA, so nothing was imported.", sr.Source.Repository))
	case errors.Is(err, skillsource.ErrNotFound):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_source_not_found",
			fmt.Sprintf("There is no skill directory `%s` in `%s` at the pinned commit, so nothing was imported.",
				sr.Source.Path, sr.Source.Repository))
	case errors.Is(err, skillimport.ErrAlreadyExists):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_already_exists",
			fmt.Sprintf("A run skill named `%s` already exists on the default branch; Maku never overwrites an existing skill.", name))
	case errors.Is(err, skillimport.ErrBranchExists):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_import_branch_exists",
			fmt.Sprintf("The branch `maku/skill-import-%s` is left from an earlier import; "+
				"a maintainer deletes it, then files the request again.", name))
	case errors.As(err, &inv):
		r.countImport(ctx, "refused")
		return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_import_invalid",
			fmt.Sprintf("The skill `%s` from `%s` failed validation (`%s`), so nothing was imported.",
				sr.Source.Path, sr.Source.Repository, inv.Refusal))
	case err != nil:
		return err // transient: the next reconcile retries, and Open reuses what it made
	}
	if res.Created {
		r.countImport(ctx, "opened")
	}
	return r.endThenComment(ctx, cfg, t, v1alpha1.PhaseDone, "skill_pr_opened",
		fmt.Sprintf("Opened %s to import `%s` from `%s@%s/%s`. SkillSpector scans it automatically; a human reviews and merges it.",
			res.URL, res.Name, sr.Source.Repository, res.Commit, sr.Source.Path))
}

func (r *Reconciler) countImport(ctx context.Context, outcome string) {
	if r.SkillMetrics != nil {
		r.SkillMetrics.SkillRequest(ctx, "import", outcome)
	}
}
