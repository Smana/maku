# Direct MCP slice 5: the maku-handoff skill over MCP — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The broker's `/mcp` serves the `maku-handoff` skill embedded in its own binary through the `io.modelcontextprotocol/skills` extension (`skills/list`, `skills/get`, `resources/read`, with a sha256 and a size per file), declares it on both protocol generations, and answers `instructions` on `server/discover`.

**Architecture:** `internal/maku/skill` stays the single source: it gains two read-only accessors (`Files`, `FrontMatter`) over the same embedded files and the same version stamp `Install` writes. `internal/humanapi` imports that leaf package directly and builds the manifest per request in a new `mcpskills.go` (no cache, no state: ten kibibytes hashed in microseconds). The methods sit in `/mcp`'s existing method switch, after the same authentication, client check and rate limit as every tool.

**Tech Stack:** Go 1.27 (stdlib `testing`, `embed`, `crypto/sha256`), `sigs.k8s.io/yaml` (already a dependency of `internal/maku/skill`), the hand-written wire in `internal/mcpwire`, Hugo docs checked by `hack/docs.sh` and `hack/vocabulary.sh`.

**Spec:** `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`, section "Guidance (D9)", decisions D9 and D10, slice 5 of "Slices".

## Global Constraints

- Decisions D1–D14 of the spec are fixed. Do not reopen them.
- stdlib `testing` only: no testify, gomock or mockery; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`. Run `gofmt -w` on every Go file you touch: the test tables below are not guaranteed to be aligned as gofmt wants.
- No package-level state beyond `version.Version`, no `init()` doing work, no `slog.Default()`: log through `s.log()`.
- Errors wrap with `%w`; nothing a caller sent is echoed in an error message or a log line (ids and reason codes only).
- The wire stays hand-written (D10): no MCP SDK.
- Lint through `task lint`, never a bare `golangci-lint run`.
- Docs pass `task docs`: no decision ids, no status tags, no "harness profile", "capability profile", "egress profile" or "trio".
- Never run a command with `HOME=...` or `env -i`.
- Work in a git worktree branched from a freshly fetched `origin/main`; rebase before every push.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.
- `task check` must exit 0 at the end (Docker running for the store tests).

---

## Depends on (verify before Task 1)

Slices 1–4 are assumed merged. This plan was written before they were, from the code of 2026-12-03 and from the plans of slices 1–3 beside this file (`2026-12-03-direct-mcp-slice{1,2,3}-*-plan.md`), whose names it uses. A plan is not the code: run each check, and where a name differs use the one in the code. If a behaviour is missing, stop and report: it is not this slice's to build.

| # | Relied on | From | Check |
|---|---|---|---|
| P1 | `/mcp` recognises a 2026-07-28 request (`mcpwire.Classify`) and serves `server/discover` in `func (s *Server) mcpDiscover(w http.ResponseWriter, req mcpwire.Request, p authn.Principal)`, which builds a `caps` map and already writes `instructions` | slice 2 | `grep -n 'func (s \*Server) mcpDiscover' -A12 internal/humanapi/mcp.go` |
| P2 | A modern request with `Mcp-Method` or `Mcp-Name` disagreeing with the body is `400`, `-32020`, and `Mcp-Name` mirrors `params.uri` for `resources/read` (`mirroredName` in `internal/mcpwire`) | slice 2 | `grep -rn 'mirroredName' -A12 internal/mcpwire/*.go \| grep -n 'resources/read'`; if it prints nothing, Task 4 Step 5 applies |
| P3 | Through a modern writer `mcpwire.Write` adds `resultType` when a result has none, and never overwrites one; `mcpwire.ListTTLMs` (60000) is the lists' `ttlMs`; test helpers `modernMeta(version string) map[string]any` and `modern(t, e, method, params, kv...)` exist in `internal/humanapi` | slice 2 | `grep -n 'ListTTLMs\|func complete\|func IsModern' internal/mcpwire/*.go; grep -n 'func modernMeta\|func modern(' internal/humanapi/*_test.go` |
| P4 | The conformance suite runs as `task mcp:conformance`, with its expected-failures baselines in `internal/humanapi/testdata/mcp-conformance/` | slice 2 | `grep -n 'mcp:conformance' taskfile.yaml; ls internal/humanapi/testdata/mcp-conformance` |
| P5 | `/mcp` admits a bearer whose `client_id` is `maku`'s or the `maku-mcp` client (`s.mcpAdmits(p)`), behind `human.mcp.direct.enabled`; the test option `mcpDirectOn` and the header helper `viaMCP(user string, kv ...string)` build a direct-client request | slice 3 | `grep -n 'func viaMCP\|func mcpDirectOn\|func (s \*Server) mcpAdmits' internal/humanapi/*.go` |
| P6 | Metrics and spans (`Server.MCPObserver`) wrap the whole method switch, so a new method is traced, and counted under whatever `tool` label slice 1 gives a non-tool method, with no code here | slice 1 | `grep -n 'MCPObserver' internal/humanapi/mcp.go`, then read which `tool` value a `prompts/list` request is counted under |

What this plan relies on in the code as it stood on 2026-12-03 (`internal/humanapi/mcp.go`), which slices 1–4 are not expected to rename: `func (s *Server) mcp(w http.ResponseWriter, r *http.Request)` with its `switch req.Method`, `func (s *Server) mcpInitialize(w http.ResponseWriter, req mcpwire.Request, p authn.Principal)`, `mcpInstructionsFor(p authn.Principal) string`, `mcpwire.Write`, `mcpwire.Error`, `mcpwire.InvalidParams`, `mcpwire.InternalError`, and the test helpers `setup(t, mcpOn, ...)`, `rpc`, `rpcCode`, `viaRoomctl`, `header`, `withSponsored(sponsoredP)`, `bearer("slack-app")`.

## Verified before planning

| Question | Answer | Source |
|---|---|---|
| The extension's identifier and stage | `io.modelcontextprotocol/skills`, Beta, SEP-2640 Final, written against base revision 2026-07-28 | [overview](https://modelcontextprotocol.io/extensions/skills/overview), [ext-skills](https://github.com/modelcontextprotocol/ext-skills) (`specification/beta/skills.mdx`, `schema/beta/schema.ts`) |
| How a server declares it | On `server/discover`, `capabilities.resources` **and** `capabilities.extensions["io.modelcontextprotocol/skills"]`; the settings object's only field is the optional `directoryRead` (default `false`) | overview, "Capabilities" |
| How a client declares an extension | 2026-07-28: `_meta["io.modelcontextprotocol/clientCapabilities"].extensions["<id>"]` on each request. 2025-11-25 and earlier: `params.capabilities.extensions` on `initialize`, answered in `result.capabilities.extensions` (not in those revisions' schemas, "encouraged") | [extensions overview](https://modelcontextprotocol.io/extensions/overview), "Negotiation" |
| Does the skills extension require a client declaration | No. Its own request examples send `"io.modelcontextprotocol/clientCapabilities": {}`; the rule is "Clients issue `skills/list` and `skills/get` only after observing the server's declaration" | `skills.mdx` |
| Digest, size | `digest` is `sha256:` plus 64 lowercase hex characters over the file's raw bytes; `size` is the byte length of the same bytes | `schema.ts`, `SkillResource` |
| Errors | Unknown skill or file: `-32602`. Internal failure: `-32603`. No `data` is defined | overview, "Error Handling" |
| Caching fields | `resultType: "complete"`, `ttlMs` and `cacheScope` are required on list and get results | overview |
| Limits | A server should not exceed 512 files or 16 MiB per skill | overview |
| Listing in `resources/list` | Not required: skill files "may be read directly whether or not the server enumerates them" | `skills.mdx` |
| Import direction | `internal/maku/skill` imports the standard library and `sigs.k8s.io/yaml` only (`go list -deps ./internal/maku/skill`); `internal/humanapi` does not import `internal/maku`, and `internal/maku` does not import `internal/humanapi`, so the edge `humanapi → maku/skill` makes no cycle. No `depguard` rule exists (`.golangci.yaml`), `hack/slackdeps.sh` constrains `maku-slack` only, and `internal/humanapi/mcpprompts_test.go` already imports the package | the code |
| What is embedded | `internal/maku/skill/maku-handoff/SKILL.md` and `internal/maku/skill/maku-handoff/references/issue-template.md` (`//go:embed all:maku-handoff`); `commands/maku.md` is a separate embed and is not part of the skill | `internal/maku/skill/skill.go` |

### The wire shapes, quoted

Server declaration (2026-07-28, in the `server/discover` result):

```json
{
  "capabilities": {
    "resources": {},
    "extensions": {
      "io.modelcontextprotocol/skills": {
        "directoryRead": true
      }
    }
  }
}
```

Client declaration (2026-07-28, per request) and its `initialize` form:

```json
{"_meta": {"io.modelcontextprotocol/protocolVersion": "2026-07-28",
  "io.modelcontextprotocol/clientCapabilities": {"extensions": {"io.modelcontextprotocol/skills": {}}}}}
```

```json
{"method": "initialize", "params": {"protocolVersion": "2025-11-25",
  "capabilities": {"extensions": {"io.modelcontextprotocol/skills": {}}}}}
```

`skills/list` request and result:

```json
{"jsonrpc": "2.0", "id": 1, "method": "skills/list", "params": {}}
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "resultType": "complete",
    "skills": [
      {
        "uri": "skill://code-review/SKILL.md",
        "frontmatter": {
          "name": "code-review",
          "description": "Review code using the team's checklist."
        },
        "resources": [
          {
            "uri": "skill://code-review/SKILL.md",
            "digest": "sha256:d2489d6c182e8df9c178563ff9f2eac7998a0c1bb1278c52a7fd5306e4259160",
            "size": 149
          },
          {
            "uri": "skill://code-review/references/checklist.md",
            "digest": "sha256:dbab2de7bf7db9cc95cb6ce681c3690b26184db39f75b958a0287ca6d9e24e20",
            "size": 65
          }
        ]
      }
    ],
    "ttlMs": 300000,
    "cacheScope": "public"
  }
}
```

`skills/get` request; its result is `{"resultType": "complete", "skill": <one entry as above>, "ttlMs": …, "cacheScope": …}`:

```json
{"jsonrpc": "2.0", "id": 2, "method": "skills/get", "params": {"uri": "skill://code-review/SKILL.md"}}
```

`resources/read` request and result:

```json
{"jsonrpc": "2.0", "id": 3, "method": "resources/read", "params": {"uri": "skill://code-review/SKILL.md"}}
```

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "result": {
    "resultType": "complete",
    "contents": [
      {
        "uri": "skill://code-review/SKILL.md",
        "mimeType": "text/markdown",
        "text": "---\nname: code-review\ndescription: Review code using the team's checklist.\n---\n\n# Code review\n\nRead `references/checklist.md`, then review the diff.\n"
      }
    ],
    "ttlMs": 300000,
    "cacheScope": "public"
  }
}
```

The types, from `schema/beta/schema.ts`:

```typescript
export interface SkillResource { uri: string; digest: string; size: number; }
export interface Skill {
  uri: string;
  frontmatter: { name: string; description: string; [key: string]: unknown; };
  resources: SkillResource[] | "dynamic";
  _meta?: MetaObject;
}
export interface ListSkillsResult extends PaginatedResult, CacheableResult { skills: Skill[]; }
export interface GetSkillRequestParams extends RequestParams { uri: string; }
export interface GetSkillResult extends CacheableResult { skill: Skill; }
```

On 2026-07-28 a `resources/read` request also carries the header `Mcp-Name: <params.uri>` ([Streamable HTTP, "Standard Request Headers"](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)); `skills/list` and `skills/get` carry `Mcp-Method` only.

## Design decisions of this plan

1. **The broker imports `internal/maku/skill` directly; the embed does not move.** The package is a Kubernetes-free leaf, the edge makes no cycle, and the spec names `internal/maku/skill` as the single source. A neutral package would only rename it. The package comment and the AGENTS.md row change to say both binaries embed it.
2. **`server/discover` declares the extension to every human caller; `initialize` declares it only to a client that declared it.** The extension obliges a server to declare on `server/discover` and its own examples call `skills/list` with empty client capabilities, so gating discovery on a client declaration would hide the skill from a conforming client. On the `initialize` generations the extension is unofficial, so the broker answers it only when asked. This is how "for clients that declare the extension" (D9) is met on a server that keeps no session: on 2026-07-28 the client declares by calling the methods after discovery.
3. **The methods answer any admitted human caller, on both generations.** `/mcp` keeps no session, so it cannot remember what an `initialize` declared. The skill is the same public text `maku setup` writes; what guards it is the same check that guards every tool.
4. **A sponsored principal is served no skill**, as it is served no prompt: `skills/list` and `resources/list` are empty, `skills/get` and `resources/read` are `-32602`, and nothing is declared. The skill addresses a developer; a sponsored principal has none.
5. **`cacheScope` is `"private"`, `ttlMs` is `mcpwire.ListTTLMs` (60000), on both generations.** The spec fixes `cacheScope: "private"` on list results, the listing depends on the caller (decision 4), and slice 2 chose one `ttlMs` for every list. The extension requires the three fields on its results, so the five methods of this slice write them themselves, through `mcpwire.Write`, whatever the generation; slice 2's `mcpwire.WriteList` is not used, since it adds them for 2026-07-28 only.
6. **No `directoryRead`.** The skill has two files and a complete manifest; the settings object is empty.
7. **`resources/list` and `resources/templates/list` are served** (the two skill files; no template). Declaring `resources` invites a client, and the conformance suite, to call them; a `-32601` on a declared capability would be a defect.
8. **The served SKILL.md is stamped with the broker's version** (`metadata.maku-version`), and the digest is of the stamped bytes: a host verifies what it reads.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/maku/skill/skill.go` | Modify | `Name`, `File`, `Files(version)`, `FrontMatter(skillMD)`; `Install` shares the stamp |
| `internal/maku/skill/skill_test.go` | Modify | `Files` is what `Install` writes; front matter keeps every field |
| `internal/humanapi/mcpskills.go` | Create | the manifest, `skills/list`, `skills/get`, `resources/list`, `resources/read`, the two capability helpers |
| `internal/humanapi/mcpskills_test.go` | Create | wire tests for both generations, authorization, the sponsored principal |
| `internal/humanapi/mcp.go` | Modify | five cases in the method switch; `initialize` declares the extension when asked |
| `internal/humanapi/mcp_test.go` | Modify | `TestMCPMethods` no longer expects `-32601` for `resources/list` |
| `internal/humanapi/mcp.go`, `mcpDiscover` (slice 2) | Modify | declares the extension; carries `instructions` |
| `AGENTS.md` | Modify | the package map rows of `internal/maku/skill` and `internal/humanapi` |
| `website/content/docs/reference/api.md`, `website/content/docs/use/cli.md` | Modify | the methods, the manifest, who is served |

---

### Task 1: Confirm what Claude Code sends (verification, no code)

The extension's shapes above are confirmed. One thing is not: what the one client that supports it (Claude Code, beta) actually sends. This task answers it before any code depends on it.

**Files:**
- Modify: `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md` (append the answers under "Guidance (D9)")

- [ ] **Step 1: Run the "Depends on" checks P1–P6** and write each answer down. Stop on a failure.

- [ ] **Step 2: Read these pages** and answer the four questions below from them.

| Page | URL |
|---|---|
| The extension's specification | https://github.com/modelcontextprotocol/ext-skills/blob/main/specification/beta/skills.mdx |
| Its decision log (breaking changes since this plan was written) | https://github.com/modelcontextprotocol/ext-skills/blob/main/docs/decisions.md |
| Its implementations list | https://github.com/modelcontextprotocol/ext-skills/blob/main/docs/implementations.md |
| The client matrix | https://modelcontextprotocol.io/extensions/client-matrix |
| Claude Code's MCP page | https://code.claude.com/docs/en/mcp |

| # | Question | If the answer differs from this plan |
|---|---|---|
| Q1 | Does the settings object now carry a `revision` string (the extensions overview asks a Beta extension to add one on a breaking change)? | Read the decision log entry and correct the shapes in "The wire shapes, quoted" and in Task 3 before writing code |
| Q2 | Does Claude Code declare `extensions["io.modelcontextprotocol/skills"]` in its client capabilities (per request and on `initialize`)? | No change: decision 2 already serves a client that declares nothing on 2026-07-28. If it declares nothing on `initialize` either **and** Claude Code speaks `initialize` to this broker, change decision 2 to declare on `initialize` unconditionally and say so in the spec note |
| Q3 | Does Claude Code call `resources/list` or `resources/templates/list` after seeing `resources` declared? | No change: Task 4 serves both |
| Q4 | Does Claude Code need a setting or flag to enable skills over MCP? | Record it: slice 6's acceptance runbook uses it |

- [ ] **Step 3: Record the answers** in the spec, under "Guidance (D9)", as one dated bullet list titled `Checked <date> (slice 5):`, one line per question with its source URL.

- [ ] **Step 4: Commit.**

```bash
git add docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md
git commit -m "docs(specs): record what the skills extension and Claude Code send"
```

---

### Task 2: Read-only accessors on the embedded skill

**Files:**
- Modify: `internal/maku/skill/skill.go:3-5` (package comment), `:7-17` (imports), `:24` (`name`), `:54-81` (`Install`)
- Test: `internal/maku/skill/skill_test.go` (append; add `"bytes"` to its imports)

**Interfaces:**
- Consumes: the embedded `files embed.FS` and the `{{VERSION}}` placeholder in `maku-handoff/SKILL.md`.
- Produces: `const Name = "maku-handoff"`; `type File struct { Path string; Data []byte }`; `func Files(version string) ([]File, error)` (SKILL.md first, then path order, `Path` relative to the skill directory and slash-separated); `func FrontMatter(skillMD []byte) (map[string]any, error)`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/maku/skill/skill_test.go`:

```go
// The broker serves Files over MCP and maku setup writes Install: one source, the same bytes.
func TestFilesAreWhatInstallWrites(t *testing.T) {
	got, err := Files("v0.8.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != "SKILL.md" || got[1].Path != "references/issue-template.md" {
		t.Fatalf("files = %+v, want SKILL.md first, then the template", got)
	}
	dir := t.TempDir()
	if _, err := Install(dir, "v0.8.0"); err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		onDisk, err := os.ReadFile(filepath.Join(dir, Name, filepath.FromSlash(f.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(onDisk, f.Data) {
			t.Errorf("%s: Files and Install disagree", f.Path)
		}
	}
	if bytes.Contains(got[0].Data, []byte("{{VERSION}}")) || !bytes.Contains(got[0].Data, []byte(`maku-version: "v0.8.0"`)) {
		t.Errorf("SKILL.md is not stamped:\n%s", got[0].Data)
	}
}

// The skills extension sends the front matter as a JSON object with every field the author wrote.
func TestFrontMatterKeepsEveryField(t *testing.T) {
	files, err := Files("v0.8.0")
	if err != nil {
		t.Fatal(err)
	}
	fm, err := FrontMatter(files[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	if fm["name"] != Name {
		t.Errorf("name = %v", fm["name"])
	}
	for _, key := range []string{"description", "compatibility", "allowed-tools", "metadata"} {
		if _, ok := fm[key]; !ok {
			t.Errorf("front matter lost %q: %v", key, fm)
		}
	}
	if v := fm["metadata"].(map[string]any)["maku-version"]; v != "v0.8.0" {
		t.Errorf("maku-version = %v", v)
	}
	if _, err := FrontMatter([]byte("# no front matter\n")); err == nil {
		t.Error("want an error for a file without front matter")
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/maku/skill -run 'TestFilesAreWhatInstallWrites|TestFrontMatterKeepsEveryField' -race -count=1
```

Expected: build failure, `undefined: Files`, `undefined: Name`, `undefined: FrontMatter`.

- [ ] **Step 3: Implement.** In `internal/maku/skill/skill.go`:

Replace the package comment (`:3-4`) with:

```go
// Package skill holds the maku-handoff Agent Skill, embedded in every binary that hands it out: maku
// installs it on disk, and the broker serves the same files over MCP. Both stamp their own version,
// so the skill a developer's agent reads always matches the side that will run its tools.
```

Add `"slices"` to the import block, between `"path/filepath"` and `"strings"`.

Replace `const name = "maku-handoff"` (`:24`) with:

```go
// Name is the skill's name: its directory, its front matter's name, and the authority of its
// skill:// URIs.
const Name = "maku-handoff"

// File is one file of the skill as it is installed or served. Path is relative to the skill's
// directory and slash-separated: "SKILL.md", "references/issue-template.md".
type File struct {
	Path string
	Data []byte
}

// stamp is the file p as it is handed out: SKILL.md with version in place of its placeholder, any
// other file as it is embedded.
func stamp(p string, b []byte, version string) []byte {
	if p != Name+"/SKILL.md" {
		return b
	}
	return []byte(strings.ReplaceAll(string(b), "{{VERSION}}", version))
}

// Files is the skill's files with version stamped into SKILL.md, the bytes Install writes: SKILL.md
// first, then the others in path order.
func Files(version string) ([]File, error) {
	var out []File
	err := fs.WalkDir(files, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		out = append(out, File{Path: strings.TrimPrefix(p, Name+"/"), Data: stamp(p, b, version)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b File) int {
		if (a.Path == "SKILL.md") != (b.Path == "SKILL.md") {
			if a.Path == "SKILL.md" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

// FrontMatter is a SKILL.md's YAML front matter as a JSON object, every field as its author wrote it.
func FrontMatter(skillMD []byte) (map[string]any, error) {
	parts := strings.SplitN(strings.ReplaceAll(string(skillMD), "\r\n", "\n"), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return nil, errors.New("SKILL.md has no front matter")
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(parts[1]), &fm); err != nil {
		return nil, fmt.Errorf("SKILL.md front matter is not YAML: %w", err)
	}
	return fm, nil
}
```

In `Install`, rename every `name` to `Name` (the `fs.WalkDir(files, name, …)` call) and replace the stamping block:

```go
		if p == name+"/SKILL.md" {
			b = []byte(strings.ReplaceAll(string(b), "{{VERSION}}", version))
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil { //nolint:gosec // same: a repo file, not a secret
```

with:

```go
		if err := os.WriteFile(dst, stamp(p, b, version), 0o644); err != nil { //nolint:gosec // same: a repo file, not a secret
```

In `Version`, replace `filepath.Join(dir, name, "SKILL.md")` with `filepath.Join(dir, Name, "SKILL.md")`.

- [ ] **Step 4: Run the package's tests.**

```bash
go test ./internal/maku/skill -race -count=1
```

Expected: `ok  github.com/Smana/maku/internal/maku/skill`.

- [ ] **Step 5: Commit.**

```bash
git add internal/maku/skill/skill.go internal/maku/skill/skill_test.go
git commit -m "feat(skill): expose the embedded skill's files and front matter"
```

---

### Task 3: `skills/list` and `skills/get` on `/mcp`

**Files:**
- Create: `internal/humanapi/mcpskills.go`
- Create: `internal/humanapi/mcpskills_test.go`
- Modify: `internal/humanapi/mcp.go` — the `switch req.Method` in `func (s *Server) mcp`, after `case "prompts/get":` (line 236 on 2026-12-03; find it with `grep -n 'case "prompts/get"' internal/humanapi/mcp.go`)

**Interfaces:**
- Consumes: `skill.Name`, `skill.Files(version string) ([]skill.File, error)`, `skill.FrontMatter([]byte) (map[string]any, error)` (Task 2); `version.Version`; `mcpwire.Write`, `mcpwire.Request`, `mcpwire.Error`.
- Produces: `const skillsExtension = "io.modelcontextprotocol/skills"`; `func loadSkill() (servedSkill, error)`; `func (s *Server) skills(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) ([]servedSkill, bool)`; `func cacheable(res map[string]any) map[string]any`; `func uriParam(w http.ResponseWriter, req mcpwire.Request, method string) (string, bool)`; `func firstPage(w http.ResponseWriter, req mcpwire.Request) bool`; `func (s *Server) mcpSkillsList`, `func (s *Server) mcpSkillsGet` (both `(w http.ResponseWriter, req mcpwire.Request, p authn.Principal)`). Test helpers `resultInto`, `skillWire`, `skillMD`.

- [ ] **Step 1: Write the failing tests.** Create `internal/humanapi/mcpskills_test.go`. After it compiles, add to the file the direct-client case given under the code block (it needs slice 3's `mcpDirectOn` and `viaMCP`).

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/version"
)

// skillMD is the URI of the one skill /mcp serves.
const skillMD = "skill://maku-handoff/SKILL.md"

// skillWire is a skill entry as a client decodes it.
type skillWire struct {
	URI         string         `json:"uri"`
	FrontMatter map[string]any `json:"frontmatter"`
	Resources   []struct {
		URI    string `json:"uri"`
		Digest string `json:"digest"`
		Size   int    `json:"size"`
	} `json:"resources"`
}

// resultInto decodes a JSON-RPC answer's result into dst.
func resultInto(t *testing.T, out map[string]any, dst any) {
	t.Helper()
	if out["result"] == nil {
		t.Fatalf("no result: %v", out)
	}
	b, _ := json.Marshal(out["result"])
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("result %s: %v", b, err)
	}
}

func TestSkillsListServesTheEmbeddedSkill(t *testing.T) {
	e := setup(t, mcpOn)
	_, out := rpc(t, e, viaRoomctl("dev"), "skills/list", map[string]any{})
	var res struct {
		ResultType string      `json:"resultType"`
		Skills     []skillWire `json:"skills"`
		TTL        int         `json:"ttlMs"`
		CacheScope string      `json:"cacheScope"`
	}
	resultInto(t, out, &res)
	if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" || len(res.Skills) != 1 {
		t.Fatalf("%+v", res)
	}
	files, err := skill.Files(version.Version)
	if err != nil {
		t.Fatal(err)
	}
	sk := res.Skills[0]
	if sk.URI != skillMD || sk.FrontMatter["name"] != "maku-handoff" || sk.FrontMatter["description"] == "" || len(sk.Resources) != len(files) {
		t.Fatalf("%+v", sk)
	}
	if v := sk.FrontMatter["metadata"].(map[string]any)["maku-version"]; v != version.Version {
		t.Errorf("the served skill is stamped %v, want the broker's %s", v, version.Version)
	}
	for i, f := range files {
		sum := sha256.Sum256(f.Data)
		got := sk.Resources[i]
		if got.URI != "skill://maku-handoff/"+f.Path || got.Digest != "sha256:"+hex.EncodeToString(sum[:]) || got.Size != len(f.Data) {
			t.Errorf("%s: %+v", f.Path, got)
		}
	}
}

func TestSkillsGet(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev")
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, h, "skills/list", map[string]any{})
	resultInto(t, out, &list)

	t.Run("the entry equals the listing's", func(t *testing.T) {
		_, out := rpc(t, e, h, "skills/get", map[string]any{"uri": skillMD})
		var res struct {
			ResultType string    `json:"resultType"`
			Skill      skillWire `json:"skill"`
			TTL        int       `json:"ttlMs"`
			CacheScope string    `json:"cacheScope"`
		}
		resultInto(t, out, &res)
		if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" || !reflect.DeepEqual(res.Skill, list.Skills[0]) {
			t.Fatalf("%+v", res)
		}
	})
	for name, params := range map[string]any{
		"an unknown skill":               map[string]any{"uri": "skill://other/SKILL.md"},
		"a supporting file is no skill":  map[string]any{"uri": "skill://maku-handoff/references/issue-template.md"},
		"no uri":                         map[string]any{},
		"a uri that is not a string":     map[string]any{"uri": 7},
	} {
		t.Run(name, func(t *testing.T) {
			if _, out := rpc(t, e, h, "skills/get", params); rpcCode(out) != -32602 {
				t.Fatalf("%v", out)
			}
		})
	}
}

// One page holds the one skill: a cursor names a page that does not exist.
func TestSkillsListRefusesACursor(t *testing.T) {
	e := setup(t, mcpOn)
	if _, out := rpc(t, e, viaRoomctl("dev"), "skills/list", map[string]any{"cursor": "x"}); rpcCode(out) != -32602 {
		t.Fatalf("%v", out)
	}
}

// The skill is behind the same checks as every tool, and a sponsored principal is served none.
func TestSkillsAreServedToAdmittedHumansOnly(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"anonymous":              {header(""), http.StatusUnauthorized},
		"a web session":          {header("dev"), http.StatusForbidden},
		"another client":         {header("dev", "X-Test-Client", "other"), http.StatusForbidden},
		"not in an agents group": {viaRoomctl("stranger"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			for _, method := range []string{"skills/list", "skills/get"} {
				if code, out := rpc(t, e, c.h, method, map[string]any{"uri": skillMD}); code != c.want || out["result"] != nil {
					t.Errorf("%s: %d %v, want %d and no result", method, code, out, c.want)
				}
			}
		})
	}
	t.Run("a sponsored principal has no skill", func(t *testing.T) {
		var list struct {
			Skills []skillWire `json:"skills"`
		}
		_, out := rpc(t, e, bearer("slack-app"), "skills/list", map[string]any{})
		resultInto(t, out, &list)
		if len(list.Skills) != 0 {
			t.Fatalf("%+v", list)
		}
		if _, out := rpc(t, e, bearer("slack-app"), "skills/get", map[string]any{"uri": skillMD}); rpcCode(out) != -32602 {
			t.Fatalf("%v", out)
		}
	})
}
```

The direct-client case, appended to the same file:

```go
// A coding agent that signed in with the maku-mcp client, with no maku installed, is the reader
// this slice exists for.
func TestSkillsAreServedToTheDirectClient(t *testing.T) {
	e := setup(t, mcpOn, mcpDirectOn)
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, viaMCP("dev"), "skills/list", map[string]any{})
	resultInto(t, out, &list)
	if len(list.Skills) != 1 || list.Skills[0].URI != skillMD {
		t.Fatalf("%+v", list)
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/humanapi -run 'TestSkills' -race -count=1
```

Expected: FAIL, every `skills/list` and `skills/get` answers `-32601 method not found` (`no result: map[error:…]`).

- [ ] **Step 3: Implement.** Create `internal/humanapi/mcpskills.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/version"
)

// Skills over MCP (the io.modelcontextprotocol/skills extension, beta): /mcp serves the maku-handoff
// skill embedded in this binary, so a client that connected with no maku installed reads the same
// guidance maku setup writes, and one that matches this broker. The manifest is built per request
// from the embedded files: nothing is cached, and nothing a caller sends chooses a file.

// skillsExtension is the extension's identifier in a capabilities object.
const skillsExtension = "io.modelcontextprotocol/skills"

// skillResource is one file of a skill's manifest: the digest and the size are of the bytes
// resources/read serves.
type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

// skillEntry is a skill as skills/list and skills/get answer it.
type skillEntry struct {
	URI         string          `json:"uri"`
	FrontMatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

// servedSkill is a skill as one request serves it: its entry, and its files by URI.
type servedSkill struct {
	entry skillEntry
	data  map[string][]byte
}

// skillURI is the resource URI of the skill's file at path.
func skillURI(path string) string { return "skill://" + skill.Name + "/" + path }

// loadSkill is the embedded skill, stamped with this broker's version.
func loadSkill() (servedSkill, error) {
	files, err := skill.Files(version.Version)
	if err != nil {
		return servedSkill{}, err
	}
	out := servedSkill{entry: skillEntry{URI: skillURI("SKILL.md"), Resources: []skillResource{}}, data: map[string][]byte{}}
	for _, f := range files {
		sum := sha256.Sum256(f.Data)
		uri := skillURI(f.Path)
		out.entry.Resources = append(out.entry.Resources, skillResource{URI: uri, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(f.Data)})
		out.data[uri] = f.Data
	}
	md, ok := out.data[out.entry.URI]
	if !ok {
		return servedSkill{}, errors.New("the embedded skill has no SKILL.md")
	}
	if out.entry.FrontMatter, err = skill.FrontMatter(md); err != nil {
		return servedSkill{}, err
	}
	return out, nil
}

// skills is what p is served: the one skill for a human, none for a sponsored principal, which has
// no developer to guide (as it has no prompt). false means the request was answered with an error.
func (s *Server) skills(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) ([]servedSkill, bool) {
	if p.Sponsored {
		return nil, true
	}
	sk, err := loadSkill()
	if err != nil {
		s.log().Error("mcp skill unreadable", "err", err)
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: "unavailable: try again later"})
		return nil, false
	}
	return []servedSkill{sk}, true
}

// cacheable marks res as a complete result a client may keep as long as any list of /mcp, for this
// caller only: what is listed depends on who asks. The extension requires the three fields, so they
// are written on both generations, here and not by mcpwire.WriteList.
func cacheable(res map[string]any) map[string]any {
	res["resultType"], res["ttlMs"], res["cacheScope"] = "complete", mcpwire.ListTTLMs, "private"
	return res
}

// uriParam is a request's params.uri; false means it was missing and the request was refused.
func uriParam(w http.ResponseWriter, req mcpwire.Request, method string) (string, bool) {
	var g struct {
		URI string `json:"uri"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &g) != nil || g.URI == "" {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: method + " takes {uri}"})
		return "", false
	}
	return g.URI, true
}

// firstPage refuses a cursor: every list here fits one page, so no cursor was ever handed out.
func firstPage(w http.ResponseWriter, req mcpwire.Request) bool {
	var g struct {
		Cursor string `json:"cursor"`
	}
	if (len(req.Params) > 0 && json.Unmarshal(req.Params, &g) != nil) || g.Cursor != "" {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "invalid cursor"})
		return false
	}
	return true
}

// mcpSkillsList is skills/list: every skill the caller is served, each with its whole manifest.
func (s *Server) mcpSkillsList(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	if !firstPage(w, req) {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	entries := []skillEntry{}
	for _, sk := range served {
		entries = append(entries, sk.entry)
	}
	mcpwire.Write(w, req.ID, cacheable(map[string]any{"skills": entries}), nil)
}

// mcpSkillsGet is skills/get: the entry of the skill whose SKILL.md is params.uri. A URI the caller
// is not served is invalid params, whatever the reason: the answer never says a skill exists.
func (s *Server) mcpSkillsGet(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	uri, ok := uriParam(w, req, "skills/get")
	if !ok {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	for _, sk := range served {
		if sk.entry.URI == uri {
			mcpwire.Write(w, req.ID, cacheable(map[string]any{"skill": sk.entry}), nil)
			return
		}
	}
	mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "no such skill"})
}
```

In `internal/humanapi/mcp.go`, in `func (s *Server) mcp`'s `switch req.Method`, after the `case "prompts/get":` case, add:

```go
	case "skills/list":
		s.mcpSkillsList(w, req, p)
	case "skills/get":
		s.mcpSkillsGet(w, req, p)
```

- [ ] **Step 4: Run the tests.**

```bash
go test ./internal/humanapi -run 'TestSkills|TestMCP' -race -count=1
```

Expected: `ok  github.com/Smana/maku/internal/humanapi`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpskills.go internal/humanapi/mcpskills_test.go internal/humanapi/mcp.go
git commit -m "feat(humanapi): serve the maku-handoff skill's manifest on /mcp"
```

---

### Task 4: `resources/read`, `resources/list` and `resources/templates/list`

**Files:**
- Modify: `internal/humanapi/mcpskills.go` (append; add `"encoding/base64"`, `"strings"` and `"unicode/utf8"` to its imports)
- Modify: `internal/humanapi/mcpskills_test.go` (append; add `"strings"` to its imports)
- Modify: `internal/humanapi/mcp.go` — the same `switch`, after `case "skills/get":`
- Modify: `internal/humanapi/mcp_test.go` — `TestMCPMethods` (find the map with `grep -n '"resources/list": -32601' internal/humanapi/mcp_test.go`)

**Interfaces:**
- Consumes: `s.skills`, `cacheable`, `uriParam`, `firstPage`, `servedSkill` (Task 3).
- Produces: `func resourceContent(uri string, b []byte) map[string]any`; `func (s *Server) mcpResourcesRead`, `func (s *Server) mcpResourcesList` (both `(w http.ResponseWriter, req mcpwire.Request, p authn.Principal)`); the test helper `rpcModern(t *testing.T, e env, h http.Header, method string, params, clientCaps map[string]any) (int, map[string]any)`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/mcpskills_test.go`. Slice 2's `modern` helper always asks as `dev` and mirrors `params.name` only; `rpcModern` takes the headers and mirrors `params.uri` too, and builds `_meta` with slice 2's `modernMeta`.

```go
// rpcModern sends one 2026-07-28 request: the revision, the client and its capabilities in _meta,
// mirrored in the headers the transport requires.
func rpcModern(t *testing.T, e env, h http.Header, method string, params, clientCaps map[string]any) (int, map[string]any) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	if clientCaps == nil {
		clientCaps = map[string]any{}
	}
	meta := modernMeta("2026-07-28")
	meta[mcpwire.MetaClientCapabilities] = clientCaps
	params["_meta"] = meta
	h = h.Clone()
	h.Set("MCP-Protocol-Version", "2026-07-28")
	h.Set("Mcp-Method", method)
	if uri, ok := params["uri"].(string); ok && method == "resources/read" {
		h.Set("Mcp-Name", uri)
	}
	return rpc(t, e, h, method, params)
}

// readResult is a resources/read result.
type readResult struct {
	ResultType string `json:"resultType"`
	Contents   []struct {
		URI      string `json:"uri"`
		MimeType string `json:"mimeType"`
		Text     string `json:"text"`
	} `json:"contents"`
	TTL        int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
}

// What a host does before it loads a skill: every file of the manifest reads back with the size and
// the digest the manifest promised, on both generations.
func TestEverySkillFileReadsBackAsItsManifestSays(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev")
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, h, "skills/list", map[string]any{})
	resultInto(t, out, &list)
	for gen, read := range map[string]func(uri string) map[string]any{
		"2025-11-25": func(uri string) map[string]any {
			_, out := rpc(t, e, h, "resources/read", map[string]any{"uri": uri})
			return out
		},
		"2026-07-28": func(uri string) map[string]any {
			_, out := rpcModern(t, e, h, "resources/read", map[string]any{"uri": uri}, nil)
			return out
		},
	} {
		t.Run(gen, func(t *testing.T) {
			for _, r := range list.Skills[0].Resources {
				var res readResult
				resultInto(t, read(r.URI), &res)
				if len(res.Contents) != 1 || res.Contents[0].URI != r.URI || res.Contents[0].MimeType != "text/markdown" {
					t.Fatalf("%s: %+v", r.URI, res)
				}
				sum := sha256.Sum256([]byte(res.Contents[0].Text))
				if len(res.Contents[0].Text) != r.Size || "sha256:"+hex.EncodeToString(sum[:]) != r.Digest {
					t.Errorf("%s: the bytes read do not match the manifest", r.URI)
				}
				if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" {
					t.Errorf("%s: %+v", r.URI, res)
				}
			}
		})
	}
	var first readResult
	_, out = rpc(t, e, h, "resources/read", map[string]any{"uri": skillMD})
	resultInto(t, out, &first)
	if !strings.HasPrefix(first.Contents[0].Text, "---\nname: maku-handoff\n") || strings.Contains(first.Contents[0].Text, "{{VERSION}}") {
		t.Errorf("SKILL.md as served:\n%.200s", first.Contents[0].Text)
	}
}

func TestResourcesReadRefusals(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h      http.Header
		params any
	}{
		"a file outside the manifest":          {viaRoomctl("dev"), map[string]any{"uri": "skill://maku-handoff/../../etc/passwd"}},
		"another scheme":                       {viaRoomctl("dev"), map[string]any{"uri": "file:///etc/passwd"}},
		"the slash command is not in the skill": {viaRoomctl("dev"), map[string]any{"uri": "skill://maku-handoff/commands/maku.md"}},
		"no uri":                               {viaRoomctl("dev"), map[string]any{}},
		"a sponsored principal":                {bearer("slack-app"), map[string]any{"uri": skillMD}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, out := rpc(t, e, c.h, "resources/read", c.params); rpcCode(out) != -32602 {
				t.Fatalf("%v", out)
			}
		})
	}
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"anonymous":     {header(""), http.StatusUnauthorized},
		"a web session": {header("dev"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if code, out := rpc(t, e, c.h, "resources/read", map[string]any{"uri": skillMD}); code != c.want || out["result"] != nil {
				t.Fatalf("%d %v", code, out)
			}
		})
	}
}

// A client that sees resources declared may list them: the skill's files, and no template.
func TestResourcesList(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	names := func(h http.Header) []string {
		var res struct {
			Resources []struct {
				URI, Name, MimeType string
			} `json:"resources"`
		}
		_, out := rpc(t, e, h, "resources/list", map[string]any{})
		resultInto(t, out, &res)
		got := []string{}
		for _, r := range res.Resources {
			if r.Name == "" || r.MimeType != "text/markdown" {
				t.Errorf("%+v", r)
			}
			got = append(got, r.URI)
		}
		return got
	}
	want := []string{skillMD, "skill://maku-handoff/references/issue-template.md"}
	if got := names(viaRoomctl("dev")); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if got := names(bearer("slack-app")); len(got) != 0 {
		t.Fatalf("a sponsored principal lists %v", got)
	}
	var tpl struct {
		Templates []any `json:"resourceTemplates"`
	}
	_, out := rpc(t, e, viaRoomctl("dev"), "resources/templates/list", map[string]any{})
	resultInto(t, out, &tpl)
	if tpl.Templates == nil || len(tpl.Templates) != 0 {
		t.Fatalf("%v", out)
	}
}

// 2026-07-28 mirrors params.uri in Mcp-Name: a header that names another file is refused before
// anything is read.
func TestResourcesReadHeaderMustNameTheSameFile(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "resources/read", "Mcp-Name", "skill://maku-handoff/references/issue-template.md")
	code, out := rpc(t, e, h, "resources/read", map[string]any{"uri": skillMD, "_meta": modernMeta("2026-07-28")})
	if code != http.StatusBadRequest || rpcCode(out) != -32020 {
		t.Fatalf("%d %v, want 400 and HeaderMismatch", code, out)
	}
}
```

In `internal/humanapi/mcp_test.go`, `TestMCPMethods`: delete the `"resources/list": -32601` entry from the map of methods that must be `-32601` (the other entries stay as slice 2 left them).

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/humanapi -run 'TestEverySkillFile|TestResources' -race -count=1
```

Expected: FAIL, `resources/read` and `resources/list` answer `-32601` (`no result`).

- [ ] **Step 3: Implement.** Append to `internal/humanapi/mcpskills.go`:

```go
// resourceContent is one resources/read content: text when the bytes are UTF-8, which every file of
// the skill is today, else a base64 blob, so a binary file added later is still served as its
// manifest says.
func resourceContent(uri string, b []byte) map[string]any {
	c := map[string]any{"uri": uri, "mimeType": "application/octet-stream"}
	switch {
	case !utf8.Valid(b):
		c["blob"] = base64.StdEncoding.EncodeToString(b)
		return c
	case strings.HasSuffix(uri, ".md"):
		c["mimeType"] = "text/markdown"
	default:
		c["mimeType"] = "text/plain"
	}
	c["text"] = string(b)
	return c
}

// mcpResourcesRead is resources/read: one file of a skill the caller is served, looked up by its
// exact URI in the manifest. Nothing is resolved from the URI, so no path in it can leave the skill.
func (s *Server) mcpResourcesRead(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	uri, ok := uriParam(w, req, "resources/read")
	if !ok {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	for _, sk := range served {
		if b, found := sk.data[uri]; found {
			mcpwire.Write(w, req.ID, cacheable(map[string]any{"contents": []map[string]any{resourceContent(uri, b)}}), nil)
			return
		}
	}
	mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "no such resource"})
}

// mcpResourcesList is resources/list: the files of the skills the caller is served, in manifest
// order. To a client without the skills extension they are ordinary resources.
func (s *Server) mcpResourcesList(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	if !firstPage(w, req) {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	list := []map[string]any{}
	for _, sk := range served {
		for _, r := range sk.entry.Resources {
			c := resourceContent(r.URI, sk.data[r.URI])
			list = append(list, map[string]any{"uri": r.URI, "name": strings.TrimPrefix(r.URI, "skill://"), "mimeType": c["mimeType"], "size": r.Size})
		}
	}
	mcpwire.Write(w, req.ID, cacheable(map[string]any{"resources": list}), nil)
}
```

In `internal/humanapi/mcp.go`, after the `case "skills/get":` case, add:

```go
	case "resources/list":
		s.mcpResourcesList(w, req, p)
	case "resources/templates/list":
		if firstPage(w, req) {
			mcpwire.Write(w, req.ID, cacheable(map[string]any{"resourceTemplates": []any{}}), nil)
		}
	case "resources/read":
		s.mcpResourcesRead(w, req, p)
```

- [ ] **Step 4: Run the tests.**

```bash
go test ./internal/humanapi -run 'TestEverySkillFile|TestResources|TestSkills|TestMCP' -race -count=1
```

Expected: PASS, except possibly `TestResourcesReadHeaderMustNameTheSameFile`.

- [ ] **Step 5: If `TestResourcesReadHeaderMustNameTheSameFile` fails with a `200`** (it should not: slice 2's plan covers the method), `mirroredName` in `internal/mcpwire` does not compare `Mcp-Name` with `params.uri` for `resources/read`. Add `resources/read` there beside `tools/call` and `prompts/get`: the header must equal `params.uri` after the transport's Base64 sentinel decoding (`=?base64?…?=`), exactly as that function already does for `params.name`. Add `resources/read` to slice 2's own table test of that function. Re-run Step 4: all PASS.

- [ ] **Step 6: Commit.**

```bash
git add internal/humanapi/mcpskills.go internal/humanapi/mcpskills_test.go internal/humanapi/mcp.go internal/humanapi/mcp_test.go internal/mcpwire
git commit -m "feat(humanapi): read the skill's files as MCP resources"
```

---

### Task 5: Declare the extension on both generations; `instructions` on `server/discover`

**Files:**
- Modify: `internal/humanapi/mcpskills.go` (append)
- Modify: `internal/humanapi/mcpskills_test.go` (append)
- Modify: `internal/humanapi/mcp.go` — `func (s *Server) mcpInitialize` (the `asked` struct and the line before `mcpwire.Write`)
- Modify: `internal/humanapi/mcp.go` — `func (s *Server) mcpDiscover` (slice 2's `server/discover` handler)

**Interfaces:**
- Consumes: `skillsExtension` (Task 3); `mcpInstructionsFor(p authn.Principal) string`, `mcpInstructions`, `sponsoredInstructions` (`internal/humanapi/mcp.go`); `rpcModern` (Task 4).
- Produces: `func declaresSkills(caps json.RawMessage) bool`; `func addSkillCaps(caps map[string]any, p authn.Principal)`.

- [ ] **Step 1: Write the failing tests.** Append to `internal/humanapi/mcpskills_test.go`:

```go
// skillCaps reads a capabilities object: whether it declares resources, and the skills extension.
func skillCaps(t *testing.T, res map[string]any) (resources, extension bool) {
	t.Helper()
	caps, ok := res["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("no capabilities: %v", res)
	}
	_, resources = caps["resources"]
	ext, _ := caps["extensions"].(map[string]any)
	settings, extension := ext["io.modelcontextprotocol/skills"].(map[string]any)
	if extension && len(settings) != 0 {
		t.Errorf("the settings object declares %v, want it empty: no directoryRead", settings)
	}
	return resources, extension
}

// The initialize generations have no official extensions field: the broker answers it only to a
// client that sent it.
func TestInitializeDeclaresSkillsToAClientThatDoes(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	declared := map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/skills": map[string]any{}}}
	for name, c := range map[string]struct {
		h    http.Header
		caps map[string]any
		want bool
	}{
		"a client that declares it":         {viaRoomctl("dev"), declared, true},
		"a client that declares nothing":    {viaRoomctl("dev"), map[string]any{}, false},
		"a client with another extension":   {viaRoomctl("dev"), map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/ui": map[string]any{}}}, false},
		"a sponsored principal declares it": {bearer("slack-app"), declared, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, out := rpc(t, e, c.h, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": c.caps})
			res, _ := out["result"].(map[string]any)
			if resources, ext := skillCaps(t, res); resources != c.want || ext != c.want {
				t.Fatalf("resources %v, extension %v, want both %v", resources, ext, c.want)
			}
		})
	}
}

// 2026-07-28: the extension obliges the server to declare on server/discover, whatever the client
// sent, and the instructions are the ones initialize serves.
func TestDiscoverDeclaresSkillsAndCarriesTheInstructions(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h            http.Header
		want         bool
		instructions string
	}{
		"a developer":           {viaRoomctl("dev"), true, mcpInstructions},
		"a sponsored principal": {bearer("slack-app"), false, sponsoredInstructions},
	} {
		t.Run(name, func(t *testing.T) {
			_, out := rpcModern(t, e, c.h, "server/discover", nil, nil)
			res, ok := out["result"].(map[string]any)
			if !ok {
				t.Fatalf("%v", out)
			}
			if resources, ext := skillCaps(t, res); resources != c.want || ext != c.want {
				t.Errorf("resources %v, extension %v, want both %v", resources, ext, c.want)
			}
			if res["instructions"] != c.instructions {
				t.Errorf("instructions = %v", res["instructions"])
			}
		})
	}
}
```

- [ ] **Step 2: Run them and see them fail.**

```bash
go test ./internal/humanapi -run 'TestInitializeDeclaresSkills|TestDiscoverDeclaresSkills' -race -count=1
```

Expected: FAIL: `resources false, extension false, want both true` on the declaring rows. (`instructions` on `server/discover` may already pass if slice 2 served it.)

- [ ] **Step 3: Implement.** Append to `internal/humanapi/mcpskills.go`:

```go
// declaresSkills is whether a client's capabilities name the extension: initialize's
// params.capabilities, or a request's _meta["io.modelcontextprotocol/clientCapabilities"].
func declaresSkills(caps json.RawMessage) bool {
	var c struct {
		Extensions map[string]json.RawMessage `json:"extensions"`
	}
	if json.Unmarshal(caps, &c) != nil {
		return false
	}
	_, ok := c.Extensions[skillsExtension]
	return ok
}

// addSkillCaps declares on caps what serving the skill takes: the resources capability and the
// extension, its settings empty (no directoryRead). A sponsored principal is served no skill, so
// nothing is declared to it. An extensions object another slice already put on caps is kept.
func addSkillCaps(caps map[string]any, p authn.Principal) {
	if p.Sponsored {
		return
	}
	caps["resources"] = map[string]any{}
	ext, _ := caps["extensions"].(map[string]any)
	if ext == nil {
		ext = map[string]any{}
	}
	ext[skillsExtension] = map[string]any{}
	caps["extensions"] = ext
}
```

In `internal/humanapi/mcp.go`, `mcpInitialize`: add a field to the `asked` struct so that it reads

```go
	var asked struct {
		ProtocolVersion string          `json:"protocolVersion"`
		Capabilities    json.RawMessage `json:"capabilities"`
	}
```

and, on the line before the function's final `mcpwire.Write(…)`, add:

```go
	// The extension is no part of these revisions' schemas: it is answered to a client that sent it.
	if declaresSkills(asked.Capabilities) {
		addSkillCaps(caps, p)
	}
```

In `mcpDiscover`, after the block that sets `caps["prompts"]` and before `mcpwire.WriteList(…)`, add:

```go
	// The extension obliges a server to declare here, whatever the client sent: a client calls
	// skills/list only after it has seen this.
	addSkillCaps(caps, p)
```

The result already carries `"instructions": mcpInstructionsFor(p)` (slice 2); if it does not, add the key. Slice 2's `TestMCPModernDiscover` may assert the exact capabilities: extend its expectation with `resources` and `extensions`.

- [ ] **Step 4: Run the tests.**

```bash
go test ./internal/humanapi -race -count=1
```

Expected: `ok  github.com/Smana/maku/internal/humanapi`.

- [ ] **Step 5: Commit.**

```bash
git add internal/humanapi/mcpskills.go internal/humanapi/mcpskills_test.go internal/humanapi/mcp.go
git add -u internal/humanapi internal/mcpwire
git commit -m "feat(humanapi): declare the skills extension and serve instructions on discover"
```

---

### Task 6: Conformance and observability hold

**Files:**
- Modify: only what the two checks below show to be wrong.

- [ ] **Step 1: Run `task mcp:conformance`** (P4), for both generations.

Expected: exit 0. Declaring `resources` enables the suite's resource scenarios, so the outcome may differ from the baselines in `internal/humanapi/testdata/mcp-conformance/`: a scenario that now passes leaves its baseline (remove its line); a new failure is fixed, never added to a baseline without the reason beside it. If a scenario fails:

| Failure | Fix |
|---|---|
| `resources/subscribe` expected | Do not serve it: the broker declares `"resources": {}` with no `subscribe`. If the suite insists, the declaration is wrong: compare with the 2026-07-28 schema's `ServerCapabilities.resources` and correct `addSkillCaps` |
| A list result lacks `ttlMs` or `cacheScope` | It is a result this slice wrote without `cacheable`: wrap it |
| `resources/read` of an unknown URI must be another code | Read the scenario's source for the code it wants, and compare with the extension's `-32602`; the extension wins for `skill://` URIs, and the difference goes in the report |

- [ ] **Step 2: Check the methods are counted and traced** (P6). Write this test at the end of `internal/humanapi/mcpskills_test.go`, with the metric line in the form P6 found for a non-tool method (the label that holds the method or tool; `scrape(t, e)` is the existing helper that returns the metrics page):

```go
// Slice 1 instruments the whole method switch: a skill read is counted like any other call.
func TestSkillReadsAreCounted(t *testing.T) {
	e := setup(t, mcpOn)
	rpc(t, e, viaRoomctl("dev"), "skills/list", map[string]any{})
	if page := scrape(t, e); !strings.Contains(page, "mcp_calls_total{") || !strings.Contains(page, "skills/list") {
		t.Fatalf("skills/list is not counted:\n%s", page)
	}
}
```

```bash
go test ./internal/humanapi -run TestSkillReadsAreCounted -race -count=1
```

Expected: PASS. If it fails because slice 1 counts `tools/call` only, do not add an instrument here: narrow the assertion to the span or log line slice 1 does emit for a method, and note in the report that skill reads have no metric.

- [ ] **Step 3: Commit** (only if a file changed).

```bash
git add -u internal/humanapi
git commit -m "test(humanapi): skill reads are counted and pass conformance"
```

---

### Task 7: Docs and the package map

**Files:**
- Modify: `AGENTS.md` — the package map rows `internal/maku/skill` and `internal/humanapi` + `ui/dist/`
- Modify: `website/content/docs/reference/api.md` — section `### POST /mcp` (find it with `grep -n '^### .POST /mcp' website/content/docs/reference/api.md`)
- Modify: `website/content/docs/use/cli.md` — section `## The maku-handoff skill`

- [ ] **Step 1: AGENTS.md.** Replace the two rows:

```markdown
| Entry | `internal/maku/skill` | the embedded maku-handoff Agent Skill, released with maku; `maku skill install` writes it |
```

with

```markdown
| Entry | `internal/maku/skill` | the embedded maku-handoff Agent Skill, one source for both sides: `maku setup` and `maku skill install` write it, and the broker serves the same files over MCP |
```

and, in the `internal/humanapi` row, replace `` `POST /mcp`, the humans' MCP server `` with `` `POST /mcp`, the humans' MCP server, which also serves the maku-handoff skill (skills over MCP) ``.

- [ ] **Step 2: api.md.** In `### POST /mcp`, the sentence that lists the methods `/mcp` serves (it starts "It serves" and ends "any other method is `-32601`" as of 2026-12-03; slice 2 reworded it): add `skills/list`, `skills/get`, `resources/list`, `resources/templates/list` and `resources/read` to its list. Then add this subsection directly before `### The planner on `/mcp``:

```markdown
### The skill on `/mcp`

`/mcp` serves the [maku-handoff skill]({{< relref "/docs/use/cli.md#the-maku-handoff-skill" >}}) through the
[skills extension](https://modelcontextprotocol.io/extensions/skills/overview) of MCP
(`io.modelcontextprotocol/skills`), so a coding agent that connected with no `maku` installed reads
the same guidance `maku setup` writes. The files are the ones embedded in the broker's binary, with
the broker's version in `metadata.maku-version`: the skill always matches the broker that runs its
tools.

| Method | Answers |
|---|---|
| `skills/list` | `{skills: [{uri, frontmatter, resources}]}`: one skill, `skill://maku-handoff/SKILL.md`, its front matter as written, and its whole manifest. Each manifest entry is `{uri, digest, size}`: `digest` is `sha256:` and 64 hexadecimal characters over the file's bytes, `size` their length. A `cursor` is `-32602`: there is one page |
| `skills/get` | `{skill}` for `uri: "skill://maku-handoff/SKILL.md"`, the same entry; any other URI is `-32602` |
| `resources/read` | `{contents: [{uri, mimeType: "text/markdown", text}]}` for a URI of the manifest; any other URI is `-32602`. The bytes match the manifest's digest and size |
| `resources/list`, `resources/templates/list` | The manifest's files as ordinary resources; no template |

Every result carries `resultType: "complete"`, `ttlMs: 60000` and `cacheScope: "private"`, on both generations.

| Who asks | What is declared and served |
|---|---|
| A client on `2026-07-28` | `server/discover` declares `resources` and `extensions["io.modelcontextprotocol/skills"]` (no `directoryRead`), and carries the same `instructions` as `initialize` |
| A client on `2025-06-18` or `2025-11-25` | `initialize` declares both only when the request's `capabilities.extensions` names the extension; the methods answer either way, since `/mcp` keeps no session |
| A sponsored principal | Nothing is declared; the lists are empty and a read is `-32602`, as it has no prompt |

The same checks as the tools apply first: the token, its client, the group and the rate limit.
```

- [ ] **Step 3: cli.md.** In `## The maku-handoff skill`, after the section's first paragraph, add:

```markdown
A coding agent that supports [skills over MCP](https://modelcontextprotocol.io/extensions/skills/overview)
loads the skill from the broker itself ([the skill on `/mcp`]({{< relref "/docs/reference/api.md#the-skill-on-mcp" >}})),
stamped with the broker's version, and needs no copy on disk. Every other agent reads the copy
`maku setup <client>` writes.
```

- [ ] **Step 4: Run the docs gates.**

```bash
task docs
```

Expected: exit 0. A dead anchor names the heading to fix; `the-skill-on-mcp` is the slug of the heading added in Step 2.

- [ ] **Step 5: Commit.**

```bash
git add AGENTS.md website/content/docs/reference/api.md website/content/docs/use/cli.md
git commit -m "docs: the maku-handoff skill is served over MCP"
```

---

### Task 8: The gate

- [ ] **Step 1: Run the whole gate.**

```bash
mise trust && task check
```

Expected: exit 0. `spdx` covers the two new `.go` files; `lint` covers the exported doc comments in `internal/maku/skill`; `test` runs `-race`.

- [ ] **Step 2: Run `task mcp:conformance` once more**, if `task check` does not include it.

Expected: exit 0 for both generations.

- [ ] **Step 3: Push and open the pull request** with the title `feat(humanapi): serve the maku-handoff skill over MCP`, saying what changed, how it was verified (the gate's exit code, the conformance run), and the answers Task 1 recorded.

---

## Self-review

| Spec requirement (Guidance, D9) | Task |
|---|---|
| `instructions` on `initialize` and on `server/discover`, from the same text | 5 (`initialize` is unchanged; `server/discover` asserted) |
| The three prompts unchanged | not touched; `mcpprompts_test.go` runs in Task 5 Step 4 |
| `skills/list`, `skills/get` when the client declares the extension | 3, 5 (design decision 2 says how "declares" is met per generation) |
| `resources/read` for `skill://maku-handoff/SKILL.md` | 4 |
| A sha256 and a size per file | 3 (built), 4 (read back and verified) |
| The embedded file stays the single source | 2 (`Files` equals `Install`), 3 (`loadSkill` reads `skill.Files`) |
| Same principal checks as tools | 3 and 4 (the authorization tables) |
| Both generations, conformance gate | 4, 5, 6 |
| Slice 5 proves "Claude Code loads `maku-handoff` from the broker" | offline here; live in slice 6's acceptance runbook |
