// SPDX-License-Identifier: Apache-2.0

package rulebook

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-github/v92/github"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/redact"
)

// fakeGit is a repository: its branches' files, and at most one pull request.
type fakeGit struct {
	files       map[string]map[string]string // branch, path, text
	links       map[string]bool
	pr          forge.PR
	conflicts   int
	branchRaces int
	writes      int
}

var errConflict = &github.ErrorResponse{Response: &http.Response{StatusCode: http.StatusConflict, Request: &http.Request{}}}

func repo(files map[string]string) *fakeGit {
	return &fakeGit{files: map[string]map[string]string{"main": files}, links: map[string]bool{}}
}

func (f *fakeGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{DefaultBranch: "main"}, nil
}

func (f *fakeGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	if f.links[path] {
		return "", "", false, forge.ErrNotAFile
	}
	text, ok := f.files[ref][path]
	return text, "blob:" + text, ok, nil
}

func (f *fakeGit) CreateBranch(_ context.Context, branch, base string) error {
	if f.branchRaces > 0 {
		f.branchRaces--
		return forge.ErrBranchExists
	}
	if _, ok := f.files[branch]; ok {
		return forge.ErrBranchExists
	}
	f.files[branch] = map[string]string{}
	for p, t := range f.files[base] {
		f.files[branch][p] = t
	}
	return nil
}

func (f *fakeGit) DeleteBranch(_ context.Context, branch string) error {
	delete(f.files, branch)
	return nil
}

func (f *fakeGit) UpdateFile(_ context.Context, path, branch, _ string, content []byte, _ string) error {
	if f.conflicts > 0 {
		f.conflicts--
		return errConflict
	}
	f.writes++
	f.files[branch][path] = string(content)
	return nil
}

func (f *fakeGit) CreatePR(_ context.Context, _, _, title, body string, _ bool) (forge.PR, error) {
	f.pr = forge.PR{Number: 57, URL: "https://github.com/o/r/pull/57", State: "OPEN", Title: title, Body: body}
	return f.pr, nil
}

func (f *fakeGit) EditPR(_ context.Context, _ int, title, body string) (forge.PR, error) {
	f.pr.Title, f.pr.Body = title, body
	return f.pr, nil
}

func (f *fakeGit) PullRequestForBranchInto(context.Context, string, string) (int, error) {
	return f.pr.Number, nil
}

func (f *fakeGit) PullRequest(context.Context, int) (forge.PR, error) { return f.pr, nil }

func service(t *testing.T, git *fakeGit) *Service {
	t.Helper()
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Git: func(string) (Git, bool) { return git, git != nil }, Redact: red}
}

func TestProposePicksTheFile(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		links []string
		want  string
		note  bool
		err   error
	}{
		"AGENTS.md":                        {files: map[string]string{"AGENTS.md": "# A\n"}, want: "AGENTS.md"},
		"both: AGENTS.md, and a note":      {files: map[string]string{"AGENTS.md": "# A\n", "CLAUDE.md": "# C\n"}, want: "AGENTS.md", note: true},
		"CLAUDE.md imports it: no note":    {files: map[string]string{"AGENTS.md": "# A\n", "CLAUDE.md": "@AGENTS.md\n"}, want: "AGENTS.md"},
		"CLAUDE.md is a link: no note":     {files: map[string]string{"AGENTS.md": "# A\n"}, links: []string{"CLAUDE.md"}, want: "AGENTS.md"},
		"CLAUDE.md alone":                  {files: map[string]string{"CLAUDE.md": "# C\n"}, want: "CLAUDE.md"},
		"AGENTS.md is a link to CLAUDE.md": {files: map[string]string{"CLAUDE.md": "# C\n"}, links: []string{"AGENTS.md"}, want: "CLAUDE.md"},
		"neither: a new AGENTS.md":         {files: map[string]string{}, want: "AGENTS.md"},
		"links only":                       {files: map[string]string{}, links: []string{"AGENTS.md", "CLAUDE.md"}, err: ErrLinked},
		"AGENTS.md link alone":             {files: map[string]string{}, links: []string{"AGENTS.md"}, err: ErrLinked},
		"CLAUDE.md link alone":             {files: map[string]string{}, links: []string{"CLAUDE.md"}, err: ErrLinked},
	} {
		t.Run(name, func(t *testing.T) {
			git := repo(tc.files)
			for _, l := range tc.links {
				git.links[l] = true
			}
			res, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "Run it.", Ref: 7})
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				code, msg, known := Explain(err)
				if !known || code != "guidance_linked" {
					t.Fatalf("Explain(%v) = (%q, %q, %v)", err, code, msg, known)
				}
				switch len(tc.links) {
				case 1:
					other := "CLAUDE.md"
					if tc.links[0] == other {
						other = "AGENTS.md"
					}
					if !strings.Contains(msg, tc.links[0]+" is a link") || strings.Contains(msg, other) {
						t.Fatalf("single-link message = %q, want only %s", msg, tc.links[0])
					}
				case 2:
					if !strings.Contains(msg, "AGENTS.md and CLAUDE.md are links") {
						t.Fatalf("both-links message = %q", msg)
					}
				}
				return
			}
			if res.Status != Proposed || res.File != tc.want || res.Number != 57 {
				t.Fatalf("res = %+v", res)
			}
			if got := git.files[Branch][tc.want]; !strings.HasSuffix(got, "- Run it. (#7)\n") {
				t.Fatalf("%s = %q", tc.want, got)
			}
			if got := strings.Contains(git.pr.Body, "@AGENTS.md"); got != tc.note {
				t.Fatalf("note = %v, body %q", got, git.pr.Body)
			}
		})
	}
}

func TestProposeExtendsTheOpenPullRequest(t *testing.T) {
	git := repo(map[string]string{"AGENTS.md": "# A\n"})
	s := service(t, git)
	for _, text := range []string{"One.", "Two."} {
		if _, err := s.Propose(t.Context(), "o/r", Rule{Text: text, Source: "https://github.com/o/r/pull/3"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := git.files[Branch]["AGENTS.md"]; !strings.HasSuffix(got, "- One.\n- Two.\n") {
		t.Fatalf("AGENTS.md = %q", got)
	}
	one, two, end := strings.Index(git.pr.Body, "- One."), strings.Index(git.pr.Body, "- Two."), strings.Index(git.pr.Body, listEnd)
	if one < 0 || two < one || end < two {
		t.Fatalf("body = %q", git.pr.Body)
	}
}

func TestProposeTwiceWritesOnce(t *testing.T) {
	git := repo(map[string]string{"AGENTS.md": "# A\n"})
	s := service(t, git)
	want := []string{Proposed, AlreadyProposed}
	for _, status := range want {
		res, err := s.Propose(t.Context(), "o/r", Rule{Text: "One.", Ref: 7})
		if err != nil || res.Status != status || res.Number != 57 {
			t.Fatalf("res = %+v, err %v, want %s", res, err, status)
		}
	}
	git.files["main"], git.pr.State = git.files[Branch], "MERGED"
	res, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."})
	if err != nil || res.Status != AlreadyMerged || res.Number != 0 {
		t.Fatalf("res = %+v, err %v", res, err)
	}
	if git.writes != 1 {
		t.Fatalf("writes = %d", git.writes)
	}
}

func TestProposeStartsAgainFromTheDefaultBranchAfterAMerge(t *testing.T) {
	git := repo(map[string]string{"AGENTS.md": "# New\n"})
	git.files[Branch] = map[string]string{"AGENTS.md": "# Old\n"}
	git.pr = forge.PR{Number: 40, State: "MERGED"}
	res, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "One."})
	if err != nil || res.Number != 57 || !strings.HasPrefix(git.files[Branch]["AGENTS.md"], "# New\n") {
		t.Fatalf("res = %+v, err %v, file %q", res, err, git.files[Branch]["AGENTS.md"])
	}
}

func TestProposeRetriesAConflictOnce(t *testing.T) {
	for conflicts, want := range map[int]error{1: nil, 2: ErrBusy} {
		git := repo(map[string]string{"AGENTS.md": "# A\n"})
		git.conflicts = conflicts
		if _, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, want) {
			t.Fatalf("%d conflicts: err = %v, want %v", conflicts, err, want)
		}
	}
}

func TestProposeRetriesBranchExistsOnce(t *testing.T) {
	for races, want := range map[int]error{1: nil, 2: ErrBusy} {
		git := repo(map[string]string{"AGENTS.md": "# A\n"})
		git.branchRaces = races
		s := service(t, git)
		if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, want) {
			t.Fatalf("%d branch races: err = %v, want %v", races, err, want)
		}
		if len(s.locks) != 0 {
			t.Fatalf("locks leaked: %v", s.locks)
		}
	}
}

func TestProposeRefusesBeforeItWrites(t *testing.T) {
	git := repo(map[string]string{"AGENTS.md": strings.Repeat("a", MaxFileBytes)})
	s := service(t, git)
	var large *FileTooLargeError
	if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.As(err, &large) || large.File != "AGENTS.md" {
		t.Fatalf("err = %v, want FileTooLargeError", err)
	}
	var refused *RefusedError
	if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "# One"}); !errors.As(err, &refused) || refused.Code != TextHasMarkup {
		t.Fatalf("err = %v, want text_has_markup", err)
	}
	if _, ok := git.files[Branch]; ok || git.writes != 0 {
		t.Fatal("a refused rule wrote to the repository")
	}
	if _, err := service(t, nil).Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, ErrNoConnection) {
		t.Fatalf("err = %v, want ErrNoConnection", err)
	}
}

func TestProposeWithReplacesUnhelpfulAndRendersAnonymousEvidence(t *testing.T) {
	text := "# A\n"
	var existing []string
	for _, c := range "abcde" {
		r := strings.Repeat(string(c), 400)
		existing = append(existing, r)
		text, _ = add(text, r, 0)
	}
	git := repo(map[string]string{"AGENTS.md": text})
	s := service(t, git)
	res, err := s.ProposeWith(t.Context(), "o/r", Rule{
		Text:     "Keep pull request diffs small.",
		Evidence: "3 tasks in the last 30 days were hard to review. Affected tasks:\n  - https://rooms.example.com/r/aaaaaaaa",
	}, ProposeOptions{ReplaceFirst: []string{existing[2]}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != Proposed || len(res.Removed) != 1 || res.Removed[0] != existing[2] {
		t.Fatalf("res = %+v", res)
	}
	if has(git.files[Branch]["AGENTS.md"], existing[2]) || !has(git.files[Branch]["AGENTS.md"], existing[0]) {
		t.Fatal("expected unhelpful rule c to be replaced before oldest rule a")
	}
	for _, want := range []string{
		"3 tasks in the last 30 days were hard to review.",
		"https://rooms.example.com/r/aaaaaaaa",
		"Removes a rule that did not help",
	} {
		if !strings.Contains(git.pr.Body, want) {
			t.Errorf("PR body missing %q:\n%s", want, git.pr.Body)
		}
	}
	if strings.Contains(git.pr.Body, "where it was taught") {
		t.Errorf("anonymous rule PR should not include 'where it was taught':\n%s", git.pr.Body)
	}
}
