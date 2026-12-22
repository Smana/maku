// SPDX-License-Identifier: Apache-2.0

package codify

import (
	"cmp"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/steering"
)

type fakeGit struct {
	notePath    string
	raw, blob   string
	found       bool
	branchFiles map[string]struct {
		raw, blob string
		found     bool
	}
	openPR       int
	pr           forge.PR
	branchErr    error
	createdBase  string
	createdHead  string
	updatedPath  string
	updatedBr    string
	updatedMsg   string
	updatedBody  []byte
	updatedBlob  string
	prBase       string
	prHead       string
	prTitle      string
	prBody       string
	prDraft      bool
	createCalls  int
	updateCalls  int
	branchCalls  int
	pullReqCalls int
}

var _ promote.Git = (*fakeGit)(nil)

func (f *fakeGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	if bf, ok := f.branchFiles[ref+":"+path]; ok {
		return bf.raw, bf.blob, bf.found, nil
	}
	if path != cmp.Or(f.notePath, ".github/agent-factory/steering/docs.md") {
		return "", "", false, nil
	}
	return f.raw, f.blob, f.found, nil
}

func (f *fakeGit) CreateBranch(_ context.Context, branch, base string) error {
	f.branchCalls++
	f.createdHead = branch
	f.createdBase = base
	return f.branchErr
}

func (f *fakeGit) UpdateFile(_ context.Context, path, branch, message string, content []byte, blob string) error {
	f.updateCalls++
	f.updatedPath = path
	f.updatedBr = branch
	f.updatedMsg = message
	f.updatedBody = content
	f.updatedBlob = blob
	return nil
}

func (f *fakeGit) CreatePR(_ context.Context, base, head, title, body string, draft bool) (forge.PR, error) {
	f.createCalls++
	f.prBase, f.prHead, f.prTitle, f.prBody, f.prDraft = base, head, title, body, draft
	return forge.PR{Number: 91, URL: "https://github.com/Smana/maku/pull/91", State: "OPEN"}, nil
}

func (f *fakeGit) PullRequestForBranch(_ context.Context, _ string) (int, error) {
	return f.openPR, nil
}

func (f *fakeGit) PullRequest(_ context.Context, number int) (forge.PR, error) {
	f.pullReqCalls++
	pr := f.pr
	if pr.Number == 0 {
		pr.Number = number
	}
	if pr.URL == "" {
		pr.URL = "https://github.com/Smana/maku/pull/91"
	}
	return pr, nil
}

func TestAppendLessonAddsToVerify(t *testing.T) {
	existing := "# Steering: docs\n\n## Verify\n- `task docs` (CI: validate)\n\n## Write\n- Short sentences.\n"
	got, err := appendLesson(existing, "docs", "L-12", "Run task links before handoff.")
	if err != nil {
		t.Fatalf("appendLesson: %v", err)
	}
	want := "# Steering: docs\n\n## Verify\n- `task docs` (CI: validate)\n- Run task links before handoff. (codified from L-12)\n\n## Write\n- Short sentences.\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if err := steering.Validate(got); err != nil {
		t.Fatalf("steering.Validate: %v", err)
	}

	withoutVerify := "# Steering: docs\n\n## Write\n- Short sentences.\n"
	gotNoVerify, err := appendLesson(withoutVerify, "docs", "L-13", "Check links.")
	if err != nil {
		t.Fatalf("appendLesson without Verify: %v", err)
	}
	if !strings.Contains(gotNoVerify, "## Verify\n- Check links. (codified from L-13)\n") {
		t.Fatalf("missing ## Verify module:\n%s", gotNoVerify)
	}
	if err := steering.Validate(gotNoVerify); err != nil {
		t.Fatalf("steering.Validate without Verify: %v", err)
	}
}

func TestAppendLessonCreatesTheNote(t *testing.T) {
	got, err := appendLesson("", "docs", "L-12", "Run `task chart:check` before handoff.")
	if err != nil {
		t.Fatalf("appendLesson: %v", err)
	}
	want := "# Steering: docs\n\n## Verify\n- Run `task chart:check` before handoff. (codified from L-12)\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	if err := steering.Validate(got); err != nil {
		t.Fatalf("steering.Validate: %v", err)
	}
}

func TestCodifyRefusesOverTheLimit(t *testing.T) {
	prefix := "# Steering: docs\n\n## Verify\n- "
	current := prefix + strings.Repeat("a", 1990-len(prefix)-1) + "\n"
	if len(current) != 1990 {
		t.Fatalf("current len = %d, want 1990", len(current))
	}
	// 1990 + "\n" already present? Adding "- " (2) + 57 + " (codified from L-12)" (21) + "\n" (1) = +81 => 2071.
	text := "Run task chart:check before handoff when a chart changes." // 57 bytes
	if len(text) != 57 {
		t.Fatalf("text len = %d, want 57", len(text))
	}
	git := &fakeGit{raw: current, blob: "blob1", found: true}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	_, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", text)
	var tooLarge ErrTooLarge
	if !errors.As(err, &tooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if tooLarge.Current != 1990 || tooLarge.Resulting != 2071 {
		t.Fatalf("tooLarge = %+v, want {Current:1990 Resulting:2071}", tooLarge)
	}
	if git.branchCalls != 0 || git.updateCalls != 0 || git.createCalls != 0 {
		t.Fatalf("mutated git despite refusal: branch=%d update=%d create=%d", git.branchCalls, git.updateCalls, git.createCalls)
	}
}

func TestCodifyRefusesWithoutClass(t *testing.T) {
	git := &fakeGit{}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	if _, err := svc.Open(t.Context(), "Smana/maku", "", "L-12", "Run checks."); !errors.Is(err, ErrNoClass) {
		t.Fatalf("empty class err = %v, want ErrNoClass", err)
	}
	if _, err := svc.Open(t.Context(), "Smana/maku", "../escape", "L-12", "Run checks."); !errors.Is(err, ErrInvalidNote) {
		t.Fatalf("bad class err = %v, want ErrInvalidNote", err)
	}
	if git.branchCalls != 0 || git.createCalls != 0 {
		t.Fatalf("git called despite refusal")
	}
}

func TestCodifyReusesAnOpenPR(t *testing.T) {
	git := &fakeGit{
		raw:    "# Steering: docs\n\n## Verify\n- Existing\n",
		blob:   "blob1",
		found:  true,
		openPR: 42,
		pr:     forge.PR{Number: 42, URL: "https://github.com/Smana/maku/pull/42", State: "OPEN"},
	}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	res, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", "Run checks.")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if res.Number != 42 || res.URL != "https://github.com/Smana/maku/pull/42" || res.Created {
		t.Fatalf("res = %+v, want Number=42 Created=false", res)
	}
	if git.branchCalls != 0 || git.updateCalls != 0 || git.createCalls != 0 {
		t.Fatalf("expected no mutations when PR exists: branch=%d update=%d create=%d", git.branchCalls, git.updateCalls, git.createCalls)
	}
}

func TestCodifyOpensNewPRAndNotesCreation(t *testing.T) {
	git := &fakeGit{found: false}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	res, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", "Run `task docs` before merge.", Meta{
		Source:      "https://github.com/Smana/maku/pull/5#issuecomment-99",
		RecallCount: 14,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !res.Created || res.Number != 91 || res.URL == "" {
		t.Fatalf("res = %+v", res)
	}
	if git.createdHead != "maku/codify-docs-L-12" || git.createdBase != "main" {
		t.Fatalf("branch = %q base = %q", git.createdHead, git.createdBase)
	}
	if git.updatedPath != ".github/maku/steering/docs.md" || git.updatedBlob != "" {
		t.Fatalf("updatedPath = %q blob = %q", git.updatedPath, git.updatedBlob)
	}
	if git.prTitle != "steering(docs): codify lesson L-12" || git.prDraft {
		t.Fatalf("title = %q draft = %v", git.prTitle, git.prDraft)
	}
	for _, want := range []string{
		"L-12",
		"https://github.com/Smana/maku/pull/5#issuecomment-99",
		"14",
		"Creates `.github/maku/steering/docs.md`",
		"never merges it",
	} {
		if !strings.Contains(git.prBody, want) {
			t.Errorf("PR body missing %q:\n%s", want, git.prBody)
		}
	}
}

func TestCodifyOpensNewPRWhenPreviousWasClosed(t *testing.T) {
	git := &fakeGit{
		raw:       "# Steering: docs\n\n## Verify\n- Existing\n",
		blob:      "main-blob",
		found:     true,
		openPR:    42,
		pr:        forge.PR{Number: 42, URL: "https://github.com/Smana/maku/pull/42", State: "CLOSED"},
		branchErr: forge.ErrBranchExists,
		branchFiles: map[string]struct {
			raw, blob string
			found     bool
		}{
			"maku/codify-docs-L-12:.github/agent-factory/steering/docs.md": {raw: "old", blob: "branch-blob", found: true},
		},
	}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	res, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", "Run checks.")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !res.Created || res.Number != 91 || git.updatedBlob != "branch-blob" {
		t.Fatalf("res=%+v updatedBlob=%q", res, git.updatedBlob)
	}
}

func TestCodifyRefusesInvalidExistingNote(t *testing.T) {
	// Three non-Verify modules leave no room to add ## Verify without exceeding MaxModules (3).
	raw := "# Steering: docs\n\n## A\n- 1\n\n## B\n- 2\n\n## C\n- 3\n"
	git := &fakeGit{raw: raw, blob: "blob1", found: true}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}

	if _, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", "Run checks."); !errors.Is(err, ErrInvalidNote) {
		t.Fatalf("err = %v, want ErrInvalidNote", err)
	}
}

func TestFactoryNeverMerges(t *testing.T) {
	// Compile-time check: Service and Watcher accept promote.Git, which has no merge method.
	var g promote.Git = &fakeGit{}
	_ = g

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(p, "merger") {
				t.Fatalf("%s imports forbidden merger package %q", name, p)
			}
		}
		full, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse full %s: %v", name, err)
		}
		ast.Inspect(full, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				switch sel.Sel.Name {
				case "Merge", "EnableAutoMerge", "DisableAutoMerge", "RevertPR", "Reverter", "Merger":
					t.Fatalf("%s references forbidden merge method/type %q", name, sel.Sel.Name)
				}
			}
			return true
		})
	}
}

// tracked is fakeGit with the repository reads *forge.GitHub has: a default branch other than main.
type tracked struct {
	*fakeGit
	lookedUp string
}

func (t *tracked) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{FullName: "Smana/maku", DefaultBranch: "trunk", Visibility: "public"}, nil
}

func (t *tracked) PullRequestForBranchInto(_ context.Context, _, base string) (int, error) {
	t.lookedUp = base
	return t.openPR, nil
}

func TestCodifyTargetsTheDefaultBranch(t *testing.T) {
	git := &tracked{fakeGit: &fakeGit{}}
	svc := &Service{Git: func(string) (promote.Git, bool) { return git, true }}
	if _, err := svc.Open(t.Context(), "Smana/maku", "docs", "L-12", "Run `task docs` before merge."); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if git.createdBase != "trunk" || git.prBase != "trunk" || git.lookedUp != "trunk" {
		t.Fatalf("branch base %q, pull request base %q, lookup %q; want trunk", git.createdBase, git.prBase, git.lookedUp)
	}
}
