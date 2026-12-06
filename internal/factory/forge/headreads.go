// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"

	"github.com/google/go-github/v92/github"
)

// maxStatusPages bounds CommitStatus's read: GitHub lists a commit's statuses newest first.
const maxStatusPages = 3

// CommitStatus is the newest commit status of statusContext on sha (a 40-hex commit only), with
// its creator; found is false when sha carries none within maxStatusPages of 100. Unlike
// PullRequestChecks it is bound to sha, not to a pull request's current head. It needs statuses:
// read, the merger App's.
func (g *GitHub) CommitStatus(ctx context.Context, sha, statusContext string) (Status, bool, error) {
	if !commitSHA.MatchString(sha) {
		return Status{}, false, fmt.Errorf("forge: read statuses: %q is not a 40-hex commit", sha)
	}
	opts := &github.ListOptions{PerPage: 100}
	for range maxStatusPages {
		ss, resp, err := g.rest.Repositories.ListStatuses(ctx, g.owner, g.name, sha, opts)
		g.mark(err)
		if err != nil {
			return Status{}, false, wrap("list commit statuses", err)
		}
		for _, s := range ss {
			if s.GetContext() == statusContext {
				return Status{Context: statusContext, State: s.GetState(), Creator: s.GetCreator().GetLogin(), Description: s.GetDescription()}, true, nil
			}
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return Status{}, false, nil
}

// CompareFiles is the files head (a 40-hex commit only) changes since its merge base with base,
// as a pull request lists them, bound to that head; a diverged head is read like any other. A
// listing as long as a compare's page, or commits past it, is ErrDiffTooLarge.
func (g *GitHub) CompareFiles(ctx context.Context, base, head string) ([]FilePatch, error) {
	if !commitSHA.MatchString(head) {
		return nil, fmt.Errorf("forge: compare: %q is not a 40-hex commit", head)
	}
	cmp, _, err := g.rest.Repositories.CompareCommits(ctx, g.owner, g.name, base, head, &github.ListOptions{PerPage: comparePage})
	g.mark(err)
	if err != nil {
		return nil, wrap("compare commits", err)
	}
	if cmp.GetTotalCommits() > comparePage || len(cmp.Files) >= maxChangedFiles {
		return nil, fmt.Errorf("%w: %d commits, %d files between %s and %s", ErrDiffTooLarge, cmp.GetTotalCommits(), len(cmp.Files), base, head)
	}
	out := make([]FilePatch, 0, len(cmp.Files))
	for _, f := range cmp.Files {
		out = append(out, FilePatch{Path: f.GetFilename(), Previous: f.GetPreviousFilename(), Status: f.GetStatus()})
	}
	return out, nil
}
