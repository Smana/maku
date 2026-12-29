// SPDX-License-Identifier: Apache-2.0

package skillimport

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/skillscan"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

const (
	baseHead   = "1111111111111111111111111111111111111111"
	sourceSHA  = "abcdef0123456789abcdef0123456789abcdef01"
	writtenSHA = "5555555555555555555555555555555555555555"
)

type fakeGit struct {
	defaultBranch string
	exists        bool
	existingPR    int
	existingState string
	branchTaken   bool
	branchFiles   []forge.FilePatch
	prExists      bool

	written    []forge.SkillFile
	commitMsg  string
	branch     string
	prBase     string
	prHead     string
	prTitle    string
	prBody     string
	prNumber   int
	lookedBase string
}

func (f *fakeGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	b := f.defaultBranch
	if b == "" {
		b = "main"
	}
	return forge.RepositoryInfo{FullName: "acme/app", DefaultBranch: b, Visibility: "public"}, nil
}
func (f *fakeGit) DefaultBranchHead(context.Context) (string, error) { return baseHead, nil }
func (f *fakeGit) SubtreeSHA(_ context.Context, _, _ string) (string, bool, error) {
	if f.exists {
		return "eeee", true, nil
	}
	return "", false, nil
}
func (f *fakeGit) WriteFiles(_ context.Context, _ string, files []forge.SkillFile, message string) (string, error) {
	f.written = files
	f.commitMsg = message
	return writtenSHA, nil
}
func (f *fakeGit) CreateBranchAt(_ context.Context, branch, _ string) error {
	if f.branchTaken {
		return forge.ErrBranchExists
	}
	f.branch = branch
	return nil
}
func (f *fakeGit) ResolveRef(context.Context, string) (string, error) { return writtenSHA, nil }
func (f *fakeGit) CompareFiles(context.Context, string, string) ([]forge.FilePatch, error) {
	return f.branchFiles, nil
}
func (f *fakeGit) CreatePR(_ context.Context, base, head, title, body string, _ bool) (forge.PR, error) {
	if f.prExists {
		f.existingPR, f.existingState = 9, "OPEN"
		return forge.PR{}, forge.ErrPRExists
	}
	f.prBase, f.prHead, f.prTitle, f.prBody = base, head, title, body
	f.prNumber = 88
	return forge.PR{Number: 88, URL: "https://github.com/acme/app/pull/88", HeadSHA: writtenSHA}, nil
}
func (f *fakeGit) PullRequestForBranchInto(_ context.Context, _, base string) (int, error) {
	f.lookedBase = base
	return f.existingPR, nil
}
func (f *fakeGit) PullRequest(_ context.Context, n int) (forge.PR, error) {
	return forge.PR{Number: n, State: f.existingState, URL: "https://github.com/acme/app/pull/9", HeadSHA: writtenSHA}, nil
}

type fakeFetcher struct {
	skill skillsource.ImportedSkill
	err   error
}

func (f fakeFetcher) FetchSkill(context.Context, []config.TrustedSource, string, string, string, []string) (skillsource.ImportedSkill, error) {
	return f.skill, f.err
}

func sampleImported() skillsource.ImportedSkill {
	return skillsource.ImportedSkill{
		Repo:        "anthropics/skills",
		Path:        "skills/terraform-lint",
		Ref:         "v1.0",
		Commit:      sourceSHA,
		Name:        "terraform-lint",
		Description: "Run tflint on Terraform modules.",
		Roles:       []string{"implementer"},
		Files: []skillsource.ImportedFile{
			{
				Path: "SKILL.md",
				Content: []byte("---\nname: terraform-lint\ndescription: Run tflint on Terraform modules.\nmetadata:\n" +
					"  maku-roles: implementer\n  github-repo: anthropics/skills\n  github-path: skills/terraform-lint\n" +
					"  github-pinned: " + sourceSHA + "\n  github-tree-sha: " + sourceSHA + "\n---\n\n# Terraform lint\n"),
			},
			{
				Path:       "scripts/lint.sh",
				Content:    []byte("#!/usr/bin/env bash\ntflint\n"),
				Executable: true,
			},
		},
	}
}

func TestOpenHappyPathAndRefusals(t *testing.T) {
	srcs := []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills"}}
	req := Request{Repository: "anthropics/skills", Path: "skills/terraform-lint", Ref: "v1.0", Roles: []string{"implementer"}}

	t.Run("writes validated files under .agents/skills/<name>/ and opens PR pinned to commit SHA", func(t *testing.T) {
		g := &fakeGit{}
		res, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
		if err != nil || !res.Created || res.Number != 88 || res.Commit != sourceSHA || res.Name != "terraform-lint" {
			t.Fatalf("res %+v err %v", res, err)
		}
		if g.branch != "maku/skill-import-terraform-lint" || g.prBase != "main" || g.prTitle != "skills: import terraform-lint" {
			t.Fatalf("branch %q base %q title %q", g.branch, g.prBase, g.prTitle)
		}
		if len(g.written) != 2 || g.written[0].Path != ".agents/skills/terraform-lint/SKILL.md" ||
			g.written[1].Path != ".agents/skills/terraform-lint/scripts/lint.sh" {
			t.Fatalf("written = %+v", g.written)
		}
		if !strings.Contains(g.prBody, "anthropics/skills@"+sourceSHA+"/skills/terraform-lint") ||
			!strings.Contains(g.prBody, "Requested in #15") ||
			!strings.Contains(g.prBody, "SkillSpector") {
			t.Fatalf("unexpected PR body:\n%s", g.prBody)
		}
	})

	t.Run("refuses untrusted source without writing to target repo", func(t *testing.T) {
		g := &fakeGit{}
		_, err := Open(t.Context(), g, fakeFetcher{err: skillsource.ErrUntrusted}, srcs, req, 15)
		if !errors.Is(err, skillsource.ErrUntrusted) || len(g.written) != 0 || g.prTitle != "" {
			t.Fatalf("err %v written %d pr %q", err, len(g.written), g.prTitle)
		}
	})

	t.Run("refuses invalid skill without writing to target repo", func(t *testing.T) {
		g := &fakeGit{}
		_, err := Open(t.Context(), g, fakeFetcher{err: &skillsource.InvalidError{Refusal: skills.RefusedType}}, srcs, req, 15)
		var inv *skillsource.InvalidError
		if !errors.As(err, &inv) || inv.Refusal != skills.RefusedType || len(g.written) != 0 {
			t.Fatalf("err %v written %d", err, len(g.written))
		}
	})

	t.Run("refuses overwriting an existing skill on the default branch", func(t *testing.T) {
		g := &fakeGit{exists: true}
		_, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
		if !errors.Is(err, ErrAlreadyExists) || len(g.written) != 0 {
			t.Fatalf("err %v written %d", err, len(g.written))
		}
	})

	t.Run("reuses an already open import pull request", func(t *testing.T) {
		g := &fakeGit{existingPR: 9, existingState: "OPEN"}
		res, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
		if err != nil || res.Created || res.Number != 9 || len(g.written) != 0 {
			t.Fatalf("res %+v err %v written %d", res, err, len(g.written))
		}
	})

	t.Run("reuses leftover branch with no PR when it holds exact import files", func(t *testing.T) {
		g := &fakeGit{
			branchTaken: true,
			branchFiles: []forge.FilePatch{
				{Path: ".agents/skills/terraform-lint/SKILL.md", Status: "added"},
				{Path: ".agents/skills/terraform-lint/scripts/lint.sh", Status: "added"},
			},
		}
		res, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
		if err != nil || !res.Created || res.Number != 88 {
			t.Fatalf("res %+v err %v", res, err)
		}
	})

	t.Run("refuses leftover branch holding unrelated changes", func(t *testing.T) {
		g := &fakeGit{
			branchTaken: true,
			branchFiles: []forge.FilePatch{{Path: "README.md", Status: "modified"}},
		}
		_, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
		if !errors.Is(err, ErrBranchExists) || g.prTitle != "" {
			t.Fatalf("err %v pr %q", err, g.prTitle)
		}
	})
}

// scanForge adapts the PR opened by skillimport.Open to skillscan.Forge so we prove SkillSpector's
// watcher scans an imported skill PR through the normal .agents/skills/ path automatically.
type scanForge struct {
	pr    forge.PRSummary
	files []forge.SkillFile
	notes []string
}

func (s *scanForge) OpenPullRequests(context.Context) ([]forge.PRSummary, error) {
	return []forge.PRSummary{s.pr}, nil
}
func (s *scanForge) PullRequest(context.Context, int) (forge.PR, error) {
	return forge.PR{Number: s.pr.Number, HeadSHA: s.pr.HeadSHA}, nil
}
func (s *scanForge) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{FullName: "acme/app", DefaultBranch: "main"}, nil
}
func (s *scanForge) CompareFiles(context.Context, string, string) ([]forge.FilePatch, error) {
	out := make([]forge.FilePatch, 0, len(s.files))
	for _, f := range s.files {
		out = append(out, forge.FilePatch{Path: f.Path, Status: "added"})
	}
	return out, nil
}
func (s *scanForge) Tree(context.Context, string, bool) ([]forge.TreeEntry, bool, error) {
	out := make([]forge.TreeEntry, 0, len(s.files))
	for _, f := range s.files {
		out = append(out, forge.TreeEntry{Path: f.Path, Type: "blob", Mode: "100644", Size: int64(len(f.Content))})
	}
	return out, false, nil
}
func (s *scanForge) FileAtCommit(_ context.Context, _, p string) (forge.FileContent, bool, error) {
	for _, f := range s.files {
		if f.Path == p {
			return forge.FileContent{Bytes: f.Content}, true, nil
		}
	}
	return forge.FileContent{}, false, nil
}
func (s *scanForge) CommentWithID(_ context.Context, _ int, body string) (int64, error) {
	s.notes = append(s.notes, body)
	return int64(len(s.notes)), nil
}
func (s *scanForge) RecentComments(context.Context, int) ([]forge.Comment, error) { return nil, nil }
func (s *scanForge) BranchRules(context.Context, string) ([]forge.RequiredStatus, error) {
	return nil, nil
}

type scanMerger struct {
	state, ctxName, desc string
	onStatus             func()
}

func (m *scanMerger) CommitStatus(context.Context, string, string) (forge.Status, bool, error) {
	return forge.Status{}, false, nil
}
func (m *scanMerger) SetStatus(_ context.Context, _, state, statusContext, description, _ string) error {
	m.state, m.ctxName, m.desc = state, statusContext, description
	if m.onStatus != nil && state != "pending" {
		m.onStatus()
	}
	return nil
}

type recordingScanner struct {
	inputs []skillscan.Input
	cancel context.CancelFunc
}

func (r *recordingScanner) Scan(_ context.Context, in skillscan.Input) (skillscan.Report, *skillscan.Failure) {
	r.inputs = append(r.inputs, in)
	return skillscan.Report{Complete: true, Max: "NONE", Skills: []string{"terraform-lint"}}, nil
}

func TestImportedPRTriggersSkillSpectorScan(t *testing.T) {
	srcs := []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills"}}
	req := Request{Repository: "anthropics/skills", Path: "skills/terraform-lint", Ref: "v1.0", Roles: []string{"implementer"}}
	g := &fakeGit{}
	res, err := Open(t.Context(), g, fakeFetcher{skill: sampleImported()}, srcs, req, 15)
	if err != nil || !res.Created {
		t.Fatalf("Open: res=%+v err=%v", res, err)
	}
	sf := &scanForge{
		pr:    forge.PRSummary{Number: res.Number, HeadSHA: writtenSHA},
		files: g.written,
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sm := &scanMerger{onStatus: cancel}
	sc := &recordingScanner{cancel: cancel}
	w := &skillscan.Watcher{
		Clients:  func(string) (skillscan.Forge, skillscan.Merger, bool) { return sf, sm, true },
		Required: func([]forge.RequiredStatus) (bool, error) { return true, nil },
		Repos: func() []config.Repository {
			return []config.Repository{{Name: "acme/app", Merge: config.Merge{MergerLogin: "maku-merger[bot]"}}}
		},
		FactoryLogin: func() string { return "maku-factory[bot]" },
		Runner:       sc,
		Now:          time.Now,
		Log:          slog.New(slog.DiscardHandler),
	}
	if err := w.Start(ctx); err != nil {
		t.Fatalf("Watcher.Start: %v", err)
	}
	if len(sc.inputs) != 1 {
		t.Fatalf("SkillSpector scanned %d times, want 1", len(sc.inputs))
	}
	if _, ok := sc.inputs[0].Files["terraform-lint/SKILL.md"]; !ok {
		t.Fatalf("scanned files = %v, want terraform-lint/SKILL.md", sc.inputs[0].Files)
	}
	if _, ok := sc.inputs[0].Files["terraform-lint/scripts/lint.sh"]; !ok {
		t.Fatalf("scanned files = %v, want terraform-lint/scripts/lint.sh", sc.inputs[0].Files)
	}
	if sm.ctxName != skillscan.StatusContext || sm.state != "success" {
		t.Fatalf("status = (%q, %q), want (%q, success)", sm.ctxName, sm.state, skillscan.StatusContext)
	}
}
