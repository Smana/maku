# Rules Live in the Repository Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Teaching opens a pull request that adds one line to `AGENTS.md`, skills move to the repository page, and the lesson store goes.

**Architecture:** One new package, `internal/factory/rulebook`, writes the file and owns the branch `maku/rules`. Three doors lead to it: a GitHub comment (the reconciler), a room and the CLI (the broker, then the factory's `POST /v1/rules`). The web UI's Skills tab moves unchanged to `/policies/<owner>/<name>?tab=skills`. The removal comes last, in two releases, so a rollback always finds its tables.

**Tech Stack:** Go 1.27 (stdlib `testing`), TypeScript with no framework (vitest, esbuild), Helm, Postgres migrations with Atlas.

**Spec:** [Rules live in the repository](../specs/2026-12-27-rules-live-in-the-repository-design.md)

## Global Constraints

- A rule is one line of plain text, 1 to 500 bytes. No heading, HTML comment, code fence or detected secret. With no secret scanner, refuse.
- The section `## Rules taught in Maku` holds at most 2 KiB, one in one out, oldest first. A file over 32 KiB is refused.
- One open pull request per repository, on `maku/rules`. The factory opens it and never merges it. Repositories with `agent-branches` and `agent-merge` rulesets must add `refs/heads/maku/rules` to `agent-merge`'s `ref_name.include`, then exclude it from `agent-branches`'s `ref_name.exclude`, and mirror both in `.github/rulesets/`.
- Write access to the repository is enough to teach, on all three gestures, and the factory checks it again. Under `human.mode: local`, the unsponsored local operator uses the broker's factory token (`system:broker`), admitted on `POST /v1/rules` only when listed in `api.systemRepositories`.
- Every answer carries one sentence, `message`, built in one place. No caller supplies a link that ends in the pull request.
- Broker text enters the page as text, never as HTML.
- Every commit that changes `web/src` also commits the built bundle: run `npm run build` in `web/`, then `git add internal/humanapi/ui/dist`. The diffs below leave it out.
- Only one web pull request merges at a time, because each one rebuilds the bundle.
- `task check` passes before every pull request. It needs Docker for `internal/store`.
- Commits and pull requests are in English, with no co-author and no "Generated with" line.

## Verified before planning

Tasks 1 to 7 were originally built as one commit each on `d764b906`, and their base diffs come from those commits. **Review edits were applied afterward** to Tasks 1, 2, 4, 5, 6 and 7 (per-repository lock + `ErrBranchExists` retry + single-link error wording, `human.mode: local` broker-token teaching, top-level `maku teach`/`maku skills`/`maku skill` commands, room byte counter, **Repositories** nav rename + `/policies` index fallback). Re-run compile and tests for those tasks when implementing (Task 3 imports Task 1's `rulebook`, so it also re-runs with PR A). Tasks 8 to 14 were **not built**: they are written from a map of every reference to lessons in the code.

| Checked | Result |
|---|---|
| `go build ./...`, pre-edit snapshot of Tasks 1 to 4 | Clean (re-run after edits to Tasks 1, 2, 4) |
| `go vet` on `internal/{factory/...,humanapi,app,maku,runrequest}`, pre-edit snapshot of Task 6 | Clean (re-run after edits to Tasks 1, 2, 4, 5, 6) |
| `rulebook`, `factory/api`, `runrequest`, `forge`, `narrate`, `maku`, the rule tests of `reconciler` and `app`, pre-edit snapshot | Pass (re-run after edits to Tasks 1, 2, 4, 5) |
| `go test ./internal/humanapi`, pre-edit snapshot of Task 7 | Pass (re-run after edits to Tasks 4, 7) |
| `npx tsc --noEmit` and `npx vitest run`, pre-edit snapshot of Task 7 | Clean; 2749 passed, 9 skipped (re-run after edits to Tasks 6, 7) |
| **Not run** | Any test on the post-review edits to Tasks 1, 2, 4, 5, 6, 7; `task check` as a whole; `internal/store`; the bundle build; a browser; a real pull request on GitHub; any cluster |

## Pull requests

| PR | Branch | Title | Tasks | Needs |
|---|---|---|---|---|
| A | `feat/rules-by-pull-request` | `feat!: teaching a rule opens a pull request on AGENTS.md` | 1 to 6 | #1184 merged |
| B | `feat/skills-on-the-repository-page` | `feat(web)!: skills move to the repository page` | 7 | A |
| C | `feat/remove-lessons` | `feat!: remove repository lessons` | 8 to 13 | B |
| D | `feat/drop-lesson-tables` | `feat(store)!: drop the lesson tables` | 14 | C **released**, one minor version earlier |

A, B and C belong in the same release: between them, lessons already taught still reach runs, but no page lists them.

## Requirements → Task

| Spec | Task |
|---|---|
| L1, L2, L3, L4 | 1 |
| L5 | 2 (room, CLI), 3 (GitHub) |
| L6 | 1 (the sentence), 3, 5, 6 |
| L7 | 2, 4 |
| L8 | 5 (CLI names), 8 to 13 |
| L9 | 7 |
| L10 | 12 (setting), 13 (upgrade note, rulesets), 14 (tables) |

---

## Pull request A: teaching opens a pull request

### Task 1: The rule book

**Files:**

- Create: `internal/factory/rulebook/{section,text,rulebook,explain}.go`
- Modify: `internal/factory/forge/policychange.go`
- Test: `internal/factory/rulebook/{section,rulebook}_test.go`

**Interfaces:**

- Consumes: the forge's file, branch and pull request methods (`*forge.GitHub` implements `rulebook.Git`), `redact.Redactor`.
- Produces:
  - `(*Service) Propose(ctx context.Context, repository string, rule Rule) (Result, error)`, with `Rule{Text, Source, Ref}` and `Result{Status, File, Text, Number, URL, Removed}`. `Status` is `proposed`, `already_proposed` or `already_merged`.
  - `(Result) Sentence() string`, L6's one sentence.
  - `Explain(err error) (code, message string, known bool)`, a refusal's words.
  - `LinkedError{Files []string}` (unwraps to `ErrLinked`), naming only the linked file(s) when one or both guidance files are symlinks.
  - `forge.IsConflict(err error) bool`.

> **Ruleset prerequisite:** Repositories enforcing Maku's `agent-branches` (`~ALL` excluding `agent/**`, `main`, `revert-*`, `maku/codify-*`, `factory/promote-*`) and `agent-merge` rulesets reject `refs/heads/maku/rules` with HTTP 422 until allowed. Update them in safe order: (1) add `refs/heads/maku/rules` to `agent-merge` `ref_name.include`, (2) add `refs/heads/maku/rules` to `agent-branches` `ref_name.exclude`, and (3) mirror both in `.github/rulesets/`. See Task 13 (`operate/upgrading.md#lessons-removed` and `install/github-apps.md`).

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/factory/rulebook/rulebook_test.go b/internal/factory/rulebook/rulebook_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/rulebook_test.go
@@ -0,0 +1,251 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package rulebook
+
+import (
+	"context"
+	"errors"
+	"net/http"
+	"strings"
+	"testing"
+
+	"github.com/google/go-github/v92/github"
+
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/redact"
+)
+
+// fakeGit is a repository: its branches' files, and at most one pull request.
+type fakeGit struct {
+	files       map[string]map[string]string // branch, path, text
+	links       map[string]bool
+	pr          forge.PR
+	conflicts   int
+	branchRaces int
+	writes      int
+}
+
+var errConflict = &github.ErrorResponse{Response: &http.Response{StatusCode: http.StatusConflict, Request: &http.Request{}}}
+
+func repo(files map[string]string) *fakeGit {
+	return &fakeGit{files: map[string]map[string]string{"main": files}, links: map[string]bool{}}
+}
+
+func (f *fakeGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
+	return forge.RepositoryInfo{DefaultBranch: "main"}, nil
+}
+
+func (f *fakeGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
+	if f.links[path] {
+		return "", "", false, forge.ErrNotAFile
+	}
+	text, ok := f.files[ref][path]
+	return text, "blob:" + text, ok, nil
+}
+
+func (f *fakeGit) CreateBranch(_ context.Context, branch, base string) error {
+	if f.branchRaces > 0 {
+		f.branchRaces--
+		return forge.ErrBranchExists
+	}
+	if _, ok := f.files[branch]; ok {
+		return forge.ErrBranchExists
+	}
+	f.files[branch] = map[string]string{}
+	for p, t := range f.files[base] {
+		f.files[branch][p] = t
+	}
+	return nil
+}
+
+func (f *fakeGit) DeleteBranch(_ context.Context, branch string) error {
+	delete(f.files, branch)
+	return nil
+}
+
+func (f *fakeGit) UpdateFile(_ context.Context, path, branch, _ string, content []byte, _ string) error {
+	if f.conflicts > 0 {
+		f.conflicts--
+		return errConflict
+	}
+	f.writes++
+	f.files[branch][path] = string(content)
+	return nil
+}
+
+func (f *fakeGit) CreatePR(_ context.Context, _, _, title, body string, _ bool) (forge.PR, error) {
+	f.pr = forge.PR{Number: 57, URL: "https://github.com/o/r/pull/57", State: "OPEN", Title: title, Body: body}
+	return f.pr, nil
+}
+
+func (f *fakeGit) EditPR(_ context.Context, _ int, title, body string) (forge.PR, error) {
+	f.pr.Title, f.pr.Body = title, body
+	return f.pr, nil
+}
+
+func (f *fakeGit) PullRequestForBranchInto(context.Context, string, string) (int, error) {
+	return f.pr.Number, nil
+}
+
+func (f *fakeGit) PullRequest(context.Context, int) (forge.PR, error) { return f.pr, nil }
+
+func service(t *testing.T, git *fakeGit) *Service {
+	t.Helper()
+	red, err := redact.New()
+	if err != nil {
+		t.Fatal(err)
+	}
+	return &Service{Git: func(string) (Git, bool) { return git, git != nil }, Redact: red}
+}
+
+func TestProposePicksTheFile(t *testing.T) {
+	for name, tc := range map[string]struct {
+		files map[string]string
+		links []string
+		want  string
+		note  bool
+		err   error
+	}{
+		"AGENTS.md":                        {files: map[string]string{"AGENTS.md": "# A\n"}, want: "AGENTS.md"},
+		"both: AGENTS.md, and a note":      {files: map[string]string{"AGENTS.md": "# A\n", "CLAUDE.md": "# C\n"}, want: "AGENTS.md", note: true},
+		"CLAUDE.md imports it: no note":    {files: map[string]string{"AGENTS.md": "# A\n", "CLAUDE.md": "@AGENTS.md\n"}, want: "AGENTS.md"},
+		"CLAUDE.md is a link: no note":     {files: map[string]string{"AGENTS.md": "# A\n"}, links: []string{"CLAUDE.md"}, want: "AGENTS.md"},
+		"CLAUDE.md alone":                  {files: map[string]string{"CLAUDE.md": "# C\n"}, want: "CLAUDE.md"},
+		"AGENTS.md is a link to CLAUDE.md": {files: map[string]string{"CLAUDE.md": "# C\n"}, links: []string{"AGENTS.md"}, want: "CLAUDE.md"},
+		"neither: a new AGENTS.md":         {files: map[string]string{}, want: "AGENTS.md"},
+		"links only":                       {files: map[string]string{}, links: []string{"AGENTS.md", "CLAUDE.md"}, err: ErrLinked},
+		"AGENTS.md link alone":             {files: map[string]string{}, links: []string{"AGENTS.md"}, err: ErrLinked},
+		"CLAUDE.md link alone":             {files: map[string]string{}, links: []string{"CLAUDE.md"}, err: ErrLinked},
+	} {
+		t.Run(name, func(t *testing.T) {
+			git := repo(tc.files)
+			for _, l := range tc.links {
+				git.links[l] = true
+			}
+			res, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "Run it.", Ref: 7})
+			if !errors.Is(err, tc.err) {
+				t.Fatalf("err = %v, want %v", err, tc.err)
+			}
+			if tc.err != nil {
+				code, msg, known := Explain(err)
+				if !known || code != "guidance_linked" {
+					t.Fatalf("Explain(%v) = (%q, %q, %v)", err, code, msg, known)
+				}
+				switch len(tc.links) {
+				case 1:
+					other := "CLAUDE.md"
+					if tc.links[0] == other {
+						other = "AGENTS.md"
+					}
+					if !strings.Contains(msg, tc.links[0]+" is a link") || strings.Contains(msg, other) {
+						t.Fatalf("single-link message = %q, want only %s", msg, tc.links[0])
+					}
+				case 2:
+					if !strings.Contains(msg, "AGENTS.md and CLAUDE.md are links") {
+						t.Fatalf("both-links message = %q", msg)
+					}
+				}
+				return
+			}
+			if res.Status != Proposed || res.File != tc.want || res.Number != 57 {
+				t.Fatalf("res = %+v", res)
+			}
+			if got := git.files[Branch][tc.want]; !strings.HasSuffix(got, "- Run it. (#7)\n") {
+				t.Fatalf("%s = %q", tc.want, got)
+			}
+			if got := strings.Contains(git.pr.Body, "@AGENTS.md"); got != tc.note {
+				t.Fatalf("note = %v, body %q", got, git.pr.Body)
+			}
+		})
+	}
+}
+
+func TestProposeExtendsTheOpenPullRequest(t *testing.T) {
+	git := repo(map[string]string{"AGENTS.md": "# A\n"})
+	s := service(t, git)
+	for _, text := range []string{"One.", "Two."} {
+		if _, err := s.Propose(t.Context(), "o/r", Rule{Text: text, Source: "https://github.com/o/r/pull/3"}); err != nil {
+			t.Fatal(err)
+		}
+	}
+	if got := git.files[Branch]["AGENTS.md"]; !strings.HasSuffix(got, "- One.\n- Two.\n") {
+		t.Fatalf("AGENTS.md = %q", got)
+	}
+	one, two, end := strings.Index(git.pr.Body, "- One."), strings.Index(git.pr.Body, "- Two."), strings.Index(git.pr.Body, listEnd)
+	if one < 0 || two < one || end < two {
+		t.Fatalf("body = %q", git.pr.Body)
+	}
+}
+
+func TestProposeTwiceWritesOnce(t *testing.T) {
+	git := repo(map[string]string{"AGENTS.md": "# A\n"})
+	s := service(t, git)
+	want := []string{Proposed, AlreadyProposed}
+	for _, status := range want {
+		res, err := s.Propose(t.Context(), "o/r", Rule{Text: "One.", Ref: 7})
+		if err != nil || res.Status != status || res.Number != 57 {
+			t.Fatalf("res = %+v, err %v, want %s", res, err, status)
+		}
+	}
+	git.files["main"], git.pr.State = git.files[Branch], "MERGED"
+	res, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."})
+	if err != nil || res.Status != AlreadyMerged || res.Number != 0 {
+		t.Fatalf("res = %+v, err %v", res, err)
+	}
+	if git.writes != 1 {
+		t.Fatalf("writes = %d", git.writes)
+	}
+}
+
+func TestProposeStartsAgainFromTheDefaultBranchAfterAMerge(t *testing.T) {
+	git := repo(map[string]string{"AGENTS.md": "# New\n"})
+	git.files[Branch] = map[string]string{"AGENTS.md": "# Old\n"}
+	git.pr = forge.PR{Number: 40, State: "MERGED"}
+	res, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "One."})
+	if err != nil || res.Number != 57 || !strings.HasPrefix(git.files[Branch]["AGENTS.md"], "# New\n") {
+		t.Fatalf("res = %+v, err %v, file %q", res, err, git.files[Branch]["AGENTS.md"])
+	}
+}
+
+func TestProposeRetriesAConflictOnce(t *testing.T) {
+	for conflicts, want := range map[int]error{1: nil, 2: ErrBusy} {
+		git := repo(map[string]string{"AGENTS.md": "# A\n"})
+		git.conflicts = conflicts
+		if _, err := service(t, git).Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, want) {
+			t.Fatalf("%d conflicts: err = %v, want %v", conflicts, err, want)
+		}
+	}
+}
+
+func TestProposeRetriesBranchExistsOnce(t *testing.T) {
+	for races, want := range map[int]error{1: nil, 2: ErrBusy} {
+		git := repo(map[string]string{"AGENTS.md": "# A\n"})
+		git.branchRaces = races
+		s := service(t, git)
+		if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, want) {
+			t.Fatalf("%d branch races: err = %v, want %v", races, err, want)
+		}
+		if len(s.locks) != 0 {
+			t.Fatalf("locks leaked: %v", s.locks)
+		}
+	}
+}
+
+func TestProposeRefusesBeforeItWrites(t *testing.T) {
+	git := repo(map[string]string{"AGENTS.md": strings.Repeat("a", MaxFileBytes)})
+	s := service(t, git)
+	var large *FileTooLargeError
+	if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.As(err, &large) || large.File != "AGENTS.md" {
+		t.Fatalf("err = %v, want FileTooLargeError", err)
+	}
+	var refused *RefusedError
+	if _, err := s.Propose(t.Context(), "o/r", Rule{Text: "# One"}); !errors.As(err, &refused) || refused.Code != TextHasMarkup {
+		t.Fatalf("err = %v, want text_has_markup", err)
+	}
+	if _, ok := git.files[Branch]; ok || git.writes != 0 {
+		t.Fatal("a refused rule wrote to the repository")
+	}
+	if _, err := service(t, nil).Propose(t.Context(), "o/r", Rule{Text: "One."}); !errors.Is(err, ErrNoConnection) {
+		t.Fatalf("err = %v, want ErrNoConnection", err)
+	}
+}
diff --git a/internal/factory/rulebook/section_test.go b/internal/factory/rulebook/section_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/section_test.go
@@ -0,0 +1,60 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package rulebook
+
+import (
+	"slices"
+	"strings"
+	"testing"
+)
+
+func TestAdd(t *testing.T) {
+	for name, tc := range map[string]struct {
+		text, want string
+		ref        int
+	}{
+		"a new file": {"", "## Rules taught in Maku\n\n- Run it. (#7)\n", 7},
+		"no section yet: at the end": {
+			"# Repo\n\nBuild with make.\n", "# Repo\n\nBuild with make.\n\n## Rules taught in Maku\n\n- Run it. (#7)\n", 7,
+		},
+		"a section in the middle: the rest stays": {
+			"# Repo\n\n## Rules taught in Maku\n\n- Old. (#1)\n\n## Layout\n\ncmd/\n",
+			"# Repo\n\n## Rules taught in Maku\n\n- Old. (#1)\n- Run it.\n\n## Layout\n\ncmd/\n", 0,
+		},
+		"a person's own lines stay": {
+			"## Rules taught in Maku\n\nRead these first.\n\n- Old.\n  Because of X.\n",
+			"## Rules taught in Maku\n\nRead these first.\n\n- Old.\n  Because of X.\n- Run it.\n", 0,
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got, removed := add(tc.text, "Run it.", tc.ref)
+			if got != tc.want || len(removed) != 0 {
+				t.Fatalf("add = %q, removed %v\nwant %q", got, removed, tc.want)
+			}
+		})
+	}
+}
+
+func TestAddRemovesTheOldestToStayUnderTheLimit(t *testing.T) {
+	text := "# Repo\n"
+	for _, c := range "abcde" {
+		text, _ = add(text, strings.Repeat(string(c), 380), 0)
+	}
+	got, removed := add(text, strings.Repeat("f", 380), 0)
+	if !slices.Equal(removed, []string{strings.Repeat("a", 380)}) {
+		t.Fatalf("removed %d rules: %.40v", len(removed), removed)
+	}
+	if size := len(strings.TrimPrefix(got, "# Repo\n\n")); size > MaxSectionBytes {
+		t.Fatalf("the section is %d bytes", size)
+	}
+	if !strings.HasPrefix(got, "# Repo\n\n"+Heading) || has(got, strings.Repeat("a", 380)) || !has(got, strings.Repeat("f", 380)) {
+		t.Fatalf("got %.80q", got)
+	}
+}
+
+func TestHasIgnoresTheReference(t *testing.T) {
+	text, _ := add("", "Run it.", 7)
+	if !has(text, "Run it.") || has(text, "Run") || has("- Run it.\n", "Run it.") {
+		t.Fatal("a rule is found by its text, in the section only")
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/rulebook`
Expected: build failure, the package has no non-test files.

- [ ] **Step 3: Write the section and the text checks**

````diff
diff --git a/internal/factory/rulebook/section.go b/internal/factory/rulebook/section.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/section.go
@@ -0,0 +1,108 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package rulebook
+
+import (
+	"fmt"
+	"regexp"
+	"slices"
+	"strings"
+)
+
+const (
+	// Heading opens the one section of the file Maku writes to.
+	Heading = "## Rules taught in Maku"
+	// MaxSectionBytes bounds that section, heading included.
+	MaxSectionBytes = 2 << 10
+	// MaxFileBytes is how much of the file a run reads (guidance.MAX_BYTES in the harness image).
+	MaxFileBytes = 32 << 10
+)
+
+// FileTooLargeError reports a file a new rule would push past MaxFileBytes: no run would read its end.
+type FileTooLargeError struct {
+	File string
+	Size int
+}
+
+// Error implements error.
+func (e *FileTooLargeError) Error() string {
+	return fmt.Sprintf("rulebook: %s would be %d bytes, over the %d a run reads", e.File, e.Size, MaxFileBytes)
+}
+
+// refSuffix is the issue or pull request a rule was taught on, at the end of its line.
+var refSuffix = regexp.MustCompile(` \(#\d+\)$`)
+
+// line is rule as the section holds it; ref 0 is a rule taught on no issue or pull request.
+func line(rule string, ref int) string {
+	if ref > 0 {
+		return fmt.Sprintf("- %s (#%d)", rule, ref)
+	}
+	return "- " + rule
+}
+
+// ruleOf is the rule a section line holds, without its bullet and its reference.
+func ruleOf(l string) string {
+	return refSuffix.ReplaceAllString(strings.TrimSpace(strings.TrimPrefix(l, "- ")), "")
+}
+
+// split is text around the section: what precedes the heading, the section's lines after it, and
+// what follows. found is false when text has no section.
+func split(text string) (before string, body []string, after string, found bool) {
+	lines := strings.Split(text, "\n")
+	at := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " \t\r") == Heading })
+	if at < 0 {
+		return text, nil, "", false
+	}
+	end := at + 1
+	for end < len(lines) && !strings.HasPrefix(lines[end], "# ") && !strings.HasPrefix(lines[end], "## ") {
+		end++
+	}
+	return strings.Join(lines[:at], "\n"), lines[at+1 : end], strings.Join(lines[end:], "\n"), true
+}
+
+// has reports whether text's section already holds rule.
+func has(text, rule string) bool {
+	_, body, _, _ := split(text)
+	return slices.ContainsFunc(body, func(l string) bool { return strings.HasPrefix(l, "- ") && ruleOf(l) == rule })
+}
+
+// add is text with rule appended to its section, and the oldest rules it removed to keep the section
+// within MaxSectionBytes. A line a person wrote under a rule goes with that rule.
+func add(text, rule string, ref int) (updated string, removed []string) {
+	before, body, after, _ := split(text)
+	var intro []string // what a person wrote above the first rule
+	var rules [][]string
+	for _, l := range body {
+		switch {
+		case strings.HasPrefix(l, "- "):
+			rules = append(rules, []string{l})
+		case strings.TrimSpace(l) == "":
+		case len(rules) == 0:
+			intro = append(intro, l)
+		default:
+			rules[len(rules)-1] = append(rules[len(rules)-1], l)
+		}
+	}
+	rules = append(rules, []string{line(rule, ref)})
+	render := func() string {
+		out := []string{Heading, ""}
+		if len(intro) > 0 {
+			out = append(append(out, intro...), "")
+		}
+		for _, r := range rules {
+			out = append(out, r...)
+		}
+		return strings.Join(out, "\n") + "\n"
+	}
+	for len(rules) > 1 && len(render()) > MaxSectionBytes {
+		removed = append(removed, ruleOf(rules[0][0]))
+		rules = rules[1:]
+	}
+	if before = strings.TrimRight(before, "\n"); before != "" {
+		before += "\n\n"
+	}
+	if after = strings.TrimLeft(after, "\n"); after != "" {
+		after = "\n" + after
+	}
+	return before + render() + after, removed
+}
diff --git a/internal/factory/rulebook/text.go b/internal/factory/rulebook/text.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/text.go
@@ -0,0 +1,96 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package rulebook
+
+import (
+	"fmt"
+	"strings"
+
+	"github.com/Smana/maku/internal/factory/sanitize"
+	"github.com/Smana/maku/internal/redact"
+)
+
+// MaxTextBytes bounds one rule.
+const MaxTextBytes = 500
+
+// Refusal is why a rule's text is refused, a closed code.
+type Refusal string
+
+// The closed refusal codes.
+const (
+	TextEmpty     Refusal = "text_empty"
+	TextTooLong   Refusal = "text_too_long"
+	TextHasSecret Refusal = "text_has_secret"
+	TextHasMarkup Refusal = "text_has_markup"
+)
+
+// RefusedError is a rule's text refused; Detail never quotes it.
+type RefusedError struct {
+	Code   Refusal
+	Detail string
+}
+
+// Error implements error.
+func (e *RefusedError) Error() string {
+	if e.Detail != "" {
+		return string(e.Code) + ": " + e.Detail
+	}
+	return string(e.Code)
+}
+
+// CleanText validates and normalizes a rule's raw text:
+//  1. Refuses lines starting with #, <!--, ```, or ~~~ (after optional leading whitespace).
+//  2. Collapses whitespace runs to single spaces and refuses empty text.
+//  3. Refuses text exceeding MaxTextBytes UTF-8 bytes.
+//  4. Refuses text where red.String detects any secret (without quoting it).
+//  5. Runs sanitize.Text, failing closed on Withheld and re-checking MaxTextBytes.
+func CleanText(raw string, red *redact.Redactor) (string, error) {
+	hidden, _ := sanitize.Hidden(raw)
+	hidden = strings.ReplaceAll(hidden, "\r", "\n")
+
+	for line := range strings.SplitSeq(hidden, "\n") {
+		trimmed := strings.TrimLeft(line, " \t")
+		if strings.HasPrefix(trimmed, "#") ||
+			strings.HasPrefix(trimmed, "<!--") ||
+			strings.HasPrefix(trimmed, "```") ||
+			strings.HasPrefix(trimmed, "~~~") {
+			return "", &RefusedError{
+				Code:   TextHasMarkup,
+				Detail: "headings, HTML comments, and code fences are not allowed",
+			}
+		}
+	}
+
+	collapsed := strings.Join(strings.Fields(hidden), " ")
+	if collapsed == "" {
+		return "", &RefusedError{Code: TextEmpty}
+	}
+	if len(collapsed) > MaxTextBytes {
+		return "", &RefusedError{
+			Code:   TextTooLong,
+			Detail: fmt.Sprintf("%d bytes, at most %d", len(collapsed), MaxTextBytes),
+		}
+	}
+
+	if red == nil {
+		return "", &RefusedError{Code: TextHasSecret, Detail: "secret scanner unavailable"}
+	}
+	if _, fired := red.String(collapsed); len(fired) > 0 {
+		return "", &RefusedError{Code: TextHasSecret, Detail: "secret detected"}
+	}
+
+	clean, rep := sanitize.Text(collapsed)
+	if rep.Withheld {
+		return "", &RefusedError{Code: TextHasMarkup, Detail: "text withheld by sanitizer"}
+	}
+	if clean == "" {
+		return "", &RefusedError{Code: TextEmpty}
+	}
+	if len(clean) > MaxTextBytes {
+		return "", &RefusedError{
+			Code:   TextTooLong,
+			Detail: fmt.Sprintf("%d bytes, at most %d", len(clean), MaxTextBytes),
+		}
+	}
+	return clean, nil
+}
````

- [ ] **Step 4: Write the pull request**

```diff
diff --git a/internal/factory/forge/policychange.go b/internal/factory/forge/policychange.go
--- a/internal/factory/forge/policychange.go
+++ b/internal/factory/forge/policychange.go
@@ -6,6 +6,7 @@ import (
 	"context"
 	"errors"
 	"fmt"
+	"net/http"
 	"strings"
 
 	"github.com/google/go-github/v92/github"
@@ -14,6 +15,12 @@ import (
 // ErrBranchExists means a policy-change branch is already present and can be updated safely.
 var ErrBranchExists = errors.New("forge: the policy-change branch exists")
 
+// IsConflict reports whether err is GitHub's answer to a write on a file that changed since it was read.
+func IsConflict(err error) bool {
+	var ge *github.ErrorResponse
+	return errors.As(err, &ge) && ge.Response != nil && ge.Response.StatusCode == http.StatusConflict
+}
+
 // BranchFile reads path at ref with the blob SHA needed for an optimistic update.
 func (g *GitHub) BranchFile(ctx context.Context, path, ref string) (string, string, bool, error) {
 	fc, found, err := g.file(ctx, path, &github.RepositoryContentGetOptions{Ref: ref})
diff --git a/internal/factory/rulebook/explain.go b/internal/factory/rulebook/explain.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/explain.go
@@ -0,0 +1,54 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package rulebook
+
+import (
+	"errors"
+	"fmt"
+)
+
+// Explain is err as a person reads it on GitHub, in a room and in a terminal: its code, one sentence,
+// and whether it is an answer rather than a failure worth logging and trying again.
+func Explain(err error) (code, message string, known bool) {
+	var text *RefusedError
+	var large *FileTooLargeError
+	var linked *LinkedError
+	switch {
+	case errors.As(err, &text):
+		switch text.Code {
+		case TextEmpty:
+			return string(text.Code), "Write the rule's text.", true
+		case TextTooLong:
+			return string(text.Code), fmt.Sprintf("The rule is %s. Shorten it.", text.Detail), true
+		case TextHasSecret:
+			return string(text.Code), "The rule looks like it contains a secret, so it was not proposed.", true
+		default:
+			return string(text.Code), "Write the rule as one plain paragraph: no headings, HTML comments or code fences.", true
+		}
+	case errors.As(err, &large):
+		return "file_too_large", fmt.Sprintf("%s would be %d bytes, and a run reads the first %d. Shorten the file first.", large.File, large.Size, MaxFileBytes), true
+	case errors.As(err, &linked):
+		if len(linked.Files) == 1 {
+			return "guidance_linked", fmt.Sprintf("%s is a link here, so Maku cannot add a rule. Make it a regular file.", linked.Files[0]), true
+		}
+		return "guidance_linked", "AGENTS.md and CLAUDE.md are links here, so Maku cannot add a rule. Make one of them a regular file.", true
+	case errors.Is(err, ErrLinked):
+		return "guidance_linked", "AGENTS.md and CLAUDE.md are links here, so Maku cannot add a rule. Make one of them a regular file.", true
+	case errors.Is(err, ErrNoConnection):
+		return "no_connection", "Maku's GitHub App cannot write to this repository.", true
+	case errors.Is(err, ErrBusy):
+		return "busy", "The file changed at the same time. Try again in a moment.", true
+	}
+	return "rules_unavailable", "The rule could not be proposed right now. Try again in a moment.", false
+}
+
+// Sentence is a Result as a person reads it.
+func (r Result) Sentence() string {
+	switch r.Status {
+	case AlreadyMerged:
+		return fmt.Sprintf("Already in %s.", r.File)
+	case AlreadyProposed:
+		return fmt.Sprintf("Already proposed in #%d.", r.Number)
+	}
+	return fmt.Sprintf("Proposed in #%d: %q. Runs follow it once that pull request is merged.", r.Number, r.Text)
+}
diff --git a/internal/factory/rulebook/rulebook.go b/internal/factory/rulebook/rulebook.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/rulebook/rulebook.go
@@ -0,0 +1,299 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// Package rulebook proposes a rule a person taught as a pull request on the file a repository's coding
+// agents read, AGENTS.md. A repository has one such pull request at a time; Maku never merges it.
+package rulebook
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"strings"
+	"sync"
+
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/redact"
+)
+
+const (
+	// Branch is the one branch a repository's proposed rules live on.
+	Branch = "maku/rules"
+
+	agentsFile = "AGENTS.md"
+	claudeFile = "CLAUDE.md"
+	prTitle    = "docs: rules taught in Maku"
+	// listEnd ends the description's list, where the next rule goes.
+	listEnd = "<!-- maku:rules -->"
+)
+
+// Statuses of a Result.
+const (
+	Proposed        = "proposed"         // this call wrote the rule to the pull request
+	AlreadyProposed = "already_proposed" // the open pull request held it
+	AlreadyMerged   = "already_merged"   // the default branch holds it
+)
+
+var (
+	// ErrNoConnection reports a repository without a GitHub connection that can write.
+	ErrNoConnection = errors.New("rulebook: the repository has no connection that can write")
+	// ErrLinked reports a repository whose guidance files are links, which GitHub's API cannot write through.
+	ErrLinked = errors.New("rulebook: AGENTS.md and CLAUDE.md are links")
+	// ErrBusy reports a file or branch that changed under both attempts.
+	ErrBusy = errors.New("rulebook: the file changed meanwhile")
+)
+
+// LinkedError names the guidance file(s) that are links when no regular file exists; it unwraps to ErrLinked.
+type LinkedError struct {
+	Files []string
+}
+
+// Error implements error.
+func (e *LinkedError) Error() string {
+	if len(e.Files) == 1 {
+		return fmt.Sprintf("rulebook: %s is a link", e.Files[0])
+	}
+	return ErrLinked.Error()
+}
+
+// Unwrap matches ErrLinked.
+func (*LinkedError) Unwrap() error { return ErrLinked }
+
+// Git is a repository's write connection; *forge.GitHub implements it.
+type Git interface {
+	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
+	BranchFile(ctx context.Context, path, ref string) (text, blob string, found bool, err error)
+	CreateBranch(ctx context.Context, branch, base string) error
+	DeleteBranch(ctx context.Context, branch string) error
+	UpdateFile(ctx context.Context, path, branch, message string, content []byte, blob string) error
+	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
+	EditPR(ctx context.Context, number int, title, body string) (forge.PR, error)
+	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
+	PullRequest(ctx context.Context, number int) (forge.PR, error)
+}
+
+var _ Git = (*forge.GitHub)(nil)
+
+// Rule is what a person taught. Source is a link to where, Ref the issue or pull request; both may
+// be empty.
+type Rule struct {
+	Text   string
+	Source string
+	Ref    int
+}
+
+// Result is where a rule is now. Number and URL are zero for AlreadyMerged.
+type Result struct {
+	Status  string   `json:"status"`
+	File    string   `json:"file"`
+	Text    string   `json:"text"`
+	Number  int      `json:"number,omitempty"`
+	URL     string   `json:"url,omitempty"`
+	Removed []string `json:"removed,omitempty"`
+}
+
+type repoLock struct {
+	mu   sync.Mutex
+	refs int
+}
+
+// Service proposes rules. Git is a repository's connection, false when it has none that can write.
+// Locks are per repository and refcounted so unrelated repositories never block each other inside
+// one replica and idle entries are deleted; retries handle races across maku-factory replicas.
+type Service struct {
+	Git    func(repository string) (Git, bool)
+	Redact *redact.Redactor
+
+	mu    sync.Mutex // guards locks
+	locks map[string]*repoLock
+}
+
+func (s *Service) lock(repository string) func() {
+	key := strings.ToLower(repository)
+	s.mu.Lock()
+	if s.locks == nil {
+		s.locks = map[string]*repoLock{}
+	}
+	l := s.locks[key]
+	if l == nil {
+		l = &repoLock{}
+		s.locks[key] = l
+	}
+	l.refs++
+	s.mu.Unlock()
+	l.mu.Lock()
+	return func() {
+		l.mu.Unlock()
+		s.mu.Lock()
+		l.refs--
+		if l.refs == 0 {
+			delete(s.locks, key)
+		}
+		s.mu.Unlock()
+	}
+}
+
+// isRetryable reports a race on the file SHA (409) or the rules branch (422 reference already exists).
+func isRetryable(err error) bool {
+	return forge.IsConflict(err) || errors.Is(err, forge.ErrBranchExists)
+}
+
+// file is the guidance file a rule goes to, as it is at one ref.
+type file struct {
+	path, text, blob string
+	note             bool // a CLAUDE.md beside it does not import it
+}
+
+// pick is the file a rule goes to at ref: AGENTS.md, else a regular CLAUDE.md, else a new AGENTS.md.
+// A run reads CLAUDE.md only while there is no AGENTS.md, so a new one would hide it.
+func pick(ctx context.Context, git Git, ref string) (file, error) {
+	agents, ablob, afound, aerr := git.BranchFile(ctx, agentsFile, ref)
+	if aerr != nil && !errors.Is(aerr, forge.ErrNotAFile) {
+		return file{}, fmt.Errorf("rulebook: read %s: %w", agentsFile, aerr)
+	}
+	claude, cblob, cfound, cerr := git.BranchFile(ctx, claudeFile, ref)
+	if cerr != nil && !errors.Is(cerr, forge.ErrNotAFile) {
+		return file{}, fmt.Errorf("rulebook: read %s: %w", claudeFile, cerr)
+	}
+	switch {
+	case aerr == nil && afound:
+		imports := strings.Contains(claude, "@AGENTS.md") || strings.Contains(claude, "@./AGENTS.md")
+		return file{path: agentsFile, text: agents, blob: ablob, note: cerr == nil && cfound && !imports}, nil
+	case cerr == nil && cfound:
+		return file{path: claudeFile, text: claude, blob: cblob}, nil
+	case aerr != nil || cerr != nil:
+		var files []string
+		if aerr != nil {
+			files = append(files, agentsFile)
+		}
+		if cerr != nil {
+			files = append(files, claudeFile)
+		}
+		return file{}, &LinkedError{Files: files}
+	}
+	return file{path: agentsFile}, nil
+}
+
+// Propose adds rule to repository's open rules pull request, or opens one. The same rule twice writes
+// nothing. A *RefusedError or *FileTooLargeError is the person's to fix.
+func (s *Service) Propose(ctx context.Context, repository string, rule Rule) (Result, error) {
+	text, err := CleanText(rule.Text, s.Redact)
+	if err != nil {
+		return Result{}, err
+	}
+	rule.Text = text
+	git, ok := s.Git(repository)
+	if !ok {
+		return Result{}, ErrNoConnection
+	}
+	unlock := s.lock(repository)
+	defer unlock()
+	res, err := propose(ctx, git, rule)
+	if isRetryable(err) {
+		if res, err = propose(ctx, git, rule); isRetryable(err) {
+			return Result{}, ErrBusy
+		}
+	}
+	return res, err
+}
+
+func propose(ctx context.Context, git Git, rule Rule) (Result, error) {
+	info, err := git.RepositoryInfo(ctx)
+	if err != nil {
+		return Result{}, fmt.Errorf("rulebook: read the default branch: %w", err)
+	}
+	base := info.DefaultBranch
+	f, err := pick(ctx, git, base)
+	if err != nil {
+		return Result{}, err
+	}
+	if has(f.text, rule.Text) {
+		return Result{Status: AlreadyMerged, File: f.path, Text: rule.Text}, nil
+	}
+	pr, err := openPR(ctx, git, base)
+	if err != nil {
+		return Result{}, err
+	}
+	if pr.Number > 0 {
+		if f, err = pick(ctx, git, Branch); err != nil {
+			return Result{}, err
+		}
+		if has(f.text, rule.Text) {
+			return Result{Status: AlreadyProposed, File: f.path, Text: rule.Text, Number: pr.Number, URL: pr.URL}, nil
+		}
+	}
+	updated, removed := add(f.text, rule.Text, rule.Ref)
+	if len(updated) > MaxFileBytes {
+		return Result{}, &FileTooLargeError{File: f.path, Size: len(updated)}
+	}
+	if pr.Number == 0 {
+		// A merged or closed pull request may have left its branch, at an old commit.
+		if err := git.DeleteBranch(ctx, Branch); err != nil {
+			return Result{}, fmt.Errorf("rulebook: %w", err)
+		}
+		if err := git.CreateBranch(ctx, Branch, base); err != nil {
+			return Result{}, fmt.Errorf("rulebook: %w", err)
+		}
+	}
+	if err := git.UpdateFile(ctx, f.path, Branch, prTitle, []byte(updated), f.blob); err != nil {
+		return Result{}, fmt.Errorf("rulebook: write %s: %w", f.path, err)
+	}
+	if pr.Number == 0 {
+		pr, err = git.CreatePR(ctx, base, Branch, prTitle, newBody(f, entry(rule, removed)), false)
+	} else {
+		pr, err = git.EditPR(ctx, pr.Number, pr.Title, extend(pr.Body, entry(rule, removed)))
+	}
+	if err != nil {
+		return Result{}, fmt.Errorf("rulebook: the rules pull request: %w", err)
+	}
+	return Result{Status: Proposed, File: f.path, Text: rule.Text, Number: pr.Number, URL: pr.URL, Removed: removed}, nil
+}
+
+// openPR is the open pull request from Branch into base, the zero PR when there is none.
+func openPR(ctx context.Context, git Git, base string) (forge.PR, error) {
+	n, err := git.PullRequestForBranchInto(ctx, Branch, base)
+	if err != nil {
+		return forge.PR{}, fmt.Errorf("rulebook: find the rules pull request: %w", err)
+	}
+	if n == 0 {
+		return forge.PR{}, nil
+	}
+	pr, err := git.PullRequest(ctx, n)
+	if err != nil {
+		return forge.PR{}, fmt.Errorf("rulebook: read the rules pull request: %w", err)
+	}
+	if pr.State != "OPEN" {
+		return forge.PR{}, nil
+	}
+	return pr, nil
+}
+
+// entry is rule in the pull request's description, with what it removed.
+func entry(rule Rule, removed []string) string {
+	var b strings.Builder
+	b.WriteString("- " + rule.Text)
+	if rule.Source != "" {
+		fmt.Fprintf(&b, " ([where it was taught](%s))", rule.Source)
+	}
+	b.WriteString("\n")
+	for _, r := range removed {
+		fmt.Fprintf(&b, "  - Removes the oldest rule, to stay under %d bytes: %s\n", MaxSectionBytes, r)
+	}
+	return b.String()
+}
+
+func newBody(f file, entry string) string {
+	b := fmt.Sprintf("Adds to `%s`, which every Maku run and most local coding agents read:\n\n%s%s\n\n", f.path, entry, listEnd)
+	if f.note {
+		b += "Claude Code reads `CLAUDE.md` when there is one, and this repository's does not import `AGENTS.md`. " +
+			"To have it follow these rules too, add the line `@AGENTS.md` to `CLAUDE.md`.\n\n"
+	}
+	return b + "Maku opened this pull request and adds each new rule to it. It never merges it: the rules apply once a person does.\n"
+}
+
+// extend is body with entry at the end of its list, or at its own end when a person removed the mark.
+func extend(body, entry string) string {
+	if before, after, ok := strings.Cut(body, listEnd); ok {
+		return before + entry + listEnd + after
+	}
+	return strings.TrimRight(body, "\n") + "\n\n" + entry
+}
```

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/factory/rulebook ./internal/factory/forge`
Expected: `ok` twice

- [ ] **Step 6: Commit**

```bash
git add internal/factory/rulebook internal/factory/forge/policychange.go
git commit -m "feat(factory): write a taught rule to AGENTS.md in one pull request"
```

### Task 2: The factory's route

**Files:**

- Create: `internal/factory/api/rules.go`, `internal/runrequest/rules.go`
- Modify: `internal/factory/api/server.go`, `internal/app/factory.go`, `internal/app/factory_repos.go`
- Test: `internal/factory/api/rules_test.go`, `internal/runrequest/rules_test.go`

**Interfaces:**

- Consumes: `rulebook.Service.Propose`, `rulebook.Explain` (Task 1).
- Produces: `POST /v1/rules` `{repository, text, roomID?, seq?, ref?}`; `api.Server.Rules RuleService`; `runrequest.RuleRequest{Repository, Text, RoomID, Seq, Ref}`, `runrequest.Factory.ProposeRule` and `*runrequest.RuleRefusedError{Status, Reason, Message}`; `(*repoConns) rulesGit(name string) (rulebook.Git, bool)`.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/internal/factory/api/rules_test.go b/internal/factory/api/rules_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/rules_test.go
@@ -0,0 +1,128 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"errors"
+	"net/http"
+	"net/http/httptest"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/rulebook"
+)
+
+type fakeRules struct {
+	repo  string
+	rules []rulebook.Rule
+	err   error
+}
+
+func (f *fakeRules) Propose(_ context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error) {
+	f.repo, f.rules = repository, append(f.rules, rule)
+	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: rule.Text, Number: 57, URL: "https://github.com/o/r/pull/57"}, f.err
+}
+
+func postRule(t *testing.T, svc RuleService, token, body string, configure ...func(*Server)) *httptest.ResponseRecorder {
+	t.Helper()
+	s, _ := evidenceServer(false)
+	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
+	s.Auth.(byToken)["sponsored-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Sponsored: true}
+	s.Auth.(byToken)["internal-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Internal: true}
+	s.Cfg.(*config.Config).RoomsURL = "https://rooms.example.com"
+	s.Owned = func(string) bool { return true }
+	s.Rules = svc
+	for _, fn := range configure {
+		fn(s)
+	}
+	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/rules", strings.NewReader(body))
+	req.Header.Set("Authorization", "Bearer "+token)
+	w := httptest.NewRecorder()
+	s.Handler().ServeHTTP(w, req)
+	return w
+}
+
+func TestRuleNeedsWriteAccess(t *testing.T) {
+	body := `{"repository":"` + coordPrimary + `","text":"Run it."}`
+	for token, want := range map[string]int{
+		"onlyreader": http.StatusForbidden, "reader": http.StatusNotFound,
+		"system": http.StatusForbidden, "slack": http.StatusForbidden, "internal": http.StatusForbidden,
+		"sponsored-broker": http.StatusForbidden, "internal-broker": http.StatusForbidden,
+	} {
+		f := &fakeRules{}
+		if w := postRule(t, f, token, body); w.Code != want || len(f.rules) != 0 {
+			t.Errorf("%s: %d %s, %d rules", token, w.Code, w.Body, len(f.rules))
+		}
+	}
+}
+
+// Under human.mode local, the broker calls POST /v1/rules with system:broker (D33), admitted only
+// when api.systemRepositories lists that repository for system:broker and this factory owns it.
+func TestRuleLocalBrokerSystemPrincipal(t *testing.T) {
+	allow := func(s *Server) {
+		s.Cfg.(*config.Config).API.SystemRepositories = map[string][]string{BrokerPrincipal: {coordPrimary}}
+	}
+	for name, tc := range map[string]struct {
+		repo  string
+		owned bool
+		code  int
+		sent  int
+	}{
+		"allowed repository":      {coordPrimary, true, http.StatusOK, 1},
+		"unlisted repository":     {coordOther, true, http.StatusForbidden, 0},
+		"another factory's repo":  {coordPrimary, false, http.StatusNotFound, 0},
+		"unconfigured repository": {"Smana/elsewhere", true, http.StatusNotFound, 0},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := &fakeRules{}
+			w := postRule(t, f, "system", `{"repository":"`+tc.repo+`","text":"Run it."}`, allow, func(s *Server) {
+				s.Owned = func(string) bool { return tc.owned }
+			})
+			if w.Code != tc.code || len(f.rules) != tc.sent {
+				t.Fatalf("%d %s, %d rules (want %d, %d)", w.Code, w.Body, len(f.rules), tc.code, tc.sent)
+			}
+		})
+	}
+}
+
+func TestRuleLinksItsRoom(t *testing.T) {
+	f := &fakeRules{}
+	w := postRule(t, f, "human", `{"repository":"`+coordPrimary+`","text":"Run it.","roomID":"3buqdlot","seq":12,"ref":7}`)
+	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"proposed"`) {
+		t.Fatalf("%d %s", w.Code, w.Body)
+	}
+	want := rulebook.Rule{Text: "Run it.", Source: "https://rooms.example.com/r/3buqdlot#12", Ref: 7}
+	if f.repo != coordPrimary || len(f.rules) != 1 || f.rules[0] != want {
+		t.Fatalf("repo %q, rules %+v", f.repo, f.rules)
+	}
+}
+
+func TestRuleRefusals(t *testing.T) {
+	ok := `{"repository":"` + coordPrimary + `","text":"Run it."}`
+	for name, tc := range map[string]struct {
+		body string
+		err  error
+		code int
+		want string
+	}{
+		"a caller's own link":   {`{"repository":"` + coordPrimary + `","text":"x","source":"https://evil.example"}`, nil, 400, "bad_json"},
+		"a room id with a path": {`{"repository":"` + coordPrimary + `","text":"x","roomID":"../x"}`, nil, 400, "bad_json"},
+		"no repository":         {`{"text":"x"}`, nil, 400, "repository_required"},
+		"a secret":              {ok, &rulebook.RefusedError{Code: rulebook.TextHasSecret}, 422, "looks like it contains a secret"},
+		"links only":            {ok, rulebook.ErrLinked, 422, "guidance_linked"},
+		"a file too large":      {ok, &rulebook.FileTooLargeError{File: "AGENTS.md", Size: 32800}, 422, "AGENTS.md would be 32800 bytes"},
+		"busy":                  {ok, rulebook.ErrBusy, 503, "Try again in a moment"},
+		"GitHub is down":        {ok, errors.New("boom"), 503, "rules_unavailable"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			w := postRule(t, &fakeRules{err: tc.err}, "human", tc.body)
+			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "boom") {
+				t.Fatalf("%d %s, want %d %q", w.Code, w.Body, tc.code, tc.want)
+			}
+		})
+	}
+}
diff --git a/internal/runrequest/rules_test.go b/internal/runrequest/rules_test.go
new file mode 100644
--- /dev/null
+++ b/internal/runrequest/rules_test.go
@@ -0,0 +1,40 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package runrequest
+
+import (
+	"encoding/json"
+	"errors"
+	"net/http"
+	"net/http/httptest"
+	"testing"
+)
+
+func TestProposeRule(t *testing.T) {
+	var got RuleRequest
+	var auth string
+	status, answer := http.StatusOK, `{"status":"proposed","file":"AGENTS.md","text":"Run it.","number":57}`
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		auth = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization")
+		_ = json.NewDecoder(r.Body).Decode(&got)
+		w.WriteHeader(status)
+		_, _ = w.Write([]byte(answer))
+	}))
+	defer srv.Close()
+	f := Factory{URL: srv.URL, HC: srv.Client()}
+	in := RuleRequest{Repository: "o/r", Text: "Run it.", RoomID: "3buqdlot", Seq: 12, Ref: 7}
+
+	if _, err := f.ProposeRule(t.Context(), "", in); !errors.Is(err, ErrForbidden) {
+		t.Fatalf("no token: %v", err)
+	}
+	res, err := f.ProposeRule(t.Context(), "tok", in)
+	if err != nil || res.Number != 57 || got != in || auth != "POST /v1/rules Bearer tok" {
+		t.Fatalf("res %+v, err %v, body %+v, %s", res, err, got, auth)
+	}
+
+	status, answer = http.StatusUnprocessableEntity, `{"error":"text_has_secret","message":"No."}`
+	var refused *RuleRefusedError
+	if _, err := f.ProposeRule(t.Context(), "tok", in); !errors.As(err, &refused) || refused.Status != 422 || refused.Reason != "text_has_secret" || refused.Message != "No." {
+		t.Fatalf("err = %v", err)
+	}
+}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/api ./internal/runrequest`
Expected: build failure on the undefined route and client.

- [ ] **Step 3: Write the route and its client**

```diff
diff --git a/internal/factory/api/rules.go b/internal/factory/api/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/api/rules.go
@@ -0,0 +1,110 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"encoding/json"
+	"errors"
+	"fmt"
+	"net/http"
+	"slices"
+	"strings"
+
+	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/rulebook"
+)
+
+const maxRuleBody = 16 << 10
+
+// RuleService proposes a rule on a repository's guidance file; *rulebook.Service implements it.
+type RuleService interface {
+	Propose(ctx context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error)
+}
+
+type ruleRefusal struct {
+	Error   string `json:"error"`
+	Message string `json:"message"`
+}
+
+// proposeRule handles POST /v1/rules: a person with write access, or the broker's system:broker
+// principal for a local-mode operator when api.systemRepositories permits that repository, proposes
+// one rule for the repository's AGENTS.md. The link to the room is built here, so a caller cannot
+// put its own in the pull request.
+func (s *Server) proposeRule(w http.ResponseWriter, r *http.Request) {
+	p, err := s.Auth.Authenticate(r)
+	switch {
+	case errors.Is(err, authn.ErrForbidden):
+		refuse(w, http.StatusForbidden, "not_permitted")
+		return
+	case err != nil:
+		refuse(w, http.StatusUnauthorized, "unauthenticated")
+		return
+	case brokerRead(p):
+	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
+		refuse(w, http.StatusForbidden, "human_only")
+		return
+	}
+	var in struct {
+		Repository string `json:"repository"`
+		Text       string `json:"text"`
+		RoomID     string `json:"roomID,omitempty"`
+		Seq        int64  `json:"seq,omitempty"`
+		Ref        int    `json:"ref,omitempty"`
+	}
+	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRuleBody))
+	dec.DisallowUnknownFields()
+	if err := dec.Decode(&in); err != nil || dec.More() || in.Seq < 0 || in.Ref < 0 || (in.RoomID != "" && !envelope.ValidID(in.RoomID)) {
+		refuse(w, http.StatusBadRequest, "bad_json")
+		return
+	}
+	if strings.TrimSpace(in.Repository) == "" {
+		refuse(w, http.StatusBadRequest, "repository_required")
+		return
+	}
+	cfg := s.Cfg.Current()
+	var repo string
+	if brokerRead(p) {
+		if repo = s.configured(cfg, in.Repository); repo == "" {
+			refuse(w, http.StatusNotFound, "not_found")
+			return
+		}
+		if s.Owned == nil || !s.Owned(repo) {
+			refuse(w, http.StatusNotFound, "not_found")
+			return
+		}
+		if !slices.ContainsFunc(cfg.API.SystemRepositories[BrokerPrincipal], func(allowed string) bool {
+			return strings.EqualFold(allowed, repo)
+		}) {
+			refuse(w, http.StatusForbidden, "not_permitted")
+			return
+		}
+	} else if repo = s.policyMaintainer(w, r, p, in.Repository); repo == "" {
+		return
+	}
+	rule := rulebook.Rule{Text: in.Text, Ref: in.Ref}
+	if base := strings.TrimSuffix(s.Cfg.Current().RoomsURL, "/"); base != "" && in.RoomID != "" {
+		rule.Source = base + "/r/" + in.RoomID
+		if in.Seq > 0 {
+			rule.Source += fmt.Sprintf("#%d", in.Seq)
+		}
+	}
+	res, err := s.Rules.Propose(r.Context(), repo, rule)
+	if err == nil {
+		reply(w, http.StatusOK, res)
+		return
+	}
+	code, message, known := rulebook.Explain(err)
+	status := http.StatusUnprocessableEntity
+	if !known {
+		if s.Log != nil {
+			s.Log.ErrorContext(r.Context(), "propose rule failed", "repository", repo, "err", err)
+		}
+		status = http.StatusServiceUnavailable
+	}
+	if errors.Is(err, rulebook.ErrBusy) || errors.Is(err, rulebook.ErrNoConnection) {
+		status = http.StatusServiceUnavailable
+	}
+	reply(w, status, ruleRefusal{Error: code, Message: message})
+}
diff --git a/internal/factory/api/server.go b/internal/factory/api/server.go
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -205,6 +205,8 @@ type Server struct {
 	// Codify opens steering-note pull requests for lessons (teach-first learning slice 2); nil
 	// serves no codify route (404).
 	Codify CodifyService
+	// Rules proposes a rule on a repository's AGENTS.md; nil serves no rules route (404).
+	Rules RuleService
 	// Capabilities serves the isolated cloud capability actions and pending reviews for web humans;
 	// nil serves 404 on capability actions and an empty pending list.
 	Capabilities *CapabilityBackend
@@ -342,6 +344,9 @@ func (s *Server) Handler() http.Handler {
 		mux.HandleFunc("GET /v1/policy/promotion", gate(s.promotionOn, s.policyPromotionStatus))
 		mux.HandleFunc("GET /v1/policy/decisions", gate(s.promotionOn, s.policyDecisions))
 	}
+	if s.Rules != nil {
+		mux.HandleFunc("POST /v1/rules", s.proposeRule)
+	}
 	if s.Codify != nil {
 		mux.HandleFunc("POST /v1/lessons/codify", s.codifyLesson)
 	}
diff --git a/internal/runrequest/rules.go b/internal/runrequest/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/runrequest/rules.go
@@ -0,0 +1,84 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package runrequest
+
+import (
+	"bytes"
+	"context"
+	"encoding/json"
+	"fmt"
+	"net/http"
+
+	"github.com/Smana/maku/internal/factory/rulebook"
+	"github.com/Smana/maku/internal/httpx"
+)
+
+// RuleRequest is one rule as the broker sends it to the factory. RoomID and Seq name the message it
+// was taught on, Ref the task's issue; each may be zero.
+type RuleRequest struct {
+	Repository string `json:"repository"`
+	Text       string `json:"text"`
+	RoomID     string `json:"roomID,omitempty"`
+	Seq        int64  `json:"seq,omitempty"`
+	Ref        int    `json:"ref,omitempty"`
+}
+
+// RuleRefusedError is the factory's answer to a rule it did not propose: Message is one sentence for
+// the person, empty when the factory gave none.
+type RuleRefusedError struct {
+	Status  int
+	Reason  string
+	Message string
+}
+
+// Error implements error.
+func (e *RuleRefusedError) Error() string {
+	return fmt.Sprintf("runrequest: factory refused the rule (%d, %s)", e.Status, e.Reason)
+}
+
+// ProposeRule calls POST /v1/rules with the person's own token.
+func (f Factory) ProposeRule(ctx context.Context, accessToken string, in RuleRequest) (rulebook.Result, error) {
+	if accessToken == "" { // never an unauthenticated or asserted request (C4)
+		return rulebook.Result{}, ErrForbidden
+	}
+	body, err := json.Marshal(in)
+	if err != nil {
+		return rulebook.Result{}, fmt.Errorf("runrequest: %w", err)
+	}
+	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/rules", bytes.NewReader(body))
+	if err != nil {
+		return rulebook.Result{}, fmt.Errorf("runrequest: %w", err)
+	}
+	req.Header.Set("Authorization", "Bearer "+accessToken)
+	req.Header.Set("Content-Type", "application/json")
+	hc, err := f.client()
+	if err != nil {
+		return rulebook.Result{}, err
+	}
+	resp, err := hc.Do(req)
+	if err != nil {
+		return rulebook.Result{}, fmt.Errorf("runrequest: factory: %w", err)
+	}
+	defer func() { _ = resp.Body.Close() }()
+	raw, err := httpx.ReadBody(resp.Body, maxResponse)
+	if err != nil {
+		return rulebook.Result{}, fmt.Errorf("runrequest: factory: %w", err)
+	}
+	if resp.StatusCode == http.StatusOK {
+		var out rulebook.Result
+		if err := json.Unmarshal(raw, &out); err != nil {
+			return rulebook.Result{}, fmt.Errorf("runrequest: factory answer: %w", err)
+		}
+		return out, nil
+	}
+	var refusal struct {
+		Error   string `json:"error"`
+		Message string `json:"message"`
+	}
+	_ = json.Unmarshal(raw, &refusal)
+	reason := "refused"
+	if coordinationCode.MatchString(refusal.Error) {
+		reason = refusal.Error
+	}
+	return rulebook.Result{}, &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
+}
```

- [ ] **Step 4: Wire one service**

```diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -66,6 +66,7 @@ import (
 	"github.com/Smana/maku/internal/factory/reconciler"
 	"github.com/Smana/maku/internal/factory/repofiles"
 	"github.com/Smana/maku/internal/factory/rooms"
+	"github.com/Smana/maku/internal/factory/rulebook"
 	"github.com/Smana/maku/internal/factory/runs"
 	"github.com/Smana/maku/internal/factory/skillpin"
 	"github.com/Smana/maku/internal/factory/stages"
@@ -910,6 +911,9 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 		}}, Promotions: promotions}
 	}
 	apiSrv.Redact = redactor
+	// One service for both doors: per-repository locks serialize in-process; retries handle cross-replica races.
+	rules := &rulebook.Service{Git: conns.rulesGit, Redact: redactor}
+	apiSrv.Rules = rules
 	codifyGit := func(repo string) (promote.Git, bool) { return conns.writeGit(repo) }
 	apiSrv.Codify = &codify.Service{Git: codifyGit}
 	proposal := func(ctx context.Context, t *factoryv1.Task) (string, error) {
diff --git a/internal/app/factory_repos.go b/internal/app/factory_repos.go
--- a/internal/app/factory_repos.go
+++ b/internal/app/factory_repos.go
@@ -24,6 +24,7 @@ import (
 	"github.com/Smana/maku/internal/factory/promote"
 	"github.com/Smana/maku/internal/factory/reconciler"
 	"github.com/Smana/maku/internal/factory/rooms"
+	"github.com/Smana/maku/internal/factory/rulebook"
 	"github.com/Smana/maku/internal/factory/skillremove"
 	"github.com/Smana/maku/internal/factory/triage"
 	"github.com/Smana/maku/internal/ghidentity"
@@ -262,6 +263,16 @@ func (c *repoConns) writeGit(name string) (promote.PolicyGit, bool) {
 	return rc.gh, true
 }
 
+// rulesGit is writeGit for a rule's pull request, which also edits and replaces its own.
+func (c *repoConns) rulesGit(name string) (rulebook.Git, bool) {
+	g, ok := c.writeGit(name)
+	if !ok {
+		return nil, false
+	}
+	out, ok := g.(rulebook.Git)
+	return out, ok
+}
+
 // connectedMerger is m as T when it is a connection: neither nil nor a typed-nil *forge.GitHub,
 // which an interface holds as non-nil. forge.Absent implements no write method, so it is never one.
 func connectedMerger[T any](m forge.Merger) (T, bool) {
```

- [ ] **Step 5: Run the tests**

Run: `go build ./... && go test ./internal/factory/api ./internal/runrequest`
Expected: `ok` twice

- [ ] **Step 6: Commit**

```bash
git add internal/factory/api internal/runrequest internal/app
git commit -m "feat(factory): serve POST /v1/rules"
```

### Task 3: `/factory remember` proposes a rule

**Files:**

- Create: `internal/factory/reconciler/rules.go`, `internal/factory/narrate/rules.go`
- Modify: `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/lessons.go`, `internal/app/factory.go`
- Delete: `internal/factory/reconciler/lessoncmd.go`, `lessoncmd_test.go`, `internal/factory/narrate/lessons.go`, `lessons_test.go`
- Test: `internal/factory/reconciler/rules_test.go`, `internal/factory/narrate/narrate_test.go`

**Interfaces:**

- Consumes: `rulebook.Service.Propose` through the reconciler's own `RuleProposer` interface.
- Produces: `Reconciler.Rules RuleProposer`; `narrate.RuleProposed(commentID, res)`, `narrate.RuleRefused(commentID, author, why)`, `narrate.RuleForget(commentID, repository)`.

The window stays: while the task runs, and 14 days after it ends. Only the rule for who may teach changes, to write access. `/factory forget` answers that a rule is removed by editing the file.

- [ ] **Step 1: Write the failing tests, and delete the ones they replace**

```bash
git rm internal/factory/reconciler/lessoncmd_test.go internal/factory/narrate/lessons_test.go
```

In `internal/factory/reconciler/lessons_test.go`, delete the tests of teaching and their doubles: `TestBareRememberOnAnOutsidersCommentIsRefused`, `TestBrokerUnreachableRetries`, `TestDisabledBrokerAnswersOnce`, `TestForgetStopsTheLesson`, `TestNonMaintainerIsRefusedOncePerHour`, `TestRememberIsIdempotent`, `TestRememberOnMergedPRTwoDaysLater`, `TestStatusConflictClearsLessonScans`, `TestStoppedTaskClosesLessonWindow`, `TestWindowClosesAfter*`, and the types `conflictStatusClient`, `conflictStatusWriter`, `statusCheckClient`, `statusCheckWriter`. The recall tests stay until Task 9.

````diff
diff --git a/internal/factory/narrate/narrate_test.go b/internal/factory/narrate/narrate_test.go
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -26,6 +26,7 @@ import (
 	"github.com/Smana/maku/internal/factory/forge/forgetest"
 	"github.com/Smana/maku/internal/factory/meaning"
 	"github.com/Smana/maku/internal/factory/rooms"
+	"github.com/Smana/maku/internal/factory/rulebook"
 	"github.com/Smana/maku/internal/factory/runs"
 	summ "github.com/Smana/maku/internal/summary"
 	"github.com/Smana/maku/internal/wire"
@@ -1010,9 +1011,9 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"StepUpOffered":            {StepUpOffered(tk, "standard", "careful", "budget-run", 13_600_000, "pinned"), ClassNeedsYou},
 		"CoordinationIncident":     {CoordinationIncident("parent01", "child-a", 19), ClassChanged},
 		"RoleFindings":             {RoleFindings(tk, "security-reviewer", "r2", "comment", "no findings"), ClassChanged},
-		"LessonLearned":            {LessonLearned(tk, 99, rooms.Lesson{ID: "L-1", Number: 1, Class: "docs", Text: "Run checks"}), ClassChanged},
-		"LessonForgotten":          {LessonForgotten(tk, 100, rooms.Lesson{ID: "L-1", Number: 1, Text: "Run checks"}), ClassChanged},
-		"LessonRefused":            {LessonRefused(tk, 101, "alice", "Write the lesson text after `/factory remember`."), ClassNeedsYou},
+		"RuleProposed":             {RuleProposed(99, rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: "Run checks", Number: 57}), ClassChanged},
+		"RuleForget":               {RuleForget(100, "o/r"), ClassChanged},
+		"RuleRefused":              {RuleRefused(101, "alice", "Write the rule after `/factory remember`."), ClassNeedsYou},
 		"Audit":                    {Audit(tk, "docs", 5, false), ClassNeedsYou},
 		"AuditReminder":            {AuditReminder(tk, []string{"smana"}, now, false), ClassNeedsYou},
 		"AuditPendingReminder":     {AuditPendingReminder(tk, []string{"smana"}, now, "docs", 0, false), ClassNeedsYou},
diff --git a/internal/factory/reconciler/rules_test.go b/internal/factory/reconciler/rules_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/rules_test.go
@@ -0,0 +1,303 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"context"
+	"errors"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	apierrors "k8s.io/apimachinery/pkg/api/errors"
+	"k8s.io/apimachinery/pkg/runtime/schema"
+	ctrl "sigs.k8s.io/controller-runtime"
+	"sigs.k8s.io/controller-runtime/pkg/client"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/rulebook"
+)
+
+type fakeRules struct {
+	repos []string
+	rules []rulebook.Rule
+	err   error
+}
+
+func (f *fakeRules) Propose(_ context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error) {
+	f.repos, f.rules = append(f.repos, repository), append(f.rules, rule)
+	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: rule.Text, Number: 57}, f.err
+}
+
+// ruleRig is an ended task, its issue holding one comment by author.
+func ruleRig(t *testing.T, author, body string) (*rig, *v1alpha1.Task, *fakeRules) {
+	t.Helper()
+	tk := doneTask(48 * time.Hour)
+	tk.Status.PullRequest = nil
+	g, f := newRig(t, tk), &fakeRules{}
+	g.r.Rules = f
+	g.f.SetComments(7, forge.Comment{ID: 601, Author: author, Body: body, At: now.Add(-time.Hour)})
+	return g, tk, f
+}
+
+func TestRememberProposesTheRule(t *testing.T) {
+	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x\nbefore handoff")
+	requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk)
+	if err != nil || requeue != 10*time.Minute {
+		t.Fatalf("requeue %v, err %v", requeue, err)
+	}
+	want := rulebook.Rule{Text: "Run x before handoff", Ref: 7, Source: "https://github.com/Smana/cloud-native-ref/issues/7#issuecomment-601"}
+	if !slices.Equal(f.rules, []rulebook.Rule{want}) || f.repos[0] != "Smana/cloud-native-ref" {
+		t.Fatalf("rules = %+v on %v", f.rules, f.repos)
+	}
+	if len(tk.Status.Outbox) != 1 || tk.Status.Outbox[0].Number != 7 || !strings.HasPrefix(tk.Status.Outbox[0].Body, "Proposed in #57") {
+		t.Fatalf("outbox = %+v", tk.Status.Outbox)
+	}
+}
+
+// A person outside the maintainers list who can write may teach; one who cannot write may not.
+func TestRememberNeedsWriteAccessOnly(t *testing.T) {
+	for author, want := range map[string]int{"writer": 1, "outsider": 0} {
+		g, tk, f := ruleRig(t, author, "/factory remember Run x")
+		g.r.CanWrite = func(_ context.Context, _, login string) (bool, error) { return login == "writer", nil }
+		if _, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
+			t.Fatal(err)
+		}
+		if len(f.rules) != want || !slices.Contains(tk.Status.Handled, 601) {
+			t.Errorf("%s: %d rules, handled %v", author, len(f.rules), tk.Status.Handled)
+		}
+	}
+}
+
+func TestRememberRefusalsAndRetries(t *testing.T) {
+	for name, tc := range map[string]struct {
+		err     error
+		handled bool
+		reply   string
+	}{
+		"a secret is answered":   {&rulebook.RefusedError{Code: rulebook.TextHasSecret}, true, "@Smana: The rule looks like it contains a secret"},
+		"links are answered":     {rulebook.ErrLinked, true, "are links here"},
+		"a busy file is retried": {rulebook.ErrBusy, false, ""},
+		"an outage is retried":   {errors.New("boom"), false, ""},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
+			f.err = tc.err
+			_, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk)
+			if (err == nil) != tc.handled || slices.Contains(tk.Status.Handled, 601) != tc.handled {
+				t.Fatalf("err %v, handled %v", err, tk.Status.Handled)
+			}
+			if tc.handled && (len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, tc.reply)) {
+				t.Fatalf("outbox = %+v", tk.Status.Outbox)
+			}
+		})
+	}
+}
+
+func TestForgetSaysWhereRulesLive(t *testing.T) {
+	g, tk, f := ruleRig(t, "Smana", "/factory forget L-3")
+	if _, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
+		t.Fatal(err)
+	}
+	if len(f.rules) != 0 || len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, "delete the line there") {
+		t.Fatalf("rules %v, outbox %+v", f.rules, tk.Status.Outbox)
+	}
+}
+
+func TestRememberIsAnsweredOnce(t *testing.T) {
+	g, _, f := ruleRig(t, "Smana", "/factory remember Run x")
+	req := ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}
+	for range 2 {
+		if _, err := g.r.Reconcile(t.Context(), req); err != nil {
+			t.Fatal(err)
+		}
+		g.r.ruleScans.forget("3buqdlot") // as a restarted factory
+	}
+	if len(f.rules) != 1 {
+		t.Fatalf("%d proposals", len(f.rules))
+	}
+}
+
+func TestTheWindowClosesAfter14Days(t *testing.T) {
+	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
+	tk.Status.PhaseSince.Time = now.Add(-15 * 24 * time.Hour)
+	if requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil || requeue != 0 || len(f.rules) != 0 || len(g.f.Calls()) != 0 {
+		t.Fatalf("requeue %v, err %v, %d rules, calls %v", requeue, err, len(f.rules), g.f.Calls())
+	}
+}
+
+func TestAStoppedTaskReadsNoCommand(t *testing.T) {
+	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
+	tk.Status.Phase = v1alpha1.PhaseStopped
+	if requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil || requeue != 0 || len(f.rules) != 0 || len(g.f.Calls()) != 0 {
+		t.Fatalf("requeue %v, err %v, %d rules, calls %v", requeue, err, len(f.rules), g.f.Calls())
+	}
+}
+
+func TestAStatusConflictReadsTheCommandsAgain(t *testing.T) {
+	tk := doneTask(48 * time.Hour)
+	tk.Status.PullRequest = nil
+	fl := &fakeRules{}
+	g := newRig(t, tk)
+	g.r.Rules = fl
+	g.f.SetComments(7, forge.Comment{ID: 701, Author: "Smana", Body: "/factory remember Run checks", At: now.Add(-time.Minute)})
+
+	failOnce := true
+	g.r.Client = &conflictStatusClient{
+		Client: g.c,
+		fail: func() bool {
+			if failOnce {
+				failOnce = false
+				return true
+			}
+			return false
+		},
+	}
+
+	// First Reconcile hits 409 Conflict on Status().Update: must clear ruleScans so immediate replay re-scans.
+	res, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
+	if err != nil || res.RequeueAfter != conflictRequeue {
+		t.Fatalf("conflict reconcile = (%+v, %v), want conflictRequeue", res, err)
+	}
+	if !g.r.ruleScans.due(tk.Name, now, rulePoll) {
+		t.Fatal("ruleScans must be cleared after Status().Update failure")
+	}
+
+	// Immediate replay (same timestamp) re-scans and persists Handled + posts reply.
+	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
+		t.Fatalf("replay reconcile: %v", err)
+	}
+	if len(fl.rules) != 2 || len(eventCommentBodies(g.f, 7)) != 2 || !strings.Contains(eventCommentBodies(g.f, 7)[1], "Proposed in #57") {
+		t.Fatalf("rules=%d comments=%q", len(fl.rules), eventCommentBodies(g.f, 7))
+	}
+}
+
+type conflictStatusClient struct {
+	client.Client
+	fail func() bool
+}
+
+func (c *conflictStatusClient) Status() client.SubResourceWriter {
+	return &conflictStatusWriter{SubResourceWriter: c.Client.Status(), fail: c.fail}
+}
+
+type conflictStatusWriter struct {
+	client.SubResourceWriter
+	fail func() bool
+}
+
+func (w *conflictStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
+	if w.fail != nil && w.fail() {
+		return apierrors.NewConflict(schema.GroupResource{Group: "factory.maku.ogenki.io", Resource: "tasks"}, obj.GetName(), errors.New("conflict"))
+	}
+	return w.SubResourceWriter.Update(ctx, obj, opts...)
+}
+
+func TestParseRuleCommand(t *testing.T) {
+	cases := []struct {
+		name string
+		body string
+		want ruleCommand
+		ok   bool
+	}{
+		{
+			name: "remember single line",
+			body: "/factory remember Run x",
+			want: ruleCommand{Verb: "remember", Text: "Run x"},
+			ok:   true,
+		},
+		{
+			name: "remember multi-line up to blank line",
+			body: "/factory remember Run x\nwhen charts change.\n\nThanks!",
+			want: ruleCommand{Verb: "remember", Text: "Run x when charts change."},
+			ok:   true,
+		},
+		{
+			name: "remember CRLF multi-line",
+			body: "/factory remember Run x\r\nwhen charts change.\r\n",
+			want: ruleCommand{Verb: "remember", Text: "Run x when charts change."},
+			ok:   true,
+		},
+		{
+			name: "remember after prose",
+			body: "Looks good.\n\n/factory remember Run x",
+			want: ruleCommand{Verb: "remember", Text: "Run x"},
+			ok:   true,
+		},
+		{
+			name: "remember stops before code fence",
+			body: "/factory remember Run x\n```\ncode\n```",
+			want: ruleCommand{Verb: "remember", Text: "Run x"},
+			ok:   true,
+		},
+		{
+			name: "quoted remember ignored",
+			body: "> /factory remember x",
+			ok:   false,
+		},
+		{
+			name: "fenced backticks remember ignored",
+			body: "```\n/factory remember x\n```",
+			ok:   false,
+		},
+		{
+			name: "fenced tildes remember ignored",
+			body: "~~~\n/factory remember x\n~~~",
+			ok:   false,
+		},
+		{
+			name: "indented remember ignored",
+			body: " /factory remember x",
+			ok:   false,
+		},
+		{
+			name: "longer verb ignored",
+			body: "/factory rememberx",
+			ok:   false,
+		},
+		{
+			name: "bare remember returns empty text",
+			body: "/factory remember",
+			want: ruleCommand{Verb: "remember", Text: ""},
+			ok:   true,
+		},
+		{
+			name: "bare remember with trailing spaces returns empty text",
+			body: "/factory remember   \nfollowing text",
+			want: ruleCommand{Verb: "remember", Text: ""},
+			ok:   true,
+		},
+		{
+			name: "forget, with the old lesson id",
+			body: "/factory forget L-3",
+			want: ruleCommand{Verb: "forget"},
+			ok:   true,
+		},
+		{
+			name: "bare forget",
+			body: "/factory forget",
+			want: ruleCommand{Verb: "forget"},
+			ok:   true,
+		},
+		{
+			name: "quoted forget ignored",
+			body: "> /factory forget L-3",
+			ok:   false,
+		},
+		{
+			name: "fenced forget ignored",
+			body: "```\n/factory forget L-3\n```",
+			ok:   false,
+		},
+	}
+	for _, tc := range cases {
+		t.Run(tc.name, func(t *testing.T) {
+			got, ok := parseRuleCommand(tc.body)
+			if ok != tc.ok || got != tc.want {
+				t.Fatalf("parseRuleCommand(%q) = (%+v, %v), want (%+v, %v)", tc.body, got, ok, tc.want, tc.ok)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/factory/reconciler ./internal/factory/narrate`
Expected: build failure, `undefined: narrate.RuleProposed` and no `Rules` field.

- [ ] **Step 3: Write the answers**

```diff
diff --git a/internal/factory/narrate/rules.go b/internal/factory/narrate/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/narrate/rules.go
@@ -0,0 +1,31 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package narrate
+
+import (
+	"fmt"
+	"strings"
+
+	"github.com/Smana/maku/internal/factory/rulebook"
+)
+
+// RuleProposed answers a `/factory remember` with where the rule is now.
+func RuleProposed(commentID int64, res rulebook.Result) Event {
+	return Event{Key: fmt.Sprintf("rule-proposed-%d", commentID), Class: ClassChanged, Body: res.Sentence()}
+}
+
+// RuleRefused says why a rule was not proposed.
+func RuleRefused(commentID int64, author, why string) Event {
+	if login := strings.TrimPrefix(strings.TrimSpace(author), "@"); login != "" {
+		why = fmt.Sprintf("@%s: %s", login, why)
+	}
+	return Event{Key: fmt.Sprintf("rule-refused-%d", commentID), Class: ClassNeedsYou, Body: why}
+}
+
+// RuleForget answers a `/factory forget`: a rule is removed where it lives.
+func RuleForget(commentID int64, repository string) Event {
+	return Event{
+		Key: fmt.Sprintf("rule-forget-%d", commentID), Class: ClassChanged,
+		Body: fmt.Sprintf("Rules live in [`AGENTS.md`](https://github.com/%s/blob/HEAD/AGENTS.md) now: delete the line there to remove one.", repository),
+	}
+}
```

- [ ] **Step 4: Write the command**

```bash
git rm internal/factory/reconciler/lessoncmd.go internal/factory/narrate/lessons.go
```

````diff
diff --git a/internal/factory/reconciler/rules.go b/internal/factory/reconciler/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/rules.go
@@ -0,0 +1,248 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"cmp"
+	"context"
+	"errors"
+	"fmt"
+	"slices"
+	"strings"
+	"sync"
+	"time"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/narrate"
+	"github.com/Smana/maku/internal/factory/rulebook"
+)
+
+const (
+	cmdRemember = "/factory remember"
+	cmdForget   = "/factory forget"
+
+	// ruleWindow is how long after a task ends its issue and pull request are still read for them.
+	ruleWindow = 14 * 24 * time.Hour
+	// rulePoll is how often an ended task is read within ruleWindow.
+	rulePoll = 10 * time.Minute
+)
+
+// RuleProposer proposes a rule on a repository's AGENTS.md; *rulebook.Service implements it.
+type RuleProposer interface {
+	Propose(ctx context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error)
+}
+
+// ruleWindowOpen reports whether rule commands should be read for t at now: always true while
+// non-terminal, and for 14 days after entering a terminal phase other than PhaseStopped (superseded
+// or cancelled tasks do not poll comments).
+func ruleWindowOpen(t *v1alpha1.Task, now time.Time) bool {
+	if t.Status.Phase == v1alpha1.PhaseStopped {
+		return false
+	}
+	if !v1alpha1.TerminalPhase(t.Status.Phase) {
+		return true
+	}
+	return t.Status.PhaseSince != nil && now.Sub(t.Status.PhaseSince.Time) <= ruleWindow
+}
+
+// ruleScans throttles per-process GitHub scans for rule commands so repeated reconciles
+// within the scan interval (30s non-terminal, 10m terminal) do not re-fetch comments.
+// Failed scans are not recorded so controller-runtime backoff retries immediately.
+type ruleScans struct {
+	mu   sync.Mutex
+	last map[string]time.Time
+}
+
+func (s *ruleScans) due(task string, now time.Time, every time.Duration) bool {
+	s.mu.Lock()
+	defer s.mu.Unlock()
+	last, ok := s.last[task]
+	if !ok || now.Before(last) {
+		return true
+	}
+	return now.Sub(last) >= every
+}
+
+func (s *ruleScans) mark(task string, now time.Time) {
+	s.mu.Lock()
+	defer s.mu.Unlock()
+	if s.last == nil {
+		s.last = map[string]time.Time{}
+	}
+	s.last[task] = now
+}
+
+func (s *ruleScans) forget(task string) {
+	s.mu.Lock()
+	defer s.mu.Unlock()
+	delete(s.last, task)
+}
+
+type ruleComment struct {
+	comment   forge.Comment
+	number    int
+	sourceURL string
+	cmd       ruleCommand
+}
+
+// ruleCommands reads `/factory remember` and `/factory forget` comments from the task's pull
+// request (when present) and issue, executes them against the broker, marks each processed comment
+// handled before queuing its reply in status.outbox, and returns the terminal requeue interval
+// while the 14-day window is open.
+func (r *Reconciler) ruleCommands(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (time.Duration, error) {
+	now := r.Now()
+	if r.Rules == nil || !ruleWindowOpen(t, now) {
+		return 0, nil
+	}
+	terminal := v1alpha1.TerminalPhase(t.Status.Phase)
+	var requeue time.Duration
+	if terminal {
+		requeue = rulePoll
+	}
+	if (t.Status.PullRequest == nil || t.Status.PullRequest.Number <= 0) && t.Spec.Issue <= 0 {
+		return requeue, nil
+	}
+	every := heldScanEvery
+	if terminal {
+		every = rulePoll
+	}
+	if !r.ruleScans.due(t.Name, now, every) {
+		return requeue, nil
+	}
+
+	var raw []ruleComment
+	if t.Status.PullRequest != nil && t.Status.PullRequest.Number > 0 {
+		prNum := t.Status.PullRequest.Number
+		pr, err := r.gh(ctx).PullRequest(ctx, prNum)
+		if err != nil {
+			return requeue, err
+		}
+		for _, c := range pr.Comments {
+			raw = append(raw, ruleComment{
+				comment:   c,
+				number:    prNum,
+				sourceURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", t.Spec.Repository, prNum, c.ID),
+			})
+		}
+	}
+	if t.Spec.Issue > 0 {
+		cs, err := r.gh(ctx).RecentComments(ctx, t.Spec.Issue)
+		if err != nil {
+			return requeue, err
+		}
+		for _, c := range cs {
+			raw = append(raw, ruleComment{
+				comment:   c,
+				number:    t.Spec.Issue,
+				sourceURL: fmt.Sprintf("https://github.com/%s/issues/%d#issuecomment-%d", t.Spec.Repository, t.Spec.Issue, c.ID),
+			})
+		}
+	}
+
+	var cands []ruleComment
+	for _, cand := range raw {
+		c := cand.comment
+		if c.Edited || slices.Contains(t.Status.Handled, c.ID) || forge.SameLogin(c.Author, cfg.FactoryLogin) {
+			continue
+		}
+		cmd, ok := parseRuleCommand(c.Body)
+		if !ok {
+			continue
+		}
+		cand.cmd = cmd
+		cands = append(cands, cand)
+	}
+	slices.SortFunc(cands, func(a, b ruleComment) int {
+		if d := a.comment.At.Compare(b.comment.At); d != 0 {
+			return d
+		}
+		return cmp.Compare(a.comment.ID, b.comment.ID)
+	})
+
+	for _, cand := range cands {
+		if err := r.handleRuleComment(ctx, cfg, t, cand); err != nil {
+			return requeue, err
+		}
+	}
+	r.ruleScans.mark(t.Name, now)
+	return requeue, nil
+}
+
+// handleRuleComment answers one command once. A person with write access is enough: the rule is only
+// proposed, and they could open that pull request by hand.
+func (r *Reconciler) handleRuleComment(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, cand ruleComment) error {
+	c := cand.comment
+	allowed := false
+	if r.CanWrite != nil {
+		var err error
+		if allowed, err = r.CanWrite(ctx, t.Spec.Repository, c.Author); err != nil {
+			return err
+		}
+	}
+	if !allowed {
+		r.refuseInput(cfg, t, c.ID, c.Author, cand.number, "`/factory "+cand.cmd.Verb+"`")
+		return nil
+	}
+	if cand.cmd.Verb == "forget" {
+		markHandled(t, c.ID)
+		narrateOn(t, cand.number, narrate.RuleForget(c.ID, t.Spec.Repository))
+		return nil
+	}
+	res, err := r.Rules.Propose(ctx, t.Spec.Repository, rulebook.Rule{Text: cand.cmd.Text, Source: cand.sourceURL, Ref: cand.number})
+	if err != nil {
+		_, why, known := rulebook.Explain(err)
+		if !known || errors.Is(err, rulebook.ErrBusy) {
+			return err // the pass is tried again
+		}
+		markHandled(t, c.ID)
+		narrateOn(t, cand.number, narrate.RuleRefused(c.ID, c.Author, why))
+		return nil
+	}
+	markHandled(t, c.ID)
+	narrateOn(t, cand.number, narrate.RuleProposed(c.ID, res))
+	return nil
+}
+
+// ruleCommand is a parsed `/factory remember` or `/factory forget` comment command.
+type ruleCommand struct {
+	Verb string // "remember" or "forget"
+	Text string // the rule; empty for a bare `/factory remember`
+}
+
+// parseRuleCommand parses `/factory remember <text>` (with multi-line continuation up to a
+// blank line or code fence) or `/factory forget` using the same fence, quote, and line
+// anchoring rules as commandLine.
+func parseRuleCommand(body string) (ruleCommand, bool) {
+	lines := strings.Split(body, "\n")
+	fenced := false
+	for i, raw := range lines {
+		if l := strings.TrimSpace(raw); strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
+			fenced = !fenced
+			continue
+		}
+		if fenced {
+			continue
+		}
+		trimmed := strings.TrimRight(raw, " \t\r")
+		if trimmed == cmdRemember {
+			return ruleCommand{Verb: "remember"}, true
+		}
+		if rest, ok := strings.CutPrefix(trimmed, cmdRemember+" "); ok {
+			parts := []string{strings.TrimSpace(rest)}
+			for _, cont := range lines[i+1:] {
+				c := strings.TrimSpace(cont)
+				if c == "" || strings.HasPrefix(c, "```") || strings.HasPrefix(c, "~~~") {
+					break
+				}
+				parts = append(parts, c)
+			}
+			return ruleCommand{Verb: "remember", Text: strings.Join(parts, " ")}, true
+		}
+		if trimmed == cmdForget || strings.HasPrefix(trimmed, cmdForget+" ") {
+			return ruleCommand{Verb: "forget"}, true
+		}
+	}
+	return ruleCommand{}, false
+}
````

- [ ] **Step 5: Use it, and leave only recall in `lessons.go`**

From `internal/factory/reconciler/lessons.go`, delete `lessonWindowOpen`, `lessonCommands`, `handleLessonCandidate`, `replyLessonError`, `lessonScans` with its methods, and `lessonCandidate`. `LessonClient`, `defaultRecallTimeout` and `recallFor` stay until Task 9. Then:

```diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -913,7 +913,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	apiSrv.Redact = redactor
 	// One service for both doors: its lock is what keeps two rules from writing the file at once.
 	rules := &rulebook.Service{Git: conns.rulesGit, Redact: redactor}
-	apiSrv.Rules = rules
+	apiSrv.Rules, rec.Rules = rules, rules // the manager has not started: rec reads it from its first pass
 	codifyGit := func(repo string) (promote.Git, bool) { return conns.writeGit(repo) }
 	apiSrv.Codify = &codify.Service{Git: codifyGit}
 	proposal := func(ctx context.Context, t *factoryv1.Task) (string, error) {
diff --git a/internal/factory/reconciler/reconciler.go b/internal/factory/reconciler/reconciler.go
--- a/internal/factory/reconciler/reconciler.go
+++ b/internal/factory/reconciler/reconciler.go
@@ -275,6 +275,8 @@ type Reconciler struct {
 	// Evidence takes task evidence for skill recommendations; nil posts none.
 	Evidence EvidenceSink
 	Lessons  LessonClient
+	// Rules proposes what `/factory remember` teaches; nil reads no such command.
+	Rules RuleProposer
 	// SkillRequests reads the lessons a skill request codifies and marks them on its pull request
 	// (skills design D11); nil reads none.
 	SkillRequests SkillRequestClient
@@ -344,7 +346,7 @@ type Reconciler struct {
 	auditStates   sync.Map // the last auditRead of each policy, by auditKey: what audit_pending waits on
 	mon           monitorCache
 	held          heldScans
-	lessonScans   lessonScans
+	ruleScans     ruleScans
 	prEvidence    prEvidenceCache
 	diffs         diffCache // the diffs of the heads whose tasks wait on a check
 	recallTimeout time.Duration
@@ -403,7 +405,7 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 	// maintainer's factory/revert its action, and a monitored merge its verdict, even after the
 	// task itself has ended.
 	watchWait := r.revertable(cfg, &t) || r.revertPending(&t) || r.monitorDue(cfg, &t) || r.noopRetryable(&t) || r.reportFixable(&t)
-	lessonWait := r.Lessons != nil && lessonWindowOpen(&t, r.Now())
+	ruleWait := r.Rules != nil && ruleWindowOpen(&t, r.Now())
 	var closeDue bool
 	var closeWait time.Duration
 	if ended {
@@ -412,7 +414,7 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 			return ctrl.Result{}, rerr
 		}
 	}
-	if ended && !watchWait && !lessonWait && len(t.Status.Outbox) == 0 && !r.spanDue(&t) && !r.settling(&t) && !r.factsDueCtx(ctx, cfg, &t) && !r.spendFinalDue(cfg, &t) && !r.statusCommentDueCtx(ctx, cfg, &t) && !closeDue && t.Status.LatestSnapshotTag == nil {
+	if ended && !watchWait && !ruleWait && len(t.Status.Outbox) == 0 && !r.spanDue(&t) && !r.settling(&t) && !r.factsDueCtx(ctx, cfg, &t) && !r.spendFinalDue(cfg, &t) && !r.statusCommentDueCtx(ctx, cfg, &t) && !closeDue && t.Status.LatestSnapshotTag == nil {
 		left := closeWait
 		// CD23's one timed requeue: the instant a terminal task's dollars are final, never a poll.
 		// Only an instant still ahead is scheduled — past it the pass below owes the fact, and
@@ -429,8 +431,8 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 	fx := &effects{}
 	stepCtx := context.WithValue(ctx, effectsKey{}, fx)
 	var lerr error
-	if lessonWait {
-		_, lerr = r.lessonCommands(stepCtx, cfg, &t)
+	if ruleWait {
+		_, lerr = r.ruleCommands(stepCtx, cfg, &t)
 	}
 	switch {
 	case !ended, watchWait:
@@ -463,7 +465,7 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 		r.capOutbox(&t)
 		if uerr := r.Client.Status().Update(ctx, &t); uerr != nil {
 			r.mon.forget(t.Name) // the pass was not recorded: its retry must not wait out the throttle
-			r.lessonScans.forget(t.Name)
+			r.ruleScans.forget(t.Name)
 			if err == nil && apierrors.IsConflict(uerr) {
 				// #452: the task changed under the pass: an expected retry, not an error. Nothing
 				// was recorded, so the replay re-reads the task and decides again.
@@ -551,25 +553,25 @@ func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Resu
 				closeLeft = wait
 			}
 		}
-		var lessonRequeue time.Duration
-		if r.Lessons != nil && lessonWindowOpen(&t, r.Now()) {
-			lessonRequeue = lessonTerminalPoll
+		var ruleRequeue time.Duration
+		if r.Rules != nil && ruleWindowOpen(&t, r.Now()) {
+			ruleRequeue = rulePoll
 		}
 		// The revert watch polls: a revert PR merges, closes or stalls on GitHub's clock, not ours.
 		if err == nil && (r.revertable(cfg, &t) || r.revertPending(&t) || r.reportFixable(&t)) {
-			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(cfg.Poll.Tasks.Duration, spanWait), finalWait), lessonRequeue)}, nil
+			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(cfg.Poll.Tasks.Duration, spanWait), finalWait), ruleRequeue)}, nil
 		}
 		if err == nil && r.settling(&t) {
 			wait := r.settleLeft(cfg, &t) // for the settle, at its window, unless a merge under watch is due sooner
 			if r.monitorDue(cfg, &t) {
 				wait = min(wait, monitorEvery)
 			}
-			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(wait, spanWait), finalWait), lessonRequeue)}, nil
+			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(wait, spanWait), finalWait), ruleRequeue)}, nil
 		}
 		if err == nil && r.monitorDue(cfg, &t) && (closeLeft <= 0 || closeLeft > monitorEvery) {
-			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(monitorEvery, spanWait), finalWait), lessonRequeue)}, nil // a merge under watch is read on its own clock
+			return ctrl.Result{RequeueAfter: soonest(soonest(soonest(monitorEvery, spanWait), finalWait), ruleRequeue)}, nil // a merge under watch is read on its own clock
 		}
-		return ctrl.Result{RequeueAfter: soonest(soonest(soonest(closeLeft, spanWait), finalWait), lessonRequeue)}, err // closeLeft: the revert window or a driving person (#56)
+		return ctrl.Result{RequeueAfter: soonest(soonest(soonest(closeLeft, spanWait), finalWait), ruleRequeue)}, err // closeLeft: the revert window or a driving person (#56)
 	}
 	if err != nil {
 		return ctrl.Result{}, err
```

- [ ] **Step 6: Run the tests**

Run: `go build ./... && go test ./internal/factory/reconciler ./internal/factory/narrate ./internal/app`
Expected: `ok` three times

- [ ] **Step 7: Commit**

```bash
git add -A internal/factory/reconciler internal/factory/narrate internal/app
git commit -m "feat(factory)!: /factory remember proposes a rule in a pull request"
```

### Task 4: The broker's routes

**Files:**

- Create: `internal/humanapi/rules.go`
- Modify: `internal/humanapi/server.go`, `internal/app/broker.go`
- Test: `internal/humanapi/rules_test.go`

**Interfaces:**

- Consumes: `runrequest.Factory.ProposeRule` (Task 2), through `humanapi.RuleProposer`.
- Produces: `GET /api/rooms/{id}/rules` → `{repository, canTeach}`; `POST /api/rules` `{repository, text, roomID?, seq?}` → `{status, message, number?, url?}`.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/humanapi/rules_test.go b/internal/humanapi/rules_test.go
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/rules_test.go
@@ -0,0 +1,153 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"net/http"
+	"path/filepath"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/factory/rulebook"
+	"github.com/Smana/maku/internal/fanout"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+type fakeRules struct {
+	got    []runrequest.RuleRequest
+	tokens []string
+	err    error
+}
+
+func (f *fakeRules) ProposeRule(_ context.Context, token string, in runrequest.RuleRequest) (rulebook.Result, error) {
+	if token == "" {
+		return rulebook.Result{}, runrequest.ErrForbidden
+	}
+	f.tokens = append(f.tokens, token)
+	f.got = append(f.got, in)
+	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: in.Text, Number: 57}, f.err
+}
+
+func rulesSetup(t *testing.T, f *fakeRules) env {
+	t.Helper()
+	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
+		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
+		w.writes = map[string][]string{"Smana/maku": {"bob"}}
+		w.gate(s)
+		s.Humans = tokenAuth{} // the factory is asked with the person's own token
+		if f != nil {
+			s.Rules = f
+		}
+	})
+}
+
+func TestRoomRulesSaysWhoMayTeach(t *testing.T) {
+	for name, tc := range map[string]struct {
+		who  string
+		f    *fakeRules
+		want string
+	}{
+		"a writer": {"bob", &fakeRules{}, `"canTeach":true`}, "a reader": {"alice", &fakeRules{}, `"canTeach":false`},
+		"no factory": {"bob", nil, `"canTeach":false`},
+	} {
+		t.Run(name, func(t *testing.T) {
+			code, body := sendJSON(t, rulesSetup(t, tc.f), http.MethodGet, "/api/rooms/"+roomID+"/rules", as(tc.who, false), nil)
+			if code != http.StatusOK || !strings.Contains(body, tc.want) || !strings.Contains(body, `"repository":"Smana/maku"`) {
+				t.Fatalf("%d %s, want %s", code, body, tc.want)
+			}
+		})
+	}
+}
+
+func TestTeachRule(t *testing.T) {
+	for name, tc := range map[string]struct {
+		who  string
+		body map[string]any
+		err  error
+		code int
+		want string
+		sent int
+	}{
+		"a writer, from a room":     {"bob", map[string]any{"repository": "Smana/maku", "text": "Run it.", "roomID": roomID, "seq": 4}, nil, 200, `Proposed in #57`, 1},
+		"a writer, from the CLI":    {"bob", map[string]any{"repository": "Smana/maku", "text": "Run it."}, nil, 200, `"number":57`, 1},
+		"a reader":                  {"alice", map[string]any{"repository": "Smana/maku", "text": "Run it."}, nil, 403, "You need write access to Smana/maku", 0},
+		"another repository's room": {"bob", map[string]any{"repository": "Smana/other", "text": "x", "roomID": roomID}, nil, 403, "write access", 0},
+		"the factory's refusal": {"bob", map[string]any{"repository": "Smana/maku", "text": "x"},
+			&runrequest.RuleRefusedError{Status: 422, Reason: "text_has_secret", Message: "No secrets."}, 422, "No secrets.", 1},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := &fakeRules{err: tc.err}
+			code, body := sendJSON(t, rulesSetup(t, f), http.MethodPost, "/api/rules", as(tc.who, false), tc.body)
+			if code != tc.code || !strings.Contains(body, tc.want) || len(f.got) != tc.sent {
+				t.Fatalf("%d %s, %d sent", code, body, len(f.got))
+			}
+			if tc.body["roomID"] != nil && tc.sent == 1 && (f.got[0].RoomID != roomID || f.got[0].Seq != 4) {
+				t.Fatalf("sent %+v", f.got[0])
+			}
+		})
+	}
+}
+
+// Under human.mode local, the unsponsored local operator proposes rules with the broker's factory
+// token (D33), reusing LocalSkills.TokenFile; without one, roomRules hides the button and POST fails
+// cleanly with the setup instructions.
+func TestRulesLocalOperator(t *testing.T) {
+	body := map[string]any{"repository": "Smana/maku", "text": "Run it."}
+	for name, tc := range map[string]struct {
+		local     bool
+		file      func(*testing.T) string
+		who       http.Header
+		err       error
+		canTeach  string
+		postCode  int
+		want      string
+		sentToken string
+	}{
+		"configured local operator": {
+			true, func(t *testing.T) string { return tokenFile(t, "sys-token\n") }, as("local", false), nil,
+			`"canTeach":true`, 200, "Proposed in #57", "sys-token",
+		},
+		"no token file configured": {
+			true, func(*testing.T) string { return "" }, as("local", false), nil,
+			`"canTeach":false`, 503, "rules_unconfigured", "",
+		},
+		"missing token file": {
+			true, func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }, as("local", false), nil,
+			`"canTeach":true`, 503, "rules_unavailable", "",
+		},
+		"factory rejects token (401)": {
+			true, func(t *testing.T) string { return tokenFile(t, "sys-token") }, as("local", false),
+			&runrequest.RuleRefusedError{Status: http.StatusUnauthorized, Reason: "unauthenticated"},
+			`"canTeach":true`, 503, "api.systemIssuerMode", "sys-token",
+		},
+		"factory omits systemRepositories (403)": {
+			true, func(t *testing.T) string { return tokenFile(t, "sys-token") }, as("local", false),
+			&runrequest.RuleRefusedError{Status: http.StatusForbidden, Reason: "not_permitted"},
+			`"canTeach":true`, 503, "api.systemRepositories", "sys-token",
+		},
+		"local ID outside local mode": {
+			false, func(*testing.T) string { return "" }, as("local", true), nil,
+			`"canTeach":false`, 403, "write access", "",
+		},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := &fakeRules{err: tc.err}
+			e := rulesSetup(t, f)
+			if tc.local {
+				e.srv.LocalSkills = &LocalSkillReads{TokenFile: tc.file(t)}
+			}
+			code, rb := sendJSON(t, e, http.MethodGet, "/api/rooms/"+roomID+"/rules", tc.who, nil)
+			if code != http.StatusOK || !strings.Contains(rb, tc.canTeach) {
+				t.Fatalf("GET rules = %d %s, want %s", code, rb, tc.canTeach)
+			}
+			code, pb := sendJSON(t, e, http.MethodPost, "/api/rules", tc.who, body)
+			if code != tc.postCode || !strings.Contains(pb, tc.want) {
+				t.Fatalf("POST rules = %d %s, want %d %q", code, pb, tc.postCode, tc.want)
+			}
+			if tc.sentToken == "" && len(f.tokens) != 0 || tc.sentToken != "" && (len(f.tokens) != 1 || f.tokens[0] != tc.sentToken) {
+				t.Fatalf("tokens = %q, want %q", f.tokens, tc.sentToken)
+			}
+		})
+	}
+}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/humanapi -run Rule`
Expected: build failure, no `Rules` field on `Server`.

- [ ] **Step 3: Write the routes**

```diff
diff --git a/internal/app/broker.go b/internal/app/broker.go
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -437,6 +437,7 @@ func serveBroker(ctx context.Context, log *slog.Logger, getenv func(string) stri
 		factoryClient := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
 		humans.SkillCatalogue = factoryClient
 		humans.Capabilities = factoryClient
+		humans.Rules = factoryClient
 		humans.LocalSkills = localSkillReads(cfg)
 	}
 	api.Capabilities, api.CapabilityClient = st, fconfig.PrincipalFactory
diff --git a/internal/humanapi/rules.go b/internal/humanapi/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/humanapi/rules.go
@@ -0,0 +1,167 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"net/http"
+	"strings"
+
+	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/rulebook"
+	"github.com/Smana/maku/internal/runrequest"
+)
+
+// localRulesMessage tells an operator how to enable proposing rules under human.mode local.
+const localRulesMessage = "Teaching rules under human.mode local needs the broker's factory token: set the maku chart's " +
+	"broker.hardening.forgeRead.audience to agent-factory, the factory's api.systemIssuerMode: tokenreview " +
+	"(or api.systemIssuer and api.systemJWKS) with the broker's ServiceAccount mapped to system:broker in " +
+	"api.systemPrincipals, and list the repository under api.systemRepositories.system:broker."
+
+// RuleProposer proposes a rule on a repository's AGENTS.md through the factory, with the person's own
+// token (or the broker's under human.mode local); runrequest.Factory implements it.
+type RuleProposer interface {
+	ProposeRule(ctx context.Context, accessToken string, in runrequest.RuleRequest) (rulebook.Result, error)
+}
+
+// ruleAnswer is POST /api/rules's answer: where the rule is, and the sentence every surface shows.
+type ruleAnswer struct {
+	rulebook.Result
+	Message string `json:"message"`
+}
+
+// ruleRoom reads the room of a rules request, answering w itself when it cannot.
+func (s *Server) ruleRoom(w http.ResponseWriter, err error) {
+	if errors.Is(err, errNoSuchRoom) {
+		writeLessonError(w, http.StatusNotFound, "no_room", "Open a room you can read and try again.")
+		return
+	}
+	writeLessonError(w, http.StatusServiceUnavailable, "room_unavailable", "The room could not be read right now; retry in a moment.")
+}
+
+// roomRules: GET /api/rooms/{id}/rules, whether the viewer may teach a rule from this room, and on
+// which repository. An access check that fails says no.
+func (s *Server) roomRules(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.principal(w, r)
+	if !ok || !s.lessonRateLimit(w, r, p) {
+		return
+	}
+	id := r.PathValue("id")
+	if !envelope.ValidID(id) {
+		s.ruleRoom(w, errNoSuchRoom)
+		return
+	}
+	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
+	defer cancel()
+	room, _, _, err := s.readRoom(ctx, id, p)
+	if err != nil {
+		s.ruleRoom(w, err)
+		return
+	}
+	out := struct {
+		Repository string `json:"repository"`
+		CanTeach   bool   `json:"canTeach"`
+	}{Repository: room.Spec.Repository}
+	if s.Rules != nil && out.Repository != "" {
+		if s.localSystemRead(p) {
+			out.CanTeach = s.LocalSkills.TokenFile != ""
+		} else if p.AccessToken != "" {
+			if _, write, _, err := s.repoStanding(ctx, p, out.Repository); err == nil {
+				out.CanTeach = write
+			}
+		}
+	}
+	writeJSON(w, out)
+}
+
+// teachRule: POST /api/rules, from a room or the CLI. The factory checks write access (or
+// api.systemRepositories[system:broker] for a local-mode broker) and the text again.
+func (s *Server) teachRule(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.principal(w, r)
+	if !ok || !s.lessonRateLimit(w, r, p) {
+		return
+	}
+	if s.Rules == nil {
+		writeLessonError(w, http.StatusNotFound, "no_factory", "This Maku install has no factory to open the pull request.")
+		return
+	}
+	var in struct {
+		Repository string `json:"repository"`
+		Text       string `json:"text"`
+		RoomID     string `json:"roomID"`
+		Seq        int64  `json:"seq"`
+	}
+	if !decodeLessonJSON(w, r, &in) {
+		return
+	}
+	if len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) || in.Seq < 0 {
+		writeLessonError(w, http.StatusBadRequest, "bad_repository", "Specify a repository in owner/name form.")
+		return
+	}
+	switch _, write, _, err := s.skillRepoStanding(r.Context(), p, in.Repository); {
+	case err != nil:
+		writeLessonError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
+		return
+	case !write:
+		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need write access to %s to propose a rule.", in.Repository))
+		return
+	}
+	tok, system, err := s.skillTokenFor(p)
+	switch {
+	case errors.Is(err, errLocalTokenUnconfigured):
+		writeLessonError(w, http.StatusServiceUnavailable, "rules_unconfigured", localRulesMessage)
+		return
+	case err != nil:
+		s.log().Warn("rules: the broker's factory token is unreadable", errAttr(err))
+		writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The broker's factory token could not be read right now; retry in a moment.")
+		return
+	case !system && tok == "":
+		writeLessonError(w, http.StatusForbidden, "not_permitted", fmt.Sprintf("You need write access to %s to propose a rule.", in.Repository))
+		return
+	}
+	req := runrequest.RuleRequest{Repository: in.Repository, Text: in.Text}
+	if in.RoomID != "" {
+		if !envelope.ValidID(in.RoomID) {
+			s.ruleRoom(w, errNoSuchRoom)
+			return
+		}
+		ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
+		room, _, _, err := s.readRoom(ctx, in.RoomID, p)
+		cancel()
+		if err != nil {
+			s.ruleRoom(w, err)
+			return
+		}
+		if !strings.EqualFold(room.Spec.Repository, in.Repository) {
+			writeLessonError(w, http.StatusBadRequest, "room_repository_mismatch", "Propose the rule on the room's own repository.")
+			return
+		}
+		req.RoomID, req.Seq = in.RoomID, in.Seq
+		if t := room.Status.Task; t != nil {
+			req.Ref = int(t.Issue)
+		}
+	}
+	res, err := s.Rules.ProposeRule(r.Context(), tok, req)
+	if err != nil {
+		var refused *runrequest.RuleRefusedError
+		if system && errors.As(err, &refused) && refused.Status == http.StatusUnauthorized {
+			writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The factory did not accept the broker's token; "+
+				"check the factory's api.systemIssuerMode and api.systemPrincipals, and that it can reach the Kubernetes API.")
+			return
+		}
+		if system && errors.As(err, &refused) && refused.Status == http.StatusForbidden {
+			writeLessonError(w, http.StatusServiceUnavailable, "rules_unconfigured", localRulesMessage)
+			return
+		}
+		if errors.As(err, &refused) && refused.Message != "" {
+			writeLessonError(w, refused.Status, refused.Reason, refused.Message)
+			return
+		}
+		s.log().Warn("propose rule failed", "repository", logSafe(in.Repository), errAttr(err))
+		writeLessonError(w, http.StatusServiceUnavailable, "rules_unavailable", "The rule could not be proposed right now; retry in a moment.")
+		return
+	}
+	writeJSON(w, ruleAnswer{Result: res, Message: res.Sentence()})
+}
diff --git a/internal/humanapi/server.go b/internal/humanapi/server.go
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -287,8 +287,10 @@ type Server struct {
 	// Nil takes config.DefaultRoomActs ([answer, retry]).
 	RoomActs []string
 	// Lessons serves repository lessons when LearningEnabled is true; GET /learning is always served.
-	Lessons         LessonStore
-	Codify          LessonCodifier
+	Lessons LessonStore
+	Codify  LessonCodifier
+	// Rules proposes taught rules through the factory; nil serves none.
+	Rules           RuleProposer
 	LearningEnabled bool
 	LessonRedactor  *redact.Redactor
 	// Skills is the run skills' stop and bookkeeping (run skills plan 2); nil turns the Skills tab off.
@@ -452,6 +454,8 @@ func (s *Server) Routes() http.Handler {
 		}
 	}
 	mux.HandleFunc("GET /api/rooms/{id}/events", s.roomEvents)
+	mux.HandleFunc("GET /api/rooms/{id}/rules", s.roomRules)
+	mux.HandleFunc("POST /api/rules", s.teachRule)
 	mux.HandleFunc("GET /api/lessons", s.listLessons)
 	mux.HandleFunc("POST /api/lessons", s.teachLesson)
 	mux.HandleFunc("PATCH /api/lessons/{owner}/{name}/{number}", s.editLesson)
```

- [ ] **Step 4: Run the tests**

Run: `go build ./... && go test ./internal/humanapi`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi internal/app/broker.go
git commit -m "feat(broker): serve the rule routes"
```

### Task 5: The CLI

**Files:**

- Create: `internal/maku/rules.go`
- Modify: `internal/app/maku.go`, `internal/app/maku_lessons.go`, `internal/app/maku_skills.go`
- Test: `internal/app/maku_rules_test.go`, `internal/app/maku_lessons_test.go`

**Interfaces:**

- Consumes: `POST /api/rules` (Task 4).
- Produces: top-level `maku teach <text> [--repo owner/name] [--json]`, `maku skills [--repo owner/name] [--json]`, and `maku skill <name> [stop --reason R | resume] [--repo owner/name] [--json]` (preserving offline `maku skill install`), with `maku learning teach|skills|skill` kept as compatibility aliases. `--class` and `--paths` go.

> **Important:** In `internal/app/maku.go:378`, `case "skill":` runs **before** config and login so `maku skill install` works offline. Keep `args[0] == "install"` on that offline path, and let every other `skill` invocation fall through to the authenticated switch beside `teach`, `skills`, and `learning`.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/app/maku_lessons_test.go b/internal/app/maku_lessons_test.go
--- a/internal/app/maku_lessons_test.go
+++ b/internal/app/maku_lessons_test.go
@@ -128,14 +128,6 @@ func TestLearningIsDispatched(t *testing.T) {
 		t.Fatalf("output missing L-1:\n%s", out.String())
 	}
 
-	out.Reset()
-	if err := m.Run(t.Context(), []string{"learning", "teach", "--repo", "o/n", "--class", "docs", "--paths", "charts/**", "Check charts."}); err != nil {
-		t.Fatalf("learning teach: %v", err)
-	}
-	if !strings.Contains(out.String(), "L-2") {
-		t.Fatalf("teach output missing L-2:\n%s", out.String())
-	}
-
 	out.Reset()
 	if err := m.Run(t.Context(), []string{"learning", "show", "--repo", "o/n", "L-1"}); err != nil {
 		t.Fatalf("learning show: %v", err)
@@ -340,14 +332,6 @@ func TestLearningJSONOutput(t *testing.T) {
 		t.Fatalf("list --json = %s, want %s", out.String(), b.listBody)
 	}
 
-	out.Reset()
-	if err := m.Run(t.Context(), []string{"learning", "teach", "--repo", "o/n", "--json", "Check charts."}); err != nil {
-		t.Fatalf("learning teach --json: %v", err)
-	}
-	if strings.TrimSpace(out.String()) != b.postBody {
-		t.Fatalf("teach --json = %s, want %s", out.String(), b.postBody)
-	}
-
 	out.Reset()
 	if err := m.Run(t.Context(), []string{"learning", "stop", "--repo", "o/n", "--json", "L-1"}); err != nil {
 		t.Fatalf("learning stop --json: %v", err)
diff --git a/internal/app/maku_rules_test.go b/internal/app/maku_rules_test.go
new file mode 100644
--- /dev/null
+++ b/internal/app/maku_rules_test.go
@@ -0,0 +1,91 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package app
+
+import (
+	"bytes"
+	"encoding/json"
+	"errors"
+	"net/http"
+	"net/http/httptest"
+	"path/filepath"
+	"strings"
+	"testing"
+	"time"
+
+	"golang.org/x/oauth2"
+
+	"github.com/Smana/maku/internal/maku"
+)
+
+func TestTeachAndLearningTeachProposeARule(t *testing.T) {
+	var got map[string]string
+	status := http.StatusOK
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		if r.Method+" "+r.URL.Path != "POST /api/rules" {
+			t.Errorf("%s %s", r.Method, r.URL.Path)
+		}
+		_ = json.NewDecoder(r.Body).Decode(&got)
+		w.WriteHeader(status)
+		_, _ = w.Write([]byte(`{"status":"proposed","number":57,"url":"https://github.com/o/n/pull/57","message":"Proposed in #57."}`))
+	}))
+	defer srv.Close()
+	dir := t.TempDir()
+	if err := errors.Join(
+		maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: srv.URL, HumanMode: maku.HumanModeLocal}),
+		maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)})); err != nil {
+		t.Fatal(err)
+	}
+	var out bytes.Buffer
+	m := Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &out}
+
+	for _, prefix := range [][]string{{"teach"}, {"learning", "teach"}} {
+		out.Reset()
+		args := append(append([]string{}, prefix...), "--repo", "o/n", "Run", "task check.")
+		if err := m.Run(t.Context(), args); err != nil {
+			t.Fatalf("%v: %v", prefix, err)
+		}
+		if out.String() != "Proposed in #57.\nhttps://github.com/o/n/pull/57\n" || got["repository"] != "o/n" || got["text"] != "Run task check." {
+			t.Fatalf("%v: out %q, sent %v", prefix, out.String(), got)
+		}
+	}
+	status = http.StatusForbidden
+	if err := m.Run(t.Context(), []string{"teach", "--repo", "o/n", "x"}); err == nil || !strings.Contains(err.Error(), "Proposed in #57.") {
+		t.Fatalf("a refusal must print the broker's sentence: %v", err)
+	}
+	for _, args := range [][]string{{"teach", "--repo", "o/n"}, {"teach", "--class", "docs", "x"}, {"learning", "teach", "--class", "docs", "x"}} {
+		var exit *maku.ExitError
+		if err := m.Run(t.Context(), args); !errors.As(err, &exit) || exit.Code != 2 {
+			t.Errorf("%v: %v, want exit 2", args, err)
+		}
+	}
+}
+
+func TestTopLevelSkillsAndOfflineSkillInstall(t *testing.T) {
+	var paths []string
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		paths = append(paths, r.Method+" "+r.URL.Path)
+		_, _ = w.Write([]byte(`{"enabled":true,"skills":[]}`))
+	}))
+	defer srv.Close()
+	dir := t.TempDir()
+	if err := errors.Join(
+		maku.SaveJSON(filepath.Join(dir, "config.json"), &maku.Config{URL: srv.URL, HumanMode: maku.HumanModeLocal}),
+		maku.SaveJSON(filepath.Join(dir, "token.json"), &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)})); err != nil {
+		t.Fatal(err)
+	}
+	var out bytes.Buffer
+	m := Maku{Dir: dir, HC: srv.Client(), Stream: srv.Client(), Out: &out, Err: &out}
+	for _, args := range [][]string{{"skills", "--repo", "o/n"}, {"learning", "skills", "--repo", "o/n"}} {
+		if err := m.Run(t.Context(), args); err != nil {
+			t.Fatalf("%v: %v", args, err)
+		}
+	}
+	if len(paths) != 2 || paths[0] != "GET /api/skills" || paths[1] != "GET /api/skills" {
+		t.Fatalf("paths = %v", paths)
+	}
+	offline := Maku{Dir: t.TempDir(), Out: &out, Err: &out}
+	if err := offline.Run(t.Context(), []string{"skill", "install", "--dir", t.TempDir()}); err != nil {
+		t.Fatalf("skill install offline: %v", err)
+	}
+}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/app -run 'Rule|Teach'`
Expected: FAIL, the command still posts to `/api/lessons`.

- [ ] **Step 3: Change the command**

```diff
diff --git a/internal/app/maku.go b/internal/app/maku.go
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -114,8 +114,8 @@ const makuUsage = `usage: maku <command>
                                   plan a task through the broker, print the workflow card and issue, ask File and start?
                                   [y/N], and file and label it with your gh; --workflow is a maintainer's;
                                   --project links each filed issue under that project's umbrella issue
-  learning teach <text> [--class C] [--paths GLOB]... [--repo owner/name] [--json]
-                                  teach a repository lesson (active from the next run)
+  teach <text> [--repo owner/name] [--json]
+                                  propose a rule for AGENTS.md, in a pull request
   learning list [--state S] [--repo owner/name] [--json]
                                   list repository lessons
   learning show <L-n> [--repo owner/name] [--json]
@@ -154,6 +154,10 @@ const makuUsage = `usage: maku <command>
   routine history [<repo>] <name> [--repo owner/name] [--json]
                                   show recent routine runs and skip diagnostics
+  skills [--repo owner/name] [--json]
+                                  list the repository's run skills: offered, loaded, last load
+  skill <name> [stop --reason R | resume] [--repo owner/name] [--json]
+                                  show a run skill, or stop or resume it
   skill install [--dir .agents/skills]   write the maku-handoff Agent Skill for local coding agents
@@ -376,7 +380,9 @@ func (r Maku) run(ctx context.Context, args []string) error {
 	case "configure":
 		return r.configure(ctx, cfgPath, args)
 	case "skill":
-		return r.skill(args)
+		if len(args) > 0 && args[0] == "install" {
+			return r.skill(args)
+		}
 	case "policy":
 		return r.policy(ctx, args)
@@ -502,6 +508,12 @@ func (r Maku) run(ctx context.Context, args []string) error {
 	case "routine":
 		return r.routine(ctx, c, args)
+	case "teach":
+		return r.learningTeach(ctx, c, args)
+	case "skills":
+		return r.learningSkills(ctx, c, args)
+	case "skill":
+		return r.learningSkill(ctx, c, args)
 	case "learning":
 		return r.learning(ctx, c, args)
diff --git a/internal/app/maku_lessons.go b/internal/app/maku_lessons.go
--- a/internal/app/maku_lessons.go
+++ b/internal/app/maku_lessons.go
@@ -73,25 +73,15 @@ func (r Maku) resolveLessonRepo(ctx context.Context, flagRepo string) (string, e
 
 func (r Maku) learningTeach(ctx context.Context, c maku.Client, args []string) error {
-	fs := flag.NewFlagSet("learning teach", flag.ContinueOnError)
-	class := fs.String("class", "", "task class (optional; default applies to all tasks)")
+	fs := flag.NewFlagSet("teach", flag.ContinueOnError)
 	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
 	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
-	var paths []string
-	fs.Func("paths", "path glob (repeatable)", func(v string) error {
-		v = strings.TrimSpace(v)
-		if v == "" {
-			return errors.New("--paths cannot be empty")
-		}
-		paths = append(paths, v)
-		return nil
-	})
 	pos, err := flags(fs, args)
 	if err != nil {
 		return &maku.ExitError{Code: 2, Err: err}
 	}
 	text := strings.TrimSpace(strings.Join(pos, " "))
 	if text == "" {
-		return &maku.ExitError{Code: 2, Err: errors.New("learning teach <text>: lesson text is required")}
+		return &maku.ExitError{Code: 2, Err: errors.New("teach <text>: the rule's text is required")}
 	}
 	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
 	if err != nil {
@@ -99,27 +89,18 @@ func (r Maku) learningTeach(ctx context.Context, c maku.Client, args []string) e
 	}
 	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
 	defer cancel()
-	res, err := c.TeachLesson(ctx, maku.TeachLessonRequest{
-		Repository: repo,
-		Text:       text,
-		Class:      strings.TrimSpace(*class),
-		Paths:      paths,
-	})
+	res, err := c.ProposeRule(ctx, repo, text)
 	if err != nil {
 		return err
 	}
 	if *asJSON {
 		return writeRawJSON(r.Out, res.Raw())
 	}
-	scope := "all tasks"
-	if res.Lesson.Class != "" {
-		scope = maku.SafeText(res.Lesson.Class) + " tasks"
+	out := maku.SafeText(res.Message)
+	if res.URL != "" {
+		out += "\n" + maku.SafeText(res.URL)
 	}
-	_, err = fmt.Fprintf(r.Out, "Learned %s for %s: %q\n",
-		maku.SafeText(res.Lesson.ID),
-		scope,
-		maku.SafeText(res.Lesson.Text),
-	)
+	_, err = fmt.Fprintln(r.Out, out)
 	return err
 }
 
diff --git a/internal/app/maku_skills.go b/internal/app/maku_skills.go
--- a/internal/app/maku_skills.go
+++ b/internal/app/maku_skills.go
@@ -15,12 +15,12 @@ import (
 )
 
 func (r Maku) learningSkills(ctx context.Context, c maku.Client, args []string) error {
-	fs := flag.NewFlagSet("learning skills", flag.ContinueOnError)
+	fs := flag.NewFlagSet("skills", flag.ContinueOnError)
 	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
 	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
 	pos, err := flags(fs, args)
 	if err != nil || len(pos) != 0 {
-		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning skills [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("no arguments")))}
+		return &maku.ExitError{Code: 2, Err: fmt.Errorf("skills [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("no arguments")))}
 	}
 	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
 	if err != nil {
@@ -62,12 +62,12 @@ func (r Maku) learningSkills(ctx context.Context, c maku.Client, args []string)
 }
 
 func (r Maku) learningSkill(ctx context.Context, c maku.Client, args []string) error {
-	fs := flag.NewFlagSet("learning skill", flag.ContinueOnError)
+	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
 	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
 	reason := fs.String("reason", "", "why the skill is stopped (required for stop)")
 	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
 	pos, err := flags(fs, args)
-	usage := "learning skill <name> [stop --reason R | resume] [--repo owner/name] [--json]"
+	usage := "skill <name> [stop --reason R | resume] [--repo owner/name] [--json]"
 	if err != nil || len(pos) < 1 || len(pos) > 2 {
 		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: %w", usage, errors.Join(err, errors.New("one skill name and an optional stop or resume")))}
 	}
diff --git a/internal/maku/rules.go b/internal/maku/rules.go
new file mode 100644
--- /dev/null
+++ b/internal/maku/rules.go
@@ -0,0 +1,60 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package maku
+
+import (
+	"bytes"
+	"context"
+	"encoding/json"
+	"fmt"
+	"net/http"
+
+	"github.com/Smana/maku/internal/httpx"
+)
+
+// RuleResult is POST /api/rules's answer: the sentence to print, and its pull request.
+type RuleResult struct {
+	Message string `json:"message"`
+	URL     string `json:"url"`
+	raw     json.RawMessage
+}
+
+// Raw returns the broker's JSON response unchanged for --json output.
+func (r RuleResult) Raw() json.RawMessage { return r.raw }
+
+// ProposeRule proposes text as a rule of repository's AGENTS.md, in a pull request.
+func (c Client) ProposeRule(ctx context.Context, repository, text string) (RuleResult, error) {
+	const op = "teach"
+	var out RuleResult
+	h, err := c.header(ctx)
+	if err != nil {
+		return out, err
+	}
+	body, err := json.Marshal(map[string]string{"repository": repository, "text": text})
+	if err != nil {
+		return out, fmt.Errorf("%s: %w", op, err)
+	}
+	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/rules", bytes.NewReader(body))
+	if err != nil {
+		return out, fmt.Errorf("%s: %w", op, err)
+	}
+	req.Header = h
+	req.Header.Set("Content-Type", "application/json")
+	resp, err := c.HC.Do(req)
+	if err != nil {
+		return out, fmt.Errorf("%s: %w", op, err)
+	}
+	defer func() { _ = resp.Body.Close() }()
+	if resp.StatusCode != http.StatusOK {
+		return out, readLessonError(op, resp)
+	}
+	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
+	if err != nil {
+		return out, fmt.Errorf("%s: %w", op, err)
+	}
+	if err := json.Unmarshal(raw, &out); err != nil {
+		return out, fmt.Errorf("%s: %w", op, err)
+	}
+	out.raw = raw
+	return out, nil
+}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/app ./internal/maku`
Expected: `ok` twice

- [ ] **Step 5: Commit**

```bash
git add internal/app internal/maku
git commit -m "feat(cli)!: promote maku teach, skills and skill; teach proposes a rule PR"
```

### Task 6: The room

**Files:**

- Create: `web/src/rules-api.ts`
- Modify: `web/src/chat.ts`, `web/src/room.ts`
- Test: `web/test/remember.test.ts`, `web/test/room.test.ts`

**Interfaces:**

- Consumes: the routes of Task 4.
- Produces: `fetchRoomRules(roomID, get): Promise<RoomRules>`, which answers "may not teach" on any failure; `proposeRule({repository, text, roomID, seq}, get): Promise<RuleAnswer>`; `RememberContext{canTeach?, repository?, get?}`.

The room asks for one more thing when it opens. `room.test.ts` counts requests, so its `isNav` helper learns the new address.

- [ ] **Step 1: Write the failing tests**

```diff
diff --git a/web/test/remember.test.ts b/web/test/remember.test.ts
--- a/web/test/remember.test.ts
+++ b/web/test/remember.test.ts
@@ -1,112 +1,60 @@
 // SPDX-License-Identifier: Apache-2.0
 
-import { describe, expect, it, vi } from "vitest";
+import { afterEach, describe, expect, it, vi } from "vitest";
 import { rememberAction } from "../src/chat";
 import type { RoomEvent } from "../src/conn";
+import { fetchRoomRules } from "../src/rules-api";
 
-function steeringEvent(seq = 12, kind = "human"): RoomEvent {
+function said(kind = "human", delivery = "steering"): RoomEvent {
   return {
-    v: 1,
-    id: `ev-${seq}`,
-    seq,
-    roomId: "3kq7x2ma",
-    actor: { kind, id: `${kind}:bob` },
-    type: "message",
-    origin: "web",
-    ts: "2026-12-01T10:00:00Z",
-    redactions: [],
-    payload: { kind: "chat", delivery: "steering", text: "Always run task check first." },
+    v: 1, id: "ev-12", seq: 12, roomId: "3kq7x2ma", actor: { kind, id: `${kind}:bob` }, type: "message", origin: "web",
+    ts: "2026-12-27T10:00:00Z", redactions: [], payload: { kind: "chat", delivery, text: "Always run task check first." },
   };
 }
 
-describe("rememberAction", () => {
-  it("returns Remember this only on human steering messages when viewer canTeach", () => {
-    const ev = steeringEvent();
-    expect(rememberAction(ev, "3kq7x2ma", { canTeach: false })).toBeNull();
-    expect(rememberAction(steeringEvent(12, "agent"), "3kq7x2ma", { canTeach: true })).toBeNull();
-    expect(
-      rememberAction(
-        { ...ev, payload: { kind: "chat", delivery: "none", text: "hello" } },
-        "3kq7x2ma",
-        { canTeach: true },
-      ),
-    ).toBeNull();
-
-    const btn = rememberAction(ev, "3kq7x2ma", { canTeach: true, repository: "Smana/maku", class: "docs" });
-    expect(btn).not.toBeNull();
-    expect(btn?.textContent).toBe("Remember this");
-  });
-
-  it("moves focus to confirm on open, returns focus to Remember this on cancel, and posts {repository, text, class, roomID, seq}", async () => {
-    const posts: { url: string; body: unknown }[] = [];
-    const get = vi.fn(async (url: string, init?: RequestInit) => {
-      posts.push({ url, body: JSON.parse(String(init?.body)) });
-      return new Response(
-        JSON.stringify({
-          lesson: {
-            id: "L-12",
-            number: 12,
-            version: 1,
-            state: "active",
-            text: "Always run task check first.",
-            class: "docs",
-            paths: [],
-            taughtBy: "bob",
-            source: "/r/3kq7x2ma#12",
-            recallCount: 0,
-            lastRecalledAt: null,
-            notRelevantCount: 0,
-            createdAt: "2026-12-01T10:00:00Z",
-            updatedAt: "2026-12-01T10:00:00Z",
-          },
-        }),
-        { status: 201, headers: { "Content-Type": "application/json" } },
-      );
-    });
-
-    const host = document.createElement("div");
-    document.body.append(host);
-    try {
-      const btn = rememberAction(steeringEvent(12), "3kq7x2ma", {
-        canTeach: true,
-        repository: "Smana/maku",
-        class: "docs",
-        get: get as unknown as typeof fetch,
-      })!;
-      host.append(btn);
+const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
+const can = { canTeach: true, repository: "Smana/maku" };
+const press = (act: string) => document.querySelector<HTMLButtonElement>(`button[data-act="${act}"]`)!.click();
 
-      // Open editor -> focus moves to confirm button.
-      btn.click();
-      const confirmBtn = host.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!;
-      const cancelBtn = host.querySelector<HTMLButtonElement>('button[data-act="remember-cancel"]')!;
-      expect(confirmBtn).not.toBeNull();
-      expect(document.activeElement).toBe(confirmBtn);
+afterEach(() => document.body.replaceChildren());
 
-      // Cancel -> editor closes and focus returns to Remember this.
-      cancelBtn.click();
-      expect(host.querySelector('button[data-act="remember-confirm"]')).toBeNull();
-      expect(document.activeElement).toBe(btn);
+describe("rememberAction", () => {
+  it("is offered on a person's message to a run, to a viewer who can write", () => {
+    expect(rememberAction(said(), "3kq7x2ma", can)?.textContent).toBe("Remember this");
+    expect(rememberAction(said(), "3kq7x2ma", { ...can, canTeach: false })).toBeNull();
+    expect(rememberAction(said("agent"), "3kq7x2ma", can)).toBeNull();
+    expect(rememberAction(said("human", "none"), "3kq7x2ma", can)).toBeNull();
+  });
 
-      // Reopen and confirm -> posts exact payload and shows acknowledgment.
-      btn.click();
-      const confirmAgain = host.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!;
-      confirmAgain.click();
+  it("says where the text goes, posts the edited rule and links its pull request", async () => {
+    const get = vi.fn(async () => json({ status: "proposed", message: "Proposed in #57.", url: "https://github.com/Smana/maku/pull/57" }));
+    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
+    press("remember");
+    const text = document.querySelector("textarea")!;
+    expect(document.activeElement).toBe(text);
+    expect(document.querySelector(".hint")?.textContent).toBe("Opens a pull request on Smana/maku, visible to everyone who can read it.");
+    const count = document.querySelector(".remember-count")!;
+    expect(count.textContent).toBe("28 / 500 bytes");
+    text.value = "Run é";
+    text.dispatchEvent(new Event("input"));
+    expect(count.textContent).toBe("6 / 500 bytes");
+    text.value = "Run task check.";
+    text.dispatchEvent(new Event("input"));
+    expect(count.textContent).toBe("15 / 500 bytes");
+    press("remember-confirm");
+    await vi.waitFor(() => expect(document.querySelector(".remember-ack")?.textContent).toContain("Proposed in #57."));
+    const [url, init] = get.mock.calls[0] as unknown as [string, RequestInit];
+    expect(url).toBe("/api/rules");
+    expect(JSON.parse(String(init.body))).toEqual({ repository: "Smana/maku", text: "Run task check.", roomID: "3kq7x2ma", seq: 12 });
+    expect(document.querySelector<HTMLAnchorElement>(".remember-ack a")?.href).toBe("https://github.com/Smana/maku/pull/57");
+    expect(document.querySelector("form")).toBeNull();
+  });
+
+  it("links the open pull request when the rule was already proposed", async () => {
+    const get = vi.fn(async () => json({ status: "already_proposed", message: "Already proposed in #57.", url: "https://github.com/Smana/maku/pull/57" }));
+    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
+    press("remember");
+    press("remember-confirm");
+    await vi.waitFor(() => expect(document.querySelector(".remember-ack")?.textContent).toContain("Already proposed in #57."));
+    expect(document.querySelector<HTMLAnchorElement>(".remember-ack a")?.href).toBe("https://github.com/Smana/maku/pull/57");
+  });
 
-      await vi.waitFor(() => expect(posts).toHaveLength(1));
-      expect(posts[0]).toEqual({
-        url: "/api/lessons",
-        body: {
-          repository: "Smana/maku",
-          text: "Always run task check first.",
-          class: "docs",
-          roomID: "3kq7x2ma",
-          seq: 12,
-        },
-      });
-      await vi.waitFor(() => expect(host.querySelector(".remember-ack")?.textContent).toContain("L-12"));
-      expect(host.querySelector(".remember-ack")?.textContent).toContain("Always run task check first.");
-    } finally {
-      host.remove();
-    }
+  it("keeps the text and shows the reason when it is refused", async () => {
+    const get = vi.fn(async () => json({ code: "text_has_secret", message: "No secrets." }, 422));
+    document.body.append(rememberAction(said(), "3kq7x2ma", { ...can, get: get as unknown as typeof fetch })!);
+    press("remember");
+    press("remember-confirm");
+    await vi.waitFor(() => expect(document.querySelector(".remember-error")?.textContent).toBe("No secrets."));
+    expect(document.querySelector("textarea")?.disabled).toBe(false);
+    press("remember-cancel");
+    expect(document.activeElement?.textContent).toBe("Remember this");
   });
 });
+
+it("a room whose rules cannot be read offers no gesture", async () => {
+  expect(await fetchRoomRules("3kq7x2ma", (async () => json({}, 503)) as typeof fetch)).toEqual({ repository: "", canTeach: false });
+});
diff --git a/web/test/room.test.ts b/web/test/room.test.ts
--- a/web/test/room.test.ts
+++ b/web/test/room.test.ts
@@ -460,7 +460,7 @@ describe("the room page", () => {
   // /api/install: the scripts here answer them so a fake counts only the calls its test is about.
   const noNeeds = () => Promise.resolve(new Response(JSON.stringify({ apiVersion: "needs/v1", items: [] }), { status: 200 }));
   const isNeeds = (url: string) => String(url).startsWith("/api/needs");
-  const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(String(url)) || /^\/api\/rooms\/[^/]+\/(lessons|skills|capabilities)$/.test(String(url));
+  const isNav = (url: string) => /^\/api\/(install|routines|policy\/repositories)$/.test(String(url)) || /^\/api\/rooms\/[^/]+\/(lessons|rules|skills|capabilities)$/.test(String(url));
   const noNav = () => Promise.resolve(new Response("", { status: 404 }));
   const lists = (...script: string[][]) => {
     const calls: number[] = [];
@@ -1493,120 +1493,29 @@ describe("the room page", () => {
     expect(app.querySelector(".group-room")?.textContent ?? "").not.toContain("factory/stop");
   });
 
-  it("reads the live policy class for Remember this when roomLessons resolves before fetchSummary", async () => {
-    let resolveSummary!: (r: Response) => void;
-    const summaryPromise = new Promise<Response>((res) => {
-      resolveSummary = res;
-    });
+  it("offers Remember this once the broker says the viewer may teach, and posts the rule", async () => {
     const posts: { url: string; body: unknown }[] = [];
-
-    const get = vi.fn(async (url: string, init?: RequestInit) => {
-      if (init?.method === "POST" && url === "/api/lessons") {
+    const get = (async (url: string, init?: RequestInit) => {
+      if (init?.method === "POST" && url === "/api/rules") {
         posts.push({ url, body: JSON.parse(String(init.body)) });
-        return new Response(
-          JSON.stringify({
-            lesson: {
-              id: "L-1",
-              number: 1,
-              version: 1,
-              state: "active",
-              text: "Run task check.",
-              class: "docs",
-              paths: [],
-              taughtBy: "bob",
-              source: "/r/3kq7x2ma#5",
-              recallCount: 0,
-              lastRecalledAt: null,
-              notRelevantCount: 0,
-              createdAt: "2026-12-01T10:00:00Z",
-              updatedAt: "2026-12-01T10:00:00Z",
-            },
-          }),
-          { status: 201, headers: { "Content-Type": "application/json" } },
-        );
-      }
-      if (url === "/api/rooms/3kq7x2ma/lessons") {
-        return new Response(
-          JSON.stringify({
-            enabled: true,
-            repository: "Smana/maku",
-            viewer: { canTeach: true, canStop: true, canResume: true },
-            runs: [],
-          }),
-          { status: 200, headers: { "Content-Type": "application/json" } },
-        );
+        return new Response(JSON.stringify({ status: "proposed", message: "Proposed in #57.", number: 57, url: "https://github.com/Smana/maku/pull/57" }), { status: 201 });
       }
-      if (url.includes("/summary")) {
-        return summaryPromise;
-      }
-      if (isNeeds(url)) return noNeeds();
-      return noNav();
+      if (url === "/api/rooms/3kq7x2ma/rules") return new Response(JSON.stringify({ repository: "Smana/maku", canTeach: true }), { status: 200 });
+      if (url.includes("/summary")) return noSummary;
+      return isNeeds(url) ? noNeeds() : noNav();
     }) as unknown as typeof fetch;
-
     const p = page(get);
     document.body.append(p.app);
     try {
       p.join(snapshot(), 0);
-      p.last().recv({
-        type: "event",
-        event: {
-          v: 1,
-          id: "1",
-          seq: 1,
-          roomId: "3kq7x2ma",
-          actor: { kind: "human", id: "human:b" },
-          type: "message",
-          origin: "web",
-          ts: "2026-12-01T10:00:00Z",
-          redactions: [],
-          payload: { kind: "chat", delivery: "steering", text: "Run task check." },
-        },
-      });
-
-      // Wait for /api/rooms/3kq7x2ma/lessons to resolve BEFORE summary resolves.
+      p.last().recv({ type: "event", event: { v: 1, id: "1", seq: 1, roomId: "3kq7x2ma", actor: { kind: "human", id: "human:b" }, type: "message", origin: "web",
+        ts: "2026-12-01T10:00:00Z", redactions: [], payload: { kind: "chat", delivery: "steering", text: "Run task check." } } });
       await vi.advanceTimersByTimeAsync(0);
-      expect(p.app.querySelector('button[data-act="remember"]')).not.toBeNull();
-
-      // Now summary resolves with status.policy.class = "docs".
-      resolveSummary(
-        new Response(
-          JSON.stringify({
-            apiVersion: "summary/v1",
-            room: "3kq7x2ma",
-            url: "u",
-            status: {
-              phase: "Implementing",
-              run: null,
-              budget: null,
-              pr: null,
-              issue: null,
-              lastVerdict: null,
-              policy: { class: "docs", mode: "live", how: "checks" },
-            },
-            needsYou: [],
-            actions: [],
-            notes: { untrusted: true, items: [] },
-            cursor: "seq:5",
-          }),
-          { status: 200, headers: { "Content-Type": "application/json" } },
-        ),
-      );
-      await vi.advanceTimersByTimeAsync(0);
-
-      // Click Remember this -> class input must reflect "docs" from summary, not "".
       p.app.querySelector<HTMLButtonElement>('button[data-act="remember"]')!.click();
-      const classInput = p.app.querySelector<HTMLInputElement>('.remember-editor input[name="class"]')!;
-      expect(classInput.value).toBe("docs");
-
       p.app.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')!.click();
       await vi.advanceTimersByTimeAsync(0);
-      expect(posts).toHaveLength(1);
-      expect(posts[0].body).toMatchObject({
-        repository: "Smana/maku",
-        class: "docs",
-        roomID: "3kq7x2ma",
-        seq: 1,
-      });
+      expect(posts).toEqual([{ url: "/api/rules", body: { repository: "Smana/maku", text: "Run task check.", roomID: "3kq7x2ma", seq: 1 } }]);
+      expect(p.app.querySelector(".remember-ack")?.textContent).toContain("Proposed in #57.");
     } finally {
       p.app.remove();
     }
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx vitest run remember room`
Expected: FAIL, no button and no request to `/api/rules`.

- [ ] **Step 3: Write the client and the editor**

```diff
diff --git a/web/src/chat.ts b/web/src/chat.ts
--- a/web/src/chat.ts
+++ b/web/src/chat.ts
@@ -14,7 +14,6 @@ import { providerText } from "./refusals";
 import type { RoomEvent } from "./conn";
 import { Clips } from "./clip";
 import { askedText, decisionNodes } from "./decision";
-import { teachLesson } from "./lessons-api";
 import { deliveryChip, handoffHead, kindChip, markdown, stateHead } from "./render";
 import { glyph, glyphFor, type GlyphName } from "./glyphs";
 import { icon, type IconName } from "./icons";
@@ -26,6 +25,7 @@ import { personName, personNodes } from "./person";
 import type { Pulse } from "./liveness";
 import { terminal, type Latest } from "./room-state";
 import { screenshotCard, shotFromPayload, type Shot } from "./shots";
+import { proposeRule } from "./rules-api";
 import { REFUSALS } from "./skills";
 import { count, emptyTally, stepLine, stepState, type StepCall, type StepTally } from "./step";
 
@@ -39,121 +39,75 @@ function el(tag: string, cls: string, text?: string): HTMLElement {
 export interface RememberContext {
   canTeach?: boolean;
   repository?: string;
-  class?: string;
   get?: typeof fetch;
 }
 
-// rememberAction returns a "Remember this" button for human steering messages when the viewer
-// has write access to teach repository lessons; clicking it opens an inline editor that posts
-// {repository, text, class, roomID, seq} to /api/lessons.
+// rememberAction returns a "Remember this" button for a person's message to a run, when the viewer can
+// write to the repository. It opens the text to edit and proposes it as a rule of AGENTS.md: the pull
+// request can be more public than the room, so the editor says where the text goes first.
 export function rememberAction(ev: RoomEvent, roomID: string, ctx?: RememberContext): HTMLButtonElement | null {
-  if (ev.type !== "message" || ev.actor?.kind !== "human" || ev.payload?.delivery !== "steering") {
-    return null;
-  }
-  if (!ctx?.canTeach) {
-    return null;
-  }
+  if (ev.type !== "message" || ev.actor?.kind !== "human" || ev.payload?.delivery !== "steering") return null;
+  const repository = ctx?.repository ?? "";
+  if (!ctx?.canTeach || !repository) return null;
 
   const btn = el("button", "remember-this", "Remember this") as HTMLButtonElement;
   btn.type = "button";
   btn.dataset.act = "remember";
-
   let editor: HTMLFormElement | null = null;
 
   btn.onclick = () => {
-    if (editor && editor.isConnected) {
-      editor.querySelector<HTMLButtonElement>('button[data-act="remember-confirm"]')?.focus();
+    if (editor?.isConnected) {
+      editor.querySelector<HTMLTextAreaElement>("textarea")?.focus();
       return;
     }
-
     const hostRow = btn.closest(".row, .msg");
+    const place = (n: HTMLElement) => { if (hostRow) hostRow.append(n); else btn.after(n); };
     const form = el("form", "remember-editor") as HTMLFormElement;
     editor = form;
 
-    const textLabel = el("label", "remember-field");
-    textLabel.append(el("span", "", "Lesson"));
-    const textInput = document.createElement("textarea");
-    textInput.name = "text";
-    textInput.rows = 2;
-    textInput.maxLength = 500;
-    textInput.value = String(ev.payload?.text ?? "").trim();
-    textLabel.append(textInput);
-
-    const classLabel = el("label", "remember-field");
-    classLabel.append(el("span", "", "Policy"));
-    const classInput = document.createElement("input");
-    classInput.type = "text";
-    classInput.name = "class";
-    classInput.placeholder = "All tasks (optional)";
-    classInput.value = ctx.class ?? "";
-    classLabel.append(classInput);
-
-    const errLine = el("p", "remember-error");
-    errLine.setAttribute("role", "alert");
-
+    const label = el("label", "remember-field");
+    const text = document.createElement("textarea");
+    text.name = "text";
+    text.rows = 2;
+    text.maxLength = 500;
+    text.required = true;
+    text.value = String(ev.payload?.text ?? "").trim();
+    const count = el("span", "remember-count");
+    count.id = `remember-count-${ev.seq}`;
+    const encoder = new TextEncoder();
+    const updateCount = () => {
+      const bytes = encoder.encode(text.value).length;
+      count.textContent = `${bytes} / 500 bytes`;
+      count.toggleAttribute("data-over", bytes > 500);
+    };
+    updateCount();
+    text.setAttribute("aria-describedby", count.id);
+    text.addEventListener("input", updateCount);
+    label.append(el("span", "", "Rule"), text, count);
+    const where = el("p", "hint", `Opens a pull request on ${repository}, visible to everyone who can read it.`);
+    const error = el("p", "remember-error");
+    error.setAttribute("role", "alert");
+
+    const propose = el("button", "primary", "Propose the rule") as HTMLButtonElement;
+    propose.type = "submit";
+    propose.dataset.act = "remember-confirm";
+    const cancel = el("button", "", "Cancel") as HTMLButtonElement;
+    cancel.type = "button";
+    cancel.dataset.act = "remember-cancel";
     const actions = el("div", "remember-actions");
-    const confirmBtn = el("button", "primary remember-confirm", "Confirm") as HTMLButtonElement;
-    confirmBtn.type = "submit";
-    confirmBtn.dataset.act = "remember-confirm";
-    const cancelBtn = el("button", "remember-cancel", "Cancel") as HTMLButtonElement;
-    cancelBtn.type = "button";
-    cancelBtn.dataset.act = "remember-cancel";
-    actions.append(confirmBtn, cancelBtn);
-
-    form.append(textLabel, classLabel, errLine, actions);
-
-    const setBusy = (on: boolean) => {
-      textInput.disabled = on;
-      classInput.disabled = on;
-      confirmBtn.disabled = on;
-      cancelBtn.disabled = on;
+    actions.append(propose, cancel);
+    form.append(label, where, error, actions);
+
+    const busy = (on: boolean) => { for (const c of [text, propose, cancel]) c.disabled = on; };
+    cancel.onclick = () => { form.remove(); btn.focus(); };
+    form.onsubmit = (e) => {
+      e.preventDefault();
+      if (propose.disabled) return;
+      busy(true);
+      error.textContent = "";
+      proposeRule({ repository, text: text.value, roomID, seq: ev.seq }, ctx.get ?? fetch).then((res) => {
+        form.remove();
+        const ack = el("p", "remember-ack", res.message);
+        ack.setAttribute("role", "status");
+        if (res.url) ack.append(" ", outLink("Open the pull request", res.url));
+        place(ack);
+      }, (err) => {
+        busy(false);
+        error.textContent = err instanceof Error ? err.message : String(err);
+      });
     };
-
-    cancelBtn.onclick = () => {
-      form.remove();
-      editor = null;
-      btn.focus();
-    };
-
-    form.onsubmit = (submitEv) => {
-      submitEv.preventDefault();
-      if (confirmBtn.disabled) return;
-      setBusy(true);
-      errLine.textContent = "";
-      void teachLesson(
-        {
-          repository: ctx.repository ?? "",
-          text: textInput.value,
-          class: classInput.value.trim(),
-          roomID,
-          seq: ev.seq,
-        },
-        ctx.get ?? fetch,
-      )
-        .then((lesson) => {
-          form.remove();
-          editor = null;
-          const scope = lesson.class ? `${lesson.class} tasks` : "all tasks";
-          const ack = el(
-            "p",
-            "remember-ack",
-            `Learned ${lesson.id} for ${scope}: "${lesson.text}". Used from the next run.`,
-          );
-          ack.setAttribute("role", "status");
-          if (hostRow) hostRow.append(ack);
-          else btn.after(ack);
-        })
-        .catch((err) => {
-          setBusy(false);
-          errLine.textContent = err instanceof Error ? err.message : String(err);
-        });
-    };
-
-    if (hostRow) hostRow.append(form);
-    else btn.after(form);
-    confirmBtn.focus();
+    place(form);
+    text.focus();
   };
-
   return btn;
 }
 
diff --git a/web/src/room.ts b/web/src/room.ts
--- a/web/src/room.ts
+++ b/web/src/room.ts
@@ -35,6 +35,7 @@ import { mountRailPane } from "./railpane";
 import { mountTranscriptView } from "./transcript-view";
 import { mountCoordinationPanel } from "./coordination";
 import { mountCapabilities } from "./room-capabilities";
+import { fetchRoomRules } from "./rules-api";
 import { mountRoomLessons } from "./room-lessons";
 import { mountRoomSkills } from "./room-skills";
 import { mountRunSetup } from "./run-setup";
@@ -481,7 +482,7 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
   // that throws keeps the blocks, shows its error, and counts as not shown, so the next
   // refresh tries again.
   const steeringEvents = new Map<number, RoomEvent>();
-  const rememberCtx = { canTeach: false, repository: "", class: "", get: o.get };
+  const rememberCtx = { canTeach: false, repository: "", get: o.get };
   const attachRemember = (ev: RoomEvent) => {
     if (!rememberCtx.canTeach) return;
     const msg = main.querySelector<HTMLElement>(`.view-chat [data-seq="${ev.seq}"]`);
@@ -492,9 +493,9 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
     const btn = rememberAction(ev, id, rememberCtx);
     if (btn) tools.prepend(btn);
   };
-  const roomLessons = mountRoomLessons(setup.lessons, id, o.get, (data) => {
-    rememberCtx.canTeach = data.enabled && !!data.viewer?.canTeach;
-    rememberCtx.repository = data.repository ?? "";
+  const roomLessons = mountRoomLessons(setup.lessons, id, o.get);
+  void fetchRoomRules(id, o.get).then((rules) => {
+    Object.assign(rememberCtx, rules);
     for (const sev of steeringEvents.values()) attachRemember(sev);
   });
 
@@ -515,7 +516,6 @@ export function mountRoom(app: HTMLElement, id: string, theme: ThemeController,
       const key = JSON.stringify(sum);
       if (key !== shown) {
         summary = sum; // first: a controls group mounted by a render below, or the next tick, reads it
-        rememberCtx.class = sum.status.policy?.class ?? "";
         needsPanelView.setSummary(sum); // before the strip: its count reads it
         controls?.setSummary(sum);
         stopControl.setSummary(sum);
diff --git a/web/src/rules-api.ts b/web/src/rules-api.ts
new file mode 100644
--- /dev/null
+++ b/web/src/rules-api.ts
@@ -0,0 +1,29 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The rules a person teaches: each one is proposed as a line of the repository's AGENTS.md, in a pull
+// request (POST /api/rules).
+
+import { api } from "./api";
+
+// RoomRules is whether the viewer may teach from a room, and on which repository.
+export interface RoomRules { repository: string; canTeach: boolean }
+
+// RuleAnswer is where the rule is now; message is the sentence to show, url its pull request.
+export interface RuleAnswer { status: string; message: string; number?: number; url?: string }
+
+export async function fetchRoomRules(roomID: string, get: typeof fetch = fetch): Promise<RoomRules> {
+  const none = { repository: "", canTeach: false };
+  try {
+    const r = await api(`/api/rooms/${encodeURIComponent(roomID)}/rules`, {}, get);
+    return r.ok ? (await r.json()) as RoomRules : none;
+  } catch {
+    return none; // no gesture rather than an error on a room that reads well without it
+  }
+}
+
+export async function proposeRule(rule: { repository: string; text: string; roomID: string; seq: number }, get: typeof fetch = fetch): Promise<RuleAnswer> {
+  const r = await api("/api/rules", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(rule) }, get);
+  const body = await r.json().catch(() => ({})) as Partial<RuleAnswer>;
+  if (!r.ok) throw new Error(body.message || `The request failed (${r.status}).`);
+  return body as RuleAnswer;
+}
```

- [ ] **Step 4: Run the tests**

Run: `cd web && npx tsc --noEmit && npx vitest run`
Expected: no type error, every test passes

- [ ] **Step 5: Look at it**

In `web/preview`, open a room with a message sent to a run. Check the editor at 390 and 1280 px: the text, the line that says where it goes, and the answer with its link.

- [ ] **Step 6: Document, commit, and open pull request A**

Rewrite `website/content/docs/use/learning/lessons.md` as "Teach a rule": the three gestures (`maku teach`, room, GitHub), the pull request, the section and its limit, who may teach (including `human.mode: local`), and the `agent-branches`/`agent-merge` ruleset requirement. Change `/factory remember` and `/factory forget` in `use/cheat-sheet.md:50-51`, `reference/narration.md:168-169,265` and `reference/cli.md:116-118`, and add both routes to `reference/api.md`.

```bash
(cd web && npm run build)
task check
git add web internal/humanapi/ui/dist website
git commit -m "feat(web)!: Remember this proposes a rule in a pull request"
```

---

## Pull request B: skills move to the repository page

### Task 7: The Skills tab

**Files:**

- Modify: `web/src/{repository-page,policies-index,policy-page,skills,room-skills,settings,settingslink,bottombar,main,intros}.ts`
- Modify: `internal/humanapi/{server,policy,skillrecs}.go`
- Delete: `web/src/lessons.ts`, `web/src/lesson-rows.ts`, `web/test/{lessons,lesson-rows,learning-ui}.test.ts`
- Create: `web/test/repository-skills.test.ts`, `web/test/skills-page.ts`, `web/test/skills-ui.test.ts` (what `learning-ui.test.ts` said about skills)
- Test: `web/test/{skills,room-skills,settings,settings-link,bottombar,policies-index,query,shell}.test.ts`, `internal/humanapi/{server,policy}_test.go`

**Interfaces:**

- Consumes: `renderSkillsTab(host, repo, get, setNotice, skill?, isCurrent?, onRetry?)`, unchanged; `GET /api/install`'s `capabilities.policies`, `capabilities.approvalMemory` and `capabilities.skills`; `GET /api/handoffs/repositories` (fallback index when `policies` is false and `skills` is true).
- Produces: the tab address `/policies/<owner>/<name>?tab=skills[&skill=<name>]`; primary nav label **Repositories** (keeping `/policies` URLs, `.policies-link` CSS class, and `NavSection` `"policies"` to avoid breaking bookmarks, PR comments, and stylesheet selectors); `learningHref(search: string): string`; `GET /policies` and `GET /policies/{owner}/{name}` are served with policies off too.

Each tab makes its own reads. With policies off, the page never asks for them. When they fail and skills are on, the three policy tabs say so and Skills works.

- [ ] **Step 1: Write the failing tests**

```bash
git rm web/test/lessons.test.ts web/test/lesson-rows.test.ts web/test/learning-ui.test.ts
```

```diff
diff --git a/internal/humanapi/policy_test.go b/internal/humanapi/policy_test.go
--- a/internal/humanapi/policy_test.go
+++ b/internal/humanapi/policy_test.go
@@ -13,6 +13,7 @@ import (
 	"log/slog"
 	"net/http"
 	"net/http/httptest"
+	"slices"
 	"strings"
 	"sync"
 	"testing"
@@ -332,17 +333,21 @@ var policyPaths = []struct{ method, path string }{
 }
 
 // Off (policyManagement.promotion false), every stage 6 path answers exactly as a path that never
-// existed: the route table is the one before stage 6, and nothing reads the factory or the store.
-// /system and legacy /settings stay unconditionally registered for the System environment page.
+// existed, and nothing reads the factory or the store. The pages an install without policies still
+// needs stay: a repository's, which holds its skills, the index that lists them, /system and /settings.
 func TestPolicyOffIsByteIdentical(t *testing.T) {
 	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) { s.Humans, s.UI = tokenAuth{}, policyIndex })
 	wantCode, want := sendJSON(t, e, http.MethodGet, "/never-a-route", header("maint"), "")
+	pages := []string{"/policies", "/policies/Smana/maku", "/policies/policies/dead-links", "/system", "/settings"}
 	for _, p := range policyPaths {
+		if slices.Contains(pages, p.path) {
+			continue
+		}
 		if code, body := sendJSON(t, e, p.method, p.path, header("maint"), "{}"); code != wantCode || body != want {
 			t.Errorf("%s %s: %d %q, want %d %q", p.method, p.path, code, body, wantCode, want)
 		}
 	}
-	for _, p := range []string{"/system", "/settings"} {
+	for _, p := range pages {
 		if code, body := getPolicy(t, e, p, header("anyone")); code != http.StatusOK || !strings.Contains(body, "maku</html>") {
 			t.Errorf("%s with Policy nil: %d %q", p, code, body)
 		}
diff --git a/internal/humanapi/server_test.go b/internal/humanapi/server_test.go
--- a/internal/humanapi/server_test.go
+++ b/internal/humanapi/server_test.go
@@ -15,16 +15,20 @@ import (
 	"github.com/Smana/maku/internal/fanout"
 )
 
-func TestLearningPathIsAlwaysServed(t *testing.T) {
+// The Skills tab is on a repository's page, which an install without policies still serves; an old
+// Learning address still opens the UI, which redirects it.
+func TestARepositorysPageIsAlwaysServed(t *testing.T) {
 	index := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
 	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
 		s.UI = index
 	})
-	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/learning", nil)
-	rec := httptest.NewRecorder()
-	e.srv.Routes().ServeHTTP(rec, req)
-	if rec.Code != http.StatusOK {
-		t.Fatalf("GET /learning = %d, want 200", rec.Code)
+	for _, path := range []string{"/learning", "/policies", "/policies/acme/web"} {
+		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
+		rec := httptest.NewRecorder()
+		e.srv.Routes().ServeHTTP(rec, req)
+		if rec.Code != http.StatusOK {
+			t.Errorf("GET %s = %d, want 200", path, rec.Code)
+		}
 	}
 }
 
diff --git a/web/test/bottombar.test.ts b/web/test/bottombar.test.ts
--- a/web/test/bottombar.test.ts
+++ b/web/test/bottombar.test.ts
@@ -5,7 +5,7 @@ import { mountBottomBar, mountRoomBack } from "../src/bottombar";
 import type { NavSection } from "../src/settingslink";
 
 const theme = { mode: "light" as const, cycle: () => "light" as const };
-const all = { projects: true, routines: true, policies: true, learning: true };
+const all = { projects: true, routines: true, policies: true };
 afterEach(() => { vi.unstubAllGlobals(); document.body.replaceChildren(); });
 const phone = (matches: boolean) => {
   const listeners: (() => void)[] = [];
@@ -27,14 +27,14 @@ describe("mountBottomBar", () => {
     expect([bar.tagName, bar.getAttribute("aria-label")]).toEqual(["NAV", "Primary"]);
-    expect(words(bar)).toEqual(["Rooms", "Routines", "Policies", "More"]);
+    expect(words(bar)).toEqual(["Rooms", "Routines", "Repositories", "More"]);
     bar.querySelector<HTMLButtonElement>('[data-act="bottom-more"]')!.click();
-    expect(words(bar.querySelector(".bottom-more")!)).toEqual(["Projects", "Learning", "System", "theme: light"]);
+    expect(words(bar.querySelector(".bottom-more")!)).toEqual(["Projects", "System", "theme: light"]);
   });
   it("leaves out what the install does not enable", async () => {
     const { bar } = await mount({ policies: true }, items(0));
-    expect(words(bar)).toEqual(["Rooms", "Policies", "More"]);
+    expect(words(bar)).toEqual(["Rooms", "Repositories", "More"]);
     expect(words(bar.querySelector(".bottom-more")!)).toEqual(["System", "theme: light"]);
   });
+  it("keeps Repositories visible when only skills are enabled", async () => {
+    const { bar } = await mount({ policies: false, skills: true }, items(0));
+    expect(words(bar)).toEqual(["Rooms", "Repositories", "More"]);
+  });
-  it.each([["rooms", "Rooms"], ["policies", "Policies"], ["learning", "More"], ["system", "More"]] as const)("on %s marks %s", async (section, text) => {
+  it.each([["rooms", "Rooms"], ["policies", "Repositories"], ["system", "More"]] as const)("on %s marks %s", async (section, text) => {
     const { bar } = await mount(all, items(0), section);
     expect([...bar.children].filter((e) => e.hasAttribute("aria-current")).map((e) => e.textContent)).toEqual([text]);
   });
diff --git a/web/test/query.test.ts b/web/test/query.test.ts
--- a/web/test/query.test.ts
+++ b/web/test/query.test.ts
@@ -1,6 +1,5 @@
 import { afterEach, describe, expect, it } from "vitest";
 import { mountApprovalMemory } from "../src/approval-memory";
-import { mountLessonsPage } from "../src/lessons";
 import { readQuery, syncQuery } from "../src/query";
 import { mountRoutineCatalog } from "../src/routine-catalog";
 import { mountSettings } from "../src/settings";
@@ -48,15 +47,4 @@ describe("a page's filters come back with its address", () => {
     expect([...app.querySelectorAll<HTMLElement>(".routine-catalog-list > *")].map((c) => c.hidden)).toEqual([false, true]);
     expect(location.search).toBe("?repo=acme%2Fweb&q=links");
   });
-
-  it("learning", async () => {
-    history.replaceState(null, "", "/learning?repo=acme/web&state=suspended");
-    const app = document.createElement("div");
-    await mountLessonsPage(app, answers({ "/api/lessons": { enabled: true, lessons: [], viewer: {} }, "/api/handoffs/repositories": { repositories: ["acme/web"] } }));
-    const state = app.querySelector<HTMLSelectElement>('select[name="state"]')!;
-    expect(state.value).toBe("suspended");
-    state.value = "all";
-    state.dispatchEvent(new Event("change"));
-    expect(location.search).toBe("?repo=acme%2Fweb");
-  });
 });
diff --git a/web/test/repository-skills.test.ts b/web/test/repository-skills.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/repository-skills.test.ts
@@ -0,0 +1,85 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The Skills tab beside the policies: each has its own switch and its own read.
+
+import { afterEach, describe, expect, it } from "vitest";
+import { mountIndex } from "../src/policies-index";
+import { repositoryPage, tabOf } from "../src/repository-page";
+import { learningHref } from "../src/settings";
+
+const answer = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
+
+async function open(capabilities: Record<string, boolean>, search = ""): Promise<{ app: HTMLElement; asked: string[] }> {
+  history.replaceState(null, "", `/policies/acme/web${search}`);
+  const asked: string[] = [];
+  const app = document.createElement("div");
+  await repositoryPage(app, "acme/web", (async (url: string) => {
+    asked.push(url);
+    if (url === "/api/install") return answer({ unsafe: [], capabilities });
+    if (url.startsWith("/api/skills?")) return answer({ enabled: true, repository: "acme/web", skills: [] });
+    return answer({ message: "The factory did not answer." }, 503);
+  }) as unknown as typeof fetch);
+  await new Promise((r) => setTimeout(r));
+  return { app, asked };
+}
+
+const tabs = (app: HTMLElement) => [...app.querySelectorAll(".page-tabs a")].map((a) => a.textContent);
+const shown = (app: HTMLElement) => [...app.querySelectorAll<HTMLElement>("section[class^=repository-]")].filter((p) => !p.hidden).map((p) => p.className);
+
+afterEach(() => history.replaceState(null, "", "/"));
+
+describe("a repository's Skills tab", () => {
+  it("is the whole page when policies are off, and asks nothing of them", async () => {
+    const { app, asked } = await open({ policies: false, skills: true });
+    expect(tabs(app)).toEqual(["Skills"]);
+    expect(shown(app)).toEqual(["repository-skills"]);
+    expect(app.querySelector(".breadcrumb a")?.textContent).toBe("Repositories");
+    expect(app.textContent).toContain("No run skills yet");
+    expect(asked.some((u) => u.startsWith("/api/policy/"))).toBe(false);
+  });
+
+  it("still works when the policies cannot be read", async () => {
+    const { app } = await open({ policies: true, skills: true }, "?tab=skills");
+    expect(tabs(app)).toEqual(["Policies", "Decisions", "Edit", "Skills"]);
+    expect(app.querySelector(".repository-skills")?.textContent).toContain("No run skills yet");
+    expect(app.querySelector(".repository-policies button")?.textContent).toContain("Retry");
+  });
+
+  it("is absent when skills are off", async () => {
+    const { app } = await open({ policies: true, skills: false });
+    expect(tabs(app)).not.toContain("Skills");
+  });
+
+  it("reads its skills only when it opens", async () => {
+    const { asked } = await open({ policies: true, skills: true });
+    expect(asked.some((u) => u.startsWith("/api/skills"))).toBe(false);
+  });
+
+  it("has an address", () => expect(tabOf("?tab=skills", "")).toBe("skills"));
+});
+
+describe("the Repositories index with policies off and skills on", () => {
+  it("lists served repositories linking straight to ?tab=skills without calling /api/policy/", async () => {
+    const asked: string[] = [];
+    const app = document.createElement("div");
+    await mountIndex(app, (async (url: string) => {
+      asked.push(url);
+      if (url === "/api/install") return answer({ unsafe: [], capabilities: { policies: false, skills: true } });
+      if (url === "/api/handoffs/repositories") return answer({ repositories: ["Acme/web"] });
+      return answer({}, 404);
+    }) as unknown as typeof fetch);
+    expect(asked.some((u) => u.startsWith("/api/policy/"))).toBe(false);
+    const a = app.querySelector<HTMLAnchorElement>("a[href='/policies/acme/web?tab=skills']");
+    expect(a?.textContent).toBe("Acme/web");
+  });
+});
+
+describe("the old Learning page's addresses", () => {
+  it.each([
+    ["?repo=Acme/web&tab=skills", "/policies/acme/web?tab=skills"],
+    ["?repo=acme/web&tab=skills&skill=chart-check", "/policies/acme/web?tab=skills&skill=chart-check"],
+    ["?repo=acme/web", "/policies/acme/web?tab=skills"],
+    ["", "/policies"],
+    ["?repo=//evil.example", "/policies"],
+  ])("%s leads to %s", (search, href) => expect(learningHref(search)).toBe(href));
+});
diff --git a/web/test/room-skills.test.ts b/web/test/room-skills.test.ts
--- a/web/test/room-skills.test.ts
+++ b/web/test/room-skills.test.ts
@@ -33,7 +33,7 @@ describe("mountRoomSkills", () => {
     expect(host.querySelector(".room-lessons-header h3.room-lessons-title")?.textContent).toBe("Run skills"); // under Run setup's h2
     const manage = host.querySelector<HTMLAnchorElement>(".room-lessons-header a.room-lessons-manage");
     expect(manage?.textContent).toBe("Manage skills");
-    expect(manage?.getAttribute("href")).toBe("/learning?repo=Smana%2Fmaku&tab=skills");
+    expect(manage?.getAttribute("href")).toBe("/policies/Smana/maku?tab=skills");
     // One Stop per distinct skill not already stopped: "release" once, across both runs; none for chart-check.
     const stops = host.querySelectorAll('button[data-act="stop-skill"]');
     expect(stops).toHaveLength(1);
diff --git a/web/test/settings-link.test.ts b/web/test/settings-link.test.ts
--- a/web/test/settings-link.test.ts
+++ b/web/test/settings-link.test.ts
@@ -58,14 +58,13 @@ describe("System and Primary nav in page headers", () => {
     expect(app.querySelector<HTMLAnchorElement>(".page-header a.system-link")?.hidden).toBe(false);
     expect(app.querySelector(".page-header a.routines-link")?.getAttribute("href")).toBe("/routines");
     expect(app.querySelector(".page-header a.policies-link")?.getAttribute("href")).toBe("/policies");
-    expect(app.querySelector(".page-header a.learning-link")?.getAttribute("href")).toBe("/learning");
   });
 });
 
 describe("mountPrimaryNav and ensureSkipLink", () => {
-  it("mounts Rooms · Projects · Routines · Policies · Learning in fixed order using one single /api/install probe", async () => {
+  it("mounts Rooms · Projects · Routines · Repositories in fixed order using one single /api/install probe", async () => {
     const requested: string[] = [];
-    const get = installFetch({ projects: true, routines: true, policies: true, approvalMemory: true, learning: true }, requested);
+    const get = installFetch({ projects: true, routines: true, policies: true, approvalMemory: true }, requested);
     const host = document.createElement("div");
     const nav = mountPrimaryNav(host, "rooms", get);
     expect(nav.tagName).toBe("NAV");
@@ -77,13 +76,12 @@ describe("mountPrimaryNav and ensureSkipLink", () => {
       ["Projects", "/projects"],
       ["Routines", "/routines"],
-      ["Policies", "/policies"],
-      ["Learning", "/learning"],
+      ["Repositories", "/policies"],
     ]);
     expect(links[0].getAttribute("aria-current")).toBe("page");
     expect(links[0].querySelector("svg")?.getAttribute("class")).toBe("icon icon-rooms");
     expect(links[1].querySelector("svg")?.getAttribute("class")).toBe("icon icon-folder");
     expect(links[3].querySelector("svg")?.getAttribute("class")).toBe("icon icon-shield");
-    expect(links.map((a) => a.hidden)).toEqual([false, true, true, true, true]);
+    expect(links.map((a) => a.hidden)).toEqual([false, true, true, true]);
     await new Promise((resolve) => setTimeout(resolve, 0));
     expect(links.every((a) => !a.hidden)).toBe(true);
     expect(requested).toEqual(["/api/install"]);
@@ -100,44 +98,27 @@ describe("mountPrimaryNav and ensureSkipLink", () => {
     }
   });
 
-  it("reveals Policies from capabilities regardless of maintainers, hides default-off Learning, and falls back to /policies/approval-memory when only approvalMemory is enabled", async () => {
+  it("reveals Repositories when policies, approvalMemory or skills is enabled, and falls back to /policies/approval-memory when only approvalMemory is enabled", async () => {
     const host1 = document.createElement("div");
-    const nav1 = mountPrimaryNav(host1, "rooms", installFetch({ routines: false, policies: true, approvalMemory: false, learning: false }));
+    const nav1 = mountPrimaryNav(host1, "rooms", installFetch({ routines: false, policies: true, approvalMemory: false }));
     await new Promise((resolve) => setTimeout(resolve, 0));
     expect(nav1.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(true);
     expect(nav1.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
     expect(nav1.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies");
-    expect(nav1.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(true);
 
     const host2 = document.createElement("div");
-    const nav2 = mountPrimaryNav(host2, "rooms", installFetch({ routines: false, policies: false, approvalMemory: true, learning: false }));
+    const nav2 = mountPrimaryNav(host2, "rooms", installFetch({ routines: false, policies: false, approvalMemory: true }));
     await new Promise((resolve) => setTimeout(resolve, 0));
     expect(nav2.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
     expect(nav2.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies/approval-memory");
+
+    const host3 = document.createElement("div");
+    const nav3 = mountPrimaryNav(host3, "rooms", installFetch({ routines: false, policies: false, approvalMemory: false, skills: true }));
+    await new Promise((resolve) => setTimeout(resolve, 0));
+    expect(nav3.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
+    expect(nav3.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies");
+
+    const host4 = document.createElement("div");
+    const nav4 = mountPrimaryNav(host4, "rooms", installFetch({ routines: false, policies: false, approvalMemory: true, skills: true }));
+    await new Promise((resolve) => setTimeout(resolve, 0));
+    expect(nav4.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
+    expect(nav4.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies");
   });
 
-  it("shows Learning on its Skills tab when only skills is on, and on /learning when lessons are on", async () => {
-    const cases: [Record<string, boolean>, boolean, string][] = [
-      [{ learning: false, skills: true }, false, "/learning?tab=skills"],
-      [{ learning: true, skills: true }, false, "/learning"],
-      [{ learning: true, skills: false }, false, "/learning"],
-      [{ learning: false, skills: false }, true, "/learning"],
-    ];
-    for (const [caps, hidden, href] of cases) {
-      const nav = mountPrimaryNav(document.createElement("div"), "rooms", installFetch(caps));
-      await new Promise((resolve) => setTimeout(resolve, 0));
-      const a = nav.querySelector<HTMLAnchorElement>("a.learning-link")!;
-      expect([JSON.stringify(caps), a.hidden, a.getAttribute("href")]).toEqual([JSON.stringify(caps), hidden, href]);
-    }
-  });
-
   it("keeps the active section visible immediately even if the install probe fails", async () => {
     const fail = (() => Promise.reject(new Error("offline"))) as typeof fetch;
     for (const [section, sel] of [
       ["projects", "a.projects-link"],
       ["routines", "a.routines-link"],
       ["policies", "a.policies-link"],
-      ["learning", "a.learning-link"],
     ] as const) {
       const host = document.createElement("div");
       const nav = mountPrimaryNav(host, section, fail);
@@ -183,7 +164,7 @@ describe("mountPrimaryNav and ensureSkipLink", () => {
     sessionStorage.clear();
     sessionStorage.setItem(
       `maku:install-caps:${location.origin}`,
-      JSON.stringify({ ts: Date.now(), capabilities: { routines: true, policies: true, approvalMemory: false, learning: true } }),
+      JSON.stringify({ ts: Date.now(), capabilities: { routines: true, policies: true, approvalMemory: false } }),
     );
     let resolveInstall!: (r: Response) => void;
     const origFetch = globalThis.fetch;
@@ -194,14 +175,12 @@ describe("mountPrimaryNav and ensureSkipLink", () => {
       // Synchronously visible before /api/install resolves.
       expect(nav.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(false);
       expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
-      expect(nav.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(false);
-      // Reconciles when live /api/install answers with learning disabled.
-      resolveInstall(new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true, policies: false, approvalMemory: true, learning: false } }), { status: 200 }));
+      // Reconciles when live /api/install answers with policies off.
+      resolveInstall(new Response(JSON.stringify({ unsafe: [], capabilities: { routines: true, policies: false, approvalMemory: true } }), { status: 200 }));
       await new Promise((r) => setTimeout(r, 0));
       expect(nav.querySelector<HTMLAnchorElement>("a.routines-link")!.hidden).toBe(false);
       expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.hidden).toBe(false);
       expect(nav.querySelector<HTMLAnchorElement>("a.policies-link")!.getAttribute("href")).toBe("/policies/approval-memory");
-      expect(nav.querySelector<HTMLAnchorElement>("a.learning-link")!.hidden).toBe(true);
     } finally {
       globalThis.fetch = origFetch;
       sessionStorage.clear();
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -171,7 +171,7 @@ describe("the repository page", () => {
     await mountSettings(app, "/policies/Smana/cloud-native-ref",
       fakeFetch({ "/api/policy/repositories/Smana/cloud-native-ref": page() }));
     const primary = [...app.querySelectorAll("nav.primary-nav a")].map((a) => a.getAttribute("href"));
-    expect(primary).toEqual(["/", "/projects", "/routines", "/policies", "/learning"]);
+    expect(primary).toEqual(["/", "/projects", "/routines", "/policies"]);
     expect(app.querySelector('nav.primary-nav a[aria-current="page"]')?.getAttribute("href")).toBe("/policies");
     expect(app.querySelector(".page-header a.system-link")?.getAttribute("href")).toBe("/system");
     const nav = [...app.querySelectorAll("nav.section-nav a")].map((a) => a.getAttribute("href"));
     expect(nav).toEqual(["/policies", "/policies/approval-memory"]);
   });
+
+  it("keeps the Repositories section tab visible on approval memory when skills are enabled", async () => {
+    const box = document.createElement("div");
+    settingsFrame(box, "Approval memory", "/policies/approval-memory", undefined,
+      fakeFetch({ "/api/install": { unsafe: [], capabilities: { policies: false, approvalMemory: true, skills: true } } }));
+    await new Promise((r) => setTimeout(r, 0));
+    expect(box.querySelector("nav.section-nav")?.getAttribute("aria-label")).toBe("Repositories");
+    expect(box.querySelector<HTMLAnchorElement>('nav.section-nav a[href="/policies"]')?.hidden).toBe(false);
+  });
diff --git a/web/test/shell.test.ts b/web/test/shell.test.ts
--- a/web/test/shell.test.ts
+++ b/web/test/shell.test.ts
@@ -161,7 +161,7 @@ describe("the Rooms list's chrome", () => {
     expect(listed.children[2].matches("main#main.rooms-main")).toBe(true);
   });
 
-  it.each(["view", "projects", "lessons", "settings", "policy-page", "routines", "routine-catalog", "routine-detail", "routine-editor", "approval-memory"])(
+  it.each(["view", "projects", "settings", "policy-page", "routines", "routine-catalog", "routine-detail", "routine-editor", "approval-memory"])(
     "%s.ts builds no header of its own", (page) => {
       const src = readFileSync(join(__dirname, `../src/${page}.ts`), "utf8");
       expect(src).not.toMatch(/mountBrand|mountPrimaryNav|mountSystemLink|mountThemeButton|ensureSkipLink|document\.title = [`"]|"page-header"/);
diff --git a/web/test/skills-page.ts b/web/test/skills-page.ts
new file mode 100644
--- /dev/null
+++ b/web/test/skills-page.ts
@@ -0,0 +1,11 @@
+// SPDX-License-Identifier: Apache-2.0
+import { repositoryPage } from "../src/repository-page";
+
+// mountSkills opens smana/maku's page on its Skills tab, in an install that serves skills and no policies.
+export async function mountSkills(app: HTMLElement, get: typeof fetch, skill = ""): Promise<void> {
+  history.replaceState(null, "", `/policies/smana/maku?tab=skills${skill ? `&skill=${skill}` : ""}`);
+  const install = JSON.stringify({ unsafe: [], capabilities: { policies: false, skills: true } });
+  await repositoryPage(app, "smana/maku", ((url: string, init?: RequestInit) =>
+    url === "/api/install" ? Promise.resolve(new Response(install, { status: 200 })) : get(url, init)) as typeof fetch);
+  await new Promise((r) => setTimeout(r)); // the tab draws itself after the page
+}
diff --git a/web/test/skills-ui.test.ts b/web/test/skills-ui.test.ts
new file mode 100644
--- /dev/null
+++ b/web/test/skills-ui.test.ts
@@ -0,0 +1,90 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// The design audit's fixes on the Skills tab: the state pills, the headings and the stop form.
+
+import { describe, expect, it, vi } from "vitest";
+import { mountSkills } from "./skills-page";
+
+function jsonResp(body: unknown, status = 200): Response {
+  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
+}
+
+const skill = (over: Record<string, unknown> = {}) => ({
+  name: "chart-check", description: "Check charts before handoff.", roles: ["implementer"], state: "offered",
+  onDefaultBranch: true, skillMDSize: 1200, fileCount: 2, files: [], offered: 3, loaded: 1,
+  lastLoad: "2026-12-20T10:00:00Z", neverLoaded: false, ...over,
+});
+
+const list = (repo: string, skills: unknown[], viewer = { canStop: true, canResume: true }) =>
+  ({ enabled: true, repository: repo, commit: "0123456789abcdef", viewer, skills });
+
+describe("the Skills tab", () => {
+  it("gives each skill a state pill, word and tone, with the sentence beside it", async () => {
+    const get = vi.fn(async (url: string) => {
+      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
+      if (url.startsWith("/api/skills?")) {
+        return jsonResp(list("Smana/maku", [
+          skill({ name: "on" }),
+          skill({ name: "off", state: "stopped", stoppedBy: "bob", stopReason: "wrong" }),
+          skill({ name: "big", state: "refused", refusal: "skill_too_large" }),
+        ]));
+      }
+      return jsonResp({}, 404);
+    });
+    const app = document.createElement("div");
+    await mountSkills(app, get as unknown as typeof fetch);
+    const pills = [...app.querySelectorAll<HTMLElement>(".skill-row .skill-head .state-pill")].map((p) => [p.textContent, p.dataset.tone]);
+    expect(pills).toEqual([["Offered", "ok"], ["Stopped", "bad"], ["Not offered", "warn"]]);
+    expect(app.querySelectorAll(".skill-row p.skill-state")).toHaveLength(3);
+  });
+
+  it("opens the list with an h2 naming the repository and commit, under the page's h1", async () => {
+    const get = vi.fn(async (url: string) => {
+      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
+      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
+      return jsonResp({}, 404);
+    });
+    const app = document.createElement("div");
+    await mountSkills(app, get as unknown as typeof fetch);
+    const levels = [...app.querySelectorAll("h1, h2, h3")].map((h) => Number(h.tagName[1]));
+    for (let i = 1; i < levels.length; i++) expect(levels[i] - levels[i - 1]).toBeLessThanOrEqual(1);
+    expect(app.querySelector("h2.skills-heading")?.textContent).toBe("Skills on Smana/maku · 0123456");
+    expect(app.querySelector("h2.skills-heading code")?.textContent).toBe("0123456");
+    expect(app.querySelector(".lessons-notice")?.getAttribute("role")).toBe("status");
+  });
+
+  it("gives the stop form a visible reason label and a ghost destructive Stop now", async () => {
+    const get = vi.fn(async (url: string) => {
+      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
+      if (url.startsWith("/api/skills?")) return jsonResp(list("Smana/maku", [skill()]));
+      return jsonResp({}, 404);
+    });
+    const app = document.createElement("div");
+    await mountSkills(app, get as unknown as typeof fetch);
+    app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!.click();
+    const form = app.querySelector('form[data-act="stop-skill-reason"]')!;
+    const label = [...form.querySelectorAll("label")].find((l) => l.querySelector("span")?.textContent === "Reason, shown to everyone");
+    expect(label?.querySelector("textarea[name=reason]")).not.toBeNull();
+    const go = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
+    expect(go.textContent).toBe("Stop now");
+    expect(go.className).toBe("deny");
+  });
+
+  it("names a skill's SKILL.md as a document, not a scroller the keyboard must reach", async () => {
+    const get = vi.fn(async (url: string) => {
+      // The page asks for the repository as the picker spells it, lower case (repository.ts).
+      if (url.startsWith("/api/skills/smana/maku/chart-check")) {
+        return jsonResp({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: false, canResume: false },
+          skill: skill(), text: "Run it.", runs: [], history: [], links: { history: "https://github.com/Smana/maku/commits/HEAD" } });
+      }
+      if (url === "/api/handoffs/repositories") return jsonResp({ repositories: ["Smana/maku"] });
+      return jsonResp({}, 404);
+    });
+    const app = document.createElement("div");
+    await mountSkills(app, get as unknown as typeof fetch, "chart-check");
+    const doc = app.querySelector<HTMLElement>("article.skill-doc")!;
+    expect(doc.getAttribute("aria-label")).toBe("SKILL.md of chart-check");
+    expect(doc.querySelector(".md")?.textContent).toBe("Run it.");
+    expect(app.querySelector("pre.skill-text")).toBeNull();
+  });
+});
diff --git a/web/test/skills.test.ts b/web/test/skills.test.ts
--- a/web/test/skills.test.ts
+++ b/web/test/skills.test.ts
@@ -1,7 +1,7 @@
 // SPDX-License-Identifier: Apache-2.0
 
 import { describe, expect, it, vi } from "vitest";
-import { mountLessonsPage } from "../src/lessons";
+import { mountSkills } from "./skills-page";
 import { renderSkillsTab } from "../src/skills";
 
 function jsonResp(body: unknown, status = 200): Response {
@@ -28,16 +28,16 @@ describe("Skills tab", () => {
     const get = fetcher({ enabled: true, repository: "Smana/maku", commit: "0123456", viewer: { canStop: false, canResume: false },
       skills: [skill(), skill({ name: "idle", offered: 25, loaded: 0, lastLoad: null, neverLoaded: true })] });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
 
-    expect(app.querySelector('nav.section-nav a[aria-current="page"]')?.textContent).toBe("Skills");
+    expect(app.querySelector('nav.page-tabs a[aria-current="page"]')?.textContent).toBe("Skills");
     const rows = app.querySelectorAll(".skill-row");
     expect(rows).toHaveLength(2);
     expect(rows[0].textContent).toContain("Offered 12");
     expect(rows[0].textContent).toContain("Loaded 7");
     expect(rows[1].querySelector(".skill-flag")?.textContent).toBe("Never loaded");
     // The outcome line's own words may show (D41); a score, a rate or a cost may not.
-    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|%|score/i);
+    expect(app.querySelector(".repository-skills")?.textContent).not.toMatch(/success|cost|%|score/i);
     expect(app.querySelector('button[data-act="stop-skill"]')).toBeNull();
   });
 
@@ -47,11 +47,11 @@ describe("Skills tab", () => {
       skill({ name: "busy", outcome: "30 days: loaded in 5 tasks: 4 merged, 3 without a revision, first review approve in 3 of 4 · offered, not loaded, in 5: 2 merged, 1 without a revision, first review approve in 1 of 2" }),
     ] });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
     const lines = [...app.querySelectorAll(".skill-row .skill-outcome")].map((p) => p.textContent);
     expect(lines[0]).toBe("30 days: not enough runs yet (2)");
     expect(lines[1]).toContain("first review approve");
-    expect(app.querySelector(".lessons-content")?.textContent).not.toMatch(/success|cost|%|score/i);
+    expect(app.querySelector(".repository-skills")?.textContent).not.toMatch(/success|cost|%|score/i);
   });
 
   it("puts the Recommended section above the list, and on the empty state", async () => {
@@ -65,8 +65,8 @@ describe("Skills tab", () => {
         return jsonResp({}, 404);
       });
       const app = document.createElement("div");
-      await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
-      const content = app.querySelector(".lessons-content") as HTMLElement;
+      await mountSkills(app, get as unknown as typeof fetch);
+      const content = app.querySelector(".repository-skills > div") as HTMLElement;
       const section = content.querySelector("section.skills-recommended") as HTMLElement;
       expect(section).not.toBeNull();
       expect(content.firstElementChild).toBe(section);
@@ -83,7 +83,7 @@ describe("Skills tab", () => {
       skill({ name: "gone", state: "stopped", stoppedBy: "bob", stopReason: "removed", onDefaultBranch: false, skillMDSize: 0, fileCount: 0, files: [] }),
     ] });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
 
     expect(app.textContent).toContain("Not offered: SKILL.md is over 32 KiB");
     expect(app.textContent).toContain("Not offered: its SKILL.md or description looks like it holds a secret");
@@ -99,7 +99,7 @@ describe("Skills tab", () => {
       skill({ name: "chart-check", state: "stopped", stoppedBy: "bob" }),
     ] });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
     const line = app.querySelector(".skill-state")?.textContent ?? "";
     expect(line).toMatch(/^Stopped by @bob\.$/);
   });
@@ -109,7 +109,7 @@ describe("Skills tab", () => {
     const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: true, canResume: true }, skills: [skill()] },
       (_url, body) => { posted = body; return jsonResp({ skill: { name: "chart-check", state: "stopped" } }); });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
 
     (app.querySelector('button[data-act="stop-skill"]') as HTMLButtonElement).click();
     const form = app.querySelector('form[data-act="stop-skill-reason"]') as HTMLFormElement;
@@ -139,7 +139,7 @@ describe("Skills tab", () => {
       return jsonResp({}, 404);
     });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
 
     expect(app.querySelector(".skill-row .state-pill")?.textContent).toBe("Offered");
     const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
@@ -178,7 +178,7 @@ describe("Skills tab", () => {
     const app = document.createElement("div");
     document.body.append(app);
     try {
-      await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+      await mountSkills(app, get as unknown as typeof fetch);
       const stopBtn = app.querySelector<HTMLButtonElement>('button[data-act="stop-skill"]')!;
       stopBtn.click();
       app.querySelector<HTMLButtonElement>('button[data-act="cancel-stop-skill"]')!.click();
@@ -223,14 +223,14 @@ describe("Skills tab", () => {
   it("shows Skills need the factory when disabled", async () => {
     const get = fetcher({ enabled: false });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
     expect(app.textContent).toContain("Skills need the factory");
   });
 
   it("says under the list's heading where skills are written and that runs only read them", async () => {
     const get = fetcher({ enabled: true, repository: "Smana/maku", viewer: { canStop: false, canResume: false }, skills: [skill()] });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
     const intro = app.querySelector(".skills-heading + p.skills-intro");
     expect(intro?.textContent).toBe("Skills are written in the repository's .agents/skills/ folder. Runs read them. Maku does not edit skills: write them there. Maku recommends where a skill would help; drafting one files an issue a run turns into a pull request.");
     expect(intro?.querySelector("code")?.textContent).toBe(".agents/skills/");
@@ -257,7 +257,7 @@ describe("Skills tab", () => {
 
   async function openDetail(get: ReturnType<typeof detailFetcher>) {
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills&skill=module-interface");
+    await mountSkills(app, get as unknown as typeof fetch, "module-interface");
     return app;
   }
 
@@ -309,7 +309,7 @@ describe("Skills tab", () => {
     expect(run.getAttribute("href")).toBe("/r/4qfrg7kc");
     expect(app.querySelector(".skill-run-meta")?.textContent).toContain("implementer");
     expect(app.querySelector('.skill-summary button[data-act="stop-skill"]')).not.toBeNull();
-    expect(app.querySelector('nav.breadcrumb a')?.textContent).toBe("All skills");
+    expect(app.querySelector('.repository-skills nav.breadcrumb a')?.textContent).toBe("All skills");
     expect(app.querySelector('a.skill-edit')?.getAttribute("href")).toContain("/blob/0123456/");
     expect(app.querySelector("textarea.skill-editor")).toBeNull(); // no in-browser editing (D17)
     expect(app.querySelector(".skill-stats")?.textContent).toContain("Offered12");
@@ -358,7 +358,7 @@ describe("Skills tab with recommendations down", () => {
       return jsonResp({}, 404);
     });
     const app = document.createElement("div");
-    await mountLessonsPage(app, get as unknown as typeof fetch, "?repo=Smana/maku&tab=skills");
+    await mountSkills(app, get as unknown as typeof fetch);
     expect(app.querySelectorAll(".skill-row")).toHaveLength(1);
     expect(app.querySelector(".skills-recommended")?.textContent).toContain("could not be read right now");
   });
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd web && npx vitest run repository-skills skills settings-link; cd .. && go test ./internal/humanapi -run 'RepositorysPage|PolicyOff'`
Expected: FAIL, `learningHref` is not exported and `/policies/acme/web` answers 404.

- [ ] **Step 3: Serve the page without policies**

```diff
diff --git a/internal/humanapi/policy.go b/internal/humanapi/policy.go
--- a/internal/humanapi/policy.go
+++ b/internal/humanapi/policy.go
@@ -85,8 +85,6 @@ const maxPolicyBody = 8 << 10
 // policyRoutes registers the policy pages (and legacy /settings/* aliases) and the policy API; only with Policy set.
 func (s *Server) policyRoutes(mux *http.ServeMux, index http.Handler) {
 	for _, p := range []string{
-		"GET /policies",
-		"GET /policies/{owner}/{name}",
 		"GET /policies/{owner}/{name}/decisions/{pr}",
 		// PR15: more specific than {owner}/{name}, so it wins; an owner named policies is reached
 		// from its repository's row on /policies only.
diff --git a/internal/humanapi/server.go b/internal/humanapi/server.go
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -406,7 +406,10 @@ func (s *Server) Routes() http.Handler {
 		}
 	}
 	mux.Handle("GET /{$}", withCSP(index))
-	mux.Handle("GET /learning", withCSP(index))
+	mux.Handle("GET /learning", withCSP(index)) // redirects client-side to the repository's Skills tab
+	// Served with policies off too: a repository's page also holds its skills.
+	mux.Handle("GET /policies", withCSP(index))
+	mux.Handle("GET /policies/{owner}/{name}", withCSP(index))
 	mux.Handle("GET /system", withCSP(index))
 	mux.Handle("GET /settings", withCSP(index))
 	mux.Handle("GET /r/{id}", withCSP(index))
diff --git a/internal/humanapi/skillrecs.go b/internal/humanapi/skillrecs.go
--- a/internal/humanapi/skillrecs.go
+++ b/internal/humanapi/skillrecs.go
@@ -353,7 +353,7 @@ func (s *Server) skillStates(ctx context.Context, p authn.Principal, repo string
 
 // skillLinkFor is web/src/skills.ts's skillLink: one skill's detail on the Skills tab.
 func skillLinkFor(repo, name string) string {
-	return "/learning?repo=" + url.QueryEscape(repo) + "&tab=skills&skill=" + url.QueryEscape(name)
+	return "/policies/" + repo + "?tab=skills&skill=" + url.QueryEscape(name)
 }
 
 // cardViewOf renders c for the page: evidence as ids, labels and links; the draft for maintainers
```

- [ ] **Step 4: Add the tab**

```diff
diff --git a/web/src/repository-page.ts b/web/src/repository-page.ts
--- a/web/src/repository-page.ts
+++ b/web/src/repository-page.ts
@@ -1,8 +1,9 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// One repository's page, /policies/<owner>/<name>, in three tabs with an address each: its policies,
-// what they decided lately, and the bindings to edit. A tab is switched in place, so an edit not
-// checked yet survives a look at another one.
+// One repository's page, /policies/<owner>/<name>, in tabs with an address each: its policies, what
+// they decided lately, the bindings to edit, and its skills. A tab is switched in place, so an edit not
+// checked yet survives a look at another one. Policies and skills have their own switches and their own
+// reads: an install with one of them off, or a failed read, still shows the other.
 
 import { modeBadge } from "./badges";
 import { SignInRequired } from "./api";
@@ -11,6 +12,7 @@ import { classCard, workflowLines } from "./class-card";
 import { commandText } from "./commands";
 import { recentDecisions } from "./decisions";
 import { filterField } from "./filter";
+import { fetchInstall } from "./install-banner";
 import { INTROS } from "./intros";
 import { outLink } from "./links";
 import { describeGuardrails, modeMeaning } from "./policy-describe";
@@ -20,11 +22,12 @@ import type { PolicyReport } from "./policy-page";
 import { bindingHealth, evidenceAge, failed, pending, poll, readRecent, settingsFrame, type ClassReport, type Readiness, type Report, type RepositoryPage } from "./settings";
 import { conditionWords, fileLine, LADDER_LEGEND, moveLine, policyFile, policyState, read, servingStatus, timeText } from "./settings-api";
 import { loadingSkeleton, renderFetchError } from "./states";
+import { renderSkillsTab } from "./skills";
 import { repoPath } from "./summary";
 import type { ThemeController } from "./theme";
 
-type Tab = "policies" | "decisions" | "edit";
-const TABS: [Tab, string][] = [["policies", "Policies"], ["decisions", "Decisions"], ["edit", "Edit"]];
+type Tab = "policies" | "decisions" | "edit" | "skills";
+const TABS: [Tab, string][] = [["policies", "Policies"], ["decisions", "Decisions"], ["edit", "Edit"], ["skills", "Skills"]];
 
 function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
   const e = document.createElement(tag);
@@ -42,7 +45,7 @@ export function tabOf(search: string, hash: string): Tab {
   if (hash.startsWith("#class-")) return "policies";
   if (hash.startsWith("#binding-")) return "edit";
   const asked = new URLSearchParams(search).get("tab");
-  return asked === "decisions" || asked === "edit" ? asked : "policies";
+  return asked === "decisions" || asked === "edit" || asked === "skills" ? asked : "policies";
 }
 
 // hardeningLine is the repository's readiness as one sentence (H5). A reader is told ready, not ready
@@ -56,22 +59,19 @@ export function hardeningLine(h: Readiness): string {
 export async function repositoryPage(app: HTMLElement, repository: string, get: typeof fetch, theme?: ThemeController): Promise<void> {
   const main = settingsFrame(app, repository, "/policies", theme, get,
-    { crumbs: [{ label: "Policies", href: "/policies" }, { label: repository }], intro: INTROS.repository });
+    { crumbs: [{ label: "Repositories", href: "/policies" }, { label: repository }], intro: INTROS.repository });
-  main.replaceChildren(loadingSkeleton("Loading repository policies"));
-  let page: RepositoryPage;
-  try {
-    const [body, policySpecs] = await Promise.all([
-      read<RepositoryPage>(`/api/policy/repositories/${repository}`, get),
-      read<{ policies: PolicyReport[] }>("/api/policy/policies", get)
-        .then((x) => Object.fromEntries(x.policies.map((p) => [p.name, p.spec])), () => ({})),
-    ]);
-    page = { ...body, policySpecs };
-  } catch (e) { failed(main, e, () => void repositoryPage(app, repository, get, theme)); return; }
+  main.replaceChildren(loadingSkeleton(`Loading ${repository}`));
+  const caps = (await fetchInstall(get))?.capabilities;
+  const tabs = TABS.filter(([tab]) => tab === "skills" ? caps?.skills : caps?.policies !== false);
+  if (tabs.length === 0) {
+    main.replaceChildren(el("p", "This install serves neither policies nor skills.", "notice"));
+    return;
+  }
 
   const panels = new Map<Tab, HTMLElement>();
   const links = new Map<Tab, HTMLAnchorElement>();
   const nav = el("nav", undefined, "page-tabs");
   nav.setAttribute("aria-label", repository);
-  for (const [tab, label] of TABS) {
+  for (const [tab, label] of tabs) {
     const a = el("a", label);
     a.href = repositoryHref(repository, tab);
     links.set(tab, a);
@@ -80,23 +80,25 @@ export async function repositoryPage(app: HTMLElement, repository: string, get:
     panel.setAttribute("aria-label", label);
     panels.set(tab, panel);
   }
+  const loaded = panels.has("policies") ? await policyTabs(app, main, panels, repository, get, theme) : undefined;
+  if (loaded === null) return;
   main.replaceChildren(nav, ...panels.values());
-  const policies = policiesPanel(app, panels.get("policies")!, page, repository, get);
-  panels.get("edit")!.append(...editPanel(page, get));
-  const openDecisions = decisionsPanel(panels.get("decisions")!, page, repository, get);
+  const openSkills = panels.has("skills") ? skillsPanel(panels.get("skills")!, repository, get) : undefined;
 
   // route shows what the address asks for; focus takes the reader to what a link names.
   const route = (focus: boolean) => {
     const { search, hash } = location;
-    const tab = tabOf(search, hash);
+    const asked = tabOf(search, hash);
+    const tab = panels.has(asked) ? asked : tabs[0][0];
     for (const [t, panel] of panels) {
       panel.hidden = t !== tab;
       if (t === tab) links.get(t)!.setAttribute("aria-current", "page");
       else links.get(t)!.removeAttribute("aria-current");
     }
-    if (tab === "decisions") openDecisions();
-    if (tab === "policies") policies.shown();
-    if (hash.startsWith("#class-")) policies.open(named(hash));
+    if (tab === "decisions") loaded?.openDecisions();
+    if (tab === "policies") loaded?.policies.shown();
+    if (tab === "skills") openSkills?.(new URLSearchParams(search).get("skill") ?? "");
+    if (hash.startsWith("#class-")) loaded?.policies.open(named(hash));
     else if (hash.startsWith("#binding-")) reveal(document.getElementById(named(hash)));
     else if (focus) links.get(tab)!.focus();
   };
@@ -118,6 +120,47 @@ export async function repositoryPage(app: HTMLElement, repository: string, get:
   route(false);
 }
 
+// policyTabs reads the repository's policies and fills their three tabs. A failed read is said in each
+// of them; with no other tab to show, it is the page's own failure, and the answer is null.
+async function policyTabs(app: HTMLElement, main: HTMLElement, panels: Map<Tab, HTMLElement>, repository: string, get: typeof fetch, theme?: ThemeController) {
+  try {
+    const [body, policySpecs] = await Promise.all([
+      read<RepositoryPage>(`/api/policy/repositories/${repository}`, get),
+      read<{ policies: PolicyReport[] }>("/api/policy/policies", get)
+        .then((x) => Object.fromEntries(x.policies.map((p) => [p.name, p.spec])), () => ({})),
+    ]);
+    const page: RepositoryPage = { ...body, policySpecs };
+    const policies = policiesPanel(app, panels.get("policies")!, page, repository, get);
+    panels.get("edit")!.append(...editPanel(page, get));
+    return { policies, openDecisions: decisionsPanel(panels.get("decisions")!, page, repository, get) };
+  } catch (e) {
+    const retry = () => void repositoryPage(app, repository, get, theme);
+    if (!panels.has("skills")) { failed(main, e, retry); return null; }
+    for (const tab of ["policies", "decisions", "edit"] as const) failed(panels.get(tab)!, e, retry);
+    return undefined;
+  }
+}
+
+// skillsPanel draws the repository's skills, or the one the address names, when its tab opens.
+function skillsPanel(panel: HTMLElement, repository: string, get: typeof fetch): (skill: string) => void {
+  const notice = el("p", undefined, "lessons-notice");
+  notice.setAttribute("role", "status");
+  const content = el("div");
+  panel.append(notice, content);
+  let shown: string | undefined;
+  return (skill) => {
+    if (skill === shown) return;
+    shown = skill;
+    notice.textContent = "";
+    content.replaceChildren(loadingSkeleton("Loading skills"));
+    void renderSkillsTab(content, repository, get, (msg, tone = "") => {
+      notice.textContent = msg;
+      if (tone) notice.dataset.tone = tone;
+      else delete notice.dataset.tone;
+    }, skill || undefined, () => shown === skill);
+  };
+}
+
 // named is the id a fragment names; one that is not valid encoding is taken as written.
 function named(hash: string): string {
   try { return decodeURIComponent(hash.slice(1)); } catch { return hash.slice(1); }
```

- [ ] **Step 5: Lead every link to it, and take Learning out of the navigation**

```bash
git rm web/src/lessons.ts web/src/lesson-rows.ts
```

```diff
diff --git a/web/src/bottombar.ts b/web/src/bottombar.ts
--- a/web/src/bottombar.ts
+++ b/web/src/bottombar.ts
@@ -62,13 +62,13 @@ export function mountBottomBar(host: HTMLElement, current: NavSection, get: type
   const panel = el("div", { className: "bottom-more" });
   const more = button("", "bottom-more", () => {});
   more.append(icon("more"), el("span", { textContent: "More" }));
-  const { rooms, projects, routines, policies, learning } = mountNavLinks(bar, current, get);
-  panel.append(projects, learning);
+  const { rooms, projects, routines, policies } = mountNavLinks(bar, current, get);
+  panel.append(projects);
   const system = mountSystemLink(panel, "/system", current === "system");
   system.append(el("span", { textContent: "System" }));
   if (theme) mountThemeButton(panel, theme);
   bar.append(rooms, routines, policies, more, panel);
-  if (current === "projects" || current === "learning" || current === "system") more.setAttribute("aria-current", "true");
+  if (current === "projects" || current === "system") more.setAttribute("aria-current", "true");
   disclosure(more, panel);
   host.append(bar);
   countNeeds(rooms, get);
diff --git a/web/src/intros.ts b/web/src/intros.ts
--- a/web/src/intros.ts
+++ b/web/src/intros.ts
@@ -18,6 +18,5 @@ export const INTROS = {
   catalog: { text: "The routines this install offers. Set one up on a repository to start it.", docs: `${DOCS}use/automation/routines-web-ui/` },
   routine: { text: "When this routine runs, what it did, and what it cost.", docs: `${DOCS}use/automation/routines-web-ui/` },
   routineEditor: { text: "When this routine runs, what it may do and how much it may spend.", docs: `${DOCS}use/automation/routines-web-ui/` },
-  learning: { text: "What agents remember of your repositories: lessons you taught, and skills they load.", docs: `${DOCS}use/learning/` },
   system: { text: "How this install is set up, and who you are on it.", docs: `${DOCS}install/` },
 } satisfies Record<string, Intro>;
diff --git a/web/src/main.ts b/web/src/main.ts
--- a/web/src/main.ts
+++ b/web/src/main.ts
@@ -3,12 +3,11 @@
 import { mountApprovalMemory } from "./approval-memory";
 import { fetchRoomctl } from "./dashboards";
 import { mountInstallBanner } from "./install-banner";
-import { mountLessonsPage } from "./lessons";
 import { mountProject, mountProjects, projectRoute } from "./projects";
 import { openRoom } from "./open-room";
 import { mountRoom } from "./room";
 import { isRoutines, mountRoutines } from "./routines";
-import { canonicalPath, isSettings, mountSettings, settingsFrame } from "./settings";
+import { canonicalPath, isSettings, learningHref, mountSettings, settingsFrame } from "./settings";
 import { initTheme } from "./theme";
 import { listRooms } from "./view";
 
@@ -43,7 +42,7 @@ if (m) {
 }
 // Approval memory is a Policies tab: the same header and tabs, its own page in main.
 else if (pathname === "/policies/approval-memory") mountApprovalMemory(settingsFrame(app, "Approval memory", "/policies/approval-memory", theme, fetch), fetch);
-else if (pathname === "/learning") void mountLessonsPage(app, fetch, location.search, theme);
+else if (pathname === "/learning") location.replace(learningHref(location.search));
 else if (isRoutines(pathname)) void mountRoutines(app, pathname, fetch, theme, location.search);
 else if (isSettings(pathname)) void mountSettings(app, pathname, fetch, theme);
 else if (project) void (project.id === undefined ? mountProjects(app, fetch, theme) : mountProject(app, project.id, fetch, theme));
diff --git a/web/src/policies-index.ts b/web/src/policies-index.ts
--- a/web/src/policies-index.ts
+++ b/web/src/policies-index.ts
@@ -12,6 +12,7 @@ import { limiter } from "./limiter";
 import { policiesTable, type PolicyReport } from "./policy-page";
 import { closest, closestFirst, compareRepositories, nextStep, nothingCounted, refusedBinding, stepNode } from "./policy-progress";
 import { readQuery, syncQuery } from "./query";
+import { fetchInstall } from "./install-banner";
 import { bindingHealth, evidenceErrorText, failed, pending, poll, readRecent, settingsFrame, type ClassReport, type Report } from "./settings";
 import { explain, read } from "./settings-api";
 import { loadingSkeleton, renderFetchError } from "./states";
@@ -136,8 +137,26 @@ function policiesOf(r: Report, show: (c: ClassReport) => boolean, foldOpen: bool
 let ids = 0;
 
 export async function mountIndex(app: HTMLElement, get: typeof fetch, theme?: ThemeController): Promise<void> {
-  const main = settingsFrame(app, "Policies", "/policies", theme, get);
-  main.replaceChildren(loadingSkeleton("Loading policies"));
+  const main = settingsFrame(app, "Repositories", "/policies", theme, get);
+  main.replaceChildren(loadingSkeleton("Loading repositories"));
+  const caps = (await fetchInstall(get))?.capabilities;
+  if (caps?.policies === false) {
+    if (!caps.skills) {
+      main.replaceChildren(el("p", "This install serves neither policies nor skills.", "notice"));
+      return;
+    }
+    try {
+      const { repositories } = await read<{ repositories: string[] }>("/api/handoffs/repositories", get);
+      if (!repositories.length) {
+        main.replaceChildren(el("p", "No repository you can read is served by the factory."));
+        return;
+      }
+      const list = el("ul", undefined, "repo-skills-index");
+      for (const repository of repositories) {
+        const li = el("li");
+        li.append(link(`/policies/${repoPath(repository)}?tab=skills`, repository));
+        list.append(li);
+      }
+      main.replaceChildren(list);
+    } catch (e) { failed(main, e, () => void mountIndex(app, get, theme)); }
+    return;
+  }
   let repositories: string[];
   let policies: PolicyReport[] | undefined;
   try {
diff --git a/web/src/policy-page.ts b/web/src/policy-page.ts
--- a/web/src/policy-page.ts
+++ b/web/src/policy-page.ts
@@ -81,7 +81,7 @@ export async function policyPage(app: HTMLElement, name: string, get: typeof fet
   const main = settingsFrame(app, `Policy: ${name}`, "/policies", theme, get,
-    { crumbs: [{ label: "Policies", href: "/policies" }, { label: `Policy: ${name}` }], intro: INTROS.policy });
+    { crumbs: [{ label: "Repositories", href: "/policies" }, { label: `Policy: ${name}` }], intro: INTROS.policy });
diff --git a/web/src/room-skills.ts b/web/src/room-skills.ts
--- a/web/src/room-skills.ts
+++ b/web/src/room-skills.ts
@@ -7,6 +7,7 @@
 import { el } from "./controls";
 import { REFUSALS, stopSkillForm } from "./skills";
 import { fetchRoomSkills, type RoomSkillsResponse } from "./skills-api";
+import { repoPath } from "./summary";
 
 const code = (text: string) => el("code", { textContent: text });
 
@@ -45,7 +46,7 @@ export function mountRoomSkills(host: HTMLElement, roomID: string, get: typeof f
     header.append(el("h3", { className: "room-lessons-title", textContent: "Run skills" }));
     if (data.repository) {
       header.append(el("a", { className: "room-lessons-manage", textContent: "Manage skills",
-        href: `/learning?${new URLSearchParams({ repo: data.repository, tab: "skills" })}` }));
+        href: `/policies/${repoPath(data.repository)}?tab=skills` }));
     }
     box.append(header);
     for (const r of runs) {
diff --git a/web/src/settings.ts b/web/src/settings.ts
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -25,6 +25,7 @@ import { loadingSkeleton } from "./states";
 import { type StateTone, statePill, toneOf } from "./badges";
 import { fetchInstall, type InstallBrokerEnv, type InstallFactoryEnv, type InstallInfo } from "./install-banner";
 import type { NavSection } from "./settingslink";
+import { canonicalRepository } from "./repository";
 import { approvalRuleHref, repoPath } from "./summary";
 import type { ThemeController } from "./theme";
 
@@ -139,6 +140,17 @@ export interface RepositoryPage {
   recentUnavailable?: boolean;
 }
 
+// learningHref is where an address of the old Learning page leads: the Skills tab of the repository it
+// names, with its skill, else the repositories.
+export function learningHref(search: string): string {
+  const q = new URLSearchParams(search);
+  const repo = canonicalRepository(q.get("repo"));
+  if (!/^[^/]+\/[^/]+$/.test(repo)) return "/policies";
+  const to = new URLSearchParams({ tab: "skills" });
+  if (q.get("skill")) to.set("skill", q.get("skill")!);
+  return `/policies/${repoPath(repo)}?${to}`;
+}
+
 // canonicalPath maps old addresses (/settings*, the Evidence page) to the page that took their place, or null.
 export function canonicalPath(path: string): string | null {
   if (path === "/settings") return "/system";
@@ -198,7 +210,7 @@ export function sectionNav(current: Section, get: typeof fetch = fetch): HTMLEle
   const tabs = isRoutinesSection ? ROUTINE_TABS : POLICY_TABS;
   const nav = el("nav", undefined, "section-nav");
-  nav.setAttribute("aria-label", isRoutinesSection ? "Routines" : "Policies");
+  nav.setAttribute("aria-label", isRoutinesSection ? "Routines" : "Repositories");
   const links = new Map<string, HTMLAnchorElement>();
   for (const [href, label] of tabs) {
@@ -212,7 +224,7 @@ export function sectionNav(current: Section, get: typeof fetch = fetch): HTMLEle
       if (am && current !== "/policies/approval-memory" && caps.approvalMemory === false) {
         am.hidden = true;
       }
-      if (caps.policies === false && current === "/policies/approval-memory") {
+      if (caps.policies === false && !caps.skills && current === "/policies/approval-memory") {
         const repos = links.get("/policies");
         if (repos) repos.hidden = true;
       }
@@ -523,7 +535,7 @@ async function timelinePage(app: HTMLElement, repository: string, pr: number, ge
 async function timelinePage(app: HTMLElement, repository: string, pr: number, get: typeof fetch, theme?: ThemeController) {
   const main = settingsFrame(app, `${repository} #${pr}: decisions`, "/policies", theme, get, { intro: INTROS.decisions,
-    crumbs: [{ label: "Policies", href: "/policies" }, { label: repository, href: `/policies/${repoPath(repository)}` }, { label: `PR #${pr}` }] });
+    crumbs: [{ label: "Repositories", href: "/policies" }, { label: repository, href: `/policies/${repoPath(repository)}` }, { label: `PR #${pr}` }] });
diff --git a/web/src/settingslink.ts b/web/src/settingslink.ts
--- a/web/src/settingslink.ts
+++ b/web/src/settingslink.ts
@@ -7,7 +7,7 @@
 import { icon } from "./icons";
 import { cachedCapabilities, fetchInstall, type InstallCapabilities } from "./install-banner";
 
-export type NavSection = "rooms" | "projects" | "routines" | "policies" | "learning" | "system";
+export type NavSection = "rooms" | "projects" | "routines" | "policies" | "system";
 
 // ensureSkipLink prepends a skip-to-main link as the first child of document.body if none exists.
 export function ensureSkipLink(targetId = "main"): void {
@@ -75,7 +75,6 @@ function applyCapabilities(
   projects: HTMLAnchorElement,
   routines: HTMLAnchorElement,
   policies: HTMLAnchorElement,
-  learning: HTMLAnchorElement,
 ): void {
   if (current !== "projects") projects.hidden = !caps.projects;
   if (current !== "routines") routines.hidden = !caps.routines;
-  const hasPolicies = Boolean(caps.policies || caps.approvalMemory);
-  if (current !== "policies") policies.hidden = !hasPolicies;
-  if (!caps.policies && caps.approvalMemory) policies.href = "/policies/approval-memory";
-  else if (caps.policies) policies.href = "/policies";
-  // Learning holds two tabs with their own switches: Lessons (learning.enabled) and Skills (a
-  // factory). Skills alone still reaches the page, on its own tab, so a stopped skill can be resumed.
-  if (current !== "learning") learning.hidden = !(caps.learning || caps.skills);
-  learning.href = !caps.learning && caps.skills ? "/learning?tab=skills" : "/learning";
+  const hasRepositories = Boolean(caps.policies || caps.approvalMemory || caps.skills);
+  if (current !== "policies") policies.hidden = !hasRepositories;
+  if (!caps.policies && !caps.skills && caps.approvalMemory) policies.href = "/policies/approval-memory";
+  else policies.href = "/policies";
 }
 
-// NavLinks are the five destinations, each hidden while the install does not serve it.
-export type NavLinks = Record<"rooms" | "projects" | "routines" | "policies" | "learning", HTMLAnchorElement>;
+// NavLinks are the four destinations, each hidden while the install does not serve it.
+export type NavLinks = Record<"rooms" | "projects" | "routines" | "policies", HTMLAnchorElement>;
 
-// mountNavLinks builds the five links for nav to place: the active section marked with
+// mountNavLinks builds the four links for nav to place: the active section marked with
 // aria-current="page" and visible even if its probe fails, the optional ones seeded synchronously from
 // sessionStorage when available and reconciled from GET /api/install. nav carries data-pending until
 // the install answers.
@@ -101,10 +96,9 @@ export function mountNavLinks(nav: HTMLElement, current: NavSection, get: typeof
   const projects = navItem("projects-link", "/projects", "folder", "Projects", current === "projects", current === "projects");
   const routines = navItem("routines-link", "/routines", "clock", "Routines", current === "routines", current === "routines");
-  const policies = navItem("policies-link", "/policies", "shield", "Policies", current === "policies", current === "policies");
-  const learning = navItem("learning-link", "/learning", "book", "Learning", current === "learning", current === "learning");
+  const policies = navItem("policies-link", "/policies", "shield", "Repositories", current === "policies", current === "policies");
 
   const cached = cachedCapabilities(get);
-  if (cached) applyCapabilities(cached, current, projects, routines, policies, learning);
+  if (cached) applyCapabilities(cached, current, projects, routines, policies);
 
   // Until the install answers, the links that depend on it keep their place unseen (app.css): appearing
   // one by one they wrapped the row and dropped the page.
@@ -113,18 +107,18 @@ export function mountNavLinks(nav: HTMLElement, current: NavSection, get: typeof
     nav.removeAttribute("data-pending");
     const caps = info?.capabilities;
     if (!caps) return;
-    applyCapabilities(caps, current, projects, routines, policies, learning);
+    applyCapabilities(caps, current, projects, routines, policies);
   });
-  return { rooms, projects, routines, policies, learning };
+  return { rooms, projects, routines, policies };
 }
 
-// mountPrimaryNav mounts the five in fixed order inside a Primary landmark, for a page's header.
+// mountPrimaryNav mounts the four in fixed order inside a Primary landmark, for a page's header.
 export function mountPrimaryNav(host: HTMLElement, current: NavSection, get: typeof fetch = fetch): HTMLElement {
   const nav = document.createElement("nav");
   nav.className = "primary-nav";
   nav.setAttribute("aria-label", "Primary");
-  const { rooms, projects, routines, policies, learning } = mountNavLinks(nav, current, get);
-  nav.append(rooms, projects, routines, policies, learning);
+  const { rooms, projects, routines, policies } = mountNavLinks(nav, current, get);
+  nav.append(rooms, projects, routines, policies);
   host.append(nav);
   return nav;
 }
diff --git a/web/src/skills.ts b/web/src/skills.ts
--- a/web/src/skills.ts
+++ b/web/src/skills.ts
@@ -1,6 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
-// The Skills tab of /learning: the default branch's run skills with what runs were offered and
+// The Skills tab of a repository's page: the default branch's run skills with what runs were offered and
 // loaded, a skill's detail, the maintainer's stop, and above them the Recommended section
 // (skill-recs.ts). Its only outcome is the broker's 30-day counts line (D41): no score, cost or
 // rate; and no editor (D37). Every untrusted string enters the DOM as text.
@@ -17,6 +17,7 @@ import { personOf } from "./person";
 import { markdown } from "./render";
 import { renderRecommended } from "./skill-recs";
 import { actOnSkill, fetchRecommendations, fetchSkill, fetchSkills, type SkillDetailResponse, type SkillView, type SkillViewer } from "./skills-api";
+import { repoPath } from "./summary";
 
 export type Notify = (msg: string, tone?: "ok" | "bad" | "") => void;
 
@@ -59,7 +60,7 @@ function skillHead(heading: HTMLElement, s: SkillView): HTMLElement {
   return head;
 }
 
-// learningErrorCard is a failed load on /learning: a card naming what failed, the broker's
+// learningErrorCard is a failed load of the tab: a card naming what failed, the broker's
 // message, and Retry, in place of the content it could not load.
 export function learningErrorCard(title: string, message: string, onRetry: () => void): HTMLElement {
   const card = el("section", { className: "lessons-empty lessons-error" });
@@ -147,7 +148,7 @@ function sideHeading(text: string): HTMLElement {
 // state card comes first, the instructions next, the files and runs last.
 function skillDetail(repo: string, d: SkillDetailResponse, get: typeof fetch, setNotice: Notify, reload: () => void): Node[] {
   const s = d.skill;
-  const crumb = breadcrumb([["All skills", `/learning?${new URLSearchParams({ repo, tab: "skills" })}`], [s.name]]);
+  const crumb = breadcrumb([["All skills", `/policies/${repoPath(repo)}?tab=skills`], [s.name]]);
   crumb.querySelector("a")?.prepend(icon("back"));
   const head = el("header", { className: "skill-detail-head" });
   head.append(skillHead(el("h2", { textContent: s.name }), s));
@@ -286,7 +287,7 @@ function stopControls(repo: string, s: SkillView, viewer: SkillViewer, get: type
 }
 
 function skillLink(repo: string, name: string): string {
-  return `/learning?${new URLSearchParams({ repo, tab: "skills", skill: name })}`;
+  return `/policies/${repoPath(repo)}?${new URLSearchParams({ tab: "skills", skill: name })}`;
 }
 
 // draws numbers each host's latest renderSkillsTab call.
```

- [ ] **Step 6: Run the tests**

Run: `cd web && npx tsc --noEmit && npx vitest run; cd .. && go test ./internal/humanapi`
Expected: every test passes

- [ ] **Step 7: Look at it**

In `web/preview` at 390 and 1280 px, check the four tabs, one skill's detail with its way back, and the page with policies off. Change `web/preview/{full,page,settings}.ts`, `web/scripts/capture-docs.mjs:117-119` and `web/DESIGN.md:383-384,401-412,426,536-537,635` to the new address and to a navigation without Learning.

- [ ] **Step 8: Document, commit, and open pull request B**

Change the way to skills in `use/learning/skills.md:89`, `use/interfaces/web-ui.md:89-90,133-137`, `operate/skills.md:35,64,143` and `status.md:195`.

```bash
(cd web && npm run build)
task check
git add -A web internal/humanapi website
git commit -m "feat(web)!: skills move to the repository page"
```

---

## Pull request C: remove lessons

Not built before planning. Line numbers are those of `d764b906`; Tasks 1 to 7 move some of them. The search in Task 13 finds what a line number misses. The order matters: first move what skills use, then delete from the callers inwards, so every commit builds.

### Task 8: Move what skills share with lessons

**Files:**

- Create: `internal/bridgeapi/repobody.go`, `internal/humanapi/repowrite.go`, `internal/maku/repository.go`, `web/src/broker-error.ts`
- Modify: the files that define or use the names below

This is a pure move: no behaviour changes, and the existing tests are the check.

| From | To | New name |
|---|---|---|
| `internal/bridgeapi/lessons.go:95` `decodeLessonBody` | `repobody.go` | `decodeRepoBody` |
| `internal/bridgeapi/lessons.go:108` `validLessonRepo` | `repobody.go` | `validRepo` |
| `internal/humanapi/lessons.go:62` `writeLessonError`, `lessonError` | `repowrite.go` | `writeRepoError`, `repoError` |
| `internal/humanapi/lessons.go:154` `lessonRateLimit` | `repowrite.go` | `repoRateLimit` |
| `internal/humanapi/lessons.go:167` `lessonRedactor`, field `LessonRedactor` | `repowrite.go` | `redactor`, field `Redactor` |
| `internal/humanapi/lessons.go:179` `decodeLessonJSON` | `repowrite.go` | `decodeRepoJSON` |
| `internal/maku/lessons.go:116` `LessonError`, `:133` `readLessonError` | `repository.go` | `BrokerError`, `readBrokerError` |
| `internal/maku/lessons.go:152` `RepositoryFromRemote`, `:158` `repositoryOf` | `repository.go` | Unchanged |
| `internal/app/maku_lessons.go:53` `resolveLessonRepo` | `internal/app/maku_skills.go` | `resolveRepo` |
| `web/src/lessons-api.ts:102` `LessonError` | `broker-error.ts` | `BrokerError` |
| `web/src/app.css` `.lessons-off`, `.lessons-empty`, `.lessons-error`, `.lessons-notice`, `.room-lessons-header` | In place | `.tab-off`, `.tab-empty`, `.tab-error`, `.tab-notice`, `.room-tab-header` |

- [ ] **Step 1: Move and rename each one, with its comment and its own tests**

Rename the uses with the editor's rename, or `gopls rename -w <file>:#<offset> <name>`. For the CSS classes, change `app.css`, `skills.ts`, `room-skills.ts`, `repository-page.ts` and their tests together.

- [ ] **Step 2: Check that nothing changed**

Run: `go build ./... && go test ./internal/bridgeapi ./internal/humanapi ./internal/maku ./internal/app && cd web && npx tsc --noEmit && npx vitest run`
Expected: every test passes, with no assertion changed

- [ ] **Step 3: Commit**

```bash
git add -A internal web
git commit -m "refactor: skills no longer share helpers with lessons"
```

### Task 9: Runs recall nothing

**Files:**

- Delete: `internal/factory/reconciler/lessons.go`, `lessons_test.go`, `internal/factory/rooms/lessons.go` and its two tests, `internal/factory/codify/`, `internal/factory/api/lessons.go`, `internal/runrequest/lessons.go`
- Modify: the files below

- [ ] **Step 1: Pin what a brief no longer holds**

Add to `internal/factory/reconciler/text_test.go`:

```go
// Rules live in AGENTS.md: no brief carries a block of its own for them.
func TestBriefsCarryNoLessons(t *testing.T) {
	first := issueTask("3buqdlot", 7, "# Fix the link")
	revision, _ := ReviseBrief(reviseTask(), worstLog(), nil, "n0nce234")
	for name, b := range map[string]string{"first": FirstBrief(first, "n0nce234"), "revision": revision} {
		if strings.Contains(b, "LESSONS-") || strings.Contains(strings.ToLower(b), "lesson") {
			t.Errorf("%s brief names lessons:\n%s", name, b)
		}
	}
}
```

- [ ] **Step 2: Remove recall from the reconciler**

| File | Remove |
|---|---|
| `reconciler/watch.go:64-69,92-107,135-145`, `team.go:212-217` | The calls to `recallFor` and the ids they put on the run |
| `reconciler/text.go:234-364` | `lessonsIntro`, `lessonsBlock`, `refreshResumedLessons`, `fitLessonsBlock`, and the lesson prefixes of `scanResumedBrief` |
| `reconciler/text.go:131,1009,1198,1394-1418` | The `ls []rooms.Lesson` parameter, and every argument for it |
| `reconciler/reconciler.go` | `Lessons LessonClient`, `recallTimeout` |
| `factory/runs/runs.go:32,102-104,210-211,250-256,347-349,504-505,555,582-583,765` | `Spec.Lessons` and the annotation `agents.ogenki.io/lessons` |
| `factory/rooms/client.go:131-132,685,723` | The lesson errors and methods |
| `factory/api/server.go:205,346` | `Codify` and `POST /v1/lessons/codify` |
| `internal/app/factory.go:48,613,913-914,1105-1106,1806` | The lesson client, the codify service and its watcher |

- [ ] **Step 3: Remove the ids from the run pod and the harness**

| File | Remove |
|---|---|
| `internal/runctl/pod.go:248-250,424-425`, `substrate_reconciler.go:753-757,802`, `internal/wire/substrate.go:75` | `AGENT_LESSONS` and the payload's `lessons` |
| `charts/maku-core/templates/run-pod-policy.yaml:87-88` | The annotation in the allow-list, then its lines in `tests/admission/runpod_test.go:36,279,318-328` and in the goldens `charts/agent-factory/tests/golden/{demo,production-cnref-like}.yaml` |
| `images/maku-harness/pr_footer.py:30,136`, `substrate_bootstrap.py:256-258`, `skills_boot.py:28` | The `Agent-Lessons` footer, the variable, and the sentence on lessons and skills, with their tests |

Keep `internal/hardening/footer.go:14`: pull requests made before the upgrade carry the footer. Keep `tests/admission/agentrun_test.go:98-100` for the same reason.

- [ ] **Step 4: Run the tests**

Run: `go build ./... && go test ./internal/factory/... ./internal/runctl ./internal/wire ./internal/app ./tests/admission && task chart:check`, then `task harness:test` and `task harness:opencode:test`, one at a time
Expected: every test passes, `TestBriefsCarryNoLessons` included

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -m "feat(factory)!: runs recall no lessons, their rules are in AGENTS.md"
```

### Task 10: Skill requests and starts name no lessons

**Files:** the Task CRD, both intakes, the start form, the CLI, the MCP tool.

- [ ] **Step 1: Turn the grammar's test around**

In `internal/factory/skillrequest/skillrequest_test.go`, delete "generate with lessons", "a malformed lesson" and "nine lessons", and add:

```go
"a lessons line is ordinary text now": {body: "skill: generate Chart changes\nlessons: L-3 L-7",
	want: Request{Kind: Generate, Sentence: "Chart changes"}, request: true},
```

Run: `go test ./internal/factory/skillrequest`
Expected: FAIL, the request still carries `Lessons`

- [ ] **Step 2: Remove the fields**

| File | Remove |
|---|---|
| `api/factory/v1alpha1/task_types.go:90,206,215-219,236-240` | `spec.learning`, `spec.skillRequest.lessons`, `TaskLearning`, and the CEL `XValidation` rule at `task_types.go:90` (`has(self.learning) == has(oldSelf.learning) && (!has(self.learning) \|\| self.learning == oldSelf.learning)`); then `task crd:gen` |
| `internal/factory/skillrequest/skillrequest.go:32,43,56,112-127` | The `lessons:` line |
| `internal/factory/reconciler/skillrequest.go:31-38,64-65,88-104,112-122,182,207-212,263-292,333-334,365,377-402` | Lesson texts in the brief, "Lessons used", the footer's text, the codifying mark |
| `internal/factory/intake/{handoff.go:27,72,140; issues.go:499-500; skillrequest.go:55}` | `withoutLessons`, `withoutRecall`, lesson ids |
| `internal/factory/api/tasks.go:68-70,492-493`, `internal/runrequest/tasks.go:34-35,297-298` | `withoutRecall` |
| `internal/humanapi/runcreate.go:51,82-83,316,458`, `handoff.go:1718,1752,1867` | `without_recall`, `withoutLessons` |
| `internal/store/handoffs.go:92,102-104,115-117`, `internal/bridgeapi/handoffstarts.go:31,66` | `WithoutLessons` in the queries. The column stays until Task 14: its default is `false` |
| `internal/app/maku.go` | `--without-lessons` |
| `web/src/newtask.ts:14,358-359,542-554,600-606,677-678,732-733,756-757`, `run-setup.ts:6-7,29-30,138-151` | "Don't use lessons for this task", and the lessons line of a run's setup |
| `internal/factory/reasons/reasons.go:91`, `web/src/reasons.ts:198` | The refusal's mention of `lessons:`. The two texts must stay equal |

A Task made before the upgrade may still carry `spec.learning` or `spec.skillRequest.lessons` in etcd. Once `task crd:gen` removes them from the CRD schema, Kubernetes prunes those unknown fields when the object is next written; Task 13 also notes removing them from any static or GitOps `Task` manifests in `operate/upgrading.md`.

- [ ] **Step 3: Run the tests**

Run: `task crd:gen && go build ./... && go test ./api/... ./internal/... -run . && cd web && npx tsc --noEmit && npx vitest run newtask run-setup`
Expected: every test passes

- [ ] **Step 4: Commit**

```bash
git add -A
git commit -m "feat!: tasks and skill requests carry no lessons"
```

### Task 11: Suggestions stop reading lessons

**Files:** `internal/skillrec/`, `internal/humanapi/skillrecs.go`, `web/src/skill-recs.ts`

- [ ] **Step 1: Turn the rules' test around**

In `internal/skillrec/rules_test.go`:

```go
// What remains reads what runs did: failed checks, and skills nobody loads or that do worse.
func TestTheRulesReadNoLessons(t *testing.T) {
	if want := []Rule{RuleCICheck, RuleRemoveUnloaded, RuleRemoveWorse, RuleModel}; !slices.Equal(Rules, want) {
		t.Fatalf("rules %v, want %v", Rules, want)
	}
}
```

Run: `go test ./internal/skillrec -run ReadNoLessons`
Expected: FAIL, the three lesson rules are still listed

- [ ] **Step 2: Remove them**

| File | Remove |
|---|---|
| `skillrec/lessons.go`, `lessons_test.go` | The files |
| `skillrec/rules.go:98,108` | `Inputs.Lessons` and the call to `LessonCards` |
| `skillrec/draft.go:23-30,59-105,166-207,240-243,278-279`, `titles.go:15-20,56-125` | The draft and titles of the three lesson rules |
| `skillrec/input.go`, `model.go:59-68,70,186-188` | `ModelInput.Lessons`, their line in the prompt, and `L-n` as evidence |
| `humanapi/skillrecs.go:27,41,53,139-143,247-302,370-375,682-699` | The reads, and lesson evidence on a card |
| `web/src/skill-recs.ts:31-32` | The two rule labels |
| `internal/metrics/metrics.go` | The three `rule` values |

Keep `skill_rec_evidence_ok` in the database as it is, and `Evidence` with an `L-n` in the fixtures of `internal/store/skillrecs_test.go`: dismissals made before the upgrade hold such ids, and the broker may only read and insert there.

- [ ] **Step 3: Run the tests**

Run: `go build ./... && go test ./internal/skillrec ./internal/humanapi ./internal/metrics && cd web && npx vitest run skill-recs`
Expected: every test passes

- [ ] **Step 4: Commit**

```bash
git add -A internal web
git commit -m "feat(broker)!: skill suggestions no longer read lessons"
```

### Task 12: The broker serves no lessons, and the setting is refused

**Files:**

- Delete: `internal/lessons/`, `internal/store/lessons.go`, `internal/bridgeapi/lessons.go`, `internal/humanapi/lessons.go`, `internal/maku/lessons.go`, `web/src/room-lessons.ts`, `web/src/lessons-api.ts`, each with its tests
- Modify: `charts/maku-core/{values.yaml,values.schema.json,templates/_helpers.tpl,templates/broker-config.yaml,tests/render.sh}`, `internal/install/schema/maku-core.json`, `internal/config/config.go`, `internal/app/{broker,maku,maku_lessons}.go`, and the rows of Step 4

- [ ] **Step 1: Write the failing checks**

In `charts/maku-core/tests/render.sh`, replace the block that starts at "# Learning: no maku-learning* workload":

```bash
# Repository lessons are gone: a leftover learning.enabled fails the render, by name, with the upgrade note.
out="$q"
ynone 'select(.kind=="ConfigMap" and .metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | select(has("learning"))' 'broker-config has no learning'
bad 'learning was removed' --set learning.enabled=true
bad 'learning was removed' --set learning.enabled=false
```

In `internal/config/config_test.go`, replace `TestLoadLearning` (`:1402`):

```go
func TestLearningIsRefused(t *testing.T) {
	if _, err := Load(write(t, valid+"learning:\n  enabled: true\n")); err == nil || !strings.Contains(err.Error(), "learning") {
		t.Fatalf("a leftover learning block: %v, want a refusal that names it", err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/config -run Learning; task chart:check`
Expected: FAIL twice, both still accept the setting

- [ ] **Step 3: Refuse the setting**

In `charts/maku-core/templates/_helpers.tpl`, beside `ap.refuseSlackBlocks`:

```yaml
{{/* Repository lessons are gone: a leftover learning block is refused here, by name, since the broker's
strict config loader would only crash-loop on an unknown field. */}}
{{- define "ap.refuseLearning" -}}
{{- if and (hasKey .Values "learning") (not (kindIs "invalid" .Values.learning)) -}}
{{- fail "learning was removed: rules are lines of AGENTS.md (https://maku.build/docs/operate/upgrading/#lessons-removed)" -}}
{{- end -}}
{{- end -}}
```

In `templates/broker-config.yaml`, put `{{- include "ap.refuseLearning" . -}}` on its first line and delete the `learning:` block (`:110-113`). Delete `learning` from `values.yaml:585-588`, and from `values.schema.json:8-15` with its copy in `internal/install/schema/maku-core.json`. Keep top-level `"additionalProperties": true` in `values.schema.json:5` (and do not add a restrictive `learning` schema) so Helm passes validation and reaches `ap.refuseLearning`, printing the upgrade URL (`https://maku.build/docs/operate/upgrading/#lessons-removed`) instead of a cryptic JSON Schema error.

In `internal/config/config.go`, delete `Learning` and `LessonsConfig` (`:931-942`). The strict decoder then refuses the key.

Keep `ErrLearningRemoved` in `internal/factory/config` and the refusal in `charts/maku-factory`: they are about the November design.

- [ ] **Step 4: Delete the routes, the page's leftovers and the metrics**

| File | Remove |
|---|---|
| `internal/bridgeapi/server.go:183-188,244,248-253` | The field and the seven `/v1/lessons*` routes |
| `internal/humanapi/server.go` | `Lessons`, `Codify`, `LearningEnabled`, `/api/lessons*`, `/api/rooms/{id}/lessons`. `GET /learning` stays: it redirects |
| `internal/humanapi/install.go:48-51,163-164` | `capabilities.learning`, and `learning` in `web/src/install-banner.ts:15` |
| `internal/app/broker.go:184-190,388-393,424-431,1014-1085` | Dormancy, purge, wiring, the gauge |
| `internal/store/retention.go:84-88` | `lesson_recall_runs` |
| `internal/app/maku.go`, `maku_lessons.go` | `learning list`, `show`, `edit`, `stop`, `resume`, `codify`. Top-level `maku teach`, `maku skills` and `maku skill` are primary (from Task 5); `maku learning` remains a slim compatibility alias for `teach`, `skills` and `skill` |
| `internal/metrics/metrics.go:102-103,470-477,625-642,1179-1251` | `maku_learning_*` |
| `internal/wire/bridge.go:122-125` | `learning_disabled`, `lesson_refused`, `no_lesson` |
| `web/src/room.ts` | `mountRoomLessons` and `setup.lessons` |
| `charts/agent-factory/tests/lessons.sh`, `taskfile.yaml:341-342`, `.github/workflows/demo-e2e.yaml:186-210` | The k3d job `lessons` |

If the job `lessons` is a required check on GitHub, a maintainer removes it from the ruleset before this pull request can merge.

- [ ] **Step 5: Run the tests**

Run: `go build ./... && go test ./internal/... && task chart:check && cd web && npx tsc --noEmit && npx vitest run`
Expected: every test passes

- [ ] **Step 6: Commit**

```bash
(cd web && npm run build)
git add -A
git commit -m "feat!: remove repository lessons"
```

### Task 13: The docs

**Files:** `website/content/docs/`, `AGENTS.md`

- [ ] **Step 1: Write the upgrade note**

In `operate/upgrading.md`, with an entry in Contents:

````markdown
## Repository lessons are gone {#lessons-removed}

**Breaking.** Rules are now lines of the repository's `AGENTS.md`, so your local tools follow them too. `/factory
remember`, **Remember this** and `maku teach` (alias `maku learning teach`) open a pull request that adds one.

**Before you upgrade**, print the lessons that are active. Pick the ones that should bind everyone and add them to
`AGENTS.md` under `## Rules taught in Maku`:

```bash
maku learning list --repo owner/name --json | jq -r '.lessons[] | select(.state == "active") | "- " + .text'
```

- **Rulesets (safe order).** Repositories enforcing Maku's `agent-branches` (`~ALL` excluding `agent/**`, `main`,
  `revert-*`, `maku/codify-*`, `factory/promote-*`) and `agent-merge` rulesets reject `refs/heads/maku/rules` with
  HTTP 422 until allowed. Update them in this order: (1) add `refs/heads/maku/rules` to `agent-merge`
  `ref_name.include`, (2) add `refs/heads/maku/rules` to `agent-branches` `ref_name.exclude`, and (3) mirror both
  changes in the repository's `.github/rulesets/`.
- **The chart.** Remove `learning` from your values: `maku-core` refuses to render with it.
- **The database.** The lesson tables stay in this release, unread, so a rollback finds them. The next minor release drops them.
- **CRDs and GitOps.** `spec.learning` and `spec.skillRequest.lessons` are removed from the `Task` CRD (including its
  `XValidation` rule). Existing objects in etcd are pruned on next write; remove those fields from any static or GitOps
  `Task` manifests.
- **Local mode.** Under `human.mode: local`, proposing rules uses the broker's factory token and requires
  `api.systemRepositories.system:broker` in the factory config alongside `api.systemIssuerMode` / `api.systemPrincipals`.
- **Removed.** The `/api/lessons*` routes, `maku learning list|show|edit|stop|resume|codify`, `--without-lessons`,
  `spec.learning` on a Task, the `lessons:` line of a skill request, and the `maku_learning_*` metrics.
- **CLI and UI.** `maku teach`, `maku skills` and `maku skill` are top-level commands (`maku learning teach|skills|skill`
  remain as aliases). The primary nav item is now **Repositories** (keeping `/policies` URLs); Skills live on its
  repository tab, and `/learning` redirects there.
````

Check the `jq` path against the previous release's `--json` before you publish it.

- [ ] **Step 2: Write ADR-0066**

`decisions/0066-rules-live-in-the-repository.md`, status Accepted, with the front matter of ADR-0065. Context: a rule in a database is invisible to local tools, applies with no review, and has its own page to maintain. Decision: L1 to L5 of the spec. Consequences: a rule waits for a merge; the section is capped at 2 KiB; rules for one class of task stay steering notes. Set ADR-0063's status to "Superseded by ADR-0066", and add the row to `decisions/_index.md`.

- [ ] **Step 3: Change the pages that describe lessons**

| Pages | Change |
|---|---|
| `use/learning/_index.md` | Three ways to guide runs, not four. Title "Rules & skills" |
| `use/learning/skill-authoring.md:6-139`, `skills.md:44,105,139,166` | Remove codify into a skill and lesson evidence |
| `reference/learning.md` | Skills only |
| `reference/{task-crd.md:55-56, config.md:519-520, metrics.md:74-82, room-log.md:171,233-236, event-envelope.md:119, security-controls.md:492, web-ui-settings.md:4-8,196-206,310}` | Remove the rows |
| `use/{_index,built-with-maku,cheat-sheet}.md`, `use/interfaces/*.md`, `use/workflow/{_index,merging,when-things-go-wrong,writing-a-good-task}.md` | A rule in `AGENTS.md`, where they say a lesson |
| `concepts/{design-choices.md:78, roles.md:45, security.md:165-167, routing-and-cost.md:66, glossary.md:42-43, architecture.md:47,81, factory.md:1001-1003}`, `install/{features.md:38-41, _index.md:13, github-apps.md:97}`, `status.md:189-206,256`, `_index.md:11`, `website/layouts/home.html` | Replace lessons with rules in `AGENTS.md`; in `install/github-apps.md` and the ruleset docs, document adding `refs/heads/maku/rules` to `agent-merge` `ref_name.include`, then `agent-branches` `ref_name.exclude`, and mirroring both in `.github/rulesets/` |
| The diagrams `docs-reference-learning-learning` and `docs-use-learning-skill-authoring-how-recommendations-work` | Redraw without lessons, `.drawio` and `.svg` |
| `AGENTS.md`'s package map | Add `internal/factory/rulebook`; remove `internal/lessons` and `internal/factory/codify` if they are listed |

- [ ] **Step 4: Search for what is left**

Run: `git grep -niE '\blessons?\b|maku_learning' -- ':!docs/superpowers' ':!website/content/docs/decisions' ':!website/content/docs/operate/upgrading.md' ':!internal/store/migrations' ':!*/dist/*'`
Expected: only `internal/hardening/footer.go`, the November refusals, and the kept fixtures of Task 11

- [ ] **Step 5: Run the gate, commit, and open pull request C**

```bash
task check
git add -A
git commit -m "docs: rules live in the repository"
```

---

## Pull request D: drop the tables, one minor release later

### Task 14: The migration

**Files:**

- Create: `internal/store/migrations/<timestamp>_drop_lessons.sql`
- Modify: `internal/store/migrations/{atlas.sum,kustomization.yaml,embed_test.go}`
- Test: `internal/store/lessons_dropped_test.go`

Do not merge this with C. During a rollout the previous broker still serves, and it must not find its tables gone.

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"log/slog"
	"testing"

	"github.com/Smana/maku/internal/store/migrations"
)

// Lessons left the code one release before their tables: nothing of them stays, and starts keep theirs.
func TestLessonTablesAreDropped(t *testing.T) {
	files, err := migrations.Files()
	if err != nil {
		t.Fatal(err)
	}
	dsn := emptyOwnedDB(t)
	if _, err := migrate(t.Context(), dsn, files, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	for what, q := range map[string]string{
		"tables":    `SELECT count(*)::text FROM pg_tables WHERE tablename LIKE 'lesson%'`,
		"functions": `SELECT count(*)::text FROM pg_proc WHERE proname LIKE 'lesson%'`,
		"columns":   `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'handoff_starts' AND column_name = 'without_lessons'`,
	} {
		if got := query(t, dsn, q); got != "0" {
			t.Errorf("%s of lessons left: %s", what, got)
		}
	}
	if got := query(t, dsn, `SELECT count(*)::text FROM pg_tables WHERE tablename = 'handoff_starts'`); got != "1" {
		t.Fatal("handoff_starts is gone")
	}
}
```

- [ ] **Step 2: Run it to see it fail**

Run: `go test ./internal/store -run TestLessonTablesAreDropped`
Expected: FAIL, `tables of lessons left: 6`

- [ ] **Step 3: Write the migration**

```sql
-- Repository lessons left the code one release ago, and no supported release reads these tables. Dropping
-- a table drops its grants, policies, triggers and indexes with it; the trigger functions are dropped by name.
DROP TABLE lesson_votes, lesson_recalls, lesson_recall_runs, lesson_actions, lesson_versions, lessons;
DROP FUNCTION lessons_before_update();
DROP FUNCTION lesson_state_has_action();
DROP FUNCTION lesson_history_append_only();
ALTER TABLE handoff_starts DROP COLUMN without_lessons;
```

Name the file with the day's timestamp, after the newest migration. Add it to `kustomization.yaml`, and to `wantNames` and the last version in `embed_test.go`. Then run `atlas migrate hash --dir file://internal/store/migrations`.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/store/... && task migrations`
Expected: `ok`, and Atlas reports no error

- [ ] **Step 5: Document, commit, and open pull request D**

In `operate/upgrading.md`: this release drops the lesson tables, so a rollback goes no further back than the release that removed lessons.

```bash
task check
git add internal/store website
git commit -m "feat(store)!: drop the lesson tables"
```
