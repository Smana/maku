// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/repopath"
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
	ended := pushesEnded(in.Task)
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
	case ".policy.yml", ".github/CODEOWNERS":
		return true
	}
	return repopath.IsFile(p) || repopath.Under(p, "upkeep/") || strings.HasPrefix(p, ".github/workflows/")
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

// bindApproval records maintainer by's approval (review id) as bound to head at at, the record the
// reuse rules carry from (D5 rule 1), unless that exact binding is already recorded. A new binding
// starts its carry count again.
func bindApproval(ref *v1alpha1.PullRequestRef, by string, id int64, head string, at time.Time) {
	if cur := ref.Approval; cur != nil && cur.Commit == head && cur.ReviewID == id && cur.BoundAt != nil {
		return
	}
	bound := metav1.NewTime(at)
	ref.Approval = &v1alpha1.ApprovalRef{By: by, Commit: head, ReviewID: id, BoundAt: &bound}
}

// reuseBinds is whether an approval of an agents pull request may bind outside a merge: only with
// merge.approvalReuse on, the one reader of a binding, and never on an adopted class (R-B1).
func (r *Reconciler) reuseBinds(cfg *config.Config, t *v1alpha1.Task) bool {
	rc := r.repo(cfg, t)
	return rc != nil && rc.Merge.ApproveToMerge && rc.Merge.ApprovalReuse != nil && t.Status.PullRequest != nil &&
		!gateOf(rc, t.Spec.PredictedClass).Adopted()
}

// bindHeadApproval binds a maintainer's approval of the pull request's current head the first time
// the gate's own rule (evalApproval: no veto, the approval names the head, the task's runs reported
// and pushed it, and it came after they ended and has settled) reads it as approving that head, wherever no merge
// call follows: a pass at red or pending CI, before the fix run pushes, or a reviewer's request for
// changes, before the revision pushes. Bound only at the merge, an approval given there could never
// carry to the descendant head those runs push: it read approval_stale. The room's report and the
// head's push are read only when an approval of the head came after the runs ended and is not
// bound yet; an unreadable report binds nothing.
func (r *Reconciler) bindHeadApproval(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) {
	if !r.reuseBinds(cfg, t) || pr.HeadSHA == "" {
		return
	}
	if cur := t.Status.PullRequest.Approval; cur != nil && cur.BoundAt != nil && cur.Commit == pr.HeadSHA {
		return
	}
	rc, ended := r.repo(cfg, t), runsEnded(t)
	if ended.IsZero() || !slices.ContainsFunc(slices.Collect(maps.Values(newestReviews(pr, rc))), func(rv forge.Review) bool {
		return rv.State == "APPROVED" && rv.Commit == pr.HeadSHA && rv.At.After(ended.Add(retrySkew))
	}) {
		return
	}
	head, err := r.reportedHead(ctx, t)
	if err != nil {
		r.log().Warn("reported head unreadable: no approval binds", "task.id", t.Name, "head", pr.HeadSHA, "err", err)
		return
	}
	ar := evalApproval(ArmInputs{PR: pr, Task: t, ReportedHead: head, Now: r.Now(), HeadPushedAt: r.headPushedAt(ctx, pr)}, rc)
	if ar.state != "approved" {
		return
	}
	bindApproval(t.Status.PullRequest, ar.review.Author, ar.review.ID, pr.HeadSHA, r.Now())
	r.log().Info("approval bound", "task.id", t.Name, "head", pr.HeadSHA, "review", ar.review.ID)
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

// bindReviewedHead is bindHeadApproval at a reviewer's request for changes, on the pull request
// read now; a pull request it cannot read binds nothing, and the round goes on.
func (r *Reconciler) bindReviewedHead(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) {
	if !r.reuseBinds(cfg, t) {
		return
	}
	pr, err := r.readPR(ctx, t)
	if err != nil {
		r.log().Warn("pull request unreadable: no approval binds", "task.id", t.Name, "err", err)
		return
	}
	r.bindHeadApproval(ctx, cfg, t, pr)
}
