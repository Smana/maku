# Skills for task runs, plan 4: import and removal — Implementation Plan

> **Superseded by [2026-12-05-run-skills-plan4-recommendations-plan.md](2026-12-05-run-skills-plan4-recommendations-plan.md) (D44).** Kept for the record; do not execute it.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A maintainer imports a skill from a GitHub repository, or proposes a skill's removal, by filing an issue (pre-filled from the Skills tab); the factory, with no model, copies or deletes the skill's directory and opens a pull request a human merges.

**Architecture:** A new Kubernetes-free package `internal/factory/skillpr` parses the issue's `skill: import` / `skill: remove` line, reads the source through the factory App's installation token (`forge.(*GitHub).On`), checks the files, stamps `SKILL.md`'s frontmatter with the role marker and `gh skill`'s provenance keys, and opens the pull request through the Git data API (one commit, no ref moved until the branch is created). The reconciler intercepts such a task at `Received`, before triage, as it does an adopted pull request: no room, no run; it comments the pull request on the issue and ends the task `Done` (`skill_pr_opened`) or `Rejected` (`skill_request_refused`). The Skills tab's "Import from GitHub" and "Propose removal" open GitHub's new-issue page pre-filled; nothing in Maku files the issue.

**Tech Stack:** Go (go-github v92, `go.yaml.in/yaml/v3`, OpenTelemetry metric API), TypeScript + vitest (`web/`), Hugo Markdown (`website/`).

**Spec:** [`docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md`](../specs/2026-12-04-skills-for-task-runs-design.md) — sections *Requests*, *Import (D16)*, *Removal*, *Trust rules*, *Observability*, *Delivery*. Decisions D15, D16, D17, D22, D27, D28.

**Depends on:** plans 1–3 merged into the branch this plan starts from, and the owner's go on plan 3 recorded in the spec. Consumed from them:

| From | Name | Used for |
|---|---|---|
| Plan 1 | `internal/skills` — the one validator (spec §Validation) | checking the copied bytes (Task 5) |
| Plan 1 | the `skill_path` hold in the merge gate (D22) | the import pull request is held for a human like any skill change |
| Plan 1 | `website/content/docs/use/skills.md` | the reader page this plan extends |
| Plan 2 | the Skills tab module in `web/src/` and its row type | the two buttons (Task 10) |
| Plan 3 | the built-in class `skill` and its `skill: generate` parsing | left untouched: this plan intercepts only `import` and `remove` |
| Plan 3 | possibly `SkillRequest(ctx, kind, outcome)` on the reconciler's `metrics` | Task 7 extends it instead of creating it |

## Global Constraints

- Every `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`; exported symbols carry doc comments.
- Limits per skill (spec §Validation): `SKILL.md` 32 KiB, 64 files, 256 KiB per file, 1 MiB in all; text files only; no symlink or submodule entry.
- Refusal codes are the spec's: `skill_md_too_large`, `too_many_files`, `file_too_large`, `skill_too_large`, `not_text`, `invisible_characters`, `not_a_file`, `refused_type`, `bad_frontmatter`, `bad_roles`; this plan adds `bad_request`, `source_unreadable`, `source_private`, `skill_exists`, `skill_not_found`.
- Accepted roles in `maku-roles`: `implementer`, `tester`, `reviewer` (D5). The marker is one space-separated string (D25).
- Provenance keys, as `gh skill` writes them: `github-repo`, `github-repo-id`, `github-path`, `github-ref`, `github-tree-sha`, `github-pinned`.
- Branches: `maku/skill-import-<name>`, `maku/skill-remove-<name>`.
- Import sources: GitHub only (repository, path, ref); public repositories and those the factory App's installation can read. No model reads an imported skill before a human merges it.
- The factory never merges, and never writes to the default branch.
- Metric: `agent_factory_skill_requests_total` (served `maku_factory_skill_requests_total`), labels `kind` ∈ {`generate`, `import`, `remove`}, `outcome` ∈ {`opened`, `refused`, `error`}. No label carries a skill name or a repository.
- Egress only through `forge` (built on `internal/httpx`); no `http.DefaultClient`, no `time.Sleep`, `log/slog` only, errors wrapped with `%w`.
- Tests: TDD, table-driven, stdlib `testing` only, hand-written fakes, `-race`. `task check` exits 0 before every commit.
- Commit messages in English, conventional style; no co-author line.

---

## File Structure

| File | Action | Responsibility |
|---|---|---|
| `internal/factory/forge/skilltree.go` | Create | Reads a skill needs: `On`, `ResolveCommit`, `DirAt`, `Blob`, `License`, `Missing` |
| `internal/factory/forge/skilltree_test.go` | Create | Their tests over `connectToMux` |
| `internal/factory/forge/visibility.go` | Modify | `RepositoryInfo.ID` |
| `internal/factory/forge/skillcommit.go` | Create | Writes: `CommitChanges`, `CreateBranchAt`, `MoveBranch` |
| `internal/factory/forge/skillcommit_test.go` | Create | Their tests |
| `internal/factory/forge/policychange.go` | Modify | `CreateBranch` shares `branchExists` |
| `internal/factory/skillpr/skillpr.go` | Create | Package doc, `Service`, `Target`, `Source`, `Result`, `Origin`, `Refusal` |
| `internal/factory/skillpr/request.go` (+ `_test`) | Create | `ParseRequest`: the issue's request lines |
| `internal/factory/skillpr/frontmatter.go` (+ `_test`) | Create | `Stamp`: marker and provenance into `SKILL.md` |
| `internal/factory/skillpr/validate.go` | Create | `precheck` on the tree, `validateFiles` over plan 1's validator |
| `internal/factory/skillpr/import.go` (+ `_test`) | Create | `Service.Import` |
| `internal/factory/skillpr/remove.go` (+ `_test`) | Create | `Service.Remove` |
| `internal/factory/skillpr/fakes_test.go` | Create | `fakeTarget`, `fakeSource` |
| `internal/factory/fmetrics/fmetrics.go` (+ `skills_test.go`) | Modify / Create | `SkillRequest` |
| `internal/factory/reconciler/skillrequest.go` (+ `_test`) | Create | `receivedSkillRequest` |
| `internal/factory/reconciler/reconciler.go` | Modify | `SkillRequests` field, the `metrics` method, the call in `received` |
| `internal/factory/reconciler/reconciler_test.go` | Modify | `fakeMetrics.SkillRequest` |
| `internal/factory/reasons/reasons.go` | Modify | three reasons |
| `website/content/docs/use/merge-policies.md`, `web/src/reasons.ts` | Regenerate | `go run ./hack/gen-reasons.go` |
| `internal/app/factory_repos.go` (+ `_test`) | Modify | `skillTarget`, `skillSource` |
| `internal/app/factory.go` | Modify | `rec.SkillRequests` |
| `web/src/skill-requests.ts`, `web/test/skill-requests.test.ts` | Create | Pre-filled issue links, import form, removal button |
| plan 2's Skills tab module in `web/src/` | Modify | Mount the two actions |
| `internal/humanapi/ui/dist/` | Rebuild | `task ui:check` |
| `website/content/docs/use/skills.md` | Modify | "Import a skill", "Remove a skill" |
| `docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md` | Modify | Plan 4 trial results and the go |

---

### Task 1: Forge reads for a skill source

**Files:**
- Create: `internal/factory/forge/skilltree.go`, `internal/factory/forge/skilltree_test.go`
- Modify: `internal/factory/forge/visibility.go` (struct `RepositoryInfo` and `RepositoryInfo()`)

**Interfaces:**
- Consumes: `connectToMux(t, mux) *GitHub` (test helper, repository `owner/repo`), `commitSHA`, `repoRE`, `wrap`, `g.mark`.
- Produces:
  - `type TreeFile struct { Path, Mode, Type, SHA string; Size int }` — `Path` relative to the directory.
  - `type DirTree struct { SHA string; Files []TreeFile; Found bool }`
  - `var ErrTreeTruncated error`
  - `func (g *GitHub) On(repository string) (*GitHub, error)`
  - `func (g *GitHub) ResolveCommit(ctx context.Context, ref string) (string, error)`
  - `func (g *GitHub) DirAt(ctx context.Context, commit, dir string) (DirTree, error)`
  - `func (g *GitHub) Blob(ctx context.Context, sha string) ([]byte, error)`
  - `func (g *GitHub) License(ctx context.Context) (spdx string, found bool, err error)`
  - `func Missing(err error) bool`
  - `RepositoryInfo.ID int64`

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"io"
	"net/http"
	"testing"
)

const srcCommit = "1111111111111111111111111111111111111111"

// A skill source is read through the same installation token, on another repository: its
// commit, the skill's directory in that commit's tree, each blob, its licence and its id.
func TestSkillSourceReads(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/skills", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":4242,"full_name":"acme/skills","default_branch":"main","private":false,"visibility":"public"}`)
	})
	mux.HandleFunc("GET /repos/acme/skills/commits/{ref...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("ref") != "v1.2" {
			http.Error(w, `{"message":"No commit found for SHA: x"}`, http.StatusUnprocessableEntity)
			return
		}
		_, _ = io.WriteString(w, srcCommit)
	})
	mux.HandleFunc("GET /repos/acme/skills/git/trees/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("sha") != srcCommit || r.URL.Query().Get("recursive") != "1" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"sha":"t0","truncated":false,"tree":[
			{"path":"skills","type":"tree","mode":"040000","sha":"a0"},
			{"path":"skills/pdf-tools","type":"tree","mode":"040000","sha":"d1"},
			{"path":"skills/pdf-tools/SKILL.md","type":"blob","mode":"100644","sha":"b1","size":12},
			{"path":"skills/pdf-tools/scripts","type":"tree","mode":"040000","sha":"d2"},
			{"path":"skills/pdf-tools/scripts/run.sh","type":"blob","mode":"100755","sha":"b2","size":5},
			{"path":"skills/pdf-tools-extra/SKILL.md","type":"blob","mode":"100644","sha":"b3","size":3}]}`)
	})
	mux.HandleFunc("GET /repos/acme/skills/git/blobs/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("sha") != "b2" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, "echo\n")
	})
	mux.HandleFunc("GET /repos/acme/skills/license", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"license":{"key":"mit","name":"MIT License","spdx_id":"MIT"}}`)
	})
	mux.HandleFunc("GET /repos/acme/nolicence/license", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	g := connectToMux(t, mux)
	src, err := g.On("acme/skills")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.On("not a repo"); err == nil {
		t.Fatal("a malformed repository name connected")
	}

	info, err := src.RepositoryInfo(t.Context())
	if err != nil || info.ID != 4242 || info.FullName != "acme/skills" || info.DefaultBranch != "main" {
		t.Fatalf("info %+v %v", info, err)
	}
	if got, err := src.ResolveCommit(t.Context(), "v1.2"); err != nil || got != srcCommit {
		t.Fatalf("resolve %q %v", got, err)
	}
	if _, err := src.ResolveCommit(t.Context(), "nope"); !Missing(err) {
		t.Fatalf("an unknown ref is Missing: %v", err)
	}

	dir, err := src.DirAt(t.Context(), srcCommit, "skills/pdf-tools/")
	if err != nil || !dir.Found || dir.SHA != "d1" {
		t.Fatalf("dir %+v %v", dir, err)
	}
	want := []TreeFile{
		{Path: "SKILL.md", Mode: "100644", Type: "blob", SHA: "b1", Size: 12},
		{Path: "scripts/run.sh", Mode: "100755", Type: "blob", SHA: "b2", Size: 5},
	}
	if len(dir.Files) != len(want) || dir.Files[0] != want[0] || dir.Files[1] != want[1] {
		t.Fatalf("files %+v, want %+v (a sibling directory sharing the prefix is left out)", dir.Files, want)
	}
	if dir, err := src.DirAt(t.Context(), srcCommit, "skills/absent"); err != nil || dir.Found || len(dir.Files) != 0 {
		t.Fatalf("absent %+v %v", dir, err)
	}
	if _, err := src.DirAt(t.Context(), "main", "skills"); err == nil {
		t.Fatal("DirAt read at a branch name, not a commit")
	}

	if b, err := src.Blob(t.Context(), "b2"); err != nil || string(b) != "echo\n" {
		t.Fatalf("blob %q %v", b, err)
	}
	if id, found, err := src.License(t.Context()); err != nil || !found || id != "MIT" {
		t.Fatalf("licence %q %v %v", id, found, err)
	}
	none, _ := g.On("acme/nolicence")
	if id, found, err := none.License(t.Context()); err != nil || found || id != "" {
		t.Fatalf("no licence %q %v %v", id, found, err)
	}
}

func TestDirAtRefusesATruncatedTree(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/git/trees/{sha}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"sha":"t0","truncated":true,"tree":[]}`)
	})
	if _, err := connectToMux(t, mux).DirAt(t.Context(), srcCommit, "x"); err != ErrTreeTruncated {
		t.Fatalf("got %v", err)
	}
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test -race -count=1 ./internal/factory/forge -run 'TestSkillSourceReads|TestDirAtRefusesATruncatedTree'`
Expected: FAIL — `g.On undefined`, `info.ID undefined`.

- [ ] **Step 3: Implement**

In `internal/factory/forge/visibility.go`, add the field and set it:

```go
type RepositoryInfo struct {
	// ID is GitHub's immutable repository id: a renamed or re-created repository keeps or
	// changes it, so an import records it beside the name (skills design D16).
	ID            int64
	FullName      string
	DefaultBranch string
	Private       bool
	// Visibility is public, private or internal (v4 D3), lowercased; from Private when the reply
	// has none, as an older GHES's does.
	Visibility string
}
```

and in `RepositoryInfo()` return `RepositoryInfo{ID: r.GetID(), FullName: r.GetFullName(), DefaultBranch: r.GetDefaultBranch(), Private: *r.Private, Visibility: vis}`.

Create `internal/factory/forge/skilltree.go`:

```go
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

// TreeFile is one non-directory entry under a directory of a commit's tree: its path relative to
// that directory, its git mode (100644, 100755, 120000 a symlink, 160000 a submodule), its git
// type (blob, or commit for a submodule), its object sha and its size in bytes (0 when not a blob).
type TreeFile struct {
	Path, Mode, Type, SHA string
	Size                  int
}

// DirTree is a directory of one commit: its tree sha and every entry under it, recursively,
// subdirectories themselves left out. Found is false when the commit has no such directory.
type DirTree struct {
	SHA   string
	Files []TreeFile
	Found bool
}

// ErrTreeTruncated is a recursive tree GitHub cut short (over 100,000 entries or 7 MB): a
// directory read from it could miss files, so it is never answered.
var ErrTreeTruncated = errors.New("forge: the tree is too large to read in one call")

// On is a connection to repository with this connection's credentials: the same installation
// token, so it reads what that token may read, the installation's repositories and public ones.
// It is how the factory reads a skill's import source (skills design D16).
func (g *GitHub) On(repository string) (*GitHub, error) {
	if !repoRE.MatchString(repository) {
		return nil, fmt.Errorf("forge: repository %q is not owner/name", repository)
	}
	owner, name, _ := strings.Cut(repository, "/")
	return &GitHub{rest: g.rest, v4: g.v4, tokens: g.tokens, api: g.api, plain: g.plain, agent: g.agent,
		owner: owner, name: name, now: g.now}, nil
}

// Missing reports GitHub answering 404 or 422 to a read: the repository, ref or object does not
// exist, or this connection may not see it. Callers turn it into a refusal, not a retry.
func Missing(err error) bool {
	var er *github.ErrorResponse
	if !errors.As(err, &er) || er.Response == nil {
		return false
	}
	return er.Response.StatusCode == http.StatusNotFound || er.Response.StatusCode == http.StatusUnprocessableEntity
}

// markRead records a read's health: an answer that something is missing is a healthy call.
func (g *GitHub) markRead(err error) {
	if Missing(err) {
		g.mark(nil)
		return
	}
	g.mark(err)
}

// ResolveCommit is ref (a branch, a tag or a sha) as a full 40-hex commit sha.
func (g *GitHub) ResolveCommit(ctx context.Context, ref string) (string, error) {
	sha, _, err := g.rest.Repositories.GetCommitSHA1(ctx, g.owner, g.name, ref, "")
	g.markRead(err)
	if err != nil {
		return "", wrap("resolve "+ref, err)
	}
	if !commitSHA.MatchString(sha) {
		return "", fmt.Errorf("forge: %s did not resolve to a commit sha", ref)
	}
	return sha, nil
}

// DirAt is dir in commit's tree, read with one recursive tree call. commit must be a 40-hex sha,
// so a moving branch never stands in for the pinned commit.
func (g *GitHub) DirAt(ctx context.Context, commit, dir string) (DirTree, error) {
	if !commitSHA.MatchString(commit) {
		return DirTree{}, fmt.Errorf("forge: read %s: %q is not a 40-hex commit", dir, commit)
	}
	tree, _, err := g.rest.Git.GetTree(ctx, g.owner, g.name, commit, true)
	g.markRead(err)
	if err != nil {
		return DirTree{}, wrap("read the tree at "+commit, err)
	}
	if tree.GetTruncated() {
		return DirTree{}, ErrTreeTruncated
	}
	dir = strings.Trim(dir, "/")
	prefix := dir + "/"
	var out DirTree
	for _, e := range tree.Entries {
		p := e.GetPath()
		switch {
		case p == dir && e.GetType() == "tree":
			out.SHA, out.Found = e.GetSHA(), true
		case strings.HasPrefix(p, prefix) && e.GetType() != "tree":
			out.Files = append(out.Files, TreeFile{Path: strings.TrimPrefix(p, prefix), Mode: e.GetMode(),
				Type: e.GetType(), SHA: e.GetSHA(), Size: e.GetSize()})
		}
	}
	return out, nil
}

// Blob is the raw bytes of one git blob.
func (g *GitHub) Blob(ctx context.Context, sha string) ([]byte, error) {
	b, _, err := g.rest.Git.GetBlobRaw(ctx, g.owner, g.name, sha)
	g.markRead(err)
	if err != nil {
		return nil, wrap("read blob "+sha, err)
	}
	return b, nil
}

// License is the repository's licence as GitHub detects it: its SPDX id, else its name. found is
// false when GitHub finds none (404) or cannot name it.
func (g *GitHub) License(ctx context.Context) (string, bool, error) {
	l, _, err := g.rest.Repositories.License(ctx, g.owner, g.name)
	g.markRead(err)
	if Missing(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, wrap("read the licence", err)
	}
	id := l.GetLicense().GetSPDXID()
	if id == "" || id == "NOASSERTION" {
		id = l.GetLicense().GetName()
	}
	return id, id != "", nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/forge/...`
Expected: PASS (the whole package: `RepositoryInfo` gained a field only).

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge/skilltree.go internal/factory/forge/skilltree_test.go internal/factory/forge/visibility.go
git commit -m "feat(forge): read a skill source's commit, tree, blobs and licence"
```

---

### Task 2: Forge writes: one commit, then the branch

**Files:**
- Create: `internal/factory/forge/skillcommit.go`, `internal/factory/forge/skillcommit_test.go`
- Modify: `internal/factory/forge/policychange.go` (`CreateBranch` uses `branchExists`)

**Interfaces:**
- Consumes: `ErrBranchExists`, `commitSHA`, `wrap`.
- Produces:
  - `type FileChange struct { Path, Mode string; Content []byte; Delete bool }`
  - `func (g *GitHub) CommitChanges(ctx context.Context, parent, message string, changes []FileChange) (string, error)`
  - `func (g *GitHub) CreateBranchAt(ctx context.Context, branch, sha string) error` — `ErrBranchExists` when it exists
  - `func (g *GitHub) MoveBranch(ctx context.Context, branch, sha string) error` — force

- [ ] **Step 1: Write the failing tests**

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

const parentCommit = "2222222222222222222222222222222222222222"

// One commit on the parent's tree: written files carry their content and mode, a deleted file
// is sent with "sha": null, and no ref moves.
func TestCommitChanges(t *testing.T) {
	var treeReq struct {
		BaseTree string            `json:"base_tree"`
		Tree     []json.RawMessage `json:"tree"`
	}
	var commitReq struct {
		Message string   `json:"message"`
		Tree    string   `json:"tree"`
		Parents []string `json:"parents"`
	}
	refMoved := false
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/git/commits/{sha}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"sha":"`+r.PathValue("sha")+`","tree":{"sha":"basetree"}}`)
	})
	mux.HandleFunc("POST /repos/owner/repo/git/trees", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&treeReq); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"sha":"newtree"}`)
	})
	mux.HandleFunc("POST /repos/owner/repo/git/commits", func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&commitReq); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"sha":"3333333333333333333333333333333333333333"}`)
	})
	mux.HandleFunc("/repos/owner/repo/git/refs/", func(http.ResponseWriter, *http.Request) { refMoved = true })
	g := connectToMux(t, mux)

	sha, err := g.CommitChanges(t.Context(), parentCommit, "skills: import pdf-tools", []FileChange{
		{Path: ".agents/skills/pdf-tools/SKILL.md", Mode: "100644", Content: []byte("---\nname: pdf-tools\n---\n")},
		{Path: ".agents/skills/pdf-tools/scripts/run.sh", Mode: "100755", Content: []byte("echo\n")},
		{Path: ".agents/skills/old/SKILL.md", Delete: true},
	})
	if err != nil || sha != "3333333333333333333333333333333333333333" || refMoved {
		t.Fatalf("sha %q err %v ref moved %v", sha, err, refMoved)
	}
	if treeReq.BaseTree != "basetree" || len(treeReq.Tree) != 3 {
		t.Fatalf("tree request %+v", treeReq)
	}
	var written, script, deleted map[string]any
	_ = json.Unmarshal(treeReq.Tree[0], &written)
	_ = json.Unmarshal(treeReq.Tree[1], &script)
	_ = json.Unmarshal(treeReq.Tree[2], &deleted)
	if written["content"] != "---\nname: pdf-tools\n---\n" || written["mode"] != "100644" || script["mode"] != "100755" {
		t.Fatalf("written %v script %v", written, script)
	}
	if v, ok := deleted["sha"]; !ok || v != nil || deleted["path"] != ".agents/skills/old/SKILL.md" {
		t.Fatalf("a deletion is sha: null: %s", treeReq.Tree[2])
	}
	if commitReq.Tree != "newtree" || len(commitReq.Parents) != 1 || commitReq.Parents[0] != parentCommit || commitReq.Message != "skills: import pdf-tools" {
		t.Fatalf("commit request %+v", commitReq)
	}

	if _, err := g.CommitChanges(t.Context(), "main", "m", []FileChange{{Path: "x", Content: []byte("x")}}); err == nil {
		t.Fatal("a branch name accepted as the parent")
	}
	if _, err := g.CommitChanges(t.Context(), parentCommit, "m", nil); err == nil {
		t.Fatal("an empty commit accepted")
	}
}

func TestCreateBranchAtAndMoveBranch(t *testing.T) {
	var force any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /repos/owner/repo/git/refs", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Ref, SHA string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Ref == "refs/heads/maku/skill-import-taken" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"message":"Reference already exists"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ref":"`+in.Ref+`","object":{"sha":"`+in.SHA+`"}}`)
	})
	mux.HandleFunc("PATCH /repos/owner/repo/git/refs/{ref...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("ref") != "heads/maku/skill-import-taken" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		force = in["force"]
		_, _ = io.WriteString(w, `{"ref":"refs/heads/maku/skill-import-taken"}`)
	})
	g := connectToMux(t, mux)
	if err := g.CreateBranchAt(t.Context(), "maku/skill-import-pdf-tools", parentCommit); err != nil {
		t.Fatal(err)
	}
	if err := g.CreateBranchAt(t.Context(), "maku/skill-import-taken", parentCommit); !errors.Is(err, ErrBranchExists) {
		t.Fatalf("got %v", err)
	}
	if err := g.MoveBranch(t.Context(), "maku/skill-import-taken", parentCommit); err != nil || force != true {
		t.Fatalf("move: %v force %v", err, force)
	}
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test -race -count=1 ./internal/factory/forge -run 'TestCommitChanges|TestCreateBranchAtAndMoveBranch'`
Expected: FAIL — `FileChange undefined`.

- [ ] **Step 3: Implement**

In `internal/factory/forge/policychange.go`, replace the inline 422 check of `CreateBranch` with `branchExists(err)`:

```go
	if err != nil {
		if branchExists(err) {
			return ErrBranchExists
		}
		return fmt.Errorf("forge: create policy-change branch: %w", err)
	}
```

Create `internal/factory/forge/skillcommit.go`:

```go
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

// FileChange is one path a commit writes or deletes. A write carries Content and Mode (100755
// keeps a script executable; anything else is written 100644); Delete removes the path.
type FileChange struct {
	Path    string
	Mode    string
	Content []byte
	Delete  bool
}

// CommitChanges makes one commit whose parent is parent and whose tree is parent's with changes
// applied, and returns its sha. No ref moves: CreateBranchAt or MoveBranch points a branch at it,
// so a default branch that moved meanwhile never makes the commit fail or land elsewhere.
func (g *GitHub) CommitChanges(ctx context.Context, parent, message string, changes []FileChange) (string, error) {
	if !commitSHA.MatchString(parent) {
		return "", fmt.Errorf("forge: commit on %q: not a 40-hex commit", parent)
	}
	if len(changes) == 0 {
		return "", errors.New("forge: a commit needs at least one change")
	}
	pc, _, err := g.rest.Git.GetCommit(ctx, g.owner, g.name, parent)
	g.mark(err)
	if err != nil {
		return "", wrap("read commit "+parent, err)
	}
	entries := make([]*github.TreeEntry, 0, len(changes))
	for _, c := range changes {
		e := &github.TreeEntry{Path: new(c.Path), Type: new("blob"), Mode: new("100644")}
		switch {
		case c.Delete: // SHA and Content nil: go-github sends "sha": null, which deletes the path
		case c.Mode == "100755":
			e.Mode, e.Content = new("100755"), new(string(c.Content))
		default:
			e.Content = new(string(c.Content))
		}
		entries = append(entries, e)
	}
	tree, _, err := g.rest.Git.CreateTree(ctx, g.owner, g.name, pc.GetTree().GetSHA(), entries)
	g.mark(err)
	if err != nil {
		return "", wrap("create a tree", err)
	}
	cm, _, err := g.rest.Git.CreateCommit(ctx, g.owner, g.name, github.Commit{Message: new(message),
		Tree: &github.Tree{SHA: tree.SHA}, Parents: []*github.Commit{{SHA: new(parent)}}}, nil)
	g.mark(err)
	if err != nil {
		return "", wrap("create a commit", err)
	}
	if !commitSHA.MatchString(cm.GetSHA()) {
		return "", errors.New("forge: the new commit has no sha")
	}
	return cm.GetSHA(), nil
}

// CreateBranchAt creates branch at sha; ErrBranchExists when the branch is already there.
func (g *GitHub) CreateBranchAt(ctx context.Context, branch, sha string) error {
	_, _, err := g.rest.Git.CreateRef(ctx, g.owner, g.name, github.CreateRef{Ref: "refs/heads/" + branch, SHA: sha})
	g.mark(err)
	if err != nil {
		if branchExists(err) {
			return ErrBranchExists
		}
		return wrap("create branch "+branch, err)
	}
	return nil
}

// MoveBranch points branch at sha, forced. Only for a branch whose name the factory owns
// (maku/skill-…): a closed pull request can leave one behind.
func (g *GitHub) MoveBranch(ctx context.Context, branch, sha string) error {
	_, _, err := g.rest.Git.UpdateRef(ctx, g.owner, g.name, "refs/heads/"+branch, github.UpdateRef{SHA: sha, Force: new(true)})
	g.mark(err)
	if err != nil {
		return wrap("move branch "+branch, err)
	}
	return nil
}

// branchExists is GitHub's 422 "Reference already exists".
func branchExists(err error) bool {
	var ge *github.ErrorResponse
	return errors.As(err, &ge) && ge.Response != nil && ge.Response.StatusCode == http.StatusUnprocessableEntity &&
		strings.Contains(strings.ToLower(ge.Message), "reference already exists")
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/forge/...`
Expected: PASS, including the existing `CreateBranch` tests.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge/skillcommit.go internal/factory/forge/skillcommit_test.go internal/factory/forge/policychange.go
git commit -m "feat(forge): commit file changes and point a branch at the commit"
```

---

### Task 3: `skillpr`: the package, its types and the request lines

**Files:**
- Create: `internal/factory/skillpr/skillpr.go`, `internal/factory/skillpr/request.go`, `internal/factory/skillpr/request_test.go`

**Interfaces:**
- Consumes: `forge.RepositoryInfo`, `forge.DirTree`, `forge.FileChange`, `forge.PR` (types only).
- Produces:
  - `type Kind string`; `KindImport = "import"`, `KindRemove = "remove"`
  - `type Request struct { Kind Kind; Source, Path, Ref, Name string; Roles []string; Context string }`
  - `func ParseRequest(text string) (Request, bool, error)` — `ok` false for any text that is not `skill: import|remove`; `err` is a `*Refusal` with `Request.Kind` set
  - `type Origin struct { Issue int; Requester string }`
  - `type Result struct { Number int; URL string; Created bool }`
  - `type Refusal struct { Code, Message string }` with `Error()`
  - `var ErrNoConnection error`
  - `type Target interface`, `type Source interface`, `type Service struct { Target func(string) (Target, bool); Source func(repository, source string) (Source, error) }` (methods in Tasks 5–6)

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseRequest(t *testing.T) {
	cases := []struct {
		name string
		text string
		ok   bool
		want Request
		code string // a refusal's code, "" when it parses
	}{
		{name: "import with ref and roles, notes kept for the pull request",
			text: "# Import pdf-tools\n\nskill: import acme/skills skills/pdf-tools v1.2\nroles: implementer tester\n\nWe fill PDF forms weekly.\n",
			ok:   true, want: Request{Kind: KindImport, Source: "acme/skills", Path: "skills/pdf-tools", Ref: "v1.2", Name: "pdf-tools",
				Roles: []string{"implementer", "tester"}, Context: "We fill PDF forms weekly."}},
		{name: "import without ref reads the source's default branch",
			text: "# t\n\nskill: import acme/skills skills/pdf-tools\r\nroles: reviewer\r\n",
			ok:   true, want: Request{Kind: KindImport, Source: "acme/skills", Path: "skills/pdf-tools", Name: "pdf-tools", Roles: []string{"reviewer"}}},
		{name: "remove", text: "# t\n\nskill: remove pdf-tools\n\nStopped by @a: it pins an old CLI.\n",
			ok: true, want: Request{Kind: KindRemove, Name: "pdf-tools", Context: "Stopped by @a: it pins an old CLI."}},
		{name: "generate is plan 3's", text: "# t\n\nskill: generate A skill for chart bumps\n", ok: false},
		{name: "an ordinary issue", text: "# Fix the link\n\nThe README link is dead.\n", ok: false},
		{name: "the request must be the first line", text: "# t\n\nPlease:\nskill: remove pdf-tools\n", ok: false},
		{name: "import without path", text: "# t\n\nskill: import acme/skills\nroles: implementer\n", ok: true, code: "bad_request"},
		{name: "import without roles", text: "# t\n\nskill: import acme/skills skills/pdf-tools\n", ok: true, code: "bad_roles"},
		{name: "import for the judge", text: "# t\n\nskill: import acme/skills skills/pdf-tools\nroles: judge\n", ok: true, code: "bad_roles"},
		{name: "a path climbing out", text: "# t\n\nskill: import acme/skills skills/../secrets\nroles: implementer\n", ok: true, code: "bad_request"},
		{name: "a name that is not a skill name", text: "# t\n\nskill: import acme/skills skills/PDF_Tools\nroles: implementer\n", ok: true, code: "bad_request"},
		{name: "a URL instead of owner/name", text: "# t\n\nskill: import https://evil.example/x skills/a\nroles: implementer\n", ok: true, code: "bad_request"},
		{name: "a ref starting with a dash", text: "# t\n\nskill: import acme/skills skills/a --upload-pack=x\nroles: implementer\n", ok: true, code: "bad_request"},
		{name: "remove with two names", text: "# t\n\nskill: remove a b\n", ok: true, code: "bad_request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := ParseRequest(c.text)
			if ok != c.ok {
				t.Fatalf("ok %v, want %v (%+v %v)", ok, c.ok, got, err)
			}
			if c.code != "" {
				var r *Refusal
				if !errors.As(err, &r) || r.Code != c.code || got.Kind == "" {
					t.Fatalf("err %v kind %q, want refusal %s with the kind set", err, got.Kind, c.code)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Kind != c.want.Kind || got.Source != c.want.Source || got.Path != c.want.Path || got.Ref != c.want.Ref ||
				got.Name != c.want.Name || !slices.Equal(got.Roles, c.want.Roles) || got.Context != c.want.Context {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseRequestCapsTheNotes(t *testing.T) {
	got, ok, err := ParseRequest("# t\n\nskill: remove a\n\n" + strings.Repeat("x", 5000))
	if !ok || err != nil || len(got.Context) != maxContext {
		t.Fatalf("%d %v %v", len(got.Context), ok, err)
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/factory/skillpr/...`
Expected: FAIL — package has no Go files / `ParseRequest undefined`.

- [ ] **Step 3: Implement**

`internal/factory/skillpr/skillpr.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package skillpr opens the pull requests that import a skill into a repository's
// .agents/skills/ or remove one from it (skills design D16, D17). No model reads anything here:
// the bytes of an imported skill are copied, checked and stamped, never interpreted. It never
// merges a pull request and never writes to a default branch.
package skillpr

import (
	"context"
	"errors"

	"github.com/Smana/maku/internal/factory/forge"
)

// skillsDir is where a repository's skills live.
const skillsDir = ".agents/skills/"

// ErrNoConnection is a repository without a connection that can open pull requests.
var ErrNoConnection = errors.New("skillpr: the repository has no write connection")

// Refusal is a request the factory will not act on, with the rule it broke. Code is one of the
// spec's refusal codes; Message names the offending value and never quotes file content.
type Refusal struct {
	Code, Message string
}

// Error implements error.
func (r *Refusal) Error() string { return "skillpr: " + r.Code + ": " + r.Message }

func refuse(code, msg string) error { return &Refusal{Code: code, Message: msg} }

// Origin is where a request came from: the issue and the login that filed it.
type Origin struct {
	Issue     int
	Requester string
}

// Result is the pull request opened, or the open one reused (Created false).
type Result struct {
	Number  int
	URL     string
	Created bool
}

// Target is the repository a skill pull request is opened on: the factory's write connection.
type Target interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	DefaultBranchHead(ctx context.Context) (string, error)
	DirAt(ctx context.Context, commit, dir string) (forge.DirTree, error)
	CommitChanges(ctx context.Context, parent, message string, changes []forge.FileChange) (string, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	MoveBranch(ctx context.Context, branch, sha string) error
	PullRequestForBranch(ctx context.Context, branch string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
}

// Source is the repository a skill is imported from, read with the target's installation token.
type Source interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	ResolveCommit(ctx context.Context, ref string) (string, error)
	DirAt(ctx context.Context, commit, dir string) (forge.DirTree, error)
	Blob(ctx context.Context, sha string) ([]byte, error)
	License(ctx context.Context) (string, bool, error)
}

// Service performs import and removal requests.
type Service struct {
	// Target is repository's write connection; false when there is none.
	Target func(repository string) (Target, bool)
	// Source reads source with repository's factory App token.
	Source func(repository, source string) (Source, error)
}

func (s *Service) target(repository string) (Target, bool) {
	if s == nil || s.Target == nil {
		return nil, false
	}
	return s.Target(repository)
}
```

`internal/factory/skillpr/request.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Kind is a request this package performs; `skill: generate` is a run's (plan 3).
type Kind string

// The two model-free requests.
const (
	KindImport Kind = "import"
	KindRemove Kind = "remove"
)

// Request is one parsed skill request.
type Request struct {
	Kind Kind
	// Source, Path and Ref locate an import: owner/name, the skill's directory in it, and a
	// branch, tag or commit ("" is the source's default branch).
	Source, Path, Ref string
	// Name is the skill's name: the removed skill's, or the last element of an import's Path.
	Name string
	// Roles is an import's maku-roles (D5).
	Roles []string
	// Context is the issue's text after the request lines, capped: the pull request quotes it.
	Context string
}

// maxContext caps the notes a request carries into a pull request body.
const maxContext = 2048

// acceptedRoles are the roles a skill may be offered to (D5).
var acceptedRoles = []string{"implementer", "tester", "reviewer"}

var (
	sourceRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	pathRE   = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	refRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)
	nameRE   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// ParseRequest reads a task's text (the intake's snapshot, "# title\n\nbody") for a skill import
// or removal: the body's first non-empty line is `skill: import <owner>/<repo> <path> [<ref>]`,
// followed by a `roles: …` line, or `skill: remove <name>`. ok is false for any other text,
// `skill: generate` included. err is a *Refusal for a malformed request, with Kind set.
func ParseRequest(text string) (Request, bool, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	i := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
		i = 1
	}
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i == len(lines) {
		return Request{}, false, nil
	}
	head, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), "skill:")
	if !ok {
		return Request{}, false, nil
	}
	f := strings.Fields(head)
	if len(f) == 0 {
		return Request{}, false, nil
	}
	rest := lines[i+1:]
	switch Kind(f[0]) {
	case KindImport:
		req, err := parseImport(f[1:], rest)
		return req, true, err
	case KindRemove:
		req, err := parseRemove(f[1:], rest)
		return req, true, err
	}
	return Request{}, false, nil
}

func parseImport(args, rest []string) (Request, error) {
	req := Request{Kind: KindImport}
	if len(args) < 2 || len(args) > 3 {
		return req, refuse("bad_request", "write `skill: import <owner>/<repo> <path> [<ref>]`")
	}
	req.Source, req.Path = args[0], strings.Trim(args[1], "/")
	if len(args) == 3 {
		req.Ref = args[2]
	}
	switch {
	case !sourceRE.MatchString(req.Source):
		return req, refuse("bad_request", fmt.Sprintf("%q is not a GitHub owner/name", req.Source))
	case !pathRE.MatchString(req.Path) || slices.ContainsFunc(strings.Split(req.Path, "/"), func(s string) bool { return s == "." || s == ".." }):
		return req, refuse("bad_request", fmt.Sprintf("%q is not a path inside the source repository", req.Path))
	case req.Ref != "" && (!refRE.MatchString(req.Ref) || strings.Contains(req.Ref, "..")):
		return req, refuse("bad_request", fmt.Sprintf("%q is not a branch, tag or commit", req.Ref))
	}
	req.Name = path.Base(req.Path)
	if !nameRE.MatchString(req.Name) || len(req.Name) > 64 {
		return req, refuse("bad_request", fmt.Sprintf("the directory name %q is not a skill name: lowercase letters, digits and hyphens, at most 64", req.Name))
	}
	var notes []string
	for _, l := range rest {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "roles:"); ok && req.Roles == nil {
			req.Roles = []string{}
			for _, r := range strings.Fields(v) {
				if !slices.Contains(acceptedRoles, r) {
					return req, refuse("bad_roles", fmt.Sprintf("%q is not a role skills are offered to: implementer, tester or reviewer", r))
				}
				if !slices.Contains(req.Roles, r) {
					req.Roles = append(req.Roles, r)
				}
			}
			continue
		}
		notes = append(notes, l)
	}
	if len(req.Roles) == 0 {
		return req, refuse("bad_roles", "add a line `roles: implementer` (or tester, reviewer) after the request")
	}
	req.Context = notesOf(notes)
	return req, nil
}

func parseRemove(args, rest []string) (Request, error) {
	req := Request{Kind: KindRemove}
	if len(args) != 1 || !nameRE.MatchString(args[0]) || len(args[0]) > 64 {
		return req, refuse("bad_request", "write `skill: remove <name>` with the skill's directory name")
	}
	req.Name, req.Context = args[0], notesOf(rest)
	return req, nil
}

func notesOf(lines []string) string {
	s := strings.TrimSpace(strings.Join(lines, "\n"))
	if len(s) > maxContext {
		s = strings.ToValidUTF8(s[:maxContext], "")
	}
	return s
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test -race -count=1 ./internal/factory/skillpr/...`
Expected: PASS. (If `ToValidUTF8` trims a split rune, `TestParseRequestCapsTheNotes` still holds: its notes are ASCII.)

- [ ] **Step 5: Commit**

```bash
git add internal/factory/skillpr/
git commit -m "feat(skillpr): parse skill import and removal requests"
```

---

### Task 4: `Stamp`: the role marker and provenance in `SKILL.md`

**Files:**
- Create: `internal/factory/skillpr/frontmatter.go`, `internal/factory/skillpr/frontmatter_test.go`

**Interfaces:**
- Produces:
  - `type Provenance struct { Repo string; RepoID int64; Path, Ref, TreeSHA, Pinned string }`
  - `func Stamp(skillMD []byte, roles []string, p Provenance) ([]byte, error)` — every byte outside `metadata`'s stamped keys unchanged; a `*Refusal{Code: "bad_frontmatter"}` otherwise

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"errors"
	"strings"
	"testing"
)

var prov = Provenance{Repo: "https://github.com/acme/skills", RepoID: 4242, Path: "skills/pdf-tools", Ref: "v1.2",
	TreeSHA: "d1", Pinned: "1111111111111111111111111111111111111111"}

const stamped = `  maku-roles: "implementer tester"
  github-repo: "https://github.com/acme/skills"
  github-repo-id: "4242"
  github-path: "skills/pdf-tools"
  github-ref: "v1.2"
  github-tree-sha: "d1"
  github-pinned: "1111111111111111111111111111111111111111"
`

func TestStamp(t *testing.T) {
	body := "\n# PDF tools\n\nRun `scripts/run.sh`.\n"
	cases := []struct {
		name, in, want string
	}{
		{name: "no metadata: appended at the end of the frontmatter",
			in:   "---\nname: pdf-tools\ndescription: Fill PDF forms.\n---\n" + body,
			want: "---\nname: pdf-tools\ndescription: Fill PDF forms.\nmetadata:\n" + stamped + "---\n" + body},
		{name: "a metadata block keeps its other keys, after ours",
			in:   "---\nname: pdf-tools\nmetadata:\n  author: acme\n  version: \"1.0\"\nlicense: MIT\n---\n" + body,
			want: "---\nname: pdf-tools\nmetadata:\n" + stamped + "  author: acme\n  version: \"1.0\"\nlicense: MIT\n---\n" + body},
		{name: "stale provenance and marker are replaced, not doubled",
			in:   "---\nname: pdf-tools\nmetadata:\n  github-ref: main\n  maku-roles: reviewer\n  author: acme\n---\n" + body,
			want: "---\nname: pdf-tools\nmetadata:\n" + stamped + "  author: acme\n---\n" + body},
		{name: "the block's own indentation is kept",
			in:   "---\nname: pdf-tools\nmetadata:\n    author: acme\n---\n" + body,
			want: "---\nname: pdf-tools\nmetadata:\n" + strings.ReplaceAll(stamped, "  ", "    ") + "    author: acme\n---\n" + body},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Stamp([]byte(c.in), []string{"implementer", "tester"}, prov)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

func TestStampRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"no frontmatter":        "# PDF tools\n",
		"an unclosed one":       "---\nname: pdf-tools\n",
		"CRLF frontmatter":      "---\r\nname: pdf-tools\r\n---\r\n",
		"inline metadata":       "---\nname: pdf-tools\nmetadata: {author: acme}\n---\n",
		"nested metadata value": "---\nname: pdf-tools\nmetadata:\n  author:\n    name: acme\n---\n",
		"not YAML":              "---\nname: [pdf\n---\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Stamp([]byte(in), []string{"implementer"}, prov)
			var r *Refusal
			if !errors.As(err, &r) || r.Code != "bad_frontmatter" {
				t.Fatalf("got %v", err)
			}
		})
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/factory/skillpr -run TestStamp`
Expected: FAIL — `Provenance undefined`.

- [ ] **Step 3: Implement**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Provenance is what an import records about its source, under the keys gh skill writes, so a
// skill installed by hand and one imported by Maku read the same on the Skills tab.
type Provenance struct {
	Repo    string // https://github.com/<owner>/<name>
	RepoID  int64  // GitHub's immutable id: a re-created repository of the same name differs
	Path    string // the skill's directory in the source
	Ref     string // the ref asked for, or the source's default branch
	TreeSHA string // the git tree of the skill's directory at Pinned
	Pinned  string // the commit copied
}

var (
	metadataBlock  = regexp.MustCompile(`^metadata:[ \t]*(#.*)?$`)
	metadataInline = regexp.MustCompile(`^metadata:[ \t]*[^ \t#]`)
)

// stampKeys are the metadata keys Stamp owns, in the order it writes them.
var stampKeys = []string{"maku-roles", "github-repo", "github-repo-id", "github-path", "github-ref", "github-tree-sha", "github-pinned"}

// Stamp returns skillMD with metadata.maku-roles and the six provenance keys set, every other byte
// unchanged: an existing value of one of those keys is replaced, other metadata keys are kept
// after them, and a frontmatter without metadata gains the block at its end. A SKILL.md without a
// "---" frontmatter, with flow-style metadata, or whose metadata is not a map of strings is
// refused with bad_frontmatter.
func Stamp(skillMD []byte, roles []string, p Provenance) ([]byte, error) {
	text := string(skillMD)
	if !strings.HasPrefix(text, "---\n") {
		return nil, refuse("bad_frontmatter", "SKILL.md does not start with a --- line")
	}
	rest := text[4:]
	var fm, after string
	switch end := strings.Index(rest, "\n---\n"); {
	case strings.HasPrefix(rest, "---\n"):
		fm, after = "", rest
	case end >= 0:
		fm, after = rest[:end+1], rest[end+1:]
	case strings.HasSuffix(rest, "\n---"):
		fm, after = rest[:len(rest)-3], "---"
	default:
		return nil, refuse("bad_frontmatter", "SKILL.md's frontmatter has no closing --- line")
	}
	lines := strings.SplitAfter(fm, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	meta := -1
	for i, l := range lines {
		k := strings.TrimRight(l, "\n")
		if metadataBlock.MatchString(k) {
			meta = i
			break
		}
		if metadataInline.MatchString(k) {
			return nil, refuse("bad_frontmatter", "metadata must be a block mapping, one key per line")
		}
	}
	var out []string
	if meta < 0 {
		out = append(slices.Clone(lines), "metadata:\n")
		out = append(out, stampLines("  ", roles, p)...)
	} else {
		j := meta + 1
		for j < len(lines) && (strings.TrimSpace(lines[j]) == "" || lines[j][0] == ' ' || lines[j][0] == '\t') {
			j++
		}
		children := lines[meta+1 : j]
		indent := "  "
		for _, c := range children {
			if strings.TrimSpace(c) != "" {
				indent = c[:len(c)-len(strings.TrimLeft(c, " \t"))]
				break
			}
		}
		out = append(out, lines[:meta+1]...)
		out = append(out, stampLines(indent, roles, p)...)
		out = append(out, dropStamped(children, indent)...)
		out = append(out, lines[j:]...)
	}
	newFM := strings.Join(out, "")
	var doc struct {
		Metadata map[string]string `yaml:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(newFM), &doc); err != nil {
		return nil, refuse("bad_frontmatter", "the frontmatter is not YAML whose metadata maps strings to strings")
	}
	if doc.Metadata["maku-roles"] != strings.Join(roles, " ") || doc.Metadata["github-pinned"] != p.Pinned {
		return nil, refuse("bad_frontmatter", "the stamped metadata did not read back")
	}
	return []byte("---\n" + newFM + after), nil
}

func stampLines(indent string, roles []string, p Provenance) []string {
	vals := []string{strings.Join(roles, " "), p.Repo, strconv.FormatInt(p.RepoID, 10), p.Path, p.Ref, p.TreeSHA, p.Pinned}
	out := make([]string, len(stampKeys))
	for i, k := range stampKeys {
		out[i] = indent + k + ": " + strconv.Quote(vals[i]) + "\n"
	}
	return out
}

// dropStamped removes, from a metadata block's lines, each key Stamp owns at the block's
// indentation and the more-indented lines that continue it.
func dropStamped(children []string, indent string) []string {
	var out []string
	skipping := false
	for _, c := range children {
		body := strings.TrimLeft(c, " \t")
		depth := len(c) - len(body)
		if skipping && strings.TrimSpace(c) != "" && depth > len(indent) {
			continue
		}
		skipping = false
		if depth == len(indent) {
			if k, _, ok := strings.Cut(strings.TrimRight(body, "\n"), ":"); ok && slices.Contains(stampKeys, strings.TrimSpace(k)) {
				skipping = true
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/skillpr/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/skillpr/frontmatter.go internal/factory/skillpr/frontmatter_test.go
git commit -m "feat(skillpr): stamp the role marker and provenance into SKILL.md"
```

---

### Task 5: `Service.Import`

**Files:**
- Create: `internal/factory/skillpr/validate.go`, `internal/factory/skillpr/import.go`, `internal/factory/skillpr/import_test.go`, `internal/factory/skillpr/fakes_test.go`

**Interfaces:**
- Consumes: plan 1's validator in `internal/skills`; Tasks 1–4.
- Produces: `func (s *Service) Import(ctx context.Context, repository string, req Request, o Origin) (Result, error)`; unexported `skillFile`, `precheck`, `validateFiles`, `openPR`, `publish` (Task 6 reuses the last two).

- [ ] **Step 1: Read plan 1's validator**

Run: `go doc -all ./internal/skills | head -80`
Find the function that checks one skill's files and returns its refusal code (spec §Validation; the codes are the Global Constraints'). `validateFiles` below is written against `func Check(name string, files []skills.File) (code, message string)` with `skills.File{Path, Mode string; Content []byte}`. If plan 1 named it differently, change only the body of `validateFiles`; its signature and its callers stay.

- [ ] **Step 2: Write the fakes and the failing test**

`internal/factory/skillpr/fakes_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/google/go-github/v92/github"
)

const (
	head = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	src1 = "1111111111111111111111111111111111111111"
	made = "cccccccccccccccccccccccccccccccccccccccc"
)

// missing is GitHub's 404 as forge.Missing reads it.
var missing = fmt.Errorf("forge: read: %w", &github.ErrorResponse{Response: &http.Response{StatusCode: http.StatusNotFound}})

type fakeTarget struct {
	info      forge.RepositoryInfo
	dirs      map[string]forge.DirTree // "<commit>:<dir>"
	open      map[string]forge.PR      // by branch
	commits   [][]forge.FileChange
	messages  []string
	branches  map[string]string
	moved     map[string]string
	created   []forge.PR
	takenRefs map[string]bool
}

func newTarget() *fakeTarget {
	return &fakeTarget{info: forge.RepositoryInfo{FullName: "Smana/app", DefaultBranch: "main", Visibility: "public"},
		dirs: map[string]forge.DirTree{}, open: map[string]forge.PR{}, branches: map[string]string{}, moved: map[string]string{}, takenRefs: map[string]bool{}}
}

func (f *fakeTarget) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) { return f.info, nil }
func (f *fakeTarget) DefaultBranchHead(context.Context) (string, error)            { return head, nil }
func (f *fakeTarget) DirAt(_ context.Context, commit, dir string) (forge.DirTree, error) {
	return f.dirs[commit+":"+dir], nil
}
func (f *fakeTarget) CommitChanges(_ context.Context, parent, message string, ch []forge.FileChange) (string, error) {
	if parent != head {
		return "", errors.New("commit on a parent other than the head read")
	}
	f.commits, f.messages = append(f.commits, ch), append(f.messages, message)
	return made, nil
}
func (f *fakeTarget) CreateBranchAt(_ context.Context, branch, sha string) error {
	if f.takenRefs[branch] {
		return forge.ErrBranchExists
	}
	f.branches[branch] = sha
	return nil
}
func (f *fakeTarget) MoveBranch(_ context.Context, branch, sha string) error { f.moved[branch] = sha; return nil }
func (f *fakeTarget) PullRequestForBranch(_ context.Context, branch string) (int, error) {
	return f.open[branch].Number, nil
}
func (f *fakeTarget) PullRequest(_ context.Context, n int) (forge.PR, error) {
	for _, p := range f.open {
		if p.Number == n {
			return p, nil
		}
	}
	return forge.PR{}, errors.New("no such pull request")
}
func (f *fakeTarget) CreatePR(_ context.Context, base, headRef, title, body string, _ bool) (forge.PR, error) {
	p := forge.PR{Number: 40 + len(f.created), URL: "https://github.com/Smana/app/pull/40", BaseRef: base, HeadRef: headRef, Title: title, Body: body}
	f.created = append(f.created, p)
	return p, nil
}

type fakeSource struct {
	info    forge.RepositoryInfo
	infoErr error
	refs    map[string]string
	dirs    map[string]forge.DirTree
	blobs   map[string][]byte
	licence string
	reads   int
}

func (f *fakeSource) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) { return f.info, f.infoErr }
func (f *fakeSource) ResolveCommit(_ context.Context, ref string) (string, error) {
	if c, ok := f.refs[ref]; ok {
		return c, nil
	}
	return "", missing
}
func (f *fakeSource) DirAt(_ context.Context, commit, dir string) (forge.DirTree, error) {
	return f.dirs[commit+":"+dir], nil
}
func (f *fakeSource) Blob(_ context.Context, sha string) ([]byte, error) {
	f.reads++
	b, ok := f.blobs[sha]
	if !ok {
		return nil, missing
	}
	return b, nil
}
func (f *fakeSource) License(context.Context) (string, bool, error) { return f.licence, f.licence != "", nil }

const skillMD = "---\nname: pdf-tools\ndescription: Fill PDF forms with the repository's script.\n---\n\nRun `scripts/run.sh`.\n"

// pdfSource is acme/skills with skills/pdf-tools at src1, its default branch main.
func pdfSource() *fakeSource {
	return &fakeSource{
		info: forge.RepositoryInfo{ID: 4242, FullName: "acme/skills", DefaultBranch: "main", Visibility: "public"},
		refs: map[string]string{"main": src1, "v1.2": src1},
		dirs: map[string]forge.DirTree{src1 + ":skills/pdf-tools": {SHA: "d1", Found: true, Files: []forge.TreeFile{
			{Path: "SKILL.md", Mode: "100644", Type: "blob", SHA: "b1", Size: len(skillMD)},
			{Path: "scripts/run.sh", Mode: "100755", Type: "blob", SHA: "b2", Size: 5},
		}}},
		blobs:   map[string][]byte{"b1": []byte(skillMD), "b2": []byte("echo\n")},
		licence: "MIT",
	}
}

func service(tg *fakeTarget, sc *fakeSource) *Service {
	return &Service{Target: func(string) (Target, bool) { return tg, true },
		Source: func(_, _ string) (Source, error) { return sc, nil }}
}
```

`internal/factory/skillpr/import_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

var importReq = Request{Kind: KindImport, Source: "acme/skills", Path: "skills/pdf-tools", Name: "pdf-tools",
	Roles: []string{"implementer", "tester"}, Context: "We fill PDF forms weekly."}

func TestImportOpensOnePullRequest(t *testing.T) {
	tg, sc := newTarget(), pdfSource()
	res, err := service(tg, sc).Import(t.Context(), "Smana/app", importReq, Origin{Issue: 7, Requester: "Smana"})
	if err != nil || !res.Created || res.Number != 40 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(tg.commits) != 1 || len(tg.commits[0]) != 2 {
		t.Fatalf("one commit of two files: %+v", tg.commits)
	}
	md, script := tg.commits[0][0], tg.commits[0][1]
	if md.Path != ".agents/skills/pdf-tools/SKILL.md" || script.Path != ".agents/skills/pdf-tools/scripts/run.sh" ||
		script.Mode != "100755" || string(script.Content) != "echo\n" {
		t.Fatalf("files %+v / %+v", md.Path, script)
	}
	for _, want := range []string{`maku-roles: "implementer tester"`, `github-repo: "https://github.com/acme/skills"`,
		`github-repo-id: "4242"`, `github-ref: "main"`, `github-tree-sha: "d1"`, `github-pinned: "` + src1 + `"`} {
		if !strings.Contains(string(md.Content), want) {
			t.Errorf("SKILL.md lacks %s:\n%s", want, md.Content)
		}
	}
	if !strings.HasSuffix(string(md.Content), "---\n\nRun `scripts/run.sh`.\n") {
		t.Errorf("the body changed:\n%s", md.Content)
	}
	if tg.branches["maku/skill-import-pdf-tools"] != made {
		t.Fatalf("branch %v", tg.branches)
	}
	pr := tg.created[0]
	if pr.BaseRef != "main" || pr.HeadRef != "maku/skill-import-pdf-tools" || pr.Title != "skills: import pdf-tools from acme/skills" {
		t.Fatalf("%+v", pr)
	}
	for _, want := range []string{"#7", "@Smana", src1, "`d1`", "MIT", "implementer tester", "`scripts/run.sh` | 5",
		"never merges", "> We fill PDF forms weekly."} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, pr.Body)
		}
	}
}

func TestImportReusesAnOpenPullRequest(t *testing.T) {
	tg, sc := newTarget(), pdfSource()
	tg.open["maku/skill-import-pdf-tools"] = forge.PR{Number: 33, URL: "https://github.com/Smana/app/pull/33", State: "OPEN"}
	res, err := service(tg, sc).Import(t.Context(), "Smana/app", importReq, Origin{Issue: 7})
	if err != nil || res.Created || res.Number != 33 || len(tg.commits) != 0 || sc.reads != 0 {
		t.Fatalf("%+v %v commits %d reads %d", res, err, len(tg.commits), sc.reads)
	}
}

func TestImportMovesALeftoverBranch(t *testing.T) {
	tg, sc := newTarget(), pdfSource()
	tg.takenRefs["maku/skill-import-pdf-tools"] = true
	if _, err := service(tg, sc).Import(t.Context(), "Smana/app", importReq, Origin{}); err != nil {
		t.Fatal(err)
	}
	if tg.moved["maku/skill-import-pdf-tools"] != made {
		t.Fatalf("moved %v", tg.moved)
	}
}

func TestImportRefuses(t *testing.T) {
	big := make([]forge.TreeFile, 65)
	for i := range big {
		big[i] = forge.TreeFile{Path: strings.Repeat("f", i+1), Mode: "100644", Type: "blob", SHA: "x", Size: 1}
	}
	cases := []struct {
		name string
		edit func(tg *fakeTarget, sc *fakeSource, req *Request)
		code string
	}{
		{"an unknown ref", func(_ *fakeTarget, _ *fakeSource, r *Request) { r.Ref = "v9" }, "source_unreadable"},
		{"an unreadable source", func(_ *fakeTarget, sc *fakeSource, _ *Request) { sc.infoErr = missing }, "source_unreadable"},
		{"no such directory", func(_ *fakeTarget, _ *fakeSource, r *Request) { r.Path, r.Name = "skills/absent", "absent" }, "source_unreadable"},
		{"a private source into a public repository", func(_ *fakeTarget, sc *fakeSource, _ *Request) {
			sc.info.Private, sc.info.Visibility = true, "private"
		}, "source_private"},
		{"the skill exists already", func(tg *fakeTarget, _ *fakeSource, _ *Request) {
			tg.dirs[head+":.agents/skills/pdf-tools"] = forge.DirTree{Found: true, SHA: "e"}
		}, "skill_exists"},
		{"65 files", func(_ *fakeTarget, sc *fakeSource, _ *Request) {
			sc.dirs[src1+":skills/pdf-tools"] = forge.DirTree{Found: true, SHA: "d1", Files: big}
		}, "too_many_files"},
		{"a file over 256 KiB", func(_ *fakeTarget, sc *fakeSource, _ *Request) {
			d := sc.dirs[src1+":skills/pdf-tools"]
			d.Files[1].Size = 256<<10 + 1
			sc.dirs[src1+":skills/pdf-tools"] = d
		}, "file_too_large"},
		{"a symlink", func(_ *fakeTarget, sc *fakeSource, _ *Request) {
			d := sc.dirs[src1+":skills/pdf-tools"]
			d.Files[1].Mode = "120000"
			sc.dirs[src1+":skills/pdf-tools"] = d
		}, "not_a_file"},
		{"no SKILL.md", func(_ *fakeTarget, sc *fakeSource, _ *Request) {
			d := sc.dirs[src1+":skills/pdf-tools"]
			d.Files = d.Files[1:]
			sc.dirs[src1+":skills/pdf-tools"] = d
		}, "bad_frontmatter"},
		{"a binary script", func(_ *fakeTarget, sc *fakeSource, _ *Request) { sc.blobs["b2"] = []byte{0xff, 0xfe, 0x00} }, "not_text"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tg, sc, req := newTarget(), pdfSource(), importReq
			c.edit(tg, sc, &req)
			_, err := service(tg, sc).Import(t.Context(), "Smana/app", req, Origin{})
			var r *Refusal
			if !errors.As(err, &r) || r.Code != c.code {
				t.Fatalf("got %v, want %s", err, c.code)
			}
			if len(tg.commits) != 0 || len(tg.created) != 0 {
				t.Fatal("a refused import wrote")
			}
		})
	}
}

func TestImportWithoutConnection(t *testing.T) {
	s := &Service{Target: func(string) (Target, bool) { return nil, false }}
	if _, err := s.Import(t.Context(), "Smana/app", importReq, Origin{}); !errors.Is(err, ErrNoConnection) {
		t.Fatal(err)
	}
}
```

- [ ] **Step 3: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/factory/skillpr -run TestImport`
Expected: FAIL — `s.Import undefined`.

- [ ] **Step 4: Implement**

`internal/factory/skillpr/validate.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"fmt"
	"slices"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// The limits a tree is checked against before any file is read (spec §Validation), so an
// oversized source costs one tree read. internal/skills checks the same, and more, on the bytes.
const (
	maxFiles      = 64
	maxFileBytes  = 256 << 10
	maxSkillBytes = 1 << 20
)

// skillFile is one file of a skill, its path relative to the skill's directory.
type skillFile struct {
	Path, Mode string
	Content    []byte
}

func precheck(files []forge.TreeFile) error {
	if len(files) > maxFiles {
		return refuse("too_many_files", fmt.Sprintf("the skill has %d files; the limit is %d", len(files), maxFiles))
	}
	total := 0
	for _, f := range files {
		if f.Type != "blob" || f.Mode == "120000" {
			return refuse("not_a_file", f.Path+" is a symlink or a submodule")
		}
		if f.Size > maxFileBytes {
			return refuse("file_too_large", fmt.Sprintf("%s is %d bytes; the limit is %d", f.Path, f.Size, maxFileBytes))
		}
		total += f.Size
	}
	if total > maxSkillBytes {
		return refuse("skill_too_large", fmt.Sprintf("the skill is %d bytes; the limit is %d", total, maxSkillBytes))
	}
	if !slices.ContainsFunc(files, func(f forge.TreeFile) bool { return f.Path == "SKILL.md" }) {
		return refuse("bad_frontmatter", "the directory has no SKILL.md")
	}
	return nil
}

// validateFiles is plan 1's validator over name's files, as they will land: a refusal, or nil.
func validateFiles(name string, files []skillFile) error {
	in := make([]skills.File, len(files))
	for i, f := range files {
		in[i] = skills.File{Path: f.Path, Mode: f.Mode, Content: f.Content}
	}
	if code, msg := skills.Check(name, in); code != "" {
		return refuse(code, msg)
	}
	return nil
}
```

`internal/factory/skillpr/import.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
)

// Import copies req's skill from its GitHub source into repository's .agents/skills/<name>/ and
// opens the pull request: the source's bytes, except SKILL.md's frontmatter, which gains the role
// marker and the provenance keys. An open pull request for the same skill is returned instead.
// A private source is refused for a public repository: the copy would publish it.
func (s *Service) Import(ctx context.Context, repository string, req Request, o Origin) (Result, error) {
	if req.Kind != KindImport {
		return Result{}, refuse("bad_request", "not an import request")
	}
	git, ok := s.target(repository)
	if !ok || s.Source == nil {
		return Result{}, ErrNoConnection
	}
	branch := "maku/skill-import-" + req.Name
	if res, found, err := openPR(ctx, git, branch); err != nil || found {
		return res, err
	}
	src, err := s.Source(repository, req.Source)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: connect to %s: %w", req.Source, err)
	}
	tinfo, err := git.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s: %w", repository, err)
	}
	sinfo, err := src.RepositoryInfo(ctx)
	if forge.Missing(err) {
		return Result{}, refuse("source_unreadable", fmt.Sprintf("the factory's GitHub App cannot read %s", req.Source))
	}
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s: %w", req.Source, err)
	}
	if sinfo.PrivateCode() && !tinfo.PrivateCode() {
		return Result{}, refuse("source_private", fmt.Sprintf("%s is not public and %s is: the copy would publish it", req.Source, repository))
	}
	ref := cmp.Or(req.Ref, sinfo.DefaultBranch)
	commit, err := src.ResolveCommit(ctx, ref)
	if forge.Missing(err) {
		return Result{}, refuse("source_unreadable", fmt.Sprintf("%s has no branch, tag or commit %s", req.Source, ref))
	}
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: resolve %s: %w", ref, err)
	}
	dir, err := src.DirAt(ctx, commit, req.Path)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s at %s: %w", req.Path, commit, err)
	}
	if !dir.Found {
		return Result{}, refuse("source_unreadable", fmt.Sprintf("%s has no directory %s at %s", req.Source, req.Path, commit))
	}
	if err := precheck(dir.Files); err != nil {
		return Result{}, err
	}
	headSHA, err := git.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s's head: %w", repository, err)
	}
	if have, err := git.DirAt(ctx, headSHA, skillsDir+req.Name); err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s: %w", skillsDir+req.Name, err)
	} else if have.Found {
		return Result{}, refuse("skill_exists", fmt.Sprintf("%s%s exists: propose its removal first, then import again", skillsDir, req.Name))
	}

	prov := Provenance{Repo: "https://github.com/" + sinfo.FullName, RepoID: sinfo.ID, Path: req.Path, Ref: ref, TreeSHA: dir.SHA, Pinned: commit}
	files := make([]skillFile, 0, len(dir.Files))
	for _, f := range dir.Files {
		b, err := src.Blob(ctx, f.SHA)
		if err != nil {
			return Result{}, fmt.Errorf("skillpr: read %s: %w", f.Path, err)
		}
		if f.Path == "SKILL.md" {
			if b, err = Stamp(b, req.Roles, prov); err != nil {
				return Result{}, err
			}
		}
		files = append(files, skillFile{Path: f.Path, Mode: f.Mode, Content: b})
	}
	slices.SortFunc(files, func(a, b skillFile) int { return strings.Compare(a.Path, b.Path) })
	if err := validateFiles(req.Name, files); err != nil {
		return Result{}, err
	}
	licence, _, err := src.License(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s's licence: %w", req.Source, err)
	}
	changes := make([]forge.FileChange, len(files))
	for i, f := range files {
		changes[i] = forge.FileChange{Path: skillsDir + req.Name + "/" + f.Path, Mode: f.Mode, Content: f.Content}
	}
	title := fmt.Sprintf("skills: import %s from %s", req.Name, sinfo.FullName)
	body := importBody(req, o, sinfo.FullName, ref, commit, dir.SHA, licence, files)
	return publish(ctx, git, tinfo.DefaultBranch, headSHA, branch, title, body, changes)
}

func importBody(req Request, o Origin, source, ref, commit, tree, licence string, files []skillFile) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Imports the Agent Skill `%s` from [%s](https://github.com/%s/tree/%s/%s)", req.Name, source, source, commit, req.Path)
	writeOrigin(&b, o)
	b.WriteString("\n\n| | |\n|---|---|\n")
	fmt.Fprintf(&b, "| Source | `%s`, `%s` |\n| Ref | `%s` |\n| Commit | `%s` |\n| Tree | `%s` |\n", source, req.Path, ref, commit, tree)
	if licence == "" {
		licence = "none found: check the source's terms before merging"
	}
	fmt.Fprintf(&b, "| Licence | %s |\n| Offered to | %s |\n\n", licence, strings.Join(req.Roles, " "))
	b.WriteString("| File | Bytes |\n|---|---|\n")
	for _, f := range files {
		fmt.Fprintf(&b, "| `%s` | %d |\n", f.Path, len(f.Content))
	}
	b.WriteString("\nThe files are the source's bytes, except `SKILL.md`'s frontmatter, which gains `metadata.maku-roles` " +
		"and the provenance keys `gh skill` writes. Nothing is fetched when a run loads the skill.\n\n" +
		"Read every file before merging: once this is on the default branch, runs of those roles are offered the skill " +
		"and follow its text. Maku never merges this pull request.\n")
	writeNotes(&b, req.Context)
	return b.String()
}

func writeOrigin(b *strings.Builder, o Origin) {
	if o.Issue > 0 {
		fmt.Fprintf(b, ", as requested in #%d", o.Issue)
	}
	if o.Requester != "" {
		fmt.Fprintf(b, " by @%s", o.Requester)
	}
	b.WriteString(".")
}

func writeNotes(b *strings.Builder, notes string) {
	if notes == "" {
		return
	}
	b.WriteString("\n**Request notes**\n\n")
	for _, l := range strings.Split(notes, "\n") {
		b.WriteString("> " + l + "\n")
	}
}

// openPR is the open pull request on branch, if any.
func openPR(ctx context.Context, git Target, branch string) (Result, bool, error) {
	n, err := git.PullRequestForBranch(ctx, branch)
	if err != nil {
		return Result{}, false, fmt.Errorf("skillpr: check %s: %w", branch, err)
	}
	if n <= 0 {
		return Result{}, false, nil
	}
	pr, err := git.PullRequest(ctx, n)
	if err != nil {
		return Result{}, false, fmt.Errorf("skillpr: read pull request #%d: %w", n, err)
	}
	if pr.State == "OPEN" || pr.State == "" {
		return Result{Number: n, URL: pr.URL}, true, nil
	}
	return Result{}, false, nil
}

// publish commits changes on headSHA, points branch at the commit (moving a leftover branch of
// the same name, which only the factory writes) and opens the pull request against base.
func publish(ctx context.Context, git Target, base, headSHA, branch, title, body string, changes []forge.FileChange) (Result, error) {
	sha, err := git.CommitChanges(ctx, headSHA, title, changes)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: commit: %w", err)
	}
	if err := git.CreateBranchAt(ctx, branch, sha); errors.Is(err, forge.ErrBranchExists) {
		if err := git.MoveBranch(ctx, branch, sha); err != nil {
			return Result{}, fmt.Errorf("skillpr: move %s: %w", branch, err)
		}
	} else if err != nil {
		return Result{}, fmt.Errorf("skillpr: create %s: %w", branch, err)
	}
	pr, err := git.CreatePR(ctx, base, branch, title, body, false)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: open pull request: %w", err)
	}
	return Result{Number: pr.Number, URL: pr.URL, Created: true}, nil
}
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/skillpr/...`
Expected: PASS. If "a binary script" fails with a code other than `not_text`, plan 1's validator orders its checks differently: keep the test's expectation that it is refused, and set the case's code to what `internal/skills` returns for non-UTF-8 bytes (the spec names it `not_text`; a different code is a plan 1 bug to report, not to paper over).

- [ ] **Step 6: Commit**

```bash
git add internal/factory/skillpr/
git commit -m "feat(skillpr): import a skill from GitHub as a pull request, without a model"
```

---

### Task 6: `Service.Remove`

**Files:**
- Create: `internal/factory/skillpr/remove.go`, `internal/factory/skillpr/remove_test.go`

**Interfaces:**
- Consumes: `openPR`, `publish`, `writeOrigin`, `writeNotes` (Task 5).
- Produces: `func (s *Service) Remove(ctx context.Context, repository string, req Request, o Origin) (Result, error)`

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
)

var removeReq = Request{Kind: KindRemove, Name: "pdf-tools", Context: "Stopped by @a on 2026-12-20: it pins an old CLI.\nOffered to 31 runs, loaded by 0."}

func withSkill(tg *fakeTarget) *fakeTarget {
	tg.dirs[head+":.agents/skills/pdf-tools"] = forge.DirTree{Found: true, SHA: "e", Files: []forge.TreeFile{
		{Path: "SKILL.md", Mode: "100644", Type: "blob", SHA: "b1", Size: 10},
		{Path: "scripts/run.sh", Mode: "100755", Type: "blob", SHA: "b2", Size: 5},
	}}
	return tg
}

func TestRemoveDeletesTheDirectory(t *testing.T) {
	tg := withSkill(newTarget())
	res, err := service(tg, nil).Remove(t.Context(), "Smana/app", removeReq, Origin{Issue: 9, Requester: "Smana"})
	if err != nil || !res.Created {
		t.Fatalf("%+v %v", res, err)
	}
	ch := tg.commits[0]
	if len(ch) != 2 || !ch[0].Delete || !ch[1].Delete || ch[0].Path != ".agents/skills/pdf-tools/SKILL.md" ||
		ch[1].Path != ".agents/skills/pdf-tools/scripts/run.sh" {
		t.Fatalf("%+v", ch)
	}
	pr := tg.created[0]
	if pr.HeadRef != "maku/skill-remove-pdf-tools" || pr.Title != "skills: remove pdf-tools" {
		t.Fatalf("%+v", pr)
	}
	for _, want := range []string{"#9", "@Smana", "> Stopped by @a on 2026-12-20", "> Offered to 31 runs", "never merges"} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, pr.Body)
		}
	}
}

func TestRemoveRefusesAnAbsentSkill(t *testing.T) {
	tg := newTarget()
	_, err := service(tg, nil).Remove(t.Context(), "Smana/app", removeReq, Origin{})
	var r *Refusal
	if !errors.As(err, &r) || r.Code != "skill_not_found" || len(tg.commits) != 0 {
		t.Fatalf("got %v", err)
	}
}

func TestRemoveReusesAnOpenPullRequest(t *testing.T) {
	tg := withSkill(newTarget())
	tg.open["maku/skill-remove-pdf-tools"] = forge.PR{Number: 51, State: "OPEN"}
	if res, err := service(tg, nil).Remove(t.Context(), "Smana/app", removeReq, Origin{}); err != nil || res.Number != 51 || res.Created {
		t.Fatalf("%+v %v", res, err)
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/factory/skillpr -run TestRemove`
Expected: FAIL — `s.Remove undefined`.

- [ ] **Step 3: Implement**

```go
// SPDX-License-Identifier: Apache-2.0

package skillpr

import (
	"context"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
)

// Remove opens the pull request deleting repository's .agents/skills/<name>/ (skills design D17).
// A stop on the skill is the broker's and outlives the merge: it is lifted with Resume only.
func (s *Service) Remove(ctx context.Context, repository string, req Request, o Origin) (Result, error) {
	if req.Kind != KindRemove {
		return Result{}, refuse("bad_request", "not a removal request")
	}
	git, ok := s.target(repository)
	if !ok {
		return Result{}, ErrNoConnection
	}
	branch := "maku/skill-remove-" + req.Name
	if res, found, err := openPR(ctx, git, branch); err != nil || found {
		return res, err
	}
	info, err := git.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s: %w", repository, err)
	}
	headSHA, err := git.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s's head: %w", repository, err)
	}
	dir, err := git.DirAt(ctx, headSHA, skillsDir+req.Name)
	if err != nil {
		return Result{}, fmt.Errorf("skillpr: read %s: %w", skillsDir+req.Name, err)
	}
	if !dir.Found || len(dir.Files) == 0 {
		return Result{}, refuse("skill_not_found", fmt.Sprintf("%s%s is not on the default branch", skillsDir, req.Name))
	}
	changes := make([]forge.FileChange, len(dir.Files))
	for i, f := range dir.Files {
		changes[i] = forge.FileChange{Path: skillsDir + req.Name + "/" + f.Path, Delete: true}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Removes the Agent Skill `%s` (%d files under `%s%s/`)", req.Name, len(dir.Files), skillsDir, req.Name)
	writeOrigin(&b, o)
	b.WriteString("\n\nOnce merged, runs are no longer offered it. A stop on it stays until a maintainer resumes it. " +
		"Maku never merges this pull request.\n")
	writeNotes(&b, req.Context)
	return publish(ctx, git, info.DefaultBranch, headSHA, branch, "skills: remove "+req.Name, b.String(), changes)
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/skillpr/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/skillpr/remove.go internal/factory/skillpr/remove_test.go
git commit -m "feat(skillpr): propose a skill's removal as a pull request"
```

---

### Task 7: The skill-request metric

**Files:**
- Modify: `internal/factory/fmetrics/fmetrics.go`
- Create: `internal/factory/fmetrics/skills_test.go`

**Interfaces:**
- Produces: `func (s *Set) SkillRequest(ctx context.Context, kind, outcome string)`, served as `maku_factory_skill_requests_total{kind,outcome}`.

- [ ] **Step 1: Check what plan 3 left**

Run: `grep -n "skill_requests_total\|func (s \*Set) SkillRequest" internal/factory/fmetrics/fmetrics.go`
If both exist, plan 3 created the instrument: skip Steps 3's creation code, make sure its kind set is `{"generate","import","remove"}` and its outcome set `{"opened","refused","error"}`, and keep Step 2's test.

- [ ] **Step 2: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Skill requests are counted by kind and outcome only: no repository, no skill name (spec
// §Observability).
func TestSkillRequestsAreBounded(t *testing.T) {
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	s.SkillRequest(WithRepository(t.Context(), "Acme/App"), "import", "opened")
	s.SkillRequest(t.Context(), "remove", "refused")
	s.SkillRequest(t.Context(), "pdf-tools", "bogus")
	body := scrape()
	for _, want := range []string{
		`maku_factory_skill_requests_total{kind="import",outcome="opened"} 1`,
		`maku_factory_skill_requests_total{kind="remove",outcome="refused"} 1`,
		`maku_factory_skill_requests_total{kind="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, `skill_requests_total{kind="import",outcome="opened",repository`) {
		t.Fatal("a skill request carries a repository label")
	}
}
```

- [ ] **Step 3: Run it to verify it fails, then implement**

Run: `go test -race -count=1 ./internal/factory/fmetrics -run TestSkillRequestsAreBounded` → FAIL (`s.SkillRequest undefined`).

In `fmetrics.go`: add the field `skillRequests metric.Int64Counter` beside `steeringReads`; register it beside `steeringReads`:

```go
	s.skillRequests, err = meter.Int64Counter("agent_factory_skill_requests_total",
		metric.WithDescription("Skill requests the factory handled, by kind (generate, import, remove) and outcome (opened, refused, error). No repository or skill label (skills design §Observability)."))
	check(err)
```

and the method:

```go
// SkillRequest counts one skill request by its closed kind and outcome. It carries no repository
// and no skill name, so a label never grows with a repository's skills.
func (s *Set) SkillRequest(ctx context.Context, kind, outcome string) {
	if s == nil {
		return
	}
	s.skillRequests.Add(ctx, 1, metric.WithAttributes(
		attribute.String("kind", oneOf(kind, []string{"generate", "import", "remove"})),
		attribute.String("outcome", oneOf(outcome, []string{"opened", "refused", "error"}))))
}
```

Run: `go test -race -count=1 ./internal/factory/fmetrics/...` → PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/factory/fmetrics/
git commit -m "feat(fmetrics): count skill requests by kind and outcome"
```

---

### Task 8: The reconciler acts on an import or removal request

**Files:**
- Create: `internal/factory/reconciler/skillrequest.go`, `internal/factory/reconciler/skillrequest_test.go`
- Modify: `internal/factory/reconciler/reconciler.go` (the `metrics` interface; the `Reconciler` struct; `received`, right after the `t.Spec.Source.Kind == "adopt"` branch)
- Modify: `internal/factory/reconciler/reconciler_test.go` (`fakeMetrics.SkillRequest`)
- Modify: `internal/factory/reasons/reasons.go`; regenerate `website/content/docs/use/merge-policies.md` and `web/src/reasons.ts`

**Interfaces:**
- Consumes: `skillpr.ParseRequest`, `skillpr.Request`, `skillpr.Origin`, `skillpr.Result`, `skillpr.Refusal`; `r.end`, `r.gh(ctx).Comment`, `r.Metrics`.
- Produces:
  - `type SkillRequester interface { Import(ctx, repository string, req skillpr.Request, o skillpr.Origin) (skillpr.Result, error); Remove(…same…) }`
  - `Reconciler.SkillRequests SkillRequester`
  - `metrics.SkillRequest(ctx context.Context, kind, outcome string)`
  - reasons `skill_pr_opened`, `skill_request_refused`, `skill_requests_off`

- [ ] **Step 1: Write the failing test**

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/skillpr"
)

type fakeSkillRequests struct {
	calls []string
	got   skillpr.Request
	o     skillpr.Origin
	res   skillpr.Result
	err   error
}

func (f *fakeSkillRequests) Import(_ context.Context, repo string, req skillpr.Request, o skillpr.Origin) (skillpr.Result, error) {
	f.calls, f.got, f.o = append(f.calls, "import "+repo), req, o
	return f.res, f.err
}

func (f *fakeSkillRequests) Remove(_ context.Context, repo string, req skillpr.Request, o skillpr.Origin) (skillpr.Result, error) {
	f.calls, f.got, f.o = append(f.calls, "remove "+repo), req, o
	return f.res, f.err
}

const importIssue = "# Import pdf-tools\n\nskill: import acme/skills skills/pdf-tools\nroles: implementer\n"

func TestSkillRequests(t *testing.T) {
	opened := skillpr.Result{Number: 40, URL: "https://github.com/Smana/cloud-native-ref/pull/40", Created: true}
	cases := []struct {
		name       string
		text       string
		fake       *fakeSkillRequests // nil: SkillRequests unset
		phase      string
		reason     string
		calls      []string
		comment    string
		metric     string
	}{
		{name: "an import opens its pull request, with no room and no run", text: importIssue,
			fake: &fakeSkillRequests{res: opened}, phase: v1alpha1.PhaseDone, reason: "skill_pr_opened",
			calls: []string{"import Smana/cloud-native-ref"}, comment: "pull/40", metric: "skill_request import opened"},
		{name: "a removal opens its pull request", text: "# Remove\n\nskill: remove pdf-tools\n",
			fake: &fakeSkillRequests{res: opened}, phase: v1alpha1.PhaseDone, reason: "skill_pr_opened",
			calls: []string{"remove Smana/cloud-native-ref"}, comment: "pull/40", metric: "skill_request remove opened"},
		{name: "a refusal is explained on the issue", text: importIssue,
			fake:  &fakeSkillRequests{err: &skillpr.Refusal{Code: "skill_exists", Message: ".agents/skills/pdf-tools exists"}},
			phase: v1alpha1.PhaseRejected, reason: "skill_request_refused", calls: []string{"import Smana/cloud-native-ref"},
			comment: "skill_exists", metric: "skill_request import refused"},
		{name: "a malformed line is refused before any call", text: "# t\n\nskill: import acme/skills\nroles: implementer\n",
			fake: &fakeSkillRequests{}, phase: v1alpha1.PhaseRejected, reason: "skill_request_refused",
			comment: "bad_request", metric: "skill_request import refused"},
		{name: "no connection wired", text: importIssue, phase: v1alpha1.PhaseRejected, reason: "skill_requests_off",
			metric: "skill_request import refused"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newRig(t, issueTask("3buqdlot", 7, c.text))
			if c.fake != nil {
				g.r.SkillRequests = c.fake
			}
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != c.phase || tk.Status.Reason != c.reason || tk.Status.RoomRef != "" || len(g.runs.specs) != 0 {
				t.Fatalf("%s %s room %q runs %d", tk.Status.Phase, tk.Status.Reason, tk.Status.RoomRef, len(g.runs.specs))
			}
			if c.fake != nil && strings.Join(c.fake.calls, "|") != strings.Join(c.calls, "|") {
				t.Fatalf("calls %q, want %q", c.fake.calls, c.calls)
			}
			if c.fake != nil && len(c.calls) > 0 && (c.fake.o.Issue != 7 || c.fake.o.Requester != "Smana") {
				t.Fatalf("origin %+v", c.fake.o)
			}
			if c.comment != "" && !strings.Contains(strings.Join(g.f.Comments(7), "\n"), c.comment) {
				t.Fatalf("no comment with %q: %q", c.comment, g.f.Comments(7))
			}
			if !strings.Contains(strings.Join(g.metrics.recorded, "|"), c.metric) {
				t.Fatalf("metrics %q lack %q", g.metrics.recorded, c.metric)
			}
		})
	}
}

// A transient failure leaves the task Received: the next reconcile asks again, and the service
// reuses the pull request it may already have opened.
func TestSkillRequestRetriesATransientError(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, importIssue))
	g.r.SkillRequests = &fakeSkillRequests{err: context.DeadlineExceeded}
	if _, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot")); err == nil {
		t.Fatal("a transient error was swallowed")
	}
}

// Text that is no import or removal is left to triage: `skill: generate` is plan 3's.
func TestOtherSkillTextIsNotIntercepted(t *testing.T) {
	f := &fakeSkillRequests{}
	g := newRig(t, issueTask("3buqdlot", 7, "# t\n\nskill: generate A skill for chart bumps\n"))
	g.r.SkillRequests = f
	tk := g.reconcile(t, "3buqdlot", 1)
	if len(f.calls) != 0 || strings.HasPrefix(tk.Status.Reason, "skill_") {
		t.Fatalf("intercepted: %q %s", f.calls, tk.Status.Reason)
	}
}
```

Add the request helper next to it if the package has none (check with `grep -n "func reqFor" internal/factory/reconciler/*_test.go` first; reuse the existing one when present):

```go
func reqFor(name string) ctrl.Request {
	return ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "agent-system", Name: name}}
}
```

(imports `ctrl "sigs.k8s.io/controller-runtime"` and `"k8s.io/apimachinery/pkg/types"`).

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/factory/reconciler -run 'TestSkillRequest|TestOtherSkillTextIsNotIntercepted'`
Expected: FAIL — `g.r.SkillRequests undefined`.

- [ ] **Step 3: Implement**

In `reconciler.go`, add to the `metrics` interface (after `SteeringRead`), unless plan 3 already did:

```go
	// SkillRequest counts a skill request by kind (generate, import, remove) and outcome (opened,
	// refused, error).
	SkillRequest(ctx context.Context, kind, outcome string)
```

Add to `Reconciler` (beside `Lessons`):

```go
	// SkillRequests opens the model-free skill pull requests: imports and removals (skills design
	// D16, D17). Nil refuses them with skill_requests_off.
	SkillRequests SkillRequester
```

In `received`, right after the adopt branch:

```go
	if t.Spec.Source.Kind == "adopt" {
		return r.receivedAdopted(ctx, cfg, t)
	}
	if handled, err := r.receivedSkillRequest(ctx, cfg, t); handled || err != nil {
		return err
	}
```

In `reconciler_test.go`, beside `fakeMetrics.SteeringRead` (unless plan 3 added it):

```go
func (m *fakeMetrics) SkillRequest(_ context.Context, kind, outcome string) {
	m.add(fmt.Sprintf("skill_request %s %s", kind, outcome))
}
```

Create `internal/factory/reconciler/skillrequest.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/skillpr"
)

// SkillRequester performs the model-free skill requests: it opens a pull request and never
// merges one.
type SkillRequester interface {
	Import(ctx context.Context, repository string, req skillpr.Request, o skillpr.Origin) (skillpr.Result, error)
	Remove(ctx context.Context, repository string, req skillpr.Request, o skillpr.Origin) (skillpr.Result, error)
}

// receivedSkillRequest (skills design D16, D17): an issue whose body starts with `skill: import`
// or `skill: remove` is never triaged and gets no room and no run, as an adopted pull request
// does not. The factory opens the pull request, says so on the issue and ends the task Done; the
// merge is a human's, and the merge gate holds the path for one (D22). handled is false for any
// other text, which goes on to triage.
func (r *Reconciler) receivedSkillRequest(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	if t.Spec.Source.Kind != "issue" || t.Spec.Issue <= 0 {
		return false, nil
	}
	req, ok, perr := skillpr.ParseRequest(t.Spec.Text)
	if !ok {
		return false, nil
	}
	kind := string(req.Kind)
	if perr != nil {
		r.Metrics.SkillRequest(ctx, kind, "refused")
		return true, r.refuseSkillRequest(ctx, cfg, t, perr)
	}
	if r.SkillRequests == nil {
		r.Metrics.SkillRequest(ctx, kind, "refused")
		return true, r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_requests_off")
	}
	o := skillpr.Origin{Issue: t.Spec.Issue, Requester: strings.TrimPrefix(t.Spec.Source.RequestedBy, "github:")}
	var res skillpr.Result
	var err error
	if req.Kind == skillpr.KindImport {
		res, err = r.SkillRequests.Import(ctx, t.Spec.Repository, req, o)
	} else {
		res, err = r.SkillRequests.Remove(ctx, t.Spec.Repository, req, o)
	}
	var refusal *skillpr.Refusal
	switch {
	case errors.As(err, &refusal):
		r.Metrics.SkillRequest(ctx, kind, "refused")
		return true, r.refuseSkillRequest(ctx, cfg, t, refusal)
	case err != nil:
		r.Metrics.SkillRequest(ctx, kind, "error")
		return true, fmt.Errorf("skill %s request: %w", kind, err)
	}
	r.Metrics.SkillRequest(ctx, kind, "opened")
	verb := "import"
	if req.Kind == skillpr.KindRemove {
		verb = "removal"
	}
	body := fmt.Sprintf("Opened the skill %s pull request: %s\n\nA maintainer reviews it and merges it; Maku never merges it.", verb, res.URL)
	if err := r.gh(ctx).Comment(ctx, t.Spec.Issue, body); err != nil {
		return true, fmt.Errorf("comment the skill pull request: %w", err)
	}
	return true, r.end(ctx, cfg, t, v1alpha1.PhaseDone, "skill_pr_opened")
}

// refuseSkillRequest says on the issue which rule the request broke, then rejects the task.
func (r *Reconciler) refuseSkillRequest(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, err error) error {
	var refusal *skillpr.Refusal
	msg := "the request could not be read"
	code := "bad_request"
	if errors.As(err, &refusal) {
		code, msg = refusal.Code, refusal.Message
	}
	body := fmt.Sprintf("Maku did not open the skill pull request: %s (`%s`).\n\nFix the first lines of the issue, then apply `factory/ready` again.", msg, code)
	if cerr := r.gh(ctx).Comment(ctx, t.Spec.Issue, body); cerr != nil {
		return fmt.Errorf("comment the skill refusal: %w", cerr)
	}
	return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_request_refused")
}
```

In `internal/factory/reasons/reasons.go`, add to `table` (alphabetical among the `skill_` rows):

```go
	"skill_pr_opened":       {Short: "opened the skill pull request", Long: "the factory opened the skill pull request the issue asked for; a maintainer reviews it and merges it", Next: "review the pull request linked on the issue, then merge or close it"},
	"skill_request_refused": {Short: "the skill request was refused", Long: "the factory could not act on the skill request: its comment on the issue names the rule the request broke", Next: "fix the first lines of the issue as the comment says, then apply factory/ready again"},
	"skill_requests_off":    {Short: "skill requests are not wired here", Long: "this factory has no connection that can open a skill pull request for the repository", Next: "an operator checks the factory's GitHub App connection for this repository"},
```

Regenerate the generated tables:

```bash
go run ./hack/gen-reasons.go
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/factory/reconciler/... ./internal/factory/reasons/...`
Expected: PASS (the whole reconciler package: `fakeMetrics` satisfies the widened interface).

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler/ internal/factory/reasons/reasons.go website/content/docs/use/merge-policies.md web/src/reasons.ts
git commit -m "feat(reconciler): act on skill import and removal issues without a run"
```

---

### Task 9: Wire the service into the factory

**Files:**
- Modify: `internal/app/factory_repos.go` (two methods after `writeGit`), `internal/app/factory.go` (after `rec := &reconciler.Reconciler{…}`)
- Test: `internal/app/factory_repos_test.go` (create if absent; else append)

**Interfaces:**
- Consumes: `repoConns.get`, `repoConns.writeGit`, `forge.(*GitHub).On`, `skillpr.Service`.
- Produces: `func (c *repoConns) skillTarget(name string) (skillpr.Target, bool)`, `func (c *repoConns) skillSource(repository, source string) (skillpr.Source, error)`.

- [ ] **Step 1: Write the failing test**

```go
// An unlisted repository has no skill connection: nothing acts on it.
func TestSkillConnectionsFollowTheServedSet(t *testing.T) {
	c := &repoConns{by: map[string]repoConn{}}
	if _, ok := c.skillTarget("Acme/App"); ok {
		t.Fatal("a skill target for an unlisted repository")
	}
	if _, err := c.skillSource("Acme/App", "acme/skills"); err == nil {
		t.Fatal("a skill source through an unlisted repository")
	}
	var _ skillpr.Target = (*forge.GitHub)(nil) // the write connection opens skill pull requests
	var _ skillpr.Source = (*forge.GitHub)(nil) // and the factory App's reads a source
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test -race -count=1 ./internal/app -run TestSkillConnectionsFollowTheServedSet`
Expected: FAIL — `c.skillTarget undefined`.

- [ ] **Step 3: Implement**

In `factory_repos.go`:

```go
// skillTarget is the connection skill import and removal pull requests are opened through:
// writeGit's, which also reads trees and commits (skills design D16, D17).
func (c *repoConns) skillTarget(name string) (skillpr.Target, bool) {
	g, ok := c.writeGit(name)
	if !ok {
		return nil, false
	}
	t, ok := g.(skillpr.Target)
	return t, ok
}

// skillSource reads an import's source with repository's factory App token, which reads the
// installation's repositories and public ones; nothing else is fetched for an import.
func (c *repoConns) skillSource(repository, source string) (skillpr.Source, error) {
	rc, ok := c.get(repository)
	if !ok || rc.gh == nil {
		return nil, fmt.Errorf("no GitHub connection for %s", repository)
	}
	g, err := rc.gh.On(source)
	if err != nil {
		return nil, err
	}
	return g, nil
}
```

In `factory.go`, after the `rec := &reconciler.Reconciler{…}` literal:

```go
	rec.SkillRequests = &skillpr.Service{Target: conns.skillTarget, Source: conns.skillSource}
```

Add the `skillpr` imports to both files.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test -race -count=1 ./internal/app/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/app/factory_repos.go internal/app/factory_repos_test.go internal/app/factory.go
git commit -m "feat(app): wire skill import and removal into the factory"
```

---

### Task 10: "Import from GitHub" and "Propose removal" on the Skills tab

**Files:**
- Create: `web/src/skill-requests.ts`, `web/test/skill-requests.test.ts`
- Modify: plan 2's Skills tab module (find it: `grep -ln "Skills" web/src/*.ts`; expected `web/src/skills.ts`)
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `button`, `el`, `labelled` from `web/src/controls.ts`; plan 2's row type for one skill and the tab's `viewer` (who may write).
- Produces:
  - `skillIssueURL(repository: string, title: string, body: string): string`
  - `importIssueBody(source: string, path: string, ref: string, roles: string[]): string`
  - `removeIssueBody(name: string, info: RemoveInfo): string`
  - `importForm(repository: string, open: (url: string) => void): HTMLFormElement`
  - `removeButton(repository: string, name: string, info: RemoveInfo, open: (url: string) => void): HTMLButtonElement`
  - `interface RemoveInfo { stoppedBy?: string; stoppedAt?: string; stopReason?: string; offered?: number; loaded?: number; lastLoad?: string }`

- [ ] **Step 1: Check for plan 3's helper**

Run: `grep -n "issues/new" web/src/*.ts`
If plan 3 added a pre-filled-issue URL builder for "Request a skill", import it in `skill-requests.ts` instead of defining `skillIssueURL`, and drop that one case from the test below.

- [ ] **Step 2: Write the failing test**

```ts
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from "vitest";
import { importForm, importIssueBody, removeButton, removeIssueBody, skillIssueURL } from "../src/skill-requests";

function params(url: string): URLSearchParams {
  return new URL(url).searchParams;
}

describe("skill requests", () => {
  it("builds GitHub's new-issue page with the trigger label", () => {
    const url = skillIssueURL("Smana/maku", "Import skill pdf-tools", "skill: remove x");
    expect(url.startsWith("https://github.com/Smana/maku/issues/new?")).toBe(true);
    expect(params(url).get("title")).toBe("Import skill pdf-tools");
    expect(params(url).get("body")).toBe("skill: remove x");
    expect(params(url).get("labels")).toBe("factory/ready");
  });

  it("puts the request on the first lines", () => {
    expect(importIssueBody("acme/skills", "skills/pdf-tools", "", ["implementer", "tester"]).split("\n").slice(0, 2)).toEqual([
      "skill: import acme/skills skills/pdf-tools",
      "roles: implementer tester",
    ]);
    expect(importIssueBody("acme/skills", "skills/pdf-tools", "v1.2", ["reviewer"]).split("\n")[0]).toBe(
      "skill: import acme/skills skills/pdf-tools v1.2",
    );
    const body = removeIssueBody("pdf-tools", { stoppedBy: "a", stoppedAt: "2026-12-20", stopReason: "pins an old CLI", offered: 31, loaded: 0 });
    expect(body.split("\n")[0]).toBe("skill: remove pdf-tools");
    expect(body).toContain("Stopped by @a on 2026-12-20: pins an old CLI");
    expect(body).toContain("Offered to 31 runs, loaded by 0.");
  });

  it("opens the import issue only once source, path and a role are given", () => {
    const open = vi.fn();
    const form = importForm("Smana/maku", open);
    document.body.append(form);
    const field = (n: string) => form.querySelector<HTMLInputElement>(`[name="${n}"]`)!;
    form.requestSubmit();
    expect(open).not.toHaveBeenCalled();
    expect(form.textContent).toContain("owner/name");

    field("source").value = "acme/skills";
    field("path").value = "skills/pdf-tools";
    form.querySelectorAll<HTMLInputElement>('[name="role"]').forEach((b) => (b.checked = false));
    form.requestSubmit();
    expect(open).not.toHaveBeenCalled();
    expect(form.textContent).toContain("at least one role");

    form.querySelector<HTMLInputElement>('[name="role"][value="tester"]')!.checked = true;
    form.requestSubmit();
    expect(open).toHaveBeenCalledOnce();
    const url = open.mock.calls[0][0] as string;
    expect(params(url).get("title")).toBe("Import skill pdf-tools from acme/skills");
    expect(params(url).get("body")!.startsWith("skill: import acme/skills skills/pdf-tools\nroles: tester")).toBe(true);
  });

  it("proposes a removal with the stop and the counts", () => {
    const open = vi.fn();
    const b = removeButton("Smana/maku", "pdf-tools", { stopReason: "pins an old CLI", stoppedBy: "a", stoppedAt: "2026-12-20" }, open);
    expect(b.dataset.act).toBe("propose-skill-removal");
    b.click();
    expect(params(open.mock.calls[0][0] as string).get("title")).toBe("Remove skill pdf-tools");
  });
});
```

- [ ] **Step 3: Run it to verify it fails**

Run: `cd web && npx vitest run test/skill-requests.test.ts`
Expected: FAIL — cannot resolve `../src/skill-requests`.

- [ ] **Step 4: Implement**

`web/src/skill-requests.ts`:

```ts
// SPDX-License-Identifier: Apache-2.0

// Skill requests from the Skills tab (skills design D15–D17): each opens GitHub's new-issue page
// pre-filled, so the viewer files the issue on GitHub as themselves and the factory acts on it as
// on any labelled issue. Nothing here writes through Maku.

import { button, el } from "./controls";

const triggerLabel = "factory/ready";
const roles = ["implementer", "tester", "reviewer"] as const;
const sourceRE = /^[A-Za-z0-9-]+\/[A-Za-z0-9._-]+$/;
const pathRE = /^[A-Za-z0-9._-]+(\/[A-Za-z0-9._-]+)*$/;

export interface RemoveInfo {
  stoppedBy?: string;
  stoppedAt?: string;
  stopReason?: string;
  offered?: number;
  loaded?: number;
  lastLoad?: string;
}

export function skillIssueURL(repository: string, title: string, body: string): string {
  const [owner, name] = repository.split("/");
  const q = new URLSearchParams({ title, body, labels: triggerLabel });
  return `https://github.com/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/issues/new?${q.toString()}`;
}

export function importIssueBody(source: string, path: string, ref: string, chosen: string[]): string {
  const line = ["skill: import", source, path, ref].filter((s) => s !== "").join(" ");
  return `${line}\nroles: ${chosen.join(" ")}\n\nRequested from the Skills tab. Maku copies the skill without a model and opens a pull request for a maintainer to review and merge.\n`;
}

export function removeIssueBody(name: string, info: RemoveInfo): string {
  const lines = [`skill: remove ${name}`, ""];
  if (info.stopReason) {
    const who = info.stoppedBy ? ` by @${info.stoppedBy}` : "";
    const when = info.stoppedAt ? ` on ${info.stoppedAt}` : "";
    lines.push(`Stopped${who}${when}: ${info.stopReason}`);
  }
  if (info.offered !== undefined) {
    const last = info.lastLoad ? `, last load ${info.lastLoad}` : "";
    lines.push(`Offered to ${info.offered} runs, loaded by ${info.loaded ?? 0}${last}.`);
  }
  return lines.join("\n") + "\n";
}

export function importForm(repository: string, open: (url: string) => void): HTMLFormElement {
  const form = el("form");
  form.dataset.act = "import-skill";
  const source = el("input", { name: "source", placeholder: "owner/name", required: false });
  const path = el("input", { name: "path", placeholder: "skills/pdf-tools" });
  const ref = el("input", { name: "ref", placeholder: "branch, tag or commit (default branch if empty)" });
  const boxes = roles.map((r) => {
    const box = el("input", { type: "checkbox", name: "role", value: r, checked: r === "implementer" });
    const label = el("label");
    label.append(box, ` ${r}`);
    return { box, label };
  });
  const notice = el("p", { className: "notice" });
  const submit = el("button", { type: "submit", textContent: "Open the import issue on GitHub" });
  form.append(source, path, ref, ...boxes.map((b) => b.label), submit, notice);
  form.onsubmit = (ev) => {
    ev.preventDefault();
    const s = source.value.trim();
    const p = path.value.trim().replace(/^\/+|\/+$/g, "");
    const chosen = boxes.filter((b) => b.box.checked).map((b) => b.box.value);
    if (!sourceRE.test(s) || !pathRE.test(p) || p.split("/").some((seg) => seg === "." || seg === "..")) {
      notice.textContent = "Give the source as owner/name and the skill's directory inside it.";
      return;
    }
    if (chosen.length === 0) {
      notice.textContent = "Choose at least one role the skill is offered to.";
      return;
    }
    notice.textContent = "";
    const name = p.split("/").pop() ?? p;
    open(skillIssueURL(repository, `Import skill ${name} from ${s}`, importIssueBody(s, p, ref.value.trim(), chosen)));
  };
  return form;
}

export function removeButton(repository: string, name: string, info: RemoveInfo, open: (url: string) => void): HTMLButtonElement {
  return button("Propose removal", "propose-skill-removal", () => {
    open(skillIssueURL(repository, `Remove skill ${name}`, removeIssueBody(name, info)));
  });
}
```

In plan 2's Skills tab module, for viewers who may write (the same flag that shows "Stop"):
- above the list, add an "Import from GitHub" toggle that mounts `importForm(repo, openTab)`;
- in each skill row's actions, after "Stop"/"Resume", append `removeButton(repo, row.name, info, openTab)`, mapping `info` from the row's stop fields and counts (`offered`, `loaded`, `lastLoad`) as plan 2 named them;

with `const openTab = (url: string) => window.open(url, "_blank", "noopener,noreferrer");`. Add one case to plan 2's Skills tab test that a writer sees `[data-act="import-skill"]`'s toggle and `[data-act="propose-skill-removal"]`, and a reader sees neither.

- [ ] **Step 5: Run the tests and rebuild the bundle**

Run: `cd web && npx tsc --noEmit && npx vitest run && cd .. && task ui:check`
Expected: PASS; `task ui:check` fails until the rebuilt `internal/humanapi/ui/dist/` is committed — rebuild it with the `web/` build task `ui:check` names, then re-run it to PASS.

- [ ] **Step 6: Commit**

```bash
git add web/src/skill-requests.ts web/test/skill-requests.test.ts web/src/ web/test/ internal/humanapi/ui/dist/
git commit -m "feat(web): import a skill from GitHub and propose a removal from the Skills tab"
```

---

### Task 11: Reader docs

**Files:**
- Modify: `website/content/docs/use/skills.md` (plan 1's page; plans 2–3 extended it)

- [ ] **Step 1: Add the two sections** (after the section on requesting a skill that plan 3 added)

```markdown
## Import a skill

Maku can copy a skill from a GitHub repository into yours. On the Skills tab, choose
**Import from GitHub**, give the source as `owner/name`, the skill's directory inside it, an
optional branch, tag or commit, and the roles it is for. GitHub opens a new issue in your
repository, pre-filled and labelled `factory/ready`; submit it. You can also write the issue by
hand: its body must start with these two lines.

    skill: import acme/skills skills/pdf-tools v1.2
    roles: implementer tester

The factory reads the source with its GitHub App, so it can import from public repositories and
from those the App is installed on. A private source is refused for a public repository. No model
reads the skill: the factory resolves the ref to one commit, checks the files against the
[limits](#limits), and opens a pull request from `maku/skill-import-<name>`. The files are the
source's bytes, except `SKILL.md`'s frontmatter, which gains `metadata.maku-roles` and the
provenance keys `gh skill` writes (`github-repo`, `github-repo-id`, `github-path`, `github-ref`,
`github-tree-sha`, `github-pinned`). The pull request lists the source, the commit, the licence
GitHub reports and every file with its size.

Read every file before you merge: once the skill is on the default branch, runs of those roles are
offered it. Maku never merges the pull request, and nothing is fetched from the source when a run
loads the skill. To update an imported skill, propose its removal, merge that, and import again.

If the factory cannot act on the request, it says why in a comment on the issue and ends the task.

| Code | Meaning |
|---|---|
| `bad_request` | The first line is not `skill: import <owner>/<repo> <path> [<ref>]` |
| `bad_roles` | The `roles:` line is missing or names a role other than implementer, tester or reviewer |
| `source_unreadable` | The source, the ref or the directory cannot be read by the factory's GitHub App |
| `source_private` | The source is not public and your repository is |
| `skill_exists` | `.agents/skills/<name>/` already exists |

A skill that breaks a [limit](#limits) is refused with that limit's code.

## Remove a skill

On the Skills tab, choose **Propose removal** on a skill. The pre-filled issue starts with
`skill: remove <name>` and carries the skill's stop and its counts, which the pull request quotes.
The factory opens a pull request from `maku/skill-remove-<name>` deleting the skill's directory;
`skill_not_found` means it is not on the default branch. A stop on the skill stays after the merge
until someone resumes it.
```

If plan 1's page names its limits section differently, point both `[limits](#…)` links at that heading's slug (`task docs` checks anchors).

- [ ] **Step 2: Check the docs**

Run: `task docs`
Expected: exit 0 (no dead link or anchor, no refused vocabulary).

- [ ] **Step 3: Commit**

```bash
git add website/content/docs/use/skills.md
git commit -m "docs(skills): import a skill from GitHub and propose a removal"
```

---

### Task 12: Quality gate, local trial and the owner's go

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md` (section *Trial results*)

- [ ] **Step 1: Run the gate**

Run: `task check`
Expected: exit 0. Fix anything it reports in the task that introduced it, and commit there.

- [ ] **Step 2: Open the draft pull request and wait for the pre-release images**

```bash
git push -u origin HEAD
gh pr create --draft --title "feat(skills): import and remove skills by pull request (plan 4)" --body-file <(printf 'Plan 4 of docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md: import and removal by the factory, no model.\n\nNot for release until the owner'"'"'s go is recorded in the spec.\n')
gh pr checks --watch
```

When `check` and `harness-test` are green, CI publishes `vX.Y.Z-prN.<sha8>`; read the exact tag from the workflow's summary (`gh run view --log | grep -m1 -- '-pr'`).

- [ ] **Step 3: Bring up the local flow on those images**

```bash
MAKU_VERSION=vX.Y.Z-prN.<sha8> task demo
```

with the GitHub App and model settings `task demo` documents, against the owner's real repository (D20).

- [ ] **Step 4: Run the trial (spec §Delivery, plan 4 row), the owner at the keyboard**

| Step | Expect |
|---|---|
| Pick a public, text-only skill (`gh api repos/<owner>/<repo>/contents/<dir>` lists its files; under 64 files and 1 MiB) | — |
| Skills tab → Import from GitHub, roles `implementer` → submit the issue on GitHub | The issue gets a comment linking `maku/skill-import-<name>`; the task ends Done (`skill_pr_opened`) with no room and no run |
| Read the pull request | Source, commit, licence, files with sizes; `SKILL.md` differs from upstream only in `metadata`; the merge gate holds it for a human (`skill_path`) |
| Merge it; hand a task the skill fits | `skills_pinned` lists it; `skill_loaded` appears |
| Import the same skill again | Refused `skill_exists`, explained on the issue |
| Skills tab → Propose removal → submit | A pull request deleting the directory, quoting the counts; merge it; the next run's pin no longer lists it |

- [ ] **Step 5: Record what was seen and the owner's decision**

In the spec, replace "None yet." under *Trial results* (or append, if earlier plans recorded theirs) with:

```markdown
### Plan 4: import and removal (YYYY-MM-DD)

| Step | Seen |
|---|---|
| Import issue to pull request | … |
| Pull request content and hold | … |
| Load after merge | … |
| Second import refused | … |
| Removal | … |

**Owner's decision:** go | no-go, YYYY-MM-DD — <one sentence in the owner's words>.
```

Fill every "Seen" cell with what happened, including anything that surprised the owner. Write the decision only as the owner states it.

- [ ] **Step 6: Commit and push**

```bash
git add docs/superpowers/specs/2026-12-04-skills-for-task-runs-design.md
git commit -m "docs(specs): record the plan 4 skills trial"
git push
```

The pull request stays a draft until the go is recorded; marking it ready and merging are the owner's.
