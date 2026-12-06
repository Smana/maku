// SPDX-License-Identifier: Apache-2.0

// Package skillremove opens the pull request a `skill: remove <name>` request asks for (run skills
// design D44): one commit deleting `.agents/skills/<name>/` on `maku/skill-remove-<name>`, made by
// the factory with no model and no run. A human merges it; nothing here touches the default branch.
package skillremove

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// Git is the repository connection a removal needs; *forge.GitHub implements it.
type Git interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	DefaultBranchHead(ctx context.Context) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	DeleteFiles(ctx context.Context, base string, paths []string, message string) (string, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	ResolveRef(ctx context.Context, ref string) (string, error)
	CompareFiles(ctx context.Context, base, head string) ([]forge.FilePatch, error)
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ Git = (*forge.GitHub)(nil)

// ErrNotFound is a skill not on the default branch, or a name no skill can have.
var ErrNotFound = errors.New("skill_not_found")

// ErrBranchExists is maku/skill-remove-<name> left behind by a closed removal pull request, or
// holding anything but this removal: opening a pull request on it would propose whatever commit it
// holds, so the request is refused until a maintainer deletes the branch. Nothing is force-moved.
var ErrBranchExists = errors.New("skill_removal_branch_exists")

// ErrOff is a repository with no connection that can open a removal pull request.
var ErrOff = errors.New("skill_removal_off")

// ReasonUnsupported is the task's end reason for an UnsupportedError.
const ReasonUnsupported = "skill_removal_unsupported"

// UnsupportedError is a skill directory a removal commit is not built for: a retry gets the same
// answer, so the request ends. Why is one of the package's fixed phrases, never repository text.
type UnsupportedError struct{ Why string }

// Error implements error.
func (e *UnsupportedError) Error() string { return ReasonUnsupported + ": " + e.Why }

// The phrases an UnsupportedError carries.
const (
	whyNotDir     = "it is not a directory (a symlink or a file)"
	whyTruncated  = "GitHub lists its tree only in part"
	whySubmodule  = "it holds a submodule"
	whyTooManyFmt = "it holds %d files, over the %d one removal commit deletes"
)

// maxFiles bounds the files one removal commit deletes.
const maxFiles = 500

// maxEvidence bounds the issue's evidence quoted in the pull request body.
const maxEvidence = 4 << 10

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

// Open opens, or finds open, the pull request removing name, requested in issue with evidence,
// into the repository's default branch. It is safe to call again: an open pull request from the
// branch is answered, never a second, and a branch an earlier call made but opened no pull request
// on is reused when it holds exactly this removal.
func Open(ctx context.Context, g Git, name string, issue int, evidence string) (Result, error) {
	if !skills.ValidName(name) {
		return Result{}, ErrNotFound
	}
	info, err := g.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: repository: %w", err)
	}
	base := info.DefaultBranch
	if base == "" {
		return Result{}, errors.New("skillremove: the repository names no default branch")
	}
	branch := "maku/skill-remove-" + name
	res, hadPR, open, err := openPR(ctx, g, branch, base)
	if err != nil || open {
		return res, err
	}
	head, err := g.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: default branch: %w", err)
	}
	dir := skills.Dir + "/" + name
	paths, err := skillFiles(ctx, g, head, name)
	if err != nil {
		return Result{}, err
	}
	title := "skills: remove " + name
	sha, err := g.DeleteFiles(ctx, head, paths, title)
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: commit: %w", err)
	}
	if err := g.CreateBranchAt(ctx, branch, sha); errors.Is(err, forge.ErrBranchExists) {
		// The new commit stays unreferenced; GitHub collects it. A branch with no pull request ever
		// is an earlier call's, cut short before CreatePR: reused when it holds this removal only.
		if hadPR {
			return Result{}, ErrBranchExists
		}
		if ok, err := holdsRemoval(ctx, g, branch, head, paths); err != nil {
			return Result{}, err
		} else if !ok {
			return Result{}, ErrBranchExists
		}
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
		if res, _, open, err := openPR(ctx, g, branch, base); err != nil || open {
			return res, err
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("skillremove: open pull request: %w", err)
	}
	return Result{Number: pr.Number, URL: pr.URL, Created: true}, nil
}

// skillFiles is every file under the skill's directory at head, as repository paths: ErrNotFound
// when there is none, an UnsupportedError for a directory one removal commit is not built for.
func skillFiles(ctx context.Context, g Git, head, name string) ([]string, error) {
	dir := skills.Dir + "/" + name
	tree, found, err := g.SubtreeSHA(ctx, head, dir)
	if err != nil {
		return nil, fmt.Errorf("skillremove: read %s: %w", dir, err)
	}
	if !found {
		if notDir, err := notADirectory(ctx, g, head, name); err != nil {
			return nil, err
		} else if notDir {
			return nil, &UnsupportedError{Why: whyNotDir}
		}
		return nil, ErrNotFound
	}
	entries, truncated, err := g.Tree(ctx, tree, true)
	if err != nil {
		return nil, fmt.Errorf("skillremove: list %s: %w", dir, err)
	}
	if truncated {
		return nil, &UnsupportedError{Why: whyTruncated}
	}
	var paths []string
	for _, e := range entries {
		switch e.Type {
		case "commit":
			return nil, &UnsupportedError{Why: whySubmodule}
		case "tree":
		default:
			paths = append(paths, dir+"/"+e.Path)
		}
	}
	if len(paths) > maxFiles {
		return nil, &UnsupportedError{Why: fmt.Sprintf(whyTooManyFmt, len(paths), maxFiles)}
	}
	if len(paths) == 0 {
		return nil, ErrNotFound // an empty tree: git has no such directory
	}
	return paths, nil
}

// notADirectory is whether the skills directory at head holds name as anything but a directory: a
// symlink or a file the removal would not read as a skill.
func notADirectory(ctx context.Context, g Git, head, name string) (bool, error) {
	parent, found, err := g.SubtreeSHA(ctx, head, skills.Dir)
	if err != nil {
		return false, fmt.Errorf("skillremove: read %s: %w", skills.Dir, err)
	}
	if !found {
		return false, nil
	}
	entries, _, err := g.Tree(ctx, parent, false)
	if err != nil {
		return false, fmt.Errorf("skillremove: list %s: %w", skills.Dir, err)
	}
	for _, e := range entries {
		if e.Path == name && e.Type != "tree" {
			return true, nil
		}
	}
	return false, nil
}

// holdsRemoval is whether branch's tip changes, against head, exactly the deletion of paths.
func holdsRemoval(ctx context.Context, g Git, branch, head string, paths []string) (bool, error) {
	tip, err := g.ResolveRef(ctx, branch)
	if err != nil {
		return false, fmt.Errorf("skillremove: read branch %s: %w", branch, err)
	}
	files, err := g.CompareFiles(ctx, head, tip)
	if errors.Is(err, forge.ErrDiffTooLarge) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("skillremove: compare branch %s: %w", branch, err)
	}
	if len(files) != len(paths) {
		return false, nil
	}
	for _, f := range files {
		if f.Status != "removed" || !slices.Contains(paths, f.Path) {
			return false, nil
		}
	}
	return true, nil
}

// openPR is branch's newest pull request into base: hadPR when there is one, open when it is open.
func openPR(ctx context.Context, g Git, branch, base string) (res Result, hadPR, open bool, err error) {
	n, err := g.PullRequestForBranchInto(ctx, branch, base)
	if err != nil {
		return Result{}, false, false, fmt.Errorf("skillremove: existing pull request: %w", err)
	}
	if n <= 0 {
		return Result{}, false, false, nil
	}
	pr, err := g.PullRequest(ctx, n)
	if err != nil {
		return Result{}, true, false, fmt.Errorf("skillremove: read pull request #%d: %w", n, err)
	}
	if pr.State != "OPEN" && pr.State != "" {
		return Result{}, true, false, nil
	}
	return Result{Number: n, URL: pr.URL}, true, true, nil
}
