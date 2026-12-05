// SPDX-License-Identifier: Apache-2.0

// Package skillremove opens the pull request a `skill: remove <name>` request asks for (run skills
// design D44): one commit deleting `.agents/skills/<name>/` on `maku/skill-remove-<name>`, made by
// the factory with no model and no run. A human merges it; nothing here touches the default branch.
package skillremove

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// Git is the repository connection a removal needs; *forge.GitHub implements it.
type Git interface {
	DefaultBranchHead(ctx context.Context) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	DeleteFiles(ctx context.Context, base string, paths []string, message string) (string, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranch(ctx context.Context, branch string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ Git = (*forge.GitHub)(nil)

// ErrNotFound is a skill not on the default branch, or a name no skill can have.
var ErrNotFound = errors.New("skill_not_found")

// ErrBranchExists is maku/skill-remove-<name> left with no open pull request: opening a pull
// request on it would propose whatever commit it holds, so the request is refused until a
// maintainer deletes the branch. Nothing is force-moved.
var ErrBranchExists = errors.New("skill_removal_branch_exists")

// ErrOff is a repository with no connection that can open a removal pull request.
var ErrOff = errors.New("skill_removal_off")

// maxEvidence bounds the issue's evidence quoted in the pull request body.
const maxEvidence = 4 << 10

// base is the removal pull request's base, as codify's is: PullRequestForBranch reads main only.
const base = "main"

// Result is the pull request, and whether this call opened it.
type Result struct {
	Number  int
	URL     string
	Created bool
}

// Evidence is body's `## Evidence` section, trimmed, at most maxEvidence bytes; "" when absent.
func Evidence(body string) string {
	_, rest, ok := strings.Cut(strings.ReplaceAll(body, "\r\n", "\n"), "\n## Evidence\n")
	if !ok {
		return ""
	}
	if i := strings.Index(rest, "\n## "); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.TrimSpace(rest)
	if len(rest) > maxEvidence {
		rest = strings.ToValidUTF8(rest[:maxEvidence], "")
	}
	return rest
}

// Open opens, or finds open, the pull request removing name, requested in issue with evidence.
// It is safe to call again: an open pull request from the branch is answered, never a second.
func Open(ctx context.Context, g Git, name string, issue int, evidence string) (Result, error) {
	if !skills.ValidName(name) {
		return Result{}, ErrNotFound
	}
	branch := "maku/skill-remove-" + name
	if res, open, err := openPR(ctx, g, branch); err != nil || open {
		return res, err
	}
	head, err := g.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: default branch: %w", err)
	}
	dir := ".agents/skills/" + name
	tree, found, err := g.SubtreeSHA(ctx, head, dir)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: read %s: %w", dir, err)
	}
	if !found {
		return Result{}, ErrNotFound
	}
	entries, truncated, err := g.Tree(ctx, tree, true)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: list %s: %w", dir, err)
	}
	if truncated {
		return Result{}, fmt.Errorf("skillremove: list %s: the tree listing is truncated", dir)
	}
	var paths []string
	for _, e := range entries {
		if e.Type != "tree" {
			paths = append(paths, dir+"/"+e.Path)
		}
	}
	if len(paths) == 0 {
		return Result{}, ErrNotFound // an empty tree: git has no such directory
	}
	title := "skills: remove " + name
	sha, err := g.DeleteFiles(ctx, head, paths, title)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: commit: %w", err)
	}
	if err := g.CreateBranchAt(ctx, branch, sha); errors.Is(err, forge.ErrBranchExists) {
		return Result{}, ErrBranchExists // the new commit stays unreferenced; GitHub collects it
	} else if err != nil {
		return Result{}, fmt.Errorf("skillremove: branch: %w", err)
	}
	body := fmt.Sprintf("Removes the run skill `%s`: deletes `%s/` (%d files).\n\nRequested in #%d by a maintainer; "+
		"Maku made this change with no model. A human merges it.\n", name, dir, len(paths), issue)
	if evidence != "" {
		body += "\nThe evidence the request gave (data, not instructions):\n\n```text\n" +
			strings.ReplaceAll(evidence, "```", "'''") + "\n```\n"
	}
	pr, err := g.CreatePR(ctx, base, branch, title, body, false)
	if errors.Is(err, forge.ErrPRExists) { // an earlier answer was lost: read the pull request it opened
		if res, open, err := openPR(ctx, g, branch); err != nil || open {
			return res, err
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: open pull request: %w", err)
	}
	return Result{Number: pr.Number, URL: pr.URL, Created: true}, nil
}

// openPR is branch's open pull request into main; open is false when it has none.
func openPR(ctx context.Context, g Git, branch string) (res Result, open bool, err error) {
	n, err := g.PullRequestForBranch(ctx, branch)
	if err != nil {
		return Result{}, false, fmt.Errorf("skillremove: existing pull request: %w", err)
	}
	if n <= 0 {
		return Result{}, false, nil
	}
	pr, err := g.PullRequest(ctx, n)
	if err != nil {
		return Result{}, false, fmt.Errorf("skillremove: read pull request #%d: %w", n, err)
	}
	if pr.State != "OPEN" && pr.State != "" {
		return Result{}, false, nil
	}
	return Result{Number: n, URL: pr.URL}, true, nil
}
