// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/capwire"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/repopath"
)

const (
	maxCapabilityHistoryCommits = 20
	maxCapabilityPRsPerCommit   = 10
	maxCapabilityReviewsPerPR   = 100
)

// ErrCapabilityUnreviewed is returned when a repository's capabilities opt-in cannot be traced to
// a reviewed merged pull request on its protected default branch.
var ErrCapabilityUnreviewed = errors.New("forge: capability opt-in lacks verified review on the protected default branch")

// ReviewedCapabilities verifies the repository's current .github/maku.yaml opt-in on its
// protected default branch. It walks bounded file history to find the commit that introduced or
// last changed the capabilities block so unrelated edits to mergePolicies or hardening do not
// break opted-in capabilities. When maintainers lists more than one maintainer, a non-author human
// maintainer approval on the PR's final head is required; for single-maintainer repositories, a
// merged PR authored or approved by that maintainer on the protected default branch satisfies
// provenance.
func (g *GitHub) ReviewedCapabilities(ctx context.Context, maintainers []string) (capwire.Proof, error) {
	repo, _, err := g.rest.Repositories.Get(ctx, g.owner, g.name)
	g.mark(err)
	if err != nil {
		return capwire.Proof{}, wrap("read repository metadata", err)
	}
	defaultBranch := repo.GetDefaultBranch()
	if defaultBranch == "" {
		return capwire.Proof{}, fmt.Errorf("%w: repository has no default branch", ErrCapabilityUnreviewed)
	}

	branch, _, err := g.rest.Repositories.GetBranch(ctx, g.owner, g.name, defaultBranch, 0)
	g.mark(err)
	if err != nil {
		return capwire.Proof{}, wrap("read default branch", err)
	}
	if !branch.GetProtected() {
		return capwire.Proof{}, fmt.Errorf("%w: default branch %q is not protected", ErrCapabilityUnreviewed, defaultBranch)
	}
	head := branch.GetCommit().GetSHA()
	if !commitSHA.MatchString(head) {
		return capwire.Proof{}, fmt.Errorf("%w: invalid default branch head", ErrCapabilityUnreviewed)
	}

	used, fc, found, err := g.policyAt(ctx, head)
	if errors.Is(err, repopath.ErrBoth) {
		return capwire.Proof{}, fmt.Errorf("%w: %w", ErrCapabilityUnreviewed, err)
	}
	if err != nil {
		return capwire.Proof{}, err
	}
	if !found {
		return capwire.Proof{}, nil
	}
	factoryName, err := fence.Parse(fc.Bytes)
	if err != nil {
		return capwire.Proof{}, fmt.Errorf("%w: %w", ErrCapabilityUnreviewed, err)
	}
	ids, err := fence.CapabilityIDs(fc.Bytes)
	if err != nil {
		return capwire.Proof{}, fmt.Errorf("%w: %w", ErrCapabilityUnreviewed, err)
	}
	if len(ids) == 0 {
		return capwire.Proof{Factory: factoryName, Head: head, Blob: fc.BlobSHA}, nil
	}

	changeSHA, err := g.findCapabilityChangeCommit(ctx, head, used, ids)
	if err != nil {
		return capwire.Proof{}, err
	}

	pr, reviewedAt, err := g.verifyCapabilityPR(ctx, defaultBranch, changeSHA, ids, maintainers)
	if err != nil {
		return capwire.Proof{}, err
	}

	// Re-check default branch head for drift after walking history and reviews.
	latestHead, err := g.DefaultBranchHead(ctx)
	if err != nil {
		return capwire.Proof{}, err
	}
	if latestHead != head {
		return capwire.Proof{}, fmt.Errorf("%w: default branch moved during verification", ErrCapabilityUnreviewed)
	}

	return capwire.Proof{
		Factory:    factoryName,
		Head:       head,
		Blob:       fc.BlobSHA,
		Merge:      pr.GetMergeCommitSHA(),
		ReviewedAt: reviewedAt,
		IDs:        ids,
	}, nil
}

// policyAt is the ownership file at one commit, under the name the repository uses there.
func (g *GitHub) policyAt(ctx context.Context, sha string) (string, FileContent, bool, error) {
	return repopath.Read(repopath.File, func(p string) (FileContent, bool, error) { return g.FileAtCommit(ctx, sha, p) })
}

// holdsNoFence is nil when GitHub lists commit's tree without the ownership file under either name.
// A 404 on the file alone does not say so: an access lost since the commit was read, or a replica
// that has not received it, answers 404 too, and a file taken for gone costs the repository what
// its live policies were proved by.
func (g *GitHub) holdsNoFence(ctx context.Context, commit string) error {
	const parent = ".github"
	for _, dir := range []string{"", parent} {
		_, entries, _, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, dir, &github.RepositoryContentGetOptions{Ref: commit})
		g.mark(err)
		if err != nil {
			return wrap("list the files of "+commit, err)
		}
		holds := func(p string) bool {
			return slices.ContainsFunc(entries, func(e *github.RepositoryContent) bool { return e.GetPath() == p })
		}
		if holds(repopath.File) || holds(repopath.OldFile) {
			return fmt.Errorf("forge: %s holds the ownership file, and GitHub answered 404 for it", commit)
		}
		if !holds(parent) {
			return nil
		}
	}
	return nil
}

// findCapabilityChangeCommit locates the most recent commit whose parent did not carry the same
// capability IDs, walking the file's history from head under used, the name it has there. Unrelated
// commits editing only mergePolicies or hardening are skipped cleanly, and so is the commit that
// moved the file from its other name: GitHub lists a path's history without following a rename, so
// the walk goes on along that name from the commit's parent. The commits read are capped over
// both names together.
func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head, used string, wantIDs []string) (string, error) {
	left := maxCapabilityHistoryCommits
	for {
		sha, was, err := g.capabilityChangeAlong(ctx, head, used, wantIDs, &left)
		if err != nil || was == "" {
			return sha, err
		}
		head, used = sha, was
	}
}

// capabilityChangeAlong is findCapabilityChangeCommit along one name. It stops at the commit that
// moved the file here from its other name with the same capability IDs: was is then that name, and
// sha the parent commit to go on from.
func (g *GitHub) capabilityChangeAlong(ctx context.Context, head, name string, wantIDs []string, left *int) (sha, was string, err error) {
	commits, resp, err := g.rest.Repositories.ListCommits(ctx, g.owner, g.name, &github.CommitsListOptions{
		SHA:         head,
		Path:        name,
		ListOptions: github.ListOptions{PerPage: maxCapabilityHistoryCommits},
	})
	g.mark(err)
	if err != nil {
		return "", "", wrap("list fence history", err)
	}
	if len(commits) == 0 {
		return "", "", fmt.Errorf("%w: empty history for %s", ErrCapabilityUnreviewed, name)
	}
	for _, c := range commits {
		if *left--; *left < 0 {
			return "", "", fmt.Errorf("%w: capability change commit older than %d fence edits", ErrCapabilityUnreviewed, maxCapabilityHistoryCommits)
		}
		sha := c.GetSHA()
		if !commitSHA.MatchString(sha) {
			return "", "", fmt.Errorf("%w: malformed commit sha in history", ErrCapabilityUnreviewed)
		}
		if len(c.Parents) == 0 {
			return sha, "", nil
		}
		parentSHA := c.Parents[0].GetSHA()
		if !commitSHA.MatchString(parentSHA) {
			return "", "", fmt.Errorf("%w: malformed parent sha in history", ErrCapabilityUnreviewed)
		}
		parentName, pfc, found, err := g.policyAt(ctx, parentSHA)
		if errors.Is(err, repopath.ErrBoth) {
			return sha, "", nil // refused at the parent, so the parent carried nothing
		}
		if err != nil {
			return "", "", err
		}
		var parentIDs []string
		if found {
			parentIDs, err = fence.CapabilityIDs(pfc.Bytes)
			if err != nil {
				// Previous commit had an invalid capability block, so this commit introduced the valid list.
				return sha, "", nil
			}
		}
		if !fence.EqualCapabilityIDs(parentIDs, wantIDs) {
			return sha, "", nil
		}
		if parentName != name {
			return parentSHA, parentName, nil
		}
	}
	if resp != nil && resp.NextPage != 0 {
		return "", "", fmt.Errorf("%w: capability change commit older than %d fence edits", ErrCapabilityUnreviewed, maxCapabilityHistoryCommits)
	}
	return "", "", fmt.Errorf("%w: could not locate commit introducing capabilities", ErrCapabilityUnreviewed)
}

func (g *GitHub) verifyCapabilityPR(ctx context.Context, defaultBranch, changeSHA string, wantIDs, maintainers []string) (*github.PullRequest, time.Time, error) {
	prs, resp, err := g.rest.PullRequests.ListPullRequestsWithCommit(ctx, g.owner, g.name, changeSHA, &github.ListOptions{PerPage: maxCapabilityPRsPerCommit})
	g.mark(err)
	if err != nil {
		return nil, time.Time{}, wrap("list pull requests for capability commit", err)
	}
	if resp != nil && resp.NextPage != 0 {
		return nil, time.Time{}, fmt.Errorf("%w: ambiguous pull request list for %s", ErrCapabilityUnreviewed, changeSHA)
	}

	var matched []*github.PullRequest
	for _, pr := range prs {
		if pr.GetState() != "closed" || pr.MergedAt == nil || pr.MergedAt.IsZero() {
			continue
		}
		if pr.GetBase().GetRef() != defaultBranch {
			continue
		}
		if pr.GetMergeCommitSHA() != changeSHA {
			continue
		}
		matched = append(matched, pr)
	}
	if len(matched) != 1 {
		return nil, time.Time{}, fmt.Errorf("%w: expected 1 merged PR for %s on %s, found %d", ErrCapabilityUnreviewed, changeSHA, defaultBranch, len(matched))
	}
	pr := matched[0]
	prHead := pr.GetHead().GetSHA()
	if !commitSHA.MatchString(prHead) {
		return nil, time.Time{}, fmt.Errorf("%w: invalid PR head sha", ErrCapabilityUnreviewed)
	}

	// Ensure the reviewed PR head carried the exact same capability IDs that landed on defaultBranch.
	_, headFile, found, err := g.policyAt(ctx, prHead)
	if errors.Is(err, repopath.ErrBoth) {
		return nil, time.Time{}, fmt.Errorf("%w: PR head: %w", ErrCapabilityUnreviewed, err)
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !found {
		return nil, time.Time{}, fmt.Errorf("%w: %s absent at PR head", ErrCapabilityUnreviewed, repopath.File)
	}
	headIDs, err := fence.CapabilityIDs(headFile.Bytes)
	if err != nil || !fence.EqualCapabilityIDs(headIDs, wantIDs) {
		return nil, time.Time{}, fmt.Errorf("%w: PR head capabilities differ from merged default branch", ErrCapabilityUnreviewed)
	}

	reviews, revResp, err := g.rest.PullRequests.ListReviews(ctx, g.owner, g.name, pr.GetNumber(), &github.ListOptions{PerPage: maxCapabilityReviewsPerPR})
	g.mark(err)
	if err != nil {
		return nil, time.Time{}, wrap("list pull request reviews", err)
	}
	if revResp != nil && revResp.NextPage != 0 {
		return nil, time.Time{}, fmt.Errorf("%w: truncated review list on PR #%d", ErrCapabilityUnreviewed, pr.GetNumber())
	}

	prAuthor := pr.GetUser().GetLogin()
	multiMaintainer := len(maintainers) > 1
	isMaint := func(login string) bool {
		if login == "" || strings.HasSuffix(strings.ToLower(login), "[bot]") {
			return false
		}
		return slices.ContainsFunc(maintainers, func(m string) bool {
			return strings.EqualFold(m, login)
		})
	}

	type latestReview struct {
		state  string
		commit string
		at     time.Time
	}
	byReviewer := map[string]latestReview{}
	for _, r := range reviews {
		u := r.GetUser()
		if u == nil || strings.EqualFold(u.GetType(), "Bot") {
			continue
		}
		login := u.GetLogin()
		state := strings.ToUpper(r.GetState())
		if state != "APPROVED" && state != "CHANGES_REQUESTED" && state != "DISMISSED" {
			continue
		}
		key := strings.ToLower(login)
		at := r.GetSubmittedAt().Time
		prev, ok := byReviewer[key]
		if !ok || !at.Before(prev.at) {
			byReviewer[key] = latestReview{state: state, commit: r.GetCommitID(), at: at}
		}
	}

	var approvedAt time.Time
	for loginLower, rev := range byReviewer {
		if rev.state != "APPROVED" || rev.commit != prHead {
			continue
		}
		if !isMaint(loginLower) {
			continue
		}
		if multiMaintainer && strings.EqualFold(loginLower, prAuthor) {
			continue
		}
		if rev.at.After(approvedAt) {
			approvedAt = rev.at
		}
	}

	if !approvedAt.IsZero() {
		return pr, approvedAt.UTC(), nil
	}

	// Single-maintainer repositories cannot get a non-author maintainer approval; allow a merged PR
	// authored by that sole human maintainer onto the protected default branch.
	if !multiMaintainer && len(maintainers) == 1 && isMaint(prAuthor) && !strings.EqualFold(pr.GetUser().GetType(), "Bot") {
		return pr, pr.MergedAt.UTC(), nil
	}

	return nil, time.Time{}, fmt.Errorf("%w: PR #%d lacks current human maintainer approval on head %s", ErrCapabilityUnreviewed, pr.GetNumber(), prHead)
}
