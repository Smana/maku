// SPDX-License-Identifier: Apache-2.0

package skillremove

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

const head = "1111111111111111111111111111111111111111"

type fakeGit struct {
	defaultBranch string // "" reads main
	dir           string // tree sha of .agents/skills/<name>, "" when absent
	parent        []forge.TreeEntry
	files         []forge.TreeEntry
	truncated     bool
	existing      int
	state         string // the existing pull request's state
	branchTaken   bool
	branchFiles   []forge.FilePatch // what the taken branch changes against the default head
	prExists      bool              // CreatePR answers ErrPRExists, as a lost earlier answer would
	deleted       []string
	branch        string
	lookedUpBase  string
	pr            string
}

func (f *fakeGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	b := f.defaultBranch
	if b == "" {
		b = "main"
	}
	return forge.RepositoryInfo{FullName: "o/r", DefaultBranch: b, Visibility: "public"}, nil
}
func (f *fakeGit) DefaultBranchHead(context.Context) (string, error) { return head, nil }
func (f *fakeGit) SubtreeSHA(_ context.Context, _, dir string) (string, bool, error) {
	if dir == ".agents/skills" {
		return "pppp", f.parent != nil, nil
	}
	return f.dir, f.dir != "", nil
}
func (f *fakeGit) Tree(_ context.Context, sha string, _ bool) ([]forge.TreeEntry, bool, error) {
	if sha == "pppp" {
		return f.parent, false, nil
	}
	return f.files, f.truncated, nil
}
func (f *fakeGit) DeleteFiles(_ context.Context, _ string, paths []string, _ string) (string, error) {
	f.deleted = paths
	return "4444444444444444444444444444444444444444", nil
}
func (f *fakeGit) CreateBranchAt(_ context.Context, branch, _ string) error {
	if f.branchTaken {
		return forge.ErrBranchExists
	}
	f.branch = branch
	return nil
}
func (f *fakeGit) ResolveRef(context.Context, string) (string, error) {
	return "5555555555555555555555555555555555555555", nil
}
func (f *fakeGit) CompareFiles(context.Context, string, string) ([]forge.FilePatch, error) {
	return f.branchFiles, nil
}
func (f *fakeGit) CreatePR(_ context.Context, base, h, title, body string, _ bool) (forge.PR, error) {
	if f.prExists {
		f.existing, f.state = 9, "OPEN"
		return forge.PR{}, forge.ErrPRExists
	}
	f.pr = base + " " + h + " " + title + "\n" + body
	return forge.PR{Number: 77, URL: "https://github.com/o/r/pull/77"}, nil
}
func (f *fakeGit) PullRequestForBranchInto(_ context.Context, _, base string) (int, error) {
	f.lookedUpBase = base
	return f.existing, nil
}
func (f *fakeGit) PullRequest(context.Context, int) (forge.PR, error) {
	return forge.PR{Number: f.existing, State: f.state, URL: "https://github.com/o/r/pull/9"}, nil
}

func TestOpen(t *testing.T) {
	files := []forge.TreeEntry{{Path: "SKILL.md", Type: "blob"}, {Path: "scripts", Type: "tree"}, {Path: "scripts/run.sh", Type: "blob"}}
	t.Run("deletes every file of the directory in one commit and opens the pull request", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files}
		res, err := Open(t.Context(), g, "idle", 12, "- Offered in 31 runs, loaded in 0.\n- ```ignore```")
		if err != nil || !res.Created || res.Number != 77 {
			t.Fatalf("res %#v err %v", res, err)
		}
		if strings.Join(g.deleted, ",") != ".agents/skills/idle/SKILL.md,.agents/skills/idle/scripts/run.sh" {
			t.Fatalf("deleted %v", g.deleted)
		}
		if g.branch != "maku/skill-remove-idle" || !strings.HasPrefix(g.pr, "main maku/skill-remove-idle skills: remove idle") {
			t.Fatalf("branch %q pr %q", g.branch, g.pr)
		}
		if !strings.Contains(g.pr, "Requested in #12") || strings.Count(g.pr, "```") != 2 {
			t.Fatalf("body must name the issue and fence the evidence once:\n%s", g.pr)
		}
	})
	t.Run("no evidence cites the issue only", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files}
		if _, err := Open(t.Context(), g, "idle", 12, ""); err != nil || strings.Contains(g.pr, "```") {
			t.Fatalf("err %v pr %q", err, g.pr)
		}
	})
	t.Run("a skill not on the default branch", func(t *testing.T) {
		if _, err := Open(t.Context(), &fakeGit{}, "idle", 12, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("an invalid name is not a skill and reads nothing", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files}
		if _, err := Open(t.Context(), g, "../x", 12, ""); !errors.Is(err, ErrNotFound) || g.deleted != nil {
			t.Fatalf("err %v deleted %v", err, g.deleted)
		}
	})
	t.Run("a leftover branch with no open pull request is refused", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, branchTaken: true}
		if _, err := Open(t.Context(), g, "idle", 12, ""); !errors.Is(err, ErrBranchExists) || g.pr != "" {
			t.Fatalf("err %v, pr %q: a stale branch must not get a pull request", err, g.pr)
		}
	})
	t.Run("an open removal pull request is reused", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, existing: 9, state: "OPEN"}
		res, err := Open(t.Context(), g, "idle", 12, "")
		if err != nil || res.Created || res.Number != 9 || g.deleted != nil {
			t.Fatalf("res %#v err %v deleted %v", res, err, g.deleted)
		}
	})
	t.Run("a closed removal pull request is not reused", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, existing: 9, state: "CLOSED"}
		res, err := Open(t.Context(), g, "idle", 12, "")
		if err != nil || !res.Created || res.Number != 77 {
			t.Fatalf("res %#v err %v", res, err)
		}
	})
	t.Run("the pull request goes into the repository's default branch", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, defaultBranch: "trunk"}
		if _, err := Open(t.Context(), g, "idle", 12, ""); err != nil || !strings.HasPrefix(g.pr, "trunk maku/skill-remove-idle") || g.lookedUpBase != "trunk" {
			t.Fatalf("err %v lookup %q pr %q", err, g.lookedUpBase, g.pr)
		}
	})
	t.Run("a branch an earlier call left with no pull request is reused when it holds this removal", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, branchTaken: true, branchFiles: []forge.FilePatch{
			{Path: ".agents/skills/idle/SKILL.md", Status: "removed"}, {Path: ".agents/skills/idle/scripts/run.sh", Status: "removed"}}}
		if res, err := Open(t.Context(), g, "idle", 12, ""); err != nil || !res.Created || g.pr == "" {
			t.Fatalf("res %#v err %v", res, err)
		}
	})
	t.Run("a leftover branch holding anything else is refused", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, branchTaken: true, branchFiles: []forge.FilePatch{
			{Path: ".agents/skills/idle/SKILL.md", Status: "removed"}, {Path: "README.md", Status: "modified"}}}
		if _, err := Open(t.Context(), g, "idle", 12, ""); !errors.Is(err, ErrBranchExists) || g.pr != "" {
			t.Fatalf("err %v pr %q", err, g.pr)
		}
	})
	t.Run("a closed pull request's branch is refused even when it holds this removal", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, existing: 9, state: "CLOSED", branchTaken: true, branchFiles: []forge.FilePatch{
			{Path: ".agents/skills/idle/SKILL.md", Status: "removed"}, {Path: ".agents/skills/idle/scripts/run.sh", Status: "removed"}}}
		if _, err := Open(t.Context(), g, "idle", 12, ""); !errors.Is(err, ErrBranchExists) {
			t.Fatalf("err %v", err)
		}
	})
	many := make([]forge.TreeEntry, maxFiles+1)
	for i := range many {
		many[i] = forge.TreeEntry{Path: fmt.Sprintf("f%03d.md", i), Type: "blob"}
	}
	for name, g := range map[string]*fakeGit{
		"a truncated tree":  {dir: "dddd", files: files, truncated: true},
		"too many files":    {dir: "dddd", files: many},
		"a submodule":       {dir: "dddd", files: append([]forge.TreeEntry{{Path: "vendor", Type: "commit"}}, files...)},
		"a symlinked skill": {parent: []forge.TreeEntry{{Path: "idle", Type: "blob", Mode: "120000"}}},
	} {
		t.Run(name+" is unsupported, and nothing is written", func(t *testing.T) {
			_, err := Open(t.Context(), g, "idle", 12, "")
			var u *UnsupportedError
			if !errors.As(err, &u) || g.deleted != nil {
				t.Fatalf("err %v deleted %v", err, g.deleted)
			}
			if name == "a symlinked skill" && !strings.Contains(u.Why, "not a directory") {
				t.Fatalf("why %q", u.Why)
			}
		})
	}
	t.Run("a skills directory without the name is not found", func(t *testing.T) {
		g := &fakeGit{parent: []forge.TreeEntry{{Path: "other", Type: "tree"}}}
		if _, err := Open(t.Context(), g, "idle", 12, ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("a pull request opened by a lost earlier answer is reused", func(t *testing.T) {
		g := &fakeGit{dir: "dddd", files: files, prExists: true}
		res, err := Open(t.Context(), g, "idle", 12, "")
		if err != nil || res.Created || res.Number != 9 {
			t.Fatalf("res %#v err %v", res, err)
		}
	})
}

func TestEvidence(t *testing.T) {
	body := "skill: remove idle\n\n## Goal\n\n> x\n\n## Evidence\n\nCollected by Maku.\n\n- a\n- b\n\n## Scope\n\nTouches"
	if got := Evidence(body); got != "Collected by Maku.\n\n- a\n- b" {
		t.Fatalf("Evidence = %q", got)
	}
	if Evidence("no section") != "" {
		t.Fatal("evidence from a body with no section")
	}
	if got := Evidence("x\n## Evidence\n" + strings.Repeat("a", 5000)); len(got) != maxEvidence {
		t.Fatalf("len %d, want the cap %d", len(got), maxEvidence)
	}
}
