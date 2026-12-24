// SPDX-License-Identifier: Apache-2.0

package policyview

import (
	"context"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/reconciler"
)

// approvalTimeout bounds what approvalFiles reads on GitHub: well under the 15 s the broker gives the
// whole timeline (runrequest's factoryTimeout), so a slow GitHub costs the files and not the page.
const approvalTimeout = 4 * time.Second

// approvalFiles fills in the files the newest decision that waited for an approval waited on, so that a
// rule can start from it. It only reads: whether a rule is saved, and what it lets merge, is decided
// elsewhere. Anything unread, or a policy that changed since, leaves them out.
func (s *Service) approvalFiles(ctx context.Context, cfg *config.Config, rc *config.Repository, tl *Timeline) {
	i := len(tl.Decisions) - 1
	for i >= 0 && tl.Decisions[i].Reason != "approval_required" {
		i--
	}
	if i < 0 || s.BacktestReader == nil {
		return
	}
	d := &tl.Decisions[i]
	paths, hash := s.approvalSubset(ctx, cfg, rc, d.Class)
	if len(paths) == 0 || d.Resolved == "" || config.ShortHash(hash) != d.Resolved {
		return
	}
	source, ok := s.BacktestReader(rc.Name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, approvalTimeout) // the timeline does not wait on it for long
	defer cancel()
	pr, err := source.PullRequest(ctx, tl.PullRequest)
	if err != nil {
		return
	}
	base := pr.BaseRef
	if pr.MergeCommitSHA != "" {
		base = pr.MergeCommitSHA + "^1"
	}
	diff, err := source.Diff(ctx, base, d.Head)
	if err != nil {
		return
	}
	d.ApprovalFiles = caught(paths, diff.Files)
}

// approvalSubset is the paths class asks a maintainer about and its hash, as the repository serves it
// now: from its policy file when that file decides, else from the central policy.
func (s *Service) approvalSubset(ctx context.Context, cfg *config.Config, rc *config.Repository, class string) ([]string, string) {
	if !cfg.RepositoryAuthoritative(rc) {
		cl, ok := rc.Class(class)
		if !ok {
			return nil, ""
		}
		var paths []string
		for _, a := range cl.RequiresApproval {
			paths = append(paths, a.ChangedFiles...)
		}
		return paths, config.ResolvedHash(cl)
	}
	rep, err := s.Reports.Report(ctx, rc.Name)
	if err != nil || rep.Policy == nil {
		return nil, ""
	}
	checked, err := mergepolicy.ValidateFile(rep.Policy, rc, cfg)
	if err != nil {
		return nil, ""
	}
	res, ok := checked.Classes[class]
	if !ok {
		return nil, ""
	}
	return res.Approval, reconciler.SnapshotHash(res)
}

// caught are the changed files, a renamed one's old name included, that one of paths matches, as the
// gate reads them.
func caught(paths []string, stats []forge.FileStat) []string {
	res := filefence.Compile(paths, false)
	var out []string
	for _, p := range filefence.Paths(stats) {
		if filefence.MatchesAny(res, p) {
			out = append(out, p)
		}
	}
	return out
}
