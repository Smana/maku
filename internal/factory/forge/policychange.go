// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/go-github/v92/github"
)

// ErrBranchExists means a policy-change branch is already present and can be updated safely.
var ErrBranchExists = errors.New("forge: the policy-change branch exists")

// IsConflict reports whether err is GitHub's answer to a write on a file that changed since it was read.
func IsConflict(err error) bool {
	var ge *github.ErrorResponse
	return errors.As(err, &ge) && ge.Response != nil && ge.Response.StatusCode == http.StatusConflict
}

// BranchFile reads path at ref with the blob SHA needed for an optimistic update.
func (g *GitHub) BranchFile(ctx context.Context, path, ref string) (string, string, bool, error) {
	fc, found, err := g.file(ctx, path, &github.RepositoryContentGetOptions{Ref: ref})
	return string(fc.Bytes), fc.BlobSHA, found, err
}

// CreateBranch creates branch at base's current head.
func (g *GitHub) CreateBranch(ctx context.Context, branch, base string) error {
	b, _, err := g.rest.Repositories.GetBranch(ctx, g.owner, g.name, base, 0)
	g.mark(err)
	if err != nil {
		return fmt.Errorf("forge: read base branch: %w", err)
	}
	_, _, err = g.rest.Git.CreateRef(ctx, g.owner, g.name, github.CreateRef{Ref: "refs/heads/" + branch,
		SHA: b.GetCommit().GetSHA()})
	g.mark(err)
	if err != nil {
		var ge *github.ErrorResponse
		if errors.As(err, &ge) && ge.Response != nil && ge.Response.StatusCode == 422 &&
			strings.Contains(strings.ToLower(ge.Message), "reference already exists") {
			return ErrBranchExists
		}
		return fmt.Errorf("forge: create policy-change branch: %w", err)
	}
	return nil
}

// UpdateFile writes content to path on branch, requiring the blob read to still match when
// blob is non-empty, and creating the file when blob is empty.
func (g *GitHub) UpdateFile(ctx context.Context, path, branch, message string, content []byte, blob string) error {
	_, err := g.writeFile(ctx, path, branch, message, content, blob)
	return err
}

// CommitFile writes content to path on branch, as UpdateFile does, and returns the commit it made:
// a promotion records it as the only head its pull request may merge (RP2.3).
func (g *GitHub) CommitFile(ctx context.Context, path, branch, message string, content []byte, blob string) (string, error) {
	resp, err := g.writeFile(ctx, path, branch, message, content, blob)
	if err != nil {
		return "", err
	}
	sha := resp.GetSHA()
	if !commitSHA.MatchString(sha) {
		return "", errors.New("forge: the commit GitHub answered is not a commit sha")
	}
	return sha, nil
}

// writeFile is the one contents write UpdateFile and CommitFile share.
func (g *GitHub) writeFile(ctx context.Context, path, branch, message string, content []byte, blob string) (*github.RepositoryContentResponse, error) {
	opts := &github.RepositoryContentFileOptions{
		Message: new(message), Content: content, Branch: new(branch),
	}
	if blob != "" {
		opts.SHA = new(blob)
	}
	resp, _, err := g.rest.Repositories.UpdateFile(ctx, g.owner, g.name, path, opts)
	g.mark(err)
	if err != nil {
		return nil, fmt.Errorf("forge: update policy manifest: %w", err)
	}
	return resp, nil
}
