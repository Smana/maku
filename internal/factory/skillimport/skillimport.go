// SPDX-License-Identifier: Apache-2.0

// Package skillimport opens the pull request a `skill: import <repo> <path>[@ref]` request asks for
// (recommendations R14): verifies the source against skills.trustedSources, resolves the ref to an
// exact commit SHA, fetches the skill directory unchanged at that commit, validates it against
// internal/skills, stamps maku-roles and source provenance into SKILL.md, and opens a pull request
// adding `.agents/skills/<name>/` on `maku/skill-import-<name>` with no model and no agent run.
// SkillSpector scans the pull request automatically; a human reviews and merges it.
package skillimport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

// Git is the target repository connection an import needs; *forge.GitHub implements it.
type Git interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	DefaultBranchHead(ctx context.Context) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	WriteFiles(ctx context.Context, base string, files []forge.SkillFile, message string) (string, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	ResolveRef(ctx context.Context, ref string) (string, error)
	CompareFiles(ctx context.Context, base, head string) ([]forge.FilePatch, error)
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ Git = (*forge.GitHub)(nil)

// Fetcher reads and validates a skill from a trusted source; *skillsource.Resolver implements it.
type Fetcher interface {
	FetchSkill(ctx context.Context, srcs []config.TrustedSource, repo, skillPath, ref string, roles []string) (skillsource.ImportedSkill, error)
}

var _ Fetcher = (*skillsource.Resolver)(nil)

// Refusal sentinels.
var (
	// ErrOff is a repository with no write connection or source resolver wired.
	ErrOff = errors.New("skill_import_off")
	// ErrAlreadyExists is a skill directory that already exists on the default branch.
	ErrAlreadyExists = errors.New("skill_already_exists")
	// ErrBranchExists is maku/skill-import-<name> left behind by a closed import pull request or
	// holding unrelated changes.
	ErrBranchExists = errors.New("skill_import_branch_exists")
)

// Request is what a `skill: import` issue asks to import.
type Request struct {
	Repository string
	Path       string
	Ref        string
	Roles      []string
}

// Result is the pull request, the pinned commit, the skill name, and whether this call opened it.
type Result struct {
	Number  int
	URL     string
	Commit  string
	Name    string
	Created bool
}

// Open verifies req against srcs, fetches and validates the skill at an exact commit SHA, and opens
// (or reuses an already open) pull request adding `.agents/skills/<name>/` into the target
// repository's default branch. It never modifies an existing skill and never runs a model.
func Open(ctx context.Context, g Git, fetcher Fetcher, srcs []config.TrustedSource, req Request, issue int) (Result, error) {
	if g == nil || fetcher == nil {
		return Result{}, ErrOff
	}
	fetched, err := fetcher.FetchSkill(ctx, srcs, req.Repository, req.Path, req.Ref, req.Roles)
	if err != nil {
		return Result{}, err
	}
	info, err := g.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillimport: repository: %w", err)
	}
	base := info.DefaultBranch
	if base == "" {
		return Result{}, errors.New("skillimport: the repository names no default branch")
	}
	branch := "maku/skill-import-" + fetched.Name
	res, hadPR, open, err := openPR(ctx, g, branch, base, fetched.Name, fetched.Commit)
	if err != nil || open {
		return res, err
	}
	head, err := g.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillimport: default branch: %w", err)
	}
	dir := skills.Dir + "/" + fetched.Name
	if _, exists, err := g.SubtreeSHA(ctx, head, dir); err != nil {
		return Result{}, fmt.Errorf("skillimport: check %s: %w", dir, err)
	} else if exists {
		return Result{}, ErrAlreadyExists
	}
	writeFiles := make([]forge.SkillFile, 0, len(fetched.Files))
	paths := make([]string, 0, len(fetched.Files))
	for _, f := range fetched.Files {
		p := dir + "/" + f.Path
		writeFiles = append(writeFiles, forge.SkillFile{
			Path:       p,
			Content:    f.Content,
			Executable: f.Executable,
		})
		paths = append(paths, p)
	}
	title := "skills: import " + fetched.Name
	commitMsg := fmt.Sprintf("skills: import %s from %s@%s", fetched.Name, fetched.Repo, fetched.Commit)
	commitSHA, err := g.WriteFiles(ctx, head, writeFiles, commitMsg)
	if err != nil {
		return Result{}, fmt.Errorf("skillimport: commit: %w", err)
	}
	if err := g.CreateBranchAt(ctx, branch, commitSHA); errors.Is(err, forge.ErrBranchExists) {
		if hadPR {
			return Result{}, ErrBranchExists
		}
		if ok, err := holdsImport(ctx, g, branch, head, paths); err != nil {
			return Result{}, err
		} else if !ok {
			return Result{}, ErrBranchExists
		}
	} else if err != nil {
		return Result{}, fmt.Errorf("skillimport: branch: %w", err)
	}
	body := fmt.Sprintf(
		"Imports the run skill `%s` unchanged from [`%s@%s/%s`](https://github.com/%s/tree/%s/%s) "+
			"into `%s/` (%d files, roles: `%s`).\n\n"+
			"Requested in #%d by a maintainer; Maku imported this skill with no model and no agent run. "+
			"SkillSpector scans this pull request automatically; a human reviews and merges it.\n",
		fetched.Name, fetched.Repo, fetched.Commit, fetched.Path,
		fetched.Repo, fetched.Commit, fetched.Path,
		dir, len(writeFiles), strings.Join(fetched.Roles, ", "), issue,
	)
	pr, err := g.CreatePR(ctx, base, branch, title, body, false)
	if errors.Is(err, forge.ErrPRExists) {
		if res, _, open, err := openPR(ctx, g, branch, base, fetched.Name, fetched.Commit); err != nil || open {
			return res, err
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("skillimport: open pull request: %w", err)
	}
	return Result{Number: pr.Number, URL: pr.URL, Commit: fetched.Commit, Name: fetched.Name, Created: true}, nil
}

// holdsImport reports whether branch's tip changes, against head, exactly the addition of paths.
func holdsImport(ctx context.Context, g Git, branch, head string, paths []string) (bool, error) {
	tip, err := g.ResolveRef(ctx, branch)
	if err != nil {
		return false, fmt.Errorf("skillimport: read branch %s: %w", branch, err)
	}
	files, err := g.CompareFiles(ctx, head, tip)
	if errors.Is(err, forge.ErrDiffTooLarge) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("skillimport: compare branch %s: %w", branch, err)
	}
	if len(files) != len(paths) {
		return false, nil
	}
	for _, f := range files {
		if f.Status != "added" || !slices.Contains(paths, f.Path) {
			return false, nil
		}
	}
	return true, nil
}

func openPR(ctx context.Context, g Git, branch, base, name, commit string) (res Result, hadPR, open bool, err error) {
	n, err := g.PullRequestForBranchInto(ctx, branch, base)
	if err != nil {
		return Result{}, false, false, fmt.Errorf("skillimport: existing pull request: %w", err)
	}
	if n <= 0 {
		return Result{}, false, false, nil
	}
	pr, err := g.PullRequest(ctx, n)
	if err != nil {
		return Result{}, true, false, fmt.Errorf("skillimport: read pull request #%d: %w", n, err)
	}
	if pr.State != "OPEN" && pr.State != "" {
		return Result{}, true, false, nil
	}
	return Result{Number: n, URL: pr.URL, Commit: commit, Name: name}, true, true, nil
}
