// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/upkeep"
)

// ReuseRead holds the forge compares read for deterministic approval reuse: Delta is A..B (with
// ancestry check) and BasePaths is the paths changed in main..A (including rename sources).
type ReuseRead struct {
	Read           bool
	NotDescendant  bool
	Unreadable     bool
	Delta          []forge.FileStat
	BasePaths      []string
	ExtraProtected []string
	ExtraApproval  []string
}

// reuseHolds evaluates the deterministic approval-reuse predicates for carrying a bound approval
// from head A (ref.Commit) to descendant head B (in.PR.HeadSHA). It returns (rule, "") when every
// rule holds (rule is "same_files" or "ci_fix"), or (rule, detail) on refusal where detail names
// the failed rule.
func reuseHolds(in ArmInputs, rc *config.Repository, ref *v1alpha1.ApprovalRef) (rule, detail string) {
	if rc == nil || rc.Merge.ApprovalReuse == nil || ref == nil || ref.BoundAt == nil ||
		ref.Commit == "" || ref.By == "" || ref.Commit == in.PR.HeadSHA {
		return "", "unreadable"
	}
	ar := rc.Merge.ApprovalReuse
	// B must pass the same push checks approvesHead applies: reported by the task's runs and pushed
	// before they ended.
	if in.ReportedHead == "" || in.ReportedHead != in.PR.HeadSHA {
		return "", "unreadable"
	}
	ended := runsEnded(in.Task)
	if ended.IsZero() || in.HeadPushedAt.IsZero() || in.HeadPushedAt.After(ended) {
		return "", "unreadable"
	}
	if ref.Reused >= ar.MaxPushes {
		return "", "max_pushes"
	}
	if !in.Reuse.Read || in.Reuse.Unreadable {
		return "", "unreadable"
	}
	if in.Reuse.NotDescendant {
		return "", "not_descendant"
	}
	if touchesGuardedReusePath(rc, in.Reuse.Delta, in.Reuse.ExtraProtected, in.Reuse.ExtraApproval) {
		return "", "guarded_path"
	}
	deltaPaths := filefence.Paths(in.Reuse.Delta)
	ciTrigger := lastImplementerTrigger(in.Task) == "ci"
	switch {
	case ar.SameFiles && pathsSubsetOf(deltaPaths, in.Reuse.BasePaths):
		rule = "same_files"
	case len(ar.CIFixPaths) > 0 && ciTrigger && pathsMatchAll(ar.CIFixPaths, deltaPaths):
		rule = "ci_fix"
	default:
		switch {
		case !ar.SameFiles:
			return "", "ci_fix_paths"
		case len(ar.CIFixPaths) == 0:
			return "", "same_files"
		case ciTrigger:
			return "", "ci_fix_paths"
		default:
			return "", "same_files"
		}
	}
	lines := 0
	for _, f := range in.Reuse.Delta {
		lines += f.Additions + f.Deletions
	}
	if lines > ar.MaxLines {
		return rule, "max_lines"
	}
	return rule, ""
}

// touchesGuardedReusePath reports whether any path (or rename source) in delta touches a gate
// path, steering note, upkeep path, run skill, protectedFiles pattern or requiresApproval pattern.
func touchesGuardedReusePath(rc *config.Repository, delta []forge.FileStat, extraProtected, extraApproval []string) bool {
	if len(delta) == 0 {
		return false
	}
	if touchesSteering(delta) || touchesSkills(delta) || touchesUpkeepPath(rc, delta) {
		return true
	}
	paths := filefence.Paths(delta)
	for _, p := range paths {
		if isGateReusePath(p) {
			return true
		}
	}
	protected := slices.Clone(extraProtected)
	approval := slices.Clone(extraApproval)
	if rc != nil {
		for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
			cl := rc.Classes[name]
			protected = append(protected, cl.ProtectedFiles...)
			approval = append(approval, approvalPaths(cl)...)
		}
	}
	if len(protected) > 0 && filefence.ProtectedFiles(config.Class{ProtectedFiles: protected}, delta) != "" {
		return true
	}
	if len(approval) > 0 {
		res := filefence.Compile(approval, false)
		for _, p := range paths {
			if filefence.MatchesAny(res, p) {
				return true
			}
		}
	}
	return false
}

func isGateReusePath(p string) bool {
	switch p {
	case ".policy.yml", ".github/agent-factory.yaml", ".github/CODEOWNERS":
		return true
	}
	return strings.HasPrefix(p, ".github/workflows/") ||
		strings.HasPrefix(p, upkeep.PromptDir)
}

func pathsSubsetOf(paths, base []string) bool {
	if len(paths) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(base))
	for _, b := range base {
		set[b] = struct{}{}
	}
	for _, p := range paths {
		if _, ok := set[p]; !ok {
			return false
		}
	}
	return true
}

func pathsMatchAll(patterns, paths []string) bool {
	res := filefence.Compile(patterns, false)
	if len(res) == 0 {
		return false
	}
	for _, p := range paths {
		if !filefence.MatchesAny(res, p) {
			return false
		}
	}
	return true
}

func lastImplementerTrigger(t *v1alpha1.Task) string {
	if t == nil {
		return ""
	}
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if r := t.Status.Runs[i]; r.Role == "implementer" {
			return r.Trigger
		}
	}
	return ""
}

// reusedReviewerEvidence checks the built-in reviewer's verdict on head B when the task's
// template includes a reviewer: approval reuse never skips re-reading the reviewer verdict of B.
func reusedReviewerEvidence(in ArmInputs, cfg *config.Config) string {
	if in.Task == nil || cfg == nil || !slices.Contains(cfg.Templates[in.Task.Spec.Template].Roles, "reviewer") {
		return ""
	}
	if in.Task.Status.Verdict != "approve" {
		return "no_approving_verdict"
	}
	foundBuiltInApprove := false
	for i := len(in.Verifiers) - 1; i >= 0; i-- {
		r := in.Verifiers[i]
		if r.Verdict != "approve" || r.Role != "reviewer" || !isBuiltInReviewer(r) {
			continue
		}
		foundBuiltInApprove = true
		if r.HeadSHA != in.PR.HeadSHA {
			return "verdict_stale"
		}
		break
	}
	if !foundBuiltInApprove {
		return "no_approving_verdict"
	}
	return ""
}

func shortHead12(sha string) string {
	return sha[:min(len(sha), 12)]
}

// readReuse fetches the A..B delta and main..A base paths when the task carries a bound approval
// on an earlier commit A and the repository enables merge.approvalReuse. Every unreadable compare
// fails closed into ReuseRead so approval() returns approval_stale.
func (r *Reconciler) readReuse(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR, policy gatePolicy) ReuseRead {
	rc := r.repo(cfg, t)
	if rc == nil || rc.Merge.ApprovalReuse == nil || t == nil || t.Status.PullRequest == nil {
		return ReuseRead{}
	}
	ref := t.Status.PullRequest.Approval
	if ref == nil || ref.BoundAt == nil || ref.Commit == "" || ref.By == "" || ref.Commit == pr.HeadSHA {
		return ReuseRead{}
	}
	out := ReuseRead{Read: true}
	if policy.on && policy.err == nil {
		for _, name := range slices.Sorted(maps.Keys(policy.snap.Classes)) {
			res := policy.snap.Classes[name]
			out.ExtraProtected = append(out.ExtraProtected, res.Class.ProtectedFiles...)
			out.ExtraApproval = append(out.ExtraApproval, res.Approval...)
			out.ExtraApproval = append(out.ExtraApproval, approvalPaths(res.Class)...)
		}
	}
	delta, err := r.merger(ctx).ChangedFileStats(ctx, ref.Commit, pr.HeadSHA)
	if err != nil {
		if errors.Is(err, forge.ErrNotDescendant) {
			out.NotDescendant = true
			return out
		}
		r.log().Warn("approval reuse delta unreadable: failing closed to approval_stale",
			"task.id", t.Name, "from", ref.Commit, "to", pr.HeadSHA, "err", err)
		out.Unreadable = true
		return out
	}
	out.Delta = delta
	if rc.Merge.ApprovalReuse.SameFiles {
		baseFiles, err := r.merger(ctx).CompareFiles(ctx, "main", ref.Commit)
		if err != nil {
			r.log().Warn("approval reuse base diff unreadable: failing closed to approval_stale",
				"task.id", t.Name, "approved", ref.Commit, "err", err)
			out.Unreadable = true
			return out
		}
		basePaths := make([]string, 0, len(baseFiles))
		for _, f := range baseFiles {
			basePaths = append(basePaths, f.Path)
			if f.Previous != "" {
				basePaths = append(basePaths, f.Previous)
			}
		}
		out.BasePaths = basePaths
	}
	return out
}
